//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/pem"
	"encoding/json"
	"encoding/hex"
	"math/big"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func newInternalCRLInventoryFixture(t *testing.T) (*pki.ProtectedStore, []byte, []byte, pki.Identity, []byte, time.Time) {
	t.Helper()
	now:=testTime()
	store:=newTestProtectedStore(t)
	root,err:=pki.GenerateRootCA(now); if err!=nil { t.Fatal(err) }
	intermediateRequest,err:=pki.GenerateIntermediateCSR(); if err!=nil { t.Fatal(err) }
	intermediate,err:=pki.SignIntermediateCSR(root.CertificatePEM,root.PrivateKeyPEM,intermediateRequest.CSRPEM,now); if err!=nil { t.Fatal(err) }
	chain:=append(append([]byte(nil),intermediate...),root.CertificatePEM...)
	if err:=store.StoreCAChain(chain,intermediateRequest.PrivateKeyPEM,now); err!=nil { t.Fatal(err) }
	if err:=store.StoreTrustedRoots(root.CertificatePEM,now); err!=nil { t.Fatal(err) }
	identity:=pki.Identity{Purpose:pki.PurposeInternalServiceServer,Service:"nats",DeploymentID:"deployment-01",NodeID:"master-01",DNSNames:[]string{"nats.example.test"},IPAddresses:[]string{"127.0.0.1"}}
	csr,err:=pki.GenerateServiceCSR(identity); if err!=nil { t.Fatal(err) }
	leaf,err:=pki.IssueServiceCertificate(intermediate,intermediateRequest.PrivateKeyPEM,csr.CSRPEM,identity,now); if err!=nil { t.Fatal(err) }
	leafChain:=append(append([]byte(nil),leaf...),intermediate...)
	if err:=store.StoreIdentityKey(identity,csr.PrivateKeyPEM); err!=nil { t.Fatal(err) }
	if err:=store.StoreIdentityCSR(identity,csr.CSRPEM); err!=nil { t.Fatal(err) }
	if err:=store.StoreIdentityCertificate(identity,leafChain); err!=nil { t.Fatal(err) }
	crl,err:=pki.CreateCertificateRevocationList(intermediate,intermediateRequest.PrivateKeyPEM,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(24*time.Hour))
	if err!=nil { t.Fatal(err) }
	if err:=store.StoreCertificateRevocationList(crl,now); err!=nil { t.Fatal(err) }
	issuerBlock, _ := pem.Decode(intermediate)
	if issuerBlock==nil { t.Fatal("intermediate certificate PEM missing") }
	issuerPEM:=pem.EncodeToMemory(issuerBlock)
	return store,issuerPEM,intermediateRequest.PrivateKeyPEM,identity,leafChain,now
}

func TestInspectPKIInventoryReturnsPublicFixedSlotMetadataOnly(t *testing.T) {
	store,_,_,_,_,now:=newInternalCRLInventoryFixture(t)
	inventory,err:=inspectPKIInventory(store,now)
	if err!=nil { t.Fatal(err) }
	if inventory.CRLStatus!="current" || inventory.CRLNumber!="1" || inventory.PrivateKeysExposed {
		t.Fatalf("unexpected CRL inventory summary: %#v",inventory)
	}
	storedCRL, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	crlDigest := sha256.Sum256(storedCRL)
	if inventory.CRLSHA256 != hex.EncodeToString(crlDigest[:]) {
		t.Fatalf("inventory CRL digest %q does not match protected bytes", inventory.CRLSHA256)
	}
	var found bool
	for _,certificate:=range inventory.Certificates {
		if certificate.Slot=="nats-server" {
			found=true
			if certificate.Status!="installed" || certificate.SerialNumber=="" || len(certificate.FingerprintSHA256)!=64 {
				t.Fatalf("NATS server certificate metadata incomplete: %#v",certificate)
			}
		}
	}
	if !found { t.Fatal("fixed NATS server slot missing from inventory") }
	encoded,err:=json.Marshal(inventory); if err!=nil { t.Fatal(err) }
	if bytes.Contains(encoded,[]byte("PRIVATE KEY")) { t.Fatal("inventory exposed private key material") }
}

func TestRevokeIdentityRequiresExactSlotFingerprintAndCRLNumber(t *testing.T) {
	store,issuer,key,_,leafChain,now:=newInternalCRLInventoryFixture(t)
	certificates,err:=parsePEMCertificateChain(leafChain); if err!=nil { t.Fatal(err) }
	leaf:=certificates[0]
	fingerprint:=strings.ToUpper(fmt.Sprintf("%x",sha256.Sum256(leaf.Raw)))
	request:=revokeIdentityRequest{Slot:"nats-server",SerialNumber:strings.ToUpper(leaf.SerialNumber.Text(16)),
		FingerprintSHA256:fingerprint,ExpectedCRLNumber:"1",ReasonCode:1}
	result,err:=revokeIdentityFromStore(store,issuer,key,request,now)
	if err!=nil { t.Fatalf("revoke exact reviewed certificate: %v",err) }
	if result.Status!="revoked" || result.CRLNumber!="2" || result.SerialNumber!=strings.ToUpper(leaf.SerialNumber.Text(16)) {
		t.Fatalf("unexpected revocation result: %#v",result)
	}
	if _,err:=revokeIdentityFromStore(store,issuer,key,request,now); err==nil {
		t.Fatal("stale CRL-number review was replayed")
	}
	request.ExpectedCRLNumber="2"
	request.FingerprintSHA256=strings.Repeat("0",64)
	if _,err:=revokeIdentityFromStore(store,issuer,key,request,now); err==nil {
		t.Fatal("wrong certificate fingerprint was accepted")
	}
	request.FingerprintSHA256=fingerprint
	request.SerialNumber="1"
	if _,err:=revokeIdentityFromStore(store,issuer,key,request,now); err==nil {
		t.Fatal("wrong certificate serial was accepted")
	}
	request.SerialNumber=leaf.SerialNumber.Text(16)
	request.Slot="arbitrary-path"
	if _,err:=revokeIdentityFromStore(store,issuer,key,request,now); err==nil {
		t.Fatal("unsupported certificate slot was accepted")
	}
}

func TestDecodeRevokeIdentityRequestRejectsUnknownAndTrailingFields(t *testing.T) {
	var request revokeIdentityRequest
	valid:=`{"slot":"nats-server","serial_number":"ABCD","fingerprint_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expected_crl_number":"4","reason_code":1}`
	if err:=decodeRevokeIdentityRequest(strings.NewReader(valid),&request); err!=nil { t.Fatalf("valid request rejected: %v",err) }
	if err:=decodeRevokeIdentityRequest(strings.NewReader(strings.TrimSuffix(valid,"}")+`, "path":"/tmp/key"}`),&request); err==nil {
		t.Fatal("unknown field was accepted")
	}
	if err:=decodeRevokeIdentityRequest(strings.NewReader(valid+` {}`),&request); err==nil {
		t.Fatal("trailing JSON was accepted")
	}
}
