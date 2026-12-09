package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	euryphosReleaseRepository = "gitarman94/Euryphos"
	euryphosReleaseWorkflowPath = ".github/workflows/release.yml"
	euryphosReleaseSignerWorkflow = "github.com/gitarman94/Euryphos/.github/workflows/release.yml"
	euryphosReleasePredicate = "https://slsa.dev/provenance/v1"
	euryphosReleaseOIDCIssuer = "https://token.actions.githubusercontent.com"
	euryphosReleaseChecksums  = "SHA256SUMS"
	existingOperationMaxReviewAge = 15 * time.Minute
	existingOperationApprovalTTL = 15 * time.Minute
)

var existingOperationVersionTagPattern = regexp.MustCompile(
	`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`,
)
var euryphosRepositoryIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

// setupReleaseVerificationEvidence contains the exact release identity
// produced by the workstation verifier after verifying the archive and
// SHA256SUMS attestations. The journal stores bounded metadata only; no
// artifact bytes or credentials are persisted. Future activation must still
// re-verify the artifact and attestations immediately before any mutation.
type setupReleaseVerificationEvidence struct {
	Repository                       string    `json:"repository"`
	RepositoryID                     string    `json:"repository_id"`
	VersionTag                       string    `json:"version_tag"`
	SourceRef                        string    `json:"source_ref"`
	SourceCommit                     string    `json:"source_commit"`
	Architecture                     string    `json:"architecture"`
	AssetName                        string    `json:"asset_name"`
	AssetSizeBytes                   int64     `json:"asset_size_bytes"`
	AssetSHA256                      string    `json:"asset_sha256"`
	AssetAttestationReportSHA256     string    `json:"asset_attestation_report_sha256"`
	ChecksumsName                    string    `json:"checksums_name"`
	ChecksumsSHA256                  string    `json:"checksums_sha256"`
	ChecksumsDeclaredAssetSHA256     string    `json:"checksums_declared_asset_sha256"`
	ChecksumsAttestationReportSHA256 string    `json:"checksums_attestation_report_sha256"`
	WorkflowPath                     string    `json:"workflow_path"`
	SignerWorkflow                   string    `json:"signer_workflow"`
	PredicateType                    string    `json:"predicate_type"`
	OIDCIssuer                       string    `json:"oidc_issuer"`
	RunnerEnvironment                string    `json:"runner_environment"`
	CertificateSAN                   string    `json:"certificate_san"`
	VerifiedAt                       time.Time `json:"verified_at"`
}

// setupExistingOperationRecord is distinct from the non-executable
// existing_review journal entry. It binds explicit approval to the exact
// reviewed deployment, target identity, selected release evidence and
// fingerprint-matched recovery copy.
type setupExistingOperationRecord struct {
	ReviewID                    string                          `json:"review_id"`
	ReviewDigest                string                          `json:"review_digest"`
	InitiatingPrincipal         string                          `json:"initiating_principal"`
	ExpiresAt                   time.Time                       `json:"expires_at"`
	Artifact                    setupReleaseVerificationEvidence `json:"artifact"`
	ApprovedBy                  string                          `json:"approved_by,omitempty"`
	ApprovalConfirmationSHA256 string                          `json:"approval_confirmation_sha256,omitempty"`
	PreflightAt                 *time.Time                      `json:"preflight_at,omitempty"`
	PreflightSHA256             string                          `json:"preflight_sha256,omitempty"`
	StagedAt                    *time.Time                      `json:"staged_at,omitempty"`
	StagedPath                  string                          `json:"staged_path,omitempty"`
	StagedSizeBytes             uint64                          `json:"staged_size_bytes,omitempty"`
	StagedSHA256                string                          `json:"staged_sha256,omitempty"`
	StagedReceiptSHA256         string                          `json:"staged_receipt_sha256,omitempty"`
	StagedPreflightSHA256       string                          `json:"staged_preflight_sha256,omitempty"`
	StagedPreflightAt           *time.Time                      `json:"staged_preflight_at,omitempty"`
	PayloadPreparedAt           *time.Time                      `json:"payload_prepared_at,omitempty"`
	PayloadPath                 string                          `json:"payload_path,omitempty"`
	PayloadVersion              string                          `json:"payload_version,omitempty"`
	PayloadManifestSHA256       string                          `json:"payload_manifest_sha256,omitempty"`
	PayloadReceiptSHA256        string                          `json:"payload_receipt_sha256,omitempty"`
	PayloadPreflightSHA256      string                          `json:"payload_preflight_sha256,omitempty"`
	PayloadPreflightAt          *time.Time                      `json:"payload_preflight_at,omitempty"`
	PublishedAt                *time.Time                      `json:"published_at,omitempty"`
	PublishedReleasePath       string                          `json:"published_release_path,omitempty"`
	PublishedVersionDirName    string                          `json:"published_version_dir_name,omitempty"`
	PublishedVersion           string                          `json:"published_version,omitempty"`
	PublishedManifestSHA256    string                          `json:"published_manifest_sha256,omitempty"`
	PublishedReceiptSHA256     string                          `json:"published_receipt_sha256,omitempty"`
	PublishedPreflightSHA256   string                          `json:"published_preflight_sha256,omitempty"`
	PublishedPreflightAt       *time.Time                      `json:"published_preflight_at,omitempty"`
	ActivationBaseline         *existingOperationActivationBaseline `json:"activation_baseline,omitempty"`
	ServiceQuiescedAt          *time.Time `json:"service_quiesced_at,omitempty"`
	ServiceQuiescenceMode      string    `json:"service_quiescence_mode,omitempty"`
	ServiceQuiescenceReceiptSHA256 string `json:"service_quiescence_receipt_sha256,omitempty"`
	RollbackInputsAt *time.Time `json:"rollback_inputs_at,omitempty"`
	RollbackInputsPath string `json:"rollback_inputs_path,omitempty"`
	RollbackInputsUnitSizeBytes uint64 `json:"rollback_inputs_unit_size_bytes,omitempty"`
	RollbackInputsUnitSHA256 string `json:"rollback_inputs_unit_sha256,omitempty"`
	RollbackInputsConfigSizeBytes uint64 `json:"rollback_inputs_config_size_bytes,omitempty"`
	RollbackInputsConfigSHA256 string `json:"rollback_inputs_config_sha256,omitempty"`
	RollbackInputsReceiptSHA256 string `json:"rollback_inputs_receipt_sha256,omitempty"`
	ActivationExecutionPreflightAt *time.Time `json:"activation_execution_preflight_at,omitempty"`
	ActivationExecutionPreflightSHA256 string `json:"activation_execution_preflight_sha256,omitempty"`
	ActivationTransactionAt *time.Time `json:"activation_transaction_at,omitempty"`
	ActivationTransactionOutcome string `json:"activation_transaction_outcome,omitempty"`
	ActivationTransactionCurrentPath string `json:"activation_transaction_current_path,omitempty"`
	ActivationTransactionReceiptSHA256 string `json:"activation_transaction_receipt_sha256,omitempty"`
	ActivationTransactionAPIHealth string `json:"activation_transaction_api_health,omitempty"`
	ActivationTransactionUIHealth string `json:"activation_transaction_ui_health,omitempty"`
	ActivationTransactionFailure string `json:"activation_transaction_failure,omitempty"`
	FinalRollbackBackupAt             *time.Time `json:"final_rollback_backup_at,omitempty"`
	FinalRollbackBackupName            string    `json:"final_rollback_backup_name,omitempty"`
	FinalRollbackBackupSizeBytes       uint64    `json:"final_rollback_backup_size_bytes,omitempty"`
	FinalRollbackBackupSHA256          string    `json:"final_rollback_backup_sha256,omitempty"`
	FinalRollbackBackupReceiptSHA256   string    `json:"final_rollback_backup_receipt_sha256,omitempty"`
	FinalRollbackBackupBaselineSHA256  string    `json:"final_rollback_backup_baseline_sha256,omitempty"`
	FinalRollbackOffHostVerifiedAt     *time.Time `json:"final_rollback_offhost_verified_at,omitempty"`
	FinalRollbackOffHostSizeBytes      uint64    `json:"final_rollback_offhost_size_bytes,omitempty"`
	FinalRollbackOffHostSHA256         string    `json:"final_rollback_offhost_sha256,omitempty"`
	FinalRollbackOffHostDestination    string    `json:"final_rollback_offhost_destination,omitempty"`
}

// newExistingDeploymentOperation creates a durable record for a remote deployment operation.
func newExistingDeploymentOperation(review setupOperation, artifact setupReleaseVerificationEvidence, now time.Time) (setupOperation, error) {
	if err := validateSetupOperation(review); err != nil {
		return setupOperation{}, fmt.Errorf("validate source review: %w", err)
	}
	if review.Kind != "existing_review" || review.Status != setupOperationReviewed ||
		review.Readiness != "reviewable_profile" || review.RequiresInspection || review.LastError != "" {
		return setupOperation{}, errors.New("a fresh, unblocked existing-deployment review is required")
	}
	if review.Profile != "single-node-sqlite" || !strings.EqualFold(review.Target.OS, "debian") || review.Target.Version != "13" {
		return setupOperation{}, errors.New("existing-deployment operation is limited to the supported Debian 13 single-node SQLite profile")
	}
	if review.CreatedAt.IsZero() || now.IsZero() || now.Before(review.CreatedAt) ||
		now.Sub(review.CreatedAt) > existingOperationMaxReviewAge {
		return setupOperation{}, errors.New("the existing-deployment review is stale; generate a fresh review")
	}
	if !strings.HasPrefix(review.Target.Fingerprint, "SHA256:") || len(review.Target.Fingerprint) > 128 ||
		!setupPlanDigestPattern.MatchString(review.ManifestSHA256) ||
		!setupPlanDigestPattern.MatchString(review.LiveIdentitySHA256) || len(review.Impact) == 0 {
		return setupOperation{}, errors.New("the review is missing a verified host, manifest, live-state or impact binding")
	}
	if !setupPlanIDPattern.MatchString(review.ID) || !setupPlanDigestPattern.MatchString(review.PlanDigest) {
		return setupOperation{}, errors.New("the source review identity is invalid")
	}
	if review.BackupName == "" || !existingBackupNamePattern.MatchString(review.BackupName) ||
		!setupPlanDigestPattern.MatchString(review.BackupSHA256) || review.BackupSizeBytes == 0 ||
		review.OffHostVerifiedAt == nil || review.OffHostVerifiedAt.IsZero() ||
		review.OffHostVerifiedAt.After(now) || review.OffHostVerifiedAt.Before(review.CreatedAt) ||
		review.OffHostSHA256 != review.BackupSHA256 ||
		review.OffHostSizeBytes != review.BackupSizeBytes ||
		!validOffHostDestinationLabel(review.OffHostDestination) {
		return setupOperation{}, errors.New("a fingerprint-matched off-host recovery-copy confirmation is required")
	}
	if !successfulExistingOperationStep(review, "recovery_backup") ||
		!successfulExistingOperationStep(review, "offhost_copy_verification") {
		return setupOperation{}, errors.New("the same-host backup and off-host file-verification steps must both be successful")
	}
	if strings.TrimSpace(review.Target.Username) == "" || len(review.Target.Username) > 128 {
		return setupOperation{}, errors.New("the SSH initiating principal is missing or invalid")
	}
	if err := validateSetupReleaseVerificationEvidence(artifact, review.Target.Architecture); err != nil {
		return setupOperation{}, err
	}
	if artifact.VerifiedAt.After(now) || now.Sub(artifact.VerifiedAt) > existingOperationMaxReviewAge {
		return setupOperation{}, errors.New("release provenance evidence is stale; verify the selected release again")
	}

	now = now.UTC()
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return setupOperation{}, fmt.Errorf("generate existing-deployment operation identity: %w", err)
	}
	id := hex.EncodeToString(idBytes)
	expiresAt := now.Add(existingOperationApprovalTTL)
	record := &setupExistingOperationRecord{
		ReviewID: review.ID,
		ReviewDigest: review.PlanDigest,
		InitiatingPrincipal: review.Target.Username,
		ExpiresAt: expiresAt,
		Artifact: artifact,
	}
	operation := setupOperation{
		ID: id,
		Kind: "existing_operation",
		Status: setupOperationApprovalPending,
		CreatedAt: now,
		UpdatedAt: now,
		Target: review.Target,
		Profile: review.Profile,
		PlanDigest: review.PlanDigest,
		ManifestSHA256: review.ManifestSHA256,
		LiveIdentitySHA256: review.LiveIdentitySHA256,
		BackupName: review.BackupName,
		BackupSHA256: review.BackupSHA256,
		BackupSizeBytes: review.BackupSizeBytes,
		OffHostVerifiedAt: review.OffHostVerifiedAt,
		OffHostSHA256: review.OffHostSHA256,
		OffHostSizeBytes: review.OffHostSizeBytes,
		OffHostDestination: review.OffHostDestination,
		Readiness: review.Readiness,
		Impact: append([]string(nil), review.Impact...),
		ExistingOperation: record,
		Actions: []string{
			"Bound to read-only review " + review.ID + " and its exact target/live-state fingerprints.",
			"Awaiting explicit operator approval; no remote mutation is enabled.",
		},
		Steps: []setupOperationStep{
			{Name: "review_binding", Status: "succeeded", FinishedAt: &now, Detail: "Bound to review " + review.ID + " with manifest and live-state fingerprints."},
			{Name: "release_attestation", Status: "succeeded", FinishedAt: &now, Detail: "Selected release asset and SHA256SUMS evidence are bound to the expected provenance identity."},
			{Name: "recovery_backup_binding", Status: "succeeded", FinishedAt: &now, Detail: "Bound to the verified same-host SQLite snapshot filename, size and SHA-256."},
			{Name: "offhost_copy_verification", Status: "succeeded", FinishedAt: &now, Detail: "Bound to the selected downloaded file's matching SHA-256 and size; destination label remains operator-attested."},
			{Name: "operator_approval", Status: "pending", Detail: "Requires a fresh explicit typed approval from the SSH initiating principal."},
			{Name: "staged_execution", Status: "blocked", Detail: "Execution is not implemented in this increment; no remote changes can be started from this record."},
		},
		Events: []setupOperationEvent{{
			At: now,
			Message: "Created an approval-pending record bound to a reviewed target, release evidence and recovery-copy fingerprint; no remote mutation was performed.",
		}},
	}
	if err := validateSetupOperation(operation); err != nil {
		return setupOperation{}, fmt.Errorf("validate new existing-deployment operation: %w", err)
	}
	return operation, nil
}

// createExistingDeploymentOperationFromJournal atomically reads the saved
// read-only review, verifies the caller's digest still matches it, creates a
// separate approval-pending record and persists that record. A review cannot
// be silently upgraded in place or used twice for separate approvals.
func (s *setupJournalStore) createExistingDeploymentOperationFromJournal(
	reviewID, reviewDigest string,
	artifact setupReleaseVerificationEvidence,
	now time.Time,
) (setupOperation, error) {
	if s == nil {
		return setupOperation{}, errors.New("Setup journal is unavailable")
	}
	if !setupPlanIDPattern.MatchString(reviewID) || !setupPlanDigestPattern.MatchString(reviewDigest) {
		return setupOperation{}, errors.New("a valid saved review ID and digest are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var review *setupOperation
	for i := range s.operations {
		candidate := &s.operations[i]
		if candidate.ID == reviewID {
			review = candidate
			break
		}
	}
	if review == nil || review.Kind != "existing_review" ||
		review.Status != setupOperationReviewed || review.PlanDigest != reviewDigest {
		return setupOperation{}, errors.New("the exact read-only review is not present in the private journal")
	}
	for _, candidate := range s.operations {
		if candidate.Kind == "existing_operation" && candidate.ExistingOperation != nil &&
			candidate.ExistingOperation.ReviewID == reviewID {
			return setupOperation{}, errors.New("this read-only review already has a bound existing-deployment operation")
		}
	}

	operation, err := newExistingDeploymentOperation(*review, artifact, now)
	if err != nil {
		return setupOperation{}, err
	}
	candidate, err := cloneSetupOperations(s.operations)
	if err != nil {
		return setupOperation{}, fmt.Errorf("copy Setup journal: %w", err)
	}
	for _, existing := range candidate {
		if existing.ID == operation.ID {
			return setupOperation{}, errors.New("generated existing-deployment operation ID already exists")
		}
	}
	candidate = append(candidate, operation)
	for len(candidate) > setupJournalMaxOperations {
		removeAt := -1
		for i := range candidate {
			if candidate[i].ID != reviewID &&
				(candidate[i].Status == setupOperationReviewed || candidate[i].Status == setupOperationCompleted) {
				removeAt = i
				break
			}
		}
		if removeAt < 0 {
			return setupOperation{}, errors.New("Setup journal is full; complete or export an existing operation before creating another")
		}
		candidate = append(candidate[:removeAt], candidate[removeAt+1:]...)
	}
	if err := s.persistLocked(candidate); err != nil {
		return setupOperation{}, fmt.Errorf("persist approval-pending existing-deployment operation: %w", err)
	}
	s.operations = candidate
	return operation, nil
}

// validateSetupReleaseVerificationEvidence validates the release evidence required before deployment.
func validateSetupReleaseVerificationEvidence(evidence setupReleaseVerificationEvidence, targetArchitecture string) error {
	if evidence.Repository != euryphosReleaseRepository ||
		!euryphosRepositoryIDPattern.MatchString(evidence.RepositoryID) ||
		!existingOperationVersionTagPattern.MatchString(evidence.VersionTag) ||
		evidence.SourceRef != "refs/tags/"+evidence.VersionTag ||
		!setupCommitPattern.MatchString(evidence.SourceCommit) {
		return errors.New("release evidence does not identify an exact Euryphos version tag and source commit")
	}
	assetArchitecture, supported := releaseAssetArchitecture(targetArchitecture)
	if !supported {
		return errors.New("the target architecture is not supported for a published Linux release")
	}
	expectedAsset := "euryphos-linux-" + assetArchitecture + ".tar.gz"
	if evidence.Architecture != assetArchitecture || evidence.AssetName != expectedAsset {
		return errors.New("the selected release asset does not match the target architecture")
	}
	if evidence.AssetSizeBytes < 0 || evidence.AssetSizeBytes > setupReleaseMaxArchiveBytes ||
		evidence.ChecksumsName != euryphosReleaseChecksums ||
		!setupPlanDigestPattern.MatchString(evidence.AssetSHA256) ||
		!setupPlanDigestPattern.MatchString(evidence.ChecksumsSHA256) ||
		evidence.ChecksumsDeclaredAssetSHA256 != evidence.AssetSHA256 ||
		!setupPlanDigestPattern.MatchString(evidence.AssetAttestationReportSHA256) ||
		!setupPlanDigestPattern.MatchString(evidence.ChecksumsAttestationReportSHA256) {
		return errors.New("release asset, checksum entry or checksum-attestation fingerprints are incomplete")
	}
	expectedSANFragment := evidence.SignerWorkflow + "@refs/tags/" + evidence.VersionTag
	if evidence.WorkflowPath != euryphosReleaseWorkflowPath ||
		evidence.SignerWorkflow != euryphosReleaseSignerWorkflow ||
		evidence.PredicateType != euryphosReleasePredicate ||
		evidence.OIDCIssuer != euryphosReleaseOIDCIssuer ||
		evidence.RunnerEnvironment != "github-hosted" ||
		!strings.Contains(evidence.CertificateSAN, expectedSANFragment) ||
		evidence.VerifiedAt.IsZero() {
		return errors.New("release provenance does not match the required Euryphos hosted release workflow identity")
	}
	return nil
}

// releaseAssetArchitecture returns the release asset architecture for the target platform.
func releaseAssetArchitecture(targetArchitecture string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(targetArchitecture)) {
	case "amd64", "x86_64":
		return "amd64", true
	case "arm64", "aarch64":
		return "arm64", true
	default:
		return "", false
	}
}

// successfulExistingOperationStep builds a successful deployment operation step record.
func successfulExistingOperationStep(operation setupOperation, name string) bool {
	found := false
	for _, step := range operation.Steps {
		if step.Name != name {
			continue
		}
		if found || step.Status != "succeeded" || step.FinishedAt == nil || step.FinishedAt.IsZero() {
			return false
		}
		found = true
	}
	return found
}

// approveExistingDeploymentOperation records an explicit typed approval. It
// deliberately does not re-verify the remote target or execute anything;
// any future execution path must re-check the target, artifact and backup
// immediately before mutation.
func approveExistingDeploymentOperation(operation *setupOperation, principal, confirmation string, now time.Time) error {
	if operation == nil {
		return errors.New("existing-deployment operation is unavailable")
	}
	if err := validateSetupOperation(*operation); err != nil {
		return fmt.Errorf("validate approval-pending operation: %w", err)
	}
	if operation.Kind != "existing_operation" || operation.Status != setupOperationApprovalPending ||
		operation.ExistingOperation == nil {
		return errors.New("operation is not awaiting existing-deployment approval")
	}
	record := operation.ExistingOperation
	if principal == "" || principal != record.InitiatingPrincipal || principal != operation.Target.Username {
		return errors.New("approval must come from the SSH initiating principal")
	}
	if now.IsZero() || !now.Before(record.ExpiresAt) {
		return errors.New("the approval window has expired; generate a fresh review and operation")
	}
	if record.Artifact.VerifiedAt.After(now) || now.Sub(record.Artifact.VerifiedAt) > existingOperationMaxReviewAge {
		return errors.New("release provenance evidence is stale; verify the selected release again")
	}
	expected := "APPROVE EURYPHOS OPERATION " + operation.ID
	if confirmation != expected {
		return errors.New("the typed operation approval phrase does not match")
	}
	now = now.UTC()
	approvalHash := sha256.Sum256([]byte(expected))
	record.ApprovedBy = principal
	record.ApprovalConfirmationSHA256 = hex.EncodeToString(approvalHash[:])
	operation.ApprovedAt = &now
	operation.Status = setupOperationApproved
	operation.UpdatedAt = now
	for i := range operation.Steps {
		if operation.Steps[i].Name == "operator_approval" {
			operation.Steps[i].Status = "succeeded"
			operation.Steps[i].FinishedAt = &now
			operation.Steps[i].Detail = "The SSH initiating principal explicitly approved this exact operation record."
		}
	}
	operation.Events = appendSetupOperationEvent(operation.Events, now, "The SSH initiating principal explicitly approved the bound operation; no remote mutation was started.")
	if err := validateSetupOperation(*operation); err != nil {
		return fmt.Errorf("validate approved existing-deployment operation: %w", err)
	}
	return nil
}

// successfulOrFailedExistingOperationStep builds a completed deployment step record with its outcome.
func successfulOrFailedExistingOperationStep(operation setupOperation, name, outcome string) bool {
	for _, step := range operation.Steps {
		if step.Name != name {
			continue
		}
		switch outcome {
		case "activated_running", "activated_inactive":
			return step.Status == "succeeded" && step.StartedAt != nil && step.FinishedAt != nil
		case "rolled_back", "not_activated":
			return step.Status == "failed" && step.StartedAt != nil && step.FinishedAt != nil
		case "rollback_failed":
			return step.Status == "unknown" && step.StartedAt != nil && step.FinishedAt != nil
		default:
			return false
		}
	}
	return false
}

// validateExistingOperationRecord validates the stored deployment operation and its state.
func validateExistingOperationRecord(operation setupOperation) error {
	record := operation.ExistingOperation
	if record == nil {
		return errors.New("existing-deployment operation record is missing")
	}
	if operation.Status != setupOperationApprovalPending && operation.Status != setupOperationApproved &&
		operation.Status != setupOperationInterrupted && operation.Status != setupOperationCompleted {
		return errors.New("unsupported existing-deployment operation state")
	}
	if !setupPlanIDPattern.MatchString(record.ReviewID) || record.ReviewID == operation.ID ||
		!setupPlanDigestPattern.MatchString(record.ReviewDigest) ||
		record.ReviewDigest != operation.PlanDigest ||
		!setupPlanDigestPattern.MatchString(operation.ManifestSHA256) ||
		!setupPlanDigestPattern.MatchString(operation.LiveIdentitySHA256) ||
		operation.Profile != "single-node-sqlite" || operation.Readiness != "reviewable_profile" {
		return errors.New("existing-deployment operation is not bound to a valid review and supported profile")
	}
	if !strings.EqualFold(operation.Target.OS, "debian") || operation.Target.Version != "13" ||
		!strings.HasPrefix(operation.Target.Fingerprint, "SHA256:") || len(operation.Target.Fingerprint) > 128 ||
		record.InitiatingPrincipal == "" ||
		record.InitiatingPrincipal != operation.Target.Username {
		return errors.New("existing-deployment operation target or initiating principal is invalid")
	}
	if record.ExpiresAt.IsZero() || !record.ExpiresAt.After(operation.CreatedAt) ||
		record.ExpiresAt.Sub(operation.CreatedAt) != existingOperationApprovalTTL {
		return errors.New("existing-deployment operation approval expiry is invalid")
	}
	if operation.BackupName == "" || !existingBackupNamePattern.MatchString(operation.BackupName) ||
		!setupPlanDigestPattern.MatchString(operation.BackupSHA256) || operation.BackupSizeBytes == 0 ||
		operation.OffHostVerifiedAt == nil || operation.OffHostVerifiedAt.IsZero() ||
		operation.OffHostVerifiedAt.After(operation.CreatedAt) ||
		operation.OffHostSHA256 != operation.BackupSHA256 ||
		operation.OffHostSizeBytes != operation.BackupSizeBytes ||
		!validOffHostDestinationLabel(operation.OffHostDestination) ||
		!successfulExistingOperationStep(operation, "recovery_backup_binding") ||
		!successfulExistingOperationStep(operation, "offhost_copy_verification") {
		return errors.New("existing-deployment operation is not bound to a verified recovery-copy fingerprint")
	}
	if err := validateSetupReleaseVerificationEvidence(record.Artifact, operation.Target.Architecture); err != nil {
		return fmt.Errorf("invalid release evidence: %w", err)
	}
	if len(operation.Impact) == 0 || operation.SourceCommit != "" || operation.InstallerSHA256 != "" ||
		operation.StartedAt != nil || operation.InstalledAt != nil || operation.CompletedAt != nil {
		return errors.New("existing-deployment operation is missing required bindings or contains unsupported execution state")
	}
	if !successfulExistingOperationStep(operation, "review_binding") ||
		!successfulExistingOperationStep(operation, "release_attestation") {
		return errors.New("existing-deployment operation is missing its review or release evidence steps")
	}
	if !blockedExistingOperationExecutionStep(operation) {
		return errors.New("existing-deployment operation must not contain an executable deployment step")
	}
	if operation.RequiresInspection {
		if operation.Status != setupOperationInterrupted || operation.LastError == "" {
			return errors.New("existing-deployment inspection state is inconsistent")
		}
	} else if operation.LastError != "" {
		return errors.New("existing-deployment operation error requires manual inspection")
	}

	if record.PreflightAt == nil {
		if record.PreflightSHA256 != "" {
			return errors.New("existing-deployment preflight fingerprint is incomplete")
		}
	} else if record.PreflightAt.IsZero() || operation.ApprovedAt == nil ||
		!record.PreflightAt.After(*operation.ApprovedAt) ||
		!setupPlanDigestPattern.MatchString(record.PreflightSHA256) {
		return errors.New("existing-deployment execution preflight metadata is invalid")
	}

	if record.StagedAt == nil {
		if record.StagedPath != "" || record.StagedSizeBytes != 0 || record.StagedSHA256 != "" ||
			record.StagedReceiptSHA256 != "" || record.StagedPreflightSHA256 != "" || record.StagedPreflightAt != nil ||
			successfulExistingOperationStep(operation, "artifact_staging") {
			return errors.New("existing-deployment staged-artifact metadata is incomplete")
		}
	} else {
		expectedPath := "/var/lib/euryphos/staging/" + operation.ID + "/" + record.Artifact.AssetName
		if record.StagedPreflightAt == nil || record.StagedPreflightAt.IsZero() ||
			!record.StagedAt.After(*record.StagedPreflightAt) ||
			!record.StagedPreflightAt.After(*operation.ApprovedAt) || record.StagedPath != expectedPath ||
			record.Artifact.AssetSizeBytes <= 0 ||
			record.StagedSizeBytes != uint64(record.Artifact.AssetSizeBytes) ||
			record.StagedSizeBytes > uint64(setupReleaseMaxArchiveBytes) ||
			record.StagedSHA256 != record.Artifact.AssetSHA256 ||
			!setupPlanDigestPattern.MatchString(record.StagedReceiptSHA256) ||
			!setupPlanDigestPattern.MatchString(record.StagedPreflightSHA256) ||
			!successfulExistingOperationStep(operation, "artifact_staging") {
			return errors.New("existing-deployment staged-artifact receipt is invalid")
		}
	}

	if record.PayloadPreparedAt == nil {
		if record.PayloadPath != "" || record.PayloadVersion != "" ||
			record.PayloadManifestSHA256 != "" || record.PayloadReceiptSHA256 != "" ||
			record.PayloadPreflightSHA256 != "" || record.PayloadPreflightAt != nil ||
			successfulExistingOperationStep(operation, "payload_preparation") {
			return errors.New("existing-deployment prepared-payload metadata is incomplete")
		}
	} else {
		expectedPayloadPath := "/var/lib/euryphos/staging/" + operation.ID + "/payload"
		if record.StagedAt == nil || record.PayloadPreflightAt == nil || record.PayloadPreflightAt.IsZero() ||
			!record.PayloadPreflightAt.After(*record.StagedAt) ||
			!record.PayloadPreparedAt.After(*record.PayloadPreflightAt) ||
			record.PayloadPath != expectedPayloadPath ||
			record.PayloadVersion != record.Artifact.VersionTag ||
			!setupPlanDigestPattern.MatchString(record.PayloadManifestSHA256) ||
			!setupPlanDigestPattern.MatchString(record.PayloadReceiptSHA256) ||
			!setupPlanDigestPattern.MatchString(record.PayloadPreflightSHA256) ||
			!successfulExistingOperationStep(operation, "payload_preparation") {
			return errors.New("existing-deployment prepared-payload receipt is invalid")
		}
	}

	if record.ActivationExecutionPreflightAt == nil {
		if record.ActivationExecutionPreflightSHA256 != "" ||
			successfulExistingOperationStep(operation, "activation_execution_preflight") {
			return errors.New("activation execution preflight metadata is incomplete")
		}
	} else {
		if record.ActivationBaseline == nil || record.FinalRollbackOffHostVerifiedAt == nil ||
			!record.ActivationExecutionPreflightAt.After(record.FinalRollbackOffHostVerifiedAt.UTC()) ||
			!setupPlanDigestPattern.MatchString(record.ActivationExecutionPreflightSHA256) ||
			!successfulExistingOperationStep(operation, "activation_execution_preflight") ||
			(record.ActivationTransactionAt != nil && !record.ActivationTransactionAt.After(record.ActivationExecutionPreflightAt.UTC())) {
			return errors.New("activation execution preflight is not bound to the final recovery snapshot or transaction")
		}
	}

	if record.ActivationTransactionAt == nil {
		if record.ActivationTransactionOutcome != "" || record.ActivationTransactionCurrentPath != "" ||
			record.ActivationTransactionReceiptSHA256 != "" ||
			record.ActivationTransactionAPIHealth != "" || record.ActivationTransactionUIHealth != "" ||
			record.ActivationTransactionFailure != "" ||
			successfulExistingOperationStep(operation, "activation_transaction") {
			return errors.New("activation transaction metadata is incomplete")
		}
	} else {
		oldPath := ""
		if record.ActivationBaseline != nil {
			oldPath = record.ActivationBaseline.PreviousReleasePath
		}
		newPath := record.PublishedReleasePath
		allowedOutcome := record.ActivationTransactionOutcome == "activated_running" ||
			record.ActivationTransactionOutcome == "activated_inactive" ||
			record.ActivationTransactionOutcome == "rolled_back" ||
			record.ActivationTransactionOutcome == "not_activated" ||
			record.ActivationTransactionOutcome == "rollback_failed"
		allowedCurrentPath := record.ActivationTransactionCurrentPath == oldPath ||
			record.ActivationTransactionCurrentPath == newPath
		if record.ActivationBaseline == nil || record.RollbackInputsAt == nil ||
			record.FinalRollbackBackupAt == nil || record.FinalRollbackOffHostVerifiedAt == nil ||
			!record.ActivationTransactionAt.After(record.FinalRollbackOffHostVerifiedAt.UTC()) ||
			!allowedOutcome || !allowedCurrentPath ||
			!setupPlanDigestPattern.MatchString(record.ActivationTransactionReceiptSHA256) ||
			!successfulOrFailedExistingOperationStep(operation, "activation_transaction", record.ActivationTransactionOutcome) {
			return errors.New("activation transaction receipt is invalid or missing its recovery prerequisites")
		}
		switch record.ActivationTransactionOutcome {
		case "activated_running":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionCurrentPath != newPath ||
				record.ActivationTransactionAPIHealth != "passed" ||
				record.ActivationTransactionUIHealth != "passed" {
				return errors.New("successful activation transaction state is inconsistent")
			}
		case "activated_inactive":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionCurrentPath != newPath ||
				record.ActivationTransactionAPIHealth != "not_run_service_was_inactive" ||
				record.ActivationTransactionUIHealth != "not_run_service_was_inactive" {
				return errors.New("inactive-preserving activation transaction state is inconsistent")
			}
		case "rolled_back", "not_activated":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionFailure == "" {
				return errors.New("completed non-activation result is missing its failure classification")
			}
		case "rollback_failed":
			if operation.Status != setupOperationInterrupted || !operation.RequiresInspection ||
				operation.LastError == "" {
				return errors.New("failed rollback must require manual inspection")
			}
		}
	}

	if record.ActivationTransactionAt == nil {
		if record.ActivationTransactionOutcome != "" || record.ActivationTransactionCurrentPath != "" ||
			record.ActivationTransactionReceiptSHA256 != "" || record.ActivationTransactionAPIHealth != "" ||
			record.ActivationTransactionUIHealth != "" || record.ActivationTransactionFailure != "" ||
			successfulExistingOperationStep(operation, "activation_transaction") {
			return errors.New("activation transaction metadata is incomplete")
		}
	} else {
		oldPath := ""
		if record.ActivationBaseline != nil {
			oldPath = record.ActivationBaseline.PreviousReleasePath
		}
		newPath := record.PublishedReleasePath
		validOutcome := record.ActivationTransactionOutcome == "activated_running" ||
			record.ActivationTransactionOutcome == "activated_inactive" ||
			record.ActivationTransactionOutcome == "rolled_back" ||
			record.ActivationTransactionOutcome == "not_activated" ||
			record.ActivationTransactionOutcome == "rollback_failed"
		validPath := record.ActivationTransactionCurrentPath == oldPath || record.ActivationTransactionCurrentPath == newPath
		if record.ActivationBaseline == nil || record.RollbackInputsAt == nil ||
			record.FinalRollbackBackupAt == nil || record.FinalRollbackOffHostVerifiedAt == nil ||
			!record.ActivationTransactionAt.After(record.FinalRollbackOffHostVerifiedAt.UTC()) ||
			!validOutcome || !validPath ||
			!setupPlanDigestPattern.MatchString(record.ActivationTransactionReceiptSHA256) ||
			!successfulOrFailedExistingOperationStep(operation, "activation_transaction", record.ActivationTransactionOutcome) {
			return errors.New("activation transaction receipt is invalid or missing its recovery prerequisites")
		}
		switch record.ActivationTransactionOutcome {
		case "activated_running":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionCurrentPath != newPath ||
				record.ActivationTransactionAPIHealth != "passed" ||
				record.ActivationTransactionUIHealth != "passed" {
				return errors.New("successful running activation state is inconsistent")
			}
		case "activated_inactive":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionCurrentPath != newPath ||
				record.ActivationTransactionAPIHealth != "not_run_service_was_inactive" ||
				record.ActivationTransactionUIHealth != "not_run_service_was_inactive" {
				return errors.New("inactive-preserving activation state is inconsistent")
			}
		case "rolled_back", "not_activated":
			if operation.Status != setupOperationCompleted || operation.RequiresInspection ||
				record.ActivationTransactionFailure == "" {
				return errors.New("completed non-activation outcome is missing its failure classification")
			}
		case "rollback_failed":
			if operation.Status != setupOperationInterrupted || !operation.RequiresInspection ||
				operation.LastError == "" {
				return errors.New("failed rollback must require manual inspection")
			}
		}
	}

	if record.PublishedAt == nil {
		if record.PublishedReleasePath != "" || record.PublishedVersionDirName != "" ||
			record.PublishedVersion != "" || record.PublishedManifestSHA256 != "" ||
			record.PublishedReceiptSHA256 != "" || record.PublishedPreflightSHA256 != "" ||
			record.PublishedPreflightAt != nil ||
			successfulExistingOperationStep(operation, "release_publication") {
			return errors.New("existing-deployment published-release metadata is incomplete")
		}
	} else {
		expectedDirName := existingOperationVersionDirectoryName(record.Artifact.VersionTag, record.Artifact.AssetSHA256)
		expectedPath := "/opt/euryphos/releases/" + expectedDirName
		if record.PayloadPreparedAt == nil || record.PublishedPreflightAt == nil ||
			record.PublishedPreflightAt.IsZero() || !record.PublishedPreflightAt.After(*record.PayloadPreparedAt) ||
			!record.PublishedAt.After(*record.PublishedPreflightAt) ||
			record.PublishedReleasePath != expectedPath || record.PublishedVersionDirName != expectedDirName ||
			record.PublishedVersion != record.Artifact.VersionTag ||
			record.PublishedManifestSHA256 != record.PayloadManifestSHA256 ||
			!setupPlanDigestPattern.MatchString(record.PublishedReceiptSHA256) ||
			!setupPlanDigestPattern.MatchString(record.PublishedPreflightSHA256) ||
			!successfulExistingOperationStep(operation, "release_publication") {
			return errors.New("existing-deployment published-release receipt is invalid")
		}
	}

	if record.ActivationBaseline == nil {
		if successfulExistingOperationStep(operation, "activation_preflight") {
			return errors.New("activation preflight step cannot succeed without its saved baseline")
		}
	} else {
		if err := validateExistingOperationActivationBaseline(operation, *record.ActivationBaseline); err != nil {
			return err
		}
	}

	if record.ServiceQuiescedAt == nil {
		if record.ServiceQuiescenceMode != "" || record.ServiceQuiescenceReceiptSHA256 != "" ||
			successfulExistingOperationStep(operation, "service_quiescence") {
			return errors.New("service-quiescence metadata is incomplete")
		}
	} else {
		if record.ActivationBaseline == nil ||
			!record.ServiceQuiescedAt.After(record.ActivationBaseline.CapturedAt) ||
			(record.ServiceQuiescenceMode != "stopped_active" && record.ServiceQuiescenceMode != "preserved_inactive") ||
			(record.ActivationBaseline.ServiceActiveState == "active" && record.ServiceQuiescenceMode != "stopped_active") ||
			(record.ActivationBaseline.ServiceActiveState == "inactive" && record.ServiceQuiescenceMode != "preserved_inactive") ||
			!setupPlanDigestPattern.MatchString(record.ServiceQuiescenceReceiptSHA256) ||
			!successfulExistingOperationStep(operation, "service_quiescence") {
			return errors.New("service-quiescence receipt is invalid or does not match the activation baseline")
		}
	}
	if record.RollbackInputsAt == nil {
		if record.RollbackInputsPath != "" || record.RollbackInputsUnitSizeBytes != 0 ||
			record.RollbackInputsUnitSHA256 != "" || record.RollbackInputsConfigSizeBytes != 0 ||
			record.RollbackInputsConfigSHA256 != "" || record.RollbackInputsReceiptSHA256 != "" ||
			successfulExistingOperationStep(operation, "rollback_inputs_capture") {
			return errors.New("rollback-input capture metadata is incomplete")
		}
	} else {
		expectedPath := "/var/lib/euryphos/staging/" + operation.ID + "/rollback-inputs"
		if record.ServiceQuiescedAt == nil || !record.RollbackInputsAt.After(*record.ServiceQuiescedAt) ||
			record.RollbackInputsPath != expectedPath ||
			record.RollbackInputsUnitSizeBytes == 0 || record.RollbackInputsUnitSizeBytes > 65536 ||
			record.RollbackInputsConfigSizeBytes == 0 || record.RollbackInputsConfigSizeBytes > 1048576 ||
			record.ActivationBaseline == nil ||
			record.RollbackInputsUnitSHA256 != record.ActivationBaseline.ServiceUnitSHA256 ||
			record.RollbackInputsConfigSHA256 != record.ActivationBaseline.ConfigSHA256 ||
			!setupPlanDigestPattern.MatchString(record.RollbackInputsReceiptSHA256) ||
			!successfulExistingOperationStep(operation, "rollback_inputs_capture") {
			return errors.New("rollback-input capture receipt is invalid or differs from the activation baseline")
		}
	}
	if record.FinalRollbackBackupAt == nil {
		attemptNamePresent := record.FinalRollbackBackupName != ""
		if record.FinalRollbackBackupSizeBytes != 0 || record.FinalRollbackBackupSHA256 != "" ||
			record.FinalRollbackBackupReceiptSHA256 != "" || record.FinalRollbackBackupBaselineSHA256 != "" {
			return errors.New("final rollback snapshot metadata is incomplete")
		}
		if attemptNamePresent {
			stepStatus := ""
			for _, step := range operation.Steps {
				if step.Name == "final_recovery_snapshot" {
					stepStatus = step.Status
					break
				}
			}
			if !existingBackupNamePattern.MatchString(record.FinalRollbackBackupName) ||
				(stepStatus != "running" && stepStatus != "unknown" && stepStatus != "failed") {
				return errors.New("final rollback snapshot attempt filename is not bound to an active or inspection-required step")
			}
		} else if successfulExistingOperationStep(operation, "final_recovery_snapshot") {
			return errors.New("final rollback snapshot step cannot succeed without a saved receipt")
		}
	} else {
		if record.ActivationBaseline == nil || record.ServiceQuiescedAt == nil ||
			record.RollbackInputsAt == nil || !successfulExistingOperationStep(operation, "rollback_inputs_capture") ||
			!setupPlanDigestPattern.MatchString(record.RollbackInputsReceiptSHA256) ||
			!successfulExistingOperationStep(operation, "service_quiescence") ||
			!record.FinalRollbackBackupAt.After(record.RollbackInputsAt.UTC()) ||
			!record.FinalRollbackBackupAt.After(record.ServiceQuiescedAt.UTC()) ||
			!record.FinalRollbackBackupAt.After(record.ActivationBaseline.CapturedAt) ||
			!existingBackupNamePattern.MatchString(record.FinalRollbackBackupName) ||
			record.FinalRollbackBackupSizeBytes == 0 ||
			record.FinalRollbackBackupSizeBytes > uint64(existingOperationOffHostMaxBytes) ||
			!setupPlanDigestPattern.MatchString(record.FinalRollbackBackupSHA256) ||
			!setupPlanDigestPattern.MatchString(record.FinalRollbackBackupReceiptSHA256) ||
			record.FinalRollbackBackupBaselineSHA256 != record.ActivationBaseline.Digest ||
			!successfulExistingOperationStep(operation, "final_recovery_snapshot") {
			return errors.New("final stopped-service rollback snapshot receipt is invalid")
		}
	}
	if record.FinalRollbackOffHostVerifiedAt == nil {
		if record.FinalRollbackOffHostSizeBytes != 0 || record.FinalRollbackOffHostSHA256 != "" ||
			record.FinalRollbackOffHostDestination != "" ||
			successfulExistingOperationStep(operation, "final_recovery_offhost_verification") {
			return errors.New("final rollback off-host verification metadata is incomplete")
		}
	} else {
		if record.FinalRollbackBackupAt == nil ||
			!record.FinalRollbackOffHostVerifiedAt.After(*record.FinalRollbackBackupAt) ||
			record.FinalRollbackOffHostSizeBytes != record.FinalRollbackBackupSizeBytes ||
			record.FinalRollbackOffHostSHA256 != record.FinalRollbackBackupSHA256 ||
			!validOffHostDestinationLabel(record.FinalRollbackOffHostDestination) ||
			record.FinalRollbackOffHostDestination != operation.OffHostDestination ||
			!successfulExistingOperationStep(operation, "final_recovery_offhost_verification") {
			return errors.New("final rollback off-host recovery receipt is invalid")
		}
	}

	expectedConfirmation := "APPROVE EURYPHOS OPERATION " + operation.ID
	expectedHash := sha256.Sum256([]byte(expectedConfirmation))
	expectedHashText := hex.EncodeToString(expectedHash[:])
	if operation.Status == setupOperationApprovalPending {
		if operation.ApprovedAt != nil || record.ApprovedBy != "" || record.ApprovalConfirmationSHA256 != "" ||
			operation.RequiresInspection || !pendingExistingOperationApprovalStep(operation) {
			return errors.New("approval-pending operation contains approval or execution state")
		}
	} else {
		if operation.ApprovedAt == nil || operation.ApprovedAt.IsZero() ||
			!operation.ApprovedAt.After(operation.CreatedAt) ||
			!operation.ApprovedAt.Before(record.ExpiresAt) ||
			record.ApprovedBy != record.InitiatingPrincipal ||
			record.ApprovalConfirmationSHA256 != expectedHashText ||
			!successfulExistingOperationStep(operation, "operator_approval") {
			return errors.New("approved existing-deployment operation lacks explicit approval metadata")
		}
	}
	return nil
}

// pendingExistingOperationApprovalStep builds the pending approval step for a deployment operation.
func pendingExistingOperationApprovalStep(operation setupOperation) bool {
	found := false
	for _, step := range operation.Steps {
		if step.Name != "operator_approval" {
			continue
		}
		if found || step.Status != "pending" || step.FinishedAt != nil {
			return false
		}
		found = true
	}
	return found
}

// blockedExistingOperationExecutionStep builds the blocked step when deployment execution cannot proceed.
func blockedExistingOperationExecutionStep(operation setupOperation) bool {
	found := false
	for _, step := range operation.Steps {
		if step.Name != "staged_execution" {
			continue
		}
		if found || step.Status != "blocked" || step.StartedAt != nil || step.FinishedAt != nil {
			return false
		}
		found = true
	}
	return found
}
