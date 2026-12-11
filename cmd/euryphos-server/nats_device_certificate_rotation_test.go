package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

func validNATSDeviceCertificateRotationControlFixture(deviceID string) natsDeviceCertificateRotationControlRequest {
	return natsDeviceCertificateRotationControlRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRotationControlRequestType,
		MessageID: "11111111-1111-4111-8111-111111111111",
		DeviceID: deviceID,
		Operation: "activation",
		RotationID: "22222222-2222-4222-8222-222222222222",
		RequestedAt: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
		ProofSignature: base64.RawStdEncoding.EncodeToString(make([]byte, 70)),
	}
}

func signNATSDeviceCertificateRotationControlTestRequest(
	t *testing.T,
	request natsDeviceCertificateRotationControlRequest,
	certificateChainPEM, privateKeyPEM []byte,
) natsDeviceCertificateRotationControlRequest {
	t.Helper()
	pair, err := tls.X509KeyPair(certificateChainPEM, privateKeyPEM)
	if err != nil {
		t.Fatalf("load certificate rotation proof key: %v", err)
	}
	privateKey, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		t.Fatal("certificate rotation test key is not ECDSA")
	}
	digest := sha256.Sum256(natsDeviceCertificateRotationProofPayload(request))
	signature, err := ecdsa.SignASN1(rand.Reader, privateKey, digest[:])
	if err != nil {
		t.Fatalf("sign certificate rotation proof: %v", err)
	}
	request.ProofSignature = base64.RawStdEncoding.EncodeToString(signature)
	return request
}

func sendNATSDeviceCertificateRotationControlTestRequest(
	t *testing.T,
	server *Server,
	deviceID, operation, rotationID, reason string,
	proofCertificateChainPEM, proofPrivateKeyPEM []byte,
	messageID string,
) natsDeviceCertificateRotationControlAck {
	t.Helper()
	request := natsDeviceCertificateRotationControlRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRotationControlRequestType,
		MessageID: messageID,
		DeviceID: deviceID,
		Operation: operation,
		RotationID: rotationID,
		Reason: reason,
		RequestedAt: time.Now().UTC(),
	}
	request = signNATSDeviceCertificateRotationControlTestRequest(
		t, request, proofCertificateChainPEM, proofPrivateKeyPEM,
	)
	if _, err := encodeNATSDeviceCertificateRotationControlRequest(request); err != nil {
		t.Fatalf("encode NATS certificate rotation control request: %v", err)
	}
	message := &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
	ack, err := natsDeviceCertificateRotationControlResponse(server, message, request)
	if err != nil {
		t.Fatalf("process NATS certificate rotation %s request: %v", operation, err)
	}
	if !ack.Accepted || ack.Operation != operation || ack.DeviceID != deviceID || ack.MessageID != messageID {
		t.Fatalf("unexpected NATS certificate rotation acknowledgement: %+v", ack)
	}
	return ack
}

func stageNATSDeviceCertificateRotationTest(
	t *testing.T,
	server *Server,
	deviceID string,
	active deviceMTLSTestPKI,
	now time.Time,
) (deviceMTLSTestPKI, deviceCertificateRenewalResponse) {
	t.Helper()
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	server.testNow = func() time.Time { return now }
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuedIdentity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificate(
			active.issuerPEM, active.intermediateKey, csrPEM, issuedIdentity, issuedAt,
		)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), active.issuerPEM...), nil
	}
	result := sendDeviceCertificateRenewalRequest(
		t, http.HandlerFunc(server.stageDeviceCertificateRenewal),
		deviceID, active, request.CSRPEM, true,
	)
	if result.Code != http.StatusCreated {
		t.Fatalf("stage NATS certificate rotation fixture status=%d body=%s", result.Code, result.Body.String())
	}
	var staged deviceCertificateRenewalResponse
	if err := json.Unmarshal(result.Body.Bytes(), &staged); err != nil {
		t.Fatal(err)
	}
	leaf, err := parseDeviceCertificateChainLeaf([]byte(staged.CertificateChainPEM))
	if err != nil {
		t.Fatal(err)
	}
	candidate := active
	candidate.leaf = leaf
	candidate.leafKeyPEM = request.PrivateKeyPEM
	candidate.chainPEM = []byte(staged.CertificateChainPEM)
	return candidate, staged
}

func TestNATSDeviceCertificateRotationControlContractIsStrict(t *testing.T) {
	request := validNATSDeviceCertificateRotationControlFixture("device_nats_rotation_01")
	payload, err := encodeNATSDeviceCertificateRotationControlRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeNATSDeviceCertificateRotationControlRequest(payload)
	if err != nil || decoded != request {
		t.Fatalf("decoded request=%+v err=%v", decoded, err)
	}
	unknown := strings.TrimSuffix(string(payload), "}") + `,\"unexpected\":true}`
	if _, err := decodeNATSDeviceCertificateRotationControlRequest([]byte(unknown)); err == nil {
		t.Fatal("unknown request field was accepted")
	}
	if _, err := decodeNATSDeviceCertificateRotationControlRequest(append(payload, []byte("{}")...)); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
	if _, err := decodeNATSDeviceCertificateRotationControlRequest(make([]byte, maxNATSDeviceCertificateRotationControlBytes+1)); err == nil {
		t.Fatal("oversized request was accepted")
	}
	invalid := request
	invalid.Operation = "activate"
	if _, err := encodeNATSDeviceCertificateRotationControlRequest(invalid); err == nil {
		t.Fatal("unsupported operation was accepted")
	}
	invalid = request
	invalid.Reason = "not permitted for activation"
	if _, err := encodeNATSDeviceCertificateRotationControlRequest(invalid); err == nil {
		t.Fatal("non-rollback reason was accepted")
	}
	invalid = request
	invalid.ProofSignature = "malformed"
	if _, err := encodeNATSDeviceCertificateRotationControlRequest(invalid); err == nil {
		t.Fatal("malformed proof signature was accepted")
	}

	ack := natsDeviceCertificateRotationControlAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRotationControlAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Operation: "activation",
		Accepted: true,
		HTTPStatus: http.StatusOK,
		Response: &natsDeviceCertificateRotationControlResult{
			Status: "activated",
			DeviceID: request.DeviceID,
			RotationID: request.RotationID,
			FingerprintSHA256: strings.Repeat("a", 64),
			RollbackDeadline: "2026-12-11T12:30:00Z",
		},
	}
	ackPayload, err := encodeNATSDeviceCertificateRotationControlAck(ack)
	if err != nil {
		t.Fatal(err)
	}
	decodedAck, err := decodeNATSDeviceCertificateRotationControlAck(ackPayload)
	if err != nil || decodedAck.Response == nil || decodedAck.Response.Status != "activated" {
		t.Fatalf("decoded acknowledgement=%+v err=%v", decodedAck, err)
	}
	negative := natsDeviceCertificateRotationControlAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRotationControlAckType,
		MessageID: request.MessageID,
		DeviceID: request.DeviceID,
		Operation: "rollback",
		Accepted: false,
		HTTPStatus: http.StatusConflict,
		Error: "device_certificate_rotation_overlap_expired",
	}
	if _, err := encodeNATSDeviceCertificateRotationControlAck(negative); err != nil {
		t.Fatalf("encode negative acknowledgement: %v", err)
	}
	negative.Accepted = true
	if _, err := encodeNATSDeviceCertificateRotationControlAck(negative); err == nil {
		t.Fatal("inconsistent negative acknowledgement was accepted")
	}
}

func TestNATSDeviceCertificateRotationControlRequiresOwnedSubjectAndPrivateReply(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	request := validNATSDeviceCertificateRotationControlFixture(deviceID)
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
		t.Run(test.name, func(t *testing.T) {
			if _, err := natsDeviceCertificateRotationControlResponse(server, test.message, request); err == nil {
				t.Fatal("request with an unowned subject or non-private reply was accepted")
			}
		})
	}
}

func TestNATSDeviceCertificateRotationControlActivationAndFinalize(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_nats_rotation_finalize"
	active := shortLivedDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addDeviceMTLSCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageNATSDeviceCertificateRotationTest(t, server, deviceID, active, now)
	activation := sendNATSDeviceCertificateRotationControlTestRequest(
		t, server, deviceID, "activation", staged.RotationID, "",
		candidate.chainPEM, candidate.leafKeyPEM,
		"11111111-1111-4111-8111-111111111111",
	)
	if activation.Response == nil || activation.Response.Status != "activated" ||
		!strings.EqualFold(activation.Response.FingerprintSHA256, staged.FingerprintSHA256) ||
		activation.Response.RollbackDeadline == "" {
		t.Fatalf("invalid NATS activation acknowledgement: %+v", activation)
	}
	finalize := sendNATSDeviceCertificateRotationControlTestRequest(
		t, server, deviceID, "finalize", staged.RotationID, "",
		candidate.chainPEM, candidate.leafKeyPEM,
		"22222222-2222-4222-8222-222222222222",
	)
	if finalize.Response == nil || finalize.Response.Status != "finalized" {
		t.Fatalf("invalid NATS finalization acknowledgement: %+v", finalize)
	}
	var finalizedAt string
	if err := server.db.QueryRow(
		"SELECT finalized_at FROM device_certificate_rotations WHERE id=?",
		staged.RotationID,
	).Scan(&finalizedAt); err != nil {
		t.Fatal(err)
	}
	if finalizedAt == "" {
		t.Fatal("NATS finalization timestamp was not persisted")
	}
	if err := server.validateDeviceMTLSRecordContext(context.Background(), deviceID, active.leaf); err == nil {
		t.Fatal("previous device certificate remained authorized after NATS finalization")
	}
	if err := server.validateDeviceMTLSRecordContext(context.Background(), deviceID, candidate.leaf); err != nil {
		t.Fatalf("replacement certificate was not authorized after NATS finalization: %v", err)
	}
	retry := sendNATSDeviceCertificateRotationControlTestRequest(
		t, server, deviceID, "finalize", staged.RotationID, "",
		candidate.chainPEM, candidate.leafKeyPEM,
		"33333333-3333-4333-8333-333333333333",
	)
	if retry.Response == nil || !retry.Response.Idempotent {
		t.Fatalf("NATS finalization retry was not idempotent: %+v", retry)
	}
}

func TestNATSDeviceCertificateRotationControlRollbackUsesPreviousProof(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_nats_rotation_rollback"
	active := shortLivedDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addDeviceMTLSCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageNATSDeviceCertificateRotationTest(t, server, deviceID, active, now)
	activation := sendNATSDeviceCertificateRotationControlTestRequest(
		t, server, deviceID, "activation", staged.RotationID, "",
		candidate.chainPEM, candidate.leafKeyPEM,
		"44444444-4444-4444-8444-444444444444",
	)
	if activation.Response == nil || activation.Response.Status != "activated" {
		t.Fatalf("NATS activation failed: %+v", activation)
	}
	if err := server.validateDeviceMTLSRecordContext(context.Background(), deviceID, active.leaf); err != nil {
		t.Fatalf("previous identity was not authorized during rollback overlap: %v", err)
	}
	rollback := sendNATSDeviceCertificateRotationControlTestRequest(
		t, server, deviceID, "rollback", staged.RotationID, "replacement NATS session did not reconnect",
		active.chainPEM, active.leafKeyPEM,
		"55555555-5555-4555-8555-555555555555",
	)
	if rollback.Response == nil || rollback.Response.Status != "rolled_back" {
		t.Fatalf("NATS rollback failed: %+v", rollback)
	}
	if err := server.validateDeviceMTLSRecordContext(context.Background(), deviceID, active.leaf); err != nil {
		t.Fatalf("previous certificate was not restored after NATS rollback: %v", err)
	}
	if err := server.validateDeviceMTLSRecordContext(context.Background(), deviceID, candidate.leaf); err == nil {
		t.Fatal("rolled-back candidate certificate remained authorized")
	}
}

func TestNATSDeviceCertificateRotationControlRejectsMismatchedProofOfPossession(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_nats_rotation_bad_proof"
	active := shortLivedDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addDeviceMTLSCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageNATSDeviceCertificateRotationTest(t, server, deviceID, active, now)
	request := natsDeviceCertificateRotationControlRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRotationControlRequestType,
		MessageID: "66666666-6666-4666-8666-666666666666",
		DeviceID: deviceID,
		Operation: "activation",
		RotationID: staged.RotationID,
		RequestedAt: now,
	}
	request = signNATSDeviceCertificateRotationControlTestRequest(t, request, active.chainPEM, active.leafKeyPEM)
	message := &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
	if _, err := natsDeviceCertificateRotationControlResponse(server, message, request); err == nil ||
		!strings.Contains(err.Error(), "proof-of-possession failed") {
		t.Fatalf("mismatched staged-key proof was not rejected: %v", err)
	}
	var status string
	if err := server.db.QueryRow(
		"SELECT status FROM device_certificate_rotations WHERE id=?",
		staged.RotationID,
	).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "staged" {
		t.Fatalf("invalid proof mutated rotation state to %q", status)
	}
}
