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
	pair, err := tls.X509KeyPair(material.CertificatePEM, material.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("generated certificate/key pair is invalid: %v", err)
	}
	block, _ := pem.Decode(material.CertificatePEM)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("generated material does not contain a certificate")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse generated certificate: %v", err)
	}
	if pair.Leaf != nil && !pair.Leaf.Equal(certificate) {
		t.Fatal("TLS key pair leaf differs from the generated certificate")
	}
	if !certificate.IsCA || !certificate.BasicConstraintsValid ||
		!certificate.MaxPathLenZero || certificate.MaxPathLen != 0 {
		t.Fatal("bootstrap trust anchor must be a path-length-zero CA")
	}
	if certificate.KeyUsage&x509.KeyUsageDigitalSignature == 0 ||
		certificate.KeyUsage&x509.KeyUsageCertSign == 0 {
		t.Fatal("bootstrap certificate is missing required key usages")
	}
	if len(certificate.ExtKeyUsage) != 1 || certificate.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("bootstrap EKUs = %#v, want only serverAuth", certificate.ExtKeyUsage)
	}
	if err := certificate.VerifyHostname("euryphos.example.test"); err != nil {
		t.Fatalf("DNS SAN did not verify: %v", err)
	}
	if err := certificate.VerifyHostname("192.0.2.10"); err != nil {
		t.Fatalf("IP SAN did not verify: %v", err)
	}
	if err := certificate.CheckSignatureFrom(certificate); err != nil {
		t.Fatalf("certificate is not self-signed: %v", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	if _, err := certificate.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: now, DNSName: "euryphos.example.test",
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		t.Fatalf("self-signed browser trust anchor did not verify: %v", err)
	}
	if !certificate.NotAfter.Equal(now.Add(SelfSignedBrowserLifetime)) {
		t.Fatalf("NotAfter=%s, want %s", certificate.NotAfter, now.Add(SelfSignedBrowserLifetime))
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
