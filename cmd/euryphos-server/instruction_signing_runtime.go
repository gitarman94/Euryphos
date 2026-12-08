package main

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/gitarman94/euryphos/internal/signing"
)

type instructionSigningKeyReader interface {
	ReadInstructionSigningKey(keyID string) (*mldsa.PrivateKey, error)
}

type instructionSigningRegistryReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type signedInstructionExpiry struct {
	Manifest  []byte
	Signature signing.DetachedSignature
}

// signActiveInstructionExpiry always selects the signer from the Server's
// active trusted-key registry. The protected private seed is never loaded
// from SQLite, a job payload, environment value or signature envelope.
func signActiveInstructionExpiryWithStore(ctx context.Context, registry instructionSigningRegistryReader,
	store instructionSigningKeyReader, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
	if ctx == nil || registry == nil || store == nil {
		return signedInstructionExpiry{}, errors.New("instruction signing requires request context, Server database and protected key store")
	}
	var keyID, algorithm, fingerprint string
	var registeredPublicKey []byte
	if err := registry.QueryRowContext(ctx, `SELECT key_id,algorithm,public_key,fingerprint_sha256
		FROM instruction_signing_keys WHERE status='active'`).Scan(
		&keyID, &algorithm, &registeredPublicKey, &fingerprint); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return signedInstructionExpiry{}, errors.New("no active instruction signing key is registered")
		}
		return signedInstructionExpiry{}, fmt.Errorf("load active instruction signer registry record: %w", err)
	}
	if algorithm != signing.Algorithm {
		return signedInstructionExpiry{}, fmt.Errorf("active instruction signer algorithm must be %s", signing.Algorithm)
	}

	registeredDigest := sha256.Sum256(registeredPublicKey)
	if fingerprint != hex.EncodeToString(registeredDigest[:]) {
		return signedInstructionExpiry{}, errors.New("active instruction signer registry fingerprint does not match its public key")
	}
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA87(), registeredPublicKey); err != nil {
		return signedInstructionExpiry{}, fmt.Errorf("active instruction signer registry public key is invalid: %w", err)
	}

	privateKey, err := store.ReadInstructionSigningKey(keyID)
	if err != nil {
		return signedInstructionExpiry{}, fmt.Errorf("read active instruction signer %q from protected PKI storage: %w", keyID, err)
	}
	if privateKey == nil || privateKey.PublicKey().Parameters().String() != signing.Algorithm {
		return signedInstructionExpiry{}, errors.New("protected instruction signer is not an ML-DSA-87 private key")
	}
	actualPublicKey := privateKey.PublicKey().Bytes()
	if !bytes.Equal(actualPublicKey, registeredPublicKey) {
		return signedInstructionExpiry{}, errors.New("active instruction signer public key does not match the registered trusted public key")
	}

	manifestBytes, detached, err := signing.SignInstructionExpiry(privateKey, keyID, manifest)
	if err != nil {
		return signedInstructionExpiry{}, fmt.Errorf("sign canonical instruction expiry manifest: %w", err)
	}
	return signedInstructionExpiry{Manifest: manifestBytes, Signature: detached}, nil
}
