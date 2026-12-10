package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsJobStartedType     = "job_started"
	natsJobStartedAckType  = "job_started_ack"
	maxNATSJobStartedBytes = 4 << 10
)

type natsJobStartedMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	JobID           string    `json:"job_id"`
	ClaimID         string    `json:"claim_id"`
	DeviceID        string    `json:"device_id"`
	StartedAt       time.Time `json:"started_at"`
}

type natsJobStartedAck struct {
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

func validateNATSJobStarted(message natsJobStartedMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobStartedType {
		return errors.New("unsupported NATS Job-start version or type")
	}
	if !natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsMessageUUIDPattern.MatchString(message.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		message.StartedAt.IsZero() {
		return errors.New("NATS Job-start message contains an invalid identity or timestamp")
	}
	return nil
}

func encodeNATSJobStarted(message natsJobStartedMessage) ([]byte, error) {
	if err := validateNATSJobStarted(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job-start message: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobStartedBytes {
		return nil, errors.New("NATS Job-start message is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobStarted(payload []byte) (natsJobStartedMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobStartedBytes {
		return natsJobStartedMessage{}, errors.New("NATS Job-start message is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsJobStartedMessage
	if err := decoder.Decode(&message); err != nil {
		return natsJobStartedMessage{}, errors.New("NATS Job-start message is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobStartedMessage{}, errors.New("NATS Job-start message contains trailing JSON")
	}
	if err := validateNATSJobStarted(message); err != nil {
		return natsJobStartedMessage{}, err
	}
	return message, nil
}

func encodeNATSJobStartedAck(ack natsJobStartedAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobStartedAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS Job-start acknowledgement has an invalid identity or status")
	}
	if ack.Accepted && ack.Status != "recorded" && ack.Status != "heartbeat_recorded" {
		return nil, errors.New("positive NATS Job-start acknowledgement has an unsupported status")
	}
	if len(ack.Error) > 512 {
		return nil, errors.New("NATS Job-start acknowledgement error is oversized")
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job-start acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobStartedBytes {
		return nil, errors.New("NATS Job-start acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobStartedAck(payload []byte) (natsJobStartedAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobStartedBytes {
		return natsJobStartedAck{}, errors.New("NATS Job-start acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsJobStartedAck
	if err := decoder.Decode(&ack); err != nil {
		return natsJobStartedAck{}, errors.New("NATS Job-start acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobStartedAck{}, errors.New("NATS Job-start acknowledgement contains trailing JSON")
	}
	if _, err := encodeNATSJobStartedAck(ack); err != nil {
		return natsJobStartedAck{}, err
	}
	return ack, nil
}

// natsJobStartedResponse routes the authenticated NATS start receipt through
// the existing transactional jobResult handler. SQL remains authoritative.
func natsJobStartedResponse(s *Server, message *nats.Msg, started natsJobStartedMessage) (natsJobStartedAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsJobStartedAck{}, errors.New("NATS Job-start handler is unavailable")
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsJobStartedAck{}, errors.New("NATS Job-start requires a private session reply subject")
	}
	expectedSubject := natsDeviceSubjectRoot + started.DeviceID + ".results"
	if message.Subject != expectedSubject {
		return natsJobStartedAck{}, errors.New("NATS Job-start device does not match its authenticated subject")
	}
	if err := validateNATSJobStarted(started); err != nil {
		return natsJobStartedAck{}, err
	}

	body, err := json.Marshal(struct {
		ClaimID string         `json:"claim_id"`
		Status  string         `json:"status"`
		Result  map[string]string `json:"result"`
	}{
		ClaimID: started.ClaimID,
		Status:  "started",
		Result:  map[string]string{"message": "Agent accepted execution"},
	})
	if err != nil {
		return natsJobStartedAck{}, fmt.Errorf("encode NATS Job-start for SQL handler: %w", err)
	}
	request := httptest.NewRequest(
		http.MethodPost,
		"http://nats.local/api/v1/devices/"+started.DeviceID+"/jobs/"+started.JobID+"/result",
		bytes.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Euryphos Agent NATS Job-start")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", started.DeviceID)
	request.SetPathValue("job", started.JobID)
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()
	request = request.WithContext(ctx)

	recorder := httptest.NewRecorder()
	s.jobResult(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseBody); err != nil {
		return natsJobStartedAck{}, fmt.Errorf("decode SQL Job-start response: %w", err)
	}
	return natsJobStartedAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobStartedAckType,
		MessageID:       started.MessageID,
		JobID:           started.JobID,
		ClaimID:         started.ClaimID,
		DeviceID:        started.DeviceID,
		Accepted:        recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus:      recorder.Code,
		Status:          responseBody.Status,
		Error:           responseBody.Error,
	}, nil
}

func (s *Server) processNATSJobStarted(message *nats.Msg, started natsJobStartedMessage) {
	ack, err := natsJobStartedResponse(s, message, started)
	if err != nil {
		log.Printf("reject NATS Job-start %s: %v", started.MessageID, err)
		return
	}
	payload, err := encodeNATSJobStartedAck(ack)
	if err != nil {
		log.Printf("encode NATS Job-start acknowledgement %s: %v", started.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS Job-start %s: %v", started.MessageID, err)
	}
}
