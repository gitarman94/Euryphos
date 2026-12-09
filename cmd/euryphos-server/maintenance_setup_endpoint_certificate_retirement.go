package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type setupEndpointCertificateRetirementRequest struct {
	DeviceID   string `json:"device_id"`
	RotationID string `json:"rotation_id"`
}

type setupEndpointCertificateRetirementEvidence struct {
	Status                  string `json:"status"`
	DeviceID                string `json:"device_id"`
	RotationID              string `json:"rotation_id"`
	PreviousCertificatePEM  string `json:"previous_certificate_chain_pem"`
	PreviousSerialNumber    string `json:"previous_serial_number"`
	PreviousFingerprint     string `json:"previous_fingerprint_sha256"`
	ReplacementFingerprint  string `json:"replacement_fingerprint_sha256"`
	FinalizedAt             string `json:"finalized_at"`
	RollbackDeadline        string `json:"rollback_deadline"`
}

// setupEndpointCertificateRetirementEvidence returns public certificate material
// for a finalized, non-rolled-back endpoint rotation. It is available only to
// Setup over the verified SSH-to-loopback channel using its scoped audit token.
func (s *Server) setupEndpointCertificateRetirementEvidence(w http.ResponseWriter, r *http.Request) {
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_pki_evidence_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<10+1))
	if err != nil || len(body) > 8<<10 {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_evidence_request"})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var request setupEndpointCertificateRetirementRequest
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF ||
		!validDeviceCertificateRotationID(request.DeviceID) || !validDeviceCertificateRotationID(request.RotationID) {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_evidence_request"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	defer tx.Rollback()

	var deploymentID, masterNodeID, capabilityCreated, capabilityExpires string
	err = tx.QueryRowContext(r.Context(), `SELECT deployment_id,master_node_id,created_at,expires_at
		FROM setup_pki_audit_capabilities WHERE token_hash=? AND revoked_at IS NULL`, hash(token)).
		Scan(&deploymentID, &masterNodeID, &capabilityCreated, &capabilityExpires)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	now := time.Now().UTC()
	expires, expiryErr := time.Parse(time.RFC3339Nano, capabilityExpires)
	created, createdErr := time.Parse(time.RFC3339Nano, capabilityCreated)
	if expiryErr != nil || createdErr != nil || !now.Before(expires) || now.Before(created) ||
		now.Sub(created) > maintenanceSetupAuditTTL {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID || manifest.MasterNodeID != masterNodeID {
		write(w, http.StatusConflict, response{"error": "setup_pki_evidence_deployment_mismatch"})
		return
	}

	var evidence setupEndpointCertificateRetirementEvidence
	err = tx.QueryRowContext(r.Context(), `SELECT r.device_id,r.id,r.previous_certificate_chain_pem,
		r.previous_serial_number,r.previous_fingerprint_sha256,r.fingerprint_sha256,
		COALESCE(r.finalized_at,''),COALESCE(r.rollback_deadline,'')
		FROM device_certificate_rotations r
		JOIN devices d ON d.id=r.device_id
		WHERE r.device_id=? AND r.id=? AND d.status='approved' AND COALESCE(d.merged_into,'')=''
		AND r.status='activated' AND r.finalized_at IS NOT NULL AND r.finalized_at<>''
		AND r.rolled_back_at IS NULL`, request.DeviceID, request.RotationID).
		Scan(&evidence.DeviceID, &evidence.RotationID, &evidence.PreviousCertificatePEM,
			&evidence.PreviousSerialNumber, &evidence.PreviousFingerprint,
			&evidence.ReplacementFingerprint, &evidence.FinalizedAt, &evidence.RollbackDeadline)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "finalized_endpoint_rotation_not_found"})
		return
	}
	if err != nil || strings.TrimSpace(evidence.PreviousCertificatePEM) == "" ||
		!validMaintenancePKIAuditSerial(evidence.PreviousSerialNumber) ||
		!maintenancePKIAuditFingerprintPattern.MatchString(evidence.PreviousFingerprint) ||
		!maintenancePKIAuditFingerprintPattern.MatchString(evidence.ReplacementFingerprint) {
		write(w, http.StatusConflict, response{"error": "finalized_endpoint_rotation_evidence_invalid"})
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, evidence.FinalizedAt); err != nil {
		write(w, http.StatusConflict, response{"error": "finalized_endpoint_rotation_evidence_invalid"})
		return
	}
	evidence.Status = "eligible"
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_evidence_unavailable"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, evidence)
}
