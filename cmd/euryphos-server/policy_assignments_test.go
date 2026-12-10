package main

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func createPolicyAssignmentPlanForLifecycleTest(t *testing.T, handler http.Handler, policyID string, groupID int64, directIDs ...string) string {
	t.Helper()
	deviceJSON := "["
	for i, id := range directIDs {
		if i > 0 {
			deviceJSON += ","
		}
		encoded, err := json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		deviceJSON += string(encoded)
	}
	deviceJSON += "]"
	body := `{"revision_number":1,"device_ids":` + deviceJSON
	if groupID > 0 {
		body += `,"group_ids":[` + strconv.FormatInt(groupID, 10) + `]`
	}
	body += "}"
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans",
		"admin-test-token", body, http.StatusCreated)
	var created struct {
		ID string `json:"assignment_plan_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" {
		t.Fatalf("assignment plan response=%s err=%v", raw, err)
	}
	return created.ID
}

func TestPolicyAssignmentLifecyclePreservesPlanSnapshotAndWithdrawsOnce(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "11111111-1111-4111-8111-111111111111", "approved", "")
	insertTargetTestDevice(t, db, "22222222-2222-4222-8222-222222222222", "approved", "")
	insertTargetTestDevice(t, db, "33333333-3333-4333-8333-333333333333", "approved", "")
	groupID := insertTargetTestGroup(t, db, "Policy Fleet Snapshot", "static")
	addTargetTestMembership(t, db, groupID, "11111111-1111-4111-8111-111111111111")
	addTargetTestMembership(t, db, groupID, "22222222-2222-4222-8222-222222222222")

	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, revisionID := createPolicyAssignmentPlanTestPolicy(t, handler)
	planID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, groupID, "11111111-1111-4111-8111-111111111111")

	// The assignment must use the original plan snapshot, not current group membership.
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=?", groupID); err != nil {
		t.Fatal(err)
	}
	addTargetTestMembership(t, db, groupID, "33333333-3333-4333-8333-333333333333")
	if _, err := db.Exec("UPDATE machine_groups SET name='Renamed Fleet' WHERE id=?", groupID); err != nil {
		t.Fatal(err)
	}

	assignedRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assigned struct {
		ID                 string `json:"assignment_id"`
		PlanID             string `json:"plan_id"`
		PolicyID           string `json:"policy_id"`
		RevisionID         string `json:"policy_revision_id"`
		Status             string `json:"status"`
		TargetCount        int64  `json:"target_count"`
		GroupCount         int64  `json:"group_count"`
		EnforcementStarted bool   `json:"enforcement_started"`
		EvaluationStatus   string `json:"evaluation_status"`
		AlreadyAssigned    bool   `json:"already_assigned"`
	}
	if err := json.Unmarshal(assignedRaw, &assigned); err != nil || assigned.ID == "" ||
		assigned.PlanID != planID || assigned.PolicyID != policyID || assigned.RevisionID != revisionID ||
		assigned.Status != "assigned" || assigned.TargetCount != 2 || assigned.GroupCount != 1 ||
		assigned.EnforcementStarted || assigned.EvaluationStatus != "not_implemented" || assigned.AlreadyAssigned {
		t.Fatalf("Policy assignment response=%s err=%v", assignedRaw, err)
	}

	// Repeating assignment is idempotent and returns the same lifecycle record.
	repeatedRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusOK)
	var repeated struct {
		ID              string `json:"assignment_id"`
		AlreadyAssigned bool   `json:"already_assigned"`
		Status          string `json:"status"`
	}
	if err := json.Unmarshal(repeatedRaw, &repeated); err != nil ||
		repeated.ID != assigned.ID || !repeated.AlreadyAssigned || repeated.Status != "assigned" {
		t.Fatalf("repeated Policy assignment=%s err=%v", repeatedRaw, err)
	}

	detailRaw := performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignments/"+assigned.ID,
		"admin-test-token", "", http.StatusOK)
	var detail struct {
		Assignment struct {
			ID                 string `json:"id"`
			PlanID             string `json:"plan_id"`
			PolicyRevisionID   string `json:"policy_revision_id"`
			Status             string `json:"status"`
			TargetCount        int    `json:"target_count"`
			EnforcementStarted bool   `json:"enforcement_started"`
		} `json:"assignment"`
		Groups []struct {
			ID   int64  `json:"group_id"`
			Name string `json:"group_name"`
		} `json:"groups"`
		Targets []struct {
			DeviceID string `json:"device_id"`
			Status   string `json:"status"`
			Sources  []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"sources"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil || detail.Assignment.ID != assigned.ID ||
		detail.Assignment.PlanID != planID || detail.Assignment.PolicyRevisionID != revisionID ||
		detail.Assignment.Status != "assigned" || detail.Assignment.TargetCount != 2 ||
		detail.Assignment.EnforcementStarted || len(detail.Groups) != 1 || len(detail.Targets) != 2 {
		t.Fatalf("Policy assignment detail=%s err=%v", detailRaw, err)
	}
	if detail.Groups[0].ID != groupID || detail.Groups[0].Name != "Policy Fleet Snapshot" {
		t.Fatalf("assignment must retain original group-name snapshot: %+v", detail.Groups)
	}
	foundA, foundB, foundC := false, false, false
	for _, target := range detail.Targets {
		if target.Status != "assigned" {
			t.Fatalf("new assignment target status=%q", target.Status)
		}
		switch target.DeviceID {
		case "11111111-1111-4111-8111-111111111111":
			foundA = len(target.Sources) == 2
		case "22222222-2222-4222-8222-222222222222":
			foundB = len(target.Sources) == 1 && target.Sources[0].Type == "group"
		case "33333333-3333-4333-8333-333333333333":
			foundC = true
		}
	}
	if !foundA || !foundB || foundC {
		t.Fatalf("assignment target/provenance did not preserve plan snapshot: %+v", detail.Targets)
	}

	// A fresh plan observes the changed membership. The original assignment does not.
	nextPlanID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, groupID)
	nextRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+nextPlanID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var next struct {
		ID          string `json:"assignment_id"`
		TargetCount int64  `json:"target_count"`
	}
	if err := json.Unmarshal(nextRaw, &next); err != nil || next.ID == "" || next.TargetCount != 1 {
		t.Fatalf("new Policy assignment must use new group membership: %s err=%v", nextRaw, err)
	}
	var nextTarget string
	if err := db.QueryRow("SELECT device_id FROM policy_assignment_targets WHERE assignment_id=?", next.ID).Scan(&nextTarget); err != nil {
		t.Fatal(err)
	}
	if nextTarget != "33333333-3333-4333-8333-333333333333" {
		t.Fatalf("new plan selected %q; want changed member 33333333-3333-4333-8333-333333333333", nextTarget)
	}

	// Withdrawal is explicit, audited and one-way for both assignment and targets.
	withdrawBody := `{"reason":"Retiring this policy assignment after review"}`
	withdrawRaw := performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignments/"+assigned.ID+"/withdraw",
		"admin-test-token", withdrawBody, http.StatusOK)
	var withdrawn struct {
		ID                 string `json:"assignment_id"`
		Status             string `json:"status"`
		TargetCount        int64  `json:"target_count"`
		EnforcementStarted bool   `json:"enforcement_started"`
	}
	if err := json.Unmarshal(withdrawRaw, &withdrawn); err != nil || withdrawn.ID != assigned.ID ||
		withdrawn.Status != "withdrawn" || withdrawn.TargetCount != 2 || withdrawn.EnforcementStarted {
		t.Fatalf("withdrawal response=%s err=%v", withdrawRaw, err)
	}
	var withdrawnTargets int
	if err := db.QueryRow("SELECT count(*) FROM policy_assignment_targets WHERE assignment_id=? AND status='withdrawn'",
		assigned.ID).Scan(&withdrawnTargets); err != nil || withdrawnTargets != 2 {
		t.Fatalf("withdrawn targets=%d err=%v", withdrawnTargets, err)
	}
	repeatWithdrawRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignments/"+assigned.ID+"/withdraw", "admin-test-token", withdrawBody, http.StatusOK)
	var repeatedWithdrawn struct {
		ID              string `json:"assignment_id"`
		Status          string `json:"status"`
		AlreadyAssigned bool   `json:"already_assigned"`
	}
	if err := json.Unmarshal(repeatWithdrawRaw, &repeatedWithdrawn); err != nil ||
		repeatedWithdrawn.ID != assigned.ID || repeatedWithdrawn.Status != "withdrawn" {
		t.Fatalf("repeated withdrawal=%s err=%v", repeatWithdrawRaw, err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignment-plans/"+planID+"/assign",
		"admin-test-token", "{}", http.StatusConflict)

	var jobs, assignedAudit, withdrawnAudit int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_log WHERE event_type='policy.assignment.assigned'`).Scan(&assignedAudit); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_log WHERE event_type='policy.assignment.withdrawn' AND target_id=?`, assigned.ID).Scan(&withdrawnAudit); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || assignedAudit != 2 || withdrawnAudit != 1 {
		t.Fatalf("Policy lifecycle jobs/audits=%d/%d/%d", jobs, assignedAudit, withdrawnAudit)
	}
}

func TestPolicyAssignmentLifecycleAuthorizationAndValidation(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "44444444-4444-4444-8444-444444444444", "approved", "")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, _ := createPolicyAssignmentPlanTestPolicy(t, handler)
	planID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, 0, "44444444-4444-4444-8444-444444444444")

	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignment-plans/"+planID+"/assign", "", "{}", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignments", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignments/missing", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignments/missing/withdraw", "", `{"reason":"valid enough reason"}`, http.StatusUnauthorized)

	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignment-plans/missing/assign",
		"admin-test-token", "{}", http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignments/missing/withdraw",
		"admin-test-token", `{"reason":"valid enough reason"}`, http.StatusNotFound)
	assignedRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assigned struct {
		ID string `json:"assignment_id"`
	}
	if err := json.Unmarshal(assignedRaw, &assigned); err != nil || assigned.ID == "" {
		t.Fatalf("assignment response=%s err=%v", assignedRaw, err)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignments/"+assigned.ID+"/withdraw",
		"admin-test-token", `{"reason":"short"}`, http.StatusBadRequest)

	listRaw := performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignments",
		"admin-test-token", "", http.StatusOK)
	var list struct {
		Count int `json:"count"`
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRaw, &list); err != nil || list.Count != 1 ||
		len(list.Items) != 1 || list.Items[0].ID != assigned.ID || list.Items[0].Status != "assigned" {
		t.Fatalf("assignment list=%s err=%v", listRaw, err)
	}
	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("authorization/validation path created Jobs=%d err=%v", jobs, err)
	}
}

func TestPolicyAssignmentLifecycleSchemaAndOneWayTriggers(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat schema migration: %v", err)
	}
	var version int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 37 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, name := range []string{"policy_assignments", "policy_assignment_targets", "nats_policy_wake_outbox"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %q count=%d err=%v", name, count, err)
		}
	}
	for _, name := range []string{
		"trg_policy_assignments_immutable_identity",
		"trg_policy_assignments_one_way_withdrawal",
		"trg_policy_assignments_immutable_delete",
		"trg_policy_assignment_targets_one_way_withdrawal",
		"trg_policy_assignment_targets_immutable_delete",
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("trigger %q count=%d err=%v", name, count, err)
		}
	}
}


func TestActivePolicyAssignmentKeepsFrozenTargetsAfterDynamicMembershipChanges(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceA = "11111111-1111-4111-8111-111111111111"
	const deviceB = "22222222-2222-4222-8222-222222222222"
	const deviceC = "33333333-3333-4333-8333-333333333333"
	for _, id := range []string{deviceA, deviceB, deviceC} {
		insertTargetTestDevice(t, db, id, "approved", "")
	}
	setTargetTestOSFamily(t, db, deviceA, "linux")
	setTargetTestOSFamily(t, db, deviceB, "linux")
	setTargetTestOSFamily(t, db, deviceC, "windows")

	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	groupRaw := performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		"{\"name\":\"Dynamic Policy Fleet\",\"group_type\":\"dynamic\",\"match_operator\":\"all\",\"rules\":[{\"field\":\"os_family\",\"operator\":\"eq\",\"value\":\"linux\"}]}",
		http.StatusCreated)
	var group struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(groupRaw, &group); err != nil || group.ID < 1 {
		t.Fatalf("dynamic group create=%s err=%v", groupRaw, err)
	}

	policyID, revisionID := createPolicyAssignmentPlanTestPolicy(t, handler)
	planID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, group.ID)
	assignedRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assigned struct {
		ID string `json:"assignment_id"`
	}
	if err := json.Unmarshal(assignedRaw, &assigned); err != nil || assigned.ID == "" {
		t.Fatalf("Policy assignment=%s err=%v", assignedRaw, err)
	}

	assertSnapshot := func(deviceID string, wantAssignmentIDs ...string) {
		t.Helper()
		request := natsPolicySyncRequest{
			ProtocolVersion: natsWorkMessageVersion,
			Type:            natsPolicySyncRequestType,
			MessageID:       uuid(),
			DeviceID:        deviceID,
			RequestedAt:     time.Now().UTC(),
		}
		snapshot, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, request)
		if status != http.StatusOK || code != "" {
			t.Fatalf("Policy sync snapshot for %s status=%d code=%q", deviceID, status, code)
		}
		got := make([]string, 0, len(snapshot.Policies))
		for _, item := range snapshot.Policies {
			got = append(got, item.AssignmentID)
			if item.PolicyRevisionID != revisionID || item.PolicyID != policyID {
				t.Errorf("device %s received an unpinned Policy revision: %+v", deviceID, item)
			}
		}
		want := make([]string, len(wantAssignmentIDs))
		copy(want, wantAssignmentIDs)
		sort.Strings(got)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("device %s Policy assignments=%v, want %v", deviceID, got, want)
		}
	}

	// Membership edits after assignment do not transfer an active assignment.
	if _, err := db.Exec("UPDATE devices SET os_family='windows' WHERE id=?", deviceA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE devices SET os_family='linux' WHERE id=?", deviceC); err != nil {
		t.Fatal(err)
	}
	server := &Server{db: db}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := server.refreshDynamicMemberships(context.Background(), tx, deviceA); err != nil {
		_ = tx.Rollback()
		t.Fatalf("refresh removed dynamic membership: %v", err)
	}
	if err := server.refreshDynamicMemberships(context.Background(), tx, deviceC); err != nil {
		_ = tx.Rollback()
		t.Fatalf("refresh added dynamic membership: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	assertSnapshot(deviceA, assigned.ID)
	assertSnapshot(deviceB, assigned.ID)
	assertSnapshot(deviceC)

	// A later plan sees B/C as current members. The earlier assignment remains
	// bound to A/B and is not reconciled to the new group state.
	nextPlanID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, group.ID)
	nextRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+nextPlanID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var next struct {
		ID string `json:"assignment_id"`
	}
	if err := json.Unmarshal(nextRaw, &next); err != nil || next.ID == "" || next.ID == assigned.ID {
		t.Fatalf("new assignment=%s", nextRaw)
	}
	assertSnapshot(deviceA, assigned.ID)
	assertSnapshot(deviceB, assigned.ID, next.ID)
	assertSnapshot(deviceC, next.ID)

	// Revocation prevents future synchronization but does not erase assignment
	// target history. A future plan will also exclude the revoked device.
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+deviceB+"/revoke",
		"admin-test-token", "{}", http.StatusOK)
	request := natsPolicySyncRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncRequestType,
		MessageID:       uuid(),
		DeviceID:        deviceB,
		RequestedAt:     time.Now().UTC(),
	}
	if _, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, request); status != http.StatusForbidden || code != "device_not_eligible" {
		t.Fatalf("revoked device Policy sync status/code=%d/%q", status, code)
	}
	var preserved int
	if err := db.QueryRow("SELECT count(*) FROM policy_assignment_targets WHERE assignment_id=? AND device_id=? AND status='assigned'",
		assigned.ID, deviceB).Scan(&preserved); err != nil || preserved != 1 {
		t.Fatalf("revocation rewrote historical Policy assignment target: count=%d err=%v", preserved, err)
	}
	resolution, err := resolveDeviceTargets(context.Background(), db, nil, []int64{group.ID})
	if err != nil {
		t.Fatalf("resolve dynamic group after device revocation: %v", err)
	}
	if !reflect.DeepEqual(resolution.DeviceIDs, []string{deviceC}) {
		t.Fatalf("revoked device remained eligible for future dynamic-group targeting: %v", resolution.DeviceIDs)
	}
}
