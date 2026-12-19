//go:build linux

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

func TestMasterNATSPathOwnedByRootUsesUnixLstat(t *testing.T) {
	paths := []string{"/etc/os-release"}
	tempPath := t.TempDir() + "/fixture"
	if err := os.WriteFile(tempPath, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	paths = append(paths, tempPath)

	checkedRootOwnedPath := false
	for _, path := range paths {
		var stat unix.Stat_t
		if err := unix.Lstat(path, &stat); err != nil {
			if path == "/etc/os-release" {
				t.Skipf("standard root-owned Linux file unavailable: %v", err)
			}
			t.Fatal(err)
		}
		want := stat.Uid == 0 && stat.Gid == 0
		if want {
			checkedRootOwnedPath = true
		}
		if got := masterNATSPathOwnedByRoot(path); got != want {
			t.Errorf("masterNATSPathOwnedByRoot(%q) = %t, want %t (uid=%d gid=%d)", path, got, want, stat.Uid, stat.Gid)
		}
	}
	if !checkedRootOwnedPath {
		t.Skip("test environment has no accessible root-owned path")
	}
}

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
	valid := `{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","dns_names":["nats.example.test"],"ip_addresses":["127.0.0.1","192.0.2.20"]},"confirm_fingerprint":"`+strings.Repeat("a",64)+`","confirm_client_fingerprint":"`+strings.Repeat("b",64)+`"}`
	var request masterNATSActivationRequest
	if err:=decodeMasterNATSActivationRequest(strings.NewReader(valid),&request);err!=nil {t.Fatal(err)}
	for _,payload:=range []string{
		`{"identity":{"purpose":"internal_service_server","service":"nats","deployment_id":"deployment-01","node_id":"master-01","dns_names":["nats.example.test"],"ip_addresses":["127.0.0.1","192.0.2.20"]},"confirm_fingerprint":"`+strings.Repeat("a",64)+`"}`,
		valid+` {}`,
		strings.Replace(valid,"confirm_client_fingerprint","unexpected",1),
	} {
		var invalid masterNATSActivationRequest
		if err:=decodeMasterNATSActivationRequest(strings.NewReader(payload),&invalid);err==nil {t.Errorf("invalid activation request accepted: %s",payload)}
	}
}

func TestMasterNATSHTTPSHealthTargetUsesProtectedHTTPSIdentityAndLocalDial(t *testing.T) {
	cases := []struct {
		name string
		env []byte
		wantURL string
		wantDial string
		wantName string
		bad bool
	}{
		{name:"configured DNS identity", env:[]byte("EURYPHOS_HTTPS_LISTEN=192.0.2.20:18443\nEURYPHOS_HTTPS_SERVER_NAME=master.example.test\n"), wantURL:"https://master.example.test:18443/api/health", wantDial:"192.0.2.20:18443", wantName:"master.example.test"},
		{name:"IP SAN identity", env:[]byte("EURYPHOS_HTTPS_LISTEN=192.0.2.20:443\nEURYPHOS_HTTPS_SERVER_NAME=192.0.2.20\n"), wantURL:"https://192.0.2.20:443/api/health", wantDial:"192.0.2.20:443", wantName:"192.0.2.20"},
		{name:"invalid listener", env:[]byte("EURYPHOS_HTTPS_LISTEN=not-a-listener\nEURYPHOS_HTTPS_SERVER_NAME=master.example.test\n"), bad:true},
		{name:"wildcard listener", env:[]byte("EURYPHOS_HTTPS_LISTEN=0.0.0.0:18443\nEURYPHOS_HTTPS_SERVER_NAME=master.example.test\n"), bad:true},
		{name:"HTTP port prohibited", env:[]byte("EURYPHOS_HTTPS_LISTEN=192.0.2.20:80\nEURYPHOS_HTTPS_SERVER_NAME=master.example.test\n"), bad:true},
		{name:"missing server identity", env:[]byte("EURYPHOS_HTTPS_LISTEN=192.0.2.20:18443\n"), bad:true},
		{name:"duplicate listener", env:[]byte("EURYPHOS_HTTPS_LISTEN=192.0.2.20:18443\nEURYPHOS_HTTPS_LISTEN=192.0.2.21:18443\nEURYPHOS_HTTPS_SERVER_NAME=master.example.test\n"), bad:true},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			got,err:=masterNATSHTTPSHealthTarget(tc.env)
			if tc.bad { if err==nil {t.Fatalf("invalid HTTPS health target was accepted: %#v",got)}; return }
			if err!=nil {t.Fatal(err)}
			if got.URL!=tc.wantURL || got.DialAddress!=tc.wantDial || got.ServerName!=tc.wantName {
				t.Fatalf("HTTPS health target=%#v; want URL=%q DialAddress=%q ServerName=%q",got,tc.wantURL,tc.wantDial,tc.wantName)
			}
		})
	}
}

func TestMasterNATSHTTPSHealthTLSConfigValidatesSelfSignedAndCAIssuedIdentities(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	identity := pki.Identity{
		Purpose:pki.PurposeBrowserHTTPS,
		Service:"master",
		DNSNames:[]string{"master.example.test"},
	}
	for _, mode := range []string{"self-signed", "ca-issued"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			if err := os.Chmod(parent, 0700); err != nil { t.Fatal(err) }
			rootPath := parent + "/pki"
			store, err := pki.NewProtectedStore(rootPath, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
			if err != nil { t.Fatal(err) }
			var certificateChain, privateKey []byte
			if mode == "self-signed" {
				material, err := pki.GenerateSelfSignedBrowserCertificate(identity, now)
				if err != nil { t.Fatal(err) }
				privateKey = material.PrivateKeyPEM
				certificateChain = material.CertificatePEM
			} else {
				root, err := pki.GenerateRootCA(now)
				if err != nil { t.Fatal(err) }
				defer zero(root.PrivateKeyPEM)
				intermediate, err := pki.GenerateIntermediateCSR()
				if err != nil { t.Fatal(err) }
				defer zero(intermediate.PrivateKeyPEM)
				intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediate.CSRPEM, now)
				if err != nil { t.Fatal(err) }
				if err := store.StoreIntermediateKey(intermediate.PrivateKeyPEM); err != nil { t.Fatal(err) }
				caChain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
				if err := store.StoreCAChain(caChain, intermediate.PrivateKeyPEM, now); err != nil { t.Fatal(err) }
				if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil { t.Fatal(err) }
				request, err := pki.GenerateServiceCSR(identity)
				if err != nil { t.Fatal(err) }
				privateKey = request.PrivateKeyPEM
				leaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediate.PrivateKeyPEM, request.CSRPEM, identity, now)
				if err != nil { t.Fatal(err) }
				certificateChain = append(append([]byte(nil), leaf...), intermediateCertificate...)
			}
			defer zero(privateKey)
			if err := store.StoreMasterKey(privateKey); err != nil { t.Fatal(err) }
			if err := store.StoreMasterCertificate(certificateChain); err != nil { t.Fatal(err) }

			config, fingerprint, err := masterNATSHTTPSHealthTLSConfig(store, "master.example.test", now)
			if err != nil { t.Fatalf("build pinned Master HTTPS health TLS config: %v", err) }
			if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 ||
				len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 ||
				config.ServerName != "master.example.test" || config.RootCAs == nil {
				t.Fatalf("unexpected HTTPS health TLS profile: %#v", config)
			}
			pair, err := tls.X509KeyPair(certificateChain, privateKey)
			if err != nil { t.Fatal(err) }
			leaf, err := x509.ParseCertificate(pair.Certificate[0])
			if err != nil { t.Fatal(err) }
			sum := sha256.Sum256(leaf.Raw)
			if !strings.EqualFold(fingerprint, hex.EncodeToString(sum[:])) {
				t.Fatalf("pinned fingerprint %q does not identify the installed leaf", fingerprint)
			}
			intermediates := x509.NewCertPool()
			for _, raw := range pair.Certificate[1:] {
				intermediate, parseErr := x509.ParseCertificate(raw)
				if parseErr != nil { t.Fatal(parseErr) }
				intermediates.AddCert(intermediate)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{
				Roots:config.RootCAs, Intermediates:intermediates, DNSName:"master.example.test",
				CurrentTime:now, KeyUsages:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			}); err != nil {
				t.Fatalf("health TLS roots do not verify the exact serving identity: %v", err)
			}
			if _, _, err := masterNATSHTTPSHealthTLSConfig(store, "wrong.example.test", now); err == nil {
				t.Fatal("Master HTTPS leaf was accepted for a different DNS identity")
			}
		})
	}
}

func TestMasterNATSJournalValidationRejectsMalformedPriorEnvironment(t *testing.T) {
	journal := masterNATSActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
		ServerFingerprint: strings.Repeat("a", 64), ClientFingerprint: strings.Repeat("b", 64),
		PreviousEnvironment: []byte("EURYPHOS_NATS_ENABLED=false\n"),
		PreviousUnitFileState: "disabled", PreviousActiveState: "active", CreatedAt: time.Now().UTC(),
	}
	for name, mutate := range map[string]func(*masterNATSActivationJournal){
		"duplicate setting": func(j *masterNATSActivationJournal) { j.PreviousEnvironment = []byte("EURYPHOS_NATS_ENABLED=false\nEURYPHOS_NATS_ENABLED=false\n") },
		"invalid setting": func(j *masterNATSActivationJournal) { j.PreviousEnvironment = []byte("EURYPHOS_NATS_ENABLED=maybe\n") },
		"missing timestamp": func(j *masterNATSActivationJournal) { j.CreatedAt = time.Time{} },
		"unsupported version": func(j *masterNATSActivationJournal) { j.Version = 2 },
		"missing deployment": func(j *masterNATSActivationJournal) { j.DeploymentID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := journal
			mutate(&invalid)
			if err := validateMasterNATSActivationJournal(invalid); err == nil {
				t.Fatal("invalid journal was accepted")
			}
		})
	}
}

func TestDecodeMasterNATSActivationRequestRejectsOversizedPayload(t *testing.T) {
	payload := strings.Repeat(" ", (16<<10)+1)
	var request masterNATSActivationRequest
	if err := decodeMasterNATSActivationRequest(strings.NewReader(payload), &request); err == nil {
		t.Fatal("oversized activation request was accepted")
	}
}

func TestDecodeMasterNATSActivationJournalRejectsMalformedAndTrailingData(t *testing.T) {
	validJournal := masterNATSActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
		ServerFingerprint: strings.Repeat("a", 64), ClientFingerprint: strings.Repeat("b", 64),
		PreviousEnvironment: []byte("EURYPHOS_NATS_ENABLED=false\n"),
		PreviousUnitFileState: "disabled", PreviousActiveState: "active",
		CreatedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	}
	encoded, err := json.Marshal(validJournal)
	if err != nil { t.Fatal(err) }
	got, err := decodeMasterNATSActivationJournal(encoded)
	if err != nil { t.Fatalf("valid journal rejected: %v", err) }
	if got.DeploymentID != validJournal.DeploymentID || !bytes.Equal(got.PreviousEnvironment, validJournal.PreviousEnvironment) {
		t.Fatalf("decoded journal does not preserve identity and environment bytes: %#v", got)
	}

	cases := map[string][]byte{
		"empty": nil,
		"malformed JSON": []byte("{"),
		"trailing JSON object": append(append([]byte(nil), encoded...), []byte("{}")...),
		"trailing non-whitespace": append(append([]byte(nil), encoded...), []byte("garbage")...),
		"unknown field": []byte(strings.TrimSuffix(string(encoded), "}") + `, "unexpected": true}`),
		"oversized": bytes.Repeat([]byte(" "), maxMasterNATSJournalBytes+1),
		"invalid previous environment": func() []byte {
			j := validJournal
			j.PreviousEnvironment = []byte("EURYPHOS_NATS_ENABLED=true\n")
			b, _ := json.Marshal(j)
			return b
		}(),
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeMasterNATSActivationJournal(payload); err == nil {
				t.Fatal("invalid journal payload was accepted")
			}
		})
	}
}

func TestMasterNATSActivationJournalPreservesArbitraryPriorEnvironmentBytes(t *testing.T) {
	prior := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\r\n# operator comment\r\nEURYPHOS_NATS_ENABLED=false\r\n")
	journal := masterNATSActivationJournal{
		Version: 1, DeploymentID: "deployment-01", NodeID: "master-01",
		ServerFingerprint: strings.Repeat("c", 64), ClientFingerprint: strings.Repeat("d", 64),
		PreviousEnvironment: prior, PreviousUnitFileState: "enabled", PreviousActiveState: "active",
		CreatedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	}
	encoded, err := json.Marshal(journal)
	if err != nil { t.Fatal(err) }
	decoded, err := decodeMasterNATSActivationJournal(encoded)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(decoded.PreviousEnvironment, prior) {
		t.Fatalf("journal changed prior environment bytes: got %q want %q", decoded.PreviousEnvironment, prior)
	}
}

func TestMasterNATSPreStartPermitBindsEnabledEnvironment(t *testing.T) {
	previous := []byte("EURYPHOS_NATS_ENABLED=false\\n")
	enabled, err := setMasterNATSSetting(previous, "true")
	if err != nil { t.Fatal(err) }
	journal := masterNATSActivationJournal{
		Version:1, DeploymentID:"deployment-01", NodeID:"master-01",
		ServerFingerprint:strings.Repeat("a",64), ClientFingerprint:strings.Repeat("b",64),
		PreviousEnvironment:previous, PreviousUnitFileState:"enabled", PreviousActiveState:"active",
		CreatedAt:time.Date(2026,12,16,12,0,0,0,time.UTC),
	}
	journalBytes, err := json.Marshal(journal)
	if err != nil { t.Fatal(err) }
	permit, err := encodeActivationPermit(journalBytes, enabled, journal.CreatedAt)
	if err != nil { t.Fatal(err) }
	if err := validateActivationPermit(permit, journalBytes, enabled, journal.CreatedAt); err != nil {
		t.Fatalf("approved enabled environment did not satisfy the pre-start permit: %v",err)
	}
	if err := validateActivationPermit(permit, journalBytes, previous, journal.CreatedAt); !errors.Is(err,errActivationPermitContextMismatch) {
		t.Fatalf("prior disabled environment was not distinguished from the approved activation environment: %v",err)
	}
}
