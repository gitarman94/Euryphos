package pki

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

func TestGenerateSelfSignedBrowserCertificate(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	identity := Identity{
		Purpose: PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"euryphos.example.test"},
		IPAddresses: []string{"192.0.2.10"},
	}
	material, err := GenerateSelfSignedBrowserCertificate(identity, now)
	if err != nil {
		t.Fatalf("GenerateSelfSignedBrowserCertificate() error = %v", err)
	}
	pair, err := tls.X509KeyPair(material.CertificateChainPEM, material.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("generated certificate/key pair is invalid: %v", err)
	}
	if len(pair.Certificate) != 2 {
		t.Fatalf("certificate chain length=%d, want leaf plus bootstrap root", len(pair.Certificate))
	}
	leaf := pair.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			t.Fatalf("parse generated browser leaf: %v", err)
		}
	}
	rootBlock, rest := pem.Decode(material.TrustBundlePEM)
	if rootBlock == nil || rootBlock.Type != "CERTIFICATE" || len(rest) != 0 {
		t.Fatal("trust bundle must contain exactly one root certificate")
	}
	root, err := x509.ParseCertificate(rootBlock.Bytes)
	if err != nil {
		t.Fatalf("parse generated trust root: %v", err)
	}
	if leaf.IsCA || leaf.KeyUsage&x509.KeyUsageCertSign != 0 {
		t.Fatal("Master HTTPS leaf must not have certificate-signing authority")
	}
	if !root.IsCA || !root.BasicConstraintsValid || !root.MaxPathLenZero || root.MaxPathLen != 0 {
		t.Fatal("bootstrap trust anchor must be a path-length-zero CA")
	}
	if root.KeyUsage&x509.KeyUsageCertSign == 0 {
		t.Fatal("bootstrap trust anchor is missing keyCertSign usage")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("bootstrap leaf EKUs = %#v, want only serverAuth", leaf.ExtKeyUsage)
	}
	if err := leaf.VerifyHostname("euryphos.example.test"); err != nil {
		t.Fatalf("DNS SAN did not verify: %v", err)
	}
	if err := leaf.VerifyHostname("192.0.2.10"); err != nil {
		t.Fatalf("IP SAN did not verify: %v", err)
	}
	if err := root.CheckSignatureFrom(root); err != nil {
		t.Fatalf("trust anchor is not self-signed: %v", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: now, DNSName: "euryphos.example.test",
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("bootstrap browser leaf did not verify: %v", err)
	}
	if !leaf.NotAfter.Equal(now.Add(SelfSignedBrowserLifetime)) {
		t.Fatalf("NotAfter=%s, want %s", leaf.NotAfter, now.Add(SelfSignedBrowserLifetime))
	}
}

func TestGenerateSelfSignedBrowserCertificateRejectsInvalidIdentity(t *testing.T) {
	now := time.Now().UTC()
	tests := []struct {
		name string
		identity Identity
		when time.Time
	}{
		{name: "no names", identity: Identity{Purpose: PurposeBrowserHTTPS, Service: "master"}},
		{name: "wrong purpose", identity: Identity{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device-1"}},
		{name: "invalid DNS name", identity: Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"Bad Name"}}},
		{name: "zero time", identity: Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"euryphos.example.test"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			when := test.when
			if when.IsZero() && test.name != "zero time" {
				when = now
			}
			if _, err := GenerateSelfSignedBrowserCertificate(test.identity, when); err == nil {
				t.Fatal("invalid self-signed browser identity was accepted")
			}
		})
	}
}
