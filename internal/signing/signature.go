// Package signing provides purpose-bound ML-DSA-87 detached signatures for
// Euryphos security manifests. It deliberately does not manage private keys,
// trust stores, signer rotation, or artifact delivery.
package signing

import (
	"crypto/mldsa"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	Algorithm           = "ML-DSA-87"
	SignatureVersion    = 1
	SignatureSize       = mldsa.MLDSA87SignatureSize
	MaxManifestBytes    = 1 << 20
	maxKeyIDBytes       = 64
	signatureContextTag = "euryphos"
)

type Purpose string

const (
	PurposePolicy          Purpose = "policy"
	PurposeInstruction     Purpose = "instruction"
	PurposeUpdateManifest  Purpose = "update-manifest"
	PurposeReleaseManifest Purpose = "release-manifest"
)

// DetachedSignature is metadata accompanying the exact manifest bytes that
// were signed. KeyID and Purpose are checked against caller-supplied expected
// values; untrusted envelope metadata never selects a trust key by itself.
type DetachedSignature struct {
	Version   int     `json:"version"`
	Algorithm string  `json:"algorithm"`
	KeyID     string  `json:"key_id"`
	Purpose   Purpose `json:"purpose"`
	Signature string  `json:"signature"`
}

// Sign creates a detached ML-DSA-87 signature over the exact manifest bytes.
// Callers must provide a deterministic/canonical manifest encoding. The
// purpose-specific FIPS 204 context prevents cross-purpose signature reuse.
func Sign(privateKey *mldsa.PrivateKey, keyID string, purpose Purpose, manifest []byte) (DetachedSignature, error) {
	if privateKey == nil {
		return DetachedSignature{}, errors.New("ML-DSA private key is required")
	}
	if privateKey.PublicKey().Parameters().String() != Algorithm {
		return DetachedSignature{}, fmt.Errorf("signing key must use %s", Algorithm)
	}
	if err := validateInputs(keyID, purpose, manifest); err != nil {
		return DetachedSignature{}, err
	}

	signature, err := privateKey.Sign(nil, manifest, &mldsa.Options{Context: signatureContext(keyID, purpose)})
	if err != nil {
		return DetachedSignature{}, fmt.Errorf("sign %s manifest with %s: %w", purpose, Algorithm, err)
	}
	if len(signature) != SignatureSize {
		return DetachedSignature{}, fmt.Errorf("unexpected %s signature length: got %d, want %d", Algorithm, len(signature), SignatureSize)
	}

	return DetachedSignature{
		Version:   SignatureVersion,
		Algorithm: Algorithm,
		KeyID:     keyID,
		Purpose:   purpose,
		Signature: base64.StdEncoding.EncodeToString(signature),
	}, nil
}

// Verify validates the detached signature against the caller-selected trusted
// public key, expected key identifier, and expected purpose.
func Verify(publicKey *mldsa.PublicKey, expectedKeyID string, expectedPurpose Purpose, manifest []byte, detached DetachedSignature) error {
	if publicKey == nil {
		return errors.New("ML-DSA public key is required")
	}
	if publicKey.Parameters().String() != Algorithm {
		return fmt.Errorf("verification key must use %s", Algorithm)
	}
	if err := validateInputs(expectedKeyID, expectedPurpose, manifest); err != nil {
		return err
	}
	if detached.Version != SignatureVersion {
		return fmt.Errorf("unsupported signature envelope version %d", detached.Version)
	}
	if detached.Algorithm != Algorithm {
		return fmt.Errorf("unsupported signature algorithm %q", detached.Algorithm)
	}
	if detached.KeyID != expectedKeyID {
		return errors.New("signature key identifier does not match the expected trusted key")
	}
	if detached.Purpose != expectedPurpose {
		return errors.New("signature purpose does not match the expected purpose")
	}

	signature, err := base64.StdEncoding.Strict().DecodeString(detached.Signature)
	if err != nil {
		return fmt.Errorf("decode detached signature: %w", err)
	}
	if len(signature) != SignatureSize {
		return fmt.Errorf("invalid %s signature length: got %d, want %d", Algorithm, len(signature), SignatureSize)
	}
	if base64.StdEncoding.EncodeToString(signature) != detached.Signature {
		return errors.New("detached signature is not canonical base64")
	}
	if err := mldsa.Verify(publicKey, manifest, signature, &mldsa.Options{Context: signatureContext(expectedKeyID, expectedPurpose)}); err != nil {
		return fmt.Errorf("verify %s %s manifest: %w", Algorithm, expectedPurpose, err)
	}
	return nil
}

func validateInputs(keyID string, purpose Purpose, manifest []byte) error {
	if len(keyID) == 0 || len(keyID) > maxKeyIDBytes {
		return fmt.Errorf("key identifier must contain 1 to %d bytes", maxKeyIDBytes)
	}
	for _, r := range keyID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			return errors.New("key identifier contains an unsupported character")
		}
	}
	switch purpose {
	case PurposePolicy, PurposeInstruction, PurposeUpdateManifest, PurposeReleaseManifest:
	default:
		return fmt.Errorf("unsupported manifest signature purpose %q", purpose)
	}
	if len(manifest) == 0 || len(manifest) > MaxManifestBytes {
		return fmt.Errorf("manifest size must be between 1 byte and %d bytes", MaxManifestBytes)
	}
	return nil
}

func signatureContext(keyID string, purpose Purpose) string {
	return signatureContextTag + "/v1/" + string(purpose) + "/" + keyID
}
