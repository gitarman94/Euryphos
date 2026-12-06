//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func validAgentMTLSIdentityForTest() pki.Identity {
	return pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "agent",
		DeploymentID: "deployment-01",
		NodeID: "api",
		DNSNames: []string{"agent-api.example.test"},
	}
}

func TestDecodeAgentMTLSActivationRequest(t *testing.T) {
	fingerprint := strings.Repeat("a", 64)
	valid := "{\"identity\":{\"purpose\":\"internal_service_server\",\"service\":\"agent\",\"deployment_id\":\"deployment-01\",\"node_id\":\"api\",\"dns_names\":[\"agent-api.example.test\"]},\"listen_address\":\":8443\",\"confirm_fingerprint\":\"" + fingerprint + "\"}"
	var request agentMTLSActivationRequest
	if err := decodeAgentMTLSActivationRequest(strings.NewReader(valid), &request); err != nil {
		t.Fatal(err)
	}
	if request.Identity.Service != "agent" || request.ListenAddress != ":8443" {
		t.Fatalf("decoded unexpected Agent mTLS activation request: %#v", request)
	}
	cases := []string{
		valid + " {}",
		strings.Replace(valid, "\"confirm_fingerprint\"", "\"unexpected\"", 1),
		"{\"identity\":{},\"confirm_fingerprint\":\"" + fingerprint + "\"}",
		"{}",
	}
	for _, payload := range cases {
		var invalid agentMTLSActivationRequest
		if err := decodeAgentMTLSActivationRequest(strings.NewReader(payload), &invalid); err == nil {
			t.Errorf("invalid activation request accepted: %s", payload)
		}
	}
}

func TestValidateAgentMTLSServerIdentityRequiresExactDNSIdentity(t *testing.T) {
	valid := validAgentMTLSIdentityForTest()
	if err := validateAgentMTLSServerIdentity(valid); err != nil {
		t.Fatalf("valid Agent API server identity rejected: %v", err)
	}
	invalid := valid
	invalid.DNSNames = []string{"agent-api.example.test", "second.example.test"}
	if err := validateAgentMTLSServerIdentity(invalid); err == nil {
		t.Fatal("Agent API identity with multiple DNS SANs was accepted")
	}
	invalid = valid
	invalid.IPAddresses = []string{"192.0.2.10"}
	if err := validateAgentMTLSServerIdentity(invalid); err == nil {
		t.Fatal("Agent API identity with an IP SAN was accepted")
	}
	invalid = valid
	invalid.Service = "nats"
	if err := validateAgentMTLSServerIdentity(invalid); err == nil {
		t.Fatal("non-Agent internal service identity was accepted")
	}
}

func TestValidateAgentMTLSListenAddress(t *testing.T) {
	for _, tc := range []struct {
		name, listen, https, want string
		wantErr bool
	}{
		{name: "default wildcard port", listen: ":8443", https: "0.0.0.0:443", want: ":8443"},
		{name: "IPv4 wildcard", listen: "0.0.0.0:9443", https: "0.0.0.0:443", want: "0.0.0.0:9443"},
		{name: "loopback", listen: "127.0.0.1:8443", https: "0.0.0.0:443", want: "127.0.0.1:8443"},
		{name: "HTTP port prohibited", listen: ":80", https: "0.0.0.0:443", wantErr: true},
		{name: "browser port conflict", listen: ":443", https: "0.0.0.0:443", wantErr: true},
		{name: "DNS bind host prohibited", listen: "agent-api.example.test:8443", https: "0.0.0.0:443", wantErr: true},
		{name: "missing port", listen: "0.0.0.0", https: "0.0.0.0:443", wantErr: true},
		{name: "invalid browser address", listen: ":8443", https: "bad-listener", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateAgentMTLSListenAddress(tc.listen, tc.https)
			if tc.wantErr {
				if err == nil { t.Fatalf("expected error, got %q", got) }
				return
			}
			if err != nil { t.Fatal(err) }
			if got != tc.want { t.Fatalf("listen address = %q, want %q", got, tc.want) }
		})
	}
}

func TestSetAgentMTLSEnvironmentPreservesAndUpdatesSettings(t *testing.T) {
	identity := validAgentMTLSIdentityForTest()
	original := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\nEURYPHOS_NATS_ENABLED=false\n# operator comment\nEURYPHOS_AGENT_MTLS_ENABLED=false\n")
	enabled, err := setAgentMTLSEnvironment(original, identity, ":8443", true)
	if err != nil { t.Fatal(err) }
	for _, required := range []string{
		"EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\n",
		"EURYPHOS_NATS_ENABLED=false\n",
		"# operator comment\n",
		"EURYPHOS_AGENT_MTLS_ENABLED=true\n",
		"EURYPHOS_AGENT_MTLS_LISTEN=:8443\n",
		"EURYPHOS_AGENT_MTLS_SERVER_NAME=agent-api.example.test\n",
		"EURYPHOS_AGENT_MTLS_DEPLOYMENT_ID=deployment-01\n",
		"EURYPHOS_AGENT_MTLS_NODE_ID=api\n",
	} {
		if !bytes.Contains(enabled, []byte(required)) {
			t.Errorf("updated environment is missing %q: %s", required, enabled)
		}
	}
	disabled, err := setAgentMTLSEnvironment(enabled, identity, ":8443", false)
	if err != nil { t.Fatal(err) }
	if !bytes.Contains(disabled, []byte("EURYPHOS_AGENT_MTLS_ENABLED=false\n")) {
		t.Fatalf("disabled environment does not clear activation: %s", disabled)
	}
	if _, count := environmentValueCount(disabled, "EURYPHOS_AGENT_MTLS_LISTEN"); count != 1 {
		t.Fatalf("listener setting count = %d, want 1", count)
	}
}

func TestAgentMTLSEnvironmentRejectsConflictsAndDuplicates(t *testing.T) {
	identity := validAgentMTLSIdentityForTest()
	cases := []string{
		"EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=true\n",
		"EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=false\n",
		"EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_SERVER_NAME=other.example.test\n",
		"EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_NODE_ID=other\n",
	}
	for _, environment := range cases {
		if err := validateAgentMTLSEnvironmentBeforeEnable([]byte(environment), identity, ":8443", identity.DNSNames[0]); err == nil {
			t.Errorf("conflicting Agent mTLS environment was accepted: %q", environment)
		}
	}
	if _, err := setAgentMTLSEnvironment([]byte("EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=false\n"), identity, ":8443", true); err == nil {
		t.Fatal("environment update accepted duplicate setting entries")
	}
}

func TestAgentMTLSActivationJournalRequiresDisabledPriorState(t *testing.T) {
	journal := agentMTLSActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "api",
		ServerName: "agent-api.example.test", ListenAddress: ":8443",
		ServerFingerprint: strings.Repeat("a", 64),
		PreviousEnvironment: []byte("EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=false\n"),
		PreviousUnitFileState: "enabled", PreviousActiveState: "active",
		CreatedAt: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}
	if err := validateAgentMTLSActivationJournal(journal); err != nil {
		t.Fatalf("valid Agent mTLS activation journal rejected: %v", err)
	}
	encoded, err := json.Marshal(journal)
	if err != nil { t.Fatal(err) }
	if _, err := decodeAgentMTLSActivationJournal(encoded); err != nil {
		t.Fatalf("valid journal could not be decoded: %v", err)
	}
	journal.PreviousEnvironment = []byte("EURYPHOS_NATS_ENABLED=false\nEURYPHOS_AGENT_MTLS_ENABLED=true\n")
	if err := validateAgentMTLSActivationJournal(journal); err == nil {
		t.Fatal("journal with an enabled prior Agent mTLS listener was accepted")
	}
}
