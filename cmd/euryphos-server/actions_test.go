package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestActionCatalogRevisionPinningAndInstructionDispatch(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "action-device", "approved", "")
	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))

	createdRaw := performRequest(t, handler, http.MethodPost, "/api/v1/actions",
		"admin-test-token",
		`{"name":"Refresh inventory","description":"Collect endpoint inventory","executor_action":"inventory.refresh","approval_policy":"unspecified"}`,
		http.StatusCreated)
	var created struct {
		ActionID       string `json:"action_id"`
		RevisionID     string `json:"revision_id"`
		RevisionNumber int64  `json:"revision_number"`
		Status         string `json:"status"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil {
		t.Fatalf("decode Action creation: %v", err)
	}
	if created.ActionID == "" || created.RevisionID == "" || created.RevisionNumber != 1 || created.Status != "active" {
		t.Fatalf("created Action = %+v", created)
	}

	revisionRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/"+created.ActionID+"/revisions", "admin-test-token",
		`{"executor_action":"patch.scan","approval_policy":"required"}`, http.StatusCreated)
	var revision struct {
		RevisionID     string `json:"revision_id"`
		RevisionNumber int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(revisionRaw, &revision); err != nil {
		t.Fatalf("decode Action revision: %v", err)
	}
	if revision.RevisionID == "" || revision.RevisionNumber != 2 {
		t.Fatalf("created Action revision = %+v", revision)
	}

	listRaw := performRequest(t, handler, http.MethodGet, "/api/v1/actions",
		"admin-test-token", "", http.StatusOK)
	var list struct {
		Count int `json:"count"`
		Items []struct {
			ID             string `json:"id"`
			LatestRevision int64  `json:"latest_revision"`
			RevisionCount  int64  `json:"revision_count"`
			ExecutorAction string `json:"executor_action"`
			ApprovalPolicy string `json:"approval_policy"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRaw, &list); err != nil {
		t.Fatalf("decode Action catalog: %v", err)
	}
	if list.Count != 1 || len(list.Items) != 1 || list.Items[0].ID != created.ActionID ||
		list.Items[0].LatestRevision != 2 || list.Items[0].RevisionCount != 2 ||
		list.Items[0].ExecutorAction != "patch.scan" || list.Items[0].ApprovalPolicy != "required" {
		t.Fatalf("Action catalog summary = %+v", list)
	}

	draftRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token",
		`{"name":"Inventory action invocation","description":"Pin action revision one","action_id":"`+created.ActionID+`","action_revision_number":1,"payload":{"scope":"full"}}`,
		http.StatusCreated)
	var draft struct {
		InstructionID string `json:"instruction_id"`
		RevisionID    string `json:"revision_id"`
	}
	if err := json.Unmarshal(draftRaw, &draft); err != nil {
		t.Fatalf("decode Action-backed Instruction: %v", err)
	}
	if draft.InstructionID == "" || draft.RevisionID == "" {
		t.Fatalf("Action-backed Instruction = %+v", draft)
	}

	detailRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instructions/"+draft.InstructionID, "admin-test-token", "", http.StatusOK)
	var detail struct {
		Revisions []struct {
			Action string `json:"action"`
			Reference struct {
				ActionID       string `json:"action_id"`
				RevisionID     string `json:"action_revision_id"`
				RevisionNumber int64  `json:"revision_number"`
				ApprovalPolicy string `json:"approval_policy"`
			} `json:"action_reference"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil {
		t.Fatalf("decode Action-backed Instruction detail: %v", err)
	}
	if len(detail.Revisions) != 1 || detail.Revisions[0].Action != "inventory.refresh" ||
		detail.Revisions[0].Reference.ActionID != created.ActionID ||
		detail.Revisions[0].Reference.RevisionID != created.RevisionID ||
		detail.Revisions[0].Reference.RevisionNumber != 1 ||
		detail.Revisions[0].Reference.ApprovalPolicy != "unspecified" {
		t.Fatalf("Instruction did not preserve its exact Action revision binding: %+v", detail.Revisions)
	}

	dispatchRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+draft.InstructionID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["action-device"]}`, http.StatusAccepted)
	var dispatched struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(dispatchRaw, &dispatched); err != nil {
		t.Fatalf("decode Action-backed dispatch: %v", err)
	}
	var action, payload string
	if err := db.QueryRow("SELECT action,payload FROM jobs WHERE id=?", dispatched.JobID).Scan(&action, &payload); err != nil {
		t.Fatal(err)
	}
	if action != "inventory.refresh" || payload != `{"scope":"full"}` {
		t.Fatalf("dispatch used executor/payload %q %s, want pinned revision 1", action, payload)
	}

	requiredRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token",
		`{"name":"Sensitive operation","description":"Approval required","action_id":"`+created.ActionID+`","action_revision_number":2,"payload":{}}`,
		http.StatusCreated)
	var required struct {
		InstructionID string `json:"instruction_id"`
	}
	if err := json.Unmarshal(requiredRaw, &required); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+required.InstructionID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["action-device"]}`, http.StatusConflict)

	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 {
		t.Fatalf("approval-required Action created an execution job: jobs=%d", jobs)
	}

	actionDetailRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/actions/"+created.ActionID, "admin-test-token", "", http.StatusOK)
	var actionDetail struct {
		Revisions []struct {
			RevisionNumber int64  `json:"revision_number"`
			ExecutorAction string `json:"executor_action"`
			ApprovalPolicy string `json:"approval_policy"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(actionDetailRaw, &actionDetail); err != nil {
		t.Fatal(err)
	}
	if len(actionDetail.Revisions) != 2 ||
		actionDetail.Revisions[0].ExecutorAction != "inventory.refresh" ||
		actionDetail.Revisions[1].ExecutorAction != "patch.scan" ||
		actionDetail.Revisions[1].ApprovalPolicy != "required" {
		t.Fatalf("Action revision history = %+v", actionDetail.Revisions)
	}
	if _, err := db.Exec("UPDATE action_revisions SET executor_action='patch.install' WHERE id=?", created.RevisionID); err == nil {
		t.Fatal("Action revision update bypassed the immutable revision trigger")
	}
	if _, err := db.Exec("DELETE FROM action_revisions WHERE id=?", created.RevisionID); err == nil {
		t.Fatal("Action revision delete bypassed the immutable revision trigger")
	}
	if _, err := db.Exec("UPDATE instruction_action_bindings SET action_revision_id=? WHERE instruction_revision_id=?",
		revision.RevisionID, draft.RevisionID); err == nil {
		t.Fatal("Instruction-to-Action revision pin update bypassed the immutable binding trigger")
	}
	if _, err := db.Exec("DELETE FROM instruction_action_bindings WHERE instruction_revision_id=?", draft.RevisionID); err == nil {
		t.Fatal("Instruction-to-Action revision pin deletion bypassed the immutable binding trigger")
	}

	performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/"+created.ActionID+"/archive", "admin-test-token", "", http.StatusOK)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/"+created.ActionID+"/revisions", "admin-test-token",
		`{"executor_action":"inventory.refresh","approval_policy":"unspecified"}`,
		http.StatusConflict)
	performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token",
		`{"name":"Cannot use archived Action","description":"","action_id":"`+created.ActionID+`","action_revision_number":1,"payload":{}}`,
		http.StatusConflict)
}

func TestActionEndpointsRequireAdminAndRejectInvalidDefinitions(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))
	performRequest(t, handler, http.MethodGet, "/api/v1/actions", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/actions", "admin-test-token",
		`{"name":"Unsupported","description":"","executor_action":"shell.execute","approval_policy":"unspecified"}`,
		http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/actions", "admin-test-token",
		`{"name":"Invalid policy","description":"","executor_action":"inventory.refresh","approval_policy":"admin_override"}`,
		http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/actions/missing",
		"admin-test-token", "", http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/actions/missing/revisions",
		"admin-test-token",
		`{"executor_action":"inventory.refresh","approval_policy":"unspecified"}`,
		http.StatusNotFound)
}
