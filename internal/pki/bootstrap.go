package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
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

// BootstrapBrowserMaterial separates the Master HTTPS leaf from its one-time
// self-signed trust anchor. The signing key is deliberately not returned or
// persisted; only the non-CA leaf key remains as the server TLS identity.
type BootstrapBrowserMaterial struct {
	CertificateChainPEM []byte
	PrivateKeyPEM       []byte
	TrustBundlePEM      []byte
}

// GenerateSelfSignedBrowserCertificate creates a non-CA HTTPS leaf signed by
// a temporary, self-signed path-length-zero CA. The CA private key is discarded
// after signing, so the long-lived server TLS key cannot issue certificates.
func GenerateSelfSignedBrowserCertificate(identity Identity, now time.Time) (BootstrapBrowserMaterial, error) {
	if err := identity.Validate(); err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("validate self-signed browser identity: %w", err)
	}
	if identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" {
		return BootstrapBrowserMaterial{}, errors.New("self-signed bootstrap supports only the Master browser HTTPS identity")
	}
	if now.IsZero() {
		return BootstrapBrowserMaterial{}, errors.New("self-signed browser certificate generation time is required")
	}

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("generate temporary browser CA key: %w", err)
	}
	defer caKey.D.SetInt64(0)
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("generate Master browser TLS key: %w", err)
	}
	caSerial, err := randomSerial()
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("generate temporary browser CA serial: %w", err)
	}
	leafSerial, err := randomSerial()
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("generate Master browser leaf serial: %w", err)
	}

	notBefore := now.UTC().Add(-5 * time.Minute)
	notAfter := now.UTC().Add(SelfSignedBrowserLifetime)
	caPublicDER, err := x509.MarshalPKIXPublicKey(&caKey.PublicKey)
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("marshal temporary browser CA public key: %w", err)
	}
	caKeyID := sha256.Sum256(caPublicDER)
	subjectKeyID := append([]byte(nil), caKeyID[:20]...)
	caTemplate := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               pkix.Name{CommonName: "Euryphos Bootstrap Browser Root"},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		SubjectKeyId:          subjectKeyID,
		AuthorityKeyId:        append([]byte(nil), subjectKeyID...),
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("create temporary browser trust anchor: %w", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})

	leafTemplate := &x509.Certificate{
		SerialNumber:          leafSerial,
		Subject:               pkix.Name{CommonName: identity.commonName()},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              append([]string(nil), identity.DNSNames...),
		IPAddresses:           append([]net.IP(nil), identity.parsedIPs()...),
		AuthorityKeyId:        append([]byte(nil), subjectKeyID...),
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, caTemplate, &serverKey.PublicKey, caKey)
	if err != nil {
		return BootstrapBrowserMaterial{}, fmt.Errorf("create Master browser TLS leaf: %w", err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyPEM, err := marshalPrivateKey(serverKey)
	if err != nil {
		return BootstrapBrowserMaterial{}, err
	}

	return BootstrapBrowserMaterial{
		CertificateChainPEM: append(leafPEM, caPEM...),
		PrivateKeyPEM:       keyPEM,
		TrustBundlePEM:      caPEM,
	}, nil
}
