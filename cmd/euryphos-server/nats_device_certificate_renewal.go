package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

const (
	natsDeviceCertificateRenewalStageRequestType = "device_certificate_renewal_stage_request"
	natsDeviceCertificateRenewalStageAckType     = "device_certificate_renewal_stage_ack"
	maxNATSDeviceCertificateRenewalStageBytes    = 256 << 10
	natsDeviceCertificateRenewalStageTimeout     = 10 * time.Second
)

type natsDeviceCertificateRenewalStageRequest struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	CSRPEM          string    `json:"csr_pem"`
	RequestedAt     time.Time `json:"requested_at"`
}

type natsDeviceCertificateRenewalStageResult struct {
	Status                    string `json:"status"`
	DeviceID                  string `json:"device_id"`
	RotationID                string `json:"rotation_id"`
	CertificateChainPEM       string `json:"certificate_chain_pem"`
	FingerprintSHA256         string `json:"fingerprint_sha256"`
	SerialNumber              string `json:"serial_number"`
	PreviousFingerprintSHA256 string `json:"previous_fingerprint_sha256"`
	IssuedAt                  string `json:"issued_at"`
	ExpiresAt                 string `json:"expires_at"`
	Idempotent                bool   `json:"idempotent"`
}

type natsDeviceCertificateRenewalStageAck struct {
	ProtocolVersion int                                       `json:"protocol_version"`
	Type            string                                    `json:"type"`
	MessageID       string                                    `json:"message_id"`
	DeviceID        string                                    `json:"device_id"`
	Accepted        bool                                      `json:"accepted"`
	HTTPStatus      int                                       `json:"http_status"`
	Response        *natsDeviceCertificateRenewalStageResult  `json:"response,omitempty"`
	Error           string                                    `json:"error,omitempty"`
}

func validateNATSDeviceCertificateRenewalStageRequest(request natsDeviceCertificateRenewalStageRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsDeviceCertificateRenewalStageRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		len(request.CSRPEM) == 0 || len(request.CSRPEM) > maxEndpointDeviceCSRBytes ||
		request.RequestedAt.IsZero() {
		return errors.New("NATS device-certificate renewal request has an unsupported version or invalid identity")
	}
	return nil
}

func encodeNATSDeviceCertificateRenewalStageRequest(request natsDeviceCertificateRenewalStageRequest) ([]byte, error) {
	if err := validateNATSDeviceCertificateRenewalStageRequest(request); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device-certificate renewal request: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRenewalStageBytes {
		return nil, errors.New("NATS device-certificate renewal request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateRenewalStageRequest(payload []byte) (natsDeviceCertificateRenewalStageRequest, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRenewalStageBytes {
		return natsDeviceCertificateRenewalStageRequest{}, errors.New("NATS device-certificate renewal request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsDeviceCertificateRenewalStageRequest
	if err := decoder.Decode(&request); err != nil {
		return natsDeviceCertificateRenewalStageRequest{}, errors.New("NATS device-certificate renewal request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateRenewalStageRequest{}, errors.New("NATS device-certificate renewal request contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateRenewalStageRequest(request); err != nil {
		return natsDeviceCertificateRenewalStageRequest{}, err
	}
	return request, nil
}

func validNATSDeviceCertificateFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func validateNATSDeviceCertificateRenewalStageAck(ack natsDeviceCertificateRenewalStageAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion ||
		ack.Type != natsDeviceCertificateRenewalStageAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS device-certificate renewal acknowledgement has invalid identity or status")
	}
	if ack.Accepted {
		result := ack.Response
		if ack.Error != "" || result == nil || result.Status != "staged" ||
			result.DeviceID != ack.DeviceID || !validDeviceCertificateRotationID(result.RotationID) ||
			len(result.CertificateChainPEM) == 0 || len(result.CertificateChainPEM) > pki.MaxPEMBytes ||
			!validNATSDeviceCertificateFingerprint(result.FingerprintSHA256) ||
			!validNATSDeviceCertificateFingerprint(result.PreviousFingerprintSHA256) ||
			result.SerialNumber == "" || len(result.SerialNumber) > 128 ||
			strings.TrimSpace(result.IssuedAt) != result.IssuedAt ||
			strings.TrimSpace(result.ExpiresAt) != result.ExpiresAt {
			return errors.New("positive NATS device-certificate renewal acknowledgement is incomplete")
		}
		issuedAt, issuedErr := time.Parse(time.RFC3339Nano, result.IssuedAt)
		expiresAt, expiresErr := time.Parse(time.RFC3339Nano, result.ExpiresAt)
		if issuedErr != nil || expiresErr != nil || !expiresAt.After(issuedAt) {
			return errors.New("positive NATS device-certificate renewal acknowledgement has invalid certificate dates")
		}
	} else if ack.Response != nil || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS device-certificate renewal acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSDeviceCertificateRenewalStageAck(ack natsDeviceCertificateRenewalStageAck) ([]byte, error) {
	if err := validateNATSDeviceCertificateRenewalStageAck(ack); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device-certificate renewal acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRenewalStageBytes {
		return nil, errors.New("NATS device-certificate renewal acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateRenewalStageAck(payload []byte) (natsDeviceCertificateRenewalStageAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRenewalStageBytes {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsDeviceCertificateRenewalStageAck
	if err := decoder.Decode(&ack); err != nil {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal acknowledgement contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateRenewalStageAck(ack); err != nil {
		return natsDeviceCertificateRenewalStageAck{}, err
	}
	return ack, nil
}

func natsDeviceCertificateRenewalStageResponse(
	s *Server, message *nats.Msg, request natsDeviceCertificateRenewalStageRequest,
) (natsDeviceCertificateRenewalStageAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal handler is unavailable")
	}
	if err := validateNATSDeviceCertificateRenewalStageRequest(request); err != nil {
		return natsDeviceCertificateRenewalStageAck{}, err
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal requires a private session reply subject")
	}
	if message.Subject != natsDeviceSubjectRoot+request.DeviceID+".results" {
		return natsDeviceCertificateRenewalStageAck{}, errors.New("NATS device-certificate renewal device does not match its authenticated subject")
	}

	body, err := json.Marshal(map[string]string{"csr_pem": request.CSRPEM})
	if err != nil {
		return natsDeviceCertificateRenewalStageAck{}, fmt.Errorf("encode NATS device-certificate renewal CSR: %w", err)
	}
	httpRequest := httptest.NewRequest(http.MethodPost,
		"http://nats.local/api/v1/devices/"+request.DeviceID+"/identity/certificate/renewal",
		bytes.NewReader(body))
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("User-Agent", "Euryphos Agent NATS certificate renewal")
	// NATS Msg does not expose the publishing peer's remote address here.
	// Leave source_ip empty rather than falsely recording the Server loopback.
	httpRequest.RemoteAddr = ""
	httpRequest.SetPathValue("id", request.DeviceID)
	ctx, cancel := context.WithTimeout(httpRequest.Context(), natsDeviceCertificateRenewalStageTimeout)
	defer cancel()
	httpRequest = httpRequest.WithContext(ctx)

	recorder := httptest.NewRecorder()
	s.stageDeviceCertificateRenewalAuthenticated(recorder, httpRequest, request.DeviceID, []byte(request.CSRPEM), true)
	var responseBody natsDeviceCertificateRenewalStageResult
	var failure struct {
		Error string `json:"error"`
	}
	accepted := recorder.Code >= 200 && recorder.Code < 300
	if accepted {
		if err := json.Unmarshal(recorder.Body.Bytes(), &responseBody); err != nil {
			return natsDeviceCertificateRenewalStageAck{}, fmt.Errorf("decode SQL certificate renewal stage response: %w", err)
		}
	} else {
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || failure.Error == "" {
			return natsDeviceCertificateRenewalStageAck{}, errors.New("SQL certificate renewal stage returned an invalid failure response")
		}
	}
	ack := natsDeviceCertificateRenewalStageAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRenewalStageAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: accepted,
		HTTPStatus: recorder.Code,
		Error: failure.Error,
	}
	if accepted {
		ack.Response = &responseBody
	}
	if _, err := encodeNATSDeviceCertificateRenewalStageAck(ack); err != nil {
		return natsDeviceCertificateRenewalStageAck{}, fmt.Errorf("validate SQL certificate renewal stage result: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSDeviceCertificateRenewalStageRequest(
	message *nats.Msg, request natsDeviceCertificateRenewalStageRequest,
) {
	ack, err := natsDeviceCertificateRenewalStageResponse(s, message, request)
	if err != nil {
		log.Printf("reject NATS device-certificate renewal stage request %s: %v", request.MessageID, err)
		return
	}
	payload, err := encodeNATSDeviceCertificateRenewalStageAck(ack)
	if err != nil {
		log.Printf("encode NATS device-certificate renewal stage acknowledgement %s: %v", request.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS device-certificate renewal stage request %s: %v", request.MessageID, err)
	}
}
