package main

import (
    "bytes"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "strings"
    "time"

    "golang.org/x/crypto/ssh"
)

type setupEndpointCertificateRetirementRequest struct {
    DeviceID string `json:"device_id"`
    RotationID string `json:"rotation_id"`
}

type setupEndpointCertificateRetirementEvidence struct {
    Status string `json:"status"`
    DeviceID string `json:"device_id"`
    RotationID string `json:"rotation_id"`
    PreviousCertificatePEM string `json:"previous_certificate_chain_pem"`
    PreviousSerialNumber string `json:"previous_serial_number"`
    PreviousFingerprint string `json:"previous_fingerprint_sha256"`
    ReplacementFingerprint string `json:"replacement_fingerprint_sha256"`
    FinalizedAt string `json:"finalized_at"`
    RollbackDeadline string `json:"rollback_deadline"`
}

func fetchEndpointCertificateRetirementEvidenceOverSSH(client *ssh.Client, token, deviceID, rotationID string) (setupEndpointCertificateRetirementEvidence, error) {
    var evidence setupEndpointCertificateRetirementEvidence
    if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) || !validSetupUUID(deviceID) || !validSetupUUID(rotationID) {
        return evidence, errors.New("verified SSH, scoped Maintenance capability and device/rotation IDs are required")
    }
    payload, err := json.Marshal(setupEndpointCertificateRetirementRequest{DeviceID: deviceID, RotationID: rotationID})
    if err != nil { return evidence, err }
    curl := "curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
        "--header \"Authorization: Bearer " + token + "\" --header \"Accept: application/json\" --header \"Content-Type: application/json\" " +
        "--data-binary @- \"https://$url_host:$https_port/api/v1/setup/device-certificate-rotation/retirement-evidence\""
    body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 1<<20)
    if err != nil { return evidence, fmt.Errorf("fetch finalized endpoint rotation evidence over verified HTTPS: %w", err) }
    decoder := json.NewDecoder(bytes.NewReader(body))
    decoder.DisallowUnknownFields()
    if err := decoder.Decode(&evidence); err != nil || decoder.Decode(new(any)) != io.EOF {
        return evidence, errors.New("Main Server returned malformed endpoint retirement evidence")
    }
    if evidence.Status != "eligible" || evidence.DeviceID != deviceID || evidence.RotationID != rotationID ||
        strings.TrimSpace(evidence.PreviousCertificatePEM) == "" || !validSetupFingerprint(evidence.PreviousFingerprint) ||
        !validSetupFingerprint(evidence.ReplacementFingerprint) || !validPositiveHexSerial(evidence.PreviousSerialNumber) ||
        strings.TrimSpace(evidence.FinalizedAt) == "" {
        return evidence, errors.New("Main Server returned incomplete or mismatched endpoint retirement evidence")
    }
    return evidence, nil
}

func validPositiveHexSerial(value string) bool {
    if len(value) == 0 || len(value) > 40 { return false }
    for _, char := range value {
        if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') && !(char >= 'A' && char <= 'F') { return false }
    }
    return true
}

func validSetupUUID(value string) bool {
    if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' { return false }
    for i, char := range value {
        if i == 8 || i == 13 || i == 18 || i == 23 { continue }
        if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') && !(char >= 'A' && char <= 'F') { return false }
    }
    return true
}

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