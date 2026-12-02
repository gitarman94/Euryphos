package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestDeviceMTLSListenerPerformsRealTLSClientAuthentication(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_mtls_tls_123"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "agent",
		DeploymentID: "integration",
		NodeID: "api",
		DNSNames: []string{"agent.test"},
	}
	serverCSR, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeafPEM, err := pki.IssueServiceCertificate(
		cert.issuerPEM, cert.intermediateKey, serverCSR.CSRPEM, serverIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	serverChainPEM := append(append([]byte(nil), serverLeafPEM...), cert.issuerPEM...)
	serverPair, err := tls.X509KeyPair(serverChainPEM, serverCSR.PrivateKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	clientPair, err := tls.X509KeyPair(cert.chainPEM, cert.leafKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert.root)

	listener := httptest.NewUnstartedServer(deviceMTLSRoutes(server))
	listener.TLS = &tls.Config{
		MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{serverPair},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs: roots,
	}
	listener.StartTLS()
	defer listener.Close()

	transport := &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs: roots,
		ServerName: "agent.test",
		Certificates: []tls.Certificate{clientPair},
	}}
	client := &http.Client{Transport: transport}
	defer transport.CloseIdleConnections()

	post := func(httpClient *http.Client, routeDeviceID string, authorization string) (*http.Response, error) {
		request, err := http.NewRequest(
			http.MethodPost,
			listener.URL+"/api/v1/devices/"+routeDeviceID+"/heartbeat",
			bytes.NewBufferString(`{"hostname":"mtls-integration-test"}`),
		)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		if authorization != "" {
			request.Header.Set("Authorization", authorization)
		}
		return httpClient.Do(request)
	}

	valid, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("valid device certificate handshake/request failed: %v", err)
	}
	valid.Body.Close()
	if valid.StatusCode != http.StatusOK {
		t.Fatalf("valid mTLS heartbeat status=%d, want %d", valid.StatusCode, http.StatusOK)
	}

	// A bearer token is not an alternative credential on this listener. The
	// TLS handshake fails before the HTTP handler receives a bearer-only call.
	noCertificateTransport := &http.Transport{TLSClientConfig: &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs: roots,
		ServerName: "agent.test",
	}}
	noCertificateClient := &http.Client{Transport: noCertificateTransport}
	defer noCertificateTransport.CloseIdleConnections()
	if response, err := post(noCertificateClient, deviceID, "Bearer legacy-bearer"); err == nil {
		response.Body.Close()
		t.Fatal("bearer-only request completed without a client certificate")
	}

	wrongDevice, err := post(client, "different_device", "")
	if err != nil {
		t.Fatalf("wrong-device certificate request failed during TLS: %v", err)
	}
	wrongDevice.Body.Close()
	if wrongDevice.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong-device URI/path binding status=%d, want 401", wrongDevice.StatusCode)
	}

	if _, err := server.db.Exec("UPDATE devices SET status='pending' WHERE id=?", deviceID); err != nil {
		t.Fatal(err)
	}
	pending, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("pending-device TLS request failed: %v", err)
	}
	pending.Body.Close()
	if pending.StatusCode != http.StatusUnauthorized {
		t.Fatalf("pending device status=%d, want 401", pending.StatusCode)
	}

	if _, err := server.db.Exec("UPDATE devices SET status='approved', merged_into='canonical-device' WHERE id=?", deviceID); err != nil {
		t.Fatal(err)
	}
	merged, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("merged-device TLS request failed: %v", err)
	}
	merged.Body.Close()
	if merged.StatusCode != http.StatusUnauthorized {
		t.Fatalf("merged device status=%d, want 401", merged.StatusCode)
	}

	if _, err := server.db.Exec("UPDATE devices SET merged_into=NULL WHERE id=?", deviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		now.Add(-time.Minute).Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	expired, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("expired-record TLS request failed: %v", err)
	}
	expired.Body.Close()
	if expired.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired stored certificate status=%d, want 401", expired.StatusCode)
	}

	if _, err := server.db.Exec("UPDATE device_certificate_identities SET expires_at=?, revoked_at=? WHERE device_id=?",
		cert.leaf.NotAfter.UTC().Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), deviceID); err != nil {
		t.Fatal(err)
	}
	dbRevoked, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("DB-revoked certificate TLS request failed: %v", err)
	}
	dbRevoked.Body.Close()
	if dbRevoked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("DB-revoked certificate status=%d, want 401", dbRevoked.StatusCode)
	}

	revokedCRL, err := pki.CreateCertificateRevocationList(
		cert.issuerPEM, cert.intermediateKey,
		[]pki.RevokedCertificate{{
			SerialNumber: cert.leaf.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		}},
		nil, now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec("UPDATE device_certificate_identities SET revoked_at=NULL WHERE device_id=?", deviceID); err != nil {
		t.Fatal(err)
	}
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return cert.issuerPEM, revokedCRL, nil
	}
	crlRevoked, err := post(client, deviceID, "")
	if err != nil {
		t.Fatalf("CRL-revoked certificate TLS request failed: %v", err)
	}
	crlRevoked.Body.Close()
	if crlRevoked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("CRL-revoked certificate status=%d, want 401; body=%s", crlRevoked.StatusCode, strings.TrimSpace(responseBodyForTest(t, crlRevoked)))
	}
}

func responseBodyForTest(t *testing.T, response *http.Response) string {
	t.Helper()
	// This helper is only used after a non-200 response whose body is already
	// consumed by the caller; it intentionally returns an empty string.
	return ""
}
