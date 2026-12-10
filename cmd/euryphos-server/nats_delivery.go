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
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsWorkMessageVersion      = 1
	natsWorkAvailableType       = "work_available"
	natsWorkReceiptType         = "work_received"
	natsJobResultType           = "job_result"
	natsJobResultAckType        = "job_result_ack"
	natsJobHeartbeatType        = "job_heartbeat"
	natsJobHeartbeatAckType     = "job_heartbeat_ack"
	natsJobProgressType         = "job_progress"
	natsJobProgressAckType      = "job_progress_ack"
	natsJobForceCancelType      = "job_force_cancel"
	natsJobForceCancelResultType = "job_force_cancel_result"
	natsJobForceCancelAckType   = "job_force_cancel_ack"
	natsDeviceHeartbeatType     = "device_heartbeat"
	natsDeviceHeartbeatAckType  = "device_heartbeat_ack"
	natsJobAcceptanceType       = "job_acceptance"
	natsJobAcceptanceAckType    = "job_acceptance_ack"
	maxNATSJobAcceptanceBytes   = 4 << 10
	maxNATSDeviceHeartbeatBytes = 16 << 10
	maxNATSDeviceHostnameBytes  = 255
	maxNATSDeviceOSFamilyBytes  = 32
	maxNATSDeviceOSVersionBytes = 512
	maxNATSJobForceCancelBytes  = 16 << 10
	maxNATSJobForceCancelReason = 512
	maxNATSJobForceCancelDetail = 512
	maxNATSJobProgressBytes     = 16 << 10
	maxNATSJobProgressSequence  = uint64(1<<63 - 1)
	maxNATSJobProgressMessage   = 512
	natsJobProgressHistoryLimit = 200
	maxNATSJobHeartbeatBytes    = 16 << 10
	maxNATSJobHeartbeatSequence = uint64(1<<63 - 1)
	natsDeviceSubjectRoot       = "euryphos.v1.devices."
	maxNATSWorkMessageSize      = 16 << 10
	maxNATSJobResultMessageSize = 256 << 10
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

// natsJobForceCancelSubject builds the device-scoped NATS Force Cancel subject.
func natsJobForceCancelSubject(deviceID string) (string, error) {
	if !natsDeviceSubjectTokenPattern.MatchString(deviceID) {
		return "", errors.New("NATS Force cancel device ID is not a safe subject token")
	}
	return natsDeviceSubjectRoot + deviceID + ".control", nil
}

// natsWorkAvailableSubject builds the device-scoped NATS work notification subject.
func natsWorkAvailableSubject(deviceID string) (string, error) {
	if !natsDeviceSubjectTokenPattern.MatchString(deviceID) {
		return "", errors.New("NATS work notification device ID is not a safe subject token")
	}
	return natsDeviceSubjectRoot + deviceID + ".work.available", nil
}

// validateNATSWorkAvailableMessage validates a versioned NATS work notification.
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

// encodeNATSWorkAvailableMessage validates and encodes a NATS work notification.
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

// decodeNATSWorkAvailableMessage decodes and validates a NATS work notification.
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
func enqueueNATSWorkAvailableMessage(
	ctx context.Context,
	tx *sql.Tx,
	jobID, deviceID string,
	createdAt time.Time,
) (string, error) {
	if ctx == nil || tx == nil {
		return "", errors.New("NATS outbox transaction and context are required")
	}
	if !natsMessageUUIDPattern.MatchString(jobID) {
		return "", errors.New("NATS outbox job ID is not a canonical UUID")
	}
	if deviceID == "" {
		return "", errors.New("NATS outbox device ID is required")
	}
	if createdAt.IsZero() {
		return "", errors.New("NATS outbox creation time is required")
	}
	subject, err := natsWorkAvailableSubject(deviceID)
	if err != nil {
		return "", fmt.Errorf("build NATS work subject for device %q: %w", deviceID, err)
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
		return "", fmt.Errorf("encode NATS work notification for device %q: %w", deviceID, err)
	}
	created := createdAt.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, "INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',?,?)",
		message.MessageID, jobID, deviceID, message.Type, subject, string(payload), created, created); err != nil {
		return "", fmt.Errorf("persist NATS work notification for device %q: %w", deviceID, err)
	}
	return message.MessageID, nil
}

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
		if _, err := enqueueNATSWorkAvailableMessage(ctx, tx, jobID, deviceID, createdAt); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

const (
	natsOutboxBatchSize = 100
	natsOutboxRetryDelay = 15 * time.Second
	natsOutboxPollInterval = time.Second
	natsOutboxDueQuery = `SELECT message_id,subject,payload_json
		FROM nats_message_outbox
		WHERE status IN ('pending','published')
			AND (publish_attempts=0 OR julianday(updated_at)<=julianday('now', ?))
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

// encodeNATSWorkReceipt encodes a receipt for a work notification.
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

// decodeNATSWorkReceipt decodes and validates a work notification receipt.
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

type natsJobResultMessage struct {
	ProtocolVersion int             `json:"protocol_version"`
	Type            string          `json:"type"`
	MessageID       string          `json:"message_id"`
	JobID           string          `json:"job_id"`
	ClaimID         string          `json:"claim_id"`
	DeviceID        string          `json:"device_id"`
	Status          string          `json:"status"`
	Result          json.RawMessage `json:"result"`
	Error           string          `json:"error,omitempty"`
	EmittedAt       time.Time       `json:"emitted_at"`
}

type natsJobResultAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	Status          string `json:"status,omitempty"`
	Error           string `json:"error,omitempty"`
}


type natsJobProgressMessage struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Sequence        uint64 `json:"sequence"`
	Stage           string `json:"stage"`
	Message         string `json:"message"`
}

type natsJobForceCancelMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	RequestID       string    `json:"request_id"`
	JobID           string    `json:"job_id"`
	ClaimID         string    `json:"claim_id"`
	DeviceID        string    `json:"device_id"`
	Reason          string    `json:"reason"`
	RequestedAt     time.Time `json:"requested_at"`
}

type natsJobForceCancelResultMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	RequestID       string    `json:"request_id"`
	JobID           string    `json:"job_id"`
	ClaimID         string    `json:"claim_id"`
	DeviceID        string    `json:"device_id"`
	Outcome         string    `json:"outcome"`
	Detail          string    `json:"detail"`
	ReportedAt      time.Time `json:"reported_at"`
}

type natsJobForceCancelAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	RequestID       string `json:"request_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	Status          string `json:"status,omitempty"`
	Error           string `json:"error,omitempty"`
}

type natsJobProgressAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Sequence        uint64 `json:"sequence"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	Status          string `json:"status,omitempty"`
	Error           string `json:"error,omitempty"`
}

type natsJobHeartbeatMessage struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Sequence        uint64 `json:"sequence"`
}

type natsJobHeartbeatAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	DeviceID        string `json:"device_id"`
	Sequence        uint64 `json:"sequence"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	Status          string `json:"status,omitempty"`
	Error           string `json:"error,omitempty"`
}

type natsDeviceHeartbeatMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	Hostname        string    `json:"hostname"`
	OSFamily        string    `json:"os_family"`
	OSVersion       string    `json:"os_version"`
	ReportedAt      time.Time `json:"reported_at"`
}

type natsDeviceHeartbeatAck struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	Accepted        bool      `json:"accepted"`
	HTTPStatus      int       `json:"http_status"`
	Status          string    `json:"status,omitempty"`
	Error           string    `json:"error,omitempty"`
	ServerTime      time.Time `json:"server_time"`
}

type natsJobAcceptanceMessage struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	DeviceID        string `json:"device_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	AcceptanceID    string `json:"acceptance_id"`
	AcceptedAt      string `json:"accepted_at"`
}

type natsJobAcceptanceAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	DeviceID        string `json:"device_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	AcceptanceID    string `json:"acceptance_id"`
	AcceptedAt      string `json:"accepted_at"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	Status          string `json:"status,omitempty"`
	Error           string `json:"error,omitempty"`
}

// validateNATSJobAcceptance validates an idempotent durable Job acceptance receipt.
func validateNATSJobAcceptance(message natsJobAcceptanceMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobAcceptanceType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsMessageUUIDPattern.MatchString(message.ClaimID) ||
		!natsMessageUUIDPattern.MatchString(message.AcceptanceID) {
		return errors.New("NATS Job acceptance has an unsupported version or invalid identity")
	}
	acceptedAt, err := time.Parse(time.RFC3339Nano, message.AcceptedAt)
	if err != nil || acceptedAt.IsZero() ||
		acceptedAt.UTC().Format(time.RFC3339Nano) != message.AcceptedAt {
		return errors.New("NATS Job acceptance timestamp is invalid or non-canonical")
	}
	return nil
}

// encodeNATSJobAcceptance validates and encodes a durable Job acceptance receipt.
func encodeNATSJobAcceptance(message natsJobAcceptanceMessage) ([]byte, error) {
	if err := validateNATSJobAcceptance(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job acceptance: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobAcceptanceBytes {
		return nil, errors.New("NATS Job acceptance is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobAcceptance strictly decodes a durable Job acceptance receipt.
func decodeNATSJobAcceptance(payload []byte) (natsJobAcceptanceMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobAcceptanceBytes {
		return natsJobAcceptanceMessage{}, errors.New("NATS Job acceptance is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsJobAcceptanceMessage
	if err := decoder.Decode(&message); err != nil {
		return natsJobAcceptanceMessage{}, errors.New("NATS Job acceptance is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobAcceptanceMessage{}, errors.New("NATS Job acceptance contains trailing JSON")
	}
	if err := validateNATSJobAcceptance(message); err != nil {
		return natsJobAcceptanceMessage{}, err
	}
	return message, nil
}

// encodeNATSJobAcceptanceAck validates a correlated durable acceptance acknowledgement.
func encodeNATSJobAcceptanceAck(ack natsJobAcceptanceAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobAcceptanceAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsMessageUUIDPattern.MatchString(ack.AcceptanceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS Job acceptance acknowledgement has invalid identity or status")
	}
	acceptedAt, err := time.Parse(time.RFC3339Nano, ack.AcceptedAt)
	if err != nil || acceptedAt.IsZero() ||
		acceptedAt.UTC().Format(time.RFC3339Nano) != ack.AcceptedAt {
		return nil, errors.New("NATS Job acceptance acknowledgement timestamp is invalid")
	}
	return json.Marshal(ack)
}

// decodeNATSJobAcceptanceAck strictly decodes a correlated durable acceptance acknowledgement.
func decodeNATSJobAcceptanceAck(payload []byte) (natsJobAcceptanceAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobAcceptanceBytes {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsJobAcceptanceAck
	if err := decoder.Decode(&ack); err != nil {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance acknowledgement contains trailing JSON")
	}
	if _, err := encodeNATSJobAcceptanceAck(ack); err != nil {
		return natsJobAcceptanceAck{}, err
	}
	return ack, nil
}

// validateNATSDeviceHeartbeat validates a versioned device check-in message.
func validateNATSDeviceHeartbeat(message natsDeviceHeartbeatMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsDeviceHeartbeatType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		len(message.Hostname) > maxNATSDeviceHostnameBytes ||
		strings.TrimSpace(message.Hostname) != message.Hostname ||
		strings.ContainsAny(message.Hostname, "\r\n") ||
		len(message.OSFamily) == 0 || len(message.OSFamily) > maxNATSDeviceOSFamilyBytes ||
		!natsDeviceSubjectTokenPattern.MatchString(message.OSFamily) ||
		len(message.OSVersion) > maxNATSDeviceOSVersionBytes ||
		strings.TrimSpace(message.OSVersion) != message.OSVersion ||
		strings.ContainsAny(message.OSVersion, "\r\n") ||
		message.ReportedAt.IsZero() {
		return errors.New("NATS device heartbeat has an unsupported version or invalid identity/platform fields")
	}
	return nil
}

// encodeNATSDeviceHeartbeat validates and encodes a versioned device check-in.
func encodeNATSDeviceHeartbeat(message natsDeviceHeartbeatMessage) ([]byte, error) {
	if err := validateNATSDeviceHeartbeat(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device heartbeat: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceHeartbeatBytes {
		return nil, errors.New("NATS device heartbeat is empty or oversized")
	}
	return payload, nil
}

// decodeNATSDeviceHeartbeat decodes a strict versioned device check-in.
func decodeNATSDeviceHeartbeat(payload []byte) (natsDeviceHeartbeatMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceHeartbeatBytes {
		return natsDeviceHeartbeatMessage{}, errors.New("NATS device heartbeat is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsDeviceHeartbeatMessage
	if err := decoder.Decode(&message); err != nil {
		return natsDeviceHeartbeatMessage{}, errors.New("NATS device heartbeat is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceHeartbeatMessage{}, errors.New("NATS device heartbeat contains trailing JSON")
	}
	if err := validateNATSDeviceHeartbeat(message); err != nil {
		return natsDeviceHeartbeatMessage{}, err
	}
	return message, nil
}

// encodeNATSDeviceHeartbeatAck validates and encodes a device check-in acknowledgement.
func encodeNATSDeviceHeartbeatAck(ack natsDeviceHeartbeatAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsDeviceHeartbeatAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) ||
		ack.ServerTime.IsZero() {
		return nil, errors.New("NATS device heartbeat acknowledgement is invalid")
	}
	return json.Marshal(ack)
}

// decodeNATSDeviceHeartbeatAck decodes a strict device check-in acknowledgement.
func decodeNATSDeviceHeartbeatAck(payload []byte) (natsDeviceHeartbeatAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceHeartbeatBytes {
		return natsDeviceHeartbeatAck{}, errors.New("NATS device heartbeat acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsDeviceHeartbeatAck
	if err := decoder.Decode(&ack); err != nil {
		return natsDeviceHeartbeatAck{}, errors.New("NATS device heartbeat acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceHeartbeatAck{}, errors.New("NATS device heartbeat acknowledgement contains trailing JSON")
	}
	if _, err := encodeNATSDeviceHeartbeatAck(ack); err != nil {
		return natsDeviceHeartbeatAck{}, err
	}
	return ack, nil
}

// validateNATSJobForceCancelMessage validates a device-scoped NATS Force Cancel message.
func validateNATSJobForceCancelMessage(message natsJobForceCancelMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobForceCancelType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.RequestID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		(message.ClaimID != "" && !natsMessageUUIDPattern.MatchString(message.ClaimID)) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		message.RequestedAt.IsZero() ||
		len(message.Reason) > maxNATSJobForceCancelReason ||
		strings.TrimSpace(message.Reason) != message.Reason ||
		strings.ContainsAny(message.Reason, "\r\n") {
		return errors.New("NATS Force cancel message has an unsupported version or invalid identity/reason")
	}
	return nil
}

// encodeNATSJobForceCancelMessage validates and encodes a NATS Force Cancel message.
func encodeNATSJobForceCancelMessage(message natsJobForceCancelMessage) ([]byte, error) {
	if err := validateNATSJobForceCancelMessage(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Force cancel message: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobForceCancelBytes {
		return nil, errors.New("NATS Force cancel message is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobForceCancelMessage decodes and validates a NATS Force Cancel message.
func decodeNATSJobForceCancelMessage(payload []byte) (natsJobForceCancelMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobForceCancelBytes {
		return natsJobForceCancelMessage{}, errors.New("NATS Force cancel message is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsJobForceCancelMessage
	if err := decoder.Decode(&message); err != nil {
		return natsJobForceCancelMessage{}, errors.New("NATS Force cancel message is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobForceCancelMessage{}, errors.New("NATS Force cancel message contains trailing JSON")
	}
	if err := validateNATSJobForceCancelMessage(message); err != nil {
		return natsJobForceCancelMessage{}, err
	}
	return message, nil
}

// validateNATSJobForceCancelResult validates a device Force Cancel outcome.
func validateNATSJobForceCancelResult(result natsJobForceCancelResultMessage) error {
	if result.ProtocolVersion != natsWorkMessageVersion || result.Type != natsJobForceCancelResultType ||
		!natsMessageUUIDPattern.MatchString(result.MessageID) ||
		!natsMessageUUIDPattern.MatchString(result.RequestID) ||
		!natsMessageUUIDPattern.MatchString(result.JobID) ||
		(result.ClaimID != "" && !natsMessageUUIDPattern.MatchString(result.ClaimID)) ||
		!natsDeviceSubjectTokenPattern.MatchString(result.DeviceID) ||
		(result.Outcome != "stopped" && result.Outcome != "already_completed" && result.Outcome != "failed") ||
		len(result.Detail) > maxNATSJobForceCancelDetail ||
		strings.TrimSpace(result.Detail) != result.Detail ||
		strings.ContainsAny(result.Detail, "\r\n") ||
		result.ReportedAt.IsZero() {
		return errors.New("NATS Force cancel result contains an unsupported version or invalid identity/outcome")
	}
	return nil
}

// encodeNATSJobForceCancelResult encodes a validated device Force Cancel outcome.
func encodeNATSJobForceCancelResult(result natsJobForceCancelResultMessage) ([]byte, error) {
	if err := validateNATSJobForceCancelResult(result); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Force cancel result: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobForceCancelBytes {
		return nil, errors.New("NATS Force cancel result is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobForceCancelResult decodes and validates a Force Cancel outcome.
func decodeNATSJobForceCancelResult(payload []byte) (natsJobForceCancelResultMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobForceCancelBytes {
		return natsJobForceCancelResultMessage{}, errors.New("NATS Force cancel result is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var result natsJobForceCancelResultMessage
	if err := decoder.Decode(&result); err != nil {
		return natsJobForceCancelResultMessage{}, errors.New("NATS Force cancel result is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobForceCancelResultMessage{}, errors.New("NATS Force cancel result contains trailing JSON")
	}
	if err := validateNATSJobForceCancelResult(result); err != nil {
		return natsJobForceCancelResultMessage{}, err
	}
	return result, nil
}

// encodeNATSJobForceCancelAck encodes the acknowledgement for a Force Cancel outcome.
func encodeNATSJobForceCancelAck(ack natsJobForceCancelAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobForceCancelAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsMessageUUIDPattern.MatchString(ack.RequestID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		(ack.ClaimID != "" && !natsMessageUUIDPattern.MatchString(ack.ClaimID)) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS Force cancel acknowledgement is invalid")
	}
	return json.Marshal(ack)
}

// validateNATSOutboxMessage validates a durable message before NATS publication.
func validateNATSOutboxMessage(subject string, payload []byte) error {
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(payload, &header); err != nil {
		return errors.New("NATS outbox payload header is malformed")
	}
	switch header.Type {
	case natsWorkAvailableType:
		message, err := decodeNATSWorkAvailableMessage(payload)
		if err != nil {
			return err
		}
		expected, _ := natsWorkAvailableSubject(message.DeviceID)
		if subject != expected {
			return errors.New("NATS work outbox subject does not match its device")
		}
	case natsJobForceCancelType:
		message, err := decodeNATSJobForceCancelMessage(payload)
		if err != nil {
			return err
		}
		expected, _ := natsJobForceCancelSubject(message.DeviceID)
		if subject != expected {
			return errors.New("NATS Force cancel outbox subject does not match its device")
		}
	default:
		return fmt.Errorf("unsupported NATS outbox payload type %q", header.Type)
	}
	return nil
}

// validNATSJobProgressStage checks whether a job progress stage is supported.
func validNATSJobProgressStage(stage string) bool {
	switch stage {
	case "preparing", "executing", "reporting":
		return true
	default:
		return false
	}
}

// encodeNATSJobProgress validates and encodes a job progress message.
func encodeNATSJobProgress(message natsJobProgressMessage) ([]byte, error) {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobProgressType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsMessageUUIDPattern.MatchString(message.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		message.Sequence == 0 || message.Sequence > maxNATSJobProgressSequence ||
		!validNATSJobProgressStage(message.Stage) ||
		message.Message == "" || strings.TrimSpace(message.Message) != message.Message ||
		len(message.Message) > maxNATSJobProgressMessage ||
		strings.ContainsAny(message.Message, "\r\n") {
		return nil, errors.New("NATS job progress has an unsupported version or invalid identity, sequence, stage, or message")
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS job progress: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobProgressBytes {
		return nil, errors.New("NATS job progress is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobProgress decodes and validates a job progress message.
func decodeNATSJobProgress(payload []byte) (natsJobProgressMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobProgressBytes {
		return natsJobProgressMessage{}, errors.New("NATS job progress is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsJobProgressMessage
	if err := decoder.Decode(&message); err != nil {
		return natsJobProgressMessage{}, errors.New("NATS job progress is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobProgressMessage{}, errors.New("NATS job progress contains trailing JSON")
	}
	if _, err := encodeNATSJobProgress(message); err != nil {
		return natsJobProgressMessage{}, err
	}
	return message, nil
}

// encodeNATSJobProgressAck encodes the acknowledgement for a job progress message.
func encodeNATSJobProgressAck(ack natsJobProgressAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobProgressAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.Sequence == 0 || ack.Sequence > maxNATSJobProgressSequence ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS job progress acknowledgement is invalid")
	}
	return json.Marshal(ack)
}

// encodeNATSJobHeartbeat validates and encodes a job heartbeat.
func encodeNATSJobHeartbeat(message natsJobHeartbeatMessage) ([]byte, error) {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobHeartbeatType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsMessageUUIDPattern.MatchString(message.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		message.Sequence == 0 || message.Sequence > maxNATSJobHeartbeatSequence {
		return nil, errors.New("NATS job heartbeat has an unsupported version or invalid identity/sequence")
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS job heartbeat: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobHeartbeatBytes {
		return nil, errors.New("NATS job heartbeat is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobHeartbeat decodes and validates a job heartbeat.
func decodeNATSJobHeartbeat(payload []byte) (natsJobHeartbeatMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobHeartbeatBytes {
		return natsJobHeartbeatMessage{}, errors.New("NATS job heartbeat is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsJobHeartbeatMessage
	if err := decoder.Decode(&message); err != nil {
		return natsJobHeartbeatMessage{}, errors.New("NATS job heartbeat is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobHeartbeatMessage{}, errors.New("NATS job heartbeat contains trailing JSON")
	}
	if _, err := encodeNATSJobHeartbeat(message); err != nil {
		return natsJobHeartbeatMessage{}, err
	}
	return message, nil
}

// encodeNATSJobHeartbeatAck encodes the acknowledgement for a job heartbeat.
func encodeNATSJobHeartbeatAck(ack natsJobHeartbeatAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobHeartbeatAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.Sequence == 0 || ack.Sequence > maxNATSJobHeartbeatSequence ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS job heartbeat acknowledgement is invalid")
	}
	return json.Marshal(ack)
}

// decodeNATSJobResult decodes and validates a job result.
func decodeNATSJobResult(payload []byte) (natsJobResultMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobResultMessageSize {
		return natsJobResultMessage{}, errors.New("NATS job result is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var result natsJobResultMessage
	if err := decoder.Decode(&result); err != nil {
		return natsJobResultMessage{}, errors.New("NATS job result is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobResultMessage{}, errors.New("NATS job result contains trailing JSON")
	}
	if result.ProtocolVersion != natsWorkMessageVersion || result.Type != natsJobResultType ||
		!natsMessageUUIDPattern.MatchString(result.MessageID) ||
		!natsMessageUUIDPattern.MatchString(result.JobID) ||
		!natsMessageUUIDPattern.MatchString(result.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(result.DeviceID) ||
		result.EmittedAt.IsZero() {
		return natsJobResultMessage{}, errors.New("NATS job result has an unsupported version or invalid identity")
	}
	if result.Status != "succeeded" && result.Status != "failed" &&
		result.Status != "cancelled" && result.Status != "indeterminate" {
		return natsJobResultMessage{}, errors.New("NATS job result must contain a terminal status")
	}
	if len(result.Result) == 0 {
		result.Result = json.RawMessage(`{}`)
	}
	if !json.Valid(result.Result) || len(result.Error) > 512 {
		return natsJobResultMessage{}, errors.New("NATS job result body or error is invalid")
	}
	return result, nil
}

// encodeNATSJobResultAck encodes the acknowledgement for a job result.
func encodeNATSJobResultAck(ack natsJobResultAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobResultAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS job result acknowledgement is invalid")
	}
	return json.Marshal(ack)
}

// decodeNATSJobResultAck decodes and validates a job result acknowledgement.
func decodeNATSJobResultAck(payload []byte) (natsJobResultAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSWorkMessageSize {
		return natsJobResultAck{}, errors.New("NATS job result acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsJobResultAck
	if err := decoder.Decode(&ack); err != nil {
		return natsJobResultAck{}, errors.New("NATS job result acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobResultAck{}, errors.New("NATS job result acknowledgement contains trailing JSON")
	}
	if _, err := encodeNATSJobResultAck(ack); err != nil {
		return natsJobResultAck{}, err
	}
	return ack, nil
}

// validNATSAgentReplySubject validates the reply subject for an authenticated Agent.
func validNATSAgentReplySubject(reply string) bool {
	const prefix = "_INBOX.EURY."
	rest, ok := strings.CutPrefix(reply, prefix)
	if !ok {
		return false
	}
	token, _, ok := strings.Cut(rest, ".")
	if !ok {
		return false
	}
	inboxPrefix := prefix + token
	return validNATSBootstrapInboxPrefix(inboxPrefix) &&
		validNATSBootstrapReplySubject(reply, inboxPrefix)
}


// recordNATSJobHeartbeat records an authenticated Agent job heartbeat.
func recordNATSJobHeartbeat(ctx context.Context, db *sql.DB, heartbeat natsJobHeartbeatMessage) (int, string, string) {
	if _, err := encodeNATSJobHeartbeat(heartbeat); err != nil {
		return http.StatusBadRequest, "", "invalid_job_heartbeat"
	}
	if ctx == nil || db == nil {
		return http.StatusInternalServerError, "", "job_heartbeat_unavailable"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return http.StatusInternalServerError, "", "job_heartbeat_begin_failed"
	}
	defer tx.Rollback()

	var status, currentClaim string
	var lastSequence int64
	err = tx.QueryRowContext(ctx,
		"SELECT status, COALESCE(claim_id,''), last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		heartbeat.JobID, heartbeat.DeviceID,
	).Scan(&status, &currentClaim, &lastSequence)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusNotFound, "", "job_target_not_found"
	}
	if err != nil {
		return http.StatusInternalServerError, "", "job_heartbeat_lookup_failed"
	}
	if currentClaim != heartbeat.ClaimID {
		return http.StatusConflict, "", "stale_job_claim"
	}
	if status != "running" {
		return http.StatusConflict, "", "job_target_not_running"
	}
	if int64(heartbeat.Sequence) <= lastSequence {
		if err := tx.Commit(); err != nil {
			return http.StatusInternalServerError, "", "job_heartbeat_commit_failed"
		}
		return http.StatusOK, "duplicate_ignored", ""
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE job_targets SET updated_at=CURRENT_TIMESTAMP,last_heartbeat_sequence=? "+
			"WHERE job_id=? AND device_id=? AND claim_id=? AND status='running' AND last_heartbeat_sequence<?",
		int64(heartbeat.Sequence), heartbeat.JobID, heartbeat.DeviceID, heartbeat.ClaimID, int64(heartbeat.Sequence),
	)
	if err != nil {
		return http.StatusInternalServerError, "", "job_heartbeat_update_failed"
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return http.StatusInternalServerError, "", "job_heartbeat_update_failed"
	}
	if changed == 0 {
		// A concurrent copy of this sequence may have committed after the read.
		var currentStatus, latestClaim string
		var latestSequence int64
		if readErr := tx.QueryRowContext(ctx,
			"SELECT status,COALESCE(claim_id,''),last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
			heartbeat.JobID, heartbeat.DeviceID,
		).Scan(&currentStatus, &latestClaim, &latestSequence); readErr == nil &&
			currentStatus == "running" && latestClaim == heartbeat.ClaimID &&
			latestSequence >= int64(heartbeat.Sequence) {
			if err := tx.Commit(); err != nil {
				return http.StatusInternalServerError, "", "job_heartbeat_commit_failed"
			}
			return http.StatusOK, "duplicate_ignored", ""
		}
		return http.StatusConflict, "", "job_target_changed"
	}
	if err := tx.Commit(); err != nil {
		return http.StatusInternalServerError, "", "job_heartbeat_commit_failed"
	}
	return http.StatusOK, "heartbeat_recorded", ""
}

// recordNATSJobProgress records a sequenced job progress update.
func recordNATSJobProgress(ctx context.Context, db *sql.DB, progress natsJobProgressMessage) (int, string, string) {
	if _, err := encodeNATSJobProgress(progress); err != nil {
		return http.StatusBadRequest, "", "invalid_job_progress"
	}
	if ctx == nil || db == nil {
		return http.StatusInternalServerError, "", "job_progress_unavailable"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return http.StatusInternalServerError, "", "job_progress_begin_failed"
	}
	defer tx.Rollback()

	var targetStatus, currentClaim string
	var lastSequence int64
	err = tx.QueryRowContext(ctx,
		"SELECT status,COALESCE(claim_id,''),last_progress_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		progress.JobID, progress.DeviceID,
	).Scan(&targetStatus, &currentClaim, &lastSequence)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusNotFound, "", "job_target_not_found"
	}
	if err != nil {
		return http.StatusInternalServerError, "", "job_progress_lookup_failed"
	}
	if currentClaim != progress.ClaimID {
		return http.StatusConflict, "", "stale_job_claim"
	}
	if targetStatus != "running" {
		return http.StatusConflict, "", "job_target_not_running"
	}
	if int64(progress.Sequence) <= lastSequence {
		if err := tx.Commit(); err != nil {
			return http.StatusInternalServerError, "", "job_progress_commit_failed"
		}
		return http.StatusOK, "duplicate_ignored", ""
	}
	var existingJob, existingDevice, existingClaim string
	var existingSequence int64
	err = tx.QueryRowContext(ctx,
		"SELECT job_id,device_id,claim_id,sequence FROM job_progress_events WHERE message_id=?",
		progress.MessageID,
	).Scan(&existingJob,&existingDevice,&existingClaim,&existingSequence)
	if err == nil {
		if existingJob == progress.JobID && existingDevice == progress.DeviceID &&
			existingClaim == progress.ClaimID && existingSequence == int64(progress.Sequence) {
			if err := tx.Commit(); err != nil {
				return http.StatusInternalServerError, "", "job_progress_commit_failed"
			}
			return http.StatusOK, "duplicate_ignored", ""
		}
		return http.StatusConflict, "", "progress_message_id_reused"
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return http.StatusInternalServerError, "", "job_progress_message_lookup_failed"
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE job_targets SET last_progress_sequence=?,updated_at=CURRENT_TIMESTAMP "+
			"WHERE job_id=? AND device_id=? AND claim_id=? AND status='running' AND last_progress_sequence<?",
		int64(progress.Sequence),progress.JobID,progress.DeviceID,progress.ClaimID,int64(progress.Sequence),
	)
	if err != nil {
		return http.StatusInternalServerError, "", "job_progress_cursor_update_failed"
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return http.StatusInternalServerError, "", "job_progress_cursor_update_failed"
	}
	if changed == 0 {
		return http.StatusConflict, "", "job_target_changed"
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO job_progress_events(message_id,job_id,device_id,claim_id,sequence,stage,message) VALUES(?,?,?,?,?,?,?)",
		progress.MessageID,progress.JobID,progress.DeviceID,progress.ClaimID,int64(progress.Sequence),progress.Stage,progress.Message,
	); err != nil {
		return http.StatusInternalServerError, "", "job_progress_insert_failed"
	}
	// The job-detail API exposes the latest 200 events. Retain exactly that
	// bounded history per job in the same transaction as cursor/event commit,
	// so fleet jobs cannot grow the progress table without limit. rowid is a
	// deterministic insertion-order tie breaker because created_at is stored
	// at SQLite's current timestamp precision.
	if _, err := tx.ExecContext(ctx, `DELETE FROM job_progress_events
		WHERE job_id=? AND rowid NOT IN (
			SELECT rowid FROM job_progress_events
			WHERE job_id=? ORDER BY created_at DESC,rowid DESC LIMIT ?
		)`, progress.JobID, progress.JobID, natsJobProgressHistoryLimit); err != nil {
		return http.StatusInternalServerError, "", "job_progress_retention_failed"
	}
	if err := tx.Commit(); err != nil {
		return http.StatusInternalServerError, "", "job_progress_commit_failed"
	}
	return http.StatusOK, "progress_recorded", ""
}

// processNATSJobProgress validates and stores an Agent job progress message.
func (s *Server) processNATSJobProgress(message *nats.Msg, progress natsJobProgressMessage) {
	if s == nil || s.db == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS job progress with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + progress.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS job progress on mismatched device subject %q", message.Subject)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpStatus, status, errorCode := recordNATSJobProgress(ctx, s.db, progress)
	ack, err := encodeNATSJobProgressAck(natsJobProgressAck{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobProgressAckType,
		MessageID: progress.MessageID, JobID: progress.JobID, ClaimID: progress.ClaimID,
		DeviceID: progress.DeviceID, Sequence: progress.Sequence,
		Accepted: httpStatus >= 200 && httpStatus < 300, HTTPStatus: httpStatus,
		Status: status, Error: errorCode,
	})
	if err != nil {
		log.Printf("encode NATS job progress acknowledgement %s: %v", progress.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS job progress %s: %v", progress.MessageID, err)
	}
}

// processNATSJobAcceptance commits a durable claim acceptance through the existing SQL handler.
func (s *Server) processNATSJobAcceptance(message *nats.Msg, acceptance natsJobAcceptanceMessage) {
	if s == nil || s.db == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS Job acceptance with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + acceptance.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS Job acceptance on mismatched device subject %q", message.Subject)
		return
	}
	body, err := json.Marshal(map[string]string{
		"claim_id": acceptance.ClaimID,
		"acceptance_id": acceptance.AcceptanceID,
		"accepted_at": acceptance.AcceptedAt,
	})
	if err != nil {
		log.Printf("encode NATS Job acceptance %s for SQL handler: %v", acceptance.MessageID, err)
		return
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"http://nats.local/api/v1/devices/"+acceptance.DeviceID+"/jobs/"+acceptance.JobID+"/accept",
		bytes.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Euryphos Agent NATS acceptance")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", acceptance.DeviceID)
	request.SetPathValue("job", acceptance.JobID)
	recorder := httptest.NewRecorder()
	s.acceptJob(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error string `json:"error"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &responseBody)
	ack, err := encodeNATSJobAcceptanceAck(natsJobAcceptanceAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobAcceptanceAckType,
		MessageID: acceptance.MessageID,
		DeviceID: acceptance.DeviceID,
		JobID: acceptance.JobID,
		ClaimID: acceptance.ClaimID,
		AcceptanceID: acceptance.AcceptanceID,
		AcceptedAt: acceptance.AcceptedAt,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code,
		Status: responseBody.Status,
		Error: responseBody.Error,
	})
	if err != nil {
		log.Printf("encode NATS Job acceptance acknowledgement %s: %v", acceptance.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS Job acceptance %s: %v", acceptance.MessageID, err)
	}
}

// processNATSDeviceHeartbeat records device presence through the same Server handler
// used by the temporary HTTPS compatibility route, then replies only after the
// database update has completed.
func (s *Server) processNATSDeviceHeartbeat(message *nats.Msg, heartbeat natsDeviceHeartbeatMessage) {
	if s == nil || s.db == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS device heartbeat with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + heartbeat.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS device heartbeat on mismatched subject %q", message.Subject)
		return
	}
	body, err := json.Marshal(map[string]string{
		"hostname": heartbeat.Hostname,
		"os_family": heartbeat.OSFamily,
		"os_version": heartbeat.OSVersion,
	})
	if err != nil {
		log.Printf("encode NATS device heartbeat %s for Server handler: %v", heartbeat.MessageID, err)
		return
	}
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/devices/"+heartbeat.DeviceID+"/heartbeat", bytes.NewReader(body))
	request.SetPathValue("id", heartbeat.DeviceID)
	recorder := httptest.NewRecorder()
	s.heartbeat(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error string `json:"error"`
		ServerTime time.Time `json:"server_time"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &responseBody)
	serverTime := responseBody.ServerTime
	if serverTime.IsZero() {
		serverTime = time.Now().UTC()
	}
	ack, err := encodeNATSDeviceHeartbeatAck(natsDeviceHeartbeatAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceHeartbeatAckType,
		MessageID: heartbeat.MessageID,
		DeviceID: heartbeat.DeviceID,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code,
		Status: responseBody.Status,
		Error: responseBody.Error,
		ServerTime: serverTime,
	})
	if err != nil {
		log.Printf("encode NATS device heartbeat acknowledgement %s: %v", heartbeat.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS device heartbeat %s: %v", heartbeat.MessageID, err)
	}
}

// processNATSJobHeartbeat validates and stores an Agent job heartbeat.
func (s *Server) processNATSJobHeartbeat(message *nats.Msg, heartbeat natsJobHeartbeatMessage) {
	if s == nil || s.db == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS job heartbeat with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + heartbeat.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS job heartbeat on mismatched device subject %q", message.Subject)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	httpStatus, status, errorCode := recordNATSJobHeartbeat(ctx, s.db, heartbeat)
	ack, err := encodeNATSJobHeartbeatAck(natsJobHeartbeatAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobHeartbeatAckType,
		MessageID: heartbeat.MessageID,
		JobID: heartbeat.JobID,
		ClaimID: heartbeat.ClaimID,
		DeviceID: heartbeat.DeviceID,
		Sequence: heartbeat.Sequence,
		Accepted: httpStatus >= 200 && httpStatus < 300,
		HTTPStatus: httpStatus,
		Status: status,
		Error: errorCode,
	})
	if err != nil {
		log.Printf("encode NATS job heartbeat acknowledgement %s: %v", heartbeat.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS job heartbeat %s: %v", heartbeat.MessageID, err)
	}
}

// processNATSJobResult feeds a device-authenticated NATS result through the
// same claim-checked, audited SQL handler used by HTTPS. A positive request
// reply is emitted only after jobResult commits the terminal state.
func (s *Server) processNATSJobResult(message *nats.Msg, result natsJobResultMessage) {
	if s == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS job result with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + result.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS job result on mismatched device subject %q", message.Subject)
		return
	}
	body, err := json.Marshal(struct {
		ClaimID string          `json:"claim_id"`
		Status  string          `json:"status"`
		Result  json.RawMessage `json:"result"`
		Error   string          `json:"error,omitempty"`
	}{
		ClaimID: result.ClaimID, Status: result.Status, Result: result.Result, Error: result.Error,
	})
	if err != nil {
		log.Printf("encode NATS job result %s for SQL handler: %v", result.MessageID, err)
		return
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"http://nats.local/api/v1/devices/"+result.DeviceID+"/jobs/"+result.JobID+"/result",
		bytes.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Euryphos Agent NATS result")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", result.DeviceID)
	request.SetPathValue("job", result.JobID)

	recorder := httptest.NewRecorder()
	s.jobResult(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &responseBody)
	ack, err := encodeNATSJobResultAck(natsJobResultAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobResultAckType,
		MessageID: result.MessageID,
		JobID: result.JobID,
		ClaimID: result.ClaimID,
		DeviceID: result.DeviceID,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code,
		Status: responseBody.Status,
		Error: responseBody.Error,
	})
	if err != nil {
		log.Printf("encode NATS job result acknowledgement %s: %v", result.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS job result %s: %v", result.MessageID, err)
	}
}

// processNATSJobForceCancelResult validates and stores an Agent Force Cancel outcome.
func (s *Server) processNATSJobForceCancelResult(message *nats.Msg, result natsJobForceCancelResultMessage) {
	if s == nil || message == nil || message.Reply == "" {
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS Force cancel result with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + result.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS Force cancel result on mismatched device subject %q", message.Subject)
		return
	}
	body, err := json.Marshal(result)
	if err != nil {
		log.Printf("encode NATS Force cancel result %s for SQL handler: %v", result.MessageID, err)
		return
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"http://nats.local/api/v1/devices/"+result.DeviceID+"/jobs/"+result.JobID+"/force-cancel-result",
		bytes.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Euryphos Agent NATS Force cancel")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", result.DeviceID)
	request.SetPathValue("job", result.JobID)
	recorder := httptest.NewRecorder()
	s.jobForceCancelResult(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	_ = json.Unmarshal(recorder.Body.Bytes(), &responseBody)
	ack, err := encodeNATSJobForceCancelAck(natsJobForceCancelAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobForceCancelAckType,
		MessageID: result.MessageID,
		RequestID: result.RequestID,
		JobID: result.JobID,
		ClaimID: result.ClaimID,
		DeviceID: result.DeviceID,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code,
		Status: responseBody.Status,
		Error: responseBody.Error,
	})
	if err != nil {
		log.Printf("encode NATS Force cancel acknowledgement %s: %v", result.MessageID, err)
		return
	}
	if err := message.Respond(ack); err != nil {
		log.Printf("reply to NATS Force cancel result %s: %v", result.MessageID, err)
	}
}

// startNATSOutboxDelivery starts the durable NATS outbox dispatcher.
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
	s.natsReceiptSubscription = subscription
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

// handleNATSWorkReceipt records an Agent receipt for a work notification.
func (s *Server) handleNATSWorkReceipt(message *nats.Msg) {
	if s == nil || s.db == nil || message == nil {
		return
	}
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(message.Data, &header); err != nil {
		log.Printf("reject malformed Agent NATS results message: %v", err)
		return
	}
	if header.Type == natsJobAcceptanceType {
		acceptance, err := decodeNATSJobAcceptance(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS Job acceptance: %v", err)
			return
		}
		s.processNATSJobAcceptance(message, acceptance)
		return
	}
	if header.Type == natsJobProgressType {
		progress, err := decodeNATSJobProgress(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS job progress: %v", err)
			return
		}
		s.processNATSJobProgress(message, progress)
		return
	}
	if header.Type == natsJobHeartbeatType {
		heartbeat, err := decodeNATSJobHeartbeat(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS job heartbeat: %v", err)
			return
		}
		s.processNATSJobHeartbeat(message, heartbeat)
		return
	}
	if header.Type == natsDeviceHeartbeatType {
		heartbeat, err := decodeNATSDeviceHeartbeat(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS device heartbeat: %v", err)
			return
		}
		s.processNATSDeviceHeartbeat(message, heartbeat)
		return
	}
	if header.Type == natsJobResultType {
		result, err := decodeNATSJobResult(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS job result: %v", err)
			return
		}
		s.processNATSJobResult(message, result)
		return
	}
	if header.Type == natsJobForceCancelResultType {
		result, err := decodeNATSJobForceCancelResult(message.Data)
		if err != nil {
			log.Printf("reject malformed Agent NATS Force cancel result: %v", err)
			return
		}
		s.processNATSJobForceCancelResult(message, result)
		return
	}
	if header.Type != natsWorkReceiptType {
		log.Printf("reject unsupported Agent NATS result type %q", header.Type)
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

// runNATSOutboxDispatcher runs the durable NATS outbox delivery loop.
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

// publishNATSOutboxBatch publishes the next batch of pending outbox messages.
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
		retryOffset, natsOutboxBatchSize,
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
		if err := validateNATSOutboxMessage(record.subject, []byte(payload)); err != nil {
			log.Printf("skip outbox message %s with invalid subject or payload: %v", record.messageID, err)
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

var natsDeviceSubjectPattern = regexp.MustCompile(`^euryphos\.v1\.devices\.[a-z0-9][a-z0-9_-]{0,63}\.(?:work\.available|control)$`)
