package main

import (
	"strings"
	"testing"
	"time"
)

func endpointRetirementAuditTestEvent(phase, outcome string) maintenancePKIAuditEvent {
	event := maintenancePKIAuditEvent{
		OperationID: "0123456789abcdef0123456789abcdef",
		Phase: phase,
		Action: "certificate.revocation",
		TargetHost: "master.example.test",
		HostKeyFingerprint: "SHA256:verified-host-key",
		Slot: "endpoint-device",
		DeviceID: "11111111-1111-4111-8111-111111111111",
		RotationID: "22222222-2222-4222-8222-222222222222",
		SerialNumber: "1234",
		FingerprintSHA256: strings.Repeat("a", 64),
		ReplacementFingerprintSHA256: strings.Repeat("b", 64),
		ReasonCode: 4,
		PriorCRLNumber: "9",
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		Outcome: outcome,
	}
	if outcome == "success" {
		event.ResultCRLNumber = "10"
	}
	event.EventID = maintenancePKIAuditEventID(event.OperationID, phase)
	return event
}

func TestMaintenancePKIAuditValidatesEndpointRetirementBinding(t *testing.T) {
	start := endpointRetirementAuditTestEvent("started", "started")
	if err := validateMaintenancePKIAuditEvent(start); err != nil {
		t.Fatalf("valid endpoint retirement start was rejected: %v", err)
	}
	result := endpointRetirementAuditTestEvent("result", "success")
	if err := validateMaintenancePKIAuditEvent(result); err != nil {
		t.Fatalf("valid endpoint retirement result was rejected: %v", err)
	}
	if !sameMaintenancePKIAuditOperation(start, result) {
		t.Fatal("matching endpoint start and result were not correlated")
	}

	tests := []struct {
		name string
		mutate func(*maintenancePKIAuditEvent)
	}{
		{"missing device", func(e *maintenancePKIAuditEvent) { e.DeviceID = "" }},
		{"bad rotation ID", func(e *maintenancePKIAuditEvent) { e.RotationID = "not-a-uuid" }},
		{"bad replacement fingerprint", func(e *maintenancePKIAuditEvent) { e.ReplacementFingerprintSHA256 = "bad" }},
		{"same old and replacement certificate", func(e *maintenancePKIAuditEvent) { e.ReplacementFingerprintSHA256 = e.FingerprintSHA256 }},
		{"non-endpoint with device metadata", func(e *maintenancePKIAuditEvent) { e.Slot = "nats-server" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			event := endpointRetirementAuditTestEvent("started", "started")
			test.mutate(&event)
			if err := validateMaintenancePKIAuditEvent(event); err == nil {
				t.Fatal("invalid endpoint audit metadata was accepted")
			}
		})
	}

	changed := result
	changed.DeviceID = "33333333-3333-4333-8333-333333333333"
	if sameMaintenancePKIAuditOperation(start, changed) {
		t.Fatal("audit start and result with different device bindings were correlated")
	}
	changed = result
	changed.ReplacementFingerprintSHA256 = strings.Repeat("c", 64)
	if sameMaintenancePKIAuditOperation(start, changed) {
		t.Fatal("audit start and result with different replacement certificates were correlated")
	}
}
