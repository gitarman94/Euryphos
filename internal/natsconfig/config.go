// Package natsconfig renders the deliberately narrow single-node NATS
// configuration used by Euryphos. It does not enable the service or install
// certificates; Setup must provision and validate all identities first.
package natsconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

const (
	ListenAddress         = "127.0.0.1:4222"
	AgentWSSListenAddress = "127.0.0.1:4223"
	HealthProbeSubject    = "euryphos.v1.health.probe"
	BootstrapSubject      = "euryphos.v1.bootstrap.enroll"
	serverCertificate       = "/etc/euryphos/pki/services/nats-internal_service_server/tls.crt"
	serverPrivateKey        = "/etc/euryphos/pki/services/nats-internal_service_server/tls.key"
	masterCertificate       = "/etc/euryphos/pki/services/master-internal_service_client/tls.crt"
	masterPrivateKey        = "/etc/euryphos/pki/services/master-internal_service_client/tls.key"
	authResponderCertificate = "/etc/euryphos/pki/services/nats-auth-internal_service_client/tls.crt"
	authResponderPrivateKey  = "/etc/euryphos/pki/services/nats-auth-internal_service_client/tls.key"
	trustedRoots            = "/etc/euryphos/pki/trust/trust-roots.pem"
	AuthAccount             = "EURYPHOS_AUTH"
)

// ValidateMaterials verifies all three TLS roles against the installed trust
// roots. The broker remains loopback-only, and the responder is a distinct
// client identity so the Master application principal never needs bypass.
func ValidateMaterials(
	deploymentID, nodeID string,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authResponderCertificatePEM, authResponderKeyPEM []byte,
	trustBundlePEM []byte,
	now time.Time,
) error {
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
	masterIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(masterCertificatePEM, masterKeyPEM, trustBundlePEM, masterIdentity, now); err != nil {
		return fmt.Errorf("validate Master application NATS identity: %w", err)
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(authResponderCertificatePEM, authResponderKeyPEM, trustBundlePEM, authIdentity, now); err != nil {
		return fmt.Errorf("validate NATS auth-callout responder identity: %w", err)
	}
	return nil
}

// RenderValidated returns the broker configuration only when the NATS server,
// Master application and isolated auth-callout responder identities are valid.
func RenderValidated(
	deploymentID, nodeID string,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authResponderCertificatePEM, authResponderKeyPEM []byte,
	trustBundlePEM []byte,
	authIssuerPublicKey, authXKeyPublicKey string,
	now time.Time,
) ([]byte, error) {
	if err := ValidateMaterials(
		deploymentID, nodeID,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authResponderCertificatePEM, authResponderKeyPEM,
		trustBundlePEM, now,
	); err != nil {
		return nil, err
	}
	if !nkeys.IsValidPublicAccountKey(authIssuerPublicKey) {
		return nil, errors.New("NATS auth-callout issuer must be a valid dedicated account public NKey")
	}
	if !nkeys.IsValidPublicCurveKey(authXKeyPublicKey) {
		return nil, errors.New("NATS auth-callout XKey must be a valid Curve public NKey")
	}
	return render(deploymentID, nodeID, authIssuerPublicKey, authXKeyPublicKey)
}

// render returns the fixed fail-closed configuration after its caller has
// established the certificate and auth-callout key preconditions.
func render(deploymentID, nodeID, authIssuerPublicKey, authXKeyPublicKey string) ([]byte, error) {
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	if err := identity.Validate(); err != nil {
		return nil, fmt.Errorf("invalid Master application NATS identity: %w", err)
	}
	if err := authIdentity.Validate(); err != nil {
		return nil, fmt.Errorf("invalid NATS auth-callout responder identity: %w", err)
	}
	if strings.ContainsAny(deploymentID+nodeID, "\r\n\x00") {
		return nil, errors.New("NATS identity contains a forbidden control character")
	}
	if !nkeys.IsValidPublicAccountKey(authIssuerPublicKey) {
		return nil, errors.New("NATS auth-callout issuer must be a valid dedicated account public NKey")
	}
	masterUser := "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/master"
	authUser := "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats-auth"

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
	// This WSS endpoint stays on loopback. Optional verification requests and
	// validates a client certificate when present, while allowing the one-time
	// installer bootstrap credential to establish the initial session.
	b.WriteString("websocket {\n")
	fmt.Fprintf(&b, "  listen: %s\n", strconv.Quote(AgentWSSListenAddress))
	b.WriteString("  tls {\n")
	fmt.Fprintf(&b, "    cert_file: %s\n", strconv.Quote(serverCertificate))
	fmt.Fprintf(&b, "    key_file: %s\n", strconv.Quote(serverPrivateKey))
	fmt.Fprintf(&b, "    ca_file: %s\n", strconv.Quote(trustedRoots))
	b.WriteString("    verify: \"optional\"\n")
	b.WriteString("    min_version: \"1.3\"\n")
	b.WriteString("    curve_preferences: [\"SecP384r1MLKEM1024\"]\n")
	b.WriteString("    timeout: 2\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	b.WriteString("accounts {\n")
	b.WriteString("  " + AuthAccount + " {\n")
	b.WriteString("    users: [\n")
	b.WriteString("      {\n")
	fmt.Fprintf(&b, "        user: %s\n", strconv.Quote(authUser))
	b.WriteString("        permissions: {\n")
	b.WriteString("          subscribe: { allow: [\"$SYS.REQ.USER.AUTH\"] }\n")
	b.WriteString("          publish_allow_responses: true\n")
	b.WriteString("        }\n")
	b.WriteString("      }\n")
	b.WriteString("    ]\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	b.WriteString("authorization {\n")
	b.WriteString("  timeout: 2\n")
	b.WriteString("  auth_callout {\n")
	fmt.Fprintf(&b, "    issuer: %s\n", strconv.Quote(authIssuerPublicKey))
	b.WriteString("    auth_users: [" + strconv.Quote(authUser) + "]\n")
	fmt.Fprintf(&b, "    account: %s\n", strconv.Quote(AuthAccount))
	fmt.Fprintf(&b, "    xkey: %s\n", strconv.Quote(authXKeyPublicKey))
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return []byte(b.String()), nil
}
