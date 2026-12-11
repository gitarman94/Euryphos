package main

import (
	"context"
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const endpointDeviceCertificateRotationOverlap = 30 * time.Minute

func rotationAPIError(w http.ResponseWriter, status int, code string) {
	write(w, status, response{"error": code})
}

func decodeDeviceCertificateRotationRequest(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var payload map[string]json.RawMessage
	if !decode(w, r, &payload) {
		return "", "", false
	}
	var rotationID, reason string
	if err := json.Unmarshal(payload["rotation_id"], &rotationID); err != nil {
		rotationAPIError(w, http.StatusBadRequest, "invalid_rotation_id")
		return "", "", false
	}
	if raw := payload["reason"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &reason); err != nil {
			rotationAPIError(w, http.StatusBadRequest, "invalid_certificate_rollback_request")
			return "", "", false
		}
	}
	if !validDeviceCertificateRotationID(rotationID) {
		rotationAPIError(w, http.StatusBadRequest, "invalid_rotation_id")
		return "", "", false
	}
	return rotationID, reason, true
}

// deviceMTLSRotationAuth authenticates a staged replacement identity or the
// previous identity during its recorded rollback window. TLS chain validation,
// exact device URI validation and the current signed CRL remain mandatory.
func (s *Server) deviceMTLSRotationAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 ||
			len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) < 2 {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_required")
			return
		}
		leaf := r.TLS.PeerCertificates[0]
		verifiedLeaf := r.TLS.VerifiedChains[0][0]
		if leaf == nil || verifiedLeaf == nil || !bytes.Equal(leaf.Raw, verifiedLeaf.Raw) {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_unverified")
			return
		}
		deviceID, err := endpointDeviceIDFromCertificate(leaf)
		if err != nil || r.PathValue("id") != deviceID {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_identity_mismatch")
			return
		}
		issuer := r.TLS.VerifiedChains[0][1]
		if issuer == nil {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_issuer_missing")
			return
		}
		issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
		if err != nil {
			rotationAPIError(w, http.StatusServiceUnavailable, "device_certificate_revocation_unavailable")
			return
		}
		installedIssuer, err := parseSingleCertificate(issuerPEM)
		if err != nil || !bytes.Equal(installedIssuer.Raw, issuer.Raw) {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_untrusted_issuer")
			return
		}
		leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
		if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, s.serverNowUTC()); err != nil {
			rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_revoked_or_crl_invalid")
			return
		}
		if err := s.validateDeviceCertificateRotationPeer(r.Context(), deviceID, leaf); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				rotationAPIError(w, http.StatusUnauthorized, "device_certificate_rotation_identity_not_authorized")
			} else {
				rotationAPIError(w, http.StatusServiceUnavailable, "device_certificate_rotation_validation_unavailable")
			}
			return
		}
		next(w, r)
	}
}

// validateDeviceCertificateRotationPeer checks that the presented leaf is
// the staged replacement or the previous identity of the latest rotation.
func (s *Server) validateDeviceCertificateRotationPeer(ctx context.Context, deviceID string, leaf *x509.Certificate) error {
	if s == nil || s.db == nil || ctx == nil || leaf == nil {
		return errors.New("rotation identity database, context and certificate are required")
	}
	fingerprint := deviceCertificateFingerprint(leaf)
	serial := leaf.SerialNumber.Text(16)
	var deviceStatus, mergedInto, rotationStatus string
	var candidateFingerprint, candidateSerial, previousFingerprint string
	var rollbackDeadline, previousExpiry, finalizedAt, rolledBackAt string
	var activeFingerprint, activeSerial string
	err := s.db.QueryRowContext(ctx, "SELECT d.status,COALESCE(d.merged_into,''),r.status,r.fingerprint_sha256,r.serial_number,r.previous_fingerprint_sha256,COALESCE(r.rollback_deadline,''),r.previous_expires_at,COALESCE(r.finalized_at,''),COALESCE(r.rolled_back_at,''),c.fingerprint_sha256,c.serial_number FROM devices d JOIN device_certificate_rotations r ON r.device_id=d.id JOIN device_certificate_identities c ON c.device_id=d.id WHERE d.id=? AND r.status IN ('staged','activated','cancelled') ORDER BY r.created_at DESC,r.rowid DESC LIMIT 1", deviceID,
	).Scan(&deviceStatus, &mergedInto, &rotationStatus, &candidateFingerprint, &candidateSerial,
		&previousFingerprint, &rollbackDeadline, &previousExpiry, &finalizedAt, &rolledBackAt, &activeFingerprint, &activeSerial)
	if err != nil {
		return err
	}
	if deviceStatus != "approved" || mergedInto != "" {
		return sql.ErrNoRows
	}
	if strings.EqualFold(fingerprint, candidateFingerprint) && strings.EqualFold(serial, candidateSerial) {
		return nil
	}
	if !strings.EqualFold(fingerprint, previousFingerprint) {
		return sql.ErrNoRows
	}
	if rotationStatus == "cancelled" && rolledBackAt != "" &&
		strings.EqualFold(activeFingerprint, previousFingerprint) &&
		strings.EqualFold(activeSerial, serial) {
		return nil
	}
	if rotationStatus != "activated" || finalizedAt != "" || rolledBackAt != "" ||
		!strings.EqualFold(activeFingerprint, candidateFingerprint) ||
		!strings.EqualFold(activeSerial, candidateSerial) {
		return sql.ErrNoRows
	}
	deadline, err := time.Parse(time.RFC3339Nano, rollbackDeadline)
	if err != nil {
		return fmt.Errorf("parse certificate rollback deadline: %w", err)
	}
	expiry, err := time.Parse(time.RFC3339Nano, previousExpiry)
	if err != nil {
		return fmt.Errorf("parse previous certificate expiry: %w", err)
	}
	now := s.serverNowUTC()
	if !now.Before(deadline) || !now.Before(expiry) {
		return sql.ErrNoRows
	}
	return nil
}

// activateDeviceCertificateRotation handles the transitional device-mTLS
// activation route. The paired NATS path calls the same transactional core
// after independently verifying proof of possession of the staged key.
func (s *Server) activateDeviceCertificateRotation(w http.ResponseWriter, r *http.Request) {
	rotationID, _, ok := decodeDeviceCertificateRotationRequest(w, r)
	if !ok {
		return
	}
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || r.TLS.PeerCertificates[0] == nil {
		rotationAPIError(w, http.StatusUnauthorized, "device_client_certificate_required")
		return
	}
	leaf := r.TLS.PeerCertificates[0]
	s.activateDeviceCertificateRotationAuthenticated(
		w, r, r.PathValue("id"), rotationID,
		deviceCertificateFingerprint(leaf), leaf.SerialNumber.Text(16),
		nil, nil, "device_mtls",
	)
}

func (s *Server) activateDeviceCertificateRotationAuthenticated(
	w http.ResponseWriter, r *http.Request, deviceID, rotationID string,
	presentedFingerprint, presentedSerial string, proofMessage, proofSignature []byte, transport string,
) {
	now := s.serverNowUTC()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_begin_failed")
		return
	}
	defer tx.Rollback()

	var deviceStatus, mergedInto string
	var currentCSR, currentChain, currentFingerprint, currentSerial, currentIssued, currentExpiry, currentRevoked string
	err = tx.QueryRowContext(r.Context(), "SELECT d.status,COALESCE(d.merged_into,''),c.csr_sha256,c.certificate_chain_pem,c.fingerprint_sha256,c.serial_number,c.issued_at,c.expires_at,COALESCE(c.revoked_at,'') FROM devices d JOIN device_certificate_identities c ON c.device_id=d.id WHERE d.id=?", deviceID).Scan(&deviceStatus, &mergedInto, &currentCSR, &currentChain, &currentFingerprint, &currentSerial, &currentIssued, &currentExpiry, &currentRevoked)
	if err != nil || deviceStatus != "approved" || mergedInto != "" || currentRevoked != "" {
		rotationAPIError(w, http.StatusUnauthorized, "approved_device_certificate_required")
		return
	}
	var rotationStatus, csrHash, candidateChain, candidateFingerprint, candidateSerial string
	var candidateIssued, candidateExpiry, previousFingerprint string
	var oldCSR, oldChain, oldSerial, oldIssued, oldExpiry, rollbackDeadline, finalizedAt, rolledBackAt string
	err = tx.QueryRowContext(r.Context(), "SELECT status,csr_sha256,certificate_chain_pem,fingerprint_sha256,serial_number,issued_at,expires_at,previous_fingerprint_sha256,previous_csr_sha256,previous_certificate_chain_pem,previous_serial_number,previous_issued_at,previous_expires_at,COALESCE(rollback_deadline,''),COALESCE(finalized_at,''),COALESCE(rolled_back_at,'') FROM device_certificate_rotations WHERE id=? AND device_id=?", rotationID, deviceID).Scan(&rotationStatus, &csrHash, &candidateChain, &candidateFingerprint, &candidateSerial, &candidateIssued, &candidateExpiry, &previousFingerprint, &oldCSR, &oldChain, &oldSerial, &oldIssued, &oldExpiry, &rollbackDeadline, &finalizedAt, &rolledBackAt)
	if errors.Is(err, sql.ErrNoRows) {
		rotationAPIError(w, http.StatusNotFound, "staged_device_certificate_rotation_not_found")
		return
	}
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "device_certificate_rotation_lookup_failed")
		return
	}
	metadata, validationErr := inspectIssuedEndpointCertificate(deviceID, []byte(candidateChain))
	candidateExpiryTime, expiryErr := time.Parse(time.RFC3339Nano, candidateExpiry)
	candidateIssuedTime, issuedErr := time.Parse(time.RFC3339Nano, candidateIssued)
	if validationErr != nil || expiryErr != nil || issuedErr != nil ||
		!strings.EqualFold(metadata.FingerprintSHA256, candidateFingerprint) ||
		!strings.EqualFold(metadata.SerialNumber, candidateSerial) ||
		!metadata.ExpiresAt.Equal(candidateExpiryTime) || !metadata.IssuedAt.Equal(candidateIssuedTime) ||
		!now.Before(candidateExpiryTime) {
		rotationAPIError(w, http.StatusInternalServerError, "staged_device_certificate_invalid")
		return
	}
	switch transport {
	case "device_mtls":
		if !strings.EqualFold(presentedFingerprint, candidateFingerprint) ||
			!strings.EqualFold(presentedSerial, candidateSerial) {
			rotationAPIError(w, http.StatusUnauthorized, "replacement_certificate_proof_of_possession_required")
			return
		}
	case "nats":
		candidateLeaf, parseErr := parseDeviceCertificateChainLeaf([]byte(candidateChain))
		if parseErr != nil ||
			!strings.EqualFold(deviceCertificateFingerprint(candidateLeaf), candidateFingerprint) ||
			!strings.EqualFold(candidateLeaf.SerialNumber.Text(16), candidateSerial) {
			rotationAPIError(w, http.StatusInternalServerError, "staged_device_certificate_invalid")
			return
		}
		if err := verifyNATSDeviceCertificateActivationProof(candidateLeaf, proofMessage, proofSignature); err != nil {
			rotationAPIError(w, http.StatusUnauthorized, "replacement_certificate_proof_of_possession_required")
			return
		}
	default:
		rotationAPIError(w, http.StatusUnauthorized, "certificate_activation_transport_invalid")
		return
	}
	if rotationStatus == "activated" && strings.EqualFold(currentFingerprint, candidateFingerprint) {
		deadline, parseErr := time.Parse(time.RFC3339Nano, rollbackDeadline)
		if parseErr != nil {
			rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_metadata_invalid")
			return
		}
		if err := tx.Commit(); err != nil {
			rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_commit_failed")
			return
		}
		write(w, http.StatusOK, response{"status": "activated", "device_id": deviceID, "rotation_id": rotationID, "fingerprint_sha256": candidateFingerprint, "rollback_deadline": deadline, "idempotent": true})
		return
	}
	if rotationStatus != "staged" || finalizedAt != "" || rolledBackAt != "" ||
		!strings.EqualFold(currentFingerprint, previousFingerprint) {
		rotationAPIError(w, http.StatusConflict, "device_certificate_rotation_state_conflict")
		return
	}
	if err := validateActiveDeviceCertificateChain([]byte(currentChain), currentFingerprint); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "previous_device_certificate_invalid")
		return
	}
	currentExpiryTime, parseErr := time.Parse(time.RFC3339Nano, currentExpiry)
	if parseErr != nil || !now.Before(currentExpiryTime) {
		rotationAPIError(w, http.StatusConflict, "previous_device_certificate_expired")
		return
	}
	if oldSerial != "" || oldChain != "" || oldCSR != "" || oldIssued != "" || oldExpiry != "" {
		rotationAPIError(w, http.StatusConflict, "certificate_rotation_snapshot_already_exists")
		return
	}
	deadline := now.Add(endpointDeviceCertificateRotationOverlap)
	nowText := now.Format(time.RFC3339Nano)
	updated, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_rotations SET previous_csr_sha256=?,previous_certificate_chain_pem=?,previous_serial_number=?,previous_issued_at=?,previous_expires_at=?,rollback_deadline=?,status='activated',activated_at=? WHERE id=? AND device_id=? AND status='staged'", currentCSR, currentChain, currentSerial, currentIssued, currentExpiry, deadline.Format(time.RFC3339Nano), nowText, rotationID, deviceID)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_state_update_failed")
		return
	}
	if count, _ := updated.RowsAffected(); count != 1 {
		rotationAPIError(w, http.StatusConflict, "device_certificate_rotation_state_conflict")
		return
	}
	result, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_identities SET csr_sha256=?,certificate_chain_pem=?,fingerprint_sha256=?,serial_number=?,issued_at=?,expires_at=?,revoked_at=NULL WHERE device_id=? AND fingerprint_sha256=? AND revoked_at IS NULL", csrHash, candidateChain, candidateFingerprint, candidateSerial, candidateIssued, candidateExpiry, deviceID, currentFingerprint)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "active_device_certificate_update_failed")
		return
	}
	if count, _ := result.RowsAffected(); count != 1 {
		rotationAPIError(w, http.StatusConflict, "active_device_certificate_changed")
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID, "device.certificate.renewal.activated", "success", "device_certificate_rotation", rotationID, map[string]any{
		"transport": transport,
		"previous_fingerprint_sha256": currentFingerprint,
		"fingerprint_sha256": candidateFingerprint,
		"serial_number": candidateSerial,
		"rollback_deadline": deadline,
	}); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "audit_write_failed")
		return
	}
	if err := tx.Commit(); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_commit_failed")
		return
	}
	write(w, http.StatusOK, response{"status": "activated", "device_id": deviceID, "rotation_id": rotationID, "fingerprint_sha256": candidateFingerprint, "rollback_deadline": deadline, "idempotent": false})
}

// rollbackDeviceCertificateRotation restores the previous identity during the
// overlap. It requires a TLS proof from that previous certificate.
func (s *Server) rollbackDeviceCertificateRotation(w http.ResponseWriter, r *http.Request) {
	rotationID, reason, ok := decodeDeviceCertificateRotationRequest(w, r)
	if !ok {
		return
	}
	if len(reason) > 512 || strings.TrimSpace(reason) != reason || strings.ContainsAny(reason, "\r\n") {
		rotationAPIError(w, http.StatusBadRequest, "invalid_certificate_rollback_request")
		return
	}
	deviceID, leaf, now := r.PathValue("id"), r.TLS.PeerCertificates[0], s.serverNowUTC()
	presentedFingerprint := deviceCertificateFingerprint(leaf)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rollback_begin_failed")
		return
	}
	defer tx.Rollback()

	var deviceStatus, mergedInto, currentFingerprint string
	err = tx.QueryRowContext(r.Context(), "SELECT d.status,COALESCE(d.merged_into,''),c.fingerprint_sha256 FROM devices d JOIN device_certificate_identities c ON c.device_id=d.id WHERE d.id=?", deviceID).Scan(&deviceStatus, &mergedInto, &currentFingerprint)
	if err != nil || deviceStatus != "approved" || mergedInto != "" {
		rotationAPIError(w, http.StatusUnauthorized, "approved_device_certificate_required")
		return
	}
	var status, candidateFingerprint, previousFingerprint, previousCSR, previousChain, previousSerial, previousIssued, previousExpiry string
	var rollbackDeadline, finalizedAt, rolledBackAt string
	err = tx.QueryRowContext(r.Context(), "SELECT status,fingerprint_sha256,previous_fingerprint_sha256,previous_csr_sha256,previous_certificate_chain_pem,previous_serial_number,previous_issued_at,previous_expires_at,COALESCE(rollback_deadline,''),COALESCE(finalized_at,''),COALESCE(rolled_back_at,'') FROM device_certificate_rotations WHERE id=? AND device_id=?", rotationID, deviceID).Scan(&status, &candidateFingerprint, &previousFingerprint, &previousCSR, &previousChain, &previousSerial, &previousIssued, &previousExpiry, &rollbackDeadline, &finalizedAt, &rolledBackAt)
	if errors.Is(err, sql.ErrNoRows) {
		rotationAPIError(w, http.StatusNotFound, "device_certificate_rotation_not_found")
		return
	}
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "device_certificate_rotation_lookup_failed")
		return
	}
	if !strings.EqualFold(presentedFingerprint, previousFingerprint) || !strings.EqualFold(leaf.SerialNumber.Text(16), previousSerial) {
		rotationAPIError(w, http.StatusUnauthorized, "previous_certificate_proof_of_possession_required")
		return
	}
	if status == "cancelled" && rolledBackAt != "" && strings.EqualFold(currentFingerprint, previousFingerprint) {
		if err := tx.Commit(); err != nil {
			rotationAPIError(w, http.StatusInternalServerError, "certificate_rollback_commit_failed")
			return
		}
		write(w, http.StatusOK, response{"status": "rolled_back", "device_id": deviceID, "rotation_id": rotationID, "idempotent": true})
		return
	}
	deadline, parseErr := time.Parse(time.RFC3339Nano, rollbackDeadline)
	if parseErr != nil || !now.Before(deadline) || status != "activated" ||
		finalizedAt != "" || rolledBackAt != "" || !strings.EqualFold(currentFingerprint, candidateFingerprint) {
		rotationAPIError(w, http.StatusConflict, "certificate_rotation_rollback_window_closed")
		return
	}
	if previousChain == "" || previousCSR == "" || previousSerial == "" || previousIssued == "" || previousExpiry == "" {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_snapshot_invalid")
		return
	}
	oldMetadata, validationErr := inspectIssuedEndpointCertificate(deviceID, []byte(previousChain))
	oldExpiry, expiryErr := time.Parse(time.RFC3339Nano, previousExpiry)
	oldIssued, issuedErr := time.Parse(time.RFC3339Nano, previousIssued)
	if validationErr != nil || expiryErr != nil || issuedErr != nil ||
		!strings.EqualFold(oldMetadata.FingerprintSHA256, previousFingerprint) ||
		!strings.EqualFold(oldMetadata.SerialNumber, previousSerial) ||
		!oldMetadata.ExpiresAt.Equal(oldExpiry) || !oldMetadata.IssuedAt.Equal(oldIssued) || !now.Before(oldExpiry) {
		rotationAPIError(w, http.StatusInternalServerError, "previous_device_certificate_snapshot_invalid")
		return
	}
	update, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_identities SET csr_sha256=?,certificate_chain_pem=?,fingerprint_sha256=?,serial_number=?,issued_at=?,expires_at=?,revoked_at=NULL WHERE device_id=? AND fingerprint_sha256=?", previousCSR, previousChain, previousFingerprint, previousSerial, previousIssued, previousExpiry, deviceID, candidateFingerprint)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "device_certificate_rollback_update_failed")
		return
	}
	if count, _ := update.RowsAffected(); count != 1 {
		rotationAPIError(w, http.StatusConflict, "active_device_certificate_changed")
		return
	}
	nowText := now.Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_rotations SET status='cancelled',cancelled_at=?,rolled_back_at=? WHERE id=? AND status='activated'", nowText, nowText, rotationID); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_rollback_state_failed")
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID, "device.certificate.renewal.rolled_back", "success", "device_certificate_rotation", rotationID, map[string]any{
		"previous_fingerprint_sha256": previousFingerprint,
		"fingerprint_sha256": candidateFingerprint,
		"reason": reason,
	}); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "audit_write_failed")
		return
	}
	if err := tx.Commit(); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rollback_commit_failed")
		return
	}
	write(w, http.StatusOK, response{"status": "rolled_back", "device_id": deviceID, "rotation_id": rotationID, "idempotent": false})
}

// finalizeDeviceCertificateRotation closes the overlap after the Agent has
// verified both its new HTTPS and NATS identities. CA-signed CRL mutation is
// deliberately separate and remains owned by the privileged PKI workflow.
func (s *Server) finalizeDeviceCertificateRotation(w http.ResponseWriter, r *http.Request) {
	rotationID, _, ok := decodeDeviceCertificateRotationRequest(w, r)
	if !ok {
		return
	}
	deviceID, presentedFingerprint, now := r.PathValue("id"), deviceCertificateFingerprint(r.TLS.PeerCertificates[0]), s.serverNowUTC()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_finalize_begin_failed")
		return
	}
	defer tx.Rollback()

	var status, candidateFingerprint, finalizedAt, rolledBackAt string
	err = tx.QueryRowContext(r.Context(), "SELECT r.status,r.fingerprint_sha256,COALESCE(r.finalized_at,''),COALESCE(r.rolled_back_at,'') FROM device_certificate_rotations r JOIN devices d ON d.id=r.device_id WHERE r.id=? AND r.device_id=? AND d.status='approved' AND COALESCE(d.merged_into,'')=''", rotationID, deviceID).Scan(&status, &candidateFingerprint, &finalizedAt, &rolledBackAt)
	if errors.Is(err, sql.ErrNoRows) {
		rotationAPIError(w, http.StatusNotFound, "device_certificate_rotation_not_found")
		return
	}
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "device_certificate_rotation_lookup_failed")
		return
	}
	if !strings.EqualFold(presentedFingerprint, candidateFingerprint) {
		rotationAPIError(w, http.StatusUnauthorized, "replacement_certificate_required")
		return
	}
	if status == "activated" && finalizedAt != "" && rolledBackAt == "" {
		if err := tx.Commit(); err != nil {
			rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_finalize_commit_failed")
			return
		}
		write(w, http.StatusOK, response{"status": "finalized", "device_id": deviceID, "rotation_id": rotationID, "idempotent": true})
		return
	}
	if status != "activated" || rolledBackAt != "" {
		rotationAPIError(w, http.StatusConflict, "certificate_rotation_not_eligible_for_finalization")
		return
	}
	nowText := now.Format(time.RFC3339Nano)
	update, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_rotations SET finalized_at=? WHERE id=? AND status='activated' AND finalized_at IS NULL AND rolled_back_at IS NULL", nowText, rotationID)
	if err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_finalize_update_failed")
		return
	}
	if count, _ := update.RowsAffected(); count != 1 {
		rotationAPIError(w, http.StatusConflict, "certificate_rotation_state_conflict")
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID, "device.certificate.renewal.finalized", "success", "device_certificate_rotation", rotationID, map[string]any{
		"fingerprint_sha256": candidateFingerprint,
		"finalized_at": now,
	}); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "audit_write_failed")
		return
	}
	if err := tx.Commit(); err != nil {
		rotationAPIError(w, http.StatusInternalServerError, "certificate_rotation_finalize_commit_failed")
		return
	}
	write(w, http.StatusOK, response{"status": "finalized", "device_id": deviceID, "rotation_id": rotationID, "idempotent": false})
}

func validDeviceCertificateRotationID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(decoded) == 16
}

// deviceCertificateFingerprint returns the SHA-256 fingerprint for a leaf certificate.
func deviceCertificateFingerprint(leaf *x509.Certificate) string {
	if leaf == nil {
		return ""
	}
	digest := sha256.Sum256(leaf.Raw)
	return hex.EncodeToString(digest[:])
}
