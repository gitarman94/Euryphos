package main

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

func validNATSDeviceCertificateActivationRequest(deviceID, rotationID, messageID string, requestedAt time.Time) natsDeviceCertificateActivationRequest {
	return natsDeviceCertificateActivationRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateActivationRequestType,
		MessageID: messageID,
		DeviceID: deviceID,
		RotationID: rotationID,
		RequestedAt: requestedAt,
		ProofSignature: base64.StdEncoding.EncodeToString([]byte("signature-placeholder")),
	}
}

func signNATSDeviceCertificateActivationRequest(t *testing.T, request *natsDeviceCertificateActivationRequest, privateKeyPEM []byte) {
	t.Helper()
	block, _ := pem.Decode(privateKeyPEM)
	if block == nil {
		t.Fatal("staged private key PEM is invalid")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		t.Fatalf("staged private key type=%T, want ECDSA", parsed)
	}
	digest := sha256.Sum256(natsDeviceCertificateActivationProofMessage(*request))
	signature, err := ecdsa.SignASN1(rand.Reader, privateKey, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	request.ProofSignature = base64.StdEncoding.EncodeToString(signature)
}

func natsActivationMessage(deviceID string) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func stageNATSActivationCandidate(
	t *testing.T, server *Server, deviceID string, active deviceMTLSTestPKI, now time.Time,
) (deviceMTLSTestPKI, deviceCertificateRenewalResponse, []byte) {
	t.Helper()
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	keyRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	server.testNow = func() time.Time { return now }
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuedIdentity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, issueErr := pki.IssueServiceCertificate(
			active.issuerPEM, active.intermediateKey, csrPEM, issuedIdentity, issuedAt,
		)
		if issueErr != nil {
			return nil, issueErr
		}
		return append(append([]byte(nil), leafPEM...), active.issuerPEM...), nil
	}
	stage := sendDeviceCertificateRenewalRequest(
		t, http.HandlerFunc(server.stageDeviceCertificateRenewal), deviceID, active, keyRequest.CSRPEM, true,
	)
	if stage.Code != http.StatusCreated {
		t.Fatalf("stage replacement certificate status=%d body=%s", stage.Code, stage.Body.String())
	}
	var response deviceCertificateRenewalResponse
	if err := json.Unmarshal(stage.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	candidateLeaf, err := parseDeviceCertificateChainLeaf([]byte(response.CertificateChainPEM))
	if err != nil {
		t.Fatal(err)
	}
	candidate := active
	candidate.leaf = candidateLeaf
	candidate.chainPEM = []byte(response.CertificateChainPEM)
	return candidate, response, keyRequest.PrivateKeyPEM
}

func TestNATSDeviceCertificateActivationContractIsStrict(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	request := validNATSDeviceCertificateActivationRequest(
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"11111111-1111-4111-8111-111111111111",
		now,
	)
	payload, err := encodeNATSDeviceCertificateActivationRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeNATSDeviceCertificateActivationRequest(payload)
	if err != nil || decoded != request {
		t.Fatalf("decoded activation request=%+v err=%v", decoded, err)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + `,"unexpected":true}`
	if _, err := decodeNATSDeviceCertificateActivationRequest([]byte(unknown)); err == nil {
		t.Fatal("unknown request field was accepted")
	}
	if _, err := decodeNATSDeviceCertificateActivationRequest(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing request JSON was accepted")
	}
	if _, err := decodeNATSDeviceCertificateActivationRequest(make([]byte, maxNATSDeviceCertificateActivationBytes+1)); err == nil {
		t.Fatal("oversized request was accepted")
	}

	ack := natsDeviceCertificateActivationAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateActivationAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Response: &natsDeviceCertificateActivationResult{
			Status: "activated",
			DeviceID: request.DeviceID,
			RotationID: request.RotationID,
			FingerprintSHA256: strings.Repeat("a", 64),
			RollbackDeadline: now.Add(30*time.Minute),
		},
	}
	ackPayload, err := encodeNATSDeviceCertificateActivationAck(ack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeNATSDeviceCertificateActivationAck(ackPayload); err != nil {
		t.Fatal(err)
	}
	negative := natsDeviceCertificateActivationAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateActivationAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Accepted: false,
		HTTPStatus: http.StatusUnauthorized,
		Error: "replacement_certificate_proof_of_possession_required",
	}
	if _, err := encodeNATSDeviceCertificateActivationAck(negative); err != nil {
		t.Fatal(err)
	}
	negative.Accepted = true
	if _, err := encodeNATSDeviceCertificateActivationAck(negative); err == nil {
		t.Fatal("inconsistent negative activation acknowledgement was accepted")
	}
}

func TestNATSDeviceCertificateActivationRequiresOwnedSubjectAndPrivateReply(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "22222222-2222-4222-8222-222222222222"
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	request := validNATSDeviceCertificateActivationRequest(
		deviceID,
		"33333333-3333-4333-8333-333333333333",
		"11111111-1111-4111-8111-111111111111",
		now,
	)
	for _, test := range []struct {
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
			name: "missing reply",
			message: &nats.Msg{Subject: natsDeviceSubjectRoot + deviceID + ".results"},
		},
		{
			name: "public reply",
			message: &nats.Msg{
				Subject: natsDeviceSubjectRoot + deviceID + ".results",
				Reply: "_INBOX.public.reply",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := natsDeviceCertificateActivationResponse(server, test.message, request); err == nil {
				t.Fatal("invalid device subject or reply subject was accepted")
			}
		})
	}
}

func TestNATSDeviceCertificateActivationVerifiesStagedKeyAndIsIdempotent(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "22222222-2222-4222-8222-222222222222"
	active := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, active, now)
	if _, err := server.db.Exec(
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(10*24*time.Hour).Format(time.RFC3339Nano), deviceID,
	); err != nil {
		t.Fatal(err)
	}

	candidate, staged, candidatePrivateKey := stageNATSActivationCandidate(t, server, deviceID, active, now)
	request := validNATSDeviceCertificateActivationRequest(
		deviceID, staged.RotationID, "11111111-1111-4111-8111-111111111111", now,
	)
	signNATSDeviceCertificateActivationRequest(t, &request, candidatePrivateKey)

	tampered := request
	tampered.ProofSignature = base64.StdEncoding.EncodeToString([]byte("not-a-valid-signature"))
	rejected, err := natsDeviceCertificateActivationResponse(server, natsActivationMessage(deviceID), tampered)
	if err != nil {
		t.Fatalf("handle invalid proof request: %v", err)
	}
	if rejected.Accepted || rejected.HTTPStatus != http.StatusUnauthorized ||
		rejected.Error != "replacement_certificate_proof_of_possession_required" {
		t.Fatalf("invalid staged-key proof was not rejected: %+v", rejected)
	}
	var currentFingerprint string
	if err := server.db.QueryRow(
		"SELECT fingerprint_sha256 FROM device_certificate_identities WHERE device_id=?", deviceID,
	).Scan(&currentFingerprint); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(currentFingerprint, deviceCertificateFingerprint(active.leaf)) {
		t.Fatal("invalid activation proof changed the active certificate")
	}

	first, err := natsDeviceCertificateActivationResponse(server, natsActivationMessage(deviceID), request)
	if err != nil {
		t.Fatalf("activate staged certificate over NATS: %v", err)
	}
	if !first.Accepted || first.HTTPStatus != http.StatusOK || first.Response == nil ||
		first.Response.Status != "activated" || first.Response.DeviceID != deviceID ||
		first.Response.RotationID != staged.RotationID || first.Response.Idempotent ||
		!strings.EqualFold(first.Response.FingerprintSHA256, staged.FingerprintSHA256) {
		t.Fatalf("unexpected activation acknowledgement: %+v", first)
	}
	if err := server.db.QueryRow(
		"SELECT fingerprint_sha256 FROM device_certificate_identities WHERE device_id=?", deviceID,
	).Scan(&currentFingerprint); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(currentFingerprint, staged.FingerprintSHA256) {
		t.Fatalf("active fingerprint=%q, want candidate %q", currentFingerprint, staged.FingerprintSHA256)
	}
	var rotationStatus string
	if err := server.db.QueryRow(
		"SELECT status FROM device_certificate_rotations WHERE id=?", staged.RotationID,
	).Scan(&rotationStatus); err != nil {
		t.Fatal(err)
	}
	if rotationStatus != "activated" {
		t.Fatalf("rotation state=%q, want activated", rotationStatus)
	}

	var auditDetails, sourceIP, userAgent string
	if err := server.db.QueryRow(
		"SELECT details_json,source_ip,user_agent FROM audit_log WHERE event_type='device.certificate.renewal.activated' AND target_type='device_certificate_rotation' AND target_id=? ORDER BY occurred_at DESC LIMIT 1",
		staged.RotationID,
	).Scan(&auditDetails, &sourceIP, &userAgent); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(auditDetails, `"transport":"nats"`) || sourceIP != "" ||
		userAgent != "Euryphos Agent NATS certificate activation" {
		t.Fatalf("activation audit provenance invalid: details=%s source_ip=%q user_agent=%q", auditDetails, sourceIP, userAgent)
	}

	retry := validNATSDeviceCertificateActivationRequest(
		deviceID, staged.RotationID, "44444444-4444-4444-8444-444444444444", now.Add(time.Second),
	)
	signNATSDeviceCertificateActivationRequest(t, &retry, candidatePrivateKey)
	second, err := natsDeviceCertificateActivationResponse(server, natsActivationMessage(deviceID), retry)
	if err != nil {
		t.Fatalf("retry NATS certificate activation: %v", err)
	}
	if !second.Accepted || second.HTTPStatus != http.StatusOK || second.Response == nil ||
		!second.Response.Idempotent || second.Response.RotationID != first.Response.RotationID {
		t.Fatalf("activation retry was not idempotent: first=%+v second=%+v", first, second)
	}

	_ = candidate // candidate chain was validated and returned by the stage helper.
}
