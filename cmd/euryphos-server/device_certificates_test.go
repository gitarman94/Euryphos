package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func newDeviceCertificateTestServer(t *testing.T, deviceID, status, deviceToken string, issuer deviceCertificateIssuer) (*Server, func()) {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "device-certificates.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := migrate(ctx, db); err != nil {
		cancel()
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO devices(id,hostname,status,token_hash) VALUES(?,?,?,?)", deviceID, "test-endpoint", status, hash(deviceToken)); err != nil {
		cancel()
		db.Close()
		t.Fatal(err)
	}
	cancel()
	return &Server{db: db, testAdminToken: "test-admin", deviceCertificateIssuer: issuer}, func() { _ = db.Close() }
}

func newDeviceCSRTestIssuer(t *testing.T, now time.Time) (deviceCertificateIssuer, func(deviceID string) []byte) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(append(append([]byte(nil), intermediate...), root.CertificatePEM...), intermediateRequest.PrivateKeyPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	issuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, csrPEM, identity, issuedAt)
		if err != nil {
			return nil, err
		}
		chain := append(append([]byte(nil), leafPEM...), intermediatePEM...)
		return chain, nil
	}
	newCSR := func(deviceID string) []byte {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		request, err := pki.GenerateServiceCSR(identity)
		if err != nil {
			t.Fatal(err)
		}
		return request.CSRPEM
	}
	return issuer, newCSR
}

func sendDeviceCSRRequest(t *testing.T, handler http.Handler, deviceID, token string, csrPEM []byte) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"csr_pem": string(csrPEM)})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+deviceID+"/identity/certificate", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestDeviceCertificateIssuanceIsApprovalGatedAndIdempotent(t *testing.T) {
	now := time.Now().UTC()
	issuer, newCSR := newDeviceCSRTestIssuer(t, now)
	issuerCalls := 0
	countingIssuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		return issuer(deviceID, csrPEM, issuedAt)
	}
	server, cleanup := newDeviceCertificateTestServer(t, "device_123", "approved", "device-token", countingIssuer)
	defer cleanup()
	handler := apiRoutes(server)
	csr := newCSR("device_123")

	first := sendDeviceCSRRequest(t, handler, "device_123", "device-token", csr)
	if first.Code != http.StatusCreated {
		t.Fatalf("first certificate request status = %d, body=%s", first.Code, first.Body.String())
	}
	var firstResponse map[string]any
	if err := json.Unmarshal(first.Body.Bytes(), &firstResponse); err != nil {
		t.Fatal(err)
	}
	chain, ok := firstResponse["certificate_chain_pem"].(string)
	if !ok || chain == "" {
		t.Fatal("response did not return an issued public certificate chain")
	}
	if firstResponse["idempotent"] != false {
		t.Fatalf("first issuance should not be marked idempotent: %#v", firstResponse["idempotent"])
	}
	if issuerCalls != 1 {
		t.Fatalf("issuer called %d times, want 1", issuerCalls)
	}

	second := sendDeviceCSRRequest(t, handler, "device_123", "device-token", csr)
	if second.Code != http.StatusOK {
		t.Fatalf("idempotent retry status = %d, body=%s", second.Code, second.Body.String())
	}
	var secondResponse map[string]any
	if err := json.Unmarshal(second.Body.Bytes(), &secondResponse); err != nil {
		t.Fatal(err)
	}
	if secondResponse["idempotent"] != true || secondResponse["certificate_chain_pem"] != chain {
		t.Fatal("retry did not return the original certificate chain")
	}
	if issuerCalls != 1 {
		t.Fatalf("idempotent retry called signer again: calls=%d", issuerCalls)
	}

	changedCSR := newCSR("device_123")
	changed := sendDeviceCSRRequest(t, handler, "device_123", "device-token", changedCSR)
	if changed.Code != http.StatusConflict {
		t.Fatalf("replacement CSR status = %d, want conflict; body=%s", changed.Code, changed.Body.String())
	}
	if issuerCalls != 1 {
		t.Fatal("replacement CSR should not reach the issuer before the rotation milestone")
	}

	pastExpiry := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?", pastExpiry, "device_123"); err != nil {
		t.Fatal(err)
	}
	expiredRetry := sendDeviceCSRRequest(t, handler, "device_123", "device-token", csr)
	if expiredRetry.Code != http.StatusConflict || !strings.Contains(expiredRetry.Body.String(), "device_certificate_expired_rotation_required") {
		t.Fatalf("expired exact retry should require rotation: status=%d body=%s", expiredRetry.Code, expiredRetry.Body.String())
	}
	statusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/devices/device_123/identity/certificate", nil)
	statusRequest.Header.Set("Authorization", "Bearer test-admin")
	statusResult := httptest.NewRecorder()
	handler.ServeHTTP(statusResult, statusRequest)
	if statusResult.Code != http.StatusOK || !strings.Contains(statusResult.Body.String(), `"status":"expired"`) {
		t.Fatalf("certificate status at expired boundary = %d, body=%s", statusResult.Code, statusResult.Body.String())
	}

	var storedHash, storedFingerprint, storedSerial string
	if err := server.db.QueryRow("SELECT csr_sha256,fingerprint_sha256,serial_number FROM device_certificate_identities WHERE device_id=?", "device_123").Scan(&storedHash, &storedFingerprint, &storedSerial); err != nil {
		t.Fatal(err)
	}
	if storedHash == "" || storedFingerprint == "" || storedSerial == "" {
		t.Fatal("certificate metadata was not persisted")
	}
}

func TestDeviceCertificateIssuanceRejectsPendingWrongIdentityAndRevokesStatus(t *testing.T) {
	now := time.Now().UTC()
	issuer, newCSR := newDeviceCSRTestIssuer(t, now)
	issuerCalls := 0
	countingIssuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		return issuer(deviceID, csrPEM, issuedAt)
	}
	server, cleanup := newDeviceCertificateTestServer(t, "device_123", "pending", "device-token", countingIssuer)
	defer cleanup()
	handler := apiRoutes(server)

	pending := sendDeviceCSRRequest(t, handler, "device_123", "device-token", newCSR("device_123"))
	if pending.Code != http.StatusUnauthorized {
		t.Fatalf("pending device certificate request status = %d, want unauthorized", pending.Code)
	}
	if issuerCalls != 0 {
		t.Fatal("pending device reached the certificate issuer")
	}

	if _, err := server.db.Exec("UPDATE devices SET status='approved' WHERE id=?", "device_123"); err != nil {
		t.Fatal(err)
	}
	wrongIdentity := sendDeviceCSRRequest(t, handler, "device_123", "device-token", newCSR("different_device"))
	if wrongIdentity.Code != http.StatusBadRequest {
		t.Fatalf("CSR with a different device identity status = %d, want bad request; body=%s", wrongIdentity.Code, wrongIdentity.Body.String())
	}
	if issuerCalls != 0 {
		t.Fatal("CSR with a mismatched device identity reached the signing function")
	}

	validCSR := newCSR("device_123")
	issued := sendDeviceCSRRequest(t, handler, "device_123", "device-token", validCSR)
	if issued.Code != http.StatusCreated {
		t.Fatalf("valid approved device CSR status = %d, body=%s", issued.Code, issued.Body.String())
	}
	adminRevoke := httptest.NewRequest(http.MethodPost, "/api/v1/devices/device_123/revoke", nil)
	adminRevoke.Header.Set("Authorization", "Bearer test-admin")
	revokeResult := httptest.NewRecorder()
	handler.ServeHTTP(revokeResult, adminRevoke)
	if revokeResult.Code != http.StatusOK {
		t.Fatalf("device revoke status = %d, body=%s", revokeResult.Code, revokeResult.Body.String())
	}
	var revokedAt sql.NullString
	if err := server.db.QueryRow("SELECT revoked_at FROM device_certificate_identities WHERE device_id=?", "device_123").Scan(&revokedAt); err != nil {
		t.Fatal(err)
	}
	if !revokedAt.Valid || revokedAt.String == "" {
		t.Fatal("device revocation did not mark its issued certificate revoked")
	}

	statusRequest := httptest.NewRequest(http.MethodGet, "/api/v1/devices/device_123/identity/certificate", nil)
	statusRequest.Header.Set("Authorization", "Bearer test-admin")
	statusResult := httptest.NewRecorder()
	handler.ServeHTTP(statusResult, statusRequest)
	if statusResult.Code != http.StatusOK || !strings.Contains(statusResult.Body.String(), `"status":"revoked"`) {
		t.Fatalf("certificate status after revoke = %d, body=%s", statusResult.Code, statusResult.Body.String())
	}
}

func TestDeviceCertificateCSRRequiresDeviceCredential(t *testing.T) {
	issuer, newCSR := newDeviceCSRTestIssuer(t, time.Now().UTC())
	server, cleanup := newDeviceCertificateTestServer(t, "device_123", "approved", "device-token", issuer)
	defer cleanup()
	result := sendDeviceCSRRequest(t, apiRoutes(server), "device_123", "wrong-token", newCSR("device_123"))
	if result.Code != http.StatusUnauthorized {
		t.Fatalf("invalid bearer credential status = %d, body=%s", result.Code, result.Body.String())
	}
}
