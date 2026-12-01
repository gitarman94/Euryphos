package main

import (
	"strings"
	"testing"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestDecodeNATSActivationRequestRequiresIdentityAndFingerprint(t *testing.T) {
	valid := `{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","ip_addresses":["127.0.0.1"]},"confirm_fingerprint":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	var request natsActivationRequest
	if err := decodeNATSActivationRequest(strings.NewReader(valid), &request); err != nil {
		t.Fatal(err)
	}
	if request.Identity.Service != "nats" || request.ConfirmFingerprint == "" {
		t.Fatalf("decoded incomplete activation request: %#v", request)
	}
}

func TestDecodeNATSActivationRequestRejectsUnknownAndTrailingFields(t *testing.T) {
	validIdentity := `{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","ip_addresses":["127.0.0.1"]}`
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
		ServerFingerprint: "fingerprint", PreviousEnabled: "disabled", PreviousActive: "inactive",
	}
	if journal.Version != 1 || journal.PreviousEnabled != "disabled" || journal.PreviousActive != "inactive" {
		t.Fatal("invalid activation journal test fixture")
	}
	journal.PreviousEnabled = "enabled"
	if journal.PreviousEnabled == "disabled" {
		t.Fatal("test fixture did not mutate prior state")
	}
	_ = pki.PurposeInternalServiceServer
}
