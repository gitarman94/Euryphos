package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"net/http"
	"testing"
)

func TestQuestionDeploymentActivationUsesPinnedInventoryDispatch(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID, token = "question-deployment-device", "question-deployment-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	groupID := insertTargetTestGroup(t, db, "Question Deployment Fleet", "static")
	addTargetTestMembership(t, db, groupID, deviceID)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))

	questionID, questionRevisionID := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"inventory","fields":["hostname","manufacturer","free_bytes"]}`)
	requestBody := fmt.Sprintf(`{"revision_number":1,"device_ids":[%q],"group_ids":[%d]}`, deviceID, groupID)
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/deployments", "admin-test-token", requestBody, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	if deploymentID == "" || readJSONText(t, planned, "status") != "planned" {
		t.Fatalf("Question Deployment plan=%s", planned)
	}

	activated := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusAccepted)
	dispatchID, jobID := readJSONText(t, activated, "question_dispatch_id"), readJSONText(t, activated, "job_id")
	var alreadyStarted bool
	if err := json.Unmarshal(readJSONField(t, activated, "already_started"), &alreadyStarted); err != nil {
		t.Fatalf("Question Deployment activation response=%s err=%v", activated, err)
	}
	if dispatchID == "" || jobID == "" || alreadyStarted ||
		readJSONText(t, activated, "question_id") != questionID ||
		readJSONText(t, activated, "question_revision_id") != questionRevisionID ||
		readJSONText(t, activated, "job_status") != "queued" {
		t.Fatalf("Question Deployment activation=%s", activated)
	}
	var targetCount, sourceCount, groupCount, outboxCount int
	for _, item := range []struct {
		query string
		dst   *int
	}{
		{"SELECT count(*) FROM job_targets WHERE job_id=?", &targetCount},
		{"SELECT count(*) FROM job_target_sources WHERE job_id=?", &sourceCount},
		{"SELECT count(*) FROM job_group_targets WHERE job_id=?", &groupCount},
		{"SELECT count(*) FROM nats_message_outbox WHERE job_id=?", &outboxCount},
	} {
		if err := db.QueryRow(item.query, jobID).Scan(item.dst); err != nil {
			t.Fatal(err)
		}
	}
	if targetCount != 1 || sourceCount != 2 || groupCount != 1 || outboxCount != 1 {
		t.Fatalf("Question Job target/provenance/outbox counts=%d/%d/%d/%d", targetCount, sourceCount, groupCount, outboxCount)
	}
	var commonExecutionCount int
	if err := db.QueryRow(`SELECT count(*) FROM instruction_executions
		WHERE source_type='question' AND source_id=? AND source_revision_id=?
			AND deployment_id=? AND job_id=? AND device_id=?`,
		questionID, questionRevisionID, deploymentID, jobID, deviceID).Scan(&commonExecutionCount); err != nil || commonExecutionCount != 1 {
		t.Fatalf("Question Deployment common execution count=%d err=%v", commonExecutionCount, err)
	}
	var commonResults []json.RawMessage
	commonRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?deployment_id="+deploymentID,
		"admin-test-token", "", http.StatusOK)
	if err := json.Unmarshal(readJSONField(t, commonRaw, "items"), &commonResults); err != nil ||
		len(commonResults) != 1 || readJSONText(t, commonResults[0], "source_type") != "question" {
		t.Fatalf("Question Deployment common Results=%s err=%v", commonRaw, err)
	}
	var storedQuestionID, storedRevisionID, storedActionRevisionID, fieldsJSON string
	var storedRevisionNumber int64
	if err := db.QueryRow(`SELECT question_id,question_revision_id,revision_number,refresh_action_revision_id,fields_json
		FROM question_dispatches WHERE id=?`, dispatchID).Scan(
		&storedQuestionID, &storedRevisionID, &storedRevisionNumber, &storedActionRevisionID, &fieldsJSON); err != nil {
		t.Fatal(err)
	}
	var fields []string
	if err := json.Unmarshal([]byte(fieldsJSON), &fields); err != nil {
		t.Fatal(err)
	}
	if storedQuestionID != questionID || storedRevisionID != questionRevisionID ||
		storedRevisionNumber != 1 || storedActionRevisionID == "" ||
		len(fields) != 3 || fields[0] != "hostname" || fields[2] != "free_bytes" {
		t.Fatalf("Question dispatch revision/action/fields pin=%q/%q/%d/%q/%v",
			storedQuestionID, storedRevisionID, storedRevisionNumber, storedActionRevisionID, fields)
	}
	if _, err := db.Exec("UPDATE question_deployment_dispatches SET question_dispatch_id='changed' WHERE deployment_id=?", deploymentID); err == nil {
		t.Fatal("Question Deployment dispatch update was not blocked")
	}
	if _, err := db.Exec("DELETE FROM question_deployment_dispatches WHERE deployment_id=?", deploymentID); err == nil {
		t.Fatal("Question Deployment dispatch deletion was not blocked")
	}

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID,
		"admin-test-token", "", http.StatusOK)
	deployment := readJSONField(t, detail, "deployment")
	var executionStarted bool
	if err := json.Unmarshal(readJSONField(t, deployment, "execution_started"), &executionStarted); err != nil ||
		!executionStarted || readJSONText(t, deployment, "question_dispatch_id") != dispatchID ||
		readJSONText(t, deployment, "job_id") != jobID || readJSONText(t, deployment, "job_status") != "queued" {
		t.Fatalf("Deployment did not expose Question execution state: %s", detail)
	}
	list := performRequest(t, handler, http.MethodGet, "/api/v1/deployments", "admin-test-token", "", http.StatusOK)
	var items []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, list, "items"), &items); err != nil || len(items) != 1 ||
		readJSONText(t, items[0], "question_dispatch_id") != dispatchID ||
		readJSONText(t, items[0], "job_id") != jobID {
		t.Fatalf("Deployment list did not expose Question execution state: %s", list)
	}

	// Existing Question dispatch handling captures the immutable answer snapshot.
	performQuestionInventoryRefreshResult(t, handler, deviceID, token, jobID, "succeeded", true)
	var answers int
	if err := db.QueryRow("SELECT count(*) FROM question_dispatch_answers WHERE dispatch_id=?", dispatchID).Scan(&answers); err != nil || answers != 1 {
		t.Fatalf("Question Deployment did not create an immutable answer: count=%d err=%v", answers, err)
	}
	summary := performRequest(t, handler, http.MethodGet, "/api/v1/question-dispatches/"+dispatchID,
		"admin-test-token", "", http.StatusOK)
	dispatch := readJSONField(t, summary, "dispatch")
	if readJSONText(t, dispatch, "job_id") != jobID ||
		readJSONText(t, dispatch, "question_revision_id") != questionRevisionID {
		t.Fatalf("Question dispatch detail=%s", summary)
	}
	results := performRequest(t, handler, http.MethodGet,
		"/api/v1/question-dispatches/"+dispatchID+"/results?page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var answerItems []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, results, "items"), &answerItems); err != nil ||
		len(answerItems) != 1 || readJSONText(t, readJSONField(t, answerItems[0], "answer"), "observed_at") == "" {
		t.Fatalf("Question Deployment answer results=%s", results)
	}

	// Replaying activation returns the same Question dispatch and Job.
	replayed := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusOK)
	var replayAlreadyStarted bool
	if err := json.Unmarshal(readJSONField(t, replayed, "already_started"), &replayAlreadyStarted); err != nil ||
		!replayAlreadyStarted || readJSONText(t, replayed, "question_dispatch_id") != dispatchID ||
		readJSONText(t, replayed, "job_id") != jobID {
		t.Fatalf("Question Deployment activation replay=%s", replayed)
	}
	var dispatchCount, jobCount int
	if err := db.QueryRow("SELECT count(*) FROM question_deployment_dispatches WHERE deployment_id=?", deploymentID).Scan(&dispatchCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM jobs WHERE id=?", jobID).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if dispatchCount != 1 || jobCount != 1 {
		t.Fatalf("Question Deployment activation replay duplicated work: dispatches=%d jobs=%d", dispatchCount, jobCount)
	}
}

func TestQuestionDeploymentActivationRejectsUnsupportedQuestionDefinitions(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "unsupported-question-deployment", "approved", "")
	setTargetTestOSFamily(t, db, "unsupported-question-deployment", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, _ := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"shell","fields":["hostname"]}`)
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/deployments", "admin-test-token",
		`{"revision_number":1,"device_ids":["unsupported-question-deployment"]}`, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", `{}`, http.StatusConflict)
	if readJSONText(t, raw, "error") != "question_not_executable" {
		t.Fatalf("unsupported Question Deployment error=%s", raw)
	}
	var jobs, dispatches int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM question_dispatches").Scan(&dispatches); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || dispatches != 0 {
		t.Fatalf("unsupported Question Deployment created work: jobs=%d dispatches=%d", jobs, dispatches)
	}
}

func TestQuestionDeploymentExecutionSchemaV35AndRepeatableUpgrade(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	var version int
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 35 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, item := range []struct{ kind, name string }{
		{"table", "question_deployment_dispatches"},
		{"index", "idx_question_deployment_dispatches_history"},
		{"trigger", "trg_question_deployment_dispatches_immutable_update"},
		{"trigger", "trg_question_deployment_dispatches_immutable_delete"},
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type=? AND name=?", item.kind, item.name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("schema object %s/%s count=%d err=%v", item.kind, item.name, count, err)
		}
	}
	if _, err := db.Exec("DROP TABLE question_deployment_dispatches"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version=35"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat additive Question Deployment schema upgrade: %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='question_deployment_dispatches'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("Question Deployment dispatch table after upgrade=%d err=%v", count, err)
	}
}


func TestQuestionDeploymentPlannedBeforeDeviceMergeActivatesCanonicalTarget(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const sourceID = "question-merge-source"
	const canonicalID = "question-merge-canonical"
	insertTargetTestDevice(t, db, sourceID, "approved", "")
	insertTargetTestDevice(t, db, canonicalID, "approved", "")
	setTargetTestOSFamily(t, db, sourceID, "linux")
	setTargetTestOSFamily(t, db, canonicalID, "linux")
	groupID := insertTargetTestGroup(t, db, "Question Merge Fleet", "static")
	addTargetTestMembership(t, db, groupID, sourceID)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, _ := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"inventory","fields":["hostname","manufacturer"]}`)
	body := fmt.Sprintf(`{"revision_number":1,"device_ids":[%q],"group_ids":[%d]}`, sourceID, groupID)
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/deployments", "admin-test-token", body, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	if deploymentID == "" {
		t.Fatalf("Question Deployment plan=%s", planned)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+sourceID+"/merge",
		"admin-test-token", fmt.Sprintf(`{"canonical_device_id":%q}`, canonicalID), http.StatusOK)

	activated := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", "{}", http.StatusAccepted)
	jobID := readJSONText(t, activated, "job_id")
	if jobID == "" {
		t.Fatalf("Question Deployment activation=%s", activated)
	}
	var targets, sources int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id=?", jobID, canonicalID).Scan(&targets); err != nil || targets != 1 {
		t.Fatalf("Question execution target did not canonicalize: count=%d err=%v", targets, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id=? AND source_type='group' AND source_id=?",
		jobID, canonicalID, strconv.FormatInt(groupID, 10)).Scan(&sources); err != nil || sources != 1 {
		t.Fatalf("Question execution provenance did not map to canonical identity: count=%d err=%v", sources, err)
	}
	var originalSnapshot int
	if err := db.QueryRow("SELECT count(*) FROM deployment_targets WHERE deployment_id=? AND device_id=?", deploymentID, sourceID).Scan(&originalSnapshot); err != nil || originalSnapshot != 1 {
		t.Fatalf("Question Deployment plan history changed after merge: count=%d err=%v", originalSnapshot, err)
	}
}
