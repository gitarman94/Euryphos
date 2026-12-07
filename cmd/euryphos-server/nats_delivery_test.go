package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
