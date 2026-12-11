package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

func TestActionDeploymentActivationDispatchesPinnedReadOnlyAction(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID, token = "action-deployment-device", "action-deployment-device-token"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	setQuestionTestDeviceToken(t, db, deviceID, token)
	groupID := insertTargetTestGroup(t, db, "Action Deployment Fleet", "static")
	addTargetTestMembership(t, db, groupID, deviceID)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))

	var actionRevisionID string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='patch.scan' AND revision_number=1").Scan(&actionRevisionID); err != nil {
		t.Fatal(err)
	}
	requestBody := fmt.Sprintf("{\"revision_number\":1,\"device_ids\":[%q],\"group_ids\":[%d]}", deviceID, groupID)
	planned := performRequest(t, handler, http.MethodPost, "/api/v1/actions/patch.scan/deployments",
		"admin-test-token", requestBody, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	if deploymentID == "" || readJSONText(t, planned, "status") != "planned" {
		t.Fatalf("Action Deployment plan=%s", planned)
	}

	activated := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", "{}", http.StatusAccepted)
	dispatchID, jobID := readJSONText(t, activated, "action_dispatch_id"), readJSONText(t, activated, "job_id")
	if dispatchID == "" || jobID == "" ||
		readJSONText(t, activated, "action_id") != "patch.scan" ||
		readJSONText(t, activated, "action_revision_id") != actionRevisionID ||
		readJSONText(t, activated, "job_status") != "queued" {
		t.Fatalf("Action Deployment activation=%s", activated)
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
		t.Fatalf("Action Job target/provenance/outbox counts=%d/%d/%d/%d", targetCount, sourceCount, groupCount, outboxCount)
	}
	var commonExecutionCount int
	if err := db.QueryRow(`SELECT count(*) FROM instruction_executions
		WHERE source_type='action' AND source_id='patch.scan' AND source_revision_id=?
			AND deployment_id=? AND job_id=? AND device_id=?`,
		actionRevisionID, deploymentID, jobID, deviceID).Scan(&commonExecutionCount); err != nil || commonExecutionCount != 1 {
		t.Fatalf("Action Deployment common execution count=%d err=%v", commonExecutionCount, err)
	}
	commonResults := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?deployment_id="+deploymentID,
		"admin-test-token", "", http.StatusOK)
	var commonItems []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, commonResults, "items"), &commonItems); err != nil ||
		len(commonItems) != 1 || readJSONText(t, commonItems[0], "source_type") != "action" ||
		readJSONText(t, commonItems[0], "action_revision_id") != actionRevisionID {
		t.Fatalf("Action Deployment common Results=%s err=%v", commonResults, err)
	}
	var storedAction, storedRevision, storedPayload string
	var storedRevisionNumber int64
	if err := db.QueryRow("SELECT action_id,action_revision_id,revision_number FROM action_deployment_dispatches WHERE id=?", dispatchID).
		Scan(&storedAction, &storedRevision, &storedRevisionNumber); err != nil {
		t.Fatal(err)
	}
	if storedAction != "patch.scan" || storedRevision != actionRevisionID || storedRevisionNumber != 1 {
		t.Fatalf("Action dispatch revision pin=%q/%q/%d", storedAction, storedRevision, storedRevisionNumber)
	}
	if err := db.QueryRow("SELECT action,payload FROM jobs WHERE id=?", jobID).Scan(&storedAction, &storedPayload); err != nil {
		t.Fatal(err)
	}
	if storedAction != "patch.scan" || storedPayload != "{}" {
		t.Fatalf("Action Deployment Job=%q payload=%q", storedAction, storedPayload)
	}

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/deployments/"+deploymentID,
		"admin-test-token", "", http.StatusOK)
	deployment := readJSONField(t, detail, "deployment")
	var executionStarted bool
	if err := json.Unmarshal(readJSONField(t, deployment, "execution_started"), &executionStarted); err != nil ||
		!executionStarted || readJSONText(t, deployment, "action_dispatch_id") != dispatchID ||
		readJSONText(t, deployment, "job_id") != jobID || readJSONText(t, deployment, "job_status") != "queued" {
		t.Fatalf("Deployment did not expose Action execution state: %s", detail)
	}
	list := performRequest(t, handler, http.MethodGet, "/api/v1/deployments", "admin-test-token", "", http.StatusOK)
	itemsRaw := readJSONField(t, list, "items")
	var items []json.RawMessage
	if err := json.Unmarshal(itemsRaw, &items); err != nil || len(items) != 1 ||
		readJSONText(t, items[0], "action_dispatch_id") != dispatchID {
		t.Fatalf("Deployment list did not expose Action execution state: %s err=%v", list, err)
	}

	// Activation replay returns the same immutable dispatch and does not create a second Job.
	replayed := performRequest(t, handler, http.MethodPost, "/api/v1/deployments/"+deploymentID+"/activate",
		"admin-test-token", "{}", http.StatusOK)
	var alreadyStarted bool
	if err := json.Unmarshal(readJSONField(t, replayed, "already_started"), &alreadyStarted); err != nil ||
		!alreadyStarted || readJSONText(t, replayed, "action_dispatch_id") != dispatchID ||
		readJSONText(t, replayed, "job_id") != jobID {
		t.Fatalf("Action Deployment activation replay=%s", replayed)
	}
	var jobCount, dispatchCount int
	if err := db.QueryRow("SELECT count(*) FROM jobs WHERE id=?", jobID).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM action_deployment_dispatches WHERE deployment_id=?", deploymentID).Scan(&dispatchCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 1 || dispatchCount != 1 {
		t.Fatalf("activation replay duplicated work: jobs=%d dispatches=%d", jobCount, dispatchCount)
	}
	if _, err := db.Exec("UPDATE action_deployment_dispatches SET revision_number=2 WHERE id=?", dispatchID); err == nil {
		t.Fatal("Action Deployment dispatch update was not blocked")
	}
	if _, err := db.Exec("DELETE FROM action_deployment_dispatches WHERE id=?", dispatchID); err == nil {
		t.Fatal("Action Deployment dispatch deletion was not blocked")
	}

	next := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+deviceID+"/jobs/next",
		token, "", http.StatusOK)
	nextJob := readJSONField(t, next, "job")
	if string(nextJob) == "null" || readJSONText(t, nextJob, "action") != "patch.scan" {
		t.Fatalf("Agent did not receive Action Deployment Job: %s", next)
	}
}

func TestActionDeploymentActivationFailsClosedForPayloadAndApprovalRequirements(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "action-deployment-gated", "approved", "")
	setTargetTestOSFamily(t, db, "action-deployment-gated", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	for _, tc := range []struct {
		actionID string
		wantErr  string
	}{
		{actionID: "service.control", wantErr: "action_deployment_payload_required"},
		{actionID: "patch.install", wantErr: "action_deployment_approval_policy_required"},
	} {
		t.Run(tc.actionID, func(t *testing.T) {
			planned := performRequest(t, handler, http.MethodPost,
				"/api/v1/actions/"+tc.actionID+"/deployments", "admin-test-token",
				"{\"revision_number\":1,\"device_ids\":[\"action-deployment-gated\"]}", http.StatusCreated)
			deploymentID := readJSONText(t, planned, "deployment_id")
			raw := performRequest(t, handler, http.MethodPost,
				"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", "{}", http.StatusConflict)
			if readJSONText(t, raw, "error") != tc.wantErr {
				t.Fatalf("Action Deployment activation error=%s want=%s", raw, tc.wantErr)
			}
		})
	}
	// An explicitly configured Action approval requirement is honored even for
	// an otherwise read-only Action Deployment.
	var inventoryRevision string
	if err := db.QueryRow("SELECT id FROM action_revisions WHERE action_id='inventory.refresh' AND revision_number=1").Scan(&inventoryRevision); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE action_revisions SET approval_required=1 WHERE id=?", inventoryRevision); err != nil {
		t.Fatal(err)
	}
	planned := performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/inventory.refresh/deployments", "admin-test-token",
		"{\"revision_number\":1,\"device_ids\":[\"action-deployment-gated\"]}", http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	raw := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", "{}", http.StatusConflict)
	if readJSONText(t, raw, "error") != "action_approval_required" {
		t.Fatalf("explicit Action approval requirement was ignored: %s", raw)
	}

	var jobCount, dispatchCount int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM action_deployment_dispatches").Scan(&dispatchCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 0 || dispatchCount != 0 {
		t.Fatalf("gated Action Deployments created work: jobs=%d dispatches=%d", jobCount, dispatchCount)
	}
}

func TestActionDeploymentExecutionSchemaVersionAndRepeatableUpgrade(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	var version int
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 34 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, item := range []struct{ kind, name string }{
		{"table", "action_deployment_dispatches"},
		{"index", "idx_action_deployment_dispatches_history"},
		{"trigger", "trg_action_deployment_dispatches_immutable_update"},
		{"trigger", "trg_action_deployment_dispatches_immutable_delete"},
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type=? AND name=?", item.kind, item.name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("schema object %s/%s count=%d err=%v", item.kind, item.name, count, err)
		}
	}
	if _, err := db.Exec("DROP TABLE action_deployment_dispatches"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version=34"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat additive Action Deployment schema upgrade: %v", err)
	}
	var tableCount int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='action_deployment_dispatches'").Scan(&tableCount); err != nil || tableCount != 1 {
		t.Fatalf("Action Deployment dispatch table after upgrade=%d err=%v", tableCount, err)
	}
}
