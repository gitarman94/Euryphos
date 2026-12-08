package natsconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

func TestRenderRequiresTypedMasterIdentityAndAccountIssuer(t *testing.T) {
	testAuthIssuer := newTestAuthIssuerPublicKey(t)
	for _, test := range []struct {
		deploymentID string
		nodeID       string
		issuer       string
	}{
		{"", "master-01", testAuthIssuer},
		{"deployment-01", "", testAuthIssuer},
		{"deployment-01", "../master", testAuthIssuer},
		{"deployment-01\nlisten: 0.0.0.0:4222", "master-01", testAuthIssuer},
		{"deployment-01", "master-01", "not-an-account-key"},
	} {
		if _, err := render(test.deploymentID, test.nodeID, test.issuer); err == nil {
			t.Errorf("render accepted deployment=%q node=%q issuer=%q", test.deploymentID, test.nodeID, test.issuer)
		}
	}
	if !nkeys.IsValidPublicAccountKey(testAuthIssuer) {
		t.Fatal("test auth-callout issuer is not a valid account public NKey")
	}
}

func TestRenderConfigScopesMasterAndAuthCallout(t *testing.T) {
	testAuthIssuer := newTestAuthIssuerPublicKey(t)
	got, err := render("deployment-01", "master-01", testAuthIssuer)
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
		"user: \"spiffe://euryphos/deployment-01/master-01/master\"",
		"publish: { allow: [\"euryphos.v1.health.probe\", \"$SYS._INBOX.>\", \"_INBOX.EURY.>\", \"euryphos.v1.devices.*.work.>\", \"euryphos.v1.devices.*.control\"] }",
		"subscribe: { allow: [\"euryphos.v1.health.probe\", \"$SYS.REQ.USER.AUTH\", \"euryphos.v1.bootstrap.enroll\", \"euryphos.v1.devices.*.results\"] }",
		"timeout: 2",
		"auth_callout {",
		"issuer: \"" + testAuthIssuer + "\"",
		"auth_users: [\"spiffe://euryphos/deployment-01/master-01/master\"]",
	} {
		if !strings.Contains(config, required) {
			t.Errorf("rendered config is missing %q", required)
		}
	}
	if !strings.Contains(config, "\"euryphos.v1.devices.*.control\"") || strings.Contains(config, "\"euryphos.v1.devices.>\"") || strings.Contains(config, "\"euryphos.v1.>\"") {
		t.Fatal("Master publish ACL must allow only the device control subject pattern, not a broad device namespace")
	}
	if strings.Contains(config, "password:") || strings.Contains(config, "token:") {
		t.Fatal("rendered NATS config contains a static password or token")
	}
	for _, broad := range []string{"allow: [\">\"]", "publish: { allow: [\">\"] }", "subscribe: { allow: [\">\"] }"} {
		if strings.Contains(config, broad) {
			t.Fatalf("rendered NATS config contains broad permission %q", broad)
		}
	}
}

func TestAgentWSSListenerRemainsLoopbackOnly(t *testing.T) {
	testAuthIssuer := newTestAuthIssuerPublicKey(t)
	config, err := render("deployment-01", "master-01", testAuthIssuer)
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	wssStart := strings.Index(text, "websocket {")
	authStart := strings.Index(text, "authorization {")
	if wssStart < 0 || authStart < wssStart {
		t.Fatal("rendered config has no ordered WebSocket and authorization blocks")
	}
	native := text[:wssStart]
	wss := text[wssStart:authStart]
	if !strings.Contains(native, "verify_and_map: true") || strings.Contains(native, "verify: \"optional\"") {
		t.Fatalf("native Master listener does not retain mandatory mTLS: %s", native)
	}
	if !strings.Contains(wss, "listen: \"127.0.0.1:4223\"") ||
		!strings.Contains(wss, "verify: \"optional\"") ||
		strings.Contains(wss, "verify_and_map: true") {
		t.Fatalf("WSS listener does not allow certificate-less bootstrap while verifying certificates when presented: %s", wss)
	}
	if strings.Contains(wss, "0.0.0.0") || strings.Contains(wss, "[::]") {
		t.Fatalf("Agent WSS listener escaped loopback: %s", wss)
	}
}

func TestValidateMaterialsAndRenderValidated(t *testing.T) {
	testAuthIssuer := newTestAuthIssuerPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, clientChain, clientKey, trust := testNATSMaterials(t, "127.0.0.1", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, clientChain, clientKey, trust, now); err != nil {
		t.Fatalf("valid TLS identities were rejected: %v", err)
	}
	rendered, err := RenderValidated("deployment-01", "master-01",
		serverChain, serverKey, clientChain, clientKey, trust, testAuthIssuer, now)
	if err != nil {
		t.Fatalf("validated NATS config failed: %v", err)
	}
	if !strings.Contains(string(rendered), "auth_callout {") {
		t.Fatal("validated NATS config omitted auth-callout")
	}
	if _, err := RenderValidated("deployment-01", "master-01",
		serverChain, serverKey, clientChain, clientKey, trust, "invalid", now); err == nil {
		t.Fatal("invalid NATS auth-callout issuer was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, clientChain, []byte("not a private key"), trust, now); err == nil {
		t.Fatal("mismatched Master client key was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, clientChain, clientKey, []byte("not a CA"), now); err == nil {
		t.Fatal("invalid trust bundle was accepted")
	}
}

func TestValidateMaterialsRejectsNonLoopbackNATSServerSAN(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, clientChain, clientKey, trust := testNATSMaterials(t, "127.0.0.2", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, clientChain, clientKey, trust, now); err == nil {
		t.Fatal("NATS server certificate without the required loopback SAN was accepted")
	}
}

func testNATSMaterials(t *testing.T, serverIP string, now time.Time) ([]byte, []byte, []byte, []byte, []byte) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	deploymentID, nodeID := "deployment-01", "master-01"
	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		IPAddresses: []string{serverIP},
	}
	serverRequest, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		serverRequest.CSRPEM, serverIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	clientIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	clientRequest, err := pki.GenerateServiceCSR(clientIdentity)
	if err != nil {
		t.Fatal(err)
	}
	clientLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		clientRequest.CSRPEM, clientIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)
	clientChain := append(append([]byte(nil), clientLeaf...), intermediateCertificate...)
	return serverChain, serverRequest.PrivateKeyPEM, clientChain, clientRequest.PrivateKeyPEM, root.CertificatePEM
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
		t.Fatal("generated auth-callout test key is not a valid account public NKey")
	}
	return publicKey
}
