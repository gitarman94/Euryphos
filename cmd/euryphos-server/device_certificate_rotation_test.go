package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"crypto/x509/pkix"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type deviceCertificateRenewalResponse struct {
	Status                    string `json:"status"`
	DeviceID                  string `json:"device_id"`
	RotationID                string `json:"rotation_id"`
	CertificateChainPEM       string `json:"certificate_chain_pem"`
	FingerprintSHA256         string `json:"fingerprint_sha256"`
	SerialNumber              string `json:"serial_number"`
	PreviousFingerprintSHA256 string `json:"previous_fingerprint_sha256"`
	ExpiresAt                 string `json:"expires_at"`
	Idempotent                bool   `json:"idempotent"`
}

func sendDeviceCertificateRenewalRequest(t *testing.T, handler http.Handler, deviceID string, cert deviceMTLSTestPKI, csrPEM []byte, withTLS bool) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"csr_pem": string(csrPEM)})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/devices/"+deviceID+"/identity/certificate/renewal", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("id", deviceID)
	if withTLS {
		request.TLS = &tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
			VerifiedChains:   [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func newEndpointRenewalCSR(t *testing.T, deviceID string) []byte {
	t.Helper()
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	return request.CSRPEM
}


func newEndpointRenewalCSRWithKey(t *testing.T, deviceID string, privateKeyPEM []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(privateKeyPEM)
	if block == nil { t.Fatal("active device private key PEM is invalid") }
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil { t.Fatal(err) }
	privateKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok { t.Fatalf("active private key type=%T, want ECDSA", parsed) }
	uri, err := url.Parse("urn:euryphos:device:" + deviceID)
	if err != nil { t.Fatal(err) }
	template := &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "Euryphos agent " + string(pki.PurposeEndpointDevice)},
		URIs: []*url.URL{uri},
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, template, privateKey)
	if err != nil { t.Fatal(err) }
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
}


func TestDeviceCertificateRenewalRejectsMismatchedStoredActiveChain(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_bad_active_chain"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(10*24*time.Hour).Format(time.RFC3339Nano), deviceID); err != nil { t.Fatal(err) }

	otherCSR := newEndpointRenewalCSR(t, deviceID)
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	otherLeaf, err := pki.IssueServiceCertificate(cert.issuerPEM, cert.intermediateKey, otherCSR, identity, now)
	if err != nil { t.Fatal(err) }
	otherChain := append(append([]byte(nil), otherLeaf...), cert.issuerPEM...)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET certificate_chain_pem=? WHERE device_id=?",
		string(otherChain), deviceID); err != nil { t.Fatal(err) }

	response := sendDeviceCertificateRenewalRequest(t, http.HandlerFunc(server.stageDeviceCertificateRenewal),
		deviceID, cert, newEndpointRenewalCSR(t, deviceID), true)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "stored_device_certificate_invalid") {
		t.Fatalf("mismatched stored chain status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestDeviceCertificateRenewalRejectsIssuerCertificateWithWrongPublicKey(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_issuer_key_mismatch"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(10*24*time.Hour).Format(time.RFC3339Nano), deviceID); err != nil { t.Fatal(err) }

	wrongCSR := newEndpointRenewalCSR(t, deviceID)
	issuerCalls := 0
	server.deviceCertificateIssuer = func(requestDeviceID string, _ []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leaf, err := pki.IssueServiceCertificate(cert.issuerPEM, cert.intermediateKey, wrongCSR, identity, issuedAt)
		if err != nil { return nil, err }
		return append(append([]byte(nil), leaf...), cert.issuerPEM...), nil
	}
	response := sendDeviceCertificateRenewalRequest(t, http.HandlerFunc(server.stageDeviceCertificateRenewal),
		deviceID, cert, newEndpointRenewalCSR(t, deviceID), true)
	if response.Code != http.StatusInternalServerError || !strings.Contains(response.Body.String(), "issued_device_certificate_key_mismatch") {
		t.Fatalf("issuer key mismatch status=%d body=%s", response.Code, response.Body.String())
	}
	if issuerCalls != 1 { t.Fatalf("issuer calls=%d, want 1", issuerCalls) }
	var staged int
	if err := server.db.QueryRow("SELECT COUNT(*) FROM device_certificate_rotations WHERE device_id=?", deviceID).Scan(&staged); err != nil { t.Fatal(err) }
	if staged != 0 { t.Fatalf("mismatched issuer key created %d staged rotations", staged) }
}

func TestDeviceCertificateRenewalRejectsReusedActiveKey(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_reused_key"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(10*24*time.Hour).Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	issuerCalls := 0
	server.deviceCertificateIssuer = func(string, []byte, time.Time) ([]byte, error) {
		issuerCalls++
		return nil, nil
	}
	reusedCSR := newEndpointRenewalCSRWithKey(t, deviceID, cert.leafKeyPEM)
	response := sendDeviceCertificateRenewalRequest(t, http.HandlerFunc(server.stageDeviceCertificateRenewal),
		deviceID, cert, reusedCSR, true)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "device_certificate_renewal_key_not_rotated") {
		t.Fatalf("reused active key status=%d body=%s", response.Code, response.Body.String())
	}
	if issuerCalls != 0 {
		t.Fatalf("reused active key reached issuer %d times", issuerCalls)
	}
	var staged int
	if err := server.db.QueryRow("SELECT COUNT(*) FROM device_certificate_rotations WHERE device_id=?", deviceID).Scan(&staged); err != nil {
		t.Fatal(err)
	}
	if staged != 0 { t.Fatalf("reused key created %d staged rotations", staged) }
}

func TestDeviceCertificateRenewalStagesAndRetriesIdempotently(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_123"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	// The shared PKI fixture issues 90-day service leaves. Move the persisted active
	// expiry inside the default 90-day endpoint renewal window and call the handler
	// directly here; the separate mTLS test verifies route authentication.
	activeExpiry := now.Add(10 * 24 * time.Hour)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		activeExpiry.Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}

	issuerCalls := 0
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificate(cert.issuerPEM, cert.intermediateKey, csrPEM, identity, issuedAt)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), cert.issuerPEM...), nil
	}

	csrPEM := newEndpointRenewalCSR(t, deviceID)
	handler := http.HandlerFunc(server.stageDeviceCertificateRenewal)
	first := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, true)
	if first.Code != http.StatusCreated {
		t.Fatalf("first renewal status=%d body=%s", first.Code, first.Body.String())
	}
	var firstResponse deviceCertificateRenewalResponse
	if err := json.Unmarshal(first.Body.Bytes(), &firstResponse); err != nil {
		t.Fatal(err)
	}
	if firstResponse.Status != "staged" || firstResponse.DeviceID != deviceID ||
		firstResponse.RotationID == "" || firstResponse.CertificateChainPEM == "" ||
		firstResponse.FingerprintSHA256 == "" || firstResponse.SerialNumber == "" ||
		firstResponse.PreviousFingerprintSHA256 != certFingerprint(cert.leaf) || firstResponse.Idempotent {
		t.Fatalf("first staged renewal response is incomplete or inconsistent: %#v", firstResponse)
	}
	stagedExpiry, err := time.Parse(time.RFC3339Nano, firstResponse.ExpiresAt)
	if err != nil || !stagedExpiry.After(activeExpiry) {
		t.Fatalf("staged certificate must outlive active certificate metadata: staged=%q active=%s err=%v",
			firstResponse.ExpiresAt, activeExpiry.Format(time.RFC3339Nano), err)
	}
	if issuerCalls != 1 {
		t.Fatalf("renewal issuer called %d times, want 1", issuerCalls)
	}

	second := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, true)
	if second.Code != http.StatusOK {
		t.Fatalf("idempotent renewal retry status=%d body=%s", second.Code, second.Body.String())
	}
	var secondResponse deviceCertificateRenewalResponse
	if err := json.Unmarshal(second.Body.Bytes(), &secondResponse); err != nil {
		t.Fatal(err)
	}
	if !secondResponse.Idempotent || secondResponse.RotationID != firstResponse.RotationID ||
		secondResponse.CertificateChainPEM != firstResponse.CertificateChainPEM {
		t.Fatalf("idempotent retry did not return the existing staged certificate: %#v", secondResponse)
	}
	if issuerCalls != 1 {
		t.Fatalf("idempotent retry called issuer again: calls=%d", issuerCalls)
	}

	differentCSR := newEndpointRenewalCSR(t, deviceID)
	conflict := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, differentCSR, true)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("different CSR with an existing staged rotation status=%d body=%s", conflict.Code, conflict.Body.String())
	}
	if issuerCalls != 1 {
		t.Fatalf("second staged CSR reached issuer: calls=%d", issuerCalls)
	}

	var stagedCount int
	if err := server.db.QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM device_certificate_rotations WHERE device_id=? AND status='staged'", deviceID).Scan(&stagedCount); err != nil {
		t.Fatal(err)
	}
	if stagedCount != 1 {
		t.Fatalf("staged rotation count=%d, want 1", stagedCount)
	}
}

func TestDeviceCertificateRenewalRequiresDefaultNinetyDayWindow(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_window"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	csrPEM := newEndpointRenewalCSR(t, deviceID)

	// Invoke the handler directly to isolate its renewal-window policy from
	// the mTLS middleware, which correctly rejects metadata that does not
	// match the currently presented leaf certificate.
	requestBody, err := json.Marshal(map[string]string{"csr_pem": string(csrPEM)})
	if err != nil {
		t.Fatal(err)
	}
	makeRequest := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost,
			"/api/v1/devices/"+deviceID+"/identity/certificate/renewal", strings.NewReader(string(requestBody)))
		request.Header.Set("Content-Type", "application/json")
		request.SetPathValue("id", deviceID)
		request.TLS = &tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
			VerifiedChains: [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
		}
		recorder := httptest.NewRecorder()
		server.stageDeviceCertificateRenewal(recorder, request)
		return recorder
	}

	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(deviceCertificateRenewalWindow+time.Hour).Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	notDue := makeRequest()
	if notDue.Code != http.StatusConflict || !strings.Contains(notDue.Body.String(), "device_certificate_renewal_not_due") {
		t.Fatalf("renewal outside the 90-day window status=%d body=%s", notDue.Code, notDue.Body.String())
	}

	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(-time.Minute).Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	expired := makeRequest()
	if expired.Code != http.StatusConflict || !strings.Contains(expired.Body.String(), "current_device_certificate_expired") {
		t.Fatalf("expired current certificate renewal status=%d body=%s", expired.Code, expired.Body.String())
	}
}

func TestDeviceCertificateRenewalWindowUsesCustomerSetting(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_configured_window"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	ctx := context.Background()
	config, err := NewConfigManager(ctx, server.db)
	if err != nil { t.Fatal(err) }
	server.config = config
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(60*24*time.Hour).Format(time.RFC3339Nano), deviceID); err != nil { t.Fatal(err) }
	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificateWithLifetime(
			cert.issuerPEM, cert.intermediateKey, csrPEM, identity, issuedAt, 365*24*time.Hour,
		)
		if err != nil { return nil, err }
		return append(append([]byte(nil), leafPEM...), cert.issuerPEM...), nil
	}
	csrPEM := newEndpointRenewalCSR(t, deviceID)
	handler := http.HandlerFunc(server.stageDeviceCertificateRenewal)

	if _, err := config.Set(ctx, "pki.endpoint_certificate_renewal_window_days", 30, "test-admin"); err != nil { t.Fatal(err) }
	notDue := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, true)
	if notDue.Code != http.StatusConflict || !strings.Contains(notDue.Body.String(), "device_certificate_renewal_not_due") {
		t.Fatalf("60-day expiry must be outside configured 30-day window: status=%d body=%s", notDue.Code, notDue.Body.String())
	}

	if _, err := config.Set(ctx, "pki.endpoint_certificate_renewal_window_days", 90, "test-admin"); err != nil { t.Fatal(err) }
	due := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, true)
	if due.Code != http.StatusCreated {
		t.Fatalf("60-day expiry must be inside configured 90-day window: status=%d body=%s", due.Code, due.Body.String())
	}
}

func TestDeviceCertificateRenewalRequiresMTLS(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_renewal_mtls_only"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

	server.deviceCertificateIssuer = func(requestDeviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: requestDeviceID}
		leafPEM, err := pki.IssueServiceCertificateWithLifetime(
			cert.issuerPEM, cert.intermediateKey, csrPEM, identity, issuedAt, 365*24*time.Hour,
		)
		if err != nil { return nil, err }
		return append(append([]byte(nil), leafPEM...), cert.issuerPEM...), nil
	}
	handler := deviceMTLSRoutes(server)
	csrPEM := newEndpointRenewalCSR(t, deviceID)
	response := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, false)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("bearer/unauthenticated renewal request status=%d body=%s", response.Code, response.Body.String())
	}

	valid := sendDeviceCertificateRenewalRequest(t, handler, deviceID, cert, csrPEM, true)
	if valid.Code != http.StatusCreated {
		t.Fatalf("valid device certificate did not reach the renewal handler: status=%d body=%s", valid.Code, valid.Body.String())
	}
}

func certFingerprint(certificate *x509.Certificate) string {
	digest := sha256.Sum256(certificate.Raw)
	return strings.ToUpper(hex.EncodeToString(digest[:]))
}
