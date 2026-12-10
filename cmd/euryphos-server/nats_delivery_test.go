package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fmt"
	"github.com/nats-io/nats.go"
)

func TestNATSWorkAvailableMessageStrictVersionedContract(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)
	message := natsWorkAvailableMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsWorkAvailableType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: "22222222-2222-4222-8222-222222222222",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		CreatedAt: now,
	}
	payload, err := encodeNATSWorkAvailableMessage(message)
	if err != nil {
		t.Fatalf("encode valid NATS work notification: %v", err)
	}
	decoded, err := decodeNATSWorkAvailableMessage(payload)
	if err != nil {
		t.Fatalf("decode valid NATS work notification: %v", err)
	}
	if decoded.ProtocolVersion != message.ProtocolVersion || decoded.Type != message.Type ||
		decoded.MessageID != message.MessageID || decoded.JobID != message.JobID ||
		decoded.DeviceID != message.DeviceID || !decoded.CreatedAt.Equal(message.CreatedAt) {
		t.Fatalf("decoded message = %+v, want %+v", decoded, message)
	}

	unknown := strings.TrimSuffix(string(payload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSWorkAvailableMessage([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS message field was accepted")
	}
	if _, err := decodeNATSWorkAvailableMessage(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
	message.ProtocolVersion++
	if _, err := encodeNATSWorkAvailableMessage(message); err == nil {
		t.Fatal("unsupported NATS message version was accepted")
	}
}

func TestNATSWorkAvailableSubjectRejectsNonCanonicalDeviceID(t *testing.T) {
	valid := "abcdefff-cdef-4abc-8def-abcdefabcdef"
	got, err := natsWorkAvailableSubject(valid)
	if err != nil {
		t.Fatal(err)
	}
	if got != "euryphos.v1.devices."+valid+".work.available" {
		t.Fatalf("subject = %q", got)
	}
	for _, invalid := range []string{"../other", "", "_leading", valid + ".evil", strings.ToUpper(valid), "device id", "device.*"} {
		if _, err := natsWorkAvailableSubject(invalid); err == nil {
			t.Errorf("invalid device ID %q was accepted in a NATS subject", invalid)
		}
	}
}

func TestEnqueueNATSWorkAvailableMessagesIsAtomicWithJobTargets(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	jobID := "22222222-2222-4222-8222-222222222222"
	deviceIDs := []string{
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
	}
	for _, deviceID := range deviceIDs {
		if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "host-"+deviceID[:4]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, deviceID := range deviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	createdAt := time.Date(2026, 12, 7, 18, 1, 0, 0, time.UTC)
	count, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, createdAt)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if count != len(deviceIDs) {
		_ = tx.Rollback()
		t.Fatalf("outbox count = %d, want %d", count, len(deviceIDs))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryContext(ctx, "SELECT message_id,device_id,message_type,subject,payload_json,status,publish_attempts FROM nats_message_outbox WHERE job_id=? ORDER BY device_id", jobID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seenIDs := make(map[string]bool)
	seenDevices := make(map[string]bool)
	for rows.Next() {
		var messageID, deviceID, messageType, subject, payload, status string
		var attempts int
		if err := rows.Scan(&messageID, &deviceID, &messageType, &subject, &payload, &status, &attempts); err != nil {
			t.Fatal(err)
		}
		if seenIDs[messageID] || seenDevices[deviceID] {
			t.Fatalf("duplicate outbox entry: message=%q device=%q", messageID, deviceID)
		}
		seenIDs[messageID], seenDevices[deviceID] = true, true
		if messageType != natsWorkAvailableType || status != "pending" || attempts != 0 ||
			subject != "euryphos.v1.devices."+deviceID+".work.available" {
			t.Fatalf("unexpected outbox metadata: type=%q status=%q attempts=%d subject=%q", messageType, status, attempts, subject)
		}
		message, err := decodeNATSWorkAvailableMessage([]byte(payload))
		if err != nil {
			t.Fatalf("decode stored outbox payload: %v", err)
		}
		if message.MessageID != messageID || message.JobID != jobID || message.DeviceID != deviceID ||
			!message.CreatedAt.Equal(createdAt) {
			t.Fatalf("stored outbox message does not match row: %+v", message)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seenDevices) != len(deviceIDs) {
		t.Fatalf("outbox covered %d devices, want %d", len(seenDevices), len(deviceIDs))
	}
}


func TestNATSWorkReceiptAcknowledgesOnlyMatchingOutboxMessage(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-receipts.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	jobID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	deviceID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "receipt-host"); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil { t.Fatal(err) }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { t.Fatal(err) }
	if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil { _ = tx.Rollback(); t.Fatal(err) }
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, time.Now().UTC()); err != nil { _ = tx.Rollback(); t.Fatal(err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	var messageID string
	if err := db.QueryRowContext(ctx, "SELECT message_id FROM nats_message_outbox WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&messageID); err != nil { t.Fatal(err) }
	payload, err := encodeNATSWorkReceipt(natsWorkReceipt{
		ProtocolVersion: natsWorkMessageVersion, Type: natsWorkReceiptType,
		MessageID: messageID, JobID: jobID, DeviceID: deviceID, ReceivedAt: time.Now().UTC(),
	})
	if err != nil { t.Fatal(err) }
	server := &Server{db: db}
	expectedSubject := natsDeviceSubjectRoot + deviceID + ".results"
	server.handleNATSWorkReceipt(&nats.Msg{Subject: expectedSubject, Data: payload})
	var status string
	if err := db.QueryRowContext(ctx, "SELECT status FROM nats_message_outbox WHERE message_id=?", messageID).Scan(&status); err != nil { t.Fatal(err) }
	if status != "acknowledged" { t.Fatalf("valid receipt left status %q", status) }

	server.handleNATSWorkReceipt(&nats.Msg{Subject: expectedSubject, Data: payload})
	if err := db.QueryRowContext(ctx, "SELECT status FROM nats_message_outbox WHERE message_id=?", messageID).Scan(&status); err != nil { t.Fatal(err) }
	if status != "acknowledged" { t.Fatalf("duplicate receipt changed status to %q", status) }

	if _, err := db.ExecContext(ctx, "UPDATE nats_message_outbox SET status='pending',acknowledged_at=NULL WHERE message_id=?", messageID); err != nil { t.Fatal(err) }
	wrongSubject := natsDeviceSubjectRoot + "cccccccc-cccc-4ccc-8ccc-cccccccccccc.results"
	server.handleNATSWorkReceipt(&nats.Msg{Subject: wrongSubject, Data: payload})
	if err := db.QueryRowContext(ctx, "SELECT status FROM nats_message_outbox WHERE message_id=?", messageID).Scan(&status); err != nil { t.Fatal(err) }
	if status != "pending" { t.Fatalf("wrong-subject receipt changed status to %q", status) }
}



func TestNATSOutboxReceiptBeforePublishStateCommitRemainsAcknowledged(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-outbox-receipt-race.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const jobID = "22222222-2222-4222-8222-222222222222"
	const deviceID = "33333333-3333-4333-8333-333333333333"
	if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "outbox-race-host"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, time.Now().UTC()); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var messageID, originalPayload, status string
	if err := db.QueryRowContext(ctx,
		"SELECT message_id,payload_json,status FROM nats_message_outbox WHERE job_id=? AND device_id=?",
		jobID,deviceID).Scan(&messageID,&originalPayload,&status); err != nil {
		t.Fatal(err)
	}
	if status!="pending" {
		t.Fatalf("new outbox status=%q, want pending",status)
	}

	// Model the publish/flush succeeding while the Master loses its process
	// before changing the row from pending to published: the device receipt
	// can race with that status update and must still be accepted.
	work, err := decodeNATSWorkAvailableMessage([]byte(originalPayload))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := encodeNATSWorkReceipt(natsWorkReceipt{
		ProtocolVersion:natsWorkMessageVersion,
		Type:natsWorkReceiptType,
		MessageID:work.MessageID,
		JobID:work.JobID,
		DeviceID:work.DeviceID,
		ReceivedAt:time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	server:=&Server{db:db}
	server.handleNATSWorkReceipt(&nats.Msg{
		Subject:natsDeviceSubjectRoot+deviceID+".results",
		Data:receipt,
	})
	if err:=db.QueryRowContext(ctx,"SELECT status FROM nats_message_outbox WHERE message_id=?",messageID).Scan(&status);err!=nil{
		t.Fatal(err)
	}
	if status!="acknowledged"{
		t.Fatalf("receipt-before-publish-mark status=%q, want acknowledged",status)
	}

	// The publish worker's post-flush update is guarded by status!='acknowledged'
	// and therefore cannot regress the receipt committed by the callback.
	publishedAt:=time.Now().UTC().Format(time.RFC3339Nano)
	if _,err:=db.ExecContext(ctx,`UPDATE nats_message_outbox
		SET status='published',publish_attempts=publish_attempts+1,last_published_at=?,updated_at=?,last_error=''
		WHERE message_id=? AND status!='acknowledged'`,publishedAt,publishedAt,messageID);err!=nil{
		t.Fatal(err)
	}
	if err:=db.QueryRowContext(ctx,"SELECT status FROM nats_message_outbox WHERE message_id=?",messageID).Scan(&status);err!=nil{
		t.Fatal(err)
	}
	if status!="acknowledged"{
		t.Fatalf("post-publish mark regressed acknowledged row to %q",status)
	}

	// A crash after publish but before receipt/mark leaves the same stable ID
	// and payload eligible for another delivery after the retry delay.
	if _,err:=db.ExecContext(ctx,"UPDATE nats_message_outbox SET status='pending',acknowledged_at=NULL,updated_at=datetime('now','-20 seconds') WHERE message_id=?",messageID);err!=nil{
		t.Fatal(err)
	}
	rows,err:=db.QueryContext(ctx,natsOutboxDueQuery,"-15 seconds",natsOutboxBatchSize)
	if err!=nil{
		t.Fatal(err)
	}
	defer rows.Close()
	var replayID,replaySubject,replayPayload string
	if !rows.Next(){
		t.Fatal("crash-recovered outbox row was not eligible for replay")
	}
	if err:=rows.Scan(&replayID,&replaySubject,&replayPayload);err!=nil{
		t.Fatal(err)
	}
	expectedSubject, err := natsWorkAvailableSubject(deviceID)
	if err != nil {
		t.Fatal(err)
	}
	if replayID != messageID || replaySubject != expectedSubject {
		t.Fatalf("outbox replay changed message ID/subject: id=%q subject=%q, want id=%q subject=%q",
			replayID,replaySubject,messageID,expectedSubject)
	}
	if replayPayload!=originalPayload {
		t.Fatalf("outbox replay payload changed after crash: got %q want %q",replayPayload,originalPayload)
	}
}

func TestNATSOutboxRetryQueryAppliesBackoffAfterFailedPublish(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-outbox-backoff.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	jobID := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	devices := []string{
		"eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
		"ffffffff-ffff-4fff-8fff-ffffffffffff",
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil { t.Fatal(err) }
	for i, deviceID := range devices {
		if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "backoff-"+deviceID[:4]); err != nil { t.Fatal(err) }
		if _, err := db.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil { t.Fatal(err) }
		subject, err := natsWorkAvailableSubject(deviceID)
		if err != nil { t.Fatal(err) }
		status := "pending"
		attempts := 1
		updatedAt := time.Now().UTC().Add(-2 * time.Second)
		var lastPublished any
		switch i {
		case 0:
			attempts = 0 // first delivery is immediately eligible
		case 1:
			// failed publish inside retry delay
		case 2:
			updatedAt = time.Now().UTC().Add(-20 * time.Second)
		case 3:
			status = "published"
			lastPublished = time.Now().UTC().Add(-20 * time.Second).Format(time.RFC3339Nano)
			updatedAt = time.Now().UTC().Add(-20 * time.Second)
		case 4:
			status = "published"
			lastPublished = time.Now().UTC().Add(-20 * time.Second).Format(time.RFC3339Nano)
			updatedAt = time.Now().UTC().Add(-2 * time.Second) // replay failed recently; honor its new backoff
		case 5:
			status = "acknowledged"
		}
		messageID := fmt.Sprintf("99999999-9999-4999-8999-%012d", i+1)
		_, err = db.ExecContext(ctx,
			"INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,publish_attempts,last_published_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)",
			messageID, jobID, deviceID, natsWorkAvailableType, subject, "{}", status, attempts, lastPublished, updatedAt.Format(time.RFC3339Nano))
		if err != nil { t.Fatal(err) }
	}
	rows, err := db.QueryContext(ctx, natsOutboxDueQuery, "-15 seconds", natsOutboxBatchSize)
	if err != nil { t.Fatal(err) }
	defer rows.Close()
	selected := make(map[string]bool)
	for rows.Next() {
		var messageID, subject, payload string
		if err := rows.Scan(&messageID, &subject, &payload); err != nil { t.Fatal(err) }
		selected[messageID] = true
	}
	if err := rows.Err(); err != nil { t.Fatal(err) }
	wants := []bool{true, false, true, true, false, false}
	for i, want := range wants {
		messageID := fmt.Sprintf("99999999-9999-4999-8999-%012d", i+1)
		if selected[messageID] != want {
			t.Errorf("outbox message %d selected=%t, want %t", i, selected[messageID], want)
		}
	}
}


func TestNATSJobResultEnvelopeValidatesVersionClaimAndTerminalStatus(t *testing.T) {
	message := natsJobResultMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobResultType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: "22222222-2222-4222-8222-222222222222",
		ClaimID: "44444444-4444-4444-8444-444444444444",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		Status: "succeeded",
		Result: json.RawMessage(`{"changed":true}`),
		EmittedAt: time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC),
	}
	payload, err := json.Marshal(message)
	if err != nil { t.Fatal(err) }
	decoded, err := decodeNATSJobResult(payload)
	if err != nil { t.Fatalf("decode valid NATS job result: %v", err) }
	if decoded.MessageID != message.MessageID || decoded.JobID != message.JobID ||
		decoded.ClaimID != message.ClaimID || decoded.DeviceID != message.DeviceID ||
		decoded.Status != message.Status {
		t.Fatalf("decoded result = %+v, want %+v", decoded, message)
	}

	unknown := strings.TrimSuffix(string(payload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSJobResult([]byte(unknown)); err == nil {
		t.Fatal("unknown job result field was accepted")
	}
	if _, err := decodeNATSJobResult(append(append([]byte(nil), payload...), []byte("{}")...)); err == nil {
		t.Fatal("trailing job result JSON was accepted")
	}
	message.ProtocolVersion++
	if encoded, err := json.Marshal(message); err != nil {
		t.Fatal(err)
	} else if _, err := decodeNATSJobResult(encoded); err == nil {
		t.Fatal("unsupported job result protocol version was accepted")
	}
	message.ProtocolVersion = natsWorkMessageVersion
	message.Status = "indeterminate"
	indeterminatePayload, err := json.Marshal(message)
	if err != nil { t.Fatal(err) }
	indeterminateDecoded, err := decodeNATSJobResult(indeterminatePayload)
	if err != nil || indeterminateDecoded.Status != "indeterminate" {
		t.Fatalf("indeterminate NATS terminal result was rejected: result=%+v err=%v", indeterminateDecoded, err)
	}
	message.Status = "started"
	if encoded, err := json.Marshal(message); err != nil {
		t.Fatal(err)
	} else if _, err := decodeNATSJobResult(encoded); err == nil {
		t.Fatal("non-terminal NATS job result was accepted")
	}
	if _, err := decodeNATSJobResult(make([]byte, maxNATSJobResultMessageSize+1)); err == nil {
		t.Fatal("oversized NATS job result was accepted")
	}
}


func TestNATSAgentResultReplyMustUseSessionInboxShape(t *testing.T) {
	prefix := "_INBOX.EURY." + strings.ReplaceAll(uuid(), "-", "")
	if !validNATSAgentReplySubject(prefix+".request.reply") {
		t.Fatal("valid per-session NATS request inbox was rejected")
	}
	for _, subject := range []string{
		"_INBOX.EURY.>.request.reply",
		"_INBOX.EURY."+strings.ToUpper(strings.TrimPrefix(prefix, "_INBOX.EURY."))+".request.reply",
		prefix+".request.reply.extra",
		"euryphos.v1.devices.device.results",
		"_INBOX.EURY."+strings.TrimPrefix(prefix, "_INBOX.EURY.")+".>",
	} {
		if validNATSAgentReplySubject(subject) {
			t.Errorf("invalid Agent result reply subject %q was accepted", subject)
		}
	}
}

func TestNATSJobResultAcknowledgementRequiresConsistentOutcome(t *testing.T) {
	ack := natsJobResultAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobResultAckType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: "22222222-2222-4222-8222-222222222222",
		ClaimID: "44444444-4444-4444-8444-444444444444",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Status: "recorded",
	}
	if _, err := encodeNATSJobResultAck(ack); err != nil {
		t.Fatalf("valid positive NATS result ack rejected: %v", err)
	}
	ack.Accepted = false
	ack.HTTPStatus = http.StatusConflict
	if _, err := encodeNATSJobResultAck(ack); err != nil {
		t.Fatalf("valid negative NATS result ack rejected: %v", err)
	}
	ack.Accepted = true
	if _, err := encodeNATSJobResultAck(ack); err == nil {
		t.Fatal("accepted acknowledgement with HTTP 409 was allowed")
	}
	ack.Accepted = false
	ack.HTTPStatus = 700
	if _, err := encodeNATSJobResultAck(ack); err == nil {
		t.Fatal("out-of-range acknowledgement status was allowed")
	}
}

func TestNATSOutboxRowsRollbackWithJobTransaction(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-outbox-rollback.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	jobID := "55555555-5555-4555-8555-555555555555"
	deviceID := "66666666-6666-4666-8666-666666666666"
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "rollback-host"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var outboxCount, jobCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM nats_message_outbox").Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM jobs").Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 0 || jobCount != 0 {
		t.Fatalf("rollback left job/outbox rows: jobs=%d outbox=%d", jobCount, outboxCount)
	}
}


func TestNATSJobHeartbeatEnvelopeIsStrictAndVersioned(t *testing.T) {
	message := natsJobHeartbeatMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobHeartbeatType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: "22222222-2222-4222-8222-222222222222",
		ClaimID: "44444444-4444-4444-8444-444444444444",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		Sequence: 1,
	}
	payload, err := encodeNATSJobHeartbeat(message)
	if err != nil {
		t.Fatalf("encode valid heartbeat: %v", err)
	}
	decoded, err := decodeNATSJobHeartbeat(payload)
	if err != nil {
		t.Fatalf("decode valid heartbeat: %v", err)
	}
	if decoded.MessageID != message.MessageID || decoded.JobID != message.JobID ||
		decoded.ClaimID != message.ClaimID || decoded.DeviceID != message.DeviceID ||
		decoded.Sequence != message.Sequence {
		t.Fatalf("decoded heartbeat = %+v, want %+v", decoded, message)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSJobHeartbeat([]byte(unknown)); err == nil {
		t.Fatal("unknown heartbeat field was accepted")
	}
	if _, err := decodeNATSJobHeartbeat(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
	message.Sequence = 0
	if _, err := encodeNATSJobHeartbeat(message); err == nil {
		t.Fatal("zero heartbeat sequence was accepted")
	}
	message.Sequence = maxNATSJobHeartbeatSequence + 1
	if _, err := encodeNATSJobHeartbeat(message); err == nil {
		t.Fatal("heartbeat sequence outside SQLite integer range was accepted")
	}
}

func TestRecordNATSJobHeartbeatIsClaimBoundAndMonotonic(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-heartbeat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const jobID = "22222222-2222-4222-8222-222222222222"
	const deviceID = "33333333-3333-4333-8333-333333333333"
	const claimID = "44444444-4444-4444-8444-444444444444"
	if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "heartbeat-host"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)",
		jobID, deviceID, claimID); err != nil {
		t.Fatal(err)
	}
	heartbeat := natsJobHeartbeatMessage{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobHeartbeatType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: jobID, ClaimID: claimID, DeviceID: deviceID, Sequence: 1,
	}
	code, status, failure := recordNATSJobHeartbeat(ctx, db, heartbeat)
	if code != http.StatusOK || status != "heartbeat_recorded" || failure != "" {
		t.Fatalf("first heartbeat = (%d,%q,%q)", code, status, failure)
	}
	heartbeat.Sequence = 1
	heartbeat.MessageID = "55555555-5555-4555-8555-555555555555"
	code, status, failure = recordNATSJobHeartbeat(ctx, db, heartbeat)
	if code != http.StatusOK || status != "duplicate_ignored" || failure != "" {
		t.Fatalf("duplicate heartbeat = (%d,%q,%q)", code, status, failure)
	}
	var sequence int64
	if err := db.QueryRowContext(ctx,
		"SELECT last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&sequence); err != nil {
		t.Fatal(err)
	}
	if sequence != 1 {
		t.Fatalf("stored sequence after duplicate = %d, want 1", sequence)
	}
	heartbeat.Sequence = 2
	code, status, failure = recordNATSJobHeartbeat(ctx, db, heartbeat)
	if code != http.StatusOK || status != "heartbeat_recorded" || failure != "" {
		t.Fatalf("second heartbeat = (%d,%q,%q)", code, status, failure)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&sequence); err != nil {
		t.Fatal(err)
	}
	if sequence != 2 {
		t.Fatalf("stored sequence after second heartbeat = %d, want 2", sequence)
	}
	heartbeat.Sequence = 3
	heartbeat.ClaimID = "66666666-6666-4666-8666-666666666666"
	code, _, failure = recordNATSJobHeartbeat(ctx, db, heartbeat)
	if code != http.StatusConflict || failure != "stale_job_claim" {
		t.Fatalf("stale-claim heartbeat = (%d,%q), want conflict", code, failure)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE job_targets SET status='succeeded' WHERE job_id=? AND device_id=?", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
	heartbeat.ClaimID = claimID
	code, _, failure = recordNATSJobHeartbeat(ctx, db, heartbeat)
	if code != http.StatusConflict || failure != "job_target_not_running" {
		t.Fatalf("terminal-target heartbeat = (%d,%q), want conflict", code, failure)
	}
}


func TestNATSJobProgressEnvelopeIsStrictAndVersioned(t *testing.T) {
	message := natsJobProgressMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobProgressType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: "22222222-2222-4222-8222-222222222222",
		ClaimID: "44444444-4444-4444-8444-444444444444",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		Sequence: 1,
		Stage: "executing",
		Message: "The requested action is executing.",
	}
	payload, err := encodeNATSJobProgress(message)
	if err != nil {
		t.Fatalf("encode valid progress event: %v", err)
	}
	decoded, err := decodeNATSJobProgress(payload)
	if err != nil {
		t.Fatalf("decode valid progress event: %v", err)
	}
	if decoded.MessageID != message.MessageID || decoded.JobID != message.JobID ||
		decoded.ClaimID != message.ClaimID || decoded.DeviceID != message.DeviceID ||
		decoded.Sequence != message.Sequence || decoded.Stage != message.Stage ||
		decoded.Message != message.Message {
		t.Fatalf("decoded progress = %+v, want %+v", decoded, message)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + ",\"unexpected\":true}"
	if _, err := decodeNATSJobProgress([]byte(unknown)); err == nil {
		t.Fatal("unknown progress field was accepted")
	}
	if _, err := decodeNATSJobProgress(append(append([]byte(nil), payload...), []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
	invalid := message
	invalid.Stage = "completed"
	if _, err := encodeNATSJobProgress(invalid); err == nil {
		t.Fatal("unsupported progress stage was accepted")
	}
	invalid = message
	invalid.Message = "line one\nline two"
	if _, err := encodeNATSJobProgress(invalid); err == nil {
		t.Fatal("multiline progress message was accepted")
	}
	invalid = message
	invalid.Sequence = 0
	if _, err := encodeNATSJobProgress(invalid); err == nil {
		t.Fatal("zero progress sequence was accepted")
	}
}

func TestRecordNATSJobProgressIsClaimBoundMonotonicAndDurable(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-progress.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const jobID = "22222222-2222-4222-8222-222222222222"
	const deviceID = "33333333-3333-4333-8333-333333333333"
	const claimID = "44444444-4444-4444-8444-444444444444"
	if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "progress-host"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)", jobID, deviceID, claimID); err != nil {
		t.Fatal(err)
	}
	progress := natsJobProgressMessage{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobProgressType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		JobID: jobID, ClaimID: claimID, DeviceID: deviceID,
		Sequence: 1, Stage: "preparing", Message: "The Agent accepted the job and is preparing execution.",
	}
	code, status, failure := recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusOK || status != "progress_recorded" || failure != "" {
		t.Fatalf("first progress event = (%d,%q,%q)", code, status, failure)
	}
	progress.MessageID = "55555555-5555-4555-8555-555555555555"
	code, status, failure = recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusOK || status != "duplicate_ignored" || failure != "" {
		t.Fatalf("duplicate sequence = (%d,%q,%q)", code, status, failure)
	}
	var eventCount, cursor int64
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM job_progress_events WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT last_progress_sequence FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if eventCount != 1 || cursor != 1 {
		t.Fatalf("after duplicate: event_count=%d cursor=%d, want 1/1", eventCount, cursor)
	}
	progress.MessageID = "11111111-1111-4111-8111-111111111111"
	progress.Sequence = 2
	code, _, failure = recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusConflict || failure != "progress_message_id_reused" {
		t.Fatalf("reused message ID = (%d,%q), want conflict", code, failure)
	}
	progress.MessageID = "66666666-6666-4666-8666-666666666666"
	progress.Sequence = 2
	progress.Stage = "executing"
	progress.Message = "The requested action is executing."
	code, status, failure = recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusOK || status != "progress_recorded" || failure != "" {
		t.Fatalf("second progress event = (%d,%q,%q)", code, status, failure)
	}
	progress.MessageID = "77777777-7777-4777-8777-777777777777"
	progress.Sequence = 3
	progress.ClaimID = "88888888-8888-4888-8888-888888888888"
	code, _, failure = recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusConflict || failure != "stale_job_claim" {
		t.Fatalf("stale-claim progress = (%d,%q), want conflict", code, failure)
	}
	progress.ClaimID = claimID
	if _, err := db.ExecContext(ctx, "UPDATE job_targets SET status='succeeded' WHERE job_id=? AND device_id=?", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
	code, _, failure = recordNATSJobProgress(ctx, db, progress)
	if code != http.StatusConflict || failure != "job_target_not_running" {
		t.Fatalf("terminal-target progress = (%d,%q), want conflict", code, failure)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM job_progress_events WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT last_progress_sequence FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&cursor); err != nil {
		t.Fatal(err)
	}
	if eventCount != 2 || cursor != 2 {
		t.Fatalf("after stale/terminal messages: event_count=%d cursor=%d, want 2/2", eventCount, cursor)
	}
}



func TestRecordNATSJobProgressRetentionKeepsLatest200AndCursor(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-progress-retention.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const jobID = "22222222-2222-4222-8222-222222222222"
	const deviceID = "33333333-3333-4333-8333-333333333333"
	const claimID = "44444444-4444-4444-8444-444444444444"
	if _, err := db.ExecContext(ctx, "INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')", deviceID, "retention-host"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)", jobID, deviceID, claimID); err != nil {
		t.Fatal(err)
	}
	for sequence := 1; sequence <= natsJobProgressHistoryLimit+5; sequence++ {
		progress := natsJobProgressMessage{
			ProtocolVersion:natsWorkMessageVersion,
			Type:natsJobProgressType,
			MessageID:fmt.Sprintf("99999999-9999-4999-8999-%012d", sequence),
			JobID:jobID,ClaimID:claimID,DeviceID:deviceID,
			Sequence:uint64(sequence),Stage:"executing",
			Message:fmt.Sprintf("Progress event %d",sequence),
		}
		code,status,failure:=recordNATSJobProgress(ctx,db,progress)
		if code!=http.StatusOK||status!="progress_recorded"||failure!=""{
			t.Fatalf("record progress %d = (%d,%q,%q)",sequence,code,status,failure)
		}
	}
	var count, minSequence, maxSequence, cursor int64
	if err:=db.QueryRowContext(ctx,"SELECT count(*),min(sequence),max(sequence) FROM job_progress_events WHERE job_id=?",jobID).Scan(&count,&minSequence,&maxSequence);err!=nil{
		t.Fatal(err)
	}
	if err:=db.QueryRowContext(ctx,"SELECT last_progress_sequence FROM job_targets WHERE job_id=? AND device_id=?",jobID,deviceID).Scan(&cursor);err!=nil{
		t.Fatal(err)
	}
	if count!=natsJobProgressHistoryLimit||minSequence!=6||maxSequence!=int64(natsJobProgressHistoryLimit+5)||cursor!=maxSequence{
		t.Fatalf("retained progress count/min/max/cursor=%d/%d/%d/%d; want %d/6/%d/%d",
			count,minSequence,maxSequence,cursor,natsJobProgressHistoryLimit,natsJobProgressHistoryLimit+5,natsJobProgressHistoryLimit+5)
	}
	// Retention must not weaken duplicate detection: an old sequence that was
	// pruned from history is still rejected using the durable per-claim cursor.
	oldProgress:=natsJobProgressMessage{
		ProtocolVersion:natsWorkMessageVersion,Type:natsJobProgressType,
		MessageID:"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",JobID:jobID,ClaimID:claimID,
		DeviceID:deviceID,Sequence:1,Stage:"preparing",Message:"Late duplicate from pruned history.",
	}
	code,status,failure:=recordNATSJobProgress(ctx,db,oldProgress)
	if code!=http.StatusOK||status!="duplicate_ignored"||failure!=""{
		t.Fatalf("pruned old sequence replay = (%d,%q,%q)",code,status,failure)
	}
	var finalCount int
	if err:=db.QueryRowContext(ctx,"SELECT count(*) FROM job_progress_events WHERE job_id=?",jobID).Scan(&finalCount);err!=nil{
		t.Fatal(err)
	}
	if finalCount!=natsJobProgressHistoryLimit{
		t.Fatalf("duplicate replay changed retained event count to %d",finalCount)
	}
}


func TestNATSJobForceCancelEnvelopesAndOutboxSubjectAreStrict(t *testing.T) {
	message:=natsJobForceCancelMessage{
		ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelType,
		MessageID:"11111111-1111-4111-8111-111111111111",
		RequestID:"22222222-2222-4222-8222-222222222222",
		JobID:"33333333-3333-4333-8333-333333333333",
		ClaimID:"44444444-4444-4444-8444-444444444444",
		DeviceID:"55555555-5555-4555-8555-555555555555",
		Reason:"Approved administrator cancellation",RequestedAt:time.Now().UTC(),
	}
	payload,err:=encodeNATSJobForceCancelMessage(message);if err!=nil{t.Fatal(err)}
	decoded,err:=decodeNATSJobForceCancelMessage(payload);if err!=nil{t.Fatal(err)}
	if decoded!=message{t.Fatalf("decoded Force cancel message=%+v want %+v",decoded,message)}
	subject,err:=natsJobForceCancelSubject(message.DeviceID);if err!=nil{t.Fatal(err)}
	if err:=validateNATSOutboxMessage(subject,payload);err!=nil{t.Fatalf("valid Force cancel outbox rejected: %v",err)}
	if err:=validateNATSOutboxMessage(natsDeviceSubjectRoot+"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.control",payload);err==nil{
		t.Fatal("Force cancel outbox was accepted on another device control subject")
	}
	unknown:=strings.TrimSuffix(string(payload),"}")+",\"unexpected\":true}"
	if _,err:=decodeNATSJobForceCancelMessage([]byte(unknown));err==nil{t.Fatal("unknown Force cancel message field was accepted")}
	if _,err:=decodeNATSJobForceCancelMessage(append(append([]byte(nil),payload...),[]byte("{}")...));err==nil{t.Fatal("trailing JSON was accepted")}
	invalid:=message;invalid.Reason=strings.Repeat("x",maxNATSJobForceCancelReason+1)
	if _,err:=encodeNATSJobForceCancelMessage(invalid);err==nil{t.Fatal("oversized Force cancel reason was accepted")}
	if _,err:=natsJobForceCancelSubject("bad.device");err==nil{t.Fatal("unsafe Force cancel subject identity was accepted")}

	result:=natsJobForceCancelResultMessage{
		ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelResultType,
		MessageID:message.MessageID,RequestID:message.RequestID,JobID:message.JobID,
		ClaimID:message.ClaimID,DeviceID:message.DeviceID,Outcome:"stopped",
		Detail:"Agent confirmed process tree termination",ReportedAt:time.Now().UTC(),
	}
	resultPayload,err:=encodeNATSJobForceCancelResult(result);if err!=nil{t.Fatal(err)}
	decodedResult,err:=decodeNATSJobForceCancelResult(resultPayload);if err!=nil{t.Fatal(err)}
	if decodedResult!=result{t.Fatalf("decoded Force cancel result=%+v want %+v",decodedResult,result)}
	result.Outcome="requested"
	if _,err:=encodeNATSJobForceCancelResult(result);err==nil{t.Fatal("unsupported Force cancel outcome was accepted")}

	ack,err:=encodeNATSJobForceCancelAck(natsJobForceCancelAck{
		ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelAckType,
		MessageID:message.MessageID,RequestID:message.RequestID,JobID:message.JobID,
		ClaimID:message.ClaimID,DeviceID:message.DeviceID,Accepted:true,
		HTTPStatus:http.StatusOK,Status:"completed",
	})
	if err!=nil{t.Fatalf("encode valid Force cancel acknowledgement: %v",err)}
	var decodedAck natsJobForceCancelAck
	if err:=json.Unmarshal(ack,&decodedAck);err!=nil{t.Fatal(err)}
	if !decodedAck.Accepted||decodedAck.MessageID!=message.MessageID||decodedAck.RequestID!=message.RequestID{
		t.Fatalf("Force cancel acknowledgement correlation mismatch: %+v",decodedAck)
	}
}


func TestNATSDeviceHeartbeatEnvelopeAndAcknowledgementAreStrictAndVersioned(t *testing.T) {
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	message := natsDeviceHeartbeatMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceHeartbeatType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		DeviceID: "33333333-3333-4333-8333-333333333333",
		Hostname: "managed-linux-01",
		OSFamily: "linux",
		OSVersion: "Debian GNU/Linux 13 (trixie)",
		ReportedAt: now,
	}
	payload, err := encodeNATSDeviceHeartbeat(message)
	if err != nil {
		t.Fatalf("encode valid NATS device heartbeat: %v", err)
	}
	decoded, err := decodeNATSDeviceHeartbeat(payload)
	if err != nil {
		t.Fatalf("decode valid NATS device heartbeat: %v", err)
	}
	if decoded.ProtocolVersion != message.ProtocolVersion || decoded.Type != message.Type ||
		decoded.MessageID != message.MessageID || decoded.DeviceID != message.DeviceID ||
		decoded.Hostname != message.Hostname || decoded.OSFamily != message.OSFamily ||
		decoded.OSVersion != message.OSVersion || !decoded.ReportedAt.Equal(now) {
		t.Fatalf("decoded device heartbeat = %+v, want %+v", decoded, message)
	}

	unknown := strings.TrimSuffix(string(payload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSDeviceHeartbeat([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS device heartbeat field was accepted")
	}
	if _, err := decodeNATSDeviceHeartbeat(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS device heartbeat JSON was accepted")
	}
	invalid := message
	invalid.ProtocolVersion++
	if _, err := encodeNATSDeviceHeartbeat(invalid); err == nil {
		t.Fatal("unsupported NATS device heartbeat version was accepted")
	}
	invalid = message
	invalid.OSFamily = "linux.*"
	if _, err := encodeNATSDeviceHeartbeat(invalid); err == nil {
		t.Fatal("NATS device heartbeat accepted subject metacharacters in OS family")
	}
	invalid = message
	invalid.Hostname = strings.Repeat("h", maxNATSDeviceHostnameBytes+1)
	if _, err := encodeNATSDeviceHeartbeat(invalid); err == nil {
		t.Fatal("oversized NATS device hostname was accepted")
	}

	ack := natsDeviceHeartbeatAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceHeartbeatAckType,
		MessageID: message.MessageID,
		DeviceID: message.DeviceID,
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Status: "ok",
		ServerTime: now.Add(time.Second),
	}
	ackPayload, err := encodeNATSDeviceHeartbeatAck(ack)
	if err != nil {
		t.Fatalf("encode valid NATS device heartbeat acknowledgement: %v", err)
	}
	decodedAck, err := decodeNATSDeviceHeartbeatAck(ackPayload)
	if err != nil {
		t.Fatalf("decode valid NATS device heartbeat acknowledgement: %v", err)
	}
	if decodedAck.MessageID != ack.MessageID || decodedAck.DeviceID != ack.DeviceID ||
		!decodedAck.Accepted || decodedAck.Status != "ok" || !decodedAck.ServerTime.Equal(ack.ServerTime) {
		t.Fatalf("decoded device heartbeat ACK = %+v, want %+v", decodedAck, ack)
	}
	ackUnknown := strings.TrimSuffix(string(ackPayload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSDeviceHeartbeatAck([]byte(ackUnknown)); err == nil {
		t.Fatal("unknown NATS device heartbeat acknowledgement field was accepted")
	}
	if _, err := decodeNATSDeviceHeartbeatAck(append(ackPayload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS device heartbeat acknowledgement JSON was accepted")
	}
	ack.Accepted = false
	ack.HTTPStatus = http.StatusServiceUnavailable
	if _, err := encodeNATSDeviceHeartbeatAck(ack); err != nil {
		t.Fatalf("encode consistent rejected heartbeat acknowledgement: %v", err)
	}
	ack.HTTPStatus = http.StatusOK
	if _, err := encodeNATSDeviceHeartbeatAck(ack); err == nil {
		t.Fatal("accepted flag inconsistent with HTTP status was accepted")
	}
}


func TestNATSJobAcceptanceEnvelopeAndAcknowledgementAreStrictAndVersioned(t *testing.T) {
	acceptedAt := time.Date(2026, 12, 10, 1, 0, 0, 123000000, time.UTC).Format(time.RFC3339Nano)
	message := natsJobAcceptanceMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobAcceptanceType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		DeviceID: "22222222-2222-4222-8222-222222222222",
		JobID: "33333333-3333-4333-8333-333333333333",
		ClaimID: "44444444-4444-4444-8444-444444444444",
		AcceptanceID: "55555555-5555-4555-8555-555555555555",
		AcceptedAt: acceptedAt,
	}
	payload, err := encodeNATSJobAcceptance(message)
	if err != nil {
		t.Fatalf("encode valid NATS Job acceptance: %v", err)
	}
	decoded, err := decodeNATSJobAcceptance(payload)
	if err != nil {
		t.Fatalf("decode valid NATS Job acceptance: %v", err)
	}
	if decoded.ProtocolVersion != message.ProtocolVersion || decoded.Type != message.Type ||
		decoded.MessageID != message.MessageID || decoded.DeviceID != message.DeviceID ||
		decoded.JobID != message.JobID || decoded.ClaimID != message.ClaimID ||
		decoded.AcceptanceID != message.AcceptanceID || decoded.AcceptedAt != message.AcceptedAt {
		t.Fatalf("decoded NATS Job acceptance = %+v, want %+v", decoded, message)
	}

	unknown := strings.TrimSuffix(string(payload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSJobAcceptance([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS Job acceptance field was accepted")
	}
	if _, err := decodeNATSJobAcceptance(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job acceptance JSON was accepted")
	}
	invalid := message
	invalid.ProtocolVersion++
	if _, err := encodeNATSJobAcceptance(invalid); err == nil {
		t.Fatal("unsupported NATS Job acceptance version was accepted")
	}
	invalid = message
	invalid.AcceptedAt = "2026-12-10T01:00:00+00:00"
	if _, err := encodeNATSJobAcceptance(invalid); err == nil {
		t.Fatal("non-canonical NATS acceptance timestamp was accepted")
	}

	ack := natsJobAcceptanceAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobAcceptanceAckType,
		MessageID: message.MessageID,
		DeviceID: message.DeviceID,
		JobID: message.JobID,
		ClaimID: message.ClaimID,
		AcceptanceID: message.AcceptanceID,
		AcceptedAt: message.AcceptedAt,
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Status: "already_recorded",
	}
	ackPayload, err := encodeNATSJobAcceptanceAck(ack)
	if err != nil {
		t.Fatalf("encode valid NATS Job acceptance acknowledgement: %v", err)
	}
	decodedAck, err := decodeNATSJobAcceptanceAck(ackPayload)
	if err != nil {
		t.Fatalf("decode valid NATS Job acceptance acknowledgement: %v", err)
	}
	if decodedAck.MessageID != message.MessageID || decodedAck.DeviceID != message.DeviceID ||
		decodedAck.JobID != message.JobID || decodedAck.ClaimID != message.ClaimID ||
		decodedAck.AcceptanceID != message.AcceptanceID || decodedAck.AcceptedAt != message.AcceptedAt ||
		!decodedAck.Accepted || decodedAck.Status != "already_recorded" {
		t.Fatalf("decoded NATS acceptance ACK = %+v, want %+v", decodedAck, ack)
	}
	ackUnknown := strings.TrimSuffix(string(ackPayload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSJobAcceptanceAck([]byte(ackUnknown)); err == nil {
		t.Fatal("unknown NATS Job acceptance acknowledgement field was accepted")
	}
	if _, err := decodeNATSJobAcceptanceAck(append(ackPayload, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS Job acceptance acknowledgement JSON was accepted")
	}
	ack.Accepted = false
	ack.HTTPStatus = http.StatusGone
	ack.Error = "delivery_expired"
	if _, err := encodeNATSJobAcceptanceAck(ack); err != nil {
		t.Fatalf("encode rejected delivery-expired ACK: %v", err)
	}
	ack.HTTPStatus = http.StatusOK
	if _, err := encodeNATSJobAcceptanceAck(ack); err == nil {
		t.Fatal("acceptance ACK accepted flag inconsistent with HTTP status")
	}
}
