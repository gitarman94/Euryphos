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
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const endpointDeviceCertificateCommonName = "Euryphos agent endpoint_device"

type deviceCertificateRevocationListResponse struct {
	ProtocolVersion       int       `json:"protocol_version"`
	Status                string    `json:"status"`
	IssuerCertificatePEM  string    `json:"issuer_certificate_pem"`
	CRLPEM                string    `json:"crl_pem"`
	Number                string    `json:"number"`
	ThisUpdate            time.Time `json:"this_update"`
	NextUpdate            time.Time `json:"next_update"`
	RevokedCount          int       `json:"revoked_count"`
}

// deviceMTLSRoutes registers the authenticated Agent mTLS endpoints.
func deviceMTLSRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/devices/{id}/heartbeat", s.deviceMTLSAuth(s.heartbeat))
	mux.HandleFunc("POST /api/v1/devices/{id}/inventory", s.deviceMTLSAuth(s.inventory))
	mux.HandleFunc("GET /api/v1/devices/{id}/identity/revocation-list", s.deviceMTLSAuth(s.deviceCertificateRevocationList))
	mux.HandleFunc("POST /api/v1/devices/{id}/identity/certificate/renewal", s.deviceMTLSAuth(s.stageDeviceCertificateRenewal))
	mux.HandleFunc("POST /api/v1/devices/{id}/identity/certificate/activation", s.deviceMTLSRotationAuth(s.activateDeviceCertificateRotation))
	mux.HandleFunc("POST /api/v1/devices/{id}/identity/certificate/rollback", s.deviceMTLSRotationAuth(s.rollbackDeviceCertificateRotation))
	mux.HandleFunc("POST /api/v1/devices/{id}/identity/certificate/finalize", s.deviceMTLSAuth(s.finalizeDeviceCertificateRotation))
	mux.HandleFunc("GET /api/v1/devices/{id}/jobs/next", s.deviceMTLSAuth(s.nextJob))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/accept", s.deviceMTLSAuth(s.acceptJob))
	mux.HandleFunc("GET /api/v1/devices/{id}/jobs/{job}/claims/{claim}", s.deviceMTLSAuth(s.jobClaimResolution))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/result", s.deviceMTLSAuth(s.jobResult))
	return securityHeaders(mux)
}

// deviceCertificateRevocationList provides the current signed CRL to an authenticated device.
func (s *Server) deviceCertificateRevocationList(w http.ResponseWriter, r *http.Request) {
	issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
	if err != nil {
		log.Printf("device mTLS CRL distribution unavailable: %v", err)
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_revocation_unavailable"})
		return
	}
	now := time.Now().UTC()
	metadata, err := pki.InspectCertificateRevocationList(issuerPEM, crlPEM, now)
	if err != nil {
		log.Printf("device mTLS CRL distribution rejected invalid or stale material: %v", err)
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_revocation_unavailable"})
		return
	}
	write(w, http.StatusOK, deviceCertificateRevocationListResponse{
		ProtocolVersion: 1,
		Status: "current",
		IssuerCertificatePEM: string(issuerPEM),
		CRLPEM: string(crlPEM),
		Number: metadata.Number,
		ThisUpdate: metadata.ThisUpdate,
		NextUpdate: metadata.NextUpdate,
		RevokedCount: metadata.RevokedCount,
	})
}

// currentDeviceMTLSRevocationMaterial returns the cached issuer certificate and current CRL.
func (s *Server) currentDeviceMTLSRevocationMaterial() ([]byte, []byte, error) {
	if s.deviceMTLSRevocationMaterial != nil {
		return s.deviceMTLSRevocationMaterial()
	}
	// Re-reading protected files on every API request would create avoidable
	// filesystem work under fleet load. A two-second cache bounds CRL update
	// propagation while collapsing concurrent refreshes to one file read.
	s.deviceMTLSCacheMu.Lock()
	defer s.deviceMTLSCacheMu.Unlock()
	now := time.Now()
	if now.Before(s.deviceMTLSCacheUntil) && len(s.deviceMTLSCachedIssuerPEM) > 0 && len(s.deviceMTLSCachedCRLPEM) > 0 {
		return append([]byte(nil), s.deviceMTLSCachedIssuerPEM...),
			append([]byte(nil), s.deviceMTLSCachedCRLPEM...), nil
	}
	issuerPEM, crlPEM, err := loadDeviceCertificateRevocationMaterial()
	if err != nil {
		return nil, nil, err
	}
	s.deviceMTLSCachedIssuerPEM = append(s.deviceMTLSCachedIssuerPEM[:0], issuerPEM...)
	s.deviceMTLSCachedCRLPEM = append(s.deviceMTLSCachedCRLPEM[:0], crlPEM...)
	s.deviceMTLSCacheUntil = now.Add(2 * time.Second)
	return append([]byte(nil), issuerPEM...), append([]byte(nil), crlPEM...), nil
}

// deviceMTLSAuth authenticates each request against the verified device certificate and current revocation state.
func (s *Server) deviceMTLSAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.VerifiedChains) == 0 ||
			len(r.TLS.VerifiedChains[0]) < 2 {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_required"})
			return
		}
		leaf := r.TLS.PeerCertificates[0]
		verifiedLeaf := r.TLS.VerifiedChains[0][0]
		if leaf == nil || verifiedLeaf == nil || !bytes.Equal(leaf.Raw, verifiedLeaf.Raw) {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_unverified"})
			return
		}
		deviceID, err := endpointDeviceIDFromCertificate(leaf)
		if err != nil || r.PathValue("id") != deviceID {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_identity_mismatch"})
			return
		}
		issuer := r.TLS.VerifiedChains[0][1]
		if issuer == nil {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_issuer_missing"})
			return
		}
		issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
		if err != nil {
			log.Printf("device mTLS revocation material unavailable: %v", err)
			write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_revocation_unavailable"})
			return
		}
		installedIssuer, err := parseSingleCertificate(issuerPEM)
		if err != nil || !bytes.Equal(installedIssuer.Raw, issuer.Raw) {
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_untrusted_issuer"})
			return
		}
		leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
		if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
			log.Printf("device mTLS certificate rejected by current CRL for %s: %v", deviceID, err)
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_revoked_or_crl_invalid"})
			return
		}
		if err := s.validateDeviceMTLSRecord(r, deviceID, leaf); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				log.Printf("device mTLS database validation unavailable for %s: %v", deviceID, err)
				write(w, http.StatusServiceUnavailable, response{"error": "device_identity_validation_unavailable"})
				return
			}
			write(w, http.StatusUnauthorized, response{"error": "device_client_certificate_not_authorized"})
			return
		}
		next(w, r)
	}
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

// validateDeviceMTLSRecord checks the certificate against the registered device record.
func (s *Server) validateDeviceMTLSRecord(r *http.Request, deviceID string, leaf *x509.Certificate) error {
	if r == nil {
		return errors.New("device request context is unavailable")
	}
	return s.validateDeviceMTLSRecordContext(r.Context(), deviceID, leaf)
}

// validateDeviceMTLSRecordContext checks device certificate identity and status in the database.
func (s *Server) validateDeviceMTLSRecordContext(ctx context.Context, deviceID string, leaf *x509.Certificate) error {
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

// parseSingleCertificate parses a PEM value containing exactly one certificate.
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
