package main

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/gitarman94/euryphos/internal/deploymentmanifest"
)

const defaultDeploymentManifestPath = "/var/lib/euryphos/deployment/manifest.json"

// deploymentManifest is the versioned inventory of Euryphos-managed server
// nodes. It intentionally contains connection metadata, never passwords,
// private keys, bearer tokens, or other reusable credentials.
type deploymentManifest = deploymentmanifest.Manifest
type deploymentNode = deploymentmanifest.Node
type deploymentPlatform = deploymentmanifest.Platform
type deploymentManagement = deploymentmanifest.Management
type deploymentComponent = deploymentmanifest.Component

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
	manifest, err := deploymentmanifest.Decode(data)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_manifest_invalid"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, manifest)
}
