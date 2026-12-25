package natsconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

func TestRenderRequiresTypedIdentitiesAccountIssuerAndXKey(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	for _, test := range []struct {
		deploymentID string
		nodeID string
		issuer string
		xkey string
	}{
		{"", "master-01", issuer, xkey},
		{"deployment-01", "", issuer, xkey},
		{"deployment-01", "../master", issuer, xkey},
		{"deployment-01\nlisten: 0.0.0.0:4222", "master-01", issuer, xkey},
		{"deployment-01", "master-01", "not-an-account-key", xkey},
		{"deployment-01", "master-01", issuer, "not-an-xkey"},
	} {
		if _, err := render(test.deploymentID, test.nodeID, test.issuer, test.xkey); err == nil {
			t.Errorf("render accepted deployment=%q node=%q issuer=%q xkey=%q", test.deploymentID, test.nodeID, test.issuer, test.xkey)
		}
	}
	if !nkeys.IsValidPublicAccountKey(issuer) {
		t.Fatal("test auth-callout issuer is not a valid account public NKey")
	}
}

func TestRenderConfigIsolatesEncryptedAuthCalloutResponder(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	got, err := render("deployment-01", "master-01", issuer, xkey)
	if err != nil {
		t.Fatal(err)
	}
	config := string(got)
	for _, required := range []string{
		"listen: \"127.0.0.1:4222\"",
		"store_dir: \"/var/lib/nats/jetstream\"",
		"cert_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.crt\"",
		"key_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.key\"",
		"ca_file: \"/etc/euryphos/pki/trust/trust-roots.pem\"",
		"verify_and_map: true",
		"min_version: \"1.3\"",
		"curve_preferences: [\"SecP384r1MLKEM1024\"]",
		"listen: \"127.0.0.1:4223\"",
		"verify: \"optional\"",
		"accounts {",
		"EURYPHOS_AUTH: {",
		"users: [",
		"user: \"spiffe://euryphos/deployment-01/master-01/nats-auth\"",
		"publish: { allow: [\"$SYS._INBOX.>\"] }",
		"subscribe: { allow: [\"$SYS.REQ.USER.AUTH\"] }",
		"account: \"EURYPHOS_AUTH\"",
		"issuer: \"" + issuer + "\"",
		"auth_users: [\"spiffe://euryphos/deployment-01/master-01/nats-auth\"]",
		"xkey: \"" + xkey + "\"",
		"timeout: 2",
	} {
		if !strings.Contains(config, required) {
			t.Errorf("rendered config is missing %q", required)
		}
	}
	masterURI := "spiffe://euryphos/deployment-01/master-01/master"
	if strings.Contains(config, masterURI) {
		t.Fatal("operational Master identity must not be statically mapped or bypass the auth callout")
	}
	if strings.Contains(config, HealthProbeSubject) || strings.Contains(config, BootstrapSubject) ||
		strings.Contains(config, "euryphos.v1.devices.*") {
		t.Fatal("auth responder's static permissions must not grant Master or fleet operations")
	}
	for _, broad := range []string{"allow: [\">\"]", "publish: { allow: [\">\"] }", "subscribe: { allow: [\">\"] }"} {
		if strings.Contains(config, broad) {
			t.Fatalf("rendered config contains broad permission %q", broad)
		}
	}
}

func TestAgentWSSListenerRemainsLoopbackOnly(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	config, err := render("deployment-01", "master-01", issuer, xkey)
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	wssStart := strings.Index(text, "websocket {")
	accountsStart := strings.Index(text, "accounts {")
	if wssStart < 0 || accountsStart < wssStart {
		t.Fatal("rendered config has no ordered WebSocket and isolated auth account blocks")
	}
	native := text[:wssStart]
	wss := text[wssStart:accountsStart]
	if !strings.Contains(native, "verify_and_map: true") || strings.Contains(native, "verify: \"optional\"") {
		t.Fatalf("native NATS listener does not retain mandatory mTLS: %s", native)
	}
	for _, required := range []string{`min_version: "1.3"`, `curve_preferences: ["SecP384r1MLKEM1024"]`} {
		if !strings.Contains(native, required) {
			t.Fatalf("native NATS TLS listener is missing hybrid-only TLS policy %q: %s", required, native)
		}
	}
	if !strings.Contains(wss, "listen: \"127.0.0.1:4223\"") ||
		!strings.Contains(wss, "verify: \"optional\"") ||
		!strings.Contains(wss, `min_version: "1.3"`) ||
		!strings.Contains(wss, `curve_preferences: ["SecP384r1MLKEM1024"]`) ||
		strings.Contains(wss, "verify_and_map: true") {
		t.Fatalf("WSS listener does not allow certificate-less bootstrap while validating a presented client certificate: %s", wss)
	}
	if strings.Contains(wss, "0.0.0.0") || strings.Contains(wss, "[::]") {
		t.Fatalf("WSS listener escaped loopback: %s", wss)
	}
}

func TestAgentWSSListenAddressRequiresDedicatedIngressIdentity(t *testing.T) {
	base := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	got, err := AgentWSSListenAddress(base)
	if err != nil {
		t.Fatalf("valid Agent ingress identity rejected: %v", err)
	}
	if got != "192.0.2.20:443" {
		t.Fatalf("listen address=%q want=%q", got, "192.0.2.20:443")
	}
	ipv6 := base
	ipv6.IPAddresses = []string{"127.0.0.1", "2001:db8::20"}
	got, err = AgentWSSListenAddress(ipv6)
	if err != nil || got != "[2001:db8::20]:443" {
		t.Fatalf("valid IPv6 Agent ingress address rejected or rendered incorrectly: address=%q err=%v", got, err)
	}
	cases := []struct {
		name string
		edit func(*pki.Identity)
	}{
		{name: "missing DNS SAN", edit: func(i *pki.Identity) { i.DNSNames = nil }},
		{name: "multiple DNS SANs", edit: func(i *pki.Identity) { i.DNSNames = []string{"nats.example.test", "other.example.test"} }},
		{name: "loopback only", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1"} }},
		{name: "missing loopback SAN", edit: func(i *pki.Identity) { i.IPAddresses = []string{"192.0.2.20"} }},
		{name: "duplicate loopback SAN", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "127.0.0.1"} }},
		{name: "wildcard ingress", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "0.0.0.0"} }},
		{name: "loopback ingress", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "127.0.0.2"} }},
		{name: "link-local ingress", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "169.254.0.20"} }},
		{name: "multicast ingress", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "224.0.0.1"} }},
		{name: "too many IP SANs", edit: func(i *pki.Identity) { i.IPAddresses = []string{"127.0.0.1", "192.0.2.20", "192.0.2.21"} }},
		{name: "wrong service", edit: func(i *pki.Identity) { i.Service = "master" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			identity := base
			tc.edit(&identity)
			if _, err := AgentWSSListenAddress(identity); err == nil {
				t.Fatal("invalid Agent ingress identity was accepted")
			}
		})
	}
}

func TestRenderValidatedForIngressBindsDedicatedIPOn443(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, controlChain, controlKey := testNATSMaterialsForIdentity(t, identity, now)
	rendered, err := RenderValidatedForIngressWithControl(
		identity, serverChain, serverKey, masterChain, masterKey,
		authChain, authKey, controlChain, controlKey, trust, issuer, xkey, now,
	)
	if err != nil {
		t.Fatalf("render validated direct Agent ingress config: %v", err)
	}
	config := string(rendered)
	if !strings.Contains(config, "listen: \"192.0.2.20:443\"") {
		t.Fatalf("NATS WSS listener did not bind the selected dedicated IP on TCP 443: %s", config)
	}
	if !strings.Contains(config, "listen: \"127.0.0.1:4222\"") {
		t.Fatalf("native NATS TLS listener must remain loopback-only: %s", config)
	}
	if strings.Contains(config, "listen: \"0.0.0.0:443\"") || strings.Contains(config, "listen: \"[::]:443\"") {
		t.Fatalf("direct NATS WSS config contains a wildcard bind: %s", config)
	}
	wrongIdentity := identity
	wrongIdentity.IPAddresses = []string{"127.0.0.1", "192.0.2.21"}
	if _, err := RenderValidatedForIngressWithControl(
		wrongIdentity, serverChain, serverKey, masterChain, masterKey,
		authChain, authKey, controlChain, controlKey, trust, issuer, xkey, now,
	); err == nil {
		t.Fatal("certificate with a different ingress SAN was accepted")
	}
}

func TestValidateMaterialsAndRenderValidated(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, _, _ := testNATSMaterials(t, "127.0.0.1", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, now); err != nil {
		t.Fatalf("valid NATS TLS identities were rejected: %v", err)
	}
	rendered, err := RenderValidated("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, issuer, xkey, now)
	if err != nil {
		t.Fatalf("validated NATS config failed: %v", err)
	}
	if !strings.Contains(string(rendered), "auth_callout {") {
		t.Fatal("validated NATS config omitted auth-callout")
	}
	if _, err := RenderValidated("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, "invalid", xkey, now); err == nil {
		t.Fatal("invalid NATS auth-callout issuer was accepted")
	}
	if _, err := RenderValidated("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, issuer, "invalid", now); err == nil {
		t.Fatal("invalid auth-callout XKey was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, []byte("not a private key"), authChain, authKey, trust, now); err == nil {
		t.Fatal("mismatched Master client key was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, []byte("not a private key"), trust, now); err == nil {
		t.Fatal("mismatched auth responder key was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, []byte("not a private key"), masterChain, masterKey, authChain, authKey, trust, now); err == nil {
		t.Fatal("mismatched NATS server key was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, []byte("not a CA"), now); err == nil {
		t.Fatal("invalid trust bundle was accepted")
	}
}

func TestValidateMaterialsRejectsNonLoopbackNATSServerSAN(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, _, _ := testNATSMaterials(t, "127.0.0.2", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, now); err == nil {
		t.Fatal("NATS server certificate without the required loopback SAN was accepted")
	}
}

func testNATSMaterials(t *testing.T, serverIP string, now time.Time) ([]byte, []byte, []byte, []byte, []byte, []byte, []byte, []byte, []byte) {
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		IPAddresses: []string{serverIP},
	}
	return testNATSMaterialsForIdentity(t, identity, now)
}

func testNATSMaterialsForIdentity(t *testing.T, serverIdentity pki.Identity, now time.Time) ([]byte, []byte, []byte, []byte, []byte, []byte, []byte, []byte, []byte) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	deploymentID, nodeID := serverIdentity.DeploymentID, serverIdentity.NodeID
	serverRequest, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, serverRequest.CSRPEM, serverIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	masterIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	masterRequest, err := pki.GenerateServiceCSR(masterIdentity)
	if err != nil {
		t.Fatal(err)
	}
	masterLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, masterRequest.CSRPEM, masterIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	authRequest, err := pki.GenerateServiceCSR(authIdentity)
	if err != nil {
		t.Fatal(err)
	}
	authLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, authRequest.CSRPEM, authIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	controlIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	controlRequest, err := pki.GenerateServiceCSR(controlIdentity)
	if err != nil {
		t.Fatal(err)
	}
	controlLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, controlRequest.CSRPEM, controlIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)
	masterChain := append(append([]byte(nil), masterLeaf...), intermediateCertificate...)
	authChain := append(append([]byte(nil), authLeaf...), intermediateCertificate...)
	controlChain := append(append([]byte(nil), controlLeaf...), intermediateCertificate...)
	return serverChain, serverRequest.PrivateKeyPEM, masterChain, masterRequest.PrivateKeyPEM, authChain, authRequest.PrivateKeyPEM, root.CertificatePEM, controlChain, controlRequest.PrivateKeyPEM
}

func newTestAuthIssuerPublicKey(t *testing.T) string {
	t.Helper()
	key, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	defer key.Wipe()
	publicKey, err := key.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if !nkeys.IsValidPublicAccountKey(publicKey) {
		t.Fatal("generated NATS auth issuer is not an account public NKey")
	}
	return publicKey
}

func newTestAuthXKeyPublicKey(t *testing.T) string {
	t.Helper()
	key, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer key.Wipe()
	publicKey, err := key.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		t.Fatal("generated NATS auth-callout XKey is invalid")
	}
	return publicKey
}


func TestBrokerControlAccountIsIsolatedFromAuthCallout(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, controlChain, controlKey := testNATSMaterialsForIdentity(t, identity, now)
	rendered, err := RenderValidatedForIngressWithControl(
		identity, serverChain, serverKey, masterChain, masterKey,
		authChain, authKey, controlChain, controlKey, trust, issuer, xkey, now,
	)
	if err != nil {
		t.Fatalf("render control-enabled NATS configuration: %v", err)
	}
	config := string(rendered)
	if !strings.Contains(config, "system_account: EURYPHOS_SYSTEM") ||
		!strings.Contains(config, "EURYPHOS_SYSTEM: {}") ||
		!strings.Contains(config, "auth_users: [\"spiffe://euryphos/deployment-01/master-01/nats-auth\"]") ||
		!strings.Contains(config, "allowed_accounts: [\"EURYPHOS_SYSTEM\"]") {
		t.Fatalf("dedicated broker-control account or CRL-aware auth-callout boundary is incomplete: %s", config)
	}
	if strings.Contains(config, "spiffe://euryphos/deployment-01/master-01/nats-control") {
		t.Fatalf("broker-control identity must not be configured as a static NATS user: %s", config)
	}
	authStart := strings.Index(config, "EURYPHOS_AUTH: {")
	systemStart := strings.Index(config, "EURYPHOS_SYSTEM: {")
	if authStart < 0 || systemStart < 0 || authStart > systemStart {
		t.Fatalf("expected distinct auth-callout and system-control accounts: %s", config)
	}
	authBlock := config[authStart:systemStart]
	if strings.Contains(authBlock, "KICK") || strings.Contains(authBlock, "nats-control") {
		t.Fatalf("EURYPHOS_AUTH received broker-control privileges: %s", authBlock)
	}
	if strings.Contains(config, "auth_users: [\"spiffe://euryphos/deployment-01/master-01/nats-auth\",") ||
		strings.Count(config, "auth_users:") != 1 {
		t.Fatalf("the auth responder must be the sole auth-callout bypass: %s", config)
	}
}

func TestRenderValidatedForIngressWithControlRejectsWrongControlKey(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, controlChain, _ := testNATSMaterialsForIdentity(t, identity, now)
	if _, err := RenderValidatedForIngressWithControl(
		identity, serverChain, serverKey, masterChain, masterKey,
		authChain, authKey, controlChain, []byte("not a private key"), trust, issuer, xkey, now,
	); err == nil {
		t.Fatal("NATS broker-control identity with a mismatched key was accepted")
	}
}
