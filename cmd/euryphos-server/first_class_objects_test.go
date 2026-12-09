package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestQuestionAndTaskVersionPins(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	qraw := performRequest(t, handler, http.MethodPost, "/api/v1/questions", "admin-test-token",
		`{"name":"Disk capacity","description":"Collect disk facts","definition":{"kind":"inventory","fields":["free_bytes"]}}`, http.StatusCreated)
	var q struct {
		ID       string `json:"question_id"`
		Revision string `json:"revision_id"`
		Number   int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(qraw, &q); err != nil || q.ID == "" || q.Revision == "" || q.Number != 1 {
		t.Fatalf("Question create result=%s err=%v", qraw, err)
	}

	var actionRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='inventory.refresh' AND revision_number=1").Scan(&actionRevision); err != nil {
		t.Fatalf("load built-in Action revision: %v", err)
	}
	traw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token",
		`{"name":"Inspect disk","description":"Question then refresh","failure_mode":"continue_on_failure","steps":[{"type":"question","question_revision_id":"`+q.Revision+`"},{"type":"action","action_revision_id":"`+actionRevision+`"}]}`, http.StatusCreated)
	var task struct {
		ID       string `json:"task_id"`
		Revision string `json:"revision_id"`
		Number   int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(traw, &task); err != nil || task.ID == "" || task.Revision == "" || task.Number != 1 {
		t.Fatalf("Task create result=%s err=%v", traw, err)
	}
	detailRaw := performRequest(t, handler, http.MethodGet, "/api/v1/tasks/"+task.ID, "admin-test-token", "", http.StatusOK)
	var detail struct {
		Revisions []struct {
			ID          string `json:"id"`
			FailureMode string `json:"failure_mode"`
			Steps       []struct {
				Type               string `json:"type"`
				QuestionRevisionID string `json:"question_revision_id"`
				ActionRevisionID   string `json:"action_revision_id"`
				QuestionRevision   int64  `json:"question_revision"`
				ActionRevision     int64  `json:"action_revision"`
			} `json:"steps"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Revisions) != 1 || detail.Revisions[0].ID != task.Revision ||
		detail.Revisions[0].FailureMode != "continue_on_failure" || len(detail.Revisions[0].Steps) != 2 {
		t.Fatalf("Task revision detail=%+v", detail.Revisions)
	}
	if first, second := detail.Revisions[0].Steps[0], detail.Revisions[0].Steps[1]; first.Type != "question" ||
		first.QuestionRevisionID != q.Revision || first.QuestionRevision != 1 ||
		second.Type != "action" || second.ActionRevisionID != actionRevision || second.ActionRevision != 1 {
		t.Fatalf("Task exact revision pins=%+v", detail.Revisions[0].Steps)
	}

	qrev := performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+q.ID+"/revisions", "admin-test-token",
		`{"definition":{"kind":"inventory","fields":["free_bytes","total_bytes"]}}`, http.StatusCreated)
	var q2 struct {
		ID     string `json:"revision_id"`
		Number int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(qrev, &q2); err != nil || q2.ID == "" || q2.Number != 2 {
		t.Fatalf("Question revision=%s err=%v", qrev, err)
	}
	tr2 := performRequest(t, handler, http.MethodPost, "/api/v1/tasks/"+task.ID+"/revisions", "admin-test-token",
		`{"failure_mode":"stop_on_error","steps":[{"type":"question","question_revision_id":"`+q2.ID+`"},{"type":"action","action_revision_id":"`+actionRevision+`"}]}`, http.StatusCreated)
	var task2 struct { Number int64 `json:"revision_number"` }
	if err := json.Unmarshal(tr2, &task2); err != nil || task2.Number != 2 {
		t.Fatalf("Task revision=%s err=%v", tr2, err)
	}
	detailRaw = performRequest(t, handler, http.MethodGet, "/api/v1/tasks/"+task.ID, "admin-test-token", "", http.StatusOK)
	if err := json.Unmarshal(detailRaw, &detail); err != nil || len(detail.Revisions) != 2 {
		t.Fatalf("Task revision history=%s err=%v", detailRaw, err)
	}
	if detail.Revisions[0].Steps[0].QuestionRevisionID != q.Revision ||
		detail.Revisions[1].Steps[0].QuestionRevisionID != q2.ID ||
		detail.Revisions[0].Steps[0].QuestionRevision != 1 ||
		detail.Revisions[1].Steps[0].QuestionRevision != 2 ||
		detail.Revisions[1].FailureMode != "stop_on_error" {
		t.Fatalf("Task version history mutated: %+v", detail.Revisions)
	}
}

func TestQuestionTaskEndpointsRejectInvalidAndUnauthenticatedRequests(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	performRequest(t, handler, http.MethodGet, "/api/v1/questions", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/tasks", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions", "admin-test-token", `{"name":"Bad","definition":[]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token",
		`{"name":"Bad","failure_mode":"ignore","steps":[{"type":"action","action_revision_id":"x"}]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token",
		`{"name":"Unknown revision","failure_mode":"stop_on_error","steps":[{"type":"question","question_revision_id":"missing"}]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/questions/missing", "admin-test-token", "", http.StatusNotFound)
	performRequest(t, handler, http.MethodGet, "/api/v1/tasks/missing", "admin-test-token", "", http.StatusNotFound)
}

func TestQuestionTaskSchemaVersionAndTables(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat schema migration: %v", err)
	}
	var version int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 29 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, name := range []string{"questions", "question_revisions", "tasks", "task_revisions", "task_revision_steps", "policies", "policy_revisions", "deployments", "deployment_targets", "deployment_group_targets", "deployment_target_sources"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %q count=%d err=%v", name, count, err)
		}
	}
}

func TestQuestionCatalogListsLatestRevision(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	created := performRequest(t, handler, http.MethodPost, "/api/v1/questions", "admin-test-token",
		`{"name":"Catalog question","definition":{"kind":"inventory","fields":["hostname"]}}`, http.StatusCreated)
	var question struct {
		ID string `json:"question_id"`
	}
	if err := json.Unmarshal(created, &question); err != nil || question.ID == "" {
		t.Fatalf("Question create=%s err=%v", created, err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+question.ID+"/revisions", "admin-test-token",
		`{"definition":{"kind":"inventory","fields":["hostname","os_version"]}}`, http.StatusCreated)

	raw := performRequest(t, handler, http.MethodGet, "/api/v1/questions", "admin-test-token", "", http.StatusOK)
	var catalog struct {
		Count int `json:"count"`
		Items []struct {
			ID             string `json:"id"`
			LatestRevision int64  `json:"latest_revision"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil || catalog.Count != 1 || len(catalog.Items) != 1 ||
		catalog.Items[0].ID != question.ID || catalog.Items[0].LatestRevision != 2 {
		t.Fatalf("Question catalog=%s err=%v", raw, err)
	}
}
