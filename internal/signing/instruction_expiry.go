package signing

import (
	"bytes"
	"crypto/mldsa"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// InstructionExpiryManifest is the versioned, device- and claim-bound
// absolute-expiry statement delivered with a Server-issued instruction.
// Its JSON field order is fixed by this struct and CanonicalInstructionExpiry
// returns the exact bytes that must be signed and delivered.
type InstructionExpiryManifest struct {
	Version   int    `json:"version"`
	DeviceID  string `json:"device_id"`
	JobID     string `json:"job_id"`
	ClaimID   string `json:"claim_id"`
	ExpiresAt string `json:"expires_at"`
}

func CanonicalInstructionExpiry(manifest InstructionExpiryManifest) ([]byte, error) {
	if err := validateInstructionExpiryManifest(manifest); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return nil, fmt.Errorf("encode canonical instruction expiry manifest: %w", err)
	}
	return encoded, nil
}

// SignInstructionExpiry signs the canonical manifest with the purpose-bound
// instruction context. The caller is responsible for selecting the currently
// active key from the trusted Server registry and loading it from protected
// storage; this helper never chooses a key from envelope metadata.
func SignInstructionExpiry(privateKey *mldsa.PrivateKey, keyID string, manifest InstructionExpiryManifest) ([]byte, DetachedSignature, error) {
	canonical, err := CanonicalInstructionExpiry(manifest)
	if err != nil {
		return nil, DetachedSignature{}, err
	}
	detached, err := Sign(privateKey, keyID, PurposeInstruction, canonical)
	if err != nil {
		return nil, DetachedSignature{}, err
	}
	return canonical, detached, nil
}

func validateInstructionExpiryManifest(manifest InstructionExpiryManifest) error {
	if manifest.Version != 1 {
		return fmt.Errorf("unsupported instruction expiry manifest version %d", manifest.Version)
	}
	for field, value := range map[string]string{
		"device_id": manifest.DeviceID,
		"job_id": manifest.JobID,
		"claim_id": manifest.ClaimID,
	} {
		if err := validateManifestIdentifier(field, value); err != nil {
			return err
		}
	}
	if len(manifest.ExpiresAt) == 0 || len(manifest.ExpiresAt) > 40 {
		return errors.New("instruction expiry timestamp must be a canonical UTC RFC3339Nano value")
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, manifest.ExpiresAt)
	if err != nil || expiresAt.UTC().Format(time.RFC3339Nano) != manifest.ExpiresAt {
		return errors.New("instruction expiry timestamp must be a canonical UTC RFC3339Nano value ending in Z")
	}
	return nil
}

func validateManifestIdentifier(field, value string) error {
	if value == "" || len(value) > 128 || strings.TrimSpace(value) != value {
		return fmt.Errorf("instruction manifest %s must contain 1 to 128 non-whitespace bytes", field)
	}
	for _, character := range value {
		if character < 0x21 || character > 0x7e {
			return fmt.Errorf("instruction manifest %s contains a non-printable or non-ASCII character", field)
		}
	}
	return nil
}

// VerifyCanonicalInstructionExpiry confirms a received byte slice is exactly
// the canonical serialization of the decoded manifest. This prevents field
// ambiguity and guarantees the signed bytes have one representation.
func VerifyCanonicalInstructionExpiry(encoded []byte, manifest InstructionExpiryManifest) error {
	canonical, err := CanonicalInstructionExpiry(manifest)
	if err != nil {
		return err
	}
	if !bytes.Equal(encoded, canonical) {
		return errors.New("instruction expiry manifest is not canonically encoded")
	}
	return nil
}
