package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"
)

// markExistingOperationStageUnknown marks release staging as unknown after an interrupted request.
func (a *setupApp) markExistingOperationStageUnknown(operationID, reason string) {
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
		current.LastError = "The remote release staging outcome could not be confirmed. Inspect the operation-specific staging directory over the verified SSH connection before any retry."
		for i := range current.Steps {
			if current.Steps[i].Name == "artifact_staging" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation could not confirm whether the remote transfer and atomic publish completed. Manual inspection is required; this operation will not be replayed automatically."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Artifact staging outcome is uncertain; manual target inspection is required. "+boundedSetupDetail(reason, 240))
		return nil
	})
}

// stageExistingDeploymentOperation stages the approved release artifact on the remote target.
func (a *setupApp) stageExistingDeploymentOperation(w http.ResponseWriter, r *http.Request) {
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
	if !found {
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved existing-deployment operation was not found"})
		return
	}
	if err := validateApprovedExistingOperationForPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if operation.ExistingOperation.StagedAt != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "this approved operation already has a staged artifact receipt; inspect the existing receipt instead of transferring again"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest over the verified SSH connection"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; this operation cannot stage a release"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not recheck live service, release, storage and SQLite state over SSH"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the installed release, executable, database path or live identity changed after approval; generate a fresh review"})
		return
	}
	if live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "fresh SQLite integrity, foreign-key and recovery-headroom checks must pass before staging"})
		return
	}

	remoteBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the actual same-host recovery snapshot did not pass the approved filename, ownership, mode, size, hash and SQLite checks"})
		return
	}
	if remoteBackup.SHA256 != offHost.SHA256 || remoteBackup.SizeBytes != offHost.SizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the same-host and freshly selected off-host recovery fingerprints do not match"})
		return
	}

	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	artifact, err := verifier.VerifyRetained(ctx, operation.ExistingOperation.Artifact.VersionTag, operation.Target.Architecture)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the selected release could not be freshly verified and retained for staging: " + err.Error()})
		return
	}
	defer artifact.Close()
	if !existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, artifact.Evidence) ||
		artifact.SizeBytes != operation.ExistingOperation.Artifact.AssetSizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the freshly downloaded release archive does not match the approved tag, source commit, size, checksum and signer identity"})
		return
	}
	if _, err := hashAndValidateVerifiedReleaseArchive(&artifact); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the retained local release archive failed its private-file and checksum checks: " + err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation &&
		target.state.Host == operation.Target.Host && target.state.Port == operation.Target.Port &&
		target.state.Username == operation.Target.Username && target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version &&
		target.state.Architecture == operation.Target.Architecture &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during release verification; reconnect and revalidate before staging"})
		return
	}

	preflightAt := time.Now().UTC()
	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.PlanDigest != operation.PlanDigest || current.ManifestSHA256 != operation.ManifestSHA256 ||
			current.LiveIdentitySHA256 != operation.LiveIdentitySHA256 || current.BackupName != operation.BackupName ||
			current.BackupSHA256 != operation.BackupSHA256 || current.BackupSizeBytes != operation.BackupSizeBytes ||
			current.ExistingOperation == nil || current.ExistingOperation.ExpiresAt != operation.ExistingOperation.ExpiresAt ||
			current.ExistingOperation.StagedAt != nil {
			return errors.New("the approved operation or its bindings changed while staging was prepared")
		}
		return recordExistingOperationPreflight(current, artifact.Evidence, offHost, preflightAt)
	})
	if err != nil {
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
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not generate a unique staging transfer identifier; no remote transfer was started"})
		return
	}

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil || current.ExistingOperation.PreflightAt == nil ||
			current.ExistingOperation.PreflightSHA256 == "" || current.ExistingOperation.StagedAt != nil {
			return errors.New("fresh preflight evidence is missing or the operation changed before staging")
		}
		for i := range current.Steps {
			if current.Steps[i].Name == "artifact_staging" {
				if current.Steps[i].Status == "running" || current.Steps[i].Status == "succeeded" ||
					current.Steps[i].Status == "unknown" || current.Steps[i].Status == "failed" {
					return errors.New("an artifact-staging attempt already exists; inspect it rather than starting another transfer")
				}
				current.Steps[i].Status = "running"
				current.Steps[i].StartedAt = &preflightAt
				current.Steps[i].FinishedAt = nil
				current.Steps[i].Detail = "Re-verifying and transferring the exact signed archive into a private non-live staging directory. No active release path is changed."
				return nil
			}
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for an artifact-staging step")
		}
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "artifact_staging", Status: "running", StartedAt: &preflightAt,
			Detail: "Re-verifying and transferring the exact signed archive into a private non-live staging directory. No active release path is changed.",
		})
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	receipt, err := stageVerifiedReleaseArtifactOnRemote(
		client, operation, &artifact, hex.EncodeToString(nonceBytes[:]), useSudo,
	)
	if err != nil {
		a.markExistingOperationStageUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote staging did not complete with a confirmed receipt; the operation is marked for inspection and will not be retried automatically"})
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
		return recordExistingOperationStageReceipt(current, receipt, time.Now().UTC(), !stillConnected)
	})
	if err != nil {
		a.markExistingOperationStageUnknown(operationID, "Remote staging returned a receipt but the workstation could not durably persist it: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the remote stage receipt could not be safely persisted; the operation is marked for inspection"})
		return
	}

	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Staged the exact verified release archive for approved operation "+operationID+" in the private non-live directory "+receipt.Path+". No activation or live service change was performed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "artifact_staged",
		"operation": updated,
		"staged_path": receipt.Path,
		"staged_size_bytes": receipt.SizeBytes,
		"staged_sha256": receipt.SHA256,
		"staged_at": receipt.StagedAt,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The signed archive is safely staged but has not been extracted or activated. The running server, configuration and SQLite database were not changed.",
	})
}

// boundedSetupDetail limits the size of a Setup operation detail message.
func boundedSetupDetail(value string, maximum int) string {
	value = strings.TrimSpace(value)
	if maximum < 1 {
		return ""
	}
	if len(value) > maximum {
		return value[:maximum]
	}
	return value
}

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
