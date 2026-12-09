package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationServiceQuiescenceTimeout = 75 * time.Second
	existingOperationServiceQuiescenceOutput  = 2048
)

type existingOperationServiceQuiescenceReceipt struct {
	Mode          string
	QuiescedAt    time.Time
	PreviousPath  string
	UnitSHA256    string
	ConfigSHA256  string
	EnabledState  string
	ReceiptSHA256 string
}

type existingOperationServiceQuiescenceDigestPayload struct {
	OperationID          string
	Target               setupOperationTarget
	ManifestSHA256       string
	LiveIdentitySHA256   string
	ActivationBaseline   string
	Mode                 string
	PreviousReleasePath  string
	PreviousReleaseSHA   string
	ServiceUnitSHA256    string
	ConfigSHA256         string
	ServiceEnabledState  string
	ServiceActiveAfter   string
	ServiceMainPIDAfter  uint64
	QuiescedAt           time.Time
}

const existingOperationServiceQuiescenceScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
previous_release="${2:-}"
previous_binary_sha="${3:-}"
unit_sha="${4:-}"
config_sha="${5:-}"
enabled_expected="${6:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$previous_release" == /opt/euryphos/releases/* && "$previous_release" != *'/../'* ]] || exit 21
[[ "$previous_binary_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
[[ "$unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 24
[[ "$enabled_expected" == enabled || "$enabled_expected" == disabled ]] || exit 25

current_link='/opt/euryphos/current'
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
[[ -L "$current_link" ]] || exit 26
current_target="$(readlink -f -- "$current_link" 2>/dev/null || true)"
[[ "$current_target" == "$previous_release" ]] || exit 27
[[ -d "$previous_release" && ! -L "$previous_release" ]] || exit 28
[[ "$(sha256sum -- "$previous_release/euryphos-server" | awk '{print $1}')" == "$previous_binary_sha" ]] || exit 29
[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 30
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == 'root:root:644:1' ]] || exit 31
[[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$unit_sha" ]] || exit 32
[[ -f "$config_file" && ! -L "$config_file" ]] || exit 33
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 34
[[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$config_sha" ]] || exit 35

load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
enabled_state="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
[[ "$load_state" == loaded && "$active_state" == active && "$main_pid" =~ ^[1-9][0-9]*$ ]] || exit 36
[[ "$enabled_state" == "$enabled_expected" ]] || exit 37

timeout -k 5 60 systemctl stop euryphos.service
stopped=0
for attempt in $(seq 1 50); do
  active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
  main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
  if [[ "$active_state" == inactive && "$main_pid" == 0 ]]; then
    stopped=1
    break
  fi
  [[ "$active_state" != failed && "$active_state" != activating && "$active_state" != reloading ]] || exit 38
  sleep 1
done
[[ "$stopped" -eq 1 ]] || exit 39
[[ "$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)" == loaded ]] || exit 40
[[ "$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)" == "$enabled_expected" ]] || exit 41
[[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$previous_release" ]] || exit 42
[[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$unit_sha" ]] || exit 43
[[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$config_sha" ]] || exit 44
printf '__EURYPHOS_QUIESCENCE_STATE__=stopped\n'
printf '__EURYPHOS_QUIESCENCE_PREVIOUS_PATH__=%s\n' "$previous_release"
printf '__EURYPHOS_QUIESCENCE_UNIT_SHA256__=%s\n' "$unit_sha"
printf '__EURYPHOS_QUIESCENCE_CONFIG_SHA256__=%s\n' "$config_sha"
printf '__EURYPHOS_QUIESCENCE_ENABLED__=%s\n' "$enabled_expected"
printf '__EURYPHOS_QUIESCENCE_ACTIVE__=inactive\n'
printf '__EURYPHOS_QUIESCENCE_PID__=0\n'
printf '__EURYPHOS_QUIESCENCE_AT__=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"`

// calculateExistingOperationServiceQuiescenceReceiptDigest calculates the digest of the service quiescence receipt.
func calculateExistingOperationServiceQuiescenceReceiptDigest(
	operation setupOperation,
	receipt existingOperationServiceQuiescenceReceipt,
	inspection existingOperationActivationInspection,
) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil || record.ActivationBaseline == nil ||
		receipt.QuiescedAt.IsZero() || !receipt.QuiescedAt.After(record.ActivationBaseline.CapturedAt) ||
		receipt.PreviousPath != record.ActivationBaseline.PreviousReleasePath ||
		receipt.UnitSHA256 != record.ActivationBaseline.ServiceUnitSHA256 ||
		receipt.ConfigSHA256 != record.ActivationBaseline.ConfigSHA256 ||
		receipt.EnabledState != record.ActivationBaseline.ServiceEnabledState ||
		inspection.ServiceLoadState != "loaded" || inspection.ServiceActiveState != "inactive" ||
		inspection.ServiceMainPID != 0 || inspection.ServiceEnabledState != record.ActivationBaseline.ServiceEnabledState {
		return "", errors.New("service-quiescence receipt does not match the inactive service and saved activation baseline")
	}
	if receipt.Mode != "stopped_active" && receipt.Mode != "preserved_inactive" {
		return "", errors.New("service-quiescence mode is invalid")
	}
	if (record.ActivationBaseline.ServiceActiveState == "active" && receipt.Mode != "stopped_active") ||
		(record.ActivationBaseline.ServiceActiveState == "inactive" && receipt.Mode != "preserved_inactive") {
		return "", errors.New("service-quiescence mode differs from the originally observed service state")
	}
	if err := validateFinalRollbackSnapshotInspection(operation, inspection); err != nil {
		return "", fmt.Errorf("validate post-quiescence service and data state: %w", err)
	}
	if inspection.PreviousReleaseVersion != record.ActivationBaseline.PreviousReleaseVersion ||
		inspection.PreviousBinarySize != record.ActivationBaseline.PreviousBinarySize ||
		inspection.PreviousBinarySHA256 != record.ActivationBaseline.PreviousBinarySHA256 {
		return "", errors.New("the previous active release identity changed during service quiescence")
	}
	payload := existingOperationServiceQuiescenceDigestPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		ActivationBaseline: record.ActivationBaseline.Digest,
		Mode: receipt.Mode,
		PreviousReleasePath: receipt.PreviousPath,
		PreviousReleaseSHA: record.ActivationBaseline.PreviousBinarySHA256,
		ServiceUnitSHA256: receipt.UnitSHA256,
		ConfigSHA256: receipt.ConfigSHA256,
		ServiceEnabledState: receipt.EnabledState,
		ServiceActiveAfter: inspection.ServiceActiveState,
		ServiceMainPIDAfter: inspection.ServiceMainPID,
		QuiescedAt: receipt.QuiescedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode service-quiescence receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationServiceQuiescence records the verified service quiescence receipt.
func recordExistingOperationServiceQuiescence(
	operation *setupOperation,
	receipt existingOperationServiceQuiescenceReceipt,
	inspection existingOperationActivationInspection,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ServiceQuiescedAt != nil ||
		now.IsZero() || receipt.QuiescedAt.IsZero() || receipt.QuiescedAt.After(now) {
		return errors.New("approved operation is not ready to record service quiescence")
	}
	digest, err := calculateExistingOperationServiceQuiescenceReceiptDigest(*operation, receipt, inspection)
	if err != nil {
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("service-quiescence receipt fingerprint does not match its contents")
	}
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "service_quiescence" {
			continue
		}
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("service-quiescence journal step is missing, duplicated or not running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.QuiescedAt
		if receipt.Mode == "stopped_active" {
			operation.Steps[i].Detail = "The previously active Euryphos service was stopped after explicit operator confirmation. The old release link, systemd unit, configuration and enabled state remain unchanged; no database or release file was changed."
		} else {
			operation.Steps[i].Detail = "The Euryphos service was already inactive in the approved activation baseline and remains inactive. Setup did not start or stop the service."
		}
	}
	if !found {
		return errors.New("service-quiescence journal step is missing")
	}
	at := receipt.QuiescedAt.UTC()
	operation.ExistingOperation.ServiceQuiescedAt = &at
	operation.ExistingOperation.ServiceQuiescenceMode = receipt.Mode
	operation.ExistingOperation.ServiceQuiescenceReceiptSHA256 = digest
	operation.Events = appendSetupOperationEvent(operation.Events, at,
		"Service quiescence confirmed ("+receipt.Mode+"); no release link, unit, configuration or SQLite file was changed.")
	// The journal store validates the complete operation atomically on update.
	// This helper validates the quiescence slice and can also be unit-tested
	// independently of the preceding release-staging fixtures.
	return nil
}

// buildExistingOperationServiceQuiescenceCommand builds the remote command that quiesces the deployment service.
func buildExistingOperationServiceQuiescenceCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ActivationBaseline.ServiceActiveState != "active" ||
		operation.ExistingOperation.ServiceQuiescedAt != nil {
		return "", errors.New("approved operation does not require a new active-service quiescence")
	}
	baseline := operation.ExistingOperation.ActivationBaseline
	args := []string{
		operation.ID, baseline.PreviousReleasePath, baseline.PreviousBinarySHA256,
		baseline.ServiceUnitSHA256, baseline.ConfigSHA256, baseline.ServiceEnabledState,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_SERVICE_QUIESCENCE'\n" +
		existingOperationServiceQuiescenceScript + "\nEURYPHOS_SERVICE_QUIESCENCE", nil
}

// quiesceExistingOperationService quiesces the deployment service and verifies its stopped state.
func quiesceExistingOperationService(
	client *ssh.Client,
	operation setupOperation,
	useSudo bool,
) (existingOperationServiceQuiescenceReceipt, error) {
	command, err := buildExistingOperationServiceQuiescenceCommand(operation, useSudo)
	if err != nil {
		return existingOperationServiceQuiescenceReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingOperationServiceQuiescenceTimeout, existingOperationServiceQuiescenceOutput)
	if err != nil {
		return existingOperationServiceQuiescenceReceipt{}, fmt.Errorf("stop approved active Euryphos service for maintenance: %w", err)
	}
	fields := make(map[string]string, 8)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 && strings.HasPrefix(parts[0], "__EURYPHOS_QUIESCENCE_") {
			if _, duplicate := fields[parts[0]]; duplicate {
				return existingOperationServiceQuiescenceReceipt{}, errors.New("service-quiescence response contains duplicate metadata")
			}
			fields[parts[0]] = parts[1]
		}
	}
	value := func(name string) string { return fields["__EURYPHOS_QUIESCENCE_"+name+"__"] }
	at, err := time.Parse(time.RFC3339Nano, value("AT"))
	if err != nil || value("STATE") != "stopped" ||
		value("PREVIOUS_PATH") != operation.ExistingOperation.ActivationBaseline.PreviousReleasePath ||
		value("UNIT_SHA256") != operation.ExistingOperation.ActivationBaseline.ServiceUnitSHA256 ||
		value("CONFIG_SHA256") != operation.ExistingOperation.ActivationBaseline.ConfigSHA256 ||
		value("ENABLED") != operation.ExistingOperation.ActivationBaseline.ServiceEnabledState ||
		value("ACTIVE") != "inactive" || value("PID") != "0" {
		return existingOperationServiceQuiescenceReceipt{}, errors.New("remote service-quiescence response is incomplete or differs from the approved baseline")
	}
	return existingOperationServiceQuiescenceReceipt{
		Mode: "stopped_active", QuiescedAt: at.UTC(),
		PreviousPath: value("PREVIOUS_PATH"), UnitSHA256: value("UNIT_SHA256"),
		ConfigSHA256: value("CONFIG_SHA256"), EnabledState: value("ENABLED"),
	}, nil
}

// readOnlyQuiescedServiceReceipt returns the verified receipt for a stopped deployment service.
func readOnlyQuiescedServiceReceipt(
	operation setupOperation,
	inspection existingOperationActivationInspection,
	now time.Time,
) (existingOperationServiceQuiescenceReceipt, error) {
	if operation.ExistingOperation == nil || operation.ExistingOperation.ActivationBaseline == nil {
		return existingOperationServiceQuiescenceReceipt{}, errors.New("saved activation baseline is unavailable")
	}
	baseline := operation.ExistingOperation.ActivationBaseline
	if baseline.ServiceActiveState != "inactive" || inspection.ServiceActiveState != "inactive" ||
		inspection.ServiceMainPID != 0 || inspection.ServiceLoadState != "loaded" ||
		inspection.ServiceEnabledState != baseline.ServiceEnabledState ||
		inspection.PreviousReleasePath != baseline.PreviousReleasePath ||
		inspection.PreviousReleaseVersion != baseline.PreviousReleaseVersion ||
		inspection.PreviousBinarySize != baseline.PreviousBinarySize ||
		inspection.PreviousBinarySHA256 != baseline.PreviousBinarySHA256 ||
		inspection.ServiceUnitSHA256 != baseline.ServiceUnitSHA256 ||
		inspection.ConfigSHA256 != baseline.ConfigSHA256 ||
		inspection.DatabasePath != baseline.DatabasePath ||
		inspection.SQLiteUserVersion != baseline.SQLiteUserVersion {
		return existingOperationServiceQuiescenceReceipt{}, errors.New("the service is not already inactive in the saved activation baseline or another live identity changed")
	}
	return existingOperationServiceQuiescenceReceipt{
		Mode: "preserved_inactive", QuiescedAt: now.UTC(),
		PreviousPath: baseline.PreviousReleasePath,
		UnitSHA256: baseline.ServiceUnitSHA256,
		ConfigSHA256: baseline.ConfigSHA256,
		EnabledState: baseline.ServiceEnabledState,
	}, nil
}

