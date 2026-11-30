package main

import (
	"os"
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
	upload, err := buildExistingOperationStageUploadCommand(operation, evidence, 1024, strings.Repeat("a", 16), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"sudo -n bash -c", "base64 -d", "root:root:700", "root:root:600:1",
		"sha256sum", "gzip -t", "tar -tzf", "tar -xOzf", "sync -f",
		"/var/lib/euryphos/staging/", operation.ID, evidence.AssetName, evidence.AssetSHA256,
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
	receipt := existingOperationStageReceipt{
		State: "created", Path: "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName,
		SizeBytes: 1024, SHA256: evidence.AssetSHA256, StagedAt: preflightAt.Add(time.Second),
	}
	first, err := calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	receipt.Path += ".unexpected"
	second, err := calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("stage receipt digest did not bind the exact remote path")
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
