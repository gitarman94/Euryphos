package pki

import (
	"math/big"
	"testing"
	"time"
)

func TestInspectCertificateRevocationList(t *testing.T) {
	now, issuer, key, leaf, serial := newRevocationFixture(t)
	crl, err := CreateCertificateRevocationList(issuer,key,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	meta,err:=InspectCertificateRevocationList(issuer,crl,now)
	if err!=nil { t.Fatal(err) }
	if meta.Number!="1" || meta.RevokedCount!=0 { t.Fatalf("unexpected metadata: %#v",meta) }
	revoked,err:=CreateCertificateRevocationList(issuer,key,[]RevokedCertificate{{SerialNumber:serial,RevocationTime:now.Add(-time.Minute),ReasonCode:1}},big.NewInt(2),now.Add(-time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	if _,err:=InspectCertificateRevocationList(issuer,revoked,now); err!=nil { t.Fatalf("valid revoked CRL rejected: %v",err) }
	if _,err:=ValidateCertificateRevocation(leaf,issuer,revoked,now); err==nil { t.Fatal("revoked leaf accepted") }
	if _,err:=InspectCertificateRevocationList(issuer,[]byte("bad"),now); err==nil { t.Fatal("malformed CRL accepted") }
}

func TestValidateIdentityCertificateWithCRL(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root,err:=GenerateRootCA(now); if err!=nil { t.Fatal(err) }
	intermediateRequest,err:=GenerateIntermediateCSR(); if err!=nil { t.Fatal(err) }
	intermediate,err:=SignIntermediateCSR(root.CertificatePEM,root.PrivateKeyPEM,intermediateRequest.CSRPEM,now); if err!=nil { t.Fatal(err) }
	identity:=Identity{Purpose:PurposeInternalServiceServer,Service:"nats",DeploymentID:"deployment-01",NodeID:"master-01",IPAddresses:[]string{"127.0.0.1"}}
	request,err:=GenerateServiceCSR(identity); if err!=nil { t.Fatal(err) }
	leaf,err:=IssueServiceCertificate(intermediate,intermediateRequest.PrivateKeyPEM,request.CSRPEM,identity,now); if err!=nil { t.Fatal(err) }
	chain:=append(append([]byte(nil),leaf...),intermediate...)
	crl,err:=CreateCertificateRevocationList(intermediate,intermediateRequest.PrivateKeyPEM,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	if _,_,err:=ValidateIdentityCertificateWithCRL(chain,request.PrivateKeyPEM,root.CertificatePEM,crl,identity,now); err!=nil {
		t.Fatalf("non-revoked identity rejected: %v",err)
	}
	cert,err:=parseSingleCertificate(leaf,"test leaf"); if err!=nil { t.Fatal(err) }
	revoked,err:=CreateCertificateRevocationList(intermediate,intermediateRequest.PrivateKeyPEM,
		[]RevokedCertificate{{SerialNumber:cert.SerialNumber,RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(2),now.Add(-time.Minute),now.Add(time.Hour))
	if err!=nil { t.Fatal(err) }
	if _,_,err:=ValidateIdentityCertificateWithCRL(chain,request.PrivateKeyPEM,root.CertificatePEM,revoked,identity,now); err==nil {
		t.Fatal("revoked internal identity accepted")
	}
	if _,_,err:=ValidateIdentityCertificateWithCRL(chain,request.PrivateKeyPEM,root.CertificatePEM,nil,identity,now); err==nil {
		t.Fatal("internal identity accepted without a CRL")
	}
}

func TestExpiredCRLCanBeInspectedOnlyForControlledUpdate(t *testing.T) {
	now, issuer, key, _, _ := newRevocationFixture(t)
	crl, err := CreateCertificateRevocationList(issuer,key,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	expiredAt:=now.Add(2*time.Minute)
	if _,err:=InspectCertificateRevocationList(issuer,crl,expiredAt); err==nil {
		t.Fatal("expired CRL was accepted for runtime validation")
	}
	meta,err:=InspectCertificateRevocationListForUpdate(issuer,crl,expiredAt)
	if err!=nil { t.Fatalf("signature-valid stale CRL rejected for controlled recovery: %v",err) }
	if meta.Number!="1" || !meta.NextUpdate.Equal(now.Add(time.Minute)) {
		t.Fatalf("unexpected stale CRL metadata: %#v",meta)
	}
}

func TestListRevokedCertificateSerialsRequiresVerifiedCurrentCRL(t *testing.T) {
	now, issuer, key, _, serial := newRevocationFixture(t)
	current, err := CreateCertificateRevocationList(issuer, key,
		[]RevokedCertificate{{SerialNumber: serial, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}},
		big.NewInt(1), now.Add(-time.Minute), now.Add(time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	serials, metadata, err := ListRevokedCertificateSerials(issuer, current, now)
	if err != nil {
		t.Fatalf("list serials from valid current CRL: %v", err)
	}
	if metadata.Number != "1" || metadata.RevokedCount != 1 || len(serials) != 1 || serials[0] != serial.Text(16) {
		t.Fatalf("unexpected verified CRL serial snapshot: %#v %#v", serials, metadata)
	}
	if _, _, err := ListRevokedCertificateSerials(issuer, []byte("not a CRL"), now); err == nil {
		t.Fatal("malformed CRL serial list was accepted")
	}
	if _, _, err := ListRevokedCertificateSerials(issuer, current, now.Add(2*time.Hour)); err == nil {
		t.Fatal("stale CRL serial list was accepted")
	}
}
