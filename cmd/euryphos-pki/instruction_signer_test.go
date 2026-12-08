//go:build linux

package main

import (
	"strings"
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestLoadOrCreateInstructionSigningKeyIsIdempotentAndPublicOnly(t *testing.T) {
	store := newTestProtectedStore(t)
	const keyID = "master-instruction-2026"

	first, err := loadOrCreateInstructionSigningKey(store, keyID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "created" || first.KeyID != keyID || first.Algorithm != "ML-DSA-87" {
		t.Fatalf("unexpected initial instruction signer receipt: %+v", first)
	}
	publicKey, err := base64.StdEncoding.Strict().DecodeString(first.PublicKeyBase64)
	if err != nil {
		t.Fatalf("decode returned public key: %v", err)
	}
	if len(publicKey) != mldsa.MLDSA87PublicKeySize {
		t.Fatalf("returned public key size = %d, want %d", len(publicKey), mldsa.MLDSA87PublicKeySize)
	}
	fingerprint := sha256ForTest(publicKey)
	if first.PublicKeySHA256 != fingerprint {
		t.Fatalf("public key fingerprint = %q, want %q", first.PublicKeySHA256, fingerprint)
	}

	stored, err := store.ReadInstructionSigningKey(keyID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(publicKey, stored.PublicKey().Bytes()) {
		t.Fatal("returned public key does not match the protected private key")
	}

	encodedReceipt, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(publicKey, stored.Bytes()) || bytes.Contains(encodedReceipt, stored.Bytes()) {
		t.Fatal("helper receipt unexpectedly exposed private seed material")
	}

	second, err := loadOrCreateInstructionSigningKey(store, keyID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != "existing" || second.PublicKeyBase64 != first.PublicKeyBase64 ||
		second.PublicKeySHA256 != first.PublicKeySHA256 {
		t.Fatalf("idempotent initialization returned different public identity: first=%+v second=%+v", first, second)
	}
}

func TestLoadOrCreateInstructionSigningKeyRejectsInvalidInputs(t *testing.T) {
	store := newTestProtectedStore(t)
	for _, keyID := range []string{"", "../escape", "unsafe/id", "not a key"} {
		if _, err := loadOrCreateInstructionSigningKey(store, keyID); err == nil {
			t.Fatalf("accepted invalid instruction signer ID %q", keyID)
		}
	}
	if _, err := loadOrCreateInstructionSigningKey(nil, "valid-key"); err == nil {
		t.Fatal("accepted a nil protected store")
	}
	if err := runEnsureInstructionSigningKey(nil); err == nil {
		t.Fatal("CLI helper accepted a missing key ID")
	}
}

func TestInstructionSigningReceiptRejectsWrongParameterSet(t *testing.T) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := instructionSigningReceipt("wrong-key", "existing", key); err == nil {
		t.Fatal("returned an ML-DSA-65 key in an ML-DSA-87 receipt")
	}
}

func sha256ForTest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func TestInstructionSignerKeyIDRejectsPathAndShellCharacters(t *testing.T) {
	for _, valid := range []string{"signer-2026-01", "deployment.master_1", "key.v2"} {
		if err := validateInstructionSignerKeyID(valid); err != nil {
			t.Errorf("valid signer key ID %q rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "../escape", "key;id", "$(id)", "bad/key", "has space", strings.Repeat("a", 65)} {
		if err := validateInstructionSignerKeyID(invalid); err == nil {
			t.Errorf("unsafe signer key ID %q accepted", invalid)
		}
	}
}
