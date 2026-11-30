package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func approvedUpgradeJournalFixture(t *testing.T) (*setupOperationStore, setupOperationRecord) {
	t.Helper()
	state, manifest, service := existingUpgradeFixture()
	manifestHash, err := deploymentManifestDigest(manifest, setupManifestFileInfo{
		Owner: "euryphos:euryphos", Mode: "0600", SizeBytes: 1024,
		DataDirectoryMode: "0700", DeploymentDirectoryMode: "0700",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	plan := &setupPlan{
		ID: "1123456789abcdef0123456789abcdef",
		CreatedAt: now, ExpiresAt: now.Add(15 * time.Minute),
		Profile: manifest.Profile, Operation: "upgrade",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: strings.Repeat("b", 64),
		Target: state, targetRef: &targetConnection{},
		Existing: &setupExistingDeploymentFacts{
			ManifestSHA256: manifestHash, DeploymentID: manifest.DeploymentID,
			MasterNodeID: manifest.MasterNodeID, MasterVersion: service.Version,
			AfterMasterVersion: "main-0123456789ab", ServiceState: service.ActiveState,
			DatabasePath: service.DatabasePath, DatabaseSizeBytes: service.DatabaseSizeBytes,
			ConfigSHA256: service.ConfigSHA256, ConfigSizeBytes: service.ConfigSizeBytes,
			ConfigMode: service.ConfigMode, APIListenPort: service.APIListenPort, UIListenPort: service.UIListenPort,
		},
		Actions: []string{"Preserve configuration and database", "Upgrade the pinned Master release"},
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	record, err := newSetupOperationRecord(plan, "upgrade")
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := time.Now().UTC()
	record.State = "approved_pending_execution"
	record.ApprovedAt = &approvedAt
	record.UpdatedAt = approvedAt
	store, err := openSetupOperationStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(record); err != nil {
		t.Fatal(err)
	}
	return store, record
}

func TestInterruptedApprovedUpgradeRecoversToReconciliationWithoutRetry(t *testing.T) {
	store, record := approvedUpgradeJournalFixture(t)
	started := time.Now().UTC()
	record.State = "running"
	record.ExecutionStartedAt = &started
	record.UpdatedAt = started
	record.Steps[0].State = "running"
	record.Steps[0].StartedAt = &started
	if err := store.Update(record); err != nil {
		t.Fatalf("persist running upgrade: %v", err)
	}
	if err := store.RecoverActive(); err != nil {
		t.Fatalf("recover interrupted upgrade: %v", err)
	}
	got, err := store.Get(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "needs_reconciliation" || !got.Reconcile || got.FinishedAt == nil {
		t.Fatalf("interrupted upgrade was not marked for reconciliation: %+v", got)
	}
	if got.Steps[0].State != "interrupted" {
		t.Fatalf("in-flight step was not marked interrupted: %+v", got.Steps[0])
	}
	if got.ExecutionStartedAt == nil || !got.ExecutionStartedAt.Equal(started) {
		t.Fatal("recovery discarded the durable execution start timestamp")
	}
}

func TestInterruptedReconciliationReturnsToNeedsReconciliation(t *testing.T) {
	store, record := approvedUpgradeJournalFixture(t)
	started := time.Now().UTC().Add(time.Millisecond)
	record.State = "reconciling"
	record.ExecutionStartedAt = &started
	record.UpdatedAt = started
	record.Steps[0].State = "running"
	record.Steps[0].StartedAt = &started
	if err := store.Update(record); err != nil {
		t.Fatalf("persist reconciling operation: %v", err)
	}
	if err := store.RecoverActive(); err != nil {
		t.Fatalf("recover interrupted reconciliation: %v", err)
	}
	got, err := store.Get(record.ID)
	if err != nil { t.Fatal(err) }
	if got.State != "needs_reconciliation" || !got.Reconcile || got.Steps[0].State != "interrupted" {
		t.Fatalf("interrupted reconciliation was not made recoverable: %+v", got)
	}
}

func TestApprovedPendingUpgradeIsNotMistakenForStartedExecution(t *testing.T) {
	store, record := approvedUpgradeJournalFixture(t)
	if err := store.RecoverActive(); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "approved_pending_execution" || got.Reconcile || got.ExecutionStartedAt != nil {
		t.Fatalf("unstarted approval should remain executable, not require reconciliation: %+v", got)
	}
}

func TestLegacyP153ApprovalIsRetainedButInvalidatedForFreshReview(t *testing.T) {
	store, record := approvedUpgradeJournalFixture(t)
	// Simulate a workstation journal written before P1.5.4 stored a full
	// target snapshot, listener ports and digest-bound Existing facts.
	record.Plan.TargetSnapshot = targetState{}
	record.Plan.Existing = nil
	record.Plan.APIListenPort = 0
	record.Plan.UIListenPort = 0
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil { t.Fatal(err) }
	path := filepath.Join(store.directory, record.ID+".json")
	if err := os.WriteFile(path, encoded, 0600); err != nil { t.Fatal(err) }

	got, err := store.Get(record.ID)
	if err != nil { t.Fatalf("legacy approval could not be loaded safely: %v", err) }
	if got.State != "cancelled" || got.FinishedAt == nil ||
		!strings.Contains(got.LastError, "predates the current lifecycle plan format") {
		t.Fatalf("legacy P1.5.3 approval was not safely invalidated: %+v", got)
	}
	// The normalized status is durable and subsequent reads do not repeat the
	// migration/invalidation.
	again, err := store.Get(record.ID)
	if err != nil { t.Fatal(err) }
	if again.State != "cancelled" || again.LastError != got.LastError {
		t.Fatalf("legacy invalidation was not durable: %+v", again)
	}
}

func TestInspectExistingUpgradeFactsRejectsJournalTampering(t *testing.T) {
	store, record := approvedUpgradeJournalFixture(t)
	original, err := inspectExistingUpgradeFacts(record)
	if err != nil {
		t.Fatalf("valid journal plan rejected: %v", err)
	}
	if original.APIListenPort != 80 || original.UIListenPort != 8080 {
		t.Fatalf("unexpected preserved listener ports: %+v", original)
	}
	record.Plan.Existing.MasterVersion = "9.9.9"
	if _, err := inspectExistingUpgradeFacts(record); err == nil {
		t.Fatal("modified digest-bound existing deployment facts were accepted")
	}
	record, err = store.Get(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	record.Plan.ConfigSHA256 = strings.Repeat("c", 64)
	if err := store.Update(record); err == nil {
		t.Fatal("inconsistent flattened configuration facts were persisted")
	}
}

func TestLifecycleUpgradeLockProbeBindsOperationAndParsesBusyState(t *testing.T) {
	id := "1123456789abcdef0123456789abcdef"
	lockPath := "/run/lock/euryphos-setup-upgrade-" + id + ".lock"
	script, err := lifecycleUpgradeLockProbeScript(id)
	if err != nil { t.Fatal(err) }
	if strings.Contains(script, "__LOCK_PATH__") || !strings.Contains(script, lockPath) ||
		!strings.Contains(script, "umask 077") || !strings.Contains(script, "0:0:600") {
		t.Fatal("remote lock probe is not bound to the operation or private root-owned lock")
	}
	if strings.Contains(script, `\\n`) || !strings.Contains(script, `printf '__MARKER__idle|%s\n' "$lock"`) {
		t.Fatal("remote lock probe must emit a real newline for the strict response parser")
	}
	bash, err := exec.LookPath("bash")
	if err != nil { t.Skip("bash is unavailable") }
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("remote lock probe script has invalid Bash syntax: %v: %s", err, output)
	}
	for _, state := range []string{"idle", "busy"} {
		output := lifecycleHelperMarker + state + "|" + lockPath + "\n"
		got, err := parseLifecycleUpgradeLockOutput(output, id)
		if err != nil || got != state {
			t.Fatalf("%s lock response rejected: state=%q err=%v", state, got, err)
		}
	}
	if _, err := parseLifecycleUpgradeLockOutput(lifecycleHelperMarker+"busy|/tmp/not-the-lock\n", id); err == nil {
		t.Fatal("lock probe accepted an unexpected lock path")
	}
	if _, err := parseLifecycleUpgradeLockOutput(lifecycleHelperMarker+"idle|"+lockPath+"\nunexpected\n", id); err == nil {
		t.Fatal("lock probe accepted trailing remote output")
	}
	if _, err := lifecycleUpgradeLockProbeScript("../bad"); err == nil {
		t.Fatal("lock probe accepted an invalid operation identity")
	}
}

func TestLifecycleExecutorRejectsUnsafeStagingPathsAndInvalidDigests(t *testing.T) {
	validID := "/tmp/euryphos-upgrade-1123456789abcdef0123456789abcdef.sh"
	validSHA := strings.Repeat("a", 64)
	if err := verifyLifecycleInstallerStaging(nil, validID, validSHA); err == nil {
		t.Fatal("installer verification accepted a missing SSH client")
	}
	if err := verifyLifecycleInstallerStaging(nil, "/tmp/euryphos-upgrade-foo;id", validSHA); err == nil {
		t.Fatal("installer verification accepted shell metacharacters in a staging path")
	}
	if err := verifyLifecycleInstallerStaging(nil, validID, "not-a-digest"); err == nil {
		t.Fatal("installer verification accepted an invalid expected digest")
	}
	if err := uploadLifecycleInstaller(nil, validID, []byte("#!/usr/bin/env bash\n")); err == nil {
		t.Fatal("installer upload accepted a missing SSH client")
	}
	if err := uploadLifecycleInstaller(nil, "/tmp/euryphos-upgrade-foo;id", []byte("#!/usr/bin/env bash\n")); err == nil {
		t.Fatal("installer upload accepted shell metacharacters in a staging path")
	}
}

func TestLifecycleExecutionAndReconcileEndpointsRequireVerifiedSSHTarget(t *testing.T) {
	app := newSetupApp("local-token")
	requestBody := `{"operation_id":"1123456789abcdef0123456789abcdef"}`
	for _, test := range []struct {
		name string
		path string
		handler http.HandlerFunc
	}{
		{"execute", "/api/deployment/execute", app.executeApprovedUpgrade},
		{"reconcile", "/api/deployment/reconcile", app.reconcileApprovedUpgrade},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := app.localOnly(app.requireLocalToken(test.handler))
			request := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(requestBody))
			request.RemoteAddr = "127.0.0.1:5000"
			request.Header.Set("X-Euryphos-Setup-Token", "local-token")
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusConflict {
				t.Fatalf("%s without a verified SSH target returned %d; want %d", test.name, recorder.Code, http.StatusConflict)
			}
			if app.installing {
				t.Fatalf("%s without a verified target started remote work", test.name)
			}
		})
	}
}
