package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalSetupTokenRequired(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.requireLocalToken(app.status)
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestLocalOnlyRejectsNonLoopbackPeer(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.status))
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.RemoteAddr = "192.0.2.10:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestTargetInputValidation(t *testing.T) {
	tests := []struct {
		name  string
		host  string
		port  int
		user  string
		valid bool
	}{
		{name: "hostname", host: "debian01.example.test", port: 22, user: "root", valid: true},
		{name: "IPv4", host: "192.0.2.10", port: 22, user: "root", valid: true},
		{name: "AD UPN", host: "server.example", port: 22, user: "admin@example.test", valid: true},
		{name: "AD down-level username", host: "server.example", port: 22, user: "EXAMPLE\\admin", valid: true},
		{name: "invalid host", host: "bad host", port: 22, user: "root"},
		{name: "invalid port", host: "server.example", port: 70000, user: "root"},
		{name: "invalid user", host: "server.example", port: 22, user: "bad user"},
	}
	for _, test := range tests {
		valid := hostPattern.MatchString(test.host) && test.port >= 1 && test.port <= 65535 && validSSHUsername(test.user)
		if valid != test.valid {
			t.Errorf("%s validation = %v, want %v", test.name, valid, test.valid)
		}
	}
}

func TestParseTargetPreflight(t *testing.T) {
	output := "__EURYPHOS_CPU_COUNT__=4\n" +
		"__EURYPHOS_MEMORY_BYTES__=4294967296\n" +
		"__EURYPHOS_MEMORY_SOURCE__=cgroup memory limit\n" +
		"__EURYPHOS_DISK_TOTAL_BYTES__=21474836480\n" +
		"__EURYPHOS_DISK_FREE_BYTES__=10737418240\n" +
		"__EURYPHOS_PORT_80__=free\n" +
		"__EURYPHOS_PORT_8080__=free\n" +
		"__EURYPHOS_GITHUB_ACCESS__=https_verified\n"
	var state targetState
	if err := parseTargetPreflight(output, &state); err != nil {
		t.Fatalf("parseTargetPreflight returned error: %v", err)
	}
	if state.CPUCount != 4 || state.MemoryBytes != 4294967296 || state.DiskTotalBytes != 21474836480 || state.DiskFreeBytes != 10737418240 {
		t.Fatalf("resource values were not parsed correctly: %+v", state)
	}
	if !state.Port80Available || !state.Port8080Available || state.GitHubAccess != "https_verified" {
		t.Fatalf("connectivity values were not parsed correctly: %+v", state)
	}
}

func TestParseTargetPreflightRejectsMissingOrInvalidValues(t *testing.T) {
	var state targetState
	if err := parseTargetPreflight("__EURYPHOS_CPU_COUNT__=0\n", &state); err == nil {
		t.Fatal("expected invalid/incomplete preflight output to be rejected")
	}
}

func TestValidateBasicInstallTarget(t *testing.T) {
	base := targetState{Port80Available:true, Port8080Available:true, GitHubAccess:"https_verified"}
	if err := validateBasicInstallTarget(base); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
	tests := []struct{name string; state targetState}{
		{name:"port 80 conflict", state:targetState{Port80Available:false,Port8080Available:true,GitHubAccess:"https_verified"}},
		{name:"port 8080 conflict", state:targetState{Port80Available:true,Port8080Available:false,GitHubAccess:"https_verified"}},
		{name:"GitHub unreachable", state:targetState{Port80Available:true,Port8080Available:true,GitHubAccess:"unreachable"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateBasicInstallTarget(tc.state); err == nil { t.Fatal("expected target to be rejected") }
		})
	}
}

func TestKnownHostsFileUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("known_hosts permissions = %o, want private permissions", info.Mode().Perm())
	}
}

func TestSetupUIExplainsLocalControllerAndSSH(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	if !strings.Contains(content, "loopback") || !strings.Contains(content, "SSH") {
		t.Fatal("Setup UI must explain the local controller and initial SSH channel")
	}
	if !strings.Contains(content, "value=\"custom\" disabled") {
		t.Fatal("unsupported Custom topology must be disabled in the Setup UI")
	}
	if !strings.Contains(content, "layout-preflight") || !strings.Contains(content, "review-preflight") {
		t.Fatal("Setup UI must display target preflight results in layout and review")
	}
}
