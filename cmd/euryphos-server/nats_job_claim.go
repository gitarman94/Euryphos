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
	natsJobClaimRequestType = "job_claim_request"
	natsJobClaimAckType = "job_claim_ack"
	maxNATSJobClaimBytes = 256 << 10
	natsJobClaimRequestTimeout = 5 * time.Second
)

type natsJobClaimRequestMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	RequestedAt     time.Time `json:"requested_at"`
}

type natsJobClaim struct {
	ID      string          `json:"id"`
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
	ClaimID string          `json:"claim_id"`
	Attempt int             `json:"attempt"`
}

type natsJobClaimAck struct {
	ProtocolVersion int           `json:"protocol_version"`
	Type            string        `json:"type"`
	MessageID       string        `json:"message_id"`
	DeviceID        string        `json:"device_id"`
	Accepted        bool          `json:"accepted"`
	HTTPStatus      int           `json:"http_status"`
	Status          string        `json:"status,omitempty"`
	Error           string        `json:"error,omitempty"`
	Job             *natsJobClaim `json:"job"`
}

type natsJobClaimRequestIDContextKey struct{}

func validateNATSJobClaimRequest(request natsJobClaimRequestMessage) error {
	if request.ProtocolVersion != natsWorkMessageVersion || request.Type != natsJobClaimRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		request.RequestedAt.IsZero() {
		return errors.New("NATS Job claim request has an unsupported version or invalid identity")
	}
	return nil
}

func encodeNATSJobClaimRequest(request natsJobClaimRequestMessage) ([]byte, error) {
	if err := validateNATSJobClaimRequest(request); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job claim request: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobClaimBytes {
		return nil, errors.New("NATS Job claim request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobClaimRequest(payload []byte) (natsJobClaimRequestMessage, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobClaimBytes {
		return natsJobClaimRequestMessage{}, errors.New("NATS Job claim request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsJobClaimRequestMessage
	if err := decoder.Decode(&request); err != nil {
		return natsJobClaimRequestMessage{}, errors.New("NATS Job claim request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobClaimRequestMessage{}, errors.New("NATS Job claim request contains trailing JSON")
	}
	if err := validateNATSJobClaimRequest(request); err != nil {
		return natsJobClaimRequestMessage{}, err
	}
	return request, nil
}

func validateNATSJobClaimAck(ack natsJobClaimAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsJobClaimAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS Job claim acknowledgement has invalid identity or status")
	}
	if ack.Accepted {
		if ack.Error != "" || (ack.Status != "claimed" && ack.Status != "empty") {
			return errors.New("positive NATS Job claim acknowledgement has an unsupported status")
		}
		if (ack.Status == "empty") != (ack.Job == nil) {
			return errors.New("NATS Job claim acknowledgement job and status disagree")
		}
		if ack.Job != nil {
			if !natsMessageUUIDPattern.MatchString(ack.Job.ID) ||
				!natsMessageUUIDPattern.MatchString(ack.Job.ClaimID) ||
				ack.Job.Action == "" || len(ack.Job.Action) > 128 ||
				ack.Job.Attempt < 1 || len(ack.Job.Payload) == 0 ||
				!json.Valid(ack.Job.Payload) || bytes.Equal(bytes.TrimSpace(ack.Job.Payload), []byte("null")) {
				return errors.New("NATS Job claim acknowledgement contains an invalid Job")
			}
			var payload map[string]any
			if err := json.Unmarshal(ack.Job.Payload, &payload); err != nil || payload == nil {
				return errors.New("NATS Job claim acknowledgement payload must be a JSON object")
			}
		}
	} else if ack.Job != nil || ack.Status != "" || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS Job claim acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSJobClaimAck(ack natsJobClaimAck) ([]byte, error) {
	if err := validateNATSJobClaimAck(ack); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Job claim acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSJobClaimBytes {
		return nil, errors.New("NATS Job claim acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobClaimAck(payload []byte) (natsJobClaimAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobClaimBytes {
		return natsJobClaimAck{}, errors.New("NATS Job claim acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsJobClaimAck
	if err := decoder.Decode(&ack); err != nil {
		return natsJobClaimAck{}, errors.New("NATS Job claim acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsJobClaimAck{}, errors.New("NATS Job claim acknowledgement contains trailing JSON")
	}
	if err := validateNATSJobClaimAck(ack); err != nil {
		return natsJobClaimAck{}, err
	}
	return ack, nil
}

func natsJobClaimResponse(s *Server, message *nats.Msg, request natsJobClaimRequestMessage) (natsJobClaimAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsJobClaimAck{}, errors.New("NATS Job claim handler is unavailable")
	}
	if err := validateNATSJobClaimRequest(request); err != nil {
		return natsJobClaimAck{}, err
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsJobClaimAck{}, errors.New("NATS Job claim requires a private session reply subject")
	}
	expectedSubject := natsDeviceSubjectRoot + request.DeviceID + ".results"
	if message.Subject != expectedSubject {
		return natsJobClaimAck{}, errors.New("NATS Job claim device does not match its authenticated subject")
	}
	body := httptest.NewRequest(http.MethodGet,
		"http://nats.local/api/v1/devices/"+request.DeviceID+"/jobs/next", nil)
	body.SetPathValue("id", request.DeviceID)
	body.RemoteAddr = "127.0.0.1:4223"
	ctx, cancel := context.WithTimeout(body.Context(), natsJobClaimRequestTimeout)
	defer cancel()
	ctx = context.WithValue(ctx, natsJobClaimRequestIDContextKey{}, request.MessageID)
	body = body.WithContext(ctx)
	recorder := httptest.NewRecorder()
	s.nextJob(recorder, body)

	ack := natsJobClaimAck{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobClaimAckType,
		MessageID: request.MessageID, DeviceID: request.DeviceID,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code,
	}
	var response struct {
		Job   *natsJobClaim `json:"job"`
		Error string        `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		return natsJobClaimAck{}, fmt.Errorf("decode SQL Job claim response: %w", err)
	}
	if ack.Accepted {
		if response.Job == nil {
			ack.Status = "empty"
		} else {
			ack.Status = "claimed"
			ack.Job = response.Job
		}
	} else {
		ack.Error = response.Error
	}
	if _, err := encodeNATSJobClaimAck(ack); err != nil {
		return natsJobClaimAck{}, fmt.Errorf("validate SQL Job claim acknowledgement: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSJobClaimRequest(message *nats.Msg, request natsJobClaimRequestMessage) {
	ack, err := natsJobClaimResponse(s, message, request)
	if err != nil {
		log.Printf("reject NATS Job claim request %s: %v", request.MessageID, err)
		return
	}
	payload, err := encodeNATSJobClaimAck(ack)
	if err != nil {
		log.Printf("encode NATS Job claim acknowledgement %s: %v", request.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS Job claim request %s: %v", request.MessageID, err)
	}
}
