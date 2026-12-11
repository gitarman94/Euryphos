//go:build linux

package pki

import (
	"bytes"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sync"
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

func TestProtectedStoreSerializesConcurrentCRLReplacement(t *testing.T) {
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

	const highest = 96
	candidates := make([][]byte, highest+1)
	for number := 1; number <= highest; number++ {
		candidates[number], err = CreateCertificateRevocationList(
			intermediate, request.PrivateKeyPEM, nil, big.NewInt(int64(number)),
			now.Add(-time.Minute), now.Add(24*time.Hour),
		)
		if err != nil { t.Fatalf("create CRL %d: %v", number, err) }
	}
	if err := store.StoreCertificateRevocationList(candidates[1], now); err != nil { t.Fatal(err) }

	start := make(chan struct{})
	var writers sync.WaitGroup
	errorsFound := make(chan error, highest-1)
	for number := 2; number <= highest; number++ {
		writers.Add(1)
		go func(candidate []byte) {
			defer writers.Done()
			<-start
			if err := store.StoreCertificateRevocationList(candidate, now); err != nil &&
				!errors.Is(err, errCRLNumberNotIncreasing) {
				errorsFound <- err
			}
		}(candidates[number])
	}
	close(start)
	writers.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Errorf("concurrent CRL update failed unexpectedly: %v", err)
	}

	stored, err := store.ReadCertificateRevocationList()
	if err != nil { t.Fatal(err) }
	metadata, err := InspectCertificateRevocationList(intermediate, stored, now)
	if err != nil { t.Fatalf("inspect final CRL: %v", err) }
	if metadata.Number != "96" {
		t.Fatalf("concurrent CRL updates left sequence %s, want highest sequence 96", metadata.Number)
	}
	lockPath := filepath.Join(rootPath, trustDirectory, intermediateCRLLockFile)
	lockInfo, err := os.Stat(lockPath)
	if err != nil { t.Fatalf("stat protected CRL lock file: %v", err) }
	if lockInfo.Mode().Perm() != 0600 {
		t.Fatalf("protected CRL lock mode = %04o, want 0600", lockInfo.Mode().Perm())
	}
}

func TestProtectedStoreRejectsSymlinkedCRLLockFile(t *testing.T) {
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
	if err := store.EnsureLayout(); err != nil { t.Fatal(err) }

	lockPath := filepath.Join(rootPath, trustDirectory, intermediateCRLLockFile)
	target := filepath.Join(t.TempDir(), "lock-target")
	if err := os.WriteFile(target, []byte("do-not-touch"), 0600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, lockPath); err != nil { t.Fatal(err) }
	candidate, err := CreateCertificateRevocationList(
		intermediate, request.PrivateKeyPEM, nil, big.NewInt(1),
		now.Add(-time.Minute), now.Add(time.Hour),
	)
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(candidate, now); err == nil {
		t.Fatal("symlinked CRL lock file was followed")
	}
	got, err := os.ReadFile(target)
	if err != nil { t.Fatal(err) }
	if string(got) != "do-not-touch" {
		t.Fatalf("symlink target was modified: %q", got)
	}
}
