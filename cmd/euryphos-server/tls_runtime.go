package main

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// parseHTTPSEnabled keeps HTTPS opt-in for existing installations while
// rejecting malformed configuration instead of silently disabling TLS.
func parseHTTPSEnabled(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("EURYPHOS_HTTPS_ENABLED must be true or false: %w", err)
	}
	return enabled, nil
}

// browserTLSConfigFromMaterial validates the stored browser identity before
// making it available to net/http. It deliberately requires an explicit trust
// bundle and an exact configured DNS/IP SAN; there is no self-signed or
// system-trust fallback.
func browserTLSConfigFromMaterial(certPEM, keyPEM, rootsPEM []byte, serverName string, now time.Time) (*tls.Config, error) {
	if strings.TrimSpace(serverName) == "" || strings.TrimSpace(serverName) != serverName {
		return nil, errors.New("HTTPS server name must be a non-empty DNS name or IP address without surrounding whitespace")
	}
	leaf, err := validateCertificateForPurpose(
		certPEM, keyPEM, rootsPEM,
		certificatePurposeBrowserHTTPS,
		certificateIdentity{DNSName: serverName},
		now,
	)
	if err != nil {
		return nil, fmt.Errorf("validate Master browser certificate for %q: %w", serverName, err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("load validated Master browser certificate pair: %w", err)
	}
	pair.Leaf = leaf
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{pair},
		NextProtos:   []string{"http/1.1"},
	}, nil
}

// browserHTTPSRoutes serves the UI and its same-origin browser API from one
// TLS listener. The separate compatibility API listener remains available to
// existing agents and Setup until their transport migration is implemented.
func browserHTTPSRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", apiCORS(apiRoutes(s), s.uiPort))
	mux.Handle("/", uiRoutes(s))
	return securityHeaders(mux)
}
