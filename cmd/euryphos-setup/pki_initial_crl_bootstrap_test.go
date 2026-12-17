package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func validSetupPKIBootstrapCRLCapability(now time.Time) (setupPKIBootstrapCRLCapability, setupDeploymentManifest) {
	manifest := setupDeploymentManifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		Nodes: []setupDeploymentNode{{ID: "master-test", Hostname: "master.example.test"}},
	}
	capability := setupPKIBootstrapCRLCapability{
		Status: "issued",
		Token: strings.Repeat("a", 64),
		OperationID: "0123456789abcdef0123456789abcdef",
		DeploymentID: manifest.DeploymentID,
		MasterNodeID: manifest.MasterNodeID,
		ExpiresAt: now.Add(time.Hour),
	}
	return capability, manifest
}

func TestValidateSetupPKIBootstrapCRLCapabilityBindsOperationDeploymentAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)
	valid, manifest := validSetupPKIBootstrapCRLCapability(now)
	if err := validateSetupPKIBootstrapCRLCapability(valid, valid.OperationID, manifest, now); err != nil {
		t.Fatalf("valid scoped capability rejected: %v", err)
	}

	cases := []struct {
		name string
		mutate func(*setupPKIBootstrapCRLCapability)
		operationID string
		manifest setupDeploymentManifest
	}{
		{"wrong token shape", func(c *setupPKIBootstrapCRLCapability) { c.Token = "short" }, valid.OperationID, manifest},
		{"wrong status", func(c *setupPKIBootstrapCRLCapability) { c.Status = "accepted" }, valid.OperationID, manifest},
		{"wrong operation", func(c *setupPKIBootstrapCRLCapability) { c.OperationID = strings.Repeat("b", 32) }, valid.OperationID, manifest},
		{"wrong deployment", func(c *setupPKIBootstrapCRLCapability) { c.DeploymentID = "other-deployment" }, valid.OperationID, manifest},
		{"wrong Master node", func(c *setupPKIBootstrapCRLCapability) { c.MasterNodeID = "other-master" }, valid.OperationID, manifest},
		{"expired", func(c *setupPKIBootstrapCRLCapability) { c.ExpiresAt = now }, valid.OperationID, manifest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := valid
			tc.mutate(&candidate)
			if err := validateSetupPKIBootstrapCRLCapability(candidate, tc.operationID, tc.manifest, now); err == nil {
				t.Fatal("mismatched capability was accepted")
			}
		})
	}
}

func TestSetupPKIBootstrapAuditStateNeverSerializesBearerToken(t *testing.T) {
	state := setupPKIBootstrapCRLAuditState{
		Token: strings.Repeat("s", 64),
		OperationID: "0123456789abcdef0123456789abcdef",
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		TargetHost: "master.example.test",
		HostKey: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpiresAt: time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC),
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), state.Token) || strings.Contains(string(encoded), "Token") || strings.Contains(string(encoded), "token") {
		t.Fatal("initial-CRL bearer capability leaked through JSON serialization")
	}
}

func TestRequestInitialSetupPKICRLBootstrapCapabilityRequiresVerifiedSSH(t *testing.T) {
	manifest := setupDeploymentManifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		Nodes: []setupDeploymentNode{{ID: "master-test", Hostname: "master.example.test"}},
	}
	_, err := requestInitialSetupPKICRLBootstrapCapability(nil, false,
		"0123456789abcdef0123456789abcdef",
		targetState{Host: "master.example.test", Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		manifest)
	if err == nil {
		t.Fatal("bootstrap capability request accepted without a verified SSH client")
	}
}

func TestValidateSetupPKIBootstrapProofBindsVerifiedSSHOperationAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	operationID := "0123456789abcdef0123456789abcdef"
	target := targetState{Host: "master.example.test", Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	valid := pki.SetupBootstrapProof{
		Status: "authorized",
		OperationID: operationID,
		TargetHost: target.Host,
		HostKeyFingerprint: target.Fingerprint,
		Token: strings.Repeat("a", 64),
		ExpiresAt: now.Add(2*time.Minute),
	}
	if err := validateSetupPKIBootstrapProof(valid, operationID, target, now); err != nil {
		t.Fatalf("valid root-helper proof rejected: %v", err)
	}
	cases := []struct {
		name string
		mutate func(*pki.SetupBootstrapProof)
	}{
		{"wrong status", func(p *pki.SetupBootstrapProof) { p.Status = "issued" }},
		{"wrong token shape", func(p *pki.SetupBootstrapProof) { p.Token = "short" }},
		{"wrong operation", func(p *pki.SetupBootstrapProof) { p.OperationID = strings.Repeat("b", 32) }},
		{"wrong host", func(p *pki.SetupBootstrapProof) { p.TargetHost = "other.example.test" }},
		{"wrong fingerprint", func(p *pki.SetupBootstrapProof) { p.HostKeyFingerprint = "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" }},
		{"expired", func(p *pki.SetupBootstrapProof) { p.ExpiresAt = now }},
		{"excessive lifetime", func(p *pki.SetupBootstrapProof) { p.ExpiresAt = now.Add(4*time.Minute) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := valid
			tc.mutate(&candidate)
			if err := validateSetupPKIBootstrapProof(candidate, operationID, target, now); err == nil {
				t.Fatal("invalid privileged proof was accepted")
			}
		})
	}
}
