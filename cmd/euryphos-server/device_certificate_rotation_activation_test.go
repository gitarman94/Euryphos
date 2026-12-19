package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func shortLivedDeviceCertificateTestPKI(t *testing.T, deviceID string, now time.Time) deviceCRLTestPKI {
	t.Helper()
	cert := newDeviceCRLTestPKI(t, deviceID, now)
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM, err := pki.IssueServiceCertificateWithLifetime(
		cert.issuerPEM, cert.intermediateKey, request.CSRPEM, identity, now, 10*24*time.Hour,
	)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := parseSingleCertificate(leafPEM)
	if err != nil {
		t.Fatal(err)
	}
	cert.leaf = leaf
	cert.leafKeyPEM = request.PrivateKeyPEM
	cert.chainPEM = append(append([]byte(nil), leafPEM...), cert.issuerPEM...)
	return cert
}

func sendDeviceCertificateRotationRequest(
	t *testing.T,
	handler http.Handler,
	deviceID, endpoint, rotationID, reason string,
	cert deviceCRLTestPKI,
) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"rotation_id": rotationID,
		"reason": reason,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/devices/"+deviceID+"/identity/certificate/"+endpoint,
		strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("id", deviceID)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
		VerifiedChains: [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
	}
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	return result
}

func stageDeviceCertificateForActivationTest(t *testing.T, server *Server, deviceID string, active deviceCRLTestPKI, now time.Time) (deviceCRLTestPKI, deviceCertificateRenewalResponse) {
	t.Helper()
	server.testNow = func() time.Time { return now }
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificate(
			active.issuerPEM, active.intermediateKey, csrPEM, identity, issuedAt,
		)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), active.issuerPEM...), nil
	}
	response := sendDeviceCertificateRenewalRequest(t,
		http.HandlerFunc(server.stageDeviceCertificateRenewal),
		deviceID, active, newEndpointRenewalCSR(t, deviceID), true)
	if response.Code != http.StatusCreated {
		t.Fatalf("stage certificate status=%d body=%s", response.Code, response.Body.String())
	}
	var staged deviceCertificateRenewalResponse
	if err := json.Unmarshal(response.Body.Bytes(), &staged); err != nil {
		t.Fatal(err)
	}
	leaf, err := parseDeviceCertificateChainLeaf([]byte(staged.CertificateChainPEM))
	if err != nil {
		t.Fatal(err)
	}
	candidate := active
	candidate.leaf = leaf
	candidate.chainPEM = []byte(staged.CertificateChainPEM)
	return candidate, staged
}

func TestDeviceCertificateRotationActivationAndRollback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_rotation_rollback"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	activation := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate)
	if activation.Code != http.StatusOK {
		t.Fatalf("candidate proof-of-possession activation status=%d body=%s", activation.Code, activation.Body.String())
	}
	var activated map[string]any
	if err := json.Unmarshal(activation.Body.Bytes(), &activated); err != nil {
		t.Fatal(err)
	}
	if activated["status"] != "activated" || activated["idempotent"] != false {
		t.Fatalf("unexpected activation response: %#v", activated)
	}

	var currentFingerprint, previousChain, previousSerial, rollbackDeadline, rotationStatus string
	if err := server.db.QueryRow("SELECT fingerprint_sha256 FROM device_certificate_identities WHERE device_id=?", deviceID).Scan(&currentFingerprint); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(currentFingerprint, staged.FingerprintSHA256) {
		t.Fatalf("active certificate fingerprint=%q, want staged %q", currentFingerprint, staged.FingerprintSHA256)
	}
	if err := server.db.QueryRow("SELECT previous_certificate_chain_pem,previous_serial_number,rollback_deadline,status FROM device_certificate_rotations WHERE id=?", staged.RotationID).Scan(&previousChain, &previousSerial, &rollbackDeadline, &rotationStatus); err != nil {
		t.Fatal(err)
	}
	if previousChain == "" || previousSerial == "" || rollbackDeadline == "" || rotationStatus != "activated" {
		t.Fatalf("previous identity snapshot/overlap was not persisted: chain=%t serial=%q deadline=%q status=%q",
			previousChain != "", previousSerial, rollbackDeadline, rotationStatus)
	}

	oldCalls := 0
	oldHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		oldCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	oldRequest := newDeviceCRLRequest(deviceID, active, true)
	oldResult := httptest.NewRecorder()
	oldHandler.ServeHTTP(oldResult, oldRequest)
	if oldResult.Code != http.StatusNoContent || oldCalls != 1 {
		t.Fatalf("previous identity was not accepted during overlap: status=%d body=%s", oldResult.Code, oldResult.Body.String())
	}

	differentCSR := newEndpointRenewalCSR(t, deviceID)
	conflict := sendDeviceCertificateRenewalRequest(t,
		http.HandlerFunc(server.stageDeviceCertificateRenewal), deviceID, candidate, differentCSR, true)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "device_certificate_rotation_overlap_pending") {
		t.Fatalf("overlap did not block another staged renewal: status=%d body=%s", conflict.Code, conflict.Body.String())
	}

	rollback := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.rollbackDeviceCertificateRotation),
		deviceID, "rollback", staged.RotationID, "Replacement NATS identity did not reconnect.", active)
	if rollback.Code != http.StatusOK || !strings.Contains(rollback.Body.String(), "\"status\":\"rolled_back\"") {
		t.Fatalf("rollback status=%d body=%s", rollback.Code, rollback.Body.String())
	}
	if err := server.db.QueryRow("SELECT fingerprint_sha256 FROM device_certificate_identities WHERE device_id=?", deviceID).Scan(&currentFingerprint); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(currentFingerprint, deviceCertificateFingerprint(active.leaf)) {
		t.Fatalf("rollback did not restore previous fingerprint: got=%s want=%s", currentFingerprint, deviceCertificateFingerprint(active.leaf))
	}
	if err := server.db.QueryRow("SELECT status FROM device_certificate_rotations WHERE id=?", staged.RotationID).Scan(&rotationStatus); err != nil {
		t.Fatal(err)
	}
	if rotationStatus != "cancelled" {
		t.Fatalf("rollback state=%q, want cancelled", rotationStatus)
	}

	candidateCalls := 0
	candidateHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		candidateCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	candidateRequest := newDeviceCRLRequest(deviceID, candidate, true)
	candidateResult := httptest.NewRecorder()
	candidateHandler.ServeHTTP(candidateResult, candidateRequest)
	if candidateResult.Code != http.StatusUnauthorized || candidateCalls != 0 {
		t.Fatalf("rolled-back candidate was still accepted: status=%d calls=%d", candidateResult.Code, candidateCalls)
	}
}

func TestDeviceCertificateRotationFinalizeClosesRollbackWindow(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_rotation_finalize"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	activation := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate)
	if activation.Code != http.StatusOK {
		t.Fatalf("activation status=%d body=%s", activation.Code, activation.Body.String())
	}
	finalize := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.finalizeDeviceCertificateRotation),
		deviceID, "finalize", staged.RotationID, "", candidate)
	if finalize.Code != http.StatusOK || !strings.Contains(finalize.Body.String(), "\"status\":\"finalized\"") {
		t.Fatalf("finalize status=%d body=%s", finalize.Code, finalize.Body.String())
	}
	var finalizedAt string
	if err := server.db.QueryRow("SELECT finalized_at FROM device_certificate_rotations WHERE id=?", staged.RotationID).Scan(&finalizedAt); err != nil {
		t.Fatal(err)
	}
	if finalizedAt == "" {
		t.Fatal("finalization timestamp was not persisted")
	}

	oldCalls := 0
	oldHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		oldCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	oldRequest := newDeviceCRLRequest(deviceID, active, true)
	oldResult := httptest.NewRecorder()
	oldHandler.ServeHTTP(oldResult, oldRequest)
	if oldResult.Code != http.StatusUnauthorized || oldCalls != 0 {
		t.Fatalf("previous identity remained accepted after finalize: status=%d calls=%d", oldResult.Code, oldCalls)
	}

	newCalls := 0
	newHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		newCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	newRequest := newDeviceCRLRequest(deviceID, candidate, true)
	newResult := httptest.NewRecorder()
	newHandler.ServeHTTP(newResult, newRequest)
	if newResult.Code != http.StatusNoContent || newCalls != 1 {
		t.Fatalf("replacement identity not accepted after finalize: status=%d calls=%d", newResult.Code, newCalls)
	}

	retry := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.finalizeDeviceCertificateRotation),
		deviceID, "finalize", staged.RotationID, "", candidate)
	if retry.Code != http.StatusOK || !strings.Contains(retry.Body.String(), "\"idempotent\":true") {
		t.Fatalf("idempotent finalize status=%d body=%s", retry.Code, retry.Body.String())
	}
}

func TestDeviceCertificateRotationRejectsPreviousIdentityAfterOverlapDeadline(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_rotation_expired_overlap"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	activation := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate)
	if activation.Code != http.StatusOK {
		t.Fatalf("activation status=%d body=%s", activation.Code, activation.Body.String())
	}
	server.testNow = func() time.Time { return now.Add(endpointDeviceCertificateRotationOverlap + time.Second) }

	oldCalls := 0
	oldHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		oldCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	oldRequest := newDeviceCRLRequest(deviceID, active, true)
	oldResult := httptest.NewRecorder()
	oldHandler.ServeHTTP(oldResult, oldRequest)
	if oldResult.Code != http.StatusUnauthorized || oldCalls != 0 {
		t.Fatalf("previous identity remained accepted beyond overlap: status=%d calls=%d", oldResult.Code, oldCalls)
	}

	newCalls := 0
	newHandler := server.deviceCertificateRotationPeerAuth(func(w http.ResponseWriter, _ *http.Request) {
		newCalls++
		w.WriteHeader(http.StatusNoContent)
	})
	newRequest := newDeviceCRLRequest(deviceID, candidate, true)
	newResult := httptest.NewRecorder()
	newHandler.ServeHTTP(newResult, newRequest)
	if newResult.Code != http.StatusNoContent || newCalls != 1 {
		t.Fatalf("replacement identity not accepted after overlap deadline: status=%d calls=%d", newResult.Code, newCalls)
	}
}
