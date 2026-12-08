//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/gitarman94/euryphos/internal/signing"
)

func TestSignInstructionExpiryManifestUsesActiveProtectedSigner(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "device_signer_test", "approved", "device-token", nil)
	defer cleanup()

	store, err := pki.NewProtectedStore(filepath.Join(t.TempDir(), "pki"), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "master-instruction-2026"
	if err := store.StoreInstructionSigningKey(keyID, privateKey); err != nil {
		t.Fatal(err)
	}
	server.instructionSigningKeyReader = store

	publicKey := privateKey.PublicKey().Bytes()
	fingerprint := sha256.Sum256(publicKey)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at,activated_at
	) VALUES(?, 'ML-DSA-87', ?, ?, 'active', ?, ?, ?)`,
		keyID, publicKey, hex.EncodeToString(fingerprint[:]), now, now, now); err != nil {
		t.Fatal(err)
	}

	expiresAt := time.Now().UTC().Add(15 * time.Minute)
	result, err := server.signInstructionExpiryManifest(
		context.Background(),
		"device_signer_test",
		"4fc1ef7e-5b41-4c80-bb92-52e79cf5e9c0",
		"25eb4268-2c4d-4524-b199-7d2b0d7c04a8",
		expiresAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Signature.KeyID != keyID || result.Signature.Purpose != signing.PurposeInstruction ||
		result.Signature.Algorithm != signing.Algorithm || result.Signature.Version != signing.SignatureVersion {
		t.Fatalf("unexpected instruction expiry signature metadata: %+v", result.Signature)
	}

	var manifest instructionExpiryManifestV1
	if err := json.Unmarshal(result.Manifest, &manifest); err != nil {
		t.Fatalf("decode signed manifest: %v", err)
	}
	canonical, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(canonical, result.Manifest) {
		t.Fatalf("manifest bytes are not canonical: %s", result.Manifest)
	}
	if manifest.ManifestVersion != instructionExpiryManifestVersion ||
		manifest.DeviceID != "device_signer_test" ||
		manifest.JobID != "4fc1ef7e-5b41-4c80-bb92-52e79cf5e9c0" ||
		manifest.ClaimID != "25eb4268-2c4d-4524-b199-7d2b0d7c04a8" ||
		manifest.ExpiresAt != expiresAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("signed manifest identity/expiry does not match request: %+v", manifest)
	}

	registeredPublicKey, err := mldsa.NewPublicKey(mldsa.MLDSA87(), publicKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := signing.Verify(registeredPublicKey, keyID, signing.PurposeInstruction, result.Manifest, result.Signature); err != nil {
		t.Fatalf("signature made by protected active key failed verification: %v", err)
	}
	tampered := bytes.Replace(result.Manifest, []byte("device_signer_test"), []byte("device_signer_fest"), 1)
	if err := signing.Verify(registeredPublicKey, keyID, signing.PurposeInstruction, tampered, result.Signature); err == nil {
		t.Fatal("signature verified after manifest device identity was changed")
	}
}

func TestSignInstructionExpiryManifestFailsClosedOnRegistryOrStoreMismatch(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "device_signer_mismatch", "approved", "device-token", nil)
	defer cleanup()

	store, err := pki.NewProtectedStore(t.TempDir(), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	protectedKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreInstructionSigningKey("mismatch-key", protectedKey); err != nil {
		t.Fatal(err)
	}
	server.instructionSigningKeyReader = store

	registeredKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	publicKey := registeredKey.PublicKey().Bytes()
	fingerprint := sha256.Sum256(publicKey)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
	) VALUES(?, 'ML-DSA-87', ?, ?, 'active', ?, ?)`,
		"mismatch-key", publicKey, hex.EncodeToString(fingerprint[:]), now, now); err != nil {
		t.Fatal(err)
	}
	_, err = server.signInstructionExpiryManifest(
		context.Background(), "device_signer_mismatch",
		"4fc1ef7e-5b41-4c80-bb92-52e79cf5e9c0",
		"25eb4268-2c4d-4524-b199-7d2b0d7c04a8",
		time.Now().UTC().Add(time.Minute),
	)
	if err == nil {
		t.Fatal("signed manifest despite protected key not matching active registry key")
	}
}

func TestSignInstructionExpiryManifestRejectsMissingKeyAndInvalidExpiry(t *testing.T) {
	server, cleanup := newDeviceCertificateTestServer(t, "device_signer_invalid", "approved", "device-token", nil)
	defer cleanup()
	store, err := pki.NewProtectedStore(t.TempDir(), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	server.instructionSigningKeyReader = store
	const (
		jobID = "4fc1ef7e-5b41-4c80-bb92-52e79cf5e9c0"
		claimID = "25eb4268-2c4d-4524-b199-7d2b0d7c04a8"
	)
	if _, err := server.signInstructionExpiryManifest(context.Background(), "device_signer_invalid", jobID, claimID, time.Now().UTC().Add(time.Minute)); err == nil {
		t.Fatal("signed an instruction without an active registry key")
	}
	if _, err := server.signInstructionExpiryManifest(context.Background(), "device_signer_invalid", jobID, claimID, time.Time{}); err == nil {
		t.Fatal("accepted a zero expiry time")
	}
	if _, err := server.signInstructionExpiryManifest(context.Background(), "device_signer_invalid", jobID, claimID, time.Now().UTC().Add(-time.Second)); err == nil {
		t.Fatal("accepted a past expiry time")
	}
	if _, err := server.signInstructionExpiryManifest(context.Background(), "../device", jobID, claimID, time.Now().UTC().Add(time.Minute)); err == nil {
		t.Fatal("accepted an unsafe device ID")
	}
	if _, err := server.signInstructionExpiryManifest(context.Background(), "device_signer_invalid", "bad-job-id", claimID, time.Now().UTC().Add(time.Minute)); err == nil {
		t.Fatal("accepted an invalid job ID")
	}
}
