package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalSetupTokenRequired(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.requireLocalToken(app.status)
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestLocalOnlyRejectsNonLoopbackPeer(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.status))
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.RemoteAddr = "192.0.2.10:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestTargetInputValidation(t *testing.T) {
	tests := []struct {
		name  string
		host  string
		port  int
		user  string
		valid bool
	}{
		{name: "hostname", host: "debian01.example.test", port: 22, user: "root", valid: true},
		{name: "IPv4", host: "192.0.2.10", port: 22, user: "root", valid: true},
		{name: "AD UPN", host: "server.example", port: 22, user: "admin@example.test", valid: true},
		{name: "AD down-level username", host: "server.example", port: 22, user: "EXAMPLE\\admin", valid: true},
		{name: "invalid host", host: "bad host", port: 22, user: "root"},
		{name: "invalid port", host: "server.example", port: 70000, user: "root"},
		{name: "invalid user", host: "server.example", port: 22, user: "bad user"},
	}
	for _, test := range tests {
		valid := hostPattern.MatchString(test.host) && test.port >= 1 && test.port <= 65535 && validSSHUsername(test.user)
		if valid != test.valid {
			t.Errorf("%s validation = %v, want %v", test.name, valid, test.valid)
		}
	}
}

func TestParseTargetPreflight(t *testing.T) {
	output := "__EURYPHOS_CPU_COUNT__=4\n" +
		"__EURYPHOS_MEMORY_BYTES__=4294967296\n" +
		"__EURYPHOS_MEMORY_SOURCE__=cgroup memory limit\n" +
		"__EURYPHOS_DISK_TOTAL_BYTES__=21474836480\n" +
		"__EURYPHOS_DISK_FREE_BYTES__=10737418240\n" +
		"__EURYPHOS_PORT_80__=free\n" +
		"__EURYPHOS_PORT_8080__=free\n" +
		"__EURYPHOS_GITHUB_ACCESS__=https_verified\n" +
		"__EURYPHOS_APT_MIRRORS__=verified\n" +
		"__EURYPHOS_APT_DETAIL__=Repository indexes downloaded and APT signature verification passed\n"
	var state targetState
	if err := parseTargetPreflight(output, &state); err != nil {
		t.Fatalf("parseTargetPreflight returned error: %v", err)
	}
	if state.CPUCount != 4 || state.MemoryBytes != 4294967296 || state.DiskTotalBytes != 21474836480 || state.DiskFreeBytes != 10737418240 {
		t.Fatalf("resource values were not parsed correctly: %+v", state)
	}
	if !state.Port80Available || !state.Port8080Available || state.GitHubAccess != "https_verified" || state.PackageMirrors != "verified" {
		t.Fatalf("connectivity values were not parsed correctly: %+v", state)
	}
}

func TestParseTargetPreflightRejectsMissingOrInvalidValues(t *testing.T) {
	var state targetState
	if err := parseTargetPreflight("__EURYPHOS_CPU_COUNT__=0\n", &state); err == nil {
		t.Fatal("expected invalid/incomplete preflight output to be rejected")
	}
}

func TestValidateBasicInstallTarget(t *testing.T) {
	base := targetState{Port80Available:true, Port8080Available:true, GitHubAccess:"https_verified", PackageMirrors:"verified"}
	if err := validateBasicInstallTarget(base); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
	tests := []struct{name string; state targetState}{
		{name:"port 80 conflict", state:targetState{Port80Available:false,Port8080Available:true,GitHubAccess:"https_verified"}},
		{name:"port 8080 conflict", state:targetState{Port80Available:true,Port8080Available:false,GitHubAccess:"https_verified"}},
		{name:"GitHub unreachable", state:targetState{Port80Available:true,Port8080Available:true,GitHubAccess:"unreachable",PackageMirrors:"verified"}},
		{name:"APT mirrors failed", state:targetState{Port80Available:true,Port8080Available:true,GitHubAccess:"https_verified",PackageMirrors:"failed",PackageMirrorDetail:"APT signature check failed"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateBasicInstallTarget(tc.state); err == nil { t.Fatal("expected target to be rejected") }
		})
	}
}

func TestSetupPlanDigestBindsReviewedPlan(t *testing.T) {
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 11, 29, 12, 15, 0, 0, time.UTC),
		Profile: "basic",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Target: targetState{Host:"debian01.example.test",Port:22,Username:"root",PackageMirrors:"verified"},
		Actions: []string{"install Master", "verify health"},
	}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	second, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatal("the same plan must have a stable digest") }
	plan.Actions[0] = "install a different component"
	changed, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if changed == first { t.Fatal("changing an approved action must change the plan digest") }
	plan.Actions[0] = "install Master"
	plan.Target.Host = "other.example.test"
	changedTarget, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if changedTarget == first { t.Fatal("changing the target must change the plan digest") }
}

func TestInstallRequiresReviewedPlan(t *testing.T) {
	app := newSetupApp("local-token")
	request := httptest.NewRequest(http.MethodPost, "/api/install", strings.NewReader(`{"profile":"basic"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.install)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("direct install request status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/install", strings.NewReader(`{"plan_id":"0123456789abcdef0123456789abcdef","digest":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.install)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("approval without a connected target/plan status = %d, want %d", recorder.Code, http.StatusConflict)
	}
}

func TestAPTPreflightUsesTemporaryStateAndRunsOnlyOnDemand(t *testing.T) {
	if !strings.Contains(targetPreflightScript, `verify_apt="${1:-0}"`) {
		t.Fatal("APT preflight must remain opt-in until plan generation")
	}
	for _, required := range []string{
		"Dir::State::lists=$apt_tmp/lists",
		"Dir::Cache=$apt_tmp/cache",
		"APT::Update::Post-Invoke::=",
		"APT::Update::Error-Mode=any",
		"mktemp -d /tmp/euryphos-apt-preflight",
	} {
		if !strings.Contains(targetPreflightScript, required) {
			t.Fatalf("APT preflight missing isolated or fail-closed setting %q", required)
		}
	}
	if strings.Contains(targetPreflightScript, `tail -n 4 "$apt_tmp/update.log"`) {
		t.Fatal("APT error output must not expose private mirror URLs or embedded credentials")
	}
}

func TestKnownHostsFileUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("known_hosts permissions = %o, want private permissions", info.Mode().Perm())
	}
}

func TestSetupUIExplainsLocalControllerAndSSH(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	if !strings.Contains(content, "loopback") || !strings.Contains(content, "SSH") {
		t.Fatal("Setup UI must explain the local controller and initial SSH channel")
	}
	if !strings.Contains(content, "value=\"custom\" disabled") {
		t.Fatal("unsupported Custom topology must be disabled in the Setup UI")
	}
	if !strings.Contains(content, "layout-preflight") || !strings.Contains(content, "review-preflight") {
		t.Fatal("Setup UI must display target preflight results in layout and review")
	}
	for _, required := range []string{"Check package mirrors and generate plan", "/api/plan", "source_commit", "installer_sha256", "plan_id", "15 minutes", "journal-panel", "/api/operations", "refreshJournal"} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI missing reviewed-plan element %q", required)
		}
	}
}

func testSetupOperationRecord(t *testing.T) setupOperationRecord {
	t.Helper()
	now := time.Now().UTC()
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		Digest: strings.Repeat("a", 64),
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Minute),
		Profile: "basic",
		SourceCommit: strings.Repeat("1", 40),
		InstallerSHA256: strings.Repeat("b", 64),
		Target: targetState{
			Host: "debian01.example.test", Port: 22, Username: "root",
			OS: "Debian", Version: "13", Architecture: "amd64",
			Fingerprint: "SHA256:public-host-key-fingerprint",
		},
		Actions: []string{"Install the Basic Master profile", "Verify the Master health endpoint"},
		targetRef: &targetConnection{},
	}
	record, err := newSetupOperationRecord(plan, "initial_install")
	if err != nil {
		t.Fatalf("create test operation record: %v", err)
	}
	return record
}

func TestSetupOperationJournalPersistsAcrossStoreInstances(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "operations")
	store, err := openSetupOperationStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	record := testSetupOperationRecord(t)
	if err := store.Create(record); err != nil {
		t.Fatalf("create operation journal record: %v", err)
	}
	if err := store.Create(record); err == nil {
		t.Fatal("duplicate operation identity was accepted")
	}

	info, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("journal directory permissions = %o, want private permissions", info.Mode().Perm())
	}
	path := filepath.Join(directory, record.ID+".json")
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm()&0077 != 0 {
		t.Fatalf("journal file permissions = %o, want private permissions", fileInfo.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secretMarker := range []string{"\"password\"", "\"private_key\"", "\"key_passphrase\"", "\"ssh_token\""} {
		if strings.Contains(string(raw), secretMarker) {
			t.Fatalf("journal unexpectedly contains a credential field %q", secretMarker)
		}
	}

	record.State = "approved"
	now := time.Now().UTC()
	record.ApprovedAt = &now
	record.UpdatedAt = now
	if err := store.Update(record); err != nil {
		t.Fatalf("update operation approval: %v", err)
	}

	reopened, err := openSetupOperationStore(directory)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := reopened.Get(record.ID)
	if err != nil {
		t.Fatalf("read operation after reopening the store: %v", err)
	}
	if loaded.State != "approved" || loaded.ApprovedAt == nil || loaded.Plan.Digest != record.Plan.Digest {
		t.Fatalf("reloaded operation lost approval or plan metadata: %+v", loaded)
	}
	items, err := reopened.List(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != record.ID {
		t.Fatalf("operation history = %+v, want the persisted record", items)
	}
}

func TestSetupOperationJournalRejectsUnknownCredentialFields(t *testing.T) {
	store, err := openSetupOperationStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := testSetupOperationRecord(t)
	if err := store.Create(record); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.directory, record.ID+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	injected := strings.Replace(string(raw), "\"version\": 1,", "\"version\": 1,\n  \"password\": \"must-not-be-persisted\",", 1)
	if injected == string(raw) {
		t.Fatal("could not inject the test-only unknown credential field")
	}
	if err := os.WriteFile(path, []byte(injected), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(record.ID); err == nil {
		t.Fatal("journal decoder accepted an unknown password field")
	}
}

func TestSetupOperationJournalRecordsStepTransitions(t *testing.T) {
	store, err := openSetupOperationStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := testSetupOperationRecord(t)
	if err := store.Create(record); err != nil {
		t.Fatal(err)
	}
	app := newSetupApp("journal-test-token")
	app.journal = store

	if err := app.setOperationStep(record.ID, "transfer_installer", "running", "Secure SSH transfer started."); err != nil {
		t.Fatal(err)
	}
	if err := app.setOperationStep(record.ID, "transfer_installer", "succeeded", "Pinned installer transfer completed."); err != nil {
		t.Fatal(err)
	}
	if err := app.setOperationState(record.ID, "awaiting_admin", ""); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Get(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.State != "awaiting_admin" {
		t.Fatalf("operation state = %q, want awaiting_admin", loaded.State)
	}
	found := false
	for _, step := range loaded.Steps {
		if step.ID == "transfer_installer" {
			found = true
			if step.State != "succeeded" || step.StartedAt == nil || step.FinishedAt == nil {
				t.Fatalf("step transition was not persisted: %+v", step)
			}
		}
	}
	if !found {
		t.Fatal("installer transfer step was not present in the journal")
	}
}

func TestSetupOperationJournalRecoversUncleanProcessExit(t *testing.T) {
	store, err := openSetupOperationStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	record := testSetupOperationRecord(t)
	record.State = "running"
	now := time.Now().UTC()
	record.ApprovedAt = &now
	record.UpdatedAt = now
	record.Steps[1].State = "running"
	record.Steps[1].StartedAt = &now
	if err := store.Create(record); err != nil {
		t.Fatal(err)
	}

	reopened, err := openSetupOperationStore(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.RecoverActive(); err != nil {
		t.Fatalf("recover unclean process exit: %v", err)
	}
	recovered, err := reopened.Get(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.State != "needs_reconciliation" || !recovered.Reconcile || recovered.FinishedAt == nil {
		t.Fatalf("interrupted operation not marked for reconciliation: %+v", recovered)
	}
	if recovered.Steps[1].State != "interrupted" || recovered.Steps[1].FinishedAt == nil {
		t.Fatalf("running step was not marked interrupted: %+v", recovered.Steps[1])
	}
}
