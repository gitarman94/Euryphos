//go:build linux

package pki

import (
	"bytes"
	"crypto/mldsa"
	"os"
	"path/filepath"
	"testing"
)

func TestProtectedStoreInstructionSigningKeyRoundTrip(t *testing.T) {
	store, root := newTestStore(t)
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreInstructionSigningKey("instruction-key-2026", privateKey); err != nil {
		t.Fatal(err)
	}

	directory := filepath.Join(root, servicesDirectory, instructionSigningDirectory)
	directoryInfo, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	if !directoryInfo.IsDir() || directoryInfo.Mode().Perm() != 0750 {
		t.Fatalf("instruction signing directory mode = %v, want 0750", directoryInfo.Mode().Perm())
	}
	path := instructionSigningKeyPath(root, "instruction-key-2026")
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != instructionSigningKeyMode {
		t.Fatalf("instruction signing key mode = %04o, want %04o", fileInfo.Mode().Perm(), instructionSigningKeyMode)
	}
	if fileInfo.Size() != mldsa.PrivateKeySize {
		t.Fatalf("stored private seed size = %d, want %d", fileInfo.Size(), mldsa.PrivateKeySize)
	}

	restored, err := store.ReadInstructionSigningKey("instruction-key-2026")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored.Bytes(), privateKey.Bytes()) {
		t.Fatal("restored instruction signing key does not match the original key")
	}

	manifest := []byte(`{"schema":1,"device_id":"device-a","job_id":"job-a","claim_id":"claim-a","expires_at":"2026-12-09T00:00:00Z"}`)
	signature, err := privateKey.Sign(nil, manifest, &mldsa.Options{Context: "euryphos/v1/instruction/instruction-key-2026"})
	if err != nil {
		t.Fatal(err)
	}
	if err := mldsa.Verify(restored.PublicKey(), manifest, signature,
		&mldsa.Options{Context: "euryphos/v1/instruction/instruction-key-2026"}); err != nil {
		t.Fatalf("signature made with stored key could not be verified: %v", err)
	}

	if err := store.StoreInstructionSigningKey("instruction-key-2026", privateKey); err == nil {
		t.Fatal("store replaced an existing instruction signing key")
	}
}

func TestProtectedStoreInstructionSigningKeyRejectsInvalidIDsAndParameters(t *testing.T) {
	store, _ := newTestStore(t)
	key, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "../escape", "two/parts", "has space", "bad#id", string(bytes.Repeat([]byte{'a'}, maxInstructionSigningKeyID+1))} {
		t.Run("id_"+id, func(t *testing.T) {
			if err := store.StoreInstructionSigningKey(id, key); err == nil {
				t.Fatalf("accepted invalid key ID %q", id)
			}
			if _, err := store.ReadInstructionSigningKey(id); err == nil {
				t.Fatalf("read accepted invalid key ID %q", id)
			}
		})
	}

	if err := store.StoreInstructionSigningKey("valid-key", nil); err == nil {
		t.Fatal("accepted a nil private key")
	}
	weakKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreInstructionSigningKey("wrong-parameters", weakKey); err == nil {
		t.Fatal("accepted a non-ML-DSA-87 private key")
	}
}

func TestProtectedStoreInstructionSigningKeyRejectsUnsafeStorage(t *testing.T) {
	store, root := newTestStore(t)
	key, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreInstructionSigningKey("safe-key", key); err != nil {
		t.Fatal(err)
	}

	directory := filepath.Join(root, servicesDirectory, instructionSigningDirectory)
	if err := os.Chmod(directory, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadInstructionSigningKey("safe-key"); err == nil {
		t.Fatal("read accepted a group/world-writable signing-key directory")
	}
	if err := os.Chmod(directory, 0750); err != nil {
		t.Fatal(err)
	}

	path := instructionSigningKeyPath(root, "safe-key")
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadInstructionSigningKey("safe-key"); err == nil {
		t.Fatal("read accepted a signing key with unsafe file permissions")
	}
}
