//go:build linux

package pki

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProtectedStoreStoresOnlyValidatedPublicTrustRoots(t *testing.T) {
	store, rootPath := newTestStore(t)
	root, err := GenerateRootCA(testNow())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err != nil {
		t.Fatal(err)
	}
	restored, err := store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, root.CertificatePEM) {
		t.Fatal("trusted root bundle differs from the generated public root")
	}
	path := filepath.Join(rootPath, trustDirectory, trustedRootsFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("trust bundle mode = %04o, want 0640", info.Mode().Perm())
	}
	if bytes.Contains(restored, []byte("PRIVATE KEY")) {
		t.Fatal("trusted root bundle contains private-key data")
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err == nil {
		t.Fatal("store replaced existing trust roots")
	}
}

func TestProtectedStoreRejectsExpiredOrNonCATrustRoots(t *testing.T) {
	store, _ := newTestStore(t)
	root, err := GenerateRootCA(testNow().Add(-rootLifetime - 48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err == nil {
		t.Fatal("expired trust root was accepted")
	}
	if err := store.StoreTrustedRoots([]byte("not a certificate"), testNow()); err == nil {
		t.Fatal("malformed trust root bundle was accepted")
	}
}
