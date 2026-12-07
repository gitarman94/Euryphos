package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

const (
	natsWorkMessageVersion = 1
	natsWorkAvailableType  = "work_available"
	natsDeviceSubjectRoot  = "euryphos.v1.devices."
	maxNATSWorkMessageSize = 16 << 10
)

var natsMessageUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

const (
	natsWorkMessageVersion = 1
	natsWorkAvailableType  = "work_available"
	natsDeviceSubjectRoot  = "euryphos.v1.devices."
	maxNATSWorkMessageSize = 16 << 10
)

)
var natsDeviceSubjectTokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

const (
	natsWorkMessageVersion = 1
	natsWorkAvailableType  = "work_available"
	natsDeviceSubjectRoot  = "euryphos.v1.devices."
	maxNATSWorkMessageSize = 16 << 10
)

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
		return errors.New("NATS work message contains an invalid message, job, or device UUID")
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
	rows, err := tx.QueryContext(ctx,
		"SELECT device_id FROM job_targets WHERE job_id=? ORDER BY device_id", jobID)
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
