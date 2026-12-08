package main

import (
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestInstructionSigningKeyRegistryLifecycleAndAudit(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "registry-test-device", "approved", "device-token", nil)
	defer cleanup()
	server.testAdminToken = "test-admin"
	handler := apiRoutes(server)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/v1/security/instruction-signing-keys", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized registry read status=%d, want 401", unauthorized.Code)
	}

	firstKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	firstRegistration := instructionSigningRegistrationForTest(t, "server-key-2026-01", firstKey.PublicKey().Bytes())
	firstResponse := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", firstRegistration)
	if firstResponse.Code != http.StatusCreated {
		t.Fatalf("register first key status=%d body=%s", firstResponse.Code, firstResponse.Body.String())
	}
	if status := decodeInstructionSigningResponseStatus(t, firstResponse); status != "registered" {
		t.Fatalf("initial key registration status=%q, want registered", status)
	}

	duplicate := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", firstRegistration)
	if duplicate.Code != http.StatusOK || decodeInstructionSigningResponseStatus(t, duplicate) != "already_registered" {
		t.Fatalf("idempotent registration status=%d body=%s", duplicate.Code, duplicate.Body.String())
	}

	conflictingKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	conflictingRegistration := instructionSigningRegistrationForTest(t, "server-key-2026-01", conflictingKey.PublicKey().Bytes())
	conflict := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", conflictingRegistration)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("same key ID with different key status=%d body=%s", conflict.Code, conflict.Body.String())
	}

	fingerprintConflict := strings.Replace(firstRegistration, "server-key-2026-01", "server-key-alias", 1)
	aliasResponse := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", fingerprintConflict)
	if aliasResponse.Code != http.StatusConflict {
		t.Fatalf("same public key under second key ID status=%d body=%s", aliasResponse.Code, aliasResponse.Body.String())
	}

	firstActivate := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/server-key-2026-01/activate", "{}")
	if firstActivate.Code != http.StatusOK || decodeInstructionSigningResponseStatus(t, firstActivate) != "active" {
		t.Fatalf("first activation status=%d body=%s", firstActivate.Code, firstActivate.Body.String())
	}

	secondKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	secondRegistration := instructionSigningRegistrationForTest(t, "server-key-2026-02", secondKey.PublicKey().Bytes())
	secondResponse := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", secondRegistration)
	if secondResponse.Code != http.StatusCreated {
		t.Fatalf("register second key status=%d body=%s", secondResponse.Code, secondResponse.Body.String())
	}
	secondActivate := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/server-key-2026-02/activate", "{}")
	if secondActivate.Code != http.StatusOK || decodeInstructionSigningResponseStatus(t, secondActivate) != "active" {
		t.Fatalf("second activation status=%d body=%s", secondActivate.Code, secondActivate.Body.String())
	}

	var firstStatus, secondStatus string
	if err := server.db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id=?", "server-key-2026-01").Scan(&firstStatus); err != nil {
		t.Fatal(err)
	}
	if err := server.db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id=?", "server-key-2026-02").Scan(&secondStatus); err != nil {
		t.Fatal(err)
	}
	if firstStatus != "retiring" || secondStatus != "active" {
		t.Fatalf("rotation states first=%q second=%q, want retiring/active", firstStatus, secondStatus)
	}

	revokeBody := `{"reason":"scheduled key retirement complete"}`
	revoke := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/server-key-2026-01/revoke", revokeBody)
	if revoke.Code != http.StatusOK || decodeInstructionSigningResponseStatus(t, revoke) != "revoked" {
		t.Fatalf("revoke status=%d body=%s", revoke.Code, revoke.Body.String())
	}
	reactivate := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/server-key-2026-01/activate", "{}")
	if reactivate.Code != http.StatusConflict {
		t.Fatalf("revoked key reactivation status=%d body=%s", reactivate.Code, reactivate.Body.String())
	}

	list := performInstructionSigningAdminRequest(t, handler, http.MethodGet,
		"/api/v1/security/instruction-signing-keys", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"key_id":"server-key-2026-01"`) ||
		!strings.Contains(list.Body.String(), `"status":"revoked"`) {
		t.Fatalf("admin registry list did not expose the lifecycle history: %d %s", list.Code, list.Body.String())
	}

	var registered, activated, revoked int
	for _, check := range []struct {
		event string
		target *int
	}{
		{"security.instruction_signing_key.registered", &registered},
		{"security.instruction_signing_key.activated", &activated},
		{"security.instruction_signing_key.revoked", &revoked},
	} {
		if err := server.db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type=?", check.event).Scan(check.target); err != nil {
			t.Fatal(err)
		}
	}
	if registered != 2 || activated != 2 || revoked != 1 {
		t.Fatalf("audit counts registered=%d activated=%d revoked=%d; duplicate operations must not create extra events", registered, activated, revoked)
	}
}

func TestInstructionSigningKeyRegistryRejectsMalformedPublicMaterial(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "registry-invalid-device", "approved", "device-token", nil)
	defer cleanup()
	handler := apiRoutes(server)
	invalidBodies := []string{
		`{"key_id":"x","algorithm":"ML-DSA-65","public_key_base64":"AA==","fingerprint_sha256":"00"}`,
		`{"key_id":"../escape","algorithm":"ML-DSA-87","public_key_base64":"AA==","fingerprint_sha256":"00"}`,
		`{"key_id":"good-id","algorithm":"ML-DSA-87","public_key_base64":"AA==","fingerprint_sha256":"00"}`,
		`{"key_id":"good-id","algorithm":"ML-DSA-87","public_key_base64":"AA==","fingerprint_sha256":"00","unknown":true}`,
		`{"key_id":"good-id","algorithm":"ML-DSA-87","public_key_base64":"AA==","fingerprint_sha256":"00"} {}`,
	}
	for i, body := range invalidBodies {
		result := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
			"/api/v1/security/instruction-signing-keys", body)
		if result.Code != http.StatusBadRequest {
			t.Errorf("invalid registration %d returned %d body=%s", i, result.Code, result.Body.String())
		}
	}
}

func TestDeviceInstructionSigningKeysAreOnlyExposedOverAuthenticatedMTLS(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_signer_trust"
	certificate := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-device-token", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, certificate, now)

	active, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	retiring, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	pending, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	insertTrustedKeyForTest(t, server, "active-key", active.PublicKey().Bytes(), "active", now)
	insertTrustedKeyForTest(t, server, "retiring-key", retiring.PublicKey().Bytes(), "retiring", now.Add(-time.Hour))
	insertTrustedKeyForTest(t, server, "pending-key", pending.PublicKey().Bytes(), "pending", now)
	insertTrustedKeyForTest(t, server, "revoked-key", revoked.PublicKey().Bytes(), "revoked", now)

	path := "/api/v1/devices/" + deviceID + "/instruction-signing-keys"
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{certificate.leaf, certificate.issuer, certificate.root},
		VerifiedChains: [][]*x509.Certificate{{certificate.leaf, certificate.issuer, certificate.root}},
	}
	result := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(result, request)
	if result.Code != http.StatusOK {
		t.Fatalf("verified device mTLS trust request status=%d body=%s", result.Code, result.Body.String())
	}
	var responseData deviceInstructionSigningKeysResponse
	if err := json.Unmarshal(result.Body.Bytes(), &responseData); err != nil {
		t.Fatalf("decode trust response: %v", err)
	}
	if responseData.ProtocolVersion != 1 || responseData.DeviceID != deviceID || len(responseData.Keys) != 2 {
		t.Fatalf("unexpected device trust response: %+v", responseData)
	}
	if responseData.Keys[0].KeyID != "active-key" || responseData.Keys[0].Status != "active" ||
		responseData.Keys[1].KeyID != "retiring-key" || responseData.Keys[1].Status != "retiring" {
		t.Fatalf("trust response did not return active then retiring keys: %+v", responseData.Keys)
	}

	bearerOnly := httptest.NewRequest(http.MethodGet, path, nil)
	bearerOnly.Header.Set("Authorization", "Bearer legacy-device-token")
	bearerOnlyResult := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(bearerOnlyResult, bearerOnly)
	if bearerOnlyResult.Code != http.StatusUnauthorized {
		t.Fatalf("bearer-only request returned %d, want 401", bearerOnlyResult.Code)
	}
	legacyRoute := httptest.NewRecorder()
	apiRoutes(server).ServeHTTP(legacyRoute, httptest.NewRequest(http.MethodGet, path, nil))
	if legacyRoute.Code != http.StatusNotFound {
		t.Fatalf("trust endpoint leaked onto legacy bearer API: status=%d body=%s", legacyRoute.Code, legacyRoute.Body.String())
	}
}

func instructionSigningRegistrationForTest(t *testing.T, keyID string, publicKey []byte) string {
	t.Helper()
	fingerprint := sha256.Sum256(publicKey)
	payload, err := json.Marshal(registerInstructionSigningKeyRequest{
		KeyID: keyID, Algorithm: instructionSigningKeyAlgorithm,
		PublicKeyBase64: base64.StdEncoding.EncodeToString(publicKey),
		FingerprintSHA256: hex.EncodeToString(fingerprint[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(payload)
}

func performInstructionSigningAdminRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer test-admin")
	request.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	return result
}

func decodeInstructionSigningResponseStatus(t *testing.T, result *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	status, _ := body["status"].(string)
	return status
}

func insertTrustedKeyForTest(t *testing.T, server *Server, keyID string, publicKey []byte, status string, timestamp time.Time) {
	t.Helper()
	fingerprint := sha256.Sum256(publicKey)
	_, err := server.db.ExecContext(context.Background(), `INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
	) VALUES(?,?,?,?,?,?,?)`,
		keyID, instructionSigningKeyAlgorithm, publicKey, hex.EncodeToString(fingerprint[:]), status,
		timestamp.Format(time.RFC3339Nano), timestamp.Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
}

func TestInstructionSigningKeyActivationEnforcesAgentTrustBundleLimit(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "registry-cap-device", "approved", "device-token", nil)
	defer cleanup()
	handler := apiRoutes(server)

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i := 0; i < maxInstructionSigningTrustKeys; i++ {
		keyID := "retiring-key-" + strconv.Itoa(i)
		publicKey := make([]byte, 2592)
		publicKey[0] = byte(i + 1)
		fingerprintBytes := make([]byte, sha256.Size)
		fingerprintBytes[0] = byte(i + 1)
		fingerprintBytes[1] = byte(i >> 8)
		fingerprint := hex.EncodeToString(fingerprintBytes)
		if _, err := server.db.Exec(`INSERT INTO instruction_signing_keys(
			key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
		) VALUES(?, 'ML-DSA-87', ?, ?, 'retiring', ?, ?)`, keyID, publicKey, fingerprint, now, now); err != nil {
			t.Fatal(err)
		}
	}

	// Reactivating an existing retiring key keeps the set size unchanged and
	// remains permitted at the limit.
	reactivate := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/retiring-key-0/activate", "{}")
	if reactivate.Code != http.StatusOK || decodeInstructionSigningResponseStatus(t, reactivate) != "active" {
		t.Fatalf("reactivating an existing retiring key at the limit status=%d body=%s", reactivate.Code, reactivate.Body.String())
	}

	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	registration := instructionSigningRegistrationForTest(t, "pending-new-key", privateKey.PublicKey().Bytes())
	registered := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys", registration)
	if registered.Code != http.StatusCreated {
		t.Fatalf("register additional pending key status=%d body=%s", registered.Code, registered.Body.String())
	}

	activation := performInstructionSigningAdminRequest(t, handler, http.MethodPost,
		"/api/v1/security/instruction-signing-keys/pending-new-key/activate", "{}")
	if activation.Code != http.StatusConflict ||
		!strings.Contains(activation.Body.String(), "instruction_signing_trust_set_full") {
		t.Fatalf("activation above the Agent bundle limit status=%d body=%s", activation.Code, activation.Body.String())
	}
	var status string
	if err := server.db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id='pending-new-key'").Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("overflow activation changed pending key status to %q", status)
	}
}


func TestDeviceInstructionSigningKeysFailClosedForOversizedLegacyTrustSet(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "registry-oversized-device"
	certificate := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "device-token", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, certificate, now)

	for i := 0; i < maxInstructionSigningTrustKeys+1; i++ {
		publicKey := make([]byte, 2592)
		publicKey[0] = byte(i + 1)
		publicKey[1] = byte((i + 1) >> 8)
		insertTrustedKeyForTest(t, server, "legacy-key-"+strconv.Itoa(i), publicKey, "retiring", now)
	}

	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/instruction-signing-keys", nil)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{certificate.leaf, certificate.issuer, certificate.root},
		VerifiedChains: [][]*x509.Certificate{{certificate.leaf, certificate.issuer, certificate.root}},
	}
	result := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(result, request)
	if result.Code != http.StatusServiceUnavailable ||
		!strings.Contains(result.Body.String(), "instruction_signing_trust_set_full") {
		t.Fatalf("oversized legacy trust set response status=%d body=%s", result.Code, result.Body.String())
	}
}
