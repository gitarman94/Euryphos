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
	natsJobAcceptanceType       = "job_acceptance"
	natsJobAcceptanceAckType    = "job_acceptance_ack"
	maxNATSJobAcceptanceBytes   = 4 << 10
)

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

// validateNATSJobAcceptance validates the durable Agent receipt envelope.
func validateNATSJobAcceptance(message natsJobAcceptanceMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsJobAcceptanceType {
		return errors.New("unsupported NATS Job acceptance version or type")
	}
	if !natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(message.JobID) ||
		!natsMessageUUIDPattern.MatchString(message.ClaimID) ||
		!natsMessageUUIDPattern.MatchString(message.AcceptanceID) {
		return errors.New("NATS Job acceptance contains an invalid message, device, job, claim, or acceptance ID")
	}
	acceptedAt, err := time.Parse(time.RFC3339Nano, message.AcceptedAt)
	if err != nil || acceptedAt.IsZero() ||
		acceptedAt.UTC().Format(time.RFC3339Nano) != message.AcceptedAt {
		return errors.New("NATS Job acceptance timestamp is invalid or non-canonical")
	}
	return nil
}

// encodeNATSJobAcceptance validates and encodes a durable Agent acceptance receipt.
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

// decodeNATSJobAcceptance strictly decodes a versioned Agent acceptance receipt.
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

// encodeNATSJobAcceptanceAck validates and encodes the correlated Server response.
func encodeNATSJobAcceptanceAck(ack natsJobAcceptanceAck) ([]byte, error) {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobAcceptanceAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		!natsMessageUUIDPattern.MatchString(ack.AcceptanceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return nil, errors.New("NATS Job acceptance acknowledgement has an invalid identity or status")
	}
	acceptedAt, err := time.Parse(time.RFC3339Nano, ack.AcceptedAt)
	if err != nil || acceptedAt.IsZero() ||
		acceptedAt.UTC().Format(time.RFC3339Nano) != ack.AcceptedAt {
		return nil, errors.New("NATS Job acceptance acknowledgement timestamp is invalid or non-canonical")
	}
	if ack.Accepted && ack.Status != "accepted" && ack.Status != "already_recorded" {
		return nil, errors.New("positive NATS Job acceptance acknowledgement has an unsupported status")
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job acceptance acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobAcceptanceBytes {
		return nil, errors.New("NATS Job acceptance acknowledgement is empty or oversized")
	}
	return payload, nil
}

// decodeNATSJobAcceptanceAck strictly decodes the Server's correlated response.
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

// natsJobAcceptanceResponse validates the authenticated NATS request and applies
// the existing transactional, claim-bound HTTP acceptance handler internally.
// It returns only after the SQL transaction and audit record have committed.
func natsJobAcceptanceResponse(s *Server, message *nats.Msg, acceptance natsJobAcceptanceMessage) (natsJobAcceptanceAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance handler is unavailable")
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance requires a private session reply subject")
	}
	expectedSubject := natsDeviceSubjectRoot + acceptance.DeviceID + ".results"
	if message.Subject != expectedSubject {
		return natsJobAcceptanceAck{}, errors.New("NATS Job acceptance device does not match its authenticated subject")
	}

	body, err := json.Marshal(struct {
		ClaimID      string `json:"claim_id"`
		AcceptanceID string `json:"acceptance_id"`
		AcceptedAt   string `json:"accepted_at"`
	}{
		ClaimID: acceptance.ClaimID, AcceptanceID: acceptance.AcceptanceID, AcceptedAt: acceptance.AcceptedAt,
	})
	if err != nil {
		return natsJobAcceptanceAck{}, fmt.Errorf("encode NATS Job acceptance for SQL handler: %w", err)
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
	ctx, cancel := context.WithTimeout(request.Context(), 5*time.Second)
	defer cancel()
	request = request.WithContext(ctx)

	recorder := httptest.NewRecorder()
	s.acceptJob(recorder, request)
	var responseBody struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseBody); err != nil {
		return natsJobAcceptanceAck{}, fmt.Errorf("decode SQL Job acceptance response: %w", err)
	}
	return natsJobAcceptanceAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobAcceptanceAckType,
		MessageID:       acceptance.MessageID,
		DeviceID:        acceptance.DeviceID,
		JobID:           acceptance.JobID,
		ClaimID:         acceptance.ClaimID,
		AcceptanceID:    acceptance.AcceptanceID,
		AcceptedAt:      acceptance.AcceptedAt,
		Accepted:        recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus:      recorder.Code,
		Status:          responseBody.Status,
		Error:           responseBody.Error,
	}, nil
}

// processNATSJobAcceptance records durable acceptance through the authenticated
// per-device .results subject and returns the exact correlated outcome to Agent.
func (s *Server) processNATSJobAcceptance(message *nats.Msg, acceptance natsJobAcceptanceMessage) {
	ack, err := natsJobAcceptanceResponse(s, message, acceptance)
	if err != nil {
		log.Printf("reject NATS Job acceptance %s: %v", acceptance.MessageID, err)
		return
	}
	payload, err := encodeNATSJobAcceptanceAck(ack)
	if err != nil {
		log.Printf("encode NATS Job acceptance acknowledgement %s: %v", acceptance.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS Job acceptance %s: %v", acceptance.MessageID, err)
	}
}
