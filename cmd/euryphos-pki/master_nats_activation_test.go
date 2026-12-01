//go:build linux

package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestMasterNATSSettingDefaultsDisabledAndRejectsDuplicates(t *testing.T) {
	for _, input := range [][]byte{
		[]byte("EURYPHOS_LISTEN=127.0.0.1:80\n"),
		[]byte("EURYPHOS_NATS_ENABLED=false\n"),
		[]byte("EURYPHOS_NATS_ENABLED=0\n"),
		[]byte("EURYPHOS_NATS_ENABLED=no\n"),
	} {
		got, err := masterNATSSetting(input)
		if err != nil || got != "false" { t.Fatalf("masterNATSSetting(%q) = %q, %v", input, got, err) }
	}
	if _, err := masterNATSSetting([]byte("EURYPHOS_NATS_ENABLED=false\nEURYPHOS_NATS_ENABLED=true\n")); err == nil {
		t.Fatal("duplicate Master NATS environment entries were accepted")
	}
	if _, err := masterNATSSetting([]byte("EURYPHOS_NATS_ENABLED=maybe\n")); err == nil {
		t.Fatal("invalid Master NATS setting was accepted")
	}
}

func TestSetMasterNATSSettingPreservesUnrelatedEnvironment(t *testing.T) {
	original := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\nEURYPHOS_NATS_ENABLED=false\n# keep this comment\n")
	enabled, err := setMasterNATSSetting(original, "true")
	if err != nil { t.Fatal(err) }
	if !bytes.Contains(enabled, []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\n")) ||
		!bytes.Contains(enabled, []byte("# keep this comment\n")) ||
		!bytes.Contains(enabled, []byte("EURYPHOS_NATS_ENABLED=true\n")) {
		t.Fatalf("unrelated environment content was not preserved: %q", enabled)
	}
	disabled, err := setMasterNATSSetting(enabled, "false")
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(disabled, original) { t.Fatalf("disable did not restore original bytes: got %q want %q", disabled, original) }
	withoutSetting := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db")
	appended, err := setMasterNATSSetting(withoutSetting, "true")
	if err != nil { t.Fatal(err) }
	if !strings.HasSuffix(string(appended), "\nEURYPHOS_NATS_ENABLED=true\n") { t.Fatalf("setting was not appended safely: %q", appended) }
}

func TestMasterNATSActivationFingerprintRequiresExactMatch(t *testing.T) {
	valid := strings.Repeat("a", 64)
	if !validMasterNATSFingerprint(" "+strings.ToUpper(valid)+" ", valid) { t.Fatal("matching normalized fingerprint rejected") }
	for _, invalid := range []string{"", strings.Repeat("b", 64), strings.Repeat("z", 64), strings.Repeat("a", 63)} {
		if validMasterNATSFingerprint(invalid, valid) { t.Fatalf("invalid fingerprint accepted: %q", invalid) }
	}
}

func TestMasterNATSJournalValidationRejectsChangedPriorState(t *testing.T) {
	journal := masterNATSActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
		ServerFingerprint: strings.Repeat("a", 64), ClientFingerprint: strings.Repeat("b", 64),
		PreviousEnvironment: []byte("EURYPHOS_NATS_ENABLED=false\n"),
		PreviousUnitFileState: "enabled", PreviousActiveState: "active", CreatedAt: time.Now().UTC(),
	}
	if err := validateMasterNATSActivationJournal(journal); err != nil {
		t.Fatalf("valid journal rejected: %v", err)
	}
	cases := []masterNATSActivationJournal{
		func() masterNATSActivationJournal { j:=journal; j.PreviousEnvironment=[]byte("EURYPHOS_NATS_ENABLED=true\n"); return j }(),
		func() masterNATSActivationJournal { j:=journal; j.PreviousUnitFileState="masked"; return j }(),
		func() masterNATSActivationJournal { j:=journal; j.PreviousActiveState="inactive"; return j }(),
		func() masterNATSActivationJournal { j:=journal; j.ServerFingerprint="not-a-fingerprint"; return j }(),
		func() masterNATSActivationJournal { j:=journal; j.ClientFingerprint=""; return j }(),
	}
	for i, invalid := range cases {
		if err:=validateMasterNATSActivationJournal(invalid); err==nil {
			t.Errorf("invalid journal case %d was accepted",i)
		}
	}
}

func TestDecodeMasterNATSActivationRequestRequiresBothFingerprints(t *testing.T) {
	valid := `{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","ip_addresses":["127.0.0.1"]},"confirm_fingerprint":"`+strings.Repeat("a",64)+`","confirm_client_fingerprint":"`+strings.Repeat("b",64)+`"}`
	var request masterNATSActivationRequest
	if err:=decodeMasterNATSActivationRequest(strings.NewReader(valid),&request);err!=nil {t.Fatal(err)}
	for _,payload:=range []string{
		`{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","ip_addresses":["127.0.0.1"]},"confirm_fingerprint":"`+strings.Repeat("a",64)+`"}`,
		valid+` {}`,
		strings.Replace(valid,"confirm_client_fingerprint","unexpected",1),
	} {
		var invalid masterNATSActivationRequest
		if err:=decodeMasterNATSActivationRequest(strings.NewReader(payload),&invalid);err==nil {t.Errorf("invalid activation request accepted: %s",payload)}
	}
}
