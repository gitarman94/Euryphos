package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationStageRemoteTimeout = 20 * time.Minute
	existingOperationStageOutputLimit   = 4096
	existingOperationStageRoot          = "/var/lib/euryphos/staging"
)

var existingOperationStageNoncePattern = regexp.MustCompile(`^[a-f0-9]{16}$`)

const existingOperationStageInspectScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
asset_name="${2:-}"
expected_size="${3:-}"
expected_sha="${4:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$asset_name" =~ ^euryphos-linux-(amd64|arm64)\.tar\.gz$ ]] || exit 21
[[ "$expected_size" =~ ^[1-9][0-9]{0,9}$ ]] || exit 22
[[ "$expected_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ -d '/var/lib/euryphos' && ! -L '/var/lib/euryphos' ]] || exit 24
stage_root='/var/lib/euryphos/staging'
operation_dir="$stage_root/$operation_id"
final="$operation_dir/$asset_name"
if [[ ! -e "$stage_root" && ! -L "$stage_root" ]]; then
  printf '__EURYPHOS_STAGE_STATE__=missing\n'
  exit 0
fi
[[ -d "$stage_root" && ! -L "$stage_root" ]] || exit 25
[[ "$(stat -c '%U:%G:%a' -- "$stage_root" 2>/dev/null || true)" == 'root:root:700' ]] || exit 26
if [[ ! -e "$operation_dir" && ! -L "$operation_dir" ]]; then
  printf '__EURYPHOS_STAGE_STATE__=missing\n'
  exit 0
fi
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 27
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 28
shopt -s nullglob
partials=("$operation_dir"/."$asset_name".*.partial)
if (("${#partials[@]}" > 0)); then
  printf '__EURYPHOS_STAGE_STATE__=partial\n'
  exit 0
fi
if [[ ! -e "$final" && ! -L "$final" ]]; then
  other_entries=("$operation_dir"/* "$operation_dir"/.[!.]*)
  if (("${#other_entries[@]}" > 0)); then
    printf '__EURYPHOS_STAGE_STATE__=conflict\n'
    exit 0
  fi
  printf '__EURYPHOS_STAGE_STATE__=missing\n'
  exit 0
fi
[[ -f "$final" && ! -L "$final" ]] || exit 29
[[ "$(stat -c '%U:%G:%a:%h' -- "$final" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 30
actual_size="$(stat -c '%s' -- "$final")"
actual_sha="$(sha256sum -- "$final" | awk '{print $1}')"
if [[ "$actual_size" != "$expected_size" || "$actual_sha" != "$expected_sha" ]]; then
  printf '__EURYPHOS_STAGE_STATE__=conflict\n'
  exit 0
fi
printf '__EURYPHOS_STAGE_STATE__=staged\n'
printf '__EURYPHOS_STAGE_PATH__=%s\n' "$final"
printf '__EURYPHOS_STAGE_SIZE__=%s\n' "$actual_size"
printf '__EURYPHOS_STAGE_SHA256__=%s\n' "$actual_sha"`

const existingOperationStageUploadScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
asset_name="${2:-}"
expected_size="${3:-}"
expected_sha="${4:-}"
version_tag="${5:-}"
nonce="${6:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$asset_name" =~ ^euryphos-linux-(amd64|arm64)\.tar\.gz$ ]] || exit 21
[[ "$expected_size" =~ ^[1-9][0-9]{0,9}$ ]] || exit 22
[[ "$expected_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$version_tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || exit 24
[[ "$nonce" =~ ^[a-f0-9]{16}$ ]] || exit 25
[[ -d '/var/lib/euryphos' && ! -L '/var/lib/euryphos' ]] || exit 26
stage_root='/var/lib/euryphos/staging'
operation_dir="$stage_root/$operation_id"
final="$operation_dir/$asset_name"
partial="$operation_dir/.$asset_name.$nonce.partial"
if [[ ! -e "$stage_root" && ! -L "$stage_root" ]]; then
  install -d -o root -g root -m 0700 -- "$stage_root"
  sync -f /var/lib/euryphos
fi
[[ -d "$stage_root" && ! -L "$stage_root" ]] || exit 27
[[ "$(stat -c '%U:%G:%a' -- "$stage_root" 2>/dev/null || true)" == 'root:root:700' ]] || exit 28
if [[ ! -e "$operation_dir" && ! -L "$operation_dir" ]]; then
  install -d -o root -g root -m 0700 -- "$operation_dir"
  sync -f "$stage_root"
fi
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 29
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 30
[[ ! -e "$partial" && ! -L "$partial" ]] || exit 31
set -o noclobber
cat > "$partial"
set +o noclobber
chown root:root -- "$partial"
chmod 0600 -- "$partial"
[[ -f "$partial" && ! -L "$partial" ]] || exit 32
[[ "$(stat -c '%U:%G:%a:%h' -- "$partial" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 33
actual_size="$(stat -c '%s' -- "$partial")"
[[ "$actual_size" == "$expected_size" ]] || exit 34
actual_sha="$(sha256sum -- "$partial" | awk '{print $1}')"
[[ "$actual_sha" == "$expected_sha" ]] || exit 35
gzip -t -- "$partial"
listing="$(tar -tzf "$partial" | head -n 34)"
entry_count=0
has_server=0
has_service=0
has_license=0
has_version=0
while IFS= read -r entry; do
  [[ "$entry" == './' ]] && continue
  [[ "$entry" =~ ^\./[A-Za-z0-9._/-]{1,240}$ ]] || exit 36
  [[ "$entry" != *'../'* && "$entry" != *'/..' ]] || exit 37
  ((entry_count += 1))
  ((entry_count <= 32)) || exit 38
  case "$entry" in
    './euryphos-server') has_server=1 ;;
    './euryphos.service') has_service=1 ;;
    './LICENSE') has_license=1 ;;
    './VERSION') has_version=1 ;;
    *) exit 39 ;;
  esac
done <<< "$listing"
[[ "$entry_count" -eq 4 && "$has_server" -eq 1 && "$has_service" -eq 1 &&
   "$has_license" -eq 1 && "$has_version" -eq 1 ]] || exit 40
embedded_version="$(tar -xOzf "$partial" ./VERSION)"
[[ "$embedded_version" == "$version_tag" ]] || exit 41
sync -f "$partial"
if [[ -e "$final" || -L "$final" ]]; then
  if [[ -f "$final" && ! -L "$final" &&
        "$(stat -c '%U:%G:%a:%h' -- "$final" 2>/dev/null || true)" == 'root:root:600:1' &&
        "$(stat -c '%s' -- "$final")" == "$expected_size" &&
        "$(sha256sum -- "$final" | awk '{print $1}')" == "$expected_sha" ]]; then
    rm -- "$partial"
    sync -f "$operation_dir"
    printf '__EURYPHOS_STAGE_STATE__=existing\n'
  else
    exit 42
  fi
else
  if ! ln -- "$partial" "$final"; then
    if [[ -f "$final" && ! -L "$final" &&
          "$(stat -c '%U:%G:%a:%h' -- "$final" 2>/dev/null || true)" == 'root:root:600:1' &&
          "$(stat -c '%s' -- "$final")" == "$expected_size" &&
          "$(sha256sum -- "$final" | awk '{print $1}')" == "$expected_sha" ]]; then
      rm -- "$partial"
      sync -f "$operation_dir"
      printf '__EURYPHOS_STAGE_STATE__=existing\n'
    else
      exit 43
    fi
  else
    rm -- "$partial"
    sync -f "$final"
    sync -f "$operation_dir"
    printf '__EURYPHOS_STAGE_STATE__=created\n'
  fi
fi
[[ -f "$final" && ! -L "$final" ]] || exit 44
[[ "$(stat -c '%U:%G:%a:%h' -- "$final" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 45
actual_size="$(stat -c '%s' -- "$final")"
actual_sha="$(sha256sum -- "$final" | awk '{print $1}')"
[[ "$actual_size" == "$expected_size" && "$actual_sha" == "$expected_sha" ]] || exit 46
printf '__EURYPHOS_STAGE_PATH__=%s\n' "$final"
printf '__EURYPHOS_STAGE_SIZE__=%s\n' "$actual_size"
printf '__EURYPHOS_STAGE_SHA256__=%s\n' "$actual_sha"`

type existingOperationStageReceipt struct {
	State       string
	Path        string
	SizeBytes   uint64
	SHA256      string
	ReceiptSHA256 string
	StagedAt    time.Time
}

type existingOperationStagePayload struct {
	OperationID       string
	Target            setupOperationTarget
	ManifestSHA256    string
	LiveIdentitySHA256 string
	PreflightSHA256   string
	PreflightAt       time.Time
	ReleaseTag        string
	ReleaseCommit     string
	AssetName         string
	AssetSHA256       string
	AssetSizeBytes    uint64
	StagedPath        string
	StagedAt          time.Time
}

// existingOperationStagedArtifactPath returns the protected remote path for a staged release artifact.
func existingOperationStagedArtifactPath(operation setupOperation) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		!setupPlanIDPattern.MatchString(operation.ID) {
		return "", errors.New("existing-deployment operation identity is invalid")
	}
	evidence := operation.ExistingOperation.Artifact
	if err := validateSetupReleaseVerificationEvidence(evidence, operation.Target.Architecture); err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join(existingOperationStageRoot, operation.ID, evidence.AssetName)), nil
}

// existingOperationStageArguments builds the validated arguments for the remote staging operation.
func existingOperationStageArguments(operation setupOperation, evidence setupReleaseVerificationEvidence, size int64, nonce string) ([]string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		!setupPlanIDPattern.MatchString(operation.ID) ||
		!existingOperationStageNoncePattern.MatchString(nonce) ||
		size <= 0 || size > setupReleaseMaxArchiveBytes {
		return nil, errors.New("approved existing-deployment staging inputs are invalid")
	}
	if !existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, evidence) ||
		!setupPlanDigestPattern.MatchString(evidence.AssetSHA256) ||
		evidence.AssetSizeBytes <= 0 || evidence.AssetSizeBytes > setupReleaseMaxArchiveBytes ||
		size != evidence.AssetSizeBytes {
		return nil, errors.New("staging artifact size, digest or provenance differs from the approved signed release identity")
	}
	assetArchitecture, ok := releaseAssetArchitecture(operation.Target.Architecture)
	if !ok || evidence.Architecture != assetArchitecture {
		return nil, errors.New("staging artifact architecture differs from the connected Debian target")
	}
	expectedName := "euryphos-linux-" + assetArchitecture + ".tar.gz"
	if evidence.AssetName != expectedName || !existingOperationVersionTagPattern.MatchString(evidence.VersionTag) ||
		!setupCommitPattern.MatchString(evidence.SourceCommit) {
		return nil, errors.New("staging artifact name, version tag or source commit is invalid")
	}
	return []string{
		operation.ID, evidence.AssetName, strconv.FormatInt(size, 10),
		evidence.AssetSHA256, evidence.VersionTag, nonce,
	}, nil
}

// buildExistingOperationStageInspectionCommand builds the remote command that inspects staged release state.
func buildExistingOperationStageInspectionCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		!setupPlanIDPattern.MatchString(operation.ID) {
		return "", errors.New("existing-deployment operation is unavailable")
	}
	asset := operation.ExistingOperation.Artifact
	if err := validateSetupReleaseVerificationEvidence(asset, operation.Target.Architecture); err != nil {
		return "", err
	}
	if asset.AssetSizeBytes <= 0 || asset.AssetSizeBytes > setupReleaseMaxArchiveBytes {
		return "", errors.New("approved release archive size is invalid")
	}
	args := []string{
		operation.ID, asset.AssetName, strconv.FormatInt(asset.AssetSizeBytes, 10), asset.AssetSHA256,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	command := prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_STAGE_INSPECT'\n" +
		existingOperationStageInspectScript + "\nEURYPHOS_STAGE_INSPECT"
	return command, nil
}

// buildExistingOperationStageUploadCommand builds the remote command that uploads a verified release artifact.
func buildExistingOperationStageUploadCommand(operation setupOperation, evidence setupReleaseVerificationEvidence, size int64, nonce string, useSudo bool) (string, error) {
	args, err := existingOperationStageArguments(operation, evidence, size, nonce)
	if err != nil {
		return "", err
	}
	script := base64.StdEncoding.EncodeToString([]byte(existingOperationStageUploadScript))
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	// The script is application-constant data carried as base64 in the command;
	// the SSH stdin channel remains exclusively the verified archive bytes.
	return prefix + "bash -c \"$(printf %s " + script + " | base64 -d)\" -- " + strings.Join(args, " "), nil
}

// remoteInputOutputWithTimeout runs a remote command with bounded input, output and duration.
func remoteInputOutputWithTimeout(client *ssh.Client, command string, input io.Reader, timeout time.Duration, outputLimit int) (string, error) {
	if client == nil || input == nil {
		return "", errors.New("remote staging requires an active SSH client and verified archive")
	}
	if timeout <= 0 || outputLimit < 1 {
		return "", errors.New("invalid remote staging limits")
	}
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	stdin, err := session.StdinPipe()
	if err != nil {
		return "", err
	}
	stdout := &boundedOutputBuffer{limit: outputLimit}
	stderr := &boundedOutputBuffer{limit: outputLimit}
	session.Stdout = stdout
	session.Stderr = stderr
	if err := session.Start(command); err != nil {
		return "", err
	}
	copyDone := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(stdin, input)
		closeErr := stdin.Close()
		if copyErr == nil {
			copyErr = closeErr
		}
		copyDone <- copyErr
	}()
	waitDone := make(chan error, 1)
	go func() { waitDone <- session.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case waitErr := <-waitDone:
		var copyErr error
		copyTimer := time.NewTimer(5 * time.Second)
		select {
		case copyErr = <-copyDone:
		case <-copyTimer.C:
			_ = session.Close()
			return "", errors.New("remote staging command ended before the SSH archive stream closed; transfer outcome is uncertain")
		}
		if !copyTimer.Stop() {
			select {
			case <-copyTimer.C:
			default:
			}
		}
		if copyErr != nil {
			return "", fmt.Errorf("transfer verified release archive over SSH: %w", copyErr)
		}
		if stdout.exceeded || stderr.exceeded {
			return "", errors.New("remote staging response exceeded its output limit")
		}
		if waitErr != nil {
			return "", errors.New("remote release staging command failed; inspect the target staging directory before retrying")
		}
		return stdout.buffer.String(), nil
	case <-timer.C:
		_ = session.Close()
		return "", errors.New("remote release staging timed out; target-side transfer outcome is uncertain and requires inspection")
	}
}

// inspectRemoteExistingOperationStage inspects the staged release on the remote target.
func inspectRemoteExistingOperationStage(client *ssh.Client, operation setupOperation, useSudo bool) (existingOperationStageReceipt, error) {
	command, err := buildExistingOperationStageInspectionCommand(operation, useSudo)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, 30*time.Second, existingOperationStageOutputLimit)
	if err != nil {
		return existingOperationStageReceipt{}, fmt.Errorf("inspect the private release staging path: %w", err)
	}
	state := parseStageState(output)
	switch state {
	case "missing":
		return existingOperationStageReceipt{State: state}, nil
	case "partial", "conflict":
		return existingOperationStageReceipt{State: state}, nil
	case "staged":
		stagedAt := time.Now().UTC()
		recorded := operation.ExistingOperation.StagedAt != nil
		if recorded {
			stagedAt = operation.ExistingOperation.StagedAt.UTC()
		}
		receipt, err := parseExistingOperationStageOutput(output, operation, operation.ExistingOperation.Artifact, 0, stagedAt)
		if err != nil {
			return existingOperationStageReceipt{}, err
		}
		if recorded {
			digest, err := calculateExistingOperationStageReceiptDigest(operation, receipt)
			if err != nil {
				return existingOperationStageReceipt{}, err
			}
			receipt.ReceiptSHA256 = digest
		}
		return receipt, nil
	default:
		return existingOperationStageReceipt{}, errors.New("remote staging inspection returned an unknown state")
	}
}

// parseStageState parses the recorded remote staging state.
func parseStageState(output string) string {
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.HasPrefix(line, "__EURYPHOS_STAGE_STATE__=") {
			return strings.TrimPrefix(line, "__EURYPHOS_STAGE_STATE__=")
		}
	}
	return ""
}

// parseExistingOperationStageOutput parses and validates the remote release staging result.
func parseExistingOperationStageOutput(
	output string,
	operation setupOperation,
	evidence setupReleaseVerificationEvidence,
	expectedSize int64,
	stagedAt time.Time,
) (existingOperationStageReceipt, error) {
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_STAGE_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return existingOperationStageReceipt{}, errors.New("remote stage result contains duplicate metadata")
		}
		fields[parts[0]] = parts[1]
	}
	state := fields["__EURYPHOS_STAGE_STATE__"]
	if state != "created" && state != "existing" && state != "staged" {
		return existingOperationStageReceipt{}, errors.New("remote stage result is missing a valid state")
	}
	expectedPath, err := existingOperationStagedArtifactPath(operation)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	size, err := strconv.ParseUint(fields["__EURYPHOS_STAGE_SIZE__"], 10, 64)
	if err != nil || size == 0 || (expectedSize > 0 && size != uint64(expectedSize)) {
		return existingOperationStageReceipt{}, errors.New("remote stage size does not match the verified release archive")
	}
	if fields["__EURYPHOS_STAGE_PATH__"] != expectedPath ||
		fields["__EURYPHOS_STAGE_SHA256__"] != evidence.AssetSHA256 ||
		size > uint64(setupReleaseMaxArchiveBytes) {
		return existingOperationStageReceipt{}, errors.New("remote stage path, size or checksum differs from the verified release")
	}
	if stagedAt.IsZero() {
		stagedAt = time.Now().UTC()
	}
	return existingOperationStageReceipt{
		State: state, Path: expectedPath, SizeBytes: size, SHA256: evidence.AssetSHA256, StagedAt: stagedAt,
	}, nil
}

// calculateExistingOperationStageReceiptDigest calculates the digest of a release staging receipt.
func calculateExistingOperationStageReceiptDigest(operation setupOperation, receipt existingOperationStageReceipt) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil || receipt.StagedAt.IsZero() ||
		receipt.SizeBytes == 0 || !setupPlanDigestPattern.MatchString(receipt.SHA256) ||
		operation.ExistingOperation.StagedPreflightAt == nil ||
		operation.ExistingOperation.StagedPreflightAt.IsZero() {
		return "", errors.New("staged-artifact receipt is missing its original preflight timestamp binding")
	}
	preflightDigest := operation.ExistingOperation.StagedPreflightSHA256
	if preflightDigest == "" {
		preflightDigest = operation.ExistingOperation.PreflightSHA256
	}
	if !setupPlanDigestPattern.MatchString(preflightDigest) {
		return "", errors.New("staged-artifact receipt is missing its original preflight fingerprint")
	}
	expectedPath, err := existingOperationStagedArtifactPath(operation)
	if err != nil {
		return "", err
	}
	evidence := operation.ExistingOperation.Artifact
	if receipt.Path != expectedPath || receipt.SizeBytes != uint64(evidence.AssetSizeBytes) ||
		receipt.SHA256 != evidence.AssetSHA256 ||
		(receipt.State != "created" && receipt.State != "existing" && receipt.State != "staged") {
		return "", errors.New("staged-artifact receipt differs from the exact approved release archive")
	}
	payload := existingOperationStagePayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		PreflightSHA256: preflightDigest,
		PreflightAt: operation.ExistingOperation.StagedPreflightAt.UTC(),
		ReleaseTag: operation.ExistingOperation.Artifact.VersionTag,
		ReleaseCommit: operation.ExistingOperation.Artifact.SourceCommit,
		AssetName: operation.ExistingOperation.Artifact.AssetName,
		AssetSHA256: operation.ExistingOperation.Artifact.AssetSHA256,
		AssetSizeBytes: receipt.SizeBytes,
		StagedPath: receipt.Path,
		StagedAt: receipt.StagedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode staged-artifact receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationStageReceipt records the verified release staging receipt.
func recordExistingOperationStageReceipt(
	operation *setupOperation,
	receipt existingOperationStageReceipt,
	now time.Time,
	requiresInspection bool,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.StagedAt != nil ||
		operation.ExistingOperation.PreflightAt == nil {
		return errors.New("approved operation is not ready to record a staged-artifact receipt")
	}
	if now.IsZero() || receipt.StagedAt.IsZero() || receipt.StagedAt.After(now) ||
		!receipt.StagedAt.After(*operation.ExistingOperation.PreflightAt) {
		return errors.New("staged-artifact timestamp is missing, future-dated or outside the preflight window")
	}
	operation.ExistingOperation.StagedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	stagedPreflightAt := operation.ExistingOperation.PreflightAt.UTC()
	operation.ExistingOperation.StagedPreflightAt = &stagedPreflightAt
	digest, err := calculateExistingOperationStageReceiptDigest(*operation, receipt)
	if err != nil {
		operation.ExistingOperation.StagedPreflightSHA256 = ""
		operation.ExistingOperation.StagedPreflightAt = nil
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("staged-artifact receipt fingerprint does not match its contents")
	}
	foundStep := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "artifact_staging" {
			continue
		}
		if foundStep || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("artifact-staging journal step is missing, duplicated or not running")
		}
		foundStep = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.StagedAt
		operation.Steps[i].Detail = "The exact signed Linux archive is present in the private non-live staging directory. Remote size and SHA-256 were rechecked; no extraction, activation, service stop or database/configuration change occurred."
	}
	if !foundStep {
		return errors.New("artifact-staging journal step is missing")
	}
	stagedAt := receipt.StagedAt.UTC()
	operation.ExistingOperation.StagedAt = &stagedAt
	operation.ExistingOperation.StagedPath = receipt.Path
	operation.ExistingOperation.StagedSizeBytes = receipt.SizeBytes
	operation.ExistingOperation.StagedSHA256 = receipt.SHA256
	operation.ExistingOperation.StagedReceiptSHA256 = digest
	if requiresInspection {
		operation.Status = setupOperationInterrupted
		operation.RequiresInspection = true
		operation.LastError = "The staging receipt was returned, but the verified SSH session changed before Setup could confirm the final target state. Reconnect and inspect before continuing."
	}
	operation.Events = appendSetupOperationEvent(operation.Events, stagedAt,
		"Verified release artifact staged at "+receipt.Path+" with SHA-256 "+receipt.SHA256+"; activation remains blocked.")
	if err := validateSetupOperation(*operation); err != nil {
		return fmt.Errorf("validate staged-artifact journal receipt: %w", err)
	}
	return nil
}

// hashAndValidateVerifiedReleaseArchive hashes and validates a verified release archive.
func hashAndValidateVerifiedReleaseArchive(artifact *setupVerifiedReleaseArtifact) (*os.File, error) {
	if artifact == nil || artifact.ArchivePath == "" || artifact.SizeBytes <= 0 ||
		artifact.SizeBytes > setupReleaseMaxArchiveBytes ||
		!setupPlanDigestPattern.MatchString(artifact.Evidence.AssetSHA256) {
		return nil, errors.New("verified release archive is incomplete or outside size limits")
	}
	parentInfo, err := os.Lstat(filepath.Dir(artifact.ArchivePath))
	if err != nil || !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 || parentInfo.Mode().Perm() != 0700 {
		return nil, errors.New("verified release archive directory is not private")
	}
	fileInfo, err := os.Lstat(artifact.ArchivePath)
	if err != nil || !fileInfo.Mode().IsRegular() || fileInfo.Mode()&os.ModeSymlink != 0 || fileInfo.Mode().Perm() != 0600 ||
		fileInfo.Size() != artifact.SizeBytes {
		return nil, errors.New("verified release archive is not a private regular file of the expected size")
	}
	file, err := os.Open(artifact.ArchivePath)
	if err != nil {
		return nil, fmt.Errorf("open verified release archive: %w", err)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != artifact.SizeBytes {
		_ = file.Close()
		return nil, errors.New("opened release archive changed after provenance verification")
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("rehash local release archive before transfer: %w", err)
	}
	if hex.EncodeToString(hasher.Sum(nil)) != artifact.Evidence.AssetSHA256 {
		_ = file.Close()
		return nil, errors.New("local release archive checksum changed after provenance verification")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("rewind verified release archive: %w", err)
	}
	return file, nil
}

// stageVerifiedReleaseArtifactOnRemote stages the verified release artifact on the remote target.
func stageVerifiedReleaseArtifactOnRemote(
	client *ssh.Client,
	operation setupOperation,
	artifact *setupVerifiedReleaseArtifact,
	nonce string,
	useSudo bool,
) (existingOperationStageReceipt, error) {
	if err := validateFreshExistingOperationPreflight(operation, time.Now().UTC()); err != nil {
		return existingOperationStageReceipt{}, err
	}
	if artifact == nil || artifact.SizeBytes <= 0 ||
		!existingOperationReleaseEvidenceMatches(operation.ExistingOperation.Artifact, artifact.Evidence) ||
		artifact.SizeBytes != artifact.Evidence.AssetSizeBytes {
		return existingOperationStageReceipt{}, errors.New("retained release artifact differs from the approved signed release")
	}
	file, err := hashAndValidateVerifiedReleaseArchive(artifact)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	defer file.Close()

	existing, err := inspectRemoteExistingOperationStage(client, operation, useSudo)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	switch existing.State {
	case "staged":
		if existing.SizeBytes != uint64(artifact.SizeBytes) || existing.SHA256 != artifact.Evidence.AssetSHA256 {
			return existingOperationStageReceipt{}, errors.New("existing remote stage does not match the freshly verified signed archive")
		}
		digest, err := calculateExistingOperationStageReceiptDigest(operation, existing)
		if err != nil {
			return existingOperationStageReceipt{}, err
		}
		existing.ReceiptSHA256 = digest
		return existing, nil
	case "missing":
		// Continue with a fresh transfer only when the exact operation directory
		// is absent/empty. Partial, conflicting or unknown states fail closed.
	default:
		return existingOperationStageReceipt{}, errors.New("remote staging inspection returned a non-reusable state")
	}

	command, err := buildExistingOperationStageUploadCommand(
		operation, artifact.Evidence, artifact.SizeBytes, nonce, useSudo,
	)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	output, err := remoteInputOutputWithTimeout(
		client, command, file, existingOperationStageRemoteTimeout, existingOperationStageOutputLimit,
	)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	receipt, err := parseExistingOperationStageOutput(
		output, operation, artifact.Evidence, artifact.SizeBytes, time.Now().UTC(),
	)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	digest, err := calculateExistingOperationStageReceiptDigest(operation, receipt)
	if err != nil {
		return existingOperationStageReceipt{}, err
	}
	receipt.ReceiptSHA256 = digest
	return receipt, nil
}
