package main

import (
	"net/http"
	"strings"
)

// inspectExistingDeploymentPayload inspects the prepared deployment payload on the remote target.
func (a *setupApp) inspectExistingDeploymentPayload(w http.ResponseWriter, r *http.Request) {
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
	if operation.ExistingOperation.Artifact.AssetSizeBytes <= 0 ||
		operation.ExistingOperation.StagedAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.StagedReceiptSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the operation has no exact staged-release receipt to inspect"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the same existing Master through its verified SSH session before inspecting payload"})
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

	receipt, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the private payload path over the verified SSH connection"})
		return
	}
	state := receipt.State
	verified := false
	requiresInspection := false
	message := ""
	switch state {
	case "prepared":
		digest, digestErr := calculateExistingOperationPayloadManifestDigest(receipt.Files)
		if digestErr != nil {
			writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote payload file manifest could not be validated"})
			return
		}
		if operation.ExistingOperation.PayloadPreparedAt != nil {
			verified = operation.ExistingOperation.PayloadPath == receipt.Path &&
				operation.ExistingOperation.PayloadVersion == receipt.Version &&
				operation.ExistingOperation.PayloadManifestSHA256 == digest &&
				operation.ExistingOperation.PayloadReceiptSHA256 == receipt.ReceiptSHA256
			if verified {
				message = "The prepared payload matches the saved four-file receipt. No remote files were changed."
			} else {
				state = "conflict"
				requiresInspection = true
				message = "The prepared payload no longer matches the saved workstation receipt. Manual inspection is required."
			}
		} else {
			state = "prepared_unrecorded"
			requiresInspection = true
			message = "A complete payload exists, but this workstation has no durable receipt for it. It was not adopted or modified; manual inspection is required."
		}
	case "missing":
		message = "No prepared payload or partial extraction was found. The operation state is unchanged."
	case "partial":
		requiresInspection = true
		message = "An incomplete private payload extraction exists. It was not deleted or replaced; manual inspection is required."
	case "conflict":
		requiresInspection = true
		message = "The payload path contains an unexpected or mismatched object. It was not changed; manual inspection is required."
	default:
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote payload inspection returned an unsupported state"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during payload inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only payload inspection for operation "+operationID+" returned state "+state+". No remote file was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"operation_id": operationID,
		"payload_path": receipt.Path,
		"payload_version": receipt.Version,
		"payload_manifest_sha256": receipt.ManifestSHA256,
		"files": receipt.Files,
		"receipt_verified": verified,
		"requires_manual_inspection": requiresInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
