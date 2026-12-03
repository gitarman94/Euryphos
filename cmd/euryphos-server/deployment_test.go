package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func validTestDeploymentManifest() deploymentManifest {
	return deploymentManifest{
		SchemaVersion: 1,
		DeploymentID:  "deployment-test",
		Profile:       "single-node-sqlite",
		CreatedAt:     "2026-11-29T00:00:00Z",
		UpdatedAt:     "2026-11-29T00:00:00Z",
		MasterNodeID:  "node-master",
		Nodes: []deploymentNode{{
			ID: "node-master", Hostname: "master", FQDN: "master.example.test",
			Addresses: []string{"192.0.2.10"},
			Platform: deploymentPlatform{Family: "debian", Version: "13", Architecture: "amd64"},
			Roles: []string{"master", "database"},
			Management: deploymentManagement{
				Transport: "ssh", Host: "master.example.test", Port: 22,
				AuthMethod: "ssh_agent_or_client_config", PrivilegeEscalation: "sudo",
			},
			Components: []deploymentComponent{
				{Name: "master", State: "installed", Version: "test"},
				{Name: "database", State: "active", Engine: "sqlite", Placement: "embedded"},
			},
		}},
	}
}

func TestDeploymentManifestValidation(t *testing.T) {
	manifest := validTestDeploymentManifest()
	if err := manifest.validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	manifest.SchemaVersion = 99
	if err := manifest.validate(); err == nil {
		t.Fatal("unsupported schema version was accepted")
	}
	manifest = validTestDeploymentManifest()
	manifest.MasterNodeID = "missing-node"
	if err := manifest.validate(); err == nil {
		t.Fatal("manifest with missing master node was accepted")
	}
	manifest = validTestDeploymentManifest()
	manifest.Nodes = append(manifest.Nodes, manifest.Nodes[0])
	if err := manifest.validate(); err == nil {
		t.Fatal("manifest with duplicate node identities was accepted")
	}

	manifest = validTestDeploymentManifest()
	manifest.NATS = &deploymentNATSConfig{
		Endpoint: "tls://10.20.30.40:4222",
		ServerName: "nats.internal.example",
		BrokerIdentities: []string{
			"spiffe://euryphos/deployment-test/nats-01/nats",
			"spiffe://euryphos/deployment-test/nats-02/nats",
		},
	}
	if err := manifest.validate(); err != nil {
		t.Fatalf("valid remote NATS configuration rejected: %v", err)
	}

	manifest.NATS.BrokerIdentities = []string{"spiffe://euryphos/another-deployment/nats-01/nats"}
	if err := manifest.validate(); err == nil {
		t.Fatal("broker identity from another deployment was accepted")
	}

	manifest = validTestDeploymentManifest()
	manifest.NATS = &deploymentNATSConfig{ServerName: "nats.internal.example"}
	if err := manifest.validate(); err == nil {
		t.Fatal("partial NATS configuration without endpoint was accepted")
	}
}

func TestDeploymentManifestEndpointRequiresAdmin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	data, err := json.Marshal(validTestDeploymentManifest())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	db, err := openDatabase(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("initialize test database: %v", err)
	}
	s := &Server{db: db, deploymentManifestPath: path, testAdminToken: "test-admin"}
	handler := apiRoutes(s)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/v1/deployment/manifest", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/deployment/manifest", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	authorized := httptest.NewRecorder()
	handler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("authenticated request status = %d, want %d: %s", authorized.Code, http.StatusOK, authorized.Body.String())
	}
	var got deploymentManifest
	if err := json.Unmarshal(authorized.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode manifest response: %v", err)
	}
	if got.DeploymentID != "deployment-test" || got.MasterNodeID != "node-master" {
		t.Fatalf("unexpected manifest response: %#v", got)
	}
	if authorized.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("manifest response cache policy = %q, want no-store", authorized.Header().Get("Cache-Control"))
	}
}

func TestDeploymentManifestEndpointReportsMissingFile(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "missing-auth.db"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("initialize test database: %v", err)
	}
	s := &Server{db: db, deploymentManifestPath: filepath.Join(t.TempDir(), "missing.json"), testAdminToken: "test-admin"}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/deployment/manifest", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	recorder := httptest.NewRecorder()
	apiRoutes(s).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing manifest status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
}

func TestDeploymentManifestEndpointRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real-manifest.json")
	link := filepath.Join(dir, "manifest.json")
	data, err := json.Marshal(validTestDeploymentManifest())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	s := &Server{deploymentManifestPath: link, testAdminToken: "test-admin"}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/deployment/manifest", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	recorder := httptest.NewRecorder()
	apiRoutes(s).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("symlink manifest status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestDeploymentManifestEndpointRejectsGroupReadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	data, err := json.Marshal(validTestDeploymentManifest())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	s := &Server{deploymentManifestPath: path, testAdminToken: "test-admin"}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/deployment/manifest", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	recorder := httptest.NewRecorder()
	apiRoutes(s).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("group-readable manifest status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}
