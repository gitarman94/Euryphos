package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

// newSetupPKIAuditOperationID generates a unique identifier for a Setup PKI audit operation.
func newSetupPKIAuditOperationID() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return hex.EncodeToString(id), nil
}

// setupPKIRevocationAuditEvent builds an audit event for a PKI identity revocation.
func setupPKIRevocationAuditEvent(record setupPKIRevocationRecord, phase, outcome string, occurredAt time.Time) setupPKIAuditEvent {
	event := setupPKIAuditEvent{
		OperationID: record.OperationID, Phase: phase, Action: "certificate.revocation",
		TargetHost: record.Target.Host, HostKeyFingerprint: record.Target.Fingerprint,
		Slot: record.Slot, SerialNumber: record.SerialNumber, FingerprintSHA256: record.FingerprintSHA256,
		ReasonCode: record.ReasonCode, PriorCRLNumber: record.ExpectedCRLNumber,
		OccurredAt: occurredAt.UTC().Format(time.RFC3339Nano), Outcome: outcome,
	}
	if record.Slot == "endpoint-device" {
		event.DeviceID = record.DeviceID
		event.RotationID = record.RotationID
		event.ReplacementFingerprintSHA256 = record.ReplacementFingerprint
	}
	if outcome == "success" {
		event.ResultCRLNumber = record.ResultCRLNumber
	}
	event.EventID = setupPKIAuditEventID(record.OperationID, phase)
	return event
}

// setupPKICRLAuditEvent builds an audit event for a PKI CRL operation.
func setupPKICRLAuditEvent(operationID, phase, action, targetHost, hostKey, priorNumber, resultNumber, outcome string, occurredAt time.Time) (setupPKIAuditEvent, error) {
	if operationID == "" || targetHost == "" || hostKey == "" || priorNumber == "" {
		return setupPKIAuditEvent{}, errors.New("CRL audit event is missing its operation or target binding")
	}
	event := setupPKIAuditEvent{
		OperationID: operationID, Phase: phase, Action: action,
		TargetHost: targetHost, HostKeyFingerprint: hostKey,
		PriorCRLNumber: priorNumber, ResultCRLNumber: resultNumber,
		OccurredAt: occurredAt.UTC().Format(time.RFC3339Nano), Outcome: outcome,
	}
	event.EventID = setupPKIAuditEventID(operationID, phase)
	return event, nil
}
