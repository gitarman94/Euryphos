package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func validNATSJobClaimFixture(deviceID, requestID string) natsJobClaimRequestMessage {
	return natsJobClaimRequestMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobClaimRequestType,
		MessageID: requestID,
		DeviceID: deviceID,
		RequestedAt: time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC),
	}
}

func newNATSJobClaimTestServer(t *testing.T) (*Server, string, func()) {
	t.Helper()
	const deviceID = "22222222-2222-4222-8222-222222222222"
	server, cleanup := newNATSDeliveryExpiryTestServer(t, deviceID, "nats-job-claim-token", "3600")
	return server, deviceID, cleanup
}

func insertNATSJobClaimTestJob(t *testing.T, db *sql.DB, deviceID, jobID string) {
	t.Helper()
	if _, err := db.Exec(
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		jobID, "inventory.refresh", `{"categories":["os"]}`,
	); err != nil {
		t.Fatalf("insert NATS claim test job: %v", err)
	}
	if _, err := db.Exec(
		"INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')",
		jobID, deviceID,
	); err != nil {
		t.Fatalf("insert NATS claim test target: %v", err)
	}
}

func natsClaimRequestMessage(request natsJobClaimRequestMessage) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + request.DeviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func TestNATSJobClaimRequestContractIsStrict(t *testing.T) {
	request := validNATSJobClaimFixture(
		"22222222-2222-4222-8222-222222222222",
		"11111111-1111-4111-8111-111111111111",
	)
	payload, err := encodeNATSJobClaimRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeNATSJobClaimRequest(payload)
	if err != nil || decoded != request {
		t.Fatalf("decoded NATS Job claim request = %+v, err=%v", decoded, err)
	}
	unknown := string(payload[:len(payload)-1]) + `, "unknown":true}`
	if _, err := decodeNATSJobClaimRequest([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS Job claim request field was accepted")
	}
	if _, err := decodeNATSJobClaimRequest(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job claim request JSON was accepted")
	}
	if _, err := decodeNATSJobClaimRequest(make([]byte, maxNATSJobClaimBytes+1)); err == nil {
		t.Fatal("oversized NATS Job claim request was accepted")
	}
	request.MessageID = "not-a-uuid"
	if _, err := encodeNATSJobClaimRequest(request); err == nil {
		t.Fatal("invalid NATS Job claim request identity was accepted")
	}

	ack := natsJobClaimAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobClaimAckType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		DeviceID: "22222222-2222-4222-8222-222222222222",
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Status: "claimed",
		Job: &natsJobClaim{
			ID: "33333333-3333-4333-8333-333333333333",
			Action: "inventory.refresh",
			Payload: json.RawMessage(`{"categories":["os"]}`),
			ClaimID: "44444444-4444-4444-8444-444444444444",
			Attempt: 1,
		},
	}
	ackPayload, err := encodeNATSJobClaimAck(ack)
	if err != nil {
		t.Fatal(err)
	}
	decodedAck, err := decodeNATSJobClaimAck(ackPayload)
	if err != nil || decodedAck.MessageID != ack.MessageID || decodedAck.Job == nil ||
		decodedAck.Job.ID != ack.Job.ID || decodedAck.Job.ClaimID != ack.Job.ClaimID {
		t.Fatalf("decoded NATS Job claim acknowledgement = %+v, err=%v", decodedAck, err)
	}
	empty := ack
	empty.Status = "empty"
	empty.Job = nil
	if _, err := encodeNATSJobClaimAck(empty); err != nil {
		t.Fatalf("encode empty claim acknowledgement: %v", err)
	}
	negative := ack
	negative.Accepted = false
	negative.HTTPStatus = http.StatusConflict
	negative.Status = ""
	negative.Error = "claim_request_expired"
	negative.Job = nil
	if _, err := encodeNATSJobClaimAck(negative); err != nil {
		t.Fatalf("encode negative claim acknowledgement: %v", err)
	}
	negative.Accepted = true
	if _, err := encodeNATSJobClaimAck(negative); err == nil {
		t.Fatal("inconsistent NATS Job claim acknowledgement was accepted")
	}
}

func TestNATSJobClaimReturnsSameClaimAfterLostReply(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	const jobID = "33333333-3333-4333-8333-333333333333"
	insertNATSJobClaimTestJob(t, server.db, deviceID, jobID)
	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	natsMessage := natsClaimRequestMessage(request)

	first, err := natsJobClaimResponse(server, natsMessage, request)
	if err != nil {
		t.Fatalf("first NATS Job claim: %v", err)
	}
	if !first.Accepted || first.Status != "claimed" || first.Job == nil ||
		first.Job.ID != jobID || first.Job.Attempt != 1 {
		t.Fatalf("first NATS Job claim acknowledgement = %+v", first)
	}
	firstBytes, err := encodeNATSJobClaimAck(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSJobClaimAck(firstBytes); err != nil {
		t.Fatalf("Agent rejected NATS claim response: %v", err)
	}

	retry, err := natsJobClaimResponse(server, natsMessage, request)
	if err != nil {
		t.Fatalf("retry NATS Job claim after lost reply: %v", err)
	}
	if !retry.Accepted || retry.Status != "claimed" || retry.Job == nil ||
		retry.Job.ID != first.Job.ID || retry.Job.ClaimID != first.Job.ClaimID ||
		retry.Job.Attempt != first.Job.Attempt {
		t.Fatalf("NATS claim retry allocated a different claim: first=%+v retry=%+v", first, retry)
	}
	var claimRows int
	if err := server.db.QueryRow(
		"SELECT count(*) FROM job_claim_requests WHERE device_id=? AND request_id=? AND status='issued'",
		deviceID, request.MessageID,
	).Scan(&claimRows); err != nil {
		t.Fatal(err)
	}
	if claimRows != 1 {
		t.Fatalf("claim request ledger contains %d issued rows, want exactly one", claimRows)
	}
	var attemptCount int
	if err := server.db.QueryRow(
		"SELECT attempt_count FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID,
	).Scan(&attemptCount); err != nil {
		t.Fatal(err)
	}
	if attemptCount != 1 {
		t.Fatalf("duplicate NATS claim incremented attempt count to %d", attemptCount)
	}
}

func TestNATSJobClaimExpiresOldRequestAndAllowsOnlyNewRequestIDToReclaim(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	const jobID = "33333333-3333-4333-8333-333333333333"
	insertNATSJobClaimTestJob(t, server.db, deviceID, jobID)
	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	first, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil || first.Job == nil {
		t.Fatalf("first NATS claim = %+v, err=%v", first, err)
	}
	if _, err := server.db.Exec(
		"UPDATE job_targets SET updated_at=datetime('now','-11 minutes') WHERE job_id=? AND device_id=?",
		jobID, deviceID,
	); err != nil {
		t.Fatal(err)
	}
	expired, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil {
		t.Fatalf("resolve expired NATS claim request: %v", err)
	}
	if expired.Accepted || expired.HTTPStatus != http.StatusConflict || expired.Error != "claim_request_expired" {
		t.Fatalf("expired NATS claim response = %+v", expired)
	}
	replayed, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil || replayed.Accepted || replayed.Error != "claim_request_expired" {
		t.Fatalf("expired request ID was reused: ack=%+v err=%v", replayed, err)
	}
	newRequest := validNATSJobClaimFixture(deviceID, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	reclaimed, err := natsJobClaimResponse(server, natsClaimRequestMessage(newRequest), newRequest)
	if err != nil {
		t.Fatalf("new request ID did not reclaim expired delivery: %v", err)
	}
	if !reclaimed.Accepted || reclaimed.Job == nil || reclaimed.Job.ID != jobID ||
		reclaimed.Job.ClaimID == first.Job.ClaimID || reclaimed.Job.Attempt != 2 {
		t.Fatalf("new NATS request did not issue a fresh claim attempt: first=%+v reclaimed=%+v", first, reclaimed)
	}
}

func TestNATSJobClaimEmptyReplyDoesNotConsumeRequestID(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	empty, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil || !empty.Accepted || empty.Status != "empty" || empty.Job != nil {
		t.Fatalf("empty NATS claim response = %+v, err=%v", empty, err)
	}
	const jobID = "33333333-3333-4333-8333-333333333333"
	insertNATSJobClaimTestJob(t, server.db, deviceID, jobID)
	claimed, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil || !claimed.Accepted || claimed.Job == nil || claimed.Job.ID != jobID {
		t.Fatalf("lost empty reply prevented later work claim: ack=%+v err=%v", claimed, err)
	}
}

func TestNATSJobClaimRejectsSubjectAndReplyInboxMismatch(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	for _, tc := range []struct {
		name string
		message *nats.Msg
	}{
		{
			name: "mismatched device subject",
			message: &nats.Msg{Subject:natsDeviceSubjectRoot+"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.results",Reply:validNATSJobAcceptanceReplySubject()},
		},
		{
			name: "missing private inbox",
			message: &nats.Msg{Subject:natsDeviceSubjectRoot+deviceID+".results"},
		},
		{
			name: "public inbox",
			message: &nats.Msg{Subject:natsDeviceSubjectRoot+deviceID+".results",Reply:"_INBOX.public.reply"},
		},
	} {
		t.Run(tc.name,func(t *testing.T){
			if _,err:=natsJobClaimResponse(server,tc.message,request);err==nil{
				t.Fatal("invalid claim request subject or inbox was accepted")
			}
		})
	}
}


func TestNATSJobClaimRequestLedgerSurvivesJobDeletion(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	const firstJobID = "33333333-3333-4333-8333-333333333333"
	insertNATSJobClaimTestJob(t, server.db, deviceID, firstJobID)
	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	first, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil || first.Job == nil {
		t.Fatalf("first NATS claim = %+v, err=%v", first, err)
	}

	// Deleting a completed/cancelled Job removes its target rows. The
	// idempotency ledger must not cascade with them: a delayed replay of the
	// old request ID must never claim the next Job for this device.
	if _, err := server.db.Exec("DELETE FROM jobs WHERE id=?", firstJobID); err != nil {
		t.Fatalf("delete previously claimed Job: %v", err)
	}
	const secondJobID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	insertNATSJobClaimTestJob(t, server.db, deviceID, secondJobID)
	replay, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil {
		t.Fatalf("resolve request replay after Job deletion: %v", err)
	}
	if replay.Accepted || replay.HTTPStatus != http.StatusConflict || replay.Error != "claim_request_expired" {
		t.Fatalf("deleted-job claim replay acknowledgement = %+v", replay)
	}
	var secondTargetStatus string
	var secondAttempt int
	if err := server.db.QueryRow(
		"SELECT status,attempt_count FROM job_targets WHERE job_id=? AND device_id=?",
		secondJobID, deviceID,
	).Scan(&secondTargetStatus, &secondAttempt); err != nil {
		t.Fatal(err)
	}
	if secondTargetStatus != "queued" || secondAttempt != 0 {
		t.Fatalf("delayed old request claimed a different Job: status=%q attempts=%d", secondTargetStatus, secondAttempt)
	}
	var ledgerStatus string
	if err := server.db.QueryRow(
		"SELECT status FROM job_claim_requests WHERE device_id=? AND request_id=?",
		deviceID, request.MessageID,
	).Scan(&ledgerStatus); err != nil {
		t.Fatal(err)
	}
	if ledgerStatus != "expired" {
		t.Fatalf("deleted-job request ledger status=%q, want expired", ledgerStatus)
	}
}
