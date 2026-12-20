package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const endpointDeviceCertificateCommonName = "Euryphos agent endpoint_device"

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

// validateDeviceCertificateRecordContext checks device certificate identity and status in the database.
func (s *Server) validateDeviceCertificateRecordContext(ctx context.Context, deviceID string, leaf *x509.Certificate) error {
	if s == nil || s.db == nil || leaf == nil || ctx == nil {
		return errors.New("device identity database, request context, or certificate is unavailable")
	}
	digest := sha256.Sum256(leaf.Raw)
	fingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	serial := strings.ToUpper(leaf.SerialNumber.Text(16))
	var status, mergedInto, storedFingerprint, storedSerial, expiresAt, revokedAt string
	err := s.db.QueryRowContext(ctx, `SELECT d.status, COALESCE(d.merged_into, ''),
		c.fingerprint_sha256, c.serial_number, c.expires_at, COALESCE(c.revoked_at, '')
		FROM devices d JOIN device_certificate_identities c ON c.device_id = d.id
		WHERE d.id = ?`, deviceID,
	).Scan(&status, &mergedInto, &storedFingerprint, &storedSerial, &expiresAt, &revokedAt)
	if err != nil {
		return err
	}
	if (status != "pending" && status != "approved") || mergedInto != "" || revokedAt != "" {
		return sql.ErrNoRows
	}
	now := s.serverNowUTC()
	if strings.EqualFold(storedFingerprint, fingerprint) && strings.EqualFold(storedSerial, serial) {
		expiry, err := time.Parse(time.RFC3339Nano, expiresAt)
		if err != nil {
			return fmt.Errorf("stored device certificate expiry is invalid: %w", err)
		}
		if !now.Before(expiry) || !now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) ||
			!expiry.Equal(leaf.NotAfter.UTC()) {
			return sql.ErrNoRows
		}
		return nil
	}

	// The previous certificate is accepted only during the persisted overlap,
	// for its exact serial/fingerprint and only until finalization or deadline.
	var previousFingerprint, previousSerial, previousExpiry, rollbackDeadline string
	err = s.db.QueryRowContext(ctx, "SELECT previous_fingerprint_sha256,previous_serial_number,previous_expires_at,rollback_deadline FROM device_certificate_rotations WHERE device_id=? AND status='activated' AND finalized_at IS NULL AND rolled_back_at IS NULL ORDER BY created_at DESC LIMIT 1", deviceID).Scan(&previousFingerprint, &previousSerial, &previousExpiry, &rollbackDeadline)
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if !strings.EqualFold(previousFingerprint, fingerprint) || !strings.EqualFold(previousSerial, serial) {
		return sql.ErrNoRows
	}
	expiry, err := time.Parse(time.RFC3339Nano, previousExpiry)
	if err != nil {
		return fmt.Errorf("previous device certificate expiry is invalid: %w", err)
	}
	deadline, err := time.Parse(time.RFC3339Nano, rollbackDeadline)
	if err != nil {
		return fmt.Errorf("device certificate rollback deadline is invalid: %w", err)
	}
	if !now.Before(deadline) || !now.Before(expiry) || !now.Before(leaf.NotAfter) ||
		now.Before(leaf.NotBefore) || !expiry.Equal(leaf.NotAfter.UTC()) {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Server) currentDeviceCertificateRevocationMaterial() ([]byte, []byte, error) {
	if s == nil {
		return nil, nil, errors.New("device certificate revocation material server is unavailable")
	}
	if s.deviceCRLMaterialOverride != nil {
		return s.deviceCRLMaterialOverride()
	}
	// Re-reading protected files for every authenticated NATS operation would
	// create avoidable filesystem work under fleet load. A two-second cache
	// bounds CRL update propagation while collapsing concurrent refreshes to one file read.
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


// parseSingleCertificate accepts exactly one bounded PEM certificate with no
// non-whitespace preamble, trailing content or additional PEM blocks.
// parseFirstCertificate parses a strictly encoded PEM chain and returns its leaf.
// It rejects non-certificate blocks, headers, preambles, trailing garbage and
// chains without at least a leaf and issuing certificate.
func parseFirstCertificate(chainPEM []byte) (*x509.Certificate, error) {
	if len(chainPEM) == 0 || len(chainPEM) > pki.MaxPEMBytes {
		return nil, errors.New("certificate chain is empty or oversized")
	}
	remaining := bytes.TrimSpace(chainPEM)
	if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
		return nil, errors.New("certificate chain must start with a certificate block")
	}
	var certificates []*x509.Certificate
	for len(remaining) > 0 {
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, errors.New("certificate chain contains non-certificate data")
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, errors.New("certificate chain contains an invalid PEM block")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse certificate chain member: %w", err)
		}
		certificates = append(certificates, certificate)
		remaining = bytes.TrimSpace(rest)
	}
	if len(certificates) < 2 {
		return nil, errors.New("certificate chain does not contain an issuing certificate")
	}
	return certificates[0], nil
}

func parseSingleCertificate(certPEM []byte) (*x509.Certificate, error) {
	if len(certPEM) == 0 || len(certPEM) > pki.MaxPEMBytes {
		return nil, errors.New("certificate is empty or oversized")
	}
	trimmed := bytes.TrimSpace(certPEM)
	if !bytes.HasPrefix(trimmed, []byte("-----BEGIN CERTIFICATE-----")) {
		return nil, errors.New("certificate PEM must start with a certificate block")
	}
	block, rest := pem.Decode(trimmed)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("certificate PEM must contain exactly one certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

