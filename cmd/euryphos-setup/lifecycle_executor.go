package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const lifecycleHelperMarker = "__EURYPHOS_LIFECYCLE__="

func runLifecycleRemoteScript(client *ssh.Client, useSudo bool, script string, timeout time.Duration, maxOutput int) (string, error) {
	if client == nil {
		return "", errors.New("remote SSH session is not connected")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if maxOutput <= 0 || maxOutput > 1<<20 {
		maxOutput = 64 << 10
	}
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("open remote lifecycle helper session: %w", err)
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		return "", fmt.Errorf("open remote lifecycle helper input: %w", err)
	}
	stdout := &cappedBuffer{maxBytes: maxOutput}
	stderr := &cappedBuffer{maxBytes: 16 << 10}
	session.Stdout = stdout
	session.Stderr = stderr
	command := "bash -s"
	if useSudo {
		command = "sudo -n bash -s"
	}
	if err := session.Start(command); err != nil {
		return "", fmt.Errorf("start remote lifecycle helper: %w", err)
	}
	if _, err := io.WriteString(stdin, script); err != nil {
		_ = stdin.Close()
		_ = session.Close()
		return "", fmt.Errorf("send remote lifecycle helper: %w", err)
	}
	if err := stdin.Close(); err != nil {
		_ = session.Close()
		return "", fmt.Errorf("finish remote lifecycle helper input: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			detail := strings.TrimSpace(stderr.buffer.String())
			if detail != "" {
				return stdout.buffer.String(), fmt.Errorf("remote lifecycle helper failed: %w: %s", err, safeOperationError(errors.New(detail)))
			}
			return stdout.buffer.String(), fmt.Errorf("remote lifecycle helper failed: %w", err)
		}
	case <-timer.C:
		_ = session.Close()
		return stdout.buffer.String(), fmt.Errorf("remote lifecycle helper timed out after %s", timeout)
	}
	if stdout.exceeded || stderr.exceeded {
		return "", errors.New("remote lifecycle helper output exceeded its safety limit")
	}
	return stdout.buffer.String(), nil
}

func lifecycleUpgradeLockPath(operationID string) (string, error) {
	if !setupOperationIDPattern.MatchString(operationID) {
		return "", errors.New("invalid lifecycle operation identity for remote lock")
	}
	return "/run/lock/euryphos-setup-upgrade-" + operationID + ".lock", nil
}

func lifecycleUpgradeLockProbeScript(operationID string) (string, error) {
	lockPath, err := lifecycleUpgradeLockPath(operationID)
	if err != nil { return "", err }
	script := `set -euo pipefail
umask 077
lock_dir="/run/lock"
lock="__LOCK_PATH__"
[[ -d "$lock_dir" && ! -L "$lock_dir" ]] || { printf '__MARKER__unsafe_lock_directory\\n'; exit 71; }
[[ "$(stat -c '%u:%g' -- "$lock_dir")" == "0:0" ]] || { printf '__MARKER__unsafe_lock_directory_owner\\n'; exit 72; }
command -v flock >/dev/null 2>&1 || { printf '__MARKER__flock_missing\\n'; exit 73; }
[[ ! -L "$lock" ]] || { printf '__MARKER__unsafe_lock_file\\n'; exit 74; }
[[ ! -e "$lock" || -f "$lock" ]] || { printf '__MARKER__unsafe_lock_file\\n'; exit 74; }
if flock -n -- "$lock" -c true; then
  [[ -f "$lock" && ! -L "$lock" && "$(stat -c '%u:%g:%a' -- "$lock")" == "0:0:600" ]] || { printf '__MARKER__unsafe_lock_file_owner\\n'; exit 75; }
  printf '__MARKER__idle|%s\\n' "$lock"
else
  status=$?
  if [[ "$status" -eq 1 ]]; then
    printf '__MARKER__busy|%s\\n' "$lock"
  else
    printf '__MARKER__lock_probe_failed\\n'
    exit 76
  fi
fi
`
	return strings.ReplaceAll(script, "__LOCK_PATH__", lockPath), nil
}

func parseLifecycleUpgradeLockOutput(output, operationID string) (string, error) {
	lockPath, err := lifecycleUpgradeLockPath(operationID)
	if err != nil { return "", err }
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 || strings.TrimSpace(output[lineEnd+1:]) != "" {
		return "", errors.New("remote upgrade lock probe returned incomplete or unexpected output")
	}
	fields := strings.Split(strings.TrimSuffix(output[:lineEnd], "\r"), "|")
	if len(fields) == 2 && fields[0] == lifecycleHelperMarker+"busy" && fields[1] == lockPath {
		return "busy", nil
	}
	if len(fields) == 2 && fields[0] == lifecycleHelperMarker+"idle" && fields[1] == lockPath {
		return "idle", nil
	}
	return "", errors.New("remote upgrade lock probe did not return a valid lock state")
}

func ensureLifecycleUpgradeLockIdle(client *ssh.Client, useSudo bool, operationID string) error {
	script, err := lifecycleUpgradeLockProbeScript(operationID)
	if err != nil { return err }
	output, err := runLifecycleRemoteScript(client, useSudo, script, 15*time.Second, 8<<10)
	if err != nil { return fmt.Errorf("remote upgrade lock could not be inspected: %w", err) }
	state, err := parseLifecycleUpgradeLockOutput(output, operationID)
	if err != nil { return err }
	if state != "idle" {
		return errors.New("the previous approved upgrade is still running on the target; wait for it to release its operation lock before reconciling")
	}
	return nil
}

func existingUpgradeConfigBackupScript(operationID, expectedSHA, expectedMode string, expectedSize int64) (string, error) {
	if !setupOperationIDPattern.MatchString(operationID) || !setupPlanDigestPattern.MatchString(expectedSHA) ||
		(expectedMode != "400" && expectedMode != "600") || expectedSize <= 0 {
		return "", errors.New("invalid protected configuration backup request")
	}
	script := `set -euo pipefail
config_dir="/etc/euryphos"
config="$config_dir/euryphos.env"
var_dir="/var"
backups_root="$var_dir/backups"
backup_dir="$backups_root/euryphos-setup"
backup="$backup_dir/euryphos-config-__OPERATION_ID__.env"
expected_sha="__EXPECTED_SHA__"
expected_size="__EXPECTED_SIZE__"
expected_mode="__EXPECTED_MODE__"

[[ -d "$config_dir" && ! -L "$config_dir" ]] || { printf '__MARKER__unsafe_config_directory\n'; exit 21; }
config_dir_owner="$(stat -c '%u:%g' -- "$config_dir")"
config_dir_mode="$(stat -c '%a' -- "$config_dir")"
[[ "$config_dir_owner" == "0:0" && "$config_dir_mode" =~ ^[0-7]{3,4}$ ]] || { printf '__MARKER__unsafe_config_directory_permissions\n'; exit 22; }
config_dir_mode_value=$((8#$config_dir_mode))
(( (config_dir_mode_value & 0700) == 0700 && (config_dir_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_config_directory_permissions\n'; exit 22; }
[[ -f "$config" && ! -L "$config" && -s "$config" ]] || { printf '__MARKER__unsafe_config_file\n'; exit 22; }
[[ "$(stat -c '%u:%g' -- "$config")" == "0:0" ]] || { printf '__MARKER__unsafe_config_owner\n'; exit 23; }
[[ "$(stat -c '%a' -- "$config")" == "$expected_mode" ]] || { printf '__MARKER__config_mode_changed\n'; exit 24; }
[[ "$(stat -c '%s' -- "$config")" == "$expected_size" ]] || { printf '__MARKER__config_size_changed\n'; exit 25; }
actual_sha="$(sha256sum -- "$config" | awk '{print $1}')"
[[ "$actual_sha" == "$expected_sha" ]] || { printf '__MARKER__config_digest_changed\n'; exit 26; }
[[ -d "$var_dir" && ! -L "$var_dir" && "$(stat -c '%u:%g' -- "$var_dir")" == "0:0" ]] || { printf '__MARKER__unsafe_var_directory\\n'; exit 27; }
var_mode="$(stat -c '%a' -- "$var_dir")"
var_mode_value=$((8#$var_mode))
(( (var_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_var_directory_mode\\n'; exit 27; }
if [[ -L "$backups_root" ]]; then printf '__MARKER__unsafe_backups_root\\n'; exit 28; elif [[ ! -d "$backups_root" ]]; then install -d -o root -g root -m 0755 "$backups_root"; fi
[[ "$(stat -c '%u:%g' -- "$backups_root")" == "0:0" ]] || { printf '__MARKER__unsafe_backups_root_owner\\n'; exit 28; }
backups_root_mode="$(stat -c '%a' -- "$backups_root")"
backups_root_mode_value=$((8#$backups_root_mode))
(( (backups_root_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_backups_root_mode\\n'; exit 28; }
if [[ -L "$backup_dir" ]]; then printf '__MARKER__unsafe_backup_directory\\n'; exit 29; elif [[ ! -d "$backup_dir" ]]; then install -d -o root -g root -m 0700 "$backup_dir"; fi
[[ "$(stat -c '%u:%g:%a' -- "$backup_dir")" == "0:0:700" ]] || { printf '__MARKER__backup_directory_permissions\\n'; exit 30; }

if [[ -e "$backup" || -L "$backup" ]]; then
  [[ -f "$backup" && ! -L "$backup" ]] || { printf '__MARKER__unsafe_existing_backup\n'; exit 30; }
  [[ "$(stat -c '%u:%g' -- "$backup")" == "0:0" && "$(stat -c '%a' -- "$backup")" == "600" ]] || { printf '__MARKER__unsafe_existing_backup_permissions\n'; exit 31; }
  [[ "$(stat -c '%s' -- "$backup")" == "$expected_size" ]] || { printf '__MARKER__existing_backup_size_mismatch\n'; exit 32; }
  [[ "$(sha256sum -- "$backup" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__existing_backup_digest_mismatch\n'; exit 33; }
else
  tmp="$(mktemp "$backup_dir/.euryphos-config-__OPERATION_ID__.XXXXXX")"
  trap 'rm -f -- "$tmp"' EXIT
  install -o root -g root -m 0600 -- "$config" "$tmp"
  [[ "$(stat -c '%s' -- "$tmp")" == "$expected_size" ]] || { printf '__MARKER__backup_size_mismatch\n'; exit 34; }
  [[ "$(sha256sum -- "$tmp" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__backup_digest_mismatch\n'; exit 35; }
  mv -n -- "$tmp" "$backup"
  if [[ -e "$tmp" ]]; then rm -f -- "$tmp"; fi
  trap - EXIT
  [[ -f "$backup" && ! -L "$backup" ]] || { printf '__MARKER__backup_publish_failed\n'; exit 36; }
  [[ "$(stat -c '%u:%g:%a' -- "$backup")" == "0:0:600" ]] || { printf '__MARKER__backup_permissions_failed\n'; exit 37; }
  [[ "$(sha256sum -- "$backup" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__backup_publish_digest_failed\n'; exit 38; }
fi
printf '__MARKER__ready|%s|%s|%s|600\n' "$backup" "$expected_sha" "$expected_size"
`
	return strings.NewReplacer(
		"__OPERATION_ID__", operationID,
		"__EXPECTED_SHA__", expectedSHA,
		"__EXPECTED_SIZE__", strconv.FormatInt(expectedSize, 10),
		"__EXPECTED_MODE__", expectedMode,
		"__MARKER__", lifecycleHelperMarker,
	).Replace(script), nil
}

func parseLifecycleBackupOutput(output, operationID, expectedSHA string, expectedSize int64) (string, error) {
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 || strings.TrimSpace(output[lineEnd+1:]) != "" {
		return "", errors.New("remote configuration backup returned incomplete or unexpected output")
	}
	fields := strings.Split(strings.TrimSuffix(output[:lineEnd], "\r"), "|")
	expectedPath := "/var/backups/euryphos-setup/euryphos-config-" + operationID + ".env"
	if len(fields) != 5 || fields[0] != lifecycleHelperMarker+"ready" ||
		fields[1] != expectedPath || fields[2] != expectedSHA ||
		fields[3] != strconv.FormatInt(expectedSize, 10) || fields[4] != "600" {
		return "", errors.New("remote configuration backup did not match the approved file")
	}
	return expectedPath, nil
}

func existingUpgradeConfigBackupVerificationScript(operationID, expectedSHA string, expectedSize int64) (string, error) {
	if !setupOperationIDPattern.MatchString(operationID) || !setupPlanDigestPattern.MatchString(expectedSHA) || expectedSize <= 0 {
		return "", errors.New("invalid protected configuration backup verification request")
	}
	script := `set -euo pipefail
var_dir="/var"
backups_root="$var_dir/backups"
backup_dir="$backups_root/euryphos-setup"
backup="$backup_dir/euryphos-config-__OPERATION_ID__.env"
expected_sha="__EXPECTED_SHA__"
expected_size="__EXPECTED_SIZE__"
[[ -d "$var_dir" && ! -L "$var_dir" && "$(stat -c '%u:%g' -- "$var_dir")" == "0:0" ]] || { printf '__MARKER__unsafe_var_directory\\n'; exit 60; }
var_mode="$(stat -c '%a' -- "$var_dir")"
var_mode_value=$((8#$var_mode))
(( (var_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_var_directory_mode\\n'; exit 60; }
[[ -d "$backups_root" && ! -L "$backups_root" && "$(stat -c '%u:%g' -- "$backups_root")" == "0:0" ]] || { printf '__MARKER__unsafe_backups_root\\n'; exit 61; }
backups_root_mode="$(stat -c '%a' -- "$backups_root")"
backups_root_mode_value=$((8#$backups_root_mode))
(( (backups_root_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_backups_root_mode\\n'; exit 61; }
[[ -d "$backup_dir" && ! -L "$backup_dir" && "$(stat -c '%u:%g:%a' -- "$backup_dir")" == "0:0:700" ]] || { printf '__MARKER__backup_directory_permissions\\n'; exit 62; }
[[ -f "$backup" && ! -L "$backup" && -s "$backup" ]] || { printf '__MARKER__backup_missing\n'; exit 64; }
[[ "$(stat -c '%u:%g:%a' -- "$backup")" == "0:0:600" ]] || { printf '__MARKER__backup_permissions\n'; exit 65; }
[[ "$(stat -c '%s' -- "$backup")" == "$expected_size" ]] || { printf '__MARKER__backup_size_mismatch\n'; exit 66; }
actual_sha="$(sha256sum -- "$backup" | awk '{print $1}')"
[[ "$actual_sha" == "$expected_sha" ]] || { printf '__MARKER__backup_digest_mismatch\n'; exit 67; }
printf '__MARKER__verified|%s|%s|%s\n' "$backup" "$actual_sha" "$expected_size"
`
	return strings.NewReplacer(
		"__OPERATION_ID__", operationID,
		"__EXPECTED_SHA__", expectedSHA,
		"__EXPECTED_SIZE__", strconv.FormatInt(expectedSize, 10),
		"__MARKER__", lifecycleHelperMarker,
	).Replace(script), nil
}

func parseLifecycleBackupVerificationOutput(output, operationID, expectedSHA string, expectedSize int64) error {
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 || strings.TrimSpace(output[lineEnd+1:]) != "" {
		return errors.New("remote configuration backup verification returned incomplete or unexpected output")
	}
	fields := strings.Split(strings.TrimSuffix(output[:lineEnd], "\r"), "|")
	expectedPath := "/var/backups/euryphos-setup/euryphos-config-" + operationID + ".env"
	if len(fields) != 4 || fields[0] != lifecycleHelperMarker+"verified" ||
		fields[1] != expectedPath || fields[2] != expectedSHA ||
		fields[3] != strconv.FormatInt(expectedSize, 10) {
		return errors.New("retained configuration backup did not match the approved SHA-256 and size")
	}
	return nil
}

func existingUpgradeConfigRestoreScript(operationID, expectedSHA, originalMode string, expectedSize int64) (string, error) {
	if !setupOperationIDPattern.MatchString(operationID) || !setupPlanDigestPattern.MatchString(expectedSHA) ||
		(originalMode != "400" && originalMode != "600") || expectedSize <= 0 {
		return "", errors.New("invalid protected configuration restore request")
	}
	script := `set -euo pipefail
config_dir="/etc/euryphos"
config="$config_dir/euryphos.env"
var_dir="/var"
backups_root="$var_dir/backups"
backup_dir="$backups_root/euryphos-setup"
backup="$backup_dir/euryphos-config-__OPERATION_ID__.env"
expected_sha="__EXPECTED_SHA__"
expected_size="__EXPECTED_SIZE__"
original_mode="__ORIGINAL_MODE__"

[[ -d "$config_dir" && ! -L "$config_dir" ]] || { printf '__MARKER__unsafe_config_directory\n'; exit 41; }
config_dir_owner="$(stat -c '%u:%g' -- "$config_dir")"
config_dir_mode="$(stat -c '%a' -- "$config_dir")"
[[ "$config_dir_owner" == "0:0" && "$config_dir_mode" =~ ^[0-7]{3,4}$ ]] || { printf '__MARKER__unsafe_config_directory_permissions\n'; exit 41; }
config_dir_mode_value=$((8#$config_dir_mode))
(( (config_dir_mode_value & 0700) == 0700 && (config_dir_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_config_directory_permissions\n'; exit 41; }
[[ -d "$var_dir" && ! -L "$var_dir" && "$(stat -c '%u:%g' -- "$var_dir")" == "0:0" ]] || { printf '__MARKER__unsafe_var_directory\\n'; exit 41; }
var_mode="$(stat -c '%a' -- "$var_dir")"
var_mode_value=$((8#$var_mode))
(( (var_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_var_directory_mode\\n'; exit 41; }
[[ -d "$backups_root" && ! -L "$backups_root" && "$(stat -c '%u:%g' -- "$backups_root")" == "0:0" ]] || { printf '__MARKER__unsafe_backups_root\\n'; exit 41; }
backups_root_mode="$(stat -c '%a' -- "$backups_root")"
backups_root_mode_value=$((8#$backups_root_mode))
(( (backups_root_mode_value & 0022) == 0 )) || { printf '__MARKER__unsafe_backups_root_mode\\n'; exit 41; }
[[ -d "$backup_dir" && ! -L "$backup_dir" && "$(stat -c '%u:%g:%a' -- "$backup_dir")" == "0:0:700" ]] || { printf '__MARKER__backup_directory_permissions\\n'; exit 41; }
[[ -f "$backup" && ! -L "$backup" && -s "$backup" ]] || { printf '__MARKER__config_backup_missing\n'; exit 42; }
[[ "$(stat -c '%u:%g:%a' -- "$backup")" == "0:0:600" ]] || { printf '__MARKER__config_backup_permissions\n'; exit 43; }
[[ "$(stat -c '%s' -- "$backup")" == "$expected_size" ]] || { printf '__MARKER__config_backup_size\n'; exit 44; }
[[ "$(sha256sum -- "$backup" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__config_backup_digest\n'; exit 45; }
[[ -f "$config" && ! -L "$config" ]] || { printf '__MARKER__config_file_missing\n'; exit 46; }
[[ "$(stat -c '%u:%g' -- "$config")" == "0:0" ]] || { printf '__MARKER__config_file_owner\n'; exit 46; }
current_mode="$(stat -c '%a' -- "$config")"
[[ "$current_mode" == "400" || "$current_mode" == "600" ]] || { printf '__MARKER__config_file_mode\n'; exit 46; }

current_sha="$(sha256sum -- "$config" | awk '{print $1}')"
if [[ "$current_sha" == "$expected_sha" ]]; then
  printf '__MARKER__unchanged|%s\n' "$expected_sha"
  exit 0
fi

expected_tmp="$(mktemp "$config_dir/.euryphos-expected-__OPERATION_ID__.XXXXXX")"
restore_tmp=""
cleanup() { rm -f -- "$expected_tmp"; [[ -z "$restore_tmp" ]] || rm -f -- "$restore_tmp"; }
trap cleanup EXIT
awk -F= '
  $1 == "EURYPHOS_ONLINE_GRACE_SECONDS" && substr($0,index($0,"=")+1) == "90" { next }
  $1 == "EURYPHOS_JOB_STALE_SECONDS" && substr($0,index($0,"=")+1) == "180" { next }
  $0 ~ /^EURYPHOS_(ADMIN|ENROLLMENT)_TOKEN=/ { next }
  { print }
' "$backup" > "$expected_tmp"
if ! grep -q '^EURYPHOS_API_LISTEN=' "$backup"; then
  printf '\nEURYPHOS_API_LISTEN=0.0.0.0:80\n' >> "$expected_tmp"
fi
expected_current_sha="$(sha256sum -- "$expected_tmp" | awk '{print $1}')"
[[ "$current_sha" == "$expected_current_sha" ]] || { printf '__MARKER__config_differs_from_installer_edits\n'; exit 47; }
[[ "$current_mode" == "600" || "$current_mode" == "$original_mode" ]] || { printf '__MARKER__config_mode_changed_unexpectedly\n'; exit 48; }
restore_tmp="$(mktemp "$config_dir/.euryphos-restore-__OPERATION_ID__.XXXXXX")"
install -o root -g root -m "$original_mode" -- "$backup" "$restore_tmp"
[[ "$(sha256sum -- "$restore_tmp" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__restore_stage_digest\n'; exit 49; }
mv -f -- "$restore_tmp" "$config"
restore_tmp=""
[[ "$(sha256sum -- "$config" | awk '{print $1}')" == "$expected_sha" ]] || { printf '__MARKER__restore_verify_failed\n'; exit 50; }
printf '__MARKER__restored|%s\n' "$expected_sha"
`
	return strings.NewReplacer(
		"__OPERATION_ID__", operationID,
		"__EXPECTED_SHA__", expectedSHA,
		"__EXPECTED_SIZE__", strconv.FormatInt(expectedSize, 10),
		"__ORIGINAL_MODE__", originalMode,
		"__MARKER__", lifecycleHelperMarker,
	).Replace(script), nil
}

func parseConfigRestoreOutput(output, expectedSHA string) (string, error) {
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 || strings.TrimSpace(output[lineEnd+1:]) != "" {
		return "", errors.New("remote configuration restoration returned incomplete or unexpected output")
	}
	fields := strings.Split(strings.TrimSuffix(output[:lineEnd], "\r"), "|")
	if len(fields) != 2 || (fields[0] != lifecycleHelperMarker+"restored" && fields[0] != lifecycleHelperMarker+"unchanged") ||
		fields[1] != expectedSHA {
		return "", errors.New("remote configuration restoration did not confirm the approved backup")
	}
	return strings.TrimPrefix(fields[0], lifecycleHelperMarker), nil
}

func inspectExistingUpgradeFacts(record setupOperationRecord) (*setupExistingDeploymentFacts, error) {
	if record.Kind != "upgrade" || record.Plan.Operation != "upgrade" ||
		record.Plan.TargetSnapshot.Host == "" || record.Plan.Existing == nil {
		return nil, errors.New("the approved operation predates the recoverable upgrade executor; prepare and approve a new plan")
	}
	plan := &setupPlan{
		ID: record.ID, CreatedAt: record.Plan.CreatedAt, ExpiresAt: record.Plan.ExpiresAt,
		Profile: record.Plan.Profile, SourceCommit: record.Plan.SourceCommit,
		InstallerSHA256: record.Plan.InstallerSHA256, Target: record.Plan.TargetSnapshot,
		Actions: append([]string(nil), record.Plan.Actions...),
		Operation: record.Plan.Operation, Existing: record.Plan.Existing,
	}
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil || digest != record.Plan.Digest {
		return nil, errors.New("the durable upgrade plan failed its digest integrity check")
	}
	return record.Plan.Existing, nil
}

func (a *setupApp) executeApprovedUpgrade(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OperationID string `json:"operation_id"`
	}
	if !decodeSetupJSON(w, r, &req) { return }
	if !setupOperationIDPattern.MatchString(req.OperationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid approved operation identity is required"})
		return
	}
	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the approved existing deployment using fresh SSH authentication first"})
		return
	}
	if a.installing || a.inspecting {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already using the remote SSH connection"})
		return
	}
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the workstation operation journal is unavailable"})
		return
	}
	record, err := a.journal.Get(req.OperationID)
	if err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the approved operation was not found in the workstation journal"})
		return
	}
	if record.Kind != "upgrade" || record.State != "approved_pending_execution" || record.ApprovedAt == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the operation is not in the one-time approved-pending-execution state"})
		return
	}
	facts, err := inspectExistingUpgradeFacts(record)
	if err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if target.state.Host != record.Target.Host || target.state.Port != record.Target.Port ||
		target.state.Username != record.Target.Username || target.state.Fingerprint == "" ||
		target.state.Fingerprint != record.Target.Fingerprint ||
		target.state.Architecture != record.Target.Architecture || target.state.OS != record.Target.OS ||
		target.state.Version != record.Target.Version || !target.state.CanRoot ||
		!target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current SSH connection does not match the approved target identity; no remote changes were made"})
		return
	}
	if time.Now().UTC().Before(*record.ApprovedAt) || record.Plan.ExpiresAt.Before(*record.ApprovedAt) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the recorded approval timestamp is invalid"})
		return
	}
	now := time.Now().UTC()
	record.State = "running"
	record.ExecutionStartedAt = &now
	record.UpdatedAt = now
	record.Reconcile = false
	record.LastError = ""
	if err := a.journal.Update(record); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the execution start could not be durably recorded; no remote changes were started"})
		return
	}
	a.installing = true
	a.operationID = record.ID
	a.mu.Unlock()

	a.appendLog(fmt.Sprintf("Starting approved Euryphos upgrade operation %s for %s:%d. Fresh SSH authentication and host identity were verified.", record.ID, record.Target.Host, record.Target.Port))
	go a.runApprovedUpgrade(record.ID, target, facts)
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "execution_started", "operation_id": record.ID, "message": "The approved upgrade is running. Remote steps and results are being journaled on this workstation."})
}

func (a *setupApp) runApprovedUpgrade(operationID string, target *targetConnection, facts *setupExistingDeploymentFacts) {
	defer func() {
		a.mu.Lock()
		a.installing = false
		if a.operationID == operationID { a.operationID = "" }
		a.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	failBeforeInstaller := func(step, message string, cause error) {
		detail := message
		if cause != nil { detail = message + ": " + safeOperationError(cause) }
		if step != "" { _ = a.setOperationStep(operationID, step, "failed", detail) }
		_ = a.setOperationState(operationID, "failed", detail)
		a.setError(errors.New(detail))
		a.appendLog("Upgrade stopped before installer execution. No application release activation was started; create a fresh plan after reviewing the target.")
	}
	if err := ensureLifecycleUpgradeLockIdle(target.client, target.useSudo, operationID); err != nil {
		failBeforeInstaller("verify_plan", "the target's per-operation upgrade lock is unavailable", err)
		return
	}
	if err := a.setOperationStep(operationID, "verify_plan", "running", "Re-reading the manifest, protected config, active release and signed package repositories."); err != nil {
		failBeforeInstaller("verify_plan", "could not journal the target revalidation step", err); return
	}
	record, err := a.journal.Get(operationID)
	if err != nil { failBeforeInstaller("verify_plan", "could not read the approved operation journal", err); return }
	manifest, manifestFile, err := inspectDeploymentManifestOverSSH(target.client, target.useSudo)
	if err != nil { failBeforeInstaller("verify_plan", "could not re-read the deployment manifest", err); return }
	service, err := inspectExistingServiceOverSSH(target.client, target.useSudo)
	if err != nil { failBeforeInstaller("verify_plan", "could not re-read the protected configuration and active service", err); return }
	sha := record.Plan.SourceCommit
	refreshed := target.state
	if err := inspectTargetPreflight(target.client, &refreshed, target.useSudo, true, sha); err != nil {
		failBeforeInstaller("verify_plan", "the target failed the final source and package preflight", err); return
	}
	if err := validateExistingUpgradePreflight(refreshed, manifest, service); err != nil {
		failBeforeInstaller("verify_plan", "the existing deployment is not eligible for the approved upgrade", err); return
	}
	manifestHash, err := deploymentManifestDigest(manifest, manifestFile)
	if err != nil { failBeforeInstaller("verify_plan", "could not fingerprint the current deployment manifest", err); return }
	if manifestHash != facts.ManifestSHA256 || manifest.DeploymentID != facts.DeploymentID ||
		manifest.MasterNodeID != facts.MasterNodeID || service.Version != facts.MasterVersion ||
		service.DatabasePath != facts.DatabasePath || service.DatabaseSizeBytes != facts.DatabaseSizeBytes ||
		service.ConfigSHA256 != facts.ConfigSHA256 || service.ConfigSizeBytes != facts.ConfigSizeBytes ||
		service.ConfigMode != facts.ConfigMode || service.APIListenPort != facts.APIListenPort ||
		service.UIListenPort != facts.UIListenPort || service.ActiveState != facts.ServiceState ||
		refreshed.Host != record.Target.Host || refreshed.Port != record.Target.Port ||
		refreshed.Username != record.Target.Username || refreshed.Fingerprint != record.Target.Fingerprint {
		failBeforeInstaller("verify_plan", "the target changed after explicit approval; the approved operation is stale", nil); return
	}
	if err := a.setOperationStep(operationID, "verify_plan", "succeeded", "Manifest, release, configuration digest, listener ports, database, package sources and verified SSH identity still match the approved plan."); err != nil {
		failBeforeInstaller("", "could not persist successful target revalidation", err); return
	}
	a.mu.Lock(); target.state = refreshed; a.mu.Unlock()

	script, err := downloadInstaller(ctx, sha)
	if err != nil { failBeforeInstaller("stage_installer", "could not retrieve the installer from the approved source commit", err); return }
	installerHash := sha256.Sum256(script)
	if hex.EncodeToString(installerHash[:]) != record.Plan.InstallerSHA256 {
		failBeforeInstaller("stage_installer", "the source commit no longer returns the exact approved installer bytes", nil); return
	}
	if err := validateExistingUpgradeInstaller(script); err != nil {
		failBeforeInstaller("stage_installer", "the pinned installer no longer satisfies the approved upgrade contract", err); return
	}

	if err := a.setOperationStep(operationID, "backup_config", "running", "Creating a root-owned, mode-0600 backup of /etc/euryphos/euryphos.env before any installer action."); err != nil {
		failBeforeInstaller("backup_config", "could not journal the configuration backup step", err); return
	}
	backupScript, err := existingUpgradeConfigBackupScript(operationID, facts.ConfigSHA256, facts.ConfigMode, facts.ConfigSizeBytes)
	if err != nil { failBeforeInstaller("backup_config", "could not prepare the protected configuration backup helper", err); return }
	backupOutput, err := runLifecycleRemoteScript(target.client, target.useSudo, backupScript, 30*time.Second, 16<<10)
	if err != nil { failBeforeInstaller("backup_config", "the protected configuration backup could not be created and verified", err); return }
	backupPath, err := parseLifecycleBackupOutput(backupOutput, operationID, facts.ConfigSHA256, facts.ConfigSizeBytes)
	if err != nil { failBeforeInstaller("backup_config", "the remote configuration backup did not match the approved file", err); return }
	if err := a.updateOperation(operationID, func(current *setupOperationRecord) {
		current.RemoteConfigBackupPath = backupPath
		current.RemoteConfigBackupSHA256 = facts.ConfigSHA256
		current.RemoteConfigBackupSizeBytes = facts.ConfigSizeBytes
		current.RemoteConfigBackupMode = "600"
	}); err != nil {
		failBeforeInstaller("backup_config", "the verified remote backup was created but could not be recorded in the workstation journal", err); return
	}
	if err := a.setOperationStep(operationID, "backup_config", "succeeded", "Verified root-owned mode-0600 backup: "+backupPath+" (SHA-256 "+facts.ConfigSHA256+")."); err != nil {
		failBeforeInstaller("", "could not persist verified configuration backup metadata", err); return
	}
	a.appendLog("Protected configuration backup verified before the remote installer was staged.")

	if err := a.setOperationStep(operationID, "stage_installer", "running", "Transferring the exact approved installer bytes over the authenticated SSH channel."); err != nil {
		failBeforeInstaller("stage_installer", "could not journal installer transfer", err); return
	}
	tempName := "/tmp/euryphos-upgrade-" + operationID + ".sh"
	if err := uploadLifecycleInstaller(target.client, tempName, script); err != nil {
		failBeforeInstaller("stage_installer", "could not stage the pinned installer", err); return
	}
	if err := verifyLifecycleInstallerStaging(target.client, tempName, record.Plan.InstallerSHA256); err != nil {
		failBeforeInstaller("stage_installer", "the remote staged installer failed checksum or Bash syntax verification", err); return
	}
	if err := a.setOperationStep(operationID, "stage_installer", "succeeded", "The pinned installer bytes were transferred over the verified SSH session."); err != nil {
		failBeforeInstaller("", "installer was staged but its transfer result could not be journaled", err); return
	}

	if err := a.setOperationStep(operationID, "execute_installer", "running", "Executing upgrade mode with explicit workstation approval and the exact pinned source commit."); err != nil {
		failBeforeInstaller("execute_installer", "could not journal the installer execution step", err); return
	}
	lockPath, err := lifecycleUpgradeLockPath(operationID)
	if err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "could not create the remote execution lock identity: "+safeOperationError(err)); return
	}
	installerScript := "trap 'rm -f -- " + shellSingleQuote(tempName) + "' EXIT; chmod 700 -- " + shellSingleQuote(tempName) +
		" && env EURYPHOS_CONFIRM_UPGRADE=1 EURYPHOS_SOURCE_BUILD=1 EURYPHOS_SOURCE_SHA=" + sha +
		" bash " + shellSingleQuote(tempName) + " upgrade"
	lockCommand := "umask 077; exec flock -n -- " + shellSingleQuote(lockPath) + " bash -c " + shellSingleQuote(installerScript)
	command := "sh -c " + shellSingleQuote(lockCommand)
	if target.useSudo { command = "sudo -n " + command }
	session, err := target.client.NewSession()
	if err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "installer was staged, but SSH disconnected before its execution result could be determined: "+safeOperationError(err)); return
	}
	logWriter := &setupLogWriter{app: a}; session.Stdout = logWriter; session.Stderr = logWriter
	if err := session.Start(command); err != nil {
		_ = session.Close()
		a.markUpgradeNeedsReconciliation(operationID, "installer execution command could not be confirmed: "+safeOperationError(err)); return
	}
	done := make(chan error, 1); go func() { done <- session.Wait() }()
	var installerErr error
	select {
	case installerErr = <-done:
	case <-ctx.Done(): _ = session.Close(); installerErr = ctx.Err()
	}
	_ = session.Close()
	if installerErr != nil {
		a.appendLog("Installer returned an error or the SSH result was lost. Inspecting remote state instead of repeating the installer.")
		_ = a.setOperationStep(operationID, "execute_installer", "failed", "Installer did not return a confirmed success status: "+safeOperationError(installerErr))
		a.reconcileUpgradeRemote(operationID, target, "installer exit was not successful: "+safeOperationError(installerErr))
		return
	}
	if err := a.setOperationStep(operationID, "execute_installer", "succeeded", "The pinned installer exited successfully."); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "installer completed, but its success could not be durably recorded: "+safeOperationError(err)); return
	}
	if err := a.setOperationStep(operationID, "verify_result", "running", "Verifying the new release, manifest, SQLite integrity and preserved listener endpoints."); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "installer completed, but post-upgrade verification could not be journaled: "+safeOperationError(err)); return
	}
	record, err = a.journal.Get(operationID)
	if err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "installer completed but the latest backup journal record could not be read: "+safeOperationError(err))
		return
	}
	outcome, err := a.inspectUpgradeOutcome(record, target)
	if err != nil || outcome != "upgraded" {
		detail := "post-upgrade verification did not establish the approved release"
		if err != nil { detail += ": " + safeOperationError(err) } else { detail += ": " + outcome }
		a.reconcileUpgradeRemote(operationID, target, detail); return
	}
	_ = a.setOperationStep(operationID, "restore_config", "skipped", "The upgrade succeeded; installer compatibility edits are retained and the original protected config backup remains available.")
	_ = a.setOperationStep(operationID, "verify_result", "succeeded", "Pinned release, manifest identity, retained config backup, SQLite integrity and configured API/web listeners passed independent checks.")
	_ = a.setOperationState(operationID, "succeeded", "")
	a.appendLog("The Euryphos upgrade completed and passed independent post-upgrade verification. The protected configuration backup was retained for recovery.")
}

func verifyLifecycleInstallerStaging(client *ssh.Client, remotePath, expectedSHA string) error {
	if client == nil || !strings.HasPrefix(remotePath, "/tmp/euryphos-upgrade-") ||
		strings.ContainsAny(remotePath, " '\r\n;$"+string(rune(96))) || !setupPlanDigestPattern.MatchString(expectedSHA) {
		return errors.New("invalid remote installer verification request")
	}
	command := "set -euo pipefail; test -f " + shellSingleQuote(remotePath) + " && test ! -L " + shellSingleQuote(remotePath) +
		"; actual=$(sha256sum -- " + shellSingleQuote(remotePath) + " | awk '{print $1}'); " +
		"test \"$actual\" = \"" + expectedSHA + "\" && bash -n " + shellSingleQuote(remotePath) +
		" && printf '" + lifecycleHelperMarker + "installer_verified|%s\\n' \"$actual\""
	output, err := remoteOutput(client, command)
	if err != nil { return fmt.Errorf("remote installer verification failed: %w", err) }
	if strings.TrimSpace(output) != lifecycleHelperMarker+"installer_verified|"+expectedSHA {
		return errors.New("remote staged installer did not match the approved checksum and Bash syntax")
	}
	return nil
}

func uploadLifecycleInstaller(client *ssh.Client, remotePath string, script []byte) error {
	if client == nil || !strings.HasPrefix(remotePath, "/tmp/euryphos-upgrade-") ||
		strings.ContainsAny(remotePath, " '\r\n;$"+string(rune(96))) || len(script) == 0 || len(script) > 2<<20 {
		return errors.New("invalid pinned installer transfer request")
	}
	upload, err := client.NewSession()
	if err != nil { return fmt.Errorf("open remote upgrade transfer: %w", err) }
	stdin, err := upload.StdinPipe()
	if err != nil { _ = upload.Close(); return fmt.Errorf("open remote upgrade transfer input: %w", err) }
	var stderr bytes.Buffer; upload.Stderr = &stderr
	if err := upload.Start("umask 077; set -C; cat > " + remotePath); err != nil {
		_ = upload.Close(); return fmt.Errorf("create remote upgrade staging file: %w", err)
	}
	if _, err := io.Copy(stdin, bytes.NewReader(script)); err != nil {
		_ = stdin.Close(); _ = upload.Close(); return fmt.Errorf("transfer pinned upgrade installer: %w", err)
	}
	if err := stdin.Close(); err != nil { _ = upload.Close(); return fmt.Errorf("finish pinned upgrade installer transfer: %w", err) }
	if err := upload.Wait(); err != nil {
		return fmt.Errorf("remote pinned installer transfer failed: %w %s", err, safeOperationError(errors.New(strings.TrimSpace(stderr.String()))))
	}
	return nil
}

func (a *setupApp) markUpgradeNeedsReconciliation(operationID, detail string) {
	_ = a.setOperationState(operationID, "needs_reconciliation", detail)
	a.setError(errors.New(detail))
	a.appendLog("Remote upgrade outcome is uncertain. Reconnect to the same host and use Reconcile; Setup will inspect the deployment before recommending further action.")
}

func (a *setupApp) inspectUpgradeOutcome(record setupOperationRecord, target *targetConnection) (string, error) {
	if record.RemoteConfigBackupPath == "" {
		return "", errors.New("the protected configuration backup is not durably recorded")
	}
	backupScript, err := existingUpgradeConfigBackupVerificationScript(record.ID, record.Plan.ConfigSHA256, record.Plan.ConfigSizeBytes)
	if err != nil { return "", err }
	backupOutput, err := runLifecycleRemoteScript(target.client, target.useSudo, backupScript, 20*time.Second, 8<<10)
	if err != nil { return "", fmt.Errorf("retained protected configuration backup could not be verified: %w", err) }
	if err := parseLifecycleBackupVerificationOutput(backupOutput, record.ID, record.Plan.ConfigSHA256, record.Plan.ConfigSizeBytes); err != nil { return "", err }
	manifest, _, err := inspectDeploymentManifestOverSSH(target.client, target.useSudo)
	if err != nil { return "", err }
	service, err := inspectExistingServiceOverSSH(target.client, target.useSudo)
	if err != nil { return "", err }
	facts, err := inspectExistingUpgradeFacts(record)
	if err != nil { return "", err }
	if manifest.Profile != "single-node-sqlite" || len(manifest.Nodes) != 1 ||
		manifest.DeploymentID != facts.DeploymentID || manifest.MasterNodeID != facts.MasterNodeID ||
		service.DatabasePath != facts.DatabasePath {
		return "deployment identity, topology or database path changed", nil
	}
	masterVersion := manifestMasterVersion(manifest)
	if masterVersion != facts.AfterMasterVersion || service.Version != facts.AfterMasterVersion {
		return "manifest and active release do not report the pinned upgraded version", nil
	}
	if facts.ServiceState == "active" {
		if service.ActiveState != "active" { return "previously active service is not active", nil }
		if err := verifyExistingUpgradeHealth(target.client, service); err != nil { return "new release is active but health verification failed", err }
	} else if service.ActiveState != "inactive" && service.ActiveState != "failed" && service.ActiveState != "dead" {
		return "new release has an unexpected service state: " + service.ActiveState, nil
	}
	if err := verifyExistingUpgradeSQLite(target.client, service.DatabasePath); err != nil { return "SQLite integrity verification failed", err }
	return "upgraded", nil
}

func manifestMasterVersion(manifest setupDeploymentManifest) string {
	if len(manifest.Nodes) != 1 { return "" }
	for _, component := range manifest.Nodes[0].Components {
		if component.Name == "master" { return component.Version }
	}
	return ""
}

func verifyExistingUpgradeHealth(client *ssh.Client, service setupExistingServiceInfo) error {
	health, err := remoteOutput(client, fmt.Sprintf("curl -fsS --connect-timeout 3 --max-time 8 http://127.0.0.1:%d/api/health", service.APIListenPort))
	if err != nil { return fmt.Errorf("Master API health endpoint failed: %w", err) }
	var response struct { Status string `json:"status"` }
	if err := json.Unmarshal([]byte(health), &response); err != nil || response.Status != "ok" {
		return errors.New("Master API health endpoint did not return status=ok")
	}
	if _, err := remoteOutput(client, fmt.Sprintf("curl -fsS --connect-timeout 3 --max-time 8 http://127.0.0.1:%d/login >/dev/null", service.UIListenPort)); err != nil {
		return fmt.Errorf("Master web login endpoint failed: %w", err)
	}
	return nil
}

func verifyExistingUpgradeSQLite(client *ssh.Client, databasePath string) error {
	if client == nil || !strings.HasPrefix(databasePath, "/var/lib/euryphos/") ||
		strings.ContainsAny(databasePath, "'\\r\\n") || strings.Contains(databasePath, "..") {
		return errors.New("invalid approved SQLite database path")
	}
	command := "test -f " + shellSingleQuote(databasePath) + " && test ! -L " + shellSingleQuote(databasePath) +
		" && sqlite3 -readonly " + shellSingleQuote(databasePath) + " 'PRAGMA integrity_check;'"
	output, err := remoteOutput(client, command)
	if err != nil || strings.TrimSpace(output) != "ok" {
		return fmt.Errorf("SQLite integrity_check did not return ok: %s %v", strings.TrimSpace(output), err)
	}
	return nil
}

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func (a *setupApp) reconcileUpgradeRemote(operationID string, target *targetConnection, reason string) {
	if err := a.updateOperation(operationID, func(current *setupOperationRecord) {
		if current.State == "running" || current.State == "needs_reconciliation" || current.State == "reconciling" {
			current.State = "reconciling"
			current.Reconcile = true
			current.FinishedAt = nil
			current.LastError = safeOperationError(errors.New(reason))
		}
	}); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, "could not journal the start of reconciliation: "+safeOperationError(err))
		return
	}
	record, err := a.journal.Get(operationID)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, "could not read the operation journal during reconciliation: "+safeOperationError(err)); return }
	if err := ensureLifecycleUpgradeLockIdle(target.client, target.useSudo, operationID); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err))
		return
	}
	if record.RemoteConfigBackupPath == "" {
		facts, factsErr := inspectExistingUpgradeFacts(record)
		if factsErr != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(factsErr)); return }
		// The installer is not started until backup metadata is durably journaled.
		// Recover only the backup-first crash window, while the live config still
		// exactly matches the digest reviewed by the operator.
		backupScript, buildErr := existingUpgradeConfigBackupScript(operationID, facts.ConfigSHA256, facts.ConfigMode, facts.ConfigSizeBytes)
		if buildErr != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(buildErr)); return }
		backupOutput, backupErr := runLifecycleRemoteScript(target.client, target.useSudo, backupScript, 30*time.Second, 16<<10)
		if backupErr != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; protected configuration backup recovery failed: "+safeOperationError(backupErr)); return }
		backupPath, parseErr := parseLifecycleBackupOutput(backupOutput, operationID, facts.ConfigSHA256, facts.ConfigSizeBytes)
		if parseErr != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(parseErr)); return }
		if err := a.updateOperation(operationID, func(current *setupOperationRecord) {
			current.RemoteConfigBackupPath = backupPath
			current.RemoteConfigBackupSHA256 = facts.ConfigSHA256
			current.RemoteConfigBackupSizeBytes = facts.ConfigSizeBytes
			current.RemoteConfigBackupMode = "600"
		}); err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; verified backup metadata could not be journaled: "+safeOperationError(err)); return }
		record, err = a.journal.Get(operationID)
		if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; could not reload recovered backup metadata: "+safeOperationError(err)); return }
	}
	facts, err := inspectExistingUpgradeFacts(record)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err)); return }
	backupScript, err := existingUpgradeConfigBackupVerificationScript(operationID, facts.ConfigSHA256, facts.ConfigSizeBytes)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err)); return }
	backupOutput, err := runLifecycleRemoteScript(target.client, target.useSudo, backupScript, 20*time.Second, 8<<10)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; retained protected configuration backup failed verification: "+safeOperationError(err)); return }
	if err := parseLifecycleBackupVerificationOutput(backupOutput, operationID, facts.ConfigSHA256, facts.ConfigSizeBytes); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err)); return
	}
	_ = a.setOperationStep(operationID, "backup_config", "succeeded", "Verified retained root-owned mode-0600 configuration backup with the approved SHA-256.")
	manifest, _, err := inspectDeploymentManifestOverSSH(target.client, target.useSudo)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; could not inspect the deployment manifest: "+safeOperationError(err)); return }
	service, err := inspectExistingServiceOverSSH(target.client, target.useSudo)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; could not inspect the service/config: "+safeOperationError(err)); return }
	if manifest.DeploymentID != facts.DeploymentID || manifest.MasterNodeID != facts.MasterNodeID ||
		manifest.Profile != "single-node-sqlite" || len(manifest.Nodes) != 1 || service.DatabasePath != facts.DatabasePath {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; remote deployment identity or topology differs from the approved operation"); return
	}
	masterVersion := manifestMasterVersion(manifest)
	if masterVersion == facts.AfterMasterVersion && service.Version == facts.AfterMasterVersion {
		if facts.ServiceState == "active" {
			if service.ActiveState != "active" { a.markUpgradeNeedsReconciliation(operationID, reason+"; the previously active service is not active"); return }
			if err := verifyExistingUpgradeHealth(target.client, service); err != nil {
				a.markUpgradeNeedsReconciliation(operationID, reason+"; the new release API/web health check failed: "+safeOperationError(err)); return
			}
		} else if service.ActiveState != "inactive" && service.ActiveState != "failed" && service.ActiveState != "dead" {
			a.markUpgradeNeedsReconciliation(operationID, reason+"; the new release has an unexpected service state: "+service.ActiveState); return
		}
		if err := verifyExistingUpgradeSQLite(target.client, service.DatabasePath); err != nil {
			a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err)); return
		}
		_ = a.setOperationStep(operationID, "execute_installer", "succeeded", "Reconciliation independently confirmed that the pinned upgrade was applied.")
		_ = a.setOperationStep(operationID, "restore_config", "skipped", "The upgrade succeeded; the installer compatibility edits are retained and the original protected config backup remains available.")
		_ = a.setOperationStep(operationID, "verify_result", "succeeded", "Reconciliation confirmed the pinned release, deployment identity, listener health, retained config backup and SQLite integrity.")
		_ = a.setOperationState(operationID, "succeeded", "The installer response was uncertain, but the approved release and all postconditions were independently verified.")
		a.appendLog("Reconciliation confirmed that the approved Euryphos upgrade completed successfully.")
		return
	}
	if masterVersion != facts.MasterVersion || service.Version != facts.MasterVersion {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; the active release and manifest do not match either approved version"); return
	}
	if err := verifyExistingUpgradeSQLite(target.client, service.DatabasePath); err != nil {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; previous database failed integrity verification: "+safeOperationError(err)); return
	}
	if facts.ServiceState == "active" {
		if service.ActiveState != "active" {
			a.markUpgradeNeedsReconciliation(operationID, reason+"; previous release is present but its service is not active"); return
		}
		if err := verifyExistingUpgradeHealth(target.client, service); err != nil {
			a.markUpgradeNeedsReconciliation(operationID, reason+"; previous service failed health verification: "+safeOperationError(err)); return
		}
	} else if service.ActiveState == "active" {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; installer started a service that was inactive before the upgrade"); return
	}
	restoreScript, err := existingUpgradeConfigRestoreScript(operationID, facts.ConfigSHA256, facts.ConfigMode, facts.ConfigSizeBytes)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; could not prepare configuration restoration: "+safeOperationError(err)); return }
	_ = a.setOperationStep(operationID, "restore_config", "running", "Checking whether live config differs only by the installer's documented compatibility edits.")
	output, err := runLifecycleRemoteScript(target.client, target.useSudo, restoreScript, 30*time.Second, 16<<10)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; configuration restore was blocked or failed: "+safeOperationError(err)); return }
	restoreResult, err := parseConfigRestoreOutput(output, facts.ConfigSHA256)
	if err != nil { a.markUpgradeNeedsReconciliation(operationID, reason+"; "+safeOperationError(err)); return }
	_ = a.setOperationStep(operationID, "restore_config", "succeeded", "Protected configuration reconciliation result: "+restoreResult+".")
	serviceAfter, err := inspectExistingServiceOverSSH(target.client, target.useSudo)
	if err != nil || serviceAfter.ConfigSHA256 != facts.ConfigSHA256 {
		a.markUpgradeNeedsReconciliation(operationID, reason+"; original configuration digest could not be confirmed after reconciliation"); return
	}
	if facts.ServiceState == "active" {
		if err := verifyExistingUpgradeHealth(target.client, serviceAfter); err != nil {
			a.markUpgradeNeedsReconciliation(operationID, reason+"; previous service health check failed after config restoration: "+safeOperationError(err)); return
		}
	}
	newState := "failed"
	detail := reason + "; previous release/database remain healthy and the protected configuration was unchanged."
	if restoreResult == "restored" {
		newState = "rolled_back"
		detail = reason + "; previous release/database remain healthy and the documented installer config edits were safely reversed."
	}
	_ = a.setOperationStep(operationID, "execute_installer", "failed", "Reconciliation confirmed that the previous release remained active; the installer was not retried.")
	_ = a.setOperationStep(operationID, "verify_result", "failed", "The approved new release was not activated; the previous release and database passed health/integrity checks.")
	_ = a.setOperationState(operationID, newState, detail)
	a.appendLog("Reconciliation confirmed the previous Euryphos release is healthy. The installer was not retried; create a new plan for another attempt.")
}

func (a *setupApp) reconcileApprovedUpgrade(w http.ResponseWriter, r *http.Request) {
	var req struct { OperationID string `json:"operation_id"` }
	if !decodeSetupJSON(w, r, &req) { return }
	if !setupOperationIDPattern.MatchString(req.OperationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation identity is required"}); return
	}
	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the same existing deployment using fresh verified SSH authentication first"}); return
	}
	if a.installing || a.inspecting {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already using the remote SSH connection"}); return
	}
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the workstation operation journal is unavailable"}); return
	}
	record, err := a.journal.Get(req.OperationID)
	if err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the operation was not found in the workstation journal"}); return
	}
	if record.Kind != "upgrade" || record.State != "needs_reconciliation" || record.ExecutionStartedAt == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "only an interrupted or uncertain upgrade can be reconciled"}); return
	}
	if target.state.Host != record.Target.Host || target.state.Port != record.Target.Port ||
		target.state.Username != record.Target.Username || target.state.Fingerprint == "" ||
		target.state.Fingerprint != record.Target.Fingerprint || target.state.Architecture != record.Target.Architecture ||
		!target.state.CanRoot || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "current SSH connection does not match the journaled target identity"}); return
	}
	if _, err := inspectExistingUpgradeFacts(record); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()}); return
	}
	a.installing = true
	a.operationID = record.ID
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.installing = false
			if a.operationID == record.ID { a.operationID = "" }
			a.mu.Unlock()
		}()
		a.reconcileUpgradeRemote(record.ID, target, "operator requested post-interruption reconciliation")
	}()
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "reconciliation_started", "operation_id": record.ID, "message": "Remote state is being inspected. Setup will not rerun the installer."})
}
