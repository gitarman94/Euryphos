package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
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
		CreatedAt: now.Add(-time.Minute),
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
		{"missing creation time", func(c *setupPKIBootstrapCRLCapability) { c.CreatedAt = time.Time{} }, valid.OperationID, manifest},
		{"expiry before creation", func(c *setupPKIBootstrapCRLCapability) { c.ExpiresAt = c.CreatedAt }, valid.OperationID, manifest},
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

func TestBindSetupPKIBootstrapStartToCapabilityUsesMasterTime(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	target := targetState{
		Host: "master.example.test",
		Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	operationID := "0123456789abcdef0123456789abcdef"
	event := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(operationID, "started"),
		OperationID: operationID,
		Phase: "started",
		Action: "crl.initialization",
		TargetHost: target.Host,
		HostKeyFingerprint: target.Fingerprint,
		PriorCRLNumber: "0",
		OccurredAt: now.Add(-10 * time.Minute).Format(time.RFC3339Nano),
		Outcome: "started",
	}
	capability := setupPKIBootstrapCRLCapability{
		Status: "issued",
		Token: strings.Repeat("a", 64),
		OperationID: operationID,
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		CreatedAt: now,
		ExpiresAt: now.Add(8 * time.Hour),
	}
	bound, err := bindSetupPKIBootstrapStartToCapability(event, capability, target)
	if err != nil {
		t.Fatalf("valid capability start event rejected: %v", err)
	}
	if bound.OccurredAt != capability.CreatedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("start timestamp=%q want Master time %q", bound.OccurredAt, capability.CreatedAt.UTC().Format(time.RFC3339Nano))
	}
	if bound.EventID != event.EventID || bound.OperationID != event.OperationID ||
		bound.TargetHost != event.TargetHost || bound.HostKeyFingerprint != event.HostKeyFingerprint {
		t.Fatal("binding Master time changed the event identity or verified SSH binding")
	}
}

func TestBindSetupPKIBootstrapStartRejectsMismatchedCapability(t *testing.T) {
	now := time.Now().UTC()
	target := targetState{
		Host: "master.example.test",
		Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	operationID := "0123456789abcdef0123456789abcdef"
	event := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(operationID, "started"),
		OperationID: operationID,
		Phase: "started",
		Action: "crl.initialization",
		TargetHost: target.Host,
		HostKeyFingerprint: target.Fingerprint,
		PriorCRLNumber: "0",
		OccurredAt: now.Format(time.RFC3339Nano),
		Outcome: "started",
	}
	capability := setupPKIBootstrapCRLCapability{
		Status: "issued",
		Token: strings.Repeat("a", 64),
		OperationID: strings.Repeat("b", 32),
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	}
	if _, err := bindSetupPKIBootstrapStartToCapability(event, capability, target); err == nil {
		t.Fatal("start event bound to a different operation was accepted")
	}
}

func TestIsSafeInitialSetupAPIErrorCode(t *testing.T) {
	for _, value := range []string{
		"initial_setup_pki_audit_unavailable",
		"initial_setup_pki_target_does_not_match_master_manifest",
		"HTTP404",
		"bad-host",
	} {
		if !isSafeInitialSetupAPIErrorCode(value) {
			t.Errorf("safe API error code %q was rejected", value)
		}
	}
	for _, value := range []string{
		"",
		"not safe",
		"line\\nbreak",
		"<script>",
		"../path",
		strings.Repeat("a", 97),
	} {
		if isSafeInitialSetupAPIErrorCode(value) {
			t.Errorf("unsafe API error code %q was accepted", value)
		}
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
		manifest, false)
	if err == nil {
		t.Fatal("bootstrap capability request accepted without a verified SSH client")
	}
}

func TestValidateSetupPKIBootstrapProofBindsVerifiedSSHOperationAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	operationID := "0123456789abcdef0123456789abcdef"
	target := targetState{Host: "master.example.test", Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	valid := setupPKIBootstrapProof{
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
		mutate func(*setupPKIBootstrapProof)
	}{
		{"wrong status", func(p *setupPKIBootstrapProof) { p.Status = "issued" }},
		{"wrong token shape", func(p *setupPKIBootstrapProof) { p.Token = "short" }},
		{"wrong operation", func(p *setupPKIBootstrapProof) { p.OperationID = strings.Repeat("b", 32) }},
		{"wrong host", func(p *setupPKIBootstrapProof) { p.TargetHost = "other.example.test" }},
		{"wrong fingerprint", func(p *setupPKIBootstrapProof) { p.HostKeyFingerprint = "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" }},
		{"expired", func(p *setupPKIBootstrapProof) { p.ExpiresAt = now }},
		{"excessive lifetime", func(p *setupPKIBootstrapProof) { p.ExpiresAt = now.Add(4*time.Minute) }},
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

func TestParseInitialSetupCapabilityResponse(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		body := []byte(`{"status":"issued"}`)
		response := append(append([]byte(nil), body...), []byte("EURYPHOS_HTTP_STATUS:201")...)
		got, err := parseInitialSetupCapabilityResponse(response)
		if err != nil {
			t.Fatalf("successful response rejected: %v", err)
		}
		if string(got) != string(body) {
			t.Fatalf("response body=%q want=%q", got, body)
		}
	})

	t.Run("safe Master error identifier", func(t *testing.T) {
		body := []byte(`{"error":"initial_setup_pki_audit_operation_requires_reconciliation"}`)
		response := append(append([]byte(nil), body...), []byte("EURYPHOS_HTTP_STATUS:409")...)
		_, err := parseInitialSetupCapabilityResponse(response)
		if err == nil || !strings.Contains(err.Error(), "HTTP 409") ||
			!strings.Contains(err.Error(), "initial_setup_pki_audit_operation_requires_reconciliation") {
			t.Fatalf("expected bounded Master error identifier, got %v", err)
		}
		if strings.Contains(err.Error(), string(body)) || strings.Contains(err.Error(), "proof_token") {
			t.Fatalf("Master response body leaked into diagnostic: %v", err)
		}
	})

	t.Run("untrusted body is not surfaced", func(t *testing.T) {
		body := []byte(`{"error":"invalid code","proof_token":"do-not-log-this"}`)
		response := append(append([]byte(nil), body...), []byte("EURYPHOS_HTTP_STATUS:409")...)
		_, err := parseInitialSetupCapabilityResponse(response)
		if err == nil || !strings.Contains(err.Error(), "HTTP 409") {
			t.Fatalf("expected generic HTTP rejection, got %v", err)
		}
		if strings.Contains(err.Error(), "do-not-log-this") || strings.Contains(err.Error(), string(body)) {
			t.Fatalf("untrusted Master response body leaked into diagnostic: %v", err)
		}
	})

	t.Run("missing or malformed status", func(t *testing.T) {
		for _, response := range [][]byte{
			[]byte(`{"status":"issued"}`),
			[]byte("bodyEURYPHOS_HTTP_STATUS:not-a-status"),
			[]byte("bodyEURYPHOS_HTTP_STATUS:99"),
		} {
			if _, err := parseInitialSetupCapabilityResponse(response); err == nil {
				t.Fatalf("malformed response %q was accepted", response)
			}
		}
	})
}

func TestDecodeSetupPKIBootstrapCapabilityAcceptsExplicitDuplicateField(t *testing.T) {
	now := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)
	operationID := "0123456789abcdef0123456789abcdef"
	manifest := setupDeploymentManifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test",
		MasterNodeID: "master-test",
		Nodes: []setupDeploymentNode{{ID: "master-test", Hostname: "master.example.test"}},
	}
	for _, duplicate := range []bool{false, true} {
		t.Run(fmt.Sprintf("duplicate_%t", duplicate), func(t *testing.T) {
			payload, err := json.Marshal(map[string]any{
				"status": "issued",
				"token": strings.Repeat("a", 64),
				"operation_id": operationID,
				"deployment_id": manifest.DeploymentID,
				"master_node_id": manifest.MasterNodeID,
				"created_at": now.Format(time.RFC3339Nano),
				"expires_at": now.Add(2*time.Minute).Format(time.RFC3339Nano),
				"duplicate": duplicate,
			})
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(strings.NewReader(string(payload)))
			decoder.DisallowUnknownFields()
			var capability setupPKIBootstrapCRLCapability
			if err := decoder.Decode(&capability); err != nil {
				t.Fatalf("Master capability response rejected: %v", err)
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				t.Fatalf("Master capability response trailing data: %v", err)
			}
			if capability.Duplicate != duplicate {
				t.Fatalf("duplicate=%t want=%t", capability.Duplicate, duplicate)
			}
			if err := validateSetupPKIBootstrapCRLCapability(capability, operationID, manifest, now); err != nil {
				t.Fatalf("valid Master capability rejected: %v", err)
			}
		})
	}
}
