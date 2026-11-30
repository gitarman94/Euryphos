package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const setupExistingServiceStatusMarker = "__EURYPHOS_EXISTING_SERVICE__="

// This fixed script reports the existing release, service/SQLite metadata and
// a hash of the protected configuration file. It never prints configuration values.
const setupExistingServiceStatusScript = `set -euo pipefail
config="/etc/euryphos/euryphos.env"
current="/opt/euryphos/current"
data_root="/var/lib/euryphos"

if [[ -L "/etc/euryphos" || ! -d "/etc/euryphos" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_directory\n'
  exit 0
fi
config_dir_owner="$(stat -c '%u:%g' -- "/etc/euryphos")"
config_dir_mode="$(stat -c '%a' -- "/etc/euryphos")"
if [[ "$config_dir_owner" != "0:0" || ! "$config_dir_mode" =~ ^[0-7]{3,4}$ ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_directory_permissions\n'
  exit 0
fi
config_dir_mode_value=$((8#$config_dir_mode))
if (( (config_dir_mode_value & 0700) != 0700 || (config_dir_mode_value & 0022) != 0 )); then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_directory_permissions\n'
  exit 0
fi
if [[ -L "$config" || ! -f "$config" || ! -s "$config" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config\n'
  exit 0
fi
config_owner="$(stat -c '%u:%g' -- "$config")"
config_mode="$(stat -c '%a' -- "$config")"
config_size="$(stat -c '%s' -- "$config")"
if [[ "$config_owner" != "0:0" || ! "$config_mode" =~ ^[0-7]{3,4}$ || ! "$config_size" =~ ^[0-9]+$ ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_permissions\n'
  exit 0
fi
config_mode_value=$((8#$config_mode))
if (( config_mode_value != 0400 && config_mode_value != 0600 )); then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_permissions\n'
  exit 0
fi
config_sha="$(sha256sum -- "$config" | awk '{print $1}')"
if [[ ! "$config_sha" =~ ^[[:xdigit:]]{64}$ ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_config_digest\n'
  exit 0
fi
if [[ ! -L "$current" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=missing_release_link\n'
  exit 0
fi
release="$(readlink -f -- "$current")"
case "$release" in
  /opt/euryphos/releases/*) ;;
  *) printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_release_path\n'; exit 0 ;;
esac
if [[ ! -f "$release/VERSION" || ! -x "$release/euryphos-server" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=invalid_release\n'
  exit 0
fi
version="$(cat -- "$release/VERSION")"
if [[ ! "$version" =~ ^[A-Za-z0-9._+-]{1,128}$ ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=invalid_version\n'
  exit 0
fi

db_value="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) print "__duplicate__"; else if (count == 1) print value }' "$config")"
if [[ "$db_value" == "__duplicate__" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=duplicate_database_path\n'
  exit 0
fi
api_addr="$(awk -F= '$1 == "EURYPHOS_API_LISTEN" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) print "__duplicate__"; else if (count == 1) print value }' "$config")"
ui_addr="$(awk -F= '$1 == "EURYPHOS_LISTEN" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) print "__duplicate__"; else if (count == 1) print value }' "$config")"
if [[ "$api_addr" == "__duplicate__" || "$ui_addr" == "__duplicate__" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=duplicate_listener_config\n'
  exit 0
fi
api_addr="${api_addr:-:80}"
ui_addr="${ui_addr:-:8080}"
api_port="${api_addr##*:}"
ui_port="${ui_addr##*:}"
if [[ ! "$api_port" =~ ^[0-9]{1,5}$ || ! "$ui_port" =~ ^[0-9]{1,5}$ ]] || (( 10#$api_port < 1 || 10#$api_port > 65535 || 10#$ui_port < 1 || 10#$ui_port > 65535 )); then
  printf '__EURYPHOS_EXISTING_SERVICE__=invalid_listener_config\n'
  exit 0
fi
db_path="$db_value"
db_path="${db_path#\"}"
db_path="${db_path%\"}"
if [[ -z "$db_path" ]]; then db_path="$data_root/euryphos.db"; fi
case "$db_path" in
  "$data_root"/*) ;;
  *) printf '__EURYPHOS_EXISTING_SERVICE__=unsafe_database_path\n'; exit 0 ;;
esac
if [[ "$db_path" == *"/../"* || "$db_path" == *$'\n'* || -L "$db_path" || ! -f "$db_path" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=invalid_database_file\n'
  exit 0
fi
db_size="$(stat -c '%s' -- "$db_path")"
load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
if [[ "$load_state" != "loaded" ]]; then
  printf '__EURYPHOS_EXISTING_SERVICE__=service_not_loaded\n'
  exit 0
fi
case "$active_state" in
  active|activating|reloading|deactivating|inactive|failed|dead) ;;
  *) printf '__EURYPHOS_EXISTING_SERVICE__=unknown_service_state\n'; exit 0 ;;
esac
printf '__EURYPHOS_EXISTING_SERVICE__=ready|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s\n' "$active_state" "$version" "$db_path" "$db_size" "$load_state" "$config_sha" "$config_size" "$config_mode" "$api_port" "$ui_port"
`

type setupExistingDeploymentFacts struct {
	ManifestSHA256     string `json:"manifest_sha256"`
	DeploymentID       string `json:"deployment_id"`
	MasterNodeID       string `json:"master_node_id"`
	MasterVersion      string `json:"master_version"`
	AfterMasterVersion string `json:"after_master_version"`
	ServiceState       string `json:"service_state"`
	DatabasePath       string `json:"database_path"`
	DatabaseSizeBytes  int64  `json:"database_size_bytes"`
	ConfigSHA256       string `json:"config_sha256"`
	ConfigSizeBytes    int64  `json:"config_size_bytes"`
	ConfigMode         string `json:"config_mode"`
	APIListenPort      int    `json:"api_listen_port"`
	UIListenPort       int    `json:"ui_listen_port"`
}

type setupExistingServiceInfo struct {
	ActiveState       string
	Version           string
	DatabasePath      string
	DatabaseSizeBytes int64
	ConfigSHA256      string
	ConfigSizeBytes   int64
	ConfigMode        string
	APIListenPort      int
	UIListenPort       int
}

func deploymentManifestDigest(manifest setupDeploymentManifest, file setupManifestFileInfo) (string, error) {
	payload, err := json.Marshal(struct {
		Manifest setupDeploymentManifest `json:"manifest"`
		File     setupManifestFileInfo   `json:"file"`
	}{Manifest: manifest, File: file})
	if err != nil {
		return "", fmt.Errorf("encode inspected deployment state: %w", err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func inspectExistingServiceOverSSH(clientSSH *ssh.Client, useSudo bool) (setupExistingServiceInfo, error) {
	output, err := remoteScriptOutput(clientSSH, useSudo, setupExistingServiceStatusScript, 16<<10)
	if err != nil {
		return setupExistingServiceInfo{}, err
	}
	return parseExistingServiceInspectionOutput(output)
}

func parseExistingServiceInspectionOutput(output string) (setupExistingServiceInfo, error) {
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 {
		return setupExistingServiceInfo{}, errors.New("remote service inspection returned an incomplete status")
	}
	header := strings.TrimSuffix(output[:lineEnd], "\r")
	if strings.TrimSpace(output[lineEnd+1:]) != "" {
		return setupExistingServiceInfo{}, errors.New("remote service inspection returned unexpected trailing output")
	}
	if !strings.HasPrefix(header, setupExistingServiceStatusMarker) {
		return setupExistingServiceInfo{}, errors.New("remote service inspection returned an invalid status marker")
	}
	fields := strings.Split(strings.TrimPrefix(header, setupExistingServiceStatusMarker), "|")
	if len(fields) == 1 {
		switch fields[0] {
		case "unsafe_config":
			return setupExistingServiceInfo{}, errors.New("the protected Euryphos configuration file is missing or unsafe")
		case "unsafe_config_directory":
			return setupExistingServiceInfo{}, errors.New("the Euryphos configuration directory is missing or is a symlink")
		case "unsafe_config_directory_permissions":
			return setupExistingServiceInfo{}, errors.New("the Euryphos configuration directory must be root-owned, root-accessible and not group/world-writable")
		case "unsafe_config_permissions":
			return setupExistingServiceInfo{}, errors.New("the protected Euryphos configuration file must be root-owned, owner-readable and inaccessible to group/other users")
		case "unsafe_config_digest":
			return setupExistingServiceInfo{}, errors.New("the protected Euryphos configuration file could not be fingerprinted safely")
		case "missing_release_link":
			return setupExistingServiceInfo{}, errors.New("the active Euryphos release link is missing")
		case "unsafe_release_path":
			return setupExistingServiceInfo{}, errors.New("the active Euryphos release resolves outside the managed release directory")
		case "invalid_release":
			return setupExistingServiceInfo{}, errors.New("the active Euryphos release is incomplete")
		case "invalid_version":
			return setupExistingServiceInfo{}, errors.New("the active Euryphos release version is invalid")
		case "unsafe_database_path":
			return setupExistingServiceInfo{}, errors.New("the configured SQLite database path is outside /var/lib/euryphos")
		case "duplicate_database_path":
			return setupExistingServiceInfo{}, errors.New("the protected configuration contains duplicate EURYPHOS_DB_PATH entries")
		case "duplicate_listener_config":
			return setupExistingServiceInfo{}, errors.New("the protected configuration contains duplicate API or web listener entries")
		case "invalid_listener_config":
			return setupExistingServiceInfo{}, errors.New("the protected API or web listener must end in a valid TCP port")
		case "invalid_database_file":
			return setupExistingServiceInfo{}, errors.New("the configured SQLite database is missing, linked or not a regular file")
		case "service_not_loaded":
			return setupExistingServiceInfo{}, errors.New("systemd does not report euryphos.service as loaded")
		case "unknown_service_state":
			return setupExistingServiceInfo{}, errors.New("systemd returned an unsupported Euryphos service state")
		default:
			return setupExistingServiceInfo{}, errors.New("remote service inspection rejected the existing installation")
		}
	}
	if len(fields) != 11 || fields[0] != "ready" || fields[5] != "loaded" {
		return setupExistingServiceInfo{}, errors.New("remote service inspection returned incomplete metadata")
	}
	if !validOperationVersion(fields[2]) || !strings.HasPrefix(fields[3], "/var/lib/euryphos/") ||
		strings.Contains(fields[3], "..") || strings.ContainsAny(fields[3], "\r\n'") {
		return setupExistingServiceInfo{}, errors.New("remote service inspection returned invalid release or database metadata")
	}
	size, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil || size <= 0 {
		return setupExistingServiceInfo{}, errors.New("remote SQLite database size is invalid")
	}
	if !setupPlanDigestPattern.MatchString(strings.ToLower(fields[6])) {
		return setupExistingServiceInfo{}, errors.New("remote configuration SHA-256 is invalid")
	}
	configSize, err := strconv.ParseInt(fields[7], 10, 64)
	if err != nil || configSize <= 0 {
		return setupExistingServiceInfo{}, errors.New("remote configuration file size is invalid")
	}
	configMode, err := strconv.ParseUint(fields[8], 8, 32)
	if err != nil || (configMode != 0400 && configMode != 0600) {
		return setupExistingServiceInfo{}, errors.New("remote configuration permissions are unsafe")
	}
	apiPort, err := strconv.Atoi(fields[9])
	if err != nil || apiPort < 1 || apiPort > 65535 {
		return setupExistingServiceInfo{}, errors.New("remote API listener port is invalid")
	}
	uiPort, err := strconv.Atoi(fields[10])
	if err != nil || uiPort < 1 || uiPort > 65535 {
		return setupExistingServiceInfo{}, errors.New("remote web listener port is invalid")
	}
	switch fields[1] {
	case "active", "inactive", "failed", "dead":
	default:
		return setupExistingServiceInfo{}, errors.New("remote Euryphos service state is unsupported")
	}
	return setupExistingServiceInfo{
		ActiveState: fields[1], Version: fields[2], DatabasePath: fields[3], DatabaseSizeBytes: size,
		ConfigSHA256: strings.ToLower(fields[6]), ConfigSizeBytes: configSize, ConfigMode: fields[8], APIListenPort: apiPort, UIListenPort: uiPort,
	}, nil
}
func validOperationVersion(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') && !strings.ContainsRune("._+-", r) {
			return false
		}
	}
	return true
}

func validateExistingUpgradeInstaller(script []byte) error {
	if len(script) == 0 || len(script) > 2<<20 {
		return errors.New("the pinned upgrade installer is empty or exceeds the 2 MiB limit")
	}
	source := string(script)
	required := []string{
		"install|upgrade)",
		"confirm_upgrade_window",
		"EURYPHOS_CONFIRM_UPGRADE",
		"EURYPHOS_SOURCE_BUILD",
		"stage_deployment_manifest",
		"restore_previous_installation()",
		"PRAGMA integrity_check",
		"systemctl restart \"$SERVICE\"",
		"API health check failed",
		"pre-upgrade SQLite backup",
		"migrate_runtime_setting_defaults EURYPHOS_ONLINE_GRACE_SECONDS 90",
		"migrate_runtime_setting_defaults EURYPHOS_JOB_STALE_SECONDS 180",
		"EURYPHOS_(ADMIN|ENROLLMENT)_TOKEN=",
		"EURYPHOS_API_LISTEN=0.0.0.0:80",
	}
	for _, marker := range required {
		if !strings.Contains(source, marker) {
			return fmt.Errorf("the pinned installer does not satisfy the supported existing-upgrade contract (%s)", marker)
		}
	}
	return nil
}

func validateExistingUpgradePreflight(state targetState, manifest setupDeploymentManifest, service setupExistingServiceInfo) error {
	if !state.Connected || !state.CanRoot || !state.ExistingInstallation {
		return errors.New("a verified root-capable connection to an existing Euryphos deployment is required")
	}
	if state.OS != "Debian" || state.Version != "13" ||
		(state.Architecture != "x86_64" && state.Architecture != "amd64" && state.Architecture != "aarch64" && state.Architecture != "arm64") {
		return errors.New("the connected target is not a supported Debian 13 server")
	}
	if manifest.Profile != "single-node-sqlite" || len(manifest.Nodes) != 1 {
		return errors.New("only the current single-node embedded SQLite profile can be upgraded")
	}
	node := manifest.Nodes[0]
	if node.Platform.Family != "debian" || node.Platform.Version != "13" {
		return errors.New("the deployment manifest does not describe Debian 13")
	}
	if (state.Architecture == "x86_64" || state.Architecture == "amd64") != (node.Platform.Architecture == "amd64") {
		return errors.New("the live target architecture does not match the deployment manifest")
	}
	masterVersion := ""
	for _, component := range node.Components {
		if component.Name == "master" {
			masterVersion = component.Version
			break
		}
	}
	if masterVersion == "" || service.Version != masterVersion {
		return errors.New("the active release version does not match the Master version in the deployment manifest; reconcile the installation before upgrading")
	}
	switch service.ActiveState {
	case "active", "inactive", "failed", "dead":
	default:
		return errors.New("the current Euryphos service state cannot be safely preserved")
	}
	if state.GitHubAccess != "https_verified" {
		return errors.New("the target must verify HTTPS access to the pinned GitHub source archive before an upgrade can be planned")
	}
	if state.PackageMirrors != "verified" {
		detail := strings.TrimSpace(state.PackageMirrorDetail)
		if detail == "" {
			detail = "Debian APT repository indexes and signatures were not verified"
		}
		return fmt.Errorf("the target's Debian package sources are not ready for an upgrade: %s", detail)
	}
	return nil
}

func (a *setupApp) createExistingDeploymentPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Operation string `json:"operation"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if req.Operation != "upgrade" {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "only the existing single-node Master + embedded SQLite upgrade action is currently supported"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to and inspect an existing Euryphos deployment over verified SSH first"})
		return
	}
	if a.installing || a.inspecting {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already using the remote SSH connection"})
		return
	}
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the durable workstation Setup journal is unavailable; planning is disabled"})
		return
	}
	a.existingPlan = nil
	a.inspecting = true
	a.mu.Unlock()

	defer func() {
		a.mu.Lock()
		a.inspecting = false
		a.mu.Unlock()
	}()

	manifest, fileInfo, err := inspectDeploymentManifestOverSSH(target.client, target.useSudo)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "deployment_manifest_inspection_failed", "message": err.Error()})
		return
	}
	serviceInfo, err := inspectExistingServiceOverSSH(target.client, target.useSudo)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "existing_service_inspection_failed", "message": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	sha, err := currentMainSHA(ctx)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	script, err := downloadInstaller(ctx, sha)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if err := validateExistingUpgradeInstaller(script); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	refreshed := target.state
	if err := inspectTargetPreflight(target.client, &refreshed, target.useSudo, true, sha); err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if err := validateExistingUpgradePreflight(refreshed, manifest, serviceInfo); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if refreshed.Fingerprint == "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH host-key fingerprint is unavailable; reconnect before planning an upgrade"})
		return
	}

	manifestHash, err := deploymentManifestDigest(manifest, fileInfo)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not fingerprint the inspected deployment manifest"})
		return
	}
	masterVersion := serviceInfo.Version
	afterVersion := "main-" + sha[:12]
	if masterVersion == afterVersion {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the active Master already matches the pinned source commit; no upgrade is required"})
		return
	}
	installerHash := sha256.Sum256(script)
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create a unique upgrade plan identity"})
		return
	}
	now := time.Now().UTC()
	serviceImpact := "The Euryphos API and web UI will be briefly unavailable while the installer stops and restarts euryphos.service for release activation."
	if serviceInfo.ActiveState == "inactive" || serviceInfo.ActiveState == "failed" || serviceInfo.ActiveState == "dead" {
		serviceImpact = fmt.Sprintf("The Euryphos service is not active (current state: %s). The installer preserves the non-active state; the updated release is used on its next start.", serviceInfo.ActiveState)
	}
	plan := &setupPlan{
		ID: hex.EncodeToString(idBytes),
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Minute),
		Profile: manifest.Profile,
		Operation: "upgrade",
		SourceCommit: sha,
		InstallerSHA256: hex.EncodeToString(installerHash[:]),
		Target: refreshed,
		Existing: &setupExistingDeploymentFacts{
			ManifestSHA256: manifestHash,
			DeploymentID: manifest.DeploymentID,
			MasterNodeID: manifest.MasterNodeID,
			MasterVersion: masterVersion,
			AfterMasterVersion: afterVersion,
			ServiceState: serviceInfo.ActiveState,
			DatabasePath: serviceInfo.DatabasePath,
			DatabaseSizeBytes: serviceInfo.DatabaseSizeBytes,
			ConfigSHA256: serviceInfo.ConfigSHA256,
			ConfigSizeBytes: serviceInfo.ConfigSizeBytes,
			ConfigMode: serviceInfo.ConfigMode,
			APIListenPort: serviceInfo.APIListenPort,
			UIListenPort: serviceInfo.UIListenPort,
		},
		Actions: []string{
			fmt.Sprintf("Upgrade the existing deployment %s on Master node %s; preserve the single-node embedded SQLite profile.", manifest.DeploymentID, manifest.MasterNodeID),
			fmt.Sprintf("Replace the Master release from %s with %s, built for Linux %s with EURYPHOS_SOURCE_BUILD=1 and EURYPHOS_SOURCE_SHA=%s pinned to GitHub commit %s.", masterVersion, afterVersion, refreshed.Architecture, sha, sha),
			"Run apt-get update, then install ca-certificates, curl, jq, sqlite3 and util-linux from the configured Debian 13 APT repositories. The pinned source build additionally installs golang-go and requires Go 1.23 or later. These package changes are not rolled back by the application-release rollback.",
			fmt.Sprintf("Preserve the existing database at %s and create a verified pre-upgrade SQLite backup under /var/lib/euryphos/backups before activation.", serviceInfo.DatabasePath),
			"The installer preserves custom listener/database settings, but updates /etc/euryphos/euryphos.env: it removes only legacy default values EURYPHOS_ONLINE_GRACE_SECONDS=90 and EURYPHOS_JOB_STALE_SECONDS=180, retires legacy EURYPHOS_ADMIN_TOKEN/EURYPHOS_ENROLLMENT_TOKEN entries, and adds EURYPHOS_API_LISTEN=0.0.0.0:80 only if absent. These compatibility edits are not reverted by the application/SQLite rollback; any manual restoration must be reviewed separately.",
			serviceImpact,
			"If the new service, API health check or web UI check fails, restore the previous release and systemd unit, restore the verified pre-upgrade SQLite backup, and restore the prior active/inactive service state.",
			fmt.Sprintf("Preserve and verify the configured API listener on TCP %d and web listener on TCP %d after activation; update the deployment manifest only after required health checks pass. Do not reboot the Debian CT or Proxmox host.", serviceInfo.APIListenPort, serviceInfo.UIListenPort),
		},
		targetRef: target,
		installer: append([]byte(nil), script...),
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not calculate the upgrade plan digest"})
		return
	}
	record, err := newSetupOperationRecord(plan, "upgrade")
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create the durable upgrade journal record"})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.installing || !a.inspecting ||
		target.state.Fingerprint != refreshed.Fingerprint {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target or verified host identity changed while the upgrade plan was being prepared"})
		return
	}
	if err := a.journal.Create(record); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not persist the upgrade plan in the workstation journal"})
		return
	}
	target.state = refreshed
	a.existingPlan = plan
	a.mu.Unlock()

	a.appendLog(fmt.Sprintf("Created existing-deployment upgrade plan %s for %s:%d; source commit %s, installer SHA-256 %s. No remote changes were made.", plan.ID, refreshed.Host, refreshed.Port, sha, plan.InstallerSHA256))
	writeSetup(w, http.StatusOK, apiResponse{"status": "plan_ready", "plan": plan, "execution_available": false})
}

func (a *setupApp) approveExistingDeploymentPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlanID string `json:"plan_id"`
		Digest string `json:"digest"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.PlanID) || !setupPlanDigestPattern.MatchString(req.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid upgrade plan identity and digest are required"})
		return
	}

	a.mu.Lock()
	target := a.target
	plan := a.existingPlan
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the same existing deployment over verified SSH before approving"})
		return
	}
	if a.installing || a.inspecting {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already using the remote SSH connection"})
		return
	}
	if plan == nil || plan.targetRef != target || plan.Operation != "upgrade" || plan.ID != req.PlanID || plan.Digest != req.Digest {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the upgrade plan is missing, changed or belongs to another target; prepare a new plan"})
		return
	}
	if time.Now().UTC().After(plan.ExpiresAt) {
		a.existingPlan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the upgrade plan expired; inspect the deployment and prepare a new plan"})
		return
	}
	calculatedDigest, err := calculateSetupPlanDigest(plan)
	if err != nil || calculatedDigest != plan.Digest {
		a.existingPlan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the stored upgrade plan failed its integrity check; prepare a new plan"})
		return
	}
	installerHash := sha256.Sum256(plan.installer)
	if len(plan.installer) == 0 || hex.EncodeToString(installerHash[:]) != plan.InstallerSHA256 {
		a.existingPlan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the pinned upgrade installer no longer matches the reviewed plan; prepare a new plan"})
		return
	}
	if target.state.Fingerprint == "" || target.state.Fingerprint != plan.Target.Fingerprint ||
		target.state.Host != plan.Target.Host || target.state.Port != plan.Target.Port {
		a.existingPlan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH host identity no longer matches the reviewed plan; reconnect and review again"})
		return
	}
	if a.journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the durable workstation Setup journal is unavailable; approval was not recorded"})
		return
	}
	a.inspecting = true
	a.mu.Unlock()

	manifest, fileInfo, inspectErr := inspectDeploymentManifestOverSSH(target.client, target.useSudo)
	var serviceInfo setupExistingServiceInfo
	if inspectErr == nil {
		serviceInfo, inspectErr = inspectExistingServiceOverSSH(target.client, target.useSudo)
	}
	refreshed := target.state
	if inspectErr == nil {
		inspectErr = inspectTargetPreflight(target.client, &refreshed, target.useSudo, true, plan.SourceCommit)
	}
	if inspectErr == nil {
		inspectErr = validateExistingUpgradePreflight(refreshed, manifest, serviceInfo)
	}
	manifestHash := ""
	if inspectErr == nil {
		manifestHash, inspectErr = deploymentManifestDigest(manifest, fileInfo)
	}
	if inspectErr != nil {
		a.mu.Lock()
		a.inspecting = false
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the target failed the final read-only upgrade approval checks: " + inspectErr.Error()})
		return
	}
	if manifestHash != plan.Existing.ManifestSHA256 ||
		manifest.DeploymentID != plan.Existing.DeploymentID ||
		manifest.MasterNodeID != plan.Existing.MasterNodeID ||
		serviceInfo.Version != plan.Existing.MasterVersion ||
		serviceInfo.DatabasePath != plan.Existing.DatabasePath ||
		serviceInfo.DatabaseSizeBytes != plan.Existing.DatabaseSizeBytes ||
		serviceInfo.ConfigSHA256 != plan.Existing.ConfigSHA256 ||
		serviceInfo.ConfigSizeBytes != plan.Existing.ConfigSizeBytes ||
		serviceInfo.ConfigMode != plan.Existing.ConfigMode ||
		serviceInfo.APIListenPort != plan.Existing.APIListenPort ||
		serviceInfo.UIListenPort != plan.Existing.UIListenPort ||
		serviceInfo.ActiveState != plan.Existing.ServiceState ||
		refreshed.Fingerprint != plan.Target.Fingerprint {
		a.mu.Lock()
		a.inspecting = false
		a.existingPlan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest, configuration file, release, database or service state changed after review; the stale upgrade plan was discarded"})
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.target != target || a.existingPlan != plan || target.client == nil || !a.inspecting ||
		target.state.Fingerprint != plan.Target.Fingerprint {
		a.inspecting = false
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target or upgrade plan changed during final approval checks"})
		return
	}
	record, recordErr := a.journal.Get(plan.ID)
	if recordErr != nil || record.Kind != "upgrade" || record.State != "planned" || record.Plan.Digest != plan.Digest {
		a.inspecting = false
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the durable upgrade plan record is missing, changed or already approved"})
		return
	}
	now := time.Now().UTC()
	record.State = "approved_pending_execution"
	record.ApprovedAt = &now
	record.UpdatedAt = now
	if err := a.journal.Update(record); err != nil {
		a.inspecting = false
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not persist the upgrade approval; no remote changes were started"})
		return
	}
	target.state = refreshed
	a.existingPlan = nil
	a.inspecting = false
	a.lastError = ""
	a.logs = append(a.logs, fmt.Sprintf("Recorded explicit approval for existing-deployment upgrade plan %s. Execution is deferred to P1.5.4; no remote changes were made.", plan.ID))
	if len(a.logs) > 500 {
		a.logs = append([]string(nil), a.logs[len(a.logs)-500:]...)
	}
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "approval_recorded",
		"plan_id": plan.ID,
		"operation_id": plan.ID,
		"state": record.State,
		"execution_available": true,
		"message": "Approval is durably recorded on this workstation. Reconnect to the same verified target with fresh SSH authentication, then execute this approved operation from the journal.",
	})
}
