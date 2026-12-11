package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func readJSONField(t *testing.T, raw json.RawMessage, key string) json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	return fields[key]
}

func readJSONText(t *testing.T, raw json.RawMessage, key string) string {
	t.Helper()
	var value string
	if err := json.Unmarshal(readJSONField(t, raw, key), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func createTaskExecutionFixture(t *testing.T, failureMode, actionID string) (*sql.DB, http.Handler, string, string, string) {
	t.Helper()
	db := newDeviceTargetTestDB(t)
	deviceID, token := "task-run-device", "task-run-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	_, questionRevisionID := createDeploymentTestQuestion(t,
		securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"})))

	var actionRevisionID string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id=? AND revision_number=1", actionID).
		Scan(&actionRevisionID); err != nil {
		t.Fatalf("load %s Action revision: %v", actionID, err)
	}
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	taskBody := fmt.Sprintf(
		`{"name":"Task run fixture","description":"exercise Task execution","failure_mode":%q,"steps":[{"type":"question","question_revision_id":%q},{"type":"action","action_revision_id":%q}]}`,
		failureMode, questionRevisionID, actionRevisionID)
	taskRaw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", taskBody, http.StatusCreated)
	taskID := readJSONText(t, taskRaw, "task_id")
	if taskID == "" {
		t.Fatalf("create Task=%s", taskRaw)
	}
	groupID := insertTargetTestGroup(t, db, "Task execution group", "static")
	addTargetTestMembership(t, db, groupID, deviceID)
	deploymentBody := fmt.Sprintf(`{"revision_number":1,"device_ids":[%q],"group_ids":[%d]}`, deviceID, groupID)
	deploymentRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/tasks/"+taskID+"/deployments", "admin-test-token", deploymentBody, http.StatusCreated)
	deploymentID := readJSONText(t, deploymentRaw, "deployment_id")
	if deploymentID == "" {
		t.Fatalf("create Task Deployment=%s", deploymentRaw)
	}
	return db, handler, deviceID, token, deploymentID
}

func activateTaskExecutionFixture(t *testing.T, handler http.Handler, deploymentID string) string {
	t.Helper()
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusAccepted)
	id := readJSONText(t, raw, "task_run_id")
	if id == "" || readJSONText(t, raw, "status") != "running" {
		t.Fatalf("activate Task Deployment=%s", raw)
	}
	var count int
	if err := json.Unmarshal(readJSONField(t, raw, "target_count"), &count); err != nil || count != 1 {
		t.Fatalf("activation target count response=%s", raw)
	}
	return id
}

func performTaskActionResult(t *testing.T, handler http.Handler, deviceID, token, expectedAction, status string) string {
	t.Helper()
	nextRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	jobRaw := readJSONField(t, nextRaw, "job")
	if string(jobRaw) == "null" || len(jobRaw) == 0 {
		t.Fatalf("expected Task Action Job, got %s", nextRaw)
	}
	jobID := readJSONText(t, jobRaw, "id")
	action := readJSONText(t, jobRaw, "action")
	claimID := readJSONText(t, jobRaw, "claim_id")
	if action != expectedAction || len(claimID) != 36 {
		t.Fatalf("Task Action Job claim=%s action=%s", nextRaw, action)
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
	terminal, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": status,
		"result": map[string]any{"message": "Task Action complete"}})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(terminal), http.StatusOK)
	return jobID
}

func TestTaskDeploymentActivationRunsPinnedStepsThroughJobs(t *testing.T) {
	db, handler, deviceID, token, deploymentID := createTaskExecutionFixture(t, "stop_on_error", "patch.scan")
	runID := activateTaskExecutionFixture(t, handler, deploymentID)

	deploymentRaw := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID,
		"admin-test-token", "", http.StatusOK)
	deploymentView := readJSONField(t, deploymentRaw, "deployment")
	var executionStarted bool
	if err := json.Unmarshal(readJSONField(t, deploymentView, "execution_started"), &executionStarted); err != nil ||
		!executionStarted || readJSONText(t, deploymentView, "task_run_id") != runID {
		t.Fatalf("Deployment did not expose its active Task run: %s", deploymentRaw)
	}

	var firstJobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?",
		runID, deviceID).Scan(&firstJobID); err != nil || firstJobID == "" {
		t.Fatalf("read first Task Job=%q err=%v", firstJobID, err)
	}
	var firstAction string
	if err := db.QueryRow("SELECT action FROM jobs WHERE id=?", firstJobID).Scan(&firstAction); err != nil || firstAction != "inventory.refresh" {
		t.Fatalf("first Task step Job action=%q err=%v", firstAction, err)
	}
	var sourceCount, groupCount, dispatchCount int
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=?", firstJobID).Scan(&sourceCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_group_targets WHERE job_id=?", firstJobID).Scan(&groupCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM question_dispatches WHERE job_id=?", firstJobID).Scan(&dispatchCount); err != nil {
		t.Fatal(err)
	}
	if sourceCount != 2 || groupCount != 1 || dispatchCount != 1 {
		t.Fatalf("first Task Job source/group/Question dispatch counts=%d/%d/%d", sourceCount, groupCount, dispatchCount)
	}

	performQuestionInventoryRefreshResult(t, handler, deviceID, token, firstJobID, "succeeded", true)
	secondJobID := performTaskActionResult(t, handler, deviceID, token, "patch.scan", "succeeded")
	if secondJobID == firstJobID {
		t.Fatal("Task reused one Job for multiple steps")
	}
	var runStatus, targetStatus string
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if runStatus != "completed" || targetStatus != "completed" {
		t.Fatalf("Task final statuses run=%q target=%q", runStatus, targetStatus)
	}
	var stepCount int
	if err := db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&stepCount); err != nil || stepCount != 2 {
		t.Fatalf("Task step history count=%d err=%v", stepCount, err)
	}
	var commonStepCount int
	if err := db.QueryRow("SELECT count(*) FROM instruction_executions WHERE task_run_id=? AND device_id=?",
		runID, deviceID).Scan(&commonStepCount); err != nil || commonStepCount != 2 {
		t.Fatalf("Task common instruction step count=%d err=%v", commonStepCount, err)
	}
	commonRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?task_run_id="+runID+"&page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var common struct {
		Total int `json:"total"`
		Items []struct {
			SourceType string `json:"source_type"`
			TaskRunID string `json:"task_run_id"`
			TaskStepNumber int64 `json:"task_step_number"`
			RevisionNumber int64 `json:"source_revision_number"`
			JobID string `json:"job_id"`
			DeviceID string `json:"device_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(commonRaw, &common); err != nil || common.Total != 2 || len(common.Items) != 2 {
		t.Fatalf("Task common execution Results=%s err=%v", commonRaw, err)
	}
	stepsSeen := map[int64]string{}
	for _, item := range common.Items {
		if item.TaskRunID != runID || item.DeviceID != deviceID || item.JobID == "" || item.RevisionNumber != 1 {
			t.Fatalf("Task step execution context=%+v", item)
		}
		stepsSeen[item.TaskStepNumber] = item.SourceType
	}
	if stepsSeen[1] != "question" || stepsSeen[2] != "action" {
		t.Fatalf("Task common step sources=%v", stepsSeen)
	}
	detail := performRequest(t, handler, http.MethodGet, "/api/v1/task-runs/"+runID+"?page_size=10",
		"admin-test-token", "", http.StatusOK)
	taskRun := readJSONField(t, detail, "task_run")
	if readJSONText(t, taskRun, "status") != "completed" {
		t.Fatalf("Task run API status=%s", detail)
	}
	targets := readJSONField(t, detail, "targets")
	var targetItems []json.RawMessage
	if err := json.Unmarshal(targets, &targetItems); err != nil || len(targetItems) != 1 {
		t.Fatalf("Task run target detail=%s err=%v", detail, err)
	}
	steps := readJSONField(t, targetItems[0], "steps")
	var stepItems []json.RawMessage
	if err := json.Unmarshal(steps, &stepItems); err != nil || len(stepItems) != 2 {
		t.Fatalf("Task run step detail=%s err=%v", detail, err)
	}
	if readJSONText(t, stepItems[0], "status") != "succeeded" ||
		readJSONText(t, stepItems[0], "question_revision_id") == "" ||
		readJSONText(t, stepItems[0], "question_dispatch_id") == "" ||
		readJSONText(t, stepItems[1], "status") != "succeeded" ||
		readJSONText(t, stepItems[1], "action_revision_id") == "" {
		t.Fatalf("Task step history did not preserve revision pins/status: %s", detail)
	}
	sources := readJSONField(t, targetItems[0], "target_sources")
	var sourceItems []json.RawMessage
	if err := json.Unmarshal(sources, &sourceItems); err != nil || len(sourceItems) != 2 {
		t.Fatalf("Task run target provenance=%s err=%v", detail, err)
	}

	replay := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusOK)
	if readJSONText(t, replay, "task_run_id") != runID {
		t.Fatalf("idempotent activation=%s", replay)
	}
	var alreadyStarted bool
	if err := json.Unmarshal(readJSONField(t, replay, "already_started"), &alreadyStarted); err != nil || !alreadyStarted {
		t.Fatalf("activation replay was not identified: %s", replay)
	}
	if err := db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=?", runID).Scan(&stepCount); err != nil || stepCount != 2 {
		t.Fatalf("activation replay duplicated Task step history: count=%d err=%v", stepCount, err)
	}
}

func TestTaskFailureModesControlPerDeviceStepProgression(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
		wantSteps int
	}{
		{name:"stop_on_error",mode:"stop_on_error",wantSteps:1},
		{name:"continue_on_failure",mode:"continue_on_failure",wantSteps:2},
	} {
		t.Run(tc.name,func(t *testing.T){
			db,handler,deviceID,token,deploymentID:=createTaskExecutionFixture(t,tc.mode,"patch.scan")
			runID:=activateTaskExecutionFixture(t,handler,deploymentID)
			var firstJobID string
			if err:=db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?",runID,deviceID).Scan(&firstJobID);err!=nil{t.Fatal(err)}
			performQuestionInventoryRefreshResult(t,handler,deviceID,token,firstJobID,"failed",false)
			if tc.mode=="continue_on_failure" {
				performTaskActionResult(t,handler,deviceID,token,"patch.scan","succeeded")
			} else {
				next:=performRequest(t,handler,http.MethodGet,"/api/v1/devices/"+deviceID+"/jobs/next",token,"",http.StatusOK)
				if string(readJSONField(t,next,"job"))!="null"{t.Fatalf("stop_on_error dispatched a later step: %s",next)}
			}
			var stepCount int
			if err:=db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=?",runID).Scan(&stepCount);err!=nil{t.Fatal(err)}
			var runStatus,targetStatus string
			if err:=db.QueryRow("SELECT status FROM task_runs WHERE id=?",runID).Scan(&runStatus);err!=nil{t.Fatal(err)}
			if err:=db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?",runID,deviceID).Scan(&targetStatus);err!=nil{t.Fatal(err)}
			if stepCount!=tc.wantSteps||runStatus!="completed_with_errors"||targetStatus!="completed_with_errors"{
				t.Fatalf("failure mode=%s steps=%d run=%s target=%s",tc.mode,stepCount,runStatus,targetStatus)
			}
		})
	}
}

func TestTaskCreationRejectsMissingOrInvalidServiceControlPayload(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	var serviceRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='service.control' AND revision_number=1").Scan(&serviceRevision); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{"", `,"payload":{"service_name":"ssh","operation":"delete"}`,
		`,"payload":{"service_name":"ssh","operation":"restart","extra":"not-supported"}`} {
		body := fmt.Sprintf(`{"name":"Service operation","failure_mode":"stop_on_error","steps":[{"type":"action","action_revision_id":%q%s}]}`,
			serviceRevision, payload)
		raw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", body, http.StatusBadRequest)
		if readJSONText(t, raw, "error") != "task_step_payload_invalid" {
			t.Fatalf("invalid service.control payload error=%s", raw)
		}
	}
	var taskCount, runCount, jobCount int
	if err := db.QueryRow("SELECT count(*) FROM tasks").Scan(&taskCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM task_runs").Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if taskCount != 0 || runCount != 0 || jobCount != 0 {
		t.Fatalf("invalid Task payload created state: Tasks=%d TaskRuns=%d Jobs=%d", taskCount, runCount, jobCount)
	}

	var patchRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='patch.scan' AND revision_number=1").Scan(&patchRevision); err != nil {
		t.Fatal(err)
	}
	unsupported := fmt.Sprintf(`{"name":"Unexpected parameters","failure_mode":"stop_on_error","steps":[{"type":"action","action_revision_id":%q,"payload":{"package_manager":"apt"}}]}`, patchRevision)
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", unsupported, http.StatusBadRequest)
	if readJSONText(t, raw, "error") != "task_step_payload_invalid" {
		t.Fatalf("unsupported Action parameters were not rejected: %s", raw)
	}
}

func TestTaskServiceControlPayloadIsPinnedAndDispatched(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID, token = "task-service-device", "task-service-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	var serviceRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='service.control' AND revision_number=1").Scan(&serviceRevision); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"name":"Restart SSH","failure_mode":"stop_on_error","steps":[{"type":"action","action_revision_id":%q,"payload":{"service_name":"ssh","operation":"restart"}}]}`, serviceRevision)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", body, http.StatusCreated)
	taskID := readJSONText(t, created, "task_id")

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/tasks/"+taskID, "admin-test-token", "", http.StatusOK)
	var revisions []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, detail, "revisions"), &revisions); err != nil || len(revisions) != 1 {
		t.Fatalf("Task detail=%s err=%v", detail, err)
	}
	var steps []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, revisions[0], "steps"), &steps); err != nil || len(steps) != 1 {
		t.Fatalf("Task revision steps=%s err=%v", detail, err)
	}
	payload := readJSONField(t, steps[0], "payload")
	if readJSONText(t, payload, "service_name") != "ssh" || readJSONText(t, payload, "operation") != "restart" {
		t.Fatalf("Task revision did not preserve typed Action payload: %s", detail)
	}

	revisionTwo := performRequest(t, handler, http.MethodPost, "/api/v1/tasks/"+taskID+"/revisions", "admin-test-token",
		fmt.Sprintf(`{"failure_mode":"stop_on_error","steps":[{"type":"action","action_revision_id":%q,"payload":{"service_name":"ssh","operation":"stop"}}]}`, serviceRevision),
		http.StatusCreated)
	var revisionNumber int64
	if err := json.Unmarshal(readJSONField(t, revisionTwo, "revision_number"), &revisionNumber); err != nil || revisionNumber != 2 {
		t.Fatalf("Task revision 2 response=%s err=%v", revisionTwo, err)
	}
	detail = performRequest(t, handler, http.MethodGet, "/api/v1/tasks/"+taskID, "admin-test-token", "", http.StatusOK)
	if err := json.Unmarshal(readJSONField(t, detail, "revisions"), &revisions); err != nil || len(revisions) != 2 {
		t.Fatalf("Task revision history=%s err=%v", detail, err)
	}
	var firstRevisionSteps, secondRevisionSteps []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, revisions[0], "steps"), &firstRevisionSteps); err != nil || len(firstRevisionSteps) != 1 {
		t.Fatalf("Task revision 1 steps=%s err=%v", detail, err)
	}
	if err := json.Unmarshal(readJSONField(t, revisions[1], "steps"), &secondRevisionSteps); err != nil || len(secondRevisionSteps) != 1 {
		t.Fatalf("Task revision 2 steps=%s err=%v", detail, err)
	}
	if readJSONText(t, readJSONField(t, firstRevisionSteps[0], "payload"), "operation") != "restart" ||
		readJSONText(t, readJSONField(t, secondRevisionSteps[0], "payload"), "operation") != "stop" {
		t.Fatalf("Task Action payload revision history mutated: %s", detail)
	}

	plan := performRequest(t, handler, http.MethodPost, "/api/v1/tasks/"+taskID+"/deployments", "admin-test-token",
		`{"revision_number":1,"device_ids":["task-service-device"]}`, http.StatusCreated)
	deploymentID := readJSONText(t, plan, "deployment_id")
	activated := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusAccepted)
	runID := readJSONText(t, activated, "task_run_id")
	if runID == "" {
		t.Fatalf("Task activation response=%s", activated)
	}
	var jobID, action, storedPayload string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?", runID, deviceID).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT action,payload FROM jobs WHERE id=?", jobID).Scan(&action, &storedPayload); err != nil {
		t.Fatal(err)
	}
	if action != "service.control" || readJSONText(t, json.RawMessage(storedPayload), "service_name") != "ssh" ||
		readJSONText(t, json.RawMessage(storedPayload), "operation") != "restart" {
		t.Fatalf("Task Job payload action=%s payload=%s", action, storedPayload)
	}

	runDetail := performRequest(t, handler, http.MethodGet, "/api/v1/task-runs/"+runID, "admin-test-token", "", http.StatusOK)
	var targets []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, runDetail, "targets"), &targets); err != nil || len(targets) != 1 {
		t.Fatalf("Task run detail=%s err=%v", runDetail, err)
	}
	var runSteps []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, targets[0], "steps"), &runSteps); err != nil || len(runSteps) != 1 {
		t.Fatalf("Task run step detail=%s err=%v", runDetail, err)
	}
	runStepPayload := readJSONField(t, runSteps[0], "payload")
	if readJSONText(t, runStepPayload, "service_name") != "ssh" ||
		readJSONText(t, runStepPayload, "operation") != "restart" {
		t.Fatalf("Task run did not preserve the deployment-pinned payload: %s", runDetail)
	}

	next := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	deliveredPayload := readJSONField(t, job, "payload")
	if readJSONText(t, job, "action") != "service.control" ||
		readJSONText(t, deliveredPayload, "service_name") != "ssh" ||
		readJSONText(t, deliveredPayload, "operation") != "restart" {
		t.Fatalf("Agent delivery did not receive pinned Task payload: %s", next)
	}
}

func TestTaskExecutionSchemaVersionAndRepeatableUpgrade(t *testing.T) {
	db:=newDeviceTargetTestDB(t)
	if err:=migrate(t.Context(),db);err!=nil{t.Fatalf("repeat schema migration: %v",err)}
	var version int
	if err:=db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version);err!=nil||version<33{
		t.Fatalf("schema version=%d err=%v",version,err)
	}
	var actionPayloadColumn int
	columnRows, err := db.Query("PRAGMA table_info(task_revision_steps)")
	if err != nil {
		t.Fatal(err)
	}
	for columnRows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := columnRows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = columnRows.Close()
			t.Fatal(err)
		}
		if name == "action_payload_json" && notNull == 1 && defaultValue.Valid && defaultValue.String == "'{}'" {
			actionPayloadColumn++
		}
	}
	if err := columnRows.Close(); err != nil {
		t.Fatal(err)
	}
	if actionPayloadColumn != 1 {
		t.Fatalf("Task Action payload column count=%d", actionPayloadColumn)
	}
	for _,table:=range []string{"task_runs","task_run_targets","task_run_steps"}{
		var count int
		if err:=db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?",table).Scan(&count);err!=nil||count!=1{
			t.Fatalf("table %s count=%d err=%v",table,count,err)
		}
	}

	// Simulate a v32 database and confirm the v33 additive upgrade restores
	// the new column with the safe empty-object default.
	if _, err := db.Exec("ALTER TABLE task_revision_steps DROP COLUMN action_payload_json"); err != nil {
		t.Fatalf("simulate pre-v33 Task schema: %v", err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version=33"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("upgrade existing Task schema to v33: %v", err)
	}
	var migratedColumn int
	columnRows, err = db.Query("PRAGMA table_info(task_revision_steps)")
	if err != nil {
		t.Fatal(err)
	}
	for columnRows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := columnRows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = columnRows.Close()
			t.Fatal(err)
		}
		if name == "action_payload_json" && notNull == 1 && defaultValue.Valid && defaultValue.String == "'{}'" {
			migratedColumn++
		}
	}
	if err := columnRows.Close(); err != nil {
		t.Fatal(err)
	}
	if migratedColumn != 1 {
		t.Fatalf("v33 additive upgrade column count=%d", migratedColumn)
	}
}


func TestTaskExecutionHonorsFailureModeWhenUnacceptedStepExpires(t *testing.T) {
	for _, tc := range []struct {
		name              string
		mode              string
		wantStepCount     int
		wantRunStatus     string
		wantNextJobAction string
	}{
		{name: "stop_on_error", mode: "stop_on_error", wantStepCount: 1, wantRunStatus: "completed_with_errors"},
		{name: "continue_on_failure", mode: "continue_on_failure", wantStepCount: 2, wantRunStatus: "running", wantNextJobAction: "patch.scan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, handler, deviceID, token, deploymentID := createTaskExecutionFixture(t, tc.mode, "patch.scan")
			runID := activateTaskExecutionFixture(t, handler, deploymentID)
			var firstJobID string
			if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?",
				runID, deviceID).Scan(&firstJobID); err != nil {
				t.Fatal(err)
			}
			const claimID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
			expiredAt := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
			if _, err := db.Exec(`UPDATE job_targets SET status='received',claim_id=?,attempt_count=1,
				delivery_expires_at=? WHERE job_id=? AND device_id=?`, claimID, expiredAt, firstJobID, deviceID); err != nil {
				t.Fatal(err)
			}

			next := performRequest(t, handler, http.MethodGet,
				"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
			nextJob := readJSONField(t, next, "job")
			if tc.wantNextJobAction == "" {
				if string(nextJob) != "null" {
					t.Fatalf("stop_on_error reissued work after delivery expiry: %s", next)
				}
			} else {
				if string(nextJob) == "null" || readJSONText(t, nextJob, "action") != tc.wantNextJobAction {
					t.Fatalf("continue_on_failure did not dispatch the next Task step: %s", next)
				}
			}

			var targetStatus, runStatus, firstStepStatus string
			if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?",
				runID, deviceID).Scan(&targetStatus); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1",
				runID, deviceID).Scan(&firstStepStatus); err != nil {
				t.Fatal(err)
			}
			var stepCount int
			if err := db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=?", runID).Scan(&stepCount); err != nil {
				t.Fatal(err)
			}
			if stepCount != tc.wantStepCount || runStatus != tc.wantRunStatus || firstStepStatus != "expired" {
				t.Fatalf("expiry progression: step_count=%d run=%s target=%s first_step=%s",
					stepCount, runStatus, targetStatus, firstStepStatus)
			}
			if tc.mode == "stop_on_error" && targetStatus != "completed_with_errors" {
				t.Fatalf("stop_on_error target status=%s", targetStatus)
			}
			if tc.mode == "continue_on_failure" && targetStatus != "queued" {
				t.Fatalf("continue_on_failure target status=%s", targetStatus)
			}
		})
	}
}


func TestTaskExecutionTerminatesWhenAdministratorMarksJobIndeterminate(t *testing.T) {
	db, handler, deviceID, token, deploymentID := createTaskExecutionFixture(t, "continue_on_failure", "patch.scan")
	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	job := readJSONField(t, next, "job")
	jobID := readJSONText(t, job, "id")
	claimID := readJSONText(t, job, "claim_id")
	if jobID == "" || claimID == "" {
		t.Fatalf("Task step Job was not claimed: %s", next)
	}
	accepted, _ := json.Marshal(map[string]any{
		"claim_id": claimID, "acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/accept", token, string(accepted), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": claimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", token, string(started), http.StatusOK)
	if _, err := db.Exec("UPDATE job_targets SET updated_at=datetime('now','-5 minutes') WHERE job_id=? AND device_id=?",
		jobID, deviceID); err != nil {
		t.Fatal(err)
	}

	alertHandler := securityHeaders(legacyAgentJobTestRoutes(&Server{
		db: db, testAdminToken: "admin-test-token", jobStaleAfter: time.Minute,
	}))
	alertID, alertClaimID, _ := requestJobAlertQueue(t, alertHandler)
	if alertClaimID != claimID {
		t.Fatalf("stale Job alert claim=%q, want %q", alertClaimID, claimID)
	}
	body := fmt.Sprintf(`{"decision":"mark_indeterminate","expected_claim_id":%q,"reason":"Execution could not be verified.","confirm":true}`, claimID)
	performRequest(t, alertHandler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID, 10)+"/resolve",
		"admin-test-token", body, http.StatusOK)

	var runStatus, targetStatus, stepStatus string
	if err := db.QueryRow("SELECT status FROM task_runs WHERE id=?", runID).Scan(&runStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_targets WHERE run_id=? AND device_id=?",
		runID, deviceID).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM task_run_steps WHERE run_id=? AND device_id=? AND step_number=1",
		runID, deviceID).Scan(&stepStatus); err != nil {
		t.Fatal(err)
	}
	if runStatus != "indeterminate" || targetStatus != "indeterminate" || stepStatus != "indeterminate" {
		t.Fatalf("administrator decision did not terminate Task state: run=%s target=%s step=%s",
			runStatus, targetStatus, stepStatus)
	}
	next = performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	if string(readJSONField(t, next, "job")) != "null" {
		t.Fatalf("Task dispatched another step after indeterminate resolution: %s", next)
	}
	var stepCount int
	if err := db.QueryRow("SELECT count(*) FROM task_run_steps WHERE run_id=?", runID).Scan(&stepCount); err != nil || stepCount != 1 {
		t.Fatalf("indeterminate Task created later steps: count=%d err=%v", stepCount, err)
	}
}


func TestTaskDeploymentPlannedBeforeDeviceMergeActivatesCanonicalTarget(t *testing.T) {
	db, handler, sourceID, _, deploymentID := createTaskExecutionFixture(t, "stop_on_error", "inventory.refresh")
	defer db.Close()
	const canonicalID = "task-merge-canonical"
	insertTargetTestDevice(t, db, canonicalID, "approved", "")
	setTargetTestOSFamily(t, db, canonicalID, "linux")
	mergeBody, err := json.Marshal(map[string]string{"canonical_device_id": canonicalID})
	if err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+sourceID+"/merge",
		"admin-test-token", string(mergeBody), http.StatusOK)

	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	var taskDevice, currentJobID string
	if err := db.QueryRow("SELECT device_id,current_job_id FROM task_run_targets WHERE run_id=?", runID).
		Scan(&taskDevice, &currentJobID); err != nil {
		t.Fatal(err)
	}
	if taskDevice != canonicalID || currentJobID == "" {
		t.Fatalf("Task run target identity/job=%q/%q, want canonical device and an active Job", taskDevice, currentJobID)
	}
	var jobTargetCount int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id=?", currentJobID, canonicalID).Scan(&jobTargetCount); err != nil || jobTargetCount != 1 {
		t.Fatalf("Task step Job target did not canonicalize: count=%d err=%v", jobTargetCount, err)
	}
	var sourceCount int
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id=? AND source_type='group'",
		currentJobID, canonicalID).Scan(&sourceCount); err != nil || sourceCount != 1 {
		t.Fatalf("Task step group provenance was not mapped to canonical identity: count=%d err=%v", sourceCount, err)
	}
	var originalSnapshot int
	if err := db.QueryRow("SELECT count(*) FROM deployment_targets WHERE deployment_id=? AND device_id=?", deploymentID, sourceID).Scan(&originalSnapshot); err != nil || originalSnapshot != 1 {
		t.Fatalf("Task Deployment snapshot was rewritten by merge: count=%d err=%v", originalSnapshot, err)
	}
}


func TestDeploymentRecoveryRetainsTaskStepHistoryAfterCompletedDeviceMerge(t *testing.T) {
	db, handler, sourceID, token, deploymentID := createTaskExecutionFixture(t, "stop_on_error", "inventory.refresh")
	canonicalID := "task-recovery-canonical"
	insertTargetTestDevice(t, db, canonicalID, "approved", "")
	setTargetTestOSFamily(t, db, canonicalID, "linux")

	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	var firstJobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?", runID, sourceID).
		Scan(&firstJobID); err != nil || firstJobID == "" {
		t.Fatalf("read first Task step Job=%q err=%v", firstJobID, err)
	}
	performQuestionInventoryRefreshResult(t, handler, sourceID, token, firstJobID, "succeeded", true)
	var secondJobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?", runID, sourceID).
		Scan(&secondJobID); err != nil || secondJobID == "" || secondJobID == firstJobID {
		t.Fatalf("read second Task step Job=%q err=%v", secondJobID, err)
	}
	if got := performTaskActionResult(t, handler, sourceID, token, "inventory.refresh", "succeeded"); got != secondJobID {
		t.Fatalf("completed Task step Job=%q, want %q", got, secondJobID)
	}

	recoveryMergeBody, err := json.Marshal(map[string]string{"canonical_device_id": canonicalID})
	if err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+sourceID+"/merge",
		"admin-test-token", string(recoveryMergeBody), http.StatusOK)
	var commonExecutions int
	if err := db.QueryRow("SELECT count(*) FROM instruction_executions WHERE task_run_id=?", runID).
		Scan(&commonExecutions); err != nil || commonExecutions != 2 {
		t.Fatalf("device merge removed immutable common execution history: count=%d err=%v", commonExecutions, err)
	}
	commonRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?task_run_id="+runID+"&page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var commonItems []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, commonRaw, "items"), &commonItems); err != nil || len(commonItems) != 2 {
		t.Fatalf("common execution history after merge=%s err=%v", commonRaw, err)
	}
	for _, item := range commonItems {
		if readJSONText(t, item, "device_id") != sourceID ||
			readJSONText(t, item, "canonical_device_id") != canonicalID {
			t.Fatalf("common execution merge identities=%s", item)
		}
	}
	recovery := performRequest(t, handler, http.MethodGet,
		"/api/v1/deployments/"+deploymentID+"/recovery", "admin-test-token", "", http.StatusOK)
	var report struct {
		Recovery struct {
			Status string `json:"status"`
			PlanTargetCount int `json:"plan_target_count"`
		} `json:"recovery"`
		Targets []struct {
			DeviceID string `json:"device_id"`
			StepNumber int `json:"task_step_number"`
			StepStatus string `json:"task_step_status"`
		} `json:"targets"`
		PlanTargets []struct {
			DeviceID string `json:"device_id"`
			CanonicalDeviceID string `json:"canonical_device_id"`
			Merged bool `json:"merged"`
			RecoveryAction string `json:"recovery_action"`
			StepHistory []struct {
				StepNumber int `json:"step_number"`
				Status string `json:"status"`
				JobID string `json:"job_id"`
			} `json:"step_history"`
		} `json:"plan_targets"`
	}
	if err := json.Unmarshal(recovery, &report); err != nil || report.Recovery.Status != "completed" ||
		report.Recovery.PlanTargetCount != 1 || len(report.PlanTargets) != 1 ||
		len(report.Targets) != 2 {
		t.Fatalf("merged Task recovery=%s err=%v", recovery, err)
	}
	planTarget := report.PlanTargets[0]
	if planTarget.DeviceID != sourceID || planTarget.CanonicalDeviceID != canonicalID ||
		!planTarget.Merged || planTarget.RecoveryAction != "completed" || len(planTarget.StepHistory) != 2 {
		t.Fatalf("merged Task plan target lost original/canonical context or steps: %+v", planTarget)
	}
	if planTarget.StepHistory[0].StepNumber != 1 || planTarget.StepHistory[0].Status != "succeeded" ||
		planTarget.StepHistory[0].JobID != firstJobID ||
		planTarget.StepHistory[1].StepNumber != 2 || planTarget.StepHistory[1].Status != "succeeded" ||
		planTarget.StepHistory[1].JobID != secondJobID {
		t.Fatalf("merged Task step history=%+v", planTarget.StepHistory)
	}
	for _, target := range report.Targets {
		if target.DeviceID != canonicalID || target.StepNumber < 1 || target.StepStatus != "succeeded" {
			t.Fatalf("merged execution target lost Task-step link: %+v", target)
		}
	}
}
