package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	setupRemoteManifestPath                  = "/var/lib/euryphos/deployment/manifest.json"
	setupRemoteManifestMax                   = 1 << 20
	setupRemoteManifestInspectionTimeout     = 2 * time.Minute
	setupRemoteManifestInspectionOutputLimit = setupRemoteManifestMax + 4096
	setupManifestMetaMarker                  = "__EURYPHOS_MANIFEST_META__="
)

type setupDeploymentManifest struct {
	SchemaVersion int                    `json:"schema_version"`
	DeploymentID  string                 `json:"deployment_id"`
	Profile       string                 `json:"profile"`
	CreatedAt     string                 `json:"created_at"`
	UpdatedAt     string                 `json:"updated_at"`
	MasterNodeID  string                 `json:"master_node_id"`
	Nodes         []setupDeploymentNode `json:"nodes"`
}

type setupDeploymentNode struct {
	ID             string                     `json:"id"`
	Hostname       string                     `json:"hostname"`
	FQDN           string                     `json:"fqdn"`
	Addresses      []string                   `json:"addresses"`
	Platform       setupDeploymentPlatform    `json:"platform"`
	Roles          []string                   `json:"roles"`
	Management     setupDeploymentManagement  `json:"management"`
	Components     []setupDeploymentComponent `json:"components"`
	LastObservedAt string                     `json:"last_observed_at"`
}

type setupDeploymentPlatform struct {
	Family       string `json:"family"`
	Distribution string `json:"distribution,omitempty"`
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

// validate validates the deployment manifest and its required fields.
func (m setupDeploymentManifest) validate() error {
	if m.SchemaVersion != 1 {
		return errors.New("unsupported deployment manifest schema version")
	}
	if strings.TrimSpace(m.DeploymentID) == "" || len(m.DeploymentID) > 128 ||
		strings.TrimSpace(m.MasterNodeID) == "" || len(m.MasterNodeID) > 128 {
		return errors.New("deployment manifest is missing a valid deployment or Master node identity")
	}
	if len(m.Profile) > 128 || len(m.CreatedAt) > 64 || len(m.UpdatedAt) > 64 {
		return errors.New("deployment manifest contains oversized metadata")
	}
	if len(m.Nodes) == 0 || len(m.Nodes) > 1024 {
		return errors.New("deployment manifest node count is invalid")
	}
	foundMaster := false
	seen := make(map[string]struct{}, len(m.Nodes))
	for _, node := range m.Nodes {
		if strings.TrimSpace(node.ID) == "" || len(node.ID) > 128 {
			return errors.New("deployment manifest contains a node without a valid identity")
		}
		if _, exists := seen[node.ID]; exists {
			return errors.New("deployment manifest contains duplicate node identities")
		}
		seen[node.ID] = struct{}{}
		if node.ID == m.MasterNodeID {
			foundMaster = true
		}
		if len(node.Hostname) > 253 || len(node.FQDN) > 253 ||
			len(node.Addresses) > 64 || len(node.Roles) > 32 || len(node.Components) > 128 ||
			len(node.LastObservedAt) > 64 {
			return errors.New("deployment manifest contains oversized node metadata")
		}
		if node.Management.Port < 0 || node.Management.Port > 65535 ||
			len(node.Management.Host) > 253 || len(node.Management.Transport) > 32 ||
			len(node.Management.AuthMethod) > 64 || len(node.Management.PrivilegeEscalation) > 64 {
			return errors.New("deployment manifest contains invalid management connection metadata")
		}
		for _, address := range node.Addresses {
			if len(address) > 253 {
				return errors.New("deployment manifest contains an oversized node address")
			}
		}
		seenRoles := make(map[string]struct{}, len(node.Roles))
		for _, role := range node.Roles {
			if len(role) == 0 || len(role) > 64 {
				return errors.New("deployment manifest contains an invalid role")
			}
			if _, exists := seenRoles[role]; exists {
				return errors.New("deployment manifest contains duplicate node roles")
			}
			seenRoles[role] = struct{}{}
		}
		if len(node.Platform.Family) > 64 || len(node.Platform.Distribution) > 64 ||
			len(node.Platform.Version) > 64 || len(node.Platform.Architecture) > 64 {
			return errors.New("deployment manifest contains invalid platform metadata")
		}
		seenComponents := make(map[string]struct{}, len(node.Components))
		for _, component := range node.Components {
			if len(component.Name) == 0 || len(component.Name) > 64 ||
				len(component.State) > 64 || len(component.Version) > 64 ||
				len(component.Engine) > 64 || len(component.Placement) > 64 {
				return errors.New("deployment manifest contains invalid component metadata")
			}
			if _, exists := seenComponents[component.Name]; exists {
				return errors.New("deployment manifest contains duplicate component records")
			}
			seenComponents[component.Name] = struct{}{}
		}
	}
	if !foundMaster {
		return errors.New("deployment manifest Master node does not exist in the node list")
	}
	return nil
}

// setupManifestReadCommand builds the read-only remote command that reads the deployment manifest.
func setupManifestReadCommand(useSudo bool) string {
	script := `set -eu
for directory in /var/lib/euryphos /var/lib/euryphos/deployment; do
  [ -d "$directory" ] && [ ! -L "$directory" ] || exit 41
  [ "$(stat -c '%U:%G:%a' -- "$directory")" = 'euryphos:euryphos:700' ] || exit 47
done
manifest='/var/lib/euryphos/deployment/manifest.json'
[ -f "$manifest" ] && [ ! -L "$manifest" ] || exit 42
owner="$(stat -c '%U' -- "$manifest")"
group="$(stat -c '%G' -- "$manifest")"
mode="$(stat -c '%a' -- "$manifest")"
size="$(stat -c '%s' -- "$manifest")"
[ "$owner" = 'euryphos' ] || exit 43
[ "$group" = 'euryphos' ] || exit 48
[ "$mode" = '600' ] || exit 44
case "$size" in ''|*[!0-9]*) exit 45 ;; esac
[ "$size" -ge 1 ] && [ "$size" -le 1048576 ] || exit 46
printf '__EURYPHOS_MANIFEST_META__=%s:%s:%s\n' "$owner" "$mode" "$size"
head -c 1048577 -- "$manifest"
`
	if useSudo {
		return "sudo -n sh -c " + quoteSetupShellArgument(script)
	}
	return "sh -c " + quoteSetupShellArgument(script)
}

// quoteSetupShellArgument quotes one argument for a remote shell command.
func quoteSetupShellArgument(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// parseSetupManifestOutput parses and validates the remote deployment manifest.
func parseSetupManifestOutput(output string) (setupDeploymentManifest, error) {
	var manifest setupDeploymentManifest
	lineEnd := strings.IndexByte(output, '\n')
	if lineEnd < 0 || !strings.HasPrefix(output, setupManifestMetaMarker) {
		return manifest, errors.New("remote manifest response did not include its integrity metadata")
	}
	metadata := strings.Split(strings.TrimPrefix(output[:lineEnd], setupManifestMetaMarker), ":")
	if len(metadata) != 3 || metadata[0] != "euryphos" || metadata[1] != "600" {
		return manifest, errors.New("remote deployment manifest ownership or permissions are unsafe")
	}
	for _, digit := range metadata[2] {
		if digit < '0' || digit > '9' {
			return manifest, errors.New("remote deployment manifest size is invalid")
		}
	}
	expectedBytes, err := strconv.Atoi(metadata[2])
	if err != nil || expectedBytes < 1 || expectedBytes > setupRemoteManifestMax {
		return manifest, errors.New("remote deployment manifest size is invalid")
	}
	payload := output[lineEnd+1:]
	if len(payload) != expectedBytes {
		return manifest, errors.New("remote deployment manifest changed during inspection or exceeded its size limit")
	}
	if err := json.Unmarshal([]byte(payload), &manifest); err != nil {
		return manifest, fmt.Errorf("decode remote deployment manifest: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// inspectRemoteDeploymentManifest reads the deployment manifest from the verified remote target.
func inspectRemoteDeploymentManifest(client *ssh.Client, useSudo bool) (setupDeploymentManifest, error) {
	return inspectRemoteDeploymentManifestWithTimeout(client, useSudo, setupRemoteManifestInspectionTimeout)
}

// inspectRemoteDeploymentManifestWithTimeout bounds both SSH channel setup and
// command execution, and caps the remote response before manifest parsing.
func inspectRemoteDeploymentManifestWithTimeout(client *ssh.Client, useSudo bool, timeout time.Duration) (setupDeploymentManifest, error) {
	if client == nil {
		return setupDeploymentManifest{}, errors.New("remote SSH session is not connected")
	}
	output, err := remoteOutputWithDeadline(
		client,
		setupManifestReadCommand(useSudo),
		timeout,
		setupRemoteManifestInspectionOutputLimit,
	)
	if err != nil {
		return setupDeploymentManifest{}, fmt.Errorf("read the Master deployment manifest over SSH: %w", err)
	}
	return parseSetupManifestOutput(output)
}
