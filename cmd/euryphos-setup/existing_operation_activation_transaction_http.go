package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type existingOperationActivationExecutionPreflightPayload struct {
	OperationID              string
	Target                   setupOperationTarget
	ManifestSHA256           string
	LiveIdentitySHA256       string
	Artifact                 setupReleaseVerificationEvidence
	ActivationBaselineSHA256 string
	ServiceQuiescenceSHA256  string
	RollbackInputsSHA256     string
	FinalBackupReceiptSHA256 string
	FinalBackupSHA256        string
	FinalBackupSizeBytes     uint64
	FinalBackupOffHostSHA256 string
	OffHostDestination       string
	StageReceiptSHA256       string
	PayloadReceiptSHA256     string
	PublishedReceiptSHA256   string
	CurrentInspection        existingOperationActivationInspection
	CapturedAt               time.Time
}

// calculateExistingOperationActivationExecutionPreflightDigest calculates the digest of the activation execution preflight.
func calculateExistingOperationActivationExecutionPreflightDigest(
	operation setupOperation,
	artifact setupReleaseVerificationEvidence,
	offHost existingOperationOffHostFingerprint,
	inspection existingOperationActivationInspection,
	capturedAt time.Time,
) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil || record.ActivationBaseline == nil ||
		record.ServiceQuiescedAt == nil || record.RollbackInputsAt == nil ||
		record.FinalRollbackBackupAt == nil || record.FinalRollbackOffHostVerifiedAt == nil ||
		record.PublishedAt == nil || capturedAt.IsZero() ||
		!setupPlanDigestPattern.MatchString(record.ActivationBaseline.Digest) ||
		!setupPlanDigestPattern.MatchString(record.ServiceQuiescenceReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.RollbackInputsReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.FinalRollbackBackupReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PublishedReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PayloadReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.StagedReceiptSHA256) {
		return "", errors.New("activation execution preflight is missing a saved publication or recovery receipt")
	}
	if offHost.SizeBytes != record.FinalRollbackBackupSizeBytes ||
		offHost.SHA256 != record.FinalRollbackBackupSHA256 ||
		offHost.Destination != record.FinalRollbackOffHostDestination ||
		offHost.SizeBytes == 0 || !setupPlanDigestPattern.MatchString(offHost.SHA256) {
		return "", errors.New("final off-host recovery copy does not match the approved snapshot")
	}
	if !existingOperationReleaseEvidenceMatches(record.Artifact, artifact) ||
		artifact.VerifiedAt.After(capturedAt) || capturedAt.Sub(artifact.VerifiedAt) > existingOperationMaxReviewAge {
		return "", errors.New("fresh release provenance no longer matches the approved operation")
	}
	if err := validateFinalRollbackSnapshotInspection(operation, inspection); err != nil {
		return "", err
	}
	if err := validateRollbackInputsBaseline(operation, inspection); err != nil {
		return "", err
	}
	payload := existingOperationActivationExecutionPreflightPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		Artifact: artifact,
		ActivationBaselineSHA256: record.ActivationBaseline.Digest,
		ServiceQuiescenceSHA256: record.ServiceQuiescenceReceiptSHA256,
		RollbackInputsSHA256: record.RollbackInputsReceiptSHA256,
		FinalBackupReceiptSHA256: record.FinalRollbackBackupReceiptSHA256,
		FinalBackupSHA256: record.FinalRollbackBackupSHA256,
		FinalBackupSizeBytes: record.FinalRollbackBackupSizeBytes,
		FinalBackupOffHostSHA256: offHost.SHA256,
		OffHostDestination: offHost.Destination,
		StageReceiptSHA256: record.StagedReceiptSHA256,
		PayloadReceiptSHA256: record.PayloadReceiptSHA256,
		PublishedReceiptSHA256: record.PublishedReceiptSHA256,
		CurrentInspection: inspection,
		CapturedAt: capturedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode activation execution preflight: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationActivationExecutionPreflight persists the verified activation execution preflight.
func recordExistingOperationActivationExecutionPreflight(
	operation *setupOperation,
	artifact setupReleaseVerificationEvidence,
	offHost existingOperationOffHostFingerprint,
	inspection existingOperationActivationInspection,
	at time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationExecutionPreflightAt != nil ||
		operation.ExistingOperation.ActivationTransactionAt != nil {
		return errors.New("approved operation is not ready for a one-time activation execution preflight")
	}
	if err := validateApprovedExistingOperationForPreflight(*operation, at); err != nil {
		return err
	}
	if !successfulExistingOperationStep(*operation, "activation_preflight") ||
		!successfulExistingOperationStep(*operation, "service_quiescence") ||
		!successfulExistingOperationStep(*operation, "rollback_inputs_capture") ||
		!successfulExistingOperationStep(*operation, "final_recovery_snapshot") ||
		!successfulExistingOperationStep(*operation, "final_recovery_offhost_verification") ||
		!successfulExistingOperationStep(*operation, "release_publication") {
		return errors.New("the operation has not completed every activation and recovery preparation step")
	}
	digest, err := calculateExistingOperationActivationExecutionPreflightDigest(*operation, artifact, offHost, inspection, at)
	if err != nil {
		return err
	}
	at = at.UTC()
	operation.ExistingOperation.ActivationExecutionPreflightAt = &at
	operation.ExistingOperation.ActivationExecutionPreflightSHA256 = digest
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "activation_execution_preflight" {
			continue
		}
		if found || operation.Steps[i].Status == "running" || operation.Steps[i].Status == "succeeded" {
			return errors.New("an activation execution preflight already exists or is running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].StartedAt = &at
		operation.Steps[i].FinishedAt = &at
		operation.Steps[i].Detail = "The final target, inactive release, signed provenance, unit/configuration rollback inputs and stopped-service SQLite snapshot were freshly reverified. This digest authorizes only the immediately following one-shot activation transaction."
	}
	if !found {
		if len(operation.Steps) >= 20 {
			return errors.New("the operation journal has no room for an activation execution preflight")
		}
		operation.Steps = append(operation.Steps, setupOperationStep{
			Name: "activation_execution_preflight", Status: "succeeded",
			StartedAt: &at, FinishedAt: &at,
			Detail: "The final target, inactive release, signed provenance, unit/configuration rollback inputs and stopped-service SQLite snapshot were freshly reverified. This digest authorizes only the immediately following one-shot activation transaction.",
		})
	}
	operation.Events = appendSetupOperationEvent(operation.Events, at,
		"Completed a fresh activation execution preflight bound to the exact final off-host SQLite snapshot and inactive release.")
	return nil
}

// recordExistingOperationActivationTransaction records the durable activation transaction state.
func recordExistingOperationActivationTransaction(
	operation *setupOperation,
	receipt existingOperationActivationTransactionReceipt,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationTransactionAt != nil ||
		operation.ExistingOperation.ActivationExecutionPreflightAt == nil ||
		now.IsZero() || receipt.PublishedAt.IsZero() || receipt.PublishedAt.After(now) ||
		!receipt.PublishedAt.After(operation.ExistingOperation.ActivationExecutionPreflightAt.UTC()) {
		return errors.New("operation is not ready to record a completed one-shot activation transaction")
	}
	digest, err := calculateExistingOperationActivationTransactionReceiptDigest(*operation, receipt)
	if err != nil {
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("activation transaction receipt digest does not match its contents")
	}
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "activation_transaction" {
			continue
		}
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("activation transaction journal step is missing, duplicated or not running")
		}
		found = true
		switch receipt.State {
		case "activated_running", "activated_inactive":
			operation.Steps[i].Status = "succeeded"
			operation.Steps[i].Detail = "The target release is active in the original service state, with verified systemd unit, API/UI health where applicable and SQLite integrity."
		case "rolled_back":
			operation.Steps[i].Status = "failed"
			operation.Steps[i].Detail = "Activation failed and the transaction restored the previous release, unit, configuration, SQLite snapshot and original service state."
		case "not_activated":
			operation.Steps[i].Status = "failed"
			operation.Steps[i].Detail = "The candidate release was not activated. The previous release and original service state were verified."
		case "rollback_failed":
			operation.Steps[i].Status = "unknown"
			operation.Steps[i].Detail = "The transaction could not prove a complete rollback. Manual remote inspection is required; automatic replay is disabled."
		default:
			return errors.New("activation transaction returned an unsupported outcome")
		}
		finished := receipt.PublishedAt.UTC()
		operation.Steps[i].FinishedAt = &finished
	}
	if !found {
		return errors.New("activation transaction journal step is missing")
	}
	at := receipt.PublishedAt.UTC()
	record := operation.ExistingOperation
	record.ActivationTransactionAt = &at
	record.ActivationTransactionOutcome = receipt.State
	record.ActivationTransactionCurrentPath = receipt.CurrentReleasePath
	record.ActivationTransactionReceiptSHA256 = digest
	record.ActivationTransactionAPIHealth = receipt.APIHealth
	record.ActivationTransactionUIHealth = receipt.UIHealth
	record.ActivationTransactionFailure = receipt.FailureReason
	switch receipt.State {
	case "activated_running", "activated_inactive", "rolled_back", "not_activated":
		operation.Status = setupOperationCompleted
		operation.RequiresInspection = false
		operation.LastError = ""
	case "rollback_failed":
		operation.Status = setupOperationInterrupted
		operation.RequiresInspection = true
		operation.LastError = "The activation transaction could not prove a complete rollback. Inspect the current release link, systemd unit/configuration, service state and SQLite database over the verified SSH connection. The transaction will never be replayed automatically."
	}
	operation.UpdatedAt = now.UTC()
	operation.Events = appendSetupOperationEvent(operation.Events, at,
		"Activation transaction finished with outcome "+receipt.State+"; failure classification: "+receipt.FailureReason+".")
	return validateSetupOperation(*operation)
}

// markActivationTransactionUnknown marks an activation transaction unknown after an interrupted result.
func (a *setupApp) markActivationTransactionUnknown(operationID, reason string) {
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
		current.LastError = "The activation transaction outcome could not be confirmed. Inspect the remote release link, systemd unit/configuration, service state and SQLite database before any further action. The transaction will not be replayed automatically."
		for i := range current.Steps {
			if current.Steps[i].Name == "activation_transaction" && current.Steps[i].Status == "running" {
				current.Steps[i].Status = "unknown"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "The workstation lost a definitive transaction receipt or could not persist it. The server may have activated or rolled back; explicit read-only inspection is mandatory."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Activation transaction outcome is uncertain; manual inspection is required. "+boundedSetupDetail(reason, 220))
		return validateSetupOperation(*current)
	})
}

// activationTargetMatches checks whether the inspected target matches the approved activation target.
func activationTargetMatches(target *targetConnection, operation setupOperation) bool {
	return target != nil && target.client != nil && target.state.Connected &&
		target.state.ExistingInstallation &&
		target.state.Host == operation.Target.Host &&
		target.state.Port == operation.Target.Port &&
		target.state.Username == operation.Target.Username &&
		target.state.Username == operation.ExistingOperation.InitiatingPrincipal &&
		target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version &&
		target.state.Architecture == operation.Target.Architecture
}

// executeExistingDeploymentActivation executes the approved deployment activation transaction.
func (a *setupApp) executeExistingDeploymentActivation(w http.ResponseWriter, r *http.Request) {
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
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	record := operation.ExistingOperation
	if err := validateApprovedExistingOperationForPreflight(operation, time.Now().UTC()); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if record.ActivationBaseline == nil || record.ActivationExecutionPreflightAt != nil ||
		record.ActivationTransactionAt != nil || record.FinalRollbackOffHostVerifiedAt == nil || record.RollbackInputsAt == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "a clean approved operation with an unused final recovery gate is required"})
		return
	}
	if err := validateExistingOperationActivationBaseline(operation, *record.ActivationBaseline); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved activation baseline is invalid: " + err.Error()})
		return
	}
	if !successfulExistingOperationStep(operation, "activation_preflight") ||
		!successfulExistingOperationStep(operation, "service_quiescence") ||
		!successfulExistingOperationStep(operation, "rollback_inputs_capture") ||
		!successfulExistingOperationStep(operation, "final_recovery_snapshot") ||
		!successfulExistingOperationStep(operation, "final_recovery_offhost_verification") ||
		!successfulExistingOperationStep(operation, "release_publication") {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "all signed-release, quiescence and rollback prerequisites must be complete before activation"})
		return
	}
	confirmation := "ACTIVATE EURYPHOS RELEASE " + record.Artifact.VersionTag + " FOR OPERATION " + operation.ID
	if r.URL.Query().Get("confirmation") != confirmation {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "the typed activation confirmation does not match the exact approved release and operation"})
		return
	}

	a.mu.Lock()
	target := a.target
	if !activationTargetMatches(target, operation) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the exact approved SSH target using the initiating account and verified host key"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	offHostOperation, err := newFinalRollbackOffHostOperation(operation)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	offHost, err := hashExistingOperationOffHostUpload(w, r, offHostOperation)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil || calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master deployment manifest no longer matches the approved review"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer identifies exactly one supported Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer declares the approved single-node embedded SQLite profile"})
		return
	}

	stage, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil || stage.State != "staged" || stage.Path != record.StagedPath ||
		stage.SizeBytes != record.StagedSizeBytes || stage.SHA256 != record.StagedSHA256 ||
		stage.ReceiptSHA256 != record.StagedReceiptSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the staged signed archive no longer matches its saved receipt"})
		return
	}
	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared four-file payload could not be re-confirmed"})
		return
	}
	payloadDigest, err := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if err != nil || payloadDigest != record.PayloadReceiptSHA256 ||
		payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared payload no longer matches its saved receipt"})
		return
	}
	published, err := inspectRemoteExistingOperationPublishedRelease(client, operation, payload.Files, useSudo)
	if err != nil || published.State != "published" || published.Path != record.PublishedReleasePath ||
		published.ManifestSHA256 != record.PublishedManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the inactive versioned release no longer matches its approved publication receipt"})
		return
	}
	publishedDigest, err := calculateExistingOperationPublishedReleaseReceiptDigest(operation, published)
	if err != nil || publishedDigest != record.PublishedReceiptSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the published release receipt could not be revalidated"})
		return
	}

	rollbackInputs, err := inspectRemoteExistingOperationRollbackInputs(client, operation, useSudo)
	if err != nil || rollbackInputs.State != "present" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the private unit/configuration rollback inputs are missing or unsafe"})
		return
	}
	rollbackInputs.CapturedAt = record.RollbackInputsAt.UTC()
	rollbackDigest, err := calculateExistingOperationRollbackInputsReceiptDigest(operation, rollbackInputs)
	if err != nil || rollbackDigest != record.RollbackInputsReceiptSHA256 ||
		rollbackInputs.Path != record.RollbackInputsPath ||
		rollbackInputs.UnitSizeBytes != record.RollbackInputsUnitSizeBytes ||
		rollbackInputs.ConfigSizeBytes != record.RollbackInputsConfigSizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the private rollback inputs no longer match their saved baseline receipt"})
		return
	}

	finalBackup, err := inspectRemoteExistingOperationFinalBackup(client, operation, useSudo)
	if err != nil || finalBackup.State != "present" ||
		finalBackup.Metadata.SizeBytes != record.FinalRollbackBackupSizeBytes ||
		finalBackup.Metadata.SHA256 != record.FinalRollbackBackupSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the final stopped-service SQLite snapshot no longer matches its saved receipt"})
		return
	}
	if offHost.SizeBytes != finalBackup.Metadata.SizeBytes || offHost.SHA256 != finalBackup.Metadata.SHA256 ||
		offHost.Destination != record.FinalRollbackOffHostDestination {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the reselected off-host SQLite snapshot does not match the verified target copy"})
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
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the exact signed release and checksum manifest could not be freshly verified"})
		return
	}
	if !existingOperationReleaseEvidenceMatches(record.Artifact, evidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "fresh signed-release provenance differs from the approved source, asset or signer"})
		return
	}

	// This final remote inspection runs immediately before the transaction and
	// refuses any service, release, unit, configuration or SQLite drift.
	inspection, err := inspectRemoteExistingOperationActivation(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the quiesced target state could not be re-inspected before activation"})
		return
	}
	if err := validateFinalRollbackSnapshotInspection(operation, inspection); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current target no longer matches the saved inactive activation baseline: " + err.Error()})
		return
	}
	if err := validateRollbackInputsBaseline(operation, inspection); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && activationTargetMatches(target, operation)
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH target changed during the final activation preflight"})
		return
	}

	preflightAt := time.Now().UTC()
	if err := recordExistingOperationActivationExecutionPreflight(&operation, evidence, offHost, inspection, preflightAt); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "activation execution preflight failed: " + err.Error()})
		return
	}
	var nonceBytes [8]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not generate a transaction nonce"})
		return
	}
	nonce := hex.EncodeToString(nonceBytes[:])
	if _, err := buildExistingOperationActivationTransactionCommand(operation, payload.Files, nonce, useSudo); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "activation transaction command failed its local safety gates: " + err.Error()})
		return
	}

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationExecutionPreflightAt != nil ||
			current.ExistingOperation.ActivationTransactionAt != nil {
			return errors.New("the operation changed before activation transaction start")
		}
		if err := recordExistingOperationActivationExecutionPreflight(current, evidence, offHost, inspection, preflightAt); err != nil {
			return err
		}
		if current.ExistingOperation.ActivationExecutionPreflightSHA256 != operation.ExistingOperation.ActivationExecutionPreflightSHA256 {
			return errors.New("the activation execution preflight changed before it could be persisted")
		}
		if len(current.Steps) >= 20 {
			return errors.New("the operation journal has no room for an activation transaction step")
		}
		current.Steps = append(current.Steps, setupOperationStep{
			Name: "activation_transaction", Status: "running", StartedAt: &preflightAt,
			Detail: "The exact signed versioned release is being activated once after fresh target, release and off-host rollback verification. The remote script holds a root-owned operation lock and performs compensating rollback on failure.",
		})
		current.Events = appendSetupOperationEvent(current.Events, preflightAt,
			"Started the one-shot activation transaction after a fresh final recovery and release-provenance check.")
		return validateSetupOperation(*current)
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the activation transaction could not be durably started: " + err.Error()})
		return
	}
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation = candidate
			break
		}
	}

	receipt, err := runExistingOperationActivationTransaction(client, operation, payload.Files, nonce, useSudo)
	if err != nil {
		a.markActivationTransactionUnknown(operationID, err.Error())
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{
			"status": "activation_outcome_unknown",
			"requires_manual_inspection": true,
			"activation_enabled": false,
			"execution_enabled": false,
			"message": "The remote activation command did not return a definitive receipt. The operation is interrupted and will not be replayed automatically. Inspect the target before taking any further action.",
		})
		return
	}
	digest, err := calculateExistingOperationActivationTransactionReceiptDigest(operation, receipt)
	if err != nil {
		a.markActivationTransactionUnknown(operationID, err.Error())
		writeSetup(w, http.StatusBadGateway, apiResponse{"status": "activation_outcome_unknown", "requires_manual_inspection": true, "message": "The remote result could not be bound to the saved operation. Manual inspection is required."})
		return
	}
	receipt.ReceiptSHA256 = digest

	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationExecutionPreflightSHA256 != operation.ExistingOperation.ActivationExecutionPreflightSHA256 {
			return errors.New("the saved activation preflight changed before transaction receipt persistence")
		}
		return recordExistingOperationActivationTransaction(current, receipt, time.Now().UTC())
	}); err != nil {
		a.markActivationTransactionUnknown(operationID, "the definitive remote receipt could not be durably persisted: "+err.Error())
		writeSetup(w, http.StatusInternalServerError, apiResponse{
			"status": "activation_receipt_persistence_unknown",
			"requires_manual_inspection": true,
			"message": "The remote transaction returned a receipt but the workstation could not durably save it. The journal is marked for inspection; the transaction will not be replayed.",
		})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Activation transaction for operation " + operationID + " finished with " + receipt.State + ".")
	statusCode := http.StatusOK
	if receipt.State == "rollback_failed" || receipt.State == "rolled_back" || receipt.State == "not_activated" {
		statusCode = http.StatusConflict
	}
	writeSetup(w, statusCode, apiResponse{
		"status": receipt.State,
		"operation": updated,
		"receipt_sha256": digest,
		"failure_reason": receipt.FailureReason,
		"requires_manual_inspection": receipt.State == "rollback_failed",
		"activation_enabled": false,
		"execution_enabled": false,
		"message": activationTransactionOutcomeMessage(receipt.State),
	})
}

// activationTransactionOutcomeMessage returns an operator-facing message for an activation outcome.
func activationTransactionOutcomeMessage(state string) string {
	switch state {
	case "activated_running":
		return "The approved release is active. The original enabled state was preserved, and API, UI and SQLite postconditions passed."
	case "activated_inactive":
		return "The approved release is now selected, and the service remains inactive exactly as it was before the operation. The release link, unit and SQLite state were verified."
	case "rolled_back":
		return "Activation did not pass its postconditions. The previous release, systemd unit, configuration, SQLite snapshot and original service state were restored and verified."
	case "not_activated":
		return "The candidate release was not activated. The previous release and original service state remain in place."
	case "rollback_failed":
		return "Activation or rollback did not reach a fully verified state. Manual remote inspection is required; automatic retry is disabled."
	default:
		return "The activation transaction returned an unknown state. Manual inspection is required."
	}
}

// The inspection script is read-only. It never starts/stops services, changes
// release links, writes configuration or modifies SQLite.
const existingOperationActivationTransactionInspectScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
old_release="${2:-}"
old_binary_sha="${3:-}"
new_release="${4:-}"
new_binary_sha="${5:-}"
old_unit_sha="${6:-}"
old_config_sha="${7:-}"
new_unit_sha="${8:-}"
database_path="${9:-}"
old_user_version="${10:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$old_release" == /opt/euryphos/releases/* && "$old_release" != *'/../'* ]] || exit 21
[[ "$new_release" == /opt/euryphos/releases/* && "$new_release" != *'/../'* ]] || exit 22
[[ "$old_binary_sha" =~ ^[a-f0-9]{64}$ && "$new_binary_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$old_unit_sha" =~ ^[a-f0-9]{64}$ && "$old_config_sha" =~ ^[a-f0-9]{64}$ && "$new_unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 24
[[ "$database_path" == /var/lib/euryphos/* && "$database_path" != *'/../'* ]] || exit 25
[[ "$old_user_version" =~ ^[0-9]{1,9}$ ]] || exit 26
current_link='/opt/euryphos/current'
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
[[ -L "$current_link" ]] || exit 27
current_path="$(readlink -f -- "$current_link" 2>/dev/null || true)"
[[ "$current_path" == "$old_release" || "$current_path" == "$new_release" ]] || exit 28
[[ -d "$current_path" && ! -L "$current_path" ]] || exit 29
[[ -f "$current_path/VERSION" && ! -L "$current_path/VERSION" ]] || exit 30
[[ -f "$current_path/euryphos-server" && ! -L "$current_path/euryphos-server" ]] || exit 31
current_version="$(cat -- "$current_path/VERSION" 2>/dev/null || true)"
binary_sha="$(sha256sum -- "$current_path/euryphos-server" 2>/dev/null | awk '{print $1}' || true)"
if [[ "$current_path" == "$old_release" ]]; then
  [[ "$binary_sha" == "$old_binary_sha" ]] || exit 32
else
  [[ "$binary_sha" == "$new_binary_sha" ]] || exit 33
fi
[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 34
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == root:root:644:1 ]] || exit 35
[[ -f "$config_file" && ! -L "$config_file" ]] || exit 36
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == root:root:600:1 ]] || exit 37
unit_sha="$(sha256sum -- "$unit_file" 2>/dev/null | awk '{print $1}' || true)"
config_sha="$(sha256sum -- "$config_file" 2>/dev/null | awk '{print $1}' || true)"
load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
enabled_state="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
process_exe=""
if [[ "$main_pid" =~ ^[1-9][0-9]*$ ]]; then process_exe="$(readlink -f -- "/proc/$main_pid/exe" 2>/dev/null || true)"; fi
db_quick=""
db_foreign=""
db_version=""
db_sha=""
db_size=0
[[ -f "$database_path" && ! -L "$database_path" ]] || exit 38
[[ "$(stat -c '%U:%G:%h' -- "$database_path" 2>/dev/null || true)" == euryphos:euryphos:1 ]] || exit 39
db_size="$(stat -c '%s' -- "$database_path" 2>/dev/null || printf '0')"
db_sha="$(sha256sum -- "$database_path" 2>/dev/null | awk '{print $1}' || true)"
db_quick="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA quick_check;' 2>/dev/null || true)"
db_foreign="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA foreign_key_check;' 2>/dev/null || true)"
db_version="$(timeout -k 5 30 sqlite3 -readonly "$database_path" 'PRAGMA user_version;' 2>/dev/null || true)"
[[ "$db_size" =~ ^[1-9][0-9]{0,14}$ && "$db_quick" == ok && -z "$db_foreign" && "$db_version" == "$old_user_version" ]] || exit 40
tables="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || exit 41
[[ "$tables" == 4 ]] || exit 42
admins="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || exit 43
[[ "$admins" =~ ^[0-9]+$ && "$admins" -ge 1 ]] || exit 44
primary="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || exit 45
[[ "$primary" == 1 ]] || exit 46
api_health=not_run
ui_health=not_run
if [[ "$active_state" == active ]]; then
  command -v curl >/dev/null 2>&1 || exit 47
  command -v jq >/dev/null 2>&1 || exit 48
  https_server_name="$(awk -F= '$1 == "EURYPHOS_HTTPS_SERVER_NAME" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file")"
  https_listen_addr="$(awk -F= '$1 == "EURYPHOS_HTTPS_LISTEN" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file")"
  https_listen_addr="${https_listen_addr:-0.0.0.0:443}"
  https_port="${https_listen_addr##*:}"
  trust_bundle="/etc/euryphos/pki/services/master/tls.crt"
  [[ -n "$https_server_name" && "$https_server_name" != *[!A-Za-z0-9.:-]* &&
     "$https_port" =~ ^[0-9]{1,5}$ && "$https_port" -gt 0 && "$https_port" -le 65535 &&
     "$https_port" != "80" && -s "$trust_bundle" ]] || exit 49
  if curl -4 -fsS --noproxy '*' --cacert "$trust_bundle" --resolve "${https_server_name}:${https_port}:127.0.0.1" --connect-timeout 2 --max-time 4 "https://${https_server_name}:${https_port}/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null; then api_health=passed; else api_health=failed; fi
  if curl -4 -fsS --noproxy '*' --cacert "$trust_bundle" --resolve "${https_server_name}:${https_port}:127.0.0.1" --connect-timeout 2 --max-time 4 "https://${https_server_name}:${https_port}/login" >/dev/null 2>&1; then ui_health=passed; else ui_health=failed; fi
fi
printf '__EURYPHOS_ACTIVATION_INSPECT_CURRENT__=%s\n' "$current_path"
printf '__EURYPHOS_ACTIVATION_INSPECT_VERSION__=%s\n' "$current_version"
printf '__EURYPHOS_ACTIVATION_INSPECT_BINARY_SHA256__=%s\n' "$binary_sha"
printf '__EURYPHOS_ACTIVATION_INSPECT_UNIT_SHA256__=%s\n' "$unit_sha"
printf '__EURYPHOS_ACTIVATION_INSPECT_CONFIG_SHA256__=%s\n' "$config_sha"
printf '__EURYPHOS_ACTIVATION_INSPECT_LOAD__=%s\n' "$load_state"
printf '__EURYPHOS_ACTIVATION_INSPECT_ACTIVE__=%s\n' "$active_state"
printf '__EURYPHOS_ACTIVATION_INSPECT_ENABLED__=%s\n' "$enabled_state"
printf '__EURYPHOS_ACTIVATION_INSPECT_PID__=%s\n' "$main_pid"
printf '__EURYPHOS_ACTIVATION_INSPECT_PROCESS__=%s\n' "$process_exe"
printf '__EURYPHOS_ACTIVATION_INSPECT_DB_SIZE__=%s\n' "$db_size"
printf '__EURYPHOS_ACTIVATION_INSPECT_DB_SHA256__=%s\n' "$db_sha"
printf '__EURYPHOS_ACTIVATION_INSPECT_DB_QUICK__=%s\n' "$db_quick"
printf '__EURYPHOS_ACTIVATION_INSPECT_DB_FOREIGN__=%s\n' "$db_foreign"
printf '__EURYPHOS_ACTIVATION_INSPECT_DB_VERSION__=%s\n' "$db_version"
printf '__EURYPHOS_ACTIVATION_INSPECT_API__=%s\n' "$api_health"
printf '__EURYPHOS_ACTIVATION_INSPECT_UI__=%s\n' "$ui_health"
`

type existingOperationActivationTransactionInspection struct {
	CurrentPath    string
	CurrentVersion string
	BinarySHA256   string
	UnitSHA256     string
	ConfigSHA256   string
	LoadState      string
	ActiveState    string
	EnabledState   string
	MainPID        uint64
	ProcessPath    string
	DatabaseSize   uint64
	DatabaseSHA256 string
	DatabaseQuick  string
	DatabaseForeign string
	DatabaseVersion uint64
	APIHealth      string
	UIHealth       string
}

// inspectRemoteExistingOperationActivationTransaction inspects the activation transaction on the remote target.
func inspectRemoteExistingOperationActivationTransaction(
	client *ssh.Client,
	operation setupOperation,
	newServerSHA string,
	newUnitSHA string,
	useSudo bool,
) (existingOperationActivationTransactionInspection, error) {
	var result existingOperationActivationTransactionInspection
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil || record.ActivationBaseline == nil ||
		!setupPlanDigestPattern.MatchString(newServerSHA) || !setupPlanDigestPattern.MatchString(newUnitSHA) {
		return result, errors.New("saved activation baseline or candidate unit fingerprint is unavailable")
	}
	baseline := record.ActivationBaseline
	args := []string{
		operation.ID,
		baseline.PreviousReleasePath,
		baseline.PreviousBinarySHA256,
		record.PublishedReleasePath,
		newServerSHA,
		baseline.ServiceUnitSHA256,
		baseline.ConfigSHA256,
		newUnitSHA,
		baseline.DatabasePath,
		strconv.FormatUint(baseline.SQLiteUserVersion, 10),
	}
	quoted := make([]string, len(args))
	for i, value := range args {
		quoted[i] = existingOperationShellQuote(value)
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	command := prefix + "bash -s -- " + strings.Join(quoted, " ") +
		" <<'EURYPHOS_ACTIVATION_TRANSACTION_INSPECT'\n" +
		existingOperationActivationTransactionInspectScript + "\nEURYPHOS_ACTIVATION_TRANSACTION_INSPECT"
	output, err := remoteOutputWithTimeout(client, command, 45*time.Second, existingOperationActivationTransactionOutput)
	if err != nil {
		return result, fmt.Errorf("inspect interrupted activation transaction state over SSH: %w", err)
	}
	fields := make(map[string]string, 20)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_ACTIVATION_INSPECT_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return result, errors.New("activation transaction inspection returned duplicate metadata")
		}
		fields[parts[0]] = parts[1]
	}
	value := func(name string) string { return fields["__EURYPHOS_ACTIVATION_INSPECT_"+name+"__"] }
	result.CurrentPath = value("CURRENT")
	result.CurrentVersion = value("VERSION")
	result.BinarySHA256 = value("BINARY_SHA256")
	if !setupPlanDigestPattern.MatchString(result.BinarySHA256) {
		return result, errors.New("activation inspection returned an invalid server binary checksum")
	}
	result.UnitSHA256 = value("UNIT_SHA256")
	result.ConfigSHA256 = value("CONFIG_SHA256")
	result.LoadState = value("LOAD")
	result.ActiveState = value("ACTIVE")
	result.EnabledState = value("ENABLED")
	result.ProcessPath = value("PROCESS")
	result.DatabaseQuick = value("DB_QUICK")
	result.DatabaseForeign = value("DB_FOREIGN")
	result.APIHealth = value("API")
	result.UIHealth = value("UI")
	var parseErr error
	result.MainPID, parseErr = strconv.ParseUint(value("PID"), 10, 32)
	if parseErr != nil {
		return result, errors.New("activation inspection returned an invalid systemd PID")
	}
	result.DatabaseSize, parseErr = strconv.ParseUint(value("DB_SIZE"), 10, 64)
	if parseErr != nil || result.DatabaseSize == 0 {
		return result, errors.New("activation inspection returned an invalid SQLite file size")
	}
	result.DatabaseSHA256 = value("DB_SHA256")
	if !setupPlanDigestPattern.MatchString(result.DatabaseSHA256) {
		return result, errors.New("activation inspection returned an invalid SQLite checksum")
	}
	result.DatabaseVersion, parseErr = strconv.ParseUint(value("DB_VERSION"), 10, 32)
	if parseErr != nil {
		return result, errors.New("activation inspection returned an invalid SQLite schema version")
	}
	if result.CurrentPath != baseline.PreviousReleasePath && result.CurrentPath != record.PublishedReleasePath {
		return result, errors.New("activation inspection returned an unexpected current release path")
	}
	if result.LoadState != "loaded" ||
		(result.ActiveState != "active" && result.ActiveState != "inactive" &&
			result.ActiveState != "activating" && result.ActiveState != "deactivating" && result.ActiveState != "failed") ||
		(result.EnabledState != "enabled" && result.EnabledState != "disabled") {
		return result, errors.New("activation inspection returned an unsupported systemd state")
	}
	if (result.ActiveState == "active" && result.MainPID == 0) ||
		(result.ActiveState != "active" && result.MainPID != 0) {
		return result, errors.New("activation inspection returned an inconsistent systemd PID")
	}
	return result, nil
}

// classifyExistingOperationActivationTransactionInspection classifies the remote activation transaction inspection result.
func classifyExistingOperationActivationTransactionInspection(
	operation setupOperation,
	inspection existingOperationActivationTransactionInspection,
	newServerSHA string,
	newUnitSHA string,
) string {
	record := operation.ExistingOperation
	if record == nil || record.ActivationBaseline == nil {
		return "mixed_or_unknown"
	}
	baseline := record.ActivationBaseline
	if inspection.LoadState != "loaded" ||
		inspection.EnabledState != baseline.ServiceEnabledState ||
		inspection.ConfigSHA256 != baseline.ConfigSHA256 ||
		inspection.DatabaseQuick != "ok" || inspection.DatabaseForeign != "" ||
		inspection.DatabaseVersion != baseline.SQLiteUserVersion ||
		inspection.DatabaseSize == 0 {
		return "mixed_or_unknown"
	}
	if inspection.CurrentPath == record.PublishedReleasePath &&
		inspection.CurrentVersion == record.PublishedVersion &&
		inspection.BinarySHA256 == newServerSHA &&
		inspection.UnitSHA256 == newUnitSHA {
		if baseline.ServiceActiveState == "active" &&
			inspection.ActiveState == "active" &&
			inspection.ProcessPath == record.PublishedReleasePath+"/euryphos-server" &&
			inspection.APIHealth == "passed" && inspection.UIHealth == "passed" {
			return "candidate_release_active"
		}
		if baseline.ServiceActiveState == "inactive" &&
			inspection.ActiveState == "inactive" && inspection.MainPID == 0 &&
			inspection.APIHealth == "not_run" && inspection.UIHealth == "not_run" {
			return "candidate_release_selected_service_remains_inactive"
		}
		return "mixed_or_unknown"
	}
	if inspection.CurrentPath == baseline.PreviousReleasePath &&
		inspection.CurrentVersion == baseline.PreviousReleaseVersion &&
		inspection.BinarySHA256 == baseline.PreviousBinarySHA256 &&
		inspection.UnitSHA256 == baseline.ServiceUnitSHA256 {
		if baseline.ServiceActiveState == "active" &&
			inspection.ActiveState == "active" &&
			inspection.ProcessPath == baseline.PreviousReleasePath+"/euryphos-server" &&
			inspection.APIHealth == "passed" && inspection.UIHealth == "passed" {
			return "previous_release_restored"
		}
		if baseline.ServiceActiveState == "inactive" &&
			inspection.ActiveState == "inactive" && inspection.MainPID == 0 &&
			inspection.APIHealth == "not_run" && inspection.UIHealth == "not_run" {
			return "previous_release_restored"
		}
	}
	return "mixed_or_unknown"
}

// inspectExistingDeploymentActivationTransaction inspects and records the current deployment activation transaction state.
func (a *setupApp) inspectExistingDeploymentActivationTransaction(w http.ResponseWriter, r *http.Request) {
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
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	if operation.Status != setupOperationInterrupted || !operation.RequiresInspection ||
		record.ActivationTransactionAt != nil || record.ActivationExecutionPreflightAt == nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "read-only transaction inspection is available only for an interrupted, uncertain activation attempt"})
		return
	}
	a.mu.Lock()
	target := a.target
	if !activationTargetMatches(target, operation) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the exact approved SSH target using the initiating account and verified host key"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the prepared payload could not be read during interrupted-transaction inspection"})
		return
	}
	payloadDigest, digestErr := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if digestErr != nil || payloadDigest != record.PayloadReceiptSHA256 ||
		payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared payload does not match its saved receipt"})
		return
	}
	unitSHA, serverSHA := "", ""
	for _, file := range payload.Files {
		switch file.Name {
		case "euryphos.service":
			unitSHA = file.SHA256
		case "euryphos-server":
			serverSHA = file.SHA256
		}
	}
	if !setupPlanDigestPattern.MatchString(unitSHA) || !setupPlanDigestPattern.MatchString(serverSHA) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the candidate systemd unit fingerprint is unavailable"})
		return
	}
	remote, err := inspectRemoteExistingOperationActivationTransaction(client, operation, serverSHA, unitSHA, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "read-only activation transaction inspection failed; the operation remains blocked"})
		return
	}
	finalBackup, backupErr := inspectRemoteExistingOperationFinalBackup(client, operation, useSudo)
	backupVerified := backupErr == nil && finalBackup.State == "present" &&
		finalBackup.Metadata.SizeBytes == record.FinalRollbackBackupSizeBytes &&
		finalBackup.Metadata.SHA256 == record.FinalRollbackBackupSHA256
	rollbackInputs, rollbackErr := inspectRemoteExistingOperationRollbackInputs(client, operation, useSudo)
	rollbackInputsVerified := false
	if rollbackErr == nil && rollbackInputs.State == "present" {
		rollbackInputs.CapturedAt = record.RollbackInputsAt.UTC()
		digest, digestErr := calculateExistingOperationRollbackInputsReceiptDigest(operation, rollbackInputs)
		rollbackInputsVerified = digestErr == nil && digest == record.RollbackInputsReceiptSHA256 &&
			rollbackInputs.Path == record.RollbackInputsPath &&
			rollbackInputs.UnitSizeBytes == record.RollbackInputsUnitSizeBytes &&
			rollbackInputs.ConfigSizeBytes == record.RollbackInputsConfigSizeBytes
	}
	state := classifyExistingOperationActivationTransactionInspection(operation, remote, serverSHA, unitSHA)
	if !backupVerified || !rollbackInputsVerified {
		state = "mixed_or_unknown"
	}
	now := time.Now().UTC()
	_ = a.journal.update(operationID, func(current *setupOperation) error {
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Read-only interrupted activation inspection classified the remote state as "+state+"; no service, release, configuration or SQLite mutation was performed.")
		return nil
	})
	a.appendLog("Read-only activation transaction inspection for operation " + operationID + " returned " + state + ". The interrupted operation remains blocked.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"operation_id": operationID,
		"inspection": remote,
		"final_backup_verified": backupVerified,
		"rollback_inputs_verified": rollbackInputsVerified,
		"requires_manual_inspection": true,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "This is a read-only state classification, not a recovery authorization. The journal remains interrupted and the transaction cannot be replayed automatically.",
	})
}

// activationReceiptFromVerifiedInspection builds a transaction receipt from a verified remote inspection.
func activationReceiptFromVerifiedInspection(
	operation setupOperation,
	state string,
	inspection existingOperationActivationTransactionInspection,
	at time.Time,
) (existingOperationActivationTransactionReceipt, error) {
	var receipt existingOperationActivationTransactionReceipt
	record := operation.ExistingOperation
	if record == nil || record.ActivationBaseline == nil || record.ActivationExecutionPreflightAt == nil || at.IsZero() ||
		!at.After(record.ActivationExecutionPreflightAt.UTC()) {
		return receipt, errors.New("a saved execution preflight and later inspection timestamp are required")
	}
	receipt = existingOperationActivationTransactionReceipt{
		State: state,
		CurrentReleasePath: inspection.CurrentPath,
		CurrentReleaseVersion: inspection.CurrentVersion,
		ServiceActiveState: inspection.ActiveState,
		ServiceMainPID: inspection.MainPID,
		ServiceEnabledState: inspection.EnabledState,
		DatabasePath: record.ActivationBaseline.DatabasePath,
		DatabaseSizeBytes: inspection.DatabaseSize,
		DatabaseSHA256: inspection.DatabaseSHA256,
		SQLiteUserVersion: inspection.DatabaseVersion,
		APIHealth: inspection.APIHealth,
		UIHealth: inspection.UIHealth,
		PublishedAt: at.UTC(),
		FailureReason: "none",
	}
	switch state {
	case "candidate_release_active":
		if receipt.CurrentReleasePath != record.PublishedReleasePath ||
			receipt.CurrentReleaseVersion != record.PublishedVersion ||
			receipt.ServiceActiveState != "active" ||
			receipt.APIHealth != "passed" || receipt.UIHealth != "passed" {
			return existingOperationActivationTransactionReceipt{}, errors.New("candidate-active inspection no longer satisfies activation postconditions")
		}
		receipt.State = "activated_running"
	case "candidate_release_selected_service_remains_inactive":
		if receipt.CurrentReleasePath != record.PublishedReleasePath ||
			receipt.CurrentReleaseVersion != record.PublishedVersion ||
			receipt.ServiceActiveState != "inactive" || receipt.ServiceMainPID != 0 ||
			receipt.APIHealth != "not_run" || receipt.UIHealth != "not_run" {
			return existingOperationActivationTransactionReceipt{}, errors.New("candidate-inactive inspection no longer preserves the original inactive state")
		}
		receipt.State = "activated_inactive"
		receipt.APIHealth = "not_run_service_was_inactive"
		receipt.UIHealth = "not_run_service_was_inactive"
	case "previous_release_restored":
		baseline := record.ActivationBaseline
		if receipt.CurrentReleasePath != baseline.PreviousReleasePath ||
			receipt.CurrentReleaseVersion != baseline.PreviousReleaseVersion ||
			receipt.ServiceActiveState != baseline.ServiceActiveState ||
			receipt.ServiceEnabledState != baseline.ServiceEnabledState ||
			receipt.SQLiteUserVersion != baseline.SQLiteUserVersion {
			return existingOperationActivationTransactionReceipt{}, errors.New("previous-release inspection does not match the original deployment baseline")
		}
		receipt.State = "rolled_back"
		receipt.FailureReason = "reconciled_previous_release"
	default:
		return existingOperationActivationTransactionReceipt{}, errors.New("mixed or unknown activation state cannot be reconciled")
	}
	if receipt.DatabaseSizeBytes == 0 || !setupPlanDigestPattern.MatchString(receipt.DatabaseSHA256) ||
		(receipt.ServiceActiveState == "active" && receipt.ServiceMainPID == 0) ||
		(receipt.ServiceActiveState == "inactive" && receipt.ServiceMainPID != 0) {
		return existingOperationActivationTransactionReceipt{}, errors.New("verified activation inspection has incomplete service or database facts")
	}
	return receipt, nil
}

// reconcileExistingDeploymentActivation reconciles an interrupted deployment activation with remote state.
func (a *setupApp) reconcileExistingDeploymentActivation(w http.ResponseWriter, r *http.Request) {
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
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	record := operation.ExistingOperation
	if operation.Status != setupOperationInterrupted || !operation.RequiresInspection ||
		record.ActivationTransactionAt != nil || record.ActivationExecutionPreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(record.ActivationExecutionPreflightSHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "only an interrupted, unreceipted activation transaction can be reconciled"})
		return
	}
	var step *setupOperationStep
	for i := range operation.Steps {
		if operation.Steps[i].Name == "activation_transaction" {
			step = &operation.Steps[i]
			break
		}
	}
	if step == nil || step.Status != "unknown" || step.StartedAt == nil || step.FinishedAt == nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the activation transaction does not have an interrupted running step to reconcile"})
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if state != "candidate_release_active" &&
		state != "candidate_release_selected_service_remains_inactive" &&
		state != "previous_release_restored" {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "only a fully verified candidate-active, candidate-inactive or previous-release-restored state can be reconciled"})
		return
	}
	expectedConfirmation := "RECONCILE EURYPHOS OPERATION " + operation.ID + " AS " + state
	if r.URL.Query().Get("confirmation") != expectedConfirmation {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "the typed reconciliation confirmation does not match the operation and observed state"})
		return
	}

	a.mu.Lock()
	target := a.target
	if !activationTargetMatches(target, operation) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the exact approved SSH target using the initiating account and verified host key"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	// The reconciliation path is deliberately journal-only. It does not run
	// an activation, rollback, service-control, or database-write command.
	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil || calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest no longer matches the saved operation; reconciliation remains blocked"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer identifies exactly one supported Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer declares the supported single-node embedded SQLite profile"})
		return
	}

	offHostOperation, err := newFinalRollbackOffHostOperation(operation)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	offHost, err := hashExistingOperationOffHostUpload(w, r, offHostOperation)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}

	payload, err := inspectRemoteExistingOperationPayload(client, operation, useSudo)
	if err != nil || payload.State != "prepared" || payload.Path != record.PayloadPath {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the prepared signed payload could not be reverified; reconciliation remains blocked"})
		return
	}
	payloadDigest, err := calculateExistingOperationPayloadReceiptDigest(operation, payload)
	if err != nil || payloadDigest != record.PayloadReceiptSHA256 || payload.ManifestSHA256 != record.PayloadManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the prepared payload no longer matches its saved receipt"})
		return
	}
	serverSHA, unitSHA := "", ""
	for _, file := range payload.Files {
		switch file.Name {
		case "euryphos-server":
			serverSHA = file.SHA256
		case "euryphos.service":
			unitSHA = file.SHA256
		}
	}
	if !setupPlanDigestPattern.MatchString(serverSHA) || !setupPlanDigestPattern.MatchString(unitSHA) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the published server and unit fingerprints are unavailable"})
		return
	}
	published, err := inspectRemoteExistingOperationPublishedRelease(client, operation, payload.Files, useSudo)
	if err != nil || published.State != "published" ||
		published.Path != record.PublishedReleasePath ||
		published.ManifestSHA256 != record.PublishedManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the inactive published release no longer matches its approved receipt"})
		return
	}
	publishedDigest, err := calculateExistingOperationPublishedReleaseReceiptDigest(operation, published)
	if err != nil || publishedDigest != record.PublishedReceiptSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the published release receipt no longer matches"})
		return
	}

	rollbackInputs, err := inspectRemoteExistingOperationRollbackInputs(client, operation, useSudo)
	if err != nil || rollbackInputs.State != "present" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the private unit/configuration rollback inputs are missing or unsafe"})
		return
	}
	rollbackInputs.CapturedAt = record.RollbackInputsAt.UTC()
	rollbackDigest, err := calculateExistingOperationRollbackInputsReceiptDigest(operation, rollbackInputs)
	if err != nil || rollbackDigest != record.RollbackInputsReceiptSHA256 ||
		rollbackInputs.Path != record.RollbackInputsPath ||
		rollbackInputs.UnitSizeBytes != record.RollbackInputsUnitSizeBytes ||
		rollbackInputs.ConfigSizeBytes != record.RollbackInputsConfigSizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact rollback-input files no longer match the saved baseline"})
		return
	}
	finalBackup, err := inspectRemoteExistingOperationFinalBackup(client, operation, useSudo)
	if err != nil || finalBackup.State != "present" ||
		finalBackup.Metadata.SizeBytes != record.FinalRollbackBackupSizeBytes ||
		finalBackup.Metadata.SHA256 != record.FinalRollbackBackupSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the final stopped-service SQLite snapshot no longer matches its saved receipt"})
		return
	}
	if offHost.SizeBytes != finalBackup.Metadata.SizeBytes ||
		offHost.SHA256 != finalBackup.Metadata.SHA256 ||
		offHost.Destination != record.FinalRollbackOffHostDestination {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the reselected off-host snapshot does not match the verified target backup"})
		return
	}

	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	verifyCtx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	freshEvidence, err := verifier.Verify(verifyCtx, record.Artifact.VersionTag, operation.Target.Architecture)
	if err != nil || !existingOperationReleaseEvidenceMatches(record.Artifact, freshEvidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact signed release provenance could not be freshly reverified for reconciliation"})
		return
	}

	remote, err := inspectRemoteExistingOperationActivationTransaction(client, operation, serverSHA, unitSHA, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "a fresh read-only inspection of the interrupted transaction failed"})
		return
	}
	observedState := classifyExistingOperationActivationTransactionInspection(operation, remote, serverSHA, unitSHA)
	if observedState != state {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the target's current read-only state no longer matches the typed reconciliation classification", "observed_state": observedState})
		return
	}
	receiptAt := time.Now().UTC()
	receipt, err := activationReceiptFromVerifiedInspection(operation, observedState, remote, receiptAt)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && activationTargetMatches(target, operation)
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH target changed during reconciliation"})
		return
	}
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationInterrupted || !current.RequiresInspection ||
			current.ExistingOperation == nil ||
			current.ExistingOperation.ActivationExecutionPreflightSHA256 != record.ActivationExecutionPreflightSHA256 ||
			current.ExistingOperation.ActivationTransactionAt != nil {
			return errors.New("the interrupted operation changed before reconciliation")
		}
		running := false
		for i := range current.Steps {
			if current.Steps[i].Name != "activation_transaction" {
				continue
			}
			if running || current.Steps[i].Status != "unknown" ||
				current.Steps[i].StartedAt == nil || current.Steps[i].FinishedAt == nil {
				return errors.New("the activation transaction step is no longer in a reconcilable unknown state")
			}
			running = true
			current.Steps[i].Status = "running"
			current.Steps[i].FinishedAt = nil
			current.Steps[i].Detail = "The operator explicitly accepted a freshly re-inspected remote state. No remote mutation was issued; this step records only the verified observation."
		}
		if !running {
			return errors.New("the activation transaction step is missing")
		}
		current.Status = setupOperationApproved
		current.RequiresInspection = false
		current.LastError = ""
		current.Events = appendSetupOperationEvent(current.Events, receiptAt,
			"Operator explicitly reconciled activation outcome as "+observedState+" after fresh read-only target and recovery verification; no remote mutation was issued.")
		return recordExistingOperationActivationTransaction(current, receipt, receiptAt)
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified remote outcome could not be safely reconciled into the journal: " + err.Error()})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Operator reconciled interrupted activation operation " + operationID + " as " + observedState + " from a fresh read-only inspection; no remote mutation was issued.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": receipt.State,
		"operation": updated,
		"receipt_sha256": updated.ExistingOperation.ActivationTransactionReceiptSHA256,
		"requires_manual_inspection": false,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": "The journal was reconciled from a fresh read-only observation and explicit operator confirmation. No remote activation, rollback, service or database mutation was performed.",
	})
}
