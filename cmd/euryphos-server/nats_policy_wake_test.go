package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	testPolicyWakeAssignmentID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	testPolicyWakeDeviceA      = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	testPolicyWakeDeviceB      = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func TestNATSPolicySyncWakeMessageStrictContract(t *testing.T) {
	message := natsPolicySyncWakeMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncWakeType,
		MessageID:       "11111111-1111-4111-8111-111111111111",
		AssignmentID:    testPolicyWakeAssignmentID,
		DeviceID:        testPolicyWakeDeviceA,
		Change:          "assigned",
		CreatedAt:       time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
	}
	payload, err := encodeNATSPolicySyncWakeMessage(message)
	if err != nil {
		t.Fatalf("encode valid Policy-sync wake: %v", err)
	}
	decoded, err := decodeNATSPolicySyncWakeMessage(payload)
	if err != nil {
		t.Fatalf("decode valid Policy-sync wake: %v", err)
	}
	if decoded != message {
		t.Fatalf("decoded wake = %+v, want %+v", decoded, message)
	}
	unknown := bytes.TrimSuffix(payload, []byte("}"))
	unknown = append(unknown, []byte(`,"unexpected":true}`)...)
	if _, err := decodeNATSPolicySyncWakeMessage(unknown); err == nil {
		t.Fatal("unknown Policy-sync wake field was accepted")
	}
	if _, err := decodeNATSPolicySyncWakeMessage(append(append([]byte(nil), payload...), []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON after Policy-sync wake was accepted")
	}
	invalid := message
	invalid.Change = "enforce"
	if _, err := encodeNATSPolicySyncWakeMessage(invalid); err == nil {
		t.Fatal("unsupported Policy-sync wake change was accepted")
	}
	invalid = message
	invalid.AssignmentID = "not-a-uuid"
	if _, err := encodeNATSPolicySyncWakeMessage(invalid); err == nil {
		t.Fatal("invalid Policy assignment identity was accepted")
	}
	if _, err := decodeNATSPolicySyncWakeMessage(bytes.Repeat([]byte("x"), maxNATSPolicySyncWakeBytes+1)); err == nil {
		t.Fatal("oversized Policy-sync wake was accepted")
	}
}

func TestPolicyAssignmentAndWithdrawalQueueDeviceScopedNATSWake(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, testPolicyWakeDeviceA, "approved", "")
	insertTargetTestDevice(t, db, testPolicyWakeDeviceB, "approved", "")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	policyID, _ := createPolicyAssignmentPlanTestPolicy(t, handler)
	planID := createPolicyAssignmentPlanForLifecycleTest(t, handler, policyID, 0, testPolicyWakeDeviceA, testPolicyWakeDeviceB)

	assignedRaw := performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignment-plans/"+planID+"/assign", "admin-test-token", "{}", http.StatusCreated)
	var assigned struct {
		ID string `json:"assignment_id"`
	}
	if err := json.Unmarshal(assignedRaw, &assigned); err != nil || assigned.ID == "" {
		t.Fatalf("assignment response=%s err=%v", assignedRaw, err)
	}

	readEvents := func(expectedChange string) []natsPolicySyncWakeMessage {
		t.Helper()
		rows, err := db.QueryContext(context.Background(),
			"SELECT message_id,assignment_id,device_id,change_type,subject,payload_json,status FROM nats_policy_wake_outbox WHERE assignment_id=? AND change_type=? ORDER BY device_id",
			assigned.ID, expectedChange,
		)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var events []natsPolicySyncWakeMessage
		for rows.Next() {
			var messageID, assignmentID, deviceID, change, subject, payload, status string
			if err := rows.Scan(&messageID, &assignmentID, &deviceID, &change, &subject, &payload, &status); err != nil {
				t.Fatal(err)
			}
			message, err := decodeNATSPolicySyncWakeMessage([]byte(payload))
			if err != nil {
				t.Fatalf("decode durable Policy-sync wake: %v", err)
			}
			if message.MessageID != messageID || message.AssignmentID != assignmentID ||
				message.DeviceID != deviceID || message.Change != change ||
				subject != natsDeviceSubjectRoot+deviceID+".work.available" || status != "pending" {
				t.Fatalf("outbox row does not match its message: row=%q/%q/%q/%q/%q status=%q message=%+v",
					messageID, assignmentID, deviceID, change, subject, status, message)
			}
			events = append(events, message)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return events
	}

	assignedEvents := readEvents("assigned")
	if len(assignedEvents) != 2 {
		t.Fatalf("assignment wake fan-out = %d, want 2", len(assignedEvents))
	}
	if assignedEvents[0].DeviceID != testPolicyWakeDeviceA || assignedEvents[1].DeviceID != testPolicyWakeDeviceB {
		t.Fatalf("assignment wake targets = %q, %q", assignedEvents[0].DeviceID, assignedEvents[1].DeviceID)
	}

	receipt := natsPolicySyncWakeReceipt{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncWakeReceiptType,
		MessageID:       assignedEvents[0].MessageID,
		DeviceID:        assignedEvents[0].DeviceID,
		ReceivedAt:      time.Now().UTC(),
	}
	receiptBytes, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{db: db}
	expectedSubject := natsDeviceSubjectRoot + receipt.DeviceID + ".results"
	server.handleNATSWorkReceipt(&nats.Msg{Subject: expectedSubject, Data: receiptBytes})
	server.handleNATSWorkReceipt(&nats.Msg{Subject: expectedSubject, Data: receiptBytes})
	var acknowledged string
	if err := db.QueryRow("SELECT status FROM nats_policy_wake_outbox WHERE message_id=?", receipt.MessageID).Scan(&acknowledged); err != nil {
		t.Fatal(err)
	}
	if acknowledged != "acknowledged" {
		t.Fatalf("valid/replayed receipt left outbox status %q", acknowledged)
	}

	wrongSubjectReceipt := natsPolicySyncWakeReceipt{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncWakeReceiptType,
		MessageID:       assignedEvents[1].MessageID,
		DeviceID:        assignedEvents[1].DeviceID,
		ReceivedAt:      time.Now().UTC(),
	}
	wrongSubjectPayload, err := json.Marshal(wrongSubjectReceipt)
	if err != nil {
		t.Fatal(err)
	}
	server.handleNATSWorkReceipt(&nats.Msg{
		Subject: natsDeviceSubjectRoot + assignedEvents[0].DeviceID + ".results",
		Data:    wrongSubjectPayload,
	})
	var wrongSubjectStatus string
	if err := db.QueryRow("SELECT status FROM nats_policy_wake_outbox WHERE message_id=?",
		wrongSubjectReceipt.MessageID).Scan(&wrongSubjectStatus); err != nil {
		t.Fatal(err)
	}
	if wrongSubjectStatus != "pending" {
		t.Fatalf("wrong-subject Policy-sync receipt changed outbox status to %q", wrongSubjectStatus)
	}

	performRequest(t, handler, http.MethodPost,
		"/api/v1/policy-assignments/"+assigned.ID+"/withdraw", "admin-test-token",
		`{"reason":"Operator withdrew the assigned policy revision."}`, http.StatusOK)
	withdrawnEvents := readEvents("withdrawn")
	if len(withdrawnEvents) != 2 {
		t.Fatalf("withdrawal wake fan-out = %d, want 2", len(withdrawnEvents))
	}
	if withdrawnEvents[0].AssignmentID != assigned.ID || withdrawnEvents[0].Change != "withdrawn" ||
		withdrawnEvents[1].AssignmentID != assigned.ID || withdrawnEvents[1].Change != "withdrawn" {
		t.Fatalf("withdrawal events do not identify the assignment transition: %+v", withdrawnEvents)
	}

	var total int
	if err := db.QueryRow("SELECT count(*) FROM nats_policy_wake_outbox WHERE assignment_id=?", assigned.ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 4 {
		t.Fatalf("durable Policy-sync wake event count = %d, want 4", total)
	}
}
