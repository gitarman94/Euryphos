package natsconfig

import (
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nkeys"
)

const testAuthIssuer = "ABJHLOVMPA4CI6R5KLNGOB4GSLNIY7IOUPAJC4YFNDLQVIOBYQGUWVLA"

func TestRenderRequiresTypedMasterClientIdentity(t *testing.T) {
	if _, err := render("", "master-01", testAuthIssuer); err == nil {
		t.Fatal("empty deployment ID was accepted")
	}
	if _, err := render("deployment-01", "", testAuthIssuer); err == nil {
		t.Fatal("empty node ID was accepted")
	}
	if _, err := render("deployment-01", "../master", testAuthIssuer); err == nil {
		t.Fatal("path-like node ID was accepted")
	}
	if _, err := render("deployment-01
listen: 0.0.0.0:4222", "master-01"); err == nil {
		t.Fatal("newline-bearing deployment ID was accepted")
	}
}

func TestRenderRequiresLoopbackTLSAndURIIdentityMapping(t *testing.T) {
	got, err := render("deployment-01", "master-01", testAuthIssuer)
	if err != nil {
		t.Fatal(err)
	}
	config := string(got)
	for _, required := range []string{
		"listen: \"127.0.0.1:4222\"",
		"jetstream {",
		"store_dir: \"/var/lib/nats/jetstream\"",
		"cert_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.crt\"",
		"key_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.key\"",
		"ca_file: \"/etc/euryphos/pki/trust/trust-roots.pem\"",
		"verify_and_map: true",
		"min_version: \"1.3\"",
		"curve_preferences: [\"SecP384r1MLKEM1024\"]",
		"websocket {",
		"listen: \"127.0.0.1:4223\"",
		"verify_and_map: true",
		"user: \"spiffe://euryphos/deployment-01/master-01/master\"",
		"publish: { allow: [\"euryphos.v1.health.probe\", \"$SYS._INBOX.>\"] }",
		"subscribe: { allow: [\"euryphos.v1.health.probe\", \"$SYS.REQ.USER.AUTH\"] }",\n		"auth_callout {",\n		"issuer: \"" + testAuthIssuer + "\"",\n		"auth_users: [\"spiffe://euryphos/deployment-01/master-01/master\"]",
	} {
		if !strings.Contains(config, required) {
			t.Errorf("rendered config is missing %q:
%s", required, config)
		}
	}
}

func TestAgentWSSListenerRemainsLoopbackOnly(t *testing.T) {
	if AgentWSSListenAddress != "127.0.0.1:4223" {
		t.Fatalf("Agent WSS listen address = %q, want loopback-only 127.0.0.1:4223", AgentWSSListenAddress)
	}
	config, err := render("deployment-01", "master-01", testAuthIssuer)
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	wssStart := strings.Index(text, "websocket {")
	if wssStart < 0 {
		t.Fatal("rendered NATS config is missing the WebSocket listener")
	}
	wssEnd := strings.Index(text[wssStart:], "authorization {")
	if wssEnd < 0 {
		t.Fatal("rendered NATS config is missing the authorization block after WebSocket")
	}
	wssBlock := text[wssStart : wssStart+wssEnd]
	if strings.Contains(wssBlock, "0.0.0.0") || strings.Contains(wssBlock, "[::]") {
		t.Fatalf("Agent WSS listener is not loopback-only:
%s", wssBlock)
	}
	if !strings.Contains(wssBlock, "verify: \"optional\"") || strings.Contains(wssBlock, "verify_and_map: true") ||
		!strings.Contains(wssBlock, "min_version: \"1.3\"") ||
		!strings.Contains(wssBlock, "curve_preferences: [\"SecP384r1MLKEM1024\"]") {
		t.Fatalf("Agent WSS listener is missing its mandatory TLS/mTLS profile:
%s", wssBlock)
	}
}

func TestRenderDoesNotCreatePlaintextOrBroadPermissions(t *testing.T) {
	got, err := render("deployment-01", "master-01", testAuthIssuer)
	if err != nil {
		t.Fatal(err)
	}
	config := string(got)
	for _, forbidden := range []string{
		"0.0.0.0:",
		"password:",
		"token:",
		"allow: [\">\"]",
		"publish: { allow: [\">\"] }",
		"subscribe: { allow: [\">\"] }",
		"cluster {",
		"routes:",
	} {
		if strings.Contains(config, forbidden) {
			t.Errorf("rendered config contains forbidden setting %q:
%s", forbidden, config)
		}
	}
	if strings.Contains(config, "verify: false") || strings.Contains(config, "verify_and_map: false") {
		t.Fatalf("rendered config disables client certificate verification:
%s", config)
	}
}

func TestValidateMaterialsRequiresBothExactRoleIdentities(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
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
		IPAddresses: []string{"127.0.0.1"},
	}
	serverRequest, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		serverRequest.CSRPEM, serverIdentity, now,
	)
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
		clientRequest.CSRPEM, clientIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)
	clientChain := append(append([]byte(nil), clientLeaf...), intermediateCertificate...)
	if err := ValidateMaterials(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM, root.CertificatePEM, testAuthIssuer, now,
	); err != nil {
		t.Fatalf("valid role-specific material was rejected: %v", err)
	}
	rendered, err := RenderValidated(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM, root.CertificatePEM, now,
	)
	if err != nil {
		t.Fatalf("render validated NATS config: %v", err)
	}
	if !strings.Contains(string(rendered), "verify_and_map: true") || !strings.Contains(string(rendered), "auth_callout {") {
		t.Fatalf("validated NATS config is missing mandatory mTLS mapping: %s", rendered)
	}
	if err := ValidateMaterials(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, []byte("not a private key"), root.CertificatePEM, now,
	); err == nil {
		t.Fatal("mismatched Master client key was accepted")
	}
	if err := ValidateMaterials(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM, []byte("not a CA"), now,
	); err == nil {
		t.Fatal("invalid trust bundle was accepted")
	}
}

func TestValidateMaterialsRejectsNATSServerWithoutLoopbackSAN(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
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
	wrongServerIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		IPAddresses: []string{"127.0.0.2"},
	}
	serverRequest, err := pki.GenerateServiceCSR(wrongServerIdentity)
	if err != nil {
		t.Fatal(err)
	}
	serverLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		serverRequest.CSRPEM, wrongServerIdentity, now,
	)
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
		clientRequest.CSRPEM, clientIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)
	clientChain := append(append([]byte(nil), clientLeaf...), intermediateCertificate...)
	if err := ValidateMaterials(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM, root.CertificatePEM, now,
	); err == nil {
		t.Fatal("NATS server certificate without the required loopback SAN was accepted")
	}
}

func TestRenderRejectsInvalidAuthCalloutIssuer(t *testing.T) {
	if _, err := render("deployment-01", "master-01", "not-an-account-key"); err == nil {
		t.Fatal("invalid auth-callout issuer was accepted")
	}
	if nkeys.IsValidPublicAccountKey(testAuthIssuer) == false {
		t.Fatal("test auth-callout issuer key is invalid")
	}
}

func TestWSSAllowsBootstrapWithoutWeakeningNativeMTLS(t *testing.T) {
	config, err := render("deployment-01", "master-01", testAuthIssuer)
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	nativeEnd := strings.Index(text, "websocket {")
	if nativeEnd < 0 {
		t.Fatal("missing WebSocket config")
	}
	native := text[:nativeEnd]
	if !strings.Contains(native, "verify_and_map: true") || strings.Contains(native, "verify: \"optional\"") {
		t.Fatalf("native listener lost mandatory mTLS:\
%s", native)
	}
	wssEnd := strings.Index(text[nativeEnd:], "authorization {")
	if wssEnd < 0 {
		t.Fatal("missing authorization block")
	}
	wss := text[nativeEnd : nativeEnd+wssEnd]
	if !strings.Contains(wss, "verify: \"optional\"") || strings.Contains(wss, "verify_and_map: true") {
		t.Fatalf("WSS bootstrap listener does not use optional verified client certificates:\
%s", wss)
	}
}
