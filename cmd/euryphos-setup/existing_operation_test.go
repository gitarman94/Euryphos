package main

import (
	"strings"
	"testing"
	"time"
)

func existingOperationTestInputs(t *testing.T) (setupOperation, setupReleaseVerificationEvidence, time.Time) {
	t.Helper()
	now := testTime().Add(2 * time.Minute)
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		Operation: existingPlanUpgrade,
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{
			Host: "debian01.example.test",
			Port: 22,
			Username: "root",
			OS: "Debian",
			Version: "13",
			Architecture: "x86_64",
			Fingerprint: "SHA256:verified-host-key",
		},
		Impact: []string{
			"The Master service may be unavailable during the approved maintenance window.",
			"The existing SQLite database and manifest must be preserved.",
		},
	}
	review := newExistingReviewOperation(plan)
	backupName, err := existingDatabaseBackupName(review)
	if err != nil {
		t.Fatalf("derive backup name: %v", err)
	}
	finishedAt := testTime().Add(time.Minute)
	verifiedAt := testTime().Add(90 * time.Second)
	review.BackupName = backupName
	review.BackupSHA256 = strings.Repeat("c", 64)
	review.BackupSizeBytes = 4096
	review.OffHostVerifiedAt = &verifiedAt
	review.OffHostSHA256 = review.BackupSHA256
	review.OffHostSizeBytes = review.BackupSizeBytes
	review.OffHostDestination = "Backup NAS"
	for i := range review.Steps {
		switch review.Steps[i].Name {
		case "recovery_backup", "offhost_copy_verification":
			review.Steps[i].Status = "succeeded"
			review.Steps[i].FinishedAt = &finishedAt
			review.Steps[i].Detail = "Test-only verified recovery evidence."
		}
	}
	if err := validateSetupOperation(review); err != nil {
		t.Fatalf("validate fixture review: %v", err)
	}
	evidence := setupReleaseVerificationEvidence{
		Repository: euryphosReleaseRepository,
		RepositoryID: "123456789",
		VersionTag: "v1.2.3",
		SourceRef: "refs/tags/v1.2.3",
		SourceCommit: strings.Repeat("1", 40),
		Architecture: "amd64",
		AssetName: "euryphos-linux-amd64.tar.gz",
		AssetSizeBytes: 4096,
		AssetSHA256: strings.Repeat("2", 64),
		AssetAttestationReportSHA256: strings.Repeat("3", 64),
		ChecksumsName: euryphosReleaseChecksums,
		ChecksumsSHA256: strings.Repeat("4", 64),
		ChecksumsDeclaredAssetSHA256: strings.Repeat("2", 64),
		ChecksumsAttestationReportSHA256: strings.Repeat("5", 64),
		WorkflowPath: euryphosReleaseWorkflowPath,
		SignerWorkflow: euryphosReleaseSignerWorkflow,
		PredicateType: euryphosReleasePredicate,
		OIDCIssuer: euryphosReleaseOIDCIssuer,
		RunnerEnvironment: "github-hosted",
		CertificateSAN: euryphosReleaseSignerWorkflow + "@refs/tags/v1.2.3",
		VerifiedAt: now.Add(-time.Minute),
	}
	return review, evidence, now
}

func TestExistingDeploymentOperationBindsReviewReleaseAndRecoveryEvidence(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatalf("create approval-pending operation: %v", err)
	}
	if operation.Kind != "existing_operation" || operation.Status != setupOperationApprovalPending {
		t.Fatalf("unexpected operation kind/state: %q/%q", operation.Kind, operation.Status)
	}
	if operation.ExistingOperation == nil ||
		operation.ExistingOperation.ReviewID != review.ID ||
		operation.ExistingOperation.ReviewDigest != review.PlanDigest ||
		operation.ExistingOperation.InitiatingPrincipal != review.Target.Username {
		t.Fatalf("operation is not bound to its source review and principal: %+v", operation.ExistingOperation)
	}
	if operation.ManifestSHA256 != review.ManifestSHA256 ||
		operation.LiveIdentitySHA256 != review.LiveIdentitySHA256 ||
		operation.BackupSHA256 != review.OffHostSHA256 ||
		operation.BackupSizeBytes != review.OffHostSizeBytes {
		t.Fatal("operation does not preserve all manifest/live-state/recovery fingerprints")
	}
	if operation.ApprovedAt != nil || operation.StartedAt != nil ||
		!blockedExistingOperationExecutionStep(operation) {
		t.Fatal("new operation must await approval and remain non-executable")
	}
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("validate operation record: %v", err)
	}
}

func TestExistingOperationCreationIsAtomicAndRequiresSavedReviewDigest(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatal(err)
	}
	review, evidence, now := existingOperationTestInputs(t)
	if err := store.upsert(review); err != nil {
		t.Fatalf("persist source review: %v", err)
	}
	if _, err := store.createExistingDeploymentOperationFromJournal(
		review.ID, strings.Repeat("0", 64), evidence, now,
	); err == nil {
		t.Fatal("operation was created from a mismatched review digest")
	}
	operation, err := store.createExistingDeploymentOperationFromJournal(
		review.ID, review.PlanDigest, evidence, now,
	)
	if err != nil {
		t.Fatalf("create operation from saved review: %v", err)
	}
	if operation.Kind != "existing_operation" || operation.Status != setupOperationApprovalPending {
		t.Fatalf("unexpected operation kind/state: %q/%q", operation.Kind, operation.Status)
	}
	items := store.list()
	if len(items) != 2 {
		t.Fatalf("journal contains %d records, want source review plus new operation", len(items))
	}
	foundReview, foundOperation := false, false
	for _, item := range items {
		switch item.Kind {
		case "existing_review":
			foundReview = item.ID == review.ID && item.Status == setupOperationReviewed
		case "existing_operation":
			foundOperation = item.ID == operation.ID && item.Status == setupOperationApprovalPending
		}
	}
	if !foundReview || !foundOperation {
		t.Fatalf("source review was changed or approval record was not persisted: %+v", items)
	}
	if _, err := store.createExistingDeploymentOperationFromJournal(
		review.ID, review.PlanDigest, evidence, now,
	); err == nil {
		t.Fatal("the same read-only review was used to create a second operation")
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reload journal: %v", err)
	}
	if len(reloaded.list()) != 2 {
		t.Fatalf("journal reload lost operation records: %+v", reloaded.list())
	}
}

func TestExistingDeploymentOperationRequiresFreshReviewAndOffHostMatch(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	stale := review
	stale.CreatedAt = now.Add(-existingOperationMaxReviewAge - time.Second)
	if _, err := newExistingDeploymentOperation(stale, evidence, now); err == nil {
		t.Fatal("stale review was accepted")
	}

	missingCopy := review
	missingCopy.OffHostSHA256 = strings.Repeat("9", 64)
	if _, err := newExistingDeploymentOperation(missingCopy, evidence, now); err == nil {
		t.Fatal("mismatched off-host file fingerprint was accepted")
	}

	withoutBackup := review
	withoutBackup.OffHostVerifiedAt = nil
	withoutBackup.OffHostSHA256 = ""
	withoutBackup.OffHostSizeBytes = 0
	withoutBackup.OffHostDestination = ""
	if _, err := newExistingDeploymentOperation(withoutBackup, evidence, now); err == nil {
		t.Fatal("operation without an off-host copy confirmation was accepted")
	}
}

func TestReleaseAssetArchitectureMapsKernelNamesToPublishedAssets(t *testing.T) {
	cases := []struct {
		input string
		want string
	}{
		{input: "amd64", want: "amd64"},
		{input: "x86_64", want: "amd64"},
		{input: "arm64", want: "arm64"},
		{input: "aarch64", want: "arm64"},
	}
	for _, test := range cases {
		got, ok := releaseAssetArchitecture(test.input)
		if !ok || got != test.want {
			t.Errorf("releaseAssetArchitecture(%q) = %q, %v; want %q, true", test.input, got, ok, test.want)
		}
	}
	if _, ok := releaseAssetArchitecture("i386"); ok {
		t.Fatal("unsupported architecture was accepted")
	}
}

func TestExistingDeploymentOperationRejectsInvalidReleaseProvenanceMetadata(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	cases := []struct {
		name string
		edit func(*setupReleaseVerificationEvidence)
	}{
		{name: "wrong repository", edit: func(e *setupReleaseVerificationEvidence) { e.Repository = "attacker/other" }},
		{name: "non-tag source ref", edit: func(e *setupReleaseVerificationEvidence) { e.SourceRef = "refs/heads/main" }},
		{name: "wrong source commit", edit: func(e *setupReleaseVerificationEvidence) { e.SourceCommit = "not-a-commit" }},
		{name: "wrong workflow path", edit: func(e *setupReleaseVerificationEvidence) { e.WorkflowPath = ".github/workflows/other.yml" }},
		{name: "wrong signer workflow", edit: func(e *setupReleaseVerificationEvidence) { e.SignerWorkflow = "github.com/attacker/other/.github/workflows/release.yml" }},
		{name: "wrong repository ID", edit: func(e *setupReleaseVerificationEvidence) { e.RepositoryID = "not-an-id" }},
		{name: "wrong certificate SAN", edit: func(e *setupReleaseVerificationEvidence) { e.CertificateSAN = "https://attacker.invalid/workflow@refs/tags/v1.2.3" }},
		{name: "checksum does not bind selected archive", edit: func(e *setupReleaseVerificationEvidence) { e.ChecksumsDeclaredAssetSHA256 = strings.Repeat("9", 64) }},
		{name: "wrong predicate", edit: func(e *setupReleaseVerificationEvidence) { e.PredicateType = "https://example.test/predicate" }},
		{name: "wrong issuer", edit: func(e *setupReleaseVerificationEvidence) { e.OIDCIssuer = "https://example.test/issuer" }},
		{name: "untrusted runner", edit: func(e *setupReleaseVerificationEvidence) { e.RunnerEnvironment = "self-hosted" }},
		{name: "wrong asset", edit: func(e *setupReleaseVerificationEvidence) { e.AssetName = "euryphos-linux-arm64.tar.gz" }},
		{name: "missing checksum attestation", edit: func(e *setupReleaseVerificationEvidence) { e.ChecksumsAttestationReportSHA256 = "" }},
		{name: "unsupported version tag", edit: func(e *setupReleaseVerificationEvidence) { e.VersionTag = "latest" }},
		{name: "future verification time", edit: func(e *setupReleaseVerificationEvidence) { e.VerifiedAt = now.Add(time.Second) }},
		{name: "stale verification time", edit: func(e *setupReleaseVerificationEvidence) { e.VerifiedAt = now.Add(-existingOperationMaxReviewAge - time.Second) }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			candidate := evidence
			test.edit(&candidate)
			if _, err := newExistingDeploymentOperation(review, candidate, now); err == nil {
				t.Fatal("invalid release evidence was accepted")
			}
		})
	}
}

func TestExistingDeploymentOperationRequiresInitiatorAndTypedApproval(t *testing.T) {
	_, evidence, now := existingOperationTestInputs(t)
	review, _, _ := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	phrase := "APPROVE EURYPHOS OPERATION " + operation.ID

	if err := approveExistingDeploymentOperation(&operation, "different-user", phrase, now.Add(time.Minute)); err == nil {
		t.Fatal("approval by a different principal was accepted")
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "approve", now.Add(time.Minute)); err == nil {
		t.Fatal("incorrect typed confirmation was accepted")
	}
	if operation.Status != setupOperationApprovalPending || operation.ApprovedAt != nil {
		t.Fatal("rejected approval attempts changed the pending operation")
	}
	if err := approveExistingDeploymentOperation(&operation, "root", phrase, now.Add(time.Minute)); err != nil {
		t.Fatalf("explicit typed approval failed: %v", err)
	}
	if operation.Status != setupOperationApproved || operation.ApprovedAt == nil ||
		operation.ExistingOperation.ApprovedBy != "root" ||
		!successfulExistingOperationStep(operation, "operator_approval") {
		t.Fatalf("approval was not durably represented: %+v", operation)
	}
	if !blockedExistingOperationExecutionStep(operation) || operation.StartedAt != nil {
		t.Fatal("approval must not start remote execution")
	}
}

func TestExistingDeploymentOperationApprovalExpires(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	phrase := "APPROVE EURYPHOS OPERATION " + operation.ID
	expiredAt := operation.ExistingOperation.ExpiresAt.Add(time.Second)
	if err := approveExistingDeploymentOperation(&operation, "root", phrase, expiredAt); err == nil {
		t.Fatal("expired operation approval was accepted")
	}
	if operation.Status != setupOperationApprovalPending || operation.ApprovedAt != nil {
		t.Fatal("expired approval attempt changed the operation")
	}
}

func TestApprovedExistingDeploymentOperationRequiresInspectionAfterRestart(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatal(err)
	}
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	phrase := "APPROVE EURYPHOS OPERATION " + operation.ID
	if err := approveExistingDeploymentOperation(&operation, "root", phrase, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.upsert(operation); err != nil {
		t.Fatalf("persist approved operation: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reopen journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || items[0].Kind != "existing_operation" ||
		items[0].Status != setupOperationInterrupted || !items[0].RequiresInspection ||
		items[0].LastError == "" {
		t.Fatalf("approved operation was not made inspection-required on restart: %+v", items)
	}
	if !blockedExistingOperationExecutionStep(items[0]) || items[0].StartedAt != nil {
		t.Fatal("interrupted operation must not become executable after restart")
	}
}
