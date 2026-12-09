//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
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

type endpointDeviceRevocationRequest struct {
	DeviceID             string `json:"device_id"`
	RotationID           string `json:"rotation_id"`
	CertificateChainPEM  string `json:"certificate_chain_pem"`
	SerialNumber         string `json:"serial_number"`
	FingerprintSHA256    string `json:"fingerprint_sha256"`
	ExpectedCRLNumber    string `json:"expected_crl_number"`
	ReasonCode           int    `json:"reason_code"`
}

type endpointDeviceRevocationResult struct {
	Status             string    `json:"status"`
	DeviceID           string    `json:"device_id"`
	RotationID         string    `json:"rotation_id"`
	SerialNumber       string    `json:"serial_number"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	CRLNumber          string    `json:"crl_number"`
	RevokedCount       int       `json:"revoked_count"`
	NextUpdate         time.Time `json:"next_update"`
}

// runRevokeEndpointDevice revokes a previous endpoint certificate supplied by
// Setup only after Setup has fetched finalized-rotation evidence from the
// paired Server. The helper independently validates the chain and identity.
func runRevokeEndpointDevice(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki revoke-endpoint-device < request.json")
	}
	var request endpointDeviceRevocationRequest
	if err := decodeEndpointDeviceRevocationRequest(os.Stdin, &request); err != nil {
		return err
	}
	store, issuer, key, err := loadCRLIssuer()
	if err != nil {
		return err
	}
	defer zero(key)
	result, err := revokeEndpointDeviceCertificate(store, issuer, key, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func decodeEndpointDeviceRevocationRequest(reader io.Reader, target *endpointDeviceRevocationRequest) error {
	payload, err := io.ReadAll(io.LimitReader(reader, maxRequestBytes+1))
	if err != nil {
		return err
	}
	if len(payload) == 0 || len(payload) > maxRequestBytes {
		return errors.New("endpoint revocation request is empty or exceeds the size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode endpoint revocation request: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("endpoint revocation request contains trailing JSON")
	}
	return nil
}

func revokeEndpointDeviceCertificate(
	store *pki.ProtectedStore, issuer, issuerKey []byte,
	request endpointDeviceRevocationRequest, now time.Time,
) (endpointDeviceRevocationResult, error) {
	var result endpointDeviceRevocationResult
	if store == nil || now.IsZero() || !validPKIUUID(request.DeviceID) || !validPKIUUID(request.RotationID) {
		return result, errors.New("protected store, validation time, device ID and rotation ID are required")
	}
	serial, ok := new(big.Int).SetString(strings.TrimSpace(request.SerialNumber), 16)
	if !ok || serial.Sign() <= 0 || len(serial.Bytes()) > 20 {
		return result, errors.New("previous endpoint certificate serial must be positive hexadecimal")
	}
	fingerprint := strings.ToUpper(strings.TrimSpace(request.FingerprintSHA256))
	if len(fingerprint) != 64 {
		return result, errors.New("previous endpoint certificate fingerprint must be SHA-256 hex")
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return result, errors.New("previous endpoint certificate fingerprint must be SHA-256 hex")
	}
	if strings.TrimSpace(request.ExpectedCRLNumber) == "" ||
		request.ReasonCode < 0 || request.ReasonCode > 10 || request.ReasonCode == 7 || request.ReasonCode == 8 {
		return result, errors.New("expected CRL number and valid revocation reason are required")
	}
	if len(request.CertificateChainPEM) == 0 || len(request.CertificateChainPEM) > pki.MaxPEMBytes {
		return result, errors.New("previous endpoint certificate chain is empty or oversized")
	}
	current, err := store.ReadCertificateRevocationList()
	if err != nil {
		return result, fmt.Errorf("read current internal CRL: %w", err)
	}
	meta, err := pki.InspectCertificateRevocationList(issuer, current, now)
	if err != nil {
		return result, fmt.Errorf("current CRL is not usable for endpoint revocation: %w", err)
	}
	if meta.Number != request.ExpectedCRLNumber {
		return result, errors.New("CRL number changed after review; create a new revocation review")
	}
	chain, err := parsePEMCertificateChain([]byte(request.CertificateChainPEM))
	if err != nil || len(chain) != 2 {
		return result, errors.New("previous endpoint certificate must contain exactly its leaf and issuing intermediate")
	}
	leaf, issuingIntermediate := chain[0], chain[1]
	issuerBlock, _ := pem.Decode(issuer)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" {
		return result, errors.New("installed Euryphos issuing intermediate is malformed")
	}
	installedIssuer, err := x509.ParseCertificate(issuerBlock.Bytes)
	if err != nil || !bytes.Equal(issuingIntermediate.Raw, installedIssuer.Raw) {
		return result, errors.New("previous endpoint certificate is not chained to the installed Euryphos intermediate")
	}
	if leaf.IsCA || leaf.CheckSignatureFrom(installedIssuer) != nil ||
		leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || len(leaf.ExtKeyUsage) != 1 ||
		leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		!now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil ||
		leaf.URIs[0].String() != "urn:euryphos:device:"+request.DeviceID {
		return result, errors.New("previous certificate is not a current endpoint-device client identity for the reviewed device")
	}
	digest := sha256.Sum256(leaf.Raw)
	actualFingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	if leaf.SerialNumber.Cmp(serial) != 0 || actualFingerprint != fingerprint {
		return result, errors.New("previous endpoint certificate serial or fingerprint does not match the reviewed evidence")
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuer, current, now); err != nil {
		return result, fmt.Errorf("previous endpoint certificate is not eligible for revocation: %w", err)
	}
	candidate, err := appendRevocationsToCRL(issuer, issuerKey, current, []string{serial.Text(16)}, request.ReasonCode, now)
	if err != nil {
		return result, err
	}
	if err := store.StoreCertificateRevocationList(candidate, now); err != nil {
		return result, err
	}
	updated, err := pki.InspectCertificateRevocationList(issuer, candidate, now)
	if err != nil || !crlContainsSerial(candidate, serial) {
		return result, errors.New("updated signed CRL did not confirm the previous endpoint certificate serial")
	}
	return endpointDeviceRevocationResult{
		Status: "revoked", DeviceID: request.DeviceID, RotationID: request.RotationID,
		SerialNumber: strings.ToUpper(serial.Text(16)), FingerprintSHA256: actualFingerprint,
		CRLNumber: updated.Number, RevokedCount: updated.RevokedCount, NextUpdate: updated.NextUpdate,
	}, nil
}

func validPKIUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(decoded) == 16
}
