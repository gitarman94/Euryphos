package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupHandoffTestServer(t *testing.T) (*Server, http.Handler, *sql.DB) {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "handoff.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	manifestPath := filepath.Join(t.TempDir(), "manifest.json")
	manifest, err := json.Marshal(deploymentManifest{
		SchemaVersion: 1, DeploymentID: "deployment-test", MasterNodeID: "master-test",
		Nodes: []deploymentNode{{ID: "master-test", Hostname: "master.example.test"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	proofDir := filepath.Join(t.TempDir(), "initial-crl-proofs")
	server := &Server{
		db: db, testAdminToken: "handoff-admin-test", deploymentManifestPath: manifestPath,
		initialSetupBootstrapProofDirectory: proofDir,
		initialSetupBootstrapProofOwnerUID: uint32(os.Geteuid()),
		initialSetupBootstrapProofServiceGID: uint32(os.Getegid()),
	}
	return server, securityHeaders(apiRoutes(server)), db
}

func TestMaintenanceSetupHandoffIsHashedShortLivedAndSingleUse(t *testing.T) {
	_, handler, db := setupHandoffTestServer(t)
	defer db.Close()

	body := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/setup-handoff",
		"handoff-admin-test", "{}", http.StatusCreated)
	var issued map[string]any
	if err := json.Unmarshal(body, &issued); err != nil {
		t.Fatal(err)
	}
	code, _ := issued["code"].(string)
	deploymentID, _ := issued["deployment_id"].(string)
	masterNodeID, _ := issued["master_node_id"].(string)
	expiresSeconds, _ := issued["expires_in_seconds"].(float64)
	if !maintenanceSetupHandoffCodePattern.MatchString(code) ||
		deploymentID != "deployment-test" || masterNodeID != "master-test" ||
		int(expiresSeconds) != int(maintenanceSetupHandoffTTL.Seconds()) {
		t.Fatalf("unexpected handoff response: %+v", issued)
	}
	var storedHash string
	if err := db.QueryRow("SELECT token_hash FROM setup_handoffs").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash == code || storedHash != hash(code) {
		t.Fatal("raw handoff code must not be stored; only its digest is allowed")
	}

	publicRequest := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
	publicRequest.RemoteAddr = "192.0.2.10:5000"
	publicRequest.Header.Set("Authorization", "Bearer "+code)
	publicResponse := httptest.NewRecorder()
	handler.ServeHTTP(publicResponse, publicRequest)
	if publicResponse.Code != http.StatusForbidden {
		t.Fatalf("public redemption status = %d, want 403", publicResponse.Code)
	}

	redeem := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
		request.RemoteAddr = "127.0.0.1:50123"
		request.Header.Set("Authorization", "Bearer "+code)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	first := redeem()
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), "deployment-test") {
		t.Fatalf("first redemption returned %d: %s", first.Code, first.Body.String())
	}
	second := redeem()
	if second.Code != http.StatusUnauthorized {
		t.Fatalf("replay status = %d, want 401", second.Code)
	}
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type IN ('maintenance.setup_handoff.issued','maintenance.setup_handoff.redeemed')").Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 {
		t.Fatalf("handoff audit count = %d, want 2", auditCount)
	}
}

func TestMaintenanceSetupHandoffExpiredCodeCannotBeRedeemed(t *testing.T) {
	_, handler, db := setupHandoffTestServer(t)
	defer db.Close()
	body := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/setup-handoff",
		"handoff-admin-test", "{}", http.StatusCreated)
	var issued map[string]any
	if err := json.Unmarshal(body, &issued); err != nil {
		t.Fatal(err)
	}
	code, _ := issued["code"].(string)
	expired := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := db.Exec("UPDATE setup_handoffs SET expires_at=?", expired); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
	request.RemoteAddr = "127.0.0.1:50123"
	request.Header.Set("Authorization", "Bearer "+code)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expired redemption status = %d, want 401", response.Code)
	}
}

func TestLocalHostRequestAcceptsAssignedInterfaceAddressesOnly(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "127.0.0.1:5000"
	if !localHostRequest(request) {
		t.Fatal("loopback source must be accepted")
	}

	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatalf("enumerate local interface addresses: %v", err)
	}
	for _, address := range addresses {
		var ip net.IP
		switch value := address.(type) {
		case *net.IPNet:
			ip = value.IP
		case *net.IPAddr:
			ip = value.IP
		}
		if ip == nil || ip.IsLoopback() {
			continue
		}
		request.RemoteAddr = net.JoinHostPort(ip.String(), "5000")
		if !localHostRequest(request) {
			t.Errorf("assigned local interface address %q was rejected", ip)
		}
		break
	}

	request.RemoteAddr = "192.0.2.10:5000"
	request.Header.Set("X-Forwarded-For", "127.0.0.1")
	if localHostRequest(request) {
		t.Fatal("forwarded loopback header must not make a non-local source trusted")
	}
}
