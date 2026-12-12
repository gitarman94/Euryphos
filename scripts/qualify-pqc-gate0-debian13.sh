#!/usr/bin/env bash
# read-only-by-default Debian 13 Gate 0 evidence collector.
# Optional --restart explicitly restarts only euryphos-nats.service.
set -Eeuo pipefail
umask 077

SERVICE="euryphos-nats.service"
CERT="/etc/euryphos/pki/services/nats-internal_service_server/tls.crt"
CONFIG="/etc/euryphos/nats/nats.conf"
OUT="${EURYPHOS_QUALIFICATION_OUT:-./euryphos-gate0-evidence-$(date -u +%Y%m%dT%H%M%SZ)}"
RESTART=0
for arg in "$@"; do
  case "$arg" in
    --restart) RESTART=1 ;;
    -h|--help)
      cat <<'HELP'
Usage: qualify-pqc-gate0-debian13.sh [--restart]

Collects host, systemd, listener, certificate, SELinux and AVC evidence.
Default mode does not change service state or host configuration.
--restart explicitly restarts only euryphos-nats.service and verifies it returns.
Set EURYPHOS_NATS_INGRESS_IP to the expected dedicated listener address.
Set EURYPHOS_NATS_DNS to the certificate DNS SAN for a TLS probe.
Set EURYPHOS_NATS_CA_FILE to the PEM CA bundle used to verify that endpoint.
Set EURYPHOS_QUALIFICATION_OUT to choose the evidence directory.
HELP
      exit 0 ;;
    *) echo "Unknown option: $arg" >&2; exit 2 ;;
  esac
done

mkdir -p "$OUT"
chmod 0700 "$OUT"
SUMMARY="$OUT/summary.txt"
: >"$SUMMARY"
pass() { printf 'PASS  %s\n' "$*" | tee -a "$SUMMARY"; }
fail() { printf 'FAIL  %s\n' "$*" | tee -a "$SUMMARY"; }
note() { printf 'INFO  %s\n' "$*" | tee -a "$SUMMARY"; }
capture() {
  local name="$1"; shift
  { printf '$'; printf ' %q' "$@"; printf '\n'; "$@"; } >"$OUT/$name.txt" 2>&1 || {
    local rc=$?
    printf 'command exit: %s\n' "$rc" >>"$OUT/$name.txt"
    return "$rc"
  }
}
require_cmd() { command -v "$1" >/dev/null 2>&1 || { fail "missing command: $1"; return 1; }; }

note "Evidence directory: $OUT"
note "UTC collection time: $(date -u +%FT%TZ)"
if [[ -r /etc/os-release ]]; then
  . /etc/os-release
  capture os-release cat /etc/os-release || true
  if [[ "${ID:-}" == debian && "${VERSION_ID:-}" == 13 ]]; then pass "Debian 13 detected"; else fail "expected Debian 13; detected ${PRETTY_NAME:-unknown}"; fi
else fail "/etc/os-release unavailable"; fi

if require_cmd getenforce; then
  mode="$(getenforce)"
  printf '%s\n' "$mode" >"$OUT/selinux-mode.txt"
  [[ "$mode" == Enforcing ]] && pass "SELinux is Enforcing" || fail "SELinux mode is $mode, not Enforcing"
else fail "getenforce unavailable"; fi

for cmd in systemctl ss openssl; do require_cmd "$cmd" || true; done
capture systemd-version systemctl --version || true
capture nats-service-unit systemctl cat "$SERVICE" || true
capture nats-service-status systemctl status "$SERVICE" --no-pager || true
capture nats-boot-journal journalctl -u "$SERVICE" -b --no-pager || true
capture nats-enabled-state systemctl is-enabled "$SERVICE" || true
capture nats-binary-version /opt/euryphos/components/nats/v2.15.3/nats-server --version || true
if [[ -e /etc/euryphos/nats/activation.pending ]]; then fail "NATS activation.pending marker exists"; else pass "no interrupted-activation marker remains"; fi
capture nats-service-properties systemctl show "$SERVICE" -p ActiveState -p SubState -p MainPID -p ExecMainStatus -p NRestarts -p AmbientCapabilities -p CapabilityBoundingSet || true
capture nats-listeners ss -lntp || true

if systemctl is-active --quiet "$SERVICE"; then pass "$SERVICE is active"; else fail "$SERVICE is not active"; fi
if [[ -r "$CONFIG" ]]; then pass "NATS configuration readable"; else fail "NATS configuration missing/unreadable"; fi
if [[ -r "$CERT" ]]; then
  pass "NATS server certificate readable"
  capture nats-certificate openssl x509 -in "$CERT" -noout -subject -issuer -dates -ext subjectAltName || true
else fail "NATS server certificate missing/unreadable"; fi

if [[ -n "${EURYPHOS_NATS_INGRESS_IP:-}" ]]; then
  if ss -H -lnt | awk -v expected="${EURYPHOS_NATS_INGRESS_IP}:443" '$4 == expected { found=1 } END { exit !found }'; then
    pass "TCP 443 listening on expected ingress ${EURYPHOS_NATS_INGRESS_IP}"
  else
    fail "no TCP 443 listener found on expected ingress ${EURYPHOS_NATS_INGRESS_IP}"
  fi
else note "EURYPHOS_NATS_INGRESS_IP not set; exact listener-address assertion skipped"; fi

if command -v semodule >/dev/null 2>&1; then
  semodule -l | awk '$1=="euryphos" {found=1} END {exit !found}' && pass "Euryphos SELinux module installed" || fail "Euryphos SELinux module not listed"
  capture selinux-port-label semanage port -l || true
else fail "semodule unavailable"; fi
if command -v ausearch >/dev/null 2>&1; then
  capture recent-avc ausearch -m AVC,USER_AVC -ts boot || true
else note "ausearch unavailable; AVC evidence not collected"; fi

if [[ -n "${EURYPHOS_NATS_DNS:-}" ]]; then
  require_cmd getent || true
  capture dns-resolution getent ahosts "$EURYPHOS_NATS_DNS" || true
  if [[ -z "${EURYPHOS_NATS_CA_FILE:-}" || ! -r "${EURYPHOS_NATS_CA_FILE}" ]]; then
    fail "EURYPHOS_NATS_CA_FILE must name a readable PEM trust bundle; refusing an unverified TLS probe"
  elif command -v timeout >/dev/null 2>&1; then
    tls_verify_args=(-verify_return_error -verify_hostname "$EURYPHOS_NATS_DNS" -verifyCAfile "$EURYPHOS_NATS_CA_FILE" -purpose sslserver)
    if openssl list -tls1_3 -tls-groups 2>&1 | grep -qi "SecP384r1MLKEM1024"; then
      if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_DNS}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups SecP384r1MLKEM1024 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/tls13-probe.txt" 2>&1; then
        if grep -qi "Negotiated TLS1.3 group: SecP384r1MLKEM1024" "$OUT/tls13-probe.txt" && grep -q "Verification: OK" "$OUT/tls13-probe.txt"; then
          pass "TLS 1.3 negotiated SecP384r1MLKEM1024 and verified the certificate chain and DNS identity"
        else
          fail "TLS connected but exact hybrid-group or peer-identity verification evidence is missing (see tls13-probe.txt)"
        fi
      else
        fail "TLS 1.3 hybrid SecP384r1MLKEM1024 probe or certificate/DNS verification failed (see tls13-probe.txt)"
      fi
    else
      fail "local OpenSSL does not advertise the required SecP384r1MLKEM1024 TLS 1.3 group"
      printf "Required group: SecP384r1MLKEM1024\n" >"$OUT/tls13-probe.txt"
      openssl list -tls1_3 -tls-groups >>"$OUT/tls13-probe.txt" 2>&1 || true
    fi

    # Test the classical P-384 component specifically, with the same peer
    # identity checks. This must fail after the positive hybrid-only probe.
    if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_DNS}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups secp384r1 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/classical-only-probe.txt" 2>&1; then
      fail "endpoint accepted classical-only secp384r1; hybrid-only TLS policy is not enforced"
    elif grep -Eqi 'alert handshake failure|alert number 40|no suitable key share' "$OUT/classical-only-probe.txt"; then
      pass "classical-only secp384r1 rejected with a TLS handshake/key-share failure"
    else
      fail "classical-only probe did not produce an expected TLS handshake/key-share rejection; DNS, timeout or certificate errors are not accepted as downgrade proof"
    fi
  else
    fail "timeout unavailable; external TLS qualification could not run"
  fi
else note "EURYPHOS_NATS_DNS not set; external DNS/TLS probes skipped"; fi

if (( RESTART )); then
  note "Operator requested service restart; restarting only $SERVICE"
  systemctl restart "$SERVICE"
  for _ in $(seq 1 20); do
    systemctl is-active --quiet "$SERVICE" && break
    sleep 1
  done
  if systemctl is-active --quiet "$SERVICE"; then
    pass "$SERVICE returned active after explicit restart"
    capture post-restart-status systemctl status "$SERVICE" --no-pager || true
    capture post-restart-listeners ss -lntp || true
  else fail "$SERVICE did not return active after restart"; fi
else note "Service restart not attempted (default read-only mode)"; fi

if grep -q '^FAIL' "$SUMMARY"; then
  note "Qualification result: NOT QUALIFIED; resolve failures and review raw evidence."
  exit 1
fi
note "Collection completed without detected failures. This is evidence collection, not Gate 0 closure."
