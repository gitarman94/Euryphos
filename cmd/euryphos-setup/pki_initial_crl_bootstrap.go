package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type setupPKIBootstrapProof struct {
	Status string `json:"status"`
	OperationID string `json:"operation_id"`
	TargetHost string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	Token string `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type setupPKIBootstrapCRLCapability struct {
	Status       string    `json:"status"`
	Token        string    `json:"token"`
	OperationID  string    `json:"operation_id"`
	DeploymentID string    `json:"deployment_id"`
	MasterNodeID string    `json:"master_node_id"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	Duplicate    bool      `json:"duplicate"`
}

type setupPKIBootstrapCRLAuditState struct {
	Token        string `json:"-"`
	OperationID  string
	DeploymentID string
	MasterNodeID string
	TargetHost   string
	HostKey      string
	ExpiresAt    time.Time
	StartedEvent setupPKIAuditEvent
}

// requestInitialSetupPKICRLBootstrapCapability obtains a narrowly scoped
// pre-administrator capability over the verified SSH and Master HTTPS path.
func requestInitialSetupPKICRLBootstrapCapability(
	client *ssh.Client,
	useSudo bool,
	operationID string,
	target targetState,
	manifest setupDeploymentManifest,
) (setupPKIBootstrapCRLCapability, error) {
	var capability setupPKIBootstrapCRLCapability
	if client == nil || operationID == "" || target.Host == "" || target.Fingerprint == "" {
		return capability, errors.New("verified SSH connection, operation identity and target binding are required")
	}
	if err := manifest.validate(); err != nil {
		return capability, fmt.Errorf("validate the remote deployment manifest: %w", err)
	}
	proofRequest, err := json.Marshal(map[string]string{
		"operation_id": operationID,
		"target_host": target.Host,
		"host_key_fingerprint": target.Fingerprint,
	})
	if err != nil {
		return capability, err
	}
	proofOutput, err := runSetupPKIHelper(client, "authorize-initial-setup-crl", useSudo, proofRequest, 16<<10)
	if err != nil {
		return capability, fmt.Errorf("obtain privileged initial-CRL authorization over verified SSH: %w", err)
	}
	var proof setupPKIBootstrapProof
	proofDecoder := json.NewDecoder(bytes.NewReader(proofOutput))
	proofDecoder.DisallowUnknownFields()
	if err := proofDecoder.Decode(&proof); err != nil || proofDecoder.Decode(new(any)) != io.EOF {
		return capability, errors.New("the privileged PKI helper returned an invalid initial-CRL proof")
	}
	if err := validateSetupPKIBootstrapProof(proof, operationID, target, time.Now().UTC()); err != nil {
		return capability, err
	}
	payload, err := json.Marshal(map[string]string{
		"operation_id": operationID,
		"target_host": target.Host,
		"host_key_fingerprint": target.Fingerprint,
		"proof_token": proof.Token,
	})
	if err != nil {
		return capability, err
	}
	curl := "curl --silent --show-error --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Accept: application/json\" --header \"Content-Type: application/json\" --data-binary @- " +
		"--write-out 'EURYPHOS_HTTP_STATUS:%{http_code}' " +
		"\"https://$url_host:$https_port/api/v1/setup/pki-bootstrap-crl/capability\""
	response, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 16<<10)
	if err != nil {
		return capability, fmt.Errorf("request initial-CRL audit capability through verified SSH: %w", err)
	}
	body, err := parseInitialSetupCapabilityResponse(response)
	if err != nil {
		return capability, err
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&capability); err != nil || decoder.Decode(new(any)) != io.EOF {
		return setupPKIBootstrapCRLCapability{}, errors.New("Master returned an invalid initial-CRL audit capability response")
	}
	if err := validateSetupPKIBootstrapCRLCapability(capability, operationID, manifest, time.Now().UTC()); err != nil {
		return setupPKIBootstrapCRLCapability{}, err
	}
	return capability, nil
}

// parseInitialSetupCapabilityResponse extracts the HTTP status emitted by curl
// and returns only a successful JSON body. For rejected requests it includes
// only a bounded Master error identifier; response bodies and bearer material
// are never copied into the returned error.
func parseInitialSetupCapabilityResponse(response []byte) ([]byte, error) {
	const statusMarker = "EURYPHOS_HTTP_STATUS:"
	markerAt := bytes.LastIndex(response, []byte(statusMarker))
	if markerAt < 0 {
		return nil, errors.New("Master initial-CRL capability response omitted its HTTP status")
	}
	status, err := strconv.Atoi(strings.TrimSpace(string(response[markerAt+len(statusMarker):])))
	if err != nil || status < 100 || status > 599 {
		return nil, errors.New("Master initial-CRL capability response contained an invalid HTTP status")
	}
	body := response[:markerAt]
	if status < 200 || status >= 300 {
		var apiError struct {
			Error string `json:"error"`
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&apiError); err != nil || decoder.Decode(new(any)) != io.EOF ||
			!isSafeInitialSetupAPIErrorCode(strings.TrimSpace(apiError.Error)) {
			return nil, fmt.Errorf("Master rejected initial-CRL capability request (HTTP %d)", status)
		}
		return nil, fmt.Errorf("Master rejected initial-CRL capability request (HTTP %d, error %s)", status, strings.TrimSpace(apiError.Error))
	}
	return body, nil
}

// validateSetupPKIBootstrapProof binds the helper's short-lived proof to the
// exact verified SSH peer and initial-CRL operation.
func validateSetupPKIBootstrapProof(proof setupPKIBootstrapProof, operationID string, target targetState, now time.Time) error {
	if now.IsZero() || proof.Status != "authorized" ||
		!setupMaintenanceHandoffCodePattern.MatchString(proof.Token) ||
		proof.OperationID != operationID || proof.TargetHost != target.Host ||
		proof.HostKeyFingerprint != target.Fingerprint || proof.ExpiresAt.IsZero() ||
		!proof.ExpiresAt.After(now) || proof.ExpiresAt.After(now.Add(3*time.Minute)) {
		return errors.New("the privileged PKI helper returned an expired or mismatched initial-CRL proof")
	}
	return nil
}

// validateSetupPKIBootstrapCRLCapability verifies the one-operation response
// against the exact operation and deployment manifest requested by Setup.
func validateSetupPKIBootstrapCRLCapability(
	capability setupPKIBootstrapCRLCapability,
	operationID string,
	manifest setupDeploymentManifest,
	now time.Time,
) error {
	if now.IsZero() || capability.Status != "issued" ||
		!setupMaintenanceHandoffCodePattern.MatchString(capability.Token) ||
		capability.OperationID != operationID ||
		capability.DeploymentID != manifest.DeploymentID ||
		capability.MasterNodeID != manifest.MasterNodeID ||
		capability.CreatedAt.IsZero() || capability.ExpiresAt.IsZero() ||
		!capability.ExpiresAt.After(capability.CreatedAt) || !capability.ExpiresAt.After(now) {
		return errors.New("Master returned an invalid or mismatched initial-CRL audit capability")
	}
	return nil
}

// bindSetupPKIBootstrapStartToCapability anchors the initial-CRL started receipt
// to the Master-issued capability creation time. This avoids using the
// workstation clock and ensures the event cannot predate the authorization
// boundary that Master validates.
func bindSetupPKIBootstrapStartToCapability(
	event setupPKIAuditEvent,
	capability setupPKIBootstrapCRLCapability,
	target targetState,
) (setupPKIAuditEvent, error) {
	if event.Phase != "started" || event.Action != "crl.initialization" ||
		event.PriorCRLNumber != "0" ||
		event.EventID != setupPKIAuditEventID(event.OperationID, event.Phase) ||
		event.OperationID != capability.OperationID ||
		event.TargetHost != target.Host || event.HostKeyFingerprint != target.Fingerprint ||
		capability.CreatedAt.IsZero() || capability.ExpiresAt.IsZero() ||
		!capability.ExpiresAt.After(capability.CreatedAt) {
		return setupPKIAuditEvent{}, errors.New("initial-CRL start event does not match the Master-issued capability")
	}
	event.OccurredAt = capability.CreatedAt.UTC().Format(time.RFC3339Nano)
	return event, nil
}

// isSafeInitialSetupAPIErrorCode allows only bounded API error identifiers
// to cross into the Setup diagnostic. Response bodies and bearer tokens are
// never copied into the error string.
func isSafeInitialSetupAPIErrorCode(value string) bool {
	if value == "" || len(value) > 96 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// postInitialSetupPKICRLAuditOverSSH submits the initial-CRL audit receipt
// using the dedicated capability endpoint; it cannot use Maintenance scopes.
func postInitialSetupPKICRLAuditOverSSH(
	client *ssh.Client,
	token string,
	event setupPKIAuditEvent,
) (setupPKIAuditReceipt, error) {
	if client == nil || !setupMaintenanceHandoffCodePattern.MatchString(token) ||
		event.Action != "crl.initialization" ||
		event.EventID != setupPKIAuditEventID(event.OperationID, event.Phase) {
		return setupPKIAuditReceipt{}, errors.New("verified SSH client, scoped initial-CRL capability and valid audit event are required")
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return setupPKIAuditReceipt{}, err
	}
	curl := "curl --silent --show-error --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Authorization: Bearer " + token + "\" --header \"Accept: application/json\" " +
		"--header \"Content-Type: application/json\" --data-binary @- " +
		"--write-out 'EURYPHOS_HTTP_STATUS:%{http_code}' " +
		"\"https://$url_host:$https_port/api/v1/setup/pki-bootstrap-crl/receipt\""
	response, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 16<<10)
	if err != nil {
		return setupPKIAuditReceipt{}, fmt.Errorf("submit initial-CRL audit receipt through verified SSH: %w", err)
	}
	const statusMarker = "EURYPHOS_HTTP_STATUS:"
	markerAt := bytes.LastIndex(response, []byte(statusMarker))
	if markerAt < 0 {
		return setupPKIAuditReceipt{}, errors.New("Master initial-CRL audit response omitted its HTTP status")
	}
	status, statusErr := strconv.Atoi(strings.TrimSpace(string(response[markerAt+len(statusMarker):])))
	if statusErr != nil || status < 100 || status > 599 {
		return setupPKIAuditReceipt{}, errors.New("Master initial-CRL audit response contained an invalid HTTP status")
	}
	body := response[:markerAt]
	if status < 200 || status >= 300 {
		var apiError struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &apiError); err != nil {
			return setupPKIAuditReceipt{}, fmt.Errorf("Master rejected initial-CRL audit receipt (HTTP %d)", status)
		}
		code := strings.TrimSpace(apiError.Error)
		if code == "" || len(code) > 96 || !isSafeInitialSetupAPIErrorCode(code) {
			return setupPKIAuditReceipt{}, fmt.Errorf("Master rejected initial-CRL audit receipt (HTTP %d)", status)
		}
		return setupPKIAuditReceipt{}, fmt.Errorf("Master rejected initial-CRL audit receipt (HTTP %d, error %s)", status, code)
	}
	var receipt setupPKIAuditReceipt
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil || decoder.Decode(new(any)) != io.EOF ||
		receipt.Status != "accepted" || receipt.EventID != event.EventID ||
		strings.TrimSpace(receipt.ReceiptID) == "" || strings.TrimSpace(receipt.RecordedAt) == "" {
		return setupPKIAuditReceipt{}, errors.New("Master returned an invalid central initial-CRL audit receipt")
	}
	return receipt, nil
}

// submitSetupPKICRLAudit uses the normal Maintenance capability where one is
// present. On a clean first install only, it obtains the separate one-operation
// initial-CRL capability; it never broadens that token to refresh or revocation.
func (a *setupApp) submitSetupPKICRLAudit(
	client *ssh.Client,
	useSudo bool,
	target targetState,
	event setupPKIAuditEvent,
) error {
	a.mu.Lock()
	connection := a.target
	handoff := a.handoff
	bootstrap := a.bootstrapCRLAudit
	connected := connection != nil && connection.client == client && connection.state.Connected &&
		connection.state.Host == target.Host && connection.state.Fingerprint == target.Fingerprint
	if !connected {
		a.mu.Unlock()
		return errors.New("the verified SSH target changed before the CRL audit receipt was submitted")
	}
	maintenanceReady := handoff != nil && handoff.TargetHost == target.Host &&
		handoff.HostKey == target.Fingerprint &&
		setupMaintenanceHandoffCodePattern.MatchString(handoff.AuditToken) &&
		handoff.AuditExpiresAt.After(time.Now().UTC())
	a.mu.Unlock()

	if maintenanceReady {
		if _, err := a.submitMaintenancePKIAudit(event); err != nil {
			return err
		}
		return nil
	}
	if event.Action != "crl.initialization" || event.PriorCRLNumber != "0" {
		return errors.New("pair Setup with an administrator through the verified SSH host key before refreshing a CRL or revoking a certificate")
	}

	if event.Phase == "started" {
		if bootstrap != nil {
			if bootstrap.OperationID != event.OperationID || bootstrap.TargetHost != target.Host ||
				bootstrap.HostKey != target.Fingerprint || !bootstrap.ExpiresAt.After(time.Now().UTC()) {
				return errors.New("a previous initial-CRL audit operation is still pending; inspect its recorded result before starting another")
			}
		} else {
			manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
			if err != nil {
				return fmt.Errorf("verify the Master deployment manifest before initial CRL bootstrap: %w", err)
			}
			capability, err := requestInitialSetupPKICRLBootstrapCapability(client, useSudo, event.OperationID, target, manifest)
			if err != nil {
				return err
			}
			event, err = bindSetupPKIBootstrapStartToCapability(event, capability, target)
			if err != nil {
				return err
			}
			bootstrap = &setupPKIBootstrapCRLAuditState{
				Token: capability.Token, OperationID: capability.OperationID,
				DeploymentID: capability.DeploymentID, MasterNodeID: capability.MasterNodeID,
				TargetHost: target.Host, HostKey: target.Fingerprint, ExpiresAt: capability.ExpiresAt,
				StartedEvent: event,
			}
			a.mu.Lock()
			if a.target != connection || connection.client != client || !connection.state.Connected ||
				connection.state.Host != target.Host || connection.state.Fingerprint != target.Fingerprint {
				a.mu.Unlock()
				return errors.New("the verified SSH target changed while obtaining the initial-CRL audit capability")
			}
			a.bootstrapCRLAudit = bootstrap
			a.mu.Unlock()
		}
	}
	if bootstrap == nil || bootstrap.OperationID != event.OperationID ||
		bootstrap.TargetHost != target.Host || bootstrap.HostKey != target.Fingerprint ||
		!bootstrap.ExpiresAt.After(time.Now().UTC()) {
		return errors.New("the initial-CRL audit capability is missing, expired or bound to another target")
	}
	if _, err := postInitialSetupPKICRLAuditOverSSH(client, bootstrap.Token, event); err != nil {
		if event.Phase != "result" || event.Outcome != "success" {
			return err
		}
		// The helper result may be durable even when its first central receipt
		// response was lost. A fresh post-operation inventory is the caller's
		// prerequisite for using this reconciliation phase.
		reconciled := event
		reconciled.Phase = "reconciled"
		reconciled.EventID = setupPKIAuditEventID(reconciled.OperationID, reconciled.Phase)
		reconciled.OccurredAt = time.Now().UTC().Format(time.RFC3339Nano)
		if _, reconcileErr := postInitialSetupPKICRLAuditOverSSH(client, bootstrap.Token, reconciled); reconcileErr != nil {
			return fmt.Errorf("initial CRL result receipt failed (%v) and reconciliation failed: %w", err, reconcileErr)
		}
	}
	if event.Phase == "reconciled" || event.Phase == "result" && event.Outcome != "unknown" {
		a.mu.Lock()
		if a.bootstrapCRLAudit == bootstrap {
			a.bootstrapCRLAudit = nil
		}
		a.mu.Unlock()
	}
	return nil
}
