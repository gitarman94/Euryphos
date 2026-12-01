package main

import (
	"strings"
	"testing"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestSetupRenewalIdentityAllowsOnlyProvisionedLeafRoles(t *testing.T) {
	valid := []pki.Identity{
		{Purpose: pki.PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}},
		{Purpose: pki.PurposeInternalServiceClient, Service: "master", DeploymentID: "deployment-01", NodeID: "master-01"},
		{Purpose: pki.PurposeInternalServiceServer, Service: "nats", DeploymentID: "deployment-01", NodeID: "nats-01", DNSNames: []string{"nats.example.test"}},
	}
	for _, identity := range valid {
		if err := setupRenewalIdentity(identity); err != nil {
			t.Errorf("valid identity rejected: %#v: %v", identity, err)
		}
	}
	invalid := []pki.Identity{
		{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: "device-01"},
		{Purpose: pki.PurposeInternalServiceServer, Service: "other", DeploymentID: "deployment-01", NodeID: "node-01", DNSNames: []string{"other.example.test"}},
		{Purpose: pki.PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"*.example.test"}},
	}
	for _, identity := range invalid {
		if err := setupRenewalIdentity(identity); err == nil {
			t.Errorf("unsupported or invalid renewal identity accepted: %#v", identity)
		}
	}
}

func TestSetupPKIHelperAllowsOnlyStagedRenewalOperations(t *testing.T) {
	for _, operation := range []string{"create-renewal-csr", "issue-renewal-certificate", "stage-renewal-certificate", "inspect-renewal", "approve-renewal", "activate-renewal"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("renewal operation %q rejected: %v", operation, err)
		}
		if !strings.HasPrefix(command, "sudo -n /opt/euryphos/current/euryphos-pki ") {
			t.Fatalf("unexpected helper command: %q", command)
		}
	}
}

func TestSetupPKIRenewalTargetRequiresExactSSHIdentity(t *testing.T) {
	record := setupOperationTarget{
		Host: "master.example.test", Port: 22, Username: "root",
		Fingerprint: "SHA256:trusted-host-key",
	}
	state := targetState{
		Host: "master.example.test", Port: 22, Username: "root",
		Fingerprint: "SHA256:trusted-host-key",
	}
	if !setupPKIRenewalTargetMatches(record, state) {
		t.Fatal("same verified SSH target rejected")
	}
	tests := []struct {
		name string
		mutate func(*targetState)
	}{
		{name: "host", mutate: func(s *targetState) { s.Host = "other.example.test" }},
		{name: "port", mutate: func(s *targetState) { s.Port = 2222 }},
		{name: "user", mutate: func(s *targetState) { s.Username = "admin" }},
		{name: "host key", mutate: func(s *targetState) { s.Fingerprint = "SHA256:different-key" }},
		{name: "missing fingerprint", mutate: func(s *targetState) { s.Fingerprint = "" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed := state
			test.mutate(&changed)
			if setupPKIRenewalTargetMatches(record, changed) {
				t.Fatal("mismatched SSH target was accepted")
			}
		})
	}
}
