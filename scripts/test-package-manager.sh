#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf -- "$TMP_DIR"' EXIT
mkdir -p "$TMP_DIR/bin"
export EURYPHOS_TEST_LOG="$TMP_DIR/commands.log"
: > "$EURYPHOS_TEST_LOG"

cat > "$TMP_DIR/bin/apt-get" <<'MOCK'
#!/usr/bin/env bash
printf 'apt-get %s\n' "$*" >> "$EURYPHOS_TEST_LOG"
MOCK
cat > "$TMP_DIR/bin/dnf" <<'MOCK'
#!/usr/bin/env bash
printf 'dnf %s\n' "$*" >> "$EURYPHOS_TEST_LOG"
MOCK
chmod 0755 "$TMP_DIR/bin/apt-get" "$TMP_DIR/bin/dnf"
PATH="$TMP_DIR/bin:$PATH"
# shellcheck source=package-manager.sh
. "$SCRIPT_DIR/package-manager.sh"


euryphos_install_base_packages apt
euryphos_install_base_packages dnf
euryphos_install_go_build_dependency apt
euryphos_install_go_build_dependency dnf

grep -Fq 'apt-get update' "$EURYPHOS_TEST_LOG"
grep -Fq 'apt-get install -y --no-install-recommends ca-certificates curl jq sqlite3 util-linux iproute2' "$EURYPHOS_TEST_LOG"
grep -Fq 'dnf install -y --setopt=gpgcheck=1 ca-certificates curl jq sqlite util-linux iproute shadow-utils coreutils tar gzip policycoreutils policycoreutils-python-utils selinux-policy-targeted gnupg2 rpm rpm-build cpio' "$EURYPHOS_TEST_LOG"
grep -Fq 'apt-get install -y --no-install-recommends golang-go' "$EURYPHOS_TEST_LOG"
grep -Fq 'dnf install -y --setopt=gpgcheck=1 golang' "$EURYPHOS_TEST_LOG"
if grep -Eq 'apt-get (upgrade|dist-upgrade)|dnf (upgrade|distro-sync)' "$EURYPHOS_TEST_LOG"; then
  echo "Package adapter attempted a broad operating-system upgrade." >&2
  exit 1
fi

euryphos_version_at_least 2.63.0 2.63.0
euryphos_version_at_least 2.64.1 2.63.0
euryphos_version_at_least 2.100.0 2.63.0
if euryphos_version_at_least 2.62.9 2.63.0; then
  echo "Older version was incorrectly accepted." >&2
  exit 1
fi
echo "Package-manager adapter tests passed."
