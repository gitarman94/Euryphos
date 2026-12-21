#!/usr/bin/env bash
# read-only-by-default Debian 13 Gate 0 evidence collector.
# Optional --restart explicitly restarts only euryphos-nats.service.
set -Eeuo pipefail
umask 077
export LC_ALL=C

if (( EUID != 0 )); then
  echo "Run this collector as root so systemd, SELinux, process ownership and audit evidence are complete." >&2
  exit 2
fi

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
Set EURYPHOS_NATS_INGRESS_IP to the expected dedicated listener address (required).
Set EURYPHOS_NATS_DNS to the certificate DNS SAN (required).
Set EURYPHOS_NATS_CA_FILE to the PEM CA bundle used to verify the endpoint (required).
Set EURYPHOS_NATS_SPIFFE_URI to the exact expected NATS server SPIFFE URI SAN (required).
The collector checks the exact certificate identity set, DNS-to-ingress mapping, both
NATS listener TLS profiles, TLS 1.2 rejection and hybrid downgrade behavior.
A read-only run is intentionally incomplete; use --restart on a disposable host.
Set EURYPHOS_QUALIFICATION_OUT to choose the evidence directory.
HELP
      exit 0 ;;
    *) echo "Unknown option: $arg" >&2; exit 2 ;;
  esac
done

if [[ -L "$OUT" ]]; then
  echo "Evidence output directory must not be a symlink: $OUT" >&2
  exit 2
fi
mkdir -p -- "$OUT"
if [[ -L "$OUT" || ! -d "$OUT" || "$(stat -c '%u' "$OUT" 2>/dev/null || true)" != "0" ]]; then
  echo "Evidence output directory must be a root-owned directory, not a symlink: $OUT" >&2
  exit 2
fi
chmod 0700 -- "$OUT"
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

for required_var in EURYPHOS_NATS_INGRESS_IP EURYPHOS_NATS_DNS EURYPHOS_NATS_CA_FILE EURYPHOS_NATS_SPIFFE_URI; do
  if [[ -z "${!required_var:-}" ]]; then
    fail "required environment variable is missing: $required_var"
  fi
done
CA_FILE="${EURYPHOS_NATS_CA_FILE:-}"
if [[ ! -f "$CA_FILE" || -L "$CA_FILE" || ! -r "$CA_FILE" ]]; then
  fail "EURYPHOS_NATS_CA_FILE must name a readable, non-symlink PEM trust bundle"
elif [[ "$(stat -c '%u' "$CA_FILE" 2>/dev/null || true)" != "0" ]]; then
  fail "EURYPHOS_NATS_CA_FILE must be root-owned"
else
  CA_MODE="$(stat -c '%a' "$CA_FILE" 2>/dev/null || true)"
  if [[ ! "$CA_MODE" =~ ^[0-7]{3,4}$ ]] || (( (8#$CA_MODE & 0022) != 0 )); then
    fail "EURYPHOS_NATS_CA_FILE must not be group- or world-writable"
  fi
fi
IPV4_RE='^((25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])\.){3}(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])$'
if [[ ! "${EURYPHOS_NATS_INGRESS_IP:-}" =~ $IPV4_RE ]] || [[ "${EURYPHOS_NATS_INGRESS_IP:-}" == 127.* ]]; then
  fail "EURYPHOS_NATS_INGRESS_IP must be a non-loopback IPv4 literal"
fi
DNS_RE='^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?))*$'
DNS_VALUE="${EURYPHOS_NATS_DNS:-}"
if (( ${#DNS_VALUE} == 0 || ${#DNS_VALUE} > 253 )) || [[ ! "$DNS_VALUE" =~ $DNS_RE ]]; then
  fail "EURYPHOS_NATS_DNS must be a lowercase DNS name with valid 1-63 character labels"
fi
SPIFFE_RE='^spiffe://euryphos/([A-Za-z0-9][A-Za-z0-9._-]{0,127})/([A-Za-z0-9][A-Za-z0-9._-]{0,127})/nats$'
SPIFFE_VALUE="${EURYPHOS_NATS_SPIFFE_URI:-}"
if [[ ! "$SPIFFE_VALUE" =~ $SPIFFE_RE ]] || [[ "$SPIFFE_VALUE" == *..* ]]; then
  fail "EURYPHOS_NATS_SPIFFE_URI must identify the NATS service as spiffe://euryphos/<deployment>/<node>/nats"
fi

if grep -q "^FAIL" "$SUMMARY"; then
  note "Required target identity inputs are missing; no host qualification was attempted."
  exit 2
fi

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

for cmd in systemctl ss openssl ip getent; do require_cmd "$cmd" || true; done
capture systemd-version systemctl --version || true
capture nats-service-unit systemctl cat "$SERVICE" || true
capture nats-service-status systemctl status "$SERVICE" --no-pager || true
capture nats-boot-journal journalctl -u "$SERVICE" -b --no-pager || true
capture nats-enabled-state systemctl is-enabled "$SERVICE" || true
NATS_BINARY="/opt/euryphos/components/nats/v2.15.3/nats-server"
if [[ -x "$NATS_BINARY" && ! -L "$NATS_BINARY" && "$(stat -c '%u:%g' "$NATS_BINARY" 2>/dev/null || true)" == "0:0" ]]; then
  if "$NATS_BINARY" --version >"$OUT/nats-binary-version.txt" 2>&1; then
    if grep -Eq 'v?2\.15\.3([^0-9]|$)' "$OUT/nats-binary-version.txt"; then
      pass "root-owned installed NATS binary reports pinned version 2.15.3"
    else
      fail "installed NATS binary is not the pinned v2.15.3 build (see nats-binary-version.txt)"
    fi
    sha256sum "$NATS_BINARY" >"$OUT/nats-binary-sha256.txt"
    note "NATS executable SHA-256 recorded; compare it with the extracted-binary digest from the approved release artifact. The pinned archive checksum is not interchangeable with a binary hash."
  else
    fail "installed NATS binary could not report its version"
  fi
else
  fail "pinned NATS binary is missing, symlinked, non-executable or not root-owned: $NATS_BINARY"
fi

# Record the runtime/toolchain and OS crypto-provider inventory without
# exporting key material. Go's standard-library TLS provider is distinct from
# the OpenSSL CLI provider used for the live endpoint probes.
capture openssl-version openssl version -a || true
capture openssl-provider-inventory openssl list -providers -verbose || true
capture openssl-kem-inventory openssl list -kem-algorithms || true
capture openssl-tls13-group-inventory openssl list -tls1_3 -tls-groups || true
if command -v go >/dev/null 2>&1; then
  capture nats-go-build-info go version -m "$NATS_BINARY" || true
else
  note "Go toolchain is absent; NATS embedded Go module/build information must be reconciled from the matching pinned release artifact"
fi

# Inventory only public certificate and CRL metadata. PEM certificate blocks
# are split to temporary files; private-key blocks are never copied or emitted.
CERT_TMP="$(mktemp -d "$OUT/.certificate-inventory.XXXXXX")"
trap 'rm -rf -- "$CERT_TMP"' EXIT
CERT_COUNT=0
CRL_COUNT=0
: >"$OUT/certificate-inventory.txt"
: >"$OUT/crl-inventory.txt"
if [[ -d /etc/euryphos/pki ]]; then
  while IFS= read -r -d '' source_file; do
    if grep -q -- '-----BEGIN CERTIFICATE-----' "$source_file" 2>/dev/null; then
      rm -f "$CERT_TMP"/*.pem
      awk -v output="$CERT_TMP" '
        /-----BEGIN CERTIFICATE-----/ {
          count++
          current=sprintf("%s/cert-%06d.pem", output, count)
        }
        current != "" { print > current }
        /-----END CERTIFICATE-----/ {
          close(current)
          current=""
        }
      ' "$source_file"
      for cert_file in "$CERT_TMP"/*.pem; do
        [[ -f "$cert_file" ]] || continue
        CERT_COUNT=$((CERT_COUNT + 1))
        {
          printf 'source=%s\n' "$source_file"
          stat -c 'owner=%u:%g mode=%a size=%s' "$source_file" 2>/dev/null || true
          openssl x509 -in "$cert_file" -noout -fingerprint -sha256 -serial -subject -issuer -dates -ext subjectAltName
          printf '\n'
        } >>"$OUT/certificate-inventory.txt" 2>&1 || fail "could not parse a certificate block from $source_file"
      done
    fi
    if grep -q -- '-----BEGIN X509 CRL-----' "$source_file" 2>/dev/null; then
      CRL_COUNT=$((CRL_COUNT + 1))
      {
        printf 'source=%s\n' "$source_file"
        stat -c 'owner=%u:%g mode=%a size=%s' "$source_file" 2>/dev/null || true
        openssl crl -in "$source_file" -noout -fingerprint -sha256 -issuer -lastupdate -nextupdate -crlnumber
        printf '\n'
      } >>"$OUT/crl-inventory.txt" 2>&1 || fail "could not parse CRL metadata from $source_file"
    fi
  done < <(find /etc/euryphos/pki -type f -print0)
fi
rm -f "$CERT_TMP"/*.pem
if (( CERT_COUNT > 0 )); then
  pass "recorded metadata for $CERT_COUNT installed Euryphos certificate(s) without exporting private keys"
else
  fail "no installed Euryphos X.509 certificates were found for inventory"
fi
if (( CRL_COUNT > 0 )); then
  pass "recorded metadata for $CRL_COUNT installed Euryphos CRL(s)"
else
  note "no installed CRL PEM files were found; CRL freshness/session behavior remains a separate #107 decision and host test"
fi

if [[ -e /etc/euryphos/nats/activation.pending ]]; then fail "NATS activation.pending marker exists"; else pass "no interrupted-activation marker remains"; fi
if systemctl show "$SERVICE" -p ActiveState -p SubState -p MainPID -p ExecMainStatus -p NRestarts -p User -p ExecStart -p AmbientCapabilities -p CapabilityBoundingSet >"$OUT/nats-service-properties.txt" 2>&1; then
  if awk -F= 'tolower($1)=="ambientcapabilities" && tolower($2)=="cap_net_bind_service" {a=1}
                 tolower($1)=="capabilityboundingset" && tolower($2)=="cap_net_bind_service" {b=1}
                 tolower($1)=="user" && $2=="nats" {u=1}
                 tolower($1)=="execstart" && index($0, "/opt/euryphos/components/nats/v2.15.3/nats-server")>0 && index($0, "--config /etc/euryphos/nats/nats.conf")>0 {e=1}
                 END {exit !(a && b && u && e)}' "$OUT/nats-service-properties.txt"; then
    pass "NATS unit runs the pinned binary as nats with capability sets restricted to CAP_NET_BIND_SERVICE"
  else
    fail "NATS unit does not match the pinned binary, service account or least-privilege capability requirements"
  fi
else
  fail "could not inspect NATS systemd unit properties"
fi
MAIN_PID="$(systemctl show "$SERVICE" -p MainPID --value 2>/dev/null || true)"
if [[ ! "$MAIN_PID" =~ ^[1-9][0-9]*$ ]]; then
  fail "NATS systemd MainPID is not a live positive PID"
else
  RUNNING_BINARY="$(readlink -f "/proc/$MAIN_PID/exe" 2>/dev/null || true)"
  EXPECTED_BINARY="$(readlink -f "$NATS_BINARY" 2>/dev/null || true)"
  if [[ -n "$RUNNING_BINARY" && "$RUNNING_BINARY" == "$EXPECTED_BINARY" ]]; then
    pass "running NATS MainPID executes the installed pinned-version binary"
  else
    fail "running NATS MainPID executable does not resolve to the expected installed binary"
  fi
fi
if ip -o -4 addr show | awk -v expected="$EURYPHOS_NATS_INGRESS_IP" '{ split($4, address, "/"); if (address[1] == expected) found=1 } END { exit !found }'; then
  pass "dedicated Agent-ingress IPv4 is assigned to a local interface"
else
  fail "dedicated Agent-ingress IPv4 is not assigned to a local interface"
fi
capture nats-listeners ss -lntp || true

if systemctl is-active --quiet "$SERVICE"; then pass "$SERVICE is active"; else fail "$SERVICE is not active"; fi
if [[ -r "$CONFIG" ]]; then
  CONFIG_TLS13_COUNT="$(grep -Fc 'min_version: "1.3"' "$CONFIG" || true)"
  CONFIG_HYBRID_GROUP_COUNT="$(grep -Fc 'curve_preferences: ["SecP384r1MLKEM1024"]' "$CONFIG" || true)"
  if grep -Fq "listen: \"${EURYPHOS_NATS_INGRESS_IP}:443\"" "$CONFIG" &&
     grep -Fq 'listen: "127.0.0.1:4222"' "$CONFIG" &&
     [[ "$CONFIG_TLS13_COUNT" == "2" ]] &&
     [[ "$CONFIG_HYBRID_GROUP_COUNT" == "2" ]]; then
    pass "both NATS TCP and WSS listeners require TLS 1.3 and the sole hybrid group; WSS binds the dedicated TCP 443 address"
  else
    fail "NATS listener configuration is not exactly the expected two-listener TLS 1.3/hybrid profile"
  fi
else
  fail "NATS configuration missing/unreadable"
fi
if [[ -r "$CERT" ]]; then
  pass "NATS server certificate readable"
  if openssl x509 -in "$CERT" -noout -subject -issuer -dates -ext subjectAltName >"$OUT/nats-certificate.txt" 2>&1; then
  mapfile -t DNS_SANS < <(grep -oE 'DNS:[^,[:space:]]+' "$OUT/nats-certificate.txt" | sed 's/^DNS://')
  mapfile -t IP_SANS < <(grep -oE 'IP Address:[^,[:space:]]+' "$OUT/nats-certificate.txt" | sed 's/^IP Address://')
  mapfile -t URI_SANS < <(grep -oE 'URI:[^,[:space:]]+' "$OUT/nats-certificate.txt" | sed 's/^URI://')
  ACTUAL_IP_SANS="$(printf '%s\n' "${IP_SANS[@]}" | sort)"
  EXPECTED_IP_SANS="$(printf '%s\n' 127.0.0.1 "$EURYPHOS_NATS_INGRESS_IP" | sort)"
  if [[ "${#DNS_SANS[@]}" == "1" && "${DNS_SANS[0]}" == "$EURYPHOS_NATS_DNS" &&
        "${#IP_SANS[@]}" == "2" && "$ACTUAL_IP_SANS" == "$EXPECTED_IP_SANS" &&
        "${#URI_SANS[@]}" == "1" && "${URI_SANS[0]}" == "$EURYPHOS_NATS_SPIFFE_URI" ]]; then
    pass "NATS certificate has exactly one configured DNS SAN, loopback plus ingress IP SANs, and the exact NATS SPIFFE URI"
  else
    fail "NATS certificate SAN set is not exact (expected DNS, two IPs and one SPIFFE URI); inspect nats-certificate.txt"
  fi
else
  fail "NATS certificate could not be parsed"
fi
else fail "NATS server certificate missing/unreadable"; fi

if ss -H -lntp | awk -v expected="${EURYPHOS_NATS_INGRESS_IP}:443" -v pid="pid=${MAIN_PID}," '$4 == expected && index($0, pid)>0 && index($0, "nats-server")>0 { found=1 } END { exit !found }'; then
  pass "TCP 443 on the dedicated ingress IP is owned by the pinned NATS service process (PID ${MAIN_PID})"
else
  fail "TCP 443 is not owned by the expected nats-server MainPID on ingress ${EURYPHOS_NATS_INGRESS_IP}"
fi

if command -v semodule >/dev/null 2>&1; then
  semodule -l | awk '$1=="euryphos" {found=1} END {exit !found}' && pass "Euryphos SELinux module installed" || fail "Euryphos SELinux module not listed"
  if semanage port -l >"$OUT/selinux-port-label.txt" 2>&1 &&
     awk '$1=="http_port_t" && $2=="tcp" { for (i=3; i<=NF; i++) { gsub(/,/, "", $i); if ($i=="443") found=1 } } END { exit !found }' "$OUT/selinux-port-label.txt"; then
    pass "SELinux labels TCP 443 with http_port_t as required by the NATS domain policy"
  else
    fail "SELinux policy does not label TCP 443 with http_port_t as required by the NATS domain policy"
  fi
else fail "semodule unavailable"; fi
if command -v ausearch >/dev/null 2>&1; then
  if ausearch -m AVC,USER_AVC -ts boot -c nats-server >"$OUT/recent-avc.txt" 2>&1; then
    if grep -qi "avc: denied" "$OUT/recent-avc.txt"; then
      fail "SELinux AVC denials were recorded for nats-server since boot"
    else
      pass "no SELinux AVC denials were recorded for nats-server since boot"
    fi
  elif grep -qi "no matches" "$OUT/recent-avc.txt"; then
    pass "no SELinux AVC denials were recorded for nats-server since boot"
  else
    fail "could not verify SELinux AVC evidence for nats-server"
  fi
else
  fail "ausearch is required to verify NATS SELinux AVC evidence"
fi
if ps -p "$MAIN_PID" -o label= >"$OUT/nats-process-selinux-context.txt" 2>&1 &&
   grep -q ':euryphos_nats_t:' "$OUT/nats-process-selinux-context.txt"; then
  pass "NATS process runs in the dedicated euryphos_nats_t SELinux domain"
else
  fail "NATS process is not running in the dedicated euryphos_nats_t SELinux domain"
fi

if getent ahostsv4 "$EURYPHOS_NATS_DNS" >"$OUT/dns-resolution.txt" 2>&1; then
  mapfile -t RESOLVED_IPV4 < <(awk '{ print $1 }' "$OUT/dns-resolution.txt" | sort -u)
  if [[ "${#RESOLVED_IPV4[@]}" == "1" && "${RESOLVED_IPV4[0]}" == "$EURYPHOS_NATS_INGRESS_IP" ]]; then
    pass "configured NATS DNS SAN resolves only to the dedicated local ingress IPv4"
  else
    fail "configured NATS DNS SAN does not resolve exclusively to the expected ingress IPv4"
  fi
else
  fail "configured NATS DNS SAN does not resolve to an IPv4 address"
fi

tls_verify_args=(-verify_return_error -verify_hostname "$EURYPHOS_NATS_DNS" -verifyCAfile "$EURYPHOS_NATS_CA_FILE" -purpose sslserver)
if command -v timeout >/dev/null 2>&1; then
  if openssl list -tls1_3 -tls-groups 2>&1 | grep -qi "SecP384r1MLKEM1024"; then
    if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups SecP384r1MLKEM1024 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/tls13-probe.txt" 2>&1; then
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
  if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups secp384r1 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/classical-only-probe.txt" 2>&1; then
    fail "endpoint accepted classical-only secp384r1; hybrid-only TLS policy is not enforced"
  elif grep -Eqi 'alert handshake failure|alert number 40|no suitable key share' "$OUT/classical-only-probe.txt"; then
    pass "classical-only secp384r1 rejected with a TLS handshake/key-share failure"
  else
    fail "classical-only probe did not produce an expected TLS handshake/key-share rejection; DNS, timeout or certificate errors are not accepted as downgrade proof"
  fi

  if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_2 -groups secp384r1 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/tls12-probe.txt" 2>&1; then
    fail "endpoint accepted TLS 1.2; TLS 1.3 is mandatory"
  elif grep -Eqi 'alert protocol version|alert number 70' "$OUT/tls12-probe.txt"; then
    pass "TLS 1.2 was rejected by the endpoint protocol-version policy"
  else
    fail "TLS 1.2 probe did not produce an explicit protocol-version rejection"
  fi
else
  fail "timeout unavailable; external TLS qualification could not run"
fi

if (( RESTART )); then
  note "Operator requested service restart; restarting only $SERVICE"
  if systemctl restart "$SERVICE"; then
    for _ in $(seq 1 20); do
      systemctl is-active --quiet "$SERVICE" && break
      sleep 1
    done
    if systemctl is-active --quiet "$SERVICE"; then
      pass "$SERVICE returned active after explicit restart"
      POST_RESTART_PID="$(systemctl show "$SERVICE" -p MainPID --value 2>/dev/null || true)"
      if [[ "$POST_RESTART_PID" =~ ^[1-9][0-9]*$ ]] &&
         ss -H -lntp | awk -v expected="${EURYPHOS_NATS_INGRESS_IP}:443" -v pid="pid=${POST_RESTART_PID}," '$4 == expected && index($0, pid)>0 && index($0, "nats-server")>0 { found=1 } END { exit !found }'; then
        pass "post-restart NATS MainPID owns the dedicated TCP 443 listener"
      else
        fail "post-restart NATS process does not own the dedicated TCP 443 listener"
      fi
      if command -v timeout >/dev/null 2>&1; then
        if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups SecP384r1MLKEM1024 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/tls13-post-restart.txt" 2>&1 &&
           grep -qi "Negotiated TLS1.3 group: SecP384r1MLKEM1024" "$OUT/tls13-post-restart.txt" &&
           grep -q "Verification: OK" "$OUT/tls13-post-restart.txt"; then
          pass "post-restart TLS 1.3 hybrid group and peer identity verified"
        else
          fail "post-restart TLS 1.3 hybrid group or peer identity verification failed"
        fi
        if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_3 -groups secp384r1 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/classical-only-post-restart.txt" 2>&1; then
          fail "post-restart endpoint accepted classical-only secp384r1"
        elif grep -Eqi 'alert handshake failure|alert number 40|no suitable key share' "$OUT/classical-only-post-restart.txt"; then
          pass "post-restart classical-only secp384r1 was rejected by TLS handshake policy"
        else
          fail "post-restart classical-only probe did not produce a TLS handshake/key-share rejection"
        fi
        if timeout 12 openssl s_client -connect "${EURYPHOS_NATS_INGRESS_IP}:443" -servername "$EURYPHOS_NATS_DNS" -tls1_2 -groups secp384r1 "${tls_verify_args[@]}" -brief </dev/null >"$OUT/tls12-post-restart.txt" 2>&1; then
          fail "post-restart endpoint accepted TLS 1.2"
        elif grep -Eqi 'alert protocol version|alert number 70' "$OUT/tls12-post-restart.txt"; then
          pass "post-restart TLS 1.2 was rejected by the endpoint protocol-version policy"
        else
          fail "post-restart TLS 1.2 probe did not produce an explicit protocol-version rejection"
        fi
        POST_RESTART_BINARY="$(readlink -f "/proc/$POST_RESTART_PID/exe" 2>/dev/null || true)"
        EXPECTED_BINARY="$(readlink -f "$NATS_BINARY" 2>/dev/null || true)"
        if [[ -n "$POST_RESTART_BINARY" && "$POST_RESTART_BINARY" == "$EXPECTED_BINARY" ]]; then
          pass "post-restart NATS MainPID executes the installed pinned-version binary"
        else
          fail "post-restart NATS MainPID executable does not resolve to the expected installed binary"
        fi
      else
        fail "timeout unavailable for post-restart TLS verification"
      fi
      capture post-restart-status systemctl status "$SERVICE" --no-pager || true
      capture post-restart-listeners ss -lntp || true
    else
      fail "$SERVICE did not return active after restart"
    fi
  else
    fail "systemctl could not restart $SERVICE"
  fi
else
  note "Service restart not attempted (read-only evidence collection is incomplete for restart acceptance)"
fi

if grep -q '^FAIL' "$SUMMARY"; then
  note "Qualification result: NOT QUALIFIED; resolve failures and review raw evidence."
  exit 1
fi
if (( RESTART )); then
  note "Host-local qualification checks passed. This is not Gate 0 closure: reboot, interrupted-activation recovery and external Agent-path acceptance remain separate."
else
  note "Evidence collection completed in read-only mode only. Service restart was not exercised; rerun with --restart on a disposable qualification host. NOT QUALIFIED."
  exit 2
fi
