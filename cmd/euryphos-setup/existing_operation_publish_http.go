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

// markExistingOperationPublishUnknown marks release publication as unknown after an interrupted request.
func (a *setupApp) markExistingOperationPublishUnknown(operationID, reason string) {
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
		current.LastError = "The remote versioned release publication outcome could not be confirmed. Inspect the exact /opt/euryphos/releases directory over the verified SSH connection before any retry or activation."
		for i := range current.Steps {
			if current.Steps[i].Name == "release_publication" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation could not confirm whether the new inactive release directory was atomically published. The current symlink and systemd unit were not intentionally changed; manual inspection is required."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Versioned release publication outcome is uncertain; manual inspection is required. "+boundedSetupDetail(reason, 240))
		return nil
	})
}

// publishExistingDeploymentRelease publishes the approved release to the remote deployment target.
func (a *setupApp) publishExistingDeploymentRelease(w http.ResponseWriter, r *http.Request) {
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
	record := operation.ExistingOperation
	if record.PayloadPreparedAt == nil ||
		record.PayloadPath != existingOperationStageRoot+"/"+operation.ID+"/payload" ||
		!setupPlanDigestPattern.MatchString(record.PayloadReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PayloadManifestSHA256) ||
		!successfulExistingOperationStep(operation, "payload_preparation") {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a complete, journaled non-live payload receipt is required before release publication"})
		return
	}
	if record.PublishedAt != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "this operation already has a published inactive release directory; inspect its receipt instead of publishing again"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest before release publication"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; release publication is blocked"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not recheck live service, release, storage and SQLite state"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 ||
		live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the live deployment identity, SQLite health or recovery headroom changed; release publication is blocked"})
		return
	}
	remoteBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the actual same-host recovery snapshot no longer passes its approved checks"})
		return
	}
	if remoteBackup.SHA256 != offHost.SHA256 || remoteBackup.SizeBytes != offHost.SizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "same-host and freshly selected off-host recovery fingerprints do not match"})
		return
	}

	stage, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil || stage.State != "staged" ||
		stage.Path != record.StagedPath || stage.SizeBytes != record.StagedSizeBytes ||
		stage.SHA256 != record.StagedSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact staged archive could not be re-confirmed; inspect staging before continuing"})
		return
	}
	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact prepared payload could not be re-confirmed; inspect the payload directory before continuing"})
		return
	}
	payloadDigest, err := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if err != nil || payloadDigest != record.PayloadReceiptSHA256 ||
		payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the remote four-file payload does not match the saved workstation receipt"})
		return
	}

	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	evidence, err := verifier.Verify(ctx, record.Artifact.VersionTag, operation.Target.Architecture)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "signed release provenance could not be re-verified before release publication"})
		return
	}
	if !existingOperationReleaseEvidenceMatches(record.Artifact, evidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the freshly verified release no longer matches the approved signed release and prepared payload"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during publication preflight; reconnect and re-inspect before continuing"})
		return
	}

	preflightAt := time.Now().UTC()
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.PlanDigest != operation.PlanDigest || current.ManifestSHA256 != operation.ManifestSHA256 ||
			current.LiveIdentitySHA256 != operation.LiveIdentitySHA256 || current.ExistingOperation == nil ||
			current.ExistingOperation.PayloadReceiptSHA256 != record.PayloadReceiptSHA256 ||
			current.ExistingOperation.PublishedAt != nil {
			return errors.New("the approved operation or prepared-payload receipt changed during publication preflight")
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
			current.ExistingOperation == nil ||
			current.ExistingOperation.PayloadReceiptSHA256 != operation.ExistingOperation.PayloadReceiptSHA256 ||
			current.ExistingOperation.PublishedAt != nil {
			return errors.New("the approved operation changed before release publication")
		}
		for i := range current.Steps {
			if current.Steps[i].Name == "release_publication" {
				if current.Steps[i].Status == "running" || current.Steps[i].Status == "succeeded" ||
					current.Steps[i].Status == "unknown" || current.Steps[i].Status == "failed" {
					return errors.New("a release-publication attempt already exists; inspect the target rather than starting another")
				}
				current.Steps[i].Status = "running"
				current.Steps[i].StartedAt = &preflightAt
				current.Steps[i].FinishedAt = nil
				current.Steps[i].Detail = "Publishing the prepared four-file payload into its versioned inactive release directory. The current symlink, systemd unit, running service, configuration and SQLite database remain untouched."
				return nil
			}
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for a release-publication step")
		}
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "release_publication", Status: "running", StartedAt: &preflightAt,
			Detail: "Publishing the prepared four-file payload into its versioned inactive release directory. The current symlink, systemd unit, running service, configuration and SQLite database remain untouched.",
		})
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	var nonceBytes [8]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		a.markExistingOperationPublishUnknown(operationID, "Could not generate a unique release-publication identifier.")
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not generate a unique publication identifier; inspect the releases directory"})
		return
	}
	receipt, err := remoteExistingOperationPublishedReleaseOutput(
		client, operation, payload.Files, hex.EncodeToString(nonceBytes[:]), useSudo,
	)
	if err != nil {
		a.markExistingOperationPublishUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the inactive release directory was not confirmed; the operation is marked for inspection and will not retry automatically"})
		return
	}

	a.mu.Lock()
	stillConnected = a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation && target.state.Host == operation.Target.Host &&
		target.state.Port == operation.Target.Port && target.state.Username == operation.Target.Username &&
		target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()

	err = a.journal.update(operationID, func(current *setupOperation) error {
		return recordExistingOperationPublishedRelease(current, receipt, time.Now().UTC())
	})
	if err != nil {
		a.markExistingOperationPublishUnknown(operationID, "Remote release publication returned a receipt but the workstation could not durably persist it: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the published-release receipt could not be safely persisted; the operation is marked for inspection"})
		return
	}
	if !stillConnected {
		_ = a.journal.update(operationID, func(current *setupOperation) error {
			current.Status = setupOperationInterrupted
			current.RequiresInspection = true
			current.LastError = "The published-release receipt was returned, but the verified SSH session changed before Setup confirmed the final target state. Reconnect and inspect before continuing."
			return nil
		})
	}

	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	if updated.ExistingOperation != nil {
		receipt.ReceiptSHA256 = updated.ExistingOperation.PublishedReceiptSHA256
	}
	a.appendLog("Published the prepared Euryphos release into inactive versioned directory "+receipt.Path+" for operation "+operationID+". The active symlink and service were not changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "inactive_release_published",
		"operation": updated,
		"published_release_path": receipt.Path,
		"published_version": receipt.Version,
		"published_manifest_sha256": receipt.ManifestSHA256,
		"published_receipt_sha256": receipt.ReceiptSHA256,
		"published_at": receipt.PublishedAt,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The exact verified release now exists in its inactive versioned directory. /opt/euryphos/current, systemd, the running server, configuration and SQLite were not changed.",
	})
}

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
