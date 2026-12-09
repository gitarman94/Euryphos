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
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type setupEndpointCertificateRetirementRequest struct {
	DeviceID   string `json:"device_id"`
	RotationID string `json:"rotation_id"`
}

type setupEndpointCertificateRetirementEvidence struct {
	Status                 string `json:"status"`
	DeviceID               string `json:"device_id"`
	RotationID             string `json:"rotation_id"`
	PreviousCertificatePEM string `json:"previous_certificate_chain_pem"`
	PreviousSerialNumber   string `json:"previous_serial_number"`
	PreviousFingerprint    string `json:"previous_fingerprint_sha256"`
	ReplacementFingerprint string `json:"replacement_fingerprint_sha256"`
	FinalizedAt            string `json:"finalized_at"`
	RollbackDeadline       string `json:"rollback_deadline"`
}

// fetchEndpointCertificateRetirementEvidenceOverSSH requests finalized rotation
// evidence through the verified SSH tunnel and the scoped Maintenance capability.
func fetchEndpointCertificateRetirementEvidenceOverSSH(client *ssh.Client, token, deviceID, rotationID string) (setupEndpointCertificateRetirementEvidence, error) {
	var evidence setupEndpointCertificateRetirementEvidence
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) ||
		!validSetupUUID(deviceID) || !validSetupUUID(rotationID) {
		return evidence, errors.New("verified SSH, scoped Maintenance capability and device/rotation IDs are required")
	}
	payload, err := json.Marshal(setupEndpointCertificateRetirementRequest{DeviceID: deviceID, RotationID: rotationID})
	if err != nil {
		return evidence, err
	}
	curl := "curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Authorization: Bearer " + token + "\" --header \"Accept: application/json\" --header \"Content-Type: application/json\" " +
		"--data-binary @- \"https://$url_host:$https_port/api/v1/setup/device-certificate-rotation/retirement-evidence\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 1<<20)
	if err != nil {
		return evidence, fmt.Errorf("fetch finalized endpoint rotation evidence over verified HTTPS: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&evidence); err != nil || decoder.Decode(new(any)) != io.EOF {
		return evidence, errors.New("Main Server returned malformed endpoint retirement evidence")
	}
	if err := validateEndpointCertificateRetirementEvidence(evidence, deviceID, rotationID, time.Now().UTC()); err != nil {
		return evidence, fmt.Errorf("Main Server endpoint retirement evidence failed local validation: %w", err)
	}
	return evidence, nil
}

// validateEndpointCertificateRetirementEvidence verifies public evidence before
// it is shown for approval or persisted in the workstation journal. Expiration
// of the previous leaf is intentionally allowed: retirement can occur later.
func validateEndpointCertificateRetirementEvidence(
	evidence setupEndpointCertificateRetirementEvidence,
	deviceID, rotationID string,
	now time.Time,
) error {
	if now.IsZero() || evidence.Status != "eligible" || evidence.DeviceID != deviceID ||
		evidence.RotationID != rotationID || !validSetupUUID(deviceID) || !validSetupUUID(rotationID) {
		return errors.New("evidence status or device/rotation binding is invalid")
	}
	if !validPositiveHexSerial(evidence.PreviousSerialNumber) ||
		!validSetupFingerprint(evidence.PreviousFingerprint) ||
		!validSetupFingerprint(evidence.ReplacementFingerprint) ||
		strings.EqualFold(evidence.PreviousFingerprint, evidence.ReplacementFingerprint) {
		return errors.New("previous or replacement certificate metadata is invalid")
	}
	finalizedAt, err := time.Parse(time.RFC3339Nano, evidence.FinalizedAt)
	if err != nil || finalizedAt.IsZero() || finalizedAt.After(now.Add(2*time.Minute)) {
		return errors.New("rotation finalization timestamp is invalid or in the future")
	}
	if _, err := time.Parse(time.RFC3339Nano, evidence.RollbackDeadline); err != nil {
		return errors.New("rotation rollback deadline is invalid")
	}
	if len(evidence.PreviousCertificatePEM) == 0 || len(evidence.PreviousCertificatePEM) > 64<<10 {
		return errors.New("previous endpoint certificate chain is empty or oversized")
	}
	certificates, err := parseSetupEndpointCertificateChain([]byte(evidence.PreviousCertificatePEM))
	if err != nil || len(certificates) != 2 {
		return errors.New("previous endpoint certificate chain must contain exactly its leaf and issuing intermediate")
	}
	leaf, issuer := certificates[0], certificates[1]
	if issuer.IsCA == false || leaf.IsCA || leaf.CheckSignatureFrom(issuer) != nil ||
		leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		now.Before(leaf.NotBefore) || finalizedAt.Before(leaf.NotBefore) ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil ||
		leaf.URIs[0].String() != "urn:euryphos:device:"+deviceID {
		return errors.New("previous certificate is not a valid endpoint-device client identity for the reviewed device")
	}
	serial, _ := new(big.Int).SetString(strings.TrimSpace(evidence.PreviousSerialNumber), 16)
	if serial == nil || leaf.SerialNumber.Cmp(serial) != 0 {
		return errors.New("previous endpoint certificate serial does not match the Server evidence")
	}
	digest := sha256.Sum256(leaf.Raw)
	fingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	if !strings.EqualFold(fingerprint, evidence.PreviousFingerprint) {
		return errors.New("previous endpoint certificate fingerprint does not match the Server evidence")
	}
	return nil
}

// parseSetupEndpointCertificateChain parses an exact leaf-plus-issuer PEM chain.
func parseSetupEndpointCertificateChain(data []byte) ([]*x509.Certificate, error) {
	remaining := bytes.TrimSpace(data)
	certificates := make([]*x509.Certificate, 0, 2)
	for len(remaining) > 0 {
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, errors.New("certificate chain contains non-certificate data")
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, errors.New("certificate chain contains malformed PEM")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("certificate chain contains malformed DER")
		}
		certificates = append(certificates, certificate)
		if len(certificates) > 2 {
			return nil, errors.New("certificate chain contains more than two certificates")
		}
		remaining = bytes.TrimSpace(rest)
	}
	if len(certificates) != 2 {
		return nil, errors.New("certificate chain must contain exactly two certificates")
	}
	return certificates, nil
}

// validPositiveHexSerial accepts only positive certificate serials of at most 20 bytes.
func validPositiveHexSerial(value string) bool {
	number, ok := new(big.Int).SetString(strings.TrimSpace(value), 16)
	return ok && number.Sign() > 0 && len(number.Bytes()) <= 20
}

// validSetupUUID checks the canonical UUID shape used by device and rotation IDs.
func validSetupUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	decoded, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(decoded) == 16
}

// fetchEndpointCertificateRetirementEvidence uses the verified Setup-to-Master
// Maintenance pairing. The scoped token is never returned to the browser.
func (a *setupApp) fetchEndpointCertificateRetirementEvidence(deviceID, rotationID string) (setupEndpointCertificateRetirementEvidence, error) {
	a.mu.Lock()
	target, handoff := a.target, a.handoff
	if target == nil || target.client == nil || !target.state.Connected || handoff == nil ||
		!target.state.ExistingInstallation || target.state.Host != handoff.TargetHost ||
		target.state.Fingerprint != handoff.HostKey || handoff.AuditToken == "" ||
		!handoff.AuditExpiresAt.After(time.Now().UTC()) {
		a.mu.Unlock()
		return setupEndpointCertificateRetirementEvidence{}, errors.New("pair Setup with Maintenance over the verified SSH host key before reviewing endpoint certificate retirement")
	}
	client, token := target.client, handoff.AuditToken
	a.mu.Unlock()
	return fetchEndpointCertificateRetirementEvidenceOverSSH(client, token, deviceID, rotationID)
}
