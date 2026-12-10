#!/usr/bin/env bash
# Run only on a disposable Debian 13 systemd host.
# Exercises the production Master NATS recovery helper in isolated systemd mount
# namespaces. The host's /etc/euryphos and euryphos.service are never modified.
set -Eeuo pipefail
IFS=$'\n\t'

readonly UNIT_DIR=/run/systemd/system
readonly UNIT_PREFIX=euryphos-master-nats-qualification
readonly HELPER=${EURYPHOS_PKI_HELPER:-/opt/euryphos/current/euryphos-pki}

die() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
log() { printf '==> %s\n' "$*"; }

[[ ${EUID} -eq 0 ]] || die "run as root"
[[ -x "$HELPER" ]] || die "PKI helper is not executable: $HELPER"
[[ "$HELPER" != *[[:space:]]* ]] || die "PKI helper path must not contain whitespace"
[[ -r /etc/os-release ]] || die "cannot identify operating system"
# shellcheck disable=SC1091
. /etc/os-release
if [[ ${EURYPHOS_SYSTEMD_QUALIFICATION_ALLOW_NON_DEBIAN:-0} == 1 ]]; then
  log "Non-Debian opt-in: validating isolated systemd semantics only, not Debian 13 host qualification"
else
  [[ ${ID:-} == debian && ${VERSION_ID:-} == 13 ]] || die "requires Debian 13; found ${PRETTY_NAME:-unknown}"
fi
[[ $(ps -p 1 -o comm= | tr -d ' ') == systemd ]] || die "systemd must be PID 1"
[[ -d "$UNIT_DIR" ]] || die "systemd runtime unit directory is missing: $UNIT_DIR"
systemd_state=$(systemctl is-system-running 2>/dev/null || true)
case "$systemd_state" in
  running|degraded)
    ;;
  starting)
    [[ ${EURYPHOS_SYSTEMD_QUALIFICATION_ALLOW_NON_DEBIAN:-0} == 1 ]] ||
      die "systemd is still starting; wait for a stable Debian 13 host before qualification"
    log "CI-only: systemd manager reports starting; verifying its control interface and isolated unit operations"
    ;;
  *)
    die "systemd is not operational (state=${systemd_state:-unknown})"
    ;;
esac
systemctl show --property=Version >/dev/null 2>&1 || die "systemd manager control interface is not responding"

tmp_root=$(mktemp -d /run/euryphos-master-nats-qualification.XXXXXX)
chmod 0700 "$tmp_root"
run_id=${tmp_root##*.}
created_units=()

cleanup() {
  local unit
  set +e
  for unit in "${created_units[@]}"; do
    # Only stop units created by this invocation; never touch euryphos.service.
    systemctl stop "$unit" >/dev/null 2>&1
    systemctl reset-failed "$unit" >/dev/null 2>&1
    rm -f "$UNIT_DIR/$unit"
  done
  if (("${#created_units[@]}")); then
    systemctl daemon-reload >/dev/null 2>&1
  fi
  rm -rf "$tmp_root"
}
trap cleanup EXIT

make_fixture() {
  local label=$1
  local fixture="$tmp_root/$label"
  mkdir -p "$fixture/config"
  chown root:root "$fixture/config"
  chmod 0750 "$fixture/config"
  printf '%s\n' "$fixture/config"
}

write_enabled_environment() {
  local config_dir=$1
  cat > "$config_dir/euryphos.env" <<'ENV'
EURYPHOS_HTTPS_LISTEN=127.0.0.1:18443
EURYPHOS_HTTPS_SERVER_NAME=localhost
EURYPHOS_NATS_ENABLED=true
ENV
  chown root:root "$config_dir/euryphos.env"
  chmod 0600 "$config_dir/euryphos.env"
}

write_valid_journal() {
  local config_dir=$1
  local prior_environment=$2
  local mode=${3:-0600}
  local previous_b64 server_fp client_fp created_at
  previous_b64=$(printf '%s' "$prior_environment" | base64 -w0)
  server_fp=$(printf 'a%.0s' {1..64})
  client_fp=$(printf 'b%.0s' {1..64})
  created_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  printf '{"version":1,"deployment_id":"qualification-deployment","node_id":"qualification-master","server_fingerprint":"%s","client_fingerprint":"%s","previous_environment":"%s","previous_unit_file_state":"enabled","previous_active_state":"active","created_at":"%s"}\n' \
    "$server_fp" "$client_fp" "$previous_b64" "$created_at" > "$config_dir/master-nats-activation.pending"
  chown root:root "$config_dir/master-nats-activation.pending"
  chmod "$mode" "$config_dir/master-nats-activation.pending"
}

create_qualification_unit() {
  local unit_name=$1
  local label=$2
  local config_dir=$3
  local unit_file="$UNIT_DIR/$unit_name"

  [[ ! -e "$unit_file" ]] || die "refusing to overwrite existing unit: $unit_file"
  [[ $(systemctl show "$unit_name" --property=LoadState --value 2>/dev/null || true) == not-found ]] ||
    die "refusing to reuse an already-loaded unit: $unit_name"

  cat > "$unit_file" <<UNIT
[Unit]
Description=Isolated Euryphos Master NATS recovery qualification ($label)
After=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
# systemd reads EnvironmentFile in the manager namespace; use the host fixture path.
# The helper sees that same fixture at its production /etc/euryphos paths via BindPaths.
EnvironmentFile=$config_dir/euryphos.env
BindPaths=$config_dir:/etc/euryphos
ExecStartPre=$HELPER recover-master-nats --pre-start
ExecStart=/bin/sh -c 'echo "\${EURYPHOS_NATS_ENABLED}" > /etc/euryphos/observed'
UNIT
  chmod 0644 "$unit_file"
  created_units+=("$unit_name")
  systemctl daemon-reload
}

run_case() {
  local label=$1
  local config_dir=$2
  local expect_failure=$3
  local expected_setting=$4
  local expected_environment=$5
  local unit_name start_status=0
  unit_name="${UNIT_PREFIX}-${label}-${run_id}.service"
  create_qualification_unit "$unit_name" "$label" "$config_dir"

  if systemctl start "$unit_name"; then
    start_status=0
  else
    start_status=$?
    log "$label: systemd start failed; collecting bounded unit diagnostics"
    systemctl status "$unit_name" --no-pager --full >&2 || true
    journalctl --no-pager --unit="$unit_name" --lines=60 >&2 || true
  fi

  if [[ $expect_failure == true ]]; then
    [[ $start_status -ne 0 ]] || die "$label: malformed/insecure recovery journal unexpectedly allowed service startup"
    [[ ! -e "$config_dir/observed" ]] || die "$label: ExecStart ran after the pre-start guard rejected the journal"
    [[ -e "$config_dir/master-nats-activation.pending" ]] || die "$label: rejected journal was removed"
    cmp -s "$config_dir/euryphos.env" "$expected_environment" || die "$label: rejected journal changed the environment file"
    log "PASS: $label failed closed; ExecStart did not run and the journal/environment were preserved"
  else
    [[ $start_status -eq 0 ]] || die "$label: qualification unit failed to start"
    [[ -s "$config_dir/observed" ]] || die "$label: ExecStart did not observe the EnvironmentFile"
    observed=$(cat "$config_dir/observed")
    [[ $observed == "$expected_setting" ]] || die "$label: ExecStart observed EURYPHOS_NATS_ENABLED=$observed; expected $expected_setting"
    cmp -s "$config_dir/euryphos.env" "$expected_environment" || die "$label: environment bytes did not match the expected state"
    if [[ $label == recover-valid ]]; then
      [[ ! -e "$config_dir/master-nats-activation.pending" ]] || die "$label: successful recovery did not remove the journal"
      log "PASS: $label restored the exact prior environment before systemd loaded EnvironmentFile"
    else
      [[ ! -e "$config_dir/master-nats-activation.pending" ]] || die "$label: no-op startup unexpectedly found a pending journal"
      log "PASS: $label preserved the enabled environment when no recovery journal existed"
    fi
  fi
}

log "Preparing isolated fixtures; host /etc/euryphos remains outside every service mount namespace"
prior_environment=$'EURYPHOS_HTTPS_LISTEN=127.0.0.1:18443\nEURYPHOS_HTTPS_SERVER_NAME=localhost\nEURYPHOS_NATS_ENABLED=false\n# exact-prior-state-fixture\n'

# Valid journal: ExecStartPre restores the exact prior bytes, then systemd must
# load the changed EnvironmentFile for ExecStart (not the stale pre-recovery value).
fixture=$(make_fixture recover-valid)
write_enabled_environment "$fixture"
write_valid_journal "$fixture" "$prior_environment"
printf '%s' "$prior_environment" > "$tmp_root/recover-valid.expected"
run_case recover-valid "$fixture" false false "$tmp_root/recover-valid.expected"

# No journal: the pre-start helper must be a no-op and allow the enabled value.
fixture=$(make_fixture no-journal)
write_enabled_environment "$fixture"
cp "$fixture/euryphos.env" "$tmp_root/no-journal.expected"
run_case no-journal "$fixture" false true "$tmp_root/no-journal.expected"

# Malformed journal: fail before ExecStart and retain both journal and settings.
fixture=$(make_fixture malformed-journal)
write_enabled_environment "$fixture"
cp "$fixture/euryphos.env" "$tmp_root/malformed-journal.expected"
printf '{not-json\n' > "$fixture/master-nats-activation.pending"
chown root:root "$fixture/master-nats-activation.pending"
chmod 0600 "$fixture/master-nats-activation.pending"
run_case malformed-journal "$fixture" true "" "$tmp_root/malformed-journal.expected"

# Insecure journal permissions: refuse to consume a group/world-readable journal.
fixture=$(make_fixture insecure-journal-mode)
write_enabled_environment "$fixture"
cp "$fixture/euryphos.env" "$tmp_root/insecure-journal-mode.expected"
write_valid_journal "$fixture" "$prior_environment" 0644
run_case insecure-journal-mode "$fixture" true "" "$tmp_root/insecure-journal-mode.expected"

log "PASS: all isolated systemd pre-start recovery cases completed"
log "PASS: no host Euryphos environment, service state, broker state or production journal was changed"
