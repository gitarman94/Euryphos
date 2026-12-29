package main

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

//go:embed trust_bootstrap.html
var setupTrustBootstrapHTML string

// newSetupTrustBootstrapServer serves the public-certificate helper on one IPv4 address.
func newSetupTrustBootstrapServer(bindHost string) (*http.Server, net.Listener, error) {
	ip := net.ParseIP(bindHost)
	if ip == nil || ip.To4() == nil || (!ip.IsLoopback() && (!ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast())) {
		return nil, nil, errors.New("Setup trust bootstrap requires a specific IPv4 address")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(ip.To4().String(), "0"))
	if err != nil {
		return nil, nil, fmt.Errorf("listen for Setup certificate helper: %w", err)
	}
	server := &http.Server{
		Handler:           setupTrustBootstrapHandler(listener.Addr().String()),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       15 * time.Second,
	}
	return server, listener, nil
}

// setupTrustBootstrapHandler serves only the static certificate-paste page.
func setupTrustBootstrapHandler(expectedHost string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != expectedHost {
			http.Error(w, "Invalid Setup certificate helper host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != "/" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'none'; img-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		_, _ = w.Write([]byte(setupTrustBootstrapHTML))
	})
}

// setupTrustBootstrapURL returns the browser-facing helper address.
func setupTrustBootstrapURL(listener net.Listener) string {
	if listener == nil || listener.Addr() == nil {
		return ""
	}
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		return ""
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return ""
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}
