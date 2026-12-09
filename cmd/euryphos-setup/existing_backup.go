package main

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const existingBackupTimeout = 12 * time.Minute
const existingBackupOutputLimit = 4096
const existingReviewBackupMaxAge = 30 * time.Minute

var existingBackupNamePattern = regexp.MustCompile(`^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$`)

type existingBackupMetadata struct {
	Name      string `json:"name"`
	SizeBytes uint64 `json:"size_bytes"`
	SHA256    string `json:"sha256"`
	Location  string `json:"location"`
}

const existingBackupScript = `set -euo pipefail
umask 077
name="${1:-}"
[[ "$name" =~ ^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$ ]] || exit 20

data_dir='/var/lib/euryphos'
backup_dir="$data_dir/backups"
[[ -d "$data_dir" && ! -L "$data_dir" ]] || exit 18
[[ "$(stat -c '%U:%G' -- "$data_dir" 2>/dev/null || true)" == 'euryphos:euryphos' ]] || exit 19
[[ -d "$backup_dir" && ! -L "$backup_dir" ]] || exit 21
[[ "$(stat -c '%a' -- "$backup_dir" 2>/dev/null || true)" == '700' ]] || exit 22
[[ "$(stat -c '%U:%G' -- "$backup_dir" 2>/dev/null || true)" == 'euryphos:euryphos' ]] || exit 37

db_path='/var/lib/euryphos/euryphos.db'
if [[ -r /etc/euryphos/euryphos.env ]]; then
  configured_db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { sub(/^[^=]*=/, ""); print; exit }' /etc/euryphos/euryphos.env 2>/dev/null || true)"
  if [[ -n "$configured_db_path" ]]; then
    case "$configured_db_path" in
      \"*\") configured_db_path="${configured_db_path#\"}"; configured_db_path="${configured_db_path%\"}" ;;
    esac
    db_path="$configured_db_path"
  fi
fi
[[ "$db_path" =~ ^/var/lib/euryphos/[A-Za-z0-9._/-]+$ &&
   "$db_path" != *'/../'* && "$db_path" != */.. ]] || exit 23
resolved_db_path="$(readlink -f -- "$db_path" 2>/dev/null || true)"
[[ "$resolved_db_path" == "$db_path" ]] || exit 38
[[ -f "$db_path" && ! -L "$db_path" && -s "$db_path" ]] || exit 24
wal_path="${db_path}-wal"
wal_size='0'
if [[ -e "$wal_path" || -L "$wal_path" ]]; then
  [[ -f "$wal_path" && ! -L "$wal_path" ]] || exit 39
  wal_size="$(stat -c '%s' -- "$wal_path")"
fi
command -v sqlite3 >/dev/null 2>&1 || exit 25
command -v timeout >/dev/null 2>&1 || exit 26

verify_backup() {
  local file="$1" quick foreign_keys tables active_admins primary_admins owner mode
  [[ -f "$file" && ! -L "$file" && -s "$file" ]] || return 1
  owner="$(stat -c '%U:%G' -- "$file" 2>/dev/null || true)"
  mode="$(stat -c '%a' -- "$file" 2>/dev/null || true)"
  [[ "$owner" == 'root:euryphos' && "$mode" == '640' ]] || return 1
  quick="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA quick_check;' 2>/dev/null)" || return 1
  [[ "$quick" == 'ok' ]] || return 1
  foreign_keys="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA foreign_key_check;' 2>/dev/null)" || return 1
  [[ -z "$foreign_keys" ]] || return 1
  tables="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || return 1
  [[ "$tables" == '4' ]] || return 1
  active_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$active_admins" =~ ^[0-9]+$ && "$active_admins" -ge 1 ]] || return 1
  primary_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$primary_admins" == '1' ]] || return 1
  return 0
}

final="$backup_dir/$name"
if [[ -e "$final" || -L "$final" ]]; then
  verify_backup "$final" || exit 27
else
  db_size="$(stat -c '%s' -- "$db_path")"
  available_kb="$(df -Pk -- "$backup_dir" | awk 'NR == 2 { print $4 }')"
  [[ "$db_size" =~ ^[0-9]+$ && "$wal_size" =~ ^[0-9]+$ && "$available_kb" =~ ^[0-9]+$ ]] || exit 28
  source_bytes=$((db_size + wal_size))
  available_bytes=$((available_kb * 1024))
  headroom=$((source_bytes / 10))
  (( headroom >= 67108864 )) || headroom=67108864
  required_bytes=$((source_bytes + headroom))
  (( available_bytes > required_bytes )) || exit 29

  temporary="$backup_dir/.$name.tmp.$$"
  [[ ! -e "$temporary" && ! -L "$temporary" ]] || exit 30
  cleanup() { rm -f -- "$temporary"; }
  trap cleanup EXIT
  timeout -k 5 600 sqlite3 -readonly "$db_path" ".backup '$temporary'" || exit 31
  chown root:euryphos -- "$temporary"
  chmod 0640 -- "$temporary"
  verify_backup "$temporary" || exit 32
  # A hard link publishes the completed file atomically and never overwrites an existing backup.
  ln -- "$temporary" "$final" || {
    [[ -e "$final" || -L "$final" ]] || exit 33
    verify_backup "$final" || exit 34
  }
  rm -f -- "$temporary"
  trap - EXIT
  verify_backup "$final" || exit 35
fi

size="$(stat -c '%s' -- "$final")"
checksum="$(sha256sum -- "$final" | awk '{print $1}')"
[[ "$size" =~ ^[0-9]+$ && "$checksum" =~ ^[a-f0-9]{64}$ ]] || exit 36
printf '__EURYPHOS_BACKUP_NAME__=%s\n' "$name"
printf '__EURYPHOS_BACKUP_SIZE__=%s\n' "$size"
printf '__EURYPHOS_BACKUP_SHA256__=%s\n' "$checksum"
`

const existingBackupMinimumHeadroomBytes uint64 = 64 << 20

// existingBackupRequiredFreeBytes returns the required free space for a deployment backup.
func existingBackupRequiredFreeBytes(databaseSize uint64) (uint64, bool) {
	if databaseSize == 0 {
		return 0, false
	}
	headroom := databaseSize / 10
	if headroom < existingBackupMinimumHeadroomBytes {
		headroom = existingBackupMinimumHeadroomBytes
	}
	if databaseSize > ^uint64(0)-headroom {
		return 0, false
	}
	return databaseSize + headroom, true
}

// existingBackupHasHeadroom checks whether the remote target has enough backup space.
func existingBackupHasHeadroom(inspection existingLiveInspection) bool {
	required, ok := existingBackupRequiredFreeBytes(inspection.DatabaseSizeBytes)
	if !ok {
		return false
	}
	for _, storage := range inspection.Storage {
		if storage.Path == "/var/lib/euryphos" && storage.Status == "passed" && storage.FreeBytes > required {
			return true
		}
	}
	return false
}

// existingDatabaseBackupName returns the managed filename for a database backup.
func existingDatabaseBackupName(operation setupOperation) (string, error) {
	if !setupPlanIDPattern.MatchString(operation.ID) {
		return "", errors.New("existing-deployment review ID is invalid")
	}
	name := "euryphos-backup-" + operation.CreatedAt.UTC().Format("20060102T150405Z") + "-" + operation.ID[:8] + ".sqlite"
	if !existingBackupNamePattern.MatchString(name) {
		return "", errors.New("could not derive a safe recovery backup name")
	}
	return name, nil
}

// existingDatabaseBackupCommand builds the remote command that creates a database backup.
func existingDatabaseBackupCommand(name string, useSudo bool) (string, error) {
	if !existingBackupNamePattern.MatchString(name) {
		return "", errors.New("invalid recovery backup name")
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + name + " <<'EURYPHOS_EXISTING_BACKUP'\n" + existingBackupScript + "\nEURYPHOS_EXISTING_BACKUP", nil
}

// createRemoteExistingDatabaseBackup creates and verifies a database backup on the remote target.
func createRemoteExistingDatabaseBackup(client *ssh.Client, name string, useSudo bool) (existingBackupMetadata, error) {
	command, err := existingDatabaseBackupCommand(name, useSudo)
	if err != nil {
		return existingBackupMetadata{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingBackupTimeout, existingBackupOutputLimit)
	if err != nil {
		return existingBackupMetadata{}, fmt.Errorf("create or verify protected SQLite recovery backup over SSH: %w", err)
	}
	return parseExistingBackupOutput(output, name)
}

// parseExistingBackupOutput parses and validates the remote backup result.
func parseExistingBackupOutput(output, expectedName string) (existingBackupMetadata, error) {
	var metadata existingBackupMetadata
	if len(output) == 0 || len(output) > existingBackupOutputLimit || !existingBackupNamePattern.MatchString(expectedName) {
		return metadata, errors.New("remote recovery-backup response or expected name is invalid")
	}
	values := make(map[string]string, 3)
	for _, key := range []string{"NAME", "SIZE", "SHA256"} {
		marker := "__EURYPHOS_BACKUP_" + key + "__="
		count := 0
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, marker) {
				count++
				values[key] = strings.TrimSpace(strings.TrimPrefix(line, marker))
			}
		}
		if count != 1 {
			return metadata, fmt.Errorf("remote backup response must contain exactly one %s marker", key)
		}
	}
	size, err := strconv.ParseUint(values["SIZE"], 10, 64)
	if err != nil || size == 0 {
		return metadata, errors.New("remote backup returned an invalid file size")
	}
	if values["NAME"] != expectedName || !existingLiveHashPattern.MatchString(values["SHA256"]) {
		return metadata, errors.New("remote backup returned an invalid name or SHA-256 checksum")
	}
	return existingBackupMetadata{
		Name: expectedName, SizeBytes: size, SHA256: strings.ToLower(values["SHA256"]),
		Location: "/var/lib/euryphos/backups/" + expectedName,
	}, nil
}
