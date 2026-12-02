#!/usr/bin/env bash
# Run only inside a disposable Debian 13 systemd test machine.
# Exercises the real systemd ExecStartPre path without restarting euryphos.service.
set -Eeuo pipefail
IFS=$'\n\t'

readonly ENV_FILE=/etc/euryphos/euryphos.env
readonly JOURNAL_FILE=/etc/euryphos/master-nats-activation.pending
readonly UNIT_NAME=euryphos-master-nats-qualification.service
readonly UNIT_FILE=/run/systemd/system/${UNIT_NAME}
readonly OUTPUT_FILE=/run/euryphos-master-nats-qualification-observed
readonly HELPER=${EURYPHOS_PKI_HELPER:-/opt/euryphos/current/euryphos-pki}

die() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

[[ ${EUID} -eq 0 ]] || die "run as root"
[[ -x "$HELPER" ]] || die "PKI helper is not executable: $HELPER"
[[ -r /etc/os-release ]] || die "cannot identify operating system"
# shellcheck disable=SC1091
. /etc/os-release
[[ ${ID:-} == debian && ${VERSION_ID:-} == 13 ]] || die "requires Debian 13; found ${PRETTY_NAME:-unknown}"
[[ $(ps -p 1 -o comm= | tr -d ' ') == systemd ]] || die "systemd must be PID 1"
systemctl is-system-running >/dev/null 2>&1 || {
  state=$(systemctl is-system-running 2>/dev/null || true)
  [[ $state == degraded ]] || die "systemd is not operational (state=${state:-unknown})"
}
[[ -d /etc/euryphos && -f "$ENV_FILE" ]] || die "an installed Euryphos configuration directory and environment file are required"
[[ ! -e "$JOURNAL_FILE" ]] || die "a real Master NATS activation journal already exists; refusing to overwrite it"
[[ ! -e "$UNIT_FILE" ]] || die "qualification unit already exists; refusing to overwrite it"
if systemctl is-active --quiet euryphos.service; then
  log "Euryphos is active; it will not be stopped or restarted by this harness"
fi

backup_dir=$(mktemp -d /run/euryphos-master-nats-qualification.XXXXXX)
cp -a "$ENV_FILE" "$backup_dir/euryphos.env"
created_journal=0
created_unit=0
cleanup() {
  set +e
  systemctl stop "$UNIT_NAME" >/dev/null 2>&1
  if (( created_unit )); then rm -f "$UNIT_FILE"; systemctl daemon-reload >/dev/null 2>&1; fi
  if (( created_journal )); then rm -f "$JOURNAL_FILE"; fi
  cp -a "$backup_dir/euryphos.env" "$ENV_FILE"
  rm -f "$OUTPUT_FILE"
  rm -rf "$backup_dir"
}
trap cleanup EXIT

log "Preparing a temporary prior-state HTTPS-only fixture"
prior_env=
printf '%s' "$prior_env" > "$backup_dir/prior.env"
prior_b64=$(base64 -w0 "$backup_dir/prior.env")
server_fp=$(printf 'a%.0s' {1..64})
client_fp=$(printf 'b%.0s' {1..64})
created_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
printf 'EURYPHOS_HTTPS_LISTEN=127.0.0.1:18443\nEURYPHOS_HTTPS_SERVER_NAME=localhost\nEURYPHOS_NATS_ENABLED=true\n' > "$ENV_FILE"
chown root:root "$ENV_FILE"
chmod 0600 "$ENV_FILE"
printf '{"version":1,"deployment_id":"qualification-deployment","node_id":"qualification-master","server_fingerprint":"%s","client_fingerprint":"%s","previous_environment":"%s","previous_unit_file_state":"enabled","previous_active_state":"active","created_at":"%s"}\n' \
  "$server_fp" "$client_fp" "$prior_b64" "$created_at" > "$JOURNAL_FILE"
chown root:root "$JOURNAL_FILE"
chmod 0600 "$JOURNAL_FILE"
created_journal=1

log "Installing an isolated systemd unit using the production pre-start helper"
cat > "$UNIT_FILE" <<UNIT
[Unit]
Description=Temporary Euryphos Master NATS recovery qualification
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
EnvironmentFile=$ENV_FILE
ExecStartPre=$HELPER recover-master-nats --pre-start
ExecStart=/bin/sh -c 'printf "%s\\n" "\${EURYPHOS_NATS_ENABLED:-unset}" > $OUTPUT_FILE'
UNIT
chmod 0644 "$UNIT_FILE"
created_unit=1
systemctl daemon-reload

log "Starting the isolated unit; its ExecStartPre must restore the journaled environment"
systemctl start "$UNIT_NAME"
[[ -s "$OUTPUT_FILE" ]] || die "qualification service did not write its observed environment"
observed=$(cat "$OUTPUT_FILE")
[[ $observed == false ]] || die "systemd process received EURYPHOS_NATS_ENABLED=$observed; expected false after pre-start recovery"
cmp -s "$ENV_FILE" "$backup_dir/prior.env" || die "environment file does not exactly match the journaled prior bytes"
[[ ! -e "$JOURNAL_FILE" ]] || die "pre-start recovery did not remove the completed journal"
log "PASS: systemd ExecStart observed the restored disabled setting"
log "PASS: the exact prior environment fixture was restored and the pending journal was cleared"
log "PASS: euryphos.service was not restarted or stopped"
EURYPHOS_HTTPS_LISTEN=127.0.0.1:18443\nEURYPHOS_HTTPS_SERVER_NAME=localhost\nEURYPHOS_NATS_ENABLED=false\n'
printf '%s' "$prior_env" > "$backup_dir/prior.env"
prior_b64=$(base64 -w0 "$backup_dir/prior.env")
server_fp=$(printf 'a%.0s' {1..64})
client_fp=$(printf 'b%.0s' {1..64})
created_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
printf 'EURYPHOS_API_LISTEN=127.0.0.1:18080\nEURYPHOS_NATS_ENABLED=true\n' > "$ENV_FILE"
chown root:root "$ENV_FILE"
chmod 0600 "$ENV_FILE"
printf '{"version":1,"deployment_id":"qualification-deployment","node_id":"qualification-master","server_fingerprint":"%s","client_fingerprint":"%s","previous_environment":"%s","previous_unit_file_state":"enabled","previous_active_state":"active","created_at":"%s"}\n' \
  "$server_fp" "$client_fp" "$prior_b64" "$created_at" > "$JOURNAL_FILE"
chown root:root "$JOURNAL_FILE"
chmod 0600 "$JOURNAL_FILE"
created_journal=1

log "Installing an isolated systemd unit using the production pre-start helper"
cat > "$UNIT_FILE" <<UNIT
[Unit]
Description=Temporary Euryphos Master NATS recovery qualification
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
EnvironmentFile=$ENV_FILE
ExecStartPre=$HELPER recover-master-nats --pre-start
ExecStart=/bin/sh -c 'printf "%s\\n" "\${EURYPHOS_NATS_ENABLED:-unset}" > $OUTPUT_FILE'
UNIT
chmod 0644 "$UNIT_FILE"
created_unit=1
systemctl daemon-reload

log "Starting the isolated unit; its ExecStartPre must restore the journaled environment"
systemctl start "$UNIT_NAME"
[[ -s "$OUTPUT_FILE" ]] || die "qualification service did not write its observed environment"
observed=$(cat "$OUTPUT_FILE")
[[ $observed == false ]] || die "systemd process received EURYPHOS_NATS_ENABLED=$observed; expected false after pre-start recovery"
cmp -s "$ENV_FILE" "$backup_dir/prior.env" || die "environment file does not exactly match the journaled prior bytes"
[[ ! -e "$JOURNAL_FILE" ]] || die "pre-start recovery did not remove the completed journal"
log "PASS: systemd ExecStart observed the restored disabled setting"
log "PASS: the exact prior environment fixture was restored and the pending journal was cleared"
log "PASS: euryphos.service was not restarted or stopped"
