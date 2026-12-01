// Package natsclient provides the Master service's authenticated connection
// to the local NATS broker. It intentionally supports only the loopback
// single-node endpoint until cluster routing is implemented.
package natsclient

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

const (
	DefaultServerURL  = "tls://127.0.0.1:4222"
	DefaultServerName = "127.0.0.1"
	defaultConnectTimeout = 3 * time.Second
	defaultFlushTimeout = 2 * time.Second
	defaultProbeTimeout = 2 * time.Second
)

// Config contains the Master client identity material read from the protected
// PKI store. PEM byte slices are caller-owned and should be zeroed by callers
// after ConnectAndProbe returns.
type Config struct {
	DeploymentID        string
	NodeID              string
	ServerURL           string
	ServerName          string
	ClientCertificatePEM []byte
	ClientPrivateKeyPEM []byte
	TrustedRootsPEM     []byte
}

// NewTLSConfig validates the Master client certificate against the installed
// trust bundle and returns a TLS configuration with mandatory server
// certificate verification and an explicit loopback server name.
func NewTLSConfig(config Config) (*tls.Config, error) {
	_, serverName, err := validateEndpoint(config.ServerURL, config.ServerName)
	if err != nil {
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
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(config.TrustedRootsPEM) {
		return nil, errors.New("NATS trusted-root bundle contains no usable CA certificates")
	}
	certificate, err := tls.X509KeyPair(config.ClientCertificatePEM, config.ClientPrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("load Master-to-NATS client certificate and key: %w", err)
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		RootCAs:      roots,
		Certificates: []tls.Certificate{certificate},
		ServerName:   serverName,
	}, nil
}

// ConnectAndProbe establishes a TLS-only NATS connection and proves that the
// mapped Master identity can publish and subscribe on the one permitted
// health-probe subject. The returned connection has bounded reconnects.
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
		nats.MaxReconnects(5),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(250*time.Millisecond, 250*time.Millisecond),
		nats.Name("Euryphos Master"),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to local NATS broker using mandatory mTLS: %w", err)
	}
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

func validateEndpoint(rawURL, serverName string) (string, string, error) {
	if rawURL == "" {
		rawURL = DefaultServerURL
	}
	if serverName == "" {
		serverName = DefaultServerName
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "tls" || parsed.User != nil ||
		parsed.Hostname() != "127.0.0.1" || parsed.Path != "" ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", errors.New("NATS endpoint must be a tls://127.0.0.1:<port> URL without credentials, path or query")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", "", errors.New("NATS endpoint must specify a valid TCP port")
	}
	if serverName != DefaultServerName {
		return "", "", errors.New("NATS TLS server name must be exactly 127.0.0.1")
	}
	return parsed.String(), serverName, nil
}
