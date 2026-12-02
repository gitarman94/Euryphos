package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSetupPKIAuditEventIdentityIsStableAndPhaseBound(t *testing.T) {
	operationID := "0123456789abcdef0123456789abcdef"
	started := setupPKIAuditEventID(operationID, "started")
	result := setupPKIAuditEventID(operationID, "result")
	if len(started) != 32 || started == result {
		t.Fatalf("unexpected event IDs: start=%q result=%q", started, result)
	}
	if setupPKIAuditEventID(operationID, "started") != started {
		t.Fatal("same operation phase did not produce a stable idempotency key")
	}
}

func TestSetupPKIRevocationAuditEventBindsTheReviewedTargetAndCertificate(t *testing.T) {
	now := time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	record := validTestPKIRevocationRecord(now)
	record.Target.Host = "master.example.test"
	record.Target.Fingerprint = "SHA256:verified-host-key"
	record.State = "completed"
	record.ResultCRLNumber = "8"
	event := setupPKIRevocationAuditEvent(record, "result", "success", now)
	if event.Action != "certificate.revocation" || event.OperationID != record.OperationID ||
		event.Slot != record.Slot || event.SerialNumber != record.SerialNumber ||
		event.FingerprintSHA256 != record.FingerprintSHA256 ||
		event.PriorCRLNumber != record.ExpectedCRLNumber || event.ResultCRLNumber != "8" ||
		event.TargetHost != record.Target.Host || event.HostKeyFingerprint != record.Target.Fingerprint {
		t.Fatalf("revocation audit event lost its operation binding: %+v", event)
	}
	encoded, err := json.Marshal(event)
	if err != nil { t.Fatal(err) }
	for _, forbidden := range []string{"private_key", "password", "ssh_output", "pem_bytes", "approval_phrase"} {
		if strings.Contains(string(encoded), forbidden) { t.Fatalf("sensitive field %q appeared in event", forbidden) }
	}
}

func TestSetupPKICRLAuditEventContainsNoCertificateOrSecretFields(t *testing.T) {
	now := time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	event, err := setupPKICRLAuditEvent(
		"0123456789abcdef0123456789abcdef", "started", "crl.initialization",
		"master.example.test", "SHA256:verified-host-key", "0", "", "started", now,
	)
	if err != nil { t.Fatal(err) }
	if event.EventID != setupPKIAuditEventID(event.OperationID, "started") ||
		event.PriorCRLNumber != "0" || event.Slot != "" || event.SerialNumber != "" || event.FingerprintSHA256 != "" {
		t.Fatalf("unexpected CRL audit payload: %+v", event)
	}
	encoded, err := json.Marshal(event)
	if err != nil { t.Fatal(err) }
	for _, forbidden := range []string{"private_key", "serial_number", "fingerprint_sha256", "pem_bytes", "password", "audit_token"} {
		if strings.Contains(string(encoded), forbidden) { t.Fatalf("unexpected CRL audit field %q", forbidden) }
	}
}

func TestSetupHandoffAuditCapabilityIsNeverIncludedInStatusJSON(t *testing.T) {
	state := setupHandoffState{
		DeploymentID: "deployment-test", MasterNodeID: "master-test",
		AuditToken: strings.Repeat("a", 64), AuditExpiresAt: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC),
	}
	encoded, err := json.Marshal(state)
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(encoded), state.AuditToken) || strings.Contains(string(encoded), "audit_token") {
		t.Fatal("scoped Maintenance audit capability leaked through Setup status serialization")
	}
	if !strings.Contains(string(encoded), "audit_expires_at") {
		t.Fatal("Setup status should expose the non-secret audit capability expiration")
	}
}
