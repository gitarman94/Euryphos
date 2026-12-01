package main

import (
	"os"
	"strings"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func testSetupRenewalRecord() setupPKIRenewalRecord {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	return setupPKIRenewalRecord{
		OperationID: "0123456789abcdef0123456789abcdef",
		Identity: pki.Identity{Purpose:pki.PurposeBrowserHTTPS,Service:"master",DNSNames:[]string{"console.example.test"}},
		Target: setupOperationTarget{Host:"master.example.test",Port:22,Username:"root",Fingerprint:"SHA256:trusted-host-key"},
		State:"prepared",
		PreviousFingerprintSHA256:"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		PreviousCertificate:pki.CertificateMetadata{
			FingerprintSHA256:"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			SerialNumber:"1",NotBefore:now.Add(-time.Hour),NotAfter:now.Add(24*time.Hour),
		},
		CreatedAt:now,UpdatedAt:now,
	}
}

func TestSetupPKIRenewalJournalPersistsAndReloadsWithoutSecrets(t *testing.T) {
	configDir:=t.TempDir()
	store,err:=openSetupPKIRenewalJournalStoreAt(configDir)
	if err!=nil {t.Fatal(err)}
	record:=testSetupRenewalRecord()
	if err:=store.upsert(record);err!=nil {t.Fatal(err)}
	path:=filepath.Join(configDir,"Euryphos","Setup","pki-renewals.json")
	info,err:=os.Stat(path);if err!=nil {t.Fatal(err)}
	if info.Mode().Perm()!=0600 {t.Fatalf("journal mode=%04o",info.Mode().Perm())}
	raw,err:=os.ReadFile(path);if err!=nil {t.Fatal(err)}
	for _,secret:=range []string{"PRIVATE KEY","password","passphrase"} {
		if strings.Contains(string(raw),secret) {t.Fatalf("journal contains unexpected secret marker %q",secret)}
	}
	reloaded,err:=openSetupPKIRenewalJournalStoreAt(configDir);if err!=nil {t.Fatal(err)}
	got,ok:=reloaded.get(record.OperationID)
	if !ok || got.State!="prepared" || got.Target.Fingerprint!=record.Target.Fingerprint {t.Fatalf("reloaded renewal record mismatch: %#v",got)}
}

func TestSetupPKIRenewalJournalRejectsInvalidAndDuplicateRecords(t *testing.T) {
	configDir:=t.TempDir()
	store,err:=openSetupPKIRenewalJournalStoreAt(configDir);if err!=nil {t.Fatal(err)}
	record:=testSetupRenewalRecord()
	invalid:=record;invalid.OperationID="../escape"
	if err:=store.upsert(invalid);err==nil {t.Fatal("invalid operation ID accepted")}
	if err:=store.upsert(record);err!=nil {t.Fatal(err)}
	if err:=store.upsert(record);err!=nil {t.Fatalf("idempotent journal update failed: %v",err)}
	if len(store.list())!=1 {t.Fatal("journal did not keep one operation per operation ID")}
}


func TestSetupPKIRenewalJournalReconcilesApprovalOnlyWithLocalIntent(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupPKIRenewalJournalStoreAt(configDir)
	if err != nil { t.Fatal(err) }
	record := testSetupRenewalRecord()
	record.State = "staged"
	record.CandidateCertificate = &pki.CertificateMetadata{
		FingerprintSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		SerialNumber: "2",
		NotBefore: record.CreatedAt.Add(-time.Hour),
		NotAfter: record.CreatedAt.Add(48*time.Hour),
	}
	if err := store.upsert(record); err != nil { t.Fatal(err) }
	now := record.CreatedAt.Add(2*time.Hour)
	if err := store.update(record.OperationID, func(current *setupPKIRenewalRecord) error {
		current.State = "approval_pending"
		current.ApprovalIntentAt = &now
		return nil
	}); err != nil { t.Fatal(err) }
	if err := store.update(record.OperationID, func(current *setupPKIRenewalRecord) error {
		current.State = "approved"
		current.ApprovedAt = &now
		current.ApprovalDigestSHA256 = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
		return nil
	}); err != nil { t.Fatal(err) }
	reloaded, err := openSetupPKIRenewalJournalStoreAt(configDir)
	if err != nil { t.Fatal(err) }
	got, ok := reloaded.get(record.OperationID)
	if !ok || got.State != "approved" || got.ApprovalIntentAt == nil || got.ApprovedAt == nil {
		t.Fatalf("durable approval state was not recovered: %#v", got)
	}
}

func TestSetupPKIRenewalJournalRequiresApprovalIntentAndCandidate(t *testing.T) {
	record:=testSetupRenewalRecord()
	record.State="approved"
	now:=time.Now().UTC()
	record.ApprovedAt=&now
	record.ApprovalDigestSHA256="0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if err:=validateSetupPKIRenewalRecord(record);err==nil {t.Fatal("approved record without approval intent/candidate accepted")}
	record.State="approval_pending"
	record.ApprovalIntentAt=&now
	record.CandidateCertificate=&pki.CertificateMetadata{
		FingerprintSHA256:"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		SerialNumber:"2",NotBefore:now.Add(-time.Hour),NotAfter:now.Add(48*time.Hour),
	}
	if err:=validateSetupPKIRenewalRecord(record);err!=nil {t.Fatalf("valid approval intent rejected: %v",err)}
}

func TestSetupRenewalJournalRecoversInterruptedCSRPreparationFromRemoteInspection(t *testing.T) {
	configDir := t.TempDir()
	store, err := openSetupPKIRenewalJournalStoreAt(configDir)
	if err != nil { t.Fatal(err) }
	record := testSetupRenewalRecord()
	record.State = "preparing"
	record.PreviousFingerprintSHA256 = ""
	record.PreviousCertificate = pki.CertificateMetadata{}
	if err := store.upsert(record); err != nil { t.Fatal(err) }
	metadata := pki.CertificateMetadata{
		FingerprintSHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		SerialNumber: "1", NotBefore: record.CreatedAt.Add(-time.Hour), NotAfter: record.CreatedAt.Add(24*time.Hour),
	}
	inspection := setupRenewalInspection{
		OperationID: record.OperationID, Identity: record.Identity, CreatedAt: record.CreatedAt,
		PreviousFingerprintSHA256: metadata.FingerprintSHA256, ActiveCertificate: &metadata,
		ActiveMatches: true, State: "prepared",
		CSRPEM: "-----BEGIN CERTIFICATE REQUEST-----\npublic-csr\n-----END CERTIFICATE REQUEST-----",
	}
	app := &setupApp{renewalJournal: store}
	if err := app.reconcileLeafRenewalRecord(record.OperationID, inspection); err != nil { t.Fatal(err) }
	got, ok := store.get(record.OperationID)
	if !ok || got.State != "prepared" || got.PreviousFingerprintSHA256 != metadata.FingerprintSHA256 ||
		got.PreviousCertificate.FingerprintSHA256 != metadata.FingerprintSHA256 {
		t.Fatalf("interrupted CSR preparation was not reconciled: %#v", got)
	}
}


func TestSetupPKIRenewalJournalValidatesActivationReceiptBindings(t *testing.T) {
	record := testSetupRenewalRecord()
	now := record.CreatedAt.Add(2 * time.Hour)
	record.State = "activation_pending"
	record.CandidateCertificate = &pki.CertificateMetadata{
		FingerprintSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		SerialNumber: "2",
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(48 * time.Hour),
	}
	record.ApprovalIntentAt = &now
	record.ApprovedAt = &now
	record.ApprovalDigestSHA256 = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
	record.Activation = &pki.PendingLeafActivation{
		Version: 1,
		OperationID: record.OperationID,
		Identity: record.Identity,
		PreviousFingerprintSHA256: record.PreviousFingerprintSHA256,
		CandidateFingerprintSHA256: record.CandidateCertificate.FingerprintSHA256,
		ApprovalDigestSHA256: record.ApprovalDigestSHA256,
		State: "prepared",
		CreatedAt: now,
		UpdatedAt: now,
		Detail: "Prepared but not switched.",
	}
	if err := validateSetupPKIRenewalRecord(record); err != nil {
		t.Fatalf("valid activation-pending record rejected: %v", err)
	}

	activated := record
	activated.State = "activated"
	activationCopy := *record.Activation
	activated.Activation = &activationCopy
	activated.Activation.State = "active"
	activated.Activation.UpdatedAt = now.Add(time.Minute)
	if err := validateSetupPKIRenewalRecord(activated); err != nil {
		t.Fatalf("valid activated record rejected: %v", err)
	}

	mismatched := activated
	mismatched.Activation = &activationCopy
	mismatched.Activation.CandidateFingerprintSHA256 = record.PreviousFingerprintSHA256
	if err := validateSetupPKIRenewalRecord(mismatched); err == nil {
		t.Fatal("activation receipt with mismatched candidate fingerprint accepted")
	}
	unapproved := record
	unapproved.ApprovedAt = nil
	if err := validateSetupPKIRenewalRecord(unapproved); err == nil {
		t.Fatal("activation state without a durable target approval receipt accepted")
	}
}
