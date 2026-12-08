package main

import (
	"context"
	"crypto/mldsa"
	"math/big"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type deviceMTLSTestPKI struct {
	root *x509.Certificate
	issuer *x509.Certificate
	issuerPEM []byte
	intermediateKey []byte
	leaf *x509.Certificate
	leafKeyPEM []byte
	chainPEM []byte
	crlPEM []byte
}

func newDeviceMTLSTestPKI(t *testing.T, deviceID string, now time.Time) deviceMTLSTestPKI {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediatePEM, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	issuer, err := parseSingleCertificate(intermediatePEM)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	leaf, err := parseSingleCertificate(leafPEM)
	if err != nil { t.Fatal(err) }
	chainPEM := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	crlPEM, err := pki.CreateCertificateRevocationList(intermediatePEM, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	return deviceMTLSTestPKI{
		root: mustParseTestCertificate(t, root.CertificatePEM), issuer: issuer,
		issuerPEM: intermediatePEM, intermediateKey: intermediateRequest.PrivateKeyPEM,
		leaf: leaf, leafKeyPEM: request.PrivateKeyPEM, chainPEM: chainPEM, crlPEM: crlPEM,
	}
}

func mustParseTestCertificate(t *testing.T, data []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil { t.Fatal("test certificate PEM is invalid") }
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil { t.Fatal(err) }
	return cert
}

func addDeviceMTLSCertificateRecord(t *testing.T, server *Server, deviceID string, cert deviceMTLSTestPKI, now time.Time) {
	t.Helper()
	digest := sha256.Sum256(cert.leaf.Raw)
	fingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	serial := strings.ToUpper(cert.leaf.SerialNumber.Text(16))
	_, err := server.db.Exec(`INSERT INTO device_certificate_identities(
		device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at
	) VALUES(?,?,?,?,?,?,?)`,
		deviceID, "test-csr", string(cert.chainPEM), fingerprint, serial,
		cert.leaf.NotBefore.UTC().Format(time.RFC3339Nano), cert.leaf.NotAfter.UTC().Format(time.RFC3339Nano))
	if err != nil { t.Fatal(err) }
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return cert.issuerPEM, cert.crlPEM, nil
	}
}

func newDeviceMTLSRequest(deviceID string, cert deviceMTLSTestPKI, withCertificate bool) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+deviceID+"/heartbeat", strings.NewReader(`{}`))
	request.SetPathValue("id", deviceID)
	if withCertificate {
		request.TLS = &tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
			VerifiedChains: [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
		}
	}
	return request
}

func TestDeviceMTLSAuthRequiresVerifiedCertificateAndCanonicalRecord(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_123"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

	called := 0
	handler := server.deviceMTLSAuth(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusNoContent)
	})
	request := newDeviceMTLSRequest(deviceID, cert, true)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	if result.Code != http.StatusNoContent || called != 1 {
		t.Fatalf("valid device certificate status=%d calls=%d body=%s", result.Code, called, result.Body.String())
	}

	withoutTLS := httptest.NewRequest(http.MethodPost, "/api/v1/devices/"+deviceID+"/heartbeat", strings.NewReader(`{}`))
	withoutTLS.SetPathValue("id", deviceID)
	withoutTLS.Header.Set("Authorization", "Bearer legacy-bearer")
	noCertResult := httptest.NewRecorder()
	handler.ServeHTTP(noCertResult, withoutTLS)
	if noCertResult.Code != http.StatusUnauthorized || called != 1 {
		t.Fatalf("bearer-only request was accepted: status=%d calls=%d", noCertResult.Code, called)
	}

	mismatch := newDeviceMTLSRequest("different_device", cert, true)
	mismatchResult := httptest.NewRecorder()
	handler.ServeHTTP(mismatchResult, mismatch)
	if mismatchResult.Code != http.StatusUnauthorized || called != 1 {
		t.Fatalf("certificate/path identity mismatch was accepted: status=%d calls=%d", mismatchResult.Code, called)
	}
}

func TestDeviceMTLSAuthAllowsPendingButRejectsRevokedAndMergedRecords(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_states"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "pending", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	handler := server.deviceMTLSAuth(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	request := newDeviceMTLSRequest(deviceID, cert, true)

	pending := httptest.NewRecorder()
	handler.ServeHTTP(pending, request.Clone(context.Background()))
	if pending.Code != http.StatusNoContent { t.Fatalf("valid pending device status=%d", pending.Code) }

	if _, err := server.db.Exec("UPDATE devices SET status='approved' WHERE id=?", deviceID); err != nil { t.Fatal(err) }
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET revoked_at=? WHERE device_id=?", now.Format(time.RFC3339Nano), deviceID); err != nil { t.Fatal(err) }
	revoked := httptest.NewRecorder()
	handler.ServeHTTP(revoked, request.Clone(context.Background()))
	if revoked.Code != http.StatusUnauthorized { t.Fatalf("database-revoked certificate status=%d", revoked.Code) }

	if _, err := server.db.Exec("UPDATE device_certificate_identities SET revoked_at=NULL WHERE device_id=?", deviceID); err != nil { t.Fatal(err) }
	if _, err := server.db.Exec("UPDATE devices SET status='revoked' WHERE id=?", deviceID); err != nil { t.Fatal(err) }
	statusRevoked := httptest.NewRecorder()
	handler.ServeHTTP(statusRevoked, request.Clone(context.Background()))
	if statusRevoked.Code != http.StatusUnauthorized { t.Fatalf("revoked device status=%d", statusRevoked.Code) }

	if _, err := server.db.Exec("UPDATE devices SET status='approved', merged_into='canonical-device' WHERE id=?", deviceID); err != nil { t.Fatal(err) }
	merged := httptest.NewRecorder()
	handler.ServeHTTP(merged, request.Clone(context.Background()))
	if merged.Code != http.StatusUnauthorized { t.Fatalf("merged device certificate status=%d", merged.Code) }
}

func TestDeviceMTLSAuthChecksCurrentCRLAndIssuerBinding(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_crl"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	handler := server.deviceMTLSAuth(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	request := newDeviceMTLSRequest(deviceID, cert, true)

	revokedCRL, err := pki.CreateCertificateRevocationList(cert.issuerPEM, cert.intermediateKey,
		[]pki.RevokedCertificate{{SerialNumber: cert.leaf.SerialNumber, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}},
		big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) { return cert.issuerPEM, revokedCRL, nil }
	revoked := httptest.NewRecorder()
	handler.ServeHTTP(revoked, request)
	if revoked.Code != http.StatusUnauthorized { t.Fatalf("CRL-revoked certificate status=%d body=%s", revoked.Code, revoked.Body.String()) }

	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) { return []byte("wrong issuer"), cert.crlPEM, nil }
	wrongIssuer := httptest.NewRecorder()
	handler.ServeHTTP(wrongIssuer, request)
	if wrongIssuer.Code != http.StatusUnauthorized { t.Fatalf("wrong issuer material status=%d", wrongIssuer.Code) }
}

func TestDeviceMTLSCRLDistributionRequiresActiveDeviceAndReturnsOnlySignedPublicMaterial(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_crl_distribution"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

	handler := deviceMTLSRoutes(server)
	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/identity/revocation-list", nil)
	request.SetPathValue("id", deviceID)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
		VerifiedChains: [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
	}
	request.Header.Set("Authorization", "Bearer should-not-be-used")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("authenticated CRL distribution status=%d body=%s", response.Code, response.Body.String())
	}
	var got deviceCertificateRevocationListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode CRL distribution response: %v", err)
	}
	if got.ProtocolVersion != 1 || got.Status != "current" || got.Number != "1" ||
		got.RevokedCount != 0 || !got.NextUpdate.After(now) {
		t.Fatalf("CRL distribution metadata is incomplete or invalid: %+v", got)
	}
	if strings.TrimSpace(got.IssuerCertificatePEM) == "" || got.CRLPEM != string(cert.crlPEM) ||
		got.IssuerCertificatePEM != string(cert.issuerPEM) {
		t.Fatal("CRL distribution did not return the current public CRL and direct issuer")
	}
	if strings.Contains(response.Body.String(), "PRIVATE KEY") {
		t.Fatal("CRL distribution exposed private key material")
	}

	unauthenticated := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/identity/revocation-list", nil)
	unauthenticated.SetPathValue("id", deviceID)
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, unauthenticated)
	if denied.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated CRL distribution status=%d, want 401", denied.Code)
	}
}

func TestDeviceMTLSCRLDistributionFailsClosedForStaleOrMalformedCRL(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_crl_distribution_invalid"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)
	handler := deviceMTLSRoutes(server)
	request := newDeviceMTLSRequest(deviceID, cert, true)

	staleCRL, err := pki.CreateCertificateRevocationList(cert.issuerPEM, cert.intermediateKey, nil,
		big.NewInt(2), now.Add(-2*time.Minute), now.Add(-time.Minute))
	if err != nil { t.Fatal(err) }
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return cert.issuerPEM, staleCRL, nil
	}
	stale := httptest.NewRecorder()
	handler.ServeHTTP(stale, request.Clone(context.Background()))
	if stale.Code != http.StatusUnauthorized && stale.Code != http.StatusServiceUnavailable {
		t.Fatalf("stale CRL was not rejected: status=%d body=%s", stale.Code, stale.Body.String())
	}

	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return cert.issuerPEM, []byte("not a CRL"), nil
	}
	malformed := httptest.NewRecorder()
	handler.ServeHTTP(malformed, request.Clone(context.Background()))
	if malformed.Code != http.StatusUnauthorized && malformed.Code != http.StatusServiceUnavailable {
		t.Fatalf("malformed CRL was not rejected: status=%d body=%s", malformed.Code, malformed.Body.String())
	}
}

func TestDeviceMTLSRoutesExposeOnlyAgentOperations(t *testing.T) {
	server := &Server{db: nil}
	handler := deviceMTLSRoutes(server)
	for _, test := range []struct{ method, path string; want int }{
		{http.MethodPost, "/api/v1/enrollment", http.StatusNotFound},
		{http.MethodGet, "/api/v1/devices", http.StatusNotFound},
		{http.MethodGet, "/api/v1/devices/device-1/identity/revocation-list", http.StatusUnauthorized},
		{http.MethodGet, "/login", http.StatusNotFound},
		{http.MethodPost, "/api/v1/devices/device-1/revoke", http.StatusNotFound},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.want {
			t.Errorf("%s %s status=%d want=%d", test.method, test.path, response.Code, test.want)
		}
	}
}


func TestDeviceInstructionSigningTrustPublishesOnlyActiveAndRetiringKeys(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_signing_trust_endpoint"
	certificate := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, certificate, now)

	activeKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	retiringKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	revokedKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	insertDeliveryTestSigner(t, server.db, "endpoint-active", activeKey.PublicKey().Bytes(), "active")
	insertDeliveryTestSigner(t, server.db, "endpoint-retiring", retiringKey.PublicKey().Bytes(), "retiring")
	insertDeliveryTestSigner(t, server.db, "endpoint-revoked", revokedKey.PublicKey().Bytes(), "revoked")

	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/instruction-signing-keys", nil)
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{certificate.leaf, certificate.issuer, certificate.root},
		VerifiedChains: [][]*x509.Certificate{{certificate.leaf, certificate.issuer, certificate.root}},
	}
	handler := deviceMTLSRoutes(server)
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, request)
	if first.Code != http.StatusOK {
		t.Fatalf("authenticated signer trust request returned %d: %s", first.Code, first.Body.String())
	}
	var initial deviceInstructionSigningKeysResponse
	if err := json.Unmarshal(first.Body.Bytes(), &initial); err != nil {
		t.Fatalf("decode initial signer trust response: %v", err)
	}
	if initial.ProtocolVersion != 1 || initial.DeviceID != deviceID {
		t.Fatalf("unexpected signer trust response identity: %+v", initial)
	}
	if len(initial.Keys) != 2 || initial.Keys[0].KeyID != "endpoint-active" ||
		initial.Keys[0].Status != "active" || initial.Keys[1].KeyID != "endpoint-retiring" ||
		initial.Keys[1].Status != "retiring" {
		t.Fatalf("trust endpoint did not return only active/retiring keys in priority order: %+v", initial.Keys)
	}

	// The Server's revocation transition immediately removes the key from the
	// device-mTLS trust response. The Agent persists its own tombstone when it
	// observes this reduced set (covered by Agent PR #52).
	if _, err := server.db.ExecContext(request.Context(),
		"UPDATE instruction_signing_keys SET status='revoked',revoked_at=?,updated_at=? WHERE key_id=? AND status='retiring'",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), "endpoint-retiring"); err != nil {
		t.Fatalf("revoke retiring instruction signer: %v", err)
	}
	secondRequest := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/instruction-signing-keys", nil)
	secondRequest.TLS = request.TLS
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, secondRequest)
	if second.Code != http.StatusOK {
		t.Fatalf("trust request after signer revocation returned %d: %s", second.Code, second.Body.String())
	}
	var afterRevocation deviceInstructionSigningKeysResponse
	if err := json.Unmarshal(second.Body.Bytes(), &afterRevocation); err != nil {
		t.Fatalf("decode post-revocation signer trust response: %v", err)
	}
	if len(afterRevocation.Keys) != 1 || afterRevocation.Keys[0].KeyID != "endpoint-active" ||
		afterRevocation.Keys[0].Status != "active" {
		t.Fatalf("revoked signer remained in the device trust response: %+v", afterRevocation.Keys)
	}

	// A bearer token is never a substitute for the device certificate on this
	// endpoint, even when it matches the device's legacy enrollment token.
	withoutCertificate := httptest.NewRequest(http.MethodGet,
		"/api/v1/devices/"+deviceID+"/instruction-signing-keys", nil)
	withoutCertificate.Header.Set("Authorization", "Bearer legacy-bearer")
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, withoutCertificate)
	if denied.Code != http.StatusUnauthorized {
		t.Fatalf("bearer-only signer trust request returned %d, want 401: %s", denied.Code, denied.Body.String())
	}
}
