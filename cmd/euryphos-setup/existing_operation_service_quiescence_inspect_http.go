package main

import (
	"net/http"
	"strings"
)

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

