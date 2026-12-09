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
	existingOperationRollbackInputsTimeout = 45 * time.Second
	existingOperationRollbackInputsOutput  = 2048
	existingOperationRollbackInputsPath    = "rollback-inputs"
)

type existingOperationRollbackInputsReceipt struct {
	State         string
	Path          string
	UnitSizeBytes uint64
	UnitSHA256    string
	ConfigSizeBytes uint64
	ConfigSHA256 string
	CapturedAt   time.Time
	ReceiptSHA256 string
}

type existingOperationRollbackInputsDigestPayload struct {
	OperationID            string
	Target                 setupOperationTarget
	ManifestSHA256         string
	LiveIdentitySHA256     string
	ActivationBaselineSHA  string
	QuiescenceReceiptSHA   string
	Path                   string
	UnitSizeBytes          uint64
	UnitSHA256             string
	ConfigSizeBytes        uint64
	ConfigSHA256           string
	CapturedAt             time.Time
}

const existingOperationRollbackInputsScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
previous_release="${2:-}"
unit_sha="${3:-}"
config_sha="${4:-}"
enabled_expected="${5:-}"
nonce="${6:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$previous_release" == /opt/euryphos/releases/* && "$previous_release" != *'/../'* ]] || exit 21
[[ "$unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
[[ "$config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$enabled_expected" == enabled || "$enabled_expected" == disabled ]] || exit 24
[[ "$nonce" =~ ^[a-f0-9]{16}$ ]] || exit 25

data_root='/var/lib/euryphos'
operation_dir="$data_root/staging/$operation_id"
rollback_dir="$operation_dir/rollback-inputs"
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
current_link='/opt/euryphos/current'
[[ -d "$data_root" && ! -L "$data_root" ]] || exit 26
[[ -d "$data_root/staging" && ! -L "$data_root/staging" ]] || exit 27
[[ "$(stat -c '%U:%G:%a' -- "$data_root/staging" 2>/dev/null || true)" == 'root:root:700' ]] || exit 28
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 29
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 30
[[ ! -e "$rollback_dir" && ! -L "$rollback_dir" ]] || exit 31
[[ -L "$current_link" && "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$previous_release" ]] || exit 32
[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 33
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == 'root:root:644:1' ]] || exit 34
[[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$unit_sha" ]] || exit 35
[[ -f "$config_file" && ! -L "$config_file" ]] || exit 36
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 37
[[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$config_sha" ]] || exit 38
[[ "$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)" == loaded ]] || exit 39
[[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == inactive ]] || exit 40
[[ "$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)" == 0 ]] || exit 41
[[ "$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)" == "$enabled_expected" ]] || exit 42

temporary="$operation_dir/.rollback-inputs.$nonce.partial"
[[ ! -e "$temporary" && ! -L "$temporary" ]] || exit 43
install -d -o root -g root -m 0700 -- "$temporary"
sync -f "$operation_dir"
install -o root -g root -m 0600 -- "$unit_file" "$temporary/euryphos.service"
install -o root -g root -m 0600 -- "$config_file" "$temporary/euryphos.env"
unit_size="$(stat -c '%s' -- "$temporary/euryphos.service")"
config_size="$(stat -c '%s' -- "$temporary/euryphos.env")"
[[ "$unit_size" =~ ^[1-9][0-9]{0,5}$ && "$unit_size" -le 65536 ]] || exit 44
[[ "$config_size" =~ ^[1-9][0-9]{0,6}$ && "$config_size" -le 1048576 ]] || exit 45
unit_actual_sha="$(sha256sum -- "$temporary/euryphos.service" | awk '{print $1}')"
config_actual_sha="$(sha256sum -- "$temporary/euryphos.env" | awk '{print $1}')"
[[ "$unit_actual_sha" == "$unit_sha" && "$config_actual_sha" == "$config_sha" ]] || exit 46
[[ "$(stat -c '%U:%G:%a:%h' -- "$temporary/euryphos.service" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 47
[[ "$(stat -c '%U:%G:%a:%h' -- "$temporary/euryphos.env" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 48
sync -f "$temporary/euryphos.service"
sync -f "$temporary/euryphos.env"
sync -f "$temporary"
if ! mv -Tn -- "$temporary" "$rollback_dir"; then exit 49; fi
[[ ! -e "$temporary" && -d "$rollback_dir" && ! -L "$rollback_dir" ]] || exit 50
[[ "$(stat -c '%U:%G:%a' -- "$rollback_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 51
sync -f "$operation_dir"
printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=created\n'
printf '__EURYPHOS_ROLLBACK_INPUTS_PATH__=%s\n' "$rollback_dir"
printf '__EURYPHOS_ROLLBACK_INPUTS_UNIT_SIZE__=%s\n' "$unit_size"
printf '__EURYPHOS_ROLLBACK_INPUTS_UNIT_SHA256__=%s\n' "$unit_actual_sha"
printf '__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SIZE__=%s\n' "$config_size"
printf '__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SHA256__=%s\n' "$config_actual_sha"
printf '__EURYPHOS_ROLLBACK_INPUTS_AT__=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"`

// calculateExistingOperationRollbackInputsReceiptDigest calculates the digest of the captured rollback inputs.
func calculateExistingOperationRollbackInputsReceiptDigest(
	operation setupOperation,
	receipt existingOperationRollbackInputsReceipt,
) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil || record.ActivationBaseline == nil ||
		record.ServiceQuiescedAt == nil || receipt.State != "created" ||
		!setupPlanDigestPattern.MatchString(record.ServiceQuiescenceReceiptSHA256) ||
		receipt.Path != existingOperationStageRoot+"/"+operation.ID+"/"+existingOperationRollbackInputsPath ||
		receipt.CapturedAt.IsZero() || !receipt.CapturedAt.After(*record.ServiceQuiescedAt) ||
		receipt.UnitSizeBytes == 0 || receipt.UnitSizeBytes > 65536 ||
		receipt.ConfigSizeBytes == 0 || receipt.ConfigSizeBytes > 1048576 ||
		receipt.UnitSHA256 != record.ActivationBaseline.ServiceUnitSHA256 ||
		receipt.ConfigSHA256 != record.ActivationBaseline.ConfigSHA256 {
		return "", errors.New("rollback-input receipt differs from the quiesced activation baseline")
	}
	payload := existingOperationRollbackInputsDigestPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		ActivationBaselineSHA: record.ActivationBaseline.Digest,
		QuiescenceReceiptSHA: record.ServiceQuiescenceReceiptSHA256,
		Path: receipt.Path,
		UnitSizeBytes: receipt.UnitSizeBytes,
		UnitSHA256: receipt.UnitSHA256,
		ConfigSizeBytes: receipt.ConfigSizeBytes,
		ConfigSHA256: receipt.ConfigSHA256,
		CapturedAt: receipt.CapturedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode rollback-input receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationRollbackInputs records the verified rollback input receipt.
func recordExistingOperationRollbackInputs(
	operation *setupOperation,
	receipt existingOperationRollbackInputsReceipt,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ServiceQuiescedAt == nil ||
		operation.ExistingOperation.RollbackInputsAt != nil ||
		now.IsZero() || receipt.CapturedAt.IsZero() || receipt.CapturedAt.After(now) {
		return errors.New("approved operation is not ready to record rollback inputs")
	}
	digest, err := calculateExistingOperationRollbackInputsReceiptDigest(*operation, receipt)
	if err != nil {
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("rollback-input receipt fingerprint does not match its contents")
	}
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "rollback_inputs_capture" {
			continue
		}
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("rollback-input journal step is missing, duplicated or not running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.CapturedAt
		operation.Steps[i].Detail = "Exact systemd unit and Euryphos environment files were copied into the private operation staging area and rehashed against the activation baseline. The live files and service were not changed."
	}
	if !found {
		return errors.New("rollback-input journal step is missing")
	}
	at := receipt.CapturedAt.UTC()
	operation.ExistingOperation.RollbackInputsAt = &at
	operation.ExistingOperation.RollbackInputsPath = receipt.Path
	operation.ExistingOperation.RollbackInputsUnitSizeBytes = receipt.UnitSizeBytes
	operation.ExistingOperation.RollbackInputsUnitSHA256 = receipt.UnitSHA256
	operation.ExistingOperation.RollbackInputsConfigSizeBytes = receipt.ConfigSizeBytes
	operation.ExistingOperation.RollbackInputsConfigSHA256 = receipt.ConfigSHA256
	operation.ExistingOperation.RollbackInputsReceiptSHA256 = digest
	operation.Events = appendSetupOperationEvent(operation.Events, at,
		"Captured exact pre-activation systemd unit and configuration rollback inputs in the private staging area.")
	return nil
}

const existingOperationRollbackInputsInspectScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
unit_sha="${2:-}"
config_sha="${3:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 21
[[ "$config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
operation_dir="/var/lib/euryphos/staging/$operation_id"
rollback_dir="$operation_dir/rollback-inputs"
[[ -d /var/lib/euryphos/staging && ! -L /var/lib/euryphos/staging ]] || exit 23
[[ "$(stat -c '%U:%G:%a' -- /var/lib/euryphos/staging 2>/dev/null || true)" == 'root:root:700' ]] || exit 24
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 25
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 26
if [[ ! -e "$rollback_dir" && ! -L "$rollback_dir" ]]; then
  shopt -s nullglob
  partials=("$operation_dir"/.rollback-inputs.*.partial)
  if (("${#partials[@]}" > 0)); then
    printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=partial\\n'
  else
    printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=missing\\n'
  fi
  exit 0
fi
if [[ ! -d "$rollback_dir" || -L "$rollback_dir" ]]; then
  printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'
  exit 0
fi
[[ "$(stat -c '%U:%G:%a' -- "$rollback_dir" 2>/dev/null || true)" == 'root:root:700' ]] || {
  printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0;
}
shopt -s nullglob dotglob
entries=("$rollback_dir"/*)
if (("${#entries[@]}" != 2)); then
  printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0
fi
for file in "${entries[@]}"; do
  name="${file##*/}"
  case "$name" in euryphos.service|euryphos.env) ;; *) printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0 ;; esac
  [[ -f "$file" && ! -L "$file" ]] || { printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0; }
  [[ "$(stat -c '%U:%G:%a:%h' -- "$file" 2>/dev/null || true)" == 'root:root:600:1' ]] || { printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0; }
done
unit_size="$(stat -c '%s' -- "$rollback_dir/euryphos.service")"
config_size="$(stat -c '%s' -- "$rollback_dir/euryphos.env")"
unit_actual_sha="$(sha256sum -- "$rollback_dir/euryphos.service" | awk '{print $1}')"
config_actual_sha="$(sha256sum -- "$rollback_dir/euryphos.env" | awk '{print $1}')"
[[ "$unit_size" =~ ^[1-9][0-9]{0,5}$ && "$unit_size" -le 65536 ]] || { printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0; }
[[ "$config_size" =~ ^[1-9][0-9]{0,6}$ && "$config_size" -le 1048576 ]] || { printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0; }
[[ "$unit_actual_sha" == "$unit_sha" && "$config_actual_sha" == "$config_sha" ]] || { printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=conflict\\n'; exit 0; }
printf '__EURYPHOS_ROLLBACK_INPUTS_STATE__=present\\n'
printf '__EURYPHOS_ROLLBACK_INPUTS_PATH__=%s\\n' "$rollback_dir"
printf '__EURYPHOS_ROLLBACK_INPUTS_UNIT_SIZE__=%s\\n' "$unit_size"
printf '__EURYPHOS_ROLLBACK_INPUTS_UNIT_SHA256__=%s\\n' "$unit_actual_sha"
printf '__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SIZE__=%s\\n' "$config_size"
printf '__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SHA256__=%s\\n' "$config_actual_sha"`

// buildExistingOperationRollbackInputsInspectCommand builds the remote command that inspects rollback inputs.
func buildExistingOperationRollbackInputsInspectCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		!setupPlanIDPattern.MatchString(operation.ID) {
		return "", errors.New("rollback-input inspection is missing its activation baseline")
	}
	args := []string{
		operation.ID,
		operation.ExistingOperation.ActivationBaseline.ServiceUnitSHA256,
		operation.ExistingOperation.ActivationBaseline.ConfigSHA256,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_ROLLBACK_INPUTS_INSPECT'\\n" +
		existingOperationRollbackInputsInspectScript + "\\nEURYPHOS_ROLLBACK_INPUTS_INSPECT", nil
}

// inspectRemoteExistingOperationRollbackInputs inspects rollback inputs on the remote target.
func inspectRemoteExistingOperationRollbackInputs(
	client *ssh.Client,
	operation setupOperation,
	useSudo bool,
) (existingOperationRollbackInputsReceipt, error) {
	command, err := buildExistingOperationRollbackInputsInspectCommand(operation, useSudo)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingOperationRollbackInputsTimeout, existingOperationRollbackInputsOutput)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, fmt.Errorf("inspect private rollback-input directory: %w", err)
	}
	fields := make(map[string]string, 8)
	for _, line := range strings.Split(strings.TrimSpace(output), "\\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 && strings.HasPrefix(parts[0], "__EURYPHOS_ROLLBACK_INPUTS_") {
			if _, duplicate := fields[parts[0]]; duplicate {
				return existingOperationRollbackInputsReceipt{}, errors.New("rollback-input inspection returned duplicate metadata")
			}
			fields[parts[0]] = parts[1]
		}
	}
	state := fields["__EURYPHOS_ROLLBACK_INPUTS_STATE__"]
	if state != "present" {
		if state == "missing" || state == "partial" || state == "conflict" {
			return existingOperationRollbackInputsReceipt{State: state}, nil
		}
		return existingOperationRollbackInputsReceipt{}, errors.New("rollback-input inspection returned an unsupported state")
	}
	unitSize, err := strconv.ParseUint(fields["__EURYPHOS_ROLLBACK_INPUTS_UNIT_SIZE__"], 10, 64)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, errors.New("inspected rollback unit file size is invalid")
	}
	configSize, err := strconv.ParseUint(fields["__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SIZE__"], 10, 64)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, errors.New("inspected rollback configuration file size is invalid")
	}
	receipt := existingOperationRollbackInputsReceipt{
		State: state,
		Path: fields["__EURYPHOS_ROLLBACK_INPUTS_PATH__"],
		UnitSizeBytes: unitSize,
		UnitSHA256: fields["__EURYPHOS_ROLLBACK_INPUTS_UNIT_SHA256__"],
		ConfigSizeBytes: configSize,
		ConfigSHA256: fields["__EURYPHOS_ROLLBACK_INPUTS_CONFIG_SHA256__"],
	}
	if receipt.Path != existingOperationStageRoot+"/"+operation.ID+"/"+existingOperationRollbackInputsPath ||
		!setupPlanDigestPattern.MatchString(receipt.UnitSHA256) ||
		!setupPlanDigestPattern.MatchString(receipt.ConfigSHA256) ||
		receipt.UnitSHA256 != operation.ExistingOperation.ActivationBaseline.ServiceUnitSHA256 ||
		receipt.ConfigSHA256 != operation.ExistingOperation.ActivationBaseline.ConfigSHA256 {
		return existingOperationRollbackInputsReceipt{}, errors.New("inspected rollback-input metadata differs from the saved activation baseline")
	}
	return receipt, nil
}

// buildExistingOperationRollbackInputsCommand builds the remote command that captures rollback inputs.
func buildExistingOperationRollbackInputsCommand(operation setupOperation, nonce string, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ServiceQuiescedAt == nil ||
		operation.ExistingOperation.RollbackInputsAt != nil ||
		!existingOperationStageNoncePattern.MatchString(nonce) {
		return "", errors.New("approved quiesced operation is not ready to capture rollback inputs")
	}
	baseline := operation.ExistingOperation.ActivationBaseline
	args := []string{
		operation.ID, baseline.PreviousReleasePath,
		baseline.ServiceUnitSHA256, baseline.ConfigSHA256,
		baseline.ServiceEnabledState, nonce,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_ROLLBACK_INPUTS'\n" +
		existingOperationRollbackInputsScript + "\nEURYPHOS_ROLLBACK_INPUTS", nil
}

// captureExistingOperationRollbackInputs captures and verifies rollback inputs on the remote target.
func captureExistingOperationRollbackInputs(
	client *ssh.Client,
	operation setupOperation,
	nonce string,
	useSudo bool,
) (existingOperationRollbackInputsReceipt, error) {
	command, err := buildExistingOperationRollbackInputsCommand(operation, nonce, useSudo)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingOperationRollbackInputsTimeout, existingOperationRollbackInputsOutput)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, fmt.Errorf("capture exact unit/configuration rollback inputs: %w", err)
	}
	fields := make(map[string]string, 8)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 && strings.HasPrefix(parts[0], "__EURYPHOS_ROLLBACK_INPUTS_") {
			if _, duplicate := fields[parts[0]]; duplicate {
				return existingOperationRollbackInputsReceipt{}, errors.New("rollback-input result contains duplicate metadata")
			}
			fields[parts[0]] = parts[1]
		}
	}
	value := func(name string) string { return fields["__EURYPHOS_ROLLBACK_INPUTS_"+name+"__"] }
	unitSize, err := strconv.ParseUint(value("UNIT_SIZE"), 10, 64)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, errors.New("rollback unit file size is missing or invalid")
	}
	configSize, err := strconv.ParseUint(value("CONFIG_SIZE"), 10, 64)
	if err != nil {
		return existingOperationRollbackInputsReceipt{}, errors.New("rollback configuration file size is missing or invalid")
	}
	capturedAt, err := time.Parse(time.RFC3339Nano, value("AT"))
	if err != nil || value("STATE") != "created" {
		return existingOperationRollbackInputsReceipt{}, errors.New("remote rollback-input capture did not return a confirmed timestamp and state")
	}
	receipt := existingOperationRollbackInputsReceipt{
		State: value("STATE"),
		Path: value("PATH"),
		UnitSizeBytes: unitSize,
		UnitSHA256: value("UNIT_SHA256"),
		ConfigSizeBytes: configSize,
		ConfigSHA256: value("CONFIG_SHA256"),
		CapturedAt: capturedAt.UTC(),
	}
	if _, err := calculateExistingOperationRollbackInputsReceiptDigest(operation, receipt); err != nil {
		return existingOperationRollbackInputsReceipt{}, err
	}
	return receipt, nil
}
