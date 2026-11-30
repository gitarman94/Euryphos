package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationOffHostMaxBytes       = int64(16 << 30)
	existingOperationOffHostMultipartSlack  = int64(64 << 10)
	existingOperationPreflightTTL          = 5 * time.Minute
	existingOperationBackupVerifyOutputMax = 4096
)

const existingOperationBackupVerifyScript = `set -euo pipefail
umask 077
name="${1:-}"
expected_size="${2:-}"
expected_sha="${3:-}"
[[ "$name" =~ ^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$ ]] || exit 20
[[ "$expected_size" =~ ^[1-9][0-9]{0,19}$ ]] || exit 21
[[ "$expected_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22

backup_dir='/var/lib/euryphos/backups'
[[ -d "$backup_dir" && ! -L "$backup_dir" ]] || exit 23
[[ "$(stat -c '%U:%G:%a' -- "$backup_dir" 2>/dev/null || true)" == 'euryphos:euryphos:700' ]] || exit 24
file="$backup_dir/$name"
[[ -f "$file" && ! -L "$file" && -s "$file" ]] || exit 25
[[ "$(stat -c '%U:%G:%a:%h' -- "$file" 2>/dev/null || true)" == 'root:euryphos:640:1' ]] || exit 26
actual_size="$(stat -c '%s' -- "$file")"
[[ "$actual_size" == "$expected_size" ]] || exit 27
actual_sha="$(sha256sum -- "$file" | awk '{print $1}')"
[[ "$actual_sha" == "$expected_sha" ]] || exit 28
command -v sqlite3 >/dev/null 2>&1 || exit 29
command -v timeout >/dev/null 2>&1 || exit 30
quick="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA quick_check;' 2>/dev/null)" || exit 31
[[ "$quick" == 'ok' ]] || exit 32
foreign_keys="$(timeout -k 5 600 sqlite3 -readonly "$file" 'PRAGMA foreign_key_check;' 2>/dev/null)" || exit 33
[[ -z "$foreign_keys" ]] || exit 34
tables="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || exit 35
[[ "$tables" == '4' ]] || exit 36
active_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || exit 37
[[ "$active_admins" =~ ^[0-9]+$ && "$active_admins" -ge 1 ]] || exit 38
primary_admins="$(timeout -k 5 30 sqlite3 -readonly "$file" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || exit 39
[[ "$primary_admins" == '1' ]] || exit 40
printf '__EURYPHOS_BACKUP_NAME__=%s\n' "$name"
printf '__EURYPHOS_BACKUP_SIZE__=%s\n' "$actual_size"
printf '__EURYPHOS_BACKUP_SHA256__=%s\n' "$actual_sha"`

type existingOperationOffHostFingerprint struct {
	SizeBytes  uint64
	SHA256     string
	Destination string
}

type existingOperationPreflightPayload struct {
	OperationID       string
	ReviewID          string
	ReviewDigest      string
	Target            setupOperationTarget
	ManifestSHA256    string
	LiveIdentitySHA256 string
	BackupName        string
	BackupSizeBytes   uint64
	BackupSHA256      string
	OffHostSizeBytes  uint64
	OffHostSHA256     string
	OffHostDestination string
	VersionTag        string
	SourceCommit      string
	AssetName         string
	AssetSHA256       string
	ChecksumsSHA256   string
	PreflightAt       time.Time
}

func existingOperationBackupVerifyCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		!existingBackupNamePattern.MatchString(operation.BackupName) ||
		operation.BackupSizeBytes == 0 || operation.BackupSizeBytes > uint64(existingOperationOffHostMaxBytes) ||
		!setupPlanDigestPattern.MatchString(operation.BackupSHA256) {
		return "", errors.New("existing-deployment operation has invalid recovery-backup verification bindings")
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	args := operation.BackupName + " " + strconv.FormatUint(operation.BackupSizeBytes, 10) + " " + operation.BackupSHA256
	return prefix + "bash -s -- " + args + " <<'EURYPHOS_EXISTING_BACKUP_VERIFY'\n" +
		existingOperationBackupVerifyScript + "\nEURYPHOS_EXISTING_BACKUP_VERIFY", nil
}

func verifyRemoteExistingOperationBackup(client *ssh.Client, operation setupOperation, useSudo bool) (existingBackupMetadata, error) {
	command, err := existingOperationBackupVerifyCommand(operation, useSudo)
	if err != nil {
		return existingBackupMetadata{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingBackupTimeout, existingOperationBackupVerifyOutputMax)
	if err != nil {
		return existingBackupMetadata{}, fmt.Errorf("re-verify the exact same-host SQLite recovery snapshot over SSH: %w", err)
	}
	metadata, err := parseExistingBackupOutput(output, operation.BackupName)
	if err != nil {
		return existingBackupMetadata{}, err
	}
	if metadata.SizeBytes != operation.BackupSizeBytes || metadata.SHA256 != operation.BackupSHA256 {
		return existingBackupMetadata{}, errors.New("the remote recovery snapshot no longer matches the approved size and SHA-256")
	}
	return metadata, nil
}

// hashExistingOperationOffHostUpload streams the operator-selected off-host
// copy through the workstation without saving it. It must match the exact
// previously recorded filename, size, checksum and destination label.
func hashExistingOperationOffHostUpload(
	w http.ResponseWriter,
	r *http.Request,
	operation setupOperation,
) (existingOperationOffHostFingerprint, error) {
	var result existingOperationOffHostFingerprint
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.BackupSizeBytes == 0 || operation.BackupSizeBytes > uint64(existingOperationOffHostMaxBytes) ||
		operation.OffHostSizeBytes != operation.BackupSizeBytes ||
		operation.OffHostSHA256 != operation.BackupSHA256 ||
		!setupPlanDigestPattern.MatchString(operation.OffHostSHA256) ||
		!validOffHostDestinationLabel(operation.OffHostDestination) {
		return result, errors.New("the approved operation has incomplete off-host recovery-copy evidence")
	}
	maxRequest := int64(operation.BackupSizeBytes) + existingOperationOffHostMultipartSlack
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	reader, err := r.MultipartReader()
	if err != nil {
		return result, errors.New("select the previously verified off-host SQLite backup file")
	}
	seenFile, seenDestination := false, false
	var actualSize uint64
	var actualSHA, destination string
	for {
		part, nextErr := reader.NextPart()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return result, errors.New("could not read the streamed off-host recovery-copy upload")
		}
		switch part.FormName() {
		case "backup_file":
			if seenFile {
				_ = part.Close()
				return result, errors.New("submit exactly one off-host recovery file")
			}
			seenFile = true
			if part.FileName() != operation.BackupName {
				_ = part.Close()
				return result, errors.New("the selected off-host filename does not match the approved recovery snapshot")
			}
			hasher := sha256.New()
			written, copyErr := io.Copy(hasher, io.LimitReader(part, int64(operation.BackupSizeBytes)+1))
			closeErr := part.Close()
			if copyErr != nil || closeErr != nil {
				return result, errors.New("could not stream the complete off-host recovery file")
			}
			if written < 0 || uint64(written) != operation.BackupSizeBytes {
				return result, errors.New("the selected off-host file size no longer matches the approved recovery snapshot")
			}
			actualSize = uint64(written)
			actualSHA = hex.EncodeToString(hasher.Sum(nil))
		case "destination":
			if seenDestination {
				_ = part.Close()
				return result, errors.New("submit exactly one off-host destination label")
			}
			seenDestination = true
			value, readErr := io.ReadAll(io.LimitReader(part, 129))
			closeErr := part.Close()
			if readErr != nil || closeErr != nil || len(value) > 128 {
				return result, errors.New("the off-host destination label is invalid")
			}
			destination = strings.TrimSpace(string(value))
		default:
			_ = part.Close()
			return result, errors.New("the off-host verification request contains an unsupported form field")
		}
	}
	if !seenFile || !seenDestination {
		return result, errors.New("the off-host backup file and its destination label are both required")
	}
	if !validOffHostDestinationLabel(destination) || destination != operation.OffHostDestination {
		return result, errors.New("the off-host destination label differs from the approved recovery-copy record")
	}
	if actualSize != operation.BackupSizeBytes || actualSHA != operation.BackupSHA256 {
		return result, errors.New("the selected off-host file no longer matches the approved size and SHA-256")
	}
	return existingOperationOffHostFingerprint{
		SizeBytes: actualSize, SHA256: actualSHA, Destination: destination,
	}, nil
}

func existingOperationReleaseEvidenceMatches(
	approved, current setupReleaseVerificationEvidence,
) bool {
	return approved.Repository == current.Repository &&
		approved.RepositoryID == current.RepositoryID &&
		approved.VersionTag == current.VersionTag &&
		approved.SourceRef == current.SourceRef &&
		approved.SourceCommit == current.SourceCommit &&
		approved.Architecture == current.Architecture &&
		approved.AssetName == current.AssetName &&
		approved.AssetSHA256 == current.AssetSHA256 &&
		approved.ChecksumsName == current.ChecksumsName &&
		approved.ChecksumsSHA256 == current.ChecksumsSHA256 &&
		approved.ChecksumsDeclaredAssetSHA256 == current.ChecksumsDeclaredAssetSHA256 &&
		approved.WorkflowPath == current.WorkflowPath &&
		approved.SignerWorkflow == current.SignerWorkflow &&
		approved.PredicateType == current.PredicateType &&
		approved.OIDCIssuer == current.OIDCIssuer &&
		approved.RunnerEnvironment == current.RunnerEnvironment &&
		approved.CertificateSAN == current.CertificateSAN
}

func calculateExistingOperationPreflightDigest(
	operation setupOperation,
	artifact setupReleaseVerificationEvidence,
	offHost existingOperationOffHostFingerprint,
	at time.Time,
) (string, error) {
	if operation.ExistingOperation == nil || at.IsZero() {
		return "", errors.New("existing-deployment preflight is missing its operation record or timestamp")
	}
	payload := existingOperationPreflightPayload{
		OperationID: operation.ID,
		ReviewID: operation.ExistingOperation.ReviewID,
		ReviewDigest: operation.ExistingOperation.ReviewDigest,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		BackupName: operation.BackupName,
		BackupSizeBytes: operation.BackupSizeBytes,
		BackupSHA256: operation.BackupSHA256,
		OffHostSizeBytes: offHost.SizeBytes,
		OffHostSHA256: offHost.SHA256,
		OffHostDestination: offHost.Destination,
		VersionTag: artifact.VersionTag,
		SourceCommit: artifact.SourceCommit,
		AssetName: artifact.AssetName,
		AssetSHA256: artifact.AssetSHA256,
		ChecksumsSHA256: artifact.ChecksumsSHA256,
		PreflightAt: at.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode existing-deployment preflight evidence: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func validateApprovedExistingOperationForPreflight(operation setupOperation, now time.Time) error {
	if err := validateSetupOperation(operation); err != nil {
		return fmt.Errorf("validate approved existing-deployment operation: %w", err)
	}
	if operation.Kind != "existing_operation" || operation.Status != setupOperationApproved ||
		operation.ExistingOperation == nil || operation.RequiresInspection || operation.LastError != "" {
		return errors.New("the existing-deployment operation is not approved and eligible for a fresh execution preflight")
	}
	record := operation.ExistingOperation
	if now.IsZero() || !now.Before(record.ExpiresAt) {
		return errors.New("the approval window has expired; generate a fresh review and operation")
	}
	if record.Artifact.VerifiedAt.After(now) || now.Sub(record.Artifact.VerifiedAt) > existingOperationMaxReviewAge {
		return errors.New("release provenance evidence is stale; prepare a new approval-bound operation")
	}
	if operation.ApprovedAt == nil || operation.ApprovedAt.IsZero() {
		return errors.New("the exact operation has no recorded approval timestamp")
	}
	return nil
}

func recordExistingOperationPreflight(
	operation *setupOperation,
	artifact setupReleaseVerificationEvidence,
	offHost existingOperationOffHostFingerprint,
	at time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil {
		return errors.New("existing-deployment operation is unavailable")
	}
	if err := validateApprovedExistingOperationForPreflight(*operation, at); err != nil {
		return err
	}
	if !existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, artifact) {
		return errors.New("the freshly verified release no longer matches the approved tag, source commit, artifact or signer identity")
	}
	if artifact.VerifiedAt.After(at) || at.Sub(artifact.VerifiedAt) > existingOperationMaxReviewAge {
		return errors.New("fresh release provenance evidence is outside the allowed verification window")
	}
	if offHost.SizeBytes != operation.BackupSizeBytes || offHost.SHA256 != operation.BackupSHA256 ||
		offHost.Destination != operation.OffHostDestination {
		return errors.New("the off-host recovery-copy evidence does not match the approved operation")
	}
	digest, err := calculateExistingOperationPreflightDigest(*operation, artifact, offHost, at)
	if err != nil {
		return err
	}
	at = at.UTC()
	operation.ExistingOperation.Artifact = artifact
	operation.ExistingOperation.PreflightAt = &at
	operation.ExistingOperation.PreflightSHA256 = digest
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "execution_preflight" {
			continue
		}
		if found {
			return errors.New("existing-deployment operation contains duplicate execution-preflight steps")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].StartedAt = &at
		operation.Steps[i].FinishedAt = &at
		operation.Steps[i].Detail = "Fresh host key, manifest, live service/SQLite state, same-host backup, off-host file and release provenance matched the approved operation. Artifact transfer and activation remain disabled."
	}
	if !found {
		if len(operation.Steps) >= 20 {
			return errors.New("the operation journal has no room for an execution-preflight step")
		}
		operation.Steps = append(operation.Steps, setupOperationStep{
			Name: "execution_preflight", Status: "succeeded", StartedAt: &at, FinishedAt: &at,
			Detail: "Fresh host key, manifest, live service/SQLite state, same-host backup, off-host file and release provenance matched the approved operation. Artifact transfer and activation remain disabled.",
		})
	}
	operation.Events = appendSetupOperationEvent(operation.Events, at,
		"Fresh read-only execution preflight passed; no release files were transferred and no service, configuration or database state was changed.")
	return validateSetupOperation(*operation)
}
