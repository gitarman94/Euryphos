package main

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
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

