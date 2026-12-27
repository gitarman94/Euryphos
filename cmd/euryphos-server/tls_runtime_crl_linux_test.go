//go:build linux

package main

import (
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestProtectedServerTLSListenersReloadCurrentCRLOnEveryHandshake(t *testing.T) {
	now := time.Now().UTC()
	store, issuerCertificate, issuerKey, browserCertificate, agentCertificate, agentIdentity := newProtectedServerTLSCRLFixture(t, now)

	if _, err := loadBrowserTLSConfigFromStoreWithHandshakeRefresh(store, "console.example.test", now, true); err == nil {
		t.Fatal("browser HTTPS listener accepted an internal certificate without a protected CRL")
	}
	if _, err := loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh(store, agentIdentity, now, true); err == nil {
		t.Fatal("Agent API listener accepted an internal certificate without a protected CRL")
	}

	initialCRL := makeProtectedServerTLSCRL(t, issuerCertificate, issuerKey, nil, big.NewInt(1), now)
	if err := store.StoreCertificateRevocationList(initialCRL, now); err != nil {
		t.Fatalf("store initial protected CRL: %v", err)
	}

	browserTLS, err := loadBrowserTLSConfigFromStoreWithHandshakeRefresh(store, "console.example.test", now, true)
	if err != nil {
		t.Fatalf("load browser TLS config with current protected CRL: %v", err)
	}
	agentTLS, err := loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh(store, agentIdentity, now, true)
	if err != nil {
		t.Fatalf("load Agent API TLS config with current protected CRL: %v", err)
	}
	if browserTLS.GetConfigForClient == nil || agentTLS.GetConfigForClient == nil {
		t.Fatal("protected Server TLS listeners must refresh certificate and CRL material on every new handshake")
	}
	if _, err := browserTLS.GetConfigForClient(&tls.ClientHelloInfo{}); err != nil {
		t.Fatalf("browser TLS handshake rejected with current CRL: %v", err)
	}
	if _, err := agentTLS.GetConfigForClient(&tls.ClientHelloInfo{}); err != nil {
		t.Fatalf("Agent API TLS handshake rejected with current CRL: %v", err)
	}

	browserRevokedCRL := makeProtectedServerTLSCRL(t, issuerCertificate, issuerKey, []pki.RevokedCertificate{{
		SerialNumber: browserCertificate.SerialNumber,
		RevocationTime: now.Add(-time.Minute),
		ReasonCode: 1,
	}}, big.NewInt(2), now)
	if err := store.StoreCertificateRevocationList(browserRevokedCRL, now); err != nil {
		t.Fatalf("publish browser-revoking protected CRL: %v", err)
	}
	if _, err := browserTLS.GetConfigForClient(&tls.ClientHelloInfo{}); err == nil {
		t.Fatal("browser HTTPS listener accepted a newly revoked internal serving certificate on a new handshake")
	}
	if _, err := agentTLS.GetConfigForClient(&tls.ClientHelloInfo{}); err != nil {
		t.Fatalf("Agent API listener rejected its active serving certificate after unrelated browser revocation: %v", err)
	}

	agentRevokedCRL := makeProtectedServerTLSCRL(t, issuerCertificate, issuerKey, []pki.RevokedCertificate{
		{
			SerialNumber: browserCertificate.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		},
		{
			SerialNumber: agentCertificate.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		},
	}, big.NewInt(3), now)
	if err := store.StoreCertificateRevocationList(agentRevokedCRL, now); err != nil {
		t.Fatalf("publish Agent-API-revoking protected CRL: %v", err)
	}
	if _, err := agentTLS.GetConfigForClient(&tls.ClientHelloInfo{}); err == nil {
		t.Fatal("Agent API listener accepted its newly revoked internal serving certificate on a new handshake")
	}
}

func newProtectedServerTLSCRLFixture(t *testing.T, now time.Time) (
	*pki.ProtectedStore, []byte, []byte, *x509.Certificate, *x509.Certificate, pki.Identity,
) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatalf("generate protected TLS test root: %v", err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatalf("generate protected TLS test intermediate: %v", err)
	}
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatalf("sign protected TLS test intermediate: %v", err)
	}
	caChain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)

	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatalf("restrict protected TLS test parent directory: %v", err)
	}
	store, err := pki.NewProtectedStore(
		filepath.Join(base, "pki"),
		uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatalf("create protected TLS test store: %v", err)
	}
	if err := store.StoreCAChain(caChain, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatalf("store protected TLS test CA chain: %v", err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatalf("store protected TLS test roots: %v", err)
	}

	browserIdentity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS,
		Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	browserRequest, err := pki.GenerateServiceCSR(browserIdentity)
	if err != nil {
		t.Fatalf("generate browser HTTPS serving CSR: %v", err)
	}
	browserCertificatePEM, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		browserRequest.CSRPEM, browserIdentity, now,
	)
	if err != nil {
		t.Fatalf("issue browser HTTPS serving certificate: %v", err)
	}
	browserPair, err := tls.X509KeyPair(browserCertificatePEM, browserRequest.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("parse browser HTTPS serving certificate: %v", err)
	}
	browserLeaf, err := x509.ParseCertificate(browserPair.Certificate[0])
	if err != nil {
		t.Fatalf("parse browser HTTPS serving leaf: %v", err)
	}
	if err := store.StoreMasterKey(browserRequest.PrivateKeyPEM); err != nil {
		t.Fatalf("store protected Master browser key: %v", err)
	}
	if err := store.StoreMasterCertificate(append(append([]byte(nil), browserCertificatePEM...), intermediateCertificate...)); err != nil {
		t.Fatalf("store protected Master browser certificate: %v", err)
	}

	agentIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "agent",
		DeploymentID: "deployment1",
		NodeID: "node1",
		DNSNames: []string{"agent-api.example.test"},
	}
	agentRequest, err := pki.GenerateServiceCSR(agentIdentity)
	if err != nil {
		t.Fatalf("generate Agent API serving CSR: %v", err)
	}
	agentCertificatePEM, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		agentRequest.CSRPEM, agentIdentity, now,
	)
	if err != nil {
		t.Fatalf("issue Agent API serving certificate: %v", err)
	}
	agentPair, err := tls.X509KeyPair(agentCertificatePEM, agentRequest.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("parse Agent API serving certificate: %v", err)
	}
	agentLeaf, err := x509.ParseCertificate(agentPair.Certificate[0])
	if err != nil {
		t.Fatalf("parse Agent API serving leaf: %v", err)
	}
	if err := store.StoreIdentityKey(agentIdentity, agentRequest.PrivateKeyPEM); err != nil {
		t.Fatalf("store protected Agent API key: %v", err)
	}
	if err := store.StoreIdentityCertificate(agentIdentity, append(append([]byte(nil), agentCertificatePEM...), intermediateCertificate...)); err != nil {
		t.Fatalf("store protected Agent API certificate: %v", err)
	}

	return store, intermediateCertificate, intermediateRequest.PrivateKeyPEM, browserLeaf, agentLeaf, agentIdentity
}

func makeProtectedServerTLSCRL(
	t *testing.T,
	issuerCertificate, issuerKey []byte,
	entries []pki.RevokedCertificate,
	number *big.Int,
	now time.Time,
) []byte {
	t.Helper()
	crl, err := pki.CreateCertificateRevocationList(
		issuerCertificate, issuerKey, entries, number,
		now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatalf("create protected Server TLS CRL %s: %v", number, err)
	}
	return crl
}
