package main

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func (s *Server) currentDeviceCertificateRevocationMaterial() ([]byte, []byte, error) {
	if s.deviceCRLMaterialOverride != nil {
		return s.deviceCRLMaterialOverride()
	}
	// Re-reading protected files on every API request would create avoidable
	// filesystem work under fleet load. A two-second cache bounds CRL update
	// propagation while collapsing concurrent refreshes to one file read.
	s.deviceCRLCacheMu.Lock()
	defer s.deviceCRLCacheMu.Unlock()
	now := time.Now()
	if now.Before(s.deviceCRLCacheUntil) && len(s.deviceCRLCachedIssuerPEM) > 0 && len(s.deviceCRLCachedCRLPEM) > 0 {
		return append([]byte(nil), s.deviceCRLCachedIssuerPEM...),
			append([]byte(nil), s.deviceCRLCachedCRLPEM...), nil
	}
	issuerPEM, crlPEM, err := loadDeviceCertificateRevocationMaterial()
	if err != nil {
		return nil, nil, err
	}
	s.deviceCRLCachedIssuerPEM = append(s.deviceCRLCachedIssuerPEM[:0], issuerPEM...)
	s.deviceCRLCachedCRLPEM = append(s.deviceCRLCachedCRLPEM[:0], crlPEM...)
	s.deviceCRLCacheUntil = now.Add(2 * time.Second)
	return append([]byte(nil), issuerPEM...), append([]byte(nil), crlPEM...), nil
}


// endpointDeviceIDFromCertificate validates a device certificate and extracts its device identifier.
func endpointDeviceIDFromCertificate(leaf *x509.Certificate) (string, error) {
	if leaf == nil || leaf.IsCA || !leaf.BasicConstraintsValid ||
		leaf.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(leaf.UnknownExtKeyUsage) != 0 ||
		leaf.Subject.CommonName != endpointDeviceCertificateCommonName ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil ||
		len(leaf.DNSNames)+len(leaf.IPAddresses)+len(leaf.EmailAddresses) != 0 {
		return "", errors.New("certificate is not an exact Euryphos endpoint-device client identity")
	}
	const prefix = "urn:euryphos:device:"
	uri := leaf.URIs[0].String()
	if !strings.HasPrefix(uri, prefix) {
		return "", errors.New("endpoint certificate URI SAN is not a device identity")
	}
	deviceID := strings.TrimPrefix(uri, prefix)
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	if err := identity.Validate(); err != nil || uri != "urn:euryphos:device:"+deviceID {
		return "", errors.New("endpoint certificate URI SAN contains an invalid device ID")
	}
	return deviceID, nil
}

func parseSingleCertificate(certPEM []byte) (*x509.Certificate, error) {
	if len(certPEM) == 0 || len(certPEM) > pki.MaxPEMBytes {
		return nil, errors.New("certificate is empty or oversized")
	}
	block, rest := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("certificate PEM must contain exactly one certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

// parseFirstCertificate parses the first certificate in a PEM chain.

func parseFirstCertificate(chainPEM []byte) (*x509.Certificate, error) {
	if len(chainPEM) == 0 || len(chainPEM) > pki.MaxPEMBytes {
		return nil, errors.New("certificate chain is empty or oversized")
	}
	block, rest := pem.Decode(chainPEM)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
		return nil, errors.New("certificate chain does not start with a certificate")
	}
	if len(bytes.TrimSpace(rest)) == 0 {
		return nil, errors.New("certificate chain does not contain an issuing intermediate")
	}
	return x509.ParseCertificate(block.Bytes)
}

