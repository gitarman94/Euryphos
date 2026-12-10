package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func validNATSJobStartedFixture() natsJobStartedMessage {
	return natsJobStartedMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobStartedType,
		MessageID:       "11111111-1111-4111-8111-111111111111",
		JobID:           "33333333-3333-4333-8333-333333333333",
		ClaimID:         "44444444-4444-4444-8444-444444444444",
		DeviceID:        "22222222-2222-4222-8222-222222222222",
		StartedAt:       time.Date(2026, 12, 10, 13, 0, 0, 123000000, time.UTC),
	}
}

func TestNATSJobStartedEnvelopeAndAcknowledgementAreStrict(t *testing.T) {
	message := validNATSJobStartedFixture()
	payload, err := encodeNATSJobStarted(message)
	if err != nil {
		t.Fatalf("encode valid NATS Job-start: %v", err)
	}
	decoded, err := decodeNATSJobStarted(payload)
	if err != nil || decoded != message {
		t.Fatalf("decode NATS Job-start = %+v, err=%v", decoded, err)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSJobStarted([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS Job-start field was accepted")
	}
	if _, err := decodeNATSJobStarted(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job-start JSON was accepted")
	}
	if _, err := decodeNATSJobStarted(make([]byte, maxNATSJobStartedBytes+1)); err == nil {
		t.Fatal("oversized NATS Job-start was accepted")
	}
	invalid := message
	invalid.ClaimID = "not-a-claim"
	if _, err := encodeNATSJobStarted(invalid); err == nil {
		t.Fatal("invalid claim identity was accepted")
	}
	invalid = message
	invalid.StartedAt = time.Time{}
	if _, err := encodeNATSJobStarted(invalid); err == nil {
		t.Fatal("missing Job-start time was accepted")
	}

	ack := natsJobStartedAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobStartedAckType,
		MessageID:       message.MessageID,
		JobID:           message.JobID,
		ClaimID:         message.ClaimID,
		DeviceID:        message.DeviceID,
		Accepted:        true,
		HTTPStatus:      200,
		Status:          "recorded",
	}
	ackPayload, err := encodeNATSJobStartedAck(ack)
	if err != nil {
		t.Fatalf("encode valid NATS Job-start acknowledgement: %v", err)
	}
	decodedAck, err := decodeNATSJobStartedAck(ackPayload)
	if err != nil || decodedAck != ack {
		t.Fatalf("decode NATS Job-start acknowledgement = %+v, err=%v", decodedAck, err)
	}
	ack.Accepted = false
	ack.HTTPStatus = 409
	ack.Status = ""
	ack.Error = "stale_job_claim"
	if _, err := encodeNATSJobStartedAck(ack); err != nil {
		t.Fatalf("encode negative NATS Job-start acknowledgement: %v", err)
	}
	ack.Accepted = true
	if _, err := encodeNATSJobStartedAck(ack); err == nil {
		t.Fatal("inconsistent Job-start acknowledgement status was accepted")
	}
}

func TestNATSJobStartedUsesClaimBoundSQLHandlerAndIsIdempotent(t *testing.T) {
	db, _ := newJobAcceptanceTestDB(t)
	defer db.Close()
	message := validNATSJobStartedFixture()
	if _, err := db.Exec(
		"INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')",
		message.DeviceID, "nats-job-started-host",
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
	natsRequest := &nats.Msg{
		Subject: natsDeviceSubjectRoot + message.DeviceID + ".results",
		Reply:   validNATSJobAcceptanceReplySubject(),
	}
	server := &Server{db: db}
	first, err := natsJobStartedResponse(server, natsRequest, message)
	if err != nil {
		t.Fatalf("process first NATS Job-start: %v", err)
	}
	if !first.Accepted || first.HTTPStatus != 200 || first.Status != "recorded" ||
		first.MessageID != message.MessageID || first.JobID != message.JobID ||
		first.ClaimID != message.ClaimID || first.DeviceID != message.DeviceID {
		t.Fatalf("first NATS Job-start acknowledgement = %+v", first)
	}
	encoded, err := encodeNATSJobStartedAck(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSJobStartedAck(encoded); err != nil {
		t.Fatalf("Agent rejected Server Job-start acknowledgement: %v", err)
	}

	// A retry with the same persisted message ID is safe after a lost reply.
	retry, err := natsJobStartedResponse(server, natsRequest, message)
	if err != nil {
		t.Fatalf("retry NATS Job-start after lost acknowledgement: %v", err)
	}
	if !retry.Accepted || retry.Status != "heartbeat_recorded" || retry.MessageID != message.MessageID {
		t.Fatalf("idempotent NATS Job-start retry acknowledgement = %+v", retry)
	}
	var targetStatus string
	if err := db.QueryRow(
		"SELECT status FROM job_targets WHERE job_id=? AND device_id=?",
		message.JobID, message.DeviceID,
	).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if targetStatus != "running" {
		t.Fatalf("job target status = %q, want running", targetStatus)
	}
	var auditCount int
	if err := db.QueryRow(
		"SELECT count(*) FROM audit_log WHERE event_type='job.execution.result' AND target_id=?",
		message.JobID,
	).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("Job-start retry created %d result audit rows, want exactly one", auditCount)
	}

	stale := message
	stale.ClaimID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	staleAck, err := natsJobStartedResponse(server, natsRequest, stale)
	if err != nil {
		t.Fatalf("process stale NATS Job-start claim: %v", err)
	}
	if staleAck.Accepted || staleAck.HTTPStatus != 409 || staleAck.Error != "stale_job_claim" {
		t.Fatalf("stale-claim NATS Job-start acknowledgement = %+v", staleAck)
	}
}

func TestNATSJobStartedRejectsMismatchedSubjectAndReplyInbox(t *testing.T) {
	db, _ := newJobAcceptanceTestDB(t)
	defer db.Close()
	server := &Server{db: db}
	message := validNATSJobStartedFixture()
	for _, tc := range []struct {
		name string
		msg  *nats.Msg
	}{
		{
			name: "mismatched device subject",
			msg: &nats.Msg{
				Subject: natsDeviceSubjectRoot + "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.results",
				Reply: validNATSJobAcceptanceReplySubject(),
			},
		},
		{
			name: "missing reply inbox",
			msg: &nats.Msg{Subject: natsDeviceSubjectRoot + message.DeviceID + ".results"},
		},
		{
			name: "public reply inbox",
			msg: &nats.Msg{
				Subject: natsDeviceSubjectRoot + message.DeviceID + ".results",
				Reply: "_INBOX.public.reply",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := natsJobStartedResponse(server, tc.msg, message); err == nil {
				t.Fatal("invalid NATS Job-start subject/reply was accepted")
			}
		})
	}
}
