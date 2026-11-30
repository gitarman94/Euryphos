package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func buildExistingOperationOffHostRequest(t *testing.T, name, destination string, contents []byte) (*httptest.ResponseRecorder, *http.Request) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("backup_file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(contents); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("destination", destination); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/api/preflight-existing-deployment-operation", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return httptest.NewRecorder(), request
}

func TestHashExistingOperationOffHostUploadStreamsExactApprovedCopy(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	contents := []byte("verified snapshot test fixture")
	sum := sha256.Sum256(contents)
	operation.BackupSizeBytes = uint64(len(contents))
	operation.BackupSHA256 = hex.EncodeToString(sum[:])
	operation.OffHostSizeBytes = uint64(len(contents))
	operation.OffHostSHA256 = operation.BackupSHA256
	operation.OffHostDestination = "separate backup vault"
	// Rebuild only the input bindings; the production journal fixture supplies a
	// valid operation, while this helper exercises the streaming checksum path.
	recorder, request := buildExistingOperationOffHostRequest(t, operation.BackupName, operation.OffHostDestination, contents)
	got, err := hashExistingOperationOffHostUpload(recorder, request, operation)
	if err != nil {
		t.Fatal(err)
	}
	if got.SizeBytes != uint64(len(contents)) || got.SHA256 != operation.BackupSHA256 ||
		got.Destination != operation.OffHostDestination {
		t.Fatalf("unexpected off-host fingerprint: %+v", got)
	}
}

func TestHashExistingOperationOffHostUploadRejectsMismatch(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	contents := []byte("different snapshot bytes")
	cases := []struct {
		name, destination string
	}{
		{name: "different.sqlite", destination: operation.OffHostDestination},
		{name: operation.BackupName, destination: "another vault"},
	}
	for _, test := range cases {
		t.Run(test.name+"/"+test.destination, func(t *testing.T) {
			recorder, request := buildExistingOperationOffHostRequest(t, test.name, test.destination, contents)
			if _, err := hashExistingOperationOffHostUpload(recorder, request, operation); err == nil {
				t.Fatal("mismatched off-host backup was accepted")
			}
		})
	}
}

func TestExistingOperationReleaseReverificationMustMatchApprovedIdentity(t *testing.T) {
	_, approved, _ := existingOperationTestInputs(t)
	current := approved
	current.VerifiedAt = current.VerifiedAt.Add(time.Minute)
	if !existingOperationReleaseEvidenceMatches(approved, current) {
		t.Fatal("a new verification timestamp should not change the signed release identity")
	}
	current.AssetSHA256 = strings.Repeat("9", 64)
	if existingOperationReleaseEvidenceMatches(approved, current) {
		t.Fatal("a changed release artifact digest was accepted")
	}
	current = approved
	current.CertificateSAN = "https://attacker.invalid/workflow"
	if existingOperationReleaseEvidenceMatches(approved, current) {
		t.Fatal("a changed signer certificate identity was accepted")
	}
}

func TestExistingOperationPreflightDigestBindsRecoveryAndRelease(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes, SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	first, err := calculateExistingOperationPreflightDigest(operation, evidence, offHost, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	offHost.SHA256 = strings.Repeat("9", 64)
	second, err := calculateExistingOperationPreflightDigest(operation, evidence, offHost, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("preflight digest did not bind the off-host recovery fingerprint")
	}
}

func TestExistingOperationBackupVerifyCommandIsReadOnlyAndBound(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	command, err := existingOperationBackupVerifyCommand(operation, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"sudo -n bash -s --", operation.BackupName, operation.BackupSHA256, "sqlite3 -readonly", "sha256sum", "PRAGMA quick_check", "PRAGMA foreign_key_check"} {
		if !strings.Contains(command, required) {
			t.Errorf("verification command is missing %q", required)
		}
	}
	for _, forbidden := range []string{"systemctl", "rm -", "mv ", "chmod ", "chown ", "UPDATE ", "DELETE "} {
		if strings.Contains(command, forbidden) {
			t.Errorf("verification command contains mutating operation %q", forbidden)
		}
	}
}


func TestExistingOperationPreflightMustBeRecentForStaging(t *testing.T) {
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
		t.Fatalf("record read-only preflight: %v", err)
	}
	if operation.ExistingOperation.PreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PreflightSHA256) {
		t.Fatal("preflight timestamp and digest were not persisted")
	}
	if err := validateFreshExistingOperationPreflight(operation, preflightAt.Add(existingOperationPreflightTTL-time.Second)); err != nil {
		t.Fatalf("fresh preflight was rejected: %v", err)
	}
	if err := validateFreshExistingOperationPreflight(operation, preflightAt.Add(existingOperationPreflightTTL+time.Second)); err == nil {
		t.Fatal("expired preflight was accepted for staging")
	}
	if err := validateFreshExistingOperationPreflight(operation, preflightAt.Add(-time.Second)); err == nil {
		t.Fatal("future preflight was accepted")
	}
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("operation with preflight evidence failed journal validation: %v", err)
	}
}

func TestExistingOperationPreflightCannotBeReusedAfterInterruption(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil {
		t.Fatal(err)
	}
	approvedAt := now.Add(time.Minute)
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, approvedAt); err != nil {
		t.Fatal(err)
	}
	offHost := existingOperationOffHostFingerprint{
		SizeBytes: operation.BackupSizeBytes,
		SHA256: operation.BackupSHA256,
		Destination: operation.OffHostDestination,
	}
	if err := recordExistingOperationPreflight(&operation, evidence, offHost, approvedAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	operation.Status = setupOperationInterrupted
	operation.RequiresInspection = true
	operation.LastError = "test interruption requires remote inspection"
	if err := validateSetupOperation(operation); err != nil {
		t.Fatalf("interrupted operation should remain a valid journal record: %v", err)
	}
	if err := validateFreshExistingOperationPreflight(operation, approvedAt.Add(2*time.Minute)); err == nil {
		t.Fatal("preflight was reusable after operation interruption")
	}
}
