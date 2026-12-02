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
cat > "$tmp/rhel10" <<'EOF'
ID=rhel
VERSION_ID="10.0"
EOF
cat > "$tmp/rocky9" <<'EOF'
ID=rocky
VERSION_ID="9.6"
EOF
cat > "$tmp/almalinux10" <<'EOF'
ID=almalinux
VERSION_ID="10.0"
EOF
cat > "$tmp/ubuntu" <<'EOF'
ID=ubuntu
VERSION_ID="24.04"
ID_LIKE=debian
EOF
cat > "$tmp/debian12" <<'EOF'
ID=debian
VERSION_ID="12"
EOF
cat > "$tmp/rhel8" <<'EOF'
ID=rhel
VERSION_ID="8.10"
EOF
cat > "$tmp/almalinux9" <<'EOF'
ID=almalinux
VERSION_ID="9.6"
ID_LIKE="rhel centos fedora"
EOF
cat > "$tmp/oracle10" <<'EOF'
ID=ol
VERSION_ID="10.0"
ID_LIKE="fedora"
EOF
cat > "$tmp/centos10" <<'EOF'
ID=centos
VERSION_ID="10"
ID_LIKE="rhel fedora"
EOF
cat > "$tmp/fedora42" <<'EOF'
ID=fedora
VERSION_ID="42"
ID_LIKE="rhel centos"
EOF
cat > "$tmp/unknown" <<'EOF'
ID=exampleos
VERSION_ID=1
EOF

assert_platform debian13 'debian|debian|13|apt|supported'
assert_platform rhel9 'rhel|rhel|9.5|dnf|supported'
assert_platform rhel10 'rhel|rhel|10.0|dnf|supported'
assert_platform rocky10 'rhel|rocky|10.0|dnf|supported'
assert_platform rocky9 'rhel|rocky|9.6|dnf|supported'
assert_platform ubuntu 'debian-compatible|ubuntu|24.04|none|unsupported'
assert_platform debian12 'debian|debian|12|apt|unsupported'
assert_platform rhel8 'rhel|rhel|8.10|dnf|unsupported'
assert_platform almalinux9 'rhel|almalinux|9.6|dnf|supported'
assert_platform almalinux10 'rhel|almalinux|10.0|dnf|supported'
assert_platform oracle10 'rhel|ol|10.0|dnf|recognized-unsupported'
assert_platform centos10 'rhel|centos|10|dnf|recognized-unsupported'
assert_platform fedora42 'rhel-compatible|fedora|42|none|unsupported'
assert_platform unknown 'unknown|exampleos|1|none|unsupported'
if euryphos_platform_info "$tmp/missing" >/dev/null 2>&1; then
  echo "FAIL missing os-release was accepted" >&2
  exit 1
fi
echo "Platform detection contract tests passed."
