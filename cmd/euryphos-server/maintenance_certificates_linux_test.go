//go:build linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type maintenancePKIFixture struct {
	store *pki.ProtectedStore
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
	store, err := pki.NewProtectedStore(
		filepath.Join(parent, "pki"),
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
		store: store, rootPEM: root.CertificatePEM, rootKey: root.PrivateKeyPEM,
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
			fixture.store, slot, trust, nil, false, "", fixture.now,
		))
	}
	if len(items) != 4 {
		t.Fatalf("inventory slots = %d, want 4", len(items))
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
		true, "wrong.example.test", fixture.now,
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
		fixture.store, slot, trust, nil, false, "", fixture.now.Add(70*24*time.Hour),
	)
	if soon.ValidationStatus != "expires_within_30_days" {
		t.Fatalf("near-expiry status = %q, want expires_within_30_days", soon.ValidationStatus)
	}
	expired := inspectMaintenanceCertificate(
		fixture.store, slot, trust, nil, false, "", fixture.now.Add(100*24*time.Hour),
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
