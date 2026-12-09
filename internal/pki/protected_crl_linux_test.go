//go:build linux

package pki

import (
	"bytes"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProtectedStoreStoresAndAtomicallyReplacesCRL(t *testing.T) {
	store, rootPath := newTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	root, err := GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediate, err := SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), intermediate...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, intermediateRequest.PrivateKeyPEM, now); err != nil { t.Fatal(err) }
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil { t.Fatal(err) }

	first, err := CreateCertificateRevocationList(intermediate, intermediateRequest.PrivateKeyPEM, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(first, now); err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(first, now); err != nil { t.Fatalf("identical retry was not idempotent: %v", err) }
	got, err := store.ReadCertificateRevocationList()
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, first) { t.Fatal("stored CRL differs from input") }
	issuerPEM, currentCRL, err := store.ReadCurrentRevocationMaterial()
	if err != nil { t.Fatalf("read current issuer/CRL pair: %v", err) }
	issuer, err := parseSingleCertificate(issuerPEM, "current revocation issuer")
	if err != nil { t.Fatal(err) }
	installedIssuer, err := parseSingleCertificate(intermediate, "installed intermediate")
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(issuer.Raw, installedIssuer.Raw) || !bytes.Equal(currentCRL, first) {
		t.Fatal("current revocation material did not return the installed direct issuer and CRL")
	}

	second, err := CreateCertificateRevocationList(intermediate, intermediateRequest.PrivateKeyPEM,
		[]RevokedCertificate{{SerialNumber:big.NewInt(123),RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(second, now); err != nil { t.Fatal(err) }
	got, err = store.ReadCertificateRevocationList()
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, second) { t.Fatal("atomic replacement did not publish the new CRL") }
	path := filepath.Join(rootPath, trustDirectory, intermediateCRLFile)
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Mode().Perm() != 0644 { t.Fatalf("CRL mode = %04o, want 0644", info.Mode().Perm()) }

	recoveryNow := now.Add(25*time.Hour)
	recovered, err := CreateCertificateRevocationList(intermediate, intermediateRequest.PrivateKeyPEM,
		[]RevokedCertificate{{SerialNumber:big.NewInt(123),RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(3), recoveryNow.Add(-time.Minute), recoveryNow.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(recovered, recoveryNow); err != nil {
		t.Fatalf("expired CRL could not be replaced with a fresh higher-numbered CRL: %v", err)
	}
	rollback, err := CreateCertificateRevocationList(intermediate, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(2), recoveryNow.Add(-time.Minute), recoveryNow.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(rollback, recoveryNow); err == nil {
		t.Fatal("CRL number rollback after expiry recovery was accepted")
	}
}

func TestProtectedStoreRejectsInvalidAndSymlinkedCRL(t *testing.T) {
	store, rootPath := newTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)
	root, err := GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	request, err := GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediate, err := SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, request.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), intermediate...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, request.PrivateKeyPEM, now); err != nil { t.Fatal(err) }
	valid, err := CreateCertificateRevocationList(intermediate, request.PrivateKeyPEM, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList([]byte("bad"), now); err == nil {
		t.Fatal("malformed CRL was stored")
	}
	if err := store.EnsureLayout(); err != nil { t.Fatal(err) }
	path := filepath.Join(rootPath, trustDirectory, intermediateCRLFile)
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, valid, 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, path); err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(valid, now); err == nil {
		t.Fatal("symlinked CRL path was followed or replaced")
	}
}
