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
	existingOperationPublishTimeout    = 8 * time.Minute
	existingOperationPublishOutputMax  = 4096
	existingOperationReleaseRoot       = "/opt/euryphos/releases"
)

const existingOperationPublishReleaseScript = `set -euo pipefail
umask 077
operation_id="${1:-}"
release_dir_name="${2:-}"
version_tag="${3:-}"
payload_manifest_sha="${4:-}"
server_size="${5:-}"
server_sha="${6:-}"
service_size="${7:-}"
service_sha="${8:-}"
license_size="${9:-}"
license_sha="${10:-}"
version_size="${11:-}"
version_sha="${12:-}"
nonce="${13:-}"

[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$release_dir_name" =~ ^[A-Za-z0-9._-]{1,120}-[a-f0-9]{12}$ ]] || exit 21
[[ "$version_tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || exit 22
[[ "$payload_manifest_sha" =~ ^[a-f0-9]{64}$ ]] || exit 23
[[ "$server_size" =~ ^[1-9][0-9]{1,8}$ && "$server_size" -le 268435456 ]] || exit 24
[[ "$server_sha" =~ ^[a-f0-9]{64}$ ]] || exit 25
[[ "$service_size" =~ ^[1-9][0-9]{0,4}$ && "$service_size" -le 65536 ]] || exit 26
[[ "$service_sha" =~ ^[a-f0-9]{64}$ ]] || exit 27
[[ "$license_size" =~ ^[1-9][0-9]{0,6}$ && "$license_size" -le 1048576 ]] || exit 28
[[ "$license_sha" =~ ^[a-f0-9]{64}$ ]] || exit 29
[[ "$version_size" =~ ^[1-9][0-9]{0,2}$ && "$version_size" -le 128 ]] || exit 30
[[ "$version_sha" =~ ^[a-f0-9]{64}$ ]] || exit 31
[[ "$nonce" =~ ^[a-f0-9]{16}$ ]] || exit 32

install_root='/opt/euryphos'
release_root='/opt/euryphos/releases'
operation_dir="/var/lib/euryphos/staging/$operation_id"
payload="$operation_dir/payload"
final="$release_root/$release_dir_name"
[[ -d /opt && ! -L /opt ]] || exit 33
[[ "$(stat -c '%U:%G:%a' -- /opt 2>/dev/null || true)" == 'root:root:755' ]] || exit 34
[[ -d "$install_root" && ! -L "$install_root" ]] || exit 35
[[ "$(stat -c '%U:%G:%a' -- "$install_root" 2>/dev/null || true)" == 'root:root:755' ]] || exit 36
[[ -d "$release_root" && ! -L "$release_root" ]] || exit 37
[[ "$(stat -c '%U:%G:%a' -- "$release_root" 2>/dev/null || true)" == 'root:root:755' ]] || exit 38
[[ -L "$install_root/current" ]] || exit 39
active_target="$(readlink -f -- "$install_root/current" 2>/dev/null || true)"
[[ "$active_target" == "$release_root/"* && -d "$active_target" && ! -L "$active_target" ]] || exit 40

[[ -d "$operation_dir" && ! -L "$operation_dir" ]] || exit 39
[[ "$(stat -c '%U:%G:%a' -- "$operation_dir" 2>/dev/null || true)" == 'root:root:700' ]] || exit 40
[[ -d "$payload" && ! -L "$payload" ]] || exit 41
[[ "$(stat -c '%U:%G:%a' -- "$payload" 2>/dev/null || true)" == 'root:root:700' ]] || exit 42

verify_release_directory() {
  local dir="$1" name actual_size actual_sha
  [[ -d "$dir" && ! -L "$dir" ]] || return 1
  [[ "$(stat -c '%U:%G:%a' -- "$dir" 2>/dev/null || true)" == 'root:root:755' ]] || return 1
  shopt -s nullglob dotglob
  local entries=("$dir"/*)
  [[ "${#entries[@]}" -eq 4 ]] || return 1
  for entry in "${entries[@]}"; do
    name="${entry##*/}"
    case "$name" in euryphos-server|euryphos.service|LICENSE|VERSION) ;; *) return 1 ;; esac
    [[ -f "$entry" && ! -L "$entry" ]] || return 1
    [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == 'root:root:1' ]] || return 1
  done
  [[ "$(stat -c '%a' -- "$dir/euryphos-server")" == '755' ]] || return 1
  for name in euryphos.service LICENSE VERSION; do
    [[ "$(stat -c '%a' -- "$dir/$name")" == '644' ]] || return 1
  done
  [[ "$(cat -- "$dir/VERSION")" == "$version_tag" ]] || return 1
  actual_size="$(stat -c '%s' -- "$dir/euryphos-server")"
  [[ "$actual_size" == "$server_size" ]] || return 1
  actual_sha="$(sha256sum -- "$dir/euryphos-server" | awk '{print $1}')"
  [[ "$actual_sha" == "$server_sha" ]] || return 1
  actual_size="$(stat -c '%s' -- "$dir/euryphos.service")"
  [[ "$actual_size" == "$service_size" ]] || return 1
  actual_sha="$(sha256sum -- "$dir/euryphos.service" | awk '{print $1}')"
  [[ "$actual_sha" == "$service_sha" ]] || return 1
  actual_size="$(stat -c '%s' -- "$dir/LICENSE")"
  [[ "$actual_size" == "$license_size" ]] || return 1
  actual_sha="$(sha256sum -- "$dir/LICENSE" | awk '{print $1}')"
  [[ "$actual_sha" == "$license_sha" ]] || return 1
  actual_size="$(stat -c '%s' -- "$dir/VERSION")"
  [[ "$actual_size" == "$version_size" ]] || return 1
  actual_sha="$(sha256sum -- "$dir/VERSION" | awk '{print $1}')"
  [[ "$actual_sha" == "$version_sha" ]] || return 1
  return 0
}

emit_receipt() {
  local state="$1" dir="$2"
  printf '__EURYPHOS_PUBLISH_STATE__=%s\n' "$state"
  printf '__EURYPHOS_PUBLISH_PATH__=%s\n' "$dir"
  printf '__EURYPHOS_PUBLISH_VERSION__=%s\n' "$version_tag"
  printf '__EURYPHOS_PUBLISH_MANIFEST_SHA256__=%s\n' "$payload_manifest_sha"
  printf '__EURYPHOS_PUBLISH_SERVER_SIZE__=%s\n' "$server_size"
  printf '__EURYPHOS_PUBLISH_SERVER_SHA256__=%s\n' "$server_sha"
  printf '__EURYPHOS_PUBLISH_SERVICE_SIZE__=%s\n' "$service_size"
  printf '__EURYPHOS_PUBLISH_SERVICE_SHA256__=%s\n' "$service_sha"
  printf '__EURYPHOS_PUBLISH_LICENSE_SIZE__=%s\n' "$license_size"
  printf '__EURYPHOS_PUBLISH_LICENSE_SHA256__=%s\n' "$license_sha"
  printf '__EURYPHOS_PUBLISH_VERSION_SIZE__=%s\n' "$version_size"
  printf '__EURYPHOS_PUBLISH_VERSION_SHA256__=%s\n' "$version_sha"
}

if [[ -e "$final" || -L "$final" ]]; then
  if verify_release_directory "$final"; then
    emit_receipt existing "$final"
    exit 0
  fi
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\n'
  exit 0
fi

shopt -s nullglob
partials=("$release_root/.$release_dir_name.tmp."*)
if (("${#partials[@]}" > 0)); then
  printf '__EURYPHOS_PUBLISH_STATE__=partial\n'
  exit 0
fi

for name in euryphos-server euryphos.service LICENSE VERSION; do
  source="$payload/$name"
  [[ -f "$source" && ! -L "$source" ]] || exit 43
  [[ "$(stat -c '%U:%G:%h' -- "$source" 2>/dev/null || true)" == 'root:root:1' ]] || exit 44
done
[[ "$(stat -c '%a' -- "$payload/euryphos-server")" == '755' ]] || exit 45
for name in euryphos.service LICENSE VERSION; do
  [[ "$(stat -c '%a' -- "$payload/$name")" == '644' ]] || exit 46
done
[[ "$(cat -- "$payload/VERSION")" == "$version_tag" ]] || exit 47
[[ "$(stat -c '%s' -- "$payload/euryphos-server")" == "$server_size" ]] || exit 48
[[ "$(sha256sum -- "$payload/euryphos-server" | awk '{print $1}')" == "$server_sha" ]] || exit 49
[[ "$(stat -c '%s' -- "$payload/euryphos.service")" == "$service_size" ]] || exit 50
[[ "$(sha256sum -- "$payload/euryphos.service" | awk '{print $1}')" == "$service_sha" ]] || exit 51
[[ "$(stat -c '%s' -- "$payload/LICENSE")" == "$license_size" ]] || exit 52
[[ "$(sha256sum -- "$payload/LICENSE" | awk '{print $1}')" == "$license_sha" ]] || exit 53
[[ "$(stat -c '%s' -- "$payload/VERSION")" == "$version_size" ]] || exit 54
[[ "$(sha256sum -- "$payload/VERSION" | awk '{print $1}')" == "$version_sha" ]] || exit 55

temporary="$(mktemp -d "$release_root/.$release_dir_name.tmp.$nonce.XXXXXX")"
install -o root -g root -m 0755 -- "$payload/euryphos-server" "$temporary/euryphos-server"
install -o root -g root -m 0644 -- "$payload/euryphos.service" "$temporary/euryphos.service"
install -o root -g root -m 0644 -- "$payload/LICENSE" "$temporary/LICENSE"
install -o root -g root -m 0644 -- "$payload/VERSION" "$temporary/VERSION"
chmod 0755 -- "$temporary"
sync -f "$temporary/euryphos-server"
sync -f "$temporary/euryphos.service"
sync -f "$temporary/LICENSE"
sync -f "$temporary/VERSION"
sync -f "$temporary"
if ! verify_release_directory "$temporary"; then
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\n'
  exit 0
fi
if ! mv -Tn -- "$temporary" "$final"; then
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\n'
  exit 0
fi
if [[ -e "$temporary" || -L "$temporary" ]]; then
  printf '__EURYPHOS_PUBLISH_STATE__=partial\n'
  exit 0
fi
sync -f "$release_root"
verify_release_directory "$final" || exit 56
emit_receipt created "$final"`

type existingOperationPublishedReleaseReceipt struct {
	State          string
	Path           string
	VersionDirName string
	Version        string
	Files          []existingOperationPayloadFile
	ManifestSHA256 string
	ReceiptSHA256  string
	PublishedAt    time.Time
}

type existingOperationPublishedReleasePayload struct {
	OperationID        string
	Target             setupOperationTarget
	ManifestSHA256     string
	LiveIdentitySHA256 string
	PayloadReceiptSHA256 string
	PayloadManifestSHA256 string
	PreflightSHA256    string
	PreflightAt        time.Time
	ReleasePath        string
	VersionDirName     string
	Version            string
	PublishedAt        time.Time
}

const existingOperationInspectPublishedReleaseScript = `set -euo pipefail
umask 077
release_dir_name="${1:-}"
version_tag="${2:-}"
payload_manifest_sha="${3:-}"
server_size="${4:-}"
server_sha="${5:-}"
service_size="${6:-}"
service_sha="${7:-}"
license_size="${8:-}"
license_sha="${9:-}"
version_size="${10:-}"
version_sha="${11:-}"
[[ "$release_dir_name" =~ ^[A-Za-z0-9._-]{1,120}-[a-f0-9]{12}$ ]] || exit 20
[[ "$version_tag" =~ ^v(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\\+[0-9A-Za-z.-]+)?$ ]] || exit 21
[[ "$payload_manifest_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
[[ "$server_size" =~ ^[1-9][0-9]{1,8}$ && "$server_size" -le 268435456 ]] || exit 23
[[ "$server_sha" =~ ^[a-f0-9]{64}$ ]] || exit 24
[[ "$service_size" =~ ^[1-9][0-9]{0,4}$ && "$service_size" -le 65536 ]] || exit 25
[[ "$service_sha" =~ ^[a-f0-9]{64}$ ]] || exit 26
[[ "$license_size" =~ ^[1-9][0-9]{0,6}$ && "$license_size" -le 1048576 ]] || exit 27
[[ "$license_sha" =~ ^[a-f0-9]{64}$ ]] || exit 28
[[ "$version_size" =~ ^[1-9][0-9]{0,2}$ && "$version_size" -le 128 ]] || exit 29
[[ "$version_sha" =~ ^[a-f0-9]{64}$ ]] || exit 30
release_root='/opt/euryphos/releases'
final="$release_root/$release_dir_name"
[[ -d /opt && ! -L /opt ]] || exit 31
[[ "$(stat -c '%U:%G:%a' -- /opt 2>/dev/null || true)" == 'root:root:755' ]] || exit 32
[[ -d /opt/euryphos && ! -L /opt/euryphos ]] || exit 33
[[ "$(stat -c '%U:%G:%a' -- /opt/euryphos 2>/dev/null || true)" == 'root:root:755' ]] || exit 34
[[ -d "$release_root" && ! -L "$release_root" ]] || exit 35
[[ "$(stat -c '%U:%G:%a' -- "$release_root" 2>/dev/null || true)" == 'root:root:755' ]] || exit 36
[[ -L /opt/euryphos/current ]] || exit 37
active_target="$(readlink -f -- /opt/euryphos/current 2>/dev/null || true)"
[[ "$active_target" == "$release_root/"* && -d "$active_target" && ! -L "$active_target" ]] || exit 38
if [[ ! -e "$final" && ! -L "$final" ]]; then
  shopt -s nullglob
  partials=("$release_root/.$release_dir_name.tmp."*)
  if (("${#partials[@]}" > 0)); then
    printf '__EURYPHOS_PUBLISH_STATE__=partial\\n'
  else
    printf '__EURYPHOS_PUBLISH_STATE__=missing\\n'
  fi
  exit 0
fi
if [[ ! -d "$final" || -L "$final" ]]; then
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'
  exit 0
fi
[[ "$(stat -c '%U:%G:%a' -- "$final" 2>/dev/null || true)" == 'root:root:755' ]] || {
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0;
}
shopt -s nullglob dotglob
entries=("$final"/*)
if (("${#entries[@]}" != 4)); then
  printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'
  exit 0
fi
for entry in "${entries[@]}"; do
  name="${entry##*/}"
  case "$name" in euryphos-server|euryphos.service|LICENSE|VERSION) ;; *) printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0 ;; esac
  [[ -f "$entry" && ! -L "$entry" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
  [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == 'root:root:1' ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
done
[[ "$(stat -c '%a' -- "$final/euryphos-server")" == '755' ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
for name in euryphos.service LICENSE VERSION; do
  [[ "$(stat -c '%a' -- "$final/$name")" == '644' ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
done
[[ "$(cat -- "$final/VERSION")" == "$version_tag" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(stat -c '%s' -- "$final/euryphos-server")" == "$server_size" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(sha256sum -- "$final/euryphos-server" | awk '{print $1}')" == "$server_sha" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(stat -c '%s' -- "$final/euryphos.service")" == "$service_size" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(sha256sum -- "$final/euryphos.service" | awk '{print $1}')" == "$service_sha" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(stat -c '%s' -- "$final/LICENSE")" == "$license_size" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(sha256sum -- "$final/LICENSE" | awk '{print $1}')" == "$license_sha" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(stat -c '%s' -- "$final/VERSION")" == "$version_size" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
[[ "$(sha256sum -- "$final/VERSION" | awk '{print $1}')" == "$version_sha" ]] || { printf '__EURYPHOS_PUBLISH_STATE__=conflict\\n'; exit 0; }
printf '__EURYPHOS_PUBLISH_STATE__=published\\n'
printf '__EURYPHOS_PUBLISH_PATH__=%s\\n' "$final"
printf '__EURYPHOS_PUBLISH_VERSION__=%s\\n' "$version_tag"
printf '__EURYPHOS_PUBLISH_MANIFEST_SHA256__=%s\\n' "$payload_manifest_sha"
printf '__EURYPHOS_PUBLISH_SERVER_SIZE__=%s\\n' "$server_size"
printf '__EURYPHOS_PUBLISH_SERVER_SHA256__=%s\\n' "$server_sha"
printf '__EURYPHOS_PUBLISH_SERVICE_SIZE__=%s\\n' "$service_size"
printf '__EURYPHOS_PUBLISH_SERVICE_SHA256__=%s\\n' "$service_sha"
printf '__EURYPHOS_PUBLISH_LICENSE_SIZE__=%s\\n' "$license_size"
printf '__EURYPHOS_PUBLISH_LICENSE_SHA256__=%s\\n' "$license_sha"
printf '__EURYPHOS_PUBLISH_VERSION_SIZE__=%s\\n' "$version_size"
printf '__EURYPHOS_PUBLISH_VERSION_SHA256__=%s\\n' "$version_sha"`

// existingOperationVersionDirectoryName returns the managed version directory for a published release.
func existingOperationVersionDirectoryName(versionTag, archiveSHA256 string) string {
	if !existingOperationVersionTagPattern.MatchString(versionTag) ||
		!setupPlanDigestPattern.MatchString(archiveSHA256) {
		return ""
	}
	var safe strings.Builder
	for _, char := range versionTag {
		switch {
		case char >= 'A' && char <= 'Z', char >= 'a' && char <= 'z',
			char >= '0' && char <= '9', char == '.', char == '_', char == '-':
			safe.WriteRune(char)
		default:
			safe.WriteByte('_')
		}
	}
	return safe.String() + "-" + archiveSHA256[:12]
}

// calculateExistingOperationPublishedReleaseReceiptDigest calculates the digest of a published release receipt.
func calculateExistingOperationPublishedReleaseReceiptDigest(
	operation setupOperation,
	receipt existingOperationPublishedReleaseReceipt,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.ExistingOperation.PayloadPreparedAt == nil ||
		operation.ExistingOperation.PayloadPreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PayloadReceiptSHA256) ||
		receipt.PublishedAt.IsZero() {
		return "", errors.New("published release receipt is missing its prepared payload or publication timestamp binding")
	}
	preflightDigest := operation.ExistingOperation.PublishedPreflightSHA256
	if preflightDigest == "" {
		preflightDigest = operation.ExistingOperation.PreflightSHA256
	}
	if !setupPlanDigestPattern.MatchString(preflightDigest) ||
		operation.ExistingOperation.PublishedPreflightAt == nil ||
		operation.ExistingOperation.PublishedPreflightAt.IsZero() {
		return "", errors.New("published release receipt is missing its original publication preflight")
	}
	expectedDir := existingOperationVersionDirectoryName(
		operation.ExistingOperation.Artifact.VersionTag,
		operation.ExistingOperation.Artifact.AssetSHA256,
	)
	expectedPath := existingOperationReleaseRoot + "/" + expectedDir
	if expectedDir == "" || receipt.VersionDirName != expectedDir || receipt.Path != expectedPath ||
		receipt.Version != operation.ExistingOperation.Artifact.VersionTag {
		return "", errors.New("published release directory does not match the approved version and archive checksum")
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(receipt.Files)
	if err != nil {
		return "", err
	}
	if receipt.ManifestSHA256 != "" && receipt.ManifestSHA256 != manifestDigest {
		return "", errors.New("published release file manifest fingerprint does not match the prepared payload")
	}
	if operation.ExistingOperation.PayloadManifestSHA256 != manifestDigest {
		return "", errors.New("published release file set differs from the prepared payload receipt")
	}
	payload := existingOperationPublishedReleasePayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		PayloadReceiptSHA256: operation.ExistingOperation.PayloadReceiptSHA256,
		PayloadManifestSHA256: operation.ExistingOperation.PayloadManifestSHA256,
		PreflightSHA256: preflightDigest,
		PreflightAt: operation.ExistingOperation.PublishedPreflightAt.UTC(),
		ReleasePath: receipt.Path,
		VersionDirName: receipt.VersionDirName,
		Version: receipt.Version,
		PublishedAt: receipt.PublishedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode published release receipt: %w", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// parseExistingOperationPublishedReleaseOutput parses and validates the remote release publication result.
func parseExistingOperationPublishedReleaseOutput(
	output string,
	operation setupOperation,
	publishedAt time.Time,
) (existingOperationPublishedReleaseReceipt, error) {
	fields := map[string]string{}
	for _, line := range strings.Fields(output) {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "__EURYPHOS_PUBLISH_") {
			continue
		}
		if _, duplicate := fields[parts[0]]; duplicate {
			return existingOperationPublishedReleaseReceipt{}, errors.New("remote published-release result contains duplicate metadata")
		}
		fields[parts[0]] = parts[1]
	}
	state := fields["__EURYPHOS_PUBLISH_STATE__"]
	if state != "created" && state != "existing" && state != "published" {
		return existingOperationPublishedReleaseReceipt{}, fmt.Errorf(
			"remote published-release result is missing a confirmed state (parsed %d markers; output prefix %q)",
			len(fields), boundedSetupDetail(output, 320),
		)
	}
	dirName := existingOperationVersionDirectoryName(
		operation.ExistingOperation.Artifact.VersionTag,
		operation.ExistingOperation.Artifact.AssetSHA256,
	)
	path := existingOperationReleaseRoot + "/" + dirName
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		dirName == "" || fields["__EURYPHOS_PUBLISH_PATH__"] != path ||
		fields["__EURYPHOS_PUBLISH_VERSION__"] != operation.ExistingOperation.Artifact.VersionTag ||
		publishedAt.IsZero() {
		return existingOperationPublishedReleaseReceipt{}, errors.New("remote published-release result is not bound to the approved operation and exact release")
	}
	files := make([]existingOperationPayloadFile, 0, 4)
	for _, spec := range []struct {
		name string
		prefix string
	}{
		{name:"euryphos-server",prefix:"__EURYPHOS_PUBLISH_SERVER"},
		{name:"euryphos.service",prefix:"__EURYPHOS_PUBLISH_SERVICE"},
		{name:"LICENSE",prefix:"__EURYPHOS_PUBLISH_LICENSE"},
		{name:"VERSION",prefix:"__EURYPHOS_PUBLISH_VERSION"},
	} {
		size, err := strconv.ParseUint(fields[spec.prefix+"_SIZE__"], 10, 64)
		if err != nil {
			return existingOperationPublishedReleaseReceipt{}, errors.New("published release file size is missing or invalid")
		}
		digest := fields[spec.prefix+"_SHA256__"]
		if !setupPlanDigestPattern.MatchString(digest) {
			return existingOperationPublishedReleaseReceipt{}, errors.New("published release file hash is missing or invalid")
		}
		files = append(files, existingOperationPayloadFile{Name:spec.name,SizeBytes:size,SHA256:digest})
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(files)
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, err
	}
	if fields["__EURYPHOS_PUBLISH_MANIFEST_SHA256__"] != manifestDigest ||
		manifestDigest != operation.ExistingOperation.PayloadManifestSHA256 {
		return existingOperationPublishedReleaseReceipt{}, errors.New("published-release file manifest differs from the verified prepared payload")
	}
	return existingOperationPublishedReleaseReceipt{
		State: state, Path: path, VersionDirName: dirName,
		Version: operation.ExistingOperation.Artifact.VersionTag,
		Files: files, ManifestSHA256: manifestDigest, PublishedAt: publishedAt.UTC(),
	}, nil
}

// recordExistingOperationPublishedRelease records the verified published release receipt.
func recordExistingOperationPublishedRelease(
	operation *setupOperation,
	receipt existingOperationPublishedReleaseReceipt,
	now time.Time,
) error {
	if operation == nil || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.PayloadPreparedAt == nil ||
		operation.ExistingOperation.PublishedAt != nil ||
		operation.ExistingOperation.PreflightAt == nil {
		return errors.New("approved operation is not ready to publish a versioned release directory")
	}
	if now.IsZero() || receipt.PublishedAt.IsZero() || receipt.PublishedAt.After(now) ||
		!receipt.PublishedAt.After(*operation.ExistingOperation.PayloadPreparedAt) ||
		!receipt.PublishedAt.After(*operation.ExistingOperation.PreflightAt) {
		return errors.New("published release timestamp is missing, future-dated or outside the prepared-payload window")
	}
	operation.ExistingOperation.PublishedPreflightSHA256 = operation.ExistingOperation.PreflightSHA256
	publishedPreflightAt := operation.ExistingOperation.PreflightAt.UTC()
	operation.ExistingOperation.PublishedPreflightAt = &publishedPreflightAt
	digest, err := calculateExistingOperationPublishedReleaseReceiptDigest(*operation, receipt)
	if err != nil {
		operation.ExistingOperation.PublishedPreflightSHA256 = ""
		operation.ExistingOperation.PublishedPreflightAt = nil
		return err
	}
	if receipt.ReceiptSHA256 != "" && receipt.ReceiptSHA256 != digest {
		return errors.New("published release receipt fingerprint does not match its contents")
	}
	found := false
	for i := range operation.Steps {
		if operation.Steps[i].Name != "release_publication" {
			continue
		}
		if found || operation.Steps[i].Status != "running" || operation.Steps[i].StartedAt == nil {
			return errors.New("release-publication journal step is missing, duplicated or not running")
		}
		found = true
		operation.Steps[i].Status = "succeeded"
		operation.Steps[i].FinishedAt = &receipt.PublishedAt
		operation.Steps[i].Detail = "The exact four-file release payload is present in its versioned /opt/euryphos/releases directory. The current symlink, systemd unit, running service, configuration and SQLite database were not changed."
	}
	if !found {
		return errors.New("release-publication journal step is missing")
	}
	publishedAt := receipt.PublishedAt.UTC()
	operation.ExistingOperation.PublishedAt = &publishedAt
	operation.ExistingOperation.PublishedReleasePath = receipt.Path
	operation.ExistingOperation.PublishedVersionDirName = receipt.VersionDirName
	operation.ExistingOperation.PublishedVersion = receipt.Version
	operation.ExistingOperation.PublishedManifestSHA256 = receipt.ManifestSHA256
	operation.ExistingOperation.PublishedReceiptSHA256 = digest
	operation.Events = appendSetupOperationEvent(operation.Events, publishedAt,
		"Prepared Euryphos release published into the inactive versioned release directory "+receipt.Path+"; the active symlink remains unchanged.")
	return validateSetupOperation(*operation)
}


// remoteExistingOperationPublishedReleaseOutput reads the published release state from the remote target.
func remoteExistingOperationPublishedReleaseOutput(
	client *ssh.Client,
	operation setupOperation,
	files []existingOperationPayloadFile,
	nonce string,
	useSudo bool,
) (existingOperationPublishedReleaseReceipt, error) {
	// The implementation below is intentionally split from the HTTP workflow:
	// callers must first re-inspect the remote payload and compare its manifest.
	command, err := buildExistingOperationPublishReleaseCommandWithFiles(operation, files, nonce, useSudo)
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingOperationPublishTimeout, existingOperationPublishOutputMax)
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, fmt.Errorf("publish prepared payload into inactive versioned release directory: %w", err)
	}
	receipt, err := parseExistingOperationPublishedReleaseOutput(output, operation, time.Now().UTC())
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, err
	}
	return receipt, nil
}

// buildExistingOperationPublishReleaseCommandWithFiles builds the remote command that publishes the verified release files.
func buildExistingOperationPublishReleaseCommandWithFiles(
	operation setupOperation,
	files []existingOperationPayloadFile,
	nonce string,
	useSudo bool,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.PayloadPreparedAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.PayloadManifestSHA256) ||
		!existingOperationStageNoncePattern.MatchString(nonce) {
		return "", errors.New("approved prepared payload is not ready for release publication")
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(files)
	if err != nil {
		return "", err
	}
	if manifestDigest != operation.ExistingOperation.PayloadManifestSHA256 {
		return "", errors.New("inspected payload file manifest differs from the approved prepared-payload receipt")
	}
	args := []string{
		operation.ID,
		existingOperationVersionDirectoryName(operation.ExistingOperation.Artifact.VersionTag, operation.ExistingOperation.Artifact.AssetSHA256),
		operation.ExistingOperation.Artifact.VersionTag,
		manifestDigest,
	}
	for _, file := range files {
		args = append(args, strconv.FormatUint(file.SizeBytes, 10), file.SHA256)
	}
	args = append(args, nonce)
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_PUBLISH_RELEASE'\n" +
		existingOperationPublishReleaseScript + "\nEURYPHOS_PUBLISH_RELEASE", nil
}

// inspectRemoteExistingOperationPublishedRelease inspects the published release on the remote target.
func inspectRemoteExistingOperationPublishedRelease(
	client *ssh.Client,
	operation setupOperation,
	files []existingOperationPayloadFile,
	useSudo bool,
) (existingOperationPublishedReleaseReceipt, error) {
	command, err := buildExistingOperationInspectPublishedReleaseCommand(operation, files, useSudo)
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, 30*time.Second, existingOperationPublishOutputMax)
	if err != nil {
		return existingOperationPublishedReleaseReceipt{}, fmt.Errorf("inspect versioned release directory: %w", err)
	}
	state := parsePublishState(output)
	switch state {
	case "missing", "partial", "conflict":
		return existingOperationPublishedReleaseReceipt{State: state}, nil
	case "published":
		return parseExistingOperationPublishedReleaseOutput(output, operation, time.Now().UTC())
	default:
		return existingOperationPublishedReleaseReceipt{}, errors.New("read-only release inspection returned an unknown state")
	}
}

// buildExistingOperationInspectPublishedReleaseCommand builds the remote command that inspects a published release.
func buildExistingOperationInspectPublishedReleaseCommand(
	operation setupOperation,
	files []existingOperationPayloadFile,
	useSudo bool,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil {
		return "", errors.New("existing-deployment operation is unavailable")
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(files)
	if err != nil {
		return "", err
	}
	if manifestDigest != operation.ExistingOperation.PayloadManifestSHA256 {
		return "", errors.New("inspected payload manifest differs from the approved prepared payload")
	}
	args := []string{
		existingOperationVersionDirectoryName(operation.ExistingOperation.Artifact.VersionTag, operation.ExistingOperation.Artifact.AssetSHA256),
		operation.ExistingOperation.Artifact.VersionTag,
		manifestDigest,
	}
	for _, file := range files {
		args = append(args, strconv.FormatUint(file.SizeBytes, 10), file.SHA256)
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(args, " ") + " <<'EURYPHOS_INSPECT_PUBLISHED_RELEASE'\\n" +
		existingOperationInspectPublishedReleaseScript + "\\nEURYPHOS_INSPECT_PUBLISHED_RELEASE", nil
}

// parsePublishState parses the recorded release publication state.
func parsePublishState(output string) string {
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if strings.HasPrefix(line, "__EURYPHOS_PUBLISH_STATE__=") {
			return strings.TrimPrefix(line, "__EURYPHOS_PUBLISH_STATE__=")
		}
	}
	return ""
}
