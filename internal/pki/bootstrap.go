package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"time"
)

// SelfSignedBrowserLifetime is the initial validity period used only when
// Setup bootstraps a server that has no existing browser identity or trust
// bundle. It is not used for customer-issued or renewed certificates.
const SelfSignedBrowserLifetime = 365 * 24 * time.Hour

// GenerateSelfSignedBrowserCertificate creates a local trust-anchor/server
// identity for first-run bootstrap. The same certificate is installed as the
// server identity and the explicit trust anchor; it is not an online CA for
// issuing other Euryphos identities.
func GenerateSelfSignedBrowserCertificate(identity Identity, now time.Time) (CertificateMaterial, error) {
	if err := identity.Validate(); err != nil {
		return CertificateMaterial{}, fmt.Errorf("validate self-signed browser identity: %w", err)
	}
	if identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" {
		return CertificateMaterial{}, errors.New("self-signed bootstrap supports only the Master browser HTTPS identity")
	}
	if now.IsZero() {
		return CertificateMaterial{}, errors.New("self-signed browser certificate generation time is required")
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("generate self-signed browser key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return CertificateMaterial{}, err
	}

	notBefore := now.UTC().Add(-5 * time.Minute)
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Euryphos Self-Signed Browser"},
		NotBefore:             notBefore,
		NotAfter:              now.UTC().Add(SelfSignedBrowserLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		DNSNames:              append([]string(nil), identity.DNSNames...),
		IPAddresses:           append([]net.IP(nil), identity.parsedIPs()...),
	}
	publicKeyDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("marshal self-signed browser public key: %w", err)
	}
	keyID := sha256.Sum256(publicKeyDER)
	template.SubjectKeyId = append([]byte(nil), keyID[:20]...)
	template.AuthorityKeyId = append([]byte(nil), keyID[:20]...)

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("create self-signed browser certificate: %w", err)
	}
	keyPEM, err := marshalPrivateKey(key)
	if err != nil {
		return CertificateMaterial{}, err
	}
	return CertificateMaterial{
		CertificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		PrivateKeyPEM:  keyPEM,
	}, nil
}
