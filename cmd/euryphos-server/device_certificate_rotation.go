package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// stageDeviceCertificateRenewal issues a replacement certificate only for
// the currently authenticated, approved device and only inside the renewal
// window. The new certificate is stored as staged; it does not replace or
// revoke the active certificate until a later proof-of-possession activation
// step completes.
func (s *Server) stageDeviceCertificateRenewal(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	var in struct {
		CSRPEM string `json:"csr_pem"`
	}
	if !decode(w, r, &in) {
		return
	}
	csrPEM := []byte(in.CSRPEM)
	s.stageDeviceCertificateRenewalAuthenticated(w, r, deviceID, csrPEM, false)
}

// stageDeviceCertificateRenewalAuthenticated performs the shared transactional
// renewal stage after either device-mTLS authentication or an authenticated
// per-device NATS session. NATS identity is established by the authorization
// callout and the exact device-owned subject, not by a payload-supplied ID.
func (s *Server) stageDeviceCertificateRenewalAuthenticated(
	w http.ResponseWriter, r *http.Request, deviceID string, csrPEM []byte, authenticatedByNATS bool,
) {
	csrHash, validationErr := validateDeviceCertificateRenewalRequest(deviceID, csrPEM)
	if validationErr != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_device_csr"})
		return
	}
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	var deviceStatus, mergedInto, previousFingerprint, currentExpiry, currentRevokedAt, currentChain string
	err = tx.QueryRowContext(r.Context(), `SELECT d.status, COALESCE(d.merged_into, ''),
		c.fingerprint_sha256, c.expires_at, COALESCE(c.revoked_at, ''), c.certificate_chain_pem
		FROM devices d JOIN device_certificate_identities c ON c.device_id = d.id
		WHERE d.id = ?`, deviceID,
	).Scan(&deviceStatus, &mergedInto, &previousFingerprint, &currentExpiry, &currentRevokedAt, &currentChain)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusUnauthorized, response{"error": "approved_active_device_certificate_required"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "device_certificate_lookup_failed"})
		return
	}
	if deviceStatus != "approved" || mergedInto != "" || currentRevokedAt != "" {
		write(w, http.StatusUnauthorized, response{"error": "approved_active_device_certificate_required"})
		return
	}
	if err := validateActiveDeviceCertificateChain([]byte(currentChain), previousFingerprint); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_invalid"})
		return
	}
	if !authenticatedByNATS {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.VerifiedChains) == 0 {
			write(w, http.StatusUnauthorized, response{"error": "current_device_certificate_required"})
			return
		}
		presentedDigest := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
		if !strings.EqualFold(hex.EncodeToString(presentedDigest[:]), previousFingerprint) {
			write(w, http.StatusUnauthorized, response{"error": "current_device_certificate_changed"})
			return
		}
	}
	if err := validateDeviceCertificateRenewalUsesNewKey(csrPEM, []byte(currentChain)); err != nil {
		write(w, http.StatusBadRequest, response{"error": "device_certificate_renewal_key_not_rotated"})
		return
	}
	expiry, err := time.Parse(time.RFC3339Nano, currentExpiry)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "stored_device_certificate_metadata_invalid"})
		return
	}
	if !now.Before(expiry) {
		write(w, http.StatusConflict, response{
			"error": "current_device_certificate_expired",
			"message": "An expired device certificate cannot start an authenticated renewal; use the administrator recovery workflow.",
		})
		return
	}
	renewalWindow, err := s.endpointDeviceCertificateRenewalWindow(r.Context())
	if err != nil {
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_policy_unavailable"})
		return
	}
	if expiry.Sub(now) > renewalWindow {
		windowDays := int(renewalWindow / (24 * time.Hour))
		write(w, http.StatusConflict, response{
			"error": "device_certificate_renewal_not_due",
			"message": fmt.Sprintf("Renewal is accepted only during the %d-day window before the active certificate expires.", windowDays),
			"expires_at": expiry,
		})
		return
	}

	var pendingRotationID string
	pendingErr := tx.QueryRowContext(r.Context(), `SELECT id FROM device_certificate_rotations
		WHERE device_id=? AND status='activated' AND finalized_at IS NULL AND rolled_back_at IS NULL
		ORDER BY created_at DESC LIMIT 1`, deviceID).Scan(&pendingRotationID)
	if pendingErr == nil {
		write(w, http.StatusConflict, response{
			"error": "device_certificate_rotation_overlap_pending",
			"message": "The previous device certificate rotation must be finalized or rolled back before another renewal can be staged.",
			"rotation_id": pendingRotationID,
		})
		return
	}
	if !errors.Is(pendingErr, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "device_certificate_rotation_lookup_failed"})
		return
	}

	var rotationID, storedCSRHash, storedChain, storedFingerprint, storedSerial string
	var storedPreviousFingerprint, issuedAt, expiresAt string
	err = tx.QueryRowContext(r.Context(), `SELECT id, csr_sha256, certificate_chain_pem,
		fingerprint_sha256, serial_number, previous_fingerprint_sha256, issued_at, expires_at
		FROM device_certificate_rotations WHERE device_id = ? AND status = 'staged'`,
		deviceID,
	).Scan(&rotationID, &storedCSRHash, &storedChain, &storedFingerprint, &storedSerial,
		&storedPreviousFingerprint, &issuedAt, &expiresAt)
	if err == nil {
		if storedCSRHash != csrHash || storedPreviousFingerprint != previousFingerprint {
			write(w, http.StatusConflict, response{
				"error": "device_certificate_renewal_already_staged",
				"message": "A different certificate renewal is already staged for this device.",
			})
			return
		}
		metadata, validationErr := inspectIssuedEndpointCertificate(deviceID, []byte(storedChain))
		keyValidationErr := validateIssuedDeviceCertificateMatchesCSR(csrPEM, []byte(storedChain))
		stagedExpiry, parseErr := time.Parse(time.RFC3339Nano, expiresAt)
		if validationErr != nil || keyValidationErr != nil || parseErr != nil ||
			metadata.FingerprintSHA256 != storedFingerprint ||
			metadata.SerialNumber != storedSerial ||
			!metadata.ExpiresAt.Equal(stagedExpiry) || !now.Before(stagedExpiry) || !stagedExpiry.After(expiry) {
			write(w, http.StatusInternalServerError, response{"error": "staged_device_certificate_invalid"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "database_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{
			"status": "staged",
			"device_id": deviceID,
			"rotation_id": rotationID,
			"certificate_chain_pem": storedChain,
			"fingerprint_sha256": storedFingerprint,
			"serial_number": storedSerial,
			"previous_fingerprint_sha256": storedPreviousFingerprint,
			"issued_at": issuedAt,
			"expires_at": expiresAt,
			"idempotent": true,
		})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "device_certificate_rotation_lookup_failed"})
		return
	}

	issuer, err := s.endpointDeviceCertificateIssuer(r.Context())
	if err != nil {
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_policy_unavailable"})
		return
	}
	certificateChain, err := issuer(deviceID, csrPEM, now)
	if err != nil {
		write(w, http.StatusServiceUnavailable, response{"error": "device_certificate_renewal_issuance_unavailable"})
		return
	}
	if err := validateIssuedDeviceCertificateMatchesCSR(csrPEM, certificateChain); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "issued_device_certificate_key_mismatch"})
		return
	}
	metadata, err := inspectIssuedEndpointCertificate(deviceID, certificateChain)
	if err != nil || now.Before(metadata.IssuedAt) || !now.Before(metadata.ExpiresAt) {
		write(w, http.StatusInternalServerError, response{"error": "issued_device_certificate_invalid"})
		return
	}
	if !metadata.ExpiresAt.After(expiry) {
		write(w, http.StatusServiceUnavailable, response{
			"error": "device_certificate_renewal_lifetime_insufficient",
			"message": "The issuing CA cannot produce a replacement certificate that outlives the currently active certificate.",
		})
		return
	}
	rotationID = uuid()
	stagedAt := now.Format(time.RFC3339Nano)
	issuedAt = metadata.IssuedAt.Format(time.RFC3339Nano)
	expiresAt = metadata.ExpiresAt.Format(time.RFC3339Nano)

	if _, err := tx.ExecContext(r.Context(), `INSERT INTO device_certificate_rotations(
		id, device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number,
		previous_fingerprint_sha256, issued_at, expires_at, status, staged_at
	) VALUES(?,?,?,?,?,?,?,?,?,'staged',?)`,
		rotationID, deviceID, csrHash, string(certificateChain), metadata.FingerprintSHA256,
		metadata.SerialNumber, previousFingerprint, issuedAt, expiresAt, stagedAt,
	); err != nil {
		write(w, http.StatusConflict, response{"error": "device_certificate_rotation_registration_conflict"})
		return
	}
	transport := "device_mtls"
	if authenticatedByNATS {
		transport = "nats"
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID,
		"device.certificate.renewal.staged", "success",
		"device_certificate_rotation", rotationID, map[string]any{
			"transport": transport,
			"previous_fingerprint_sha256": previousFingerprint,
			"fingerprint_sha256": metadata.FingerprintSHA256,
			"serial_number": metadata.SerialNumber,
			"expires_at": metadata.ExpiresAt,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "device_certificate_renewal_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"status": "staged",
		"device_id": deviceID,
		"rotation_id": rotationID,
		"certificate_chain_pem": string(certificateChain),
		"fingerprint_sha256": metadata.FingerprintSHA256,
		"serial_number": metadata.SerialNumber,
		"previous_fingerprint_sha256": previousFingerprint,
		"issued_at": metadata.IssuedAt,
		"expires_at": metadata.ExpiresAt,
		"idempotent": false,
	})
}

// validateDeviceCertificateRenewalRequest validates an Agent request to stage device certificate renewal.
func validateDeviceCertificateRenewalRequest(deviceID string, csrPEM []byte) (string, error) {
	if len(deviceID) == 0 || len(csrPEM) == 0 || len(csrPEM) > maxEndpointDeviceCSRBytes {
		return "", errors.New("device certificate renewal request is invalid")
	}
	if err := pki.ValidateEndpointDeviceCSR(csrPEM, deviceID); err != nil {
		return "", fmt.Errorf("validate renewal CSR: %w", err)
	}
	digest := sha256.Sum256(csrPEM)
	return hex.EncodeToString(digest[:]), nil
}
