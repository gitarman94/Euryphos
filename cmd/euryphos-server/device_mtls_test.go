package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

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

func TestDeviceMTLSRoutesExposeOnlyAgentOperations(t *testing.T) {
	server := &Server{db: nil}
	handler := deviceMTLSRoutes(server)
	for _, test := range []struct{ method, path string; want int }{
		{http.MethodPost, "/api/v1/enrollment", http.StatusNotFound},
		{http.MethodGet, "/api/v1/devices", http.StatusNotFound},
		{http.MethodGet, "/api/v1/devices/device-1/identity/revocation-list", http.StatusNotFound},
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
