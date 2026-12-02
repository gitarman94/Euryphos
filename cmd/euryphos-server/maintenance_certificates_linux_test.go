//go:build linux

package main

import (
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type maintenancePKIFixture struct {
	store *pki.ProtectedStore
	rootPath string
	rootPEM []byte
	rootKey []byte
	intermediateKey []byte
	now time.Time
	browserKey []byte
}

func newMaintenancePKIFixture(t *testing.T) maintenancePKIFixture {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(parent, "pki")
	store, err := pki.NewProtectedStore(
		rootPath,
		uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	caChain := append(append([]byte(nil), intermediate...), root.CertificatePEM...)
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCAChain(caChain, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}

	fixture := maintenancePKIFixture{
		store: store, rootPath: rootPath, rootPEM: root.CertificatePEM, rootKey: root.PrivateKeyPEM,
		intermediateKey: intermediateRequest.PrivateKeyPEM, now: now,
	}
	install := func(identity pki.Identity, browser bool) {
		t.Helper()
		request, err := pki.GenerateServiceCSR(identity)
		if err != nil {
			t.Fatalf("generate %s CSR: %v", identity.Purpose, err)
		}
		leaf, err := pki.IssueServiceCertificate(intermediate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
		if err != nil {
			t.Fatalf("issue %s certificate: %v", identity.Purpose, err)
		}
		chain := append(append([]byte(nil), leaf...), intermediate...)
		if browser {
			if err := store.StoreMasterKey(request.PrivateKeyPEM); err != nil {
				t.Fatalf("store browser key: %v", err)
			}
			if err := store.StoreMasterCertificate(chain); err != nil {
				t.Fatalf("store browser certificate: %v", err)
			}
			fixture.browserKey = request.PrivateKeyPEM
			return
		}
		if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err != nil {
			t.Fatalf("store %s key: %v", identity.Service+" "+string(identity.Purpose), err)
		}
		if err := store.StoreIdentityCertificate(identity, chain); err != nil {
			t.Fatalf("store %s certificate: %v", identity.Service+" "+string(identity.Purpose), err)
		}
	}
	install(pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}, true)
	install(pki.Identity{
		Purpose: pki.PurposeInternalServiceClient, Service: "master",
		DeploymentID: "dep-test", NodeID: "master-test",
	}, false)
	install(pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "dep-test", NodeID: "nats-test",
		DNSNames: []string{"nats.example.test"},
	}, false)
	install(pki.Identity{
		Purpose: pki.PurposeInternalServiceClient, Service: "nats",
		DeploymentID: "dep-test", NodeID: "nats-test",
	}, false)
	install(pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "agent",
		DeploymentID: "dep-test", NodeID: "api",
		DNSNames: []string{"agent.example.test"},
	}, false)
	return fixture
}

func TestMaintenanceCertificateInventoryMetadataAndActivation(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	trust, err := fixture.store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	items := make([]maintenanceCertificateItem, 0, len(maintenanceCertificateSlots()))
	for _, slot := range maintenanceCertificateSlots() {
		items = append(items, inspectMaintenanceCertificate(
			fixture.store, slot, trust, nil, false, "", false, "", fixture.now,
		))
	}
	if len(items) != 5 {
		t.Fatalf("inventory slots = %d, want 5", len(items))
	}
	for _, item := range items {
		if item.ValidationStatus != "expires_within_90_days" {
			t.Errorf("%s validation = %q, want expires_within_90_days (%s)", item.Slot, item.ValidationStatus, item.ValidationError)
		}
		if item.Metadata.FingerprintSHA256 == "" || item.Metadata.SerialNumber == "" ||
			item.Metadata.Subject == "" || item.Metadata.Issuer == "" || item.Metadata.NotAfter.IsZero() {
			t.Errorf("%s is missing public certificate metadata: %#v", item.Slot, item.Metadata)
		}
		if item.Slot == "master-browser" {
			if item.ActivationStatus != "configured_inactive" {
				t.Errorf("browser activation = %q, want configured_inactive", item.ActivationStatus)
			}
			if len(item.Metadata.DNSNames) != 1 || item.Metadata.DNSNames[0] != "console.example.test" {
				t.Errorf("browser DNS SANs = %#v", item.Metadata.DNSNames)
			}
		} else if item.Slot == "agent-api-server" {
			if item.ActivationStatus != "configured_inactive" {
				t.Errorf("Agent API activation = %q, want configured_inactive", item.ActivationStatus)
			}
			if len(item.Metadata.DNSNames) != 1 || item.Metadata.DNSNames[0] != "agent.example.test" {
				t.Errorf("Agent API DNS SANs = %#v", item.Metadata.DNSNames)
			}
		} else if item.ActivationStatus != "inactive_runtime_not_implemented" {
			t.Errorf("%s activation = %q, want inactive runtime not implemented", item.Slot, item.ActivationStatus)
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "PRIVATE KEY") || strings.Contains(string(encoded), string(fixture.browserKey)) {
			t.Errorf("%s metadata response contains private-key material", item.Slot)
		}
	}
}

func TestMaintenanceBrowserCertificateReportsConfiguredNameMismatch(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	trust, err := fixture.store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	item := inspectMaintenanceCertificate(
		fixture.store, maintenanceCertificateSlots()[0], trust, nil,
		true, "wrong.example.test", false, "", fixture.now,
	)
	if item.ValidationStatus != "invalid_for_configured_name" {
		t.Fatalf("validation status = %q, want invalid_for_configured_name (%s)", item.ValidationStatus, item.ValidationError)
	}
	if item.ActivationStatus != "active" {
		t.Fatalf("activation status = %q, want active when HTTPS runtime flag is enabled", item.ActivationStatus)
	}
}

func TestMaintenanceCertificateExpiryWarnings(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	trust, err := fixture.store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	slot := maintenanceCertificateSlots()[0]
	soon := inspectMaintenanceCertificate(
		fixture.store, slot, trust, nil, false, "", false, "", fixture.now.Add(70*24*time.Hour),
	)
	if soon.ValidationStatus != "expires_within_30_days" {
		t.Fatalf("near-expiry status = %q, want expires_within_30_days", soon.ValidationStatus)
	}
	expired := inspectMaintenanceCertificate(
		fixture.store, slot, trust, nil, false, "", false, "", fixture.now.Add(100*24*time.Hour),
	)
	if expired.ValidationStatus != "expired" {
		t.Fatalf("expired status = %q, want expired", expired.ValidationStatus)
	}
}

func TestMaintenanceCACertificateInventoryMetadataAndPrivacy(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	items := inspectMaintenanceCACertificates(fixture.store, fixture.now)
	if len(items) != 2 {
		t.Fatalf("CA inventory entries = %d, want 2 (trusted root and online intermediate)", len(items))
	}
	foundRoot, foundIntermediate := false, false
	for _, item := range items {
		if item.ValidationStatus != "valid" {
			t.Errorf("%s CA validation = %q (%s), want valid", item.Slot, item.ValidationStatus, item.ValidationError)
		}
		if item.Metadata.FingerprintSHA256 == "" || item.Metadata.SerialNumber == "" ||
			item.Metadata.Subject == "" || item.Metadata.Issuer == "" || item.Metadata.NotBefore.IsZero() ||
			item.Metadata.NotAfter.IsZero() {
			t.Errorf("%s CA inventory entry is missing public metadata: %#v", item.Slot, item.Metadata)
		}
		encoded, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		value := string(encoded)
		for _, secret := range [][]byte{fixture.rootKey, fixture.intermediateKey, fixture.browserKey} {
			if len(secret) > 0 && strings.Contains(value, string(secret)) {
				t.Errorf("%s CA metadata contains private-key bytes", item.Slot)
			}
		}
		if strings.Contains(value, "PRIVATE KEY") {
			t.Errorf("%s CA metadata contains a PEM private key block", item.Slot)
		}
		switch item.Slot {
		case "trusted-root-1":
			foundRoot = true
			if item.ChainLength != 1 {
				t.Errorf("trusted root chain length = %d, want 1", item.ChainLength)
			}
		case "online-intermediate":
			foundIntermediate = true
			if item.ChainLength != 2 {
				t.Errorf("online intermediate chain length = %d, want 2", item.ChainLength)
			}
		}
	}
	if !foundRoot || !foundIntermediate {
		t.Fatalf("CA inventory missing root/intermediate slots: root=%v intermediate=%v", foundRoot, foundIntermediate)
	}
}

func TestMaintenanceCACertificateInventoryExpiryStates(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	current := inspectMaintenanceCACertificates(fixture.store, fixture.now)
	var intermediateNotAfter time.Time
	for _, item := range current {
		if item.Slot == "online-intermediate" {
			intermediateNotAfter = item.Metadata.NotAfter
		}
	}
	if intermediateNotAfter.IsZero() {
		t.Fatal("online intermediate metadata was not returned")
	}

	soon := inspectMaintenanceCACertificates(fixture.store, intermediateNotAfter.Add(-20*24*time.Hour))
	foundSoon := false
	for _, item := range soon {
		if item.Slot == "online-intermediate" {
			foundSoon = true
			if item.ValidationStatus != "expires_within_30_days" {
				t.Fatalf("online intermediate near-expiry status = %q, want expires_within_30_days", item.ValidationStatus)
			}
		}
	}
	if !foundSoon {
		t.Fatal("online intermediate slot missing from near-expiry inventory")
	}

	expired := inspectMaintenanceCACertificates(fixture.store, intermediateNotAfter.Add(time.Second))
	for _, item := range expired {
		if item.Slot == "online-intermediate" && item.ValidationStatus != "expired" {
			t.Fatalf("online intermediate post-expiry status = %q, want expired", item.ValidationStatus)
		}
	}
}

func TestMaintenanceCACertificateInventoryMissingStoreEntries(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := pki.NewProtectedStore(
		filepath.Join(parent, "pki"),
		uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	items := inspectMaintenanceCACertificates(store, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	if len(items) != 2 {
		t.Fatalf("missing CA inventory entries = %d, want 2", len(items))
	}
	for _, item := range items {
		if item.ValidationStatus != "not_installed" {
			t.Errorf("%s status = %q, want not_installed", item.Slot, item.ValidationStatus)
		}
	}
}

func TestMaintenanceCACertificateCountExcludesEmptySlots(t *testing.T) {
	items := []maintenanceCACertificateItem{
		{Slot: "trusted-root-1", Metadata: pki.CertificateMetadata{FingerprintSHA256: "ABC"}},
		{Slot: "online-intermediate", ValidationStatus: "not_installed"},
	}
	if got := countInstalledMaintenanceCACertificates(items); got != 1 {
		t.Fatalf("installed CA certificate count = %d, want 1", got)
	}
}

func TestSummarizeMaintenanceCertificateExpiry(t *testing.T) {
	installedLeaf := func(status string) maintenanceCertificateItem {
		return maintenanceCertificateItem{
			ValidationStatus: status,
			Metadata: pki.CertificateMetadata{FingerprintSHA256: "ABCD"},
		}
	}
	installedCA := func(status string) maintenanceCACertificateItem {
		return maintenanceCACertificateItem{
			ValidationStatus: status,
			Metadata: pki.CertificateMetadata{FingerprintSHA256: "EF01"},
		}
	}
	leaves := []maintenanceCertificateItem{
		installedLeaf("valid"),
		installedLeaf("expires_within_30_days"),
		installedLeaf("expires_within_90_days"),
		installedLeaf("expired"),
		installedLeaf("invalid_or_untrusted"),
		{ValidationStatus: "not_installed"},
	}
	cas := []maintenanceCACertificateItem{
		installedCA("valid"),
		installedCA("expires_within_30_days"),
		installedCA("expires_within_90_days"),
		installedCA("expired"),
		installedCA("invalid_ca"),
		{ValidationStatus: "not_installed"},
	}
	got := summarizeMaintenanceCertificateExpiry(leaves, cas)
	want := maintenanceCertificateExpirySummary{
		InstalledCount: 10,
		ExpiredCount: 2,
		ExpiresWithin30DaysCount: 2,
		ExpiresWithin90DaysCount: 2,
		InvalidCount: 2,
		MissingCACount: 1,
	}
	if got != want {
		t.Fatalf("expiry summary = %#v, want %#v", got, want)
	}
}

func TestMaintenanceNATSPrivateKeyIsolationReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can bypass DAC permissions; least-privilege probe requires an unprivileged test process")
	}
	fixture := newMaintenancePKIFixture(t)
	keyPath := filepath.Join(fixture.rootPath, "services", "nats-internal_service_server", "tls.key")
	if err := os.Chmod(keyPath, 0000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(keyPath, 0640)
	trust, err := fixture.store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	slot := maintenanceCertificateSlot{ID: "nats-server", Label: "NATS server", Purpose: pki.PurposeInternalServiceServer, Service: "nats"}
	item := inspectMaintenanceCertificate(
		fixture.store, slot, trust, nil,
		false, "", false, "", fixture.now,
	)
	if item.ValidationStatus != "key_isolated" {
		t.Fatalf("NATS key status = %q, want key_isolated (%s)", item.ValidationStatus, item.ValidationError)
	}
	if item.Metadata.FingerprintSHA256 == "" {
		t.Fatal("public NATS certificate metadata should remain readable when its private key is isolated")
	}
}

func TestMaintenanceCRLStatusReportsMissingCurrentAndInvalidStates(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	missing := inspectMaintenanceCRL(fixture.store, fixture.now)
	if missing.Status != "not_initialized" {
		t.Fatalf("missing CRL status = %q, want not_initialized (%s)", missing.Status, missing.ValidationError)
	}
	chain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	block, _ := pem.Decode(chain)
	if block == nil { t.Fatal("installed CA chain has no intermediate PEM block") }
	issuer := pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:block.Bytes})
	crl, err := pki.CreateCertificateRevocationList(issuer, fixture.intermediateKey, nil,
		big.NewInt(1), fixture.now.Add(-time.Minute), fixture.now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(crl, fixture.now); err != nil { t.Fatal(err) }
	current := inspectMaintenanceCRL(fixture.store, fixture.now)
	if current.Status != "current" || current.Number != "1" || current.RevokedCount != 0 ||
		current.Issuer == "" || current.NextUpdate.IsZero() {
		t.Fatalf("current CRL status metadata incomplete: %#v", current)
	}
	encoded, err := json.Marshal(current)
	if err != nil { t.Fatal(err) }
	if strings.Contains(string(encoded), "PRIVATE KEY") || strings.Contains(string(encoded), string(fixture.intermediateKey)) {
		t.Fatal("CRL maintenance metadata exposed private key material")
	}
	crlPath := filepath.Join(fixture.rootPath, "trust", "intermediate.crl.pem")
	stale, err := pki.CreateCertificateRevocationList(issuer, fixture.intermediateKey, nil,
		big.NewInt(2), fixture.now.Add(-time.Minute), fixture.now.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	if err := os.WriteFile(crlPath, stale, 0644); err != nil { t.Fatal(err) }
	staleStatus := inspectMaintenanceCRL(fixture.store, fixture.now.Add(2*time.Minute))
	if staleStatus.Status != "stale" || staleStatus.Number != "2" {
		t.Fatalf("stale CRL status = %#v, want stale with authenticated metadata", staleStatus)
	}
	if err := os.WriteFile(crlPath, []byte("corrupt CRL"), 0644); err != nil { t.Fatal(err) }
	invalid := inspectMaintenanceCRL(fixture.store, fixture.now)
	if invalid.Status != "invalid" || invalid.ValidationError == "" {
		t.Fatalf("corrupt CRL status = %#v, want invalid with a safe diagnostic", invalid)
	}
}

func TestMaintenanceCRLStatusReportsUnavailableIssuer(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil { t.Fatal(err) }
	store, err := pki.NewProtectedStore(filepath.Join(parent, "pki"),uint32(os.Getuid()),uint32(os.Getgid()),uint32(os.Getgid()))
	if err != nil { t.Fatal(err) }
	status := inspectMaintenanceCRL(store,time.Date(2026,12,1,12,0,0,0,time.UTC))
	if status.Status != "unavailable" || status.ValidationError == "" {
		t.Fatalf("missing issuer status = %#v, want unavailable",status)
	}
}
