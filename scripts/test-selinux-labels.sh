#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf -- "$TMP_DIR"' EXIT
mkdir -p "$TMP_DIR/bin" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/var/lib/nats"
export EURYPHOS_SELINUX_TEST_DIR="$TMP_DIR"
export EURYPHOS_SELINUX_TEST_MODE="Enforcing"

cat > "$TMP_DIR/bin/getenforce" <<'MOCK'
#!/usr/bin/env bash
printf '%s\n' "$EURYPHOS_SELINUX_TEST_MODE"
MOCK
cat > "$TMP_DIR/bin/semanage" <<'MOCK'
#!/usr/bin/env bash
set -e
if [[ "$1" == fcontext && "$2" == -l ]]; then
  cat "$EURYPHOS_SELINUX_TEST_DIR/custom-contexts"
  exit 0
fi
printf '%s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_DIR/semanage.log"
if [[ "$1" == fcontext && ( "$2" == -a || "$2" == -m ) ]]; then
  action="$2"
  type="$4"
  pattern="$5"
  tmp="$EURYPHOS_SELINUX_TEST_DIR/custom-contexts.tmp"
  grep -Fv "$pattern " "$EURYPHOS_SELINUX_TEST_DIR/custom-contexts" > "$tmp" || true
  printf '%s all files system_u:object_r:%s:s0\n' "$pattern" "$type" >> "$tmp"
  mv "$tmp" "$EURYPHOS_SELINUX_TEST_DIR/custom-contexts"
fi
MOCK
cat > "$TMP_DIR/bin/restorecon" <<'MOCK'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_DIR/restorecon.log"
MOCK
chmod 0755 "$TMP_DIR/bin/"*
: > "$TMP_DIR/custom-contexts"
: > "$TMP_DIR/semanage.log"
: > "$TMP_DIR/restorecon.log"
PATH="$TMP_DIR/bin:$PATH"
# shellcheck source=selinux-labels.sh
. "$SCRIPT_DIR/selinux-labels.sh"

set -x

euryphos_apply_selinux_file_contexts \
  "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" \
  "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/var/lib/nats"
first_count="$(wc -l < "$TMP_DIR/semanage.log")"
echo "First semanage count=$first_count"
[[ "$first_count" -eq 5 ]]
euryphos_apply_selinux_file_contexts \
  "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" \
  "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/var/lib/nats"
second_count="$(wc -l < "$TMP_DIR/semanage.log")"
echo "Second semanage count=$second_count"
[[ "$second_count" -eq "$first_count" ]]
restorecon_count="$(wc -l < "$TMP_DIR/restorecon.log")"
echo "restorecon count=$restorecon_count"
[[ "$restorecon_count" -eq 2 ]]

EURYPHOS_SELINUX_TEST_MODE="Permissive"
euryphos_apply_selinux_file_contexts "$TMP_DIR/opt/euryphos" 2>"$TMP_DIR/permissive.err"
grep -Fq 'SELinux is Permissive' "$TMP_DIR/permissive.err"

EURYPHOS_SELINUX_TEST_MODE="Disabled"
if euryphos_apply_selinux_file_contexts "$TMP_DIR/opt/euryphos" 2>/dev/null; then
  echo "Disabled SELinux was accepted." >&2
  exit 1
fi
[[ "$(wc -l < "$TMP_DIR/semanage.log")" -eq "$second_count" ]]
echo "SELinux file-context tests passed."
