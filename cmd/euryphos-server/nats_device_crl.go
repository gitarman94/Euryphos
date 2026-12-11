package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

const (
	natsDeviceCRLRefreshRequestType = "device_crl_refresh_request"
	natsDeviceCRLRefreshAckType = "device_crl_refresh_ack"
	maxNATSDeviceCRLRefreshBytes = 2 << 20
)

type natsDeviceCRLRefreshRequest struct {
	ProtocolVersion int `json:"protocol_version"`
	Type string `json:"type"`
	MessageID string `json:"message_id"`
	DeviceID string `json:"device_id"`
	RequestedAt time.Time `json:"requested_at"`
}

type natsDeviceCRLRefreshMaterial struct {
	ProtocolVersion int `json:"protocol_version"`
	Status string `json:"status"`
	DeviceID string `json:"device_id"`
	IssuerCertificatePEM string `json:"issuer_certificate_pem"`
	CRLPEM string `json:"crl_pem"`
	Number string `json:"number"`
	ThisUpdate time.Time `json:"this_update"`
	NextUpdate time.Time `json:"next_update"`
	RevokedCount int `json:"revoked_count"`
}

type natsDeviceCRLRefreshAck struct {
	ProtocolVersion int `json:"protocol_version"`
	Type string `json:"type"`
	MessageID string `json:"message_id"`
	DeviceID string `json:"device_id"`
	Accepted bool `json:"accepted"`
	HTTPStatus int `json:"http_status"`
	Response *natsDeviceCRLRefreshMaterial `json:"response,omitempty"`
	Error string `json:"error,omitempty"`
}

func validateNATSDeviceCRLRefreshRequest(request natsDeviceCRLRefreshRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsDeviceCRLRefreshRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(request.DeviceID) ||
		request.RequestedAt.IsZero() {
		return errors.New("NATS device CRL refresh request has an unsupported version or invalid identity")
	}
	return nil
}

func encodeNATSDeviceCRLRefreshRequest(request natsDeviceCRLRefreshRequest) ([]byte, error) {
	if err := validateNATSDeviceCRLRefreshRequest(request); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device CRL refresh request: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCRLRefreshBytes {
		return nil, errors.New("NATS device CRL refresh request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCRLRefreshRequest(payload []byte) (natsDeviceCRLRefreshRequest, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCRLRefreshBytes {
		return natsDeviceCRLRefreshRequest{}, errors.New("NATS device CRL refresh request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsDeviceCRLRefreshRequest
	if err := decoder.Decode(&request); err != nil {
		return natsDeviceCRLRefreshRequest{}, errors.New("NATS device CRL refresh request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCRLRefreshRequest{}, errors.New("NATS device CRL refresh request contains trailing JSON")
	}
	if err := validateNATSDeviceCRLRefreshRequest(request); err != nil {
		return natsDeviceCRLRefreshRequest{}, err
	}
	return request, nil
}

func validateNATSDeviceCRLRefreshMaterial(material natsDeviceCRLRefreshMaterial, deviceID string) error {
	if material.ProtocolVersion != 1 || material.Status != "current" ||
		material.DeviceID != deviceID ||
		len(material.IssuerCertificatePEM) == 0 || len(material.IssuerCertificatePEM) > pki.MaxPEMBytes ||
		len(material.CRLPEM) == 0 || len(material.CRLPEM) > pki.MaxPEMBytes ||
		material.Number == "" || len(material.Number) > 128 ||
		material.ThisUpdate.IsZero() || material.NextUpdate.IsZero() ||
		!material.NextUpdate.After(material.ThisUpdate) || material.RevokedCount < 0 {
		return errors.New("NATS device CRL refresh material is incomplete or invalid")
	}
	return nil
}

func validateNATSDeviceCRLRefreshAck(ack natsDeviceCRLRefreshAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion ||
		ack.Type != natsDeviceCRLRefreshAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS device CRL refresh acknowledgement has invalid identity or status")
	}
	if ack.Accepted {
		if ack.Error != "" || ack.Response == nil {
			return errors.New("positive NATS device CRL refresh acknowledgement is incomplete")
		}
		return validateNATSDeviceCRLRefreshMaterial(*ack.Response, ack.DeviceID)
	}
	if ack.Response != nil || ack.Error != "device_certificate_revocation_unavailable" {
		return errors.New("negative NATS device CRL refresh acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSDeviceCRLRefreshAck(ack natsDeviceCRLRefreshAck) ([]byte, error) {
	if err := validateNATSDeviceCRLRefreshAck(ack); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device CRL refresh acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSDeviceCRLRefreshBytes {
		return nil, errors.New("NATS device CRL refresh acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSDeviceCRLRefreshAck(payload []byte) (natsDeviceCRLRefreshAck, error) {
	if len(payload) == 0 || len(payload) > maxNATSDeviceCRLRefreshBytes {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsDeviceCRLRefreshAck
	if err := decoder.Decode(&ack); err != nil {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh acknowledgement contains trailing JSON")
	}
	if err := validateNATSDeviceCRLRefreshAck(ack); err != nil {
		return natsDeviceCRLRefreshAck{}, err
	}
	return ack, nil
}

func natsDeviceCRLRefreshResponse(
	s *Server, message *nats.Msg, request natsDeviceCRLRefreshRequest,
) (natsDeviceCRLRefreshAck, error) {
	if s == nil || message == nil {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh handler is unavailable")
	}
	if err := validateNATSDeviceCRLRefreshRequest(request); err != nil {
		return natsDeviceCRLRefreshAck{}, err
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh requires a private session reply subject")
	}
	if message.Subject != natsDeviceSubjectRoot+request.DeviceID+".results" {
		return natsDeviceCRLRefreshAck{}, errors.New("NATS device CRL refresh device does not match its authenticated subject")
	}

	ack := natsDeviceCRLRefreshAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCRLRefreshAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: false,
		HTTPStatus: 503,
		Error: "device_certificate_revocation_unavailable",
	}
	issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
	if err != nil {
		if err := validateNATSDeviceCRLRefreshAck(ack); err != nil {
			return natsDeviceCRLRefreshAck{}, err
		}
		return ack, nil
	}
	metadata, err := pki.InspectCertificateRevocationList(issuerPEM, crlPEM, time.Now().UTC())
	if err != nil {
		if err := validateNATSDeviceCRLRefreshAck(ack); err != nil {
			return natsDeviceCRLRefreshAck{}, err
		}
		return ack, nil
	}
	ack.Accepted = true
	ack.HTTPStatus = 200
	ack.Error = ""
	ack.Response = &natsDeviceCRLRefreshMaterial{
		ProtocolVersion: 1,
		Status: "current",
		DeviceID: request.DeviceID,
		IssuerCertificatePEM: string(issuerPEM),
		CRLPEM: string(crlPEM),
		Number: metadata.Number,
		ThisUpdate: metadata.ThisUpdate,
		NextUpdate: metadata.NextUpdate,
		RevokedCount: metadata.RevokedCount,
	}
	if err := validateNATSDeviceCRLRefreshAck(ack); err != nil {
		return natsDeviceCRLRefreshAck{}, fmt.Errorf("validate Server CRL refresh material: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSDeviceCRLRefreshRequest(message *nats.Msg, request natsDeviceCRLRefreshRequest) {
	ack, err := natsDeviceCRLRefreshResponse(s, message, request)
	if err != nil {
		log.Printf("reject NATS device CRL refresh request %s: %v", request.MessageID, err)
		return
	}
	payload, err := encodeNATSDeviceCRLRefreshAck(ack)
	if err != nil {
		log.Printf("encode NATS device CRL refresh acknowledgement %s: %v", request.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS device CRL refresh request %s: %v", request.MessageID, err)
	}
}

func refreshNATSDeviceCRLContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
