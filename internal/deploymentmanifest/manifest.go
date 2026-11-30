// Package deploymentmanifest defines the versioned, credential-free deployment inventory
// shared by the Main Server and workstation Setup application.
package deploymentmanifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	SchemaVersion = 1
	MaxSize       = 1 << 20
	MaxNodes      = 1024
)

type Manifest struct {
	SchemaVersion int         `json:"schema_version"`
	DeploymentID  string      `json:"deployment_id"`
	Profile       string      `json:"profile"`
	CreatedAt     string      `json:"created_at"`
	UpdatedAt     string      `json:"updated_at"`
	MasterNodeID  string      `json:"master_node_id"`
	Nodes         []Node      `json:"nodes"`
}

type Node struct {
	ID             string      `json:"id"`
	Hostname       string      `json:"hostname"`
	FQDN           string      `json:"fqdn"`
	Addresses      []string    `json:"addresses"`
	Platform       Platform    `json:"platform"`
	Roles          []string    `json:"roles"`
	Management     Management  `json:"management"`
	Components     []Component `json:"components"`
	LastObservedAt string      `json:"last_observed_at"`
}

type Platform struct {
	Family       string `json:"family"`
	Version      string `json:"version"`
	Architecture string `json:"architecture"`
}

type Management struct {
	Transport           string `json:"transport"`
	Host                string `json:"host"`
	Port                int    `json:"port"`
	AuthMethod          string `json:"auth_method"`
	PrivilegeEscalation string `json:"privilege_escalation"`
}

type Component struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Version   string `json:"version,omitempty"`
	Engine    string `json:"engine,omitempty"`
	Placement string `json:"placement,omitempty"`
}

// Decode enforces the on-disk size limit, rejects trailing JSON data and validates
// the schema before a manifest is used for display or planning.
func Decode(data []byte) (Manifest, error) {
	if len(data) == 0 || len(data) > MaxSize {
		return Manifest{}, errors.New("deployment manifest is empty or exceeds the 1 MiB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var manifest Manifest
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode deployment manifest: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Manifest{}, errors.New("deployment manifest contains trailing data")
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func (m Manifest) Validate() error {
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported deployment manifest schema version %d", m.SchemaVersion)
	}
	if strings.TrimSpace(m.DeploymentID) == "" || len(m.DeploymentID) > 256 ||
		strings.TrimSpace(m.MasterNodeID) == "" || len(m.MasterNodeID) > 256 {
		return errors.New("deployment manifest is missing a valid deployment or master node identity")
	}
	if len(m.Profile) > 128 || len(m.Nodes) == 0 || len(m.Nodes) > MaxNodes {
		return errors.New("deployment manifest profile or node count is invalid")
	}
	foundMaster := false
	seen := make(map[string]struct{}, len(m.Nodes))
	for _, node := range m.Nodes {
		if strings.TrimSpace(node.ID) == "" || len(node.ID) > 256 {
			return errors.New("deployment manifest contains a node without a valid identity")
		}
		if _, exists := seen[node.ID]; exists {
			return errors.New("deployment manifest contains duplicate node identities")
		}
		seen[node.ID] = struct{}{}
		if node.ID == m.MasterNodeID {
			foundMaster = true
		}
		if len(node.Hostname) > 253 || len(node.FQDN) > 253 || len(node.Addresses) > 64 ||
			len(node.Roles) > 32 || len(node.Components) > 128 {
			return fmt.Errorf("deployment manifest node %q exceeds a supported metadata limit", node.ID)
		}
		if node.Management.Port < 0 || node.Management.Port > 65535 {
			return fmt.Errorf("deployment manifest node %q has an invalid management port", node.ID)
		}
		if len(node.Management.Host) > 253 || len(node.Management.Transport) > 32 ||
			len(node.Management.AuthMethod) > 64 || len(node.Management.PrivilegeEscalation) > 64 {
			return fmt.Errorf("deployment manifest node %q has invalid management metadata", node.ID)
		}
	}
	if !foundMaster {
		return errors.New("deployment manifest master node does not exist in the node list")
	}
	return nil
}

func (m Manifest) Master() (Node, bool) {
	for _, node := range m.Nodes {
		if node.ID == m.MasterNodeID {
			return node, true
		}
	}
	return Node{}, false
}
