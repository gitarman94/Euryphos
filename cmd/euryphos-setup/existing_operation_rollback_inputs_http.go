package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
)

// markRollbackInputsUnknown marks rollback input capture as unknown after an interrupted request.
func (a *setupApp) markRollbackInputsUnknown(operationID, reason string) {
	if a == nil || a.journal == nil {
		return
	}
	_ = a.journal.update(operationID, func(current *setupOperation) error {
		if current.Kind != "existing_operation" || current.ExistingOperation == nil {
			return errors.New("existing-deployment operation is unavailable")
		}
		now := time.Now().UTC()
		current.Status = setupOperationInterrupted
		current.RequiresInspection = true
		current.LastError = "The exact unit/configuration rollback-input capture outcome could not be confirmed. Inspect the private operation directory over the verified SSH connection before any retry."
		for i := range current.Steps {
			if current.Steps[i].Name == "rollback_inputs_capture" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "Setup could not confirm whether both private rollback files were atomically captured. The live unit/configuration, release link, service and database were not changed. Manual inspection is required."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Rollback-input capture outcome is uncertain; manual inspection is required. "+boundedSetupDetail(reason, 220))
		return nil
	})
}

// validateRollbackInputsBaseline validates the baseline required for rollback input capture.
func validateRollbackInputsBaseline(operation setupOperation, inspection existingOperationActivationInspection) error {
	record := operation.ExistingOperation
	if record == nil || record.ActivationBaseline == nil || record.ServiceQuiescedAt == nil {
		return errors.New("activation baseline and verified service quiescence are required")
	}
	if err := validateFinalRollbackSnapshotInspection(operation, inspection); err != nil {
		return err
	}
	if inspection.PreviousReleaseVersion != record.ActivationBaseline.PreviousReleaseVersion ||
		inspection.PreviousBinarySize != record.ActivationBaseline.PreviousBinarySize ||
		inspection.PreviousBinarySHA256 != record.ActivationBaseline.PreviousBinarySHA256 ||
		inspection.ServiceUnitSHA256 != record.ActivationBaseline.ServiceUnitSHA256 ||
		inspection.ConfigSHA256 != record.ActivationBaseline.ConfigSHA256 {
		return errors.New("the current release, service unit or configuration differs from the approved rollback baseline")
	}
	return nil
}

// captureExistingDeploymentRollbackInputs captures rollback inputs for the approved deployment.
func (a *setupApp) captureExistingDeploymentRollbackInputs(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	operationID := strings.TrimSpace(r.URL.Query().Get("operation_id"))
	if !setupPlanIDPattern.MatchString(operationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID is required"})
		return
	}
	var operation setupOperation
	found := false
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation, found = candidate, true
			break
		}
	}
	now := time.Now().UTC()
	if !found || operation.Kind != "existing_operation" || operation.ExistingOperation == nil {
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved existing-deployment operation was not found"})
		return
	}
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	record := operation.ExistingOperation
	if operation.Status != setupOperationApproved || operation.RequiresInspection ||
		record.ActivationBaseline == nil || record.ServiceQuiescedAt == nil ||
		!successfulExistingOperationStep(operation, "service_quiescence") ||
		record.RollbackInputsAt != nil || record.FinalRollbackBackupName != "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "an approved quiesced operation without a rollback-input or final-snapshot attempt is required"})
		return
	}
	if err := validateExistingOperationActivationBaseline(operation, *record.ActivationBaseline); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved activation baseline is invalid: " + err.Error()})
		return
	}
	if err := validateFreshExistingOperationPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a fresh approved preflight is required before rollback-input capture: " + err.Error()})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the approved existing server through its verified SSH session"})
		return
	}
	if target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version || target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the active SSH target, initiating account, platform or host-key fingerprint differs from the approved operation"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	offHost, err := hashExistingOperationOffHostUpload(w, r, operation)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil || calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest could not be revalidated against the approved review"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil || calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 ||
		live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the live server identity, SQLite health or recovery headroom no longer matches the approved review"})
		return
	}
	originalBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil || originalBackup.SizeBytes != operation.BackupSizeBytes ||
		originalBackup.SHA256 != operation.BackupSHA256 ||
		offHost.SizeBytes != originalBackup.SizeBytes || offHost.SHA256 != originalBackup.SHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the same-host and reselected off-host recovery copies no longer match"})
		return
	}
	before, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not inspect the quiesced server before rollback-input capture"})
		return
	}
	if err := validateRollbackInputsBaseline(operation, before); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil || current.ExistingOperation.ActivationBaseline == nil ||
			current.ExistingOperation.ActivationBaseline.Digest != record.ActivationBaseline.Digest ||
			current.ExistingOperation.ServiceQuiescenceReceiptSHA256 != record.ServiceQuiescenceReceiptSHA256 ||
			current.ExistingOperation.RollbackInputsAt != nil || current.ExistingOperation.FinalRollbackBackupName != "" {
			return errors.New("the approved baseline or service-quiescence receipt changed before rollback-input capture")
		}
		for _, step := range current.Steps {
			if step.Name == "rollback_inputs_capture" {
				return errors.New("a rollback-input capture attempt already exists; inspect the target rather than retrying")
			}
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for a rollback-input capture step")
		}
		startedAt := time.Now().UTC()
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "rollback_inputs_capture", Status: "running", StartedAt: &startedAt,
			Detail: "Capturing byte-for-byte rollback copies of the exact systemd unit and Euryphos environment file into a private root-only operation directory. No live file, release link, service or database will be changed.",
		})
		current.Events = appendSetupOperationEvent(current.Events, startedAt,
			"Private unit/configuration rollback-input capture started after service quiescence.")
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation = candidate
			break
		}
	}

	var nonceBytes [8]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		a.markRollbackInputsUnknown(operationID, "Could not generate a unique rollback-input capture identifier.")
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not generate a capture identifier; inspect the target directory"})
		return
	}
	receipt, err := captureExistingOperationRollbackInputs(client, operation, hex.EncodeToString(nonceBytes[:]), useSudo)
	if err != nil {
		a.markRollbackInputsUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "rollback-input capture was not confirmed; the operation is marked for inspection and will not retry automatically"})
		return
	}
	after, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.markRollbackInputsUnknown(operationID, "post-capture read-only inspection failed: "+err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "post-capture service and data state could not be confirmed; manual inspection is required"})
		return
	}
	if err := validateRollbackInputsBaseline(operation, after); err != nil {
		a.markRollbackInputsUnknown(operationID, err.Error())
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the activation baseline changed after rollback-input capture; manual inspection is required"})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation && target.state.Host == operation.Target.Host &&
		target.state.Port == operation.Target.Port && target.state.Username == operation.Target.Username &&
		target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		a.markRollbackInputsUnknown(operationID, "verified SSH session changed after rollback-input capture")
		writeSetup(w, http.StatusConflict, apiResponse{"error": "SSH session changed after capture; inspect the rollback-input directory before continuing"})
		return
	}

	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationBaseline == nil ||
			current.ExistingOperation.ActivationBaseline.Digest != record.ActivationBaseline.Digest ||
			current.ExistingOperation.RollbackInputsAt != nil {
			return errors.New("the operation changed before rollback-input evidence could be persisted")
		}
		return recordExistingOperationRollbackInputs(current, receipt, time.Now().UTC())
	})
	if err != nil {
		a.markRollbackInputsUnknown(operationID, "rollback-input receipt could not be durably persisted: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "rollback-input receipt could not be saved; inspect the target before any further action"})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Captured exact unit/config rollback inputs for operation "+operationID+". No live files, service state, release link or SQLite database was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "rollback_inputs_captured",
		"operation": updated,
		"rollback_inputs_path": receipt.Path,
		"unit_sha256": receipt.UnitSHA256,
		"config_sha256": receipt.ConfigSHA256,
		"receipt_sha256": updated.ExistingOperation.RollbackInputsReceiptSHA256,
		"final_snapshot_enabled": false,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The exact systemd unit and Euryphos environment file are saved privately for rollback. Live files, service state, release link and SQLite database were not changed. Capture the final SQLite snapshot next.",
	})
}

// inspectExistingDeploymentRollbackInputs inspects the captured rollback inputs on the remote target.
func (a *setupApp) inspectExistingDeploymentRollbackInputs(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	operationID := strings.TrimSpace(r.URL.Query().Get("operation_id"))
	if !setupPlanIDPattern.MatchString(operationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID is required"})
		return
	}
	var operation setupOperation
	found := false
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation, found = candidate, true
			break
		}
	}
	if !found || operation.Kind != "existing_operation" || operation.ExistingOperation == nil {
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved existing-deployment operation was not found"})
		return
	}
	if operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ServiceQuiescedAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.ServiceQuiescenceReceiptSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a saved activation baseline and service-quiescence receipt are required"})
		return
	}

	a.mu.Lock()
	target := a.target
	record := operation.ExistingOperation
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation ||
		target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version || target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same verified SSH target before inspecting rollback inputs"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	receipt, err := inspectRemoteExistingOperationRollbackInputs(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the private rollback-input directory"})
		return
	}
	state := receipt.State
	verified := false
	requiresInspection := false
	message := ""
	switch state {
	case "missing":
		if record.RollbackInputsAt != nil {
			state = "conflict"
			requiresInspection = true
			message = "The workstation has a saved rollback-input receipt, but the remote directory is missing. Manual inspection is required."
		} else {
			message = "No unit/configuration rollback-input directory was found. No remote file was changed."
		}
	case "partial":
		requiresInspection = true
		message = "An incomplete rollback-input capture directory exists. It was not deleted or replaced; manual inspection is required."
	case "conflict":
		requiresInspection = true
		message = "The rollback-input path contains unexpected or mismatched objects. Nothing was changed; manual inspection is required."
	case "present":
		if record.RollbackInputsAt == nil {
			state = "present_unrecorded"
			requiresInspection = true
			message = "Both rollback files exist and match the baseline hashes, but this workstation has no durable receipt for them. They were not adopted; manual inspection is required."
		} else {
			receipt.CapturedAt = record.RollbackInputsAt.UTC()
			digest, digestErr := calculateExistingOperationRollbackInputsReceiptDigest(operation, receipt)
			verified = digestErr == nil &&
				receipt.Path == record.RollbackInputsPath &&
				receipt.UnitSizeBytes == record.RollbackInputsUnitSizeBytes &&
				receipt.UnitSHA256 == record.RollbackInputsUnitSHA256 &&
				receipt.ConfigSizeBytes == record.RollbackInputsConfigSizeBytes &&
				receipt.ConfigSHA256 == record.RollbackInputsConfigSHA256 &&
				digest == record.RollbackInputsReceiptSHA256
			if verified {
				state = "verified"
				message = "The private unit/configuration rollback-input copies match the exact saved receipt and activation baseline. No live file was changed."
			} else {
				state = "conflict"
				requiresInspection = true
				message = "The rollback-input files no longer match the saved workstation receipt. Manual inspection is required."
			}
		}
	default:
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "rollback-input inspection returned an unsupported state"})
		return
	}
	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation && target.state.Host == operation.Target.Host &&
		target.state.Port == operation.Target.Port && target.state.Username == operation.Target.Username &&
		target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only rollback-input inspection for operation "+operationID+" returned state "+state+". No live or private remote file was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"rollback_inputs_path": receipt.Path,
		"unit_size_bytes": receipt.UnitSizeBytes,
		"unit_sha256": receipt.UnitSHA256,
		"config_size_bytes": receipt.ConfigSizeBytes,
		"config_sha256": receipt.ConfigSHA256,
		"receipt_verified": verified,
		"requires_manual_inspection": requiresInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
