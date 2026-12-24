package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func journalTestPlan() *setupPlan {
	return &setupPlan{
		ID: strings.Repeat("a", 32),
		Digest: strings.Repeat("b", 64),
		CreatedAt: testTime(),
		ExpiresAt: testTime().Add(15 * 60 * 1e9),
		Profile: "basic",
		SourceCommit: strings.Repeat("c", 40),
		InstallerSHA256: strings.Repeat("d", 64),
		ManagementHTTPSListen: "192.0.2.10:443",
		Target: targetState{
			Host: "debian01.example.test",
			Port: 22,
			Username: "root",
			OS: "debian",
			Version: "13",
			Architecture: "amd64",
			Fingerprint: "SHA256:trusted-host-fingerprint",
		},
		Actions: []string{"install Master and embedded SQLite"},
	}
}

func testTime() time.Time { return time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC) }

func TestSetupJournalPersistsInspectionOnlyFirstInstallRecovery(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	target := journalTestPlan().Target
	operation, err := newInitialInstallInspectionOperation(target, []string{"nats_data"})
	if err != nil {
		t.Fatalf("create inspection-only operation: %v", err)
	}
	if err := store.upsert(operation); err != nil {
		t.Fatalf("persist inspection-only operation: %v", err)
	}
	if !hasUnresolvedInitialInstallInspection(store.list(), target) {
		t.Fatal("inspection-only operation must block another clean-install plan")
	}

	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reload inspection-only journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || items[0].ID != operation.ID ||
		items[0].Kind != "initial_install_inspection" ||
		items[0].Status != setupOperationNeedsInspection ||
		!items[0].RequiresInspection || items[0].PlanDigest != "" ||
		items[0].SourceCommit != "" || items[0].InstallerSHA256 != "" {
		t.Fatalf("reloaded inspection-only record is invalid: %+v", items)
	}
	if err := reloaded.update(operation.ID, func(current *setupOperation) error {
		current.Status = setupOperationInspectedClean
		current.RequiresInspection = false
		current.LastError = ""
		return nil
	}); err != nil {
		t.Fatalf("persist clean inspection disposition: %v", err)
	}
	reloadedAgain, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reload clean inspection disposition: %v", err)
	}
	items = reloadedAgain.list()
	if len(items) != 1 || items[0].Status != setupOperationInspectedClean ||
		items[0].RequiresInspection || hasUnresolvedInitialInstallInspection(items, target) {
		t.Fatalf("clean inspection disposition did not survive restart: %+v", items)
	}
}

func TestSetupJournalAllowsCleanInspectionAfterInstalledOperationRestart(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := newInitialInstallInspectionOperation(journalTestPlan().Target, []string{"install_root"})
	if err != nil {
		t.Fatal(err)
	}
	installedAt := testTime()
	operation.Status = setupOperationInstalled
	operation.RequiresInspection = false
	operation.LastError = ""
	operation.InstalledAt = &installedAt
	if err := store.upsert(operation); err != nil {
		t.Fatalf("persist previously verified installation: %v", err)
	}

	restarted, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("restart Setup journal: %v", err)
	}
	items := restarted.list()
	if len(items) != 1 || items[0].Status != setupOperationInterrupted ||
		!items[0].RequiresInspection || items[0].InstalledAt == nil {
		t.Fatalf("restart did not preserve historical installed state while requiring inspection: %+v", items)
	}
	if err := restarted.update(operation.ID, func(current *setupOperation) error {
		current.Status = setupOperationInspectedClean
		current.RequiresInspection = false
		current.LastError = ""
		return nil
	}); err != nil {
		t.Fatalf("persist clean inspection after installation removal: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reload clean inspection journal: %v", err)
	}
	items = reloaded.list()
	if len(items) != 1 || items[0].Status != setupOperationInspectedClean ||
		items[0].RequiresInspection || items[0].InstalledAt == nil {
		t.Fatalf("clean inspection should preserve historical InstalledAt without retaining an inspection block: %+v", items)
	}
}

func TestSetupJournalPersistsOperationAndRestrictsPermissions(t *testing.T) {
	store, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	op := newSetupOperationFromPlan(journalTestPlan())
	if err := store.upsert(op); err != nil {
		t.Fatalf("persist operation: %v", err)
	}
	if err := store.update(op.ID, func(current *setupOperation) error {
		current.Status = setupOperationCompleted
		now := testTime()
		current.CompletedAt = &now
		return nil
	}); err != nil {
		t.Fatalf("update operation: %v", err)
	}

	info, err := os.Stat(store.path)
	if err != nil {
		t.Fatalf("stat journal: %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("journal mode = %04o, want 0600", got)
	}
	dirInfo, err := os.Stat(store.dir)
	if err != nil {
		t.Fatalf("stat journal directory: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0700 {
		t.Fatalf("journal directory mode = %04o, want 0700", got)
	}

	reloaded, err := openSetupJournalStoreAt(filepath.Dir(filepath.Dir(store.dir)))
	if err != nil {
		t.Fatalf("reload journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 {
		t.Fatalf("journal operation count = %d, want 1", len(items))
	}
	if items[0].ID != op.ID || items[0].Status != setupOperationCompleted || items[0].ManagementHTTPSListen != "192.0.2.10:443" {
		t.Fatalf("reloaded operation = %+v", items[0])
	}
	encoded, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"password", "installer_bytes", "private_key", "auth_method"} {
		if strings.Contains(strings.ToLower(string(encoded)), forbidden) {
			t.Fatalf("journal record unexpectedly contains %q", forbidden)
		}
	}
}

func TestSetupJournalMarksUnfinishedOperationForInspection(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	op := newSetupOperationFromPlan(journalTestPlan())
	op.Status = setupOperationRunning
	op.Steps[2].Status = "running"
	if err := store.upsert(op); err != nil {
		t.Fatalf("persist running operation: %v", err)
	}

	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reopen journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 {
		t.Fatalf("journal operation count = %d, want 1", len(items))
	}
	got := items[0]
	if got.Status != setupOperationInterrupted || !got.RequiresInspection {
		t.Fatalf("operation status = %q, inspection required = %v", got.Status, got.RequiresInspection)
	}
	if got.Steps[2].Status != "unknown" {
		t.Fatalf("interrupted step status = %q, want unknown", got.Steps[2].Status)
	}
	if !strings.Contains(got.LastError, "cannot be replayed automatically") {
		t.Fatalf("unexpected interruption guidance: %q", got.LastError)
	}
}

func TestExistingDeploymentReviewIsPersistedWithoutApprovalMetadata(t *testing.T) {
	store, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{
			Host: "debian01.example.test", Port: 22, Username: "root",
			OS: "debian", Version: "13", Architecture: "amd64",
			Fingerprint: "SHA256:verified-host-key",
		},
	}
	op := newExistingReviewOperation(plan)
	if op.Status != setupOperationReviewed || op.Kind != "existing_review" {
		t.Fatalf("review operation state = %q/%q", op.Kind, op.Status)
	}
	if op.SourceCommit != "" || op.InstallerSHA256 != "" || op.ApprovedAt != nil {
		t.Fatal("a read-only review must not imply a selected artifact or approval")
	}
	if err := store.upsert(op); err != nil {
		t.Fatalf("persist existing review: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(filepath.Dir(filepath.Dir(store.dir)))
	if err != nil {
		t.Fatalf("reload review journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || items[0].Kind != "existing_review" ||
		items[0].Status != setupOperationReviewed ||
		items[0].ManifestSHA256 != plan.ManifestSHA256 ||
		items[0].PlanDigest != plan.Digest {
		t.Fatalf("persisted review record does not match the plan: %+v", items)
	}
	if items[0].RequiresInspection {
		t.Fatal("a completed read-only review must not be flagged as an interrupted mutation")
	}
}

func TestExistingReviewBackupStepRequiresInspectionAfterRestart(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatal(err)
	}
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{Host: "debian01.example.test", Port: 22, Username: "root", Fingerprint: "SHA256:verified-host-key"},
	}
	op := newExistingReviewOperation(plan)
	if err := store.upsert(op); err != nil {
		t.Fatalf("persist review: %v", err)
	}
	now := testTime()
	if err := store.update(op.ID, func(current *setupOperation) error {
		current.RequiresInspection = true
		for i := range current.Steps {
			if current.Steps[i].Name == "recovery_backup" {
				current.Steps[i].Status = "running"
				current.Steps[i].StartedAt = &now
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("persist running backup state: %v", err)
	}

	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reopen journal after interrupted backup: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || !items[0].RequiresInspection ||
		items[0].Status != setupOperationReviewed ||
		items[0].LastError == "" {
		t.Fatalf("interrupted backup did not require inspection: %+v", items)
	}
	foundUnknown := false
	for _, step := range items[0].Steps {
		if step.Name == "recovery_backup" && step.Status == "unknown" {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Fatalf("interrupted backup step was not changed to unknown: %+v", items[0].Steps)
	}

	name, err := existingDatabaseBackupName(items[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := reloaded.update(op.ID, func(current *setupOperation) error {
		current.BackupName = name
		current.BackupSHA256 = strings.Repeat("c", 64)
		current.BackupSizeBytes = 4096
		current.RequiresInspection = false
		current.LastError = ""
		for i := range current.Steps {
			if current.Steps[i].Name == "recovery_backup" {
				current.Steps[i].Status = "succeeded"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = "Verified test recovery snapshot."
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("record verified backup after reinspection: %v", err)
	}
	if got := reloaded.list()[0]; got.RequiresInspection || got.BackupName != name || got.BackupSHA256 != strings.Repeat("c", 64) {
		t.Fatalf("verified backup metadata was not durably recorded: %+v", got)
	}
	// Re-verification preserves the last-known checksum while the current attempt is in flight.
	if err := reloaded.update(op.ID, func(current *setupOperation) error {
		current.RequiresInspection = true
		for i := range current.Steps {
			if current.Steps[i].Name == "recovery_backup" {
				current.Steps[i].Status = "running"
				current.Steps[i].FinishedAt = nil
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("begin a safe backup re-verification: %v", err)
	}
	again, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reopen journal after interrupted re-verification: %v", err)
	}
	latest := again.list()[0]
	if !latest.RequiresInspection || latest.BackupName != name ||
		latest.BackupSHA256 != strings.Repeat("c", 64) {
		t.Fatalf("interrupted re-verification lost its previous evidence or inspection flag: %+v", latest)
	}
	for _, step := range latest.Steps {
		if step.Name == "recovery_backup" && step.Status != "unknown" {
			t.Fatalf("interrupted re-verification state = %q, want unknown", step.Status)
		}
	}
}

func TestSetupJournalMigratesVersionOneRecords(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("initialize journal path: %v", err)
	}
	legacy := newSetupOperationFromPlan(journalTestPlan())
	legacy.Kind = ""
	document := setupJournalDocument{Version: setupJournalLegacyVersion, Operations: []setupOperation{legacy}}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encode version-one journal: %v", err)
	}
	if err := os.WriteFile(store.path, encoded, 0600); err != nil {
		t.Fatalf("write version-one journal: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("migrate version-one journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || items[0].Kind != "initial_install" {
		t.Fatalf("legacy operation was not migrated: %+v", items)
	}
	data, err := os.ReadFile(reloaded.path)
	if err != nil {
		t.Fatalf("read migrated journal: %v", err)
	}
	var upgraded setupJournalDocument
	if err := json.Unmarshal(data, &upgraded); err != nil {
		t.Fatalf("decode upgraded journal: %v", err)
	}
	if upgraded.Version != setupJournalVersion {
		t.Fatalf("journal version = %d, want %d", upgraded.Version, setupJournalVersion)
	}
}


func TestSetupJournalMigratesVersionThreeRecords(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("initialize journal path: %v", err)
	}
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{
			Host: "debian01.example.test", Port: 22, Username: "root",
			OS: "debian", Version: "13", Architecture: "amd64",
			Fingerprint: "SHA256:verified-host-key",
		},
		Impact: []string{"The Master service may be unavailable during the approved maintenance window."},
	}
	review := newExistingReviewOperation(plan)
	document := setupJournalDocument{Version: setupJournalPreviousVersion, Operations: []setupOperation{review}}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encode version-three journal: %v", err)
	}
	if err := os.WriteFile(store.path, encoded, 0600); err != nil {
		t.Fatalf("write version-three journal: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("migrate version-three journal: %v", err)
	}
	if items := reloaded.list(); len(items) != 1 || items[0].Kind != "existing_review" {
		t.Fatalf("version-three review was not preserved: %+v", items)
	}
	data, err := os.ReadFile(reloaded.path)
	if err != nil {
		t.Fatal(err)
	}
	var migrated setupJournalDocument
	if err := json.Unmarshal(data, &migrated); err != nil {
		t.Fatal(err)
	}
	if migrated.Version != setupJournalVersion {
		t.Fatalf("migrated journal version=%d want=%d", migrated.Version, setupJournalVersion)
	}
}

func TestSetupJournalMigratesVersionTwoReviewWithoutOffHostStep(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("initialize journal path: %v", err)
	}
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{Host:"debian01.example.test",Port:22,Username:"root",Fingerprint:"SHA256:verified-host-key"},
	}
	legacyReview := newExistingReviewOperation(plan)
	legacyReview.Steps = legacyReview.Steps[:len(legacyReview.Steps)-1]
	document := setupJournalDocument{Version: setupJournalVersionTwo, Operations: []setupOperation{legacyReview}}
	encoded, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("encode version-two journal: %v", err)
	}
	if err := os.WriteFile(store.path, encoded, 0600); err != nil {
		t.Fatalf("write version-two journal: %v", err)
	}
	reloaded, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("migrate version-two journal: %v", err)
	}
	items := reloaded.list()
	if len(items) != 1 || items[0].Kind != "existing_review" || items[0].PlanDigest != plan.Digest {
		t.Fatalf("version-two existing review was not preserved: %+v", items)
	}
	data, err := os.ReadFile(reloaded.path)
	if err != nil {
		t.Fatal(err)
	}
	var migrated setupJournalDocument
	if err := json.Unmarshal(data, &migrated); err != nil {
		t.Fatal(err)
	}
	if migrated.Version != setupJournalVersion {
		t.Fatalf("migrated journal version=%d want=%d", migrated.Version, setupJournalVersion)
	}
	if err := reloaded.update(legacyReview.ID, func(op *setupOperation) error {
		clearExistingReviewOffHostVerification(op)
		return nil
	}); err != nil {
		t.Fatalf("add off-host verification step to migrated review: %v", err)
	}
	found := false
	for _, step := range reloaded.list()[0].Steps {
		if step.Name == "offhost_copy_verification" && step.Status == "pending" {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy review did not receive a pending off-host copy verification step")
	}
}

func TestSetupJournalEvictsOldestReadOnlyReviewWhenBoundIsReached(t *testing.T) {
	store, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	for i := 0; i < setupJournalMaxOperations+1; i++ {
		plan := existingDeploymentPlan{
			ID: fmt.Sprintf("%032x", i+1),
			Digest: strings.Repeat("f", 64),
			GeneratedAt: testTime().Add(time.Duration(i) * time.Second),
			OperationLabel: "Master repair readiness review",
			DeploymentProfile: "single-node-sqlite",
			ManifestSHA256: strings.Repeat("a", 64),
			Readiness: "reviewable_profile",
			Target: setupOperationTarget{Host: "debian01.example.test", Port: 22, Username: "root"},
		}
		if err := store.upsert(newExistingReviewOperation(plan)); err != nil {
			t.Fatalf("persist review %d: %v", i, err)
		}
	}
	items := store.list()
	if len(items) != setupJournalMaxOperations {
		t.Fatalf("journal contains %d reviews, want bounded %d", len(items), setupJournalMaxOperations)
	}
	for _, item := range items {
		if item.ID == fmt.Sprintf("%032x", 1) {
			t.Fatal("oldest read-only review was not evicted when the journal reached its bound")
		}
	}
}

func TestSetupJournalRejectsSymlink(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	if err := store.upsert(newSetupOperationFromPlan(journalTestPlan())); err != nil {
		t.Fatalf("persist journal before symlink test: %v", err)
	}
	if err := os.Remove(store.path); err != nil {
		t.Fatalf("remove journal: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "external.json")
	if err := os.WriteFile(outside, []byte("{}"), 0600); err != nil {
		t.Fatalf("create external file: %v", err)
	}
	if err := os.Symlink(outside, store.path); err != nil {
		t.Skipf("symlinks are unavailable on this platform: %v", err)
	}
	if _, err := openSetupJournalStoreAt(configDir); err == nil {
		t.Fatal("expected symlinked journal to be rejected")
	}
}
