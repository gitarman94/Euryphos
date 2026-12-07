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
	"regexp"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsWorkMessageVersion = 1
	natsWorkAvailableType  = "work_available"
	natsDeviceSubjectRoot  = "euryphos.v1.devices."
	maxNATSWorkMessageSize = 16 << 10
)

var (
	natsMessageUUIDPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	natsDeviceSubjectTokenPattern = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,63}$")
)

// natsWorkAvailableMessage is a versioned wake-up notification. The SQL job
// and job_target rows remain authoritative; the Agent uses this event to wake
// its existing claim protocol rather than trusting a job payload on the broker.
type natsWorkAvailableMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	JobID           string    `json:"job_id"`
	DeviceID        string    `json:"device_id"`
	CreatedAt       time.Time `json:"created_at"`
}

func natsWorkAvailableSubject(deviceID string) (string, error) {
	if !natsDeviceSubjectTokenPattern.MatchString(deviceID) {
		return "", errors.New("NATS work notification device ID is not a safe subject token")
	}
	return natsDeviceSubjectRoot + deviceID + ".work.available", nil
}

func validateNATSWorkAvailableMessage(message natsWorkAvailableMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion {
		return errors.New("unsupported NATS work message protocol version")
	}
	if message.Type != natsWorkAvailableType {
		return errors.New("unsupported NATS work message type")
	}
	if !natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) {
		return errors.New("NATS work message contains an invalid message, job, or device ID")
	}
	if message.CreatedAt.IsZero() {
		return errors.New("NATS work message creation time is required")
	}
	return nil
}

func encodeNATSWorkAvailableMessage(message natsWorkAvailableMessage) ([]byte, error) {
	if err := validateNATSWorkAvailableMessage(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS work notification: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSWorkMessageSize {
		return nil, errors.New("NATS work notification is empty or oversized")
	}
	return payload, nil
}

func decodeNATSWorkAvailableMessage(payload []byte) (natsWorkAvailableMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSWorkMessageSize {
		return natsWorkAvailableMessage{}, errors.New("NATS work notification is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsWorkAvailableMessage
	if err := decoder.Decode(&message); err != nil {
		return natsWorkAvailableMessage{}, errors.New("NATS work notification is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsWorkAvailableMessage{}, errors.New("NATS work notification contains trailing JSON")
	}
	if err := validateNATSWorkAvailableMessage(message); err != nil {
		return natsWorkAvailableMessage{}, err
	}
	return message, nil
}

// enqueueNATSWorkAvailableMessages writes one stable notification per target
// inside the job-creation transaction. Delivery can be retried later without
// losing the event, while SQL jobs/job_targets remain the source of truth.
func enqueueNATSWorkAvailableMessages(
	ctx context.Context,
	tx *sql.Tx,
	jobID string,
	createdAt time.Time,
) (int, error) {
	if ctx == nil || tx == nil {
		return 0, errors.New("NATS outbox transaction and context are required")
	}
	if !natsMessageUUIDPattern.MatchString(jobID) {
		return 0, errors.New("NATS outbox job ID is not a canonical UUID")
	}
	if createdAt.IsZero() {
		return 0, errors.New("NATS outbox creation time is required")
	}
	rows, err := tx.QueryContext(ctx, "SELECT device_id FROM job_targets WHERE job_id=? ORDER BY device_id", jobID)
	if err != nil {
		return 0, fmt.Errorf("read job targets for NATS outbox: %w", err)
	}
	var deviceIDs []string
	for rows.Next() {
		var deviceID string
		if err := rows.Scan(&deviceID); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("read NATS outbox device target: %w", err)
		}
		deviceIDs = append(deviceIDs, deviceID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate NATS outbox device targets: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close NATS outbox target query: %w", err)
	}
	if len(deviceIDs) == 0 {
		return 0, errors.New("NATS outbox cannot be created without job targets")
	}
	count := 0
	for _, deviceID := range deviceIDs {
		subject, err := natsWorkAvailableSubject(deviceID)
		if err != nil {
			return 0, fmt.Errorf("build NATS work subject for device %q: %w", deviceID, err)
		}
		message := natsWorkAvailableMessage{
			ProtocolVersion: natsWorkMessageVersion,
			Type: natsWorkAvailableType,
			MessageID: uuid(),
			JobID: jobID,
			DeviceID: deviceID,
			CreatedAt: createdAt.UTC(),
		}
		payload, err := encodeNATSWorkAvailableMessage(message)
		if err != nil {
			return 0, fmt.Errorf("encode NATS work notification for device %q: %w", deviceID, err)
		}
		created := createdAt.UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx, "INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',?,?)",
			message.MessageID, jobID, deviceID, message.Type, subject, string(payload), created, created); err != nil {
			return 0, fmt.Errorf("persist NATS work notification for device %q: %w", deviceID, err)
		}
		count++
	}
	return count, nil
}

const (
	natsWorkReceiptType = "work_received"
	natsOutboxBatchSize = 100
	natsOutboxRetryDelay = 15 * time.Second
	natsOutboxPollInterval = time.Second
	natsOutboxDueQuery = `SELECT message_id,subject,payload_json
		FROM nats_message_outbox
		WHERE (status='pending' AND (publish_attempts=0 OR julianday(updated_at)<=julianday('now', ?)))
			OR (status='published' AND julianday(COALESCE(last_published_at,'1970-01-01T00:00:00Z'))<=julianday('now', ?))
		ORDER BY created_at,message_id LIMIT ?`
)

type natsWorkReceipt struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	JobID           string    `json:"job_id"`
	DeviceID        string    `json:"device_id"`
	ReceivedAt      time.Time `json:"received_at"`
}

func encodeNATSWorkReceipt(receipt natsWorkReceipt) ([]byte, error) {
	if receipt.ProtocolVersion != natsWorkMessageVersion || receipt.Type != natsWorkReceiptType ||
		!natsMessageUUIDPattern.MatchString(receipt.MessageID) ||
		!natsMessageUUIDPattern.MatchString(receipt.JobID) ||
		!natsDeviceSubjectTokenPattern.MatchString(receipt.DeviceID) ||
		receipt.ReceivedAt.IsZero() {
		return nil, errors.New("NATS work receipt is invalid")
	}
	return json.Marshal(receipt)
}

func decodeNATSWorkReceipt(payload []byte) (natsWorkReceipt, error) {
	if len(payload) == 0 || len(payload) > maxNATSWorkMessageSize {
		return natsWorkReceipt{}, errors.New("NATS work receipt is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var receipt natsWorkReceipt
	if err := decoder.Decode(&receipt); err != nil {
		return natsWorkReceipt{}, errors.New("NATS work receipt is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsWorkReceipt{}, errors.New("NATS work receipt contains trailing JSON")
	}
	if _, err := encodeNATSWorkReceipt(receipt); err != nil {
		return natsWorkReceipt{}, err
	}
	return receipt, nil
}

func (s *Server) startNATSOutboxDelivery(ctx context.Context) error {
	if ctx == nil || s == nil || s.db == nil || s.natsConn == nil {
		return errors.New("NATS outbox delivery requires context, database, and broker connection")
	}
	if !s.natsConn.IsConnected() {
		return errors.New("Master NATS connection is not connected")
	}
	subscription, err := s.natsConn.Subscribe(natsDeviceSubjectRoot+"*.results", s.handleNATSWorkReceipt)
	if err != nil {
		return fmt.Errorf("subscribe to Agent NATS work receipts: %w", err)
	}
	if err := s.natsConn.FlushTimeout(2 * time.Second); err != nil {
		_ = subscription.Unsubscribe()
		return fmt.Errorf("activate Agent NATS work receipt subscription: %w", err)
	}
	s.natsDeliveryWG.Add(1)
	go func() {
		defer s.natsDeliveryWG.Done()
		defer func() {
			if err := subscription.Drain(); err != nil {
				log.Printf("drain Agent NATS receipt subscription: %v", err)
				_ = subscription.Unsubscribe()
			}
		}()
		s.runNATSOutboxDispatcher(ctx)
	}()
	return nil
}

func (s *Server) handleNATSWorkReceipt(message *nats.Msg) {
	if s == nil || s.db == nil || message == nil {
		return
	}
	receipt, err := decodeNATSWorkReceipt(message.Data)
	if err != nil {
		log.Printf("reject malformed Agent NATS work receipt: %v", err)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + receipt.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject Agent NATS work receipt on mismatched subject %q", message.Subject)
		return
	}
	updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := s.db.Exec(
		"UPDATE nats_message_outbox SET status='acknowledged',acknowledged_at=?,updated_at=?,last_error='' WHERE message_id=? AND job_id=? AND device_id=? AND message_type=? AND status IN ('pending','published')",
		updatedAt, updatedAt, receipt.MessageID, receipt.JobID, receipt.DeviceID, natsWorkAvailableType,
	)
	if err != nil {
		log.Printf("persist Agent NATS work receipt %s: %v", receipt.MessageID, err)
		return
	}
	rows, err := result.RowsAffected()
	if err != nil {
		log.Printf("inspect Agent NATS work receipt %s update: %v", receipt.MessageID, err)
		return
	}
	if rows == 0 {
		var status string
		if err := s.db.QueryRow(
			"SELECT status FROM nats_message_outbox WHERE message_id=? AND job_id=? AND device_id=? AND message_type=?",
			receipt.MessageID, receipt.JobID, receipt.DeviceID, natsWorkAvailableType,
		).Scan(&status); err == nil && status == "acknowledged" {
			return // idempotent duplicate receipt
		}
		log.Printf("ignore unmatched Agent NATS work receipt %s for device %s", receipt.MessageID, receipt.DeviceID)
		return
	}
}

type natsOutboxRecord struct {
	messageID string
	subject   string
	payload   []byte
}

func (s *Server) runNATSOutboxDispatcher(ctx context.Context) {
	if ctx == nil {
		return
	}
	ticker := time.NewTicker(natsOutboxPollInterval)
	defer ticker.Stop()
	for {
		if err := s.publishNATSOutboxBatch(ctx); err != nil && ctx.Err() == nil {
			log.Printf("NATS outbox dispatch pass failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) publishNATSOutboxBatch(ctx context.Context) error {
	if ctx == nil || s == nil || s.db == nil || s.natsConn == nil {
		return errors.New("NATS outbox dispatcher is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.natsConn.IsConnected() {
		return nil // retain pending SQL rows until the Master connection returns
	}
	retryOffset := fmt.Sprintf("-%d seconds", int(natsOutboxRetryDelay.Seconds()))
	rows, err := s.db.QueryContext(ctx,
		natsOutboxDueQuery,
		retryOffset, retryOffset, natsOutboxBatchSize,
	)
	if err != nil {
		return fmt.Errorf("read pending NATS outbox records: %w", err)
	}
	var batch []natsOutboxRecord
	for rows.Next() {
		var record natsOutboxRecord
		var payload string
		if err := rows.Scan(&record.messageID, &record.subject, &payload); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan pending NATS outbox record: %w", err)
		}
		if !natsDeviceSubjectPattern.MatchString(record.subject) {
			log.Printf("skip outbox message %s with invalid subject %q", record.messageID, record.subject)
			continue
		}
		if _, err := decodeNATSWorkAvailableMessage([]byte(payload)); err != nil {
			log.Printf("skip outbox message %s with invalid payload: %v", record.messageID, err)
			continue
		}
		record.payload = []byte(payload)
		batch = append(batch, record)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate pending NATS outbox records: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close pending NATS outbox query: %w", err)
	}
	if len(batch) == 0 {
		return nil
	}
	var published []natsOutboxRecord
	for _, record := range batch {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.natsConn.Publish(record.subject, record.payload); err != nil {
			updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
			_, _ = s.db.ExecContext(ctx,
				"UPDATE nats_message_outbox SET publish_attempts=publish_attempts+1,last_error=?,updated_at=? WHERE message_id=? AND status!='acknowledged'",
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
		updatedAt := time.Now().UTC().Format(time.RFC3339Nano)
		for _, record := range published {
			_, _ = s.db.ExecContext(ctx,
				"UPDATE nats_message_outbox SET publish_attempts=publish_attempts+1,last_error=?,updated_at=? WHERE message_id=? AND status!='acknowledged'",
				err.Error(), updatedAt, record.messageID,
			)
		}
		return fmt.Errorf("flush Core NATS work notification batch: %w", err)
	}
	publishedAt := time.Now().UTC().Format(time.RFC3339Nano)
	for _, record := range published {
		if _, err := s.db.ExecContext(ctx,
			"UPDATE nats_message_outbox SET status='published',publish_attempts=publish_attempts+1,last_published_at=?,updated_at=?,last_error='' WHERE message_id=? AND status!='acknowledged'",
			publishedAt, publishedAt, record.messageID,
		); err != nil {
			log.Printf("mark NATS outbox message %s published: %v", record.messageID, err)
		}
	}
	return nil
}

var natsDeviceSubjectPattern = regexp.MustCompile(`^euryphos\.v1\.devices\.[a-z0-9][a-z0-9_-]{0,63}\.work\.available$`)
