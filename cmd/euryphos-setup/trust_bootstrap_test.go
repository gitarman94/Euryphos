package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupTrustBootstrapServesOnlyThePasteHelper(t *testing.T) {
	handler := setupTrustBootstrapHandler("192.0.2.18:43123")
	request := httptest.NewRequest(http.MethodGet, "http://192.0.2.18:43123/", nil)
	request.Host = "192.0.2.18:43123"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("helper status = %d, want %d", response.Code, http.StatusOK)
	}
	for _, required := range []string{
		"Paste that block into the box below",
		"Download public certificate",
		"DER SHA-256 fingerprint",
		"has no access token",
		"Do not bypass a browser certificate warning.",
	} {
		if !strings.Contains(response.Body.String(), required) {
			t.Fatalf("helper page is missing %q", required)
		}
	}
	for _, forbidden := range []string{"#access=", "sessionStorage", "/api/connect", "password"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("certificate helper unexpectedly contains %q", forbidden)
		}
	}
	for header, want := range map[string]string{
		"Cache-Control":              "no-store",
		"Referrer-Policy":            "no-referrer",
		"X-Content-Type-Options":     "nosniff",
		"X-Frame-Options":            "DENY",
		"Cross-Origin-Resource-Policy": "same-origin",
	} {
		if got := response.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if !strings.Contains(response.Header().Get("Content-Security-Policy"), "connect-src 'none'") {
		t.Fatal("certificate helper must not be able to make network connections")
	}
}

func TestSetupTrustBootstrapRejectsUnexpectedHostMethodsAndPaths(t *testing.T) {
	handler := setupTrustBootstrapHandlerForTest("192.0.2.18:43123")
	tests := []struct {
		name string
		method string
		target string
		host string
		want int
	}{
		{name: "unexpected host", method: http.MethodGet, target: "http://192.0.2.18:43123/", host: "192.0.2.19:43123", want: http.StatusForbidden},
		{name: "api path", method: http.MethodGet, target: "http://192.0.2.18:43123/api/connect", host: "192.0.2.18:43123", want: http.StatusNotFound},
		{name: "query", method: http.MethodGet, target: "http://192.0.2.18:43123/?token=secret", host: "192.0.2.18:43123", want: http.StatusNotFound},
		{name: "post", method: http.MethodPost, target: "http://192.0.2.18:43123/", host: "192.0.2.18:43123", want: http.StatusMethodNotAllowed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.target, nil)
			request.Host = tc.host
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d", response.Code, tc.want)
			}
		})
	}
}

func TestSetupTrustBootstrapBindsOnlyTheSelectedIPv4(t *testing.T) {
	server, listener, err := newSetupTrustBootstrapServer("127.0.0.1")
	if err != nil {
		t.Fatalf("create trust bootstrap listener: %v", err)
	}
	defer listener.Close()
	defer server.Close()
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", listener.Addr())
	}
	if !address.IP.Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("trust bootstrap bound to %s, want 127.0.0.1", address.IP)
	}
	if address.Port == 0 {
		t.Fatal("trust bootstrap listener did not receive an ephemeral port")
	}
	for _, invalid := range []string{"", "0.0.0.0", "192.0.2.1", "::1", "localhost"} {
				if _, _, err := newSetupTrustBootstrapServer(invalid); err == nil {
			t.Errorf("invalid trust bootstrap bind address %q was accepted", invalid)
		}
	}
}
