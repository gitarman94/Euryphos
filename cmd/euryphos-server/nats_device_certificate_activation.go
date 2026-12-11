package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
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

	"github.com/nats-io/nats.go"
)

const (
	natsDeviceCertificateActivationRequestType = "device_certificate_activation_request"
	natsDeviceCertificateActivationAckType = "device_certificate_activation_ack"
	maxNATSDeviceCertificateActivationBytes = 64 << 10
	natsDeviceCertificateActivationTimeout = 10 * time.Second
	natsDeviceCertificateActivationProofDomain = "EURYPHOS-DEVICE-CERTIFICATE-ACTIVATION-V1"
)

type natsDeviceCertificateActivationRequest struct {
	ProtocolVersion int `json:"protocol_version"`
	Type string `json:"type"`
	MessageID string `json:"message_id"`
	DeviceID string `json:"device_id"`
	RotationID string `json:"rotation_id"`
	RequestedAt time.Time `json:"requested_at"`
	ProofSignature string `json:"proof_signature"`
}

type natsDeviceCertificateActivationResult struct {
	Status string `json:"status"`
	DeviceID string `json:"device_id"`
	RotationID string `json:"rotation_id"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	RollbackDeadline time.Time `json:"rollback_deadline"`
	Idempotent bool `json:"idempotent"`
}

type natsDeviceCertificateActivationAck struct {
	ProtocolVersion int `json:"protocol_version"`
	Type string `json:"type"`
	MessageID string `json:"message_id"`
	DeviceID string `json:"device_id"`
	Accepted bool `json:"accepted"`
	HTTPStatus int `json:"http_status"`
	Response *natsDeviceCertificateActivationResult `json:"response,omitempty"`
	Error string `json:"error,omitempty"`
}

func natsDeviceCertificateActivationProofMessage(request natsDeviceCertificateActivationRequest) []byte {
	return []byte(strings.Join([]string{
		natsDeviceCertificateActivationProofDomain,
		request.DeviceID,
		request.RotationID,
		request.MessageID,
		request.RequestedAt.UTC().Format(time.RFC3339Nano),
	}, "\n"))
}

func validateNATSDeviceCertificateActivationRequest(request natsDeviceCertificateActivationRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsDeviceCertificateActivationRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		!validDeviceCertificateRotationID(request.RotationID) ||
		request.RequestedAt.IsZero() ||
		len(request.ProofSignature) == 0 || len(request.ProofSignature) > 2048 {
		return errors.New("NATS device-certificate activation request has an unsupported version or invalid identity")
	}
	return nil
}

func encodeNATSDeviceCertificateActivationRequest(request natsDeviceCertificateActivationRequest) ([]byte, error) {
	if err := validateNATSDeviceCertificateActivationRequest(request); err != nil { return nil, err }
	payload, err := json.Marshal(request)
	if err != nil { return nil, fmt.Errorf("encode NATS device-certificate activation request: %w", err) }
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateActivationBytes {
		return nil, errors.New("NATS device-certificate activation request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateActivationRequest(payload []byte) (natsDeviceCertificateActivationRequest, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateActivationBytes {
		return natsDeviceCertificateActivationRequest{}, errors.New("NATS device-certificate activation request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsDeviceCertificateActivationRequest
	if err := decoder.Decode(&request); err != nil {
		return natsDeviceCertificateActivationRequest{}, errors.New("NATS device-certificate activation request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateActivationRequest{}, errors.New("NATS device-certificate activation request contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateActivationRequest(request); err != nil { return natsDeviceCertificateActivationRequest{}, err }
	return request, nil
}

func validNATSDeviceCertificateActivationFingerprint(value string) bool {
	if len(value) != 64 { return false }
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func validateNATSDeviceCertificateActivationAck(ack natsDeviceCertificateActivationAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion ||
		ack.Type != natsDeviceCertificateActivationAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS device-certificate activation acknowledgement has invalid identity or status")
	}
	if ack.Accepted {
		result := ack.Response
		if ack.Error != "" || result == nil || result.Status != "activated" ||
			result.DeviceID != ack.DeviceID || !validDeviceCertificateRotationID(result.RotationID) ||
			!validNATSDeviceCertificateActivationFingerprint(result.FingerprintSHA256) ||
			result.RollbackDeadline.IsZero() {
			return errors.New("positive NATS device-certificate activation acknowledgement is incomplete")
		}
	} else if ack.Response != nil || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS device-certificate activation acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSDeviceCertificateActivationAck(ack natsDeviceCertificateActivationAck) ([]byte, error) {
	if err := validateNATSDeviceCertificateActivationAck(ack); err != nil { return nil, err }
	payload, err := json.Marshal(ack)
	if err != nil { return nil, fmt.Errorf("encode NATS device-certificate activation acknowledgement: %w", err) }
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateActivationBytes {
		return nil, errors.New("NATS device-certificate activation acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateActivationAck(payload []byte) (natsDeviceCertificateActivationAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateActivationBytes {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsDeviceCertificateActivationAck
	if err := decoder.Decode(&ack); err != nil {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation acknowledgement contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateActivationAck(ack); err != nil { return natsDeviceCertificateActivationAck{}, err }
	return ack, nil
}

func verifyNATSDeviceCertificateActivationProof(leaf *x509.Certificate, message, signature []byte) error {
	if leaf == nil || len(message) == 0 || len(signature) == 0 || len(signature) > 1024 {
		return errors.New("staged endpoint certificate or activation proof is invalid")
	}
	publicKey, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || publicKey.Curve == nil {
		return errors.New("staged endpoint certificate does not contain a supported activation key")
	}
	digest := sha256.Sum256(message)
	if !ecdsa.VerifyASN1(publicKey, digest[:], signature) {
		return errors.New("staged endpoint certificate activation proof signature is invalid")
	}
	return nil
}

func natsDeviceCertificateActivationResponse(
	s *Server, message *nats.Msg, request natsDeviceCertificateActivationRequest,
) (natsDeviceCertificateActivationAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation handler is unavailable")
	}
	if err := validateNATSDeviceCertificateActivationRequest(request); err != nil {
		return natsDeviceCertificateActivationAck{}, err
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation requires a private session reply subject")
	}
	if message.Subject != natsDeviceSubjectRoot+request.DeviceID+".results" {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation device does not match its authenticated subject")
	}
	signature, err := base64.StdEncoding.DecodeString(request.ProofSignature)
	if err != nil || len(signature) == 0 || len(signature) > 1024 {
		return natsDeviceCertificateActivationAck{}, errors.New("NATS device-certificate activation proof is malformed")
	}
	httpRequest := httptest.NewRequest(http.MethodPost,
		"http://nats.local/api/v1/devices/"+request.DeviceID+"/identity/certificate/activation", nil)
	httpRequest.Header.Set("User-Agent", "Euryphos Agent NATS certificate activation")
	httpRequest.RemoteAddr = ""
	httpRequest.SetPathValue("id", request.DeviceID)
	ctx, cancel := context.WithTimeout(httpRequest.Context(), natsDeviceCertificateActivationTimeout)
	defer cancel()
	httpRequest = httpRequest.WithContext(ctx)
	recorder := httptest.NewRecorder()
	s.activateDeviceCertificateRotationAuthenticated(
		recorder, httpRequest, request.DeviceID, request.RotationID,
		"", "", natsDeviceCertificateActivationProofMessage(request), signature, "nats",
	)
	accepted := recorder.Code >= 200 && recorder.Code < 300
	ack := natsDeviceCertificateActivationAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateActivationAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: accepted,
		HTTPStatus: recorder.Code,
	}
	if accepted {
		var result natsDeviceCertificateActivationResult
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			return natsDeviceCertificateActivationAck{}, fmt.Errorf("decode Server certificate activation result: %w", err)
		}
		ack.Response = &result
	} else {
		var failure struct { Error string `json:"error"` }
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || failure.Error == "" {
			return natsDeviceCertificateActivationAck{}, errors.New("Server certificate activation returned an invalid failure response")
		}
		ack.Error = failure.Error
	}
	if err := validateNATSDeviceCertificateActivationAck(ack); err != nil {
		return natsDeviceCertificateActivationAck{}, fmt.Errorf("validate Server certificate activation result: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSDeviceCertificateActivationRequest(message *nats.Msg, request natsDeviceCertificateActivationRequest) {
	ack, err := natsDeviceCertificateActivationResponse(s, message, request)
	if err != nil {
		log.Printf("reject NATS device-certificate activation request %s: %v", request.MessageID, err)
		return
	}
	payload, err := encodeNATSDeviceCertificateActivationAck(ack)
	if err != nil {
		log.Printf("encode NATS device-certificate activation acknowledgement %s: %v", request.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS device-certificate activation request %s: %v", request.MessageID, err)
	}
}
