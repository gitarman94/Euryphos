// Package natsconfig renders the deliberately narrow single-node NATS
// configuration used by Euryphos. It does not enable the service or install
// certificates; Setup must provision and validate both service identities first.
package natsconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const (
	ListenAddress             = "127.0.0.1:4222"
	AgentWSSListenAddress     = "127.0.0.1:4223"
	HealthProbeSubject        = "euryphos.v1.health.probe"
	serverCertificate   = "/etc/euryphos/pki/services/nats-internal_service_server/tls.crt"
	serverPrivateKey    = "/etc/euryphos/pki/services/nats-internal_service_server/tls.key"
	trustedRoots        = "/etc/euryphos/pki/trust/trust-roots.pem"
)

// ValidateMaterials verifies both role-specific leaf chains and key pairs
// against the installed trust roots. The server identity is deliberately
// bound to loopback because this increment does not support remote NATS clients.
func ValidateMaterials(deploymentID, nodeID string, serverCertificatePEM, serverKeyPEM, clientCertificatePEM, clientKeyPEM, trustBundlePEM []byte, now time.Time) error {
	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		IPAddresses: []string{"127.0.0.1"},
	}
	if _, err := pki.ValidateIdentityCertificate(serverCertificatePEM, serverKeyPEM, trustBundlePEM, serverIdentity, now); err != nil {
		return fmt.Errorf("validate NATS server identity for loopback TLS: %w", err)
	}
	clientIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(clientCertificatePEM, clientKeyPEM, trustBundlePEM, clientIdentity, now); err != nil {
		return fmt.Errorf("validate Master-to-NATS client identity: %w", err)
	}
	return nil
}

// RenderValidated returns a NATS configuration only after both role-specific
// certificate chains, key pairs, EKUs and exact SANs have been validated.
func RenderValidated(deploymentID, nodeID string, serverCertificatePEM, serverKeyPEM, clientCertificatePEM, clientKeyPEM, trustBundlePEM []byte, now time.Time) ([]byte, error) {
	if err := ValidateMaterials(deploymentID, nodeID, serverCertificatePEM, serverKeyPEM, clientCertificatePEM, clientKeyPEM, trustBundlePEM, now); err != nil {
		return nil, err
	}
	return render(deploymentID, nodeID)
}

// render returns the fixed fail-closed NATS configuration after the caller
// has established the certificate-material preconditions.
func render(deploymentID, nodeID string) ([]byte, error) {
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	if err := identity.Validate(); err != nil {
		return nil, fmt.Errorf("invalid Master-to-NATS client identity: %w", err)
	}
	if strings.ContainsAny(deploymentID+nodeID, "\r\n\x00") {
		return nil, errors.New("NATS identity contains a forbidden control character")
	}
	user := "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/master"

	var b strings.Builder
	fmt.Fprintf(&b, "listen: %s\n", strconv.Quote(ListenAddress))
	b.WriteString("jetstream {\n")
	b.WriteString("  store_dir: \"/var/lib/nats/jetstream\"\n")
	b.WriteString("}\n")
	b.WriteString("tls {\n")
	fmt.Fprintf(&b, "  cert_file: %s\n", strconv.Quote(serverCertificate))
	fmt.Fprintf(&b, "  key_file: %s\n", strconv.Quote(serverPrivateKey))
	fmt.Fprintf(&b, "  ca_file: %s\n", strconv.Quote(trustedRoots))
	b.WriteString("  verify_and_map: true\n")
	b.WriteString("  min_version: \"1.3\"\n")
	b.WriteString("  curve_preferences: [\"SecP384r1MLKEM1024\"]\n")
	b.WriteString("  timeout: 2\n")
	b.WriteString("}\n")
	// The initial Agent-facing WSS listener is deliberately loopback-only.
	// It requires a verified per-device client certificate and shares the
	// broker's dedicated server identity. External exposure and bootstrap
	// authentication are separate, explicitly qualified follow-up work.
	b.WriteString("websocket {\n")
	fmt.Fprintf(&b, "  listen: %s\\n", strconv.Quote(AgentWSSListenAddress))
	b.WriteString("  tls {\n")
	fmt.Fprintf(&b, "    cert_file: %s\\n", strconv.Quote(serverCertificate))
	fmt.Fprintf(&b, "    key_file: %s\\n", strconv.Quote(serverPrivateKey))
	fmt.Fprintf(&b, "    ca_file: %s\\n", strconv.Quote(trustedRoots))
	b.WriteString("    verify_and_map: true\\n")
	b.WriteString("    min_version: \\"1.3\\"\\n")
	b.WriteString("    curve_preferences: [\\"SecP384r1MLKEM1024\\"]\\n")
	b.WriteString("    timeout: 2\\n")
	b.WriteString("  }\\n")
	b.WriteString("}\\n")
	b.WriteString("authorization {\\n")
	b.WriteString("  users: [\n")
	b.WriteString("    {\n")
	fmt.Fprintf(&b, "      user: %s\n", strconv.Quote(user))
	b.WriteString("      permissions: {\n")
	b.WriteString("        publish: { allow: [" + strconv.Quote(HealthProbeSubject) + "] }\n")
	b.WriteString("        subscribe: { allow: [" + strconv.Quote(HealthProbeSubject) + "] }\n")
	b.WriteString("      }\n")
	b.WriteString("    }\n")
	b.WriteString("  ]\n")
	b.WriteString("}\n")
	return []byte(b.String()), nil
}
