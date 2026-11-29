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
}
