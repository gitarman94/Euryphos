//go:build linux

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crypto/x509"
	"github.com/gitarman94/euryphos/internal/pki"
)

func newInitialCRLTestStore(t *testing.T) (*pki.ProtectedStore, []byte, []byte, time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	request, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, request.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := pki.NewProtectedStore(
		filepath.Join(parent, "pki"),
		uint32(os.Getuid()),
		uint32(os.Getgid()),
		uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIntermediateKey(request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), issuer...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, request.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}
	return store, issuer, request.PrivateKeyPEM, now
}

func TestInitializeInitialCRLCreatesNumberOneAndIsIdempotent(t *testing.T) {
	store, issuer, key, now := newInitialCRLTestStore(t)
	metadata, created, fingerprint, err := initializeInitialCRL(store, issuer, key, now, true)
	if err != nil {
		t.Fatalf("initialize first-install CRL: %v", err)
	}
	if !created || metadata.Number != "1" || metadata.RevokedCount != 0 {
		t.Fatalf("unexpected initial CRL result: created=%t metadata=%#v", created, metadata)
	}
	digest, err := hex.DecodeString(fingerprint)
	if err != nil || len(digest) != 32 {
		t.Fatalf("initial CRL fingerprint is not SHA-256 hex: %q, %v", fingerprint, err)
	}
	first, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	if crlSHA256(first) != fingerprint {
		t.Fatal("initial CRL fingerprint does not match the protected file bytes")
	}

	retryMetadata, retryCreated, retryFingerprint, err := initializeInitialCRL(store, issuer, key, now, true)
	if err != nil {
		t.Fatalf("idempotent initial CRL retry: %v", err)
	}
	second, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	if retryCreated || retryMetadata.Number != metadata.Number || retryMetadata.RevokedCount != metadata.RevokedCount ||
		retryFingerprint != fingerprint || !bytes.Equal(first, second) {
		t.Fatal("idempotent retry changed or re-created the initial CRL")
	}
}

func TestInitializeInitialCRLNeverReplacesExistingRevocations(t *testing.T) {
	store, issuer, key, now := newInitialCRLTestStore(t)
	existing, err := pki.CreateCertificateRevocationList(
		issuer,
		key,
		[]pki.RevokedCertificate{{
			SerialNumber: big.NewInt(0xabc),
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		}},
		big.NewInt(7),
		now.Add(-time.Minute),
		now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCertificateRevocationList(existing, now); err != nil {
		t.Fatal(err)
	}
	before, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	metadata, created, fingerprint, err := initializeInitialCRL(store, issuer, key, now, true)
	if err != nil {
		t.Fatalf("inspect existing current CRL: %v", err)
	}
	after, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	if created || metadata.Number != "7" || metadata.RevokedCount != 1 ||
		fingerprint != crlSHA256(before) || !bytes.Equal(before, after) {
		t.Fatal("initial bootstrap changed an existing CRL or removed a revoked certificate")
	}
}

func TestInitializeInitialCRLRefusesMissingCRLOutsideInitialCAInstall(t *testing.T) {
	store, issuer, key, now := newInitialCRLTestStore(t)
	if _, created, _, err := initializeInitialCRL(store, issuer, key, now, false); err == nil || created {
		t.Fatal("missing CRL was initialized without a first-install CA publication")
	}
	if _, err := store.ReadCertificateRevocationList(); err == nil {
		t.Fatal("refused bootstrap nevertheless created a CRL")
	}
}

func TestAppendRevocationsToCRLPreservesExistingSerialsAndIncrementsNumber(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root,err:=pki.GenerateRootCA(now); if err!=nil { t.Fatal(err) }
	intermediateRequest,err:=pki.GenerateIntermediateCSR(); if err!=nil { t.Fatal(err) }
	issuer,err:=pki.SignIntermediateCSR(root.CertificatePEM,root.PrivateKeyPEM,intermediateRequest.CSRPEM,now); if err!=nil { t.Fatal(err) }
	current,err:=pki.CreateCertificateRevocationList(issuer,intermediateRequest.PrivateKeyPEM,
		[]pki.RevokedCertificate{{SerialNumber:big.NewInt(1),RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(7),now.Add(-2*time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	updated,err:=appendRevocationsToCRL(issuer,intermediateRequest.PrivateKeyPEM,current,[]string{"02","aBc"},1,now)
	if err!=nil { t.Fatal(err) }
	meta,err:=pki.InspectCertificateRevocationList(issuer,updated,now)
	if err!=nil { t.Fatal(err) }
	if meta.Number!="8" || meta.RevokedCount!=3 { t.Fatalf("unexpected updated CRL metadata: %#v",meta) }
	block,_:=pem.Decode(updated)
	parsed,err:=x509.ParseRevocationList(block.Bytes); if err!=nil { t.Fatal(err) }
	seen:=map[string]bool{}
	for _,entry:=range parsed.RevokedCertificateEntries { seen[entry.SerialNumber.Text(16)]=true }
	for _,serial:=range []string{"1","2","abc"} { if !seen[serial] { t.Errorf("existing/new serial %s was not preserved",serial) } }
}

func TestAppendRevocationsToCRLRejectsDuplicateMalformedAndInvalidRequests(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root,err:=pki.GenerateRootCA(now); if err!=nil { t.Fatal(err) }
	request,err:=pki.GenerateIntermediateCSR(); if err!=nil { t.Fatal(err) }
	issuer,err:=pki.SignIntermediateCSR(root.CertificatePEM,root.PrivateKeyPEM,request.CSRPEM,now); if err!=nil { t.Fatal(err) }
	current,err:=pki.CreateCertificateRevocationList(issuer,request.PrivateKeyPEM,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	for name,serials:=range map[string][]string{
		"duplicate request":[]string{"01","1"},
		"zero serial":[]string{"00"},
		"hex prefix":[]string{"0x01"},
		"invalid hex":[]string{"not-hex"},
	} {
		t.Run(name,func(t *testing.T){
			if _,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,current,serials,1,now); err==nil { t.Fatal("invalid serial request accepted") }
		})
	}
	if _,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,current,[]string{"01"},7,now); err==nil { t.Fatal("invalid reason code accepted") }
	if _,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,current,[]string{"01"},8,now); err==nil { t.Fatal("removeFromCRL reason code accepted") }
	if _,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,current,nil,1,now); err==nil { t.Fatal("empty revocation request accepted") }
	if _,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,[]byte("bad"),[]string{"01"},1,now); err==nil { t.Fatal("malformed current CRL accepted") }
}

func TestRefreshExpiredCRLPreservesRevokedSerialsAndAdvancesNumber(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root,err:=pki.GenerateRootCA(now); if err!=nil { t.Fatal(err) }
	request,err:=pki.GenerateIntermediateCSR(); if err!=nil { t.Fatal(err) }
	issuer,err:=pki.SignIntermediateCSR(root.CertificatePEM,root.PrivateKeyPEM,request.CSRPEM,now); if err!=nil { t.Fatal(err) }
	current,err:=pki.CreateCertificateRevocationList(issuer,request.PrivateKeyPEM,
		[]pki.RevokedCertificate{{SerialNumber:big.NewInt(0xabc),RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(41),now.Add(-time.Minute),now.Add(time.Minute))
	if err!=nil { t.Fatal(err) }
	recoveryTime:=now.Add(2*time.Minute)
	refreshed,err:=refreshExpiredCRL(issuer,request.PrivateKeyPEM,current,recoveryTime)
	if err!=nil { t.Fatalf("refresh expired CRL: %v",err) }
	meta,err:=pki.InspectCertificateRevocationList(issuer,refreshed,recoveryTime)
	if err!=nil { t.Fatalf("refreshed CRL is not current: %v",err) }
	if meta.Number!="42" || meta.RevokedCount!=1 { t.Fatalf("unexpected refreshed CRL metadata: %#v",meta) }
	block,_:=pem.Decode(refreshed)
	parsed,err:=x509.ParseRevocationList(block.Bytes); if err!=nil { t.Fatal(err) }
	if len(parsed.RevokedCertificateEntries)!=1 || parsed.RevokedCertificateEntries[0].SerialNumber.Cmp(big.NewInt(0xabc))!=0 {
		t.Fatal("refresh removed or changed the existing revoked serial")
	}
	if _,err:=refreshExpiredCRL(issuer,request.PrivateKeyPEM,refreshed,recoveryTime); err==nil {
		t.Fatal("current CRL was allowed to refresh without expiry")
	}
	appended,err:=appendRevocationsToCRL(issuer,request.PrivateKeyPEM,current,[]string{"def"},1,recoveryTime)
	if err!=nil { t.Fatalf("append revocation to expired but authentic CRL: %v",err) }
	appendedMeta,err:=pki.InspectCertificateRevocationList(issuer,appended,recoveryTime)
	if err!=nil { t.Fatal(err) }
	if appendedMeta.Number!="42" || appendedMeta.RevokedCount!=2 {
		t.Fatalf("expired-CRL append did not preserve/increment state: %#v",appendedMeta)
	}
}
