package main

import (
	"net/http"
	"strings"
)

// inspectExistingDeploymentStage inspects staged release state on the remote target.
func (a *setupApp) inspectExistingDeploymentStage(w http.ResponseWriter, r *http.Request) {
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
	if operation.ExistingOperation.Artifact.AssetSizeBytes <= 0 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "this journal record predates retained release-size evidence; create a fresh review and approval before staging"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the same existing Master through its verified SSH session before inspecting staging"})
		return
	}
	if target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != operation.ExistingOperation.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version ||
		target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the active SSH target, initiating account, platform or host-key fingerprint differs from the recorded operation"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	receipt, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the private staging path over the verified SSH connection"})
		return
	}
	state := receipt.State
	message := ""
	verified := false
	switch state {
	case "staged":
		if operation.ExistingOperation.StagedAt != nil {
			verified = operation.ExistingOperation.StagedPath == receipt.Path &&
				operation.ExistingOperation.StagedSizeBytes == receipt.SizeBytes &&
				operation.ExistingOperation.StagedSHA256 == receipt.SHA256 &&
				operation.ExistingOperation.StagedReceiptSHA256 == receipt.ReceiptSHA256
			if verified {
				message = "The remote archive matches the previously journaled staged-artifact receipt. No transfer or other remote change was performed."
			} else {
				state = "conflict"
				message = "The remote staged archive does not match the workstation's saved receipt. Manual inspection is required."
			}
		} else {
			state = "staged_unrecorded"
			message = "The exact approved archive is present in the private staging directory, but this workstation has no durable receipt for it. The operation remains interrupted; no automatic adoption, retry or activation is permitted."
		}
	case "missing":
		message = "No complete archive or partial transfer was found at the operation-specific staging path. The operation remains unchanged and is not automatically retried."
	case "partial":
		message = "An incomplete transfer file exists. It was not deleted or replaced. Manual inspection is required."
	case "conflict":
		message = "The operation-specific staging directory contains an unexpected or mismatched object. It was not changed. Manual inspection is required."
	default:
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote staging inspection returned an unsupported state"})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation &&
		target.state.Host == operation.Target.Host && target.state.Port == operation.Target.Port &&
		target.state.Username == operation.Target.Username && target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version &&
		target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only staging inspection for operation "+operationID+" returned state "+state+". No remote file was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"operation_id": operationID,
		"staged_path": receipt.Path,
		"staged_size_bytes": receipt.SizeBytes,
		"staged_sha256": receipt.SHA256,
		"receipt_verified": verified,
		"requires_manual_inspection": state == "partial" || state == "conflict" || state == "staged_unrecorded",
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
