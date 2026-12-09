package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationFinalBackupTimeout = 12 * time.Minute
	existingOperationFinalBackupOutput  = 4096
)

type existingOperationFinalBackupReceipt struct {
	Name         string
	Path         string
	SizeBytes    uint64
	SHA256       string
	UserVersion  uint64
	CreatedAt    time.Time
	ReceiptSHA256 string
	State        string
}

type existingOperationFinalBackupDigestPayload struct {
	OperationID       string
	Target            setupOperationTarget
	ManifestSHA256    string
	LiveIdentitySHA256 string
	PublishedReceipt  string
	ActivationBaselineSHA256 string
	PreviousReleasePath string
	DatabasePath      string
	UserVersion       uint64
	BackupName        string
	BackupSizeBytes   uint64
	BackupSHA256      string
	CreatedAt         time.Time
}

const existingOperationFinalBackupScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
name="${2:-}"
baseline_sha="${3:-}"
previous_path="${4:-}"
previous_version="${5:-}"
previous_binary_sha="${6:-}"
unit_sha="${7:-}"
config_sha="${8:-}"
database_path="${9:-}"
expected_user_version="${10:-}"
enabled_state_expected="${11:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$name" =~ ^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\\.sqlite$ ]] || exit 21
[[ "$baseline_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
[[ "$previous_path" == /opt/euryphos/releases/* && "$previous_path" != *'/../'* ]] || exit 23
[[ "$previous_version" =~ ^[A-Za-z0-9][A-Za-z0-9._+:-]{0,127}$ ]] || exit 24
[[ "$previous_binary_sha" =~ ^[a-f0-9]{64}$ ]] || exit 25
[[ "$unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 26
[[ "$config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 27
[[ "$database_path" == /var/lib/euryphos/* && "$database_path" != *'/../'* && "$database_path" != *"'"* && "$database_path" != *$'\\n'* ]] || exit 28
[[ "$expected_user_version" =~ ^[0-9]{1,9}$ ]] || exit 29
[[ "$enabled_state_expected" == enabled || "$enabled_state_expected" == disabled ]] || exit 30

install_root='/opt/euryphos'
release_root='/opt/euryphos/releases'
current_link='/opt/euryphos/current'
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
data_root='/var/lib/euryphos'
backup_dir="$data_root/backups"
final="$backup_dir/$name"

[[ -L "$current_link" ]] || exit 31
current_target="$(readlink -f -- "$current_link" 2>/dev/null || true)"
[[ "$current_target" == "$previous_path" ]] || exit 32
[[ -d "$previous_path" && ! -L "$previous_path" ]] || exit 33
[[ "$(cat -- "$previous_path/VERSION")" == "$previous_version" ]] || exit 34
[[ "$(sha256sum -- "$previous_path/euryphos-server" | awk '{print $1}')" == "$previous_binary_sha" ]] || exit 35

[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 36
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == 'root:root:644:1' ]] || exit 37
[[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$unit_sha" ]] || exit 38
[[ -f "$config_file" && ! -L "$config_file" ]] || exit 39
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 40
[[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$config_sha" ]] || exit 41

load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
enabled_state="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
[[ "$load_state" == loaded && "$active_state" == inactive && "$main_pid" == 0 ]] || exit 42
[[ "$enabled_state" == "$enabled_state_expected" ]] || exit 43

db_path="$database_path"
[[ -d "$data_root" && ! -L "$data_root" ]] || exit 44
[[ -d "$backup_dir" && ! -L "$backup_dir" ]] || exit 45
[[ "$(stat -c '%U:%G:%a' -- "$backup_dir" 2>/dev/null || true)" == 'euryphos:euryphos:700' ]] || exit 46
[[ -f "$db_path" && ! -L "$db_path" && -s "$db_path" ]] || exit 47
[[ "$(readlink -f -- "$db_path" 2>/dev/null || true)" == "$db_path" ]] || exit 48
[[ "$(stat -c '%U:%G:%h' -- "$db_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 49
db_mode="$(stat -c '%a' -- "$db_path")"
[[ "$db_mode" == 600 || "$db_mode" == 640 ]] || exit 50
db_size="$(stat -c '%s' -- "$db_path")"
[[ "$db_size" =~ ^[1-9][0-9]{0,14}$ ]] || exit 51

wal_path="${db_path}-wal"
wal_size=0
if [[ -e "$wal_path" || -L "$wal_path" ]]; then
  [[ -f "$wal_path" && ! -L "$wal_path" ]] || exit 52
  [[ "$(stat -c '%U:%G:%h' -- "$wal_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 53
  wal_size="$(stat -c '%s' -- "$wal_path")"
  [[ "$wal_size" =~ ^[0-9]{1,14}$ && "$wal_size" -le 17179869184 ]] || exit 54
fi
shm_path="${db_path}-shm"
if [[ -e "$shm_path" || -L "$shm_path" ]]; then
  [[ -f "$shm_path" && ! -L "$shm_path" ]] || exit 55
  [[ "$(stat -c '%U:%G:%h' -- "$shm_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 56
  [[ "$(stat -c '%s' -- "$shm_path")" =~ ^[0-9]{1,9}$ ]] || exit 57
fi

command -v sqlite3 >/dev/null 2>&1 || exit 58
command -v timeout >/dev/null 2>&1 || exit 59
quick="$(timeout -k 5 600 sqlite3 -readonly "$db_path" 'PRAGMA quick_check;' 2>/dev/null)" || exit 60
[[ "$quick" == ok ]] || exit 61
foreign_keys="$(timeout -k 5 600 sqlite3 -readonly "$db_path" 'PRAGMA foreign_key_check;' 2>/dev/null)" || exit 62
[[ -z "$foreign_keys" ]] || exit 63
user_version="$(timeout -k 5 30 sqlite3 -readonly "$db_path" 'PRAGMA user_version;' 2>/dev/null)" || exit 64
[[ "$user_version" == "$expected_user_version" ]] || exit 65
required_tables="$(timeout -k 5 30 sqlite3 -readonly "$db_path" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || exit 66
[[ "$required_tables" == 4 ]] || exit 67
active_admins="$(timeout -k 5 30 sqlite3 -readonly "$db_path" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || exit 68
[[ "$active_admins" =~ ^[0-9]+$ && "$active_admins" -ge 1 ]] || exit 69
primary_admins="$(timeout -k 5 30 sqlite3 -readonly "$db_path" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || exit 70
[[ "$primary_admins" == 1 ]] || exit 71

verify_backup() {
  local file quick foreign_keys version tables admins primary size
  [[ -f "$file" && ! -L "$file" && -s "$file" ]] || return 1
  [[ "$(stat -c '%U:%G:%a:%h' -- "$file" 2>/dev/null || true)" == 'root:euryphos:640:1' ]] || return 1
  quick="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA quick_check;' 2>/dev/null)" || return 1
  [[ "$quick" == ok ]] || return 1
  foreign_keys="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA foreign_key_check;' 2>/dev/null)" || return 1
  [[ -z "$foreign_keys" ]] || return 1
  version="$(timeout -k 5 30 sqlite3 -readonly "$file" 'PRAGMA user_version;' 2>/dev/null)" || return 1
  [[ "$version" == "$expected_user_version" ]] || return 1
  tables="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || return 1
  [[ "$tables" == 4 ]] || return 1
  admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$admins" =~ ^[0-9]+$ && "$admins" -ge 1 ]] || return 1
  primary="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$primary" == 1 ]] || return 1
  size="$(stat -c '%s' -- "$file")"
  [[ "$size" =~ ^[1-9][0-9]{0,14}$ ]] || return 1
  return 0
}

if [[ -e "$final" || -L "$final" ]]; then
  verify_backup "$final" || exit 72
  state=existing
else
  available_kb="$(df -Pk -- "$backup_dir" | awk 'NR == 2 {print $4}')"
  [[ "$available_kb" =~ ^[0-9]+$ ]] || exit 73
  source_bytes=$((db_size + wal_size))
  available_bytes=$((available_kb * 1024))
  headroom=$((source_bytes / 10))
  (( headroom >= 67108864 )) || headroom=67108864
  required_bytes=$((source_bytes + headroom))
  (( available_bytes > required_bytes )) || exit 74
  temporary="$backup_dir/.$name.tmp.$$"
  [[ ! -e "$temporary" && ! -L "$temporary" ]] || exit 75
  cleanup() { rm -f -- "$temporary"; }
  trap cleanup EXIT
  timeout -k 5 600 sqlite3 -readonly "$db_path" ".backup '$temporary'" || exit 76
  chown root:euryphos -- "$temporary"
  chmod 0640 -- "$temporary"
  verify_backup "$temporary" || exit 77
  ln -- "$temporary" "$final" || {
    [[ -e "$final" || -L "$final" ]] || exit 78
    verify_backup "$final" || exit 79
  }
  rm -f -- "$temporary"
  trap - EXIT
  sync -f "$final"
  sync -f "$backup_dir"
  verify_backup "$final" || exit 80
  state=created
fi

size="$(stat -c '%s' -- "$final")"
checksum="$(sha256sum -- "$final" | awk '{print $1}')"
[[ "$size" =~ ^[1-9][0-9]{0,14}$ && "$checksum" =~ ^[a-f0-9]{64}$ ]] || exit 81
printf '__EURYPHOS_FINAL_BACKUP_STATE__=%s\n' "$state"
printf '__EURYPHOS_FINAL_BACKUP_NAME__=%s\n' "$name"
printf '__EURYPHOS_FINAL_BACKUP_PATH__=%s\n' "$final"
printf '__EURYPHOS_FINAL_BACKUP_SIZE__=%s\n' "$size"
printf '__EURYPHOS_FINAL_BACKUP_SHA256__=%s\n' "$checksum"
printf '__EURYPHOS_FINAL_BACKUP_USER_VERSION__=%s\n' "$user_version"
`

const existingOperationFinalBackupInspectScript = `set -euo pipefail
umask 077
name="${1:-}"
expected_user_version="${2:-}"
[[ "$name" =~ ^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\\.sqlite$ ]] || exit 20
[[ "$expected_user_version" =~ ^[0-9]{1,9}$ ]] || exit 21
data_root='/var/lib/euryphos'
backup_dir="$data_root/backups"
file="$backup_dir/$name"
[[ -d "$data_root" && ! -L "$data_root" ]] || exit 22
[[ -d "$backup_dir" && ! -L "$backup_dir" ]] || exit 23
[[ "$(stat -c '%U:%G:%a' -- "$backup_dir" 2>/dev/null || true)" == 'euryphos:euryphos:700' ]] || exit 24
if [[ ! -e "$file" && ! -L "$file" ]]; then
  printf '__EURYPHOS_FINAL_BACKUP_INSPECT_STATE__=missing\\n'
  exit 0
fi
[[ -f "$file" && ! -L "$file" && -s "$file" ]] || exit 25
[[ "$(stat -c '%U:%G:%a:%h' -- "$file" 2>/dev/null || true)" == 'root:euryphos:640:1' ]] || exit 26
command -v sqlite3 >/dev/null 2>&1 || exit 27
command -v timeout >/dev/null 2>&1 || exit 28
quick="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA quick_check;' 2>/dev/null)" || exit 29
[[ "$quick" == ok ]] || exit 30
foreign_keys="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA foreign_key_check;' 2>/dev/null)" || exit 31
[[ -z "$foreign_keys" ]] || exit 32
user_version="$(timeout -k 5 30 sqlite3 -readonly "$file" 'PRAGMA user_version;' 2>/dev/null)" || exit 33
[[ "$user_version" == "$expected_user_version" ]] || exit 34
tables="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || exit 35
[[ "$tables" == 4 ]] || exit 36
active_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || exit 37
[[ "$active_admins" =~ ^[0-9]+$ && "$active_admins" -ge 1 ]] || exit 38
primary_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || exit 39
[[ "$primary_admins" == 1 ]] || exit 40
size="$(stat -c '%s' -- "$file")"
checksum="$(sha256sum -- "$file" | awk '{print $1}')"
[[ "$size" =~ ^[1-9][0-9]{0,14}$ && "$checksum" =~ ^[a-f0-9]{64}$ ]] || exit 41
printf '__EURYPHOS_FINAL_BACKUP_INSPECT_STATE__=present\\n'
printf '__EURYPHOS_BACKUP_NAME__=%s\\n' "$name"
printf '__EURYPHOS_BACKUP_SIZE__=%s\\n' "$size"
printf '__EURYPHOS_BACKUP_SHA256__=%s\\n' "$checksum"
`

// existingOperationFinalBackupInspectCommand builds the remote command that inspects the final rollback backup.
func existingOperationFinalBackupInspectCommand(operation setupOperation, useSudo bool) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil ||
		record.ActivationBaseline == nil || !existingBackupNamePattern.MatchString(record.FinalRollbackBackupName) {
		return "", errors.New("final rollback snapshot filename or activation baseline is unavailable")
	}
	args := []string{record.FinalRollbackBackupName,strconv.FormatUint(record.ActivationBaseline.SQLiteUserVersion,10)}
	quoted := make([]string,len(args))
	for i,value := range args { quoted[i]=existingOperationShellQuote(value) }
	prefix := ""
	if useSudo { prefix="sudo -n " }
	return prefix+"bash -s -- "+strings.Join(quoted," ")+" <<'EURYPHOS_FINAL_BACKUP_INSPECT'\\n"+
		existingOperationFinalBackupInspectScript+"\\nEURYPHOS_FINAL_BACKUP_INSPECT",nil
}

type existingOperationFinalBackupInspection struct {
	State string
	Metadata existingBackupMetadata
}

// inspectRemoteExistingOperationFinalBackup inspects the final rollback backup on the remote target.
func inspectRemoteExistingOperationFinalBackup(
	client *ssh.Client,
	operation setupOperation,
	useSudo bool,
) (existingOperationFinalBackupInspection, error) {
	var result existingOperationFinalBackupInspection
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil || record.ActivationBaseline == nil ||
		!existingBackupNamePattern.MatchString(record.FinalRollbackBackupName) {
		return result, errors.New("final rollback snapshot inspection has no deterministic operation filename")
	}
	args := []string{record.FinalRollbackBackupName,strconv.FormatUint(record.ActivationBaseline.SQLiteUserVersion,10)}
	quoted := make([]string,len(args))
	for i,value := range args { quoted[i]=existingOperationShellQuote(value) }
	prefix := ""
	if useSudo { prefix="sudo -n " }
	command := prefix+"bash -s -- "+strings.Join(quoted," ")+" <<'EURYPHOS_FINAL_BACKUP_INSPECT'\\n"+
		existingOperationFinalBackupInspectScript+"\\nEURYPHOS_FINAL_BACKUP_INSPECT"
	output,err:=remoteOutputWithTimeout(client,command,existingBackupTimeout,existingBackupOutputLimit)
	if err!=nil{return result,fmt.Errorf("inspect final SQLite rollback snapshot: %w",err)}
	for _,line:=range strings.Split(strings.TrimSpace(output),"\\n"){
		if strings.HasPrefix(line,"__EURYPHOS_FINAL_BACKUP_INSPECT_STATE__="){
			result.State=strings.TrimPrefix(line,"__EURYPHOS_FINAL_BACKUP_INSPECT_STATE__=")
			break
		}
	}
	switch result.State {
	case "missing":
		return result,nil
	case "present":
		metadata,parseErr:=parseExistingBackupOutput(output,record.FinalRollbackBackupName)
		if parseErr!=nil{return result,parseErr}
		result.Metadata=metadata
		return result,nil
	default:
		return result,errors.New("final rollback snapshot inspection returned an unknown state")
	}
}

// existingOperationFinalBackupName returns the managed filename for a final rollback backup.
func existingOperationFinalBackupName(operation setupOperation, at time.Time) (string, error) {
	if !setupPlanIDPattern.MatchString(operation.ID) || at.IsZero() {
		return "", errors.New("final recovery snapshot identity or timestamp is invalid")
	}
	name := "euryphos-backup-" + at.UTC().Format("20060102T150405Z") + "-" + operation.ID[8:16] + ".sqlite"
	if !existingBackupNamePattern.MatchString(name) {
		return "", errors.New("could not derive a safe final rollback snapshot name")
	}
	return name, nil
}

// existingOperationShellQuote quotes one value for use in a remote shell command.
func existingOperationShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// existingOperationFinalBackupCommand builds the remote command that creates the final rollback backup.
func existingOperationFinalBackupCommand(operation setupOperation, name string, useSudo bool) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		record.ActivationBaseline == nil || record.ActivationBaseline.Digest == "" ||
		!successfulExistingOperationStep(operation, "activation_preflight") ||
		!existingBackupNamePattern.MatchString(name) {
		return "", errors.New("a verified read-only activation baseline is required before final rollback snapshot capture")
	}
	baseline := record.ActivationBaseline
	if err := validateExistingOperationActivationBaseline(operation, *baseline); err != nil {
		return "", fmt.Errorf("validate activation baseline before final recovery snapshot: %w", err)
	}
	args := []string{
		operation.ID, name, baseline.Digest,
		baseline.PreviousReleasePath, baseline.PreviousReleaseVersion, baseline.PreviousBinarySHA256,
		baseline.ServiceUnitSHA256, baseline.ConfigSHA256, baseline.DatabasePath,
		strconv.FormatUint(baseline.SQLiteUserVersion, 10), baseline.ServiceEnabledState,
	}
	quoted := make([]string, len(args))
	for i, value := range args {
		quoted[i] = existingOperationShellQuote(value)
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(quoted, " ") + " <<'EURYPHOS_FINAL_ROLLBACK_BACKUP'\n" +
		existingOperationFinalBackupScript + "\nEURYPHOS_FINAL_ROLLBACK_BACKUP", nil
}

// parseExistingOperationFinalBackupOutput parses and validates the final rollback backup result.
func parseExistingOperationFinalBackupOutput(
	output string,
	operation setupOperation,
	expectedName string,
	createdAt time.Time,
) (existingOperationFinalBackupReceipt, error) {
	var result existingOperationFinalBackupReceipt
	if len(output) == 0 || len(output) > existingOperationFinalBackupOutput {
		return result, errors.New("final rollback snapshot response is empty or exceeds its output bound")
	}
	fields := make(map[string]string, 8)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_FINAL_BACKUP_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return result, errors.New("final rollback snapshot response contains duplicate fields")
		}
		fields[parts[0]] = parts[1]
	}
	value := func(name string) (string, error) {
		v, ok := fields["__EURYPHOS_FINAL_BACKUP_"+name+"__"]
		if !ok || len(v) > 1024 {
			return "", fmt.Errorf("final rollback snapshot response is missing %s", name)
		}
		return v, nil
	}
	var err error
	if result.State, err = value("STATE"); err != nil { return result, err }
	if result.State != "created" && result.State != "existing" {
		return result, errors.New("final rollback snapshot did not return a confirmed state")
	}
	if result.Name, err = value("NAME"); err != nil { return result, err }
	if result.Name != expectedName || !existingBackupNamePattern.MatchString(result.Name) {
		return result, errors.New("final rollback snapshot name differs from its deterministic operation binding")
	}
	if result.Path, err = value("PATH"); err != nil { return result, err }
	if result.Path != "/var/lib/euryphos/backups/"+expectedName {
		return result, errors.New("final rollback snapshot path is outside the protected backup directory")
	}
	size, err := value("SIZE"); if err != nil { return result, err }
	if result.SizeBytes, err = strconv.ParseUint(size, 10, 64); err != nil ||
		result.SizeBytes == 0 || result.SizeBytes > uint64(existingOperationOffHostMaxBytes) {
		return result, errors.New("final rollback snapshot size is invalid")
	}
	if result.SHA256, err = value("SHA256"); err != nil { return result, err }
	if !setupPlanDigestPattern.MatchString(result.SHA256) {
		return result, errors.New("final rollback snapshot SHA-256 is invalid")
	}
	version, err := value("USER_VERSION"); if err != nil { return result, err }
	if result.UserVersion, err = strconv.ParseUint(version, 10, 32); err != nil ||
		operation.ExistingOperation == nil || operation.ExistingOperation.ActivationBaseline == nil ||
		result.UserVersion != operation.ExistingOperation.ActivationBaseline.SQLiteUserVersion {
		return result, errors.New("final rollback snapshot SQLite schema version differs from the activation baseline")
	}
	if createdAt.IsZero() {
		return result, errors.New("final rollback snapshot timestamp is missing")
	}
	result.CreatedAt = createdAt.UTC()
	return result, nil
}

// calculateExistingOperationFinalBackupReceiptDigest calculates the digest of the final rollback backup receipt.
func calculateExistingOperationFinalBackupReceiptDigest(
	operation setupOperation,
	receipt existingOperationFinalBackupReceipt,
) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil ||
		record.ActivationBaseline == nil ||
		!setupPlanDigestPattern.MatchString(record.ActivationBaseline.Digest) ||
		!existingBackupNamePattern.MatchString(receipt.Name) ||
		receipt.Path != "/var/lib/euryphos/backups/"+receipt.Name ||
		receipt.SizeBytes == 0 || !setupPlanDigestPattern.MatchString(receipt.SHA256) ||
		receipt.UserVersion != record.ActivationBaseline.SQLiteUserVersion ||
		receipt.CreatedAt.IsZero() {
		return "", errors.New("final rollback snapshot receipt is missing baseline, path, schema or hash binding")
	}
	payload := existingOperationFinalBackupDigestPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		PublishedReceipt: record.PublishedReceiptSHA256,
		ActivationBaselineSHA256: record.ActivationBaseline.Digest,
		PreviousReleasePath: record.ActivationBaseline.PreviousReleasePath,
		DatabasePath: record.ActivationBaseline.DatabasePath,
		UserVersion: receipt.UserVersion,
		BackupName: receipt.Name,
		BackupSizeBytes: receipt.SizeBytes,
		BackupSHA256: receipt.SHA256,
		CreatedAt: receipt.CreatedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode final rollback snapshot receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationFinalBackup records the verified final rollback backup receipt.
func recordExistingOperationFinalBackup(
	operation *setupOperation,
	receipt existingOperationFinalBackupReceipt,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.FinalRollbackBackupAt != nil ||
		now.IsZero() || receipt.CreatedAt.IsZero() || receipt.CreatedAt.After(now) ||
		!receipt.CreatedAt.After(operation.ExistingOperation.ActivationBaseline.CapturedAt) {
		return errors.New("approved operation is not ready to record a final stopped-service recovery snapshot")
	}
	digest, err := calculateExistingOperationFinalBackupReceiptDigest(*operation, receipt)
	if err != nil { return err }
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("final rollback snapshot receipt fingerprint does not match its contents")
	}
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "final_recovery_snapshot" { continue }
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("final recovery snapshot journal step is missing, duplicated or not running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.CreatedAt
		operation.Steps[i].Detail = "A point-in-time SQLite recovery snapshot was created after the service was confirmed inactive. Integrity, foreign-key, schema and primary-admin checks passed. The snapshot must still be verified off-host before activation."
	}
	if !found { return errors.New("final recovery snapshot journal step is missing") }
	createdAt := receipt.CreatedAt.UTC()
	operation.ExistingOperation.FinalRollbackBackupAt = &createdAt
	operation.ExistingOperation.FinalRollbackBackupName = receipt.Name
	operation.ExistingOperation.FinalRollbackBackupSizeBytes = receipt.SizeBytes
	operation.ExistingOperation.FinalRollbackBackupSHA256 = receipt.SHA256
	operation.ExistingOperation.FinalRollbackBackupReceiptSHA256 = digest
	operation.ExistingOperation.FinalRollbackBackupBaselineSHA256 = operation.ExistingOperation.ActivationBaseline.Digest
	operation.Steps = append(operation.Steps, setupOperationStep{
		Name:"final_recovery_offhost_verification",Status:"pending",
		Detail:"Reselect the exact final rollback snapshot copied off-host and verify its size and SHA-256 before activation can be considered.",
	})
	operation.Events = appendSetupOperationEvent(operation.Events, createdAt,
		"Created final stopped-service SQLite rollback snapshot "+receipt.Name+"; the service was already inactive and no service state was changed.")
	return validateSetupOperation(*operation)
}

// createRemoteExistingOperationFinalBackup creates and verifies the final rollback backup remotely.
func createRemoteExistingOperationFinalBackup(
	client *ssh.Client,
	operation setupOperation,
	name string,
	useSudo bool,
) (existingOperationFinalBackupReceipt, error) {
	command, err := existingOperationFinalBackupCommand(operation,name,useSudo)
	if err != nil { return existingOperationFinalBackupReceipt{}, err }
	output, err := remoteOutputWithTimeout(client,command,existingOperationFinalBackupTimeout,existingOperationFinalBackupOutput)
	if err != nil { return existingOperationFinalBackupReceipt{}, fmt.Errorf("create final stopped-service SQLite rollback snapshot: %w",err) }
	return parseExistingOperationFinalBackupOutput(output,operation,name,time.Now().UTC())
}

// newFinalRollbackOffHostOperation creates a new off-host final rollback operation.
func newFinalRollbackOffHostOperation(operation setupOperation) (setupOperation,error) {
	if operation.ExistingOperation==nil || operation.ExistingOperation.FinalRollbackBackupAt==nil ||
		operation.ExistingOperation.FinalRollbackBackupName=="" ||
		operation.ExistingOperation.FinalRollbackBackupSHA256=="" {
		return setupOperation{},errors.New("final rollback snapshot is not saved")
	}
	copy := operation
	copy.BackupName = operation.ExistingOperation.FinalRollbackBackupName
	copy.BackupSizeBytes = operation.ExistingOperation.FinalRollbackBackupSizeBytes
	copy.BackupSHA256 = operation.ExistingOperation.FinalRollbackBackupSHA256
	copy.OffHostSizeBytes = copy.BackupSizeBytes
	copy.OffHostSHA256 = copy.BackupSHA256
	copy.OffHostDestination = operation.OffHostDestination
	return copy,nil
}
