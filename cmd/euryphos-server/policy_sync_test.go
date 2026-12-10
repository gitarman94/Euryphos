package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestNATSPolicySyncSnapshotUsesOnlyFrozenDeviceAssignments(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const deviceA = "11111111-1111-4111-8111-111111111111"
	const deviceB = "22222222-2222-4222-8222-222222222222"
	insertTargetTestDevice(t, db, deviceA, "approved", "")
	insertTargetTestDevice(t, db, deviceB, "approved", "")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	policyA, revisionA := createPolicyAssignmentPlanTestPolicy(t, handler)
	planA := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyA, 0, deviceA)
	assignedA := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planA+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assignmentA struct {
		ID string \`json:"assignment_id"\`
	}
	if err := json.Unmarshal(assignedA, &assignmentA); err != nil || assignmentA.ID == "" {
		t.Fatalf("decode assignment A: %s err=%v", assignedA, err)
	}

	policyB, _ := createPolicyAssignmentPlanTestPolicy(t, handler)
	planB := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyB, 0, deviceB)
	assignedB := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planB+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assignmentB struct {
		ID string \`json:"assignment_id"\`
	}
	if err := json.Unmarshal(assignedB, &assignmentB); err != nil || assignmentB.ID == "" {
		t.Fatalf("decode assignment B: %s err=%v", assignedB, err)
	}

	requestA := natsPolicySyncRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncRequestType,
		MessageID:       "33333333-3333-4333-8333-333333333333",
		DeviceID:        deviceA,
		RequestedAt:     time.Now().UTC(),
	}
	snapshotA, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, requestA)
	if status != http.StatusOK || code != "" {
		t.Fatalf("build A snapshot status=%d code=%q", status, code)
	}
	if len(snapshotA.Policies) != 1 || snapshotA.Policies[0].AssignmentID != assignmentA.ID ||
		snapshotA.Policies[0].PolicyID != policyA || snapshotA.Policies[0].PolicyRevisionID != revisionA {
		t.Fatalf("device A snapshot contains unexpected assignment/revision: %+v", snapshotA)
	}
	if snapshotA.Digest == "" || snapshotA.GeneratedAt.IsZero() {
		t.Fatalf("device A snapshot omitted digest/time: %+v", snapshotA)
	}
	encoded, err := encodeNATSPolicySyncSnapshot(snapshotA)
	if err != nil {
		t.Fatalf("encode snapshot: %v", err)
	}
	decoded, err := decodeNATSPolicySyncSnapshot(encoded)
	if err != nil || decoded.Digest != snapshotA.Digest || len(decoded.Policies) != 1 {
		t.Fatalf("round-trip snapshot=%+v err=%v", decoded, err)
	}

	requestBytes, err := encodeNATSPolicySyncRequest(requestA)
	if err != nil {
		t.Fatal(err)
	}
	decodedRequest, err := decodeNATSPolicySyncRequest(requestBytes)
	if err != nil || decodedRequest.DeviceID != requestA.DeviceID {
		t.Fatalf("request round-trip=%+v err=%v", decodedRequest, err)
	}
	unchanged := snapshotA
	unchanged.Status = "unchanged"
	unchanged.Unchanged = true
	unchanged.Policies = nil
	unchangedBytes, err := encodeNATSPolicySyncSnapshot(unchanged)
	if err != nil {
		t.Fatalf("encode unchanged response: %v", err)
	}
	if got, err := decodeNATSPolicySyncSnapshot(unchangedBytes); err != nil || !got.Unchanged || len(got.Policies) != 0 {
		t.Fatalf("decode unchanged response=%+v err=%v", got, err)
	}

	// Withdrawal changes the authoritative full snapshot and its digest.
	performRequest(t, handler, http.MethodPost, "/api/v1/policy-assignments/"+assignmentA.ID+"/withdraw",
		"admin-test-token", "{\"reason\":\"Retire this assignment after review\"}", http.StatusOK)
	afterWithdrawal, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, requestA)
	if status != http.StatusOK || code != "" || len(afterWithdrawal.Policies) != 0 ||
		afterWithdrawal.Digest == snapshotA.Digest {
		t.Fatalf("withdrawn assignment remained in Policy sync snapshot: %+v status=%d code=%q", afterWithdrawal, status, code)
	}

	// A different device never receives the first device's assignment.
	requestB := requestA
	requestB.MessageID = "44444444-4444-4444-8444-444444444444"
	requestB.DeviceID = deviceB
	snapshotB, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, requestB)
	if status != http.StatusOK || code != "" || len(snapshotB.Policies) != 1 ||
		snapshotB.Policies[0].AssignmentID != assignmentB.ID {
		t.Fatalf("device B snapshot crossed device boundary: %+v status=%d code=%q", snapshotB, status, code)
	}
	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil || jobs != 0 {
		t.Fatalf("Policy sync created Jobs=%d err=%v", jobs, err)
	}
}

func TestNATSPolicySyncRefusesRevokedMergedAndUnknownDevices(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	const approvedID = "11111111-1111-4111-8111-111111111111"
	const revokedID = "22222222-2222-4222-8222-222222222222"
	const mergedID = "33333333-3333-4333-8333-333333333333"
	insertTargetTestDevice(t, db, approvedID, "approved", "")
	insertTargetTestDevice(t, db, revokedID, "revoked", "")
	insertTargetTestDevice(t, db, mergedID, "approved", "")
	if _, err := db.Exec("UPDATE devices SET merged_into=? WHERE id=?", approvedID, mergedID); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		id     string
		status int
		code   string
	}{
		{revokedID, http.StatusForbidden, "device_not_eligible"},
		{mergedID, http.StatusForbidden, "device_not_eligible"},
		{"44444444-4444-4444-8444-444444444444", http.StatusNotFound, "device_not_found"},
	} {
		request := natsPolicySyncRequest{
			ProtocolVersion: natsWorkMessageVersion, Type: natsPolicySyncRequestType,
			MessageID: "55555555-5555-4555-8555-555555555555", DeviceID: test.id,
			RequestedAt: time.Now().UTC(),
		}
		_, status, code := buildNATSPolicySyncSnapshot(context.Background(), db, request)
		if status != test.status || code != test.code {
			t.Errorf("device %s status/code=%d/%q, want %d/%q", test.id, status, code, test.status, test.code)
		}
	}
}

func TestNATSPolicySyncEnvelopeRejectsMalformedAndOversizedMessages(t *testing.T) {
	request := natsPolicySyncRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncRequestType,
		MessageID:       "11111111-1111-4111-8111-111111111111",
		DeviceID:        "22222222-2222-4222-8222-222222222222",
		RequestedAt:     time.Now().UTC(),
	}
	payload, err := encodeNATSPolicySyncRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSPolicySyncRequest(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing request JSON was accepted")
	}
	if _, err := decodeNATSPolicySyncRequest([]byte("{\"protocol_version\":1,\"type\":\"policy_sync_request\",\"message_id\":\"11111111-1111-4111-8111-111111111111\",\"device_id\":\"22222222-2222-4222-8222-222222222222\",\"requested_at\":\"2026-12-10T00:00:00Z\",\"unexpected\":true}")); err == nil {
		t.Fatal("unknown request field was accepted")
	}
	if _, err := decodeNATSPolicySyncRequest(make([]byte, (16<<10)+1)); err == nil {
		t.Fatal("oversized request was accepted")
	}
	if _, err := decodeNATSPolicySyncSnapshot(make([]byte, maxNATSPolicySyncBytes+1)); err == nil {
		t.Fatal("oversized response was accepted")
	}
}
