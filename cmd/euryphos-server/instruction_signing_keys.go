package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	maxInstructionSigningTrustKeys = 64
	instructionSigningKeyAlgorithm = "ML-DSA-87"
	instructionSigningKeyBodyLimit = 16 << 10
	instructionSigningKeyIDLimit   = 64
	instructionSigningKeyReasonLimit = 256
)

type instructionSigningKeyRecord struct {
	KeyID           string `json:"key_id"`
	Algorithm       string `json:"algorithm"`
	PublicKeyBase64 string `json:"public_key_base64"`
	Fingerprint     string `json:"fingerprint_sha256"`
	Status          string `json:"status"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
	ActivatedAt     string `json:"activated_at,omitempty"`
	RevokedAt       string `json:"revoked_at,omitempty"`
	RevocationReason string `json:"revocation_reason,omitempty"`
}

type deviceInstructionSigningKeysResponse struct {
	ProtocolVersion int `json:"protocol_version"`
	DeviceID        string `json:"device_id"`
	Keys            []instructionSigningKeyRecord `json:"keys"`
}

type registerInstructionSigningKeyRequest struct {
	KeyID             string `json:"key_id"`
	Algorithm         string `json:"algorithm"`
	PublicKeyBase64   string `json:"public_key_base64"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
}

type revokeInstructionSigningKeyRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (s *Server) listInstructionSigningKeys(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT key_id,algorithm,public_key,fingerprint_sha256,
		status,created_at,updated_at,COALESCE(activated_at,''),COALESCE(revoked_at,''),revocation_reason
		FROM instruction_signing_keys ORDER BY created_at,key_id`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]instructionSigningKeyRecord, 0)
	for rows.Next() {
		record, err := scanInstructionSigningKey(rows)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_list_failed"})
			return
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"keys": items})
}

func (s *Server) registerInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var in registerInstructionSigningKeyRequest
	if !decodeInstructionSigningKeyRequest(w, r, &in) {
		return
	}
	publicKey, fingerprint, err := validateInstructionSigningKeyRegistration(in)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key", "detail": err.Error()})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_register_failed"})
		return
	}
	defer tx.Rollback()

	var storedAlgorithm, storedFingerprint, storedStatus string
	var storedPublic []byte
	err = tx.QueryRowContext(r.Context(), `SELECT algorithm,public_key,fingerprint_sha256,status
		FROM instruction_signing_keys WHERE key_id=?`, in.KeyID).
		Scan(&storedAlgorithm, &storedPublic, &storedFingerprint, &storedStatus)
	if err == nil {
		if storedAlgorithm != in.Algorithm || storedFingerprint != fingerprint ||
			!bytes.Equal(storedPublic, publicKey) {
			write(w, http.StatusConflict, response{"error": "instruction_signing_key_id_conflict"})
			return
		}
		write(w, http.StatusOK, response{"status": "already_registered", "key_id": in.KeyID, "key_status": storedStatus})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_register_failed"})
		return
	}
	var existingID string
	err = tx.QueryRowContext(r.Context(), "SELECT key_id FROM instruction_signing_keys WHERE fingerprint_sha256=?", fingerprint).Scan(&existingID)
	if err == nil {
		write(w, http.StatusConflict, response{"error": "instruction_signing_key_fingerprint_conflict"})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_register_failed"})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
	) VALUES(?,?,?,?, 'pending',?,?)`, in.KeyID, in.Algorithm, publicKey, fingerprint, now, now); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_register_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(r.Context(), tx, r, "user", actorID,
		"security.instruction_signing_key.registered", "success", "instruction_signing_key", in.KeyID,
		map[string]any{"algorithm": in.Algorithm, "fingerprint_sha256": fingerprint, "initial_status": "pending"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_register_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"status": "registered", "key_id": in.KeyID, "key_status": "pending"})
}

func (s *Server) activateInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	keyID := r.PathValue("id")
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_id"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_failed"})
		return
	}
	defer tx.Rollback()

	var status, fingerprint string
	if err := tx.QueryRowContext(r.Context(),
		"SELECT status,fingerprint_sha256 FROM instruction_signing_keys WHERE key_id=?", keyID).
		Scan(&status, &fingerprint); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_failed"})
		}
		return
	}
	if status == "revoked" {
		write(w, http.StatusConflict, response{"error": "revoked_instruction_signing_key_cannot_be_activated"})
		return
	}
	if status == "active" {
		write(w, http.StatusOK, response{"status": "already_active", "key_id": keyID})
		return
	}

	// The Agent enforces the same bound before accepting a trust snapshot.
	// Exclude this key so reactivating an existing retiring key does not
	// artificially increase the number of distributed keys.
	var distributedKeyCount int
	if err := tx.QueryRowContext(r.Context(), `SELECT count(*) FROM instruction_signing_keys
		WHERE status IN ('active','retiring') AND key_id<>?`, keyID).Scan(&distributedKeyCount); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_failed"})
		return
	}
	if distributedKeyCount >= maxInstructionSigningTrustKeys {
		write(w, http.StatusConflict, response{"error": "instruction_signing_trust_set_full",
			"limit": maxInstructionSigningTrustKeys})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys
		SET status='retiring',updated_at=? WHERE status='active'`, now); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_failed"})
		return
	}
	result, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys
		SET status='active',activated_at=?,updated_at=?
		WHERE key_id=? AND status IN ('pending','retiring')`, now, now, keyID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		write(w, http.StatusConflict, response{"error": "instruction_signing_key_state_changed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(r.Context(), tx, r, "user", actorID,
		"security.instruction_signing_key.activated", "success", "instruction_signing_key", keyID,
		map[string]any{"fingerprint_sha256": fingerprint}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_activation_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "active", "key_id": keyID})
}

func (s *Server) revokeInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	keyID := r.PathValue("id")
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_id"})
		return
	}
	var in revokeInstructionSigningKeyRequest
	if !decodeInstructionSigningKeyRequest(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) > instructionSigningKeyReasonLimit {
		write(w, http.StatusBadRequest, response{"error": "instruction_signing_key_reason_too_long"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_revocation_failed"})
		return
	}
	defer tx.Rollback()
	var status, fingerprint string
	if err := tx.QueryRowContext(r.Context(),
		"SELECT status,fingerprint_sha256 FROM instruction_signing_keys WHERE key_id=?", keyID).
		Scan(&status, &fingerprint); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_signing_key_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_revocation_failed"})
		}
		return
	}
	if status == "revoked" {
		write(w, http.StatusOK, response{"status": "already_revoked", "key_id": keyID})
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `UPDATE instruction_signing_keys
		SET status='revoked',revoked_at=?,revocation_reason=?,updated_at=? WHERE key_id=? AND status<>'revoked'`,
		now, in.Reason, now, keyID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_revocation_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(r.Context(), tx, r, "user", actorID,
		"security.instruction_signing_key.revoked", "success", "instruction_signing_key", keyID,
		map[string]any{"fingerprint_sha256": fingerprint, "reason": in.Reason}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_revocation_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "revoked", "key_id": keyID})
}

func (s *Server) deviceInstructionSigningKeys(w http.ResponseWriter, r *http.Request) {
	deviceID := r.PathValue("id")
	rows, err := s.db.QueryContext(r.Context(), `SELECT key_id,algorithm,public_key,fingerprint_sha256,
		status,created_at,updated_at,COALESCE(activated_at,''),COALESCE(revoked_at,''),revocation_reason
		FROM instruction_signing_keys WHERE status IN ('active','retiring')
		ORDER BY CASE status WHEN 'active' THEN 0 ELSE 1 END,created_at,key_id LIMIT ?`, maxInstructionSigningTrustKeys+1)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_trust_unavailable"})
		return
	}
	defer rows.Close()
	items := make([]instructionSigningKeyRecord, 0)
	for rows.Next() {
		record, err := scanInstructionSigningKey(rows)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_trust_unavailable"})
			return
		}
		items = append(items, record)
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_signing_key_trust_unavailable"})
		return
	}
	if len(items) > maxInstructionSigningTrustKeys {
		write(w, http.StatusServiceUnavailable, response{"error": "instruction_signing_trust_set_full",
			"limit": maxInstructionSigningTrustKeys})
		return
	}
	write(w, http.StatusOK, deviceInstructionSigningKeysResponse{
		ProtocolVersion: 1,
		DeviceID: deviceID,
		Keys: items,
	})
}

func scanInstructionSigningKey(scanner interface{ Scan(...any) error }) (instructionSigningKeyRecord, error) {
	var record instructionSigningKeyRecord
	var publicKey []byte
	if err := scanner.Scan(&record.KeyID, &record.Algorithm, &publicKey, &record.Fingerprint,
		&record.Status, &record.CreatedAt, &record.UpdatedAt, &record.ActivatedAt,
		&record.RevokedAt, &record.RevocationReason); err != nil {
		return instructionSigningKeyRecord{}, err
	}
	record.PublicKeyBase64 = base64.StdEncoding.EncodeToString(publicKey)
	return record, nil
}

func validateInstructionSigningKeyRegistration(in registerInstructionSigningKeyRequest) ([]byte, string, error) {
	if err := validateInstructionSigningKeyID(in.KeyID); err != nil {
		return nil, "", err
	}
	if in.Algorithm != instructionSigningKeyAlgorithm {
		return nil, "", fmt.Errorf("algorithm must be %s", instructionSigningKeyAlgorithm)
	}
	encoded := strings.TrimSpace(in.PublicKeyBase64)
	if encoded == "" || encoded != in.PublicKeyBase64 {
		return nil, "", errors.New("public_key_base64 must be non-empty canonical base64")
	}
	publicKey, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(publicKey) != encoded {
		return nil, "", errors.New("public_key_base64 must be canonical standard base64")
	}
	if len(publicKey) != mldsa.MLDSA87PublicKeySize {
		return nil, "", fmt.Errorf("ML-DSA-87 public key must be %d bytes", mldsa.MLDSA87PublicKeySize)
	}
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA87(), publicKey); err != nil {
		return nil, "", fmt.Errorf("invalid ML-DSA-87 public key: %w", err)
	}
	digest := sha256.Sum256(publicKey)
	fingerprint := hex.EncodeToString(digest[:])
	if in.FingerprintSHA256 != fingerprint {
		return nil, "", errors.New("public key SHA-256 fingerprint does not match")
	}
	return publicKey, fingerprint, nil
}

func validateInstructionSigningKeyID(keyID string) error {
	if len(keyID) == 0 || len(keyID) > instructionSigningKeyIDLimit {
		return fmt.Errorf("key ID must contain 1 to %d bytes", instructionSigningKeyIDLimit)
	}
	for _, character := range keyID {
		if !(character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '.' || character == '_' || character == '-') {
			return errors.New("key ID contains an unsupported character")
		}
	}
	return nil
}

func decodeInstructionSigningKeyRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, instructionSigningKeyBodyLimit)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_request"})
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_signing_key_request"})
		return false
	}
	return true
}

