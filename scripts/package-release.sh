#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

usage() {
  echo "Usage: scripts/package-release.sh <vX.Y.Z[-prerelease][+build]> <output-directory>" >&2
  exit 2
}

[[ $# -eq 2 ]] || usage
VERSION_TAG="$1"
OUTPUT_DIR="$2"

if [[ ! "$VERSION_TAG" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  echo "Release tag must be a semantic version beginning with v (for example v1.2.3)." >&2
  exit 2
fi
[[ -n "$OUTPUT_DIR" && "$OUTPUT_DIR" != "/" ]] || usage

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd -P)"
OUTPUT_PARENT="$(dirname -- "$OUTPUT_DIR")"
OUTPUT_BASE="$(basename -- "$OUTPUT_DIR")"
[[ "$OUTPUT_BASE" != "." && "$OUTPUT_BASE" != ".." ]] || usage
mkdir -p -- "$OUTPUT_PARENT"
OUTPUT_PARENT="$(cd -- "$OUTPUT_PARENT" && pwd -P)"
OUTPUT_DIR="$OUTPUT_PARENT/$OUTPUT_BASE"
if [[ -e "$OUTPUT_DIR" || -L "$OUTPUT_DIR" ]]; then
  echo "Refusing to overwrite an existing release output directory: $OUTPUT_DIR" >&2
  exit 1
fi

ASSETS=(
  "euryphos-linux-amd64.tar.gz"
  "euryphos-linux-arm64.tar.gz"
  "euryphos-linux-amd64.rpm"
  "euryphos-linux-arm64.rpm"
)

WORK_DIR="$(mktemp -d)"
SELINUX_POLICY="${EURYPHOS_SELINUX_POLICY:-$WORK_DIR/euryphos-selinux.pp}"
if [[ -z "${EURYPHOS_SELINUX_POLICY:-}" ]]; then
  bash "$SCRIPT_DIR/build-selinux-policy.sh" "$SELINUX_POLICY"
else
  [[ -f "$SELINUX_POLICY" && ! -L "$SELINUX_POLICY" && -s "$SELINUX_POLICY" ]] || {
    echo "Precompiled Euryphos SELinux policy is missing or unsafe: $SELINUX_POLICY" >&2
    exit 1
  }
fi
STAGING_DIR="$(mktemp -d "$OUTPUT_PARENT/.$OUTPUT_BASE.release.XXXXXX")"
cleanup() {
  rm -rf -- "$WORK_DIR"
  [[ -z "$STAGING_DIR" ]] || rm -rf -- "$STAGING_DIR"
}
trap cleanup EXIT

for architecture in amd64 arm64; do
  archive="euryphos-linux-${architecture}.tar.gz"
  package_dir="$WORK_DIR/package-${architecture}"
  mkdir -m 0700 -- "$package_dir"

  echo "Building Euryphos $VERSION_TAG for linux/$architecture."
  (
    cd "$REPO_ROOT"
    GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH="$architecture" \
      go build -trimpath -ldflags="-s -w" \
      -o "$package_dir/euryphos-server" ./cmd/euryphos-server
    GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH="$architecture" \
      go build -trimpath -ldflags="-s -w" \
      -o "$package_dir/euryphos-pki" ./cmd/euryphos-pki
  )

  install -m 0644 -- "$REPO_ROOT/deploy/euryphos.service" "$package_dir/euryphos.service"
  install -m 0644 -- "$REPO_ROOT/deploy/euryphos-nats.service" "$package_dir/euryphos-nats.service"
  install -m 0644 -- "$REPO_ROOT/LICENSE" "$package_dir/LICENSE"
  install -m 0644 -- "$SELINUX_POLICY" "$package_dir/euryphos-selinux.pp"
  printf '%s\n' "$VERSION_TAG" > "$package_dir/VERSION"
  chmod 0644 "$package_dir/VERSION"
  chmod 0755 "$package_dir/euryphos-server" "$package_dir/euryphos-pki"

  tar --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner \
    -C "$package_dir" -cf - . | gzip -n -9 > "$STAGING_DIR/$archive"

  archive_listing="$WORK_DIR/$architecture.list"
  tar -tzf "$STAGING_DIR/$archive" > "$archive_listing"
  for required in euryphos-server euryphos-pki euryphos.service euryphos-nats.service LICENSE VERSION euryphos-selinux.pp; do
    grep -Fxq "./$required" "$archive_listing" || {
      echo "$archive is missing ./$required." >&2
      exit 1
    }
  done
  embedded_version="$(tar -xOzf "$STAGING_DIR/$archive" ./VERSION)"
  [[ "$embedded_version" == "$VERSION_TAG" ]] || {
    echo "$archive embeds VERSION=$embedded_version, expected $VERSION_TAG." >&2
    exit 1
  }
  echo "Packaged $archive."

  rpm_asset="euryphos-linux-${architecture}.rpm"
  rpm_output="$STAGING_DIR/$rpm_asset"
  "$SCRIPT_DIR/package-rpm-payload.sh" "$VERSION_TAG" "$package_dir" "$rpm_output" "$architecture"

  roundtrip_dir="$WORK_DIR/roundtrip-$architecture"
  mkdir -m 0700 -- "$roundtrip_dir"
  "$SCRIPT_DIR/extract-rpm-payload.sh" "$rpm_output" "$roundtrip_dir" "$VERSION_TAG" "$architecture"
  for required in euryphos-server euryphos-pki euryphos.service euryphos-nats.service LICENSE VERSION euryphos-selinux.pp; do
    cmp -- "$package_dir/$required" "$roundtrip_dir/$required" || {
      echo "$rpm_asset did not round-trip the exact $required payload." >&2
      exit 1
    }
  done
  echo "Packaged and round-trip verified $rpm_asset."
done

(
  cd "$STAGING_DIR"
  sha256sum "${ASSETS[@]}" > SHA256SUMS
  sha256sum --check SHA256SUMS
)

# Publish the complete verified asset set with one same-filesystem directory rename.
mv -T -- "$STAGING_DIR" "$OUTPUT_DIR"
STAGING_DIR=""
echo "Release package set is ready in $OUTPUT_DIR."
