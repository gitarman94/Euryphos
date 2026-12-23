// Package natsconfig renders the deliberately narrow NATS configuration
// used by Euryphos. Production ingress is explicit and direct to the broker;
// the loopback WSS renderer remains available only for isolated tests.
package natsconfig

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

const (
	ListenAddress                     = "127.0.0.1:4222"
	AgentWSSListenPort                = "443"
	AgentWSSLoopbackFixtureListenAddr = "127.0.0.1:4223"
	HealthProbeSubject                = "euryphos.v1.health.probe"
	BootstrapSubject                  = "euryphos.v1.bootstrap.enroll"
	authCalloutAccount                = "EURYPHOS_AUTH"
	brokerControlAccount               = "EURYPHOS_SYSTEM"
	serverCertificate                 = "/etc/euryphos/pki/services/nats-internal_service_server/tls.crt"
	serverPrivateKey                  = "/etc/euryphos/pki/services/nats-internal_service_server/tls.key"
	trustedRoots                      = "/etc/euryphos/pki/trust/trust-roots.pem"
)

// AgentWSSListenAddress validates the public-facing NATS identity and returns
// its exact ingress-IP:443 bind address. The certificate must contain one DNS
// SAN for the Agent URL and both loopback and ingress IP SANs. The native NATS
// listener remains separately bound to loopback.
func AgentWSSListenAddress(identity pki.Identity) (string, error) {
	if err := identity.Validate(); err != nil {
		return "", fmt.Errorf("validate NATS server identity: %w", err)
	}
	if identity.Purpose != pki.PurposeInternalServiceServer || identity.Service != "nats" {
		return "", errors.New("Agent WSS requires the internal NATS server identity")
	}
	if len(identity.DNSNames) != 1 {
		return "", errors.New("NATS Agent WSS identity requires exactly one DNS SAN")
	}
	if len(identity.IPAddresses) != 2 {
		return "", errors.New("NATS Agent WSS identity requires exactly two IP SANs: 127.0.0.1 and one dedicated ingress address")
	}
	var ingress net.IP
	loopbackFound := false
	for _, raw := range identity.IPAddresses {
		ip := net.ParseIP(raw)
		if ip == nil {
			return "", fmt.Errorf("NATS server identity contains an invalid IP SAN %q", raw)
		}
		if ip.Equal(net.ParseIP("127.0.0.1")) {
			if loopbackFound {
				return "", errors.New("NATS server identity contains a duplicate loopback IP SAN")
			}
			loopbackFound = true
			continue
		}
		if ingress != nil {
			return "", errors.New("NATS server identity must contain only one non-loopback ingress IP SAN")
		}
		if !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
			return "", fmt.Errorf("NATS Agent ingress IP SAN %q is not a usable unicast address", raw)
		}
		ingress = ip
	}
	if !loopbackFound || ingress == nil {
		return "", errors.New("NATS server identity must contain 127.0.0.1 and one dedicated unicast ingress IP SAN")
	}
	return net.JoinHostPort(ingress.String(), AgentWSSListenPort), nil
}

// ValidateMaterials validates the original loopback-only fixture identity,
// the operational Master, and the isolated auth-responder identity.
func ValidateMaterials(
	deploymentID, nodeID string,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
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
	return validateMaterialsForIdentity(
		serverIdentity,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	)
}

// ValidateMaterialsForIngress validates the complete SAN-bound NATS server
// identity used by the direct Agent WSS listener.
func ValidateMaterialsForIngress(
	serverIdentity pki.Identity,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	trustBundlePEM []byte,
	now time.Time,
) error {
	if _, err := AgentWSSListenAddress(serverIdentity); err != nil {
		return err
	}
	return validateMaterialsForIdentity(
		serverIdentity,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	)
}

// ValidateNATSControlIdentity validates the separately scoped broker-control
// client certificate. It is not interchangeable with the auth-callout identity.
func ValidateNATSControlIdentity(
	serverIdentity pki.Identity,
	controlCertificatePEM, controlKeyPEM, trustBundlePEM []byte,
	now time.Time,
) error {
	if err := serverIdentity.Validate(); err != nil {
		return fmt.Errorf("validate NATS server identity for control certificate: %w", err)
	}
	controlIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: serverIdentity.DeploymentID,
		NodeID: serverIdentity.NodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(controlCertificatePEM, controlKeyPEM, trustBundlePEM, controlIdentity, now); err != nil {
		return fmt.Errorf("validate dedicated NATS broker-control client identity: %w", err)
	}
	return nil
}

// RenderValidatedForIngressWithControl renders production NATS configuration
// only after every client identity, including the separate KICK control
// identity, has been validated against the approved trust bundle.
func RenderValidatedForIngressWithControl(
	serverIdentity pki.Identity,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	controlCertificatePEM, controlKeyPEM []byte,
	trustBundlePEM []byte,
	authIssuerPublicKey, authXKeyPublicKey string,
	now time.Time,
) ([]byte, error) {
	listenAddress, err := AgentWSSListenAddress(serverIdentity)
	if err != nil {
		return nil, err
	}
	if err := ValidateMaterialsForIngress(
		serverIdentity,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	); err != nil {
		return nil, err
	}
	if err := ValidateNATSControlIdentity(serverIdentity, controlCertificatePEM, controlKeyPEM, trustBundlePEM, now); err != nil {
		return nil, err
	}
	return renderValidatedWithControl(serverIdentity.DeploymentID, serverIdentity.NodeID, listenAddress, authIssuerPublicKey, authXKeyPublicKey, true)
}

func validateMaterialsForIdentity(
	serverIdentity pki.Identity,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	trustBundlePEM []byte,
	now time.Time,
) error {
	if err := serverIdentity.Validate(); err != nil {
		return fmt.Errorf("validate NATS server identity: %w", err)
	}
	if serverIdentity.Purpose != pki.PurposeInternalServiceServer || serverIdentity.Service != "nats" {
		return errors.New("NATS server identity must be an internal NATS server identity")
	}
	if _, err := pki.ValidateIdentityCertificate(serverCertificatePEM, serverKeyPEM, trustBundlePEM, serverIdentity, now); err != nil {
		return fmt.Errorf("validate NATS server identity: %w", err)
	}
	masterIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: serverIdentity.DeploymentID,
		NodeID: serverIdentity.NodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(masterCertificatePEM, masterKeyPEM, trustBundlePEM, masterIdentity, now); err != nil {
		return fmt.Errorf("validate Master-to-NATS client identity: %w", err)
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: serverIdentity.DeploymentID,
		NodeID: serverIdentity.NodeID,
	}
	if _, err := pki.ValidateIdentityCertificate(authCertificatePEM, authKeyPEM, trustBundlePEM, authIdentity, now); err != nil {
		return fmt.Errorf("validate NATS auth-callout responder identity: %w", err)
	}
	return nil
}

// RenderValidated returns the loopback-only configuration used by isolated
// integration fixtures. Production setup must call RenderValidatedForIngress.
func RenderValidated(
	deploymentID, nodeID string,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	trustBundlePEM []byte,
	authIssuerPublicKey, authXKeyPublicKey string,
	now time.Time,
) ([]byte, error) {
	if err := ValidateMaterials(
		deploymentID, nodeID,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	); err != nil {
		return nil, err
	}
	return renderValidated(deploymentID, nodeID, AgentWSSLoopbackFixtureListenAddr, authIssuerPublicKey, authXKeyPublicKey)
}

// RenderValidatedWithControl renders the loopback-only live-broker fixture
// with a separate, validated broker-control client identity. It is intended
// for integration tests; production Setup uses RenderValidatedForIngressWithControl.
func RenderValidatedWithControl(
	deploymentID, nodeID string,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	controlCertificatePEM, controlKeyPEM []byte,
	trustBundlePEM []byte,
	authIssuerPublicKey, authXKeyPublicKey string,
	now time.Time,
) ([]byte, error) {
	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		IPAddresses: []string{"127.0.0.1"},
	}
	if err := ValidateMaterials(
		deploymentID, nodeID,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	); err != nil {
		return nil, err
	}
	if err := ValidateNATSControlIdentity(serverIdentity, controlCertificatePEM, controlKeyPEM, trustBundlePEM, now); err != nil {
		return nil, err
	}
	return renderValidatedWithControl(deploymentID, nodeID, AgentWSSLoopbackFixtureListenAddr, authIssuerPublicKey, authXKeyPublicKey, true)
}

// RenderValidatedForIngress renders the production configuration only after
// validating the SAN-bound public identity and the operational client roles.
func RenderValidatedForIngress(
	serverIdentity pki.Identity,
	serverCertificatePEM, serverKeyPEM []byte,
	masterCertificatePEM, masterKeyPEM []byte,
	authCertificatePEM, authKeyPEM []byte,
	trustBundlePEM []byte,
	authIssuerPublicKey, authXKeyPublicKey string,
	now time.Time,
) ([]byte, error) {
	listenAddress, err := AgentWSSListenAddress(serverIdentity)
	if err != nil {
		return nil, err
	}
	if err := ValidateMaterialsForIngress(
		serverIdentity,
		serverCertificatePEM, serverKeyPEM,
		masterCertificatePEM, masterKeyPEM,
		authCertificatePEM, authKeyPEM,
		trustBundlePEM, now,
	); err != nil {
		return nil, err
	}
	return renderValidated(serverIdentity.DeploymentID, serverIdentity.NodeID, listenAddress, authIssuerPublicKey, authXKeyPublicKey)
}

func renderValidated(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey string) ([]byte, error) {
	return renderValidatedWithControl(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey, false)
}

// renderValidatedWithControl adds the separate system-account identity used
// only for broker-directed KICK requests. The auth-callout identity is unchanged.
func renderValidatedWithControl(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey string, includeBrokerControl bool) ([]byte, error) {
	if !nkeys.IsValidPublicAccountKey(authIssuerPublicKey) {
		return nil, errors.New("NATS auth-callout issuer must be a valid dedicated account public NKey")
	}
	if !strings.HasPrefix(authXKeyPublicKey, "X") {
		return nil, errors.New("NATS auth-callout encryption key must be a public XKey")
	}
	if _, err := nkeys.FromPublicKey(authXKeyPublicKey); err != nil {
		return nil, fmt.Errorf("NATS auth-callout encryption key is invalid: %w", err)
	}
	return renderWithWSSListenAddressAndControl(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey, includeBrokerControl)
}

// render is retained for isolated loopback broker tests only. Production code
// must derive the WSS bind from the validated NATS server identity.
func render(deploymentID, nodeID, authIssuerPublicKey, authXKeyPublicKey string) ([]byte, error) {
	return renderWithWSSListenAddress(deploymentID, nodeID, AgentWSSLoopbackFixtureListenAddr, authIssuerPublicKey, authXKeyPublicKey)
}

// renderWithWSSListenAddress returns the fixed fail-closed configuration after
// its caller has established the certificate and auth-callout key preconditions.
func renderWithWSSListenAddress(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey string) ([]byte, error) {
	return renderWithWSSListenAddressAndControl(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey, false)
}

func renderWithWSSListenAddressAndControl(deploymentID, nodeID, websocketListenAddress, authIssuerPublicKey, authXKeyPublicKey string, includeBrokerControl bool) ([]byte, error) {
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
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
	if !strings.HasPrefix(authXKeyPublicKey, "X") {
		return nil, errors.New("NATS auth-callout encryption key must be a public XKey")
	}
	if _, err := nkeys.FromPublicKey(authXKeyPublicKey); err != nil {
		return nil, fmt.Errorf("NATS auth-callout encryption key is invalid: %w", err)
	}
	if _, _, err := net.SplitHostPort(websocketListenAddress); err != nil {
		return nil, fmt.Errorf("invalid NATS Agent WSS listen address: %w", err)
	}
	authUser := "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats-auth"
	controlUser := "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats-control"
	if includeBrokerControl {
		controlIdentity := pki.Identity{
			Purpose: pki.PurposeInternalServiceClient,
			Service: "nats-control",
			DeploymentID: deploymentID,
			NodeID: nodeID,
		}
		if err := controlIdentity.Validate(); err != nil {
			return nil, fmt.Errorf("invalid NATS broker-control identity: %w", err)
		}
	}

	var b strings.Builder
	if includeBrokerControl {
		fmt.Fprintf(&b, "system_account: %s\n", brokerControlAccount)
	}
	fmt.Fprintf(&b, "listen: %s\n", strconv.Quote(ListenAddress))
	b.WriteString("max_payload: 2MB\n")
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
	// WSS terminates TLS directly in NATS on the explicitly selected ingress
	// address. Optional client verification permits first enrollment bootstrap,
	// but any presented certificate is validated against the installed roots.
	b.WriteString("websocket {\n")
	fmt.Fprintf(&b, "  listen: %s\n", strconv.Quote(websocketListenAddress))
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
	// The callback user belongs to a dedicated account: no application
	// identity can read auth requests or credentials on this account.
	b.WriteString("accounts {\n")
	fmt.Fprintf(&b, "  %s: {\n", authCalloutAccount)
	b.WriteString("    users: [\n")
	b.WriteString("      {\n")
	fmt.Fprintf(&b, "        user: %s\n", strconv.Quote(authUser))
	b.WriteString("        permissions: {\n")
	b.WriteString("          publish: { allow: [\"$SYS._INBOX.>\"] }\n")
	b.WriteString("          subscribe: { allow: [\"$SYS.REQ.USER.AUTH\"] }\n")
	b.WriteString("        }\n")
	b.WriteString("      }\n")
	b.WriteString("    ]\n")
	b.WriteString("  }\n")
	if includeBrokerControl {
		b.WriteString("  " + brokerControlAccount + ": {\n")
		b.WriteString("    users: [\n")
		b.WriteString("      {\n")
		fmt.Fprintf(&b, "        user: %s\n", strconv.Quote(controlUser))
		b.WriteString("        permissions: {\n")
		b.WriteString("          publish: { allow: [\"$SYS.REQ.SERVER.*.KICK\"] }\n")
		b.WriteString("          subscribe: { allow: [\"_INBOX.>\"] }\n")
		b.WriteString("        }\n")
		b.WriteString("      }\n")
		b.WriteString("    ]\n")
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")
	b.WriteString("authorization {\n")
	b.WriteString("  timeout: 2\n")
	b.WriteString("  auth_callout {\n")
	fmt.Fprintf(&b, "    account: %s\n", strconv.Quote(authCalloutAccount))
	fmt.Fprintf(&b, "    issuer: %s\n", strconv.Quote(authIssuerPublicKey))
	if includeBrokerControl {
		b.WriteString("    auth_users: [" + strconv.Quote(authUser) + ", " + strconv.Quote(controlUser) + "]\n")
	} else {
		b.WriteString("    auth_users: [" + strconv.Quote(authUser) + "]\n")
	}
	fmt.Fprintf(&b, "    xkey: %s\n", strconv.Quote(authXKeyPublicKey))
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return []byte(b.String()), nil
}
