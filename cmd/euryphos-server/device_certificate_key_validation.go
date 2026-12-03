package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

func validateActiveDeviceCertificateChain(chainPEM []byte, expectedFingerprint string) error {
	leaf, err := parseDeviceCertificateChainLeaf(chainPEM)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(leaf.Raw)
	if !strings.EqualFold(hex.EncodeToString(digest[:]), expectedFingerprint) {
		return errors.New("stored active device certificate chain does not match its registered fingerprint")
	}
	return nil
}

func validateDeviceCertificateRenewalUsesNewKey(csrPEM, activeChainPEM []byte) error {
	csr, err := parseDeviceRenewalCSR(csrPEM)
	if err != nil {
		return fmt.Errorf("parse device renewal CSR: %w", err)
	}
	activeLeaf, err := parseDeviceCertificateChainLeaf(activeChainPEM)
	if err != nil {
		return fmt.Errorf("parse active device certificate: %w", err)
	}
	same, err := equalCertificatePublicKeys(csr.PublicKey, activeLeaf.PublicKey)
	if err != nil {
		return err
	}
	if same {
		return errors.New("device certificate renewal must use a newly generated key pair")
	}
	return nil
}

func validateIssuedDeviceCertificateMatchesCSR(csrPEM, issuedChainPEM []byte) error {
	csr, err := parseDeviceRenewalCSR(csrPEM)
	if err != nil {
		return fmt.Errorf("parse device renewal CSR: %w", err)
	}
	issuedLeaf, err := parseDeviceCertificateChainLeaf(issuedChainPEM)
	if err != nil {
		return fmt.Errorf("parse issued device certificate: %w", err)
	}
	same, err := equalCertificatePublicKeys(csr.PublicKey, issuedLeaf.PublicKey)
	if err != nil {
		return err
	}
	if !same {
		return errors.New("issued device certificate public key does not match the renewal CSR")
	}
	return nil
}

func parseDeviceRenewalCSR(csrPEM []byte) (*x509.CertificateRequest, error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, errors.New("device renewal CSR PEM is invalid")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, err
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, fmt.Errorf("device renewal CSR signature is invalid: %w", err)
	}
	return csr, nil
}

func parseDeviceCertificateChainLeaf(chainPEM []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(chainPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("device certificate chain does not begin with a certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	return leaf, nil
}

func equalCertificatePublicKeys(left, right any) (bool, error) {
	leftDER, err := x509.MarshalPKIXPublicKey(left)
	if err != nil {
		return false, fmt.Errorf("marshal renewal CSR public key: %w", err)
	}
	rightDER, err := x509.MarshalPKIXPublicKey(right)
	if err != nil {
		return false, fmt.Errorf("marshal device certificate public key: %w", err)
	}
	return bytes.Equal(leftDER, rightDER), nil
}
