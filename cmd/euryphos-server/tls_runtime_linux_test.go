//go:build linux

package main

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestLoadBrowserTLSConfigFromProtectedStore(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())

	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	store, err := pki.NewProtectedStore(
		root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterKey(fixture.keyPEM); err != nil {
		t.Fatalf("store Master browser key: %v", err)
	}
	if err := store.StoreMasterCertificate(fixture.certPEM); err != nil {
		t.Fatalf("store Master browser certificate: %v", err)
	}
	if err := store.StoreTrustedRoots(fixture.rootPEM, fixture.now); err != nil {
		t.Fatalf("store trusted roots: %v", err)
	}

	config, err := loadBrowserTLSConfigFromStore(store, "console.example.test", fixture.now)
	if err != nil {
		t.Fatalf("load browser TLS config from protected store: %v", err)
	}
	if len(config.Certificates) != 1 || config.Certificates[0].Leaf == nil {
		t.Fatal("protected-store certificate was not loaded into TLS config")
	}
}

func TestLoadBrowserTLSConfigFromProtectedStoreRejectsMissingCertificate(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	store, err := pki.NewProtectedStore(
		root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadBrowserTLSConfigFromStore(store, "console.example.test", fixtureDefaultNotBefore()); err == nil {
		t.Fatal("missing Master browser certificate material was accepted")
	}
}
