package main

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gitarman94/euryphos/internal/signing"
)

const instructionExpiryManifestVersion = 1

type instructionSigningPrivateKeyReader interface {
	ReadInstructionSigningKey(keyID string) (*mldsa.PrivateKey, error)
}

type instructionExpiryManifestV1 struct {
	ManifestVersion int    `json:"manifest_version"`
	DeviceID        string `json:"device_id"`
	JobID           string `json:"job_id"`
	ClaimID         string `json:"claim_id"`
	ExpiresAt       string `json:"expires_at"`
}

type signedInstructionExpiryManifest struct {
	Manifest  json.RawMessage            `json:"manifest"`
	Signature signing.DetachedSignature `json:"signature"`
}

// signInstructionExpiryManifest signs one claim-bound expiry statement using
// the single active key in the Server trust registry. The key ID is always
// selected from trusted Server state; request or envelope metadata never
// selects the private key.
func (s *Server) signInstructionExpiryManifest(
	ctx context.Context,
	deviceID, jobID, claimID string,
	expiresAt time.Time,
) (signedInstructionExpiryManifest, error) {
	if s == nil || s.db == nil {
		return signedInstructionExpiryManifest{}, errors.New("instruction signing database is unavailable")
	}
	if ctx == nil {
		return signedInstructionExpiryManifest{}, errors.New("instruction signing context is required")
	}
	if !natsDeviceSubjectTokenPattern.MatchString(deviceID) {
		return signedInstructionExpiryManifest{}, errors.New("instruction expiry manifest device ID is invalid")
	}
	if !natsMessageUUIDPattern.MatchString(jobID) || !natsMessageUUIDPattern.MatchString(claimID) {
		return signedInstructionExpiryManifest{}, errors.New("instruction expiry manifest job and claim IDs must be canonical UUIDs")
	}
	now := time.Now().UTC()
	if expiresAt.IsZero() || !expiresAt.After(now) {
		return signedInstructionExpiryManifest{}, errors.New("instruction expiry must be a future timestamp")
	}

	manifest := instructionExpiryManifestV1{
		ManifestVersion: instructionExpiryManifestVersion,
		DeviceID: deviceID,
		JobID: jobID,
		ClaimID: claimID,
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339Nano),
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("encode canonical instruction expiry manifest: %w", err)
	}
	if len(manifestBytes) == 0 || len(manifestBytes) > signing.MaxManifestBytes {
		return signedInstructionExpiryManifest{}, errors.New("canonical instruction expiry manifest is empty or oversized")
	}

	var keyID, algorithm, fingerprint string
	var registeredPublicKey []byte
	err = s.db.QueryRowContext(ctx, `SELECT key_id,algorithm,public_key,fingerprint_sha256
		FROM instruction_signing_keys WHERE status='active'`).
		Scan(&keyID, &algorithm, &registeredPublicKey, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return signedInstructionExpiryManifest{}, errors.New("no active instruction signing key is registered")
	}
	if err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("load active instruction signing identity: %w", err)
	}
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("active instruction signer key ID is invalid: %w", err)
	}
	if algorithm != instructionSigningKeyAlgorithm || len(registeredPublicKey) != mldsa.MLDSA87PublicKeySize {
		return signedInstructionExpiryManifest{}, errors.New("active instruction signer registry material is not a valid ML-DSA-87 key")
	}
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA87(), registeredPublicKey); err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("parse active instruction signer public key: %w", err)
	}
	publicKeyHash := sha256.Sum256(registeredPublicKey)
	if fingerprint != hex.EncodeToString(publicKeyHash[:]) {
		return signedInstructionExpiryManifest{}, errors.New("active instruction signer registry fingerprint does not match its public key")
	}

	reader := s.instructionSigningKeyReader
	if reader == nil {
		reader, err = newMasterInstructionSigningKeyReader()
		if err != nil {
			return signedInstructionExpiryManifest{}, fmt.Errorf("open protected Master instruction signing store: %w", err)
		}
	}
	privateKey, err := reader.ReadInstructionSigningKey(keyID)
	if err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("read protected active instruction signer %q: %w", keyID, err)
	}
	if privateKey == nil || privateKey.PublicKey().Parameters().String() != instructionSigningKeyAlgorithm {
		return signedInstructionExpiryManifest{}, errors.New("protected active instruction signer is not ML-DSA-87")
	}
	if !bytes.Equal(privateKey.PublicKey().Bytes(), registeredPublicKey) {
		return signedInstructionExpiryManifest{}, errors.New("protected instruction signer does not match the active registry public key")
	}

	detached, err := signing.Sign(privateKey, keyID, signing.PurposeInstruction, manifestBytes)
	if err != nil {
		return signedInstructionExpiryManifest{}, fmt.Errorf("sign canonical instruction expiry manifest: %w", err)
	}
	return signedInstructionExpiryManifest{
		Manifest: append(json.RawMessage(nil), manifestBytes...),
		Signature: detached,
	}, nil
}
