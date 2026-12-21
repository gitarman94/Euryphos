#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALLER="$ROOT/scripts/install.sh"
MODULE="$ROOT/go.mod"

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }

[[ -s "$INSTALLER" && -s "$MODULE" ]] || fail "installer or go.mod is missing"
toolchain="$(awk '$1 == "toolchain" { print $2; exit }' "$MODULE")"
[[ "$toolchain" =~ ^go[0-9]+\.[0-9]+(\.[0-9]+)?$ ]] || fail "go.mod must pin a valid toolchain directive"

grep -Fq 'GOTOOLCHAIN=auto GOMODCACHE="${TMP_DIR}/gomodcache" GOCACHE="${TMP_DIR}/gocache" go env GOVERSION' "$INSTALLER" ||
  fail "installer must resolve the toolchain using the isolated build cache"
[[ "$(grep -Fc 'GOTOOLCHAIN=auto GOMODCACHE=' "$INSTALLER")" -eq 3 ]] ||
  fail "toolchain resolution and both source builds must share GOTOOLCHAIN=auto and the isolated build cache"
if grep -Eq '^[[:space:]]*GOTOOLCHAIN=local([[:space:]]|$)' "$INSTALLER"; then
  fail "installer must not force the distribution bootstrap toolchain for module builds"
fi
grep -Fq 'go.mod' "$INSTALLER" || fail "installer must require the pinned module metadata"

# Exercise Go's module-aware selection from the repository root. Hosted CI
# installs the module-pinned version; the source installer separately supports
# a Go 1.23+ bootstrap toolchain through GOTOOLCHAIN=auto.
selected="$(cd "$ROOT" && GOTOOLCHAIN=auto go env GOVERSION)" ||
  fail "Go could not resolve the module-selected toolchain"
selected_version="${selected#go}"
required_version="${toolchain#go}"
[[ "$selected_version" == "$required_version" ]] ||
  fail "selected Go version $selected_version does not match go.mod toolchain $required_version"

pass "installer builds with the source module's pinned Go toolchain ($toolchain), not the distro bootstrap Go"
