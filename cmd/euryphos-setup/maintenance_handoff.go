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
	curl := "curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Authorization: Bearer " + code + "\" --header \"Accept: application/json\" " +
		"\"https://$url_host:$https_port/api/v1/setup/handoff/redeem\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), nil, 64<<10)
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
	curl := "curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Authorization: Bearer " + token + "\" --header \"Accept: application/json\" --header \"Content-Type: application/json\" " +
		"--data-binary @- \"https://$url_host:$https_port/api/v1/setup/pki-audit/receipt\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 64<<10)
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

// remoteMasterHTTPSCommand builds a fail-closed command executed on the
// already SSH-authenticated Master. It pins TLS to the installed trust bundle;
// when no CA bundle exists (the self-signed fallback), it pins the exact public
// server certificate exported by the privileged PKI helper. No HTTP fallback.
func remoteMasterHTTPSCommand(curlCommand string) string {
	return `set -eu
config_file=/etc/euryphos/euryphos.env
read_setting() {
  sudo -n awk -F= -v key="$1" '$1 == key {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file"
}
https_server_name="$(read_setting EURYPHOS_HTTPS_SERVER_NAME)"
https_listen_addr="$(read_setting EURYPHOS_HTTPS_LISTEN)"
https_listen_addr="${https_listen_addr:-0.0.0.0:443}"
https_port="${https_listen_addr##*:}"
case "$https_server_name" in
  ""|*[!A-Za-z0-9.:-]*) echo "Invalid configured HTTPS server name" >&2; exit 41 ;;
esac
case "$https_port" in
  ""|*[!0-9]*) echo "Invalid configured HTTPS listener port" >&2; exit 42 ;;
esac
[ "$https_port" -gt 0 ] && [ "$https_port" -le 65535 ] && [ "$https_port" -ne 80 ] || {
  echo "HTTPS listener must use a valid non-80 TCP port" >&2; exit 43;
}
trust_bundle="$(mktemp)"
trap 'rm -f "$trust_bundle"' EXIT HUP INT TERM
if sudo -n test -s /etc/euryphos/pki/trust/trust-roots.pem; then
  sudo -n cat /etc/euryphos/pki/trust/trust-roots.pem > "$trust_bundle"
else
  sudo -n /opt/euryphos/current/euryphos-pki export-master-certificate > "$trust_bundle"
fi
[ -s "$trust_bundle" ] || { echo "Master HTTPS trust material is unavailable" >&2; exit 44; }
chmod 0600 "$trust_bundle"
case "$https_server_name" in
  *:*) url_host="[$https_server_name]" ;;
  *) url_host="$https_server_name" ;;
esac
connect_to="$url_host:$https_port:127.0.0.1:$https_port"
export trust_bundle https_port url_host connect_to
` + curlCommand
}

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
