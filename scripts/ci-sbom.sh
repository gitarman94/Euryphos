#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

readonly SYFT_VERSION="1.57.2"
readonly SYFT_CHECKSUMS_SHA256="73e421a829285be9a2af92d56ff93d8287c34f0515eaac7c2081f06031cab4bd"
readonly GRANT_VERSION="0.7.0"
readonly GRANT_CHECKSUMS_SHA256="cfdf48ce316ab118e838c1ea532f1b34fc63b2eebdc482469a93fdc5dba6b1a7"
readonly GOVULNCHECK_VERSION="v1.10.0"

: "${RUNNER_TEMP:=${TMPDIR:-/tmp}}"
: "${GITHUB_SHA:=local}"
TOOLS_DIR="${RUNNER_TEMP}/euryphos-sbom-tools"
ARTIFACT_DIR="${ROOT}/artifacts/supply-chain"
rm -rf "$TOOLS_DIR" "$ARTIFACT_DIR"
mkdir -p "$TOOLS_DIR/bin" "$ARTIFACT_DIR"
: > "$ARTIFACT_DIR/tool-modules.txt"

download_verified_release_tool() {
  local name="$1" version="$2" checksum_hash="$3" asset="$4" binary="$5"
  local base="https://github.com/anchore/$name/releases/download/v$version"
  local checksums="$TOOLS_DIR/${name}_${version}_checksums.txt"
  local archive="$TOOLS_DIR/$asset"
  local expected

  curl --fail --location --retry 3 --silent --show-error "$base/${name}_${version}_checksums.txt" -o "$checksums"
  printf '%s  %s\n' "$checksum_hash" "$checksums" | sha256sum --check --status || {
    echo "Pinned checksum-manifest digest mismatch for $name $version" >&2
    return 1
  }

  curl --fail --location --retry 3 --silent --show-error "$base/$asset" -o "$archive"
  expected="$(awk -v asset="$asset" '$2 == asset { print $1 }' "$checksums")"
  [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || {
    echo "Pinned release checksum manifest does not contain $asset" >&2
    return 1
  }
  printf '%s  %s\n' "$expected" "$archive" | sha256sum --check --status || {
    echo "Release archive checksum mismatch for $asset" >&2
    return 1
  }

  local extract="$TOOLS_DIR/${name}-${version}"
  mkdir -p "$extract"
  tar -xzf "$archive" -C "$extract" "$binary"
  install -m 0755 "$extract/$binary" "$TOOLS_DIR/bin/$name"
}

download_verified_release_tool syft "$SYFT_VERSION" "$SYFT_CHECKSUMS_SHA256" "syft_${SYFT_VERSION}_linux_amd64.tar.gz" syft
download_verified_release_tool grant "$GRANT_VERSION" "$GRANT_CHECKSUMS_SHA256" "grant_${GRANT_VERSION}_linux_amd64.tar.gz" grant

export PATH="$TOOLS_DIR/bin:$PATH"
syft version | grep -F "$SYFT_VERSION"
grant version | grep -F "$GRANT_VERSION"

# govulncheck is installed from its exact Go module version. Go verifies the
# module through its checksum database; no unpinned @latest installation.
GOBIN="$TOOLS_DIR/bin" go install "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK_VERSION"
printf '%s\n' 'Go Vulnerability Database records are CC-BY-4.0; source: https://vuln.go.dev/' > "$ARTIFACT_DIR/govulncheck-data-attribution.txt"
govulncheck -version | tee "$ARTIFACT_DIR/govulncheck-version.txt"
grep -F "$GOVULNCHECK_VERSION" "$ARTIFACT_DIR/govulncheck-version.txt"

# Inventory the exact govulncheck binary before staging source licenses, so its
# complete transitive Go module graph is included alongside Syft and Grant.
syft "$TOOLS_DIR/bin/govulncheck" -o syft-json="$ARTIFACT_DIR/govulncheck.syft.json"
jq -r '.artifacts[]? | select(.type == "go-module" and .version != "" and .version != "UNKNOWN" and (.name | split("/")[0] | contains(".")) and .name != "golang.org/toolchain" and (.name | startswith("golang.org/x/telemetry") | not)) | "\(.name)@\(.version)"' "$ARTIFACT_DIR/govulncheck.syft.json" >> "$ARTIFACT_DIR/tool-modules.txt"

# Preserve and verify official release SBOMs. Their Go module entries are
# expanded to source in the module cache so Grant can inspect actual license files.
for tool in syft grant; do
  case "$tool" in
    syft) version="$SYFT_VERSION" ;;
    grant) version="$GRANT_VERSION" ;;
  esac
  asset="${tool}_${version}_linux_amd64.sbom"
  base="https://github.com/anchore/$tool/releases/download/v$version"
  checksums="$TOOLS_DIR/${tool}_${version}_checksums.txt"
  curl --fail --location --retry 3 --silent --show-error "$base/$asset" -o "$ARTIFACT_DIR/$asset"
  expected="$(awk -v asset="$asset" '$2 == asset { print $1 }' "$checksums")"
  [[ "$expected" =~ ^[0-9a-f]{64}$ ]] || {
    echo "Pinned release checksum manifest does not contain $asset" >&2
    exit 1
  }
  printf '%s  %s\n' "$expected" "$ARTIFACT_DIR/$asset" | sha256sum --check --status || {
    echo "Official SBOM checksum mismatch for $asset" >&2
    exit 1
  }
  jq -r '.artifacts[]? | select(.type == "go-module" and .version != "" and .version != "UNKNOWN" and (.name | split("/")[0] | contains(".")) and .name != "golang.org/toolchain" and (.name | startswith("golang.org/x/telemetry") | not)) | "\(.name)@\(.version)"' "$ARTIFACT_DIR/$asset" >> "$ARTIFACT_DIR/tool-modules.txt"
done
printf 'golang.org/x/vuln@%s\n' "$GOVULNCHECK_VERSION" >> "$ARTIFACT_DIR/tool-modules.txt"

# Download exact source trees for every project and scanner module. Do not
# include the Go toolchain distribution or its telemetry metadata: these are
# build-host components, not Euryphos or scanner dependencies.
go mod download all
go list -m -json all | jq -r 'select(.Version != null and .Version != "" and .Path != "golang.org/toolchain" and (.Path | startswith("golang.org/x/telemetry") | not)) | "\(.Path)@\(.Version)"' > "$ARTIFACT_DIR/project-modules.txt"
cat "$ARTIFACT_DIR/tool-modules.txt" "$ARTIFACT_DIR/project-modules.txt" | sort -u > "$ARTIFACT_DIR/all-modules.txt"
LICENSE_SCAN_DIR="$TOOLS_DIR/license-scan"
mkdir -p "$LICENSE_SCAN_DIR"
while IFS= read -r module_version; do
  [[ -n "$module_version" ]] || continue
  module_json="$(go mod download -json "$module_version")"
  module_dir="$(printf '%s' "$module_json" | jq -r '.Dir // empty')"
  [[ -n "$module_dir" && -d "$module_dir" ]] || {
    echo "Go module source directory unavailable for $module_version" >&2
    exit 1
  }
  target_name="$(printf '%s' "$module_version" | sha256sum | cut -c1-20)"
  mkdir -p "$LICENSE_SCAN_DIR/$target_name"
  cp -a "$module_dir/." "$LICENSE_SCAN_DIR/$target_name/"
done < "$ARTIFACT_DIR/all-modules.txt"

# Generate machine-readable SBOMs for the complete repository/module graph and
# the exact govulncheck binary used by this pipeline.
syft dir:. -o spdx-json="$ARTIFACT_DIR/euryphos-server.spdx.json"
syft dir:. -o cyclonedx-json="$ARTIFACT_DIR/euryphos-server.cyclonedx.json"
syft "$TOOLS_DIR/bin/govulncheck" -o spdx-json="$ARTIFACT_DIR/govulncheck.spdx.json"
# Grant fails closed for unlicensed, unknown or non-allowlisted Go modules.
syft "dir:$LICENSE_SCAN_DIR" -o spdx-json="$ARTIFACT_DIR/go-module-sources.spdx.json"
grant check --config .github/sbom-license-policy.yaml "$ARTIFACT_DIR/go-module-sources.spdx.json" 2>&1 | tee "$ARTIFACT_DIR/module-license-report.txt"

# JSON mode preserves findings without making an untriaged vulnerability
# baseline block every source change. govulncheck uses exit code 3 when it finds
# vulnerabilities; treat that as a report, but fail on actual scanner errors.
set +e
govulncheck -json ./... > "$ARTIFACT_DIR/govulncheck.json"
govulncheck_status=$?
set -e
printf '%s\n' "$govulncheck_status" > "$ARTIFACT_DIR/govulncheck-exit-status.txt"
if [[ "$govulncheck_status" -ne 0 && "$govulncheck_status" -ne 3 ]]; then
  echo "govulncheck failed with status $govulncheck_status" >&2
  exit "$govulncheck_status"
fi

printf 'Supply-chain artifacts written to %s\n' "$ARTIFACT_DIR"
