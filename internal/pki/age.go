package pki

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
)

const (
	OfflineRootExportMaxBytes = 2 << 20
	offlineRootPlaintextMax   = 64 << 10
	offlineRootScryptFactor   = 18
	offlineRootScryptMax      = 22
)

// EncryptOfflineRootKey creates an age v1 passphrase-encrypted PKCS#8 export.
// The caller owns the passphrase and must not persist it in Euryphos state.
func EncryptOfflineRootKey(privateKeyPEM []byte, passphrase string) ([]byte, error) {
	if len(privateKeyPEM) == 0 || len(privateKeyPEM) > offlineRootPlaintextMax {
		return nil, errors.New("offline root key is empty or exceeds the size limit")
	}
	if passphrase == "" {
		return nil, errors.New("offline root export passphrase is required")
	}
	if _, err := parsePrivateKey(privateKeyPEM); err != nil {
		return nil, fmt.Errorf("offline root key is invalid: %w", err)
	}
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, fmt.Errorf("initialize offline root encryption: %w", err)
	}
	recipient.SetWorkFactor(offlineRootScryptFactor)
	var encrypted bytes.Buffer
	writer, err := age.Encrypt(&encrypted, recipient)
	if err != nil {
		return nil, fmt.Errorf("encrypt offline root key: %w", err)
	}
	if _, err := writer.Write(privateKeyPEM); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("write encrypted offline root key: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("finish encrypted offline root key: %w", err)
	}
	if encrypted.Len() > OfflineRootExportMaxBytes {
		return nil, errors.New("encrypted offline root export exceeds the size limit")
	}
	return encrypted.Bytes(), nil
}

// DecryptOfflineRootKey bounds the encrypted and plaintext input sizes and
// caps untrusted scrypt parameters before password-based key derivation.
func DecryptOfflineRootKey(encrypted []byte, passphrase string) ([]byte, error) {
	if len(encrypted) == 0 || len(encrypted) > OfflineRootExportMaxBytes {
		return nil, errors.New("offline root export is empty or exceeds the size limit")
	}
	if passphrase == "" {
		return nil, errors.New("offline root export passphrase is required")
	}
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, fmt.Errorf("initialize offline root decryption: %w", err)
	}
	identity.SetMaxWorkFactor(offlineRootScryptMax)
	reader, err := age.Decrypt(bytes.NewReader(encrypted), identity)
	if err != nil {
		return nil, errors.New("offline root export could not be decrypted")
	}
	plain, err := io.ReadAll(io.LimitReader(reader, offlineRootPlaintextMax+1))
	if err != nil {
		zeroBytes(plain)
		return nil, errors.New("offline root export could not be decrypted")
	}
	if len(plain) == 0 || len(plain) > offlineRootPlaintextMax {
		zeroBytes(plain)
		return nil, errors.New("decrypted offline root key is empty or exceeds the size limit")
	}
	if _, err := parsePrivateKey(plain); err != nil {
		zeroBytes(plain)
		return nil, errors.New("decrypted offline root export does not contain a valid private key")
	}
	return plain, nil
}

// zeroBytes clears sensitive bytes from memory.
func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
