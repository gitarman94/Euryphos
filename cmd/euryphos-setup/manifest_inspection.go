package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

const (
	setupDeploymentManifestPath = "/var/lib/euryphos/deployment/manifest.json"
	setupManifestMaxBytes       = 1 << 20
	setupManifestOutputLimit    = setupManifestMaxBytes + 2048
	setupManifestStatusMarker   = "__EURYPHOS_MANIFEST_STATUS__="
)

var (
	setupManifestUUIDPattern = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
	errSetupManifestMissing  = errors.New("deployment manifest is missing")
)

// The inspection script is intentionally read-only. It checks every path
// component, ownership and permissions before returning at most 1 MiB of JSON.
const setupManifestInspectionScript = `set -euo pipefail
manifest="/var/lib/euryphos/deployment/manifest.json"
data_dir="/var/lib/euryphos"
deployment_dir="/var/lib/euryphos/deployment"
emit_status() { printf '__EURYPHOS_MANIFEST_STATUS__=%s\n' "$1"; }

for directory in "$data_dir" "$deployment_dir"; do
  if [[ -L "$directory" || ! -d "$directory" ]]; then
    emit_status "unsafe_directory"
    exit 0
  fi
done

if [[ -L "$manifest" ]]; then
  emit_status "symlink"
  exit 0
fi
if [[ ! -e "$manifest" ]]; then
  emit_status "missing"
  exit 0
fi
if [[ ! -f "$manifest" ]]; then
  emit_status "not_regular"
  exit 0
fi

service_uid="$(id -u euryphos 2>/dev/null || true)"
service_gid="$(id -g euryphos 2>/dev/null || true)"
if [[ ! "$service_uid" =~ ^[0-9]+$ || ! "$service_gid" =~ ^[0-9]+$ ]]; then
  emit_status "service_identity_missing"
  exit 0
fi

file_stats="$(stat -c '%u|%g|%a|%s' -- "$manifest")"
data_stats="$(stat -c '%u|%g|%a' -- "$data_dir")"
deployment_stats="$(stat -c '%u|%g|%a' -- "$deployment_dir")"
IFS='|' read -r file_uid file_gid file_mode file_size <<< "$file_stats"
IFS='|' read -r data_uid data_gid data_mode <<< "$data_stats"
IFS='|' read -r deployment_uid deployment_gid deployment_mode <<< "$deployment_stats"

if [[ "$file_uid" != "$service_uid" || "$file_gid" != "$service_gid" ||
      "$data_uid" != "$service_uid" || "$data_gid" != "$service_gid" ||
      "$deployment_uid" != "$service_uid" || "$deployment_gid" != "$service_gid" ]]; then
  emit_status "invalid_owner"
  exit 0
fi
if [[ ! "$file_mode" =~ ^[0-7]{3,4}$ || ! "$data_mode" =~ ^[0-7]{3,4}$ ||
      ! "$deployment_mode" =~ ^[0-7]{3,4}$ ]]; then
  emit_status "invalid_mode"
  exit 0
fi
if (( (8#$file_mode & 0077) != 0 || (8#$file_mode & 0400) == 0 ||
      (8#$data_mode & 0077) != 0 || (8#$data_mode & 0100) == 0 ||
      (8#$deployment_mode & 0077) != 0 || (8#$deployment_mode & 0100) == 0 )); then
  emit_status "insecure_permissions"
  exit 0
fi
if [[ ! "$file_size" =~ ^[0-9]+$ ]] || (( file_size < 1 || file_size > 1048576 )); then
  emit_status "invalid_size"
  exit 0
fi

printf '__EURYPHOS_MANIFEST_STATUS__=ready|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s\n' \
  "$service_uid" "$service_gid" "$file_uid" "$file_gid" "$file_mode" "$file_size" \
  "$data_uid" "$data_gid" "$data_mode" "$deployment_uid" "$deployment_gid" "$deployment_mode"
cat -- "$manifest"
`

type setupDeploymentManifest struct {
	SchemaVersion int                    `json:"schema_version"`
	DeploymentID  string                 `json:"deployment_id"`
	Profile       string                 `json:"profile"`
	CreatedAt     string                 `json:"created_at"`
	UpdatedAt     string                 `json:"updated_at"`
	MasterNodeID  string                 `json:"master_node_id"`
	Nodes         []setupDeploymentNode  `json:"nodes"`
}

type setupDeploymentNode struct {
	ID             string                      `json:"id"`
	Hostname       string                      `json:"hostname"`
	FQDN           string                      `json:"fqdn"`
	Addresses      []string                    `json:"addresses"`
	Platform       setupDeploymentPlatform     `json:"platform"`
	Roles          []string                    `json:"roles"`
	Management     setupDeploymentManagement   `json:"management"`
	Components     []setupDeploymentComponent  `json:"components"`
	LastObservedAt string                      `json:"last_observed_at"`
}

type setupDeploymentPlatform struct {
	Family       string `json:"family"`
	Version      string `json:"version"`
	Architecture string `json:"architecture"`
}

type setupDeploymentManagement struct {
	Transport           string `json:"transport"`
	Host                string `json:"host"`
	Port                int    `json:"port"`
	AuthMethod          string `json:"auth_method"`
	PrivilegeEscalation string `json:"privilege_escalation"`
}

type setupDeploymentComponent struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Version   string `json:"version,omitempty"`
	Engine    string `json:"engine,omitempty"`
	Placement string `json:"placement,omitempty"`
}

type setupManifestFileInfo struct {
	Owner                  string `json:"owner"`
	Mode                   string `json:"mode"`
	SizeBytes              int64  `json:"size_bytes"`
	DataDirectoryMode      string `json:"data_directory_mode"`
	DeploymentDirectoryMode string `json:"deployment_directory_mode"`
}

type cappedBuffer struct {
	buffer   bytes.Buffer
	maxBytes int
	exceeded bool
}

func (b *cappedBuffer) Write(data []byte) (int, error) {
	originalLength := len(data)
	remaining := b.maxBytes - b.buffer.Len()
	if remaining > 0 {
		if remaining > len(data) {
			remaining = len(data)
		}
		_, _ = b.buffer.Write(data[:remaining])
	}
	if originalLength > remaining {
		b.exceeded = true
	}
	return originalLength, nil
}

func remoteScriptOutput(client *ssh.Client, useSudo bool, script string, maxOutput int) (string, error) {
	if client == nil {
		return "", errors.New("remote SSH session is not connected")
	}
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("open read-only SSH inspection session: %w", err)
	}
	defer session.Close()

	stdin, err := session.StdinPipe()
	if err != nil {
		return "", fmt.Errorf("open read-only SSH inspection input: %w", err)
	}
	stdout := &cappedBuffer{maxBytes: maxOutput}
	stderr := &cappedBuffer{maxBytes: 16 << 10}
	session.Stdout = stdout
	session.Stderr = stderr

	command := "bash -s"
	if useSudo {
		command = "sudo -n bash -s"
	}
	if err := session.Start(command); err != nil {
		_ = session.Close()
		return "", errors.New("could not start the allowlisted read-only manifest inspection")
	}
	if _, err := io.WriteString(stdin, script); err != nil {
		_ = stdin.Close()
		_ = session.Close()
		return "", errors.New("could not transmit the read-only manifest inspection")
	}
	if err := stdin.Close(); err != nil {
		_ = session.Close()
		return "", errors.New("could not finish the read-only manifest inspection request")
	}

	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case err := <-done:
		if err != nil {
			return "", errors.New("the remote read-only manifest inspection failed")
		}
	case <-timer.C:
		_ = session.Close()
		return "", errors.New("the remote manifest inspection timed out")
	}
	if stdout.exceeded {
		return "", errors.New("remote manifest output exceeded the 1 MiB safety limit")
	}
	return stdout.buffer.String(), nil
}

func inspectDeploymentManifestOverSSH(client *ssh.Client, useSudo bool) (setupDeploymentManifest, setupManifestFileInfo, error) {
	output, err := remoteScriptOutput(client, useSudo, setupManifestInspectionScript, setupManifestOutputLimit)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, err
	}
	return parseSetupDeploymentManifestOutput(output)
}

func parseSetupDeploymentManifestOutput(output string) (setupDeploymentManifest, setupManifestFileInfo, error) {
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest inspection returned an incomplete status")
	}
	header := strings.TrimSuffix(output[:lineEnd], "\r")
	if !strings.HasPrefix(header, setupManifestStatusMarker) {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest inspection returned an invalid status marker")
	}
	fields := strings.Split(strings.TrimPrefix(header, setupManifestStatusMarker), "|")
	status := fields[0]
	if status != "ready" {
		switch status {
		case "missing":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errSetupManifestMissing
		case "symlink":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest is a symlink; inspection was refused")
		case "not_regular":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest is not a regular file")
		case "unsafe_directory":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest directory is missing, is not a directory or contains a symlink")
		case "service_identity_missing":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("the remote euryphos service account could not be verified")
		case "invalid_owner":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest ownership does not match the euryphos service account")
		case "invalid_mode", "insecure_permissions":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest or parent directory permissions are invalid or too broad")
		case "invalid_size":
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest is empty or exceeds the 1 MiB safety limit")
		default:
			return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest inspection rejected the manifest path")
		}
	}
	if len(fields) != 13 {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest inspection returned incomplete file metadata")
	}
	serviceUID, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest service identity is invalid")
	}
	serviceGID, err := strconv.ParseUint(fields[2], 10, 32)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest service identity is invalid")
	}
	fileUID, err := strconv.ParseUint(fields[3], 10, 32)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest file owner is invalid")
	}
	fileGID, err := strconv.ParseUint(fields[4], 10, 32)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("remote manifest file group is invalid")
	}
	if fileUID != serviceUID || fileGID != serviceGID {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest ownership does not match the euryphos service account")
	}
	fileMode, err := parsePrivateFileMode(fields[5], 0400)
	if err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest file permissions are invalid or too broad")
	}
	fileSize, err := strconv.ParseInt(fields[6], 10, 64)
	if err != nil || fileSize <= 0 || fileSize > setupManifestMaxBytes {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest size is invalid")
	}
	dataUID, dataGID, dataMode, err := parseManifestDirectoryMetadata(fields[7], fields[8], fields[9])
	if err != nil || dataUID != serviceUID || dataGID != serviceGID {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment data directory ownership or permissions are invalid")
	}
	deploymentUID, deploymentGID, deploymentMode, err := parseManifestDirectoryMetadata(fields[10], fields[11], fields[12])
	if err != nil || deploymentUID != serviceUID || deploymentGID != serviceGID {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest directory ownership or permissions are invalid")
	}

	data := output[lineEnd+1:]
	if !utf8.ValidString(data) {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest is not valid UTF-8 JSON")
	}
	if int64(len(data)) != fileSize {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("retrieved deployment manifest length did not match the remote file size")
	}
	var manifest setupDeploymentManifest
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, fmt.Errorf("deployment manifest JSON is invalid or contains unsupported fields: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, errors.New("deployment manifest contains trailing JSON data")
	}
	if err := manifest.validate(); err != nil {
		return setupDeploymentManifest{}, setupManifestFileInfo{}, err
	}
	fileInfo := setupManifestFileInfo{
		Owner: "euryphos:euryphos", Mode: fmt.Sprintf("%04o", fileMode),
		SizeBytes: fileSize, DataDirectoryMode: fmt.Sprintf("%04o", dataMode),
		DeploymentDirectoryMode: fmt.Sprintf("%04o", deploymentMode),
	}
	return manifest, fileInfo, nil
}

func parsePrivateFileMode(value string, required uint64) (uint64, error) {
	mode, err := strconv.ParseUint(value, 8, 32)
	if err != nil || mode&0077 != 0 || mode&required != required {
		return 0, errors.New("file mode is not private")
	}
	return mode, nil
}

func parseManifestDirectoryMetadata(uidValue, gidValue, modeValue string) (uint64, uint64, uint64, error) {
	uid, err := strconv.ParseUint(uidValue, 10, 32)
	if err != nil {
		return 0, 0, 0, err
	}
	gid, err := strconv.ParseUint(gidValue, 10, 32)
	if err != nil {
		return 0, 0, 0, err
	}
	mode, err := parsePrivateFileMode(modeValue, 0100)
	if err != nil {
		return 0, 0, 0, err
	}
	return uid, gid, mode, nil
}

func (m setupDeploymentManifest) validate() error {
	if m.SchemaVersion != 1 {
		return errors.New("unsupported deployment manifest schema version")
	}
	if !setupManifestUUIDPattern.MatchString(m.DeploymentID) || !setupManifestUUIDPattern.MatchString(m.MasterNodeID) {
		return errors.New("deployment manifest has an invalid deployment or Master node identity")
	}
	if m.Profile != "single-node-sqlite" {
		return errors.New("deployment manifest profile is not supported by the current Setup inspection workflow")
	}
	if !validManifestTimestamp(m.CreatedAt) || !validManifestTimestamp(m.UpdatedAt) {
		return errors.New("deployment manifest creation or update timestamp is invalid")
	}
	if len(m.Nodes) != 1 {
		return errors.New("deployment manifest does not describe the currently supported single-node topology")
	}
	node := m.Nodes[0]
	if !setupManifestUUIDPattern.MatchString(node.ID) || node.ID != m.MasterNodeID {
		return errors.New("deployment manifest Master node identity is invalid")
	}
	if !validManifestHost(node.Hostname) || !validManifestHost(node.FQDN) {
		return errors.New("deployment manifest hostname or FQDN is invalid")
	}
	if len(node.Addresses) > 32 {
		return errors.New("deployment manifest contains too many node addresses")
	}
	for _, address := range node.Addresses {
		if net.ParseIP(address) == nil {
			return errors.New("deployment manifest contains an invalid IP address")
		}
	}
	if node.Platform.Family != "debian" || node.Platform.Version != "13" ||
		(node.Platform.Architecture != "amd64" && node.Platform.Architecture != "arm64") {
		return errors.New("deployment manifest describes an unsupported server platform")
	}
	if !validManifestTimestamp(node.LastObservedAt) {
		return errors.New("deployment manifest last-observed timestamp is invalid")
	}
	if len(node.Roles) != 2 {
		return errors.New("deployment manifest contains unsupported or incomplete node roles")
	}
	roles := make(map[string]bool, len(node.Roles))
	for _, role := range node.Roles {
		if role != "master" && role != "database" {
			return errors.New("deployment manifest contains an unsupported node role")
		}
		if roles[role] {
			return errors.New("deployment manifest contains duplicate node roles")
		}
		roles[role] = true
	}
	if !roles["master"] || !roles["database"] {
		return errors.New("deployment manifest is missing a required Master or database role")
	}
	if node.Management.Transport != "ssh" || !validManifestHost(node.Management.Host) ||
		node.Management.Port < 1 || node.Management.Port > 65535 ||
		node.Management.AuthMethod != "ssh_agent_or_client_config" ||
		node.Management.PrivilegeEscalation != "sudo" {
		return errors.New("deployment manifest contains unsupported or invalid management connection metadata")
	}
	if len(node.Components) != 2 {
		return errors.New("deployment manifest contains unsupported or incomplete components")
	}
	components := make(map[string]setupDeploymentComponent, len(node.Components))
	for _, component := range node.Components {
		if component.Name != "master" && component.Name != "database" {
			return errors.New("deployment manifest contains an unsupported component")
		}
		if _, exists := components[component.Name]; exists {
			return errors.New("deployment manifest contains duplicate components")
		}
		if len(component.State) == 0 || len(component.State) > 64 || len(component.Version) > 128 ||
			len(component.Engine) > 64 || len(component.Placement) > 64 {
			return errors.New("deployment manifest component metadata is invalid")
		}
		components[component.Name] = component
	}
	master, hasMaster := components["master"]
	database, hasDatabase := components["database"]
	if !hasMaster || master.State != "installed" || strings.TrimSpace(master.Version) == "" {
		return errors.New("deployment manifest does not identify an installed Master version")
	}
	if !hasDatabase || database.State != "active" || database.Engine != "sqlite" || database.Placement != "embedded" {
		return errors.New("deployment manifest does not describe the supported embedded SQLite database")
	}
	return nil
}

func validManifestTimestamp(value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	_, err := time.Parse(time.RFC3339Nano, value)
	return err == nil
}

func validManifestHost(value string) bool {
	if value == "" || len(value) > 253 || value != strings.TrimSpace(value) {
		return false
	}
	if net.ParseIP(value) != nil {
		return true
	}
	return hostPattern.MatchString(value)
}
