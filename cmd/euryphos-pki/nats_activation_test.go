package main

import (
	"strings"
	"time"
	"testing"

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
