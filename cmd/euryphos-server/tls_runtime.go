package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// parseHTTPSEnabled parses a boolean used by explicitly optional secondary TLS features.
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

func validateHTTPSRequired(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	enabled, err := parseHTTPSEnabled(raw)
	if err != nil {
		return fmt.Errorf("invalid legacy EURYPHOS_HTTPS_ENABLED setting: %w", err)
	}
	if !enabled {
		return errors.New("HTTPS is mandatory; EURYPHOS_HTTPS_ENABLED=false is prohibited")
	}
	return nil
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

// browserBootstrapTLSConfigFromMaterial validates the first-run identity
// created by Setup. The chain contains a non-CA Master HTTPS leaf followed by
// its temporary self-signed bootstrap CA; only the CA is in the trust bundle.
// Customer-issued and Euryphos-issued leaf certificates use the normal validator.
func browserBootstrapTLSConfigFromMaterial(certPEM, keyPEM, rootsPEM []byte, serverName string, now time.Time) (*tls.Config, error) {
	if strings.TrimSpace(serverName) == "" || strings.TrimSpace(serverName) != serverName {
		return nil, errors.New("HTTPS server name must be a non-empty DNS name or IP address without surrounding whitespace")
	}
	if now.IsZero() {
		return nil, errors.New("HTTPS certificate validation time is required")
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("load self-signed browser certificate pair: %w", err)
	}
	if err := validateCertificatePrivateKeyStrength(pair.PrivateKey); err != nil {
		return nil, err
	}
	chain, err := parseCertificatePEM(certPEM, 2, "self-signed browser certificate chain")
	if err != nil {
		return nil, err
	}
	roots, err := parseCertificatePEM(rootsPEM, 1, "self-signed browser trust bundle")
	if err != nil {
		return nil, err
	}
	if len(chain) != 2 || len(roots) != 1 || !bytes.Equal(chain[1].Raw, roots[0].Raw) {
		return nil, errors.New("self-signed bootstrap requires a browser leaf followed by the single explicit trust anchor")
	}
	leaf, root := chain[0], chain[1]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 ||
		leaf.KeyUsage&x509.KeyUsageCertSign != 0 {
		return nil, errors.New("self-signed bootstrap browser leaf must be a non-CA digital-signature identity")
	}
	if !root.IsCA || !root.BasicConstraintsValid || !root.MaxPathLenZero || root.MaxPathLen != 0 ||
		root.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, errors.New("self-signed bootstrap trust anchor must be a path-length-zero CA")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		return nil, errors.New("self-signed bootstrap browser leaf must contain only the serverAuth extended key usage")
	}
	if len(leaf.EmailAddresses) != 0 || len(leaf.URIs) != 0 {
		return nil, errors.New("self-signed bootstrap browser leaf contains unsupported SAN types")
	}
	if !now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) || !now.Before(root.NotAfter) || now.Before(root.NotBefore) {
		return nil, errors.New("self-signed bootstrap certificate chain is not currently valid")
	}
	if err := root.CheckSignatureFrom(root); err != nil {
		return nil, fmt.Errorf("self-signed bootstrap trust anchor is not self-signed: %w", err)
	}
	if err := leaf.CheckSignatureFrom(root); err != nil {
		return nil, fmt.Errorf("self-signed bootstrap browser leaf is not signed by its trust anchor: %w", err)
	}
	if err := leaf.VerifyHostname(serverName); err != nil {
		return nil, fmt.Errorf("self-signed bootstrap certificate does not match HTTPS server name %q: %w", serverName, err)
	}
	rootPool := x509.NewCertPool()
	rootPool.AddCert(root)
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: rootPool, CurrentTime: now, DNSName: serverName,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		return nil, fmt.Errorf("self-signed bootstrap certificate verification failed: %w", err)
	}
	pair.Leaf = leaf
	return &tls.Config{
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair},
		NextProtos: []string{"http/1.1"},
	}, nil
}

// browserHTTPSRoutes serves the UI and its same-origin browser API from the
// mandatory HTTPS listener. No plaintext compatibility listener is provided.
func browserHTTPSRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", apiCORS(apiRoutes(s), s.uiPort))
	mux.Handle("/", uiRoutes(s))
	return securityHeaders(mux)
}
