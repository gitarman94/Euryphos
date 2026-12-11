package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestP74AdministrativeOperationsRejectUnauthenticatedRequests(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "55555555-5555-4555-8555-555555555555", "approved", "")
	insertTargetTestDevice(t, db, "66666666-6666-4666-8666-666666666666", "approved", "")
	setTargetTestOSFamily(t, db, "55555555-5555-4555-8555-555555555555", "linux")
	setTargetTestOSFamily(t, db, "66666666-6666-4666-8666-666666666666", "linux")
	groupID := insertTargetTestGroup(t, db, "P7.4 Authorization Fleet", "static")
	addTargetTestMembership(t, db, groupID, "55555555-5555-4555-8555-555555555555")

	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, _ := createPolicyAssignmentPlanTestPolicy(t, handler)
	planID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, groupID, "55555555-5555-4555-8555-555555555555")
	assigned := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	assignmentID := readJSONText(t, assigned, "assignment_id")

	deployment := performRequest(t, handler, http.MethodPost,
		"/api/v1/actions/inventory.refresh/deployments", "admin-test-token",
		"{\"revision_number\":1,\"device_ids\":[\"55555555-5555-4555-8555-555555555555\"]}", http.StatusCreated)
	deploymentID := readJSONText(t, deployment, "deployment_id")
	job := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		"{\"action\":\"inventory.refresh\",\"device_ids\":[\"66666666-6666-4666-8666-666666666666\"]}", http.StatusAccepted)
	jobID := readJSONText(t, job, "job_id")
	if deploymentID == "" || jobID == "" || assignmentID == "" {
		t.Fatalf("authorization fixtures deployment=%s job=%s assignment=%s", deployment, job, assigned)
	}

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/groups", ""},
		{http.MethodPost, "/api/v1/groups", "{\"name\":\"No Auth\",\"group_type\":\"static\"}"},
		{http.MethodPut, "/api/v1/groups/" + strconv.FormatInt(groupID, 10), "{\"name\":\"No Auth\",\"group_type\":\"static\"}"},
		{http.MethodDelete, "/api/v1/groups/" + strconv.FormatInt(groupID, 10), ""},
		{http.MethodGet, "/api/v1/groups/" + strconv.FormatInt(groupID, 10) + "/members", ""},
		{http.MethodPost, "/api/v1/groups/" + strconv.FormatInt(groupID, 10) + "/members", "{\"device_ids\":[\"66666666-6666-4666-8666-666666666666\"]}"},
		{http.MethodDelete, "/api/v1/groups/" + strconv.FormatInt(groupID, 10) + "/members/55555555-5555-4555-8555-555555555555", ""},
		{http.MethodPost, "/api/v1/devices/55555555-5555-4555-8555-555555555555/merge", "{\"canonical_device_id\":\"66666666-6666-4666-8666-666666666666\"}"},
		{http.MethodPost, "/api/v1/devices/55555555-5555-4555-8555-555555555555/revoke", "{}"},
		{http.MethodPost, "/api/v1/actions/inventory.refresh/deployments", "{\"revision_number\":1,\"device_ids\":[\"55555555-5555-4555-8555-555555555555\"]}"},
		{http.MethodPost, "/api/v1/deployments/" + deploymentID + "/activate", "{}"},
		{http.MethodPost, "/api/v1/deployments/" + deploymentID + "/cancel", "{\"reason\":\"Unauthenticated cancellation attempt.\"}"},
		{http.MethodGet, "/api/v1/deployments/" + deploymentID + "/recovery", ""},
		{http.MethodGet, "/api/v1/deployments/" + deploymentID, ""},
		{http.MethodGet, "/api/v1/policies", ""},
		{http.MethodPost, "/api/v1/policies/" + policyID + "/assignment-plans", "{\"revision_number\":1,\"device_ids\":[\"55555555-5555-4555-8555-555555555555\"]}"},
		{http.MethodGet, "/api/v1/policy-assignment-plans", ""},
		{http.MethodGet, "/api/v1/policy-assignment-plans/" + planID, ""},
		{http.MethodPost, "/api/v1/policy-assignment-plans/" + planID + "/assign", "{}"},
		{http.MethodGet, "/api/v1/policy-assignments", ""},
		{http.MethodGet, "/api/v1/policy-assignments/" + assignmentID, ""},
		{http.MethodPost, "/api/v1/policy-assignments/" + assignmentID + "/withdraw", "{\"reason\":\"Unauthenticated withdrawal attempt.\"}"},
		{http.MethodPost, "/api/v1/jobs/" + jobID + "/force-cancel", "{\"reason\":\"Unauthenticated cancellation attempt.\"}"},
		{http.MethodPost, "/api/v1/jobs/" + jobID + "/targets/66666666-6666-4666-8666-666666666666/retry", "{\"expected_claim_id\":\"11111111-1111-4111-8111-111111111111\",\"reason\":\"Unauthenticated retry attempt.\",\"confirm\":true,\"confirm_previous_execution_stopped\":true}"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			performRequest(t, handler, tc.method, tc.path, "", tc.body, http.StatusUnauthorized)
		})
	}
}

func TestP74DeviceCredentialsCannotCrossDeviceBoundaries(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceA = "p74-cross-device-a"
	const deviceB = "p74-cross-device-b"
	const tokenA = "p74-device-a-secret"
	const tokenB = "p74-device-b-secret"
	insertTargetTestDevice(t, db, deviceA, "approved", "")
	insertTargetTestDevice(t, db, deviceB, "approved", "")
	setTargetTestOSFamily(t, db, deviceA, "linux")
	setTargetTestOSFamily(t, db, deviceB, "linux")
	setQuestionTestDeviceToken(t, db, deviceA, tokenA)
	setQuestionTestDeviceToken(t, db, deviceB, tokenB)

	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	created := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		"{\"action\":\"inventory.refresh\",\"device_ids\":[\"p74-cross-device-b\"]}", http.StatusAccepted)
	jobID := readJSONText(t, created, "job_id")
	if jobID == "" {
		t.Fatalf("cross-device Job fixture=%s", created)
	}
	claimID := "11111111-1111-4111-8111-111111111111"

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/devices/" + deviceB + "/jobs/next", ""},
		{http.MethodPost, "/api/v1/devices/" + deviceB + "/heartbeat", "{\"hostname\":\"forged-host\"}"},
		{http.MethodPost, "/api/v1/devices/" + deviceB + "/inventory", "{\"category\":\"system\",\"payload\":{\"hostname\":\"forged-host\"}}"},
		{http.MethodPost, "/api/v1/devices/" + deviceB + "/jobs/" + jobID + "/accept", "{\"claim_id\":\"" + claimID + "\",\"acceptance_id\":\"22222222-2222-4222-8222-222222222222\",\"accepted_at\":\"2026-12-10T00:00:00Z\"}"},
		{http.MethodPost, "/api/v1/devices/" + deviceB + "/jobs/" + jobID + "/result", "{\"claim_id\":\"" + claimID + "\",\"status\":\"succeeded\"}"},
		{http.MethodPost, "/api/v1/devices/" + deviceB + "/jobs/" + jobID + "/progress", "{\"claim_id\":\"" + claimID + "\",\"sequence\":1,\"stage\":\"running\"}"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			performRequest(t, handler, tc.method, tc.path, tokenA, tc.body, http.StatusUnauthorized)
		})
	}

	// Claim retirement decisions are available only on authenticated NATS
	// request/reply; the former Agent device-mTLS route must remain absent.
	performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceB+"/jobs/"+jobID+"/claims/"+claimID,
		tokenA, "", http.StatusNotFound)

	// Agent Force Cancel queue and result operations are NATS-only now. Their
	// former HTTPS routes must be absent rather than device-authenticated.
	performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceB+"/force-cancellations", tokenA, "", http.StatusNotFound)
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceB+"/jobs/"+jobID+"/force-cancel-result",
		tokenA, `{"protocol_version":1}`, http.StatusNotFound)

	var status string
	var attempts int
	var acceptedAt sql.NullString
	if err := db.QueryRow("SELECT status,attempt_count,accepted_at FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceB).Scan(&status, &attempts, &acceptedAt); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || attempts != 0 || acceptedAt.Valid {
		t.Fatalf("cross-device requests changed target state: status=%q attempts=%d accepted=%v", status, attempts, acceptedAt.Valid)
	}
	var authFailures int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE actor_type='device' AND actor_id=? AND event_type='auth.device.failure'",
		deviceB).Scan(&authFailures); err != nil {
		t.Fatal(err)
	}
	if authFailures < len(cases) {
		t.Fatalf("cross-device authentication failures were not audited: %d", authFailures)
	}
	_ = tokenB // The second device's distinct credential is part of this boundary fixture.
}

func TestGroupRemovalPreservesDevicePresenceAndHistoricalJobTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceID = "p74-group-removal-device"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	lastSeen := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec("UPDATE devices SET last_seen=? WHERE id=?", lastSeen, deviceID); err != nil {
		t.Fatal(err)
	}
	groupID := insertTargetTestGroup(t, db, "P7.4 Removable Membership", "static")
	addTargetTestMembership(t, db, groupID, deviceID)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	created := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		fmt.Sprintf("{\"action\":\"inventory.refresh\",\"group_ids\":[%d]}", groupID), http.StatusAccepted)
	jobID := readJSONText(t, created, "job_id")
	if jobID == "" {
		t.Fatalf("group-targeted Job=%s", created)
	}
	performRequest(t, handler, http.MethodDelete,
		"/api/v1/groups/"+strconv.FormatInt(groupID, 10)+"/members/"+deviceID,
		"admin-test-token", "", http.StatusOK)

	var membershipCount, historicalTargetCount, historicalSourceCount int
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id=?",
		groupID, deviceID).Scan(&membershipCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&historicalTargetCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id=? AND source_type='group'",
		jobID, deviceID).Scan(&historicalSourceCount); err != nil {
		t.Fatal(err)
	}
	var deviceStatus, storedLastSeen string
	if err := db.QueryRow("SELECT status,last_seen FROM devices WHERE id=?", deviceID).Scan(&deviceStatus, &storedLastSeen); err != nil {
		t.Fatal(err)
	}
	if membershipCount != 0 || historicalTargetCount != 1 || historicalSourceCount != 1 ||
		deviceStatus != "approved" || storedLastSeen != lastSeen {
		t.Fatalf("membership removal changed more than membership: membership=%d targets=%d sources=%d status=%q last_seen=%q",
			membershipCount, historicalTargetCount, historicalSourceCount, deviceStatus, storedLastSeen)
	}
	resolution, err := resolveDeviceTargets(t.Context(), db, nil, []int64{groupID})
	if err != nil {
		t.Fatalf("resolve group after removal: %v", err)
	}
	if len(resolution.DeviceIDs) != 0 {
		t.Fatalf("removed device remained in future group target resolution: %v", resolution.DeviceIDs)
	}
}
