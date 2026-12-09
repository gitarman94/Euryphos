package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationPayloadPrepareTimeout = 12 * time.Minute
	existingOperationPayloadOutputLimit    = 4096
)

var existingOperationPayloadNames = []string{
	"euryphos-server", "euryphos.service", "LICENSE", "VERSION",
}

const existingOperationPayloadPrepareScript = `set -euo pipefail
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
operation_dir="/var/lib/euryphos/staging/$operation_id"
archive="$operation_dir/$asset_name"
payload="$operation_dir/payload"
[[ -d '/var/lib/euryphos' && ! -L '/var/lib/euryphos' ]] || exit 26
[[ -d '/var/lib/euryphos/staging' && ! -L '/var/lib/euryphos/staging' ]] || exit 27
[[ "$(stat -c '%U:%G:%a' -- '/var/lib/euryphos/staging' 2>/dev/null || true)" == 'root:root:700' ]] || exit 28
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 29
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 30
[[ -f "$archive" && ! -L "$archive" ]] || exit 31
[[ "$(stat -c '%U:%G:%a:%h' -- "$archive" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 32
[[ "$(stat -c '%s' -- "$archive")" == "$expected_size" ]] || exit 33
[[ "$(sha256sum -- "$archive" | awk '{print $1}')" == "$expected_sha" ]] || exit 34

verify_payload() {
  [[ -d "$payload" && ! -L "$payload" ]] || return 1
  [[ "$(stat -c '%U:%G:%a' -- "$payload" 2>/dev/null || true)" == 'root:root:700' ]] || return 1
  shopt -s nullglob dotglob
  entries=("$payload"/*)
  [[ "${#entries[@]}" -eq 4 ]] || return 1
  for entry in "${entries[@]}"; do
    name="${entry##*/}"
    case "$name" in
      euryphos-server|euryphos.service|LICENSE|VERSION) ;;
      *) return 1 ;;
    esac
    [[ -f "$entry" && ! -L "$entry" ]] || return 1
    [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == 'root:root:1' ]] || return 1
  done
  [[ -x "$payload/euryphos-server" ]] || return 1
  [[ "$(cat -- "$payload/VERSION")" == "$version_tag" ]] || return 1
  [[ "$(stat -c '%a' -- "$payload/euryphos-server")" == '755' ]] || return 1
  for name in euryphos.service LICENSE VERSION; do
    [[ "$(stat -c '%a' -- "$payload/$name")" == '644' ]] || return 1
  done
  server_size="$(stat -c '%s' -- "$payload/euryphos-server")"
  service_size="$(stat -c '%s' -- "$payload/euryphos.service")"
  license_size="$(stat -c '%s' -- "$payload/LICENSE")"
  version_size="$(stat -c '%s' -- "$payload/VERSION")"
  [[ "$server_size" =~ ^[1-9][0-9]*$ && "$server_size" -le 268435456 ]] || return 1
  [[ "$service_size" =~ ^[1-9][0-9]*$ && "$service_size" -le 65536 ]] || return 1
  [[ "$license_size" =~ ^[1-9][0-9]*$ && "$license_size" -le 1048576 ]] || return 1
  [[ "$version_size" =~ ^[1-9][0-9]*$ && "$version_size" -le 128 ]] || return 1
  [[ "$version_size" -eq $(("${#version_tag}" + 1)) ]] || return 1
  server_sha="$(sha256sum -- "$payload/euryphos-server" | awk '{print $1}')"
  service_sha="$(sha256sum -- "$payload/euryphos.service" | awk '{print $1}')"
  license_sha="$(sha256sum -- "$payload/LICENSE" | awk '{print $1}')"
  version_sha="$(sha256sum -- "$payload/VERSION" | awk '{print $1}')"
  printf '__EURYPHOS_PAYLOAD_PATH__=%s\n' "$payload"
  printf '__EURYPHOS_PAYLOAD_VERSION__=%s\n' "$version_tag"
  printf '__EURYPHOS_PAYLOAD_SERVER_SIZE__=%s\n' "$server_size"
  printf '__EURYPHOS_PAYLOAD_SERVER_SHA256__=%s\n' "$server_sha"
  printf '__EURYPHOS_PAYLOAD_SERVICE_SIZE__=%s\n' "$service_size"
  printf '__EURYPHOS_PAYLOAD_SERVICE_SHA256__=%s\n' "$service_sha"
  printf '__EURYPHOS_PAYLOAD_LICENSE_SIZE__=%s\n' "$license_size"
  printf '__EURYPHOS_PAYLOAD_LICENSE_SHA256__=%s\n' "$license_sha"
  printf '__EURYPHOS_PAYLOAD_VERSION_SIZE__=%s\n' "$version_size"
  printf '__EURYPHOS_PAYLOAD_VERSION_SHA256__=%s\n' "$version_sha"
}

if [[ -e "$payload" || -L "$payload" ]]; then
  if verify_payload; then
    printf '__EURYPHOS_PAYLOAD_STATE__=existing\n'
    exit 0
  fi
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'
  exit 0
fi
shopt -s nullglob
partials=("$operation_dir"/.payload.*.partial)
if (("${#partials[@]}" > 0)); then
  printf '__EURYPHOS_PAYLOAD_STATE__=partial\n'
  exit 0
fi

listing="$(timeout -k 5 120 tar -tvzf "$archive" | head -n 6)"
entry_count=0
root_directory_count=0
total_uncompressed=0
has_server=0
has_service=0
has_license=0
has_version=0
while IFS= read -r line; do
  type="${line:0:1}"
  entry="${line##* }"
  if [[ "$entry" == './' ]]; then
    [[ "$type" == 'd' ]] || exit 35
    ((root_directory_count += 1))
    continue
  fi
  [[ "$type" == '-' ]] || exit 36
  entry_size="$(awk '{print $3}' <<< "$line")"
  [[ "$entry_size" =~ ^[0-9]+$ ]] || exit 37
  case "$entry" in
    './euryphos-server')
      has_server=1
      [[ "$entry_size" -gt 0 && "$entry_size" -le 268435456 ]] || exit 38
      ;;
    './euryphos.service')
      has_service=1
      [[ "$entry_size" -gt 0 && "$entry_size" -le 65536 ]] || exit 39
      ;;
    './LICENSE')
      has_license=1
      [[ "$entry_size" -gt 0 && "$entry_size" -le 1048576 ]] || exit 40
      ;;
    './VERSION')
      has_version=1
      [[ "$entry_size" -gt 0 && "$entry_size" -le 128 ]] || exit 41
      ;;
    *) exit 42 ;;
  esac
  total_uncompressed=$((total_uncompressed + entry_size))
  [[ "$total_uncompressed" -le 270000000 ]] || exit 43
  ((entry_count += 1))
  ((entry_count <= 4)) || exit 44
done <<< "$listing"
[[ "$root_directory_count" -eq 1 && "$entry_count" -eq 4 &&
   "$has_server" -eq 1 && "$has_service" -eq 1 &&
   "$has_license" -eq 1 && "$has_version" -eq 1 ]] || exit 45

temporary="$operation_dir/.payload.$nonce.partial"
[[ ! -e "$temporary" && ! -L "$temporary" ]] || exit 40
install -d -o root -g root -m 0700 -- "$temporary"
sync -f "$operation_dir"
timeout -k 5 600 tar --no-same-owner --no-same-permissions -xzf "$archive" -C "$temporary"
shopt -s nullglob dotglob
extracted=("$temporary"/*)
[[ "${#extracted[@]}" -eq 4 ]] || exit 41
for path in "${extracted[@]}"; do
  name="${path##*/}"
  case "$name" in
    euryphos-server|euryphos.service|LICENSE|VERSION) ;;
    *) exit 42 ;;
  esac
  [[ -f "$path" && ! -L "$path" ]] || exit 43
done
[[ "$(cat -- "$temporary/VERSION")" == "$version_tag" ]] || exit 44
chown root:root -- "${extracted[@]}"
chmod 0755 -- "$temporary/euryphos-server"
chmod 0644 -- "$temporary/euryphos.service" "$temporary/LICENSE" "$temporary/VERSION"
sync -f "$temporary/euryphos-server"
sync -f "$temporary/euryphos.service"
sync -f "$temporary/LICENSE"
sync -f "$temporary/VERSION"
sync -f "$temporary"
if ! mv -Tn -- "$temporary" "$payload"; then
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'
  exit 0
fi
if [[ -e "$temporary" || -L "$temporary" ]]; then
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'
  exit 0
fi
sync -f "$operation_dir"
verify_payload
printf '__EURYPHOS_PAYLOAD_STATE__=created\n'`

type existingOperationPayloadFile struct {
	Name      string
	SizeBytes uint64
	SHA256    string
}

type existingOperationPayloadReceipt struct {
	State          string
	Path           string
	Version        string
	Files          []existingOperationPayloadFile
	ManifestSHA256 string
	ReceiptSHA256  string
	PreparedAt     time.Time
}

type existingOperationPayloadManifest struct {
	Files []existingOperationPayloadFile
}

type existingOperationPayloadReceiptPayload struct {
	OperationID        string
	Target             setupOperationTarget
	ManifestSHA256     string
	LiveIdentitySHA256 string
	PreflightSHA256    string
	PreflightAt        time.Time
	StageReceiptSHA256 string
	PayloadPath        string
	Version            string
	Manifest           string
	PreparedAt         time.Time
}

// validateExistingOperationPayloadFiles validates the files included in the deployment payload.
func validateExistingOperationPayloadFiles(files []existingOperationPayloadFile) error {
	if len(files) != len(existingOperationPayloadNames) {
		return errors.New("prepared release payload does not contain exactly four expected files")
	}
	limits := map[string]uint64{
		"euryphos-server": 268435456,
		"euryphos.service": 65536,
		"LICENSE": 1048576,
		"VERSION": 128,
	}
	for i, name := range existingOperationPayloadNames {
		file := files[i]
		if file.Name != name || file.SizeBytes == 0 || file.SizeBytes > limits[name] ||
			!setupPlanDigestPattern.MatchString(file.SHA256) {
			return fmt.Errorf("prepared release payload entry %d is invalid", i)
		}
	}
	return nil
}

// calculateExistingOperationPayloadManifestDigest calculates the digest of the deployment payload manifest.
func calculateExistingOperationPayloadManifestDigest(files []existingOperationPayloadFile) (string, error) {
	if err := validateExistingOperationPayloadFiles(files); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(existingOperationPayloadManifest{Files: files})
	if err != nil {
		return "", fmt.Errorf("encode prepared payload manifest: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// parseExistingOperationPayloadOutput parses and validates the remote payload preparation result.
func parseExistingOperationPayloadOutput(
	output string,
	operation setupOperation,
	preparedAt time.Time,
) (existingOperationPayloadReceipt, error) {
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_PAYLOAD_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return existingOperationPayloadReceipt{}, errors.New("remote payload result contains duplicate metadata")
		}
		fields[parts[0]] = parts[1]
	}
	state := fields["__EURYPHOS_PAYLOAD_STATE__"]
	if state != "created" && state != "existing" && state != "prepared" {
		return existingOperationPayloadReceipt{}, errors.New("remote payload result is missing a valid preparation state")
	}
	expectedPath := existingOperationStageRoot + "/" + operation.ID + "/payload"
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		fields["__EURYPHOS_PAYLOAD_PATH__"] != expectedPath ||
		fields["__EURYPHOS_PAYLOAD_VERSION__"] != operation.ExistingOperation.Artifact.VersionTag ||
		preparedAt.IsZero() {
		return existingOperationPayloadReceipt{}, errors.New("remote payload result is not bound to the approved operation and release version")
	}
	parseFile := func(name, prefix string) (existingOperationPayloadFile, error) {
		size, err := strconv.ParseUint(fields[prefix+"_SIZE__"], 10, 64)
		if err != nil {
			return existingOperationPayloadFile{}, errors.New("remote payload file size is missing or invalid")
		}
		digest := fields[prefix+"_SHA256__"]
		if !setupPlanDigestPattern.MatchString(digest) {
			return existingOperationPayloadFile{}, errors.New("remote payload file SHA-256 is missing or invalid")
		}
		return existingOperationPayloadFile{Name: name, SizeBytes: size, SHA256: digest}, nil
	}
	files := make([]existingOperationPayloadFile, 0, 4)
	for _, spec := range []struct {
		name   string
		prefix string
	}{
		{name: "euryphos-server", prefix: "__EURYPHOS_PAYLOAD_SERVER"},
		{name: "euryphos.service", prefix: "__EURYPHOS_PAYLOAD_SERVICE"},
		{name: "LICENSE", prefix: "__EURYPHOS_PAYLOAD_LICENSE"},
		{name: "VERSION", prefix: "__EURYPHOS_PAYLOAD_VERSION"},
	} {
		file, err := parseFile(spec.name, spec.prefix)
		if err != nil {
			return existingOperationPayloadReceipt{}, err
		}
		files = append(files, file)
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(files)
	if err != nil {
		return existingOperationPayloadReceipt{}, err
	}
	return existingOperationPayloadReceipt{
		State: state, Path: expectedPath, Version: operation.ExistingOperation.Artifact.VersionTag,
		Files: files, ManifestSHA256: manifestDigest, PreparedAt: preparedAt.UTC(),
	}, nil
}

// calculateExistingOperationPayloadReceiptDigest calculates the digest of the verified payload receipt.
func calculateExistingOperationPayloadReceiptDigest(
	operation setupOperation,
	receipt existingOperationPayloadReceipt,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.ExistingOperation.StagedAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.StagedReceiptSHA256) ||
		operation.ExistingOperation.PayloadPreflightAt == nil ||
		operation.ExistingOperation.PayloadPreflightAt.IsZero() ||
		receipt.Path != existingOperationStageRoot+"/"+operation.ID+"/payload" ||
		receipt.Version != operation.ExistingOperation.Artifact.VersionTag ||
		receipt.PreparedAt.IsZero() {
		return "", errors.New("prepared payload receipt is missing its stage, preflight or version binding")
	}
	preflightDigest := operation.ExistingOperation.PayloadPreflightSHA256
	if preflightDigest == "" {
		preflightDigest = operation.ExistingOperation.PreflightSHA256
	}
	if !setupPlanDigestPattern.MatchString(preflightDigest) {
		return "", errors.New("prepared payload receipt is missing its original preflight fingerprint")
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(receipt.Files)
	if err != nil {
		return "", err
	}
	if receipt.ManifestSHA256 != "" && receipt.ManifestSHA256 != manifestDigest {
		return "", errors.New("prepared payload manifest fingerprint does not match its file list")
	}
	payload := existingOperationPayloadReceiptPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		PreflightSHA256: preflightDigest,
		PreflightAt: operation.ExistingOperation.PayloadPreflightAt.UTC(),
		StageReceiptSHA256: operation.ExistingOperation.StagedReceiptSHA256,
		PayloadPath: receipt.Path,
		Version: receipt.Version,
		Manifest: manifestDigest,
		PreparedAt: receipt.PreparedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode prepared payload receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// recordExistingOperationPayloadReceipt records the verified deployment payload receipt.
func recordExistingOperationPayloadReceipt(
	operation *setupOperation,
	receipt existingOperationPayloadReceipt,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.StagedAt == nil ||
		operation.ExistingOperation.PayloadPreparedAt != nil ||
		operation.ExistingOperation.PreflightAt == nil {
		return errors.New("approved operation is not ready to record a prepared payload")
	}
	if now.IsZero() || receipt.PreparedAt.IsZero() || receipt.PreparedAt.After(now) ||
		!receipt.PreparedAt.After(*operation.ExistingOperation.StagedAt) ||
		!receipt.PreparedAt.After(*operation.ExistingOperation.PreflightAt) {
		return errors.New("prepared payload timestamp is missing, future-dated or outside the verified stage window")
	}
	operation.ExistingOperation.PayloadPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	payloadPreflightAt := operation.ExistingOperation.PreflightAt.UTC()
	operation.ExistingOperation.PayloadPreflightAt = &payloadPreflightAt
	digest, err := calculateExistingOperationPayloadReceiptDigest(*operation, receipt)
	if err != nil {
		operation.ExistingOperation.PayloadPreflightSHA256 = ""
		operation.ExistingOperation.PayloadPreflightAt = nil
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("prepared payload receipt fingerprint does not match its contents")
	}
	foundStep := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "payload_preparation" {
			continue
		}
		if foundStep || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("payload-preparation journal step is missing, duplicated or not running")
		}
		foundStep = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.PreparedAt
		operation.Steps[i].Detail = "The four-file signed release payload was extracted into the private non-live payload directory; exact version, ownership, modes and file SHA-256 values were verified. No active service, configuration or database state was changed."
	}
	if !foundStep {
		return errors.New("payload-preparation journal step is missing")
	}
	preparedAt := receipt.PreparedAt.UTC()
	operation.ExistingOperation.PayloadPreparedAt = &preparedAt
	operation.ExistingOperation.PayloadPath = receipt.Path
	operation.ExistingOperation.PayloadVersion = receipt.Version
	operation.ExistingOperation.PayloadManifestSHA256 = receipt.ManifestSHA256
	operation.ExistingOperation.PayloadReceiptSHA256 = digest
	operation.Events = appendSetupOperationEvent(operation.Events, preparedAt,
		"Verified release payload prepared at "+receipt.Path+"; active installation remains untouched.")
	return validateSetupOperation(*operation)
}

const existingOperationPayloadInspectScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
asset_name="${2:-}"
expected_size="${3:-}"
expected_sha="${4:-}"
version_tag="${5:-}"
[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$asset_name" =~ ^euryphos-linux-(amd64|arm64)\.tar\.gz$ ]] || exit 21
[[ "$expected_size" =~ ^[1-9][0-9]{0,9}$ ]] || exit 22
[[ "$expected_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$version_tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || exit 24
operation_dir="/var/lib/euryphos/staging/$operation_id"
archive="$operation_dir/$asset_name"
payload="$operation_dir/payload"
[[ -d '/var/lib/euryphos' && ! -L '/var/lib/euryphos' ]] || exit 25
[[ -d '/var/lib/euryphos/staging' && ! -L '/var/lib/euryphos/staging' ]] || exit 26
[[ "$(stat -c '%U:%G:%a' -- '/var/lib/euryphos/staging' 2>/dev/null || true)" == 'root:root:700' ]] || exit 27
[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 28
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 29
[[ -f "$archive" && ! -L "$archive" ]] || exit 30
[[ "$(stat -c '%U:%G:%a:%h' -- "$archive" 2>/dev/null || true)" == 'root:root:600:1' ]] || exit 31
[[ "$(stat -c '%s' -- "$archive")" == "$expected_size" ]] || exit 32
[[ "$(sha256sum -- "$archive" | awk '{print $1}')" == "$expected_sha" ]] || exit 33
if [[ ! -e "$payload" && ! -L "$payload" ]]; then
  shopt -s nullglob
  partials=("$operation_dir"/.payload.*.partial)
  if (("${#partials[@]}" > 0)); then
    printf '__EURYPHOS_PAYLOAD_STATE__=partial\n'
  else
    printf '__EURYPHOS_PAYLOAD_STATE__=missing\n'
  fi
  exit 0
fi
if [[ ! -d "$payload" || -L "$payload" ]]; then
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'
  exit 0
fi
[[ "$(stat -c '%U:%G:%a' -- "$payload" 2>/dev/null || true)" == 'root:root:700' ]] || {
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0;
}
shopt -s nullglob dotglob
entries=("$payload"/*)
if (("${#entries[@]}" != 4)); then
  printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'
  exit 0
fi
for entry in "${entries[@]}"; do
  name="${entry##*/}"
  case "$name" in euryphos-server|euryphos.service|LICENSE|VERSION) ;; *) printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0 ;; esac
  [[ -f "$entry" && ! -L "$entry" ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
  [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == 'root:root:1' ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
done
[[ -x "$payload/euryphos-server" && "$(stat -c '%a' -- "$payload/euryphos-server")" == '755' ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
for name in euryphos.service LICENSE VERSION; do
  [[ "$(stat -c '%a' -- "$payload/$name")" == '644' ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
done
[[ "$(cat -- "$payload/VERSION")" == "$version_tag" ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
server_size="$(stat -c '%s' -- "$payload/euryphos-server")"
service_size="$(stat -c '%s' -- "$payload/euryphos.service")"
license_size="$(stat -c '%s' -- "$payload/LICENSE")"
version_size="$(stat -c '%s' -- "$payload/VERSION")"
[[ "$server_size" =~ ^[1-9][0-9]*$ && "$server_size" -le 268435456 ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
[[ "$service_size" =~ ^[1-9][0-9]*$ && "$service_size" -le 65536 ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
[[ "$license_size" =~ ^[1-9][0-9]*$ && "$license_size" -le 1048576 ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
[[ "$version_size" =~ ^[1-9][0-9]*$ && "$version_size" -eq $(("${#version_tag}" + 1)) ]] || { printf '__EURYPHOS_PAYLOAD_STATE__=conflict\n'; exit 0; }
printf '__EURYPHOS_PAYLOAD_STATE__=prepared\n'
printf '__EURYPHOS_PAYLOAD_PATH__=%s\n' "$payload"
printf '__EURYPHOS_PAYLOAD_VERSION__=%s\n' "$version_tag"
printf '__EURYPHOS_PAYLOAD_SERVER_SIZE__=%s\n' "$server_size"
printf '__EURYPHOS_PAYLOAD_SERVER_SHA256__=%s\n' "$(sha256sum -- "$payload/euryphos-server" | awk '{print $1}')"
printf '__EURYPHOS_PAYLOAD_SERVICE_SIZE__=%s\n' "$service_size"
printf '__EURYPHOS_PAYLOAD_SERVICE_SHA256__=%s\n' "$(sha256sum -- "$payload/euryphos.service" | awk '{print $1}')"
printf '__EURYPHOS_PAYLOAD_LICENSE_SIZE__=%s\n' "$license_size"
printf '__EURYPHOS_PAYLOAD_LICENSE_SHA256__=%s\n' "$(sha256sum -- "$payload/LICENSE" | awk '{print $1}')"
printf '__EURYPHOS_PAYLOAD_VERSION_SIZE__=%s\n' "$version_size"
printf '__EURYPHOS_PAYLOAD_VERSION_SHA256__=%s\n' "$(sha256sum -- "$payload/VERSION" | awk '{print $1}')"`

// buildExistingOperationPayloadInspectCommand builds the remote command that inspects a deployment payload.
func buildExistingOperationPayloadInspectCommand(operation setupOperation, useSudo bool) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		!setupPlanIDPattern.MatchString(operation.ID) {
		return "", errors.New("existing-deployment payload identity is invalid")
	}
	evidence := operation.ExistingOperation.Artifact
	if err := validateSetupReleaseVerificationEvidence(evidence, operation.Target.Architecture); err != nil {
		return "", err
	}
	args := []string{
		operation.ID, evidence.AssetName, strconv.FormatInt(evidence.AssetSizeBytes, 10),
		evidence.AssetSHA256, evidence.VersionTag,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_PAYLOAD_INSPECT'\n" +
		existingOperationPayloadInspectScript + "\nEURYPHOS_PAYLOAD_INSPECT", nil
}

// inspectRemoteExistingOperationPayload inspects the prepared deployment payload on the remote target.
func inspectRemoteExistingOperationPayload(
	client *ssh.Client,
	operation setupOperation,
	useSudo bool,
) (existingOperationPayloadReceipt, error) {
	command, err := buildExistingOperationPayloadInspectCommand(operation, useSudo)
	if err != nil {
		return existingOperationPayloadReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, 30*time.Second, existingOperationPayloadOutputLimit)
	if err != nil {
		return existingOperationPayloadReceipt{}, fmt.Errorf("inspect the private non-live payload directory: %w", err)
	}
	state := ""
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.HasPrefix(line, "__EURYPHOS_PAYLOAD_STATE__=") {
			state = strings.TrimPrefix(line, "__EURYPHOS_PAYLOAD_STATE__=")
			break
		}
	}
	switch state {
	case "prepared":
		preparedAt := time.Now().UTC()
		if operation.ExistingOperation.PayloadPreparedAt != nil {
			preparedAt = operation.ExistingOperation.PayloadPreparedAt.UTC()
		}
		receipt, err := parseExistingOperationPayloadOutput(output, operation, preparedAt)
		if err != nil {
			return existingOperationPayloadReceipt{}, err
		}
		if operation.ExistingOperation.PayloadPreparedAt != nil {
			digest, err := calculateExistingOperationPayloadReceiptDigest(operation, receipt)
			if err != nil {
				return existingOperationPayloadReceipt{}, err
			}
			receipt.ReceiptSHA256 = digest
		}
		return receipt, nil
	case "missing", "partial", "conflict":
		return existingOperationPayloadReceipt{State: state}, nil
	default:
		return existingOperationPayloadReceipt{}, errors.New("remote payload inspection returned an unknown state")
	}
}

// buildExistingOperationPayloadPrepareCommand builds the remote command that prepares a deployment payload.
func buildExistingOperationPayloadPrepareCommand(
	operation setupOperation,
	nonce string,
	useSudo bool,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.StagedAt == nil ||
		operation.ExistingOperation.StagedSizeBytes != uint64(operation.ExistingOperation.Artifact.AssetSizeBytes) ||
		!existingOperationStageNoncePattern.MatchString(nonce) {
		return "", errors.New("approved staged release is not ready for non-live payload preparation")
	}
	evidence := operation.ExistingOperation.Artifact
	if err := validateSetupReleaseVerificationEvidence(evidence, operation.Target.Architecture); err != nil {
		return "", err
	}
	args := []string{
		operation.ID, evidence.AssetName, strconv.FormatInt(evidence.AssetSizeBytes, 10),
		evidence.AssetSHA256, evidence.VersionTag, nonce,
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_PAYLOAD_PREPARE'\n" +
		existingOperationPayloadPrepareScript + "\nEURYPHOS_PAYLOAD_PREPARE", nil
}

// prepareExistingOperationPayloadOnRemote prepares and verifies the deployment payload on the remote target.
func prepareExistingOperationPayloadOnRemote(
	client *ssh.Client,
	operation setupOperation,
	nonce string,
	useSudo bool,
) (existingOperationPayloadReceipt, error) {
	command, err := buildExistingOperationPayloadPrepareCommand(operation, nonce, useSudo)
	if err != nil {
		return existingOperationPayloadReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(
		client, command, existingOperationPayloadPrepareTimeout, existingOperationPayloadOutputLimit,
	)
	if err != nil {
		return existingOperationPayloadReceipt{}, fmt.Errorf("prepare verified release in the private non-live payload directory: %w", err)
	}
	receipt, err := parseExistingOperationPayloadOutput(output, operation, time.Now().UTC())
	if err != nil {
		return existingOperationPayloadReceipt{}, err
	}
	digest, err := calculateExistingOperationPayloadReceiptDigest(operation, receipt)
	if err != nil {
		return existingOperationPayloadReceipt{}, err
	}
	receipt.ReceiptSHA256 = digest
	return receipt, nil
}
