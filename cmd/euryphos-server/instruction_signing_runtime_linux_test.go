//go:build linux

package main

import (
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"strings"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/gitarman94/euryphos/internal/signing"
)

func newInstructionSigningRuntimeTestStore(t *testing.T) *pki.ProtectedStore {
	t.Helper()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(parent, "protected-pki")
	store, err := pki.NewProtectedStore(root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestSignActiveInstructionExpiryUsesRegistryAndProtectedPrivateKey(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "instruction-signer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := newInstructionSigningRuntimeTestStore(t)
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "master-instruction-key-2026"
	if err := store.StoreInstructionSigningKey(keyID, privateKey); err != nil {
		t.Fatal(err)
	}
	registerInstructionSigningRuntimeKey(t, db, keyID, privateKey.PublicKey().Bytes(), "active")

	now := time.Now().UTC()
	manifest := signing.InstructionExpiryManifest{
		Version: 1, DeviceID: "device_123", JobID: "job-123", ClaimID: "claim-123",
		ExpiresAt: now.Add(time.Hour).Format(time.RFC3339Nano),
	}
	result, err := signActiveInstructionExpiryWithStore(ctx, db, store, manifest)
	if err != nil {
		t.Fatalf("sign active instruction expiry: %v", err)
	}
	if result.Signature.KeyID != keyID || result.Signature.Purpose != signing.PurposeInstruction {
		t.Fatalf("signer identity/purpose mismatch: %+v", result.Signature)
	}
	if err := signing.Verify(privateKey.PublicKey(), keyID, signing.PurposeInstruction,
		result.Manifest, result.Signature); err != nil {
		t.Fatalf("returned exact manifest/signature pair did not verify: %v", err)
	}
	canonical, err := signing.CanonicalInstructionExpiry(manifest)
	if err != nil || string(canonical) != string(result.Manifest) {
		t.Fatalf("signed manifest was not canonical: %s error=%v", result.Manifest, err)
	}
}

func TestSignActiveInstructionExpiryRequiresOneMatchingActiveSigner(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "instruction-signer-missing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := newInstructionSigningRuntimeTestStore(t)
	manifest := signing.InstructionExpiryManifest{
		Version: 1, DeviceID: "device_123", JobID: "job-123", ClaimID: "claim-123",
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
	}
	if _, err := signActiveInstructionExpiryWithStore(ctx, db, store, manifest); err == nil {
		t.Fatal("signed without an active signer registry record")
	}

	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreInstructionSigningKey("signer-a", privateKey); err != nil {
		t.Fatal(err)
	}
	registerInstructionSigningRuntimeKey(t, db, "signer-a", privateKey.PublicKey().Bytes(), "retiring")
	if _, err := signActiveInstructionExpiryWithStore(ctx, db, store, manifest); err == nil {
		t.Fatal("signed with a retiring key when no active key existed")
	}
}

func TestSignActiveInstructionExpiryRejectsRegistryTamperAndProtectedKeyMismatch(t *testing.T) {
	for _, scenario := range []string{"fingerprint_mismatch", "protected_key_mismatch"} {
		t.Run(scenario, func(t *testing.T) {
			db, err := openDatabase(filepath.Join(t.TempDir(), "instruction-signer-"+scenario+".db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			store := newInstructionSigningRuntimeTestStore(t)
			protectedKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
			if err != nil {
				t.Fatal(err)
			}
			if err := store.StoreInstructionSigningKey("signer-a", protectedKey); err != nil {
				t.Fatal(err)
			}
			registeredKey := protectedKey
			if scenario == "protected_key_mismatch" {
				registeredKey, err = mldsa.GenerateKey(mldsa.MLDSA87())
				if err != nil {
					t.Fatal(err)
				}
			}
			registerInstructionSigningRuntimeKey(t, db, "signer-a", registeredKey.PublicKey().Bytes(), "active")
			if scenario == "fingerprint_mismatch" {
				if _, err := db.Exec("UPDATE instruction_signing_keys SET fingerprint_sha256=? WHERE key_id='signer-a'", strings.Repeat("0", 64)); err != nil {
					t.Fatal(err)
				}
			}
			manifest := signing.InstructionExpiryManifest{
				Version: 1, DeviceID: "device_123", JobID: "job-123", ClaimID: "claim-123",
				ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
			}
			if _, err := signActiveInstructionExpiryWithStore(ctx, db, store, manifest); err == nil {
				t.Fatal("signed despite an inconsistent trusted key record")
			}
		})
	}
}

func registerInstructionSigningRuntimeKey(t *testing.T, db *sql.DB, keyID string, publicKey []byte, status string) {
	t.Helper()
	digest := sha256.Sum256(publicKey)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(context.Background(), `INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
	) VALUES(?,?,?,?,?,?,?)`, keyID, signing.Algorithm, publicKey, hex.EncodeToString(digest[:]), status, now, now); err != nil {
		t.Fatal(err)
	}
}
