package main

import (
	"strings"
	"testing"
	"time"
)

func TestSetupPKIRevocationApprovalMaterialBindsTargetCertificateAndCRL(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	payload:=setupPKIRevocationDigestPayload{
		OperationID:"0123456789abcdef0123456789abcdef",
		Target:setupOperationTarget{Host:"master.example.test",Port:22,Username:"admin",Fingerprint:"SHA256:host-key"},
		Slot:"nats-server",SerialNumber:"ABCD",FingerprintSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpectedCRLNumber:"9",ReasonCode:1,ExpiresAt:now.Add(15*time.Minute),
	}
	digest,phrase,phraseHash,err:=setupPKIRevocationApprovalMaterial(payload)
	if err!=nil { t.Fatal(err) }
	if len(digest)!=64 || len(phraseHash)!=64 || phrase!="REVOKE EURYPHOS CERTIFICATE ABCD ON master.example.test REVIEW 0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected approval material: %q %q %q",digest,phrase,phraseHash)
	}
	changed:=payload; changed.ExpectedCRLNumber="10"
	changedDigest,_,_,err:=setupPKIRevocationApprovalMaterial(changed)
	if err!=nil { t.Fatal(err) }
	if changedDigest==digest { t.Fatal("review digest did not bind the CRL number") }
	changed=payload; changed.Target.Fingerprint="SHA256:different-host"
	changedDigest,_,_,err=setupPKIRevocationApprovalMaterial(changed)
	if err!=nil { t.Fatal(err) }
	if changedDigest==digest { t.Fatal("review digest did not bind the verified SSH host key") }
}

func TestValidatePKIRevocationReviewAgainstFreshInventory(t *testing.T) {
	record:=validTestPKIRevocationRecord(time.Date(2026,12,1,12,0,0,0,time.UTC))
	inventory:=setupPKIInventory{CRLStatus:"current",CRLNumber:record.ExpectedCRLNumber,
		Certificates:[]setupPKIInventoryCertificate{{Slot:record.Slot,Status:"installed",RevocationStatus:"not_revoked",
			SerialNumber:record.SerialNumber,FingerprintSHA256:record.FingerprintSHA256}}}
	if err:=validatePKIRevocationReviewAgainstInventory(record,inventory); err!=nil { t.Fatalf("valid inventory rejected: %v",err) }
	inventory.CRLNumber="8"
	if err:=validatePKIRevocationReviewAgainstInventory(record,inventory); err==nil { t.Fatal("changed CRL number was accepted") }
	inventory.CRLNumber=record.ExpectedCRLNumber
	inventory.Certificates[0].FingerprintSHA256="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err:=validatePKIRevocationReviewAgainstInventory(record,inventory); err==nil { t.Fatal("changed certificate fingerprint was accepted") }
	inventory.Certificates[0].FingerprintSHA256=record.FingerprintSHA256
	inventory.Certificates[0].RevocationStatus="revoked"
	if err:=validatePKIRevocationReviewAgainstInventory(record,inventory); err==nil { t.Fatal("already-revoked certificate was accepted for a new review") }
	inventory.Certificates[0].RevocationStatus="not_revoked"
	inventory.CRLStatus="stale"
	if err:=validatePKIRevocationReviewAgainstInventory(record,inventory); err==nil { t.Fatal("stale CRL was accepted for revocation") }
}

func TestDecimalGreaterThanRequiresStrictlyIncreasingPositiveValues(t *testing.T) {
	for _,tc:=range []struct{candidate,baseline string;want bool}{
		{"2","1",true},{"10","9",true},{"1","1",false},{"1","2",false},{"0","0",false},{"invalid","1",false},
	} {
		if got:=decimalGreaterThan(tc.candidate,tc.baseline); got!=tc.want {
			t.Errorf("decimalGreaterThan(%q,%q)=%v, want %v",tc.candidate,tc.baseline,got,tc.want)
		}
	}
}

func TestSetupPKIRevocationApprovalMaterialBindsRetiredEndpointIdentity(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	payload:=setupPKIRevocationDigestPayload{OperationID:"0123456789abcdef0123456789abcdef",Target:setupOperationTarget{Host:"master.example.test",Port:22,Username:"admin",Fingerprint:"SHA256:host-key"},Slot:"endpoint-device",DeviceID:"12345678-1234-4234-8234-123456789abc",RotationID:"abcdef01-2345-4678-9abc-def012345678",CertificateChainSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",SerialNumber:"ABCD",FingerprintSHA256:"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",ExpectedCRLNumber:"9",ReasonCode:1,ExpiresAt:now.Add(15*time.Minute)}
	digest,phrase,_,err:=setupPKIRevocationApprovalMaterial(payload); if err!=nil { t.Fatal(err) }
	if !strings.Contains(phrase,payload.DeviceID) || !strings.Contains(phrase,payload.RotationID) { t.Fatal("typed approval phrase must name the exact endpoint and rotation UUIDs") }
	changed:=payload; changed.DeviceID="12345678-1234-4234-8234-123456789abd"
	changedDigest,_,_,err:=setupPKIRevocationApprovalMaterial(changed); if err!=nil { t.Fatal(err) }; if changedDigest==digest { t.Fatal("review digest did not bind device UUID") }
	changed=payload; changed.RotationID="abcdef01-2345-4678-9abc-def012345679"
	changedDigest,_,_,err=setupPKIRevocationApprovalMaterial(changed); if err!=nil { t.Fatal(err) }; if changedDigest==digest { t.Fatal("review digest did not bind rotation UUID") }
	changed=payload; changed.CertificateChainSHA256="cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	changedDigest,_,_,err=setupPKIRevocationApprovalMaterial(changed); if err!=nil { t.Fatal(err) }; if changedDigest==digest { t.Fatal("review digest did not bind the certificate chain") }
}
