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

BIND_IP="$(ip -o -4 addr show scope global | awk 'NR == 1 { sub(/\/.*/, "", $4); print $4 }')"
[[ "$BIND_IP" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || fail "could not determine the target's assigned management IPv4 address"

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
jq -e --arg address "$BIND_IP" '
  . as $manifest
  | any(.nodes[]; .id == $manifest.master_node_id and ((.addresses // []) | index($address) != null))
' /var/lib/euryphos/deployment/manifest.json >/dev/null ||
  fail "deployment manifest omitted the exact configured Master management IPv4 address"

systemctl is-active --quiet euryphos.service || fail "Master systemd service is not active"
systemctl is-enabled --quiet euryphos.service || fail "Master systemd service is not enabled"
NATS_ACTIVE="$(systemctl is-active euryphos-nats.service 2>/dev/null || true)"
NATS_ENABLED="$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)"
[[ "$NATS_ACTIVE" == "inactive" ]] || fail "NATS must remain staged and inactive before PKI activation (state=$NATS_ACTIVE)"
[[ "$NATS_ENABLED" == "disabled" ]] || fail "NATS must remain disabled before PKI activation (state=$NATS_ENABLED)"

# Qualify the production systemd pre-start migration against a simulated
# pre-NATS-only installation. Seed only the exact old Agent listener settings,
# activation journal and root:euryphos PKI identity slots, then restart the
# real installed service so ExecStartPre performs the cleanup.
echo "[ci] Qualifying upgrade retirement of legacy Agent listener state through systemd ExecStartPre."
systemctl stop euryphos.service || fail "could not stop Master before seeding legacy Agent state"
printf '\\nEURYPHOS_AGENT_MTLS_ENABLED=true\\nEURYPHOS_AGENT_MTLS_LISTEN=:8443\\nEURYPHOS_AGENT_MTLS_SERVER_NAME=agent.example.test\\n' \\
  >> /etc/euryphos/euryphos.env
for legacy_slot in agent-internal_service_server agent-internal_service_client; do
  legacy_path="/etc/euryphos/pki/services/$legacy_slot"
  install -d -o root -g euryphos -m 0750 "$legacy_path"
  for legacy_file in tls.key tls.csr tls.crt; do
    printf 'legacy Agent listener material must be retired: %s/%s\\n' "$legacy_slot" "$legacy_file" > "$legacy_path/$legacy_file"
    chown root:euryphos "$legacy_path/$legacy_file"
    chmod 0640 "$legacy_path/$legacy_file"
  done
done
printf '%s\\n' '{"state":"legacy_agent_listener_activation_pending"}' > /etc/euryphos/agent-mtls-activation.pending
chown root:root /etc/euryphos/agent-mtls-activation.pending
chmod 0600 /etc/euryphos/agent-mtls-activation.pending
[[ "$(stat -c '%U:%G %a' /etc/euryphos/agent-mtls-activation.pending)" == "root:root 600" ]] || fail "legacy activation journal fixture has incorrect protection"
systemctl start euryphos.service || fail "Master service failed to start after legacy Agent state migration"
systemctl is-active --quiet euryphos.service || fail "Master service did not restart after legacy Agent state migration"
if grep -q '^EURYPHOS_AGENT_MTLS_' /etc/euryphos/euryphos.env; then
  fail "systemd pre-start left retired EURYPHOS_AGENT_MTLS_* settings in the protected environment"
fi
[[ ! -e /etc/euryphos/agent-mtls-activation.pending ]] || fail "systemd pre-start did not remove the legacy Agent activation journal"
for legacy_slot in agent-internal_service_server agent-internal_service_client; do
  [[ ! -e "/etc/euryphos/pki/services/$legacy_slot" ]] || fail "systemd pre-start did not remove legacy PKI slot $legacy_slot"
done
[[ -s /etc/euryphos/pki/services/master/tls.crt ]] || fail "legacy Agent PKI cleanup removed the Master browser HTTPS identity"
[[ -s /etc/euryphos/pki/services/nats-internal_service_server/tls.crt ]] || fail "legacy Agent PKI cleanup removed the NATS server identity"

NATS_BINARY=/opt/euryphos/components/nats/v2.15.3/nats-server
[[ -x "$NATS_BINARY" ]] || fail "the pinned NATS runtime binary was not installed"
"$NATS_BINARY" --version 2>&1 | grep -Fq "v2.15.3" || fail "the NATS runtime version does not match the pinned v2.15.3 release"
[[ "$(stat -c '%U:%G %a' /etc/euryphos/euryphos.env)" == "root:root 600" ]] || fail "Master environment file is not root-owned mode 0600"
[[ "$(stat -c '%U:%G %a' /etc/euryphos/nats)" == "root:nats 750" ]] || fail "NATS configuration directory has incorrect ownership or mode"
[[ "$(stat -c '%U:%G %a' /var/lib/nats)" == "nats:nats 700" ]] || fail "NATS data directory has incorrect ownership or mode"
id -nG euryphos | tr ' ' '\n' | grep -qx nats && fail "Master service identity must not belong to the NATS group"
id -nG nats | tr ' ' '\n' | grep -qx euryphos && fail "NATS service identity must not belong to the Master group"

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

# Continue through the real Setup PKI helper operations. The fixture builder
# creates a temporary test CA and target-held service keys only in this
# disposable container; the installed production helper performs all signing
# validation, NATS configuration, activation and Master mTLS activation.
SEEDER=/usr/local/bin/euryphos-seed-nats-activation
PKI=/opt/euryphos/current/euryphos-pki
[[ -x "$SEEDER" ]] || fail "the disposable NATS activation fixture builder is missing"
[[ -x "$PKI" ]] || fail "the installed PKI helper is missing"
DEPLOYMENT_ID="$(jq -er '.deployment_id' /var/lib/euryphos/deployment/manifest.json)" || fail "deployment ID is missing from the manifest"
MASTER_NODE_ID="$(jq -er '.master_node_id' /var/lib/euryphos/deployment/manifest.json)" || fail "Master node ID is missing from the manifest"

echo "[ci] Creating ephemeral service identities and a current CRL in the disposable target."
ACTIVATION_FIXTURE="$("$SEEDER" "$DEPLOYMENT_ID" "$MASTER_NODE_ID" "$BIND_IP")" || fail "could not prepare disposable service identities"
NATS_IDENTITY="$(jq -ce '.identity' <<< "$ACTIVATION_FIXTURE")" || fail "fixture did not return the approved NATS identity"
NATS_SERVER_FP="$(jq -er '.server_fingerprint' <<< "$ACTIVATION_FIXTURE")" || fail "fixture did not return the NATS leaf fingerprint"
MASTER_CLIENT_FP="$(jq -er '.master_client_fingerprint' <<< "$ACTIVATION_FIXTURE")" || fail "fixture did not return the Master client fingerprint"
[[ "$NATS_SERVER_FP" =~ ^[[:xdigit:]]{64}$ && "$MASTER_CLIENT_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "fixture returned an invalid SHA-256 certificate fingerprint"

NATS_CONFIG_REQUEST="$(jq -cn --argjson identity "$NATS_IDENTITY" '{identity:$identity}')"
NATS_CONFIG_RECEIPT="$(printf '%s' "$NATS_CONFIG_REQUEST" | "$PKI" configure-nats)" || fail "production helper could not configure NATS"
jq -e --arg listen "$BIND_IP:443" '
  .ready == true and
  .config_path == "/etc/euryphos/nats/nats.conf" and
  .listen == "127.0.0.1:4222" and
  .websocket_listen == $listen and
  .websocket_exposure == "direct_nats_tls" and
  .authentication == "mutual_tls_uri_san_mapping" and
  .service_started == false and
  .allowed_subjects == ["euryphos.v1.health.probe"]
' <<< "$NATS_CONFIG_RECEIPT" >/dev/null || fail "NATS configuration receipt does not match the approved single-node profile"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == "inactive" ]] || fail "NATS configuration unexpectedly started the broker"

NATS_ACTIVATION_REQUEST="$(jq -cn --argjson identity "$NATS_IDENTITY" --arg fingerprint "$NATS_SERVER_FP" '{identity:$identity,confirm_fingerprint:$fingerprint}')"
WRONG_FINGERPRINT="$(printf '%064d' 0)"
[[ "$WRONG_FINGERPRINT" != "$NATS_SERVER_FP" ]] || WRONG_FINGERPRINT="$(printf '%064d' 1)"
WRONG_NATS_REQUEST="$(jq -cn --argjson identity "$NATS_IDENTITY" --arg fingerprint "$WRONG_FINGERPRINT" '{identity:$identity,confirm_fingerprint:$fingerprint}')"
if printf '%s' "$WRONG_NATS_REQUEST" | "$PKI" activate-nats >/var/tmp/euryphos-wrong-nats-fingerprint.log 2>&1; then
  fail "NATS activation accepted an incorrect server certificate fingerprint"
fi
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == "inactive" ]] || fail "wrong NATS fingerprint changed broker active state"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == "disabled" ]] || fail "wrong NATS fingerprint changed broker enablement"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "wrong NATS fingerprint created an activation journal"

echo "[ci] Activating NATS with the exact operator-confirmed server fingerprint."
NATS_ACTIVATION_RECEIPT="$(printf '%s' "$NATS_ACTIVATION_REQUEST" | "$PKI" activate-nats)" || fail "production NATS activation transaction failed"
jq -e --arg fingerprint "$NATS_SERVER_FP" '
  .Activated == true and
  .Service == "euryphos-nats.service" and
  .Enabled == true and
  .Active == true and
  .ServerFingerprint == $fingerprint and
  .Probe == "mTLS_authorized_publish_subscribe"
' <<< "$NATS_ACTIVATION_RECEIPT" >/dev/null || fail "NATS activation did not return the required verified receipt"
systemctl is-active --quiet euryphos-nats.service || fail "NATS service did not remain active after activation"
systemctl is-enabled --quiet euryphos-nats.service || fail "NATS service did not remain enabled after activation"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "successful NATS activation left a pending journal"

# Setup may lose the remote helper receipt after the broker has activated.
# The retry must verify the live broker and report AlreadyActive without
# weakening auth or changing service state, even before Master messaging starts.
NATS_RETRY_RECEIPT="$(printf '%s' "$NATS_ACTIVATION_REQUEST" | "$PKI" activate-nats)" || fail "idempotent NATS activation retry failed"
jq -e --arg fingerprint "$NATS_SERVER_FP" '
  .AlreadyActive == true and
  .Service == "euryphos-nats.service" and
  .Enabled == true and
  .Active == true and
  .ServerFingerprint == $fingerprint and
  .Probe == "mTLS_authorized_publish_subscribe"
' <<< "$NATS_RETRY_RECEIPT" >/dev/null || fail "idempotent NATS activation retry did not return the verified AlreadyActive receipt"
systemctl is-active --quiet euryphos-nats.service || fail "idempotent NATS activation retry changed broker active state"

MASTER_ACTIVATION_REQUEST="$(jq -cn \
  --argjson identity "$NATS_IDENTITY" \
  --arg server_fingerprint "$NATS_SERVER_FP" \
  --arg client_fingerprint "$MASTER_CLIENT_FP" \
  '{identity:$identity,confirm_fingerprint:$server_fingerprint,confirm_client_fingerprint:$client_fingerprint}')"
WRONG_MASTER_REQUEST="$(jq -cn \
  --argjson identity "$NATS_IDENTITY" \
  --arg server_fingerprint "$NATS_SERVER_FP" \
  --arg client_fingerprint "$WRONG_FINGERPRINT" \
  '{identity:$identity,confirm_fingerprint:$server_fingerprint,confirm_client_fingerprint:$client_fingerprint}')"
if printf '%s' "$WRONG_MASTER_REQUEST" | "$PKI" activate-master-nats >/var/tmp/euryphos-wrong-master-fingerprint.log 2>&1; then
  fail "Master activation accepted an incorrect client certificate fingerprint"
fi
[[ "$(read_setting EURYPHOS_NATS_ENABLED)" == "false" ]] || fail "wrong Master fingerprint changed EURYPHOS_NATS_ENABLED"
[[ "$(systemctl is-active euryphos.service 2>/dev/null || true)" == "active" ]] || fail "wrong Master fingerprint changed the Master service state"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master fingerprint created an activation journal"

echo "[ci] Activating the Master NATS client with both exact certificate fingerprints."
MASTER_ACTIVATION_RECEIPT="$(printf '%s' "$MASTER_ACTIVATION_REQUEST" | "$PKI" activate-master-nats)" || fail "production Master mTLS activation transaction failed"
jq -e --arg server "$NATS_SERVER_FP" --arg client "$MASTER_CLIENT_FP" '
  .activated == true and
  .service == "euryphos.service" and
  .enabled == true and
  .active == true and
  .server_fingerprint == $server and
  .client_fingerprint == $client and
  .messaging == "nats-mtls" and
  .probe == "mTLS_authorized_publish_subscribe"
' <<< "$MASTER_ACTIVATION_RECEIPT" >/dev/null || fail "Master activation did not return the required verified receipt"
systemctl is-active --quiet euryphos.service || fail "Master service did not remain active after mTLS activation"
systemctl is-enabled --quiet euryphos.service || fail "Master service did not remain enabled after mTLS activation"
[[ "$(read_setting EURYPHOS_NATS_ENABLED)" == "true" ]] || fail "Master mTLS activation did not persist EURYPHOS_NATS_ENABLED=true"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "successful Master activation left a pending journal"

# Replaying Master activation after a lost success receipt must refuse before
# launching a temporary responder or restarting the live Master service.
if printf '%s' "$MASTER_ACTIVATION_REQUEST" | "$PKI" activate-master-nats >/var/tmp/euryphos-master-activation-replay.log 2>&1; then
  fail "Master NATS activation replay unexpectedly ran after the client was already enabled"
fi
grep -Fq "Master NATS client is already enabled" /var/tmp/euryphos-master-activation-replay.log || fail "Master activation replay did not report the already-enabled state"
systemctl is-active --quiet euryphos.service || fail "rejected Master activation replay changed Master active state"
systemctl is-active --quiet euryphos-nats.service || fail "rejected Master activation replay changed NATS active state"

MASTER_INSPECTION="$("$PKI" inspect-master-nats)" || fail "could not inspect the activated Master NATS state"
jq -e '
  .journal_pending == false and
  .environment_enabled == true and
  .service == "euryphos.service" and
  .unit_file_state == "enabled" and
  .active_state == "active" and
  .messaging == "nats-mtls"
' <<< "$MASTER_INSPECTION" >/dev/null || fail "Master NATS inspection did not report the complete activated state"
NATS_RECOVERY="$("$PKI" recover-nats-activation)" || fail "NATS no-pending recovery inspection failed"
MASTER_RECOVERY="$("$PKI" recover-master-nats)" || fail "Master no-pending recovery inspection failed"
jq -e '.Recovered == false and .Service == "euryphos-nats.service" and .State == "no_pending_activation"' <<< "$NATS_RECOVERY" >/dev/null || fail "NATS recovery did not report a clean journal state"
jq -e '.recovered == false and .service == "euryphos.service" and .state == "no_pending_activation"' <<< "$MASTER_RECOVERY" >/dev/null || fail "Master recovery did not report a clean journal state"

HEALTH_AFTER_ACTIVATION="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
  --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 15 "$BASE_URL/api/health")"
jq -e '.status == "ok" and .ready == true and .messaging == "nats-mtls"' <<< "$HEALTH_AFTER_ACTIVATION" >/dev/null || \
  fail "Master health did not report ready NATS mTLS messaging after activation: $HEALTH_AFTER_ACTIVATION"
READY_AFTER_ACTIVATION="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
  --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 15 \
  --output /var/tmp/euryphos-ready-after-activation.json --write-out '%{http_code}' "$BASE_URL/api/ready")"
[[ "$READY_AFTER_ACTIVATION" == "200" ]] || fail "readiness endpoint returned HTTP $READY_AFTER_ACTIVATION after successful mTLS activation"
jq -e '.ready == true and .messaging == "nats-mtls"' /var/tmp/euryphos-ready-after-activation.json >/dev/null || \
  fail "readiness response did not confirm active NATS mTLS"

ADMIN_PAYLOAD="$(jq -cn --arg username "ci-installer-admin" --arg password "Disposable-Installer-Admin-Only-2026!" '{username:$username,password:$password}')"
ADMIN_STATUS="$(printf '%s' "$ADMIN_PAYLOAD" | curl --silent --show-error --noproxy '*' --cacert "$TRUST_BUNDLE" \
  --connect-to "$CONNECT_TO" --connect-timeout 3 --max-time 15 \
  --header 'Content-Type: application/json' --data-binary @- \
  --output /var/tmp/euryphos-bootstrap-after-activation.json --write-out '%{http_code}' \
  "$BASE_URL/api/v1/auth/setup")"
[[ "$ADMIN_STATUS" == "200" ]] || fail "first administrator was not created after successful NATS mTLS activation (HTTP $ADMIN_STATUS)"
jq -e '.status == "account_created"' /var/tmp/euryphos-bootstrap-after-activation.json >/dev/null || \
  fail "first-administrator endpoint returned an unexpected success receipt"
[[ "$(sqlite3 -readonly "$DB_PATH" "SELECT count(*) FROM users;")" == "1" ]] || fail "successful first-admin bootstrap did not create exactly one user"

echo "[ci] PASS: production installer provisioned Debian 13 systemd Master + SQLite + pinned NATS runtime."
echo "[ci] PASS: protected service identities, trust chain, current CRL, deployment manifest, ownership/modes and SQLite integrity verified."
echo "[ci] PASS: production NATS configuration, exact fingerprint activation and authorized mTLS publish/subscribe probe succeeded."
echo "[ci] PASS: exact-fingerprint Master mTLS activation, health/readiness transition, no-pending recovery inspection and first-admin gating succeeded."
echo "[ci] NOTE: disposable systemd container integration only; it does not satisfy full VM/bare-metal Debian 13 + SELinux-Enforcing host qualification issue #22."
