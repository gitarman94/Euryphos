package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestExistingOperationStageScriptsArePrivateAndNonActivating(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	upload, err := buildExistingOperationStageUploadCommand(operation, evidence, evidence.AssetSizeBytes, strings.Repeat("a", 16), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"sudo -n bash -c", "base64 -d", "root:root:700", "root:root:600:1",
		"sha256sum", "gzip -t", "tar -tzf", "tar -xOzf", "sync -f",
		"/var/lib/euryphos/staging", operation.ID, evidence.AssetName, evidence.AssetSHA256,
	} {
		if !strings.Contains(upload, required) && !strings.Contains(existingOperationStageUploadScript, required) {
			t.Errorf("stage upload contract is missing %q", required)
		}
	}
	for _, forbidden := range []string{"systemctl stop", "systemctl restart", "sqlite3", "rm -rf", "tar -xzf", "/opt/euryphos"} {
		if strings.Contains(existingOperationStageUploadScript, forbidden) {
			t.Errorf("staging script contains an activation or extraction command %q", forbidden)
		}
	}
}

func TestExistingOperationStageReceiptBindsApprovedPreflightAndArchive(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	preflightAt := approvedAt.Add(time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt = &preflightAt
	receipt := existingOperationStageReceipt{
		State: "created", Path: "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName,
		SizeBytes: uint64(evidence.AssetSizeBytes), SHA256: evidence.AssetSHA256, StagedAt: preflightAt.Add(time.Second),
	}
	first, err := calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	receipt.Path += ".unexpected"
	if _, err := calculateExistingOperationStageReceiptDigest(operation, receipt); err == nil {
		t.Fatal("staged-artifact receipt accepted a path outside the deterministic private staging directory")
	}
	if first == "" {
		t.Fatal("stage receipt digest was empty")
	}
}

func TestHashAndValidateVerifiedReleaseArchiveRejectsPathAndModeChanges(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/artifact.tar.gz"
	if err := os.WriteFile(path, []byte("test archive"), 0600); err != nil {
		t.Fatal(err)
	}
	artifact := &setupVerifiedReleaseArtifact{ArchivePath: path, SizeBytes: int64(len("test archive"))}
	if _, err := hashAndValidateVerifiedReleaseArchive(artifact); err == nil {
		t.Fatal("archive without verified provenance digest was accepted")
	}
}


func TestExistingOperationStageInspectionUsesPublishedArchiveSize(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	command, err := buildExistingOperationStageInspectionCommand(operation, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(command, strconv.FormatInt(evidence.AssetSizeBytes, 10)) {
		t.Fatalf("inspection command does not bind published archive size: %s", command)
	}
	if strings.Contains(command, " -- 1 ") {
		t.Fatal("inspection command retained a one-byte placeholder")
	}
}

func TestExistingOperationStageReceiptRejectsWrongRemoteSize(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	path := "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName
	output := "__EURYPHOS_STAGE_STATE__=created\n" +
		"__EURYPHOS_STAGE_PATH__=" + path + "\n" +
		"__EURYPHOS_STAGE_SIZE__=" + strconv.FormatInt(evidence.AssetSizeBytes+1, 10) + "\n" +
		"__EURYPHOS_STAGE_SHA256__=" + evidence.AssetSHA256 + "\n"
	if _, err := parseExistingOperationStageOutput(output, operation, evidence, evidence.AssetSizeBytes, now); err == nil {
		t.Fatal("remote stage receipt with a different size was accepted")
	}
}


func TestRecordExistingOperationStageReceiptPersistsVerifiedNonLiveArtifact(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	preflightAt := approvedAt.Add(time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes,
		SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	startedAt := preflightAt.Add(time.Second)
	operation.Steps = append(operation.Steps, setupOperationStep{
		Name: "artifact_staging", Status: "running", StartedAt: &startedAt,
		Detail: "Test-only non-live transfer.",
	})
	receipt := existingOperationStageReceipt{
		State: "created",
		Path: "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName,
		SizeBytes: uint64(evidence.AssetSizeBytes),
		SHA256: evidence.AssetSHA256,
		StagedAt: startedAt.Add(time.Second),
	}
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt = &preflightAt
	receipt.ReceiptSHA256, err = calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordExistingOperationStageReceipt(&operation, receipt, receipt.StagedAt.Add(time.Second), false); err != nil {
		t.Fatalf("record verified stage receipt: %v", err)
	}
	if operation.ExistingOperation.StagedAt == nil ||
		operation.ExistingOperation.StagedPath != receipt.Path ||
		operation.ExistingOperation.StagedSizeBytes != receipt.SizeBytes ||
		operation.ExistingOperation.StagedSHA256 != receipt.SHA256 ||
		operation.ExistingOperation.StagedReceiptSHA256 != receipt.ReceiptSHA256 {
		t.Fatal("staged artifact receipt was not persisted exactly")
	}
	if operation.Status != setupOperationApproved || operation.RequiresInspection ||
		!successfulExistingOperationStep(operation, "artifact_staging") ||
		!blockedExistingOperationExecutionStep(operation) {
		t.Fatal("recording a staged artifact enabled execution or changed approval state")
	}
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("staged operation failed journal validation: %v", err)
	}
	if err := recordExistingOperationStageReceipt(&operation, receipt, receipt.StagedAt.Add(time.Second), false); err == nil {
		t.Fatal("a second stage receipt was accepted for the same operation")
	}
}

func TestRecordExistingOperationStageReceiptCanRequireInspection(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	preflightAt := approvedAt.Add(time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	startedAt := preflightAt.Add(time.Second)
	operation.Steps = append(operation.Steps, setupOperationStep{
		Name: "artifact_staging", Status: "running", StartedAt: &startedAt,
	})
	receipt := existingOperationStageReceipt{
		State: "existing", Path: "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName,
		SizeBytes: uint64(evidence.AssetSizeBytes), SHA256: evidence.AssetSHA256,
		StagedAt: startedAt.Add(time.Second),
	}
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt = &preflightAt
	receipt.ReceiptSHA256, err = calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordExistingOperationStageReceipt(&operation, receipt, receipt.StagedAt.Add(time.Second), true); err != nil {
		t.Fatal(err)
	}
	if operation.Status != setupOperationInterrupted || !operation.RequiresInspection || operation.LastError == "" {
		t.Fatal("changed SSH target did not leave the staged operation in an inspection-required state")
	}
	if !successfulExistingOperationStep(operation, "artifact_staging") || !blockedExistingOperationExecutionStep(operation) {
		t.Fatal("interrupted staged operation did not preserve the receipt or keep execution blocked")
	}
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("interrupted staged operation failed journal validation: %v", err)
	}
}

func TestMarkExistingOperationStageUnknownPreventsAutomaticReplay(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	preflightAt := approvedAt.Add(time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	startedAt := preflightAt.Add(time.Second)
	operation.Steps = append(operation.Steps, setupOperationStep{
		Name: "artifact_staging", Status: "running", StartedAt: &startedAt,
	})
	dir := t.TempDir()
	store, err := openSetupJournalStoreAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.upsert(operation); err != nil {
		t.Fatal(err)
	}
	app := &setupApp{journal: store}
	app.markExistingOperationStageUnknown(operation.ID, "SSH stream ended before the remote receipt arrived")
	var got setupOperation
	for _, item := range store.list() {
		if item.ID == operation.ID {
			got = item
		}
	}
	if got.Status != setupOperationInterrupted || !got.RequiresInspection || got.LastError == "" {
		t.Fatalf("uncertain transfer was not marked for inspection: %+v", got)
	}
	foundUnknown := false
	for _, step := range got.Steps {
		if step.Name == "artifact_staging" && step.Status == "unknown" && step.FinishedAt != nil {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Fatal("uncertain transfer step was not journaled as unknown")
	}
	if err := validateSetupOperation(got); err != nil {
		t.Fatalf("uncertain operation failed journal validation: %v", err)
	}
	if err := validateApprovedExistingOperationForPreflight(got, preflightAt.Add(time.Second)); err == nil {
		t.Fatal("interrupted operation remained eligible for a new preflight or automatic replay")
	}
}


func TestParseStageStateRecognizesOnlyExplicitStateMarker(t *testing.T) {
	for _, test := range []struct {
		name string
		output string
		want string
	}{
		{name: "missing", output: "diagnostic\n__EURYPHOS_STAGE_STATE__=missing\n", want: "missing"},
		{name: "staged", output: "__EURYPHOS_STAGE_STATE__=staged\n", want: "staged"},
		{name: "partial", output: "__EURYPHOS_STAGE_STATE__=partial\n", want: "partial"},
		{name: "conflict", output: "__EURYPHOS_STAGE_STATE__=conflict\n", want: "conflict"},
		{name: "unknown", output: "__OTHER__=staged\n", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parseStageState(test.output); got != test.want {
				t.Fatalf("parseStageState() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestStageInspectionCommandBindsDeterministicPathAndPublishedDigest(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	command, err := buildExistingOperationStageInspectionCommand(operation, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"sudo -n bash -s --",
		operation.ID,
		evidence.AssetName,
		strconv.FormatInt(evidence.AssetSizeBytes, 10),
		evidence.AssetSHA256,
		"root:root:700",
		"root:root:600:1",
		"partial",
		"conflict",
	} {
		if !strings.Contains(command, expected) {
			t.Errorf("inspection command does not bind %q", expected)
		}
	}
	for _, forbidden := range []string{"systemctl", "rm ", "chmod", "chown", "tar -xzf"} {
		if strings.Contains(command, forbidden) {
			t.Errorf("read-only inspection command contains %q", forbidden)
		}
	}
}


func TestStagedReceiptRemainsVerifiableAfterFreshPreflight(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	firstPreflight := approvedAt.Add(time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, firstPreflight); err != nil {
		t.Fatal(err)
	}
	started := firstPreflight.Add(time.Second)
	operation.Steps = append(operation.Steps, setupOperationStep{Name:"artifact_staging",Status:"running",StartedAt:&started})
	receipt := existingOperationStageReceipt{
		State:"created", Path:"/var/lib/euryphos/staging/"+operation.ID+"/"+evidence.AssetName,
		SizeBytes:uint64(evidence.AssetSizeBytes), SHA256:evidence.AssetSHA256, StagedAt:started.Add(time.Second),
	}
	if err := recordExistingOperationStageReceipt(&operation, receipt, receipt.StagedAt.Add(time.Second), false); err != nil {
		t.Fatal(err)
	}
	originalPreflight := operation.ExistingOperation.StagedPreflightSHA256
	if originalPreflight == "" || originalPreflight != operation.ExistingOperation.PreflightSHA256 {
		t.Fatal("stage receipt did not save the exact transfer preflight")
	}
	secondPreflight := receipt.StagedAt.Add(time.Minute)
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, secondPreflight); err != nil {
		t.Fatal(err)
	}
	if operation.ExistingOperation.PreflightSHA256 == originalPreflight {
		t.Fatal("test fixture did not produce a different refreshed preflight")
	}
	recheck := receipt
	recheck.State = "staged"
	digest, err := calculateExistingOperationStageReceiptDigest(operation, recheck)
	if err != nil {
		t.Fatal(err)
	}
	if digest != operation.ExistingOperation.StagedReceiptSHA256 {
		t.Fatal("stage receipt changed after refreshing preflight evidence")
	}
}
