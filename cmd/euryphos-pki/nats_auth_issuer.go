//go:build linux

package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

// loadOrCreateNATSAuthIssuerPublicKey loads or securely creates the public key for NATS authorization signing.
func loadOrCreateNATSAuthIssuerPublicKey(store *pki.ProtectedStore) (string, error) {
	if store == nil {
		return "", errors.New("protected PKI store is required for the NATS auth-callout issuer")
	}
	publicKey, err := loadNATSAuthIssuerPublicKey(store)
	if err == nil {
		return publicKey, nil
	}
	if !isPKIPathMissing(err) {
		return "", fmt.Errorf("read existing NATS auth-callout issuer: %w", err)
	}

	keyPair, err := nkeys.CreateAccount()
	if err != nil {
		return "", fmt.Errorf("create dedicated NATS auth-callout account key: %w", err)
	}
	defer keyPair.Wipe()
	seed, err := keyPair.Seed()
	if err != nil {
		return "", fmt.Errorf("export NATS auth-callout account seed: %w", err)
	}
	defer zero(seed)
	publicKey, err = keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		return "", errors.New("generated NATS auth-callout issuer is not an account NKey")
	}
	if err := store.StoreNATSAuthAccountSeed(seed); err != nil {
		// A concurrent setup operation may have installed the immutable seed
		// after the initial read. Re-read only; never overwrite it.
		if existing, readErr := loadNATSAuthIssuerPublicKey(store); readErr == nil {
			return existing, nil
		}
		return "", fmt.Errorf("store dedicated NATS auth-callout account seed: %w", err)
	}
	return publicKey, nil
}

// loadNATSAuthIssuerPublicKey loads and validates the stored NATS authorization public key.
func loadNATSAuthIssuerPublicKey(store *pki.ProtectedStore) (string, error) {
	if store == nil {
		return "", errors.New("protected PKI store is required for the NATS auth-callout issuer")
	}
	seed, err := store.ReadNATSAuthAccountSeed()
	if err != nil {
		return "", err
	}
	defer zero(seed)
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return "", fmt.Errorf("parse protected NATS auth-callout account seed: %w", err)
	}
	defer keyPair.Wipe()
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		return "", errors.New("protected NATS auth-callout key is not an account NKey")
	}
	return publicKey, nil
}

 // loadOrCreateNATSAuthEncryptionPublicKey loads or creates the protected
 // Curve25519 key used to encrypt NATS auth-callout requests and responses.
func loadOrCreateNATSAuthEncryptionPublicKey(store *pki.ProtectedStore) (string, error) {
	if store == nil {
		return "", errors.New("protected PKI store is required for the NATS auth-callout encryption key")
	}
	publicKey, err := loadNATSAuthEncryptionPublicKey(store)
	if err == nil {
		return publicKey, nil
	}
	if !isPKIPathMissing(err) {
		return "", fmt.Errorf("read existing NATS auth-callout encryption key: %w", err)
	}

	keyPair, err := nkeys.CreateCurveKeys()
	if err != nil {
		return "", fmt.Errorf("create NATS auth-callout Curve25519 key: %w", err)
	}
	defer keyPair.Wipe()
	seed, err := keyPair.Seed()
	if err != nil {
		return "", fmt.Errorf("export NATS auth-callout Curve25519 seed: %w", err)
	}
	defer zero(seed)
	publicKey, err = keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		return "", errors.New("generated NATS auth-callout encryption key is not a public curve key")
	}
	if err := store.StoreNATSAuthCurveSeed(seed); err != nil {
		if existing, readErr := loadNATSAuthEncryptionPublicKey(store); readErr == nil {
			return existing, nil
		}
		return "", fmt.Errorf("store NATS auth-callout Curve25519 seed: %w", err)
	}
	return publicKey, nil
}

// loadNATSAuthEncryptionPublicKey reads only the public half of the protected
// auth-callout encryption key for inclusion in the broker configuration.
func loadNATSAuthEncryptionPublicKey(store *pki.ProtectedStore) (string, error) {
	if store == nil {
		return "", errors.New("protected PKI store is required for the NATS auth-callout encryption key")
	}
	seed, err := store.ReadNATSAuthCurveSeed()
	if err != nil {
		return "", err
	}
	defer zero(seed)
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return "", fmt.Errorf("parse protected NATS auth-callout Curve25519 seed: %w", err)
	}
	defer keyPair.Wipe()
	publicKey, err := keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		return "", errors.New("protected NATS auth-callout key does not produce a public curve key")
	}
	return publicKey, nil
}

// loadNATSAuthEncryptionKeyPair loads the protected private key for the auth
// responder. The returned pair is owned by the caller and must be wiped.
func loadNATSAuthEncryptionKeyPair(store *pki.ProtectedStore) (nkeys.KeyPair, error) {
	if store == nil {
		return nil, errors.New("protected PKI store is required for the NATS auth-callout encryption key")
	}
	seed, err := store.ReadNATSAuthCurveSeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout Curve25519 seed: %w", err)
	}
	defer zero(seed)
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("parse protected NATS auth-callout Curve25519 seed: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout key does not produce a public curve key")
	}
	return keyPair, nil
}
