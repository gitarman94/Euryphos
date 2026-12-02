package main

import (
	"bufio"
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

type setupHandoffState struct {
	DeploymentID string `json:"deployment_id"`
	MasterNodeID string `json:"master_node_id"`
	IssuedBy     string `json:"issued_by"`
	RedeemedAt   time.Time `json:"redeemed_at"`
	TargetHost   string `json:"target_host"`
	HostKey       string    `json:"host_key_fingerprint"`
	AuditExpiresAt time.Time `json:"audit_expires_at"`
	AuditToken    string    `json:"-"`
}

type setupHandoffRedemption struct {
	Status       string `json:"status"`
	DeploymentID string `json:"deployment_id"`
	MasterNodeID string `json:"master_node_id"`
	IssuedBy     string `json:"issued_by"`
	RedeemedAt   string `json:"redeemed_at"`
	AuditToken   string `json:"audit_token"`
	AuditExpiresAt string `json:"audit_expires_at"`
}

func redeemMaintenanceSetupHandoffOverSSH(client *ssh.Client, code string) (setupHandoffRedemption, int, error) {
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(code) {
		return setupHandoffRedemption{}, 0, errors.New("a connected verified SSH session and valid handoff code are required")
	}
	conn, err := client.Dial("tcp", "127.0.0.1:80")
	if err != nil {
		return setupHandoffRedemption{}, 0, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return setupHandoffRedemption{}, 0, err
	}

	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/setup/handoff/redeem", nil)
	if err != nil {
		return setupHandoffRedemption{}, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+code)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Connection", "close")
	if err := request.Write(conn); err != nil {
		return setupHandoffRedemption{}, 0, err
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), request)
	if err != nil {
		return setupHandoffRedemption{}, 0, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return setupHandoffRedemption{}, response.StatusCode, err
	}
	if response.StatusCode != http.StatusOK {
		return setupHandoffRedemption{}, response.StatusCode, errors.New("Maintenance handoff code was rejected or expired")
	}
	var result setupHandoffRedemption
	if err := json.Unmarshal(body, &result); err != nil {
		return setupHandoffRedemption{}, response.StatusCode, errors.New("Master returned an invalid handoff response")
	}
	if result.Status != "redeemed" || strings.TrimSpace(result.DeploymentID) == "" ||
		strings.TrimSpace(result.MasterNodeID) == "" || strings.TrimSpace(result.RedeemedAt) == "" {
		return setupHandoffRedemption{}, response.StatusCode, errors.New("Master returned an incomplete handoff response")
	}
	return result, response.StatusCode, nil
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

func setupPKIAuditEventID(operationID, phase string) string {
	sum := sha256.Sum256([]byte(operationID + "\x00" + phase))
	return hex.EncodeToString(sum[:16])
}

func postMaintenancePKIAuditOverSSH(client *ssh.Client, token string, event setupPKIAuditEvent) (setupPKIAuditReceipt, error) {
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) ||
		event.EventID != setupPKIAuditEventID(event.OperationID, event.Phase) {
		return setupPKIAuditReceipt{}, errors.New("a verified SSH session, scoped audit capability and valid event are required")
	}
	payload, err := json.Marshal(event)
	if err != nil { return setupPKIAuditReceipt{}, err }
	conn, err := client.Dial("tcp", "127.0.0.1:80")
	if err != nil { return setupPKIAuditReceipt{}, err }
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil { return setupPKIAuditReceipt{}, err }
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/setup/pki-audit/receipt", bytes.NewReader(payload))
	if err != nil { return setupPKIAuditReceipt{}, err }
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connection", "close")
	if err := request.Write(conn); err != nil { return setupPKIAuditReceipt{}, err }
	response, err := http.ReadResponse(bufio.NewReader(conn), request)
	if err != nil { return setupPKIAuditReceipt{}, err }
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil { return setupPKIAuditReceipt{}, err }
	if response.StatusCode != http.StatusOK {
		return setupPKIAuditReceipt{}, fmt.Errorf("Main Server did not accept the central PKI audit receipt (HTTP %d)", response.StatusCode)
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
	}
	a.handoff = state
	a.mu.Unlock()

	a.appendLog("Maintenance handoff redeemed over the verified SSH connection for deployment " + redeemed.DeploymentID + ".")
	writeSetup(w, http.StatusOK, apiResponse{"status": "paired", "handoff": state})
}
