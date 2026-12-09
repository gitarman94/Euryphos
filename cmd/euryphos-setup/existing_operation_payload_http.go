package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// markExistingOperationPayloadUnknown marks payload preparation as unknown after an interrupted request.
func (a *setupApp) markExistingOperationPayloadUnknown(operationID, reason string) {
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
		current.LastError = "The remote release payload preparation outcome could not be confirmed. Inspect the operation-specific payload directory over the verified SSH connection before any retry."
		for i := range current.Steps {
			if current.Steps[i].Name == "payload_preparation" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation could not confirm whether offline payload extraction completed. The partial or complete directory was left untouched; manual inspection is required."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Payload preparation outcome is uncertain; manual target inspection is required. "+boundedSetupDetail(reason, 240))
		return nil
	})
}

// prepareExistingDeploymentPayload prepares the approved deployment payload on the remote target.
func (a *setupApp) prepareExistingDeploymentPayload(w http.ResponseWriter, r *http.Request) {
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
	if err := validateApprovedExistingOperationForPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if operation.ExistingOperation.StagedAt == nil ||
		operation.ExistingOperation.StagedPath == "" ||
		operation.ExistingOperation.StagedSHA256 != operation.ExistingOperation.Artifact.AssetSHA256 ||
		operation.ExistingOperation.StagedSizeBytes != uint64(operation.ExistingOperation.Artifact.AssetSizeBytes) ||
		!successfulExistingOperationStep(operation, "artifact_staging") {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a completed, journaled staged-artifact receipt is required before payload preparation"})
		return
	}
	if operation.ExistingOperation.PayloadPreparedAt != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a prepared payload receipt already exists; inspect it rather than extracting again"})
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
		target.state.Username != operation.ExistingOperation.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version ||
		target.state.Architecture != operation.Target.Architecture {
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
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest before payload preparation"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; payload preparation is blocked"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current manifest no longer identifies exactly one supported Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current manifest no longer declares the approved embedded SQLite profile"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not recheck live service, release, storage and SQLite state before payload preparation"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 ||
		live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the live deployment identity, SQLite health or recovery headroom changed; payload preparation is blocked"})
		return
	}
	remoteBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the actual same-host recovery snapshot no longer passes its exact approved checks"})
		return
	}
	if remoteBackup.SHA256 != offHost.SHA256 || remoteBackup.SizeBytes != offHost.SizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "same-host and freshly selected off-host recovery fingerprints do not match"})
		return
	}
	stage, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil || stage.State != "staged" ||
		stage.Path != operation.ExistingOperation.StagedPath ||
		stage.SizeBytes != operation.ExistingOperation.StagedSizeBytes ||
		stage.SHA256 != operation.ExistingOperation.StagedSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact previously staged archive could not be re-confirmed on the target; inspect staging before continuing"})
		return
	}
	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	evidence, err := verifier.Verify(ctx, operation.ExistingOperation.Artifact.VersionTag, operation.Target.Architecture)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "signed release provenance could not be re-verified before payload preparation"})
		return
	}
	if !existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, evidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the freshly verified release does not match the approved release and staged archive"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during payload preflight; reconnect and inspect before continuing"})
		return
	}

	preflightAt := time.Now().UTC()
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.PlanDigest != operation.PlanDigest || current.ManifestSHA256 != operation.ManifestSHA256 ||
			current.LiveIdentitySHA256 != operation.LiveIdentitySHA256 || current.ExistingOperation == nil ||
			current.ExistingOperation.StagedReceiptSHA256 != operation.ExistingOperation.StagedReceiptSHA256 ||
			current.ExistingOperation.PayloadPreparedAt != nil {
			return errors.New("the approved operation or staged receipt changed during payload preflight")
		}
		return recordExistingOperationPreflight(current, evidence, offHost, preflightAt)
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
	if err := validateFreshExistingOperationPreflight(operation, time.Now().UTC()); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil || current.ExistingOperation.StagedReceiptSHA256 != operation.ExistingOperation.StagedReceiptSHA256 ||
			current.ExistingOperation.PayloadPreparedAt != nil {
			return errors.New("the approved operation changed before payload preparation")
		}
		for i := range current.Steps {
			if current.Steps[i].Name == "payload_preparation" {
				if current.Steps[i].Status == "running" || current.Steps[i].Status == "succeeded" ||
					current.Steps[i].Status == "unknown" || current.Steps[i].Status == "failed" {
					return errors.New("a payload-preparation attempt already exists; inspect it rather than extracting again")
				}
				current.Steps[i].Status = "running"
				current.Steps[i].StartedAt = &preflightAt
				current.Steps[i].FinishedAt = nil
				current.Steps[i].Detail = "Extracting the exact staged signed release into a private non-live payload directory. No active installation, service, configuration or database file is touched."
				return nil
			}
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for a payload-preparation step")
		}
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "payload_preparation", Status: "running", StartedAt: &preflightAt,
			Detail: "Extracting the exact staged signed release into a private non-live payload directory. No active installation, service, configuration or database file is touched.",
		})
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	var nonceBytes [8]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		a.markExistingOperationPayloadUnknown(operationID, "Could not generate a unique payload preparation identifier.")
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not generate a payload preparation identifier; the operation requires inspection"})
		return
	}
	receipt, err := prepareExistingOperationPayloadOnRemote(client, operation, hex.EncodeToString(nonceBytes[:]), useSudo)
	if err != nil {
		a.markExistingOperationPayloadUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "payload preparation did not return a confirmed receipt; the operation is marked for inspection and will not be replayed automatically"})
		return
	}

	a.mu.Lock()
	stillConnected = a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation &&
		target.state.Host == operation.Target.Host && target.state.Port == operation.Target.Port &&
		target.state.Username == operation.Target.Username && target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version &&
		target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()

	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil || current.Status != setupOperationApproved ||
			current.ExistingOperation.StagedReceiptSHA256 != operation.ExistingOperation.StagedReceiptSHA256 ||
			current.ExistingOperation.PayloadPreparedAt != nil {
			return errors.New("the operation changed before the payload receipt could be persisted")
		}
		if err := recordExistingOperationPayloadReceipt(current, receipt, time.Now().UTC()); err != nil {
			return err
		}
		if !stillConnected {
			current.Status = setupOperationInterrupted
			current.RequiresInspection = true
			current.LastError = "The payload receipt was returned, but the verified SSH session changed before Setup confirmed the target state. Reconnect and inspect before continuing."
		}
		return validateSetupOperation(*current)
	})
	if err != nil {
		a.markExistingOperationPayloadUnknown(operationID, "Remote payload preparation returned a receipt but the workstation could not durably persist it: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the payload receipt could not be safely persisted; the operation is marked for inspection"})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Prepared the verified signed release payload for operation "+operationID+" in the private non-live directory "+receipt.Path+". No activation or live service change was performed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "payload_prepared",
		"operation": updated,
		"payload_path": receipt.Path,
		"payload_version": receipt.Version,
		"payload_manifest_sha256": receipt.ManifestSHA256,
		"payload_receipt_sha256": receipt.ReceiptSHA256,
		"files": receipt.Files,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The signed release was extracted and verified in a private non-live payload directory. The active binary, service, configuration and SQLite database were not changed.",
	})
}

// boundedPayloadError limits the size and content of a payload error response.
func boundedPayloadError(detail string) string {
	return boundedSetupDetail(fmt.Sprintf("Payload state requires inspection: %s", detail), 240)
}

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
