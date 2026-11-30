package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func newTestOperationJournal(t *testing.T) (*operationJournal, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private", "operations.json")
	journal, err := openOperationJournal(path)
	if err != nil {
		t.Fatalf("open operation journal: %v", err)
	}
	t.Cleanup(func() { _ = journal.close() })
	return journal, path
}

func testJournalPlan(t *testing.T) *setupPlan {
	t.Helper()
	now := time.Now().UTC()
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Minute),
		Profile: "basic",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Target: targetState{
			Host: "debian01.example.test", Port: 22, Username: "root",
			OS: "Debian", Version: "13", Architecture: "amd64",
		},
		Actions: []string{"Install the Master", "Verify local health"},
	}
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatalf("calculate test plan digest: %v", err)
	}
	plan.Digest = digest
	return plan
}

func TestOperationJournalPersistsProgressAndMarksRunningWorkInterrupted(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	if err := journal.createPlan(plan); err != nil {
		t.Fatalf("create plan: %v", err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatalf("approve plan: %v", err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatalf("start operation: %v", err)
	}
	if err := journal.startStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatalf("start transfer step: %v", err)
	}
	if err := journal.completeStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatalf("complete transfer step: %v", err)
	}
	if err := journal.startStep(plan.ID, "run_installer"); err != nil {
		t.Fatalf("start installer step: %v", err)
	}

	if err := journal.close(); err != nil {
		t.Fatalf("close original journal: %v", err)
	}
	reopened, err := openOperationJournal(path)
	if err != nil {
		t.Fatalf("reopen journal: %v", err)
	}
	t.Cleanup(func() { _ = reopened.close() })
	records, err := reopened.list()
	if err != nil {
		t.Fatalf("list recovered journal: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("record count = %d, want 1", len(records))
	}
	record := records[0]
	if record.State != operationInterrupted {
		t.Fatalf("recovered operation state = %q, want %q", record.State, operationInterrupted)
	}
	if record.RecoveryState != operationRecoveryManualReview {
		t.Fatalf("recovery state = %q, want manual review", record.RecoveryState)
	}
	if record.Steps[0].State != operationStepCompleted {
		t.Fatalf("completed transfer step changed to %q", record.Steps[0].State)
	}
	if record.Steps[1].State != operationStepInterrupted {
		t.Fatalf("running installer step recovered as %q, want interrupted", record.Steps[1].State)
	}
	if err := reopened.startStep(plan.ID, "run_installer"); err == nil {
		t.Fatal("interrupted operation step must not be replayed automatically")
	}
	if err := reopened.start(plan.ID); err == nil {
		t.Fatal("interrupted operation must not restart automatically")
	}
}

func TestOperationJournalRequiresExactApprovalAndValidTransitions(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, strings.Repeat("0", 64)); err == nil {
		t.Fatal("approval with a different digest must fail")
	}
	if err := journal.start(plan.ID); err == nil {
		t.Fatal("unapproved plan must not start")
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.complete(plan.ID); err == nil {
		t.Fatal("operation with pending steps must not complete")
	}
	if err := journal.startStep(plan.ID, "unknown"); err == nil {
		t.Fatal("unknown step must be rejected")
	}
	if err := journal.startStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.completeStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.startStep(plan.ID, "transfer_installer"); err == nil {
		t.Fatal("completed step must not be repeated")
	}
}

func TestOperationJournalFailureRequiresManualReview(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.startStep(plan.ID, "run_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.failStep(plan.ID, "run_installer", "remote installer returned a nonzero status"); err != nil {
		t.Fatal(err)
	}
	if err := journal.close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openOperationJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.close() })
	records, err := reopened.list()
	if err != nil {
		t.Fatal(err)
	}
	if records[0].State != operationFailed || records[0].RecoveryState != operationRecoveryManualReview {
		t.Fatalf("failed operation was not preserved for manual review: %+v", records[0])
	}
	if records[0].Steps[1].State != operationStepFailed {
		t.Fatalf("failed step state = %q", records[0].Steps[1].State)
	}
}

func TestBuildRecoveryVerificationCommandIsReadOnlyAndPinned(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	command, err := buildRecoveryVerificationCommand(commit, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"pgrep -f",
		commit[:12],
		"/var/lib/euryphos/deployment/manifest.json",
		"systemctl is-active euryphos.service",
		"/opt/euryphos/current/VERSION",
		"/api/health",
	} {
		if !strings.Contains(command, required) {
			t.Fatalf("recovery verification command is missing %q", required)
		}
	}
	if strings.Contains(command, "EURYPHOS_SOURCE_BUILD") || strings.Contains(command, "bash ") || strings.Contains(command, "chmod ") {
		t.Fatal("recovery verification command must not re-run the installer or change the target")
	}
	sudoCommand, err := buildRecoveryVerificationCommand(commit, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"sudo -n pgrep", "sudo -n test -s /var/lib/euryphos/deployment/manifest.json", "sudo -n jq -e"} {
		if !strings.Contains(sudoCommand, required) {
			t.Fatalf("sudo-capable target must run protected recovery check %q with non-interactive sudo", required)
		}
	}
	if _, err := buildRecoveryVerificationCommand("invalid", false); err == nil {
		t.Fatal("invalid source commit must not be interpolated into an SSH command")
	}
}

func TestValidateRecoveryOutputRequiresExactPinnedVersionAndHealthyMaster(t *testing.T) {
	commit := "0123456789abcdef0123456789abcdef01234567"
	expected := "main-" + commit[:12]
	valid := "__EURYPHOS_VERSION__=" + expected + "\n" +
		`__EURYPHOS_HEALTH__={"status":"ok"}` + "\n"
	got, err := validateRecoveryOutput(valid, commit)
	if err != nil {
		t.Fatalf("valid recovery output rejected: %v", err)
	}
	if got != expected {
		t.Fatalf("expected version = %q, got %q", expected, got)
	}
	tests := []struct {
		name string
		output string
		commit string
	}{
		{name: "wrong version", output: "__EURYPHOS_VERSION__=main-deadbeefdead\n__EURYPHOS_HEALTH__={\"status\":\"ok\"}\n", commit: commit},
		{name: "unhealthy response", output: "__EURYPHOS_VERSION__=" + expected + "\n__EURYPHOS_HEALTH__={\"status\":\"starting\"}\n", commit: commit},
		{name: "malformed response", output: "__EURYPHOS_VERSION__=" + expected + "\n__EURYPHOS_HEALTH__=not-json\n", commit: commit},
		{name: "missing response", output: "__EURYPHOS_VERSION__=" + expected + "\n", commit: commit},
		{name: "installer still running", output: "__EURYPHOS_INSTALLER_RUNNING__=yes\n", commit: commit},
		{name: "invalid commit", output: valid, commit: "not-a-commit"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := validateRecoveryOutput(test.output, test.commit); err == nil {
				t.Fatal("invalid recovery evidence must be rejected")
			}
		})
	}
}

func TestOperationJournalCanRecoverFailedOperationOnlyThroughPostconditions(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.startStep(plan.ID, "run_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.failStep(plan.ID, "run_installer", "SSH session ended while collecting installer result"); err != nil {
		t.Fatal(err)
	}
	if err := journal.recoverByVerifiedPostconditions(plan.ID); err != nil {
		t.Fatalf("failed operation should recover only after the external read-only verifier succeeds: %v", err)
	}
	records, err := journal.list()
	if err != nil {
		t.Fatal(err)
	}
	if records[0].State != operationCompleted || records[0].Failure != "" {
		t.Fatalf("verified failed operation was not closed cleanly: state=%q failure=%q", records[0].State, records[0].Failure)
	}
}

func TestOperationJournalRecoversOnlyAfterVerifiedPostconditions(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.startStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.completeStep(plan.ID, "transfer_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.startStep(plan.ID, "run_installer"); err != nil {
		t.Fatal(err)
	}
	if err := journal.close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := openOperationJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.close() })
	if err := reopened.recoverByVerifiedPostconditions(plan.ID); err != nil {
		t.Fatalf("recover verified operation: %v", err)
	}
	records, err := reopened.list()
	if err != nil {
		t.Fatal(err)
	}
	record := records[0]
	if record.State != operationCompleted || record.RecoveryState != operationRecoveryNotRequired {
		t.Fatalf("operation recovery state = %q / %q", record.State, record.RecoveryState)
	}
	for _, step := range record.Steps {
		if step.State != operationStepCompleted {
			t.Fatalf("step %q was not recovered as complete: %q", step.ID, step.State)
		}
	}
	if !strings.Contains(record.Result, "read-only remote postcondition") {
		t.Fatalf("recovery result does not describe read-only verification: %q", record.Result)
	}
	if err := reopened.recoverByVerifiedPostconditions(plan.ID); err == nil {
		t.Fatal("a completed operation must not be recovered a second time")
	}
}

func TestOperationJournalBlocksNewPlansOverUnresolvedTarget(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	first := testJournalPlan(t)
	if err := journal.createPlan(first); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(first.ID, first.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.fail(first.ID, "remote outcome needs inspection"); err != nil {
		t.Fatal(err)
	}

	sameTarget := testJournalPlan(t)
	sameTarget.ID = "1123456789abcdef0123456789abcdef"
	sameTarget.Digest, _ = calculateSetupPlanDigest(sameTarget)
	if err := journal.createPlan(sameTarget); err == nil {
		t.Fatal("a new plan for the unresolved target must be blocked")
	}
	differentTarget := testJournalPlan(t)
	differentTarget.ID = "2123456789abcdef0123456789abcdef"
	differentTarget.Target.Host = "debian02.example.test"
	differentTarget.Digest, _ = calculateSetupPlanDigest(differentTarget)
	if err := journal.createPlan(differentTarget); err != nil {
		t.Fatalf("an unrelated target should not be blocked: %v", err)
	}
}

func TestOperationJournalExpiryIsDurable(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	plan.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err == nil {
		t.Fatal("expired plan must not be approved")
	}
	if err := journal.close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openOperationJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := reopened.list()
	if err != nil {
		t.Fatal(err)
	}
	if records[0].State != operationExpired {
		t.Fatalf("expired plan state = %q, want %q", records[0].State, operationExpired)
	}
}

func TestOperationJournalUsesPrivateFilesAndDoesNotPersistCredentials(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	plan.Actions = append(plan.Actions, "Perform the approved health check")
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"password", "private_key_path", "key_passphrase", "installer_content"} {
		if strings.Contains(strings.ToLower(string(data)), forbidden) {
			t.Fatalf("journal unexpectedly contains credential field %q", forbidden)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0077 != 0 {
			t.Fatalf("journal mode = %o, want owner-only", info.Mode().Perm())
		}
		dirInfo, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if dirInfo.Mode().Perm()&0077 != 0 {
			t.Fatalf("journal directory mode = %o, want owner-only", dirInfo.Mode().Perm())
		}
	}
}

func TestSetupShutdownWaitsForInstallerGoroutineBeforeClosingJournal(t *testing.T) {
	app := newSetupApp("local-token")
	release := make(chan struct{})
	app.installWG.Add(1)
	go func() {
		defer app.installWG.Done()
		<-release
	}()
	closed := make(chan error, 1)
	go func() { closed <- app.close() }()
	select {
	case err := <-closed:
		t.Fatalf("Setup close returned before the installer goroutine stopped: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Setup close returned an error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Setup close did not finish after the installer goroutine stopped")
	}
}

func TestOperationJournalAllowsOnlyOneSetupProcessPerJournal(t *testing.T) {
	journal, path := newTestOperationJournal(t)
	if _, err := openOperationJournal(path); err == nil {
		t.Fatal("a second Setup process must not open the same journal concurrently")
	}
	if err := journal.close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openOperationJournal(path)
	if err != nil {
		t.Fatalf("journal lock was not released after close: %v", err)
	}
	if err := reopened.close(); err != nil {
		t.Fatal(err)
	}
}

func TestOperationJournalRejectsSymlinksAndCorruptFiles(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked.json")
	if err := os.Symlink(target, link); err == nil {
		if _, err := openOperationJournal(link); err == nil {
			t.Fatal("journal symlink must be rejected")
		}
	}
	corrupt := filepath.Join(root, "corrupt", "operations.json")
	if err := os.MkdirAll(filepath.Dir(corrupt), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corrupt, []byte(`{"version":1,"records":[]} trailing`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openOperationJournal(corrupt); err == nil {
		t.Fatal("journal with trailing/corrupt data must be rejected")
	}
}
