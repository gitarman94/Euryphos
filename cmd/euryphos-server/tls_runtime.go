package main

import (
	"crypto/tls"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"crypto/x509"
	"strconv"
	"strings"
	"time"
)

// parseOptionalBoolean parses optional feature toggles that do not control
// mandatory security boundaries such as HTTPS ingress.
func parseOptionalBoolean(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" { return false, nil }
	enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil { return false, fmt.Errorf("expected true or false: %w", err) }
	return enabled, nil
}

// selfSignedBrowserTLSConfigFromMaterial accepts only one self-signed,
// non-CA browser HTTPS leaf with an exact SAN and ServerAuth-only EKU.
// The certificate is its own explicit trust anchor; clients must separately
// provision/pin the same public certificate before connecting.
func selfSignedBrowserTLSConfigFromMaterial(certPEM, keyPEM []byte, serverName string, now time.Time) (*tls.Config, error) {
	if strings.TrimSpace(serverName) == "" || strings.TrimSpace(serverName) != serverName || now.IsZero() {
		return nil, errors.New("HTTPS server name and validation time are required")
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil { return nil, fmt.Errorf("load self-signed HTTPS certificate pair: %w", err) }
	if err := validateCertificatePrivateKeyStrength(pair.PrivateKey); err != nil { return nil, err }
	chain, err := parseCertificatePEM(certPEM, 1, "self-signed HTTPS certificate")
	if err != nil { return nil, err }
	if len(chain) != 1 { return nil, errors.New("self-signed HTTPS certificate must contain exactly one certificate") }
	leaf := chain[0]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign != 0 ||
		leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return nil, errors.New("self-signed HTTPS identity must be a non-CA digital-signature leaf")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		return nil, errors.New("self-signed HTTPS identity must contain only the ServerAuth extended key usage")
	}
	if !now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) {
		return nil, errors.New("self-signed HTTPS certificate is not currently valid")
	}
	if !bytes.Equal(leaf.RawSubject, leaf.RawIssuer) || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return nil, errors.New("HTTPS fallback certificate is not self-signed")
	}
	if err := leaf.VerifyHostname(serverName); err != nil {
		return nil, fmt.Errorf("self-signed HTTPS certificate does not cover %q: %w", serverName, err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, DNSName: serverName, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return nil, fmt.Errorf("verify self-signed HTTPS trust anchor: %w", err)
	}
	pair.Leaf = leaf
	return &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}, Certificates: []tls.Certificate{pair}, NextProtos: []string{"http/1.1"}}, nil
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
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		Certificates: []tls.Certificate{pair},
		NextProtos:   []string{"http/1.1"},
	}, nil
}

// validateNoPort80Listener rejects configurations that expose an HTTP listener on port 80.
func validateNoPort80Listener(address, defaultPort string) error {
	if listenPort(address, defaultPort) == "80" {
		return errors.New("TCP port 80 is prohibited for every Euryphos application listener")
	}
	return nil
}

// browserHTTPSRoutes serves the administrator console, browser API, Agent
// machine API, enrollment and Setup handoff routes through the single mandatory
// HTTPS application listener.
func browserHTTPSRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", apiCORS(apiRoutes(s), s.uiPort))
	mux.Handle("/", uiRoutes(s))
	return securityHeaders(mux)
}
