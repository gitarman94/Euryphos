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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/gitarman94/euryphos/internal/deploymentmanifest"
)

//go:embed ui.html
var uiFiles embed.FS

type setupApp struct {
	mu             sync.Mutex
	token          string
	knownHostsPath string
	pending        *pendingTarget
	pendingKey     ssh.PublicKey
	pendingKeyHost string
	target         *targetConnection
	plan           *setupPlan
	installing     bool
	installed      bool
	adminCreated   bool
	lastError      string
	lastOperationResult string
	logs           []string
	journal        *operationJournal
	journalPath    string
	journalInitErr error
	deployment     *deploymentInspection
	deploymentErr  string
	installWG      sync.WaitGroup
}

var setupAdminUsernamePattern = regexp.MustCompile("^[A-Za-z0-9._@-]{3,64}$")
var setupCommitPattern = regexp.MustCompile("^[a-fA-F0-9]{40}$")
var setupPlanIDPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var setupPlanDigestPattern = regexp.MustCompile("^[a-f0-9]{64}$")

type apiResponse map[string]any

type deploymentInspection struct {
	Manifest             deploymentmanifest.Manifest `json:"manifest"`
	Master               deploymentmanifest.Node     `json:"master"`
	TargetMatchesMaster  bool                         `json:"target_matches_master"`
	IdentitySummary      string                       `json:"identity_summary"`
	ServiceState         string                       `json:"service_state"`
	InstalledVersion     string                       `json:"installed_version"`
	APIListen            string                       `json:"api_listen"`
	UIListen             string                       `json:"ui_listen"`
	InspectedAt          time.Time                    `json:"inspected_at"`
	Warnings             []string                     `json:"warnings"`
}

type repairSettings struct {
	APIListen string `json:"api_listen"`
	UIListen  string `json:"ui_listen"`
}

type setupPlan struct {
	ID              string      `json:"id"`
	Digest          string      `json:"digest"`
	CreatedAt       time.Time   `json:"created_at"`
	ExpiresAt       time.Time   `json:"expires_at"`
	Profile         string      `json:"profile"`
	OperationType   string      `json:"operation_type"`
	Baseline        *deploymentInspection `json:"baseline,omitempty"`
	RepairSettings  *repairSettings `json:"repair_settings,omitempty"`
	UpgradeBaseline *upgradeBaseline `json:"upgrade_baseline,omitempty"`
	SourceArchiveSHA256 string `json:"source_archive_sha256,omitempty"`
	SourceCommit    string      `json:"source_commit"`
	InstallerSHA256 string      `json:"installer_sha256"`
	Target          targetState `json:"target"`
	Actions         []string    `json:"actions"`
	targetRef       *targetConnection
	installer       []byte
	sourceArchive   []byte
}

type setupPlanDigestPayload struct {
	ID              string      `json:"id"`
	CreatedAt       time.Time   `json:"created_at"`
	ExpiresAt       time.Time   `json:"expires_at"`
	Profile         string      `json:"profile"`
	OperationType   string      `json:"operation_type"`
	Baseline        *deploymentInspection `json:"baseline,omitempty"`
	RepairSettings  *repairSettings `json:"repair_settings,omitempty"`
	UpgradeBaseline *upgradeBaseline `json:"upgrade_baseline,omitempty"`
	SourceArchiveSHA256 string `json:"source_archive_sha256,omitempty"`
	SourceCommit    string      `json:"source_commit"`
	InstallerSHA256 string      `json:"installer_sha256"`
	Target          targetState `json:"target"`
	Actions         []string    `json:"actions"`
}

func calculateSetupPlanDigest(plan *setupPlan) (string, error) {
	payload := setupPlanDigestPayload{
		ID: plan.ID, CreatedAt: plan.CreatedAt, ExpiresAt: plan.ExpiresAt,
		Profile: plan.Profile, OperationType: plan.OperationType, Baseline: plan.Baseline,
		RepairSettings: plan.RepairSettings, UpgradeBaseline: plan.UpgradeBaseline,
		SourceArchiveSHA256: plan.SourceArchiveSHA256, SourceCommit: plan.SourceCommit,
		InstallerSHA256: plan.InstallerSHA256, Target: plan.Target,
		Actions: plan.Actions,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode deployment plan: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type setupStatus struct {
	Target       targetState       `json:"target"`
	Connected    bool              `json:"connected"`
	Installing   bool              `json:"installing"`
	Installed    bool              `json:"installed"`
	AdminCreated bool              `json:"admin_created"`
	LastError    string            `json:"last_error"`
	LastOperationResult string     `json:"last_operation_result,omitempty"`
	Logs         []string          `json:"logs"`
	Operations        []operationRecord      `json:"operations"`
	JournalError      string                 `json:"journal_error,omitempty"`
	Deployment        *deploymentInspection  `json:"deployment,omitempty"`
	DeploymentError   string                 `json:"deployment_error,omitempty"`
}

func newSetupApp(token string) *setupApp {
	path, err := defaultOperationJournalPath()
	return &setupApp{token: token, logs: []string{}, journalPath: path, journalInitErr: err}
}

func (a *setupApp) initializeJournal() error {
	if a.journalInitErr != nil {
		return a.journalInitErr
	}
	journal, err := openOperationJournal(a.journalPath)
	if err != nil {
		return err
	}
	a.journal = journal
	return nil
}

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
	page := strings.ReplaceAll(string(data), "__EURYPHOS_SETUP_TOKEN__", a.token)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(page))
}

func (a *setupApp) localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			http.Error(w, "local access only", http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := http.NewRequest(http.MethodGet, origin, nil)
			if err != nil || u.URL.Host != r.Host || (u.URL.Scheme != "http" && u.URL.Scheme != "https") {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (a *setupApp) requireLocalToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Euryphos-Setup-Token") != a.token {
			http.Error(w, "unauthorized local Setup request", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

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

func (a *setupApp) connect(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if !decodeSetupJSON(w, r, &req) {
		return
	}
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
	a.appendLog("SSH host fingerprint explicitly approved and saved to the workstation's known_hosts file.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "connected", "target": state})
}

func (a *setupApp) createPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Profile string `json:"profile"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if req.Profile != "basic" {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "only the Basic Master + embedded SQLite profile is currently executable"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect and verify a remote Debian 13 host first"})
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
	a.plan = nil
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	a.appendLog("Resolving and downloading the exact installer revision for deployment review.")
	sha, err := currentMainSHA(ctx)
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

	created := time.Now().UTC()
	plan := &setupPlan{
		ID: hex.EncodeToString(idBytes),
		CreatedAt: created,
		ExpiresAt: created.Add(15*time.Minute),
		Profile: "basic",
		OperationType: "initial_install",
		SourceCommit: sha,
		InstallerSHA256: hex.EncodeToString(installerHash[:]),
		Target: refreshed,
		Actions: []string{
			"Use the already verified SSH host identity and the connected root/non-interactive-sudo account.",
			"Verify all configured Debian APT mirrors by downloading signed repository indexes into a temporary isolated index/cache directory, then remove that temporary state.",
			"During installation, refresh the system package indexes and install ca-certificates, curl, jq, sqlite3, util-linux and the Debian Go toolchain using the configured APT sources.",
			"Download the Euryphos source archive at commit "+sha+" and build the Linux "+refreshed.Architecture+" Master binary.",
			"Install the Euryphos systemd service and protected server configuration on this host.",
			"Initialize or preserve the local SQLite database and create/preserve the Master deployment manifest.",
			"Start or restart the Master service and verify its local health endpoint at http://127.0.0.1:80/api/health.",
			"Return to Setup to create the first primary administrator through the SSH-protected localhost bootstrap endpoint.",
		},
		targetRef: target,
		installer: append([]byte(nil), script...),
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not calculate the deployment plan digest"})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the remote connection changed while the deployment plan was being prepared; reconnect and review again"})
		return
	}
	target.state = refreshed
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the durable Setup operation journal is unavailable"})
		return
	}
	if err := a.journal.createPlan(plan); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not persist the deployment plan: " + err.Error()})
		return
	}
	a.plan = plan
	a.lastError = ""
	a.mu.Unlock()

	a.appendLog(fmt.Sprintf("Created deployment plan %s, pinned to source commit %s and installer SHA-256 %s.", plan.ID, plan.SourceCommit[:12], plan.InstallerSHA256))
	writeSetup(w, http.StatusOK, apiResponse{"status": "plan_ready", "plan": plan})
}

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
	if plan.OperationType != "initial_install" || plan.Profile != "basic" || plan.SourceCommit == "" || len(plan.installer) == 0 {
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
	if err := validateBasicInstallTarget(refreshed); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	if a.target != target || a.plan != plan || target.client == nil || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the target or plan changed before approval could be applied; generate and review a new plan"})
		return
	}
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the durable Setup operation journal is unavailable"})
		return
	}
	if err := a.journal.approve(plan.ID, plan.Digest); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if err := a.journal.start(plan.ID); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "approval was recorded but execution could not be journaled: " + err.Error()})
		return
	}
	target.state = refreshed
	a.installing = true
	a.lastError = ""
	a.plan = nil
	a.installWG.Add(1)
	a.mu.Unlock()

	go a.runInitialInstall(plan)
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "install_started", "plan_id": plan.ID, "source_commit": plan.SourceCommit})
}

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
	a.mu.Unlock()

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
	command := "curl --silent --show-error --max-time 30 --header 'Content-Type: application/json' --data-binary @- --write-out '\n__EURYPHOS_HTTP_STATUS__:%{http_code}' http://127.0.0.1:80/api/v1/auth/setup"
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
	marker := "__EURYPHOS_HTTP_STATUS__:"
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

	a.mu.Lock()
	a.adminCreated = true
	a.mu.Unlock()
	a.appendLog("The first primary server administrator was created through the workstation Setup UI.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "admin_created", "username": req.Username})
}

func (a *setupApp) runInitialInstall(plan *setupPlan) {
	defer a.installWG.Done()
	defer func() {
		a.mu.Lock()
		a.installing = false
		a.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	if err := a.executeInitialInstall(ctx, plan); err != nil {
		if a.journal != nil {
			_ = a.journal.fail(plan.ID, err.Error())
		}
		a.setError(err)
		a.appendLog("Installation failed. Review the remote installer output and service diagnostics before retrying.")
		return
	}
	if a.journal != nil {
		if err := a.journal.complete(plan.ID); err != nil {
			_ = a.journal.fail(plan.ID, "could not persist successful operation completion: "+err.Error())
			a.setError(fmt.Errorf("installation passed its remote health check but journal completion failed: %w", err))
			return
		}
	}
	a.mu.Lock()
	a.installed = true
	a.mu.Unlock()
	a.appendLog("Initial Euryphos Master installation completed. The Master deployment manifest was created on the remote host.")
}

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

	randomSuffix := make([]byte, 12)
	if _, err := rand.Read(randomSuffix); err != nil {
		return fmt.Errorf("generate temporary remote installer name: %w", err)
	}
	tempName := "/tmp/euryphos-setup-" + sha[:12] + "-" + hex.EncodeToString(randomSuffix) + ".sh"

	if err := a.runJournaledStep(plan.ID, "transfer_installer", func() error {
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
		return nil
	}); err != nil {
		return err
	}

	if err := a.runJournaledStep(plan.ID, "run_installer", func() error {
		command := "chmod 700 " + tempName + " && "
		prefix := "env EURYPHOS_SOURCE_BUILD=1 EURYPHOS_SOURCE_SHA=" + sha + " bash " + tempName + " install"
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
		return nil
	}); err != nil {
		return err
	}

	if err := a.runJournaledStep(plan.ID, "verify_master", func() error {
		health, err := remoteOutput(client, "curl -fsS --connect-timeout 3 --max-time 8 http://127.0.0.1:80/api/health")
		var healthResult struct {
			Status string `json:"status"`
		}
		if err != nil || json.Unmarshal([]byte(health), &healthResult) != nil || healthResult.Status != "ok" {
			return fmt.Errorf("remote Master did not pass its post-install health check: %s %v", strings.TrimSpace(health), err)
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

func (a *setupApp) runJournaledStep(operationID, stepID string, run func() error) error {
	if a.journal == nil {
		return errors.New("the durable Setup operation journal is unavailable")
	}
	if err := a.journal.startStep(operationID, stepID); err != nil {
		return fmt.Errorf("could not journal step %s before execution: %w", stepID, err)
	}
	if err := run(); err != nil {
		_ = a.journal.failStep(operationID, stepID, err.Error())
		return err
	}
	if err := a.journal.completeStep(operationID, stepID); err != nil {
		return fmt.Errorf("step %s completed but its journal update failed: %w", stepID, err)
	}
	return nil
}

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

func (w *setupLogWriter) Write(data []byte) (int, error) {
	for _, line := range strings.Split(string(data), string([]byte{10})) {
		line = strings.TrimSpace(line)
		if line != "" {
			w.app.appendLog(line)
		}
	}
	return len(data), nil
}

const remoteDeploymentManifestPath = "/var/lib/euryphos/deployment/manifest.json"

type remoteManifestFacts struct {
	FQDN             string
	Hostname         string
	Addresses        []string
	ServiceState     string
	InstalledVersion string
	APIListen        string
	UIListen         string
}

func quoteRemoteShell(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func buildDeploymentManifestReadCommand(useSudo bool) string {
	script := "set -eu\n" +
		"manifest='" + remoteDeploymentManifestPath + "'\n" +
		"test -f \"$manifest\"\n" +
		"test ! -L \"$manifest\"\n" +
		"size=\"$(stat -c '%s' -- \"$manifest\")\"\n" +
		"mode=\"$(stat -c '%a' -- \"$manifest\")\"\n" +
		"printf '__EURYPHOS_MANIFEST_META__=%s|%s\\n' \"$size\" \"$mode\"\n" +
		"printf '__EURYPHOS_REMOTE_FQDN__='\n" +
		"hostname -f 2>/dev/null || hostname\n" +
		"printf '__EURYPHOS_REMOTE_HOSTNAME__='\n" +
		"hostname\n" +
		"printf '__EURYPHOS_REMOTE_ADDRS__='\n" +
		"hostname -I 2>/dev/null || true\n" +
		"printf '__EURYPHOS_SERVICE_STATE__='\n" +
		"systemctl is-active euryphos.service 2>/dev/null || true\n" +
		"printf '__EURYPHOS_VERSION__='\n" +
		"if [ -r /opt/euryphos/current/VERSION ]; then head -c 128 /opt/euryphos/current/VERSION; else printf 'unknown'; fi\n" +
		"config='/etc/euryphos/euryphos.env'\n" +
		"test -f \"$config\" && test ! -L \"$config\"\n" +
		"printf '__EURYPHOS_API_LISTEN__='\n" +
		"awk -F= '$1 == \"EURYPHOS_API_LISTEN\" { count++; value=substr($0,index($0,\"=\")+1) } END { if (count > 1) exit 42; gsub(/^\\\"|\\\"$/, \"\", value); if (value == \"\") value=\":80\"; print value }' \"$config\"\n" +
		"printf '__EURYPHOS_UI_LISTEN__='\n" +
		"awk -F= '$1 == \"EURYPHOS_LISTEN\" { count++; value=substr($0,index($0,\"=\")+1) } END { if (count > 1) exit 42; gsub(/^\\\"|\\\"$/, \"\", value); if (value == \"\") value=\":8080\"; print value }' \"$config\"\n" +
		"printf '\\n__EURYPHOS_MANIFEST_DATA__\\n'\n" +
		"head -c 1048577 \"$manifest\"\n"
	if useSudo {
		return "sudo -n sh -c " + quoteRemoteShell(script)
	}
	return script
}

func parseRemoteDeploymentManifest(output []byte) (deploymentmanifest.Manifest, remoteManifestFacts, error) {
	var facts remoteManifestFacts
	marker := []byte("__EURYPHOS_MANIFEST_DATA__\n")
	index := bytes.Index(output, marker)
	if index < 0 {
		return deploymentmanifest.Manifest{}, facts, errors.New("remote manifest response is incomplete")
	}
	header := string(output[:index])
	meta := captureValue(header, "__EURYPHOS_MANIFEST_META__=")
	metaParts := strings.Split(meta, "|")
	if len(metaParts) != 2 {
		return deploymentmanifest.Manifest{}, facts, errors.New("remote manifest response did not include valid file metadata")
	}
	size, err := strconv.ParseInt(metaParts[0], 10, 64)
	if err != nil || size <= 0 || size > deploymentmanifest.MaxSize {
		return deploymentmanifest.Manifest{}, facts, errors.New("remote deployment manifest is empty or exceeds the 1 MiB limit")
	}
	mode, err := strconv.ParseUint(metaParts[1], 8, 32)
	if err != nil || mode&0o077 != 0 {
		return deploymentmanifest.Manifest{}, facts, errors.New("remote deployment manifest permissions are not private")
	}
	data := output[index+len(marker):]
	if int64(len(data)) != size {
		return deploymentmanifest.Manifest{}, facts, errors.New("remote deployment manifest changed or was truncated during inspection")
	}
	manifest, err := deploymentmanifest.Decode(data)
	if err != nil {
		return deploymentmanifest.Manifest{}, facts, fmt.Errorf("remote deployment manifest is invalid: %w", err)
	}
	facts.FQDN = strings.TrimSpace(captureValue(header, "__EURYPHOS_REMOTE_FQDN__="))
	facts.Hostname = strings.TrimSpace(captureValue(header, "__EURYPHOS_REMOTE_HOSTNAME__="))
	facts.Addresses = strings.Fields(captureValue(header, "__EURYPHOS_REMOTE_ADDRS__="))
	facts.ServiceState = strings.TrimSpace(captureValue(header, "__EURYPHOS_SERVICE_STATE__="))
	facts.InstalledVersion = strings.TrimSpace(captureValue(header, "__EURYPHOS_VERSION__="))
	facts.APIListen = strings.TrimSpace(captureValue(header, "__EURYPHOS_API_LISTEN__="))
	facts.UIListen = strings.TrimSpace(captureValue(header, "__EURYPHOS_UI_LISTEN__="))
	if _, _, err := net.SplitHostPort(facts.APIListen); err != nil {
		return deploymentmanifest.Manifest{}, facts, fmt.Errorf("remote API listener is invalid: %w", err)
	}
	if _, _, err := net.SplitHostPort(facts.UIListen); err != nil {
		return deploymentmanifest.Manifest{}, facts, fmt.Errorf("remote UI listener is invalid: %w", err)
	}
	return manifest, facts, nil
}

func normalizeDeploymentHost(value string) string {
	value = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(value), "."))
	return strings.Trim(value, "[]")
}

func deploymentTargetMatchesMaster(master deploymentmanifest.Node, target targetState, facts remoteManifestFacts) bool {
	expected := map[string]struct{}{}
	for _, value := range append([]string{master.Management.Host, master.FQDN, master.Hostname}, master.Addresses...) {
		if normalized := normalizeDeploymentHost(value); normalized != "" {
			expected[normalized] = struct{}{}
		}
	}
	observed := append([]string{target.Host, facts.FQDN, facts.Hostname}, facts.Addresses...)
	for _, value := range observed {
		if normalized := normalizeDeploymentHost(value); normalized != "" {
			if _, ok := expected[normalized]; ok {
				return true
			}
		}
	}
	return false
}

func normalizeDeploymentArchitecture(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "x86_64", "x64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func buildDeploymentInspection(manifest deploymentmanifest.Manifest, target targetState, facts remoteManifestFacts) (deploymentInspection, error) {
	master, ok := manifest.Master()
	if !ok {
		return deploymentInspection{}, errors.New("deployment manifest does not contain its declared Master node")
	}
	inspection := deploymentInspection{
		Manifest: manifest, Master: master,
		TargetMatchesMaster: deploymentTargetMatchesMaster(master, target, facts),
		ServiceState: facts.ServiceState, InstalledVersion: facts.InstalledVersion,
		APIListen: facts.APIListen, UIListen: facts.UIListen,
		InspectedAt: time.Now().UTC(), Warnings: []string{},
	}
	if inspection.TargetMatchesMaster {
		inspection.IdentitySummary = "The connected SSH host matches the Master node identity recorded in the deployment manifest."
	} else {
		inspection.IdentitySummary = "The connected SSH host could not be matched to the Master node hostname, FQDN, management address or recorded addresses. No lifecycle action should be approved until this identity difference is explained."
		inspection.Warnings = append(inspection.Warnings, "Connected SSH target does not match the Master identity in the manifest.")
	}
	if master.Platform.Family != "" && !strings.EqualFold(master.Platform.Family, target.OS) {
		inspection.Warnings = append(inspection.Warnings, fmt.Sprintf("Manifest platform family %q differs from observed OS %q.", master.Platform.Family, target.OS))
	}
	if master.Platform.Version != "" && master.Platform.Version != target.Version {
		inspection.Warnings = append(inspection.Warnings, fmt.Sprintf("Manifest platform version %q differs from observed OS version %q.", master.Platform.Version, target.Version))
	}
	manifestArch := normalizeDeploymentArchitecture(master.Platform.Architecture)
	observedArch := normalizeDeploymentArchitecture(target.Architecture)
	if manifestArch != "" && observedArch != "" && manifestArch != observedArch {
		inspection.Warnings = append(inspection.Warnings, fmt.Sprintf("Manifest architecture %q differs from observed architecture %q.", master.Platform.Architecture, target.Architecture))
	}
	if inspection.ServiceState != "active" {
		inspection.Warnings = append(inspection.Warnings, fmt.Sprintf("Master systemd service state is %q, not active.", inspection.ServiceState))
	}
	var recordedMasterVersion string
	for _, component := range master.Components {
		if component.Name == "master" {
			recordedMasterVersion = component.Version
			break
		}
	}
	if recordedMasterVersion != "" && inspection.InstalledVersion != "" && inspection.InstalledVersion != "unknown" &&
		recordedMasterVersion != inspection.InstalledVersion {
		inspection.Warnings = append(inspection.Warnings, fmt.Sprintf("Manifest records Master version %q but the installed VERSION file reports %q.", recordedMasterVersion, inspection.InstalledVersion))
	}
	return inspection, nil
}

func (a *setupApp) inspectDeployment(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "cannot inspect deployment metadata while an installation is running"})
		return
	}
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to an existing Euryphos installation using its verified SSH host key first"})
		return
	}
	client := target.client
	targetFacts := target.state
	useSudo := target.useSudo
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	command := buildDeploymentManifestReadCommand(useSudo)
	output, err := remoteOutputWithContext(ctx, client, command)
	if err != nil {
		a.mu.Lock()
		if a.target == target {
			a.deployment = nil
			a.deploymentErr = "Could not read the deployment manifest over SSH: " + err.Error()
		}
		a.mu.Unlock()
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not inspect the existing deployment over SSH: " + err.Error()})
		return
	}
	manifest, facts, err := parseRemoteDeploymentManifest([]byte(output))
	if err != nil {
		a.mu.Lock()
		if a.target == target {
			a.deployment = nil
			a.deploymentErr = err.Error()
		}
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	inspection, err := buildDeploymentInspection(manifest, targetFacts, facts)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	a.mu.Lock()
	if a.target != target || target.client != client || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "SSH target changed during inspection; reconnect and inspect again"})
		return
	}
	a.deployment = &inspection
	a.deploymentErr = ""
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Read-only deployment inspection completed for deployment %s (%d node(s)).", manifest.DeploymentID, len(manifest.Nodes)))
	writeSetup(w, http.StatusOK, apiResponse{"status": "deployment_inspected", "inspection": inspection})
}

func (a *setupApp) statusSnapshot() setupStatus {
	a.mu.Lock()
	snapshot := setupStatus{
		Installing: a.installing, Installed: a.installed, AdminCreated: a.adminCreated,
		LastError: a.lastError, LastOperationResult: a.lastOperationResult, Logs: append([]string(nil), a.logs...),
		Deployment: a.deployment, DeploymentError: a.deploymentErr,
	}
	if a.target != nil {
		snapshot.Target = a.target.state
		snapshot.Connected = a.target.client != nil
	}
	a.mu.Unlock()
	if a.journal != nil {
		operations, err := a.journal.list()
		if err != nil {
			snapshot.JournalError = err.Error()
		} else {
			snapshot.Operations = operations
		}
	}
	if snapshot.Logs == nil {
		snapshot.Logs = []string{}
	}
	if snapshot.Operations == nil {
		snapshot.Operations = []operationRecord{}
	}
	return snapshot
}

func (a *setupApp) status(w http.ResponseWriter, r *http.Request) {
	writeSetup(w, http.StatusOK, a.statusSnapshot())
}

func (a *setupApp) recoverVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OperationID string `json:"operation_id"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.OperationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID is required"})
		return
	}

	a.mu.Lock()
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already running"})
		return
	}
	target := a.target
	journal := a.journal
	if target == nil || target.client == nil || !target.state.Connected || journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the target using its verified SSH host key before recovering the operation"})
		return
	}
	record, err := journal.get(req.OperationID)
	if err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusNotFound, apiResponse{"error": err.Error()})
		return
	}
	if record.Type != "initial_install" || (record.State != operationInterrupted && record.State != operationFailed) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "only an interrupted or failed initial-install operation can be recovered this way"})
		return
	}
	if len(record.Targets) != 1 {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the operation does not contain exactly one supported recovery target"})
		return
	}
	journalTarget := record.Targets[0]
	if !strings.EqualFold(target.state.Host, journalTarget.Host) ||
		target.state.Port != journalTarget.Port ||
		target.state.Username != journalTarget.Username {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the connected SSH target does not match the interrupted operation; reconnect to the original host and account"})
		return
	}
	if !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the target inspection did not find an Euryphos installation; manual inspection is required"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	sourceCommit := record.SourceCommit
	a.mu.Unlock()

	if !setupCommitPattern.MatchString(sourceCommit) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the journal does not contain a valid pinned source commit"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	command, err := buildRecoveryVerificationCommand(sourceCommit, useSudo)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	output, err := remoteOutputWithContext(ctx, client, command)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "read-only recovery verification failed; the operation remains interrupted: " + err.Error()})
		return
	}
	expectedVersion, verificationErr := validateRecoveryOutput(output, sourceCommit)
	if verificationErr != nil {
		writeSetup(w, http.StatusConflict, apiResponse{
			"error": "the target does not prove the approved release is fully active and healthy; the operation remains unresolved for manual inspection: " + verificationErr.Error(),
		})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client != client || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH connection changed during verification; reconnect and verify again"})
		return
	}
	if err := journal.recoverByVerifiedPostconditions(record.ID); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	a.installed = true
	a.lastError = ""
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Recovered interrupted operation %s after read-only verification of release %s and Master health.", record.ID, expectedVersion))
	writeSetup(w, http.StatusOK, apiResponse{"status": "operation_recovered", "operation_id": record.ID, "version": expectedVersion})
}

func buildRecoveryVerificationCommand(sourceCommit string, useSudo bool) (string, error) {
	if !setupCommitPattern.MatchString(sourceCommit) {
		return "", errors.New("invalid pinned source commit")
	}
	pgrep := "pgrep"
	privileged := ""
	if useSudo {
		pgrep = "sudo -n pgrep"
		privileged = "sudo -n "
	}
	processPattern := "[e]uryphos-setup-" + sourceCommit[:12] + "-[0-9a-f]{24}\\.sh install"
	command := "set -eu; command -v pgrep >/dev/null 2>&1 || exit 127; " +
		"if " + pgrep + " -f '" + processPattern + "' >/dev/null 2>&1; then " +
		"echo '__EURYPHOS_INSTALLER_RUNNING__=yes'; exit 0; " +
		"else status=$?; if [ \"$status\" -ne 1 ]; then exit \"$status\"; fi; fi; " +
		privileged + "test -s /var/lib/euryphos/deployment/manifest.json; " +
		privileged + "jq -e 'type == \"object\" and .schema_version == 1 and (.deployment_id | type == \"string\" and length > 0) and (.master_node_id | type == \"string\" and length > 0) and (.nodes | type == \"array\" and length > 0) and (.master_node_id as $master | any(.nodes[]; .id == $master))' /var/lib/euryphos/deployment/manifest.json >/dev/null; " +
		"test \"$(systemctl is-active euryphos.service)\" = active; " +
		"test -x /opt/euryphos/current/euryphos-server; " +
		"version=\"$(cat /opt/euryphos/current/VERSION)\"; " +
		"printf '__EURYPHOS_VERSION__=%s\\n' \"$version\"; " +
		"health=\"$(curl -fsS --connect-timeout 3 --max-time 8 http://127.0.0.1:80/api/health)\"; " +
		"printf '__EURYPHOS_HEALTH__=%s\\n' \"$health\""
	return command, nil
}

func validateRecoveryOutput(output, sourceCommit string) (string, error) {
	if !setupCommitPattern.MatchString(sourceCommit) {
		return "", errors.New("invalid pinned source commit")
	}
	if captureValue(output, "__EURYPHOS_INSTALLER_RUNNING__=") == "yes" {
		return "", errors.New("the matching remote installer process is still running; retry the read-only check after it exits")
	}
	expectedVersion := "main-" + sourceCommit[:12]
	actualVersion := captureValue(output, "__EURYPHOS_VERSION__=")
	if actualVersion != expectedVersion {
		return expectedVersion, fmt.Errorf("installed version %q does not match expected version %q", actualVersion, expectedVersion)
	}
	healthJSON := captureValue(output, "__EURYPHOS_HEALTH__=")
	var health struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(healthJSON), &health); err != nil || health.Status != "ok" {
		return expectedVersion, errors.New("Master health response is missing or not healthy")
	}
	return expectedVersion, nil
}

func remoteOutputWithContext(ctx context.Context, client *ssh.Client, command string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("open SSH verification session: %w", err)
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Start(command); err != nil {
		return "", fmt.Errorf("start read-only SSH verification: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return "", fmt.Errorf("remote verification command failed: %w", err)
		}
		return stdout.String(), nil
	case <-ctx.Done():
		_ = session.Close()
		return "", fmt.Errorf("remote verification timed out: %w", ctx.Err())
	}
}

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
	a.deployment = nil
	a.deploymentErr = ""
	a.mu.Unlock()
	a.appendLog("Remote SSH session closed.")
	writeSetup(w, http.StatusOK, apiResponse{"status": "disconnected"})
}

func (a *setupApp) appendLog(line string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logs = append(a.logs, line)
	if len(a.logs) > 500 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-500:]...)
	}
}

func (a *setupApp) setError(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lastError = err.Error()
}

func (a *setupApp) close() error {
	a.mu.Lock()
	a.closeTargetLocked()
	if a.pending != nil && a.pending.authCloser != nil {
		_ = a.pending.authCloser.Close()
	}
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	journal := a.journal
	a.mu.Unlock()

	// Closing the SSH client interrupts an active remote session. Keep the
	// exclusive journal lock until that goroutine records its final outcome.
	a.installWG.Wait()
	if journal != nil {
		return journal.close()
	}
	return nil
}

func writeSetup(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
