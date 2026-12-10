package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsPolicySyncWakeType        = "policy_sync_available"
	natsPolicySyncWakeReceiptType = "policy_sync_received"
	maxNATSPolicySyncWakeBytes    = 4 << 10
)

type natsPolicySyncWakeMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	AssignmentID    string    `json:"assignment_id"`
	DeviceID        string    `json:"device_id"`
	Change          string    `json:"change"`
	CreatedAt       time.Time `json:"created_at"`
}

type natsPolicySyncWakeReceipt struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	ReceivedAt      time.Time `json:"received_at"`
}

func validateNATSPolicySyncWakeMessage(message natsPolicySyncWakeMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion ||
		message.Type != natsPolicySyncWakeType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.AssignmentID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		(message.Change != "assigned" && message.Change != "withdrawn") ||
		message.CreatedAt.IsZero() {
		return errors.New("NATS Policy-sync wake notification has an unsupported version or invalid identity, change, or timestamp")
	}
	return nil
}

func encodeNATSPolicySyncWakeMessage(message natsPolicySyncWakeMessage) ([]byte, error) {
	if err := validateNATSPolicySyncWakeMessage(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Policy-sync wake notification: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSPolicySyncWakeBytes {
		return nil, errors.New("NATS Policy-sync wake notification is empty or oversized")
	}
	return payload, nil
}

func decodeNATSPolicySyncWakeMessage(payload []byte) (natsPolicySyncWakeMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSPolicySyncWakeBytes {
		return natsPolicySyncWakeMessage{}, errors.New("NATS Policy-sync wake notification is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsPolicySyncWakeMessage
	if err := decoder.Decode(&message); err != nil {
		return natsPolicySyncWakeMessage{}, errors.New("NATS Policy-sync wake notification is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsPolicySyncWakeMessage{}, errors.New("NATS Policy-sync wake notification contains trailing JSON")
	}
	if err := validateNATSPolicySyncWakeMessage(message); err != nil {
		return natsPolicySyncWakeMessage{}, err
	}
	return message, nil
}

func validateNATSPolicySyncWakeReceipt(receipt natsPolicySyncWakeReceipt) error {
	if receipt.ProtocolVersion != natsWorkMessageVersion ||
		receipt.Type != natsPolicySyncWakeReceiptType ||
		!natsMessageUUIDPattern.MatchString(receipt.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(receipt.DeviceID) ||
		receipt.ReceivedAt.IsZero() {
		return errors.New("NATS Policy-sync wake receipt has an unsupported version or invalid identity or timestamp")
	}
	return nil
}

func decodeNATSPolicySyncWakeReceipt(payload []byte) (natsPolicySyncWakeReceipt, error) {
	if len(payload) == 0 || len(payload) > maxNATSPolicySyncWakeBytes {
		return natsPolicySyncWakeReceipt{}, errors.New("NATS Policy-sync wake receipt is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var receipt natsPolicySyncWakeReceipt
	if err := decoder.Decode(&receipt); err != nil {
		return natsPolicySyncWakeReceipt{}, errors.New("NATS Policy-sync wake receipt is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsPolicySyncWakeReceipt{}, errors.New("NATS Policy-sync wake receipt contains trailing JSON")
	}
	if err := validateNATSPolicySyncWakeReceipt(receipt); err != nil {
		return natsPolicySyncWakeReceipt{}, err
	}
	return receipt, nil
}

// enqueueNATSPolicySyncWakeMessages writes one durable wake event for each
// frozen assignment target inside the assignment or withdrawal transaction.
func enqueueNATSPolicySyncWakeMessages(
	ctx context.Context,
	tx *sql.Tx,
	assignmentID, change string,
	createdAt time.Time,
) (int, error) {
	if ctx == nil || tx == nil || !natsMessageUUIDPattern.MatchString(assignmentID) ||
		(change != "assigned" && change != "withdrawn") || createdAt.IsZero() {
		return 0, errors.New("NATS Policy-sync wake outbox requires a valid transaction, assignment, change, and timestamp")
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT device_id FROM policy_assignment_targets WHERE assignment_id=? ORDER BY device_id",
		assignmentID,
	)
	if err != nil {
		return 0, fmt.Errorf("read Policy assignment targets for NATS wake: %w", err)
	}
	var deviceIDs []string
	for rows.Next() {
		var deviceID string
		if err := rows.Scan(&deviceID); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("read Policy assignment NATS wake target: %w", err)
		}
		deviceIDs = append(deviceIDs, deviceID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate Policy assignment NATS wake targets: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close Policy assignment NATS wake target query: %w", err)
	}
	if len(deviceIDs) == 0 {
		return 0, errors.New("NATS Policy-sync wake cannot be queued without assignment targets")
	}

	created := createdAt.UTC()
	createdText := created.Format(time.RFC3339Nano)
	count := 0
	for _, deviceID := range deviceIDs {
		message := natsPolicySyncWakeMessage{
			ProtocolVersion: natsWorkMessageVersion,
			Type:            natsPolicySyncWakeType,
			MessageID:       uuid(),
			AssignmentID:    assignmentID,
			DeviceID:        deviceID,
			Change:          change,
			CreatedAt:       created,
		}
		payload, err := encodeNATSPolicySyncWakeMessage(message)
		if err != nil {
			return count, fmt.Errorf("encode Policy-sync wake for device %s: %w", deviceID, err)
		}
		subject, err := natsWorkAvailableSubject(deviceID)
		if err != nil {
			return count, fmt.Errorf("build Policy-sync wake subject for device %s: %w", deviceID, err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO nats_policy_wake_outbox(message_id,assignment_id,device_id,change_type,subject,payload_json,status,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',?,?)",
			message.MessageID, assignmentID, deviceID, change, subject, string(payload), createdText, createdText,
		); err != nil {
			return count, fmt.Errorf("persist Policy-sync wake for device %s: %w", deviceID, err)
		}
		count++
	}
	return count, nil
}

type natsPolicyWakeOutboxRecord struct {
	messageID    string
	assignmentID string
	deviceID     string
	change       string
	subject      string
	payload      []byte
}

// processNATSPolicySyncWakeReceipt records a correlated, device-authenticated
// receipt and treats a replay of an already acknowledged receipt as idempotent.
func (s *Server) processNATSPolicySyncWakeReceipt(message *nats.Msg, receipt natsPolicySyncWakeReceipt) {
	if s == nil || s.db == nil || message == nil {
		return
	}
	expectedSubject := natsDeviceSubjectRoot + receipt.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS Policy-sync wake receipt on mismatched subject %q", message.Subject)
		return
	}
	updatedAt := s.serverNowUTC().Format(time.RFC3339Nano)
	result, err := s.db.Exec(
		"UPDATE nats_policy_wake_outbox SET status='acknowledged',acknowledged_at=?,updated_at=?,last_error='' WHERE message_id=? AND device_id=? AND status IN ('pending','published')",
		updatedAt, updatedAt, receipt.MessageID, receipt.DeviceID,
	)
	if err != nil {
		log.Printf("persist NATS Policy-sync wake receipt %s: %v", receipt.MessageID, err)
		return
	}
	rows, err := result.RowsAffected()
	if err != nil {
		log.Printf("inspect NATS Policy-sync wake receipt %s update: %v", receipt.MessageID, err)
		return
	}
	if rows == 0 {
		var status string
		if err := s.db.QueryRow(
			"SELECT status FROM nats_policy_wake_outbox WHERE message_id=? AND device_id=?",
			receipt.MessageID, receipt.DeviceID,
		).Scan(&status); err == nil && status == "acknowledged" {
			return
		}
		log.Printf("ignore unmatched NATS Policy-sync wake receipt %s for device %s", receipt.MessageID, receipt.DeviceID)
	}
}

// publishNATSPolicySyncWakeOutboxBatch retries durable Policy-sync wake events
// until each Agent has stored the event in its encrypted inbox and acknowledged it.
func (s *Server) publishNATSPolicySyncWakeOutboxBatch(ctx context.Context) error {
	if ctx == nil || s == nil || s.db == nil || s.natsConn == nil {
		return errors.New("NATS Policy-sync wake dispatcher is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.natsConn.IsConnected() {
		return nil
	}
	retryOffset := fmt.Sprintf("-%d seconds", int(natsOutboxRetryDelay.Seconds()))
	rows, err := s.db.QueryContext(ctx,
		"SELECT message_id,assignment_id,device_id,change_type,subject,payload_json FROM nats_policy_wake_outbox WHERE status IN ('pending','published') AND (publish_attempts=0 OR julianday(updated_at)<=julianday('now', ?)) ORDER BY created_at,message_id LIMIT ?",
		retryOffset, natsOutboxBatchSize,
	)
	if err != nil {
		return fmt.Errorf("read pending NATS Policy-sync wake events: %w", err)
	}
	var batch []natsPolicyWakeOutboxRecord
	var invalid []struct {
		messageID string
		reason    string
	}
	for rows.Next() {
		var record natsPolicyWakeOutboxRecord
		var payload string
		if err := rows.Scan(&record.messageID, &record.assignmentID, &record.deviceID, &record.change, &record.subject, &payload); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan NATS Policy-sync wake event: %w", err)
		}
		record.payload = []byte(payload)
		message, decodeErr := decodeNATSPolicySyncWakeMessage(record.payload)
		expectedSubject, subjectErr := natsWorkAvailableSubject(record.deviceID)
		if decodeErr != nil || subjectErr != nil || record.subject != expectedSubject ||
			message.MessageID != record.messageID || message.AssignmentID != record.assignmentID ||
			message.DeviceID != record.deviceID || message.Change != record.change {
			reason := "stored NATS Policy-sync wake event failed contract validation"
			if decodeErr != nil {
				reason = decodeErr.Error()
			} else if subjectErr != nil {
				reason = subjectErr.Error()
			}
			invalid = append(invalid, struct {
				messageID string
				reason    string
			}{messageID: record.messageID, reason: reason})
			continue
		}
		batch = append(batch, record)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate NATS Policy-sync wake events: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close NATS Policy-sync wake query: %w", err)
	}
	for _, record := range invalid {
		updatedAt := s.serverNowUTC().Format(time.RFC3339Nano)
		_, _ = s.db.ExecContext(ctx,
			"UPDATE nats_policy_wake_outbox SET status='retired',last_error=?,updated_at=? WHERE message_id=? AND status IN ('pending','published')",
			record.reason, updatedAt, record.messageID,
		)
		log.Printf("retired invalid NATS Policy-sync wake event %s: %s", record.messageID, record.reason)
	}
	if len(batch) == 0 {
		return nil
	}
	var published []natsPolicyWakeOutboxRecord
	for _, record := range batch {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.natsConn.Publish(record.subject, record.payload); err != nil {
			updatedAt := s.serverNowUTC().Format(time.RFC3339Nano)
			_, _ = s.db.ExecContext(ctx,
				"UPDATE nats_policy_wake_outbox SET publish_attempts=publish_attempts+1,last_error=?,updated_at=? WHERE message_id=? AND status!='acknowledged'",
				err.Error(), updatedAt, record.messageID,
			)
			continue
		}
		published = append(published, record)
	}
	if len(published) == 0 {
		return nil
	}
	if err := s.natsConn.FlushTimeout(2 * time.Second); err != nil {
		updatedAt := s.serverNowUTC().Format(time.RFC3339Nano)
		for _, record := range published {
			_, _ = s.db.ExecContext(ctx,
				"UPDATE nats_policy_wake_outbox SET publish_attempts=publish_attempts+1,last_error=?,updated_at=? WHERE message_id=? AND status!='acknowledged'",
				err.Error(), updatedAt, record.messageID,
			)
		}
		return fmt.Errorf("flush NATS Policy-sync wake batch: %w", err)
	}
	publishedAt := s.serverNowUTC().Format(time.RFC3339Nano)
	for _, record := range published {
		if _, err := s.db.ExecContext(ctx,
			"UPDATE nats_policy_wake_outbox SET status='published',publish_attempts=publish_attempts+1,last_published_at=?,updated_at=?,last_error='' WHERE message_id=? AND status!='acknowledged'",
			publishedAt, publishedAt, record.messageID,
		); err != nil {
			log.Printf("mark NATS Policy-sync wake %s published: %v", record.messageID, err)
		}
	}
	return nil
}
