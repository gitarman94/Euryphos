package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var setupMaintenanceHandoffCodePattern = regexp.MustCompile("^[a-f0-9]{64}$")
var setupMaintenanceUUIDPattern = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

type setupHandoffState struct {
	DeploymentID string `json:"deployment_id"`
	MasterNodeID string `json:"master_node_id"`
	IssuedBy     string `json:"issued_by"`
	RedeemedAt   time.Time `json:"redeemed_at"`
	TargetHost   string `json:"target_host"`
	HostKey       string    `json:"host_key_fingerprint"`
	AuditExpiresAt time.Time `json:"audit_expires_at"`
	AuditToken    string    `json:"-"`
	InventoryExpiresAt time.Time `json:"inventory_expires_at"`
	InventoryToken string `json:"-"`
}

type setupHandoffRedemption struct {
	Status       string `json:"status"`
	DeploymentID string `json:"deployment_id"`
	MasterNodeID string `json:"master_node_id"`
	IssuedBy     string `json:"issued_by"`
	RedeemedAt   string `json:"redeemed_at"`
	AuditToken   string `json:"audit_token"`
	AuditExpiresAt string `json:"audit_expires_at"`
	InventoryToken string `json:"inventory_token"`
	InventoryExpiresAt string `json:"inventory_expires_at"`
}

// redeemMaintenanceSetupHandoffOverSSH redeems a one-time maintenance handoff over the verified SSH connection.
func redeemMaintenanceSetupHandoffOverSSH(client *ssh.Client, code string) (setupHandoffRedemption, int, error) {
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(code) {
		return setupHandoffRedemption{}, 0, errors.New("a connected verified SSH session and valid handoff code are required")
	}
	requestPayload, err := remoteMasterHTTPSBearerPayload(code, nil)
	if err != nil {
		return setupHandoffRedemption{}, 0, err
	}
	curl := "curl --config \"$authorization_file\" --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Accept: application/json\" " +
		"\"https://$url_host:$https_port/api/v1/setup/handoff/redeem\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommandWithBearer(curl), requestPayload, 64<<10)
	if err != nil {
		return setupHandoffRedemption{}, 0, fmt.Errorf("redeem Maintenance handoff over verified HTTPS: %w", err)
	}
	var result setupHandoffRedemption
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil || decoder.Decode(new(any)) != io.EOF {
		return setupHandoffRedemption{}, http.StatusBadGateway, errors.New("Master returned an invalid handoff response")
	}
	if result.Status != "redeemed" || strings.TrimSpace(result.DeploymentID) == "" ||
		strings.TrimSpace(result.MasterNodeID) == "" || strings.TrimSpace(result.RedeemedAt) == "" {
		return setupHandoffRedemption{}, http.StatusBadGateway, errors.New("Master returned an incomplete handoff response")
	}
	return result, http.StatusOK, nil
}

type setupRetiredDeviceCertificate struct {
	RotationID string `json:"rotation_id"`
	DeviceID string `json:"device_id"`
	Hostname string `json:"hostname,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	IssuedAt time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	FinalizedAt time.Time `json:"finalized_at"`
	CertificateChainPEM string `json:"certificate_chain_pem"`
	PrivateKeyIncluded bool `json:"private_key_included"`
	RetirementState string `json:"retirement_state"`
	RevocationStatus string `json:"revocation_status"`
}

type setupRetiredDeviceCertificatePage struct {
	Items []setupRetiredDeviceCertificate `json:"items"`
	Count int `json:"count"`
	Total int `json:"total"`
	Page int `json:"page"`
	PageSize int `json:"page_size"`
	HasMore bool `json:"has_more"`
}

// fetchMaintenanceRetiredDeviceCertificatesOverSSH reads only the scoped
// retired-device inventory over the paired, host-key-verified SSH tunnel.
func fetchMaintenanceRetiredDeviceCertificatesOverSSH(client *ssh.Client, token string, page, pageSize int, rotationID string) (setupRetiredDeviceCertificatePage, error) {
	var result setupRetiredDeviceCertificatePage
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) ||
		page < 1 || page > 1000000 || pageSize < 1 || pageSize > 100 {
		return result, errors.New("a verified SSH session, inventory capability and valid page are required")
	}
	query := fmt.Sprintf("?page=%d&page_size=%d", page, pageSize)
	if rotationID != "" {
		if !setupMaintenanceUUIDPattern.MatchString(rotationID) {
			return result, errors.New("retired certificate rotation ID is invalid")
		}
		query += "&rotation_id=" + rotationID
	}
	requestPayload, err := remoteMasterHTTPSBearerPayload(token, nil)
	if err != nil {
		return result, err
	}
	curl := "curl --config \"$authorization_file\" --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Accept: application/json\" " +
		"\"https://$url_host:$https_port/api/v1/setup/pki-inventory/retired-device-certificates" + query + "\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommandWithBearer(curl), requestPayload, 1<<20)
	if err != nil {
		return result, fmt.Errorf("fetch retired endpoint certificate inventory over verified HTTPS: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil || decoder.Decode(new(any)) != io.EOF {
		return setupRetiredDeviceCertificatePage{}, errors.New("Master returned an invalid retired endpoint certificate inventory")
	}
	if result.Page != page || result.PageSize != pageSize || result.Count != len(result.Items) ||
		result.Count > pageSize || result.Total < result.Count {
		return setupRetiredDeviceCertificatePage{}, errors.New("Master returned inconsistent retired endpoint certificate pagination")
	}
	for _, item := range result.Items {
		if !setupMaintenanceUUIDPattern.MatchString(item.RotationID) ||
			!setupMaintenanceUUIDPattern.MatchString(item.DeviceID) ||
			len(item.CertificateChainPEM) == 0 || len(item.CertificateChainPEM) > 32<<10 ||
			len(item.SerialNumber) == 0 || len(item.SerialNumber) > 40 ||
			len(item.FingerprintSHA256) != 64 || item.PrivateKeyIncluded ||
			item.RetirementState != "retired_previous_identity" ||
			(item.RevocationStatus != "not_revoked" && item.RevocationStatus != "revoked" &&
				item.RevocationStatus != "unavailable" && item.RevocationStatus != "invalid") {
			return setupRetiredDeviceCertificatePage{}, errors.New("Master returned invalid or private retired endpoint certificate material")
		}
		if rotationID != "" && item.RotationID != rotationID {
			return setupRetiredDeviceCertificatePage{}, errors.New("Master returned a different rotation than the requested retired identity")
		}
	}
	return result, nil
}

// fetchPairedRetiredDeviceCertificates requires the inventory capability to
// belong to the currently verified SSH target and remain within its expiry.
func (a *setupApp) fetchPairedRetiredDeviceCertificates(client *ssh.Client, state targetState, page, pageSize int, rotationID string) (setupRetiredDeviceCertificatePage, error) {
	var empty setupRetiredDeviceCertificatePage
	a.mu.Lock()
	handoff := a.handoff
	if handoff == nil || handoff.TargetHost != state.Host || handoff.HostKey != state.Fingerprint ||
		!setupMaintenanceHandoffCodePattern.MatchString(handoff.InventoryToken) ||
		!handoff.InventoryExpiresAt.After(time.Now().UTC()) {
		a.mu.Unlock()
		return empty, errors.New("pair Setup with Maintenance again to obtain a current retired-certificate inventory capability")
	}
	token := handoff.InventoryToken
	a.mu.Unlock()
	return fetchMaintenanceRetiredDeviceCertificatesOverSSH(client, token, page, pageSize, rotationID)
}

type setupPKIAuditEvent struct {
	EventID string `json:"event_id"`
	OperationID string `json:"operation_id"`
	Phase string `json:"phase"`
	Action string `json:"action"`
	TargetHost string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	Slot string `json:"slot,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	ReasonCode int `json:"reason_code,omitempty"`
	PriorCRLNumber string `json:"prior_crl_number"`
	ResultCRLNumber string `json:"result_crl_number,omitempty"`
	OccurredAt string `json:"occurred_at"`
	Outcome string `json:"outcome"`
}

type setupPKIAuditReceipt struct {
	Status string `json:"status"`
	EventID string `json:"event_id"`
	ReceiptID string `json:"receipt_id"`
	Duplicate bool `json:"duplicate"`
	RecordedAt string `json:"recorded_at"`
}

// setupPKIAuditEventID returns the stable identifier for a Setup PKI audit event.
func setupPKIAuditEventID(operationID, phase string) string {
	sum := sha256.Sum256([]byte(operationID + "\x00" + phase))
	return hex.EncodeToString(sum[:16])
}

// postMaintenancePKIAuditOverSSH submits a PKI audit record to the Server over verified SSH.
func postMaintenancePKIAuditOverSSH(client *ssh.Client, token string, event setupPKIAuditEvent) (setupPKIAuditReceipt, error) {
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) ||
		event.EventID != setupPKIAuditEventID(event.OperationID, event.Phase) {
		return setupPKIAuditReceipt{}, errors.New("a verified SSH session, scoped audit capability and valid event are required")
	}
	payload, err := json.Marshal(event)
	if err != nil { return setupPKIAuditReceipt{}, err }
	requestPayload, err := remoteMasterHTTPSBearerPayload(token, payload)
	if err != nil { return setupPKIAuditReceipt{}, err }
	curl := "curl --config \"$authorization_file\" --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Accept: application/json\" --header \"Content-Type: application/json\" " +
		"--data-binary @- \"https://$url_host:$https_port/api/v1/setup/pki-audit/receipt\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommandWithBearer(curl), requestPayload, 64<<10)
	if err != nil {
		return setupPKIAuditReceipt{}, fmt.Errorf("submit PKI audit receipt over verified HTTPS: %w", err)
	}
	var receipt setupPKIAuditReceipt
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil || decoder.Decode(new(any)) != io.EOF ||
		receipt.Status != "accepted" || receipt.EventID != event.EventID ||
		strings.TrimSpace(receipt.ReceiptID) == "" || strings.TrimSpace(receipt.RecordedAt) == "" {
		return setupPKIAuditReceipt{}, errors.New("Main Server returned an invalid central PKI audit receipt")
	}
	return receipt, nil
}

// remoteMasterHTTPSRequestOverSSH sends a verified request to the Master HTTPS API through SSH.
func remoteMasterHTTPSRequestOverSSH(client *ssh.Client, command string, payload []byte, maxOutput int) ([]byte, error) {
	if client == nil { return nil, errors.New("verified SSH client is required") }
	if maxOutput < 1 || maxOutput > 1<<20 { return nil, errors.New("HTTPS response limit is invalid") }
	session, err := client.NewSession()
	if err != nil { return nil, fmt.Errorf("open verified SSH session for HTTPS request: %w", err) }
	defer session.Close()
	var stdout, stderr boundedSetupPKIBuffer
	stdout.limit = maxOutput
	stderr.limit = 16 << 10
	session.Stdout = &stdout
	session.Stderr = &stderr
	if len(payload) == 0 {
		err = session.Run(command)
	} else {
		var stdin io.WriteCloser
		stdin, err = session.StdinPipe()
		if err == nil {
			if startErr := session.Start(command); startErr != nil {
				err = startErr
			} else {
				if _, writeErr := stdin.Write(payload); writeErr != nil { err = writeErr }
				if closeErr := stdin.Close(); err == nil { err = closeErr }
				if waitErr := session.Wait(); err == nil { err = waitErr }
			}
		}
	}
	if err != nil {
		detail := strings.TrimSpace(stderr.buffer.String())
		if detail != "" { return nil, fmt.Errorf("%s: %w", detail, err) }
		return nil, fmt.Errorf("remote HTTPS request failed: %w", err)
	}
	return append([]byte(nil), stdout.buffer.Bytes()...), nil
}

// submitMaintenancePKIAudit submits a validated maintenance PKI audit record.
func (a *setupApp) submitMaintenancePKIAudit(event setupPKIAuditEvent) (setupPKIAuditReceipt, error) {
	a.mu.Lock()
	target, handoff := a.target, a.handoff
	if target == nil || target.client == nil || !target.state.Connected || handoff == nil ||
		!target.state.ExistingInstallation || target.state.Host != handoff.TargetHost ||
		target.state.Fingerprint != handoff.HostKey || handoff.AuditToken == "" ||
		!handoff.AuditExpiresAt.After(time.Now().UTC()) {
		a.mu.Unlock()
		return setupPKIAuditReceipt{}, errors.New("pair Setup with Maintenance over the verified SSH host key before performing PKI changes")
	}
	client := target.client
	targetHost, hostKey := target.state.Host, target.state.Fingerprint
	deploymentID, masterNodeID, token := handoff.DeploymentID, handoff.MasterNodeID, handoff.AuditToken
	a.mu.Unlock()
	if event.TargetHost != targetHost || event.HostKeyFingerprint != hostKey ||
		strings.TrimSpace(deploymentID) == "" || strings.TrimSpace(masterNodeID) == "" {
		return setupPKIAuditReceipt{}, errors.New("PKI audit event does not match the verified paired deployment")
	}
	return postMaintenancePKIAuditOverSSH(client, token, event)
}

// redeemMaintenanceSetupHandoff redeems the one-time maintenance handoff code.
func (a *setupApp) redeemMaintenanceSetupHandoff(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Code string `json:"code"`
	}
	if !decodeSetupJSON(w, r, &input) {
		return
	}
	input.Code = strings.ToLower(strings.TrimSpace(input.Code))
	if !setupMaintenanceHandoffCodePattern.MatchString(input.Code) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "enter the complete 64-character one-time code from Maintenance"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected ||
		!target.state.ExistingInstallation || strings.TrimSpace(target.state.Fingerprint) == "" {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the existing Master and verify its SSH host key before pairing"})
		return
	}
	client, useSudo, targetSnapshot := target.client, target.useSudo, target.state
	a.mu.Unlock()

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not verify the deployment manifest over the paired SSH connection"})
		return
	}
	redeemed, statusCode, err := redeemMaintenanceSetupHandoffOverSSH(client, input.Code)
	if err != nil {
		status := http.StatusBadGateway
		if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
			status = http.StatusUnauthorized
		}
		writeSetup(w, status, apiResponse{"error": err.Error()})
		return
	}
	if redeemed.DeploymentID != manifest.DeploymentID || redeemed.MasterNodeID != manifest.MasterNodeID {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the handoff code belongs to a different Euryphos deployment"})
		return
	}

	redeemedAt, err := time.Parse(time.RFC3339Nano, redeemed.RedeemedAt)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "Master returned an invalid handoff timestamp"})
		return
	}
	auditExpiresAt, err := time.Parse(time.RFC3339Nano, redeemed.AuditExpiresAt)
	if err != nil || !auditExpiresAt.After(time.Now().UTC()) || !setupMaintenanceHandoffCodePattern.MatchString(redeemed.AuditToken) {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "Master returned an invalid or expired central audit capability"})
		return
	}
	inventoryExpiresAt, err := time.Parse(time.RFC3339Nano, redeemed.InventoryExpiresAt)
	if err != nil || !inventoryExpiresAt.After(time.Now().UTC()) ||
		!setupMaintenanceHandoffCodePattern.MatchString(redeemed.InventoryToken) {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "Master returned an invalid or expired retired-certificate inventory capability"})
		return
	}
	a.mu.Lock()
	if a.target != target || target.client != client || !target.state.Connected ||
		target.state.Fingerprint != targetSnapshot.Fingerprint {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during pairing; reconnect and request a new handoff code"})
		return
	}
	state := &setupHandoffState{
		DeploymentID: redeemed.DeploymentID, MasterNodeID: redeemed.MasterNodeID,
		IssuedBy: redeemed.IssuedBy, RedeemedAt: redeemedAt.UTC(),
		TargetHost: targetSnapshot.Host, HostKey: targetSnapshot.Fingerprint,
		AuditExpiresAt: auditExpiresAt.UTC(), AuditToken: redeemed.AuditToken,
		InventoryExpiresAt: inventoryExpiresAt.UTC(), InventoryToken: redeemed.InventoryToken,
	}
	a.handoff = state
	a.mu.Unlock()

	a.appendLog("Maintenance handoff redeemed over the verified SSH connection for deployment " + redeemed.DeploymentID + ".")
	writeSetup(w, http.StatusOK, apiResponse{"status": "paired", "handoff": state})
}
