package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestInstructionRevisionDispatchLifecyclePreservesJobExecutionContract(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "instruction-device-a", "approved", "")
	insertTargetTestDevice(t, db, "instruction-device-b", "approved", "")
	insertTargetTestDevice(t, db, "instruction-device-pending", "pending", "")
	setTargetTestOSFamily(t, db, "instruction-device-a", "linux")
	setTargetTestOSFamily(t, db, "instruction-device-b", "linux")
	groupID := insertTargetTestGroup(t, db, "Instruction Fleet", "dynamic")
	addTargetTestMembership(t, db, groupID, "instruction-device-a")
	addTargetTestMembership(t, db, groupID, "instruction-device-b")
	addTargetTestMembership(t, db, groupID, "instruction-device-pending")

	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))

	createdRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token",
		`{"name":"Fleet inventory","description":"Collect a full endpoint snapshot","action":"inventory.refresh","payload":{"scope":"full"}}`,
		http.StatusCreated)
	var created struct {
		InstructionID string `json:"instruction_id"`
		RevisionID    string `json:"revision_id"`
		Revision      int64  `json:"revision_number"`
		Status        string `json:"status"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil {
		t.Fatalf("decode created instruction: %v", err)
	}
	if created.InstructionID == "" || created.RevisionID == "" || created.Revision != 1 || created.Status != "draft" {
		t.Fatalf("created instruction = %+v", created)
	}

	revisionRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+created.InstructionID+"/revisions", "admin-test-token",
		`{"action":"patch.scan","payload":{"include_security":true}}`, http.StatusCreated)
	var revision struct {
		RevisionID string `json:"revision_id"`
		Number     int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(revisionRaw, &revision); err != nil {
		t.Fatalf("decode created revision: %v", err)
	}
	if revision.RevisionID == "" || revision.Number != 2 {
		t.Fatalf("new revision = %+v, want revision 2", revision)
	}

	// Dispatch revision 1 explicitly; creating revision 2 must not mutate it.
	dispatchRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+created.InstructionID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["instruction-device-a"],"group_ids":[`+
			strconv.FormatInt(groupID, 10)+"]}", http.StatusAccepted)
	var dispatched struct {
		InstructionID string `json:"instruction_id"`
		RevisionID    string `json:"revision_id"`
		Revision      int64  `json:"revision_number"`
		DispatchID    string `json:"dispatch_id"`
		JobID         string `json:"job_id"`
		Status        string `json:"status"`
		TargetCount   int    `json:"target_count"`
		GroupCount    int    `json:"group_count"`
	}
	if err := json.Unmarshal(dispatchRaw, &dispatched); err != nil {
		t.Fatalf("decode instruction dispatch: %v", err)
	}
	if dispatched.InstructionID != created.InstructionID || dispatched.RevisionID != created.RevisionID ||
		dispatched.Revision != 1 || dispatched.DispatchID == "" || dispatched.JobID == "" ||
		dispatched.Status != "queued" || dispatched.TargetCount != 2 || dispatched.GroupCount != 1 {
		t.Fatalf("dispatch result = %+v", dispatched)
	}

	var jobAction, jobPayload string
	if err := db.QueryRow("SELECT action,payload FROM jobs WHERE id=?", dispatched.JobID).
		Scan(&jobAction, &jobPayload); err != nil {
		t.Fatal(err)
	}
	if jobAction != "inventory.refresh" || jobPayload != `{"scope":"full"}` {
		t.Fatalf("dispatched job action/payload = %q %s; must use immutable revision 1", jobAction, jobPayload)
	}

	var targets int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=?", dispatched.JobID).Scan(&targets); err != nil {
		t.Fatal(err)
	}
	if targets != 2 {
		t.Fatalf("resolved job targets = %d, want 2 approved distinct devices", targets)
	}
	executionRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?source_type=instruction&source_id="+created.InstructionID+"&page=1&page_size=10",
		"admin-test-token", "", http.StatusOK)
	var executions struct {
		Total int `json:"total"`
		Items []struct {
			ID string `json:"id"`
			SourceType string `json:"source_type"`
			SourceID string `json:"source_id"`
			RevisionID string `json:"source_revision_id"`
			RevisionNumber int64 `json:"source_revision_number"`
			JobID string `json:"job_id"`
			DeviceID string `json:"device_id"`
			Action string `json:"action"`
		} `json:"items"`
	}
	if err := json.Unmarshal(executionRaw, &executions); err != nil ||
		executions.Total != 2 || len(executions.Items) != 2 {
		t.Fatalf("common Instruction executions=%s err=%v", executionRaw, err)
	}
	for _, execution := range executions.Items {
		if execution.ID == "" || execution.SourceType != "instruction" ||
			execution.SourceID != created.InstructionID || execution.RevisionID != created.RevisionID ||
			execution.RevisionNumber != 1 || execution.JobID != dispatched.JobID ||
			(execution.DeviceID != "instruction-device-a" && execution.DeviceID != "instruction-device-b") ||
			execution.Action != "inventory.refresh" {
			t.Fatalf("common Instruction execution record=%+v", execution)
		}
	}
	executionDetail := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions/"+executions.Items[0].ID,
		"admin-test-token", "", http.StatusOK)
	if readJSONText(t, readJSONField(t, executionDetail, "execution"), "source_id") != created.InstructionID {
		t.Fatalf("common Instruction execution detail=%s", executionDetail)
	}
	var pendingTargets int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id='instruction-device-pending'",
		dispatched.JobID).Scan(&pendingTargets); err != nil {
		t.Fatal(err)
	}
	if pendingTargets != 0 {
		t.Fatalf("pending group member was dispatched: %d target rows", pendingTargets)
	}

	jobRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/"+dispatched.JobID, "admin-test-token", "", http.StatusOK)
	var jobDetail struct {
		Instruction struct {
			ID             string `json:"id"`
			RevisionNumber int64  `json:"revision_number"`
			Action         string `json:"action"`
		} `json:"instruction"`
		Executions []struct {
			DeviceID string               `json:"device_id"`
			Sources  []deviceTargetSource `json:"target_sources"`
		} `json:"executions"`
	}
	if err := json.Unmarshal(jobRaw, &jobDetail); err != nil {
		t.Fatalf("decode linked job detail: %v", err)
	}
	if jobDetail.Instruction.ID != created.InstructionID || jobDetail.Instruction.RevisionNumber != 1 ||
		jobDetail.Instruction.Action != "inventory.refresh" {
		t.Fatalf("job's instruction revision link = %+v", jobDetail.Instruction)
	}
	gotSources := make(map[string][]deviceTargetSource, len(jobDetail.Executions))
	for _, execution := range jobDetail.Executions {
		gotSources[execution.DeviceID] = execution.Sources
	}
	wantSources := map[string][]deviceTargetSource{
		"instruction-device-a": {
			{Type: "direct", ID: "instruction-device-a"},
			{Type: "group", ID: strconv.FormatInt(groupID, 10), Name: "Instruction Fleet"},
		},
		"instruction-device-b": {
			{Type: "group", ID: strconv.FormatInt(groupID, 10), Name: "Instruction Fleet"},
		},
	}
	if !reflect.DeepEqual(gotSources, wantSources) {
		t.Fatalf("instruction job target sources = %+v, want %+v", gotSources, wantSources)
	}

	detailRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instructions/"+created.InstructionID, "admin-test-token", "", http.StatusOK)
	var detail struct {
		Instruction struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"instruction"`
		Revisions []struct {
			ID      string          `json:"id"`
			Number  int64           `json:"revision_number"`
			Action  string          `json:"action"`
			Payload json.RawMessage `json:"payload"`
		} `json:"revisions"`
		Dispatches []struct {
			JobID          string `json:"job_id"`
			RevisionNumber int64  `json:"revision_number"`
		} `json:"dispatches"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil {
		t.Fatalf("decode instruction history: %v", err)
	}
	if detail.Instruction.ID != created.InstructionID || detail.Instruction.Status != "dispatched" ||
		len(detail.Revisions) != 2 || len(detail.Dispatches) != 1 {
		t.Fatalf("instruction history = %+v", detail)
	}
	if detail.Revisions[0].ID != created.RevisionID || detail.Revisions[0].Number != 1 ||
		detail.Revisions[0].Action != "inventory.refresh" ||
		string(detail.Revisions[0].Payload) != `{"scope":"full"}` {
		t.Fatalf("revision 1 was not preserved immutably: %+v", detail.Revisions[0])
	}
	if detail.Revisions[1].ID != revision.RevisionID || detail.Revisions[1].Number != 2 ||
		detail.Revisions[1].Action != "patch.scan" {
		t.Fatalf("revision 2 history = %+v", detail.Revisions[1])
	}
	if detail.Dispatches[0].JobID != dispatched.JobID || detail.Dispatches[0].RevisionNumber != 1 {
		t.Fatalf("dispatch history = %+v", detail.Dispatches)
	}

	listRaw := performRequest(t, handler, http.MethodGet, "/api/v1/instructions",
		"admin-test-token", "", http.StatusOK)
	var list struct {
		Count int `json:"count"`
		Items []struct {
			ID              string `json:"id"`
			LatestRevision  int64  `json:"latest_revision"`
			DispatchCount   int64  `json:"dispatch_count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRaw, &list); err != nil {
		t.Fatalf("decode instruction list: %v", err)
	}
	if list.Count != 1 || len(list.Items) != 1 || list.Items[0].ID != created.InstructionID ||
		list.Items[0].LatestRevision != 2 || list.Items[0].DispatchCount != 1 {
		t.Fatalf("instruction list = %+v", list)
	}
	var auditCount int
	if err := db.QueryRow(`SELECT count(*) FROM audit_log
		WHERE target_type='instruction' AND target_id=? AND event_type IN (
			'instruction.created','instruction.revision.created','instruction.dispatched')`,
		created.InstructionID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 3 {
		t.Fatalf("instruction lifecycle audit events = %d, want 3", auditCount)
	}
}

func TestInstructionEndpointsRejectInvalidInputAndUnauthenticatedAccess(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))

	performRequest(t, handler, http.MethodGet, "/api/v1/instructions", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		`{"name":"Out of scope","description":"","action":"software.install","payload":{}}`,
		http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		`{"name":"Non-object payload","description":"","action":"inventory.refresh","payload":[]}`,
		http.StatusBadRequest)
	largePayload := `{"name":"Oversized","description":"","action":"inventory.refresh","payload":{"data":"`+
		strings.Repeat("x", maxInstructionPayloadBytes)+`"}}`
	performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		largePayload, http.StatusBadRequest)

	insertTargetTestDevice(t, db, "instruction-pending-only", "pending", "")
	groupID := insertTargetTestGroup(t, db, "Pending only", "static")
	addTargetTestMembership(t, db, groupID, "instruction-pending-only")
	createdRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token",
		`{"name":"Pending test","description":"","action":"inventory.refresh","payload":{}}`,
		http.StatusCreated)
	var created struct {
		InstructionID string `json:"instruction_id"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+created.InstructionID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"group_ids":[`+strconv.FormatInt(groupID, 10)+"]}",
		http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+created.InstructionID+"/dispatch", "admin-test-token",
		`{"revision_number":99,"device_ids":["instruction-pending-only"]}`,
		http.StatusNotFound)
	performRequest(t, handler, http.MethodGet, "/api/v1/instructions/missing",
		"admin-test-token", "", http.StatusNotFound)

	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 {
		t.Fatalf("invalid instruction dispatch created %d execution jobs", jobs)
	}

	var schemaVersion int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&schemaVersion); err != nil {
		t.Fatal(err)
	}
	if schemaVersion < 26 {
		t.Fatalf("schema version = %d, want at least 26", schemaVersion)
	}

	// The migration must retain valid FK metadata for revision-to-instruction and
	// dispatch-to-job references.
	fkRows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var foreignKeyID int64
		if err := fkRows.Scan(&table, &rowID, &parent, &foreignKeyID); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("foreign-key violation: table=%q rowid=%v parent=%q fk=%d",
			table, rowID, parent, foreignKeyID)
	}
	if err := fkRows.Err(); err != nil {
		t.Fatal(err)
	}
}
