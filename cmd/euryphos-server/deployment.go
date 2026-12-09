package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/gitarman94/euryphos/internal/natsclient"
)

const defaultDeploymentManifestPath = "/var/lib/euryphos/deployment/manifest.json"

// deploymentManifest is the versioned inventory of Euryphos-managed server
// nodes. It intentionally contains connection metadata, never passwords,
// private keys, bearer tokens, or other reusable credentials.
type deploymentManifest struct {
	SchemaVersion int              `json:"schema_version"`
	DeploymentID  string           `json:"deployment_id"`
	Profile       string           `json:"profile"`
	CreatedAt     string           `json:"created_at"`
	UpdatedAt     string           `json:"updated_at"`
	MasterNodeID  string           `json:"master_node_id"`
	NATS          *deploymentNATSConfig `json:"nats,omitempty"`
	Nodes         []deploymentNode `json:"nodes"`
}

type deploymentNATSConfig struct {
	Endpoint         string   `json:"endpoint,omitempty"`
	ServerName       string   `json:"server_name,omitempty"`
	BrokerIdentities []string `json:"broker_identities,omitempty"`
}

type deploymentNode struct {
	ID             string                 `json:"id"`
	Hostname       string                 `json:"hostname"`
	FQDN           string                 `json:"fqdn"`
	Addresses      []string               `json:"addresses"`
	Platform       deploymentPlatform     `json:"platform"`
	Roles          []string               `json:"roles"`
	Management     deploymentManagement   `json:"management"`
	Components     []deploymentComponent  `json:"components"`
	LastObservedAt string                 `json:"last_observed_at"`
}

type deploymentPlatform struct {
	Family       string `json:"family"`
	Version      string `json:"version"`
	Architecture string `json:"architecture"`
}

type deploymentManagement struct {
	Transport           string `json:"transport"`
	Host                string `json:"host"`
	Port                int    `json:"port"`
	AuthMethod          string `json:"auth_method"`
	PrivilegeEscalation string `json:"privilege_escalation"`
}

type deploymentComponent struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	Version   string `json:"version,omitempty"`
	Engine    string `json:"engine,omitempty"`
	Placement string `json:"placement,omitempty"`
}

// validate validates the deployment configuration and its required components.
func (m deploymentManifest) validate() error {
	if m.SchemaVersion != 1 {
		return errors.New("unsupported deployment manifest schema version")
	}
	if strings.TrimSpace(m.DeploymentID) == "" || strings.TrimSpace(m.MasterNodeID) == "" {
		return errors.New("deployment manifest is missing its deployment or master node identity")
	}
	if len(m.Nodes) == 0 || len(m.Nodes) > 1024 {
		return errors.New("deployment manifest node count is invalid")
	}
	foundMaster := false
	seen := make(map[string]struct{}, len(m.Nodes))
	for _, node := range m.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			return errors.New("deployment manifest contains a node without an identity")
		}
		if _, exists := seen[node.ID]; exists {
			return errors.New("deployment manifest contains duplicate node identities")
		}
		seen[node.ID] = struct{}{}
		if node.ID == m.MasterNodeID {
			foundMaster = true
		}
	}
	if !foundMaster {
		return errors.New("deployment manifest master node does not exist in the node list")
	}
	if m.NATS != nil {
		if m.NATS.Endpoint == "" {
			return errors.New("NATS server name and broker identities require an explicit NATS endpoint")
		}
		if err := natsclient.ValidateConnectionSettings(
			m.NATS.Endpoint, m.NATS.ServerName, m.DeploymentID, m.NATS.BrokerIdentities,
		); err != nil {
			return errors.New("deployment manifest NATS connection settings are invalid: " + err.Error())
		}
	}
	return nil
}

// deploymentManifest builds the deployment manifest for Setup.
func (s *Server) deploymentManifest(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(s.deploymentManifestPath)
	if path == "" {
		path = defaultDeploymentManifestPath
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			write(w, http.StatusNotFound, response{"error": "deployment_manifest_not_initialized"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_unavailable"})
		return
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_invalid"})
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_unavailable"})
		return
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_invalid"})
		return
	}
	if err := manifest.validate(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_invalid"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, manifest)
}
