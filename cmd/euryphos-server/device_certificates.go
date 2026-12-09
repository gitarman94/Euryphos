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

const (
	maxEndpointDeviceCSRBytes = pki.MaxCSRBytes
	defaultEndpointDeviceCertificateLifetime = 365 * 24 * time.Hour
	defaultDeviceCertificateRenewalWindow = 90 * 24 * time.Hour
	deviceCertificateRenewalWindow = defaultDeviceCertificateRenewalWindow
)

type deviceCertificateIssuer func(deviceID string, csrPEM []byte, now time.Time) ([]byte, error)

type deviceCertificateMetadata struct {
	DeviceID          string    `json:"device_id"`
	Status            string    `json:"status"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	SerialNumber      string    `json:"serial_number"`
	Issuer            string    `json:"issuer"`
	IssuedAt          time.Time `json:"issued_at"`
	ExpiresAt         time.Time `json:"expires_at"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
}

// deviceCertificate registers the device certificate API routes.
func (s *Server) deviceCertificate(auth func(http.HandlerFunc) http.HandlerFunc) http.HandlerFunc {
	return auth(s.submitDeviceCertificateCSR)
}

// submitDeviceCertificateCSR accepts and validates an enrolled device certificate request.
func (s *Server) submitDeviceCertificateCSR(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	var in struct {
		CSRPEM string `json:"csr_pem"`
	}
	if !decode(w, r, &in) {
		return
	}
	csrPEM := []byte(in.CSRPEM)
	if len(csrPEM) == 0 || len(csrPEM) > maxEndpointDeviceCSRBytes || !bytes.HasPrefix(csrPEM, []byte("-----BEGIN CERTIFICATE REQUEST-----")) {
		write(w, http.StatusBadRequest, response{"error": "invalid_device_csr"})
		return
	}
	if err := pki.ValidateEndpointDeviceCSR(csrPEM, deviceID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_device_csr"})
		return
	}
	csrDigest := sha256.Sum256(csrPEM)
	csrHash := hex.EncodeToString(csrDigest[:])
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	var deviceStatus, mergedInto string
	if err := tx.QueryRowContext(r.Context(),
		"SELECT status, COALESCE(merged_into, '') FROM devices WHERE id = ?", deviceID,
	).Scan(&deviceStatus, &mergedInto); err != nil || deviceStatus != "approved" || mergedInto != "" {
		write(w, http.StatusUnauthorized, response{"error": "approved_canonical_device_required"})
		return
	}

	var storedCSRHash, storedChain, fingerprint, serial, issuedAt, expiresAt string
	var revokedAt string
	err = tx.QueryRowContext(r.Context(), "SELECT csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at, COALESCE(revoked_at, '') FROM device_certificate_identities WHERE device_id = ?", deviceID,
	).Scan(&storedCSRHash, &storedChain, &fingerprint, &serial, &issuedAt, &expiresAt, &revokedAt)
	if err == nil {
		if storedCSRHash != csrHash || revokedAt != "" {
			write(w, http.StatusConflict, response{"error": "device_certificate_already_issued", "message": "A different or revoked device certificate exists; certificate rotation is a separate approved operation."})
			return
		}
		storedMetadata, validationErr := inspectIssuedEndpointCertificate(deviceID, []byte(storedChain))
		if validationErr != nil || storedMetadata.FingerprintSHA256 != fingerprint ||
			storedMetadata.SerialNumber != serial {
			write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_invalid"})
			return
		}
		storedExpiry, parseErr := time.Parse(time.RFC3339Nano, expiresAt)
		if parseErr != nil || !now.Before(storedExpiry) || !now.Before(storedMetadata.ExpiresAt) {
			write(w, http.StatusConflict, response{"error": "device_certificate_expired_rotation_required"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "database_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{
			"status": "issued", "device_id": deviceID, "certificate_chain_pem": storedChain,
			"fingerprint_sha256": fingerprint, "serial_number": serial,
			"issued_at": issuedAt, "expires_at": expiresAt, "idempotent": true,
		})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}

	issuer, err := s.endpointDeviceCertificateIssuer(r.Context())
	if err != nil {
		log.Printf("device certificate policy unavailable for device %s: %v", deviceID, err)
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_policy_unavailable"})
		return
	}
	certificateChain, err := issuer(deviceID, csrPEM, now)
	if err != nil {
		log.Printf("device certificate issuance failed for device %s: %v", deviceID, err)
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_issuance_unavailable"})
		return
	}
	metadata, err := inspectIssuedEndpointCertificate(deviceID, certificateChain)
	if err != nil || now.Before(metadata.IssuedAt) || !now.Before(metadata.ExpiresAt) {
		log.Printf("issued device certificate failed post-issuance validation for device %s: %v", deviceID, err)
		write(w, http.StatusInternalServerError, response{"error": "issued_device_certificate_invalid"})
		return
	}

	if _, err := tx.ExecContext(r.Context(), "INSERT INTO device_certificate_identities(device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at) VALUES(?,?,?,?,?,?,?)",
		deviceID, csrHash, string(certificateChain), metadata.FingerprintSHA256,
		metadata.SerialNumber, metadata.IssuedAt.Format(time.RFC3339Nano), metadata.ExpiresAt.Format(time.RFC3339Nano)); err != nil {
		write(w, http.StatusConflict, response{"error": "device_certificate_registration_conflict"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID, "device.certificate.issued", "success",
		"device_certificate", deviceID, map[string]any{
			"fingerprint_sha256": metadata.FingerprintSHA256,
			"serial_number": metadata.SerialNumber,
			"expires_at": metadata.ExpiresAt,
			"purpose": string(pki.PurposeEndpointDevice),
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "device_certificate_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"status": "issued", "device_id": deviceID, "certificate_chain_pem": string(certificateChain),
		"fingerprint_sha256": metadata.FingerprintSHA256, "serial_number": metadata.SerialNumber,
		"issued_at": metadata.IssuedAt, "expires_at": metadata.ExpiresAt, "idempotent": false,
	})
}

// deviceCertificateStatus returns the current certificate status for one device.
func (s *Server) deviceCertificateStatus(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	var metadata deviceCertificateMetadata
	var issuedAt, expiresAt string
	var revokedAt sql.NullString
	err := s.db.QueryRowContext(r.Context(), "SELECT c.fingerprint_sha256, c.serial_number, c.issued_at, c.expires_at, c.revoked_at, d.status FROM device_certificate_identities c JOIN devices d ON d.id = c.device_id WHERE c.device_id = ?", deviceID,
	).Scan(&metadata.FingerprintSHA256, &metadata.SerialNumber, &issuedAt, &expiresAt, &revokedAt, &metadata.Status)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "device_certificate_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	metadata.DeviceID = deviceID
	metadata.Issuer = "Euryphos endpoint device PKI"
	metadata.IssuedAt, err = time.Parse(time.RFC3339Nano, issuedAt)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_metadata_invalid"})
		return
	}
	metadata.ExpiresAt, err = time.Parse(time.RFC3339Nano, expiresAt)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_metadata_invalid"})
		return
	}
	if revokedAt.Valid {
		value, parseErr := time.Parse(time.RFC3339Nano, revokedAt.String)
		if parseErr != nil {
			write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_metadata_invalid"})
			return
		}
		metadata.RevokedAt = &value
		metadata.Status = "revoked"
	} else if metadata.Status == "approved" && time.Now().UTC().Before(metadata.ExpiresAt) {
		metadata.Status = "active"
	} else if !time.Now().UTC().Before(metadata.ExpiresAt) {
		metadata.Status = "expired"
	}
	write(w, http.StatusOK, metadata)
}

// issueEndpointDeviceCertificate issues a device certificate using the configured lifetime.
func issueEndpointDeviceCertificate(deviceID string, csrPEM []byte, now time.Time) ([]byte, error) {
	return issueEndpointDeviceCertificateWithLifetime(deviceID, csrPEM, now, defaultEndpointDeviceCertificateLifetime)
}

// issueEndpointDeviceCertificateWithLifetime issues a device certificate for the requested lifetime.
func issueEndpointDeviceCertificateWithLifetime(deviceID string, csrPEM []byte, now time.Time, lifetime time.Duration) ([]byte, error) {
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	if err := identity.Validate(); err != nil {
		return nil, fmt.Errorf("validate endpoint device identity: %w", err)
	}
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return nil, fmt.Errorf("open protected PKI store: %w", err)
	}
	intermediateKey, err := store.ReadIntermediateKey()
	if err != nil {
		return nil, fmt.Errorf("read protected online issuing key: %w", err)
	}
	defer wipeTLSMaterial(intermediateKey)
	caChain, err := store.ReadCAChain()
	if err != nil {
		return nil, fmt.Errorf("read protected issuing chain: %w", err)
	}
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(caChain, intermediateKey, now)
	if err != nil {
		return nil, fmt.Errorf("validate protected issuing CA: %w", err)
	}
	crlPEM, err := store.ReadCertificateRevocationList()
	if err != nil {
		return nil, fmt.Errorf("read protected certificate revocation list: %w", err)
	}
	if _, err := pki.InspectCertificateRevocationList(intermediatePEM, crlPEM, now); err != nil {
		return nil, fmt.Errorf("issuing CA revocation list is unavailable or invalid: %w", err)
	}
	leafPEM, err := pki.IssueServiceCertificateWithLifetime(intermediatePEM, intermediateKey, csrPEM, identity, now, lifetime)
	if err != nil {
		return nil, fmt.Errorf("validate and issue endpoint device CSR: %w", err)
	}
	chain := append(bytes.TrimSpace(leafPEM), '\n')
	chain = append(chain, bytes.TrimSpace(intermediatePEM)...)
	chain = append(chain, '\n')
	return chain, nil
}

// inspectIssuedEndpointCertificate validates an issued endpoint certificate and its identity.
func inspectIssuedEndpointCertificate(deviceID string, chainPEM []byte) (deviceCertificateMetadata, error) {
	metadata := deviceCertificateMetadata{DeviceID: deviceID, Status: "issued"}
	if len(chainPEM) == 0 || len(chainPEM) > pki.MaxPEMBytes {
		return metadata, errors.New("issued certificate chain is empty or exceeds the limit")
	}
	remaining := chainPEM
	certificates := make([]*x509.Certificate, 0, 2)
	for len(bytes.TrimSpace(remaining)) > 0 {
		block, rest := pem.Decode(bytes.TrimSpace(remaining))
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return metadata, errors.New("issued certificate chain is malformed")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return metadata, fmt.Errorf("parse issued certificate: %w", err)
		}
		certificates = append(certificates, certificate)
		if len(certificates) > 2 {
			return metadata, errors.New("issued endpoint certificate chain contains too many certificates")
		}
		remaining = rest
	}
	if len(certificates) != 2 {
		return metadata, errors.New("issued endpoint certificate chain must contain a leaf and its direct intermediate")
	}
	leaf, issuer := certificates[0], certificates[1]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil || leaf.URIs[0].String() != "urn:euryphos:device:"+deviceID ||
		len(leaf.DNSNames)+len(leaf.IPAddresses)+len(leaf.EmailAddresses) != 0 ||
		leaf.Issuer.String() != issuer.Subject.String() || !issuer.IsCA || !issuer.BasicConstraintsValid ||
		issuer.KeyUsage&x509.KeyUsageCertSign == 0 || leaf.CheckSignatureFrom(issuer) != nil {
		return metadata, errors.New("issued certificate does not match the approved endpoint device identity")
	}
	digest := sha256.Sum256(leaf.Raw)
	metadata.FingerprintSHA256 = strings.ToUpper(hex.EncodeToString(digest[:]))
	metadata.SerialNumber = strings.ToUpper(leaf.SerialNumber.Text(16))
	metadata.Issuer = leaf.Issuer.String()
	metadata.IssuedAt = leaf.NotBefore.UTC()
	metadata.ExpiresAt = leaf.NotAfter.UTC()
	return metadata, nil
}


// endpointDeviceCertificateIssuer resolves the current customer-configured
// lifetime for each issuance. Tests may inject an issuer; production always
// uses the protected PKI store and the endpoint-specific certificate profile.
func (s *Server) endpointDeviceCertificateIssuer(ctx context.Context) (deviceCertificateIssuer, error) {
	if s.deviceCertificateIssuer != nil {
		return s.deviceCertificateIssuer, nil
	}
	lifetime, err := s.endpointDeviceCertificateLifetime(ctx)
	if err != nil { return nil, err }
	return func(deviceID string, csrPEM []byte, now time.Time) ([]byte, error) {
		return issueEndpointDeviceCertificateWithLifetime(deviceID, csrPEM, now, lifetime)
	}, nil
}

// endpointDeviceCertificateLifetime returns the configured endpoint certificate lifetime.
func (s *Server) endpointDeviceCertificateLifetime(ctx context.Context) (time.Duration, error) {
	lifetime := defaultEndpointDeviceCertificateLifetime
	if s.config != nil {
		days, err := s.config.Int(ctx, "pki.endpoint_certificate_lifetime_days")
		if err != nil { return 0, err }
		lifetime = time.Duration(days) * 24 * time.Hour
	}
	return lifetime, nil
}

// endpointDeviceCertificateRenewalWindow returns the configured endpoint certificate renewal window.
func (s *Server) endpointDeviceCertificateRenewalWindow(ctx context.Context) (time.Duration, error) {
	window := defaultDeviceCertificateRenewalWindow
	if s.config != nil {
		days, err := s.config.Int(ctx, "pki.endpoint_certificate_renewal_window_days")
		if err != nil { return 0, err }
		window = time.Duration(days) * 24 * time.Hour
	}
	return window, nil
}
