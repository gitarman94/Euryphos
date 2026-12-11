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
	natsJobClaimResolutionRequestType = "job_claim_resolution_request"
	natsJobClaimResolutionAckType = "job_claim_resolution_ack"
	maxNATSJobClaimResolutionBytes = 4 << 10
	natsJobClaimResolutionTimeout = 5 * time.Second
)

type natsJobClaimResolutionRequest struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	JobID           string    `json:"job_id"`
	ClaimID         string    `json:"claim_id"`
	RequestedAt     time.Time `json:"requested_at"`
}

type natsJobClaimResolutionAck struct {
	ProtocolVersion int    `json:"protocol_version"`
	Type            string `json:"type"`
	MessageID       string `json:"message_id"`
	DeviceID        string `json:"device_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	Accepted        bool   `json:"accepted"`
	HTTPStatus      int    `json:"http_status"`
	JournalAction   string `json:"journal_action,omitempty"`
	Error           string `json:"error,omitempty"`
}

func validateNATSJobClaimResolutionRequest(request natsJobClaimResolutionRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsJobClaimResolutionRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(request.JobID) ||
		!natsMessageUUIDPattern.MatchString(request.ClaimID) ||
		request.RequestedAt.IsZero() {
		return errors.New("NATS Job claim-resolution request has an unsupported version or invalid identity")
	}
	return nil
}

func encodeNATSJobClaimResolutionRequest(request natsJobClaimResolutionRequest) ([]byte, error) {
	if err := validateNATSJobClaimResolutionRequest(request); err != nil { return nil, err }
	payload, err := json.Marshal(request)
	if err != nil { return nil, fmt.Errorf("encode NATS Job claim-resolution request: %w", err) }
	if len(payload) == 0 || len(payload) > maxNATSJobClaimResolutionBytes {
		return nil, errors.New("NATS Job claim-resolution request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobClaimResolutionRequest(payload []byte) (natsJobClaimResolutionRequest, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobClaimResolutionBytes {
		return natsJobClaimResolutionRequest{}, errors.New("NATS Job claim-resolution request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsJobClaimResolutionRequest
	if err := decoder.Decode(&request); err != nil { return natsJobClaimResolutionRequest{}, errors.New("NATS Job claim-resolution request is malformed") }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return natsJobClaimResolutionRequest{}, errors.New("NATS Job claim-resolution request contains trailing JSON") }
	if err := validateNATSJobClaimResolutionRequest(request); err != nil { return natsJobClaimResolutionRequest{}, err }
	return request, nil
}

func validateNATSJobClaimResolutionAck(ack natsJobClaimResolutionAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion ||
		ack.Type != natsJobClaimResolutionAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		!natsMessageUUIDPattern.MatchString(ack.JobID) ||
		!natsMessageUUIDPattern.MatchString(ack.ClaimID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS Job claim-resolution acknowledgement has invalid identity or status")
	}
	if ack.Accepted {
		if ack.Error != "" || (ack.JournalAction != "retain" && ack.JournalAction != "retire" && ack.JournalAction != "retire_if_not_started") {
			return errors.New("positive NATS Job claim-resolution acknowledgement has an invalid journal action")
		}
	} else if ack.JournalAction != "" || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS Job claim-resolution acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSJobClaimResolutionAck(ack natsJobClaimResolutionAck) ([]byte, error) {
	if err := validateNATSJobClaimResolutionAck(ack); err != nil { return nil, err }
	payload, err := json.Marshal(ack)
	if err != nil { return nil, fmt.Errorf("encode NATS Job claim-resolution acknowledgement: %w", err) }
	if len(payload) == 0 || len(payload) > maxNATSJobClaimResolutionBytes {
		return nil, errors.New("NATS Job claim-resolution acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSJobClaimResolutionAck(payload []byte) (natsJobClaimResolutionAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSJobClaimResolutionBytes {
		return natsJobClaimResolutionAck{}, errors.New("NATS Job claim-resolution acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsJobClaimResolutionAck
	if err := decoder.Decode(&ack); err != nil { return natsJobClaimResolutionAck{}, errors.New("NATS Job claim-resolution acknowledgement is malformed") }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return natsJobClaimResolutionAck{}, errors.New("NATS Job claim-resolution acknowledgement contains trailing JSON") }
	if err := validateNATSJobClaimResolutionAck(ack); err != nil { return natsJobClaimResolutionAck{}, err }
	return ack, nil
}

func natsJobClaimResolutionResponse(s *Server, message *nats.Msg, request natsJobClaimResolutionRequest) (natsJobClaimResolutionAck, error) {
	if s == nil || s.db == nil || message == nil { return natsJobClaimResolutionAck{}, errors.New("NATS Job claim-resolution handler is unavailable") }
	if err := validateNATSJobClaimResolutionRequest(request); err != nil { return natsJobClaimResolutionAck{}, err }
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsJobClaimResolutionAck{}, errors.New("NATS Job claim resolution requires a private session reply subject")
	}
	if message.Subject != natsDeviceSubjectRoot+request.DeviceID+".results" {
		return natsJobClaimResolutionAck{}, errors.New("NATS Job claim-resolution device does not match its authenticated subject")
	}

	httpRequest := httptest.NewRequest(http.MethodGet,
		"http://nats.local/api/v1/devices/"+request.DeviceID+"/jobs/"+request.JobID+"/claims/"+request.ClaimID, nil)
	httpRequest.SetPathValue("id", request.DeviceID)
	httpRequest.SetPathValue("job", request.JobID)
	httpRequest.SetPathValue("claim", request.ClaimID)
	ctx, cancel := context.WithTimeout(httpRequest.Context(), natsJobClaimResolutionTimeout)
	defer cancel()
	httpRequest = httpRequest.WithContext(ctx)

	recorder := httptest.NewRecorder()
	s.jobClaimResolution(recorder, httpRequest)
	var body struct {
		JournalAction string `json:"journal_action"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		return natsJobClaimResolutionAck{}, fmt.Errorf("decode SQL Job claim-resolution response: %w", err)
	}
	ack := natsJobClaimResolutionAck{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobClaimResolutionAckType,
		MessageID: request.MessageID, DeviceID: request.DeviceID,
		JobID: request.JobID, ClaimID: request.ClaimID,
		Accepted: recorder.Code >= 200 && recorder.Code < 300,
		HTTPStatus: recorder.Code, JournalAction: body.JournalAction, Error: body.Error,
	}
	if _, err := encodeNATSJobClaimResolutionAck(ack); err != nil {
		return natsJobClaimResolutionAck{}, fmt.Errorf("validate SQL Job claim-resolution response: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSJobClaimResolutionRequest(message *nats.Msg, request natsJobClaimResolutionRequest) {
	ack, err := natsJobClaimResolutionResponse(s, message, request)
	if err != nil { log.Printf("reject NATS Job claim-resolution request %s: %v", request.MessageID, err); return }
	payload, err := encodeNATSJobClaimResolutionAck(ack)
	if err != nil { log.Printf("encode NATS Job claim-resolution acknowledgement %s: %v", request.MessageID, err); return }
	if err := message.Respond(payload); err != nil { log.Printf("reply to NATS Job claim-resolution request %s: %v", request.MessageID, err) }
}
