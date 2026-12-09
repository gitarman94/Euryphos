package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

type certificatePurpose string

const (
	certificatePurposeBrowserHTTPS          certificatePurpose = "browser_https"
	certificatePurposeInternalServiceServer certificatePurpose = "internal_service_server"
	certificatePurposeInternalServiceClient certificatePurpose = "internal_service_client"
	certificatePurposeEndpointDevice        certificatePurpose = "endpoint_device"
	// Telemetry encryption is deliberately not a TLS certificate purpose.
	// Its key-wrapping and rotation contract is defined separately from X.509
	// peer authentication.
	certificatePurposeTelemetryEncryption certificatePurpose = "telemetry_encryption"
)

type certificateIdentity struct {
	// DNSName accepts either a DNS hostname or an IP address. The X.509
	// verifier checks the corresponding SAN type and does not use CommonName.
	DNSName string
	// URISAN is an exact URI SAN identity used for service and device peers.
	URISAN string
}

type certificatePurposeProfile struct {
	extKeyUsage x509.ExtKeyUsage
	requireDNS  bool
	requireURI  bool
}

const (
	maxCertificatePEMBytes = 1 << 20
	maxCertificateChain    = 9 // leaf plus at most eight intermediates
	maxTrustedRoots        = 16
)

// profileForCertificatePurpose returns the certificate profile required for the requested purpose.
func profileForCertificatePurpose(purpose certificatePurpose) (certificatePurposeProfile, error) {
	switch purpose {
	case certificatePurposeBrowserHTTPS:
		return certificatePurposeProfile{extKeyUsage: x509.ExtKeyUsageServerAuth, requireDNS: true}, nil
	case certificatePurposeInternalServiceServer:
		return certificatePurposeProfile{extKeyUsage: x509.ExtKeyUsageServerAuth, requireDNS: true, requireURI: true}, nil
	case certificatePurposeInternalServiceClient, certificatePurposeEndpointDevice:
		return certificatePurposeProfile{extKeyUsage: x509.ExtKeyUsageClientAuth, requireURI: true}, nil
	case certificatePurposeTelemetryEncryption:
		return certificatePurposeProfile{}, errors.New("telemetry encryption keys are not TLS identities and require a separate key-management validator")
	default:
		return certificatePurposeProfile{}, fmt.Errorf("unsupported certificate purpose %q", purpose)
	}
}

// validateCertificateForPurpose verifies a certificate/key pair for one
// explicitly requested Euryphos identity. Trust roots are mandatory; callers
// cannot disable chain verification or use a trust-all fallback.
func validateCertificateForPurpose(certPEM, keyPEM, rootsPEM []byte, purpose certificatePurpose, identity certificateIdentity, now time.Time) (*x509.Certificate, error) {
	profile, err := profileForCertificatePurpose(purpose)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		return nil, errors.New("certificate validation time is required")
	}
	if strings.TrimSpace(identity.DNSName) != identity.DNSName || strings.TrimSpace(identity.URISAN) != identity.URISAN {
		return nil, errors.New("certificate identity contains surrounding whitespace")
	}
	if profile.requireDNS && identity.DNSName == "" {
		return nil, errors.New("DNS or IP identity is required for this certificate purpose")
	}
	if profile.requireURI {
		if identity.URISAN == "" {
			return nil, errors.New("URI SAN identity is required for this certificate purpose")
		}
		parsedURI, parseErr := url.Parse(identity.URISAN)
		if parseErr != nil || !parsedURI.IsAbs() || parsedURI.String() != identity.URISAN {
			return nil, errors.New("URI SAN identity must be an absolute URI")
		}
	}
	if len(certPEM) == 0 || len(keyPEM) == 0 || len(rootsPEM) == 0 {
		return nil, errors.New("certificate, private key, and trusted root bundle are all required")
	}
	if len(certPEM) > maxCertificatePEMBytes || len(keyPEM) > maxCertificatePEMBytes || len(rootsPEM) > maxCertificatePEMBytes {
		return nil, errors.New("certificate input exceeds the size limit")
	}

	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("certificate and private key do not form a valid pair: %w", err)
	}
	if err := validateCertificatePrivateKeyStrength(pair.PrivateKey); err != nil {
		return nil, err
	}

	chain, err := parseCertificatePEM(certPEM, maxCertificateChain, "certificate chain")
	if err != nil {
		return nil, err
	}
	roots, err := parseCertificatePEM(rootsPEM, maxTrustedRoots, "trusted root bundle")
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, errors.New("trusted root bundle is empty")
	}

	leaf := chain[0]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign != 0 {
		return nil, errors.New("leaf certificate must be a non-CA identity certificate")
	}
	if leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return nil, errors.New("leaf certificate must permit digital signatures")
	}
	// Require a single, explicit EKU. A missing EKU or ExtKeyUsageAny would
	// make the same certificate usable for unrelated Euryphos roles.
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != profile.extKeyUsage || len(leaf.UnknownExtKeyUsage) != 0 {
		return nil, fmt.Errorf("leaf certificate must contain only the %v extended key usage", profile.extKeyUsage)
	}
	if !now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) {
		return nil, errors.New("leaf certificate is not currently valid")
	}
	if profile.requireURI && !certificateHasExactURISAN(leaf, identity.URISAN) {
		return nil, errors.New("leaf certificate does not contain the required URI SAN")
	}

	rootPool := x509.NewCertPool()
	for _, root := range roots {
		if !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, errors.New("trusted root bundle contains a certificate that is not a signing CA")
		}
		rootPool.AddCert(root)
	}
	intermediatePool := x509.NewCertPool()
	for _, intermediate := range chain[1:] {
		if !intermediate.IsCA || !intermediate.BasicConstraintsValid || intermediate.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, errors.New("certificate chain contains a non-CA intermediate")
		}
		intermediatePool.AddCert(intermediate)
	}

	verifyOptions := x509.VerifyOptions{
		Roots:         rootPool,
		Intermediates: intermediatePool,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{profile.extKeyUsage},
	}
	if profile.requireDNS {
		verifyOptions.DNSName = identity.DNSName
	}
	if _, err := leaf.Verify(verifyOptions); err != nil {
		return nil, fmt.Errorf("certificate chain or identity verification failed: %w", err)
	}
	return leaf, nil
}

// parseCertificatePEM parses a PEM value containing exactly one certificate.
func parseCertificatePEM(data []byte, limit int, label string) ([]*x509.Certificate, error) {
	if len(data) == 0 || len(data) > maxCertificatePEMBytes {
		return nil, fmt.Errorf("%s is empty or exceeds the size limit", label)
	}
	remaining := data
	certificates := make([]*x509.Certificate, 0, 2)
	for {
		remaining = bytes.TrimSpace(remaining)
		if len(remaining) == 0 {
			break
		}
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, fmt.Errorf("%s contains non-certificate data", label)
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, fmt.Errorf("%s contains an invalid PEM block", label)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s contains an invalid X.509 certificate: %w", label, err)
		}
		certificates = append(certificates, cert)
		if len(certificates) > limit {
			return nil, fmt.Errorf("%s contains too many certificates", label)
		}
		remaining = rest
	}
	return certificates, nil
}

// certificateHasExactURISAN checks whether a certificate contains the exact expected URI SAN.
func certificateHasExactURISAN(cert *x509.Certificate, expected string) bool {
	for _, uri := range cert.URIs {
		if uri != nil && uri.String() == expected {
			return true
		}
	}
	return false
}

// validateCertificatePrivateKeyStrength validates certificate key compatibility and minimum strength.
func validateCertificatePrivateKeyStrength(privateKey any) error {
	switch key := privateKey.(type) {
	case *rsa.PrivateKey:
		if key == nil || key.N == nil || key.N.BitLen() < 3072 {
			return errors.New("RSA private keys must be at least 3072 bits")
		}
	case *ecdsa.PrivateKey:
		if key == nil || key.Curve == nil || key.Curve.Params() == nil || key.Curve.Params().BitSize < 256 {
			return errors.New("ECDSA private keys must use a curve of at least 256 bits")
		}
	case ed25519.PrivateKey:
		if len(key) != ed25519.PrivateKeySize {
			return errors.New("Ed25519 private key has an invalid length")
		}
	default:
		return fmt.Errorf("unsupported private key type %T", privateKey)
	}
	return nil
}
