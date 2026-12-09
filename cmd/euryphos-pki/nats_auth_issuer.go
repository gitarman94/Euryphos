//go:build linux

package main

import (
	"errors"
	"fmt"
	"time"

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

// loadOrCreateNATSAuthXKeyPublicKey loads or securely creates the Curve NKey
// used by the broker to encrypt auth-callout requests to the responder.
func loadOrCreateNATSAuthXKeyPublicKey(store *pki.ProtectedStore) (string, error) {
	if store == nil {
		return "", errors.New("protected PKI store is required for the NATS auth-callout XKey")
	}
	seed, err := store.ReadNATSAuthXKeySeed()
	if err == nil {
		defer zero(seed)
		keyPair, parseErr := nkeys.FromCurveSeed(seed)
		if parseErr != nil {
			return "", fmt.Errorf("parse protected NATS auth-callout XKey seed: %w", parseErr)
		}
		defer keyPair.Wipe()
		publicKey, keyErr := keyPair.PublicKey()
		if keyErr != nil || !nkeys.IsValidPublicCurveKey(publicKey) {
			return "", errors.New("protected NATS auth-callout XKey is not a Curve NKey")
		}
		return publicKey, nil
	}
	if !isPKIPathMissing(err) {
		return "", fmt.Errorf("read existing NATS auth-callout XKey seed: %w", err)
	}

	keyPair, err := nkeys.CreateCurveKeys()
	if err != nil {
		return "", fmt.Errorf("create NATS auth-callout Curve XKey: %w", err)
	}
	defer keyPair.Wipe()
	seed, err = keyPair.Seed()
	if err != nil {
		return "", fmt.Errorf("export NATS auth-callout XKey seed: %w", err)
	}
	defer zero(seed)
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicCurveKey(publicKey) {
		return "", errors.New("generated NATS auth-callout XKey is not a Curve NKey")
	}
	if err := store.StoreNATSAuthXKeySeed(seed); err != nil {
		if existingSeed, readErr := store.ReadNATSAuthXKeySeed(); readErr == nil {
			defer zero(existingSeed)
			existing, parseErr := nkeys.FromCurveSeed(existingSeed)
			if parseErr == nil {
				defer existing.Wipe()
				if existingPublic, publicErr := existing.PublicKey(); publicErr == nil && nkeys.IsValidPublicCurveKey(existingPublic) {
					return existingPublic, nil
				}
			}
		}
		return "", fmt.Errorf("store dedicated NATS auth-callout XKey seed: %w", err)
	}
	return publicKey, nil
}

// loadNATSAuthResponderMaterial validates and loads the distinct static
// auth-callout responder identity. Its private key is never the Master
// application key and is stored in its own protected service slot.
func loadNATSAuthResponderMaterial(
	store *pki.ProtectedStore,
	deploymentID, nodeID string,
	trustBundlePEM, crlPEM []byte,
	now time.Time,
) (certificatePEM, privateKeyPEM []byte, xkeyPublicKey string, err error) {
	if store == nil {
		return nil, nil, "", errors.New("protected PKI store is required for the NATS auth-callout responder")
	}
	if now.IsZero() {
		return nil, nil, "", errors.New("NATS auth-callout responder validation time is required")
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	privateKeyPEM, err = store.ReadIdentityKey(identity)
	if err != nil {
		return nil, nil, "", fmt.Errorf("read protected NATS auth-callout responder key: %w", err)
	}
	certificatePEM, err = store.ReadIdentityCertificate(identity)
	if err != nil {
		zero(privateKeyPEM)
		return nil, nil, "", fmt.Errorf("read protected NATS auth-callout responder certificate: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(
		certificatePEM, privateKeyPEM, trustBundlePEM, crlPEM, identity, now,
	); err != nil {
		zero(privateKeyPEM)
		return nil, nil, "", fmt.Errorf("validate NATS auth-callout responder certificate and key: %w", err)
	}
	xkeyPublicKey, err = loadOrCreateNATSAuthXKeyPublicKey(store)
	if err != nil {
		zero(privateKeyPEM)
		return nil, nil, "", fmt.Errorf("load protected NATS auth-callout XKey: %w", err)
	}
	return certificatePEM, privateKeyPEM, xkeyPublicKey, nil
}

// loadNATSAuthXKey loads the protected NATS auth-callout Curve KeyPair for
// decrypting requests and encrypting responses. The caller must wipe it.
func loadNATSAuthXKey(store *pki.ProtectedStore) (nkeys.KeyPair, error) {
	if store == nil {
		return nil, errors.New("protected PKI store is required for the NATS auth-callout XKey")
	}
	seed, err := store.ReadNATSAuthXKeySeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout XKey seed: %w", err)
	}
	defer zero(seed)
	keyPair, err := nkeys.FromCurveSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("parse protected NATS auth-callout XKey seed: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicCurveKey(publicKey) {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout XKey is invalid")
	}
	return keyPair, nil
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
