package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPayloadPreparationScriptIsPrivateAllowlistedAndNonActivating(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	preflightAt := now.Add(2 * time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	stagedAt := preflightAt.Add(time.Second)
	operation.ExistingOperation.StagedAt = &stagedAt
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt = &preflightAt
	operation.ExistingOperation.StagedPath = "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName
	operation.ExistingOperation.StagedSizeBytes = uint64(evidence.AssetSizeBytes)
	operation.ExistingOperation.StagedSHA256 = evidence.AssetSHA256
	stageDigest, err := calculateExistingOperationStageReceiptDigest(operation, existingOperationStageReceipt{
		State: "created", Path: operation.ExistingOperation.StagedPath,
		SizeBytes: uint64(evidence.AssetSizeBytes), SHA256: evidence.AssetSHA256, StagedAt: stagedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	operation.ExistingOperation.StagedReceiptSHA256 = stageDigest
	stageStep := setupOperationStep{Name: "artifact_staging", Status: "succeeded", StartedAt: &preflightAt, FinishedAt: &stagedAt}
	operation.Steps = append(operation.Steps, stageStep)
	command, err := buildExistingOperationPayloadPrepareCommand(operation, strings.Repeat("a", 16), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"sudo -n bash -s --", "tar -tvzf", "tar --no-same-owner --no-same-permissions",
		"root:root:700", "root:root:1", "chmod 0755", "chmod 0644",
		"euryphos-server", "euryphos.service", "LICENSE", "VERSION", "mv -Tn",
		"sha256sum", "sync -f", "payload",
	} {
		if !strings.Contains(command, required) {
			t.Errorf("payload preparation command is missing %q", required)
		}
	}
	for _, forbidden := range []string{"systemctl", "sqlite3", "/opt/euryphos", "systemctl stop", "systemctl restart"} {
		if strings.Contains(existingOperationPayloadPrepareScript, forbidden) {
			t.Errorf("non-live payload preparation contains activation command %q", forbidden)
		}
	}
	if strings.Contains(command, " -- 1 ") {
		t.Error("payload preparation command contains a placeholder archive size")
	}
}

func TestPayloadOutputParserAndReceiptDigestBindFourExactFiles(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	preflightAt := now.Add(2 * time.Minute)
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preflightAt); err != nil {
		t.Fatal(err)
	}
	stagedAt := preflightAt.Add(time.Second)
	operation.ExistingOperation.StagedAt = &stagedAt
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt = &preflightAt
	operation.ExistingOperation.StagedPath = "/var/lib/euryphos/staging/" + operation.ID + "/" + evidence.AssetName
	operation.ExistingOperation.StagedSizeBytes = uint64(evidence.AssetSizeBytes)
	operation.ExistingOperation.StagedSHA256 = evidence.AssetSHA256
	stageReceipt := existingOperationStageReceipt{
		State: "created", Path: operation.ExistingOperation.StagedPath,
		SizeBytes: uint64(evidence.AssetSizeBytes), SHA256: evidence.AssetSHA256, StagedAt: stagedAt,
	}
	operation.ExistingOperation.StagedReceiptSHA256, err = calculateExistingOperationStageReceiptDigest(operation, stageReceipt)
	if err != nil {
		t.Fatal(err)
	}
	operation.Steps = append(operation.Steps,
		setupOperationStep{Name: "artifact_staging", Status: "succeeded", StartedAt: &preflightAt, FinishedAt: &stagedAt},
		setupOperationStep{Name: "payload_preparation", Status: "running", StartedAt: &stagedAt},
	)
	output := "__EURYPHOS_PAYLOAD_STATE__=created\n" +
		"__EURYPHOS_PAYLOAD_PATH__=/var/lib/euryphos/staging/" + operation.ID + "/payload\n" +
		"__EURYPHOS_PAYLOAD_VERSION__=" + evidence.VersionTag + "\n" +
		"__EURYPHOS_PAYLOAD_SERVER_SIZE__=100000\n" +
		"__EURYPHOS_PAYLOAD_SERVER_SHA256__=" + strings.Repeat("1", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_SERVICE_SIZE__=2048\n" +
		"__EURYPHOS_PAYLOAD_SERVICE_SHA256__=" + strings.Repeat("2", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_LICENSE_SIZE__=1024\n" +
		"__EURYPHOS_PAYLOAD_LICENSE_SHA256__=" + strings.Repeat("3", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_VERSION_SIZE__="+strconv.Itoa(len(evidence.VersionTag)+1)+"\n" +
		"__EURYPHOS_PAYLOAD_VERSION_SHA256__=" + strings.Repeat("4", 64) + "\n"
	payloadPreflightAt := stagedAt.Add(time.Minute)
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, payloadPreflightAt); err != nil {
		t.Fatalf("fresh payload preflight: %v", err)
	}
	preparedAt := payloadPreflightAt.Add(time.Second)
	receipt, err := parseExistingOperationPayloadOutput(output, operation, preparedAt)
	if err != nil {
		t.Fatal(err)
	}
	operation.ExistingOperation.PayloadPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.PayloadPreflightAt = &payloadPreflightAt
	digest, err := calculateExistingOperationPayloadReceiptDigest(operation, receipt)
	if err != nil {
		t.Fatal(err)
	}
	receipt.ReceiptSHA256 = digest
	if err := recordExistingOperationPayloadReceipt(&operation, receipt, preparedAt.Add(time.Second)); err != nil {
		t.Fatalf("record payload receipt: %v", err)
	}
	if operation.ExistingOperation.PayloadPath != receipt.Path ||
		operation.ExistingOperation.PayloadVersion != evidence.VersionTag ||
		operation.ExistingOperation.PayloadManifestSHA256 != receipt.ManifestSHA256 ||
		operation.ExistingOperation.PayloadReceiptSHA256 != digest ||
		!successfulExistingOperationStep(operation, "payload_preparation") {
		t.Fatal("prepared payload receipt was not persisted exactly")
	}
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("operation with prepared payload failed validation: %v", err)
	}
	originalPreflight := operation.ExistingOperation.PayloadPreflightSHA256
	if originalPreflight == "" {
		t.Fatal("payload receipt did not save the exact extraction preflight")
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, preparedAt.Add(time.Minute)); err != nil {
		t.Fatalf("refresh preflight after payload preparation: %v", err)
	}
	recheckReceipt := receipt
	recomputed, err := calculateExistingOperationPayloadReceiptDigest(operation, recheckReceipt)
	if err != nil {
		t.Fatal(err)
	}
	if recomputed != digest || operation.ExistingOperation.PayloadPreflightSHA256 != originalPreflight {
		t.Fatal("payload receipt changed after a later preflight")
	}
	if _, err := parseExistingOperationPayloadOutput(strings.Replace(output, "__EURYPHOS_PAYLOAD_VERSION__="+evidence.VersionTag, "__EURYPHOS_PAYLOAD_VERSION__=v9.9.9", 1), operation, preparedAt); err == nil {
		t.Fatal("payload with a different embedded version was accepted")
	}
	if _, err := parseExistingOperationPayloadOutput(output+"__EURYPHOS_PAYLOAD_SERVER_SHA256__="+strings.Repeat("5", 64)+"\n", operation, preparedAt); err == nil {
		t.Fatal("duplicate payload hash metadata was accepted")
	}
}


func TestPayloadInspectScriptIsReadOnlyAndPreparedStateIsParsed(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	command, err := buildExistingOperationPayloadInspectCommand(operation, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"sudo -n bash -s --", operation.ID, evidence.AssetName,
		strconv.FormatInt(evidence.AssetSizeBytes, 10), evidence.AssetSHA256,
		evidence.VersionTag, "root:root:700", "root:root:1", "prepared",
		"sha256sum",
	} {
		if !strings.Contains(command, required) {
			t.Errorf("payload inspection command is missing %q", required)
		}
	}
	for _, forbidden := range []string{"install -d", "mkdir", "rm ", "mv ", "chmod", "chown", "tar -xzf", "systemctl"} {
		if strings.Contains(existingOperationPayloadInspectScript, forbidden) {
			t.Errorf("read-only payload inspection script contains %q", forbidden)
		}
	}
	output := "__EURYPHOS_PAYLOAD_STATE__=prepared\n" +
		"__EURYPHOS_PAYLOAD_PATH__=/var/lib/euryphos/staging/" + operation.ID + "/payload\n" +
		"__EURYPHOS_PAYLOAD_VERSION__=" + evidence.VersionTag + "\n" +
		"__EURYPHOS_PAYLOAD_SERVER_SIZE__=100000\n" +
		"__EURYPHOS_PAYLOAD_SERVER_SHA256__=" + strings.Repeat("1", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_SERVICE_SIZE__=2048\n" +
		"__EURYPHOS_PAYLOAD_SERVICE_SHA256__=" + strings.Repeat("2", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_LICENSE_SIZE__=1024\n" +
		"__EURYPHOS_PAYLOAD_LICENSE_SHA256__=" + strings.Repeat("3", 64) + "\n" +
		"__EURYPHOS_PAYLOAD_VERSION_SIZE__=" + strconv.Itoa(len(evidence.VersionTag)+1) + "\n" +
		"__EURYPHOS_PAYLOAD_VERSION_SHA256__=" + strings.Repeat("4", 64) + "\n"
	receipt, err := parseExistingOperationPayloadOutput(output, operation, now)
	if err != nil {
		t.Fatalf("parse read-only prepared payload: %v", err)
	}
	if receipt.State != "prepared" || receipt.Path != "/var/lib/euryphos/staging/"+operation.ID+"/payload" {
		t.Fatalf("unexpected prepared payload result: %+v", receipt)
	}
}

func TestPayloadPreparationChecksUncompressedLimitsBeforeExtraction(t *testing.T) {
	for _, required := range []string{
		"timeout -k 5 120 tar -tvzf",
		"total_uncompressed",
		"268435456",
		"65536",
		"1048576",
		"270000000",
	} {
		if !strings.Contains(existingOperationPayloadPrepareScript, required) {
			t.Errorf("payload preparation script is missing pre-extraction bound %q", required)
		}
	}
}
