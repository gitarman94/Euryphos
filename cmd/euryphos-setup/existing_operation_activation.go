package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationActivationInspectTimeout = 5 * time.Minute
	existingOperationActivationOutputMax      = 12 << 10
)

type existingOperationActivationBaseline struct {
	CapturedAt            time.Time `json:"captured_at"`
	TargetReleasePath     string    `json:"target_release_path"`
	TargetReleaseVersion  string    `json:"target_release_version"`
	TargetReleaseManifest string    `json:"target_release_manifest_sha256"`
	PreviousReleasePath   string    `json:"previous_release_path"`
	PreviousReleaseVersion string   `json:"previous_release_version"`
	PreviousBinarySize    uint64    `json:"previous_binary_size_bytes"`
	PreviousBinarySHA256  string    `json:"previous_binary_sha256"`
	ServiceLoadState      string    `json:"service_load_state"`
	ServiceActiveState    string    `json:"service_active_state"`
	ServiceEnabledState   string    `json:"service_enabled_state"`
	ServiceMainPID        uint64    `json:"service_main_pid"`
	ServiceUnitSHA256     string    `json:"service_unit_sha256"`
	ConfigSHA256          string    `json:"config_sha256"`
	DatabasePath           string    `json:"database_path"`
	DatabaseSizeBytes      uint64    `json:"database_size_bytes"`
	DatabaseSHA256         string    `json:"database_sha256"`
	DatabaseWALSizeBytes   uint64    `json:"database_wal_size_bytes,omitempty"`
	DatabaseWALSHA256      string    `json:"database_wal_sha256,omitempty"`
	DatabaseSHMSizeBytes   uint64    `json:"database_shm_size_bytes,omitempty"`
	DatabaseSHMSHA256      string    `json:"database_shm_sha256,omitempty"`
	SQLiteUserVersion      uint64    `json:"sqlite_user_version"`
	PreflightSHA256        string    `json:"preflight_sha256"`
	PreflightAt            time.Time `json:"preflight_at"`
	Digest                 string    `json:"digest"`
}

type existingOperationActivationInspection struct {
	TargetReleasePath       string
	TargetReleaseVersion    string
	TargetReleaseManifest   string
	PreviousReleasePath     string
	PreviousReleaseVersion  string
	PreviousBinarySize     uint64
	PreviousBinarySHA256   string
	ServiceLoadState       string
	ServiceActiveState     string
	ServiceEnabledState    string
	ServiceMainPID         uint64
	ServiceUnitSHA256      string
	ConfigSHA256           string
	DatabasePath           string
	DatabaseSizeBytes      uint64
	DatabaseSHA256         string
	DatabaseWALSizeBytes   uint64
	DatabaseWALSHA256      string
	DatabaseSHMSizeBytes   uint64
	DatabaseSHMSHA256      string
	SQLiteUserVersion      uint64
}

type existingOperationActivationDigestPayload struct {
	OperationID            string
	Target                 setupOperationTarget
	ManifestSHA256         string
	LiveIdentitySHA256     string
	PublishedReceiptSHA256 string
	PublishedReleasePath   string
	PublishedManifestSHA   string
	PreviousReleasePath    string
	PreviousReleaseVersion string
	PreviousBinarySize     uint64
	PreviousBinarySHA256   string
	ServiceLoadState       string
	ServiceActiveState     string
	ServiceEnabledState    string
	ServiceMainPID         uint64
	ServiceUnitSHA256      string
	ConfigSHA256           string
	DatabasePath           string
	DatabaseSizeBytes      uint64
	DatabaseSHA256         string
	DatabaseWALSizeBytes   uint64
	DatabaseWALSHA256      string
	DatabaseSHMSizeBytes   uint64
	DatabaseSHMSHA256      string
	SQLiteUserVersion      uint64
	PreflightSHA256        string
	PreflightAt            time.Time
	CapturedAt             time.Time
}

const existingOperationActivationInspectScript = `set -euo pipefail
umask 077
expected_operation="${1:-}"
expected_release_dir="${2:-}"
expected_release_version="${3:-}"
expected_release_manifest="${4:-}"
[[ "$expected_operation" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$expected_release_dir" =~ ^[A-Za-z0-9._-]{1,120}-[a-f0-9]{12}$ ]] || exit 21
[[ "$expected_release_version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || exit 22
[[ "$expected_release_manifest" =~ ^[a-f0-9]{64}$ ]] || exit 23

install_root='/opt/euryphos'
release_root='/opt/euryphos/releases'
current_link='/opt/euryphos/current'
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
data_root='/var/lib/euryphos'

[[ -d /opt && ! -L /opt ]] || exit 24
[[ -d "$install_root" && ! -L "$install_root" ]] || exit 25
[[ -d "$release_root" && ! -L "$release_root" ]] || exit 26
[[ "$(stat -c '%U:%G:%a' -- "$install_root" 2>/dev/null || true)" == 'root:root:755' ]] || exit 27
[[ "$(stat -c '%U:%G:%a' -- "$release_root" 2>/dev/null || true)" == 'root:root:755' ]] || exit 28
[[ -L "$current_link" ]] || exit 29
previous_release="$(readlink -f -- "$current_link" 2>/dev/null || true)"
[[ "$previous_release" == "$release_root/"* && -d "$previous_release" && ! -L "$previous_release" ]] || exit 30
[[ "$previous_release" != "$release_root/$expected_release_dir" ]] || exit 31
[[ -d "$previous_release" && "$(stat -c '%U:%G:%a' -- "$previous_release" 2>/dev/null || true)" == 'root:root:755' ]] || exit 32

shopt -s nullglob dotglob
release_entries=("$previous_release"/*)
[[ "${#release_entries[@]}" -eq 4 ]] || exit 33
for entry in "${release_entries[@]}"; do
  name="${entry##*/}"
  case "$name" in euryphos-server|euryphos.service|LICENSE|VERSION) ;; *) exit 34 ;; esac
  [[ -f "$entry" && ! -L "$entry" ]] || exit 35
  [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == 'root:root:1' ]] || exit 36
done
[[ "$(stat -c '%a' -- "$previous_release/euryphos-server")" == '755' ]] || exit 37
for name in euryphos.service LICENSE VERSION; do
  [[ "$(stat -c '%a' -- "$previous_release/$name")" == '644' ]] || exit 38
done
previous_version="$(cat -- "$previous_release/VERSION")"
[[ "$previous_version" =~ ^[A-Za-z0-9][A-Za-z0-9._+:-]{0,127}$ ]] || exit 39
previous_binary_size="$(stat -c '%s' -- "$previous_release/euryphos-server")"
[[ "$previous_binary_size" =~ ^[1-9][0-9]{0,8}$ && "$previous_binary_size" -le 268435456 ]] || exit 40
previous_binary_sha="$(sha256sum -- "$previous_release/euryphos-server" | awk '{print $1}')"
[[ "$previous_binary_sha" =~ ^[a-f0-9]{64}$ ]] || exit 41

[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 42
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == 'root:root:644:1' ]] || exit 43
grep -Fxq 'User=euryphos' "$unit_file" || exit 44
grep -Fxq 'Group=euryphos' "$unit_file" || exit 45
grep -Fxq 'EnvironmentFile=/etc/euryphos/euryphos.env' "$unit_file" || exit 46
grep -Fxq 'ExecStart=/opt/euryphos/current/euryphos-server' "$unit_file" || exit 47
unit_sha="$(sha256sum -- "$unit_file" | awk '{print $1}')"
[[ "$unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 48

[[ -f "$config_file" && ! -L "$config_file" ]] || exit 49
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 50
config_sha="$(sha256sum -- "$config_file" | awk '{print $1}')"
[[ "$config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 51
db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" {value=substr($0,index($0,"=")+1)} END {print value}' "$config_file")"
db_path="${db_path#\"}"
db_path="${db_path%\"}"
db_path="${db_path:-${data_root}/euryphos.db}"
[[ "$db_path" == "$data_root/"* && "$db_path" != *"'"* && "$db_path" != *$'\n'* ]] || exit 52
[[ -d "$data_root" && ! -L "$data_root" ]] || exit 53
[[ -f "$db_path" && ! -L "$db_path" ]] || exit 54
[[ "$(stat -c '%U:%G:%h' -- "$db_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 55
db_mode="$(stat -c '%a' -- "$db_path")"
[[ "$db_mode" == '600' || "$db_mode" == '640' ]] || exit 56
db_size="$(stat -c '%s' -- "$db_path")"
[[ "$db_size" =~ ^[1-9][0-9]{0,14}$ ]] || exit 57
db_sha="$(sha256sum -- "$db_path" | awk '{print $1}')"
[[ "$db_sha" =~ ^[a-f0-9]{64}$ ]] || exit 58

wal_path="${db_path}-wal"
shm_path="${db_path}-shm"
wal_size=0
wal_sha=''
shm_size=0
shm_sha=''
if [[ -e "$wal_path" || -L "$wal_path" ]]; then
  [[ -f "$wal_path" && ! -L "$wal_path" ]] || exit 59
  [[ "$(stat -c '%U:%G:%h' -- "$wal_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 60
  wal_size="$(stat -c '%s' -- "$wal_path")"
  [[ "$wal_size" =~ ^[0-9]{1,14}$ && "$wal_size" -le 17179869184 ]] || exit 61
  wal_sha="$(sha256sum -- "$wal_path" | awk '{print $1}')"
fi
if [[ -e "$shm_path" || -L "$shm_path" ]]; then
  [[ -f "$shm_path" && ! -L "$shm_path" ]] || exit 62
  [[ "$(stat -c '%U:%G:%h' -- "$shm_path" 2>/dev/null || true)" == 'euryphos:euryphos:1' ]] || exit 63
  shm_size="$(stat -c '%s' -- "$shm_path")"
  [[ "$shm_size" =~ ^[0-9]{1,9}$ && "$shm_size" -le 268435456 ]] || exit 64
  shm_sha="$(sha256sum -- "$shm_path" | awk '{print $1}')"
fi

command -v sqlite3 >/dev/null 2>&1 || exit 65
command -v timeout >/dev/null 2>&1 || exit 66
quick="$(timeout -k 5 240 sqlite3 -readonly "$db_path" 'PRAGMA quick_check;' 2>/dev/null)" || exit 67
[[ "$quick" == 'ok' ]] || exit 68
foreign_keys="$(timeout -k 5 240 sqlite3 -readonly "$db_path" 'PRAGMA foreign_key_check;' 2>/dev/null)" || exit 69
[[ -z "$foreign_keys" ]] || exit 70
user_version="$(timeout -k 5 30 sqlite3 -readonly "$db_path" 'PRAGMA user_version;' 2>/dev/null)" || exit 71
[[ "$user_version" =~ ^[0-9]{1,9}$ ]] || exit 72
required_tables="$(timeout -k 5 30 sqlite3 -readonly "$db_path" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('users','devices','audit_log');" 2>/dev/null)" || exit 73
[[ "$required_tables" == '3' ]] || exit 74

load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
enabled_state="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
[[ "$load_state" == 'loaded' ]] || exit 75
[[ "$active_state" == 'active' || "$active_state" == 'inactive' ]] || exit 76
[[ "$enabled_state" == 'enabled' || "$enabled_state" == 'disabled' ]] || exit 77
[[ "$main_pid" =~ ^[0-9]{1,10}$ ]] || exit 78
if [[ "$active_state" == 'active' ]]; then
  [[ "$main_pid" -gt 0 && -e "/proc/$main_pid/exe" ]] || exit 79
  process_exe="$(readlink -f -- "/proc/$main_pid/exe" 2>/dev/null || true)"
  [[ "$process_exe" == "$previous_release/euryphos-server" ]] || exit 80
else
  [[ "$main_pid" == '0' ]] || exit 81
fi

printf '__EURYPHOS_ACTIVATION_PREVIOUS_PATH__=%s\n' "$previous_release"
printf '__EURYPHOS_ACTIVATION_PREVIOUS_VERSION__=%s\n' "$previous_version"
printf '__EURYPHOS_ACTIVATION_PREVIOUS_BINARY_SIZE__=%s\n' "$previous_binary_size"
printf '__EURYPHOS_ACTIVATION_PREVIOUS_BINARY_SHA256__=%s\n' "$previous_binary_sha"
printf '__EURYPHOS_ACTIVATION_SERVICE_LOAD__=%s\n' "$load_state"
printf '__EURYPHOS_ACTIVATION_SERVICE_ACTIVE__=%s\n' "$active_state"
printf '__EURYPHOS_ACTIVATION_SERVICE_ENABLED__=%s\n' "$enabled_state"
printf '__EURYPHOS_ACTIVATION_SERVICE_PID__=%s\n' "$main_pid"
printf '__EURYPHOS_ACTIVATION_UNIT_SHA256__=%s\n' "$unit_sha"
printf '__EURYPHOS_ACTIVATION_CONFIG_SHA256__=%s\n' "$config_sha"
printf '__EURYPHOS_ACTIVATION_DB_PATH__=%s\n' "$db_path"
printf '__EURYPHOS_ACTIVATION_DB_SIZE__=%s\n' "$db_size"
printf '__EURYPHOS_ACTIVATION_DB_SHA256__=%s\n' "$db_sha"
printf '__EURYPHOS_ACTIVATION_WAL_SIZE__=%s\n' "$wal_size"
printf '__EURYPHOS_ACTIVATION_WAL_SHA256__=%s\n' "$wal_sha"
printf '__EURYPHOS_ACTIVATION_SHM_SIZE__=%s\n' "$shm_size"
printf '__EURYPHOS_ACTIVATION_SHM_SHA256__=%s\n' "$shm_sha"
printf '__EURYPHOS_ACTIVATION_SQLITE_USER_VERSION__=%s\n' "$user_version"
printf '__EURYPHOS_ACTIVATION_TARGET_RELEASE_PATH__=%s\n' "$release_root/$expected_release_dir"
printf '__EURYPHOS_ACTIVATION_TARGET_RELEASE_VERSION__=%s\n' "$expected_release_version"
printf '__EURYPHOS_ACTIVATION_TARGET_RELEASE_MANIFEST__=%s\n' "$expected_release_manifest"
`

// existingOperationActivationInspectCommand builds the remote command that inspects deployment activation state.
func existingOperationActivationInspectCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.PublishedAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PublishedReceiptSHA256) {
		return "", errors.New("approved inactive release is not ready for activation-state inspection")
	}
	record := operation.ExistingOperation
	args := []string{
		operation.ID,
		record.PublishedVersionDirName,
		record.PublishedVersion,
		record.PublishedManifestSHA256,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_ACTIVATION_INSPECT'\n" +
		existingOperationActivationInspectScript + "\nEURYPHOS_ACTIVATION_INSPECT", nil
}

// parseExistingOperationActivationInspection parses and validates the remote activation inspection response.
func parseExistingOperationActivationInspection(output string) (existingOperationActivationInspection, error) {
	var result existingOperationActivationInspection
	if len(output) == 0 || len(output) > existingOperationActivationOutputMax {
		return result, errors.New("activation-state inspection response is empty or exceeds its output bound")
	}
	fields := make(map[string]string, 24)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_ACTIVATION_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return result, errors.New("activation-state inspection returned duplicate fields")
		}
		fields[parts[0]] = parts[1]
	}
	value := func(name string) (string, error) {
		key := "__EURYPHOS_ACTIVATION_" + name + "__"
		v, ok := fields[key]
		if !ok || len(v) > 1024 {
			return "", fmt.Errorf("activation-state inspection is missing or has oversized %s", name)
		}
		return v, nil
	}
	var err error
	if result.PreviousReleasePath, err = value("PREVIOUS_PATH"); err != nil { return result, err }
	if result.PreviousReleaseVersion, err = value("PREVIOUS_VERSION"); err != nil { return result, err }
	binarySize, err := value("PREVIOUS_BINARY_SIZE"); if err != nil { return result, err }
	if result.PreviousBinarySize, err = strconv.ParseUint(binarySize, 10, 64); err != nil || result.PreviousBinarySize == 0 || result.PreviousBinarySize > 268435456 {
		return result, errors.New("activation-state inspection returned an invalid previous binary size")
	}
	if result.PreviousBinarySHA256, err = value("PREVIOUS_BINARY_SHA256"); err != nil { return result, err }
	if !setupPlanDigestPattern.MatchString(result.PreviousBinarySHA256) || !existingLiveVersionPattern.MatchString(result.PreviousReleaseVersion) ||
		!strings.HasPrefix(filepath.Clean(result.PreviousReleasePath), existingOperationReleaseRoot+"/") ||
		strings.Contains(result.PreviousReleasePath, "/../") {
		return result, errors.New("activation-state inspection returned an invalid previous release identity")
	}
	if result.ServiceLoadState, err = value("SERVICE_LOAD"); err != nil { return result, err }
	if result.ServiceActiveState, err = value("SERVICE_ACTIVE"); err != nil { return result, err }
	if result.ServiceEnabledState, err = value("SERVICE_ENABLED"); err != nil { return result, err }
	pid, err := value("SERVICE_PID"); if err != nil { return result, err }
	if result.ServiceMainPID, err = strconv.ParseUint(pid, 10, 32); err != nil { return result, errors.New("activation-state inspection returned an invalid service PID") }
	if result.ServiceLoadState != "loaded" ||
		(result.ServiceActiveState != "active" && result.ServiceActiveState != "inactive") ||
		(result.ServiceEnabledState != "enabled" && result.ServiceEnabledState != "disabled") ||
		(result.ServiceActiveState == "active" && result.ServiceMainPID == 0) ||
		(result.ServiceActiveState == "inactive" && result.ServiceMainPID != 0) {
		return result, errors.New("activation-state inspection returned a transitional or unsupported systemd state")
	}
	if result.ServiceUnitSHA256, err = value("UNIT_SHA256"); err != nil { return result, err }
	if result.ConfigSHA256, err = value("CONFIG_SHA256"); err != nil { return result, err }
	if !setupPlanDigestPattern.MatchString(result.ServiceUnitSHA256) || !setupPlanDigestPattern.MatchString(result.ConfigSHA256) {
		return result, errors.New("activation-state inspection returned an invalid unit or configuration checksum")
	}
	if result.DatabasePath, err = value("DB_PATH"); err != nil { return result, err }
	if !strings.HasPrefix(filepath.Clean(result.DatabasePath), "/var/lib/euryphos/") ||
		strings.Contains(result.DatabasePath, "/../") || len(result.DatabasePath) > 512 {
		return result, errors.New("activation-state inspection returned an unsafe database path")
	}
	dbSize, err := value("DB_SIZE"); if err != nil { return result, err }
	if result.DatabaseSizeBytes, err = strconv.ParseUint(dbSize, 10, 64); err != nil || result.DatabaseSizeBytes == 0 {
		return result, errors.New("activation-state inspection returned an invalid database size")
	}
	if result.DatabaseSHA256, err = value("DB_SHA256"); err != nil { return result, err }
	if !setupPlanDigestPattern.MatchString(result.DatabaseSHA256) { return result, errors.New("activation-state inspection returned an invalid database checksum") }
	walSize, err := value("WAL_SIZE"); if err != nil { return result, err }
	if result.DatabaseWALSizeBytes, err = strconv.ParseUint(walSize, 10, 64); err != nil || result.DatabaseWALSizeBytes > 17179869184 {
		return result, errors.New("activation-state inspection returned an invalid WAL size")
	}
	if result.DatabaseWALSHA256, err = value("WAL_SHA256"); err != nil { return result, err }
	if result.DatabaseWALSizeBytes == 0 && result.DatabaseWALSHA256 != "" ||
		result.DatabaseWALSizeBytes > 0 && !setupPlanDigestPattern.MatchString(result.DatabaseWALSHA256) {
		return result, errors.New("activation-state inspection returned inconsistent WAL metadata")
	}
	shmSize, err := value("SHM_SIZE"); if err != nil { return result, err }
	if result.DatabaseSHMSizeBytes, err = strconv.ParseUint(shmSize, 10, 64); err != nil || result.DatabaseSHMSizeBytes > 268435456 {
		return result, errors.New("activation-state inspection returned an invalid SHM size")
	}
	if result.DatabaseSHMSHA256, err = value("SHM_SHA256"); err != nil { return result, err }
	if result.DatabaseSHMSizeBytes == 0 && result.DatabaseSHMSHA256 != "" ||
		result.DatabaseSHMSizeBytes > 0 && !setupPlanDigestPattern.MatchString(result.DatabaseSHMSHA256) {
		return result, errors.New("activation-state inspection returned inconsistent SHM metadata")
	}
	userVersion, err := value("SQLITE_USER_VERSION"); if err != nil { return result, err }
	if result.SQLiteUserVersion, err = strconv.ParseUint(userVersion, 10, 32); err != nil {
		return result, errors.New("activation-state inspection returned an invalid SQLite user_version")
	}
	if result.TargetReleasePath, err = value("TARGET_RELEASE_PATH"); err != nil { return result, err }
	if result.TargetReleaseVersion, err = value("TARGET_RELEASE_VERSION"); err != nil { return result, err }
	if result.TargetReleaseManifest, err = value("TARGET_RELEASE_MANIFEST"); err != nil { return result, err }
	if !strings.HasPrefix(filepath.Clean(result.TargetReleasePath), existingOperationReleaseRoot+"/") ||
		strings.Contains(result.TargetReleasePath, "/../") ||
		!existingLiveVersionPattern.MatchString(result.TargetReleaseVersion) ||
		!setupPlanDigestPattern.MatchString(result.TargetReleaseManifest) {
		return result, errors.New("activation-state inspection returned an invalid target-release marker")
	}
	return result, nil
}

// calculateExistingOperationActivationBaselineDigest calculates the digest of an approved activation baseline.
func calculateExistingOperationActivationBaselineDigest(
	operation setupOperation,
	baseline existingOperationActivationBaseline,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		baseline.CapturedAt.IsZero() || baseline.PreflightAt.IsZero() ||
		!baseline.CapturedAt.After(baseline.PreflightAt) ||
		baseline.TargetReleasePath != operation.ExistingOperation.PublishedReleasePath ||
		baseline.TargetReleaseVersion != operation.ExistingOperation.PublishedVersion ||
		baseline.TargetReleaseManifest != operation.ExistingOperation.PublishedManifestSHA256 ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PublishedReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(baseline.PreflightSHA256) {
		return "", errors.New("activation baseline is not bound to the published release and fresh preflight")
	}
	payload := existingOperationActivationDigestPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		PublishedReceiptSHA256: operation.ExistingOperation.PublishedReceiptSHA256,
		PublishedReleasePath: baseline.TargetReleasePath,
		PublishedManifestSHA: baseline.TargetReleaseManifest,
		PreviousReleasePath: baseline.PreviousReleasePath,
		PreviousReleaseVersion: baseline.PreviousReleaseVersion,
		PreviousBinarySize: baseline.PreviousBinarySize,
		PreviousBinarySHA256: baseline.PreviousBinarySHA256,
		ServiceLoadState: baseline.ServiceLoadState,
		ServiceActiveState: baseline.ServiceActiveState,
		ServiceEnabledState: baseline.ServiceEnabledState,
		ServiceMainPID: baseline.ServiceMainPID,
		ServiceUnitSHA256: baseline.ServiceUnitSHA256,
		ConfigSHA256: baseline.ConfigSHA256,
		DatabasePath: baseline.DatabasePath,
		DatabaseSizeBytes: baseline.DatabaseSizeBytes,
		DatabaseSHA256: baseline.DatabaseSHA256,
		DatabaseWALSizeBytes: baseline.DatabaseWALSizeBytes,
		DatabaseWALSHA256: baseline.DatabaseWALSHA256,
		DatabaseSHMSizeBytes: baseline.DatabaseSHMSizeBytes,
		DatabaseSHMSHA256: baseline.DatabaseSHMSHA256,
		SQLiteUserVersion: baseline.SQLiteUserVersion,
		PreflightSHA256: baseline.PreflightSHA256,
		PreflightAt: baseline.PreflightAt.UTC(),
		CapturedAt: baseline.CapturedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil { return "", fmt.Errorf("encode activation baseline: %w", err) }
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// buildExistingOperationActivationBaseline builds the immutable baseline for a deployment activation.
func buildExistingOperationActivationBaseline(
	operation setupOperation,
	inspection existingOperationActivationInspection,
	capturedAt time.Time,
) (existingOperationActivationBaseline, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.ExistingOperation.PublishedAt == nil ||
		!successfulExistingOperationStep(operation, "release_publication") ||
		operation.ExistingOperation.PreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PreflightSHA256) ||
		capturedAt.IsZero() || capturedAt.Before(operation.ExistingOperation.PublishedAt.UTC()) {
		return existingOperationActivationBaseline{}, errors.New("approved published release is not ready for activation-state capture")
	}
	if err := validateFreshExistingOperationPreflight(operation, capturedAt); err != nil {
		return existingOperationActivationBaseline{}, err
	}
	if inspection.ServiceLoadState != "loaded" ||
		(inspection.ServiceActiveState != "active" && inspection.ServiceActiveState != "inactive") ||
		(inspection.ServiceEnabledState != "enabled" && inspection.ServiceEnabledState != "disabled") {
		return existingOperationActivationBaseline{}, errors.New("service state is not stable enough for activation planning")
	}
	if inspection.TargetReleasePath != operation.ExistingOperation.PublishedReleasePath ||
		inspection.TargetReleaseVersion != operation.ExistingOperation.PublishedVersion ||
		inspection.TargetReleaseManifest != operation.ExistingOperation.PublishedManifestSHA256 {
		return existingOperationActivationBaseline{}, errors.New("the published inactive release does not match the approved release receipt")
	}
	expectedLivePayload := struct {
		InstalledReleaseVersion string `json:"installed_release_version"`
		InstalledBinarySHA256 string `json:"installed_binary_sha256"`
		DatabasePath string `json:"database_path"`
	}{
		InstalledReleaseVersion: inspection.PreviousReleaseVersion,
		InstalledBinarySHA256: strings.ToLower(inspection.PreviousBinarySHA256),
		DatabasePath: inspection.DatabasePath,
	}
	encodedLive, err := json.Marshal(expectedLivePayload)
	if err != nil { return existingOperationActivationBaseline{}, err }
	liveSum := sha256.Sum256(encodedLive)
	if hex.EncodeToString(liveSum[:]) != operation.LiveIdentitySHA256 {
		return existingOperationActivationBaseline{}, errors.New("the current release or database path no longer matches the approved live identity")
	}
	published := operation.ExistingOperation
	baseline := existingOperationActivationBaseline{
		CapturedAt: capturedAt.UTC(),
		TargetReleasePath: published.PublishedReleasePath,
		TargetReleaseVersion: published.PublishedVersion,
		TargetReleaseManifest: published.PublishedManifestSHA256,
		PreviousReleasePath: inspection.PreviousReleasePath,
		PreviousReleaseVersion: inspection.PreviousReleaseVersion,
		PreviousBinarySize: inspection.PreviousBinarySize,
		PreviousBinarySHA256: inspection.PreviousBinarySHA256,
		ServiceLoadState: inspection.ServiceLoadState,
		ServiceActiveState: inspection.ServiceActiveState,
		ServiceEnabledState: inspection.ServiceEnabledState,
		ServiceMainPID: inspection.ServiceMainPID,
		ServiceUnitSHA256: inspection.ServiceUnitSHA256,
		ConfigSHA256: inspection.ConfigSHA256,
		DatabasePath: inspection.DatabasePath,
		DatabaseSizeBytes: inspection.DatabaseSizeBytes,
		DatabaseSHA256: inspection.DatabaseSHA256,
		DatabaseWALSizeBytes: inspection.DatabaseWALSizeBytes,
		DatabaseWALSHA256: inspection.DatabaseWALSHA256,
		DatabaseSHMSizeBytes: inspection.DatabaseSHMSizeBytes,
		DatabaseSHMSHA256: inspection.DatabaseSHMSHA256,
		SQLiteUserVersion: inspection.SQLiteUserVersion,
		PreflightSHA256: published.PreflightSHA256,
		PreflightAt: published.PreflightAt.UTC(),
	}
	digest, err := calculateExistingOperationActivationBaselineDigest(operation, baseline)
	if err != nil { return existingOperationActivationBaseline{}, err }
	baseline.Digest = digest
	return baseline, nil
}

// recordExistingOperationActivationBaseline stores the verified activation baseline for the operation.
func recordExistingOperationActivationBaseline(
	operation *setupOperation,
	baseline existingOperationActivationBaseline,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline != nil ||
		operation.ExistingOperation.PublishedAt == nil ||
		operation.ExistingOperation.PreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PreflightSHA256) ||
		baseline.PreflightAt.IsZero() || baseline.PreflightAt != operation.ExistingOperation.PreflightAt.UTC() ||
		baseline.CapturedAt.IsZero() || baseline.CapturedAt.After(now) ||
		!baseline.CapturedAt.After(*operation.ExistingOperation.PublishedAt) ||
		!baseline.CapturedAt.After(*operation.ExistingOperation.PreflightAt) {
		return errors.New("approved operation is not ready to record an activation baseline")
	}
	digest, err := calculateExistingOperationActivationBaselineDigest(*operation, baseline)
	if err != nil { return err }
	if baseline.Digest != "" && baseline.Digest != digest {
		return errors.New("activation baseline digest does not match its contents")
	}
	baseline.Digest = digest
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "activation_preflight" { continue }
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("activation-preflight journal step is missing, duplicated or not running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &baseline.CapturedAt
		operation.Steps[i].Detail = "Read-only activation baseline captured: previous release, service state, unit/configuration hashes and SQLite/WAL identity. No service or live file was changed. A fresh stopped-service rollback snapshot is still required before activation."
	}
	if !found { return errors.New("activation-preflight journal step is missing") }
	operation.ExistingOperation.ActivationBaseline = &baseline
	operation.Events = appendSetupOperationEvent(operation.Events, baseline.CapturedAt,
		"Read-only activation baseline captured; the current release, systemd service, configuration and SQLite files remain unchanged.")
	return validateSetupOperation(*operation)
}

// inspectRemoteExistingOperationActivation inspects activation state on the remote deployment target.
func inspectRemoteExistingOperationActivation(client *ssh.Client, operation setupOperation, useSudo bool) (existingOperationActivationInspection, error) {
	command, err := existingOperationActivationInspectCommand(operation, useSudo)
	if err != nil { return existingOperationActivationInspection{}, err }
	output, err := remoteOutputWithTimeout(client, command, existingOperationActivationInspectTimeout, existingOperationActivationOutputMax)
	if err != nil { return existingOperationActivationInspection{}, fmt.Errorf("inspect activation baseline over verified SSH: %w", err) }
	return parseExistingOperationActivationInspection(output)
}


// validateExistingOperationActivationBaseline validates the baseline before deployment activation.
func validateExistingOperationActivationBaseline(
	operation setupOperation,
	baseline existingOperationActivationBaseline,
) error {
	record := operation.ExistingOperation
	if record == nil || record.PublishedAt == nil ||
		baseline.CapturedAt.IsZero() || !baseline.CapturedAt.After(*record.PublishedAt) ||
		baseline.PreflightAt.IsZero() || !baseline.CapturedAt.After(baseline.PreflightAt) ||
		baseline.PreflightAt.Before(*record.PublishedAt) ||
		!setupPlanDigestPattern.MatchString(baseline.PreflightSHA256) {
		return errors.New("activation baseline is not bound to a fresh preflight after release publication")
	}
	expectedDir := existingOperationVersionDirectoryName(record.Artifact.VersionTag, record.Artifact.AssetSHA256)
	if baseline.TargetReleasePath != existingOperationReleaseRoot+"/"+expectedDir ||
		baseline.TargetReleasePath != record.PublishedReleasePath ||
		baseline.TargetReleaseVersion != record.PublishedVersion ||
		baseline.TargetReleaseManifest != record.PublishedManifestSHA256 {
		return errors.New("activation baseline target release does not match the published inactive release receipt")
	}
	if baseline.PreviousReleasePath == "" ||
		!strings.HasPrefix(filepath.Clean(baseline.PreviousReleasePath), existingOperationReleaseRoot+"/") ||
		baseline.PreviousReleasePath == baseline.TargetReleasePath ||
		!existingLiveVersionPattern.MatchString(baseline.PreviousReleaseVersion) ||
		baseline.PreviousBinarySize == 0 || baseline.PreviousBinarySize > 268435456 ||
		!setupPlanDigestPattern.MatchString(baseline.PreviousBinarySHA256) {
		return errors.New("activation baseline previous release identity is invalid")
	}
	if baseline.ServiceLoadState != "loaded" ||
		(baseline.ServiceActiveState != "active" && baseline.ServiceActiveState != "inactive") ||
		(baseline.ServiceEnabledState != "enabled" && baseline.ServiceEnabledState != "disabled") ||
		(baseline.ServiceActiveState == "active" && baseline.ServiceMainPID == 0) ||
		(baseline.ServiceActiveState == "inactive" && baseline.ServiceMainPID != 0) ||
		!setupPlanDigestPattern.MatchString(baseline.ServiceUnitSHA256) ||
		!setupPlanDigestPattern.MatchString(baseline.ConfigSHA256) {
		return errors.New("activation baseline service or unit/configuration identity is invalid")
	}
	if !strings.HasPrefix(filepath.Clean(baseline.DatabasePath), "/var/lib/euryphos/") ||
		strings.Contains(baseline.DatabasePath, "/../") || len(baseline.DatabasePath) > 512 ||
		baseline.DatabaseSizeBytes == 0 ||
		!setupPlanDigestPattern.MatchString(baseline.DatabaseSHA256) ||
		(baseline.DatabaseWALSizeBytes == 0 && baseline.DatabaseWALSHA256 != "") ||
		(baseline.DatabaseWALSizeBytes > 0 && !setupPlanDigestPattern.MatchString(baseline.DatabaseWALSHA256)) ||
		(baseline.DatabaseSHMSizeBytes == 0 && baseline.DatabaseSHMSHA256 != "") ||
		(baseline.DatabaseSHMSizeBytes > 0 && !setupPlanDigestPattern.MatchString(baseline.DatabaseSHMSHA256)) {
		return errors.New("activation baseline SQLite file identity is invalid")
	}
	livePayload := struct {
		InstalledReleaseVersion string `json:"installed_release_version"`
		InstalledBinarySHA256 string `json:"installed_binary_sha256"`
		DatabasePath string `json:"database_path"`
	}{
		InstalledReleaseVersion: baseline.PreviousReleaseVersion,
		InstalledBinarySHA256: strings.ToLower(baseline.PreviousBinarySHA256),
		DatabasePath: baseline.DatabasePath,
	}
	encoded, err := json.Marshal(livePayload)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(encoded)
	if hex.EncodeToString(sum[:]) != operation.LiveIdentitySHA256 {
		return errors.New("activation baseline no longer matches the operation's approved live identity")
	}
	digest, err := calculateExistingOperationActivationBaselineDigest(operation, baseline)
	if err != nil {
		return err
	}
	if !setupPlanDigestPattern.MatchString(baseline.Digest) || baseline.Digest != digest ||
		!successfulExistingOperationStep(operation, "activation_preflight") {
		return errors.New("activation baseline digest or journal step is invalid")
	}
	return nil
}
