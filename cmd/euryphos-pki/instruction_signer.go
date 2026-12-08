//go:build linux

package main

import (
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gitarman94/euryphos/internal/pki"
)

type instructionSigningKeyReceipt struct {
	Status            string `json:"status"`
	KeyID             string `json:"key_id"`
	Algorithm         string `json:"algorithm"`
	PublicKeyBase64   string `json:"public_key_base64"`
	PublicKeySHA256   string `json:"public_key_sha256"`
}

// runEnsureInstructionSigningKey is a root-only setup helper. The private
// seed stays in the protected PKI store; stdout contains only public material.
// runEnsureInstructionSigningKeyFromStdin is the bounded, argument-free
// interface used by Setup. The key ID is data, never part of a shell command.
func runEnsureInstructionSigningKeyFromStdin() error {
	decoder := json.NewDecoder(io.LimitReader(os.Stdin, 4097))
	decoder.DisallowUnknownFields()
	var request struct {
		KeyID string `json:"key_id"`
	}
	if err := decoder.Decode(&request); err != nil {
		return fmt.Errorf("decode instruction signer request: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("instruction signer request must contain one JSON object")
	}
	if !validInstructionSignerKeyID(request.KeyID) {
		return errors.New("instruction signer key ID is invalid")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	receipt, err := loadOrCreateInstructionSigningKey(store, request.KeyID)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(receipt)
}

func validInstructionSignerKeyID(value string) bool {
	if len(value) < 1 || len(value) > 64 || strings.TrimSpace(value) != value {
		return false
	}
	for i, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || ((r == '-' || r == '_' || r == '.') && i > 0)) {
			return false
		}
	}
	return true
}

func runEnsureInstructionSigningKey(args []string) error {
	flags := flag.NewFlagSet("ensure-instruction-signing-key", flag.ContinueOnError)
	keyID := flags.String("key-id", "", "stable administrator-selected ML-DSA-87 key identifier")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || !validInstructionSignerKeyID(*keyID) {
		return errors.New("usage: euryphos-pki ensure-instruction-signing-key --key-id <stable-key-id>")
	}

	store, err := systemStore()
	if err != nil {
		return err
	}
	receipt, err := loadOrCreateInstructionSigningKey(store, *keyID)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(receipt)
}

// loadOrCreateInstructionSigningKey is idempotent for one administrator-
// selected key ID. It never replaces a present key and it only returns the
// public key bytes needed to establish the independent Agent trust record.
func loadOrCreateInstructionSigningKey(store *pki.ProtectedStore, keyID string) (instructionSigningKeyReceipt, error) {
	if store == nil {
		return instructionSigningKeyReceipt{}, errors.New("protected PKI store is required for the instruction signer")
	}
	if !validInstructionSignerKeyID(keyID) {
		return instructionSigningKeyReceipt{}, errors.New("instruction signer key ID is invalid")
	}

	existing, err := store.ReadInstructionSigningKey(keyID)
	if err == nil {
		return instructionSigningReceipt(keyID, "existing", existing)
	}
	if !isPKIPathMissing(err) {
		return instructionSigningKeyReceipt{}, fmt.Errorf("read existing protected instruction signer %q: %w", keyID, err)
	}

	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		return instructionSigningKeyReceipt{}, fmt.Errorf("generate ML-DSA-87 instruction signing key: %w", err)
	}
	if err := store.StoreInstructionSigningKey(keyID, privateKey); err != nil {
		// If another privileged Setup invocation won the no-overwrite race,
		// use its key only after re-reading and validating the protected file.
		racedKey, readErr := store.ReadInstructionSigningKey(keyID)
		if readErr == nil {
			return instructionSigningReceipt(keyID, "existing", racedKey)
		}
		return instructionSigningKeyReceipt{}, fmt.Errorf("store protected instruction signer %q: %w", keyID, err)
	}

	stored, err := store.ReadInstructionSigningKey(keyID)
	if err != nil {
		return instructionSigningKeyReceipt{}, fmt.Errorf("verify newly stored instruction signer %q: %w", keyID, err)
	}
	return instructionSigningReceipt(keyID, "created", stored)
}

func instructionSigningReceipt(keyID, status string, privateKey *mldsa.PrivateKey) (instructionSigningKeyReceipt, error) {
	if privateKey == nil || privateKey.PublicKey().Parameters().String() != "ML-DSA-87" {
		return instructionSigningKeyReceipt{}, errors.New("protected instruction signer is not an ML-DSA-87 private key")
	}
	publicKey := privateKey.PublicKey().Bytes()
	if len(publicKey) != mldsa.MLDSA87PublicKeySize {
		return instructionSigningKeyReceipt{}, fmt.Errorf("ML-DSA-87 public key must be %d bytes", mldsa.MLDSA87PublicKeySize)
	}
	fingerprint := sha256.Sum256(publicKey)
	return instructionSigningKeyReceipt{
		Status: status, KeyID: keyID, Algorithm: "ML-DSA-87",
		PublicKeyBase64: base64.StdEncoding.EncodeToString(publicKey),
		PublicKeySHA256: hex.EncodeToString(fingerprint[:]),
	}, nil
}
