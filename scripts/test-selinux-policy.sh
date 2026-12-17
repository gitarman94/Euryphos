#!/usr/bin/env bash
set -Eeuo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf -- "$TMP_DIR"' EXIT
mkdir -p "$TMP_DIR/bin" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/var/lib/nats" "$TMP_DIR/systemd/multi-user.target.wants" "$TMP_DIR/run/euryphos-setup-bootstrap"
touch "$TMP_DIR/systemd/euryphos.service" "$TMP_DIR/systemd/euryphos-nats.service"
ln -s ../euryphos.service "$TMP_DIR/systemd/multi-user.target.wants/euryphos.service"
ln -s ../euryphos-nats.service "$TMP_DIR/systemd/multi-user.target.wants/euryphos-nats.service"
export EURYPHOS_SELINUX_TEST_DIR="$TMP_DIR"
export EURYPHOS_SELINUX_TEST_MODE="Enforcing"
export EURYPHOS_SELINUX_TEST_MODULE_STATE="$TMP_DIR/module-state"
export EURYPHOS_SELINUX_TEST_PORTS_FILE="$TMP_DIR/port-state"
export EURYPHOS_SELINUX_TEST_CONTEXTS=""
export EURYPHOS_SELINUX_TEST_LOG="$TMP_DIR/calls.log"
printf '0\n' > "$EURYPHOS_SELINUX_TEST_MODULE_STATE"
: > "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
: > "$EURYPHOS_SELINUX_TEST_LOG"

cat > "$TMP_DIR/bin/getenforce" <<'MOCK'
#!/usr/bin/env bash
printf '%s\n' "$EURYPHOS_SELINUX_TEST_MODE"
MOCK
cat > "$TMP_DIR/bin/semodule" <<'MOCK'
#!/usr/bin/env bash
set -e
case "$1" in
  -l)
    if grep -qx 1 "$EURYPHOS_SELINUX_TEST_MODULE_STATE"; then
      echo 'euryphos 1.0.0'
    fi
    ;;
  -i)
    [[ -s "$2" ]]
    printf '1\n' > "$EURYPHOS_SELINUX_TEST_MODULE_STATE"
    printf 'install %s\n' "$2" >> "$EURYPHOS_SELINUX_TEST_LOG"
    ;;
  -r)
    grep -qx 1 "$EURYPHOS_SELINUX_TEST_MODULE_STATE"
    printf '0\n' > "$EURYPHOS_SELINUX_TEST_MODULE_STATE"
    printf 'remove %s\n' "$2" >> "$EURYPHOS_SELINUX_TEST_LOG"
    ;;
  *) exit 2 ;;
esac
MOCK
cat > "$TMP_DIR/bin/semanage" <<'MOCK'
#!/usr/bin/env bash
set -e
case "$1 $2" in
  'fcontext -l') printf '%s\n' "$EURYPHOS_SELINUX_TEST_CONTEXTS" ;;
  'fcontext -d')
    printf 'delete-fcontext %s\n' "$3" >> "$EURYPHOS_SELINUX_TEST_LOG"
    ;;
  'port -l')
    cat "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
    ;;
  'port -a')
    printf 'euryphos_nats_port_t tcp 4222\n' > "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
    printf 'add-port %s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_LOG"
    ;;
  'port -d')
    : > "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
    printf 'delete-port %s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_LOG"
    ;;
  *) exit 2 ;;
esac
MOCK
cat > "$TMP_DIR/bin/restorecon" <<'MOCK'
#!/usr/bin/env bash
printf 'restorecon %s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_LOG"
MOCK
cat > "$TMP_DIR/bin/matchpathcon" <<'MOCK'
#!/usr/bin/env bash
printf 'matchpathcon %s\n' "$*" >> "$EURYPHOS_SELINUX_TEST_LOG"
MOCK
chmod 0755 "$TMP_DIR/bin/"*
PATH="$TMP_DIR/bin:$PATH"

POLICY="$TMP_DIR/euryphos.pp"
printf 'test-module\n' > "$POLICY"
chmod 0644 "$POLICY"
. "$SCRIPT_DIR/selinux-policy.sh"

euryphos_selinux_install "$POLICY" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/systemd" "$TMP_DIR/run/euryphos-setup-bootstrap"
grep -Fq 'install ' "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq 'add-port port -a -t euryphos_nats_port_t -p tcp 4222' "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq 'restorecon -RF --' "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq "$TMP_DIR/run/euryphos-setup-bootstrap" "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq "$TMP_DIR/systemd/multi-user.target.wants/euryphos.service" "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq "$TMP_DIR/systemd/multi-user.target.wants/euryphos-nats.service" "$EURYPHOS_SELINUX_TEST_LOG"

: > "$EURYPHOS_SELINUX_TEST_LOG"
euryphos_selinux_install "$POLICY" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/systemd" "$TMP_DIR/run/euryphos-setup-bootstrap"
! grep -Fq 'add-port' "$EURYPHOS_SELINUX_TEST_LOG"

printf 'operator_port_t tcp 4000-4500\n' > "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
if euryphos_selinux_install "$POLICY" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/systemd" "$TMP_DIR/run/euryphos-setup-bootstrap" 2>/dev/null; then
  echo "A conflicting custom NATS port mapping was accepted." >&2
  exit 1
fi

printf 'euryphos_nats_port_t tcp 4222\n' > "$EURYPHOS_SELINUX_TEST_PORTS_FILE"
: > "$EURYPHOS_SELINUX_TEST_LOG"
euryphos_selinux_remove "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/systemd" "$TMP_DIR/run/euryphos-setup-bootstrap"
grep -Fq 'remove euryphos' "$EURYPHOS_SELINUX_TEST_LOG"
grep -Fq 'delete-port port -d -p tcp 4222' "$EURYPHOS_SELINUX_TEST_LOG"

export EURYPHOS_SELINUX_TEST_MODE=Disabled
if euryphos_selinux_install "$POLICY" "$TMP_DIR/opt/euryphos" "$TMP_DIR/etc/euryphos" "$TMP_DIR/var/lib/euryphos" "$TMP_DIR/systemd" "$TMP_DIR/run/euryphos-setup-bootstrap" 2>/dev/null; then
  echo "Disabled SELinux was accepted." >&2
  exit 1
fi

echo "SELinux policy adapter tests passed."
