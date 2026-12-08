package main

import (
	"bytes"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type setupInstructionSigningKeyLifecycleRequest struct {
	Action            string `json:"action"`
	KeyID             string `json:"key_id"`
	Algorithm         string `json:"algorithm,omitempty"`
	PublicKeyBase64   string `json:"public_key_base64,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	Reason            string `json:"reason,omitempty"`
}

// setupInstructionSigningKeyLifecycle exposes only signer registry operations
// to Setup over verified SSH loopback. This capability is separate from the
// audit-receipt capability and cannot authorize other APIs.
func (s *Server) setupInstructionSigningKeyLifecycle(w http.ResponseWriter, r *http.Request) {
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_signer_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "setup_signer_capability_unavailable"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		write(w, http.StatusUnauthorized, response{"error": "setup_signer_capability_unavailable"})
		return
	}

	var in setupInstructionSigningKeyLifecycleRequest
	if !decodeInstructionSigningKeyRequest(w, r, &in) { return }
	in.Action, in.KeyID, in.Reason = strings.TrimSpace(in.Action), strings.TrimSpace(in.KeyID), strings.TrimSpace(in.Reason)
	if err := validateInstructionSigningKeyID(in.KeyID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_id"})
		return
	}
	if in.Action != "register" && in.Action != "activate" && in.Action != "revoke" {
		write(w, http.StatusBadRequest, response{"error": "unsupported_setup_signer_action"})
		return
	}
	if len(in.Reason) > instructionSigningKeyReasonLimit {
		write(w, http.StatusBadRequest, response{"error": "instruction_signing_key_reason_too_long"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_registry_unavailable"})
		return
	}
	defer tx.Rollback()
	var actorID, deploymentID, masterNodeID, createdText, expiresText string
	err = tx.QueryRowContext(r.Context(), `SELECT created_by,deployment_id,master_node_id,created_at,expires_at
		FROM setup_instruction_signer_capabilities WHERE token_hash=? AND revoked_at IS NULL`, hash(token)).
		Scan(&actorID, &deploymentID, &masterNodeID, &createdText, &expiresText)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_signer_capability_unavailable"})
		return
	}
	now := s.serverNowUTC()
	created, createdErr := time.Parse(time.RFC3339Nano, createdText)
	expires, expiresErr := time.Parse(time.RFC3339Nano, expiresText)
	if createdErr != nil || expiresErr != nil || !now.Before(expires) || created.After(now) {
		write(w, http.StatusUnauthorized, response{"error": "setup_signer_capability_expired"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID || manifest.MasterNodeID != masterNodeID {
		write(w, http.StatusConflict, response{"error": "setup_signer_deployment_mismatch"})
		return
	}

	switch in.Action {
	case "register":
		s.setupRegisterInstructionSigningKey(w, r, tx, actorID, in)
	case "activate":
		s.setupActivateInstructionSigningKey(w, r, tx, actorID, in)
	case "revoke":
		s.setupRevokeInstructionSigningKey(w, r, tx, actorID, in)
	}
}

func (s *Server) setupRegisterInstructionSigningKey(w http.ResponseWriter, r *http.Request, tx *sql.Tx, actorID string, in setupInstructionSigningKeyLifecycleRequest) {
	registration := registerInstructionSigningKeyRequest{KeyID: in.KeyID, Algorithm: in.Algorithm, PublicKeyBase64: in.PublicKeyBase64, FingerprintSHA256: in.FingerprintSHA256}
	publicKey, fingerprint, err := validateInstructionSigningKeyRegistration(registration)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key", "detail": err.Error()})
		return
	}
	var storedAlgorithm, storedFingerprint, storedStatus string
	var storedPublic []byte
	err = tx.QueryRowContext(r.Context(), `SELECT algorithm,public_key,fingerprint_sha256,status FROM instruction_signing_keys WHERE key_id=?`, in.KeyID).
		Scan(&storedAlgorithm, &storedPublic, &storedFingerprint, &storedStatus)
	if err == nil {
		if storedAlgorithm != in.Algorithm || storedFingerprint != fingerprint || !bytes.Equal(storedPublic, publicKey) {
			write(w, http.StatusConflict, response{"error": "instruction_signing_key_id_conflict"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{"status": "already_registered", "key_id": in.KeyID, "key_status": storedStatus})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_failed"})
		return
	}
	var existingID string
	err = tx.QueryRowContext(r.Context(), "SELECT key_id FROM instruction_signing_keys WHERE fingerprint_sha256=?", fingerprint).Scan(&existingID)
	if err == nil {
		write(w, http.StatusConflict, response{"error": "instruction_signing_key_fingerprint_conflict"})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_failed"})
		return
	}
	nowText := s.serverNowUTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO instruction_signing_keys(key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at)
		VALUES(?,?,?,?, 'pending',?,?)`, in.KeyID, in.Algorithm, publicKey, fingerprint, nowText, nowText); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "security.instruction_signing_key.registered", "success",
		"instruction_signing_key", in.KeyID, map[string]any{"algorithm": in.Algorithm, "fingerprint_sha256": fingerprint, "initial_status": "pending", "source": "verified_setup_handoff"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_register_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"status": "registered", "key_id": in.KeyID, "key_status": "pending"})
}

func (s *Server) setupActivateInstructionSigningKey(w http.ResponseWriter, r *http.Request, tx *sql.Tx, actorID string, in setupInstructionSigningKeyLifecycleRequest) {
	registration := registerInstructionSigningKeyRequest{KeyID: in.KeyID, Algorithm: in.Algorithm, PublicKeyBase64: in.PublicKeyBase64, FingerprintSHA256: in.FingerprintSHA256}
	publicKey, fingerprint, err := validateInstructionSigningKeyRegistration(registration)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key", "detail": err.Error()})
		return
	}
	var status, storedFingerprint string
	var storedPublic []byte
	if err := tx.QueryRowContext(r.Context(), "SELECT status,fingerprint_sha256,public_key FROM instruction_signing_keys WHERE key_id=?", in.KeyID).
		Scan(&status, &storedFingerprint, &storedPublic); err != nil {
		if errors.Is(err, sql.ErrNoRows) { write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"}) } else { write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_failed"}) }
		return
	}
	if storedFingerprint != fingerprint || !bytes.Equal(storedPublic, publicKey) {
		write(w, http.StatusConflict, response{"error": "setup_signer_target_key_mismatch"})
		return
	}
	if status == "revoked" {
		write(w, http.StatusConflict, response{"error": "revoked_instruction_signing_key_cannot_be_activated"})
		return
	}
	if status == "active" {
		if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_commit_failed"}); return }
		write(w, http.StatusOK, response{"status": "already_active", "key_id": in.KeyID})
		return
	}
	var distributedKeyCount int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM instruction_signing_keys WHERE status IN ('active','retiring') AND key_id<>?", in.KeyID).Scan(&distributedKeyCount); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_failed"})
		return
	}
	if distributedKeyCount >= maxInstructionSigningTrustKeys {
		write(w, http.StatusConflict, response{"error": "instruction_signing_trust_set_full", "limit": maxInstructionSigningTrustKeys})
		return
	}
	nowText := s.serverNowUTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), "UPDATE instruction_signing_keys SET status='retiring',updated_at=? WHERE status='active'", nowText); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_failed"})
		return
	}
	result, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys SET status='active',activated_at=?,updated_at=? WHERE key_id=? AND status IN ('pending','retiring')`, nowText, nowText, in.KeyID)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_failed"}); return }
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 { write(w, http.StatusConflict, response{"error": "instruction_signing_key_state_changed"}); return }
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "security.instruction_signing_key.activated", "success",
		"instruction_signing_key", in.KeyID, map[string]any{"fingerprint_sha256": fingerprint, "source": "verified_setup_handoff"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "setup_signer_activation_commit_failed"}); return }
	write(w, http.StatusOK, response{"status": "active", "key_id": in.KeyID})
}

func (s *Server) setupRevokeInstructionSigningKey(w http.ResponseWriter, r *http.Request, tx *sql.Tx, actorID string, in setupInstructionSigningKeyLifecycleRequest) {
	var status, fingerprint string
	if err := tx.QueryRowContext(r.Context(), "SELECT status,fingerprint_sha256 FROM instruction_signing_keys WHERE key_id=?", in.KeyID).Scan(&status, &fingerprint); err != nil {
		if errors.Is(err, sql.ErrNoRows) { write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"}) } else { write(w, http.StatusInternalServerError, response{"error": "setup_signer_revocation_failed"}) }
		return
	}
	if status == "revoked" {
		if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "setup_signer_revocation_commit_failed"}); return }
		write(w, http.StatusOK, response{"status": "already_revoked", "key_id": in.KeyID})
		return
	}
	nowText := s.serverNowUTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys SET status='revoked',revoked_at=?,revocation_reason=?,updated_at=? WHERE key_id=? AND status<>'revoked'`, nowText, in.Reason, nowText, in.KeyID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_revocation_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "security.instruction_signing_key.revoked", "success",
		"instruction_signing_key", in.KeyID, map[string]any{"fingerprint_sha256": fingerprint, "reason": in.Reason, "source": "verified_setup_handoff"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_signer_revocation_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "setup_signer_revocation_commit_failed"}); return }
	write(w, http.StatusOK, response{"status": "revoked", "key_id": in.KeyID})
}
