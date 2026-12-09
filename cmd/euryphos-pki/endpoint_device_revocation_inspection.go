//go:build linux

package main

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type endpointDeviceRevocationInspectionRequest struct {
	SerialNumber string `json:"serial_number"`
}

type endpointDeviceRevocationInspectionResult struct {
	Status       string    `json:"status"`
	SerialNumber string    `json:"serial_number"`
	CRLNumber    string    `json:"crl_number"`
	RevokedCount int       `json:"revoked_count"`
	NextUpdate   time.Time `json:"next_update"`
}

// runInspectEndpointDeviceRevocation verifies the current signed CRL and reports
// whether one exact endpoint certificate serial is present. It does not load
// or expose the CA private key.
func runInspectEndpointDeviceRevocation(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki inspect-endpoint-device-revocation < request.json")
	}
	payload, err := io.ReadAll(io.LimitReader(os.Stdin, maxRequestBytes+1))
	if err != nil {
		return err
	}
	if len(payload) == 0 || len(payload) > maxRequestBytes {
		return errors.New("endpoint revocation inspection request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request endpointDeviceRevocationInspectionRequest
	if err := decoder.Decode(&request); err != nil {
		return fmt.Errorf("decode endpoint revocation inspection request: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("endpoint revocation inspection request contains trailing JSON")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	chain, err := store.ReadCAChain()
	if err != nil {
		return fmt.Errorf("read protected Euryphos issuing certificate: %w", err)
	}
	block, _ := pem.Decode(chain)
	if block == nil || block.Type != "CERTIFICATE" {
		return errors.New("protected Euryphos issuing certificate is malformed")
	}
	issuer, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse protected Euryphos issuing certificate: %w", err)
	}
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	result, err := inspectEndpointDeviceRevocation(store, issuerPEM, request.SerialNumber, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

// inspectEndpointDeviceRevocation checks one serial against the verified,
// current CRL. Expired or invalid CRLs fail closed.
func inspectEndpointDeviceRevocation(
	store *pki.ProtectedStore, issuerPEM []byte, serialText string, now time.Time,
) (endpointDeviceRevocationInspectionResult, error) {
	var result endpointDeviceRevocationInspectionResult
	if store == nil || len(issuerPEM) == 0 || now.IsZero() {
		return result, errors.New("protected store, issuing certificate and inspection time are required")
	}
	serial, ok := new(big.Int).SetString(strings.TrimSpace(serialText), 16)
	if !ok || serial.Sign() <= 0 || len(serial.Bytes()) > 20 {
		return result, errors.New("endpoint certificate serial must be positive hexadecimal")
	}
	crl, err := store.ReadCertificateRevocationList()
	if err != nil {
		return result, fmt.Errorf("read protected Euryphos CRL: %w", err)
	}
	meta, err := pki.InspectCertificateRevocationList(issuerPEM, crl, now)
	if err != nil {
		return result, fmt.Errorf("protected Euryphos CRL is not current and valid: %w", err)
	}
	status := "not_revoked"
	if crlContainsSerial(crl, serial) {
		status = "revoked"
	}
	return endpointDeviceRevocationInspectionResult{
		Status: status, SerialNumber: strings.ToUpper(serial.Text(16)),
		CRLNumber: meta.Number, RevokedCount: meta.RevokedCount, NextUpdate: meta.NextUpdate,
	}, nil
}
