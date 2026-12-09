package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

func createDeploymentTestQuestion(t *testing.T, handler http.Handler) (string, string) {
	t.Helper()
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/questions", "admin-test-token",
		`{"name":"Deployment test question","definition":{"kind":"inventory","fields":["hostname"]}}`, http.StatusCreated)
	var created struct {
		ID       string `json:"question_id"`
		Revision string `json:"revision_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" || created.Revision == "" {
		t.Fatalf("create test Question=%s err=%v", raw, err)
	}
	return created.ID, created.Revision
}

func TestQuestionDeploymentSnapshotsDirectAndGroupTargetsImmutably(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "deploy-direct", "approved", "")
	insertTargetTestDevice(t, db, "deploy-shared", "approved", "")
	insertTargetTestDevice(t, db, "deploy-added-later", "approved", "")
	groupID := insertTargetTestGroup(t, db, "Deployment Fleet", "dynamic")
	addTargetTestMembership(t, db, groupID, "deploy-shared")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, questionRevisionID := createDeploymentTestQuestion(t, handler)

	body := `{"revision_number":1,"device_ids":["deploy-direct","deploy-shared","deploy-direct"],"group_ids":[`+strconv.FormatInt(groupID, 10)+`]}`
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+questionID+"/deployments",
		"admin-test-token", body, http.StatusCreated)
	var created struct {
		ID           string `json:"deployment_id"`
		Status       string `json:"status"`
		RevisionID   string `json:"revision_id"`
		Revision     int64  `json:"revision_number"`
		TargetCount  int    `json:"target_count"`
		GroupCount   int    `json:"group_count"`
		ExecutionStarted bool `json:"execution_started"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" ||
		created.Status != "planned" || created.RevisionID != questionRevisionID ||
		created.Revision != 1 || created.TargetCount != 2 || created.GroupCount != 1 ||
		created.ExecutionStarted {
		t.Fatalf("Question deployment create=%s err=%v", raw, err)
	}

	var objectType, objectID, revisionID, status string
	if err := db.QueryRow("SELECT object_type,object_id,object_revision_id,status FROM deployments WHERE id=?", created.ID).
		Scan(&objectType, &objectID, &revisionID, &status); err != nil {
		t.Fatal(err)
	}
	if objectType != "question" || objectID != questionID || revisionID != questionRevisionID || status != "planned" {
		t.Fatalf("deployment object pin=%q/%q/%q status=%q", objectType, objectID, revisionID, status)
	}
	var targets, sources, groups int
	if err := db.QueryRow("SELECT count(*) FROM deployment_targets WHERE deployment_id=?", created.ID).Scan(&targets); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM deployment_target_sources WHERE deployment_id=?", created.ID).Scan(&sources); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM deployment_group_targets WHERE deployment_id=?", created.ID).Scan(&groups); err != nil {
		t.Fatal(err)
	}
	if targets != 2 || sources != 3 || groups != 1 {
		t.Fatalf("deployment snapshot target/source/group counts=%d/%d/%d", targets, sources, groups)
	}
	var sharedSources int
	if err := db.QueryRow("SELECT count(*) FROM deployment_target_sources WHERE deployment_id=? AND device_id='deploy-shared'", created.ID).Scan(&sharedSources); err != nil || sharedSources != 2 {
		t.Fatalf("overlapping direct/group provenance count=%d err=%v", sharedSources, err)
	}

	// Later membership and group-name changes must not rewrite an existing deployment plan.
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=? AND device_id='deploy-shared'", groupID); err != nil {
		t.Fatal(err)
	}
	addTargetTestMembership(t, db, groupID, "deploy-added-later")
	if _, err := db.Exec("UPDATE machine_groups SET name='Renamed Fleet' WHERE id=?", groupID); err != nil {
		t.Fatal(err)
	}
	detail := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+created.ID,
		"admin-test-token", "", http.StatusOK)
	var view struct {
		Groups []struct {
			ID   int64  `json:"group_id"`
			Name string `json:"group_name"`
		} `json:"groups"`
		Targets []struct {
			DeviceID string `json:"device_id"`
			Sources []struct {
				Type string `json:"type"`
			} `json:"sources"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(detail, &view); err != nil || len(view.Groups) != 1 ||
		view.Groups[0].ID != groupID || view.Groups[0].Name != "Deployment Fleet" || len(view.Targets) != 2 {
		t.Fatalf("deployment immutable detail=%s err=%v", detail, err)
	}
	sharedFound, addedFound, directFound := false, false, false
	for _, target := range view.Targets {
		switch target.DeviceID {
		case "deploy-shared":
			sharedFound = len(target.Sources) == 2
		case "deploy-added-later":
			addedFound = true
		case "deploy-direct":
			directFound = len(target.Sources) == 1 && target.Sources[0].Type == "direct"
		}
	}
	if !sharedFound || addedFound || !directFound {
		t.Fatalf("target history changed after group membership update: %+v", view.Targets)
	}

	if _, err := db.Exec("UPDATE deployment_targets SET device_id='changed' WHERE deployment_id=?", created.ID); err == nil {
		t.Fatal("deployment target snapshot update was not blocked")
	}
	if _, err := db.Exec("DELETE FROM deployment_group_targets WHERE deployment_id=?", created.ID); err == nil {
		t.Fatal("deployment group snapshot deletion was not blocked")
	}
	list := performRequest(t, handler, http.MethodGet, "/api/v1/deployments", "admin-test-token", "", http.StatusOK)
	if !json.Valid(list) {
		t.Fatalf("deployment list is not valid JSON: %s", list)
	}
}

func TestTaskAndActionDeploymentPinsRevisionsAndFailsClosedForUnsupportedActions(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "deploy-linux", "approved", "")
	setTargetTestOSFamily(t, db, "deploy-linux", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, questionRevisionID := createDeploymentTestQuestion(t, handler)

	var inventoryRevision, unsupportedRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='inventory.refresh' AND revision_number=1").Scan(&inventoryRevision); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='configuration.apply' AND revision_number=1").Scan(&unsupportedRevision); err != nil {
		t.Fatal(err)
	}
	taskBody := fmt.Sprintf(
		`{"name":"Deploy inspection","failure_mode":"stop_on_error","steps":[{"type":"question","question_revision_id":%q},{"type":"action","action_revision_id":%q}]}`,
		questionRevisionID, inventoryRevision)
	taskRaw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", taskBody, http.StatusCreated)
	var task struct {
		ID string `json:"task_id"`
	}
	if err := json.Unmarshal(taskRaw, &task); err != nil || task.ID == "" {
		t.Fatalf("create Task=%s err=%v", taskRaw, err)
	}
	taskPlan := performRequest(t, handler, http.MethodPost, "/api/v1/tasks/"+task.ID+"/deployments",
		"admin-test-token", `{"revision_number":1,"device_ids":["deploy-linux"]}`, http.StatusCreated)
	var planned struct {
		ID         string `json:"deployment_id"`
		ObjectType string `json:"object_type"`
		Revision   int64  `json:"revision_number"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(taskPlan, &planned); err != nil || planned.ID == "" ||
		planned.ObjectType != "task" || planned.Revision != 1 || planned.Status != "planned" {
		t.Fatalf("Task deployment=%s err=%v", taskPlan, err)
	}

	actionPlan := performRequest(t, handler, http.MethodPost, "/api/v1/actions/inventory.refresh/deployments",
		"admin-test-token", `{"revision_number":1,"device_ids":["deploy-linux"]}`, http.StatusCreated)
	if !json.Valid(actionPlan) {
		t.Fatalf("Action deployment response is not JSON: %s", actionPlan)
	}
	badTaskBody := fmt.Sprintf(
		`{"name":"Unsupported operation","failure_mode":"stop_on_error","steps":[{"type":"action","action_revision_id":%q}]}`,
		unsupportedRevision)
	badTaskRaw := performRequest(t, handler, http.MethodPost, "/api/v1/tasks", "admin-test-token", badTaskBody, http.StatusCreated)
	var badTask struct { ID string `json:"task_id"` }
	if err := json.Unmarshal(badTaskRaw, &badTask); err != nil || badTask.ID == "" {
		t.Fatalf("create unsupported Task=%s err=%v", badTaskRaw, err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/tasks/"+badTask.ID+"/deployments",
		"admin-test-token", `{"revision_number":1,"device_ids":["deploy-linux"]}`, http.StatusConflict)
	performRequest(t, handler, http.MethodPost, "/api/v1/actions/configuration.apply/deployments",
		"admin-test-token", `{"revision_number":1,"device_ids":["deploy-linux"]}`, http.StatusConflict)

	var jobs, deployments int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM deployments").Scan(&deployments); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || deployments != 2 {
		t.Fatalf("planned deployments unexpectedly queued work or committed rejected plans: jobs=%d deployments=%d", jobs, deployments)
	}
}

func TestDeploymentEndpointsRejectUnauthenticatedAndInvalidTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	questionID, _ := createDeploymentTestQuestion(t, handler)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+questionID+"/deployments", "",
		`{"revision_number":1,"device_ids":["missing"]}`, http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+questionID+"/deployments", "admin-test-token",
		`{"revision_number":1}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+questionID+"/deployments", "admin-test-token",
		`{"revision_number":99,"device_ids":["missing"]}`, http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/questions/"+questionID+"/deployments", "admin-test-token",
		`{"revision_number":1,"device_ids":["missing"]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/deployments/missing", "admin-test-token", "", http.StatusNotFound)
}

func TestDeploymentSchemaVersionAndSnapshotTriggers(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	var version int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 29 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, name := range []string{"deployments", "deployment_targets", "deployment_group_targets", "deployment_target_sources"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %q count=%d err=%v", name, count, err)
		}
	}
	for _, name := range []string{"trg_deployment_targets_immutable_update", "trg_deployment_groups_immutable_delete", "trg_deployment_sources_immutable_update"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("trigger %q count=%d err=%v", name, count, err)
		}
	}
	var _ = strconv.IntSize
}
