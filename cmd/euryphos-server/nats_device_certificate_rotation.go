package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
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

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

const (
	natsDeviceCertificateRotationControlRequestType = "device_certificate_rotation_control_request"
	natsDeviceCertificateRotationControlAckType     = "device_certificate_rotation_control_ack"
	maxNATSDeviceCertificateRotationControlBytes    = 16 << 10
	natsDeviceCertificateRotationControlTimeout     = 10 * time.Second
)

type natsDeviceCertificateRotationControlRequest struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	Operation       string    `json:"operation"`
	RotationID      string    `json:"rotation_id"`
	Reason          string    `json:"reason,omitempty"`
	RequestedAt     time.Time `json:"requested_at"`
	ProofSignature  string    `json:"proof_signature"`
}

type natsDeviceCertificateRotationControlResult struct {
	Status            string `json:"status"`
	DeviceID          string `json:"device_id"`
	RotationID        string `json:"rotation_id"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	RollbackDeadline  string `json:"rollback_deadline,omitempty"`
	Idempotent        bool   `json:"idempotent"`
}

type natsDeviceCertificateRotationControlAck struct {
	ProtocolVersion int                                           `json:"protocol_version"`
	Type            string                                        `json:"type"`
	MessageID       string                                        `json:"message_id"`
	DeviceID        string                                        `json:"device_id"`
	Operation       string                                        `json:"operation"`
	Accepted        bool                                          `json:"accepted"`
	HTTPStatus      int                                           `json:"http_status"`
	Response        *natsDeviceCertificateRotationControlResult   `json:"response,omitempty"`
	Error           string                                        `json:"error,omitempty"`
}

type deviceCertificateRotationTransportContextKey struct{}

func deviceCertificateRotationAuditTransport(r *http.Request) string {
	if r != nil && r.Context().Value(deviceCertificateRotationTransportContextKey{}) == "nats" {
		return "nats"
	}
	return "https"
}

func validateNATSDeviceCertificateRotationControlRequest(request natsDeviceCertificateRotationControlRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsDeviceCertificateRotationControlRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		!validDeviceCertificateRotationID(request.RotationID) ||
		request.RequestedAt.IsZero() ||
		strings.TrimSpace(request.ProofSignature) != request.ProofSignature ||
		len(request.ProofSignature) == 0 || len(request.ProofSignature) > 256 {
		return errors.New("NATS device-certificate rotation control request has an unsupported version or invalid identity")
	}
	switch request.Operation {
	case "activation", "rollback", "finalize":
	default:
		return errors.New("NATS device-certificate rotation control operation is unsupported")
	}
	if len(request.Reason) > 512 || strings.TrimSpace(request.Reason) != request.Reason ||
		strings.ContainsAny(request.Reason, "\r\n\x00") {
		return errors.New("NATS device-certificate rollback reason is invalid")
	}
	if request.Operation != "rollback" && request.Reason != "" {
		return errors.New("NATS device-certificate rotation reason is only valid for rollback")
	}
	signature, err := base64.RawStdEncoding.DecodeString(request.ProofSignature)
	if err != nil || len(signature) < 64 || len(signature) > 128 {
		return errors.New("NATS device-certificate rotation proof signature is malformed")
	}
	return nil
}

func natsDeviceCertificateRotationProofPayload(request natsDeviceCertificateRotationControlRequest) []byte {
	fields := []string{
		"euryphos:nats:device-certificate-rotation:v1",
		fmt.Sprint(request.ProtocolVersion),
		request.Type,
		request.MessageID,
		request.DeviceID,
		request.Operation,
		request.RotationID,
		request.Reason,
		request.RequestedAt.UTC().Format(time.RFC3339Nano),
	}
	return []byte(strings.Join(fields, "\n"))
}

func verifyNATSDeviceCertificateRotationProof(
	request natsDeviceCertificateRotationControlRequest,
	leaf *x509.Certificate,
) error {
	if err := validateNATSDeviceCertificateRotationControlRequest(request); err != nil {
		return err
	}
	if leaf == nil {
		return errors.New("NATS device-certificate rotation proof certificate is unavailable")
	}
	publicKey, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || publicKey.Curve == nil ||
		publicKey.Curve.Params().Name != elliptic.P256().Params().Name {
		return errors.New("NATS device-certificate rotation proof requires an ECDSA P-256 certificate")
	}
	signature, err := base64.RawStdEncoding.DecodeString(request.ProofSignature)
	if err != nil {
		return errors.New("NATS device-certificate rotation proof signature is malformed")
	}
	digest := sha256.Sum256(natsDeviceCertificateRotationProofPayload(request))
	if !ecdsa.VerifyASN1(publicKey, digest[:], signature) {
		return errors.New("NATS device-certificate rotation proof-of-possession failed")
	}
	return nil
}

func encodeNATSDeviceCertificateRotationControlRequest(request natsDeviceCertificateRotationControlRequest) ([]byte, error) {
	if err := validateNATSDeviceCertificateRotationControlRequest(request); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device-certificate rotation control request: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRotationControlBytes {
		return nil, errors.New("NATS device-certificate rotation control request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateRotationControlRequest(payload []byte) (natsDeviceCertificateRotationControlRequest, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRotationControlBytes {
		return natsDeviceCertificateRotationControlRequest{}, errors.New("NATS device-certificate rotation control request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsDeviceCertificateRotationControlRequest
	if err := decoder.Decode(&request); err != nil {
		return natsDeviceCertificateRotationControlRequest{}, errors.New("NATS device-certificate rotation control request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateRotationControlRequest{}, errors.New("NATS device-certificate rotation control request contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateRotationControlRequest(request); err != nil {
		return natsDeviceCertificateRotationControlRequest{}, err
	}
	return request, nil
}

func validNATSRotationFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func validateNATSDeviceCertificateRotationControlAck(ack natsDeviceCertificateRotationControlAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion ||
		ack.Type != natsDeviceCertificateRotationControlAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS device-certificate rotation acknowledgement has invalid identity or status")
	}
	switch ack.Operation {
	case "activation", "rollback", "finalize":
	default:
		return errors.New("NATS device-certificate rotation acknowledgement operation is invalid")
	}
	if ack.Accepted {
		expectedStatus := map[string]string{
			"activation": "activated",
			"rollback":   "rolled_back",
			"finalize":   "finalized",
		}[ack.Operation]
		if ack.Error != "" || ack.Response == nil ||
			ack.Response.Status != expectedStatus ||
			ack.Response.DeviceID != ack.DeviceID ||
			!validDeviceCertificateRotationID(ack.Response.RotationID) {
			return errors.New("positive NATS device-certificate rotation acknowledgement is incomplete")
		}
		if ack.Operation == "activation" {
			if !validNATSRotationFingerprint(ack.Response.FingerprintSHA256) {
				return errors.New("NATS device-certificate activation acknowledgement has an invalid fingerprint")
			}
			deadline, err := time.Parse(time.RFC3339Nano, ack.Response.RollbackDeadline)
			if err != nil || deadline.IsZero() {
				return errors.New("NATS device-certificate activation acknowledgement has an invalid rollback deadline")
			}
		}
	} else if ack.Response != nil || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS device-certificate rotation acknowledgement is incomplete")
	}
	return nil
}

func encodeNATSDeviceCertificateRotationControlAck(ack natsDeviceCertificateRotationControlAck) ([]byte, error) {
	if err := validateNATSDeviceCertificateRotationControlAck(ack); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device-certificate rotation acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRotationControlBytes {
		return nil, errors.New("NATS device-certificate rotation acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCertificateRotationControlAck(payload []byte) (natsDeviceCertificateRotationControlAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCertificateRotationControlBytes {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsDeviceCertificateRotationControlAck
	if err := decoder.Decode(&ack); err != nil {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation acknowledgement contains trailing JSON")
	}
	if err := validateNATSDeviceCertificateRotationControlAck(ack); err != nil {
		return natsDeviceCertificateRotationControlAck{}, err
	}
	return ack, nil
}

func deviceCertificateRotationProofChain(ctx context.Context, s *Server, deviceID, rotationID, operation string) ([]byte, error) {
	if s == nil || s.db == nil || ctx == nil {
		return nil, errors.New("NATS device-certificate rotation database is unavailable")
	}
	column := "certificate_chain_pem"
	if operation == "rollback" {
		column = "previous_certificate_chain_pem"
	}
	var chain string
	query := "SELECT " + column + " FROM device_certificate_rotations WHERE id=? AND device_id=?"
	if err := s.db.QueryRowContext(ctx, query, rotationID, deviceID).Scan(&chain); err != nil {
		return nil, fmt.Errorf("load device-certificate rotation proof identity: %w", err)
	}
	if strings.TrimSpace(chain) == "" || len(chain) > pki.MaxPEMBytes {
		return nil, errors.New("stored device-certificate rotation proof chain is unavailable or oversized")
	}
	return []byte(chain), nil
}

func natsDeviceCertificateRotationControlResponse(
	s *Server,
	message *nats.Msg,
	request natsDeviceCertificateRotationControlRequest,
) (natsDeviceCertificateRotationControlAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation handler is unavailable")
	}
	if err := validateNATSDeviceCertificateRotationControlRequest(request); err != nil {
		return natsDeviceCertificateRotationControlAck{}, err
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation requires a private session reply subject")
	}
	if message.Subject != natsDeviceSubjectRoot+request.DeviceID+".results" {
		return natsDeviceCertificateRotationControlAck{}, errors.New("NATS device-certificate rotation device does not match its authenticated subject")
	}

	ctx, cancel := context.WithTimeout(context.Background(), natsDeviceCertificateRotationControlTimeout)
	defer cancel()
	chainPEM, err := deviceCertificateRotationProofChain(ctx, s, request.DeviceID, request.RotationID, request.Operation)
	if err != nil {
		return natsDeviceCertificateRotationControlAck{}, err
	}
	leaf, err := parseDeviceCertificateChainLeaf(chainPEM)
	if err != nil {
		return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("parse stored rotation proof certificate: %w", err)
	}
	certificateDeviceID, err := endpointDeviceIDFromCertificate(leaf)
	if err != nil || certificateDeviceID != request.DeviceID {
		return natsDeviceCertificateRotationControlAck{}, errors.New("stored rotation proof certificate does not match the device identity")
	}
	issuerPEM, _, err := s.currentDeviceCertificateRevocationMaterial()
	if err != nil {
		return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("load current device issuer for NATS rotation control: %w", err)
	}
	issuer, err := parseSingleCertificate(issuerPEM)
	if err != nil || leaf.CheckSignatureFrom(issuer) != nil {
		return natsDeviceCertificateRotationControlAck{}, errors.New("stored rotation proof certificate is not signed by the current device issuer")
	}
	if err := verifyNATSDeviceCertificateRotationProof(request, leaf); err != nil {
		return natsDeviceCertificateRotationControlAck{}, err
	}

	body, err := json.Marshal(map[string]string{
		"rotation_id": request.RotationID,
		"reason":      request.Reason,
	})
	if err != nil {
		return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("encode NATS device-certificate rotation operation: %w", err)
	}
	path := "/api/v1/devices/" + request.DeviceID + "/identity/certificate/" + request.Operation
	httpRequest := httptest.NewRequest(http.MethodPost, "http://nats.local"+path, bytes.NewReader(body))
	httpRequest.RemoteAddr = ""
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("User-Agent", "Euryphos Agent NATS certificate rotation")
	ctx = context.WithValue(ctx, deviceCertificateRotationTransportContextKey{}, "nats")
	httpRequest = httpRequest.WithContext(ctx)
	httpRequest.SetPathValue("id", request.DeviceID)
	httpRequest.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{leaf, issuer},
		VerifiedChains:   [][]*x509.Certificate{{leaf, issuer}},
	}

	recorder := httptest.NewRecorder()
	if request.Operation == "finalize" {
		if _, err := s.authenticateNATSDevice(ctx, []*x509.Certificate{leaf, issuer}); err != nil {
			return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("authenticate current NATS device identity for certificate finalization: %w", err)
		}
		s.finalizeDeviceCertificateRotation(recorder, httpRequest)
	} else {
		var handler http.HandlerFunc
		if request.Operation == "activation" {
			handler = s.activateDeviceCertificateRotation
		} else {
			handler = s.rollbackDeviceCertificateRotation
		}
		s.deviceCertificateRotationPeerAuth(handler).ServeHTTP(recorder, httpRequest)
	}

	var result natsDeviceCertificateRotationControlResult
	var failure struct {
		Error string `json:"error"`
	}
	accepted := recorder.Code >= 200 && recorder.Code < 300
	if accepted {
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("decode Server certificate rotation response: %w", err)
		}
	} else {
		if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || failure.Error == "" {
			return natsDeviceCertificateRotationControlAck{}, errors.New("Server certificate rotation handler returned an invalid failure response")
		}
	}
	ack := natsDeviceCertificateRotationControlAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsDeviceCertificateRotationControlAckType,
		MessageID:       request.MessageID,
		DeviceID:        request.DeviceID,
		Operation:       request.Operation,
		Accepted:        accepted,
		HTTPStatus:      recorder.Code,
		Error:           failure.Error,
	}
	if accepted {
		ack.Response = &result
	}
	if _, err := encodeNATSDeviceCertificateRotationControlAck(ack); err != nil {
		return natsDeviceCertificateRotationControlAck{}, fmt.Errorf("validate Server certificate rotation result: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSDeviceCertificateRotationControlRequest(
	message *nats.Msg,
	request natsDeviceCertificateRotationControlRequest,
) {
	ack, err := natsDeviceCertificateRotationControlResponse(s, message, request)
	if err != nil {
		log.Printf("reject NATS device-certificate rotation control request %s: %v", request.MessageID, err)
		return
	}
	payload, err := encodeNATSDeviceCertificateRotationControlAck(ack)
	if err != nil {
		log.Printf("encode NATS device-certificate rotation control acknowledgement %s: %v", request.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS device-certificate rotation control request %s: %v", request.MessageID, err)
	}
}
