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

	fixture := maintenancePKIFixture{store: store, rootPEM: root.CertificatePEM, now: now}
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
