package signing

import (
	"bytes"
	"crypto/mldsa"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCanonicalInstructionExpiryManifest(t *testing.T) {
	expires := time.Date(2026, 12, 9, 12, 30, 0, 123000000, time.UTC)
	manifest := InstructionExpiryManifest{
		Version: 1, DeviceID: "device_123", JobID: "job-123",
		ClaimID: "claim-123", ExpiresAt: expires.Format(time.RFC3339Nano),
	}
	encoded, err := CanonicalInstructionExpiry(manifest)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"version":1,"device_id":"device_123","job_id":"job-123","claim_id":"claim-123","expires_at":"2026-12-09T12:30:00.123Z"}`
	if string(encoded) != expected {
		t.Fatalf("canonical manifest bytes = %s, want %s", encoded, expected)
	}
	if err := VerifyCanonicalInstructionExpiry(encoded, manifest); err != nil {
		t.Fatal(err)
	}

	reordered := []byte(`{"device_id":"device_123","version":1,"job_id":"job-123","claim_id":"claim-123","expires_at":"2026-12-09T12:30:00.123Z"}`)
	if err := VerifyCanonicalInstructionExpiry(reordered, manifest); err == nil {
		t.Fatal("accepted non-canonical field order")
	}
}

func TestSignInstructionExpiryUsesInstructionPurposeAndExactBytes(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	manifest := InstructionExpiryManifest{
		Version: 1, DeviceID: "device_123", JobID: "job-123", ClaimID: "claim-123",
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano),
	}
	encoded, detached, err := SignInstructionExpiry(privateKey, "server-key-2026", manifest)
	if err != nil {
		t.Fatal(err)
	}
	if detached.Purpose != PurposeInstruction || detached.KeyID != "server-key-2026" {
		t.Fatalf("unexpected detached signature metadata: %+v", detached)
	}
	if err := Verify(privateKey.PublicKey(), "server-key-2026", PurposeInstruction, encoded, detached); err != nil {
		t.Fatalf("signature did not verify against the exact canonical manifest: %v", err)
	}
	if err := Verify(privateKey.PublicKey(), "server-key-2026", PurposePolicy, encoded, detached); err == nil {
		t.Fatal("instruction signature was accepted for policy purpose")
	}
	mutated := bytes.Replace(encoded, []byte("job-123"), []byte("job-456"), 1)
	if err := Verify(privateKey.PublicKey(), "server-key-2026", PurposeInstruction, mutated, detached); err == nil {
		t.Fatal("modified manifest was accepted")
	}
	envelopeBytes, err := json.Marshal(detached)
	if err != nil || !strings.Contains(string(envelopeBytes), "server-key-2026") {
		t.Fatalf("marshal detached envelope: %s error=%v", envelopeBytes, err)
	}
}

func TestCanonicalInstructionExpiryRejectsInvalidFields(t *testing.T) {
	valid := InstructionExpiryManifest{
		Version: 1, DeviceID: "device_123", JobID: "job-123", ClaimID: "claim-123",
		ExpiresAt: "2026-12-09T12:30:00Z",
	}
	tests := []struct {
		name string
		mutate func(*InstructionExpiryManifest)
	}{
		{"wrong version", func(m *InstructionExpiryManifest) { m.Version = 2 }},
		{"empty device", func(m *InstructionExpiryManifest) { m.DeviceID = "" }},
		{"space in job", func(m *InstructionExpiryManifest) { m.JobID = "job 123" }},
		{"control in claim", func(m *InstructionExpiryManifest) { m.ClaimID = "claim\n123" }},
		{"offset timestamp", func(m *InstructionExpiryManifest) { m.ExpiresAt = "2026-12-09T12:30:00+00:00" }},
		{"noncanonical fractional seconds", func(m *InstructionExpiryManifest) { m.ExpiresAt = "2026-12-09T12:30:00.000000000Z" }},
		{"bad timestamp", func(m *InstructionExpiryManifest) { m.ExpiresAt = "tomorrow" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := valid
			test.mutate(&manifest)
			if _, err := CanonicalInstructionExpiry(manifest); err == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}
