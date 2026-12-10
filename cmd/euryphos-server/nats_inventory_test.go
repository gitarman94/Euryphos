package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func validNATSInventoryFixture(deviceID, messageID string, observedAt time.Time, payload []byte) (natsInventoryUploadMessage, []byte, error) {
	message := natsInventoryUploadMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsInventoryUploadType,
		MessageID: messageID,
		DeviceID: deviceID,
		Category: "services",
		ObservedAt: observedAt.UTC(),
	}
	encoded, err := encodeNATSInventoryUpload(message, payload)
	if err != nil {
		return natsInventoryUploadMessage{}, nil, err
	}
	decoded, _, err := decodeNATSInventoryUpload(encoded)
	if err != nil {
		return natsInventoryUploadMessage{}, nil, err
	}
	return decoded, encoded, nil
}

func newNATSInventoryTestServer(t *testing.T) (*Server, string, func()) {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-inventory.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		t.Fatalf("migrate NATS inventory test database: %v", err)
	}
	const deviceID = "22222222-2222-4222-8222-222222222222"
	if _, err := db.ExecContext(ctx,
		"INSERT INTO devices(id,hostname,status) VALUES(?,?,'approved')",
		deviceID, "nats-inventory-test",
	); err != nil {
		_ = db.Close()
		t.Fatalf("insert NATS inventory test device: %v", err)
	}
	return &Server{db: db}, deviceID, func() { _ = db.Close() }
}

func natsInventoryTestMessage(deviceID string) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func TestNATSInventoryUploadContractIsStrictAndBounded(t *testing.T) {
	const deviceID = "22222222-2222-4222-8222-222222222222"
	const messageID = "11111111-1111-4111-8111-111111111111"
	raw := []byte(`{"collection_status":"unavailable","note":"` + strings.Repeat("bounded-", 40<<10) + `"}`)
	message, encoded, err := validNATSInventoryFixture(deviceID, messageID, time.Date(2026, 12, 10, 16, 0, 0, 0, time.UTC), raw)
	if err != nil {
		t.Fatalf("encode NATS inventory snapshot: %v", err)
	}
	decoded, payload, err := decodeNATSInventoryUpload(encoded)
	if err != nil {
		t.Fatalf("decode compressed NATS inventory snapshot: %v", err)
	}
	if decoded.MessageID != message.MessageID || decoded.DeviceID != message.DeviceID ||
		decoded.Category != message.Category || !decoded.ObservedAt.Equal(message.ObservedAt) ||
		!bytes.Equal(payload, raw) {
		t.Fatalf("decoded NATS inventory does not match source: message=%+v bytes=%d", decoded, len(payload))
	}
	if len(encoded) >= len(raw) {
		t.Fatalf("compressed NATS inventory frame was not bounded/compressed: wire=%d raw=%d", len(encoded), len(raw))
	}
	unknown := strings.TrimSuffix(string(encoded), "}") + `, "unexpected":true}`
	if _, _, err := decodeNATSInventoryUpload([]byte(unknown)); err == nil {
		t.Fatal("unknown NATS inventory envelope field was accepted")
	}
	if _, _, err := decodeNATSInventoryUpload(append(encoded, []byte("{}")...)); err == nil {
		t.Fatal("trailing NATS inventory JSON was accepted")
	}
	badDigest := message
	badDigest.PayloadSHA256 = strings.Repeat("0", 64)
	badDigest.PayloadBase64 = message.PayloadBase64
	badPayload, err := json.Marshal(badDigest)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := decodeNATSInventoryUpload(badPayload); err == nil {
		t.Fatal("inventory payload digest mismatch was accepted")
	}
	if _, err := encodeNATSInventoryUpload(message, bytes.Repeat([]byte("x"), maxNATSInventoryPayloadBytes+1)); err == nil {
		t.Fatal("oversized uncompressed inventory snapshot was accepted")
	}
}

func TestNATSInventoryUploadReceiptIsTransactionalAndIdempotent(t *testing.T) {
	server, deviceID, cleanup := newNATSInventoryTestServer(t)
	defer cleanup()
	observedAt := time.Date(2026, 12, 10, 16, 10, 0, 0, time.UTC)
	raw := []byte(`{"collection_status":"unavailable","services":[]}`)
	message, _, err := validNATSInventoryFixture(deviceID, "11111111-1111-4111-8111-111111111111", observedAt, raw)
	if err != nil {
		t.Fatal(err)
	}
	natsMessage := natsInventoryTestMessage(deviceID)
	first, err := natsInventoryUploadResponse(server, natsMessage, message, raw)
	if err != nil {
		t.Fatalf("record first NATS inventory snapshot: %v", err)
	}
	if !first.Accepted || first.Status != "recorded" || first.MessageID != message.MessageID {
		t.Fatalf("first NATS inventory acknowledgement = %+v", first)
	}
	firstBytes, err := encodeNATSInventoryUploadAck(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSInventoryUploadAck(firstBytes); err != nil {
		t.Fatalf("validate Agent-side NATS inventory acknowledgement: %v", err)
	}

	retry, err := natsInventoryUploadResponse(server, natsMessage, message, raw)
	if err != nil {
		t.Fatalf("retry same NATS inventory snapshot after lost reply: %v", err)
	}
	if !retry.Accepted || retry.Status != "duplicate_ignored" || retry.MessageID != message.MessageID {
		t.Fatalf("duplicate NATS inventory acknowledgement = %+v", retry)
	}
	var historyCount, receiptCount int
	if err := server.db.QueryRow(
		"SELECT count(*) FROM device_inventory_history WHERE device_id=? AND category=?",
		deviceID, message.Category,
	).Scan(&historyCount); err != nil {
		t.Fatal(err)
	}
	if historyCount != 1 {
		t.Fatalf("duplicate inventory retry created %d history rows, want exactly one", historyCount)
	}
	if err := server.db.QueryRow(
		"SELECT count(*) FROM nats_inventory_receipts WHERE device_id=? AND message_id=?",
		deviceID, message.MessageID,
	).Scan(&receiptCount); err != nil {
		t.Fatal(err)
	}
	if receiptCount != 1 {
		t.Fatalf("inventory receipt ledger has %d rows, want exactly one", receiptCount)
	}

	changed := []byte(`{"collection_status":"unavailable","services":[],"different":true}`)
	reused, _, err := validNATSInventoryFixture(deviceID, message.MessageID, observedAt, changed)
	if err != nil {
		t.Fatal(err)
	}
	reusedAck, err := natsInventoryUploadResponse(server, natsMessage, reused, changed)
	if err != nil {
		t.Fatalf("resolve reused inventory message ID: %v", err)
	}
	if reusedAck.Accepted || reusedAck.HTTPStatus != http.StatusConflict || reusedAck.Error != "inventory_message_id_reused" {
		t.Fatalf("reused inventory message ID acknowledgement = %+v", reusedAck)
	}
}

func TestNATSInventoryUploadStaleSnapshotIsTerminalAndDoesNotOverwrite(t *testing.T) {
	server, deviceID, cleanup := newNATSInventoryTestServer(t)
	defer cleanup()
	newerAt := time.Date(2026, 12, 10, 16, 20, 0, 0, time.UTC)
	newerPayload := []byte(`{"collection_status":"unavailable","services":[],"generation":2}`)
	newer, _, err := validNATSInventoryFixture(deviceID, "11111111-1111-4111-8111-111111111111", newerAt, newerPayload)
	if err != nil {
		t.Fatal(err)
	}
	message := natsInventoryTestMessage(deviceID)
	if ack, err := natsInventoryUploadResponse(server, message, newer, newerPayload); err != nil || !ack.Accepted {
		t.Fatalf("record newer inventory: ack=%+v err=%v", ack, err)
	}

	olderAt := newerAt.Add(-time.Minute)
	olderPayload := []byte(`{"collection_status":"unavailable","services":[],"generation":1}`)
	older, _, err := validNATSInventoryFixture(deviceID, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", olderAt, olderPayload)
	if err != nil {
		t.Fatal(err)
	}
	staleAck, err := natsInventoryUploadResponse(server, message, older, olderPayload)
	if err != nil {
		t.Fatalf("resolve stale inventory upload: %v", err)
	}
	if !staleAck.Accepted || staleAck.Status != "stale_ignored" {
		t.Fatalf("stale inventory upload was not terminally acknowledged: %+v", staleAck)
	}
	var currentPayload, currentObserved string
	if err := server.db.QueryRow(
		"SELECT payload,observed_at FROM device_inventory WHERE device_id=? AND category=?",
		deviceID, "services",
	).Scan(&currentPayload, &currentObserved); err != nil {
		t.Fatal(err)
	}
	if currentPayload != string(newerPayload) || currentObserved != newerAt.Format(time.RFC3339Nano) {
		t.Fatalf("stale upload overwrote current inventory: payload=%s observed=%s", currentPayload, currentObserved)
	}
}

func TestNATSInventoryUploadRejectsSubjectAndReplyInboxMismatch(t *testing.T) {
	server, deviceID, cleanup := newNATSInventoryTestServer(t)
	defer cleanup()
	raw := []byte(`{"collection_status":"unavailable","services":[]}`)
	upload, _, err := validNATSInventoryFixture(deviceID, "11111111-1111-4111-8111-111111111111", time.Now().UTC(), raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		message *nats.Msg
	}{
		{
			name: "mismatched device subject",
			message: &nats.Msg{Subject: natsDeviceSubjectRoot+"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.results", Reply: validNATSJobAcceptanceReplySubject()},
		},
		{
			name: "missing private reply",
			message: &nats.Msg{Subject: natsDeviceSubjectRoot+deviceID+".results"},
		},
		{
			name: "public reply",
			message: &nats.Msg{Subject: natsDeviceSubjectRoot+deviceID+".results", Reply: "_INBOX.public.reply"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := natsInventoryUploadResponse(server, tc.message, upload, raw); err == nil {
				t.Fatal("NATS inventory request with invalid subject/reply was accepted")
			}
		})
	}
}

func TestNATSInventoryHistoryIsBoundedPerDeviceCategory(t *testing.T) {
	server, deviceID, cleanup := newNATSInventoryTestServer(t)
	defer cleanup()
	message := natsInventoryTestMessage(deviceID)
	base := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	for i := 0; i < inventoryHistoryRetentionPerCategory+23; i++ {
		payload := []byte(fmt.Sprintf(`{"collection_status":"unavailable","services":[],"generation":%d}`, i))
		messageID := fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1)
		upload, _, err := validNATSInventoryFixture(deviceID, messageID, base.Add(time.Duration(i)*time.Second), payload)
		if err != nil {
			t.Fatalf("encode inventory generation %d: %v", i, err)
		}
		ack, err := natsInventoryUploadResponse(server, message, upload, payload)
		if err != nil || !ack.Accepted {
			t.Fatalf("store inventory generation %d: ack=%+v err=%v", i, ack, err)
		}
	}
	var historyCount int
	if err := server.db.QueryRow(
		"SELECT count(*) FROM device_inventory_history WHERE device_id=? AND category='services'",
		deviceID,
	).Scan(&historyCount); err != nil {
		t.Fatal(err)
	}
	if historyCount != inventoryHistoryRetentionPerCategory {
		t.Fatalf("inventory history retained %d snapshots, want %d", historyCount, inventoryHistoryRetentionPerCategory)
	}
	var receiptCount int
	if err := server.db.QueryRow("SELECT count(*) FROM nats_inventory_receipts WHERE device_id=?", deviceID).Scan(&receiptCount); err != nil {
		t.Fatal(err)
	}
	if receiptCount != natsInventoryReceiptRetentionPerDevice {
		t.Fatalf("NATS inventory receipt ledger contains %d rows, want bounded at %d", receiptCount, natsInventoryReceiptRetentionPerDevice)
	}
}
