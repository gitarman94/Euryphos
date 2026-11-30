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

func validRepairInspection() deploymentInspection {
	manifest := inspectionTestManifest()
	facts := remoteManifestFacts{
		FQDN: "master.example.test",
		Hostname: "master",
		Addresses: []string{"192.0.2.10", "127.0.0.1"},
		ServiceState: "active",
		InstalledVersion: "main-0123456789ab",
		APIListen: ":80",
		UIListen: ":8080",
	}
	inspection, err := buildDeploymentInspection(manifest, targetState{
		Host: "192.0.2.10", OS: "Debian", Version: "13", Architecture: "amd64",
	}, facts)
	if err != nil {
		panic(err)
	}
	return inspection
}

func TestRepairOperationJournalUsesDedicatedStepsAndResult(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	plan.OperationType = repairOperationType
	plan.Profile = "single-node-sqlite"
	baseline := validRepairInspection()
	plan.Baseline = &baseline
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.Digest = digest
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	record, err := journal.get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Type != repairOperationType {
		t.Fatalf("journal type = %q, want %q", record.Type, repairOperationType)
	}
	wantSteps := []string{"transfer_installer", "run_repair", "verify_repair"}
	if len(record.Steps) != len(wantSteps) {
		t.Fatalf("repair steps = %d, want %d", len(record.Steps), len(wantSteps))
	}
	for i, step := range record.Steps {
		if step.ID != wantSteps[i] {
			t.Fatalf("step %d = %q, want %q", i, step.ID, wantSteps[i])
		}
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	for _, stepID := range wantSteps {
		if err := journal.startStep(plan.ID, stepID); err != nil {
			t.Fatalf("start %s: %v", stepID, err)
		}
		if err := journal.completeStep(plan.ID, stepID); err != nil {
			t.Fatalf("complete %s: %v", stepID, err)
		}
	}
	if err := journal.complete(plan.ID); err != nil {
		t.Fatal(err)
	}
	record, err = journal.get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Result != "Single-node repair completed and deployment identity, active release and service state were reverified." {
		t.Fatalf("unexpected repair result: %q", record.Result)
	}
}

func TestValidateRepairBaselineRequiresSingleNodeIdentityAndStableRuntime(t *testing.T) {
	base := validRepairInspection()
	if err := validateRepairBaseline(base); err != nil {
		t.Fatalf("valid single-node repair baseline rejected: %v", err)
	}
	tests := []struct {
		name string
		change func(*deploymentInspection)
	}{
		{name: "identity mismatch", change: func(v *deploymentInspection) { v.TargetMatchesMaster = false }},
		{name: "unsupported profile", change: func(v *deploymentInspection) { v.Manifest.Profile = "custom" }},
		{name: "multiple nodes", change: func(v *deploymentInspection) { v.Manifest.Nodes = append(v.Manifest.Nodes, v.Manifest.Nodes[0]) }},
		{name: "transitional service", change: func(v *deploymentInspection) { v.ServiceState = "activating" }},
		{name: "unknown release", change: func(v *deploymentInspection) { v.InstalledVersion = "unknown" }},
		{name: "unsupported architecture", change: func(v *deploymentInspection) { v.Manifest.Nodes[0].Platform.Architecture = "riscv64" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := base
			test.change(&value)
			if err := validateRepairBaseline(value); err == nil {
				t.Fatal("unsafe repair baseline was accepted")
			}
		})
	}
}

func TestSameRepairBaselineRejectsDriftAfterReview(t *testing.T) {
	base := validRepairInspection()
	tests := []struct {
		name string
		change func(*deploymentInspection)
	}{
		{name: "deployment ID", change: func(v *deploymentInspection) { v.Manifest.DeploymentID = "different-deployment" }},
		{name: "Master node ID", change: func(v *deploymentInspection) { v.Master.ID = "different-node" }},
		{name: "release version", change: func(v *deploymentInspection) { v.InstalledVersion = "main-deadbeefdead" }},
		{name: "service state", change: func(v *deploymentInspection) { v.ServiceState = "inactive" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := base
			test.change(&current)
			if err := sameRepairBaseline(base, current); err == nil {
				t.Fatal("changed deployment baseline was accepted")
			}
		})
	}
	if err := sameRepairBaseline(base, base); err != nil {
		t.Fatalf("unchanged baseline rejected: %v", err)
	}
}

func TestRepairPlanDigestBindsOperationAndObservedBaseline(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	baseline := validRepairInspection()
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Minute),
		Profile: "single-node-sqlite",
		OperationType: repairOperationType,
		Baseline: &baseline,
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: strings.Repeat("a", 64),
		Target: targetState{Host: "192.0.2.10", Port: 22, Username: "root", OS: "Debian", Version: "13", Architecture: "amd64"},
		Actions: []string{"repair protected paths", "verify health"},
	}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.OperationType = "initial_install"
	changedType, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if changedType == first {
		t.Fatal("changing the operation type did not change the approval digest")
	}
	plan.OperationType = repairOperationType
	changedBaseline := baseline
	changedBaseline.ServiceState = "inactive"
	plan.Baseline = &changedBaseline
	changed, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Fatal("changing the observed service baseline did not change the approval digest")
	}
}

func TestRepairRoutesRequireLocalTokenAndExistingTarget(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.createRepairPlan))
	request := httptest.NewRequest(http.MethodPost, "/api/repair-plan", strings.NewReader("{}"))
	request.RemoteAddr = "127.0.0.1:5000"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("request without local token status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/repair-plan", strings.NewReader("{}"))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("repair plan without an SSH target status = %d, want %d", recorder.Code, http.StatusConflict)
	}
}

func TestRepairInstallerModeIsBoundedAndExplicitlyApproved(t *testing.T) {
	path := filepath.Join("..", "..", "scripts", "install.sh")
	script, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := string(script)
	start := strings.Index(source, "repair_installation() {")
	if start < 0 {
		t.Fatal("installer does not define its repair mode")
	}
	endRelative := strings.Index(source[start:], "\n}\n")
	if endRelative < 0 {
		t.Fatal("could not locate the end of repair mode implementation")
	}
	repair := source[start : start+endRelative+2]
	for _, required := range []string{
		"EURYPHOS_CONFIRM_REPAIR",
		"single-node-sqlite",
		"PRAGMA quick_check;",
		"$CURRENT_LINK",
		"__EURYPHOS_REPAIR_RESULT__=ok",
		"systemctl daemon-reload",
	} {
		if !strings.Contains(repair, required) {
			t.Fatalf("repair mode is missing required safeguard %q", required)
		}
	}
	for _, forbidden := range []string{
		"apt-get",
		"EURYPHOS_SOURCE_BUILD",
		"restore-database",
		"rm -rf",
		"systemctl enable",
	} {
		if strings.Contains(repair, forbidden) {
			t.Fatalf("repair mode contains an out-of-scope action %q", forbidden)
		}
	}
	if !strings.Contains(source, "repair)") || !strings.Contains(source, `if [[ "$MODE" == "repair" ]]; then`) {
		t.Fatal("repair mode is not explicitly routed before the install/upgrade path")
	}
}
