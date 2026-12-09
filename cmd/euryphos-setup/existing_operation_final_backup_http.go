package main

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

// markFinalRollbackBackupUnknown marks the final rollback backup as unknown after an interrupted request.
func (a *setupApp) markFinalRollbackBackupUnknown(operationID, reason string) {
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
		current.LastError = "The stopped-service final SQLite rollback snapshot outcome could not be confirmed. Inspect the deterministic backup file over the verified SSH connection before any retry."
		for i := range current.Steps {
			if current.Steps[i].Name == "final_recovery_snapshot" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation could not confirm the protected SQLite backup result. The Euryphos service was already inactive and no service control was issued. Manual inspection is required."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Final rollback snapshot outcome is uncertain; manual inspection is required. "+boundedSetupDetail(reason, 220))
		return nil
	})
}

// validateFinalRollbackSnapshotInspection validates the remote rollback snapshot inspection result.
func validateFinalRollbackSnapshotInspection(
	operation setupOperation,
	current existingOperationActivationInspection,
) error {
	record := operation.ExistingOperation
	if record == nil || record.ActivationBaseline == nil {
		return errors.New("a saved activation baseline is required")
	}
	baseline := record.ActivationBaseline
	if current.PreviousReleasePath != baseline.PreviousReleasePath ||
		current.PreviousReleaseVersion != baseline.PreviousReleaseVersion ||
		current.PreviousBinarySHA256 != baseline.PreviousBinarySHA256 ||
		current.PreviousBinarySize != baseline.PreviousBinarySize {
		return errors.New("the currently selected old release differs from the saved activation baseline")
	}
	if current.TargetReleasePath != baseline.TargetReleasePath ||
		current.TargetReleaseVersion != baseline.TargetReleaseVersion ||
		current.TargetReleaseManifest != baseline.TargetReleaseManifest {
		return errors.New("the inactive target release differs from the saved activation baseline")
	}
	if current.ServiceLoadState != "loaded" || current.ServiceActiveState != "inactive" ||
		current.ServiceMainPID != 0 || current.ServiceEnabledState != baseline.ServiceEnabledState {
		return errors.New("the Euryphos service must already be stably inactive and retain its original enabled state")
	}
	if current.ServiceUnitSHA256 != baseline.ServiceUnitSHA256 ||
		current.ConfigSHA256 != baseline.ConfigSHA256 {
		return errors.New("the systemd unit or Euryphos configuration changed after activation baseline capture")
	}
	if current.DatabasePath != baseline.DatabasePath ||
		current.SQLiteUserVersion != baseline.SQLiteUserVersion {
		return errors.New("the live SQLite path or schema version changed after activation baseline capture")
	}
	if current.DatabaseSizeBytes == 0 || !setupPlanDigestPattern.MatchString(current.DatabaseSHA256) {
		return errors.New("the stopped-service SQLite database identity is incomplete")
	}
	return nil
}

// createFinalRollbackSnapshot creates and verifies the final rollback snapshot.
func (a *setupApp) createFinalRollbackSnapshot(w http.ResponseWriter, r *http.Request) {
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
	record := operation.ExistingOperation
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	if operation.Status != setupOperationApproved || operation.RequiresInspection ||
		record.ActivationBaseline == nil ||
		!successfulExistingOperationStep(operation, "activation_preflight") ||
		record.ServiceQuiescedAt == nil ||
		!setupPlanDigestPattern.MatchString(record.ServiceQuiescenceReceiptSHA256) ||
		!successfulExistingOperationStep(operation, "service_quiescence") ||
		record.RollbackInputsAt == nil ||
		!setupPlanDigestPattern.MatchString(record.RollbackInputsReceiptSHA256) ||
		!successfulExistingOperationStep(operation, "rollback_inputs_capture") {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a valid approved operation, saved activation baseline and confirmed inactive service are required"})
		return
	}
	if record.FinalRollbackBackupAt != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a final rollback snapshot is already recorded; verify its off-host copy instead of creating another"})
		return
	}
	if record.FinalRollbackBackupName != "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a final rollback snapshot attempt already exists; inspect the deterministic backup filename rather than retrying"})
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

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest before final rollback snapshot"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; final rollback snapshot is blocked"})
		return
	}

	inspection, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not read the current service and SQLite state over the verified SSH connection"})
		return
	}
	if err := validateFinalRollbackSnapshotInspection(operation, inspection); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	// Verify the original same-host snapshot still exists and matches the
	// approved review before creating the final stopped-service snapshot.
	oldBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil || oldBackup.SHA256 != operation.BackupSHA256 ||
		oldBackup.SizeBytes != operation.BackupSizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the original same-host recovery snapshot no longer matches the approved review"})
		return
	}

	activationAt := time.Now().UTC()
	name, err := existingOperationFinalBackupName(operation, activationAt)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not derive a deterministic final rollback snapshot name"})
		return
	}
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil || current.ExistingOperation.ActivationBaseline == nil ||
			current.ExistingOperation.FinalRollbackBackupAt != nil ||
			current.ExistingOperation.FinalRollbackBackupName != "" {
			return errors.New("the approved operation changed before final snapshot capture")
		}
		current.ExistingOperation.FinalRollbackBackupName = name
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "final_recovery_snapshot", Status: "running", StartedAt: &activationAt,
			Detail: "Creating a final SQLite online-backup snapshot while the systemd service is already inactive. Setup will not stop or start the service.",
		})
		current.Events = appendSetupOperationEvent(current.Events, activationAt,
			"Final stopped-service rollback snapshot requested; the service was checked inactive before SQLite backup.")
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

	receipt, err := createRemoteExistingOperationFinalBackup(client, operation, name, useSudo)
	if err != nil {
		a.markFinalRollbackBackupUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "final rollback snapshot was not confirmed; the operation is marked for inspection and will not retry automatically"})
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
		a.markFinalRollbackBackupUnknown(operationID, "verified SSH session changed after final snapshot creation")
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH session changed after snapshot creation; inspect the deterministic backup before continuing"})
		return
	}

	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil || current.Status != setupOperationApproved ||
			current.RequiresInspection || current.ExistingOperation.FinalRollbackBackupName != name ||
			current.ExistingOperation.FinalRollbackBackupAt != nil {
			return errors.New("the operation changed before final rollback snapshot receipt persistence")
		}
		return recordExistingOperationFinalBackup(current, receipt, time.Now().UTC())
	})
	if err != nil {
		a.markFinalRollbackBackupUnknown(operationID, "snapshot receipt could not be durably persisted: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the final rollback snapshot receipt could not be safely saved; the operation requires inspection"})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Created final stopped-service SQLite rollback snapshot "+receipt.Name+" for operation "+operationID+". The service was already inactive; Setup did not stop or start it.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "final_rollback_snapshot_created",
		"operation": updated,
		"backup_name": receipt.Name,
		"backup_path": receipt.Path,
		"backup_size_bytes": receipt.SizeBytes,
		"backup_sha256": receipt.SHA256,
		"backup_receipt_sha256": updated.ExistingOperation.FinalRollbackBackupReceiptSHA256,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "A final SQLite rollback snapshot was verified while Euryphos was already inactive. Reselect the exact off-host copy to complete recovery verification. No service control or database mutation was performed.",
	})
}

// verifyFinalRollbackSnapshotOffHost verifies that the rollback snapshot exists off the deployment host.
func (a *setupApp) verifyFinalRollbackSnapshotOffHost(w http.ResponseWriter, r *http.Request) {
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
	record := operation.ExistingOperation
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	if operation.Status != setupOperationApproved || operation.RequiresInspection ||
		record.FinalRollbackBackupAt == nil || record.FinalRollbackBackupName == "" ||
		!setupPlanDigestPattern.MatchString(record.FinalRollbackBackupReceiptSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a saved final rollback snapshot is required before off-host verification"})
		return
	}
	if record.FinalRollbackOffHostVerifiedAt != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the final rollback off-host copy is already verified"})
		return
	}
	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation ||
		target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version || target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same verified SSH target before off-host final backup verification"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		for i := range current.Steps {
			if current.Steps[i].Name != "final_recovery_offhost_verification" {
				continue
			}
			if current.Steps[i].Status == "running" || current.Steps[i].Status == "succeeded" {
				return errors.New("final rollback off-host verification is already running or complete")
			}
			current.Steps[i].Status = "running"
			startedAt := time.Now().UTC()
			current.Steps[i].StartedAt = &startedAt
			current.Steps[i].FinishedAt = nil
			return nil
		}
		return errors.New("final rollback off-host verification step is missing")
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	copyOperation, err := newFinalRollbackOffHostOperation(operation)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	offHost, err := hashExistingOperationOffHostUpload(w, r, copyOperation)
	if err != nil {
		_ = a.journal.update(operationID, func(current *setupOperation) error {
			for i := range current.Steps {
				if current.Steps[i].Name == "final_recovery_offhost_verification" && current.Steps[i].Status == "running" {
					current.Steps[i].Status = "failed"
					finishedAt := time.Now().UTC()
					current.Steps[i].FinishedAt = &finishedAt
				}
			}
			return nil
		})
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}

	remoteOperation, err := newFinalRollbackOffHostOperation(operation)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	remote, err := verifyRemoteExistingOperationBackup(client, remoteOperation, useSudo)
	if err != nil || remote.SizeBytes != offHost.SizeBytes || remote.SHA256 != offHost.SHA256 {
		_ = a.journal.update(operationID, func(current *setupOperation) error {
			for i := range current.Steps {
				if current.Steps[i].Name == "final_recovery_offhost_verification" && current.Steps[i].Status == "running" {
					current.Steps[i].Status = "failed"
					finishedAt := time.Now().UTC()
					current.Steps[i].FinishedAt = &finishedAt
				}
			}
			return nil
		})
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the actual target-side final rollback snapshot no longer matches the selected off-host file"})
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
		_ = a.journal.update(operationID, func(current *setupOperation) error {
			for i := range current.Steps {
				if current.Steps[i].Name == "final_recovery_offhost_verification" && current.Steps[i].Status == "running" {
					current.Steps[i].Status = "failed"
					finishedAt := time.Now().UTC()
					current.Steps[i].FinishedAt = &finishedAt
				}
			}
			return nil
		})
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during off-host verification; reconnect and repeat the file check"})
		return
	}

	now := time.Now().UTC()
	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil || current.ExistingOperation.FinalRollbackBackupAt == nil ||
			current.ExistingOperation.FinalRollbackBackupSHA256 != offHost.SHA256 ||
			current.ExistingOperation.FinalRollbackBackupSizeBytes != offHost.SizeBytes ||
			current.ExistingOperation.FinalRollbackOffHostVerifiedAt != nil {
			return errors.New("the final rollback snapshot changed before off-host verification was recorded")
		}
		verifiedAt := now
		current.ExistingOperation.FinalRollbackOffHostVerifiedAt = &verifiedAt
		current.ExistingOperation.FinalRollbackOffHostSizeBytes = offHost.SizeBytes
		current.ExistingOperation.FinalRollbackOffHostSHA256 = offHost.SHA256
		current.ExistingOperation.FinalRollbackOffHostDestination = offHost.Destination
		for i := range current.Steps {
			if current.Steps[i].Name == "final_recovery_offhost_verification" {
				if current.Steps[i].Status != "running" {
					return errors.New("final rollback off-host verification journal state changed")
				}
				current.Steps[i].Status = "succeeded"
				current.Steps[i].FinishedAt = &verifiedAt
				current.Steps[i].Detail = "The off-host SQLite rollback copy was streamed and rehashed and matches the exact target-side snapshot filename, size and SHA-256."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, verifiedAt,
			"Final stopped-service SQLite rollback snapshot has a matching verified off-host copy.")
		return validateSetupOperation(*current)
	})
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "off-host snapshot evidence could not be saved"})
		return
	}
	a.appendLog("Verified final rollback snapshot off-host copy for operation "+operationID+".")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "final_rollback_offhost_verified",
		"backup_name": record.FinalRollbackBackupName,
		"backup_size_bytes": offHost.SizeBytes,
		"backup_sha256": offHost.SHA256,
		"destination": offHost.Destination,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The final stopped-service rollback snapshot now has an exact verified off-host copy. Activation remains disabled.",
	})
}

// inspectFinalRollbackSnapshot inspects the final rollback snapshot on the remote target.
func (a *setupApp) inspectFinalRollbackSnapshot(w http.ResponseWriter, r *http.Request) {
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
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	record := operation.ExistingOperation
	if record.ActivationBaseline == nil || record.FinalRollbackBackupName == "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "no deterministic final rollback snapshot attempt is recorded"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation ||
		target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version || target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same verified SSH target before inspecting the final rollback snapshot"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	inspection, err := inspectRemoteExistingOperationFinalBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the deterministic final rollback snapshot"})
		return
	}
	state := inspection.State
	verified := false
	requiresInspection := false
	message := ""
	if state == "missing" {
		message = "The deterministic final snapshot file is not present. No backup file was changed. The interrupted operation remains blocked."
	} else if record.FinalRollbackBackupAt == nil {
		state = "present_unrecorded"
		requiresInspection = true
		message = "A structurally valid final SQLite snapshot exists, but this workstation has no durable receipt for it. It has not been adopted; manual inspection is required."
	} else {
		verified = inspection.Metadata.Name == record.FinalRollbackBackupName &&
			inspection.Metadata.SizeBytes == record.FinalRollbackBackupSizeBytes &&
			inspection.Metadata.SHA256 == record.FinalRollbackBackupSHA256
		if verified {
			message = "The final SQLite rollback snapshot matches the exact saved filename, size and SHA-256. No remote file was changed."
		} else {
			state = "conflict"
			requiresInspection = true
			message = "The final SQLite snapshot no longer matches the workstation's saved receipt. Manual inspection is required."
		}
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during snapshot inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only final rollback snapshot inspection for operation "+operationID+" returned state "+state+". No remote file was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"backup_name": record.FinalRollbackBackupName,
		"backup_path": inspection.Metadata.Location,
		"backup_size_bytes": inspection.Metadata.SizeBytes,
		"backup_sha256": inspection.Metadata.SHA256,
		"receipt_verified": verified,
		"requires_manual_inspection": requiresInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
