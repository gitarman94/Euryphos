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
	AssetSizeBytes    int64
	AssetSHA256       string
	ChecksumsSHA256   string
	PreflightAt       time.Time
}

// existingOperationBackupVerifyCommand builds the remote command that verifies the required deployment backup.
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

// verifyRemoteExistingOperationBackup verifies the deployment backup on the remote target.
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

// existingOperationReleaseEvidenceMatches checks whether release evidence matches the approved deployment.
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
		approved.AssetSizeBytes == current.AssetSizeBytes &&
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

// calculateExistingOperationPreflightDigest calculates the digest of a deployment preflight result.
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
		AssetSizeBytes: artifact.AssetSizeBytes,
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

// validateApprovedExistingOperationForPreflight validates approval and state before deployment preflight.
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

// validateFreshExistingOperationPreflight validates that the preflight result is current and complete.
func validateFreshExistingOperationPreflight(operation setupOperation, now time.Time) error {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.ExistingOperation.PreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PreflightSHA256) {
		return errors.New("a successful execution preflight is required before artifact staging")
	}
	at := *operation.ExistingOperation.PreflightAt
	if now.IsZero() || at.IsZero() || at.After(now) || now.Sub(at) > existingOperationPreflightTTL {
		return errors.New("the execution preflight expired; re-verify the target, release and recovery copies before staging")
	}
	if operation.Status != setupOperationApproved || operation.RequiresInspection || operation.LastError != "" {
		return errors.New("the approved operation is no longer eligible for staging")
	}
	return nil
}

// recordExistingOperationPreflight records the verified deployment preflight result.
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


// preflightExistingDeploymentOperation runs the read-only preflight for a deployment operation.
func (a *setupApp) preflightExistingDeploymentOperation(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	operationID := strings.TrimSpace(r.URL.Query().Get("operation_id"))
	if !setupPlanIDPattern.MatchString(operationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID is required"})
		return
	}
	var operation setupOperation
	found := false
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation, found = candidate, true
			break
		}
	}
	now := time.Now().UTC()
	if !found {
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved existing-deployment operation was not found"})
		return
	}
	if err := validateApprovedExistingOperationForPreflight(operation, now); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	// A new attempt invalidates any older preflight result before it starts.
	// If the workstation exits or a later check fails, staging cannot rely on
	// an earlier result as if it described the current target and recovery copy.
	if err := a.journal.update(operationID, func(current *setupOperation) error {
		if current.Kind != "existing_operation" || current.Status != setupOperationApproved ||
			current.PlanDigest != operation.PlanDigest || current.ExistingOperation == nil ||
			current.ExistingOperation.ExpiresAt != operation.ExistingOperation.ExpiresAt {
			return errors.New("the approved operation changed before preflight started")
		}
		current.ExistingOperation.PreflightAt = nil
		current.ExistingOperation.PreflightSHA256 = ""
		for i := range current.Steps {
			if current.Steps[i].Name == "execution_preflight" {
				current.Steps[i].Status = "pending"
				current.Steps[i].StartedAt = nil
				current.Steps[i].FinishedAt = nil
				current.Steps[i].Detail = "A new read-only execution preflight is required before artifact staging."
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now, "A new read-only execution preflight was requested; any previous preflight fingerprint was invalidated.")
		return nil
	}); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the approved existing server through its verified SSH session"})
		return
	}
	if target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != operation.ExistingOperation.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version ||
		target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the active SSH target, initiating account, platform or host-key fingerprint differs from the approved operation"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	offHost, err := hashExistingOperationOffHostUpload(w, r, operation)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-read the Master manifest over the verified SSH connection"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != operation.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after approval; this operation cannot proceed and requires a fresh review"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current manifest no longer identifies exactly one supported Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current manifest no longer declares the approved embedded SQLite profile"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not recheck live service, release, storage and SQLite state over SSH"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != operation.LiveIdentitySHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the installed release, executable, database path or live identity changed after approval; generate a fresh review"})
		return
	}
	if live.DatabaseHealth.Status != "passed" || len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "fresh SQLite integrity, foreign-key and recovery-headroom checks must pass before staging"})
		return
	}

	remoteBackup, err := verifyRemoteExistingOperationBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the actual same-host recovery snapshot did not pass the approved filename, ownership, mode, size, hash and SQLite checks"})
		return
	}
	if remoteBackup.SHA256 != offHost.SHA256 || remoteBackup.SizeBytes != offHost.SizeBytes {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the same-host and freshly selected off-host recovery fingerprints do not match"})
		return
	}

	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	evidence, err := verifier.Verify(ctx, operation.ExistingOperation.Artifact.VersionTag, operation.Target.Architecture)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the selected release could not be re-verified immediately before staging: " + err.Error()})
		return
	}
	if !existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, evidence) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the freshly verified release no longer matches the approved tag, source commit, archive checksum or signer identity"})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.Host == operation.Target.Host && target.state.Port == operation.Target.Port &&
		target.state.Username == operation.Target.Username && target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during preflight; reconnect and perform a new preflight"})
		return
	}

	preflightAt := time.Now().UTC()
	err = a.journal.update(operationID, func(current *setupOperation) error {
		if current.Status != setupOperationApproved || current.RequiresInspection ||
			current.PlanDigest != operation.PlanDigest || current.ManifestSHA256 != operation.ManifestSHA256 ||
			current.LiveIdentitySHA256 != operation.LiveIdentitySHA256 || current.BackupName != operation.BackupName ||
			current.BackupSHA256 != operation.BackupSHA256 || current.BackupSizeBytes != operation.BackupSizeBytes ||
			current.ExistingOperation == nil || current.ExistingOperation.ExpiresAt != operation.ExistingOperation.ExpiresAt {
			return errors.New("the approved operation or its bindings changed while the execution preflight was running")
		}
		return recordExistingOperationPreflight(current, evidence, offHost, preflightAt)
	})
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	var updated setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			updated = candidate
			break
		}
	}
	a.appendLog("Read-only execution preflight passed for approved operation " + operationID + ". No artifact was transferred and no remote service, configuration or database state was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "preflight_passed",
		"operation": updated,
		"preflight_sha256": updated.ExistingOperation.PreflightSHA256,
		"preflight_at": updated.ExistingOperation.PreflightAt,
		"staging_enabled": false,
		"execution_enabled": false,
		"message": "Fresh recovery, target, database and release checks passed. Artifact transfer, activation and rollback remain disabled pending the next implementation stage.",
	})
}
