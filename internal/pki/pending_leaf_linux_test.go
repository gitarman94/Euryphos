//go:build linux

package pki

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"strings"
	"syscall"
	"time"
)

func TestPendingLeafIsRootOnlyAndDoesNotOverwrite(t *testing.T) {
	store, root := newTestStore(t)
	identity := Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(request.PrivateKeyPEM)
	operationID := "0123456789abcdef0123456789abcdef"
	fingerprint := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if err := store.CreatePendingLeaf(operationID, identity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, now); err != nil {
		t.Fatal(err)
	}
	pendingRoot := filepath.Join(root, pendingLeafDirectory)
	pendingOperation := filepath.Join(pendingRoot, operationID)
	for _, directory := range []string{pendingRoot, pendingOperation} {
		info, err := os.Stat(directory)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0700 {
			t.Fatalf("%s mode = %04o, want 0700", directory, info.Mode().Perm())
		}
		if info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			t.Fatalf("%s owner is not the test root owner", directory)
		}
	}
	for _, name := range []string{pendingLeafKeyFile, pendingLeafCSRFile, pendingLeafRecordFile} {
		info, err := os.Stat(filepath.Join(pendingOperation, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("%s mode = %04o, want 0600", name, info.Mode().Perm())
		}
	}
	material, err := store.ReadPendingLeaf(operationID)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(material.PrivateKeyPEM)
	if material.Record.PreviousFingerprintSHA256 != strings.ToUpper(fingerprint) {
		t.Fatalf("previous fingerprint = %q", material.Record.PreviousFingerprintSHA256)
	}
	if !bytes.Equal(material.CSRPEM, request.CSRPEM) || !bytes.Equal(material.PrivateKeyPEM, request.PrivateKeyPEM) {
		t.Fatal("pending key or CSR differs from the generated identity")
	}
	if err := store.CreatePendingLeaf(operationID, identity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, now); err == nil {
		t.Fatal("duplicate pending operation directory was overwritten")
	}
}

func TestPendingLeafRejectsInvalidOperationIDsAndIdentityMismatch(t *testing.T) {
	store, _ := newTestStore(t)
	identity := Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(request.PrivateKeyPEM)
	fingerprint := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, operationID := range []string{"", "../etc/passwd", "0123456789ABCDEF0123456789ABCDEF", "0123456789abcdef"} {
		if err := store.CreatePendingLeaf(operationID, identity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, testNow()); err == nil {
			t.Errorf("invalid operation ID %q was accepted", operationID)
		}
	}
	wrongIdentity := identity
	wrongIdentity.DNSNames = []string{"other.example.test"}
	if err := store.CreatePendingLeaf("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", wrongIdentity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, testNow()); err == nil {
		t.Fatal("CSR/key pair was staged for a different identity")
	}
	if _, err := store.ReadPendingLeaf("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
		t.Fatal("missing pending operation was accepted")
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		t.Fatal(err)
	}
}

func TestPendingLeafCertificateIsWriteOnceAndIdempotent(t *testing.T) {
	store, _ := newTestStore(t)
	now := testNow()
	identity := Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(request.PrivateKeyPEM)
	operationID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	fingerprint := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := store.CreatePendingLeaf(operationID, identity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, now); err != nil {
		t.Fatal(err)
	}
	root, err := GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(root.PrivateKeyPEM)
	intermediate, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(intermediate.PrivateKeyPEM)
	intermediateCert, err := SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediate.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := IssueServiceCertificate(intermediateCert, intermediate.PrivateKeyPEM, request.CSRPEM, identity, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), intermediateCert...)
	if err := store.StorePendingLeafCertificate(operationID, chain); err != nil {
		t.Fatal(err)
	}
	if err := store.StorePendingLeafCertificate(operationID, chain); err != nil {
		t.Fatalf("identical staged certificate retry failed: %v", err)
	}
	got, err := store.ReadPendingLeafCertificate(operationID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, chain) {
		t.Fatal("staged certificate chain changed")
	}
	otherLeaf, err := IssueServiceCertificate(intermediateCert, intermediate.PrivateKeyPEM, request.CSRPEM, identity, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	otherChain := append(append([]byte(nil), otherLeaf...), intermediateCert...)
	if err := store.StorePendingLeafCertificate(operationID, otherChain); err == nil {
		t.Fatal("different candidate certificate replaced the staged chain")
	}
}

func TestPendingLeafRejectsSymlinkedPendingRoot(t *testing.T) {
	store, root := newTestStore(t)
	if err := store.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "real-pending")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, pendingLeafDirectory)); err != nil {
		t.Fatal(err)
	}
	identity := Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(request.PrivateKeyPEM)
	fingerprint := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err := store.CreatePendingLeaf("cccccccccccccccccccccccccccccccc", identity, fingerprint, request.PrivateKeyPEM, request.CSRPEM, testNow()); err == nil {
		t.Fatal("symlinked pending root was accepted")
	}
}
