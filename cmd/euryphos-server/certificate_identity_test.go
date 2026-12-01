package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/url"
	"testing"
	"time"
)

type certificateFixture struct {
	certPEM []byte
	keyPEM  []byte
	rootPEM []byte
	now     time.Time
}

func newCertificateFixture(t *testing.T, usages []x509.ExtKeyUsage, dnsNames, uriSANs []string, notBefore, notAfter time.Time) certificateFixture {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Euryphos Test Root"},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uris := make([]*url.URL, 0, len(uriSANs))
	for _, value := range uriSANs {
		uri, parseErr := url.Parse(value)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		uris = append(uris, uri)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Euryphos Test Leaf"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           usages,
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		URIs:                  uris,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, rootCert, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	return certificateFixture{
		certPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		keyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
		rootPEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}),
		now:     now,
	}
}

func TestValidateCertificateForPurpose(t *testing.T) {
	tests := []struct {
		name     string
		purpose  certificatePurpose
		identity certificateIdentity
		usages   []x509.ExtKeyUsage
		dns      []string
		uris     []string
		wantErr  bool
	}{
		{
			name: "browser HTTPS server identity",
			purpose: certificatePurposeBrowserHTTPS,
			identity: certificateIdentity{DNSName: "console.example.test"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			dns: []string{"console.example.test"},
		},
		{
			name: "browser HTTPS rejects a client certificate",
			purpose: certificatePurposeBrowserHTTPS,
			identity: certificateIdentity{DNSName: "console.example.test"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
			dns: []string{"console.example.test"},
			wantErr: true,
		},
		{
			name: "browser HTTPS requires the exact DNS identity",
			purpose: certificatePurposeBrowserHTTPS,
			identity: certificateIdentity{DNSName: "other.example.test"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			dns: []string{"console.example.test"},
			wantErr: true,
		},
		{
			name: "internal service server requires DNS and URI SANs",
			purpose: certificatePurposeInternalServiceServer,
			identity: certificateIdentity{DNSName: "master.example.test", URISAN: "spiffe://euryphos.example/deployment-a/master"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			dns: []string{"master.example.test"},
			uris: []string{"spiffe://euryphos.example/deployment-a/master"},
		},
		{
			name: "internal service client requires exact URI SAN",
			purpose: certificatePurposeInternalServiceClient,
			identity: certificateIdentity{URISAN: "spiffe://euryphos.example/deployment-a/nats"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
			uris: []string{"spiffe://euryphos.example/deployment-a/nats"},
		},
		{
			name: "endpoint identity requires client authentication",
			purpose: certificatePurposeEndpointDevice,
			identity: certificateIdentity{URISAN: "urn:euryphos:device:11111111-1111-4111-8111-111111111111"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
			uris: []string{"urn:euryphos:device:11111111-1111-4111-8111-111111111111"},
		},
		{
			name: "endpoint identity cannot use server-only certificate",
			purpose: certificatePurposeEndpointDevice,
			identity: certificateIdentity{URISAN: "urn:euryphos:device:11111111-1111-4111-8111-111111111111"},
			usages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			uris: []string{"urn:euryphos:device:11111111-1111-4111-8111-111111111111"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newCertificateFixture(t, tt.usages, tt.dns, tt.uris,
				fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
			_, err := validateCertificateForPurpose(fixture.certPEM, fixture.keyPEM, fixture.rootPEM, tt.purpose, tt.identity, fixture.now)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateCertificateForPurpose() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func fixtureDefaultNotBefore() time.Time {
	return time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
}
func fixtureDefaultNotAfter() time.Time {
	return time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
}

func TestValidateCertificateForPurposeRejectsUntrustedRoot(t *testing.T) {
	fixture := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil, fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	other := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"other.example.test"}, nil, fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	_, err := validateCertificateForPurpose(fixture.certPEM, fixture.keyPEM, other.rootPEM,
		certificatePurposeBrowserHTTPS, certificateIdentity{DNSName: "console.example.test"}, fixture.now)
	if err == nil {
		t.Fatal("untrusted root was accepted")
	}
}

func TestValidateCertificateForPurposeRejectsExpiredCertificate(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	fixture := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil, now.Add(-48*time.Hour), now.Add(-time.Hour))
	_, err := validateCertificateForPurpose(fixture.certPEM, fixture.keyPEM, fixture.rootPEM,
		certificatePurposeBrowserHTTPS, certificateIdentity{DNSName: "console.example.test"}, now)
	if err == nil {
		t.Fatal("expired certificate was accepted")
	}
}

func TestValidateCertificateForPurposeRejectsKeyMismatch(t *testing.T) {
	fixture := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil, fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(otherKey)
	if err != nil {
		t.Fatal(err)
	}
	otherKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	_, err = validateCertificateForPurpose(fixture.certPEM, otherKeyPEM, fixture.rootPEM,
		certificatePurposeBrowserHTTPS, certificateIdentity{DNSName: "console.example.test"}, fixture.now)
	if err == nil {
		t.Fatal("mismatched private key was accepted")
	}
}

func TestValidateCertificateForPurposeRejectsMalformedTrustBundle(t *testing.T) {
	fixture := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil, fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	_, err := validateCertificateForPurpose(fixture.certPEM, fixture.keyPEM, []byte("not a PEM certificate"),
		certificatePurposeBrowserHTTPS, certificateIdentity{DNSName: "console.example.test"}, fixture.now)
	if err == nil {
		t.Fatal("malformed root bundle was accepted")
	}
}

func TestValidateCertificateForPurposeSeparatesTelemetryEncryption(t *testing.T) {
	_, err := profileForCertificatePurpose(certificatePurposeTelemetryEncryption)
	if err == nil {
		t.Fatal("telemetry encryption was treated as a TLS certificate purpose")
	}
}

func TestValidateCertificatePrivateKeyStrength(t *testing.T) {
	strongECDSA, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCertificatePrivateKeyStrength(strongECDSA); err != nil {
		t.Fatalf("P-256 key rejected: %v", err)
	}
	edPublic, edPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = edPublic
	if err := validateCertificatePrivateKeyStrength(edPrivate); err != nil {
		t.Fatalf("Ed25519 key rejected: %v", err)
	}
	weakECDSA, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCertificatePrivateKeyStrength(weakECDSA); err == nil {
		t.Fatal("P-224 key was accepted")
	}
	weakRSA, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateCertificatePrivateKeyStrength(weakRSA); err == nil {
		t.Fatal("2048-bit RSA key was accepted")
	}
}

func TestParseCertificatePEMRejectsTrailingGarbage(t *testing.T) {
	fixture := newCertificateFixture(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil, fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	input := append(append([]byte(nil), fixture.rootPEM...), []byte("unexpected")...)
	if _, err := parseCertificatePEM(input, maxTrustedRoots, "test roots"); err == nil {
		t.Fatal("trailing non-PEM data was accepted")
	}
}
