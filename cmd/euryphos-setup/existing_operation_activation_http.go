package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// failExistingOperationActivationPreflight records and returns a failed activation preflight.
func (a *setupApp) failExistingOperationActivationPreflight(operationID, reason string) {
	if a == nil || a.journal == nil {
		return
	}
	_ = a.journal.update(operationID, func(current *setupOperation) error {
		if current.Kind != "existing_operation" || current.ExistingOperation == nil {
			return errors.New("existing-deployment operation is unavailable")
		}
		now := time.Now().UTC()
		for i := range current.Steps {
			if current.Steps[i].Name == "activation_preflight" && current.Steps[i].Status == "running" {
				current.Steps[i].Status = "failed"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "Read-only activation-state inspection did not produce a complete stable baseline. No service, release link, configuration or database mutation was run."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Read-only activation-state capture did not complete. No activation or live server mutation occurred. "+boundedSetupDetail(reason, 220))
		return nil
	})
}

// preflightExistingDeploymentActivation runs the read-only preflight for deployment activation.
func (a *setupApp) preflightExistingDeploymentActivation(w http.ResponseWriter, r *http.Request) {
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
	record := operation.ExistingOperation
	if err := validateApprovedExistingOperationForPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if record.PublishedAt == nil || !successfulExistingOperationStep(operation, "release_publication") ||
		record.PayloadPreparedAt == nil || record.StagedAt == nil ||
		!setupPlanDigestPattern.MatchString(record.PublishedReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PayloadReceiptSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a verified inactive release, prepared payload and staged archive are required before activation-state inspection"})
		return
	}
	if record.ActivationBaseline != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "an activation baseline is already recorded; inspect the saved baseline rather than capturing a second one for this operation"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same existing server through its verified SSH session"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest before activation-state inspection"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; activation-state capture is blocked"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer identifies exactly one supported Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer declares the approved embedded SQLite profile"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not recheck live server, release, storage and SQLite state"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 ||
		live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current release, database identity, SQLite health or recovery headroom changed after approval"})
		return
	}

	remoteBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the same-host recovery snapshot no longer passes its exact checks"})
		return
	}
	if remoteBackup.SizeBytes != offHost.SizeBytes || remoteBackup.SHA256 != offHost.SHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the same-host and reselected off-host recovery files do not match"})
		return
	}

	stage, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil || stage.State != "staged" || stage.Path != record.StagedPath ||
		stage.SizeBytes != record.StagedSizeBytes || stage.SHA256 != record.StagedSHA256 ||
		stage.ReceiptSHA256 != record.StagedReceiptSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the staged signed archive no longer matches its saved workstation receipt"})
		return
	}
	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared payload could not be re-confirmed"})
		return
	}
	payloadDigest, err := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if err != nil || payloadDigest != record.PayloadReceiptSHA256 ||
		payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared four-file payload differs from its saved receipt"})
		return
	}
	published, err := inspectRemoteExistingOperationPublishedRelease(client, operation, payload.Files, useSudo)
	if err != nil || published.State != "published" ||
		published.Path != record.PublishedReleasePath ||
		published.ManifestSHA256 != record.PublishedManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the inactive versioned release directory no longer matches its saved publication receipt"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the exact signed release could not be freshly verified"})
		return
	}
	if !existingOperationReleaseEvidenceMatches(record.Artifact, evidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "fresh release provenance no longer matches the approved version, archive and signer"})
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
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during activation preflight; reconnect and inspect again"})
		return
	}

	preflightAt := time.Now().UTC()
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.PlanDigest != operation.PlanDigest || current.ManifestSHA256 != operation.ManifestSHA256 ||
			current.LiveIdentitySHA256 != operation.LiveIdentitySHA256 ||
			current.ExistingOperation == nil ||
			current.ExistingOperation.PublishedReceiptSHA256 != record.PublishedReceiptSHA256 ||
			current.ExistingOperation.ActivationBaseline != nil {
			return errors.New("the approved operation or inactive-release receipt changed during activation preflight")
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
			current.ExistingOperation == nil || current.ExistingOperation.ActivationBaseline != nil ||
			current.ExistingOperation.PublishedReceiptSHA256 != operation.ExistingOperation.PublishedReceiptSHA256 {
			return errors.New("the operation changed before activation-state inspection")
		}
		for i := range current.Steps {
			if current.Steps[i].Name != "activation_preflight" {
				continue
			}
			if current.Steps[i].Status == "running" || current.Steps[i].Status == "succeeded" {
				return errors.New("an activation baseline capture is already running or complete")
			}
			current.Steps[i].Status = "running"
			current.Steps[i].StartedAt = &preflightAt
			current.Steps[i].FinishedAt = nil
			return nil
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for an activation-preflight step")
		}
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "activation_preflight", Status: "running", StartedAt: &preflightAt,
			Detail: "Capturing a read-only activation baseline. No service, release link, configuration or SQLite mutation is performed.",
		})
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	inspection, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.failExistingOperationActivationPreflight(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the remote activation baseline could not be verified; no live changes were made"})
		return
	}
	capturedAt := time.Now().UTC()
	baseline, err := buildExistingOperationActivationBaseline(operation, inspection, capturedAt)
	if err != nil {
		a.failExistingOperationActivationPreflight(operationID, err.Error())
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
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
	if !stillConnected {
		a.failExistingOperationActivationPreflight(operationID, "the verified SSH session changed during the read-only activation inspection")
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH session changed during inspection; reconnect and capture the baseline again"})
		return
	}

	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationBaseline != nil ||
			current.ExistingOperation.PreflightSHA256 != operation.ExistingOperation.PreflightSHA256 {
			return errors.New("the approved operation changed before activation baseline persistence")
		}
		return recordExistingOperationActivationBaseline(current, baseline, time.Now().UTC())
	})
	if err != nil {
		a.failExistingOperationActivationPreflight(operationID, err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the activation baseline receipt could not be saved; the read-only inspection made no live changes"})
		return
	}

	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Captured a read-only activation baseline for operation "+operationID+". The current release link, service, configuration and SQLite database were not changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "activation_baseline_captured",
		"operation": updated,
		"activation_baseline": updated.ExistingOperation.ActivationBaseline,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The previous release, systemd state, unit/configuration fingerprints and SQLite/WAL identity are journaled. Activation remains disabled; a final stopped-service SQLite recovery snapshot and full rollback transaction are still required.",
	})
}
