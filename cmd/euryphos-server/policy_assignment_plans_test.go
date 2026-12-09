package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

func createPolicyAssignmentPlanTestPolicy(t *testing.T, handler http.Handler) (string, string) {
	t.Helper()
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/policies", "admin-test-token",
		`{"name":"Endpoint baseline","definition":{"mode":"validate_only","checks":[{"id":"firewall","enabled":true}]}}`, http.StatusCreated)
	var created struct {
		ID         string `json:"policy_id"`
		RevisionID string `json:"revision_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" || created.RevisionID == "" {
		t.Fatalf("Policy create=%s err=%v", raw, err)
	}
	return created.ID, created.RevisionID
}

func TestPolicyAssignmentPlanSnapshotsExactRevisionAndOptionalGroupTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "policy-direct", "approved", "")
	insertTargetTestDevice(t, db, "policy-shared", "approved", "")
	insertTargetTestDevice(t, db, "policy-group-only", "approved", "")
	insertTargetTestDevice(t, db, "policy-added-later", "approved", "")
	groupID := insertTargetTestGroup(t, db, "Policy Fleet", "dynamic")
	emptyGroupID := insertTargetTestGroup(t, db, "Empty Policy Fleet", "static")
	addTargetTestMembership(t, db, groupID, "policy-shared")
	addTargetTestMembership(t, db, groupID, "policy-group-only")

	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, firstRevisionID := createPolicyAssignmentPlanTestPolicy(t, handler)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/revisions", "admin-test-token",
		`{"definition":{"mode":"validate_and_fix","checks":[{"id":"firewall","enabled":true}]}}`, http.StatusCreated)

	body := `{"revision_number":1,"device_ids":["policy-direct","policy-shared","policy-direct"],"group_ids":[` +
		strconv.FormatInt(groupID, 10) + "," + strconv.FormatInt(emptyGroupID, 10) + "]}"
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans",
		"admin-test-token", body, http.StatusCreated)
	var created struct {
		ID                 string `json:"assignment_plan_id"`
		PolicyID           string `json:"policy_id"`
		RevisionID         string `json:"policy_revision_id"`
		RevisionNumber     int64  `json:"revision_number"`
		Status             string `json:"status"`
		TargetCount        int    `json:"target_count"`
		GroupCount         int    `json:"group_count"`
		EnforcementStarted bool   `json:"enforcement_started"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" ||
		created.PolicyID != policyID || created.RevisionID != firstRevisionID ||
		created.RevisionNumber != 1 || created.Status != "planned" ||
		created.TargetCount != 3 || created.GroupCount != 2 || created.EnforcementStarted {
		t.Fatalf("Policy assignment plan create=%s err=%v", raw, err)
	}

	var storedPolicyID, storedRevisionID, storedStatus string
	var storedRevision int64
	if err := db.QueryRow(`SELECT policy_id,policy_revision_id,revision_number,status
		FROM policy_assignment_plans WHERE id=?`, created.ID).Scan(
		&storedPolicyID, &storedRevisionID, &storedRevision, &storedStatus,
	); err != nil {
		t.Fatal(err)
	}
	if storedPolicyID != policyID || storedRevisionID != firstRevisionID ||
		storedRevision != 1 || storedStatus != "planned" {
		t.Fatalf("stored Policy assignment plan pin=%q/%q/%d/%q",
			storedPolicyID, storedRevisionID, storedRevision, storedStatus)
	}

	var targets, sources, groups int
	for query, destination := range map[string]*int{
		"SELECT count(*) FROM policy_assignment_plan_targets WHERE plan_id=?": &targets,
		"SELECT count(*) FROM policy_assignment_plan_target_sources WHERE plan_id=?": &sources,
		"SELECT count(*) FROM policy_assignment_plan_groups WHERE plan_id=?": &groups,
	} {
		if err := db.QueryRow(query, created.ID).Scan(destination); err != nil {
			t.Fatal(err)
		}
	}
	if targets != 3 || sources != 4 || groups != 2 {
		t.Fatalf("Policy assignment snapshot target/source/group counts=%d/%d/%d", targets, sources, groups)
	}
	var sharedSources int
	if err := db.QueryRow(`SELECT count(*) FROM policy_assignment_plan_target_sources
		WHERE plan_id=? AND device_id='policy-shared'`, created.ID).Scan(&sharedSources); err != nil || sharedSources != 2 {
		t.Fatalf("overlapping direct/group source count=%d err=%v", sharedSources, err)
	}

	// Later membership, name and device lifecycle changes do not rewrite plan history.
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=? AND device_id='policy-shared'", groupID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=? AND device_id='policy-group-only'", groupID); err != nil {
		t.Fatal(err)
	}
	addTargetTestMembership(t, db, groupID, "policy-added-later")
	if _, err := db.Exec("UPDATE machine_groups SET name='Renamed Policy Fleet' WHERE id=?", groupID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE devices SET status='revoked',merged_into='policy-direct' WHERE id='policy-shared'"); err != nil {
		t.Fatal(err)
	}

	detailRaw := performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignment-plans/"+created.ID,
		"admin-test-token", "", http.StatusOK)
	var detail struct {
		Plan struct {
			ID                 string `json:"id"`
			PolicyRevisionID   string `json:"policy_revision_id"`
			RevisionNumber     int64  `json:"revision_number"`
			Status             string `json:"status"`
			TargetCount        int    `json:"target_count"`
			GroupCount         int    `json:"group_count"`
			EnforcementStarted bool   `json:"enforcement_started"`
		} `json:"assignment_plan"`
		Groups []struct {
			ID   int64  `json:"group_id"`
			Name string `json:"group_name"`
		} `json:"groups"`
		Targets []struct {
			DeviceID string `json:"device_id"`
			Sources  []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"sources"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil || detail.Plan.ID != created.ID ||
		detail.Plan.PolicyRevisionID != firstRevisionID || detail.Plan.RevisionNumber != 1 ||
		detail.Plan.Status != "planned" || detail.Plan.TargetCount != 3 ||
		detail.Plan.GroupCount != 2 || detail.Plan.EnforcementStarted ||
		len(detail.Groups) != 2 || len(detail.Targets) != 3 {
		t.Fatalf("Policy assignment plan detail=%s err=%v", detailRaw, err)
	}
	groupNames := map[int64]string{}
	for _, group := range detail.Groups {
		groupNames[group.ID] = group.Name
	}
	if groupNames[groupID] != "Policy Fleet" || groupNames[emptyGroupID] != "Empty Policy Fleet" {
		t.Fatalf("Policy group-name snapshots=%v", groupNames)
	}
	foundDirect, foundShared, foundGroupOnly, foundAdded := false, false, false, false
	for _, target := range detail.Targets {
		switch target.DeviceID {
		case "policy-direct":
			foundDirect = len(target.Sources) == 1 && target.Sources[0].Type == "direct"
		case "policy-shared":
			foundShared = len(target.Sources) == 2
		case "policy-group-only":
			foundGroupOnly = len(target.Sources) == 1 && target.Sources[0].Type == "group"
		case "policy-added-later":
			foundAdded = true
		}
	}
	if !foundDirect || !foundShared || !foundGroupOnly || foundAdded {
		t.Fatalf("Policy target/provenance snapshot changed: %+v", detail.Targets)
	}

	listRaw := performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignment-plans",
		"admin-test-token", "", http.StatusOK)
	var list struct {
		Count int `json:"count"`
		Items []struct {
			ID          string `json:"id"`
			TargetCount int64  `json:"target_count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRaw, &list); err != nil || list.Count != 1 || len(list.Items) != 1 ||
		list.Items[0].ID != created.ID || list.Items[0].TargetCount != 3 {
		t.Fatalf("Policy assignment plan list=%s err=%v", listRaw, err)
	}

	for _, statement := range []string{
		"UPDATE policy_assignment_plans SET status='active' WHERE id=?",
		"DELETE FROM policy_assignment_plans WHERE id=?",
		"UPDATE policy_assignment_plan_targets SET device_id='changed' WHERE plan_id=?",
		"DELETE FROM policy_assignment_plan_groups WHERE plan_id=?",
		"UPDATE policy_assignment_plan_target_sources SET source_name='changed' WHERE plan_id=?",
	} {
		if _, err := db.Exec(statement, created.ID); err == nil {
			t.Fatalf("immutable Policy assignment snapshot allowed mutation: %s", statement)
		}
	}
	var jobs, auditCount int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_log
		WHERE target_type='policy_assignment_plan' AND target_id=? AND event_type='policy.assignment.planned'`, created.ID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if jobs != 0 || auditCount != 1 {
		t.Fatalf("Policy assignment plan created Jobs or missed audit: jobs=%d audit=%d", jobs, auditCount)
	}
}

func TestPolicyAssignmentPlanEndpointsRejectUnauthorizedAndInvalidTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, _ := createPolicyAssignmentPlanTestPolicy(t, handler)

	performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignment-plans", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignment-plans/missing", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans", "",
		`{"revision_number":1,"device_ids":["missing"]}`, http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/missing/assignment-plans", "admin-test-token",
		`{"revision_number":1,"device_ids":["missing"]}`, http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans", "admin-test-token",
		`{"revision_number":99,"device_ids":["missing"]}`, http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans", "admin-test-token",
		`{"revision_number":1}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+policyID+"/assignment-plans", "admin-test-token",
		`{"revision_number":1,"group_ids":[999999]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/policy-assignment-plans/missing",
		"admin-test-token", "", http.StatusNotFound)

	var plans, jobs int
	if err := db.QueryRow("SELECT count(*) FROM policy_assignment_plans").Scan(&plans); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if plans != 0 || jobs != 0 {
		t.Fatalf("invalid requests created records: plans=%d jobs=%d", plans, jobs)
	}
}

func TestPolicyAssignmentPlanSchemaVersionAndImmutableTriggers(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatalf("repeat schema migration: %v", err)
	}
	var version int64
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&version); err != nil || version < 30 {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, name := range []string{
		"policy_assignment_plans",
		"policy_assignment_plan_targets",
		"policy_assignment_plan_groups",
		"policy_assignment_plan_target_sources",
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %q count=%d err=%v", name, count, err)
		}
	}
	for _, name := range []string{
		"trg_policy_assignment_plans_immutable_update",
		"trg_policy_assignment_plans_immutable_delete",
		"trg_policy_assignment_plan_targets_immutable_update",
		"trg_policy_assignment_plan_targets_immutable_delete",
		"trg_policy_assignment_plan_groups_immutable_update",
		"trg_policy_assignment_plan_groups_immutable_delete",
		"trg_policy_assignment_plan_sources_immutable_update",
		"trg_policy_assignment_plan_sources_immutable_delete",
	} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='trigger' AND name=?", name).Scan(&count); err != nil || count != 1 {
			t.Fatalf("trigger %q count=%d err=%v", name, count, err)
		}
	}
}
