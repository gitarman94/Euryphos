package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"time"

	"golang.org/x/crypto/ssh"
)

//go:embed ui.html
var uiFiles embed.FS

type setupApp struct {
	mu             sync.Mutex
	token          string
	knownHostsPath string
	sshUserSigner ssh.Signer
	pending        *pendingTarget
	pendingKey     ssh.PublicKey
	pendingKeyHost string
	target         *targetConnection
	plan           *setupPlan
	installing     bool
	installed      bool
	adminCreated   bool
	lastError      string
	deploymentIdentity *setupDeploymentIdentity
	logs           []string
	journal        *setupJournalStore
	renewalJournal *setupPKIRenewalJournalStore
	renewalJournalError string
	revocationJournal *setupPKIRevocationJournalStore
	revocationJournalError string
	bootstrapCRLAuditJournal *setupPKIBootstrapCRLAuditJournalStore
	bootstrapCRLAuditJournalError string
	journalError   string
	operationID    string
	releaseVerifier *setupReleaseVerifier
	handoff         *setupHandoffState
	bootstrapCRLAudit *setupPKIBootstrapCRLAuditState
}

var setupAdminUsernamePattern = regexp.MustCompile("^[A-Za-z0-9._@-]{3,64}$")
var setupCommitPattern = regexp.MustCompile("^[a-fA-F0-9]{40}$")

// setupInstallerSourceCommit is normally empty, so release builds resolve
// the current main commit. Qualification builds may pin Setup and the
// downloaded installer to the same reviewed source commit with:
// -ldflags "-X main.setupInstallerSourceCommit=<full-commit-sha>".
// This is a build-time setting, not a runtime environment override.
var setupInstallerSourceCommit string
var setupPlanIDPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var setupPlanDigestPattern = regexp.MustCompile("^[a-f0-9]{64}$")

type apiResponse map[string]any

type setupPlan struct {
	ID              string      `json:"id"`
	Digest          string      `json:"digest"`
	CreatedAt       time.Time   `json:"created_at"`
	ExpiresAt       time.Time   `json:"expires_at"`
	Profile         string      `json:"profile"`
	SourceCommit    string      `json:"source_commit"`
	InstallerSHA256 string      `json:"installer_sha256"`
	ManagementHTTPSListen string `json:"management_https_listen"`
	Target          targetState `json:"target"`
	Actions         []string    `json:"actions"`
	targetRef       *targetConnection
	installer       []byte
}

type setupPlanDigestPayload struct {
	ID              string      `json:"id"`
	CreatedAt       time.Time   `json:"created_at"`
	ExpiresAt       time.Time   `json:"expires_at"`
	Profile         string      `json:"profile"`
	SourceCommit    string      `json:"source_commit"`
	InstallerSHA256 string      `json:"installer_sha256"`
	ManagementHTTPSListen string `json:"management_https_listen"`
	Target          targetState `json:"target"`
	Actions         []string    `json:"actions"`
}

// normalizeManagementHTTPSListenAddress validates the IPv4-only management
// listener contract used by the current TCP4 Server build.
func normalizeManagementHTTPSListenAddress(raw string) (string, int, error) {
	if strings.TrimSpace(raw) != raw || raw == "" {
		return "", 0, errors.New("enter an explicit Master HTTPS IPv4 address and TCP port")
	}
	host, portText, err := net.SplitHostPort(raw)
	if err != nil {
		return "", 0, errors.New("Master HTTPS bind must be an IPv4 address followed by a port, for example 192.0.2.10:443")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil {
		return "", 0, errors.New("Master HTTPS bind must use a numeric IPv4 address; this build uses TCP4")
	}
	if !ip.IsGlobalUnicast() && !ip.IsLoopback() {
		return "", 0, errors.New("Master HTTPS bind must be a specific unicast IPv4 address")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || port == 80 {
		return "", 0, errors.New("Master HTTPS bind must use a valid TCP port from 1 to 65535 other than port 80")
	}
	return net.JoinHostPort(ip.To4().String(), strconv.Itoa(port)), port, nil
}

const managementBindPreflightScript = `set -eu
host="$1"
port="$2"
command -v ip >/dev/null 2>&1 || { echo "iproute2 is required for management bind preflight" >&2; exit 40; }
command -v ss >/dev/null 2>&1 || { echo "iproute2 ss is required for management bind preflight" >&2; exit 41; }
ip -o -4 address show | awk -v wanted="$host" '{split($4, pair, "/"); if (pair[1] == wanted) found=1} END {exit !found}' || {
  echo "Selected Master HTTPS IPv4 address is not assigned to a target network interface" >&2
  exit 42
}
listeners="$(ss -H -ltn4 "sport = :$port")"
if printf '%s\n' "$listeners" | awk -v exact="$host:$port" -v wildcard="0.0.0.0:$port" '$4 == exact || $4 == wildcard {found=1} END {exit !found}'; then
  echo "Selected Master HTTPS IP:port is already occupied" >&2
  exit 43
fi
printf 'management-bind-ready\n'`

// validateTargetManagementHTTPSBind proves the selected IPv4 is assigned to
// the remote target and the exact IP:port is available before Setup approves
// an installation. It does not alter remote host state.
func validateTargetManagementHTTPSBind(client *ssh.Client, useSudo bool, address string) error {
	normalized, port, err := normalizeManagementHTTPSListenAddress(address)
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(normalized)
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	script := managementBindPreflightScript
	command := prefix + "bash -s -- " + strconv.Quote(host) + " " + strconv.Quote(strconv.Itoa(port)) +
		" <<'EURYPHOS_MANAGEMENT_BIND_PREFLIGHT'\n" + script + "\nEURYPHOS_MANAGEMENT_BIND_PREFLIGHT"
	output, err := remoteOutput(client, command)
	if err != nil {
		return fmt.Errorf("Master HTTPS bind preflight failed: %w", err)
	}
	if strings.TrimSpace(output) != "management-bind-ready" {
		return errors.New("target returned an invalid Master HTTPS bind preflight result")
	}
	return nil
}

// remoteMasterHTTPSCommand builds a root-executed command on the already
// SSH-authenticated Master. It always pins the exact public Master server
// certificate, independent of unrelated internal CA roots in the PKI store.
// It never disables certificate or hostname verification and has no HTTP path.
func remoteMasterHTTPSCommand(curlCommand string) string {
	script := `set -eu
config_file=/etc/euryphos/euryphos.env
read_setting() {
  awk -F= -v key="$1" '$1 == key {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file"
}
server_name="$(read_setting EURYPHOS_HTTPS_SERVER_NAME)"
listen_addr="$(read_setting EURYPHOS_HTTPS_LISTEN)"
[ -n "$listen_addr" ] || { echo "Configured Master HTTPS bind address is missing" >&2; exit 40; }
bind_host="${listen_addr%:*}"
https_port="${listen_addr##*:}"
case "$server_name" in ""|*[!A-Za-z0-9.:-]*) echo "Invalid configured HTTPS server name" >&2; exit 41 ;; esac
case "$https_port" in ""|*[!0-9]*) echo "Invalid configured HTTPS listener port" >&2; exit 42 ;; esac
[ "$https_port" -gt 0 ] && [ "$https_port" -le 65535 ] && [ "$https_port" -ne 80 ] || {
  echo "HTTPS listener must use a valid non-80 TCP port" >&2; exit 43;
}
trust_bundle="$(mktemp)"
cleanup() {
  rm -f "$trust_bundle"
  if [ -n "${authorization_file:-}" ]; then
    rm -f "$authorization_file"
  fi
}
trap cleanup EXIT HUP INT TERM
/opt/euryphos/current/euryphos-pki export-master-certificate > "$trust_bundle"
[ -s "$trust_bundle" ] || { echo "Master HTTPS trust material is unavailable" >&2; exit 44; }
chmod 0600 "$trust_bundle"
case "$server_name" in *:*) url_host="[$server_name]" ;; *) url_host="$server_name" ;; esac
connect_to="$url_host:$https_port:$bind_host:$https_port"
export trust_bundle https_port url_host connect_to
` + curlCommand
	quoted := strings.ReplaceAll(script, "'", "'\\''")
	return "sudo -n sh -c '" + quoted + "'"
}

// remoteMasterHTTPSCommandWithBearer receives the one-operation bearer on stdin,
// writes it to a private curl config file, and keeps it out of both the SSH
// command string and curl's process arguments. The shared command cleanup trap
// removes the config file on success, failure or signal.
func remoteMasterHTTPSCommandWithBearer(curlCommand string) string {
	authorizationPrelude := `[ -d /dev/shm ] && [ ! -L /dev/shm ] || { echo "Private HTTPS authorization tmpfs is unavailable" >&2; exit 48; }
authorization_fs="$(stat -f -c %T /dev/shm 2>/dev/null)" || { echo "Cannot verify HTTPS authorization filesystem" >&2; exit 49; }
[ "$authorization_fs" = "tmpfs" ] || { echo "HTTPS authorization storage is not tmpfs" >&2; exit 50; }
authorization_owner="$(stat -c %u /dev/shm 2>/dev/null)" || { echo "Cannot verify HTTPS authorization directory owner" >&2; exit 51; }
[ "$authorization_owner" = "0" ] || { echo "HTTPS authorization directory is not root-owned" >&2; exit 52; }
authorization_mode="$(stat -c %a /dev/shm 2>/dev/null)" || { echo "Cannot verify HTTPS authorization directory permissions" >&2; exit 53; }
case "$authorization_mode" in
  ""|*[!0-7]*) echo "Invalid HTTPS authorization directory permissions" >&2; exit 54 ;;
esac
authorization_mode_value=$((0$authorization_mode))
if [ $((authorization_mode_value & 0022)) -ne 0 ] && [ $((authorization_mode_value & 01000)) -eq 0 ]; then
  echo "HTTPS authorization directory is writable without sticky protection" >&2
  exit 55
fi
authorization_file="$(mktemp /dev/shm/euryphos-authorization.XXXXXX)"
chmod 0600 "$authorization_file"
IFS= read -r authorization_token || { echo "Missing HTTPS bearer credential" >&2; exit 45; }
case "$authorization_token" in
  ""|*[!a-f0-9]*) echo "Invalid HTTPS bearer credential" >&2; exit 46 ;;
esac
[ "${#authorization_token}" -eq 64 ] || { echo "Invalid HTTPS bearer credential length" >&2; exit 47; }
printf 'header = "Authorization: Bearer %s"\n' "$authorization_token" > "$authorization_file"
unset authorization_token
` + curlCommand
	return remoteMasterHTTPSCommand(authorizationPrelude)
}

// remoteMasterHTTPSBearerPayload frames a bearer credential as the first line
// of the SSH stdin stream. The remaining bytes are the HTTPS request body.
// Credentials are never interpolated into a remote shell or process argument.
func remoteMasterHTTPSBearerPayload(token string, payload []byte) ([]byte, error) {
	if !setupMaintenanceHandoffCodePattern.MatchString(token) {
		return nil, errors.New("valid scoped HTTPS bearer credential is required")
	}
	request := make([]byte, 0, len(token)+1+len(payload))
	request = append(request, token...)
	request = append(request, '\n')
	request = append(request, payload...)
	return request, nil
}

// calculateSetupPlanDigest calculates the digest of a validated Setup plan.
func calculateSetupPlanDigest(plan *setupPlan) (string, error) {
	payload := setupPlanDigestPayload{
		ID: plan.ID, CreatedAt: plan.CreatedAt, ExpiresAt: plan.ExpiresAt,
		Profile: plan.Profile, SourceCommit: plan.SourceCommit,
		InstallerSHA256: plan.InstallerSHA256, ManagementHTTPSListen: plan.ManagementHTTPSListen, Target: plan.Target,
		Actions: plan.Actions,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode deployment plan: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type setupDeploymentIdentity struct {
	DeploymentID string `json:"deployment_id"`
	MasterNodeID string `json:"master_node_id"`
	Profile string `json:"profile"`
}

type setupStatus struct {
	Target          targetState      `json:"target"`
	Connected       bool             `json:"connected"`
	Installing      bool             `json:"installing"`
	Installed       bool             `json:"installed"`
	AdminCreated    bool             `json:"admin_created"`
	DeploymentIdentity *setupDeploymentIdentity `json:"deployment_identity,omitempty"`
	LastError       string           `json:"last_error"`
	Logs            []string         `json:"logs"`
	Operations      []setupOperation `json:"operations"`
	JournalAvailable bool            `json:"journal_available"`
	JournalError    string           `json:"journal_error,omitempty"`
	Handoff         *setupHandoffState `json:"handoff,omitempty"`
}

// newSetupApp creates the Setup application and its runtime state.
func newSetupApp(token string) *setupApp {
	journal, err := openSetupJournalStore()
	renewalJournal, renewalErr := openSetupPKIRenewalJournalStore()
	revocationJournal, revocationErr := openSetupPKIRevocationJournalStore()
	bootstrapCRLAuditJournal, bootstrapCRLAuditErr := openSetupPKIBootstrapCRLAuditJournalStore()
	app := &setupApp{token: token, logs: []string{}, journal: journal, renewalJournal: renewalJournal, renewalJournalError: "", revocationJournal: revocationJournal, bootstrapCRLAuditJournal: bootstrapCRLAuditJournal, releaseVerifier: newSetupReleaseVerifier()}
	if renewalErr != nil { app.renewalJournalError = renewalErr.Error() }
	if revocationErr != nil { app.revocationJournalError = revocationErr.Error() }
	if bootstrapCRLAuditErr != nil { app.bootstrapCRLAuditJournalError = bootstrapCRLAuditErr.Error() }
	if err != nil {
		app.journalError = err.Error()
	}
	return app
}

// page serves a Setup interface page.
func (a *setupApp) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := uiFiles.ReadFile("ui.html")
	if err != nil {
		http.Error(w, "Setup UI unavailable", http.StatusInternalServerError)
		return
	}
	page := string(data)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(page))
}

// localOnly restricts the Setup interface to loopback clients.
func (a *setupApp) localOnly(next http.Handler) http.Handler {
	return a.accessControl("", false, next)
}

// accessControl enforces the selected listener, peer and same-origin browser boundary.
func (a *setupApp) accessControl(expectedHost string, allowRemote bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peerHost, _, err := net.SplitHostPort(r.RemoteAddr)
		peerIP := net.ParseIP(peerHost)
		if err != nil || peerIP == nil || (!allowRemote && !peerIP.IsLoopback()) {
			http.Error(w, "Setup access is not permitted from this network location", http.StatusForbidden)
			return
		}
		if expectedHost != "" && !strings.EqualFold(r.Host, expectedHost) {
			http.Error(w, "Setup request host does not match the configured listener", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			parsed, parseErr := url.Parse(origin)
			if parseErr != nil || parsed.User != nil || parsed.Scheme != "https" ||
				!strings.EqualFold(parsed.Host, r.Host) || parsed.Path != "" ||
				parsed.RawQuery != "" || parsed.Fragment != "" {
				http.Error(w, "Setup request origin is not allowed", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// requireLocalToken validates the short-lived Setup session access token.
func (a *setupApp) requireLocalToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Euryphos-Setup-Token") != a.token {
			http.Error(w, "unauthorized local Setup request", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

// decodeSetupJSON decodes a bounded Setup request without unknown fields.
func decodeSetupJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return false
	}
	return true
}

// sshIdentity returns the ephemeral public identity generated by the Setup controller.
func (a *setupApp) sshIdentity(w http.ResponseWriter, r *http.Request) {
	signer, err := a.controllerSSHSigner()
	if err != nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": err.Error()})
		return
	}
	publicKey := ssh.MarshalAuthorizedKey(signer.PublicKey())
	writeSetup(w, http.StatusOK, apiResponse{
		"algorithm": signer.PublicKey().Type(),
		"public_key": strings.TrimSpace(string(publicKey)),
		"fingerprint": ssh.FingerprintSHA256(signer.PublicKey()),
		"scope": "ephemeral Setup controller identity; private key remains in controller process memory",
	})
}

// connect connects to and verifies the remote deployment target.
func (a *setupApp) connect(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	defer func() {
		req.Password = ""
		req.UserCertificate = ""
		req.UserCAKey = ""
	}()
	state, err := a.connectTarget(req)
	if errors.Is(err, errHostKeyApprovalRequired) {
		writeSetup(w, http.StatusAccepted, apiResponse{
			"status": "host_key_confirmation_required",
			"target": state,
			"message": "Verify this fingerprint against the remote server console or another trusted source before accepting it.",
		})
		return
	}
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	a.appendLog(fmt.Sprintf("SSH connection verified to %s:%d as %s. Target is %s %s, architecture %s.", state.Host, state.Port, state.Username, state.OS, state.Version, state.Architecture))
	writeSetup(w, http.StatusOK, apiResponse{"status": "connected", "target": state})
}

// trustHostKey records an explicitly approved SSH host key.
func (a *setupApp) trustHostKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Fingerprint string `json:"fingerprint"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if err := a.approvePendingHostKey(req.Fingerprint); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	state := a.statusSnapshot().Target
	a.appendLog("SSH host fingerprint explicitly approved and saved to the Setup controller known_hosts file.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "connected", "target": state})
}

// inspectDeployment collects the current deployment facts from the target.
func (a *setupApp) inspectDeployment(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to and verify the existing server over SSH first"})
		return
	}
	if !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the connected host is not identified as an existing Euryphos installation"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	a.markTargetDisconnectedOnTimeout(target, err)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during inspection; reconnect and inspect again"})
		return
	}
	a.appendLog(fmt.Sprintf("Read-only deployment manifest inspection succeeded for deployment %s (%d node(s)).", manifest.DeploymentID, len(manifest.Nodes)))
	writeSetup(w, http.StatusOK, apiResponse{"status": "inspected", "read_only": true, "manifest": manifest})
}

// createExistingDeploymentPlan creates a reviewable plan for an existing deployment.
func (a *setupApp) createExistingDeploymentPlan(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private Setup controller operation journal is unavailable; existing-deployment reviews cannot be persisted safely"})
		return
	}
	var req struct {
		Operation string `json:"operation"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if req.Operation != existingPlanUpgrade && req.Operation != existingPlanRepair {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "select a supported Master upgrade or repair review"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to and verify the existing server over SSH first"})
		return
	}
	if !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the connected host is not identified as an existing Euryphos installation"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	targetSnapshot := target.state
	a.mu.Unlock()

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	a.markTargetDisconnectedOnTimeout(target, err)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	useSQLite := false
	if master, ok := setupManifestMasterNode(manifest); ok {
		if database, found := setupManifestComponent(master, "database"); found &&
			database.Engine == "sqlite" && database.Placement == "embedded" {
			useSQLite = true
		}
	}
	a.appendLog("Inspecting the live Master service, installed release, storage and HTTP health over the verified SSH connection; database checks follow the validated manifest backend.")
	liveInspection, err := inspectRemoteExistingDeployment(client, useSudo, useSQLite)
	a.markTargetDisconnectedOnTimeout(target, err)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	plan, err := buildExistingDeploymentPlan(manifest, targetSnapshot, req.Operation, time.Now().UTC(), liveInspection)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during planning; reconnect and generate a fresh plan"})
		return
	}
	reviewRecord := newExistingReviewOperation(plan)
	if err := a.journal.upsert(reviewRecord); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "could not persist the read-only deployment review to the private Setup controller journal: " + err.Error()})
		return
	}
	a.appendLog(fmt.Sprintf("Generated and locally recorded read-only %s for deployment %s (%d node(s)); live preflight was captured and execution/approval remain disabled.", plan.OperationLabel, plan.DeploymentID, len(plan.Nodes)))
	writeSetup(w, http.StatusOK, apiResponse{"status": "preview_ready", "read_only": true, "journaled": true, "plan": plan})
}

// createPlan creates a new installation plan from the submitted settings.
// initialInstallPlanActions describes the complete first-install sequence. NATS is
// mandatory: its service identity and Master mTLS activation must pass before
// Setup allows the first primary administrator to be created.
func initialInstallPlanActions(mirrorAction, packageAction, sourceSHA, architecture, managementHTTPSListen string) []string {
	return []string{
		"Use the already verified SSH host identity and the connected root/non-interactive-sudo account.",
		mirrorAction,
		packageAction,
		"Download the Euryphos source archive at commit "+sourceSHA+" and build the Linux "+architecture+" Master binary.",
		"Bind Master HTTPS to "+managementHTTPSListen+" and install the systemd service with protected server configuration on this host.",
		"Initialize or preserve the local SQLite database and create/preserve the Master deployment manifest.",
		"Install the required pinned NATS Server v2.15.3 runtime and systemd unit, leaving the broker stopped/disabled until its service identity and protected TLS configuration are ready.",
		"Start or restart the Master service and verify the local API health endpoint over certificate-verified HTTPS on its configured server name and port.",
		"Continue the required Setup PKI workflow: provision the NATS server and Master client identities, configure and fingerprint-activate NATS, then fingerprint-activate the Master mTLS client. The deployment is not Ready before both probes pass.",
		"Create the first primary administrator only after the required NATS/Master mTLS readiness gate succeeds; Setup keeps bootstrap locked until then.",
	}
}
func (a *setupApp) createPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Profile string `json:"profile"`
		ManagementHTTPSListen string `json:"management_https_listen"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	managementHTTPSListen, managementPort, err := normalizeManagementHTTPSListenAddress(req.ManagementHTTPSListen)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	if req.Profile != "basic" {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "only the Basic Master + embedded SQLite profile is currently executable"})
		return
	}
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "durable Setup journal is unavailable; no deployment plan can be approved safely"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect and verify a supported remote Linux host first"})
		return
	}
	if hasUnresolvedInitialInstallInspection(a.journal.list(), target.state) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "this target has an interrupted first-install operation. Reconnect to the exact SSH host, port, account and verified fingerprint; inspect its outcome in Recent Setup operations before creating any new plan."})
		return
	}
	if target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "an Euryphos installation already exists on this host; the clean-install path will not overwrite it"})
		return
	}
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "an installation is already in progress"})
		return
	}
	previousPlan := a.plan
	a.plan = nil
	a.mu.Unlock()

	// A clean-install target must have no Euryphos footprint at all. The
	// connection-time marker intentionally covers only obvious complete installs;
	// this read-only inventory also catches partial NATS/config/data/service state.
	artifacts, inspectionErr := a.inspectInitialInstallArtifacts(target)
	if inspectionErr != nil || len(artifacts) != 0 {
		reason := "The clean-install artifact inventory could not be verified. The reviewed plan was consumed; read-only inspection is required."
		if len(artifacts) != 0 {
			reason = "The clean-install artifact inventory found existing or partial Euryphos artifacts: " +
				strings.Join(artifacts, ", ") + ". The reviewed plan was consumed; read-only inspection is required."
		}
		inspectionID := ""
		if previousPlan != nil && previousPlan.targetRef == target {
			if err := a.quarantineInitialInstallPlan(previousPlan, reason); err != nil {
				writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "the target is not proven clean and Setup could not durably quarantine the previous plan; no installation was started"})
				return
			}
			inspectionID = previousPlan.ID
		} else {
			inspection, operationErr := newInitialInstallInspectionOperation(target.state, artifacts)
			if operationErr != nil {
				writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create a durable target-inspection record; no installation plan was created"})
				return
			}
			if err := a.journal.upsert(inspection); err != nil {
				writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "the target is not proven clean and Setup could not persist the required inspection record; no installation plan was created"})
				return
			}
			inspectionID = inspection.ID
		}
		if inspectionErr != nil {
			a.setError(inspectionErr)
			writeSetup(w, http.StatusBadGateway, apiResponse{
				"error": "could not prove that the remote target is clean; a read-only inspection operation was recorded. Reconnect to the exact SSH target and inspect its outcome before retrying.",
				"operation_id": inspectionID,
				"inspection_required": true,
			})
			return
		}
		a.appendLog(reason + " The existing operation was recorded for read-only inspection.")
		writeSetup(w, http.StatusConflict, apiResponse{
			"error": "the target contains existing or partial Euryphos artifacts. Clean installation is blocked; use the recorded read-only inspection before creating another plan.",
			"disposition": "existing_or_partial",
			"operation_id": inspectionID,
			"inspection_required": true,
			"artifacts": artifacts,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	a.appendLog("Resolving and downloading the exact installer revision for deployment review.")
	sha, err := resolveSetupInstallerSourceCommit(ctx, setupInstallerSourceCommit, currentMainSHA)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	script, err := downloadInstaller(ctx, sha)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}

	refreshed := target.state
	if err := inspectTargetPreflight(target.client, &refreshed, target.useSudo, true, sha); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if err := validateTargetManagementHTTPSBind(target.client, target.useSudo, managementHTTPSListen); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	refreshed.HTTPSPort = managementPort
	refreshed.HTTPSPortAvailable = true
	if err := validateBasicInstallTarget(refreshed); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	installerHash := sha256.Sum256(script)
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create a unique deployment plan identity"})
		return
	}

	var mirrorAction, packageAction string
	switch refreshed.PackageManager {
	case "apt":
		mirrorAction = "Verify the configured APT repositories by downloading and validating signed package indexes into isolated temporary state/cache directories."
		packageAction = "Refresh APT indexes and install ca-certificates, curl, jq, sqlite3, util-linux, iproute2 and the Debian Go toolchain using the configured APT sources."
	case "dnf":
		mirrorAction = "Verify the configured DNF repositories by refreshing signed metadata in isolated temporary cache/state directories with GPG checking enabled."
		packageAction = "Install ca-certificates, curl, jq, sqlite, util-linux, iproute, required SELinux tools and the Go toolchain from the configured DNF repositories with GPG checking enabled."
	default:
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the inspected target package manager is not supported for clean installation"})
		return
	}

	created := time.Now().UTC()
	plan := &setupPlan{
		ID: hex.EncodeToString(idBytes),
		CreatedAt: created,
		ExpiresAt: created.Add(15*time.Minute),
		Profile: "basic",
		SourceCommit: sha,
		InstallerSHA256: hex.EncodeToString(installerHash[:]),
		ManagementHTTPSListen: managementHTTPSListen,
		Target: refreshed,
		Actions: initialInstallPlanActions(mirrorAction, packageAction, sha, refreshed.Architecture, managementHTTPSListen),
		targetRef: target,
		installer: append([]byte(nil), script...),
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not calculate the deployment plan digest"})
		return
	}
	if err := a.journal.upsert(newSetupOperationFromPlan(plan)); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not persist the deployment operation journal; no plan was issued"})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the remote connection changed while the deployment plan was being prepared; reconnect and review again"})
		return
	}
	target.state = refreshed
	a.plan = plan
	a.lastError = ""
	a.mu.Unlock()

	a.appendLog(fmt.Sprintf("Created deployment plan %s, pinned to source commit %s and installer SHA-256 %s.", plan.ID, plan.SourceCommit[:12], plan.InstallerSHA256))
	writeSetup(w, http.StatusOK, apiResponse{"status": "plan_ready", "plan": plan})
}

// install starts a validated initial installation.
func (a *setupApp) install(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlanID string `json:"plan_id"`
		Digest string `json:"digest"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.PlanID) || !setupPlanDigestPattern.MatchString(req.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid deployment plan identity and digest are required"})
		return
	}

	a.mu.Lock()
	target := a.target
	plan := a.plan
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect and verify a remote Debian 13 host first"})
		return
	}
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "an installation is already in progress"})
		return
	}
	if plan == nil || plan.targetRef != target || plan.ID != req.PlanID || plan.Digest != req.Digest {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the deployment plan is missing, changed or belongs to another target; generate a new plan"})
		return
	}
	if time.Now().UTC().After(plan.ExpiresAt) {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the deployment plan expired; generate and review a new plan"})
		return
	}
	calculatedDigest, digestErr := calculateSetupPlanDigest(plan)
	if digestErr != nil || calculatedDigest != plan.Digest {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the stored deployment plan failed its integrity check; generate a new plan"})
		return
	}
	if plan.Profile != "basic" || plan.SourceCommit == "" || len(plan.installer) == 0 {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the deployment plan is incomplete; generate a new plan"})
		return
	}
	installerHash := sha256.Sum256(plan.installer)
	if hex.EncodeToString(installerHash[:]) != plan.InstallerSHA256 {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the pinned installer no longer matches the reviewed plan; generate a new plan"})
		return
	}
	a.mu.Unlock()

	// Recheck blockers immediately before execution. These checks do not change
	// the approved plan or its pinned installer.
	refreshed := target.state
	if err := inspectTargetPreflight(target.client, &refreshed, target.useSudo, true, plan.SourceCommit); err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if err := validateTargetManagementHTTPSBind(target.client, target.useSudo, plan.ManagementHTTPSListen); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	_, managementPort, err := normalizeManagementHTTPSListenAddress(plan.ManagementHTTPSListen)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the stored plan contains an invalid Master HTTPS bind address"})
		return
	}
	refreshed.HTTPSPort = managementPort
	refreshed.HTTPSPortAvailable = true
	if err := validateBasicInstallTarget(refreshed); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	// Re-inventory immediately before recording approval or making any remote
	// change. Planning-time cleanliness is not durable: another process or an
	// interrupted prior attempt may have created artifacts since the plan review.
	artifacts, inspectionErr := a.inspectInitialInstallArtifacts(target)
	if inspectionErr != nil || len(artifacts) != 0 {
		reason := "The target's clean-install state could not be proven immediately before execution. The reviewed plan was consumed and read-only inspection is required."
		if len(artifacts) != 0 {
			reason = "The target contains existing or partial Euryphos artifacts immediately before execution. The reviewed plan was consumed and read-only inspection is required."
		}
		if quarantineErr := a.quarantineInitialInstallPlan(plan, reason); quarantineErr != nil {
			writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the target cleanliness check failed and Setup could not persist the inspection quarantine; no remote installation command was started. Preserve the host and inspect the Setup journal."})
			return
		}
		if inspectionErr != nil {
			a.setError(inspectionErr)
			writeSetup(w, http.StatusBadGateway, apiResponse{
				"error": reason,
				"operation_id": plan.ID,
				"inspection_required": true,
			})
			return
		}
		a.appendLog(reason + " Artifacts: " + strings.Join(artifacts, ", ") + ".")
		writeSetup(w, http.StatusConflict, apiResponse{
			"error": reason,
			"disposition": "existing_or_partial",
			"operation_id": plan.ID,
			"inspection_required": true,
			"artifacts": artifacts,
		})
		return
	}

	if err := a.updateOperation(plan.ID, func(op *setupOperation) error {
		if op.Status != setupOperationPlanned || op.PlanDigest != plan.Digest {
			return errors.New("the durable operation no longer matches the reviewed plan")
		}
		now := time.Now().UTC()
		op.Status = setupOperationApproved
		op.ApprovedAt = &now
		for i := range op.Steps {
			if op.Steps[i].Name == "plan_approval" {
				op.Steps[i].Status = "succeeded"
				op.Steps[i].StartedAt = &now
				op.Steps[i].FinishedAt = &now
				op.Steps[i].Detail = "The operator approved the exact SHA-256-bound plan."
				break
			}
		}
		op.Events = appendSetupOperationEvent(op.Events, now, "Operator approved the reviewed plan.")
		return nil
	}); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not durably record plan approval; no remote changes were started"})
		return
	}

	a.mu.Lock()
	if a.target != target || a.plan != plan || target.client == nil || a.installing {
		a.mu.Unlock()
		_ = a.updateOperation(plan.ID, func(op *setupOperation) error {
			op.Status = setupOperationNeedsInspection
			op.RequiresInspection = true
			op.LastError = "Approval was recorded but the Setup controller connection changed before execution. Inspect the target before retrying."
			return nil
		})
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the target or plan changed before approval could be applied; inspect the target and generate a new plan"})
		return
	}
	target.state = refreshed
	a.installing = true
	a.lastError = ""
	a.operationID = plan.ID
	a.plan = nil
	a.mu.Unlock()

	go a.runInitialInstall(plan)
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "install_started", "plan_id": plan.ID, "source_commit": plan.SourceCommit})
}

// bootstrapAdmin creates the initial administrator after installation checks pass.
func (a *setupApp) bootstrapAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !setupAdminUsernamePattern.MatchString(req.Username) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "username must be 3–64 characters using letters, numbers, dot, underscore, dash or @; no spaces"})
		return
	}
	if utf8.RuneCountInString(req.Password) < 15 || len(req.Password) > 1024 {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "password must contain at least 15 characters and be 1024 bytes or fewer"})
		return
	}

	a.mu.Lock()
	if !a.installed || a.target == nil || !a.target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "complete the remote server installation first"})
		return
	}
	if a.adminCreated {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the initial administrator has already been created"})
		return
	}
	client := a.target.client
	useSudo := a.target.useSudo
	operationID := a.operationID
	a.mu.Unlock()

	if operationID == "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the completed installation has no active local Setup operation record"})
		return
	}
	inspection, err := readSetupMasterNATSInspection(client, useSudo)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "could not verify required Master NATS mTLS readiness; inspect and recover the NATS activation in the PKI section before creating the first administrator"})
		return
	}
	if !inspection.ready() {
		writeSetup(w, http.StatusConflict, apiResponse{"error": fmt.Sprintf("the deployment is not ready for its first administrator: NATS must be enabled and active, the Master mTLS client must report messaging=nats-mtls, and no activation journal may remain (enabled=%t unit=%s active=%s messaging=%s recovery_pending=%t)", inspection.EnvironmentEnabled, inspection.UnitFileState, inspection.ActiveState, inspection.Messaging, inspection.JournalPending)})
		return
	}
	a.mu.Lock()
	targetStillCurrent := a.installed && a.target != nil && a.target.client == client &&
		!a.adminCreated && a.operationID == operationID
	a.mu.Unlock()
	if !targetStillCurrent {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Setup target or installation state changed during the NATS readiness check; reconnect and inspect before retrying"})
		return
	}
	if err := a.setOperationStep(operationID, "primary_admin_bootstrap", "running", "NATS broker and Master mTLS readiness were verified; sending the one-time first-administrator request through the authenticated SSH channel."); err != nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "could not persist the administrator bootstrap step; no request was sent"})
		return
	}
	bootstrapConfirmed := false
	defer func() {
		if !bootstrapConfirmed {
			_ = a.updateOperation(operationID, func(op *setupOperation) error {
				op.Status = setupOperationNeedsInspection
				op.RequiresInspection = true
				op.LastError = "The primary-administrator bootstrap did not reach a confirmed response. Inspect the remote account state before retrying."
				return nil
			})
		}
	}()

	payload, err := json.Marshal(map[string]string{"username": req.Username, "password": req.Password})
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not encode administrator bootstrap request"})
		return
	}
	defer func() { for i := range payload { payload[i] = 0 } }()

	session, err := client.NewSession()
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not open the secure bootstrap channel to the remote Master"})
		return
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not open the remote bootstrap input stream"})
		return
	}
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	command := remoteMasterHTTPSCommand(`curl --silent --show-error --fail --noproxy "*" --cacert "$trust_bundle" --connect-to "$connect_to" --connect-timeout 3 --max-time 30 --header "Content-Type: application/json" --data-binary @- --write-out "\\n__EURYPHOS_HTTPS_STATUS__:%{http_code}" "https://$url_host:$https_port/api/v1/auth/setup"`)
	if err := session.Start(command); err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not start the remote primary-administrator bootstrap request"})
		return
	}
	if _, err := stdin.Write(payload); err != nil {
		_ = stdin.Close()
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not transmit the bootstrap request through SSH"})
		return
	}
	if err := stdin.Close(); err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not finish the bootstrap request"})
		return
	}
	if err := session.Wait(); err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote bootstrap request failed: " + strings.TrimSpace(stderr.String())})
		return
	}

	output := stdout.String()
	marker := "__EURYPHOS_HTTPS_STATUS__:"
	index := strings.LastIndex(output, marker)
	if index < 0 {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "remote bootstrap returned an invalid response"})
		return
	}
	body := strings.TrimSpace(output[:index])
	code := strings.TrimSpace(output[index+len(marker):])
	if code != "200" || !strings.Contains(body, "account_created") {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "remote primary-administrator creation was rejected: " + body})
		return
	}

	if err := a.setOperationStep(operationID, "primary_admin_bootstrap", "succeeded", "The Master confirmed that the first primary administrator was created."); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the Master created the administrator, but the local journal could not record completion; inspect the operation before taking further action"})
		return
	}
	bootstrapConfirmed = true
	a.mu.Lock()
	a.adminCreated = true
	a.mu.Unlock()
	a.appendLog("The first primary server administrator was created through the Setup browser UI.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "admin_created", "username": req.Username})
}

// runInitialInstall runs the initial installation workflow.
func (a *setupApp) runInitialInstall(plan *setupPlan) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	a.runInitialInstallWithContext(ctx, plan)
}

// runInitialInstallWithContext applies one deadline to the entire remote
// transaction, including installer transfer, execution, health checks and
// protected manifest verification. Closing the SSH client on cancellation
// unblocks SSH channel operations that do not accept a context directly.
func (a *setupApp) runInitialInstallWithContext(ctx context.Context, plan *setupPlan) {
	defer func() {
		a.mu.Lock()
		a.installing = false
		a.mu.Unlock()
	}()
	if plan == nil {
		a.setError(errors.New("initial-install plan is missing"))
		return
	}
	if plan.targetRef != nil && plan.targetRef.client != nil {
		stopSSHClose := context.AfterFunc(ctx, func() {
			_ = plan.targetRef.client.Close()
		})
		defer stopSSHClose()
	}
	if err := a.updateOperation(plan.ID, func(op *setupOperation) error {
		if op.Status != setupOperationApproved {
			return errors.New("operation was not durably approved")
		}
		now := time.Now().UTC()
		op.Status = setupOperationRunning
		op.StartedAt = &now
		op.RequiresInspection = false
		op.LastError = ""
		return nil
	}); err != nil {
		a.setError(err)
		return
	}
	if err := a.executeInitialInstall(ctx, plan); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			a.markTargetDisconnectedOnTimeout(plan.targetRef, ctxErr)
			err = fmt.Errorf("initial installation was canceled or exceeded its bounded execution window: %w", ctxErr)
		} else {
			a.markTargetDisconnectedIfSSHUnavailable(plan.targetRef)
		}
		a.setError(err)
		a.appendLog("Installation stopped before final verification. Inspect the remote host before any retry.")
		_ = a.updateOperation(plan.ID, func(op *setupOperation) error {
			op.Status = setupOperationNeedsInspection
			op.RequiresInspection = true
			op.LastError = "Execution stopped before final verification. Inspect the remote host before any retry."
			for i := range op.Steps {
				if op.Steps[i].Status == "running" {
					op.Steps[i].Status = "unknown"
					now := time.Now().UTC()
					op.Steps[i].FinishedAt = &now
					op.Steps[i].Detail = "The remote outcome could not be confirmed."
				}
			}
			return nil
		})
		return
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		a.markTargetDisconnectedOnTimeout(plan.targetRef, ctxErr)
		a.setError(fmt.Errorf("initial installation was canceled before manifest verification: %w", ctxErr))
		_ = a.updateOperation(plan.ID, func(op *setupOperation) error {
			op.Status = setupOperationNeedsInspection
			op.RequiresInspection = true
			op.LastError = "The installer returned, but the Setup execution context ended before manifest verification."
			return nil
		})
		return
	}
	// Read the installer-generated deployment/node UUIDs from the fixed-path,
	// root-owned and validated manifest before exposing the PKI controls.
	manifest, manifestErr := inspectRemoteDeploymentManifest(plan.targetRef.client, plan.targetRef.useSudo)
	if ctxErr := ctx.Err(); ctxErr != nil {
		a.markTargetDisconnectedOnTimeout(plan.targetRef, ctxErr)
		manifestErr = fmt.Errorf("initial installation manifest verification was canceled or exceeded its bounded execution window: %w", ctxErr)
	}
	if manifestErr == nil {
		master, ok := setupManifestMasterNode(manifest)
		if !ok || manifest.Profile != "single-node-sqlite" {
			manifestErr = errors.New("the installed manifest does not describe the supported single-node Master profile")
		} else if _, ok := setupManifestComponent(master, "database"); !ok {
			manifestErr = errors.New("the installed deployment manifest does not declare the embedded SQLite component")
		}
	}
	a.markTargetDisconnectedOnTimeout(plan.targetRef, manifestErr)
	if manifestErr != nil {
		a.setError(fmt.Errorf("base installation completed, but Setup could not validate the generated deployment/node identities; do not continue to PKI or retry installation until the remote manifest is inspected: %w", manifestErr))
		a.appendLog("The base installer completed, but manifest identity verification failed. Setup is blocking further first-run steps pending inspection.")
		_ = a.updateOperation(plan.ID, func(op *setupOperation) error {
			op.Status = setupOperationNeedsInspection
			op.RequiresInspection = true
			op.LastError = "The base installer completed, but the generated deployment manifest could not be validated."
			return nil
		})
		return
	}
	a.mu.Lock()
	a.deploymentIdentity = &setupDeploymentIdentity{DeploymentID: manifest.DeploymentID, MasterNodeID: manifest.MasterNodeID, Profile: manifest.Profile}
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Verified generated deployment ID %s and Master node ID %s from the protected deployment manifest.", manifest.DeploymentID, manifest.MasterNodeID))
	now := time.Now().UTC()
	if err := a.updateOperation(plan.ID, func(op *setupOperation) error {
		op.Status = setupOperationInstalled
		op.InstalledAt = &now
		op.RequiresInspection = false
		op.LastError = ""
		return nil
	}); err != nil {
		a.setError(err)
		return
	}
	a.mu.Lock()
	a.installed = true
	// The fresh-install target was not an existing deployment when Setup first
	// connected. Only after the protected manifest has been validated may the
	// PKI/NATS workflow treat this same verified target as installed.
	if a.target != nil && a.target == plan.targetRef {
		a.target.state.ExistingInstallation = true
	}
	a.mu.Unlock()
	a.appendLog("Initial Euryphos Master installation completed. The Master deployment manifest was created on the remote host.")
}

// executeInitialInstall executes the approved installation steps on the remote target.
func (a *setupApp) executeInitialInstall(ctx context.Context, plan *setupPlan) error {
	if plan == nil || plan.targetRef == nil || len(plan.installer) == 0 {
		return errors.New("approved deployment plan is incomplete")
	}
	target := plan.targetRef
	client := target.client
	if client == nil {
		return errors.New("remote SSH session is no longer connected")
	}
	useSudo := target.useSudo
	sha := plan.SourceCommit
	script := plan.installer
	if !setupCommitPattern.MatchString(sha) {
		return errors.New("approved plan contains an invalid source commit SHA")
	}
	installerHash := sha256.Sum256(script)
	if hex.EncodeToString(installerHash[:]) != plan.InstallerSHA256 {
		return errors.New("approved installer content does not match the deployment plan digest")
	}
	a.appendLog(fmt.Sprintf("Executing approved plan %s using pinned source commit %s (installer SHA-256 %s).", plan.ID, sha[:12], plan.InstallerSHA256))
	if err := a.setOperationStep(plan.ID, "installer_transfer", "running", "Transferring the pinned installer over the verified SSH session."); err != nil {
		return fmt.Errorf("record installer transfer start: %w", err)
	}

	randomSuffix := make([]byte, 12)
	if _, err := rand.Read(randomSuffix); err != nil {
		return fmt.Errorf("generate temporary remote installer name: %w", err)
	}
	tempName := "/tmp/euryphos-setup-" + sha[:12] + "-" + hex.EncodeToString(randomSuffix) + ".sh"
	upload, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("open remote upload session: %w", err)
	}
	stdin, err := upload.StdinPipe()
	if err != nil {
		_ = upload.Close()
		return fmt.Errorf("open remote installer transfer: %w", err)
	}
	var transferErr bytes.Buffer
	upload.Stderr = &transferErr
	if err := upload.Start("umask 077; set -C; cat > " + tempName); err != nil {
		_ = upload.Close()
		return fmt.Errorf("start remote installer transfer: %w", err)
	}
	if _, err := io.Copy(stdin, bytes.NewReader(script)); err != nil {
		_ = stdin.Close()
		_ = upload.Close()
		return fmt.Errorf("transfer installer to remote host: %w", err)
	}
	if err := stdin.Close(); err != nil {
		_ = upload.Close()
		return fmt.Errorf("finish installer transfer: %w", err)
	}
	if err := upload.Wait(); err != nil {
		return fmt.Errorf("remote installer transfer failed: %w %s", err, strings.TrimSpace(transferErr.String()))
	}
	a.appendLog("Pinned installer transferred over the authenticated SSH connection.")
	if err := a.setOperationStep(plan.ID, "installer_transfer", "succeeded", "The exact reviewed installer bytes were transferred over the verified SSH session."); err != nil {
		return fmt.Errorf("record installer transfer completion: %w", err)
	}
	if err := a.setOperationStep(plan.ID, "installer_execution", "running", "Executing the reviewed installer pinned to the recorded source commit."); err != nil {
		return fmt.Errorf("record installer execution start: %w", err)
	}

	// Re-verify the exact reviewed installer bytes on the target before
	// execution. SSH protects transport in transit; this check also detects a
	// truncated, replaced or modified staged file before invoking its shell.
	command := "test -f '" + tempName + "' && test ! -L '" + tempName + "' && chmod 700 -- '" + tempName + "' && "
	command += "printf '%s  %s\\n' '" + plan.InstallerSHA256 + "' '" + tempName + "' | sha256sum --check --status && "
	prefix := "env EURYPHOS_SOURCE_BUILD=1 EURYPHOS_SOURCE_SHA=" + sha + " EURYPHOS_HTTPS_LISTEN=" + plan.ManagementHTTPSListen + " bash " + tempName + " install"
	if useSudo {
		command += "sudo -n " + prefix
	} else {
		command += prefix
	}
	command += "; status=$?; rm -f " + tempName + "; exit $status"

	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("open remote installation session: %w", err)
	}
	defer session.Close()
	logWriter := &setupLogWriter{app: a}
	session.Stdout = logWriter
	session.Stderr = logWriter
	if err := session.Start(command); err != nil {
		return fmt.Errorf("start remote installer: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("remote installer failed: %w", err)
		}
	case <-ctx.Done():
		_ = session.Close()
		return fmt.Errorf("remote installation timed out: %w", ctx.Err())
	}
	if err := a.setOperationStep(plan.ID, "installer_execution", "succeeded", "The remote installer exited successfully."); err != nil {
		return fmt.Errorf("record installer execution completion: %w", err)
	}
	if err := a.setOperationStep(plan.ID, "master_health_check", "running", "Checking the Master health endpoint over the authenticated SSH session."); err != nil {
		return fmt.Errorf("record Master health-check start: %w", err)
	}

	health, err := remoteOutput(client, remoteMasterHTTPSCommand(`curl --silent --show-error --fail --noproxy "*" --cacert "$trust_bundle" --connect-to "$connect_to" --connect-timeout 3 --max-time 8 "https://$url_host:$https_port/api/health"`))
	var healthResult struct {
		Status string `json:"status"`
	}
	if err != nil || json.Unmarshal([]byte(health), &healthResult) != nil || healthResult.Status != "ok" {
		return fmt.Errorf("remote Master did not pass its post-install health check: %s %v", strings.TrimSpace(health), err)
	}
	if err := a.setOperationStep(plan.ID, "master_health_check", "succeeded", "The Master returned status=ok from its local health endpoint."); err != nil {
		return fmt.Errorf("record Master health-check completion: %w", err)
	}
	return nil
}

// currentMainSHA returns the current Server main commit identifier.
func currentMainSHA(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/gitarman94/Euryphos/commits/main", nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Euryphos-Setup")
	client := &http.Client{Timeout: 20 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("resolve installer source: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("resolve installer source: GitHub returned HTTP %d", response.StatusCode)
	}
	var data struct {
		SHA string `json:"sha"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&data); err != nil {
		return "", fmt.Errorf("decode installer source commit: %w", err)
	}
	if !setupCommitPattern.MatchString(data.SHA) {
		return "", errors.New("GitHub returned an invalid source commit")
	}
	return data.SHA, nil
}

// resolveSetupInstallerSourceCommit returns the immutable installer source
// revision used by a deployment plan. Normal builds track main at plan creation;
// an explicitly pinned qualification build must use its exact compiled commit.
// Invalid pins fail closed and never fall back to main.
func resolveSetupInstallerSourceCommit(
	ctx context.Context,
	pinned string,
	resolveMain func(context.Context) (string, error),
) (string, error) {
	if pinned != "" {
		if !setupCommitPattern.MatchString(pinned) {
			return "", errors.New("Setup build contains an invalid pinned installer source commit")
		}
		return strings.ToLower(pinned), nil
	}
	if resolveMain == nil {
		return "", errors.New("Setup has no default installer source resolver")
	}
	return resolveMain(ctx)
}

// downloadInstaller downloads the verified installer artifact.
func downloadInstaller(ctx context.Context, sha string) ([]byte, error) {
	if len(sha) != 40 {
		return nil, errors.New("invalid source commit")
	}
	url := "https://raw.githubusercontent.com/gitarman94/Euryphos/" + sha + "/scripts/install.sh"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Euryphos-Setup")
	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download pinned installer: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download pinned installer: GitHub returned HTTP %d", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read pinned installer: %w", err)
	}
	if len(content) == 0 || len(content) >= 2<<20 || !bytes.HasPrefix(content, []byte("#!/usr/bin/env bash")) {
		return nil, errors.New("downloaded installer is empty, too large or has an unexpected format")
	}
	return content, nil
}

type setupLogWriter struct{ app *setupApp }

// Write captures installer output within the configured limit.
func (w *setupLogWriter) Write(data []byte) (int, error) {
	for _, line := range strings.Split(string(data), string([]byte{10})) {
		line = strings.TrimSpace(line)
		if line != "" {
			w.app.appendLog(line)
		}
	}
	return len(data), nil
}

// statusSnapshot returns a consistent snapshot of Setup operation status.
func (a *setupApp) statusSnapshot() setupStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	snapshot := setupStatus{
		Installing: a.installing, Installed: a.installed, AdminCreated: a.adminCreated,
		DeploymentIdentity: a.deploymentIdentity,
		LastError: a.lastError, Logs: append([]string(nil), a.logs...),
		Operations: []setupOperation{}, JournalAvailable: a.journal != nil, JournalError: a.journalError, Handoff: a.handoff,
	}
	if a.journal != nil {
		snapshot.Operations = a.journal.list()
	}
	if a.target != nil {
		snapshot.Target = a.target.state
		snapshot.Connected = a.target.client != nil && a.target.state.Connected
	}
	if snapshot.Logs == nil {
		snapshot.Logs = []string{}
	}
	return snapshot
}

// status returns the current Setup operation status.
func (a *setupApp) status(w http.ResponseWriter, r *http.Request) {
	writeSetup(w, http.StatusOK, a.statusSnapshot())
}

// disconnect closes the current remote Setup connection.
func (a *setupApp) disconnect(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "cannot disconnect while an installation is running"})
		return
	}
	a.closeTargetLocked()
	if a.pending != nil && a.pending.authCloser != nil { _ = a.pending.authCloser.Close() }
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	a.mu.Unlock()
	a.appendLog("Remote SSH session closed.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "disconnected"})
}

// appendLog appends a message to the Setup operation log.
func (a *setupApp) appendLog(line string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logs = append(a.logs, line)
	if len(a.logs) > 500 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-500:]...)
	}
}

// setError records the current Setup operation error.
func (a *setupApp) setError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastError = err.Error()
}

// close closes Setup resources and remote connections.
func (a *setupApp) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeTargetLocked()
	if a.pending != nil && a.pending.authCloser != nil { _ = a.pending.authCloser.Close() }
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	// Drop the ephemeral SSH private identity when this Setup session exits.
	a.sshUserSigner = nil
}

// writeSetup writes a JSON response from the Setup interface.
func writeSetup(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
