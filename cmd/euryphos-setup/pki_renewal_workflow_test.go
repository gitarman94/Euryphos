package main

import (
	"time"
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


func TestSetupRenewalReconcilesActivationAndRollbackStates(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupPKIRenewalJournalStoreAt(configDir)
	if err != nil { t.Fatal(err) }
	record := testSetupRenewalRecord()
	now := record.CreatedAt.Add(2*time.Hour)
	record.State = "staged"
	record.CandidateCertificate = &pki.CertificateMetadata{
		FingerprintSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		SerialNumber: "2",
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(48*time.Hour),
	}
	if err := store.upsert(record); err != nil { t.Fatal(err) }
	if err := store.update(record.OperationID, func(current *setupPKIRenewalRecord) error {
		current.State = "approval_pending"
		current.ApprovalIntentAt = &now
		return nil
	}); err != nil { t.Fatal(err) }
	if err := store.update(record.OperationID, func(current *setupPKIRenewalRecord) error {
		current.State = "approved"
		current.ApprovedAt = &now
		current.ApprovalDigestSHA256 = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
		return nil
	}); err != nil { t.Fatal(err) }
	record, ok := store.get(record.OperationID)
	if !ok { t.Fatal("approved renewal record missing from Setup journal") }

	activation := &pki.PendingLeafActivation{
		Version: 1,
		OperationID: record.OperationID,
		Identity: record.Identity,
		PreviousFingerprintSHA256: record.PreviousFingerprintSHA256,
		CandidateFingerprintSHA256: record.CandidateCertificate.FingerprintSHA256,
		ApprovalDigestSHA256: record.ApprovalDigestSHA256,
		State: "active",
		CreatedAt: now,
		UpdatedAt: now.Add(time.Minute),
		Detail: "Candidate health check verified.",
	}
	candidateMeta := *record.CandidateCertificate
	previousMeta := record.PreviousCertificate
	inspection := setupRenewalInspection{
		OperationID: record.OperationID,
		Identity: record.Identity,
		CreatedAt: record.CreatedAt,
		PreviousFingerprintSHA256: record.PreviousFingerprintSHA256,
		ActiveCertificate: &candidateMeta,
		PreviousCertificate: &previousMeta,
		CandidatePresent: true,
		CandidateCertificate: &candidateMeta,
		Approval: &pki.PendingLeafApproval{
			Version: 1,
			OperationID: record.OperationID,
			Identity: record.Identity,
			PreviousFingerprintSHA256: record.PreviousFingerprintSHA256,
			CandidateFingerprintSHA256: candidateMeta.FingerprintSHA256,
			CandidateSerialNumber: candidateMeta.SerialNumber,
			CandidateNotAfter: candidateMeta.NotAfter,
			ApprovedAt: now,
			ApprovalDigestSHA256: record.ApprovalDigestSHA256,
		},
		Activation: activation,
		State: "activated",
	}
	app := &setupApp{renewalJournal: store}
	if err := app.reconcileLeafRenewalRecord(record.OperationID, inspection); err != nil {
		t.Fatalf("reconcile activated state: %v", err)
	}
	got, ok := store.get(record.OperationID)
	if !ok || got.State != "activated" || got.Activation == nil || got.Activation.State != "active" {
		t.Fatalf("activated state was not persisted: %#v", got)
	}

	activation = &pki.PendingLeafActivation{
		Version: 1,
		OperationID: record.OperationID,
		Identity: record.Identity,
		PreviousFingerprintSHA256: record.PreviousFingerprintSHA256,
		CandidateFingerprintSHA256: candidateMeta.FingerprintSHA256,
		ApprovalDigestSHA256: record.ApprovalDigestSHA256,
		State: "rolled_back",
		CreatedAt: now,
		UpdatedAt: now.Add(2*time.Minute),
		Detail: "Previous identity restored.",
	}
	inspection.ActiveCertificate = &previousMeta
	inspection.Activation = activation
	inspection.State = "activation_rolled_back"
	if err := app.reconcileLeafRenewalRecord(record.OperationID, inspection); err != nil {
		t.Fatalf("reconcile rolled-back state: %v", err)
	}
	got, ok = store.get(record.OperationID)
	if !ok || got.State != "activation_rolled_back" || got.Activation == nil || got.Activation.State != "rolled_back" {
		t.Fatalf("rolled-back state was not persisted: %#v", got)
	}
}
