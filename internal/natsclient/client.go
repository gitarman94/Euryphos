// Package natsclient provides the Master's authenticated connection to NATS.
// The local loopback broker remains the default; configured remote endpoints
// use the same end-to-end mTLS and SPIFFE identity verification.
package natsclient

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

const (
	DefaultServerURL = "tls://127.0.0.1:4222"
	DefaultServerName = "127.0.0.1"
	defaultConnectTimeout = 3 * time.Second
	defaultFlushTimeout = 2 * time.Second
	defaultProbeTimeout = 2 * time.Second
	maxBrokerIdentities = 4096
	maxTrustBundleBytes = 1 << 20
)

// Config contains the Master client identity and the broker identities
// provisioned for this deployment. PEM byte slices are caller-owned.
type Config struct {
	DeploymentID string
	NodeID string
	ServerURL string
	ServerName string
	BrokerIdentities []string
	ClientCertificatePEM []byte
	ClientPrivateKeyPEM []byte
	TrustedRootsPEM []byte
}

// ValidateConnectionSettings validates endpoint and exact broker-identity
// configuration without requiring private key material.
func ValidateConnectionSettings(serverURL, serverName, deploymentID string, brokerIdentities []string) error {
	if _, _, err := validateEndpoint(serverURL, serverName); err != nil {
		return err
	}
	return validateBrokerIdentities(deploymentID, brokerIdentities)
}

// NewTLSConfig validates the Master's client identity and returns a TLS
// configuration which uses the configured DNS name for standard TLS
// hostname verification and SNI, then additionally checks the exact broker
// SPIFFE URI against the provisioned allowlist. This is the private
// Master-to-NATS client; Agent-edge no-DNS-match policy is separate.
func NewTLSConfig(config Config) (*tls.Config, error) {
	_, serverName, err := validateEndpoint(config.ServerURL, config.ServerName)
	if err != nil {
		return nil, err
	}
	if err := validateBrokerIdentities(config.DeploymentID, config.BrokerIdentities); err != nil {
		return nil, err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: config.DeploymentID,
		NodeID: config.NodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(
		config.ClientCertificatePEM, config.ClientPrivateKeyPEM,
		config.TrustedRootsPEM, identity, time.Now().UTC(),
	); err != nil {
		return nil, fmt.Errorf("validate Master-to-NATS client identity: %w", err)
	}
	roots, err := parseTrustBundle(config.TrustedRootsPEM)
	if err != nil {
		return nil, err
	}
	certificate, err := tls.X509KeyPair(config.ClientCertificatePEM, config.ClientPrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("load Master-to-NATS client certificate and key: %w", err)
	}
	allowed := make(map[string]struct{}, len(config.BrokerIdentities))
	for _, uri := range config.BrokerIdentities {
		allowed[uri] = struct{}{}
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		// Require the CNSA-aligned P-384 + ML-KEM-1024 hybrid group. No
		// classical-only or lower-strength group is offered as fallback.
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
		RootCAs: roots.Clone(),
		Certificates: []tls.Certificate{certificate},
		ServerName: serverName,
		// Keep Go's standard chain, validity, EKU and DNS/IP verification
		// enabled for this private Master-to-NATS connection. The callback
		// adds the exact broker SPIFFE identity check; it does not replace TLS verification.
		InsecureSkipVerify: false,
		VerifyConnection: func(state tls.ConnectionState) error {
			return verifyBrokerCertificate(state.PeerCertificates, roots, allowed, time.Now().UTC())
		},
	}, nil
}

// ConnectAndProbe establishes a TLS-only NATS connection and proves that the
// mapped Master identity can publish and subscribe on its health-probe subject.
func ConnectAndProbe(config Config) (*nats.Conn, error) {
	tlsConfig, err := NewTLSConfig(config)
	if err != nil {
		return nil, err
	}
	serverURL, _, err := validateEndpoint(config.ServerURL, config.ServerName)
	if err != nil {
		return nil, err
	}
	probeErrors := make(chan natsProbeError, 16)
	connection, err := nats.Connect(
		serverURL,
		nats.Secure(tlsConfig),
		nats.Timeout(defaultConnectTimeout),
		nats.FlusherTimeout(defaultFlushTimeout),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(250*time.Millisecond, 250*time.Millisecond),
		nats.Name("Euryphos Master"),
		nats.ErrorHandler(func(_ *nats.Conn, subscription *nats.Subscription, asyncErr error) {
			if asyncErr == nil {
				return
			}
			subject := ""
			if subscription != nil {
				subject = subscription.Subject
			}
			select {
			case probeErrors <- natsProbeError{subject: subject, err: asyncErr}:
			default:
			}
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to configured NATS broker using mandatory mTLS: %w", err)
	}
	if err := Probe(connection); err != nil {
		connection.Close()
		return nil, err
	}
	if err := ProbeWorkDeliveryPermissions(connection, probeErrors); err != nil {
		connection.Close()
		return nil, err
	}
	return connection, nil
}

// Probe performs an authorized publish/subscribe round trip using a random
// nonce. It proves the server accepted the mapped certificate identity and
// both exact subject permissions, rather than merely completing a TLS socket.
func Probe(connection *nats.Conn) error {
	if connection == nil || !connection.IsConnected() {
		return errors.New("NATS connection is not connected")
	}
	subscription, err := connection.SubscribeSync(natsconfig.HealthProbeSubject)
	if err != nil {
		return fmt.Errorf("subscribe to authorized NATS health-probe subject: %w", err)
	}
	unsubscribed := false
	defer func() {
		if !unsubscribed {
			_ = subscription.Unsubscribe()
		}
	}()
	if err := connection.FlushTimeout(defaultFlushTimeout); err != nil {
		return fmt.Errorf("confirm NATS health-probe subscription: %w", err)
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate NATS health-probe nonce: %w", err)
	}
	payload := []byte(hex.EncodeToString(nonce[:]))
	if err := connection.Publish(natsconfig.HealthProbeSubject, payload); err != nil {
		return fmt.Errorf("publish to authorized NATS health-probe subject: %w", err)
	}
	if err := connection.FlushTimeout(defaultFlushTimeout); err != nil {
		return fmt.Errorf("flush NATS health-probe publication: %w", err)
	}
	message, err := subscription.NextMsg(defaultProbeTimeout)
	if err != nil {
		return fmt.Errorf("receive NATS health-probe response: %w", err)
	}
	if message.Subject != natsconfig.HealthProbeSubject || !bytes.Equal(message.Data, payload) {
		return errors.New("NATS health-probe response did not match the issued nonce")
	}
	if err := subscription.Unsubscribe(); err != nil {
		return fmt.Errorf("remove NATS health-probe subscription: %w", err)
	}
	unsubscribed = true
	if err := connection.FlushTimeout(defaultFlushTimeout); err != nil {
		return fmt.Errorf("confirm NATS health-probe subscription removal: %w", err)
	}
	return nil
}

type natsProbeError struct {
	subject string
	err     error
}

// ProbeWorkDeliveryPermissions validates the exact Master-only Core NATS
// subjects used by the SQL outbox and device receipt channel. NATS permission
// denials can arrive through ErrorHandler after Subscribe/Publish return, so
// inspect asynchronous errors after each server flush as well.
func ProbeWorkDeliveryPermissions(connection *nats.Conn, probeErrors <-chan natsProbeError) error {
	if connection == nil || !connection.IsConnected() {
		return errors.New("NATS connection is not connected")
	}
	// The probe token is deliberately not a canonical device UUID, so the
	// diagnostic can never wake or pollute a real endpoint inbox.
	deviceID := "__master_acl_probe__"
	workSubject := "euryphos.v1.devices." + deviceID + ".work.available"
	receiptSubject := "euryphos.v1.devices." + deviceID + ".results"
	subscription, err := connection.Subscribe(receiptSubject, func(*nats.Msg) {})
	if err != nil {
		return fmt.Errorf("subscribe to authorized Agent receipt subject: %w", err)
	}
	defer subscription.Unsubscribe()
	if err := connection.FlushTimeout(defaultFlushTimeout); err != nil {
		return fmt.Errorf("confirm authorized Agent receipt subscription: %w", err)
	}
	if err := waitForNATSProbePermissionError(probeErrors, receiptSubject); err != nil {
		return err
	}
	if err := connection.Publish(workSubject, []byte("{}")); err != nil {
		return fmt.Errorf("publish to authorized Agent work subject: %w", err)
	}
	if err := connection.FlushTimeout(defaultFlushTimeout); err != nil {
		return fmt.Errorf("flush authorized Agent work notification probe: %w", err)
	}
	if err := waitForNATSProbePermissionError(probeErrors, workSubject); err != nil {
		return err
	}
	return nil
}

func waitForNATSProbePermissionError(events <-chan natsProbeError, expectedSubject string) error {
	if events == nil {
		return errors.New("NATS permission probe error channel is required")
	}
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case event := <-events:
			if event.err == nil {
				continue
			}
			if event.subject == expectedSubject || strings.Contains(event.err.Error(), expectedSubject) {
				return fmt.Errorf("NATS broker denied required Master permission for %s: %w", expectedSubject, event.err)
			}
		case <-timer.C:
			return nil
		}
	}
}

func validateEndpoint(rawURL, serverName string) (string, string, error) {
	if rawURL == "" {
		rawURL = DefaultServerURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "tls" || parsed.User != nil ||
		parsed.Hostname() == "" || parsed.Path != "" || parsed.RawQuery != "" ||
		parsed.ForceQuery || parsed.Fragment != "" || parsed.Opaque != "" {
		return "", "", errors.New("NATS endpoint must be a tls://host:port URL without credentials, path or query")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", "", errors.New("NATS endpoint must specify a valid TCP port")
	}
	host := parsed.Hostname()
	if net.ParseIP(host) == nil && !validDNSName(host) {
		return "", "", errors.New("NATS endpoint host must be a valid IP address or lowercase DNS name")
	}
	if serverName == "" {
		serverName = host
	}
	if net.ParseIP(serverName) == nil && !validDNSName(serverName) {
		return "", "", errors.New("NATS TLS SNI name must be a valid IP address or lowercase DNS name")
	}
	return parsed.String(), serverName, nil
}

func validDNSName(value string) bool {
	if len(value) == 0 || len(value) > 253 || strings.ToLower(value) != value ||
		strings.HasSuffix(value, ".") || net.ParseIP(value) != nil {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func validateBrokerIdentities(deploymentID string, values []string) error {
	if len(values) == 0 || len(values) > maxBrokerIdentities {
		return errors.New("broker SPIFFE identity allowlist must contain between 1 and 4096 identities")
	}
	seen := make(map[string]struct{}, len(values))
	totalBytes := 0
	for _, value := range values {
		totalBytes += len(value)
		if totalBytes > maxTrustBundleBytes {
			return errors.New("broker SPIFFE identity allowlist exceeds 1 MiB")
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "spiffe" || parsed.Host != "euryphos" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
			parsed.RawPath != "" || parsed.Opaque != "" {
			return fmt.Errorf("invalid broker SPIFFE identity %q", value)
		}
		parts := strings.Split(parsed.Path, "/")
		if len(parts) != 4 || parts[0] != "" || parts[3] != "nats" {
			return fmt.Errorf("invalid broker SPIFFE identity %q", value)
		}
		identity := pki.Identity{
			Purpose: pki.PurposeInternalServiceClient,
			Service: "nats",
			DeploymentID: parts[1],
			NodeID: parts[2],
		}
		if err := identity.Validate(); err != nil || identity.DeploymentID != deploymentID ||
			("spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/nats") != value {
			return fmt.Errorf("broker SPIFFE identity is invalid or belongs to another deployment: %q", value)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("duplicate broker SPIFFE identity %q", value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func parseTrustBundle(bundle []byte) (*x509.CertPool, error) {
	if len(bundle) == 0 || len(bundle) > maxTrustBundleBytes {
		return nil, errors.New("NATS trust bundle is empty or exceeds 1 MiB")
	}
	remaining := bundle
	roots := x509.NewCertPool()
	count := 0
	for len(bytes.TrimSpace(remaining)) > 0 {
		remaining = bytes.TrimSpace(remaining)
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, errors.New("NATS trust bundle contains malformed or non-certificate PEM data")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse NATS trust certificate: %w", err)
		}
		if !certificate.IsCA || !certificate.BasicConstraintsValid ||
			certificate.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, errors.New("NATS trust bundle contains a non-signing CA certificate")
		}
		roots.AddCert(certificate)
		count++
		if count > 16 {
			return nil, errors.New("NATS trust bundle contains too many CA certificates")
		}
		remaining = rest
	}
	if count == 0 {
		return nil, errors.New("NATS trust bundle contains no CA certificates")
	}
	return roots, nil
}

func verifyBrokerCertificate(peerCertificates []*x509.Certificate, roots *x509.CertPool, allowed map[string]struct{}, now time.Time) error {
	if len(peerCertificates) == 0 || roots == nil || len(allowed) == 0 {
		return errors.New("NATS broker certificate verification inputs are incomplete")
	}
	leaf := peerCertificates[0]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign != 0 ||
		leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return errors.New("NATS broker leaf is not a valid digital-signature end-entity certificate")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth ||
		len(leaf.UnknownExtKeyUsage) != 0 {
		return errors.New("NATS broker certificate must have ServerAuth-only EKU")
	}
	if len(leaf.URIs) != 1 || leaf.URIs[0] == nil {
		return errors.New("NATS broker certificate must contain exactly one SPIFFE URI SAN")
	}
	if _, ok := allowed[leaf.URIs[0].String()]; !ok {
		return errors.New("NATS broker SPIFFE identity is not in the provisioned allowlist")
	}
	intermediates := x509.NewCertPool()
	for _, intermediate := range peerCertificates[1:] {
		if !intermediate.IsCA || !intermediate.BasicConstraintsValid ||
			intermediate.KeyUsage&x509.KeyUsageCertSign == 0 {
			return errors.New("NATS broker certificate chain contains a non-signing intermediate")
		}
		intermediates.AddCert(intermediate)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: intermediates, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}); err != nil {
		return fmt.Errorf("NATS broker PKIX chain or validity verification failed: %w", err)
	}
	return nil
}
