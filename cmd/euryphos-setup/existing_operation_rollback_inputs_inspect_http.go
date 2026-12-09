package main

import (
	"net/http"
	"strings"
)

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
