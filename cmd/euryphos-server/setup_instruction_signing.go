package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const setupInstructionSigningBodyLimit = 16 << 10

type setupInstructionSigningRequest struct {
	CapabilityToken   string "json:\"capability_token\""
	DeploymentID      string "json:\"deployment_id\""
	MasterNodeID      string "json:\"master_node_id\""
	KeyID             string "json:\"key_id\""
	Algorithm         string "json:\"algorithm,omitempty\""
	PublicKeyBase64   string "json:\"public_key_base64,omitempty\""
	FingerprintSHA256 string "json:\"fingerprint_sha256\""
	Confirmation      string "json:\"confirmation,omitempty\""
	Reason            string "json:\"reason,omitempty\""
}

type setupInstructionSigningCapability struct {
	ID           string
	ActorID      string
	DeploymentID string
	MasterNodeID string
	KeyID        string
	Fingerprint  string
}

func decodeSetupInstructionSigningRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, setupInstructionSigningBodyLimit)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_instruction_signing_request"})
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_instruction_signing_request"})
		return false
	}
	return true
}

func (s *Server) loadSetupInstructionSigningCapability(r *http.Request, tx *sql.Tx, in setupInstructionSigningRequest) (setupInstructionSigningCapability, error) {
	if !loopbackRequest(r) {
		return setupInstructionSigningCapability{}, errors.New("setup signer operations require verified SSH loopback")
	}
	token := strings.TrimSpace(in.CapabilityToken)
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		return setupInstructionSigningCapability{}, errors.New("setup signer capability is unavailable")
	}
	deploymentID := strings.TrimSpace(in.DeploymentID)
	masterNodeID := strings.TrimSpace(in.MasterNodeID)
	if deploymentID == "" || masterNodeID == "" {
		return setupInstructionSigningCapability{}, errors.New("setup deployment binding is required")
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID || manifest.MasterNodeID != masterNodeID {
		return setupInstructionSigningCapability{}, errors.New("setup signer capability does not match the current deployment manifest")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var capability setupInstructionSigningCapability
	err = tx.QueryRowContext(r.Context(), `SELECT id,created_by,deployment_id,master_node_id,key_id,fingerprint_sha256
		FROM setup_instruction_signing_capabilities
		WHERE token_hash=? AND revoked_at IS NULL AND expires_at>?`,
		hash(token), now).Scan(&capability.ID, &capability.ActorID,
		&capability.DeploymentID, &capability.MasterNodeID, &capability.KeyID, &capability.Fingerprint)
	if err != nil {
		return setupInstructionSigningCapability{}, errors.New("setup signer capability is expired or unavailable")
	}
	if capability.DeploymentID != deploymentID || capability.MasterNodeID != masterNodeID {
		return setupInstructionSigningCapability{}, errors.New("setup signer capability belongs to a different deployment")
	}
	return capability, nil
}

func bindSetupInstructionSigningKey(ctx context.Context, tx *sql.Tx, capability setupInstructionSigningCapability, keyID, fingerprint string) error {
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		return err
	}
	if len(fingerprint) != 64 {
		return errors.New("instruction signer fingerprint must be 64 lowercase hexadecimal characters")
	}
	for _, ch := range fingerprint {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return errors.New("instruction signer fingerprint must be 64 lowercase hexadecimal characters")
		}
	}
	if capability.KeyID != "" || capability.Fingerprint != "" {
		if capability.KeyID != keyID || capability.Fingerprint != fingerprint {
			return errors.New("this Setup capability is already bound to a different instruction signer")
		}
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE setup_instruction_signing_capabilities
		SET key_id=?,fingerprint_sha256=?
		WHERE id=? AND key_id='' AND fingerprint_sha256='' AND revoked_at IS NULL`,
		keyID, fingerprint, capability.ID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		return errors.New("setup signer capability could not be bound")
	}
	return nil
}

func (s *Server) setupRegisterInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var in setupInstructionSigningRequest
	if !decodeSetupInstructionSigningRequest(w, r, &in) {
		return
	}
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_signer_requires_verified_ssh_loopback"})
		return
	}
	registration := registerInstructionSigningKeyRequest{
		KeyID: in.KeyID, Algorithm: in.Algorithm,
		PublicKeyBase64: in.PublicKeyBase64, FingerprintSHA256: in.FingerprintSHA256,
	}
	publicKey, fingerprint, err := validateInstructionSigningKeyRegistration(registration)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key", "detail": err.Error()})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_registration_failed"})
		return
	}
	defer tx.Rollback()
	capability, err := s.loadSetupInstructionSigningCapability(r, tx, in)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_instruction_signing_capability_unavailable"})
		return
	}
	if err := bindSetupInstructionSigningKey(r.Context(), tx, capability, in.KeyID, fingerprint); err != nil {
		write(w, http.StatusConflict, response{"error": "setup_instruction_signing_capability_binding_conflict"})
		return
	}

	var storedAlgorithm, storedFingerprint, storedStatus string
	var storedPublic []byte
	err = tx.QueryRowContext(r.Context(), `SELECT algorithm,public_key,fingerprint_sha256,status
		FROM instruction_signing_keys WHERE key_id=?`, in.KeyID).
		Scan(&storedAlgorithm, &storedPublic, &storedFingerprint, &storedStatus)
	statusCode := http.StatusCreated
	status, keyStatus := "registered", "pending"
	if err == nil {
		if storedAlgorithm != in.Algorithm || storedFingerprint != fingerprint || !bytes.Equal(storedPublic, publicKey) {
			write(w, http.StatusConflict, response{"error": "instruction_signing_key_id_conflict"})
			return
		}
		statusCode, status, keyStatus = http.StatusOK, "already_registered", storedStatus
	} else {
		if !errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_registration_failed"})
			return
		}
		var existingID string
		err = tx.QueryRowContext(r.Context(), "SELECT key_id FROM instruction_signing_keys WHERE fingerprint_sha256=?", fingerprint).Scan(&existingID)
		if err == nil {
			write(w, http.StatusConflict, response{"error": "instruction_signing_key_fingerprint_conflict"})
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_registration_failed"})
			return
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO instruction_signing_keys(
			key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
		) VALUES(?,?,?,?, 'pending',?,?)`, in.KeyID, in.Algorithm, publicKey, fingerprint, now, now); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_registration_failed"})
			return
		}
	}
	if err := auditEvent(r.Context(), tx, r, "user", capability.ActorID,
		"security.instruction_signing_key.setup_registered", "success", "instruction_signing_key", in.KeyID,
		map[string]any{"algorithm": in.Algorithm, "fingerprint_sha256": fingerprint,
			"key_status": keyStatus, "deployment_id": capability.DeploymentID}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_registration_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, statusCode, response{"status": status, "key_id": in.KeyID,
		"fingerprint_sha256": fingerprint, "key_status": keyStatus})
}

func (s *Server) setupActivateInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var in setupInstructionSigningRequest
	if !decodeSetupInstructionSigningRequest(w, r, &in) {
		return
	}
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_signer_requires_verified_ssh_loopback"})
		return
	}
	if err := validateInstructionSigningKeyID(in.KeyID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_id"})
		return
	}
	if in.Confirmation != "ACTIVATE "+in.FingerprintSHA256 || len(in.FingerprintSHA256) != 64 {
		write(w, http.StatusBadRequest, response{"error": "instruction_signing_activation_confirmation_mismatch"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_activation_failed"})
		return
	}
	defer tx.Rollback()
	capability, err := s.loadSetupInstructionSigningCapability(r, tx, in)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_instruction_signing_capability_unavailable"})
		return
	}
	if capability.KeyID != in.KeyID || capability.Fingerprint != in.FingerprintSHA256 || capability.KeyID == "" {
		write(w, http.StatusConflict, response{"error": "setup_instruction_signing_capability_binding_conflict"})
		return
	}
	var status, fingerprint string
	if err := tx.QueryRowContext(r.Context(), "SELECT status,fingerprint_sha256 FROM instruction_signing_keys WHERE key_id=?", in.KeyID).Scan(&status, &fingerprint); err != nil {
		write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"})
		return
	}
	if fingerprint != in.FingerprintSHA256 {
		write(w, http.StatusConflict, response{"error": "instruction_signing_key_fingerprint_conflict"})
		return
	}
	if status == "revoked" {
		write(w, http.StatusConflict, response{"error": "revoked_instruction_signing_key_cannot_be_activated"})
		return
	}
	if status != "active" {
		var distributed int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM instruction_signing_keys WHERE status IN ('active','retiring') AND key_id<>?", in.KeyID).Scan(&distributed); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_activation_failed"})
			return
		}
		if distributed >= maxInstructionSigningTrustKeys {
			write(w, http.StatusConflict, response{"error": "instruction_signing_trust_set_full", "limit": maxInstructionSigningTrustKeys})
			return
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(r.Context(), "UPDATE instruction_signing_keys SET status='retiring',updated_at=? WHERE status='active'", now); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_activation_failed"})
			return
		}
		result, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys SET status='active',activated_at=?,updated_at=?
			WHERE key_id=? AND status IN ('pending','retiring')`, now, now, in.KeyID)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_activation_failed"})
			return
		}
		changed, err := result.RowsAffected()
		if err != nil || changed != 1 {
			write(w, http.StatusConflict, response{"error": "instruction_signing_key_state_changed"})
			return
		}
	}
	if err := auditEvent(r.Context(), tx, r, "user", capability.ActorID,
		"security.instruction_signing_key.setup_activated", "success", "instruction_signing_key", in.KeyID,
		map[string]any{"fingerprint_sha256": fingerprint, "deployment_id": capability.DeploymentID}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_activation_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, response{"status": "active", "key_id": in.KeyID, "fingerprint_sha256": fingerprint})
}

func (s *Server) setupRevokeInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var in setupInstructionSigningRequest
	if !decodeSetupInstructionSigningRequest(w, r, &in) {
		return
	}
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_signer_requires_verified_ssh_loopback"})
		return
	}
	if err := validateInstructionSigningKeyID(in.KeyID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_id"})
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > instructionSigningKeyReasonLimit {
		write(w, http.StatusBadRequest, response{"error": "instruction_signing_key_reason_too_long"})
		return
	}
	if in.Confirmation != "REVOKE "+in.FingerprintSHA256 || len(in.FingerprintSHA256) != 64 {
		write(w, http.StatusBadRequest, response{"error": "instruction_signing_revocation_confirmation_mismatch"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_revocation_failed"})
		return
	}
	defer tx.Rollback()
	capability, err := s.loadSetupInstructionSigningCapability(r, tx, in)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_instruction_signing_capability_unavailable"})
		return
	}
	if capability.KeyID != in.KeyID || capability.Fingerprint != in.FingerprintSHA256 || capability.KeyID == "" {
		write(w, http.StatusConflict, response{"error": "setup_instruction_signing_capability_binding_conflict"})
		return
	}
	var status, fingerprint string
	if err := tx.QueryRowContext(r.Context(), "SELECT status,fingerprint_sha256 FROM instruction_signing_keys WHERE key_id=?", in.KeyID).Scan(&status, &fingerprint); err != nil {
		write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"})
		return
	}
	if fingerprint != in.FingerprintSHA256 {
		write(w, http.StatusConflict, response{"error": "instruction_signing_key_fingerprint_conflict"})
		return
	}
	if status != "revoked" {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys SET status='revoked',revoked_at=?,revocation_reason=?,updated_at=?
			WHERE key_id=? AND status<>'revoked'`, now, in.Reason, now, in.KeyID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_revocation_failed"})
			return
		}
	}
	if err := auditEvent(r.Context(), tx, r, "user", capability.ActorID,
		"security.instruction_signing_key.setup_revoked", "success", "instruction_signing_key", in.KeyID,
		map[string]any{"fingerprint_sha256": fingerprint, "reason": in.Reason, "deployment_id": capability.DeploymentID}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_instruction_signing_revocation_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, response{"status": "revoked", "key_id": in.KeyID, "fingerprint_sha256": fingerprint})
}
