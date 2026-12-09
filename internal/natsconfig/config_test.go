package natsconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

func newTestNATSAuthKeys(t *testing.T) (string, string) {
	t.Helper()
	issuer, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Wipe()
	issuerPublic, err := issuer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	xkey, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer xkey.Wipe()
	xkeyPublic, err := xkey.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	return issuerPublic, xkeyPublic
}

func TestRenderRequiresTypedIdentitiesAndCalloutKeys(t *testing.T) {
	issuer, xkey := newTestNATSAuthKeys(t)
	for _, test := range []struct {
		deploymentID string
		nodeID       string
		issuer       string
		xkey         string
	}{
		{"", "master-01", issuer, xkey},
		{"deployment-01", "", issuer, xkey},
		{"deployment-01", "../master", issuer, xkey},
		{"deployment-01\nlisten: 0.0.0.0:4222", "master-01", issuer, xkey},
		{"deployment-01", "master-01", "not-an-account-key", xkey},
		{"deployment-01", "master-01", issuer, "not-a-curve-key"},
	} {
		if _, err := render(test.deploymentID, test.nodeID, test.issuer, test.xkey); err == nil {
			t.Errorf("render accepted deployment=%q node=%q issuer=%q xkey=%q", test.deploymentID, test.nodeID, test.issuer, test.xkey)
		}
	}
	if !nkeys.IsValidPublicAccountKey(issuer) || !nkeys.IsValidPublicCurveKey(xkey) {
		t.Fatal("test auth-callout keys are invalid")
	}
}

func TestRenderConfigIsolatesAuthResponderAndDoesNotBypassMaster(t *testing.T) {
	issuer, xkey := newTestNATSAuthKeys(t)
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
		AuthAccount + " {",
		"user: \"spiffe://euryphos/deployment-01/master-01/nats-auth\"",
		"subscribe: { allow: [\"$SYS.REQ.USER.AUTH\"] }",
		"publish_allow_responses: true",
		"auth_callout {",
		"auth_users: [\"spiffe://euryphos/deployment-01/master-01/nats-auth\"]",
		"account: \"" + AuthAccount + "\"",
		"xkey: \"" + xkey + "\"",
	} {
		if !strings.Contains(config, required) {
			t.Errorf("rendered NATS config is missing %q", required)
		}
	}
	if strings.Contains(config, "auth_users: [\"spiffe://euryphos/deployment-01/master-01/master\"]") ||
		strings.Contains(config, "user: \"spiffe://euryphos/deployment-01/master-01/master\"") {
		t.Fatal("Master application identity must never have static NATS auth-callout bypass")
	}
	if strings.Contains(config, "publish: { allow: [\"$SYS.REQ.USER.AUTH\"]") ||
		strings.Contains(config, "subscribe: { allow: [\"$SYS.>\"]") {
		t.Fatal("auth responder permissions must stay narrow")
	}
}

func TestAgentWSSListenerRemainsLoopbackOnly(t *testing.T) {
	issuer, xkey := newTestNATSAuthKeys(t)
	config, err := render("deployment-01", "master-01", issuer, xkey)
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	wssStart := strings.Index(text, "websocket {")
	authStart := strings.Index(text, "accounts {")
	if wssStart < 0 || authStart < wssStart {
		t.Fatal("rendered config has no ordered WebSocket and account blocks")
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
		t.Fatalf("WSS listener escaped loopback: %s", wss)
	}
}

func TestValidateMaterialsAndRenderValidated(t *testing.T) {
	issuer, xkey := newTestNATSAuthKeys(t)
	now := time.Now().UTC().Truncate(time.Second)
	serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust := testNATSMaterials(t, "127.0.0.1", now)
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, now); err != nil {
		t.Fatalf("valid TLS identities were rejected: %v", err)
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
		serverChain, serverKey, masterChain, masterKey, authChain, authKey, trust, issuer, "invalid", now); err == nil {
		t.Fatal("invalid XKey was accepted")
	}
	if err := ValidateMaterials("deployment-01", "master-01",
		serverChain, serverKey, masterChain, masterKey, authChain, []byte("not a private key"), trust, now); err == nil {
		t.Fatal("mismatched auth responder key was accepted")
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
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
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
	masterIdentity := pki.Identity{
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
	serverRequest, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	masterRequest, err := pki.GenerateServiceCSR(masterIdentity)
	if err != nil {
		t.Fatal(err)
	}
	authRequest, err := pki.GenerateServiceCSR(authIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, serverRequest.CSRPEM, serverIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	masterLeaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, masterRequest.CSRPEM, masterIdentity, now)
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
