package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func validNATSJobAcceptanceFixture() natsJobAcceptanceMessage {
	return natsJobAcceptanceMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobAcceptanceType,
		MessageID:       "11111111-1111-4111-8111-111111111111",
		DeviceID:        "22222222-2222-4222-8222-222222222222",
		JobID:           "33333333-3333-4333-8333-333333333333",
		ClaimID:         "44444444-4444-4444-8444-444444444444",
		AcceptanceID:    "55555555-5555-4555-8555-555555555555",
		AcceptedAt:      time.Date(2026, 12, 10, 13, 0, 0, 123000000, time.UTC).Format(time.RFC3339Nano),
	}
}

func validNATSJobAcceptanceReplySubject() string {
	return "_INBOX.EURY." + strings.Repeat("a", 32) + "." + strings.Repeat("b", 32) + ".1"
}

func TestNATSJobAcceptanceEnvelopeAndAcknowledgementAreStrict(t *testing.T) {
	message := validNATSJobAcceptanceFixture()
	payload, err := encodeNATSJobAcceptance(message)
	if err != nil {
		t.Fatalf("encode valid NATS Job acceptance: %v", err)
	}
	decoded, err := decodeNATSJobAcceptance(payload)
	if err != nil {
		t.Fatalf("decode valid NATS Job acceptance: %v", err)
	}
	if decoded != message {
		t.Fatalf("decoded acceptance = %+v, want %+v", decoded, message)
	}

	unknown := strings.TrimSuffix(string(payload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSJobAcceptance([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS Job acceptance field was accepted")
	}
	if _, err := decodeNATSJobAcceptance(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job acceptance JSON was accepted")
	}
	if _, err := decodeNATSJobAcceptance(make([]byte, maxNATSJobAcceptanceBytes+1)); err == nil {
		t.Fatal("oversized NATS Job acceptance was accepted")
	}

	invalid := message
	invalid.ProtocolVersion++
	if _, err := encodeNATSJobAcceptance(invalid); err == nil {
		t.Fatal("unsupported NATS Job acceptance version was accepted")
	}
	invalid = message
	invalid.AcceptedAt = "2026-12-10T13:00:00+00:00"
	if _, err := encodeNATSJobAcceptance(invalid); err == nil {
		t.Fatal("non-canonical NATS Job acceptance timestamp was accepted")
	}

	ack := natsJobAcceptanceAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobAcceptanceAckType,
		MessageID:       message.MessageID,
		DeviceID:        message.DeviceID,
		JobID:           message.JobID,
		ClaimID:         message.ClaimID,
		AcceptanceID:    message.AcceptanceID,
		AcceptedAt:      message.AcceptedAt,
		Accepted:        true,
		HTTPStatus:      200,
		Status:          "already_recorded",
	}
	ackPayload, err := encodeNATSJobAcceptanceAck(ack)
	if err != nil {
		t.Fatalf("encode valid NATS Job acceptance acknowledgement: %v", err)
	}
	decodedAck, err := decodeNATSJobAcceptanceAck(ackPayload)
	if err != nil {
		t.Fatalf("decode valid NATS Job acceptance acknowledgement: %v", err)
	}
	if decodedAck != ack {
		t.Fatalf("decoded acknowledgement = %+v, want %+v", decodedAck, ack)
	}

	unknownAck := strings.TrimSuffix(string(ackPayload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSJobAcceptanceAck([]byte(unknownAck)); err == nil {
		t.Fatal("unknown NATS Job acceptance acknowledgement field was accepted")
	}
	if _, err := decodeNATSJobAcceptanceAck(append(ackPayload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job acceptance acknowledgement JSON was accepted")
	}

	ack.Accepted = false
	ack.HTTPStatus = 410
	ack.Status = "expired"
	ack.Error = "delivery_expired"
	negativePayload, err := encodeNATSJobAcceptanceAck(ack)
	if err != nil {
		t.Fatalf("encode a negative delivery-expiry acknowledgement: %v", err)
	}
	negative, err := decodeNATSJobAcceptanceAck(negativePayload)
	if err != nil || negative.Accepted || negative.HTTPStatus != 410 || negative.Error != "delivery_expired" {
		t.Fatalf("negative acknowledgement = %+v, err=%v", negative, err)
	}
	ack.Accepted = true
	if _, err := encodeNATSJobAcceptanceAck(ack); err == nil {
		t.Fatal("inconsistent acknowledgement status and accepted flag were accepted")
	}
}

func TestNATSJobAcceptanceUsesClaimBoundDurableSQLHandler(t *testing.T) {
	db, _ := newJobAcceptanceTestDB(t)
	defer db.Close()

	message := validNATSJobAcceptanceFixture()
	if _, err := db.Exec(
		"INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')",
		message.DeviceID, "nats-acceptance-host",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		message.JobID, "inventory.refresh", "{}",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		"INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,updated_at) VALUES(?,?,'received',?,1,CURRENT_TIMESTAMP)",
		message.JobID, message.DeviceID, message.ClaimID,
	); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db}
	natsRequest := &nats.Msg{
		Subject: natsDeviceSubjectRoot + message.DeviceID + ".results",
		Reply:   validNATSJobAcceptanceReplySubject(),
	}
	ack, err := natsJobAcceptanceResponse(server, natsRequest, message)
	if err != nil {
		t.Fatalf("process first authenticated NATS acceptance: %v", err)
	}
	if !ack.Accepted || ack.HTTPStatus != 200 || ack.Status != "accepted" ||
		ack.MessageID != message.MessageID || ack.AcceptanceID != message.AcceptanceID ||
		ack.AcceptedAt != message.AcceptedAt {
		t.Fatalf("first NATS acceptance acknowledgement = %+v", ack)
	}
	encodedAck, err := encodeNATSJobAcceptanceAck(ack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSJobAcceptanceAck(encodedAck); err != nil {
		t.Fatalf("Agent contract rejected Server acknowledgement: %v", err)
	}

	// Agent retries use a new transport message ID but retain the exact
	// durable acceptance ID and timestamp committed before the first send.
	retry := message
	retry.MessageID = "66666666-6666-4666-8666-666666666666"
	retryAck, err := natsJobAcceptanceResponse(server, natsRequest, retry)
	if err != nil {
		t.Fatalf("process idempotent NATS acceptance retry: %v", err)
	}
	if !retryAck.Accepted || retryAck.Status != "already_recorded" ||
		retryAck.MessageID != retry.MessageID {
		t.Fatalf("idempotent NATS acceptance retry acknowledgement = %+v", retryAck)
	}

	var targetStatus, acceptedAt, acceptanceID string
	if err := db.QueryRow(
		"SELECT status,accepted_at,acceptance_id FROM job_targets WHERE job_id=? AND device_id=?",
		message.JobID, message.DeviceID,
	).Scan(&targetStatus, &acceptedAt, &acceptanceID); err != nil {
		t.Fatal(err)
	}
	if targetStatus != "received" || acceptedAt != message.AcceptedAt || acceptanceID != message.AcceptanceID {
		t.Fatalf("persisted durable acceptance = status:%q accepted_at:%q acceptance_id:%q", targetStatus, acceptedAt, acceptanceID)
	}
	var auditCount int
	if err := db.QueryRow(
		"SELECT count(*) FROM audit_log WHERE event_type='job.execution.accepted' AND target_id=?",
		message.JobID,
	).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("durable acceptance audit rows=%d, want 1 after retry", auditCount)
	}

	conflict := retry
	conflict.MessageID = "77777777-7777-4777-8777-777777777777"
	conflict.AcceptanceID = "88888888-8888-4888-8888-888888888888"
	conflictAck, err := natsJobAcceptanceResponse(server, natsRequest, conflict)
	if err != nil {
		t.Fatalf("process conflicting durable acceptance: %v", err)
	}
	if conflictAck.Accepted || conflictAck.HTTPStatus != 409 || conflictAck.Error != "job_acceptance_already_recorded" {
		t.Fatalf("conflicting acceptance acknowledgement = %+v", conflictAck)
	}

	staleClaim := retry
	staleClaim.MessageID = "99999999-9999-4999-8999-999999999999"
	staleClaim.ClaimID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	staleClaim.AcceptanceID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	staleAck, err := natsJobAcceptanceResponse(server, natsRequest, staleClaim)
	if err != nil {
		t.Fatalf("process stale-claim durable acceptance: %v", err)
	}
	if staleAck.Accepted || staleAck.HTTPStatus != 409 || staleAck.Error != "stale_job_claim" {
		t.Fatalf("stale-claim acknowledgement = %+v", staleAck)
	}
}

func TestNATSJobAcceptanceRejectsMismatchedSubjectAndReplyInbox(t *testing.T) {
	db, _ := newJobAcceptanceTestDB(t)
	defer db.Close()
	server := &Server{db: db}
	message := validNATSJobAcceptanceFixture()

	wrongSubject := &nats.Msg{
		Subject: natsDeviceSubjectRoot + "cccccccc-cccc-4ccc-8ccc-cccccccccccc.results",
		Reply:   validNATSJobAcceptanceReplySubject(),
	}
	if _, err := natsJobAcceptanceResponse(server, wrongSubject, message); err == nil {
		t.Fatal("NATS acceptance from a different device subject was accepted")
	}
	missingReply := &nats.Msg{
		Subject: natsDeviceSubjectRoot + message.DeviceID + ".results",
	}
	if _, err := natsJobAcceptanceResponse(server, missingReply, message); err == nil {
		t.Fatal("NATS acceptance without a private reply inbox was accepted")
	}
	publicReply := &nats.Msg{
		Subject: natsDeviceSubjectRoot + message.DeviceID + ".results",
		Reply:   "_INBOX.public.reply",
	}
	if _, err := natsJobAcceptanceResponse(server, publicReply, message); err == nil {
		t.Fatal("NATS acceptance with an unscoped public reply inbox was accepted")
	}
}
