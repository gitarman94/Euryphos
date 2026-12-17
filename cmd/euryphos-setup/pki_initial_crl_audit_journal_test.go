package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func validSetupPKIBootstrapCRLAuditJournalRecord(now time.Time) setupPKIBootstrapCRLAuditJournalRecord {
	operationID := "0123456789abcdef0123456789abcdef"
	target := setupOperationTarget{
		Host: "master.example.test", Port: 22, Username: "admin",
		Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	started := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(operationID, "started"),
		OperationID: operationID, Phase: "started", Action: "crl.initialization",
		TargetHost: target.Host, HostKeyFingerprint: target.Fingerprint,
		PriorCRLNumber: "0", OccurredAt: now.Format(time.RFC3339Nano), Outcome: "started",
	}
	return setupPKIBootstrapCRLAuditJournalRecord{
		OperationID: operationID, DeploymentID: "deployment-test", MasterNodeID: "master-test",
		Target: target, StartedEvent: started, State: "authorizing", CreatedAt: now, UpdatedAt: now,
	}
}

func TestSetupPKIBootstrapCRLAuditJournalPersistsOnlyNonSecretBoundState(t *testing.T) {
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Nanosecond)
	record := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := store.upsert(record); err != nil {
		t.Fatalf("persist initial-CRL audit record: %v", err)
	}

	path := filepath.Join(root, "Euryphos", "Setup", "pki-initial-crl-audits.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm() != 0600 {
			t.Fatalf("journal permissions=%04o, want 0600", info.Mode().Perm())
		}
		for _, dir := range []string{filepath.Dir(filepath.Dir(path)), filepath.Dir(path)} {
			info, err := os.Stat(dir)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0700 {
				t.Fatalf("journal directory %q permissions=%04o, want 0700", dir, info.Mode().Perm())
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const bearer = "do-not-persist-this-bootstrap-bearer-0123456789"
	if strings.Contains(string(data), bearer) || strings.Contains(string(data), "proof_token") ||
		strings.Contains(string(data), "audit_token") {
		t.Fatal("initial-CRL audit journal contains bearer-token material")
	}

	reopened, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatalf("reopen durable audit journal after simulated process restart: %v", err)
	}
	got, found := reopened.get(record.OperationID)
	if !found || got.State != "authorizing" || got.StartedEvent != record.StartedEvent ||
		got.Target != record.Target || got.DeploymentID != record.DeploymentID {
		t.Fatalf("reopened audit operation lost its durable operation/target/start event: found=%t record=%+v", found, got)
	}
	pending, found, err := reopened.pendingForTarget(targetState{
		Host: record.Target.Host, Port: record.Target.Port, Username: record.Target.Username,
		Fingerprint: record.Target.Fingerprint,
	})
	if err != nil || !found || pending.OperationID != record.OperationID {
		t.Fatalf("pending same-target audit was not recoverable: found=%t record=%+v err=%v", found, pending, err)
	}
}

func TestSetupPKIBootstrapCRLAuditJournalRejectsChangedTargetAndInvalidEvents(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Nanosecond)
	record := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	wrongTarget := targetState{
		Host: record.Target.Host, Port: record.Target.Port, Username: record.Target.Username,
		Fingerprint: "SHA256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.pendingForTarget(wrongTarget); err == nil || found {
		t.Fatalf("pending audit was offered to a different approved SSH fingerprint: found=%t err=%v", found, err)
	}

	invalid := record
	invalid.StartedEvent.TargetHost = "other.example.test"
	if err := validateSetupPKIBootstrapCRLAuditJournalRecord(invalid); err == nil {
		t.Fatal("journal accepted a started event for another target")
	}
	invalid = record
	invalid.StartedEvent.OperationID = strings.Repeat("b", 32)
	if err := validateSetupPKIBootstrapCRLAuditJournalRecord(invalid); err == nil {
		t.Fatal("journal accepted an event for another operation")
	}
}

func TestSetupPKIBootstrapCRLAuditJournalRejectsSymlinkAndUnsupportedState(t *testing.T) {
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	record := validSetupPKIBootstrapCRLAuditJournalRecord(time.Now().UTC())
	record.State = "unknown-state"
	if err := store.upsert(record); err == nil {
		t.Fatal("journal accepted an unsupported operation state")
	}

	path := filepath.Join(root, "Euryphos", "Setup", "pki-initial-crl-audits.json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	target := filepath.Join(root, "outside.json")
	if err := os.WriteFile(target, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root); err == nil {
		t.Fatal("journal accepted a symlinked state file")
	}
}


func TestSetupPKIBootstrapCRLAuditJournalAllowsOnlyMasterTimeAnchoringBeforeStart(t *testing.T) {
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Nanosecond)
	record := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}

	// Master returns the capability creation time. Setup may anchor the
	// started event to that time while the operation is still authorizing.
	record.StartedEvent.OccurredAt = now.Add(time.Second).Format(time.RFC3339Nano)
	record.UpdatedAt = now.Add(time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("Master-time anchoring before start receipt was rejected: %v", err)
	}
	record.State = "started"
	record.UpdatedAt = now.Add(2 * time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("advance to accepted started receipt: %v", err)
	}

	mutated := record
	mutated.StartedEvent.OccurredAt = now.Add(3 * time.Second).Format(time.RFC3339Nano)
	mutated.UpdatedAt = now.Add(3 * time.Second)
	if err := store.upsert(mutated); err == nil {
		t.Fatal("journal accepted a changed started-event timestamp after the start receipt")
	}
}

func TestSetupPKIBootstrapCRLAuditJournalAllowsOnlyUnknownResultReconciliation(t *testing.T) {
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Nanosecond)
	record := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}
	record.State = "started"
	record.UpdatedAt = now.Add(time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}
	unknown := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(record.OperationID, "result"),
		OperationID: record.OperationID, Phase: "result", Action: "crl.initialization",
		TargetHost: record.Target.Host, HostKeyFingerprint: record.Target.Fingerprint,
		PriorCRLNumber: "0", OccurredAt: now.Add(2 * time.Second).Format(time.RFC3339Nano),
		Outcome: "unknown",
	}
	record.ResultEvent = &unknown
	record.State = "result_pending"
	record.UpdatedAt = now.Add(2 * time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("persist unknown result before central submission: %v", err)
	}

	tampered := record
	changedUnknown := *record.ResultEvent
	changedUnknown.OccurredAt = now.Add(3 * time.Second).Format(time.RFC3339Nano)
	tampered.ResultEvent = &changedUnknown
	tampered.UpdatedAt = now.Add(3 * time.Second)
	if err := store.upsert(tampered); err == nil {
		t.Fatal("journal accepted mutation of a durable unknown-result event")
	}

	reconciled := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(record.OperationID, "reconciled"),
		OperationID: record.OperationID, Phase: "reconciled", Action: "crl.initialization",
		TargetHost: record.Target.Host, HostKeyFingerprint: record.Target.Fingerprint,
		PriorCRLNumber: "0", ResultCRLNumber: "1",
		OccurredAt: now.Add(4 * time.Second).Format(time.RFC3339Nano), Outcome: "success",
	}
	record.ResultEvent = &reconciled
	record.State = "reconciliation_pending"
	record.UpdatedAt = now.Add(4 * time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("allow the one permitted unknown-result reconciliation: %v", err)
	}
	record.State = "completed"
	record.UpdatedAt = now.Add(5 * time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("complete an accepted reconciliation receipt: %v", err)
	}

	tampered = record
	changedReconciled := *record.ResultEvent
	changedReconciled.ResultCRLNumber = "2"
	tampered.ResultEvent = &changedReconciled
	tampered.UpdatedAt = now.Add(6 * time.Second)
	if err := store.upsert(tampered); err == nil {
		t.Fatal("journal accepted mutation of a completed reconciliation event")
	}
}


func TestSetupPKIBootstrapCRLAuditJournalAllowsDirectReconciliationAfterLostResult(t *testing.T) {
	root := t.TempDir()
	store, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Nanosecond)
	record := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}
	record.State = "started"
	record.UpdatedAt = now.Add(time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatal(err)
	}

	// The CRL helper may finish durably while Setup is terminated before it
	// journals or submits the result receipt. On restart, the verified CRL #1
	// permits one direct reconciled-success event under the original operation.
	reconciled := setupPKIAuditEvent{
		EventID: setupPKIAuditEventID(record.OperationID, "reconciled"),
		OperationID: record.OperationID, Phase: "reconciled", Action: "crl.initialization",
		TargetHost: record.Target.Host, HostKeyFingerprint: record.Target.Fingerprint,
		PriorCRLNumber: "0", ResultCRLNumber: "1",
		OccurredAt: now.Add(2 * time.Second).Format(time.RFC3339Nano), Outcome: "success",
	}
	record.ResultEvent = &reconciled
	record.State = "reconciliation_pending"
	record.UpdatedAt = now.Add(2 * time.Second)
	if err := store.upsert(record); err != nil {
		t.Fatalf("direct lost-result reconciliation was rejected: %v", err)
	}

	// The accepted reconciliation must survive a process restart and then
	// advance monotonically to completed without changing the event.
	reopened, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	recovered, found := reopened.get(record.OperationID)
	if !found || recovered.State != "reconciliation_pending" ||
		recovered.ResultEvent == nil || *recovered.ResultEvent != reconciled {
		t.Fatal("direct lost-result reconciliation was not durably recovered")
	}
	recovered.State = "completed"
	recovered.UpdatedAt = now.Add(3 * time.Second)
	if err := reopened.upsert(recovered); err != nil {
		t.Fatalf("complete the durably reconciled audit: %v", err)
	}

	// A direct reconciliation is not allowed before Master accepted the start
	// receipt, nor when its claimed CRL number is not a positive decimal.
	earlyRoot := t.TempDir()
	early, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(earlyRoot)
	if err != nil {
		t.Fatal(err)
	}
	earlyRecord := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := early.upsert(earlyRecord); err != nil {
		t.Fatal(err)
	}
	earlyRecord.ResultEvent = &reconciled
	earlyRecord.State = "reconciliation_pending"
	earlyRecord.UpdatedAt = now.Add(2 * time.Second)
	if err := early.upsert(earlyRecord); err == nil {
		t.Fatal("journal accepted direct reconciliation before the start receipt")
	}

	invalidRoot := t.TempDir()
	invalid, err := openSetupPKIBootstrapCRLAuditJournalStoreAt(invalidRoot)
	if err != nil {
		t.Fatal(err)
	}
	invalidRecord := validSetupPKIBootstrapCRLAuditJournalRecord(now)
	if err := invalid.upsert(invalidRecord); err != nil {
		t.Fatal(err)
	}
	invalidRecord.State = "started"
	invalidRecord.UpdatedAt = now.Add(time.Second)
	if err := invalid.upsert(invalidRecord); err != nil {
		t.Fatal(err)
	}
	invalidReconciliation := reconciled
	invalidReconciliation.ResultCRLNumber = "0"
	invalidRecord.ResultEvent = &invalidReconciliation
	invalidRecord.State = "reconciliation_pending"
	invalidRecord.UpdatedAt = now.Add(2 * time.Second)
	if err := invalid.upsert(invalidRecord); err == nil {
		t.Fatal("journal accepted lost-result reconciliation without a positive CRL number")
	}
}
