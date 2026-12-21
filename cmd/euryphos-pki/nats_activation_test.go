package main

import (
	"strings"
	"time"
	"testing"
	"encoding/json"
	"errors"

)

func TestDecodeNATSActivationRequestRequiresIdentityAndFingerprint(t *testing.T) {
	valid := `{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","dns_names":["nats.example.test"],"ip_addresses":["127.0.0.1","192.0.2.20"]},"confirm_fingerprint":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	var request natsActivationRequest
	if err := decodeNATSActivationRequest(strings.NewReader(valid), &request); err != nil {
		t.Fatal(err)
	}
	if request.Identity.Service != "nats" || request.ConfirmFingerprint == "" {
		t.Fatalf("decoded incomplete activation request: %#v", request)
	}
}

func TestDecodeNATSActivationRequestRejectsUnknownAndTrailingFields(t *testing.T) {
	validIdentity := `{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","dns_names":["nats.example.test"],"ip_addresses":["127.0.0.1","192.0.2.20"]}`
	validFingerprint := `"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"`
	cases := []string{
		`{"identity":` + validIdentity + `,"confirm_fingerprint":` + validFingerprint + `,"unexpected":true}`,
		`{"identity":` + validIdentity + `,"confirm_fingerprint":` + validFingerprint + `} {}`,
	}
	for _, payload := range cases {
		var request natsActivationRequest
		if err := decodeNATSActivationRequest(strings.NewReader(payload), &request); err == nil {
			t.Fatalf("unsafe activation request accepted: %s", payload)
		}
	}
	var missing natsActivationRequest
	if err := decodeNATSActivationRequest(strings.NewReader("{}"), &missing); err == nil {
		t.Fatal("activation request without identity/fingerprint was accepted")
	}
}

func TestNATSActivationJournalRequiresDisabledStoppedOrigin(t *testing.T) {
	journal := natsActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
		ServerFingerprint: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		PreviousEnabled: "disabled", PreviousActive: "inactive", CreatedAt: time.Now().UTC(),
	}
	if err := validateNATSActivationJournal(journal); err != nil {
		t.Fatalf("valid activation journal rejected: %v", err)
	}
	journal.PreviousEnabled = "enabled"
	if err := validateNATSActivationJournal(journal); err == nil {
		t.Fatal("journal with an enabled pre-activation state was accepted")
	}
	journal.PreviousEnabled = "disabled"
	journal.ServerFingerprint = "not-a-fingerprint"
	if err := validateNATSActivationJournal(journal); err == nil {
		t.Fatal("journal with malformed certificate fingerprint was accepted")
	}
}

func TestActivationPermitBindsJournalAndContextAndExpires(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	journal := []byte("{\"version\":1,\"transaction\":\"nats\"}")
	context := []byte("EURYPHOS_NATS_ENABLED=true\\n")
	permit, err := encodeActivationPermit(journal, context, now)
	if err != nil { t.Fatal(err) }
	if err := validateActivationPermit(permit, journal, context, now); err != nil { t.Fatalf("valid activation permit rejected: %v",err) }
	if err := validateActivationPermit(permit, []byte("different journal"), context, now); err == nil { t.Fatal("permit for a different durable journal was accepted") }
	if err := validateActivationPermit(permit, journal, []byte("EURYPHOS_NATS_ENABLED=false\\n"), now); !errors.Is(err,errActivationPermitContextMismatch) {
		t.Fatalf("different activation environment did not return the context-mismatch sentinel: %v",err)
	}
	if err := validateActivationPermit(permit, journal, context, now.Add(activationPermitLifetime)); err == nil { t.Fatal("expired activation permit was accepted") }
}

func TestActivationPermitRejectsMalformedAndOverlongLifetime(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	journal := []byte("journal")
	permit, err := encodeActivationPermit(journal, nil, now)
	if err != nil { t.Fatal(err) }
	if err := validateActivationPermit(append(permit, []byte("{}")...), journal, nil, now); err == nil { t.Fatal("trailing permit JSON was accepted") }
	var decoded activationPermit
	if err := json.Unmarshal(permit, &decoded); err != nil { t.Fatal(err) }
	decoded.ExpiresAt = now.Add(10*time.Minute)
	tooLong, err := json.Marshal(decoded)
	if err != nil { t.Fatal(err) }
	if err := validateActivationPermit(tooLong, journal, nil, now); err == nil { t.Fatal("activation permit with an overlong validity window was accepted") }
}
