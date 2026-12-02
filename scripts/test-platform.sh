#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=platform.sh
. "$SCRIPT_DIR/platform.sh"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT

assert_platform() {
  local name="$1" expected="$2" actual
  actual="$(euryphos_platform_info "$tmp/$name")"
  [[ "$actual" == "$expected" ]] || {
    printf 'FAIL %s: expected <%s>, got <%s>\n' "$name" "$expected" "$actual" >&2
    exit 1
  }
}
cat > "$tmp/debian13" <<'EOF'
ID=debian
VERSION_ID="13"
EOF
cat > "$tmp/rhel9" <<'EOF'
ID="rhel"
VERSION_ID="9.5"
ID_LIKE="fedora"
EOF
cat > "$tmp/rocky10" <<'EOF'
ID=rocky
VERSION_ID="10.0"
EOF
cat > "$tmp/ubuntu" <<'EOF'
ID=ubuntu
VERSION_ID="24.04"
ID_LIKE=debian
EOF
cat > "$tmp/unknown" <<'EOF'
ID=exampleos
VERSION_ID=1
EOF

assert_platform debian13 'debian|debian|13|apt|supported'
assert_platform rhel9 'rhel|rhel|9.5|dnf|recognized-unsupported'
assert_platform rocky10 'rhel|rocky|10.0|dnf|recognized-unsupported'
assert_platform ubuntu 'debian-compatible|ubuntu|24.04|none|unsupported'
assert_platform unknown 'unknown|exampleos|1|none|unsupported'
if euryphos_platform_info "$tmp/missing" >/dev/null 2>&1; then
  echo "FAIL missing os-release was accepted" >&2
  exit 1
fi
echo "Platform detection contract tests passed."
