#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

LOG_FILE=/var/tmp/euryphos-installer-systemd.log
exec > >(tee -a "$LOG_FILE") 2>&1

on_exit() {
  local status=$?
  if (( status != 0 )); then
    trap - EXIT
    echo "[ci] Installer integration failed (exit $status); collecting target service diagnostics."
    systemctl --no-pager --full status euryphos.service euryphos-nats.service || true
    journalctl --no-pager -u euryphos.service -n 120 || true
    journalctl --no-pager -u euryphos-nats.service -n 80 || true
  fi
  exit "$status"
}
trap on_exit EXIT

fail() {
  echo "[ci] FAIL: $*" >&2
  exit 1
}

[[ "$EUID" -eq 0 ]] || fail "the disposable target test must run as root"
[[ "${EURYPHOS_SOURCE_SHA:-}" =~ ^[[:xdigit:]]{40}$ ]] || fail "EURYPHOS_SOURCE_SHA must be the exact 40-character checkout commit"
[[ -x /sbin/init ]] || fail "the target image does not contain systemd init"
[[ "$(stat -c '%u %a' /run)" == "0 755" ]] || fail "/run must be root-owned mode 0755"

BIND_IP="$(ip -o -4 addr show scope global | awk 'NR == 1 { sub(/\\/.*/, "", $4); print $4 }')"
[[ "$BIND_IP" =~ ^([0-9]{1,3}\\.){3}[0-9]{1,3}$ ]] || fail "could not determine the target's assigned management IPv4 address"

echo "[ci] Running the production installer from the checked-out source at $EURYPHOS_SOURCE_SHA."
echo "[ci] Management HTTPS bind: $BIND_IP:18443"
EURYPHOS_SOURCE_BUILD=1 \
EURYPHOS_SOURCE_SHA="$EURYPHOS_SOURCE_SHA" \
EURYPHOS_HTTPS_LISTEN="$BIND_IP:18443" \
NO_COLOR=1 \
  bash /workspace/scripts/install.sh install

[[ -L /opt/euryphos/current ]] || fail "the active release symlink was not created"
[[ -x /opt/euryphos/current/euryphos-server ]] || fail "the installed Master binary is missing or not executable"
[[ -x /opt/euryphos/current/euryphos-pki ]] || fail "the installed PKI helper is missing or not executable"
[[ "$(cat /opt/euryphos/current/VERSION)" == "main-${EURYPHOS_SOURCE_SHA:0:12}" ]] || fail "installed release does not identify the pinned source commit"
[[ -s /var/lib/euryphos/deployment/manifest.json ]] || fail "the deployment manifest was not created"
jq -e '.profile == "single-node-sqlite"' /var/lib/euryphos/deployment/manifest.json >/dev/null || fail "manifest does not describe the supported single-node SQLite profile"

systemctl is-active --quiet euryphos.service || fail "Master systemd service is not active"
systemctl is-enabled --quiet euryphos.service || fail "Master systemd service is not enabled"
NATS_ACTIVE="$(systemctl is-active euryphos-nats.service 2>/dev/null || true)"
NATS_ENABLED="$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)"
[[ "$NATS_ACTIVE" == "inactive" ]] || fail "NATS must remain staged and inactive before PKI activation (state=$NATS_ACTIVE)"
[[ "$NATS_ENABLED" == "disabled" ]] || fail "NATS must remain disabled before PKI activation (state=$NATS_ENABLED)"

NATS_BINARY=/opt/euryphos/components/nats/v2.15.3/nats-server
[[ -x "$NATS_BINARY" ]] || fail "the pinned NATS runtime binary was not installed"
"$NATS_BINARY" --version 2>&1 | grep -Fq "v2.15.3" || fail "the NATS runtime version does not match the pinned v2.15.3 release"
[[ "$(stat -c '%U:%G %a' /etc/euryphos/euryphos.env)" == "root:root 600" ]] || fail "Master environment file is not root-owned mode 0600"
[[ "$(stat -c '%U:%G %a' /etc/euryphos/nats)" == "root:nats 750" ]] || fail "NATS configuration directory has incorrect ownership or mode"
[[ "$(stat -c '%U:%G %a' /var/lib/nats)" == "nats:nats 700" ]] || fail "NATS data directory has incorrect ownership or mode"
id -nG euryphos | tr ' ' '\\n' | grep -qx nats && fail "Master service identity must not belong to the NATS group"
id -nG nats | tr ' ' '\\n' | grep -qx euryphos && fail "NATS service identity must not belong to the Master group"

read_setting() {
  awk -F= -v key="$1" '$1 == key { value=substr($0,index($0,"=")+1) } END { print value }' /etc/euryphos/euryphos.env
}
DB_PATH="$(read_setting EURYPHOS_DB_PATH)"
SERVER_NAME="$(read_setting EURYPHOS_HTTPS_SERVER_NAME)"
HTTPS_LISTEN="$(read_setting EURYPHOS_HTTPS_LISTEN)"
HTTPS_PORT="${HTTPS_LISTEN##*:}"
TRUST_BUNDLE=/etc/euryphos/pki/services/master/tls.crt
[[ -n "$DB_PATH" && -s "$DB_PATH" ]] || fail "the embedded SQLite database is missing"
[[ -n "$SERVER_NAME" && "$HTTPS_LISTEN" == "$BIND_IP:$HTTPS_PORT" ]] || fail "the configured HTTPS identity or bind address is inconsistent"
[[ -s "$TRUST_BUNDLE" ]] || fail "the public Master HTTPS certificate is missing"
[[ "$(sqlite3 -readonly "$DB_PATH" 'PRAGMA integrity_check;')" == "ok" ]] || fail "SQLite integrity_check failed"
[[ "$(sqlite3 -readonly "$DB_PATH" "SELECT count(*) FROM users;")" == "0" ]] || fail "a first administrator was created before NATS activation"

CONNECT_TO="$SERVER_NAME:$HTTPS_PORT:$BIND_IP:$HTTPS_PORT"
BASE_URL="https://$SERVER_NAME:$HTTPS_PORT"
HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
  --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 10 "$BASE_URL/api/health")"
jq -e '.status == "ok" and .ready == false and .messaging == "disabled"' <<< "$HEALTH" >/dev/null || \
  fail "Master liveness did not report healthy-but-not-ready while NATS is staged: $HEALTH"

READY_STATUS="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
  --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 10 \
  --output /var/tmp/euryphos-ready.json --write-out '%{http_code}' "$BASE_URL/api/ready")"
[[ "$READY_STATUS" == "503" ]] || fail "readiness endpoint returned HTTP $READY_STATUS before NATS activation"
jq -e '.ready == false and .messaging == "disabled"' /var/tmp/euryphos-ready.json >/dev/null || fail "readiness response did not fail closed"

BOOTSTRAP_STATUS="$(printf '%s' '{"username":"ci-installer-admin","password":"ThisAccountMustNotBeCreated123!"}' | \
  curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
    --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 10 \
    --header 'Content-Type: application/json' --data-binary @- \
    --output /var/tmp/euryphos-bootstrap.json --write-out '%{http_code}' \
    "$BASE_URL/api/v1/auth/setup")"
[[ "$BOOTSTRAP_STATUS" == "503" ]] || fail "same-host management-IP first-admin request returned HTTP $BOOTSTRAP_STATUS (expected 503 from the NATS readiness gate)"
jq -e '.error == "required_nats_mtls_not_ready"' /var/tmp/euryphos-bootstrap.json >/dev/null || \
  fail "first-admin request was not rejected specifically by the NATS mTLS readiness gate"
[[ "$(sqlite3 -readonly "$DB_PATH" "SELECT count(*) FROM users;")" == "0" ]] || fail "rejected pre-activation request changed the administrator table"

echo "[ci] PASS: production installer provisioned Debian 13 systemd Master + SQLite + pinned NATS runtime."
echo "[ci] PASS: service identities, protected configuration, manifest, and SQLite integrity verified."
echo "[ci] PASS: NATS remains staged/disabled; health is live, readiness is closed, and same-host first-admin is blocked until mTLS activation."
echo "[ci] NOTE: disposable systemd container integration only; it does not satisfy full VM/bare-metal Debian 13 + SELinux host qualification issue #22."
