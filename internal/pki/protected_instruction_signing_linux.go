//go:build linux

package pki

import (
	"crypto/mldsa"
	"errors"
	"fmt"
	"path/filepath"
)

const (
	instructionSigningKeyPrefix = "instruction-"
	instructionSigningKeySuffix = ".seed"
	instructionSigningKeyMode   = 0640
	maxInstructionSigningKeyID  = 64
)

// StoreInstructionSigningKey stores only the 32-byte ML-DSA-87 private seed.
// The directory and file are root-owned and readable by the Master service
// group. Setup/PKI helpers should call this from their privileged boundary;
// the running Master only needs ReadInstructionSigningKey.
func (s *ProtectedStore) StoreInstructionSigningKey(keyID string, privateKey *mldsa.PrivateKey) error {
	if s == nil {
		return errors.New("PKI store is not configured")
	}
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		return err
	}
	if privateKey == nil {
		return errors.New("ML-DSA instruction signing private key is required")
	}
	if privateKey.PublicKey().Parameters().String() != "ML-DSA-87" {
		return errors.New("instruction signing key must use ML-DSA-87")
	}

	seed := privateKey.Bytes()
	defer clear(seed)
	if len(seed) != mldsa.PrivateKeySize {
		return fmt.Errorf("ML-DSA private seed must be %d bytes", mldsa.PrivateKeySize)
	}
	if _, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), seed); err != nil {
		return fmt.Errorf("refuse invalid ML-DSA-87 instruction signing seed: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(instructionSigningKeyPath(s.rootPath, keyID), seed,
		s.rootUID, s.serviceGID, instructionSigningKeyMode)
}

// ReadInstructionSigningKey loads a protected ML-DSA-87 key by an
// administrator-selected key ID. The caller must select the ID from trusted
// configuration; instruction envelope metadata must never select this key.
func (s *ProtectedStore) ReadInstructionSigningKey(keyID string) (*mldsa.PrivateKey, error) {
	if s == nil {
		return nil, errors.New("PKI store is not configured")
	}
	if err := validateInstructionSigningKeyID(keyID); err != nil {
		return nil, err
	}
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	seed, err := readProtectedFile(instructionSigningKeyPath(s.rootPath, keyID),
		s.rootUID, s.serviceGID, instructionSigningKeyMode, mldsa.PrivateKeySize)
	if err != nil {
		return nil, fmt.Errorf("read protected ML-DSA-87 instruction signing key %q: %w", keyID, err)
	}
	defer clear(seed)
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
	if err != nil {
		return nil, fmt.Errorf("parse protected ML-DSA-87 instruction signing key %q: %w", keyID, err)
	}
	return key, nil
}

func instructionSigningKeyPath(rootPath, keyID string) string {
	return filepath.Join(rootPath, servicesDirectory, instructionSigningDirectory,
		instructionSigningKeyPrefix+keyID+instructionSigningKeySuffix)
}

func validateInstructionSigningKeyID(keyID string) error {
	if len(keyID) == 0 || len(keyID) > maxInstructionSigningKeyID {
		return fmt.Errorf("instruction signing key ID must contain 1 to %d bytes", maxInstructionSigningKeyID)
	}
	for _, character := range keyID {
		if !(character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '.' || character == '_' || character == '-') {
			return errors.New("instruction signing key ID contains an unsupported character")
		}
	}
	return nil
}
