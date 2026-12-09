package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func validTestPKIRevocationRecord(now time.Time) setupPKIRevocationRecord {
	return setupPKIRevocationRecord{
		OperationID:"0123456789abcdef0123456789abcdef",
		Target:setupOperationTarget{Host:"master.example.test",Port:22,Username:"admin",Fingerprint:"SHA256:known-host-key"},
		Slot:"nats-server",SerialNumber:"ABCDEF",FingerprintSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ExpectedCRLNumber:"7",ReasonCode:1,
		ReviewDigestSHA256:"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		ApprovalPhraseSHA256:"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		ExpiresAt:now.Add(15*time.Minute),State:"approval_pending",CreatedAt:now,UpdatedAt:now,
	}
}

func TestSetupPKIRevocationJournalPersistsPrivateBoundReview(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root:=t.TempDir()
	store,err:=openSetupPKIRevocationJournalStoreAt(root)
	if err!=nil { t.Fatal(err) }
	record:=validTestPKIRevocationRecord(now)
	if err:=store.upsert(record); err!=nil { t.Fatal(err) }
	reopened,err:=openSetupPKIRevocationJournalStoreAt(root)
	if err!=nil { t.Fatal(err) }
	got,ok:=reopened.get(record.OperationID)
	if !ok || got.ReviewDigestSHA256!=record.ReviewDigestSHA256 || got.ExpectedCRLNumber!="7" {
		t.Fatalf("revocation review did not persist: %#v, found=%v",got,ok)
	}
	info,err:=os.Stat(filepath.Join(root,"Euryphos","Setup","pki-revocations.json"))
	if err!=nil { t.Fatal(err) }
	if info.Mode().Perm()!=0600 { t.Fatalf("journal mode=%04o, want 0600",info.Mode().Perm()) }
}

func TestSetupPKIRevocationJournalMarksInterruptedExecutionForInspection(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	root:=t.TempDir()
	store,err:=openSetupPKIRevocationJournalStoreAt(root)
	if err!=nil { t.Fatal(err) }
	record:=validTestPKIRevocationRecord(now)
	approved:=now.Add(time.Minute)
	started:=now.Add(2*time.Minute)
	record.State="running"
	record.ApprovedAt=&approved
	record.StartedAt=&started
	if err:=store.upsert(record); err!=nil { t.Fatal(err) }
	reopened,err:=openSetupPKIRevocationJournalStoreAt(root)
	if err!=nil { t.Fatal(err) }
	got,ok:=reopened.get(record.OperationID)
	if !ok || got.State!="needs_inspection" || got.StartedAt==nil || got.ApprovedAt==nil {
		t.Fatalf("interrupted revocation was not marked for inspection: %#v",got)
	}
}

func TestSetupPKIRevocationJournalRejectsInvalidReviewBindings(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	cases:=map[string]func(*setupPKIRevocationRecord){
		"unsupported slot":func(r *setupPKIRevocationRecord){r.Slot="../../etc/passwd"},
		"bad serial":func(r *setupPKIRevocationRecord){r.SerialNumber="0"},
		"bad fingerprint":func(r *setupPKIRevocationRecord){r.FingerprintSHA256="not-a-fingerprint"},
		"bad CRL number":func(r *setupPKIRevocationRecord){r.ExpectedCRLNumber="0"},
		"bad reason":func(r *setupPKIRevocationRecord){r.ReasonCode=7},
		"remove from CRL":func(r *setupPKIRevocationRecord){r.ReasonCode=8},
		"excessive review lifetime":func(r *setupPKIRevocationRecord){r.ExpiresAt=r.CreatedAt.Add(time.Hour)},
		"missing approval":func(r *setupPKIRevocationRecord){r.State="approved"},
	}
	for name,mutate:=range cases {
		t.Run(name,func(t *testing.T){
			record:=validTestPKIRevocationRecord(now)
			mutate(&record)
			if err:=validateSetupPKIRevocationRecord(record); err==nil { t.Fatal("invalid revocation record accepted") }
		})
	}
}

func TestSetupPKIRevocationJournalAcceptsOnlyBoundRetiredEndpointIdentity(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	record:=validTestPKIRevocationRecord(now)
	record.Slot="endpoint-device"
	record.DeviceID="12345678-1234-4234-8234-123456789abc"
	record.RotationID="abcdef01-2345-4678-9abc-def012345678"
	record.CertificateChainSHA256="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err:=validateSetupPKIRevocationRecord(record); err!=nil { t.Fatalf("complete retired endpoint record rejected: %v",err) }
	for name,mutate:=range map[string]func(*setupPKIRevocationRecord){
		"missing device":func(r *setupPKIRevocationRecord){r.DeviceID=""},
		"bad rotation":func(r *setupPKIRevocationRecord){r.RotationID="not-a-uuid"},
		"missing chain digest":func(r *setupPKIRevocationRecord){r.CertificateChainSHA256=""},
	} {
		t.Run(name,func(t *testing.T){candidate:=record; mutate(&candidate); if err:=validateSetupPKIRevocationRecord(candidate); err==nil { t.Fatal("unbound retired endpoint record accepted") }})
	}
}

func TestSetupPKIRevocationJournalRejectsSymlinkedJournal(t *testing.T) {
	root:=t.TempDir()
	base:=filepath.Join(root,"Euryphos")
	dir:=filepath.Join(base,"Setup")
	if err:=os.MkdirAll(dir,0700); err!=nil { t.Fatal(err) }
	target:=filepath.Join(root,"target.json")
	if err:=os.WriteFile(target,[]byte("{}"),0600); err!=nil { t.Fatal(err) }
	if err:=os.Symlink(target,filepath.Join(dir,"pki-revocations.json")); err!=nil { t.Fatal(err) }
	if _,err:=openSetupPKIRevocationJournalStoreAt(root); err==nil { t.Fatal("symlinked revocation journal was accepted") }
}
