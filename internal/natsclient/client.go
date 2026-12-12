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
	"log"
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
	// ClientService selects the purpose-bound internal service identity. Empty defaults to "master".
	ClientService string
	ServerURL string
	ServerName string
	BrokerIdentities []string
	ClientCertificatePEM []byte
	ClientPrivateKeyPEM []byte
	TrustedRootsPEM []byte
	// ReadRevocationMaterial returns the currently installed direct issuing
	// intermediate and signed CRL. It is called on every TLS handshake so a
	// protected CRL replacement applies to subsequent connections/reconnects.
	ReadRevocationMaterial func() (issuerCertificatePEM, crlPEM []byte, err error)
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
	clientService := strings.TrimSpace(config.ClientService)
	if clientService == "" {
		clientService = "master"
	}
	if clientService != "master" && clientService != "nats-auth" {
		return nil, errors.New("NATS client service must be either master or nats-auth")
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: clientService,
		DeploymentID: config.DeploymentID,
		NodeID: config.NodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(
		config.ClientCertificatePEM, config.ClientPrivateKeyPEM,
		config.TrustedRootsPEM, identity, time.Now().UTC(),
	); err != nil {
		return nil, fmt.Errorf("validate %s-to-NATS client identity: %w", clientService, err)
	}
	roots, err := parseTrustBundle(config.TrustedRootsPEM)
	if err != nil {
		return nil, err
	}
	certificate, err := tls.X509KeyPair(config.ClientCertificatePEM, config.ClientPrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("load %s-to-NATS client certificate and key: %w", clientService, err)
	}
	if config.ReadRevocationMaterial == nil {
		return nil, fmt.Errorf("%s-to-NATS TLS requires a protected current CRL material reader", clientService)
	}
	issuerPEM, crlPEM, err := config.ReadRevocationMaterial()
	if err != nil {
		return nil, fmt.Errorf("read current protected CRL material for %s-to-NATS TLS: %w", clientService, err)
	}
	if len(certificate.Certificate) < 2 {
		return nil, fmt.Errorf("%s-to-NATS client certificate chain is missing its direct issuing intermediate", clientService)
	}
	clientLeaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parse %s-to-NATS client leaf: %w", clientService, err)
	}
	clientIssuer, err := x509.ParseCertificate(certificate.Certificate[1])
	if err != nil {
		return nil, fmt.Errorf("parse %s-to-NATS client issuer: %w", clientService, err)
	}
	now := time.Now().UTC()
	if err := verifyCertificateRevocation(clientLeaf, clientIssuer, issuerPEM, crlPEM, now); err != nil {
		return nil, fmt.Errorf("%s-to-NATS client certificate failed current CRL validation: %w", clientService, err)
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
			now := time.Now().UTC()
			currentIssuerPEM, currentCRLPEM, err := config.ReadRevocationMaterial()
			if err != nil {
				return fmt.Errorf("read current protected CRL material for %s-to-NATS TLS handshake: %w", clientService, err)
			}
			if err := verifyCertificateRevocation(clientLeaf, clientIssuer, currentIssuerPEM, currentCRLPEM, now); err != nil {
				return fmt.Errorf("%s-to-NATS client certificate failed current CRL validation: %w", clientService, err)
			}
			if err := verifyBrokerCertificate(state.PeerCertificates, roots, allowed, now); err != nil {
				return err
			}
			if len(state.PeerCertificates) < 2 {
				return errors.New("NATS broker certificate chain is missing its direct issuing intermediate")
			}
			return verifyCertificateRevocation(state.PeerCertificates[0], state.PeerCertificates[1], currentIssuerPEM, currentCRLPEM, now)
		},
	}, nil
}


// natsTLSNegotiation contains non-secret negotiated transport diagnostics.
type natsTLSNegotiation struct {
	TLSVersion   string
	KeyExchange  string
	CipherSuite  string
	PeerIdentity string
}

// inspectNATSNegotiatedTLSState checks the negotiated values, not merely the
// TLS offer. The configured TLS profile still limits negotiation to one
// hybrid group; this runtime assertion makes a broken or changed profile fail
// closed and provides safe diagnostics for the active broker identity.
func inspectNATSNegotiatedTLSState(state tls.ConnectionState, allowedIdentities []string) (natsTLSNegotiation, error) {
	if !state.HandshakeComplete {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS TLS handshake is not complete")
	}
	if state.Version != tls.VersionTLS13 {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS negotiated TLS version does not satisfy the required TLS 1.3 profile")
	}
	if state.CurveID != tls.SecP384r1MLKEM1024 {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS negotiated key-exchange group does not satisfy the required SecP384r1MLKEM1024 profile")
	}
	if len(state.PeerCertificates) == 0 || state.PeerCertificates[0] == nil {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS negotiated peer certificate is unavailable")
	}
	leaf := state.PeerCertificates[0]
	if len(leaf.URIs) != 1 || leaf.URIs[0] == nil {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS broker certificate must contain exactly one SPIFFE URI identity")
	}
	peerIdentity := leaf.URIs[0].String()
	identityAllowed := false
	for _, allowed := range allowedIdentities {
		if peerIdentity == allowed {
			identityAllowed = true
			break
		}
	}
	if !identityAllowed {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS negotiated peer identity is not in the provisioned broker allowlist")
	}
	cipherSuite := tls.CipherSuiteName(state.CipherSuite)
	if cipherSuite == "" || strings.HasPrefix(cipherSuite, "0x") {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS negotiated an unrecognized TLS cipher suite")
	}
	return natsTLSNegotiation{
		TLSVersion:   "TLS1.3",
		KeyExchange:  "SecP384r1MLKEM1024",
		CipherSuite:  cipherSuite,
		PeerIdentity: peerIdentity,
	}, nil
}

func inspectNATSNegotiatedTLSConnection(connection *nats.Conn, allowedIdentities []string) (natsTLSNegotiation, error) {
	if connection == nil {
		return natsTLSNegotiation{}, errors.New("Master-to-NATS connection is required for negotiated TLS verification")
	}
	state, err := connection.TLSConnectionState()
	if err != nil {
		return natsTLSNegotiation{}, fmt.Errorf("read negotiated Master-to-NATS TLS state: %w", err)
	}
	return inspectNATSNegotiatedTLSState(state, allowedIdentities)
}

func logNATSNegotiation(event string, negotiation natsTLSNegotiation) {
	log.Printf(
		"Euryphos Master NATS: transport_security event=%s tls_version=%s key_exchange=%s cipher_suite=%s peer_identity=%s",
		event, negotiation.TLSVersion, negotiation.KeyExchange, negotiation.CipherSuite, negotiation.PeerIdentity,
	)
}




// verifyCertificateRevocation binds a leaf to the currently installed direct
// issuer and then validates the signed, current CRL for that exact leaf.
func verifyCertificateRevocation(
	leaf, chainIssuer *x509.Certificate,
	installedIssuerPEM, crlPEM []byte,
	now time.Time,
) error {
	if leaf == nil || chainIssuer == nil {
		return errors.New("certificate or direct issuer is missing for CRL validation")
	}
	block, rest := pem.Decode(installedIssuerPEM)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return errors.New("installed CRL issuer certificate is malformed")
	}
	installedIssuer, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse installed CRL issuer certificate: %w", err)
	}
	if !bytes.Equal(chainIssuer.Raw, installedIssuer.Raw) {
		return errors.New("certificate chain does not use the currently installed CRL issuer")
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, installedIssuerPEM, crlPEM, now); err != nil {
		return err
	}
	return nil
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
	connection, err := nats.Connect(
		serverURL,
		nats.Secure(tlsConfig),
		nats.Timeout(defaultConnectTimeout),
		nats.FlusherTimeout(defaultFlushTimeout),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(250*time.Millisecond, 250*time.Millisecond),
		nats.Name("Euryphos Master"),
		nats.ReconnectHandler(func(reconnected *nats.Conn) {
			negotiation, inspectErr := inspectNATSNegotiatedTLSConnection(reconnected, config.BrokerIdentities)
			if inspectErr != nil {
				log.Printf("Euryphos Master NATS: transport_security event=reconnect_rejected reason=negotiated_profile_mismatch")
				reconnected.Close()
				return
			}
			logNATSNegotiation("reconnected", negotiation)
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to configured NATS broker using mandatory mTLS: %w", err)
	}
	negotiation, err := inspectNATSNegotiatedTLSConnection(connection, config.BrokerIdentities)
	if err != nil {
		connection.Close()
		return nil, fmt.Errorf("reject Master NATS session without the required negotiated hybrid TLS profile: %w", err)
	}
	logNATSNegotiation("connected", negotiation)
	if err := Probe(connection); err != nil {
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

// validateEndpoint validates the configured NATS endpoint and transport requirements.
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

// validDNSName validates a DNS name used for broker identity verification.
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

// validateBrokerIdentities validates the configured broker names and certificate identities.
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

// parseTrustBundle parses the trusted broker CA certificate bundle.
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

// verifyBrokerCertificate verifies the broker certificate against the configured CA and identity.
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
