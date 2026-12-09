//go:build linux

package main

import (\n\t"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func newEndpointRevocationFixture(t *testing.T) (*pki.ProtectedStore, []byte, []byte, endpointDeviceRevocationRequest, time.Time) {
	t.Helper()
	store, issuer, issuerKey, _, _, now := newInternalCRLInventoryFixture(t)
	seedCRL, err := pki.CreateCertificateRevocationList(issuer, issuerKey,
		[]pki.RevokedCertificate{{SerialNumber:big.NewInt(1), RevocationTime:now, ReasonCode:1}},
		big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(seedCRL, now); err != nil { t.Fatal(err) }
	deviceID := "11111111-1111-4111-8111-111111111111"
	rotationID := "22222222-2222-4222-8222-222222222222"
	identity := pki.Identity{Purpose:pki.PurposeEndpointDevice, Service:"agent", NodeID:deviceID}
	csr,err:=pki.GenerateServiceCSR(identity)
	if err!=nil { t.Fatal(err) }
	chain,err:=pki.IssueServiceCertificate(issuer,issuerKey,csr.CSRPEM,identity,now)
	if err!=nil { t.Fatal(err) }
	issuerBlock,_:=pem.Decode(issuer)
	if issuerBlock==nil { t.Fatal("issuer PEM missing") }
	chain=append(chain,pem.EncodeToMemory(issuerBlock)...)
	certificates,err:=parsePEMCertificateChain(chain)
	if err!=nil { t.Fatal(err) }
	digest:=sha256.Sum256(certificates[0].Raw)
	request:=endpointDeviceRevocationRequest{
		DeviceID:deviceID,RotationID:rotationID,CertificateChainPEM:string(chain),
		SerialNumber:strings.ToUpper(certificates[0].SerialNumber.Text(16)),
		FingerprintSHA256:strings.ToUpper(hex.EncodeToString(digest[:])),
		ExpectedCRLNumber:"2",ReasonCode:1,
	}
	return store,issuer,issuerKey,request,now
}

func TestRevokeEndpointDeviceCertificateValidatesIdentityAndSignsNewCRL(t *testing.T) {
	store,issuer,key,request,now:=newEndpointRevocationFixture(t)
	result,err:=revokeEndpointDeviceCertificate(store,issuer,key,request,now)
	if err!=nil { t.Fatalf("revoke previous endpoint identity: %v",err) }
	if result.Status!="revoked" || result.DeviceID!=request.DeviceID || result.RotationID!=request.RotationID ||
		result.SerialNumber!=request.SerialNumber || result.FingerprintSHA256!=request.FingerprintSHA256 ||
		result.CRLNumber!="3" || result.RevokedCount!=2 {
		t.Fatalf("unexpected endpoint revocation result: %+v",result)
	}
	if _,err:=revokeEndpointDeviceCertificate(store,issuer,key,request,now);err==nil {
		t.Fatal("stale CRL review was replayed")
	}
}

func TestRevokeEndpointDeviceCertificateRejectsMismatchedIdentityEvidence(t *testing.T) {
	for _,test:=range []struct{name string; mutate func(*endpointDeviceRevocationRequest)}{
		{"wrong serial",func(r *endpointDeviceRevocationRequest){r.SerialNumber="ABCD"}},
		{"wrong fingerprint",func(r *endpointDeviceRevocationRequest){r.FingerprintSHA256=strings.Repeat("0",64)}},
		{"wrong device binding",func(r *endpointDeviceRevocationRequest){r.DeviceID="33333333-3333-4333-8333-333333333333"}},
		{"wrong rotation id",func(r *endpointDeviceRevocationRequest){r.RotationID="not-a-uuid"}},
		{"wrong CRL version",func(r *endpointDeviceRevocationRequest){r.ExpectedCRLNumber="99"}},
		{"invalid reason",func(r *endpointDeviceRevocationRequest){r.ReasonCode=8}},
	} {
		t.Run(test.name,func(t *testing.T){
			store,issuer,key,request,now:=newEndpointRevocationFixture(t)
			test.mutate(&request)
			if _,err:=revokeEndpointDeviceCertificate(store,issuer,key,request,now);err==nil {
				t.Fatal("invalid endpoint revocation evidence was accepted")
			}
		})
	}
}

func TestDecodeEndpointDeviceRevocationRequestRejectsUnknownAndTrailingJSON(t *testing.T) {
	_,_,_,request,_:=newEndpointRevocationFixture(t)
	valid,err:=json.Marshal(request)
	if err!=nil { t.Fatal(err) }
	var decoded endpointDeviceRevocationRequest
	if err:=decodeEndpointDeviceRevocationRequest(strings.NewReader(string(valid)),&decoded);err!=nil {
		t.Fatalf("valid request rejected: %v",err)
	}
	unknown:=strings.TrimSuffix(string(valid),"}")+",\"private_key_path\":\"/tmp/key\"}"
	if err:=decodeEndpointDeviceRevocationRequest(strings.NewReader(unknown),&decoded);err==nil {
		t.Fatal("unknown field was accepted")
	}
	if err:=decodeEndpointDeviceRevocationRequest(strings.NewReader(string(valid)+" {}"),&decoded);err==nil {
		t.Fatal("trailing JSON was accepted")
	}
}

func TestEndpointDeviceRevocationPreservesExistingCRLSerials(t *testing.T) {
	store,issuer,key,request,now:=newEndpointRevocationFixture(t)
	if _,err:=revokeEndpointDeviceCertificate(store,issuer,key,request,now);err!=nil { t.Fatal(err) }
	crl,err:=store.ReadCertificateRevocationList()
	if err!=nil { t.Fatal(err) }
	if !crlContainsSerial(crl,new(big.Int).SetInt64(1)) {
		t.Fatal("existing revoked serial was removed from the CRL")
	}
}


func TestInspectEndpointDeviceRevocationReadsCurrentSignedCRLWithoutMutation(t *testing.T) {
	store, issuer, key, request, now := newEndpointRevocationFixture(t)

	before, err := inspectEndpointDeviceRevocation(store, issuer, request.SerialNumber, now)
	if err != nil {
		t.Fatalf("inspect current CRL: %v", err)
	}
	if before.Status != "not_revoked" || before.CRLNumber != "2" || before.RevokedCount != 1 {
		t.Fatalf("unexpected initial endpoint serial inspection: %+v", before)
	}

	afterRead, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inspectEndpointDeviceRevocation(store, issuer, request.SerialNumber, now); err != nil {
		t.Fatal(err)
	}
	afterSecondRead, err := store.ReadCertificateRevocationList()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterRead, afterSecondRead) {
		t.Fatal("read-only CRL inspection changed the protected CRL")
	}

	if _, err := revokeEndpointDeviceCertificate(store, issuer, key, request, now); err != nil {
		t.Fatal(err)
	}
	revoked, err := inspectEndpointDeviceRevocation(store, issuer, request.SerialNumber, now)
	if err != nil {
		t.Fatalf("inspect updated CRL: %v", err)
	}
	if revoked.Status != "revoked" || revoked.CRLNumber != "3" || revoked.RevokedCount != 2 {
		t.Fatalf("updated endpoint revocation was not detected: %+v", revoked)
	}
}

func TestInspectEndpointDeviceRevocationRejectsExpiredCRL(t *testing.T) {
	store, issuer, _, request, now := newEndpointRevocationFixture(t)
	if _, err := inspectEndpointDeviceRevocation(store, issuer, request.SerialNumber, now.Add(48*time.Hour)); err == nil {
		t.Fatal("expired signed CRL was accepted for endpoint inspection")
	}
}
