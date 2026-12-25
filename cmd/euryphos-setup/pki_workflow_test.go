package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestSetupMasterNATSReadinessRequiresCompleteHealthyActivation(t *testing.T) {
	base := setupMasterNATSInspection{
		EnvironmentEnabled: true,
		Service: "euryphos.service",
		UnitFileState: "enabled",
		ActiveState: "active",
		Messaging: "nats-mtls",
	}
	if !base.ready() {
		t.Fatal("complete healthy NATS mTLS activation was not considered ready")
	}
	tests := []struct {
		name string
		change func(*setupMasterNATSInspection)
	}{
		{name: "pending recovery journal", change: func(v *setupMasterNATSInspection) { v.JournalPending = true }},
		{name: "disabled environment", change: func(v *setupMasterNATSInspection) { v.EnvironmentEnabled = false }},
		{name: "wrong service", change: func(v *setupMasterNATSInspection) { v.Service = "other.service" }},
		{name: "disabled unit", change: func(v *setupMasterNATSInspection) { v.UnitFileState = "disabled" }},
		{name: "inactive service", change: func(v *setupMasterNATSInspection) { v.ActiveState = "inactive" }},
		{name: "missing mTLS messaging", change: func(v *setupMasterNATSInspection) { v.Messaging = "disabled" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inspection := base
			test.change(&inspection)
			if inspection.ready() {
				t.Fatal("incomplete or unhealthy NATS activation was considered ready")
			}
		})
	}
}

func TestSetupMasterBrowserIdentityRequiresExactMasterSANs(t *testing.T) {
	identity, err := setupMasterBrowserIdentity(
		[]string{" console.example.test ", "admin.example.test"},
		[]string{"192.0.2.10"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Purpose != pki.PurposeBrowserHTTPS || identity.Service != "master" {
		t.Fatalf("identity purpose/service = %q/%q", identity.Purpose, identity.Service)
	}
	if len(identity.DNSNames) != 2 || identity.DNSNames[0] != "console.example.test" {
		t.Fatalf("unexpected DNS SANs: %#v", identity.DNSNames)
	}
	if _, err := setupMasterBrowserIdentity([]string{"*.example.test"}, nil); err == nil {
		t.Fatal("wildcard DNS SAN was accepted")
	}
	if _, err := setupMasterBrowserIdentity(nil, nil); err == nil {
		t.Fatal("empty browser HTTPS identity was accepted")
	}
	if _, err := setupMasterBrowserIdentity([]string{"console.example.test"}, []string{"not-an-ip"}); err == nil {
		t.Fatal("invalid IP SAN was accepted")
	}
}

func TestSetupPKIRequestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	var request setupPKICSRRequest
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"],"extra":true}`), &request); err == nil {
		t.Fatal("unknown field was accepted")
	}
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"]} {}`), &request); err == nil {
		t.Fatal("trailing JSON value was accepted")
	}
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"]}`), &request); err != nil {
		t.Fatal(err)
	}
}

func TestSetupPKIPublicMaterialRejectsPrivateKeysAndMalformedBundles(t *testing.T) {
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
		"",
	); err != nil {
		t.Fatalf("expected PEM-shape check to pass before remote cryptographic validation: %v", err)
	}
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
		"",
	); err == nil {
		t.Fatal("certificate import accepted private-key material")
	}
	if _, _, err := validateSetupPKIPublicMaterial("not a certificate", ""); err == nil {
		t.Fatal("certificate import accepted non-PEM text")
	}
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
		"-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
	); err == nil {
		t.Fatal("trust bundle accepted private-key material")
	}
}

func TestSetupPKIHelperCommandIsAllowlisted(t *testing.T) {
	got, err := setupPKIHelperCommand("create-master-csr", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "sudo -n /opt/euryphos/current/euryphos-pki create-master-csr" {
		t.Fatalf("unexpected command: %q", got)
	}
	got, err = setupPKIHelperCommand("install-master-certificate", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/opt/euryphos/current/euryphos-pki install-master-certificate" {
		t.Fatalf("unexpected command: %q", got)
	}
	for _, operation := range []string{"init-intermediate", "install-intermediate", "issue-master-certificate"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("allowlisted operation %q rejected: %v", operation, err)
		}
		if command != "sudo -n /opt/euryphos/current/euryphos-pki "+operation {
			t.Fatalf("unexpected command for %q: %q", operation, command)
		}
	}
	for _, operation := range []string{"activate-agent-mtls", "recover-agent-mtls-activation"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("Agent mTLS helper operation %q rejected: %v", operation, err)
		}
		if command != "sudo -n /opt/euryphos/current/euryphos-pki "+operation {
			t.Fatalf("unexpected command for %q: %q", operation, command)
		}
	}
	for _, unsafe := range []string{"root-create", "sign-intermediate", "create-master-csr; id"} {
		if _, err := setupPKIHelperCommand(unsafe, false); err == nil {
			t.Errorf("unsupported helper operation %q was accepted", unsafe)
		}
	}
}

func TestBoundedSetupPKIBufferRejectsOverflow(t *testing.T) {
	var output boundedSetupPKIBuffer
	output.limit = 4
	if n, err := output.Write([]byte("four")); err != nil || n != 4 {
		t.Fatalf("first write = %d, %v", n, err)
	}
	if _, err := output.Write([]byte("!")); err == nil {
		t.Fatal("output over the configured limit was accepted")
	}
	if output.buffer.String() != "four" {
		t.Fatalf("buffer changed after rejected write: %q", output.buffer.String())
	}
	if _, err := new(boundedSetupPKIBuffer).Write([]byte("x")); err == nil {
		t.Fatal("zero-value buffer accepted output without a configured limit")
	}
}

func TestSetupInternalServiceIdentitySeparatesPurposeAndRequiresDeploymentBinding(t *testing.T) {
	masterClient, err := setupInternalServiceIdentity(setupPKIServiceIdentityRequest{
		Service: "master", Purpose: pki.PurposeInternalServiceClient,
		DeploymentID: "deployment-01", NodeID: "master-01",
	})
	if err != nil {
		t.Fatalf("valid Master internal client identity rejected: %v", err)
	}
	if masterClient.Service != "master" || masterClient.Purpose != pki.PurposeInternalServiceClient || len(masterClient.DNSNames)+len(masterClient.IPAddresses) != 0 {
		t.Fatalf("unexpected Master client identity: %#v", masterClient)
	}
	authResponder, err := setupInternalServiceIdentity(setupPKIServiceIdentityRequest{
		Service: "nats-auth", Purpose: pki.PurposeInternalServiceClient,
		DeploymentID: "deployment-01", NodeID: "master-01",
	})
	if err != nil {
		t.Fatalf("valid NATS auth responder client identity rejected: %v", err)
	}
	if authResponder.Service != "nats-auth" || authResponder.Purpose != pki.PurposeInternalServiceClient ||
		len(authResponder.DNSNames)+len(authResponder.IPAddresses) != 0 {
		t.Fatalf("unexpected NATS auth responder identity: %#v", authResponder)
	}
	natsServer, err := setupInternalServiceIdentity(setupPKIServiceIdentityRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"192.0.2.20"},
	})
	if err != nil {
		t.Fatalf("valid NATS server identity rejected: %v", err)
	}
	if natsServer.Service != "nats" || len(natsServer.DNSNames) != 1 {
		t.Fatalf("unexpected NATS server identity: %#v", natsServer)
	}
	agentServer, err := setupInternalServiceIdentity(setupPKIServiceIdentityRequest{
		Service: "agent", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-01", NodeID: "api",
		DNSNames: []string{"agent.example.test"},
	})
	if err != nil {
		t.Fatalf("valid Agent API server identity rejected by Setup PKI workflow: %v", err)
	}
	if agentServer.Service != "agent" || agentServer.Purpose != pki.PurposeInternalServiceServer ||
		len(agentServer.DNSNames) != 1 || agentServer.DNSNames[0] != "agent.example.test" {
		t.Fatalf("unexpected Agent API server identity: %#v", agentServer)
	}
	cases := []setupPKIServiceIdentityRequest{
		{Service: "nats", Purpose: pki.PurposeInternalServiceClient, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test"}},
		{Service: "sql", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"sql.example.test"}},
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, NodeID: "master-01", DNSNames: []string{"nats.example.test"}},
		{Service: "master", Purpose: pki.PurposeBrowserHTTPS, DNSNames: []string{"console.example.test"}},
	}
	for i, request := range cases {
		if _, err := setupInternalServiceIdentity(request); err == nil {
			t.Errorf("invalid service identity case %d was accepted", i)
		}
	}
}

func TestSetupPKIHelperCommandIncludesInternalServiceOperations(t *testing.T) {
	for _, operation := range []string{"create-service-csr", "issue-service-certificate", "install-service-certificate", "configure-nats"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("internal service helper operation %q rejected: %v", operation, err)
		}
		if command != "sudo -n /opt/euryphos/current/euryphos-pki "+operation {
			t.Fatalf("unexpected command for %q: %q", operation, command)
		}
	}
}


func TestSetupNATSConfigurationIdentityRequiresDedicatedIngressSAN(t *testing.T) {
	valid := setupPKIServiceIdentityRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	identity, err := setupInternalServiceIdentity(valid)
	if err != nil {
		t.Fatalf("valid direct NATS identity rejected: %v", err)
	}
	if _, err := setupNATSActivationIdentity(valid); err != nil {
		t.Fatalf("valid direct NATS ingress identity rejected: %v", err)
	}
	if identity.Service != "nats" || len(identity.DNSNames) != 1 ||
		len(identity.IPAddresses) != 2 || identity.IPAddresses[0] != "127.0.0.1" {
		t.Fatalf("unexpected NATS server identity: %#v", identity)
	}
	invalid := []setupPKIServiceIdentityRequest{
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", IPAddresses: []string{"127.0.0.1", "192.0.2.20"}},
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"192.0.2.20"}},
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"127.0.0.1"}},
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"127.0.0.1", "0.0.0.0"}},
		{Service: "nats", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test", "other.example.test"}, IPAddresses: []string{"127.0.0.1", "192.0.2.20"}},
		{Service: "master", Purpose: pki.PurposeInternalServiceServer, DeploymentID: "deployment-01", NodeID: "master-01", DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"127.0.0.1", "192.0.2.20"}},
	}
	for i, request := range invalid {
		if _, err := setupNATSActivationIdentity(request); err == nil {
			t.Errorf("invalid NATS ingress identity case %d was accepted: %#v", i, request)
		}
	}
}

func TestSetupNATSActivationHelperOperationsAreAllowlisted(t *testing.T) {
	for _, operation := range []string{"configure-nats", "activate-nats", "recover-nats-activation", "activate-master-nats", "inspect-master-nats", "recover-master-nats"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("NATS operation %q rejected: %v", operation, err)
		}
		if command != "sudo -n /opt/euryphos/current/euryphos-pki "+operation {
			t.Fatalf("unexpected command for %q: %q", operation, command)
		}
	}
	if _, err := setupPKIHelperCommand("activate-nats; id", true); err == nil {
		t.Fatal("untrusted NATS helper command suffix was accepted")
	}
}

func TestSetupNATSConfigurationReceiptRequiresCRLScopedControlIdentity(t *testing.T) {
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	receipt := setupNATSConfigurationReceipt{
		Ready: true,
		ConfigPath: "/etc/euryphos/nats/nats.conf",
		Listen: "127.0.0.1:4222",
		Authentication: "mutual_tls_uri_san_mapping",
		WebsocketAuthentication: "mutual_tls_uri_san_mapping",
		WebsocketListen: "192.0.2.20:443",
		WebsocketURL: "wss://nats.example.test",
		WebsocketExposure: "direct_nats_tls",
		BrokerControlIdentity: "spiffe://euryphos/deployment-01/master-01/nats-control",
		BrokerControlPermissions: []string{"$SYS.REQ.SERVER.<current-server-id>.KICK"},
		AllowedSubjects: []string{"euryphos.v1.health.probe"},
	}
	payload, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var decoded setupNATSConfigurationReceipt
	if err := decodeSetupPKIJSON(strings.NewReader(string(payload)), &decoded); err != nil {
		t.Fatalf("decode current NATS config receipt: %v", err)
	}
	if err := decoded.validate(identity, "192.0.2.20:443"); err != nil {
		t.Fatalf("validate current NATS config receipt: %v", err)
	}

	for _, test := range []struct {
		name string
		mutate func(*setupNATSConfigurationReceipt)
	}{
		{
			name: "wrong control identity",
			mutate: func(value *setupNATSConfigurationReceipt) {
				value.BrokerControlIdentity = "spiffe://euryphos/deployment-01/master-01/master"
			},
		},
		{
			name: "wildcard KICK permission",
			mutate: func(value *setupNATSConfigurationReceipt) {
				value.BrokerControlPermissions = []string{"$SYS.REQ.SERVER.*.KICK"}
			},
			},
		{
			name: "additional control permission",
			mutate: func(value *setupNATSConfigurationReceipt) {
				value.BrokerControlPermissions = append(value.BrokerControlPermissions, "_INBOX.>")
			},
			},
		{
			name: "missing control identity",
			mutate: func(value *setupNATSConfigurationReceipt) {
				value.BrokerControlIdentity = ""
			},
			},
		} {
		 t.Run(test.name, func(t *testing.T) {
			 invalid := decoded
			 invalid.BrokerControlPermissions = append([]string(nil), decoded.BrokerControlPermissions...)
			 test.mutate(&invalid)
			 if err := invalid.validate(identity, "192.0.2.20:443"); err == nil {
				 t.Fatal("invalid broker-control receipt was accepted")
			 }
		 })
	}
}

func TestSetupNATSActivationRequestRequiresDedicatedIngressIdentity(t *testing.T) {
	valid := setupPKIServiceIdentityRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	identity, err := setupNATSActivationIdentity(valid)
	if err != nil {
		t.Fatalf("valid direct NATS server identity rejected: %v", err)
	}
	if identity.Service != "nats" || len(identity.DNSNames) != 1 ||
		len(identity.IPAddresses) != 2 {
		t.Fatalf("unexpected NATS server identity: %#v", identity)
	}
	for _, change := range []func(*setupPKIServiceIdentityRequest){
		func(r *setupPKIServiceIdentityRequest) { r.IPAddresses = []string{"127.0.0.1", "127.0.0.2"} },
		func(r *setupPKIServiceIdentityRequest) { r.DNSNames = nil },
		func(r *setupPKIServiceIdentityRequest) { r.IPAddresses = []string{"127.0.0.1", "192.0.2.20", "192.0.2.21"} },
		func(r *setupPKIServiceIdentityRequest) { r.IPAddresses = []string{"127.0.0.1", "192.0.2.20"}; r.DNSNames = []string{"nats.example.test", "other.example.test"} },
	} {
		invalid := valid
		change(&invalid)
		if _, err := setupNATSActivationIdentity(invalid); err == nil {
			t.Errorf("invalid NATS activation identity was accepted: %#v", invalid)
		}
	}
}

func TestNATSActivationFingerprintRequiresExactSHA256Hex(t *testing.T) {
	valid := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	got, err := validateNATSActivationFingerprint(" "+strings.ToUpper(valid)+" ")
	if err != nil {
		t.Fatal(err)
	}
	if got != valid {
		t.Fatalf("normalized fingerprint = %q, want %q", got, valid)
	}
	for _, invalid := range []string{"", "abcd", strings.Repeat("z", 64), strings.Repeat("a", 63)} {
		if _, err := validateNATSActivationFingerprint(invalid); err == nil {
			t.Errorf("invalid fingerprint %q was accepted", invalid)
		}
	}
}

func TestSetupPKIHelperAllowsOnlyNamedCRLOperations(t *testing.T) {
	for _, operation := range []string{"ensure-crl", "inspect-crl", "revoke-certificates", "inspect-pki-inventory", "revoke-identity"} {
		if _, err := setupPKIHelperCommand(operation, true); err != nil {
			t.Fatalf("CRL operation %q rejected: %v", operation, err)
		}
	}
	for _, operation := range []string{"install-crl", "download-crl", "arbitrary-command"} {
		if _, err := setupPKIHelperCommand(operation, true); err == nil {
			t.Fatalf("unapproved operation %q accepted", operation)
		}
	}
}

func TestSetupHandoffNeverSerializesScopedCredentials(t *testing.T) {
	state := setupHandoffState{
		DeploymentID: "deployment-test", MasterNodeID: "master-test",
		AuditToken: "audit-capability-secret",
	}
	payload, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(payload)
	for _, secret := range []string{state.AuditToken} {
		if strings.Contains(serialized, secret) {
			t.Fatalf("Setup handoff JSON leaked an in-memory credential: %s", serialized)
		}
	}
	if !strings.Contains(serialized, "deployment-test") || !strings.Contains(serialized, "master-test") {
		t.Fatalf("public handoff binding metadata was lost: %s", serialized)
	}
}
