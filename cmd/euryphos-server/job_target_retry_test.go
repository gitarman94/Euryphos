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

func createRetryTestJob(t *testing.T, handler http.Handler, action string, deviceIDs ...string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{"action": action, "device_ids": deviceIDs})
	if err != nil {
		t.Fatal(err)
	}
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token", string(body), http.StatusAccepted)
	jobID := readJSONText(t, raw, "job_id")
	if jobID == "" {
		t.Fatalf("created Job has no ID: %s", raw)
	}
	return jobID
}

func claimRetryTestJob(t *testing.T, handler http.Handler, deviceID, token, expectedJobID string) string {
	t.Helper()
	raw := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, raw, "job")
	if string(job) == "null" || len(job) == 0 || readJSONText(t, job, "id") != expectedJobID {
		t.Fatalf("expected Job %s for %s: %s", expectedJobID, deviceID, raw)
	}
	claimID := readJSONText(t, job, "claim_id")
	if len(claimID) != 36 {
		t.Fatalf("invalid Job claim: %s", raw)
	}
	acceptance, err := json.Marshal(map[string]any{
		"claim_id": claimID, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+expectedJobID+"/accept",
		token, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+expectedJobID+"/result",
		token, string(started), http.StatusOK)
	return claimID
}

func reportRetryTestJobResult(t *testing.T, handler http.Handler, deviceID, token, jobID, claimID, status string) {
	t.Helper()
	result, _ := json.Marshal(map[string]any{
		"claim_id": claimID, "status": status,
		"error": func() string {
			if status == "indeterminate" {
				return "agent_interrupted_outcome_unknown"
			}
			return ""
		}(),
		"result": map[string]any{"message": "retry test result"},
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result",
		token, string(result), http.StatusOK)
}

func prepareIndeterminateRetryTarget(t *testing.T, action string) (*sql.DB, http.Handler, string, string, string, string) {
	t.Helper()
	db := newDeviceTargetTestDB(t)
	const deviceID, deviceToken = "indeterminate-retry-device", "indeterminate-retry-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, deviceToken)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	jobID := createRetryTestJob(t, handler, action, deviceID)
	claimID := claimRetryTestJob(t, handler, deviceID, deviceToken, jobID)
	reportRetryTestJobResult(t, handler, deviceID, deviceToken, jobID, claimID, "indeterminate")
	return db, handler, deviceID, deviceToken, jobID, claimID
}

func retryIndeterminateRequest(t *testing.T, handler http.Handler, jobID, deviceID, claimID string, confirmStopped bool) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"expected_claim_id": claimID,
		"reason": "Administrator verified that the previous execution has stopped.",
		"confirm": true,
		"confirm_previous_execution_stopped": confirmStopped,
	})
	if err != nil {
		t.Fatal(err)
	}
	return performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/"+deviceID+"/retry",
		"admin-test-token", string(body), http.StatusAccepted)
}

func TestRetryIndeterminateJobTargetIsTargetedAndUsesFreshClaim(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceA, tokenA = "retry-target-a", "retry-target-a-token"
	const deviceB, tokenB = "retry-target-b", "retry-target-b-token"
	for _, device := range []struct{ id, token string }{{deviceA, tokenA}, {deviceB, tokenB}} {
		insertTargetTestDevice(t, db, device.id, "approved", "")
		setTargetTestOSFamily(t, db, device.id, "linux")
		setQuestionTestDeviceToken(t, db, device.id, device.token)
	}
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	jobID := createRetryTestJob(t, handler, "inventory.refresh", deviceA, deviceB)
	oldClaimA := claimRetryTestJob(t, handler, deviceA, tokenA, jobID)
	oldClaimB := claimRetryTestJob(t, handler, deviceB, tokenB, jobID)
	reportRetryTestJobResult(t, handler, deviceA, tokenA, jobID, oldClaimA, "indeterminate")
	reportRetryTestJobResult(t, handler, deviceB, tokenB, jobID, oldClaimB, "succeeded")

	response := retryIndeterminateRequest(t, handler, jobID, deviceA, oldClaimA, true)
	var accepted struct {
		Status string `json:"status"`
		NextAttempt int `json:"next_attempt"`
		NotificationID string `json:"notification_message_id"`
	}
	if err := json.Unmarshal(response, &accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.Status != "queued" || accepted.NextAttempt != 2 || accepted.NotificationID == "" {
		t.Fatalf("unexpected targeted retry response: %s", response)
	}

	var statusA, statusB string
	var claimA, claimB sql.NullString
	var attemptA, attemptB int
	if err := db.QueryRow("SELECT status,claim_id,attempt_count FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceA).Scan(&statusA, &claimA, &attemptA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status,claim_id,attempt_count FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceB).Scan(&statusB, &claimB, &attemptB); err != nil {
		t.Fatal(err)
	}
	if statusA != "queued" || claimA.Valid || attemptA != 1 {
		t.Fatalf("retried target state status=%q claim=%#v attempt=%d", statusA, claimA, attemptA)
	}
	if statusB != "succeeded" || !claimB.Valid || claimB.String != oldClaimB || attemptB != 1 {
		t.Fatalf("successful peer target changed during retry: status=%q claim=%#v attempt=%d", statusB, claimB, attemptB)
	}

	var notificationCount, peerNotificationCount int
	if err := db.QueryRow("SELECT count(*) FROM nats_message_outbox WHERE job_id=? AND device_id=?",
		jobID, deviceA).Scan(&notificationCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM nats_message_outbox WHERE job_id=? AND device_id=?",
		jobID, deviceB).Scan(&peerNotificationCount); err != nil {
		t.Fatal(err)
	}
	var notificationStatus, notificationType string
	if err := db.QueryRow("SELECT status,message_type FROM nats_message_outbox WHERE message_id=?",
		accepted.NotificationID).Scan(&notificationStatus, &notificationType); err != nil {
		t.Fatal(err)
	}
	if notificationCount != 2 || peerNotificationCount != 1 ||
		notificationStatus != "pending" || notificationType != natsWorkAvailableType {
		t.Fatalf("retry notification was not device-scoped: counts=%d/%d status=%q type=%q",
			notificationCount, peerNotificationCount, notificationStatus, notificationType)
	}

	oldClaimResolution := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceA+"/jobs/"+jobID+"/claims/"+oldClaimA,
		tokenA, "", http.StatusOK)
	if !strings.Contains(string(oldClaimResolution), `"journal_action":"retire"`) {
		t.Fatalf("old indeterminate claim was not retired: %s", oldClaimResolution)
	}
	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceA+"/jobs/next", tokenA, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	newClaim := readJSONText(t, job, "claim_id")
	var attempt int
	if err := json.Unmarshal(readJSONField(t, job, "attempt"), &attempt); err != nil ||
		readJSONText(t, job, "id") != jobID || newClaim == "" || newClaim == oldClaimA || attempt != 2 {
		t.Fatalf("retry did not issue a fresh claim generation: %s err=%v", next, err)
	}

	late := fmt.Sprintf(`{"claim_id":%q,"status":"succeeded","result":{"message":"late old result"}}`, oldClaimA)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceA+"/jobs/"+jobID+"/result",
		tokenA, late, http.StatusConflict)
	acceptance, _ := json.Marshal(map[string]any{
		"claim_id": newClaim, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceA+"/jobs/"+jobID+"/accept", tokenA, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": newClaim, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceA+"/jobs/"+jobID+"/result", tokenA, string(started), http.StatusOK)
	reportRetryTestJobResult(t, handler, deviceA, tokenA, jobID, newClaim, "succeeded")
	var jobStatus string
	if err := db.QueryRow("SELECT status FROM jobs WHERE id=?", jobID).Scan(&jobStatus); err != nil || jobStatus != "completed" {
		t.Fatalf("mixed-target Job did not complete after one targeted retry: status=%q err=%v", jobStatus, err)
	}
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.target.retry_authorized' AND target_id=?",
		jobID+"/"+deviceA).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("retry audit was not persisted: count=%d err=%v", auditCount, err)
	}

	performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/"+deviceA+"/retry",
		"admin-test-token",
		fmt.Sprintf(`{"expected_claim_id":%q,"reason":"Repeat request after successful retry.","confirm":true,"confirm_previous_execution_stopped":true}`, oldClaimA),
		http.StatusConflict)
}

func TestRetryIndeterminateTaskTargetResumesOnlyTheInterruptedStep(t *testing.T) {
	db, handler, deviceID, token, deploymentID := createTaskExecutionFixture(t, "continue_on_failure", "patch.scan")
	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	jobID, oldClaim := readJSONText(t, job, "id"), readJSONText(t, job, "claim_id")
	if jobID == "" || oldClaim == "" || readJSONText(t, job, "action") != "inventory.refresh" {
		t.Fatalf("first Task Question Job was not delivered: %s", next)
	}
	acceptance, _ := json.Marshal(map[string]any{
		"claim_id": oldClaim, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/accept", token, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": oldClaim, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(started), http.StatusOK)
	indeterminate, _ := json.Marshal(map[string]any{
		"claim_id": oldClaim, "status": "indeterminate",
		"error": "agent_interrupted_outcome_unknown",
		"result": map[string]any{"message": "Agent restarted during Task Question execution"},
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(indeterminate), http.StatusOK)

	var runStatus, runTargetStatus, stepStatus string
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&runTargetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1", runID, deviceID).Scan(&stepStatus); err != nil {
		t.Fatal(err)
	}
	if runStatus != "indeterminate" || runTargetStatus != "indeterminate" || stepStatus != "indeterminate" {
		t.Fatalf("Task did not record an indeterminate step: run=%q target=%q step=%q", runStatus, runTargetStatus, stepStatus)
	}

	raw := retryIndeterminateRequest(t, handler, jobID, deviceID, oldClaim, true)
	var retry struct {
		TaskRunID string `json:"task_run_id"`
		TaskStepNumber int `json:"task_step_number"`
		NextAttempt int `json:"next_attempt"`
	}
	if err := json.Unmarshal(raw, &retry); err != nil || retry.TaskRunID != runID || retry.TaskStepNumber != 1 || retry.NextAttempt != 2 {
		t.Fatalf("Task retry response=%s err=%v", raw, err)
	}
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&runTargetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1", runID, deviceID).Scan(&stepStatus); err != nil {
		t.Fatal(err)
	}
	var currentJob sql.NullString
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&currentJob); err != nil {
		t.Fatal(err)
	}
	if runStatus != "running" || runTargetStatus != "queued" || !currentJob.Valid || currentJob.String != jobID || stepStatus != "queued" {
		t.Fatalf("Task did not reopen only its interrupted step: run=%q target=%q current_job=%#v step=%q",
			runStatus, runTargetStatus, currentJob, stepStatus)
	}

	performQuestionInventoryRefreshResult(t, handler, deviceID, token, jobID, "succeeded", true)
	nextTaskJobID := performTaskActionResult(t, handler, deviceID, token, "patch.scan", "succeeded")
	if nextTaskJobID == jobID {
		t.Fatal("Task reused its Question Job as the later Action step")
	}
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&runTargetStatus); err != nil {
		t.Fatal(err)
	}
	if runStatus != "completed" || runTargetStatus != "completed" {
		t.Fatalf("Task did not complete after retrying the interrupted step: run=%q target=%q", runStatus, runTargetStatus)
	}
	var steps int
	if err := db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&steps); err != nil || steps != 2 {
		t.Fatalf("Task step history was duplicated or lost: steps=%d err=%v", steps, err)
	}
}

func TestRetryIndeterminateJobTargetRequiresStoppedConfirmationAndSafeAction(t *testing.T) {
	db, handler, deviceID, _, jobID, claimID := prepareIndeterminateRetryTarget(t, "inventory.refresh")
	body := fmt.Sprintf(`{"expected_claim_id":%q,"reason":"Operator reviewed the interruption.","confirm":true}`, claimID)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/"+deviceID+"/retry", "admin-test-token", body, http.StatusBadRequest)

	if _, err := db.Exec("UPDATE jobs SET action='device.reboot' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}
	unsafe := performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/"+deviceID+"/retry",
		"admin-test-token",
		fmt.Sprintf(`{"expected_claim_id":%q,"reason":"Administrator confirmed previous execution stopped.","confirm":true,"confirm_previous_execution_stopped":true}`, claimID),
		http.StatusConflict)
	if !json.Valid(unsafe) || !strings.Contains(string(unsafe), `"error":"retry_not_safe"`) {
		t.Fatalf("unsafe action retry was not blocked: %s", unsafe)
	}
	var targetStatus string
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&targetStatus); err != nil || targetStatus != "indeterminate" {
		t.Fatalf("unsafe retry changed target state: status=%q err=%v", targetStatus, err)
	}
}

func TestRetryIndeterminateJobTargetCannotOverrideForceCancel(t *testing.T) {
	db, handler, deviceID, _, jobID, claimID := prepareIndeterminateRetryTarget(t, "inventory.refresh")
	performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/force-cancel", "admin-test-token",
		`{"reason":"Stop this execution instead of attempting another run."}`, http.StatusAccepted)
	raw := performRequest(t, handler, http.MethodPost,
		"/api/v1/jobs/"+jobID+"/targets/"+deviceID+"/retry",
		"admin-test-token",
		fmt.Sprintf(`{"expected_claim_id":%q,"reason":"Administrator confirmed previous execution stopped.","confirm":true,"confirm_previous_execution_stopped":true}`, claimID),
		http.StatusConflict)
	if !strings.Contains(string(raw), `"error":"force_cancel_prevents_retry"`) {
		t.Fatalf("retry did not respect existing Force Cancel request: %s", raw)
	}
	var targetStatus string
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&targetStatus); err != nil || targetStatus != "indeterminate" {
		t.Fatalf("Force Cancel conflict changed target state: status=%q err=%v", targetStatus, err)
	}
}
