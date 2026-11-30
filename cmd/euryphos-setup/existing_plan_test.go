package main

import (
	"encoding/json"
	"net/http"
	"os"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func reviewTarget() targetState {
	return targetState{
		Host: "euryphos01.example.test", Port: 22, Username: "root",
		OS: "Debian", Version: "13", Architecture: "amd64",
		Connected: true, ExistingInstallation: true,
	}
}

func validReviewManifest(t *testing.T) setupDeploymentManifest {
	t.Helper()
	var manifest setupDeploymentManifest
	if err := json.Unmarshal([]byte(validSetupManifestJSON), &manifest); err != nil {
		t.Fatalf("decode test manifest: %v", err)
	}
	if err := manifest.validate(); err != nil {
		t.Fatalf("validate test manifest: %v", err)
	}
	return manifest
}

func TestBuildExistingDeploymentUpgradePlanIsPreviewOnly(t *testing.T) {
	plan, err := buildExistingDeploymentPlan(validReviewManifest(t), reviewTarget(), existingPlanUpgrade, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("build plan: %v", err)
	}
	if plan.Disposition != "preview_only" || plan.ExecutionEnabled || plan.ApprovalEnabled {
		t.Fatalf("existing deployment plan must remain preview-only: %+v", plan)
	}
	if plan.Readiness != "reviewable_profile" {
		t.Fatalf("readiness = %q, want reviewable_profile", plan.Readiness)
	}
	if plan.OperationLabel != "Master upgrade readiness review" {
		t.Fatalf("operation label = %q", plan.OperationLabel)
	}
	if len(plan.Nodes) != 1 || plan.Nodes[0].ID != "node-1" {
		t.Fatalf("node summary = %+v", plan.Nodes)
	}
	if len(plan.RequiredChecks) < 8 {
		t.Fatalf("required check count = %d, want at least 8", len(plan.RequiredChecks))
	}
	if !containsFinding(plan.Findings, "sqlite_component_found") ||
		!containsFinding(plan.Findings, "profile_recognized") ||
		!containsFinding(plan.Findings, "execution_not_available") {
		t.Fatalf("expected profile findings were not generated: %+v", plan.Findings)
	}
	if len(plan.Digest) != 64 || len(plan.ID) != 32 {
		t.Fatalf("plan identity/digest lengths are invalid: ID=%q digest=%q", plan.ID, plan.Digest)
	}
}

func TestBuildExistingDeploymentPlanBlocksUnsupportedTopology(t *testing.T) {
	manifest := validReviewManifest(t)
	manifest.Nodes = append(manifest.Nodes, manifest.Nodes[0])
	manifest.Nodes[1].ID = "node-2"
	manifest.Nodes[1].Hostname = "nats01"
	manifest.Nodes[1].Roles = []string{"nats"}
	manifest.Nodes[1].Components = []setupDeploymentComponent{{Name:"nats",State:"installed"}}
	manifest.Profile = "custom"
	plan, err := buildExistingDeploymentPlan(manifest, reviewTarget(), existingPlanUpgrade, time.Now())
	if err != nil {
		t.Fatalf("build blocked plan: %v", err)
	}
	if plan.Readiness != "blocked_unsupported_topology" {
		t.Fatalf("readiness = %q, want blocked_unsupported_topology", plan.Readiness)
	}
	if len(plan.UnsupportedReasons) == 0 ||
		!containsFinding(plan.Findings, "profile_unsupported") ||
		!containsFinding(plan.Findings, "node_count_unsupported") {
		t.Fatalf("unsupported topology reasons missing: %+v", plan)
	}
	if plan.ExecutionEnabled || plan.ApprovalEnabled {
		t.Fatal("unsupported topology must never enable approval or execution")
	}
}

func TestBuildExistingDeploymentRepairPlanIncludesPreservationRequirements(t *testing.T) {
	plan, err := buildExistingDeploymentPlan(validReviewManifest(t), reviewTarget(), existingPlanRepair, time.Now())
	if err != nil {
		t.Fatalf("build repair plan: %v", err)
	}
	if plan.OperationLabel != "Master repair readiness review" {
		t.Fatalf("operation label = %q", plan.OperationLabel)
	}
	if len(plan.Impact) < 2 || !strings.Contains(strings.Join(plan.Impact, " "), "deployment manifest") {
		t.Fatalf("repair impact does not state data-preservation requirements: %+v", plan.Impact)
	}
	if plan.RequiredChecks[5].Title != "Approve a bounded operation" {
		t.Fatalf("unexpected approval check: %+v", plan.RequiredChecks[5])
	}
	if !strings.Contains(plan.RequiredChecks[5].Requirement, "preservation") {
		t.Fatalf("repair approval check does not require preservation disclosure: %+v", plan.RequiredChecks[5])
	}
	if plan.ExecutionEnabled || plan.ApprovalEnabled {
		t.Fatal("repair review must remain read-only")
	}
}

func TestExistingDeploymentPlanUsesBackendAppropriateHealthChecks(t *testing.T) {
	manifest := validReviewManifest(t)
	plan, err := buildExistingDeploymentPlan(manifest, reviewTarget(), existingPlanUpgrade, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.RequiredChecks[1].Requirement, "SQLite quick_check") {
		t.Fatalf("embedded SQLite plan has incorrect health checks: %q", plan.RequiredChecks[1].Requirement)
	}

	manifest.Nodes[0].Components[1].Engine = "sqlserver"
	manifest.Nodes[0].Components[1].Placement = "remote"
	external, err := buildExistingDeploymentPlan(manifest, reviewTarget(), existingPlanUpgrade, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(external.RequiredChecks[1].Requirement, "SQLite quick_check") ||
		!strings.Contains(external.RequiredChecks[1].Requirement, "configured database engine") {
		t.Fatalf("external database plan has SQLite-specific health checks: %q", external.RequiredChecks[1].Requirement)
	}
	if external.Readiness != "blocked_unsupported_topology" {
		t.Fatalf("external database readiness = %q, want blocked_unsupported_topology", external.Readiness)
	}
}

func TestExistingDeploymentPlanWarnsWhenSSHHostDoesNotMatchMaster(t *testing.T) {
	target := reviewTarget()
	target.Host = "different.example.test"
	plan, err := buildExistingDeploymentPlan(validReviewManifest(t), target, existingPlanUpgrade, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !containsFinding(plan.Findings, "ssh_target_differs_from_manifest") {
		t.Fatalf("plan did not flag SSH/manifest host mismatch: %+v", plan.Findings)
	}
}

func TestBuildExistingDeploymentPlanRejectsInvalidOperationAndTarget(t *testing.T) {
	manifest := validReviewManifest(t)
	if _, err := buildExistingDeploymentPlan(manifest, reviewTarget(), "run-shell", time.Now()); err == nil {
		t.Fatal("unsupported operation must be rejected")
	}
	target := reviewTarget()
	target.Connected = false
	if _, err := buildExistingDeploymentPlan(manifest, target, existingPlanUpgrade, time.Now()); err == nil {
		t.Fatal("disconnected target must be rejected")
	}
}

func TestExistingDeploymentPlanDigestBindsManifestDerivedSnapshot(t *testing.T) {
	plan, err := buildExistingDeploymentPlan(validReviewManifest(t), reviewTarget(), existingPlanUpgrade, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := calculateExistingDeploymentPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	changed := plan
	changed.Nodes = append([]existingPlanNode(nil), plan.Nodes...)
	changed.Nodes[0].Components = append([]setupDeploymentComponent(nil), plan.Nodes[0].Components...)
	changed.Nodes[0].Components[0].Version = "9.9.9"
	altered, err := calculateExistingDeploymentPlanDigest(changed)
	if err != nil {
		t.Fatal(err)
	}
	if baseline == altered {
		t.Fatal("changing the manifest component version must change the plan digest")
	}
	if baseline != plan.Digest {
		t.Fatal("plan digest does not match its manifest-derived snapshot")
	}
}

func TestExistingDeploymentPlanAPIRejectsUnsupportedOperation(t *testing.T) {
	app := newSetupApp("local-token")
	body := strings.NewReader(`{"operation":"arbitrary_command"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/plan-existing-deployment", body)
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.createExistingDeploymentPlan)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unsupported operation status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}
 
func containsFinding(findings []existingPlanFinding, code string) bool {
	for _, finding := range findings {
		if finding.Code == code {
			return true
		}
	}
	return false
}

func TestExistingDeploymentPlanUIStaysPreviewOnly(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	for _, required := range []string{
		"/api/plan-existing-deployment",
		"Re-read live server and generate review",
		"Execution enabled:",
		"Approval enabled:",
		"Potential operational impact",
		"Required checks before any future change",
	} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI missing existing-deployment plan element %q", required)
		}
	}
	for _, forbidden := range []string{"Approve existing deployment", "Execute existing deployment", "Resume existing deployment"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("Setup UI must not expose unsupported action %q", forbidden)
		}
	}
}
