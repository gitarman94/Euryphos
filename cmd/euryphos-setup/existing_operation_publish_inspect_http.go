package main

import (
	"net/http"
	"strings"
)

// inspectExistingDeploymentPublishedRelease inspects the published release on the remote target.
func (a *setupApp) inspectExistingDeploymentPublishedRelease(w http.ResponseWriter, r *http.Request) {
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
	if record.PayloadPreparedAt == nil ||
		record.PayloadPath != existingOperationStageRoot+"/"+operation.ID+"/payload" ||
		!setupPlanDigestPattern.MatchString(record.PayloadReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PayloadManifestSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the operation has no exact prepared-payload receipt to verify the published release against"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the same existing Master through its verified SSH session before inspecting release publication"})
		return
	}
	if target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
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

	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact prepared payload could not be re-confirmed; inspect the payload directory before continuing"})
		return
	}
	payloadDigest, err := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if err != nil || payloadDigest != record.PayloadReceiptSHA256 ||
		payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the remote payload does not match the saved four-file workstation receipt"})
		return
	}

	published, err := inspectRemoteExistingOperationPublishedRelease(client, operation, payload.Files, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the versioned release directory"})
		return
	}
	state := published.State
	verified := false
	requiresInspection := false
	message := ""
	switch state {
	case "published":
		if record.PublishedAt != nil {
			published.PublishedAt = record.PublishedAt.UTC()
			digest, digestErr := calculateExistingOperationPublishedReleaseReceiptDigest(operation, published)
			if digestErr != nil {
				writeSetup(w, http.StatusBadGateway, apiResponse{"error": "saved published-release receipt could not be recomputed"})
				return
			}
			published.ReceiptSHA256 = digest
			verified = record.PublishedReleasePath == published.Path &&
				record.PublishedVersionDirName == published.VersionDirName &&
				record.PublishedVersion == published.Version &&
				record.PublishedManifestSHA256 == published.ManifestSHA256 &&
				record.PublishedReceiptSHA256 == digest
			if verified {
				message = "The inactive versioned release directory matches the exact saved four-file payload and publication receipt. The active symlink and service were not changed."
			} else {
				state = "conflict"
				requiresInspection = true
				message = "The inactive release directory no longer matches the workstation's saved publication receipt. Manual inspection is required."
			}
		} else {
			state = "published_unrecorded"
			requiresInspection = true
			message = "The exact versioned release directory exists, but this workstation has no durable publication receipt for it. It was not adopted or changed; manual inspection is required."
		}
	case "missing":
		message = "The versioned release directory is not present. No files were changed and no publication was attempted."
	case "partial":
		requiresInspection = true
		message = "An incomplete publication temporary directory exists. It was not deleted or replaced; manual inspection is required."
	case "conflict":
		requiresInspection = true
		message = "The versioned release path contains an unexpected or mismatched object. It was not changed; manual inspection is required."
	default:
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "published-release inspection returned an unsupported state"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during release inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only inactive-release inspection for operation "+operationID+" returned state "+state+". No release directory or active installation path was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"operation_id": operationID,
		"published_release_path": published.Path,
		"published_version": published.Version,
		"published_manifest_sha256": published.ManifestSHA256,
		"receipt_verified": verified,
		"requires_manual_inspection": requiresInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
