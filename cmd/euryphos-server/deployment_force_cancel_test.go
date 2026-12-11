package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeploymentForceCancelWaitsForAgentConfirmationAndIsIdempotent(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID, token = "deployment-cancel-device", "deployment-cancel-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id=?",
		time.Now().UTC().Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	var actionRevisionID string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='patch.scan' AND revision_number=1").
		Scan(&actionRevisionID); err != nil {
		t.Fatal(err)
	}
	planned := performRequest(t, handler, http.MethodPost, "/api/v1/actions/patch.scan/deployments",
		"admin-test-token", fmt.Sprintf("{\"revision_number\":1,\"device_ids\":[%q]}", deviceID), http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	activated := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", "{}", http.StatusAccepted)
	jobID := readJSONText(t, activated, "job_id")
	if jobID == "" {
		t.Fatalf("Action Deployment activation=%s", activated)
	}

	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	claimID := readJSONText(t, job, "claim_id")
	if readJSONText(t, job, "id") != jobID || claimID == "" {
		t.Fatalf("Agent did not claim Action Deployment Job: %s", next)
	}
	acceptance, _ := json.Marshal(map[string]any{
		"claim_id": claimID, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/accept", token, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(started), http.StatusOK)

	cancelBody := `{"reason":"Operator requested Deployment cancellation during maintenance."}`
	requested := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/cancel", "admin-test-token", cancelBody, http.StatusAccepted)
	var result struct {
		DeploymentID string `json:"deployment_id"`
		Status       string `json:"status"`
		JobCount     int    `json:"job_count"`
		Requests     []struct {
			RequestID string `json:"request_id"`
			JobID     string `json:"job_id"`
			Status    string `json:"status"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(requested, &result); err != nil || result.DeploymentID != deploymentID ||
		result.Status != "cancellation_requested" || result.JobCount != 1 || len(result.Requests) != 1 ||
		result.Requests[0].JobID != jobID || result.Requests[0].RequestID == "" ||
		result.Requests[0].Status != "requested" {
		t.Fatalf("Deployment cancellation response=%s err=%v", requested, err)
	}
	requestID := result.Requests[0].RequestID
	var jobTargetStatus, forceTargetStatus, forceRequestStatus string
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&jobTargetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?", requestID, deviceID).Scan(&forceTargetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM job_force_cancel_requests WHERE id=?", requestID).Scan(&forceRequestStatus); err != nil {
		t.Fatal(err)
	}
	if jobTargetStatus != "running" || forceTargetStatus != "requested" || forceRequestStatus != "requested" {
		t.Fatalf("cancel request prematurely stopped Job: job=%s force_target=%s request=%s",
			jobTargetStatus, forceTargetStatus, forceRequestStatus)
	}

	var messageID, payload string
	if err := db.QueryRow("SELECT message_id,payload_json FROM nats_message_outbox WHERE job_id=? AND device_id=? AND message_type=?",
		jobID, deviceID, natsJobForceCancelType).Scan(&messageID, &payload); err != nil {
		t.Fatal(err)
	}
	if readJSONText(t, json.RawMessage(payload), "request_id") != requestID ||
		readJSONText(t, json.RawMessage(payload), "job_id") != jobID ||
		readJSONText(t, json.RawMessage(payload), "device_id") != deviceID ||
		readJSONText(t, json.RawMessage(payload), "claim_id") != claimID ||
		readJSONText(t, json.RawMessage(payload), "message_id") != messageID {
		t.Fatalf("invalid persisted Force Cancel outbox message: %s", payload)
	}

	var forceOutboxStatus string
	if err := db.QueryRow("SELECT status FROM nats_message_outbox WHERE message_id=?", messageID).Scan(&forceOutboxStatus); err != nil {
		t.Fatal(err)
	}
	if forceOutboxStatus != "pending" {
		t.Fatalf("Force Cancel control outbox status before Agent result ACK=%q, want pending", forceOutboxStatus)
	}

	replayed := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/cancel", "admin-test-token", cancelBody, http.StatusOK)
	var replay struct {
		AlreadyRequested bool `json:"already_requested"`
		Requests []struct {
			RequestID string `json:"request_id"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(replayed, &replay); err != nil || !replay.AlreadyRequested ||
		len(replay.Requests) != 1 || replay.Requests[0].RequestID != requestID {
		t.Fatalf("Deployment cancel replay=%s err=%v", replayed, err)
	}

	stopped := natsJobForceCancelResultMessage{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobForceCancelResultType,
		MessageID: messageID, RequestID: requestID, JobID: jobID, ClaimID: claimID,
		DeviceID: deviceID, Outcome: "stopped", Detail: "Agent confirmed process termination.",
		ReportedAt: time.Now().UTC(),
	}
	confirmationRequest := httptest.NewRequest(http.MethodPost, "/internal/force-cancel-result", nil)
	confirmationRequest.SetPathValue("id", deviceID)
	confirmationRequest.SetPathValue("job", jobID)
	confirmationStatus, err := (&Server{db: db}).recordJobForceCancelResult(context.Background(), confirmationRequest, stopped)
	if err != nil || confirmationStatus != "completed" {
		t.Fatalf("Force Cancel request status after Agent confirmation=%q err=%v", confirmationStatus, err)
	}
	if err := db.QueryRow("SELECT status FROM nats_message_outbox WHERE message_id=?", messageID).Scan(&forceOutboxStatus); err != nil {
		t.Fatal(err)
	}
	if forceOutboxStatus != "acknowledged" {
		t.Fatalf("Force Cancel control outbox status after Agent result ACK=%q, want acknowledged", forceOutboxStatus)
	}
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&jobTargetStatus); err != nil {
		t.Fatal(err)
	}
	if jobTargetStatus != "cancelled" {
		t.Fatalf("Agent-confirmed cancellation status=%q, want cancelled", jobTargetStatus)
	}
	deploymentDetail := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID, "admin-test-token", "", http.StatusOK)
	deployment := readJSONField(t, deploymentDetail, "deployment")
	if readJSONText(t, deployment, "job_status") != "completed_with_errors" {
		t.Fatalf("Deployment did not expose cancelled Job terminal state: %s", deploymentDetail)
	}
}

func TestTaskDeploymentCancellationFansOutToActiveStepJobs(t *testing.T) {
	db, handler, deviceID, token, deploymentID := createTaskExecutionFixture(t, "continue_on_failure", "patch.scan")
	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	var jobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?",
		runID, deviceID).Scan(&jobID); err != nil || jobID == "" {
		t.Fatalf("current Task Job=%q err=%v", jobID, err)
	}
	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	claimID := readJSONText(t, job, "claim_id")
	acceptance, _ := json.Marshal(map[string]any{
		"claim_id": claimID, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/accept", token, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(started), http.StatusOK)

	raw := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/cancel", "admin-test-token",
		`{"reason":"Stop this Task run."}`, http.StatusAccepted)
	var response struct {
		Requests []struct {
			JobID string `json:"job_id"`
		} `json:"requests"`
	}
	if err := json.Unmarshal(raw, &response); err != nil || len(response.Requests) != 1 ||
		response.Requests[0].JobID != jobID {
		t.Fatalf("Task Deployment cancellation=%s err=%v", raw, err)
	}
	var taskStatus, targetStatus, stepStatus string
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&taskStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1",
		runID, deviceID).Scan(&stepStatus); err != nil {
		t.Fatal(err)
	}
	if taskStatus != "running" || targetStatus != "running" || stepStatus != "running" {
		t.Fatalf("Task was marked cancelled before Agent confirmation: run=%s target=%s step=%s",
			taskStatus, targetStatus, stepStatus)
	}

	var requestID, messageID string
	if err := db.QueryRow("SELECT request_id,message_id FROM job_force_cancel_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&requestID, &messageID); err != nil {
		t.Fatal(err)
	}
	result := natsJobForceCancelResultMessage{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobForceCancelResultType,
		MessageID: messageID, RequestID: requestID, JobID: jobID, ClaimID: claimID,
		DeviceID: deviceID, Outcome: "stopped", Detail: "Agent confirmed the Task step stopped.",
		ReportedAt: time.Now().UTC(),
	}
	confirmationRequest := httptest.NewRequest(http.MethodPost, "/internal/force-cancel-result", nil)
	confirmationRequest.SetPathValue("id", deviceID)
	confirmationRequest.SetPathValue("job", jobID)
	confirmationStatus, err := (&Server{db: db}).recordJobForceCancelResult(context.Background(), confirmationRequest, result)
	if err != nil || confirmationStatus != "completed" {
		t.Fatalf("Task Force Cancel request status after Agent confirmation=%q err=%v", confirmationStatus, err)
	}
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&taskStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1",
		runID, deviceID).Scan(&stepStatus); err != nil {
		t.Fatal(err)
	}
	if taskStatus != "cancelled" || targetStatus != "cancelled" || stepStatus != "cancelled" {
		t.Fatalf("Agent-confirmed Task cancellation not propagated: run=%s target=%s step=%s",
			taskStatus, targetStatus, stepStatus)
	}
}


func TestQuestionDeploymentCancellationWaitsForAgentConfirmation(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID, token = "question-cancel-device", "question-cancel-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id=?",
		time.Now().UTC().Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, _ := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"inventory","fields":["hostname"]}`)
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/deployments", "admin-test-token",
		fmt.Sprintf(`{"revision_number":1,"device_ids":[%q]}`, deviceID), http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	activated := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", `{}`, http.StatusAccepted)
	jobID := readJSONText(t, activated, "job_id")
	if jobID == "" {
		t.Fatalf("Question Deployment activation=%s", activated)
	}

	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	claimID := readJSONText(t, job, "claim_id")
	if readJSONText(t, job, "id") != jobID || claimID == "" {
		t.Fatalf("Agent did not claim Question Deployment Job: %s", next)
	}
	acceptance, _ := json.Marshal(map[string]any{
		"claim_id": claimID, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/accept", token, string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(started), http.StatusOK)

	cancelled := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/cancel", "admin-test-token",
		`{"reason":"Stop the Question run."}`, http.StatusAccepted)
	var cancellation struct {
		Status   string `json:"status"`
		JobCount int    `json:"job_count"`
	}
	if err := json.Unmarshal(cancelled, &cancellation); err != nil ||
		cancellation.Status != "cancellation_requested" || cancellation.JobCount != 1 {
		t.Fatalf("Question Deployment cancellation=%s err=%v", cancelled, err)
	}

	var requestID, messageID, targetStatus, jobStatus string
	if err := db.QueryRow(`SELECT request_id,message_id,status FROM job_force_cancel_targets
		WHERE job_id=? AND device_id=?`, jobID, deviceID).Scan(&requestID, &messageID, &targetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&jobStatus); err != nil {
		t.Fatal(err)
	}
	if requestID == "" || messageID == "" || targetStatus != "requested" || jobStatus != "running" {
		t.Fatalf("Question cancellation changed state before Agent confirmation: request=%q message=%q target=%q job=%q",
			requestID, messageID, targetStatus, jobStatus)
	}

	stopped := natsJobForceCancelResultMessage{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobForceCancelResultType,
		MessageID: messageID, RequestID: requestID, JobID: jobID, ClaimID: claimID,
		DeviceID: deviceID, Outcome: "stopped", Detail: "Agent confirmed the Question Job stopped.",
		ReportedAt: time.Now().UTC(),
	}
	resultBody, err := json.Marshal(stopped)
	if err != nil {
		t.Fatal(err)
	}
	confirmed := performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/force-cancel-result",
		token, string(resultBody), http.StatusOK)
	if readJSONText(t, confirmed, "status") != "completed" {
		t.Fatalf("Question Force Cancel confirmation=%s", confirmed)
	}
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&jobStatus); err != nil || jobStatus != "cancelled" {
		t.Fatalf("Question Job target status=%q err=%v", jobStatus, err)
	}
	detail := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID, "admin-test-token", "", http.StatusOK)
	deployment := readJSONField(t, detail, "deployment")
	if readJSONText(t, deployment, "job_status") != "completed_with_errors" {
		t.Fatalf("Question Deployment did not expose confirmed cancellation: %s", detail)
	}
}

func TestDeploymentCancellationRejectsPlanWithoutExecutionJobs(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID = "planned-cancel-device"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/patch.scan/deployments", "admin-test-token",
		fmt.Sprintf(`{"revision_number":1,"device_ids":[%q]}`, deviceID), http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/cancel", "admin-test-token",
		`{"reason":"Cancel before activation."}`, http.StatusConflict)
	var requests int
	if err := db.QueryRow("SELECT count(*) FROM job_force_cancel_requests").Scan(&requests); err != nil {
		t.Fatal(err)
	}
	if requests != 0 {
		t.Fatalf("planned Deployment cancellation created %d Force Cancel requests", requests)
	}
}
