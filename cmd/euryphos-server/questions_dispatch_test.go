package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func createInventoryQuestionForDispatchTest(t *testing.T, handler http.Handler, definition string) (string, string) {
	t.Helper()
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/questions", "admin-test-token",
		`{"name":"Endpoint facts","description":"Read a bounded inventory projection","definition":`+definition+`}`,
		http.StatusCreated)
	var created struct {
		ID         string `json:"question_id"`
		RevisionID string `json:"revision_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" || created.RevisionID == "" {
		t.Fatalf("Question create=%s err=%v", raw, err)
	}
	return created.ID, created.RevisionID
}

func setQuestionTestDeviceToken(t *testing.T, db *sql.DB, deviceID, token string) {
	t.Helper()
	if _, err := db.Exec("UPDATE devices SET token_hash=? WHERE id=?", hash(token), deviceID); err != nil {
		t.Fatal(err)
	}
}

func performQuestionInventoryRefreshResult(t *testing.T, handler http.Handler, deviceID, token, expectedJobID, status string, uploadInventory bool) {
	t.Helper()
	nextRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	var next struct {
		Job *struct {
			ID      string `json:"id"`
			Action  string `json:"action"`
			ClaimID string `json:"claim_id"`
		} `json:"job"`
	}
	if err := json.Unmarshal(nextRaw, &next); err != nil || next.Job == nil ||
		next.Job.ID != expectedJobID || next.Job.Action != "inventory.refresh" || len(next.Job.ClaimID) != 36 {
		t.Fatalf("Question inventory Job claim=%s err=%v", nextRaw, err)
	}

	acceptance, err := json.Marshal(map[string]any{
		"claim_id": next.Job.ClaimID,
		"acceptance_id": uuid(),
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+expectedJobID+"/accept", token,
		string(acceptance), http.StatusOK)
	started, _ := json.Marshal(map[string]any{"claim_id": next.Job.ClaimID, "status": "started"})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+expectedJobID+"/result", token,
		string(started), http.StatusOK)

	if uploadInventory {
		inventory := `{"category":"system","observed_at":"`+time.Now().UTC().Format(time.RFC3339Nano)+`","payload":{
			"hostname":"question-fresh-host","os_family":"linux","os_version":"Linux 6.12",
			"architecture":"amd64","hardware":{"manufacturer":"Example","model":"Node","serial_number":"Q-123"},
			"root_filesystem":{"total_bytes":100000,"free_bytes":5555,"available_bytes":5000}
		}}`
		performRequest(t, handler, http.MethodPost,
			"/api/v1/devices/"+deviceID+"/inventory", token, inventory, http.StatusAccepted)
	}

	terminal, _ := json.Marshal(map[string]any{
		"claim_id": next.Job.ClaimID, "status": status,
		"result": map[string]any{"message": "inventory refresh complete"},
	})
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+expectedJobID+"/result", token,
		string(terminal), http.StatusOK)
}

func TestQuestionInventoryDispatchUsesJobsAndCapturesImmutableAnswers(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "question-device-a", "approved", "")
	insertTargetTestDevice(t, db, "question-device-b", "approved", "")
	setTargetTestOSFamily(t, db, "question-device-a", "linux")
	setTargetTestOSFamily(t, db, "question-device-b", "linux")
	setQuestionTestDeviceToken(t, db, "question-device-a", "question-device-a-token")
	setQuestionTestDeviceToken(t, db, "question-device-b", "question-device-b-token")
	groupID := insertTargetTestGroup(t, db, "Question Fleet", "static")
	addTargetTestMembership(t, db, groupID, "question-device-a")
	addTargetTestMembership(t, db, groupID, "question-device-b")

	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, firstRevisionID := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"inventory","fields":["hostname","os_version","free_bytes"]}`)
	secondRevision := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/revisions", "admin-test-token",
		`{"definition":{"kind":"inventory","fields":["hostname","manufacturer"]}}`, http.StatusCreated)
	var second struct {
		RevisionID string `json:"revision_id"`
		Number     int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(secondRevision, &second); err != nil || second.RevisionID == "" || second.Number != 2 {
		t.Fatalf("Question revision 2=%s err=%v", secondRevision, err)
	}

	body := `{"revision_number":1,"device_ids":["question-device-a","question-device-a"],"group_ids":[` +
		strconv.FormatInt(groupID, 10) + "]}"
	createdRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/questions/"+questionID+"/dispatch", "admin-test-token", body, http.StatusAccepted)
	var created struct {
		ID             string   `json:"dispatch_id"`
		QuestionID     string   `json:"question_id"`
		RevisionID     string   `json:"question_revision_id"`
		RevisionNumber int64    `json:"revision_number"`
		JobID          string   `json:"job_id"`
		Action         string   `json:"action"`
		Status         string   `json:"status"`
		TargetCount    int      `json:"target_count"`
		GroupCount     int      `json:"group_count"`
		Fields         []string `json:"fields"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil || created.ID == "" ||
		created.QuestionID != questionID || created.RevisionID != firstRevisionID ||
		created.RevisionNumber != 1 || created.JobID == "" || created.Action != "inventory.refresh" ||
		created.Status != "queued" || created.TargetCount != 2 || created.GroupCount != 1 ||
		len(created.Fields) != 3 || created.Fields[0] != "hostname" || created.Fields[2] != "free_bytes" {
		t.Fatalf("Question dispatch create=%s err=%v", createdRaw, err)
	}

	var action, payload, storedQuestionRevision, storedRefreshRevision string
	var storedRevision int64
	if err := db.QueryRow(`SELECT j.action,j.payload,d.question_revision_id,d.refresh_action_revision_id,d.revision_number
		FROM jobs j JOIN question_dispatches d ON d.job_id=j.id WHERE d.id=?`, created.ID).
		Scan(&action, &payload, &storedQuestionRevision, &storedRefreshRevision, &storedRevision); err != nil {
		t.Fatal(err)
	}
	if action != "inventory.refresh" || payload != "{}" || storedQuestionRevision != firstRevisionID || storedRevision != 1 || storedRefreshRevision == "" {
		t.Fatalf("Question Job/revision pin=%q %q %q %q %d", action, payload, storedQuestionRevision, storedRefreshRevision, storedRevision)
	}
	var targetCount, sourceCount, groupCount int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=?", created.JobID).Scan(&targetCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=?", created.JobID).Scan(&sourceCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_group_targets WHERE job_id=?", created.JobID).Scan(&groupCount); err != nil {
		t.Fatal(err)
	}
	if targetCount != 2 || sourceCount != 3 || groupCount != 1 {
		t.Fatalf("Question Job target/source/group counts=%d/%d/%d", targetCount, sourceCount, groupCount)
	}
	var outboxCount int
	if err := db.QueryRow("SELECT count(*) FROM nats_message_outbox WHERE job_id=?", created.JobID).Scan(&outboxCount); err != nil || outboxCount != 2 {
		t.Fatalf("Question Job NATS outbox rows=%d err=%v", outboxCount, err)
	}

	// The Agent uploads inventory before reporting the successful Job result.
	performQuestionInventoryRefreshResult(t, handler, "question-device-a", "question-device-a-token", created.JobID, "succeeded", true)
	var answerCount int
	if err := db.QueryRow("SELECT count(*) FROM question_dispatch_answers WHERE dispatch_id=?", created.ID).Scan(&answerCount); err != nil || answerCount != 1 {
		t.Fatalf("Question answer count=%d err=%v", answerCount, err)
	}

	executionRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?source_type=question&source_id="+questionID+"&page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var commonResults struct {
		Total int `json:"total"`
		Items []struct {
			SourceRevisionID string `json:"source_revision_id"`
			SourceRevisionNumber int64 `json:"source_revision_number"`
			JobID string `json:"job_id"`
			DeviceID string `json:"device_id"`
			QuestionAnswer json.RawMessage `json:"question_answer"`
		} `json:"items"`
	}
	if err := json.Unmarshal(executionRaw, &commonResults); err != nil ||
		commonResults.Total != 2 || len(commonResults.Items) != 2 {
		t.Fatalf("common Question execution results=%s err=%v", executionRaw, err)
	}
	foundCommonAnswer := false
	for _, item := range commonResults.Items {
		if item.SourceRevisionID != firstRevisionID || item.SourceRevisionNumber != 1 ||
			item.JobID != created.JobID {
			t.Fatalf("common Question execution revision/job pin=%+v", item)
		}
		if item.DeviceID == "question-device-a" && len(item.QuestionAnswer) > 0 && string(item.QuestionAnswer) != "null" {
			foundCommonAnswer = true
		}
	}
	if !foundCommonAnswer {
		t.Fatalf("common Question Results API omitted immutable Question answer: %s", executionRaw)
	}

	resultsRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/question-dispatches/"+created.ID+"/results?page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var results struct {
		Dispatch struct {
			TargetCount    int64 `json:"target_count"`
			CompletedCount int64 `json:"completed_count"`
			AnswerCount    int64 `json:"answer_count"`
			JobStatus      string `json:"job_status"`
		} `json:"dispatch"`
		Items []struct {
			DeviceID string          `json:"device_id"`
			Status   string          `json:"status"`
			Answer   json.RawMessage `json:"answer"`
		} `json:"items"`
	}
	if err := json.Unmarshal(resultsRaw, &results); err != nil || results.Dispatch.TargetCount != 2 ||
		results.Dispatch.CompletedCount != 1 || results.Dispatch.AnswerCount != 1 ||
		results.Dispatch.JobStatus != "queued" || len(results.Items) != 2 {
		t.Fatalf("Question dispatch results=%s err=%v", resultsRaw, err)
	}
	foundAnswer, foundPending := false, false
	for _, item := range results.Items {
		if item.DeviceID == "question-device-a" {
			foundAnswer = item.Status == "succeeded" && len(item.Answer) > 0
			var answer struct {
				Fields map[string]any `json:"fields"`
				ObservedAt string `json:"observed_at"`
			}
			if err := json.Unmarshal(item.Answer, &answer); err != nil ||
				answer.Fields["hostname"] != "question-fresh-host" ||
				answer.Fields["os_version"] != "Linux 6.12" ||
				answer.Fields["free_bytes"] != float64(5555) || answer.ObservedAt == "" {
				t.Fatalf("Question answer payload=%s err=%v", item.Answer, err)
			}
		}
		if item.DeviceID == "question-device-b" {
			foundPending = item.Status == "queued" && string(item.Answer) == "null"
		}
	}
	if !foundAnswer || !foundPending {
		t.Fatalf("Question target outcomes missing: %+v", results.Items)
	}

	// A failed device Job completes without creating a Question answer.
	performQuestionInventoryRefreshResult(t, handler, "question-device-b", "question-device-b-token", created.JobID, "failed", false)
	if err := db.QueryRow("SELECT count(*) FROM question_dispatch_answers WHERE dispatch_id=?", created.ID).Scan(&answerCount); err != nil || answerCount != 1 {
		t.Fatalf("failed target unexpectedly created an answer: count=%d err=%v", answerCount, err)
	}
	var finalJobStatus string
	if err := db.QueryRow("SELECT status FROM jobs WHERE id=?", created.JobID).Scan(&finalJobStatus); err != nil || finalJobStatus != "completed_with_errors" {
		t.Fatalf("Question Job final status=%q err=%v", finalJobStatus, err)
	}

	// Answer values are snapshots: later device inventory changes must not alter them.
	if _, err := db.Exec("UPDATE devices SET hostname='later-host',root_free_bytes=1 WHERE id='question-device-a'"); err != nil {
		t.Fatal(err)
	}
	resultsAgain := performRequest(t, handler, http.MethodGet,
		"/api/v1/question-dispatches/"+created.ID+"/results", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(resultsAgain), "question-fresh-host") || !strings.Contains(string(resultsAgain), "5555") {
		t.Fatalf("Question answer changed after later inventory updates: %s", resultsAgain)
	}

	detailRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/question-dispatches/"+created.ID, "admin-test-token", "", http.StatusOK)
	if !json.Valid(detailRaw) || !strings.Contains(string(detailRaw), created.ID) ||
		!strings.Contains(string(detailRaw), firstRevisionID) ||
		!strings.Contains(string(detailRaw), created.JobID) {
		t.Fatalf("Question dispatch detail omitted exact revision/job history: %s", detailRaw)
	}
	listRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/questions/"+questionID+"/dispatches", "admin-test-token", "", http.StatusOK)
	if !json.Valid(listRaw) || !strings.Contains(string(listRaw), created.ID) ||
		!strings.Contains(string(listRaw), firstRevisionID) ||
		!strings.Contains(string(listRaw), created.JobID) {
		t.Fatalf("Question dispatch history=%s", listRaw)
	}

	for _, statement := range []string{
		"UPDATE question_dispatches SET revision_number=2 WHERE id=?",
		"DELETE FROM question_dispatches WHERE id=?",
		"UPDATE question_dispatch_answers SET result_json='{}' WHERE dispatch_id=?",
		"DELETE FROM question_dispatch_answers WHERE dispatch_id=?",
	} {
		if _, err := db.Exec(statement, created.ID); err == nil {
			t.Fatalf("immutable Question dispatch/answer allowed mutation: %s", statement)
		}
	}
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='question.dispatched' AND target_type='question' AND target_id=?", questionID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("Question dispatch audit count=%d err=%v", auditCount, err)
	}
}

func TestQuestionDispatchFailsClosedForUnsupportedDefinitionAndFields(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "question-unsupported-device", "approved", "")
	setTargetTestOSFamily(t, db, "question-unsupported-device", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	unsupportedID, _ := createInventoryQuestionForDispatchTest(t, handler, `{"kind":"shell","command":"uname -a"}`)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+unsupportedID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["question-unsupported-device"]}`, http.StatusConflict)
	invalidFieldID, _ := createInventoryQuestionForDispatchTest(t, handler,
		`{"kind":"inventory","fields":["hostname","arbitrary_sql"]}`)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+invalidFieldID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["question-unsupported-device"]}`, http.StatusConflict)
	validID, _ := createInventoryQuestionForDispatchTest(t, handler, `{"kind":"inventory","fields":["hostname"]}`)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+validID+"/dispatch", "",
		`{"revision_number":1,"device_ids":["question-unsupported-device"]}`, http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/missing/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["question-unsupported-device"]}`, http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+validID+"/dispatch", "admin-test-token",
		`{"revision_number":1}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/question-dispatches/missing", "",
		"", http.StatusUnauthorized)

	var jobCount, dispatchCount int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM question_dispatches").Scan(&dispatchCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 0 || dispatchCount != 0 {
		t.Fatalf("unsupported or invalid Questions created execution work: jobs=%d dispatches=%d", jobCount, dispatchCount)
	}
}

func TestQuestionDispatchSchemaVersionAndRepeatableUpgrade(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat schema migration: %v", err)
	}
	var version int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 31 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, name := range []string{"question_dispatches", "question_dispatch_answers"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %q count=%d err=%v", name, count, err)
		}
	}
	for _, name := range []string{
		"trg_question_dispatches_immutable_update",
		"trg_question_dispatches_immutable_delete",
		"trg_question_dispatch_answers_immutable_update",
		"trg_question_dispatch_answers_immutable_delete",
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("trigger %q count=%d err=%v", name, count, err)
		}
	}
}
