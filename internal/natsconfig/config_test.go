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
	if !strings.Contains(wss, "listen: \"127.0.0.1:4223\"") ||
		!strings.Contains(wss, "verify: \"optional\"") ||
		strings.Contains(wss, "verify_and_map: true") {
		t.Fatalf("WSS listener does not allow certificate-less bootstrap while validating a presented client certificate: %s", wss)
	}
	if strings.Contains(wss, "0.0.0.0") || strings.Contains(wss, "[::]") {
		t.Fatalf("WSS listener escaped loopback: %s", wss)
	}
}

func TestValidateMaterialsAndRenderValidated(t *testing.T) {
	issuer := newTestAuthIssuerPublicKey(t)
	xkey := newTestAuthXKeyPublicKey(t)
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust := testNATSMaterials(t, "127.0.0.1", now)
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
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust := testNATSMaterials(t, "127.0.0.2", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, now); err == nil {
		t.Fatal("NATS server certificate without the required loopback SAN was accepted")
	}
}

func testNATSMaterials(t *testing.T, serverIP string, now time.Time) ([]byte, []byte, []byte, []byte, []byte, []byte, []byte) {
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
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)
	masterChain := append(append([]byte(nil), masterLeaf...), intermediateCertificate...)
	authChain := append(append([]byte(nil), authLeaf...), intermediateCertificate...)
	return serverChain, serverRequest.PrivateKeyPEM, masterChain, masterRequest.PrivateKeyPEM, authChain, authRequest.PrivateKeyPEM, root.CertificatePEM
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
