package main

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

// validateActivationInspectionBeforeQuiescence validates activation state before stopping the deployment service.
func validateActivationInspectionBeforeQuiescence(
	operation setupOperation,
	inspection existingOperationActivationInspection,
) error {
	if operation.ExistingOperation == nil || operation.ExistingOperation.ActivationBaseline == nil {
		return errors.New("saved activation baseline is unavailable")
	}
	baseline := operation.ExistingOperation.ActivationBaseline
	if inspection.TargetReleasePath != baseline.TargetReleasePath ||
		inspection.TargetReleaseVersion != baseline.TargetReleaseVersion ||
		inspection.TargetReleaseManifest != baseline.TargetReleaseManifest ||
		inspection.PreviousReleasePath != baseline.PreviousReleasePath ||
		inspection.PreviousReleaseVersion != baseline.PreviousReleaseVersion ||
		inspection.PreviousBinarySize != baseline.PreviousBinarySize ||
		inspection.PreviousBinarySHA256 != baseline.PreviousBinarySHA256 {
		return errors.New("the selected active or inactive release differs from the saved activation baseline")
	}
	if inspection.ServiceLoadState != "loaded" ||
		inspection.ServiceActiveState != baseline.ServiceActiveState ||
		inspection.ServiceEnabledState != baseline.ServiceEnabledState ||
		(inspection.ServiceActiveState == "active" && inspection.ServiceMainPID == 0) ||
		(inspection.ServiceActiveState == "inactive" && inspection.ServiceMainPID != 0) ||
		inspection.ServiceUnitSHA256 != baseline.ServiceUnitSHA256 ||
		inspection.ConfigSHA256 != baseline.ConfigSHA256 {
		return errors.New("systemd state, unit or configuration changed after activation baseline capture")
	}
	if inspection.DatabasePath != baseline.DatabasePath ||
		inspection.SQLiteUserVersion != baseline.SQLiteUserVersion ||
		inspection.DatabaseSizeBytes == 0 ||
		!setupPlanDigestPattern.MatchString(inspection.DatabaseSHA256) ||
		(inspection.DatabaseWALSizeBytes == 0 && inspection.DatabaseWALSHA256 != "") ||
		(inspection.DatabaseWALSizeBytes > 0 && !setupPlanDigestPattern.MatchString(inspection.DatabaseWALSHA256)) ||
		(inspection.DatabaseSHMSizeBytes == 0 && inspection.DatabaseSHMSHA256 != "") ||
		(inspection.DatabaseSHMSizeBytes > 0 && !setupPlanDigestPattern.MatchString(inspection.DatabaseSHMSHA256)) {
		return errors.New("the live SQLite path or schema changed, or current database file evidence is incomplete")
	}
	return nil
}

// markServiceQuiescenceUnknown marks service quiescence as unknown after an interrupted request.
func (a *setupApp) markServiceQuiescenceUnknown(operationID, reason string) {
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
		current.LastError = "The Euryphos service-quiescence outcome could not be confirmed. Inspect the service, release link and systemd state over the verified SSH connection before any further action."
		for i := range current.Steps {
			if current.Steps[i].Name == "service_quiescence" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation could not confirm whether the service stopped cleanly. No release switch, unit update, database restore or service restart was attempted. Manual inspection is required."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Service-quiescence outcome is uncertain; manual inspection is required. "+boundedSetupDetail(reason, 220))
		return nil
	})
}

// quiesceExistingDeploymentService quiesces the approved deployment service.
func (a *setupApp) quiesceExistingDeploymentService(w http.ResponseWriter, r *http.Request) {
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
		record.ActivationBaseline == nil || record.ServiceQuiescedAt != nil ||
		record.FinalRollbackBackupName != "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a clean approved operation with an uncaptured activation baseline and no final snapshot attempt is required"})
		return
	}
	expectedConfirmation := "QUIESCE EURYPHOS SERVICE FOR OPERATION " + operation.ID
	if r.URL.Query().Get("confirmation") != expectedConfirmation {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "the typed service-quiescence confirmation does not match the saved operation"})
		return
	}
	if err := validateExistingOperationActivationBaseline(operation, *record.ActivationBaseline); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved activation baseline is invalid: " + err.Error()})
		return
	}
	if err := validateFreshExistingOperationPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a fresh activation preflight is required before stopping the service: " + err.Error()})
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
	if err != nil || calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest could not be revalidated against the approved review"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil || calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 ||
		live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the live Master identity, SQLite health or recovery headroom no longer matches the approved review"})
		return
	}
	originalBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil || originalBackup.SizeBytes != operation.BackupSizeBytes ||
		originalBackup.SHA256 != operation.BackupSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the original same-host recovery snapshot no longer matches its approved receipt"})
		return
	}
	offHost, err := hashExistingOperationOffHostUpload(w, r, operation)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	if offHost.SizeBytes != originalBackup.SizeBytes || offHost.SHA256 != originalBackup.SHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the reselected off-host recovery copy does not match the same-host approved snapshot"})
		return
	}

	before, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not inspect current service state over the verified SSH connection"})
		return
	}
	if err := validateActivationInspectionBeforeQuiescence(operation, before); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	mode := "stopped_active"
	if record.ActivationBaseline.ServiceActiveState == "inactive" {
		mode = "preserved_inactive"
	}

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil || current.ExistingOperation.ActivationBaseline == nil ||
			current.ExistingOperation.ActivationBaseline.Digest != record.ActivationBaseline.Digest ||
			current.ExistingOperation.ServiceQuiescedAt != nil || current.ExistingOperation.FinalRollbackBackupName != "" {
			return errors.New("the approved baseline changed before service quiescence")
		}
		for _, step := range current.Steps {
			if step.Name == "service_quiescence" {
				return errors.New("a service-quiescence attempt already exists; inspect the target rather than retrying")
			}
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for a service-quiescence step")
		}
		startedAt := time.Now().UTC()
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "service_quiescence", Status: "running", StartedAt: &startedAt,
			Detail: "Explicit operator confirmation received. Revalidating service state before preserving an already inactive service or stopping the previously active service for the final rollback snapshot.",
		})
		current.Events = appendSetupOperationEvent(current.Events, startedAt,
			"Operator explicitly confirmed service quiescence for the approved maintenance operation.")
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

	var receipt existingOperationServiceQuiescenceReceipt
	if mode == "stopped_active" {
		receipt, err = quiesceExistingOperationService(client, operation, useSudo)
		if err != nil {
			a.markServiceQuiescenceUnknown(operationID, err.Error())
			a.setError(err)
			writeSetup(w, http.StatusBadGateway, apiResponse{"error": "service stop outcome was not confirmed; the operation is marked for inspection and will not retry automatically"})
			return
		}
	} else {
		receipt, err = readOnlyQuiescedServiceReceipt(operation, before, time.Now().UTC())
		if err != nil {
			a.markServiceQuiescenceUnknown(operationID, err.Error())
			writeSetup(w, http.StatusConflict, apiResponse{"error": "the originally inactive service could not be confirmed; the operation requires inspection"})
			return
		}
	}

	after, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.markServiceQuiescenceUnknown(operationID, "service quiescence returned but post-stop inspection failed: "+err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "post-quiescence service state could not be verified; manual inspection is required"})
		return
	}
	if err := validateFinalRollbackSnapshotInspection(operation, after); err != nil {
		a.markServiceQuiescenceUnknown(operationID, err.Error())
		writeSetup(w, http.StatusConflict, apiResponse{"error": "post-quiescence service or data identity changed; the operation requires inspection"})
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
		a.markServiceQuiescenceUnknown(operationID, "verified SSH session changed after quiescence")
		writeSetup(w, http.StatusConflict, apiResponse{"error": "SSH session changed after the service was quiesced; inspect the target before continuing"})
		return
	}

	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationBaseline == nil ||
			current.ExistingOperation.ActivationBaseline.Digest != record.ActivationBaseline.Digest ||
			current.ExistingOperation.ServiceQuiescedAt != nil {
			return errors.New("the approved operation changed before quiescence evidence could be persisted")
		}
		return recordExistingOperationServiceQuiescence(current, receipt, after, time.Now().UTC())
	})
	if err != nil {
		a.markServiceQuiescenceUnknown(operationID, "quiescence receipt could not be durably persisted: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "service-quiescence receipt could not be saved; inspect the target before any further action"})
		return
	}

	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Confirmed service quiescence for operation "+operationID+" ("+mode+"). No release switch, systemd unit replacement or SQLite mutation was performed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "service_quiesced",
		"mode": mode,
		"operation": updated,
		"service_active_state": after.ServiceActiveState,
		"service_main_pid": after.ServiceMainPID,
		"receipt_sha256": updated.ExistingOperation.ServiceQuiescenceReceiptSHA256,
		"final_snapshot_enabled": true,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The Euryphos service is confirmed inactive and the original release link, unit, configuration and enabled state are unchanged. Create the final rollback snapshot next.",
	})
}

// inspectExistingDeploymentServiceQuiescence inspects the stopped state of the remote deployment service.
func (a *setupApp) inspectExistingDeploymentServiceQuiescence(w http.ResponseWriter, r *http.Request) {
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
	if operation.ExistingOperation.ActivationBaseline == nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a saved activation baseline is required before service-quiescence inspection"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same verified SSH target before inspecting service quiescence"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	inspection, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect current service, release and SQLite state"})
		return
	}
	baseline := record.ActivationBaseline
	if inspection.TargetReleasePath != baseline.TargetReleasePath ||
		inspection.TargetReleaseVersion != baseline.TargetReleaseVersion ||
		inspection.TargetReleaseManifest != baseline.TargetReleaseManifest ||
		inspection.PreviousReleasePath != baseline.PreviousReleasePath ||
		inspection.PreviousReleaseVersion != baseline.PreviousReleaseVersion ||
		inspection.PreviousBinarySize != baseline.PreviousBinarySize ||
		inspection.PreviousBinarySHA256 != baseline.PreviousBinarySHA256 ||
		inspection.ServiceLoadState != "loaded" ||
		inspection.ServiceEnabledState != baseline.ServiceEnabledState ||
		inspection.ServiceUnitSHA256 != baseline.ServiceUnitSHA256 ||
		inspection.ConfigSHA256 != baseline.ConfigSHA256 ||
		inspection.DatabasePath != baseline.DatabasePath ||
		inspection.SQLiteUserVersion != baseline.SQLiteUserVersion ||
		inspection.DatabaseSizeBytes == 0 ||
		!setupPlanDigestPattern.MatchString(inspection.DatabaseSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{
			"status": "conflict",
			"requires_manual_inspection": true,
			"activation_enabled": false,
			"execution_enabled": false,
			"message": "The release, unit, configuration, enabled state or SQLite identity differs from the saved baseline. No remote file or service state was changed by this inspection.",
		})
		return
	}

	state := "state_changed"
	verified := false
	requiresManualInspection := false
	message := "The service state differs from the baseline; the reason is not recorded. No command was replayed."
	if record.ServiceQuiescedAt != nil {
		if inspection.ServiceActiveState == "inactive" && inspection.ServiceMainPID == 0 {
			receipt := existingOperationServiceQuiescenceReceipt{
				Mode: record.ServiceQuiescenceMode,
				QuiescedAt: record.ServiceQuiescedAt.UTC(),
				PreviousPath: baseline.PreviousReleasePath,
				UnitSHA256: baseline.ServiceUnitSHA256,
				ConfigSHA256: baseline.ConfigSHA256,
				EnabledState: baseline.ServiceEnabledState,
			}
			digest, digestErr := calculateExistingOperationServiceQuiescenceReceiptDigest(operation, receipt, inspection)
			verified = digestErr == nil && digest == record.ServiceQuiescenceReceiptSHA256
			if verified {
				state = "quiesced"
				message = "The inactive service state matches the saved service-quiescence receipt. The current symlink, unit, configuration and SQLite identity remain unchanged."
			} else {
				state = "conflict"
				requiresManualInspection = true
				message = "The service is inactive but the saved quiescence receipt does not match the current target state. Manual inspection is required."
			}
		} else {
			state = "conflict"
			requiresManualInspection = true
			message = "A service-quiescence receipt exists but the service is no longer inactive. Manual inspection is required; Setup will not restart or stop it."
		}
	} else if baseline.ServiceActiveState == "active" {
		if inspection.ServiceActiveState == "active" && inspection.ServiceMainPID > 0 {
			state = "still_active"
			message = "The service remains active as it was in the saved baseline. No completed stop is visible. Setup will not automatically retry the stop command."
		} else if inspection.ServiceActiveState == "inactive" && inspection.ServiceMainPID == 0 {
			state = "inactive_unrecorded"
			requiresManualInspection = true
			message = "The service is inactive, but Setup has no durable quiescence receipt. The stop may have completed before the workstation disconnected. It will not adopt the state or replay the stop automatically."
		}
	} else if baseline.ServiceActiveState == "inactive" {
		if inspection.ServiceActiveState == "inactive" && inspection.ServiceMainPID == 0 {
			state = "preserved_inactive"
			message = "The service remains inactive as it was in the baseline. This read-only inspection does not create or adopt a quiescence receipt."
		} else {
			state = "conflict"
			requiresManualInspection = true
			message = "The service is active but the saved baseline recorded it inactive. Setup will not stop it; manual inspection is required."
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only service-quiescence inspection for operation "+operationID+" returned state "+state+". No service command or remote mutation was performed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"service_active_state": inspection.ServiceActiveState,
		"service_main_pid": inspection.ServiceMainPID,
		"service_enabled_state": inspection.ServiceEnabledState,
		"quiescence_receipt_verified": verified,
		"requires_manual_inspection": requiresManualInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
