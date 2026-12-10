package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func createRecoveryActionDeployment(t *testing.T, db *sql.DB, handler http.Handler, actionID string, deviceIDs ...string) (string, string) {
	t.Helper()
	for _, deviceID := range deviceIDs {
		insertTargetTestDevice(t, db, deviceID, "approved", "")
		setTargetTestOSFamily(t, db, deviceID, "linux")
	}
	body, err := json.Marshal(map[string]any{
		"revision_number": 1,
		"device_ids": deviceIDs,
	})
	if err != nil {
		t.Fatal(err)
	}
	planned := performRequest(t, handler, http.MethodPost, "/api/v1/actions/"+actionID+"/deployments",
		"admin-test-token", string(body), http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	if deploymentID == "" {
		t.Fatalf("Action Deployment plan=%s", planned)
	}
	activated := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", "{}", http.StatusAccepted)
	jobID := readJSONText(t, activated, "job_id")
	if jobID == "" {
		t.Fatalf("Action Deployment activation=%s", activated)
	}
	return deploymentID, jobID
}

func TestDeploymentRecoveryReportsOfflineAndSafeRetryTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute}))
	deploymentID, jobID := createRecoveryActionDeployment(t, db, handler,
		"inventory.refresh", "recovery-offline", "recovery-indeterminate")
	claimID := "11111111-2222-3333-4444-555555555555"
	oldSeen := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339Nano)
	recentSeen := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id='recovery-offline'", oldSeen); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id='recovery-indeterminate'", recentSeen); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE job_targets SET status='indeterminate',claim_id=?,attempt_count=1 WHERE job_id=? AND device_id='recovery-indeterminate'",
		claimID, jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE jobs SET status='completed_with_errors' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}

	raw := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID+"/recovery",
		"admin-test-token", "", http.StatusOK)
	var result struct {
		Deployment struct {
			ID                string `json:"id"`
			TargetCount       int    `json:"target_count"`
			ExecutionStarted  bool   `json:"execution_started"`
		} `json:"deployment"`
		Recovery struct {
			Status        string         `json:"status"`
			JobCount      int            `json:"job_count"`
			TargetCount   int            `json:"job_target_count"`
			AutomaticReplay bool         `json:"automatic_replay"`
			Counts        map[string]int `json:"counts"`
		} `json:"recovery"`
		Targets []struct {
			DeviceID         string `json:"device_id"`
			TargetStatus     string `json:"target_status"`
			ConnectionState  string `json:"connection_state"`
			PendingOutbox    bool   `json:"pending_outbox"`
			RecoveryAction   string `json:"recovery_action"`
			RetryAllowed     bool   `json:"retry_allowed"`
			RetryReason      string `json:"retry_reason"`
			RetryURL         string `json:"retry_url"`
			ClaimID          string `json:"claim_id"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &result); err != nil ||
		result.Deployment.ID != deploymentID || result.Deployment.TargetCount != 2 ||
		!result.Deployment.ExecutionStarted || result.Recovery.JobCount != 1 ||
		result.Recovery.TargetCount != 2 || result.Recovery.AutomaticReplay ||
		len(result.Targets) != 2 {
		t.Fatalf("Deployment recovery response=%s err=%v", raw, err)
	}
	if result.Recovery.Counts["waiting_for_reconnect"] != 1 ||
		result.Recovery.Counts["retryable"] != 1 ||
		result.Recovery.Counts["pending_outbox"] != 2 {
		t.Fatalf("unexpected recovery counts: %+v", result.Recovery.Counts)
	}
	targetByID := map[string]struct {
		status string
		connection string
		pending bool
		action string
		retry bool
		reason string
		url string
		claim string
	}{}
	for _, target := range result.Targets {
		targetByID[target.DeviceID] = struct {
			status string
			connection string
			pending bool
			action string
			retry bool
			reason string
			url string
			claim string
		}{target.TargetStatus, target.ConnectionState, target.PendingOutbox,
			target.RecoveryAction, target.RetryAllowed, target.RetryReason, target.RetryURL, target.ClaimID}
	}
	offline := targetByID["recovery-offline"]
	if offline.status != "queued" || offline.connection != "offline" || !offline.pending ||
		offline.action != "wait_for_reconnect" || offline.retry {
		t.Fatalf("offline target must wait for existing durable delivery: %+v", offline)
	}
	indeterminate := targetByID["recovery-indeterminate"]
	if indeterminate.status != "indeterminate" || indeterminate.connection != "online" ||
		!indeterminate.retry || indeterminate.action != "retry_requires_admin_confirmation" ||
		!strings.Contains(indeterminate.url, "/api/v1/jobs/"+jobID+"/targets/recovery-indeterminate/retry") ||
		indeterminate.claim != claimID || !strings.Contains(indeterminate.reason, "confirmed stopped") {
		t.Fatalf("safe indeterminate target was not made actionable: %+v", indeterminate)
	}

	// The report links to the existing per-target retry contract. That endpoint
	// still requires the exact previous claim and explicit stopped confirmation.
	retryBody := fmt.Sprintf(`{"expected_claim_id":%q,"reason":"Administrator checked the interrupted read-only inventory operation.","confirm":true,"confirm_previous_execution_stopped":true}`, claimID)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/recovery-indeterminate/retry",
		"admin-test-token", retryBody, http.StatusAccepted)
	var offlineStatus, retryStatus string
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id='recovery-offline'", jobID).Scan(&offlineStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id='recovery-indeterminate'", jobID).Scan(&retryStatus); err != nil {
		t.Fatal(err)
	}
	if offlineStatus != "queued" || retryStatus != "queued" {
		t.Fatalf("targeted retry changed unrelated state: offline=%q retry=%q", offlineStatus, retryStatus)
	}
}

func TestDeploymentRecoveryRequiresAdminAndReportsUnstartedPlan(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	insertTargetTestDevice(t, db, "recovery-planned", "approved", "")
	setTargetTestOSFamily(t, db, "recovery-planned", "linux")
	planned := performRequest(t, handler, http.MethodPost, "/api/v1/actions/inventory.refresh/deployments",
		"admin-test-token", `{"revision_number":1,"device_ids":["recovery-planned"]}`, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID+"/recovery",
		"", "", http.StatusUnauthorized)
	raw := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID+"/recovery",
		"admin-test-token", "", http.StatusOK)
	var responseBody struct {
		Recovery struct {
			Status string `json:"status"`
			JobCount int `json:"job_count"`
			TargetCount int `json:"job_target_count"`
			AutomaticReplay bool `json:"automatic_replay"`
		} `json:"recovery"`
		Targets []json.RawMessage `json:"targets"`
		PlanTargets []struct {
			DeviceID string `json:"device_id"`
			RecoveryAction string `json:"recovery_action"`
		} `json:"plan_targets"`
	}
	if err := json.Unmarshal(raw, &responseBody); err != nil ||
		responseBody.Recovery.Status != "not_started" || responseBody.Recovery.JobCount != 0 ||
		responseBody.Recovery.TargetCount != 0 || responseBody.Recovery.AutomaticReplay ||
		len(responseBody.Targets) != 0 || len(responseBody.PlanTargets) != 1 ||
		responseBody.PlanTargets[0].DeviceID != "recovery-planned" ||
		responseBody.PlanTargets[0].RecoveryAction != "not_started" {
		t.Fatalf("unstarted Deployment recovery=%s err=%v", raw, err)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/deployments/missing/recovery",
		"admin-test-token", "", http.StatusNotFound)
	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("recovery inspection created Jobs=%d err=%v", jobs, err)
	}
}

func TestDeploymentRecoveryMarksUnsafeIndeterminateOperationForManualReview(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	deploymentID, jobID := createRecoveryActionDeployment(t, db, handler,
		"inventory.refresh", "recovery-unsafe")
	claimID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	if _, err := db.Exec("UPDATE jobs SET action='device.reboot',status='completed_with_errors' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE job_targets SET status='indeterminate',claim_id=? WHERE job_id=?", claimID, jobID); err != nil {
		t.Fatal(err)
	}
	raw := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID+"/recovery",
		"admin-test-token", "", http.StatusOK)
	var body struct {
		Targets []struct {
			RecoveryAction string `json:"recovery_action"`
			RetryAllowed bool `json:"retry_allowed"`
			RetryURL string `json:"retry_url"`
			RetryReason string `json:"retry_reason"`
			ManualReviewCode string `json:"manual_review_code"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Targets) != 1 {
		t.Fatalf("unsafe recovery report=%s err=%v", raw, err)
	}
	target := body.Targets[0]
	if target.RecoveryAction != "manual_review" || target.RetryAllowed || target.RetryURL != "" ||
		!strings.Contains(target.RetryReason, "no approved retry classification") ||
		target.ManualReviewCode != "operation_not_in_retry_allowlist" {
		t.Fatalf("unsafe action was marked retryable: %+v", target)
	}
}

func TestSafeJobRetryAllowsReadOnlyPatchScan(t *testing.T) {
	allowed, reason := safeJobRetry("patch.scan", []byte("{}"))
	if !allowed || !strings.Contains(reason, "patch availability scans") {
		t.Fatalf("read-only patch.scan retry classification=%t reason=%q", allowed, reason)
	}
}


func TestDeploymentRecoveryBlocksRetryWhenForceCancelExists(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute}))
	deploymentID, jobID := createRecoveryActionDeployment(t, db, handler, "inventory.refresh", "recovery-cancel-conflict")
	claimID := "bbbbbbbb-cccc-dddd-eeee-ffffffffffff"
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id='recovery-cancel-conflict'",
		time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE job_targets SET status='indeterminate',claim_id=? WHERE job_id=?",
		claimID, jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE jobs SET status='completed_with_errors' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/jobs/"+jobID+"/force-cancel",
		"admin-test-token", `{"reason":"Stop this job rather than retrying the interrupted target."}`, http.StatusAccepted)

	raw := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID+"/recovery", "admin-test-token", "", http.StatusOK)
	var report struct {
		Targets []struct {
			RecoveryAction string `json:"recovery_action"`
			RetryAllowed bool `json:"retry_allowed"`
			RetryReason string `json:"retry_reason"`
			ForceCancelStatus string `json:"force_cancel_status"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &report); err != nil || len(report.Targets) != 1 {
		t.Fatalf("Force Cancel recovery report=%s err=%v", raw, err)
	}
	target := report.Targets[0]
	if target.RecoveryAction != "manual_review" || target.RetryAllowed ||
		target.ForceCancelStatus == "" || !strings.Contains(target.RetryReason, "Force Cancel request exists") {
		t.Fatalf("recovery allowed retry despite Force Cancel: %+v", target)
	}
}


func TestDeploymentRecoveryReportsPartialPlanAndAllOriginalTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute}))
	deploymentID, jobID := createRecoveryActionDeployment(t, db, handler,
		"inventory.refresh", "partial-completed", "partial-offline", "partial-failed")
	recentSeen := time.Now().UTC().Format(time.RFC3339Nano)
	oldSeen := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339Nano)
	for deviceID, seen := range map[string]string{
		"partial-completed": recentSeen,
		"partial-offline": oldSeen,
		"partial-failed": recentSeen,
	} {
		if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id=?", seen, deviceID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE job_targets SET status='succeeded',updated_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id='partial-completed'", jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE job_targets SET status='failed',error='operation failed',updated_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id='partial-failed'", jobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE jobs SET status='completed_with_errors' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}

	raw := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID+"/recovery", "admin-test-token", "", http.StatusOK)
	var report struct {
		Recovery struct {
			Status string `json:"status"`
			PlanTargetCount int `json:"plan_target_count"`
			PlanCounts map[string]int `json:"plan_counts"`
		} `json:"recovery"`
		PlanTargets []struct {
			DeviceID string `json:"device_id"`
			CanonicalDeviceID string `json:"canonical_device_id"`
			ExecutionState string `json:"execution_state"`
			ConnectionState string `json:"connection_state"`
			RecoveryAction string `json:"recovery_action"`
		} `json:"plan_targets"`
	}
	if err := json.Unmarshal(raw, &report); err != nil || len(report.PlanTargets) != 3 ||
		report.Recovery.PlanTargetCount != 3 || report.Recovery.Status != "partially_completed" ||
		report.Recovery.PlanCounts["completed"] != 1 ||
		report.Recovery.PlanCounts["waiting_for_reconnect"] != 1 ||
		report.Recovery.PlanCounts["manual_review"] != 1 ||
		report.Recovery.PlanCounts["partially_completed"] != 1 {
		t.Fatalf("partial Deployment recovery=%s err=%v", raw, err)
	}
	byDevice := make(map[string]struct {
		canonical string
		state string
		connection string
		action string
	})
	for _, target := range report.PlanTargets {
		byDevice[target.DeviceID] = struct {
			canonical string
			state string
			connection string
			action string
		}{target.CanonicalDeviceID, target.ExecutionState, target.ConnectionState, target.RecoveryAction}
	}
	if got := byDevice["partial-completed"]; got.state != "succeeded" || got.action != "completed" {
		t.Fatalf("completed peer state=%+v", got)
	}
	if got := byDevice["partial-offline"]; got.state != "queued" || got.connection != "offline" ||
		got.action != "wait_for_reconnect" {
		t.Fatalf("offline peer state=%+v", got)
	}
	if got := byDevice["partial-failed"]; got.state != "failed" || got.action != "manual_review" {
		t.Fatalf("failed target state=%+v", got)
	}
}


func TestDeploymentRecoveryResolvesTaskTargetMergedBeforeActivation(t *testing.T) {
	db, handler, sourceID, _, deploymentID := createTaskExecutionFixture(t, "stop_on_error", "inventory.refresh")
	defer db.Close()

	const canonicalID = "task-recovery-pre-activation-canonical"
	insertTargetTestDevice(t, db, canonicalID, "approved", "")
	setTargetTestOSFamily(t, db, canonicalID, "linux")
	mergeBody := fmt.Sprintf(`{"canonical_device_id":%q}`, canonicalID)
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+sourceID+"/merge",
		"admin-test-token", mergeBody, http.StatusOK)

	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	var currentJobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?",
		runID, canonicalID).Scan(&currentJobID); err != nil || currentJobID == "" {
		t.Fatalf("read canonical Task target Job=%q err=%v", currentJobID, err)
	}

	raw := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID+"/recovery", "admin-test-token", "", http.StatusOK)
	var report struct {
		Recovery struct {
			PlanTargetCount int `json:"plan_target_count"`
		} `json:"recovery"`
		Targets []struct {
			JobID string `json:"job_id"`
			DeviceID string `json:"device_id"`
			TargetStatus string `json:"target_status"`
		} `json:"targets"`
		PlanTargets []struct {
			DeviceID          string `json:"device_id"`
			CanonicalDeviceID string `json:"canonical_device_id"`
			ExecutionState    string `json:"execution_state"`
			CurrentJobID      string `json:"current_job_id"`
			RecoveryAction    string `json:"recovery_action"`
			StepHistory       []struct {
				StepNumber int    `json:"step_number"`
				JobID      string `json:"job_id"`
			} `json:"step_history"`
		} `json:"plan_targets"`
	}
	if err := json.Unmarshal(raw, &report); err != nil || len(report.PlanTargets) != 1 ||
		report.Recovery.PlanTargetCount != 1 || len(report.Targets) != 1 ||
		report.Targets[0].DeviceID != canonicalID || report.Targets[0].JobID != currentJobID ||
		report.Targets[0].TargetStatus != "queued" {
		t.Fatalf("pre-activation-merge Task recovery=%s err=%v", raw, err)
	}
	target := report.PlanTargets[0]
	if target.DeviceID != sourceID || target.CanonicalDeviceID != canonicalID ||
		target.ExecutionState != "queued" || target.CurrentJobID != currentJobID ||
		target.RecoveryAction != "wait_for_reconnect" || len(target.StepHistory) != 1 ||
		target.StepHistory[0].StepNumber != 1 || target.StepHistory[0].JobID != currentJobID {
		t.Fatalf("canonical Task recovery target lost active execution context: %+v", target)
	}
}
