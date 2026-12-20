package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

func validNATSDeviceCertificateRenewalStageFixture(deviceID, messageID string) natsDeviceCertificateRenewalStageRequest {
	return natsDeviceCertificateRenewalStageRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRenewalStageRequestType,
		MessageID: messageID,
		DeviceID: deviceID,
		CSRPEM: "test-csr-payload",
		RequestedAt: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
	}
}

func natsDeviceCertificateRenewalStageMessage(deviceID string) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func TestNATSDeviceCertificateRenewalStageContractIsStrict(t *testing.T) {
	request := validNATSDeviceCertificateRenewalStageFixture(
		"device-renewal-01", "11111111-1111-4111-8111-111111111111",
	)
	payload, err := encodeNATSDeviceCertificateRenewalStageRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeNATSDeviceCertificateRenewalStageRequest(payload)
	if err != nil || decoded != request {
		t.Fatalf("decoded request=%+v err=%v", decoded, err)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSDeviceCertificateRenewalStageRequest([]byte(unknown)); err == nil {
		t.Fatal("unknown request field was accepted")
	}
	if _, err := decodeNATSDeviceCertificateRenewalStageRequest(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
	if _, err := decodeNATSDeviceCertificateRenewalStageRequest(make([]byte, maxNATSDeviceCertificateRenewalStageBytes+1)); err == nil {
		t.Fatal("oversized request was accepted")
	}
	invalid := request
	invalid.MessageID = "not-a-message-id"
	if _, err := encodeNATSDeviceCertificateRenewalStageRequest(invalid); err == nil {
		t.Fatal("invalid message identity was accepted")
	}

	ack := natsDeviceCertificateRenewalStageAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRenewalStageAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: true,
		HTTPStatus: http.StatusCreated,
		Response: &natsDeviceCertificateRenewalStageResult{
			Status: "staged",
			DeviceID: request.DeviceID,
			RotationID: "22222222-2222-4222-8222-222222222222",
			CertificateChainPEM: "test-certificate-chain",
			FingerprintSHA256: strings.Repeat("a", 64),
			SerialNumber: "1234",
			PreviousFingerprintSHA256: strings.Repeat("b", 64),
			IssuedAt: "2026-12-11T12:00:00Z",
			ExpiresAt: "2027-12-11T12:00:00Z",
		},
	}
	ackPayload, err := encodeNATSDeviceCertificateRenewalStageAck(ack)
	if err != nil {
		t.Fatal(err)
	}
	decodedAck, err := decodeNATSDeviceCertificateRenewalStageAck(ackPayload)
	if err != nil || decodedAck.Response == nil || decodedAck.Response.RotationID != ack.Response.RotationID {
		t.Fatalf("decoded acknowledgement=%+v err=%v", decodedAck, err)
	}
	negative := natsDeviceCertificateRenewalStageAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRenewalStageAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: false,
		HTTPStatus: http.StatusConflict,
		Error: "device_certificate_renewal_not_due",
	}
	if _, err := encodeNATSDeviceCertificateRenewalStageAck(negative); err != nil {
		t.Fatalf("encode expected negative acknowledgement: %v", err)
	}
	negative.Accepted = true
	if _, err := encodeNATSDeviceCertificateRenewalStageAck(negative); err == nil {
		t.Fatal("inconsistent negative acknowledgement was accepted")
	}
}

func TestNATSDeviceCertificateRenewalStageRequiresOwnedSubjectAndPrivateReply(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	request := validNATSDeviceCertificateRenewalStageFixture(
		deviceID, "11111111-1111-4111-8111-111111111111",
	)
	for _, tc := range []struct {
		name string
		message *nats.Msg
	}{
		{
			name: "different device subject",
			message: &nats.Msg{
				Subject: natsDeviceSubjectRoot + "other-device.results",
				Reply: validNATSJobAcceptanceReplySubject(),
			},
		},
		{
			name: "missing reply subject",
			message: &nats.Msg{Subject: natsDeviceSubjectRoot + deviceID + ".results"},
		},
		{
			name: "public reply subject",
			message: &nats.Msg{
				Subject: natsDeviceSubjectRoot + deviceID + ".results",
				Reply: "_INBOX.public.reply",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := natsDeviceCertificateRenewalStageResponse(server, tc.message, request); err == nil {
				t.Fatal("invalid device subject or reply subject was accepted")
			}
		})
	}
}

func TestNATSDeviceCertificateRenewalStageUsesServerRulesAndIsIdempotent(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device-renewal-nats-01"
	cert := newDeviceCRLTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addNATSDeviceCertificateRecord(t, server, deviceID, cert, now)
	activeExpiry := now.Add(10 * 24 * time.Hour)
	if _, err := server.db.Exec(
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		activeExpiry.Format(time.RFC3339Nano), deviceID,
	); err != nil {
		t.Fatal(err)
	}

	issuerCalls := 0
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificateWithLifetime(
			cert.issuerPEM, cert.intermediateKey, csrPEM, identity, issuedAt, 365*24*time.Hour,
		)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), cert.issuerPEM...), nil
	}

	csr := newEndpointRenewalCSR(t, deviceID)
	request := validNATSDeviceCertificateRenewalStageFixture(
		deviceID, "11111111-1111-4111-8111-111111111111",
	)
	request.CSRPEM = string(csr)
	first, err := natsDeviceCertificateRenewalStageResponse(server, natsDeviceCertificateRenewalStageMessage(deviceID), request)
	if err != nil {
		t.Fatalf("stage renewal through NATS: %v", err)
	}
	if !first.Accepted || first.HTTPStatus != http.StatusCreated || first.Response == nil ||
		first.Response.Status != "staged" || first.Response.DeviceID != deviceID ||
		first.Response.Idempotent || first.Response.RotationID == "" || first.Response.CertificateChainPEM == "" ||
		!strings.EqualFold(first.Response.PreviousFingerprintSHA256, deviceCertificateFingerprint(cert.leaf)) {
		t.Fatalf("first NATS renewal stage acknowledgement=%+v", first)
	}
	stagedExpiry, parseErr := time.Parse(time.RFC3339Nano, first.Response.ExpiresAt)
	if parseErr != nil || !stagedExpiry.After(activeExpiry) {
		t.Fatalf("staged expiry=%q active expiry=%s parse err=%v",
			first.Response.ExpiresAt, activeExpiry.Format(time.RFC3339Nano), parseErr)
	}
	if issuerCalls != 1 {
		t.Fatalf("issuer calls=%d, want 1", issuerCalls)
	}

	retry := request
	retry.MessageID = "33333333-3333-4333-8333-333333333333"
	second, err := natsDeviceCertificateRenewalStageResponse(server, natsDeviceCertificateRenewalStageMessage(deviceID), retry)
	if err != nil {
		t.Fatalf("retry staged renewal through NATS: %v", err)
	}
	if !second.Accepted || second.HTTPStatus != http.StatusOK || second.Response == nil ||
		!second.Response.Idempotent || second.Response.RotationID != first.Response.RotationID ||
		second.Response.CertificateChainPEM != first.Response.CertificateChainPEM {
		t.Fatalf("idempotent NATS retry acknowledgement=%+v", second)
	}
	if issuerCalls != 1 {
		t.Fatalf("idempotent NATS retry called issuer again: calls=%d", issuerCalls)
	}
	var staged int
	if err := server.db.QueryRow(
		"SELECT COUNT(*) FROM device_certificate_rotations WHERE device_id=? AND status='staged'",
		deviceID,
	).Scan(&staged); err != nil {
		t.Fatal(err)
	}
	if staged != 1 {
		t.Fatalf("staged rotation count=%d, want 1", staged)
	}
}
