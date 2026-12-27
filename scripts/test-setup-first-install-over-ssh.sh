#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
LOG=/var/tmp/euryphos-setup-ssh-systemd.log
exec > >(tee -a "$LOG") 2>&1
WORK="$(mktemp -d /var/tmp/euryphos-setup-ssh.XXXXXX)"
XDG_CONFIG_HOME="$WORK/xdg-config"
export XDG_CONFIG_HOME
SETUP_PID=""; SSHD_PID=""
PKI_PATH="/opt/euryphos/current/euryphos-pki"
PROOF_DIR="/run/euryphos-setup-bootstrap"
PKI_REAL_HELPER="$WORK/euryphos-pki.real"
PKI_WRAPPER_ACTIVE=0
PKI_RESTART_SENTINEL="$WORK/stop-setup-after-crl"
SSH_USER="euryphos-setup-ci-$(od -An -N4 -tx1 /dev/urandom | tr -d '[:space:]')"
SUDOERS="/etc/sudoers.d/$SSH_USER"
RESPONSE="$WORK/response.json"
CODE=""
BASE=https://127.0.0.1:17443
SOURCE_SHA="${EURYPHOS_SOURCE_SHA:-}"
FAULT_INJECTION="${EURYPHOS_SETUP_SSH_FAULT_INJECTION:-0}"
SETUP=/usr/local/bin/euryphos-setup

# Find a process by its kernel comm name and first two argv entries.
# This uses only Bash built-ins and procfs: Debian's minimal installation
# does not guarantee that procps/ps is installed.
find_proc_pid() {
  local expected_comm="$1" expected_argv0="$2" expected_argv1="$3"
  local proc comm
  local -a argv
  for proc in /proc/[0-9]*; do
    [[ -r "$proc/comm" && -r "$proc/cmdline" ]] || continue
    IFS= read -r comm <"$proc/comm" || continue
    [[ "$comm" == "$expected_comm" ]] || continue
    argv=()
    mapfile -d '' -t argv <"$proc/cmdline" 2>/dev/null || continue
    (("${#argv[@]}" >= 2)) || continue
    [[ "${argv[0]##*/}" == "$expected_argv0" && "${argv[1]}" == "$expected_argv1" ]] || continue
    printf '%s' "${proc##*/}"
    return 0
  done
  return 1
}
# Locate the live OpenSSH session worker for this temporary test account. The
# listener stays alive so Setup can reconnect to the same host key after we kill
# only the authenticated session that owns the install command.
# Locate the live OpenSSH session worker for this temporary test account. The
# listener stays alive so Setup can reconnect to the same host key after we kill
# only the authenticated session that owns the install command.
find_setup_ssh_session_pid() {
  local proc comm arg
  local -a argv
  for proc in /proc/[0-9]*; do
    [[ -r "$proc/comm" && -r "$proc/cmdline" ]] || continue
    IFS= read -r comm <"$proc/comm" || continue
    [[ "$comm" == "sshd-session" ]] || continue
    argv=()
    mapfile -d '' -t argv <"$proc/cmdline" 2>/dev/null || continue
    for arg in "${argv[@]}"; do
      [[ "$arg" == *"$SSH_USER"* ]] || continue
      printf '%s' "${proc##*/}"
      return 0
    done
  done
  return 1
}

find_setup_installer_pid() {
  local proc comm
  local -a argv
  for proc in /proc/[0-9]*; do
    [[ -r "$proc/comm" && -r "$proc/cmdline" ]] || continue
    IFS= read -r comm <"$proc/comm" || continue
    [[ "$comm" == "bash" ]] || continue
    argv=()
    mapfile -d '' -t argv <"$proc/cmdline" 2>/dev/null || continue
    (("${#argv[@]}" >= 3)) || continue
    [[ "${argv[0]##*/}" == "bash" && "${argv[1]}" == /tmp/euryphos-setup-*.sh && "${argv[2]}" == "install" ]] || continue
    printf '%s' "${proc##*/}"
    return 0
  done
  return 1
}

fail() {
  echo "[setup-ci] FAIL: $*" >&2
  [[ ! -s "$WORK/sshd.log" ]] || tail -n 80 "$WORK/sshd.log" >&2 || true
  [[ ! -s /var/tmp/euryphos-setup.log ]] || tail -n 120 /var/tmp/euryphos-setup.log >&2 || true
  [[ ! -s "$RESPONSE" ]] || cat "$RESPONSE" >&2
  exit 1
}
read_setup_startup() {
  local log_file="$1" pem_file="$2" helper_page="$3"
  [[ -s "$log_file" ]] || fail "Setup startup log is missing: $log_file"

  CA="$pem_file"
  sed -n '/^-----BEGIN CERTIFICATE-----$/,/^-----END CERTIFICATE-----$/p' "$log_file" >"$CA"
  CA_FP="$(sed -n 's/^Expected root certificate SHA-256 fingerprint: //p' "$log_file" | tail -n 1)"
  SETUP_URL="$(sed -n 's/^Complete HTTPS Setup address (keep the #access token): //p' "$log_file" | tail -n 1)"
  HELPER_URL="$(sed -n 's/^Open this temporary certificate helper on the browser workstation: //p' "$log_file" | tail -n 1)"
  [[ -s "$CA" && "$CA_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup public root certificate/fingerprint is missing"
  ACTUAL_CA_FP="$(openssl x509 -in "$CA" -outform DER | sha256sum | awk '{print $1}')"
  [[ "${ACTUAL_CA_FP,,}" == "${CA_FP,,}" ]] || fail "Setup root CA fingerprint mismatch"
  TOKEN="${SETUP_URL##*#access=}"
  [[ "$SETUP_URL" == "$BASE/#access=$TOKEN" && "$TOKEN" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup did not publish its local URL and 256-bit session token"
  [[ "$HELPER_URL" =~ ^http://127\\.0\\.0\\.1:[0-9]+/$ ]] || fail "Setup did not publish a loopback-only certificate-helper URL"

  curl --silent --show-error --noproxy '*' "$HELPER_URL" --output "$helper_page"
  grep -Fq 'Paste that block into the box below' "$helper_page" || fail "Setup certificate helper page is unavailable or incomplete"
  grep -Fq 'Download public certificate' "$helper_page" || fail "Setup certificate helper page lacks its local download action"
  ! grep -Fq "$TOKEN" "$helper_page" || fail "Setup certificate helper exposed the Setup session token"
  ! grep -Fq '/api/connect' "$helper_page" || fail "Setup certificate helper exposed a Setup API route"
}

cleanup() {
  local rc=$?
  trap - EXIT
  [[ -z "$SETUP_PID" ]] || { kill -TERM "$SETUP_PID" 2>/dev/null || true; wait "$SETUP_PID" 2>/dev/null || true; }
  if [[ "$PKI_WRAPPER_ACTIVE" == "1" && -s "$PKI_REAL_HELPER" ]]; then
    install -o root -g root -m 0755 "$PKI_REAL_HELPER" "$PKI_PATH" || true
  fi
  rm -f "$PKI_RESTART_SENTINEL"
  [[ -z "$SSHD_PID" ]] || { kill -TERM "$SSHD_PID" 2>/dev/null || true; wait "$SSHD_PID" 2>/dev/null || true; }
  rm -f "$SUDOERS"
  getent passwd "$SSH_USER" >/dev/null 2>&1 && userdel --remove "$SSH_USER" >/dev/null 2>&1 || true
  rm -rf "$WORK"
  exit "$rc"
}
trap cleanup EXIT
trap 'rc=$?; echo "[setup-ci] failed line $LINENO (exit $rc): $BASH_COMMAND" >&2; exit "$rc"' ERR

[[ "$EUID" -eq 0 ]] || fail "must run as root in the disposable systemd target"
[[ "${EURYPHOS_SETUP_SSH_TEST_TARGET:-}" == "ci-disposable-debian13-systemd" ]] || fail "this integration test may only mutate its explicitly identified disposable Debian 13/systemd container"
[[ "$SOURCE_SHA" =~ ^[[:xdigit:]]{40}$ ]] || fail "EURYPHOS_SOURCE_SHA is not a full commit SHA"
[[ -x "$SETUP" ]] || fail "pinned Setup binary is missing"
[[ "$(systemctl is-system-running 2>/dev/null || true)" =~ ^(running|degraded)$ ]] || fail "systemd is not running"
BIND_IP="$(ip -o -4 addr show scope global | awk 'NR == 1 { sub(/\/.*/, "", $4); print $4 }')"
[[ "$BIND_IP" =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || fail "no target management IPv4 address"
echo "[setup-ci] Debian 13 target=$BIND_IP source=$SOURCE_SHA"

# Build the exact upstream OpenSSH release with hybrid KEX and composite keys.
apt-get update
DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
  build-essential libssl-dev zlib1g-dev openssl curl jq sudo ca-certificates
V=10.6p1
ARCHIVE="openssh-$V.tar.gz"
SHA=a9dc9565dffe8640f64d863cd29a32bc4a3dbdec0566a7fc44c5d6ee767d5f39
curl --fail --show-error --location --retry 3 \
  "https://cdn.openbsd.org/pub/OpenBSD/OpenSSH/portable/$ARCHIVE" -o "$WORK/$ARCHIVE"
echo "$SHA  $WORK/$ARCHIVE" | sha256sum --check -
tar -xzf "$WORK/$ARCHIVE" -C "$WORK"
SRC="$WORK/openssh-$V"
(
  cd "$SRC"
  ./configure --prefix="$WORK/openssh-prefix" --sysconfdir="$WORK/openssh-etc" \
    --with-privsep-path=/var/empty --without-pam --without-selinux
  make -j"$(nproc)"
  install -d -m 0755 "$WORK/openssh-prefix/libexec"
  install -m 0755 sshd-session sshd-auth "$WORK/openssh-prefix/libexec/"
)
SSHD="$SRC/sshd"; KEYGEN="$SRC/ssh-keygen"
"$SSHD" -V 2>"$WORK/sshd-version.txt"
grep -q OpenSSH_10.6 "$WORK/sshd-version.txt" || fail "OpenSSH version mismatch"
id sshd >/dev/null 2>&1 || useradd --system --no-create-home --home-dir /var/empty --shell /usr/sbin/nologin sshd
install -d -o root -g root -m 0755 /var/empty /run/sshd

# Dedicated non-root SSH account with passwordless sudo only inside this CI container.
useradd --user-group --create-home --shell /bin/bash "$SSH_USER"
PASS_HASH="$(openssl rand -hex 32 | openssl passwd -6 -stdin)"
printf '%s:%s\n' "$SSH_USER" "$PASS_HASH" | chpasswd --encrypted
unset PASS_HASH
usermod -aG sudo "$SSH_USER"
printf '%s ALL=(ALL) NOPASSWD:ALL\n' "$SSH_USER" >"$SUDOERS"
chmod 0440 "$SUDOERS"; visudo --check --file="$SUDOERS" >/dev/null
install -d -o "$SSH_USER" -g "$SSH_USER" -m 0700 "/home/$SSH_USER/.ssh"
"$KEYGEN" -q -t mldsa44-ed25519 -N "" -f "$WORK/host_key"
"$KEYGEN" -q -t mldsa44-ed25519 -N "" -f "$WORK/user_key"
install -o "$SSH_USER" -g "$SSH_USER" -m 0600 "$WORK/user_key.pub" "/home/$SSH_USER/.ssh/authorized_keys"
PORT="$(shuf -i 22000-59000 -n 1)"
cat >"$WORK/sshd_config" <<EOF
AddressFamily inet
ListenAddress 127.0.0.1
ListenAddress $BIND_IP
Port $PORT
HostKey $WORK/host_key
HostKeyAlgorithms ssh-mldsa44-ed25519
KexAlgorithms mlkem768x25519-sha256
PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519
PubkeyAuthentication yes
AuthenticationMethods publickey
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
AllowUsers $SSH_USER
AuthorizedKeysFile .ssh/authorized_keys
StrictModes yes
AllowTcpForwarding no
AllowAgentForwarding no
X11Forwarding no
PermitTTY no
PidFile $WORK/sshd.pid
LogLevel VERBOSE
EOF
"$SSHD" -t -f "$WORK/sshd_config"
EFFECTIVE="$("$SSHD" -T -f "$WORK/sshd_config")"
effective_algorithm_value() {
  local name="$1"
  awk -v expected_name="$name" '
    tolower($1) == expected_name {
      sub(/^[^[:space:]]+[[:space:]]+/, "")
      print
      found = 1
    }
    END { if (!found) exit 1 }
  ' <<<"$EFFECTIVE"
}
ACTUAL_KEX="$(effective_algorithm_value kexalgorithms)" || fail "sshd did not report its effective KEX policy"
ACTUAL_HOST_KEYS="$(effective_algorithm_value hostkeyalgorithms)" || fail "sshd did not report its effective host-key policy"
ACTUAL_USER_SIGNATURES="$(effective_algorithm_value pubkeyacceptedalgorithms)" || fail "sshd did not report its effective user-signature policy"
echo "[setup-ci] OpenSSH effective KEX policy: $ACTUAL_KEX"
echo "[setup-ci] OpenSSH effective host-key policy: $ACTUAL_HOST_KEYS"
echo "[setup-ci] OpenSSH effective user-signature policy: $ACTUAL_USER_SIGNATURES"
[[ "$ACTUAL_KEX" == "mlkem768x25519-sha256" ]] || fail "sshd KEX is not strictly hybrid"
[[ "$ACTUAL_HOST_KEYS" == "ssh-mldsa44-ed25519" ]] || fail "sshd host signatures are not composite-only"
[[ "$ACTUAL_USER_SIGNATURES" == "ssh-mldsa44-ed25519" ]] || fail "sshd user signatures are not composite-only"
HOST_FP="$("$KEYGEN" -lf "$WORK/host_key.pub" | awk '{print $2}')"
"$SSHD" -D -E "$WORK/sshd.log" -f "$WORK/sshd_config" &
SSHD_PID=$!
for _ in $(seq 1 30); do
  timeout 1 bash -c ":</dev/tcp/127.0.0.1/$PORT" >/dev/null 2>&1 && break
  kill -0 "$SSHD_PID" >/dev/null 2>&1 || fail "sshd exited before listening"
  sleep 1
done
timeout 2 bash -c ":</dev/tcp/$BIND_IP/$PORT" >/dev/null 2>&1 || fail "sshd did not listen on the deployment management IPv4"
echo "[setup-ci] OpenSSH host key=$HOST_FP"

# Start the real local HTTPS Setup application and verify its temporary root CA.
rm -f /var/tmp/euryphos-setup.log
"$SETUP" -listen 127.0.0.1:17443 -no-browser >/var/tmp/euryphos-setup.log 2>&1 &
SETUP_PID=$!
for _ in $(seq 1 60); do
  grep -q 'Complete HTTPS Setup address (keep the #access token):' /var/tmp/euryphos-setup.log &&
    grep -q 'Expected root certificate SHA-256 fingerprint:' /var/tmp/euryphos-setup.log &&
    grep -q '^-----END CERTIFICATE-----curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup.html" || fail "Setup served its session token in the HTML page"

api() {
  local method="$1" path="$2" body="${3:-}" limit="${4:-60}" code="" rc=0
  if [[ "$method" == GET ]]; then
    if code="$(curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  else
    if code="$(printf '%s' "$body" | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  fi
  if (( rc == 28 )); then CODE=000; return 0; fi
  (( rc == 0 )) || fail "Setup API transport failed at $path (curl=$rc)"
  CODE="$code"
}
post_expect() {
  local expected="$1" path="$2" body="$3" limit="${4:-60}"
  api POST "$path" "$body" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_expect() {
  local expected="$1" path="$2" limit="${3:-60}"
  api GET "$path" "" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_status() { api GET /api/status; }

# Establish SSH, display the host fingerprint, explicitly approve it, then keep
# the authenticated session. This uses Setup's real host-key callback/storage.
CONNECT="$(jq -cn --arg host "$BIND_IP" --argjson port "$PORT" --arg user "$SSH_USER" \
  --arg key "$WORK/user_key" '{host:$host,port:$port,username:$user,auth_method:"private_key",private_key_path:$key}')"
post_expect 202 /api/connect "$CONNECT"
PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$PRESENTED_FP" == "$HOST_FP" ]] || fail "Setup presented a different SSH host fingerprint"
post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$PRESENTED_FP" '{fingerprint:$fingerprint}')"
get_status
[[ "$CODE" == 200 ]] || fail "Setup status failed after host-key approval"
jq -e '.connected == true and .target.connected == true and .target.distribution == "debian" and .target.version == "13" and .target.package_manager == "apt" and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_method == "publickey"' "$RESPONSE" >/dev/null || fail "Setup did not retain the verified Debian 13 SSH target with the required hybrid/composite algorithms"

# The Setup binary and the downloaded installer must be from the same immutable
# commit. Compare the plan hash with an independent download before approval.
PLAN_REQUEST="$(jq -cn --arg listen "${BIND_IP}:18443" '{profile:"basic",management_https_listen:$listen}')"
jq -e --arg listen "${BIND_IP}:18443" '.profile == "basic" and .management_https_listen == $listen' <<<"$PLAN_REQUEST" >/dev/null || fail "Setup plan request JSON did not preserve the configured management listener"
post_expect 200 /api/plan "$PLAN_REQUEST" 180
PLAN_ID="$(jq -er '.plan.id' "$RESPONSE")"
PLAN_DIGEST="$(jq -er '.plan.digest' "$RESPONSE")"
PLAN_SHA="$(jq -er '.plan.source_commit' "$RESPONSE")"
INSTALLER_SHA="$(jq -er '.plan.installer_sha256' "$RESPONSE")"
[[ "$PLAN_SHA" == "$SOURCE_SHA" ]] || fail "Setup and installer source pins differ"
[[ "$PLAN_ID" =~ ^[[:xdigit:]]{32}$ && "$PLAN_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$INSTALLER_SHA" =~ ^[[:xdigit:]]{64}$ ]] || fail "malformed Setup plan identity/digest"
curl --fail --show-error --location --retry 3 \
  "https://raw.githubusercontent.com/gitarman94/Euryphos/$SOURCE_SHA/scripts/install.sh" -o "$WORK/installer.sh"
INDEPENDENT_SHA="$(sha256sum "$WORK/installer.sh" | awk '{print $1}')"
[[ "${INDEPENDENT_SHA,,}" == "${INSTALLER_SHA,,}" ]] || fail "plan installer SHA-256 differs from the pinned artifact"

echo "[setup-ci] Approving plan $PLAN_ID and starting the remote install."

post_expect 202 /api/install "$(jq -cn --arg id "$PLAN_ID" --arg digest "$PLAN_DIGEST" '{plan_id:$id,digest:$digest}')"

if [[ "$FAULT_INJECTION" == "ssh-loss" ]]; then
  echo "[setup-ci] Waiting for the remote installer command and its authenticated SSH session."
  INSTALLER_PID=""
  SESSION_PID=""
  for _ in $(seq 1 600); do
    INSTALLER_PID="$(find_setup_installer_pid || true)"
    if [[ -n "$INSTALLER_PID" ]]; then
      SESSION_PID="$(find_setup_ssh_session_pid || true)"
      [[ -n "$SESSION_PID" ]] && break
    fi
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed during SSH-loss injection"
    if jq -e '.installing == false' "$RESPONSE" >/dev/null; then
      fail "the first-install command completed before the SSH-loss injection point was reached"
    fi
    sleep 0.1
  done
  [[ "$INSTALLER_PID" =~ ^[0-9]+$ && "$SESSION_PID" =~ ^[0-9]+$ ]] || fail "could not identify the live installer process and its OpenSSH session worker"
  echo "[setup-ci] Resetting only the Setup-to-OpenSSH TCP connection (port=$PORT) while installer pid=$INSTALLER_PID is running."
  command -v ss >/dev/null 2>&1 || fail "iproute2 ss is required for precise SSH transport fault injection"
  ss -K dst "$BIND_IP" dport = "$PORT" >"$WORK/ss-kill.log" 2>&1 || fail "could not reset the Setup-to-OpenSSH TCP connection"
  RESET_CONFIRMED=0
  for _ in $(seq 1 50); do
    if ! ss -Htn state established dst "$BIND_IP" dport = "$PORT" | grep -q .; then
      RESET_CONFIRMED=1
      break
    fi
    sleep 0.1
  done
  [[ "$RESET_CONFIRMED" == 1 ]] || fail "the Setup-to-OpenSSH TCP connection remained established after the reset"
  STOPPED=0
  for _ in $(seq 1 300); do
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed after SSH transport loss"
    if jq -e --arg id "$PLAN_ID" '.installing == false and (.operations | any(.[]; .id == $id and .status == "needs_inspection" and .requires_inspection == true))' "$RESPONSE" >/dev/null; then
      STOPPED=1
      break
    fi
    sleep 1
  done
  [[ "$STOPPED" == 1 ]] || fail "Setup did not durably quarantine the interrupted install after SSH transport loss"
  jq -e '.target.connected == false' "$RESPONSE" >/dev/null || fail "Setup still reported the lost SSH target as connected"
  [[ "$(jq -er --arg id "$PLAN_ID" '.operations[] | select(.id == $id) | .steps[] | select(.name == "installer_execution") | .status' "$RESPONSE")" == "unknown" ]] || fail "interrupted installer step was not marked unknown"

  echo "[setup-ci] Reconnecting to the exact SSH endpoint and fingerprint."
  post_expect 200 /api/connect "$CONNECT"
  jq -e --arg fingerprint "$PRESENTED_FP" '.target.connected == true and .target.fingerprint == $fingerprint and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519"' "$RESPONSE" >/dev/null || fail "Setup reconnect did not preserve the verified target identity and PQC SSH algorithms"

  INSPECTION_REQUEST="$(jq -cn --arg id "$PLAN_ID" '{operation_id:$id}')"
  api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  if [[ "$CODE" == 502 ]] && jq -e '.error | contains("Setup bootstrap script process is still active")' "$RESPONSE" >/dev/null; then
    echo "[setup-ci] PASS: read-only recovery refused to inspect while the remote installer process remained active."
    INSTALLER_STOPPED=0
    for _ in $(seq 1 600); do
      if [[ -z "$(find_setup_installer_pid || true)" ]]; then INSTALLER_STOPPED=1; break; fi
      sleep 1
    done
    [[ "$INSTALLER_STOPPED" == 1 ]] || fail "remote installer process remained active after the bounded recovery wait"
    api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  fi
  [[ "$CODE" == 200 || "$CODE" == 409 ]] || fail "read-only interrupted-install inspection returned unexpected HTTP $CODE"
  DISPOSITION="$(jq -er '.disposition' "$RESPONSE")"
  case "$DISPOSITION" in
    clean|installed|partial) ;;
    *) fail "read-only inspection returned an unknown disposition: $DISPOSITION" ;;
  esac
  echo "[setup-ci] PASS: live SSH session loss during remote installation was detected; Setup durably blocked retry and reconnected only to the exact approved host key."
  case "$DISPOSITION" in
    clean)
      jq -e '.status == "inspection_complete" and .disposition == "clean"' "$RESPONSE" >/dev/null || fail "clean-target recovery receipt is invalid"
      ;;
    installed)
      jq -e '.status == "inspection_complete" and .disposition == "installed"' "$RESPONSE" >/dev/null || fail "installed-target recovery receipt is invalid"
      ;;
    partial)
      jq -e '.disposition == "partial"' "$RESPONSE" >/dev/null || fail "partial-target recovery receipt is invalid"
      echo "[setup-ci] PASS: partial installation remains quarantined for manual recovery; no automatic continuation was attempted."
      ;;
  esac
  echo "[setup-ci] PASS: Setup completed exact-host read-only recovery inspection with disposition=$DISPOSITION."
  echo "[setup-ci] LIMIT: this transport interruption runs in a privileged Debian 13 systemd container; native VM/bare-metal reboot and SELinux-Enforcing qualification remain separate gates."
  exit 0
fi

DONE=0
for _ in $(seq 1 900); do
  get_status
  [[ "$CODE" == 200 ]] || fail "Setup status polling failed"
  if jq -e '.installed == true and .installing == false' "$RESPONSE" >/dev/null; then DONE=1; break; fi
  if jq -e '.installing == false and (.last_error // "") != ""' "$RESPONSE" >/dev/null; then
    fail "Setup install failed: $(jq -r '.last_error' "$RESPONSE")"
  fi
  sleep 3
done
[[ "$DONE" == 1 ]] || fail "Setup install did not complete in 45 minutes"
jq -e '.operations | any(.[]; .status == "installed" and (any(.steps[]; .name == "installer_transfer" and .status == "succeeded")) and (any(.steps[]; .name == "installer_execution" and .status == "succeeded")) and (any(.steps[]; .name == "master_health_check" and .status == "succeeded")))' "$RESPONSE" >/dev/null || fail "Setup operation journal lacks verified transfer/execution/health receipts"
[[ "$(cat /opt/euryphos/current/VERSION)" == "main-${SOURCE_SHA:0:12}" ]] || fail "installed release source SHA differs from Setup pin"
[[ -s /var/lib/euryphos/deployment/manifest.json ]] || fail "deployment manifest is missing"
jq -e '.profile == "single-node-sqlite"' /var/lib/euryphos/deployment/manifest.json >/dev/null || fail "deployment is not single-node SQLite"
DEPLOYMENT_ID="$(jq -er '.deployment_id' /var/lib/euryphos/deployment/manifest.json)"
NODE_ID="$(jq -er '.master_node_id' /var/lib/euryphos/deployment/manifest.json)"
DB="$(awk -F= '$1=="EURYPHOS_DB_PATH" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
SERVER_NAME="$(awk -F= '$1=="EURYPHOS_HTTPS_SERVER_NAME" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_LISTEN="$(awk -F= '$1=="EURYPHOS_HTTPS_LISTEN" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_PORT="${HTTPS_LISTEN##*:}"
TRUST=/etc/euryphos/pki/services/master/tls.crt
[[ -s "$DB" && -s "$TRUST" ]] || fail "Master SQLite/trust material missing"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin exists before activation"
[[ "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active ]] || fail "Master service inactive after install"
[[ "$(systemctl is-enabled euryphos.service 2>/dev/null || true)" == enabled ]] || fail "Master service not enabled"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS not staged inactive"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS not staged disabled"
CONNECT_TO="$SERVER_NAME:$HTTPS_PORT:$BIND_IP:$HTTPS_PORT"
MASTER_URL="https://$SERVER_NAME:$HTTPS_PORT"
HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==false and .messaging=="disabled"' <<<"$HEALTH" >/dev/null || fail "Master liveness is not healthy-but-not-ready"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-before.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 503 ]] || fail "Master readiness was not denied before activation"

# Exercise the production Setup CA and internal-service issuance workflow. The
# offline root key is age-encrypted at the Setup workstation; the intermediate
# private key and all service private keys are generated and retained on target.
echo "[setup-ci] Creating the offline root and target-held intermediate through Setup."
ROOT_PASSPHRASE="$(openssl rand -hex 32)"
ROOT_REQUEST="$(jq -cn --arg pass "$ROOT_PASSPHRASE" '{passphrase:$pass,confirm_passphrase:$pass}')"
post_expect 200 /api/pki/create-offline-root "$ROOT_REQUEST" 120
ROOT_CERT="$(jq -er '.root_certificate_pem' "$RESPONSE")"
ROOT_KEY_AGE="$(jq -er '.encrypted_root_key_age_base64' "$RESPONSE")"
[[ "$ROOT_CERT" == *"-----BEGIN CERTIFICATE-----"* && "$ROOT_KEY_AGE" =~ ^[A-Za-z0-9+/]+=*$ ]] || fail "Setup did not return a public root certificate and encrypted root-key export"
unset ROOT_REQUEST

post_expect 200 /api/pki/create-intermediate-csr '{}' 120
INTERMEDIATE_CSR="$(jq -er '.csr_pem' "$RESPONSE")"
[[ "$INTERMEDIATE_CSR" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target did not generate an intermediate CSR"
SIGN_REQUEST="$(jq -cn --arg root "$ROOT_CERT" --arg encrypted "$ROOT_KEY_AGE" --arg csr "$INTERMEDIATE_CSR" --arg pass "$ROOT_PASSPHRASE" '{root_certificate_pem:$root,encrypted_root_key_age_base64:$encrypted,csr_pem:$csr,passphrase:$pass}')"
post_expect 200 /api/pki/sign-intermediate "$SIGN_REQUEST" 180
CA_CHAIN="$(jq -er '.ca_chain_pem' "$RESPONSE")"
[[ "$CA_CHAIN" == *"-----BEGIN CERTIFICATE-----"* ]] || fail "Setup did not return the signed intermediate/root chain"
unset ROOT_PASSPHRASE ROOT_KEY_AGE ROOT_CERT INTERMEDIATE_CSR SIGN_REQUEST

post_expect 200 /api/pki/install-intermediate "$(jq -cn --arg chain "$CA_CHAIN" '{ca_chain_pem:$chain}')" 120
INTERMEDIATE_INSTALL_RECEIPT="$WORK/intermediate-install-response.json"
cp -- "$RESPONSE" "$INTERMEDIATE_INSTALL_RECEIPT"
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "Setup did not confirm the signed initial CRL during intermediate installation"
INITIAL_CRL_SHA256="$(jq -er '.initial_crl_sha256' "$INTERMEDIATE_INSTALL_RECEIPT")"
unset CA_CHAIN

issue_service_certificate() {
  local identity_request="$1" csr issue_request fingerprint
  post_expect 200 /api/pki/create-service-csr "$identity_request" 120
  csr="$(jq -er '.csr_pem' "$RESPONSE")"
  [[ "$csr" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target returned a malformed service CSR"
  issue_request="$(jq -cn --argjson identity "$identity_request" --arg csr "$csr" '$identity + {csr_pem:$csr}')"
  post_expect 200 /api/pki/issue-service-certificate "$issue_request" 120
  fingerprint="$(jq -er '.fingerprint_sha256' "$RESPONSE")"
  [[ "$fingerprint" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup returned an invalid service-certificate fingerprint"
  printf '%s' "$fingerprint"
}

IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" --arg ip "$BIND_IP" \
  '{service:"nats",purpose:"internal_service_server",deployment_id:$deployment,node_id:$node,dns_names:["nats.euryphos.invalid"],ip_addresses:["127.0.0.1",$ip]}')"
MASTER_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"master",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
AUTH_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"nats-auth",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
NATS_FP="$(issue_service_certificate "$IDENTITY")"
MASTER_FP="$(issue_service_certificate "$MASTER_IDENTITY")"
AUTH_FP="$(issue_service_certificate "$AUTH_IDENTITY")"
[[ "$NATS_FP" =~ ^[[:xdigit:]]{64}$ && "$MASTER_FP" =~ ^[[:xdigit:]]{64}$ && "$AUTH_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup PKI issuance returned an invalid NATS, Master or auth-responder fingerprint"

# Initial CRL #1 is created as part of the verified Setup install-intermediate
# operation. Setup journals the operation locally before SSH mutation and
# verifies the returned issuer, freshness, empty revocation set and file hash.
# This bootstrap is available only on a journaled first install; existing-
# deployment refresh and revocation continue to require central Maintenance
# audit through POST /api/pki/ensure-crl.
# Read the saved intermediate-install receipt, not the shared RESPONSE file:
# subsequent service-certificate calls have overwritten that file.
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "saved Setup initial CRL receipt was lost or invalid"
get_expect 200 /api/pki/crl
jq -e --arg digest "$INITIAL_CRL_SHA256" '.status == "current" and .number == "1" and .revoked_count == 0 and .refresh_available == false and .sha256 == $digest' "$RESPONSE" >/dev/null || fail "Setup's remote PKI inventory did not confirm the exact initial CRL bytes"
echo "[setup-ci] PASS: Setup installed the intermediate and bootstrapped/inspected the signed initial CRL through its verified SSH workflow."

# Exercise the separate privileged CRL-bootstrap capability path against this
# disposable test target. The ordinary first-install path above creates CRL #1
# atomically with the intermediate; removing only that fixture file simulates
# an interrupted/missing initial-CRL state. The Setup API must then obtain a
# root-helper proof over its already verified SSH session, present it through
# pinned HTTPS, and record the narrowly scoped central audit start/result.
CRL_FILE=/etc/euryphos/pki/trust/intermediate.crl.pem
[[ -f "$CRL_FILE" && ! -L "$CRL_FILE" ]] || fail "disposable target initial CRL path is missing or not a regular file"
CRL_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$CRL_FILE")"
[[ "$CRL_FILE_META" == "regular file:0:0:644:1" ]] || fail "disposable target initial CRL ownership/mode/link count is unexpected: $CRL_FILE_META"
rm -- "$CRL_FILE"
get_expect 200 /api/pki/crl
jq -e '.status=="not_initialized" and .refresh_available==true and .audit_recovery_required==false' "$RESPONSE" >/dev/null || fail "Setup did not detect the intentionally missing CRL before bootstrap"

# Replace only the disposable target's PKI helper with a one-shot wrapper that
# lets the CRL mutation complete, then kills Setup before it can persist or
# submit the result receipt. Restart must reconcile the already-current CRL #1
# against the original operation and the existing Master start receipt.
[[ -x "$PKI_PATH" && ! -L "$PKI_PATH" ]] || fail "installed PKI helper path is not a regular executable"
cp -L -- "$PKI_PATH" "$PKI_REAL_HELPER"
chmod 0755 "$PKI_REAL_HELPER"
touch "$PKI_RESTART_SENTINEL"
cat >"$PKI_PATH" <<EOF
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "\${1:-}" == "ensure-crl" && -e "$PKI_RESTART_SENTINEL" ]]; then
  rm -f "$PKI_RESTART_SENTINEL"
  "$PKI_REAL_HELPER" "\$@"
  kill -KILL "$SETUP_PID" 2>/dev/null || true
  exit 75
fi
exec "$PKI_REAL_HELPER" "\$@"
EOF
chmod 0755 "$PKI_PATH"
PKI_WRAPPER_ACTIVE=1

if INTERRUPTED_HTTP_CODE="$(printf '{}' | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 120 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' \
  "$BASE/api/pki/ensure-crl" 2>"$WORK/setup-restart-curl.log")"; then
  INTERRUPTED_CURL_RC=0
else
  INTERRUPTED_CURL_RC=$?
fi
[[ "$INTERRUPTED_CURL_RC" != 0 || "$INTERRUPTED_HTTP_CODE" == "000" ]] ||
  fail "Setup returned an HTTP response instead of being terminated after CRL mutation and before its result receipt"
SETUP_PROCESS_STATE=""
for _ in $(seq 1 100); do
  if [[ ! -r "/proc/$SETUP_PID/stat" ]]; then
    SETUP_PROCESS_STATE="gone"
    break
  fi
  SETUP_PROCESS_STAT=""
  IFS= read -r SETUP_PROCESS_STAT <"/proc/$SETUP_PID/stat" || {
    SETUP_PROCESS_STATE="gone"
    break
  }
  SETUP_PROCESS_REST="${SETUP_PROCESS_STAT##*) }"
  SETUP_PROCESS_STATE="${SETUP_PROCESS_REST%% *}"
  [[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" ]] && break
  sleep 0.1
done
[[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" || "$SETUP_PROCESS_STATE" == "gone" ]] ||
  fail "Setup process did not terminate at the injected post-mutation/pre-result boundary (state=$SETUP_PROCESS_STATE)"
wait "$SETUP_PID" 2>/dev/null || true
SETUP_PID=""
[[ -s "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ]] ||
  fail "Setup did not durably persist the initial-CRL audit journal before process termination"
JOURNAL_META="$(stat -c '%u:%g:%a' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json")"
[[ "$JOURNAL_META" == "$(id -u):$(id -g):600" ]] || fail "Setup audit journal ownership/mode is unsafe: $JOURNAL_META"
shopt -s nullglob
PRE_RESTART_PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PRE_RESTART_PROOF_FILES[@]}" == 1 )) || fail "expected exactly one root-helper proof before process-restart recovery"
PRE_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$PRE_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] || fail "pre-restart root-helper proof digest is malformed"
! grep -Eq '"(token|bearer|proof_token)"' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ||
  fail "durable Setup audit journal contains bearer-token fields"

# Restore the real helper before relaunching Setup. The new process must load
# the same XDG journal, reconnect to the same exact SSH key, reauthorize the
# original operation with a fresh root-helper proof, and then finish CRL #1.
install -o root -g root -m 0755 "$PKI_REAL_HELPER" "$PKI_PATH"
PKI_WRAPPER_ACTIVE=0
rm -f "$PKI_RESTART_SENTINEL"
echo "[setup-ci] Restarting Setup after CRL #1 was written but before its result receipt was journaled."
rm -f /var/tmp/euryphos-setup-recovery.log
"$SETUP" -listen 127.0.0.1:17443 -no-browser >/var/tmp/euryphos-setup-recovery.log 2>&1 &
SETUP_PID=$!
for _ in $(seq 1 60); do
  grep -q 'Complete HTTPS Setup address (keep the #access token):' /var/tmp/euryphos-setup-recovery.log &&
    grep -q 'Expected root certificate SHA-256 fingerprint:' /var/tmp/euryphos-setup-recovery.log &&
    grep -q '^-----END CERTIFICATE-----curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup-recovery.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup-recovery.html" || fail "restarted Setup served its session token in the HTML page"
api POST /api/connect "$CONNECT"
[[ "$CODE" == "200" || "$CODE" == "202" ]] || fail "restarted Setup SSH reconnect returned HTTP $CODE, expected verified-connected 200 or first-contact approval 202"
RECOVERY_PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$RECOVERY_PRESENTED_FP" == "$HOST_FP" ]] || fail "restarted Setup presented a different SSH host fingerprint"
if [[ "$CODE" == "202" ]]; then
  jq -e --arg fingerprint "$HOST_FP" '.status == "host_key_confirmation_required" and .target.fingerprint == $fingerprint and .target.needs_trust == true' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not present the exact untrusted host key for explicit approval"
  post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$RECOVERY_PRESENTED_FP" '{fingerprint:$fingerprint}')"
else
  jq -e --arg fingerprint "$HOST_FP" '.status == "connected" and .target.connected == true and .target.fingerprint == $fingerprint' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not reconnect to the previously approved exact SSH host key"
fi

# Setup deliberately marks every previously installed operation interrupted
# when the workstation process exits. Before continuing PKI or administrator
# bootstrap, exercise the same explicit read-only inspection action exposed in
# the Recent Setup operations UI. It must verify the exact original SSH target,
# protected manifest, installed release/service, HTTPS health and SQLite
# integrity before restoring a.installed and its operation ID in memory.
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed before installed-state recovery"
mapfile -t INTERRUPTED_INSTALL_IDS < <(jq -r '.operations[] | select(.kind=="initial_install" and .status=="interrupted" and .requires_inspection==true) | .id' "$RESPONSE")
(( "${#INTERRUPTED_INSTALL_IDS[@]}" == 1 )) ||
  fail "restarted Setup did not expose exactly one interrupted initial-install operation for read-only recovery"
INSTALL_OPERATION_ID="${INTERRUPTED_INSTALL_IDS[0]}"
post_expect 200 /api/inspect-initial-install "$(jq -cn --arg id "$INSTALL_OPERATION_ID" '{operation_id:$id}')" 120
jq -e '.status=="inspection_complete" and .disposition=="installed" and .deployment_identity.profile=="single-node-sqlite"' "$RESPONSE" >/dev/null ||
  fail "read-only initial-install inspection did not restore the verified single-node installation"
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed after installed-state recovery"
jq -e --arg id "$INSTALL_OPERATION_ID" '.installed==true and any(.operations[]; .id==$id and .status=="installed" and .requires_inspection==false)' "$RESPONSE" >/dev/null ||
  fail "Setup did not restore the existing installed operation after successful read-only inspection"
echo "[setup-ci] PASS: restarted Setup restored the existing installation only after exact-target, manifest, active-service, HTTPS and SQLite read-only verification."

get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .audit_recovery_required==true and (.audit_recovery_operation_id | test("^[[:xdigit:]]{32}$"))' "$RESPONSE" >/dev/null ||
  fail "restarted Setup did not detect the already-written CRL #1 with its original pending audit journal entry"
RECOVERY_OPERATION_ID="$(jq -er '.audit_recovery_operation_id' "$RESPONSE")"
MASTER_PENDING_OPERATION_ID="$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")"
[[ "$MASTER_PENDING_OPERATION_ID" == "$RECOVERY_OPERATION_ID" ]] || fail "restarted Setup operation differs from the exact Master pending operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase='started';")" == "1" ]] ||
  fail "pre-restart Master start receipt was missing or duplicated"
post_expect 200 /api/pki/ensure-crl '{}' 120
jq -e '.status=="reconciled" and .changed==false and .number=="1" and .revoked_count==0 and .central_audit=="recorded"' "$RESPONSE" >/dev/null ||
  fail "same-operation direct reconciliation of the already-written initial CRL after Setup restart did not complete successfully"
get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .refresh_available==false and .audit_recovery_required==false' "$RESPONSE" >/dev/null ||
  fail "initial CRL proof flow did not leave a verified current CRL and completed journal"
[[ "$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")" == "$RECOVERY_OPERATION_ID" ]] ||
  fail "Setup process restart created or completed a different Master operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase IN ('started','reconciled');")" == "2" ]] ||
  fail "same-operation restart recovery did not retain exactly one start/reconciled receipt pair"
jq -e --arg id "$RECOVERY_OPERATION_ID" '.records | any(.[]; .operation_id == $id and .state == "completed" and .result_event.phase == "reconciled" and .result_event.outcome == "success" and .result_event.result_crl_number == "1")' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" >/dev/null ||
  fail "Setup did not durably complete the same-operation direct reconciliation event"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.reauthorized';")" == "1" ]] ||
  fail "Setup process restart did not obtain exactly one freshly reauthorized Master capability"
POST_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$POST_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$POST_RESTART_PROOF_DIGEST" != "$PRE_RESTART_PROOF_DIGEST" ]] ||
  fail "Setup process restart did not replace the old root-helper proof with a fresh same-binding proof"
BOOTSTRAP_RECEIPTS="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE action='crl.initialization' AND prior_crl_number='0';")"
[[ "$BOOTSTRAP_RECEIPTS" == "2" ]] || fail "initial CRL proof flow did not record exactly one central start/reconciled receipt pair"
BOOTSTRAP_COMPLETED="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
[[ "$BOOTSTRAP_COMPLETED" == "1" ]] || fail "initial CRL proof flow did not complete its one-operation capability"
PROOF_DIR=/run/euryphos-setup-bootstrap
[[ -d "$PROOF_DIR" && ! -L "$PROOF_DIR" ]] || fail "privileged one-time proof directory was not retained as a real directory"
PROOF_GROUP="$(getent group euryphos | cut -d: -f3)"
PROOF_DIR_META="$(stat -c '%u:%g:%a' "$PROOF_DIR")"
[[ "$PROOF_DIR_META" == "0:$PROOF_GROUP:710" ]] || fail "privileged proof directory ownership/mode is unsafe: $PROOF_DIR_META"
shopt -s nullglob
PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PROOF_FILES[@]}" == 1 )) || fail "expected exactly one short-lived root-helper proof record after transactional Master redemption"
PROOF_FILE="${PROOF_FILES[0]}"
[[ -f "$PROOF_FILE" && ! -L "$PROOF_FILE" ]] || fail "retained initial Setup proof is not a regular non-symlink file"
PROOF_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$PROOF_FILE")"
[[ "$PROOF_FILE_META" == "regular file:0:$PROOF_GROUP:640:1" ]] || fail "retained proof ownership/mode/link count is unsafe: $PROOF_FILE_META"
CAPABILITY_BINDING="$(sqlite3 -readonly "$DB" "SELECT operation_id || '|' || target_host || '|' || host_key_fingerprint || '|' || token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
IFS='|' read -r PROOF_OPERATION PROOF_TARGET PROOF_FINGERPRINT PROOF_DIGEST <<<"$CAPABILITY_BINDING"
[[ -n "$PROOF_OPERATION" && "$PROOF_TARGET" == "$BIND_IP" && "$PROOF_FINGERPRINT" == "$HOST_FP" && "$PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] ||
  fail "completed capability is not bound to the exact verified SSH target and host key"
jq -e --arg operation "$PROOF_OPERATION" --arg target "$PROOF_TARGET" --arg fingerprint "$PROOF_FINGERPRINT" --arg digest "$PROOF_DIGEST" '
  .version == 1 and .operation_id == $operation and .target_host == $target and
  .host_key_fingerprint == $fingerprint and .token_sha256 == $digest and
  (.token_sha256 | test("^[[:xdigit:]]{64}$")) and
  (.expires_at | type == "string" and length > 0)
' "$PROOF_FILE" >/dev/null || fail "retained proof is not digest-only or does not match the completed deployment capability"
PROOF_EXPIRES="$(jq -r '.expires_at' "$PROOF_FILE")"
PROOF_EXPIRES_EPOCH="$(date -u -d "$PROOF_EXPIRES" +%s 2>/dev/null)" || fail "retained proof expiry is malformed"
NOW_EPOCH="$(date -u +%s)"
(( PROOF_EXPIRES_EPOCH > NOW_EPOCH && PROOF_EXPIRES_EPOCH <= NOW_EPOCH + 120 )) ||
  fail "retained root-helper proof is not within its bounded two-minute lifetime"
echo "[setup-ci] PASS: privileged SSH-scoped proof redemption, central audit, root-only proof storage, exact target/fingerprint binding and two-minute expiry."

ID_REQUEST="$(jq -cn --argjson id "$IDENTITY" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses}')"
post_expect 200 /api/pki/configure-nats "$ID_REQUEST"
jq -e '.ready==true and .config_path=="/etc/euryphos/nats/nats.conf" and .listen=="127.0.0.1:4222" and .service_started==false and .authentication=="mutual_tls_uri_san_mapping" and .websocket_authentication=="mutual_tls_uri_san_mapping"' "$RESPONSE" >/dev/null || fail "Setup NATS configuration receipt is invalid"

ADMIN_PASSWORD="$(openssl rand -hex 24)"
ADMIN="$(jq -cn --arg user setup-ci-admin --arg password "$ADMIN_PASSWORD" '{username:$user,password:$password}')"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "Setup created an administrator before NATS readiness"

WRONG="$(printf '%064d' 0)"
[[ "$WRONG" != "$NATS_FP" ]] || WRONG="$(printf '%064d' 1)"
WRONG_NATS="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"
post_expect 502 /api/pki/activate-nats "$WRONG_NATS"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "wrong NATS fingerprint mutated active state"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "wrong NATS fingerprint mutated enablement"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "wrong NATS fingerprint created a journal"

NATS_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$NATS_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"

# NATS unavailable: force service startup to fail; Setup must fail closed and
# its recovery route must confirm the old disabled/stopped state.
mkdir -p /etc/systemd/system/euryphos-nats.service.d
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStart=
ExecStart=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-nats "$NATS_REQUEST"
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '(.Recovered==true and .State=="disabled_stopped") or (.Recovered==false and .State=="no_pending_activation")' "$RESPONSE" >/dev/null || fail "Setup NATS recovery did not confirm a safe state"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS journal remains after explicit recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS did not return to inactive"

# Kill the remote PKI helper after it has durably written the activation journal
# and systemd has entered a deliberately delayed start. The journal must remain,
# unauthorized service restart must be blocked, and explicit recovery must
# restore the recorded disabled/stopped state.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$NATS_REQUEST" \
  -o "$WORK/nats-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-nats" >"$WORK/nats-interrupted-status" 2>"$WORK/nats-interrupted-curl.log" &
INTERRUPTED_NATS_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/nats/activation.pending ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "NATS helper did not persist its interruption journal"
NATS_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  NATS_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos-nats.service 2>/dev/null || true)"
  [[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "NATS systemd start did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_NATS_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-nats || true)"
[[ "$INTERRUPTED_NATS_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running NATS activation helper for interruption injection"
kill -KILL "$INTERRUPTED_NATS_HELPER_PID"
wait "$INTERRUPTED_NATS_CURL_PID" || true
[[ "$(cat "$WORK/nats-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed NATS helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "killed NATS helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created while NATS activation recovery was pending"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_NATS_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_NATS_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_NATS_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
if systemctl restart euryphos-nats.service >/dev/null 2>&1; then
  fail "NATS pending journal did not block an unapproved systemd restart after helper interruption"
fi
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '.Recovered==true and .Service=="euryphos-nats.service" and .State=="disabled_stopped"' "$RESPONSE" >/dev/null || fail "NATS helper-interruption recovery did not restore disabled/stopped state"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS interruption journal remains after recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS interruption recovery left the service active"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS interruption recovery left the service enabled"
echo "[setup-ci] PASS: killed NATS activation helper left a durable journal, blocked an unauthorized restart, and recovered to disabled/stopped."

# Deliberately lose the Setup HTTP response while the remote activation finishes.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-nats "$NATS_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "NATS response was not lost at the Setup client"
NATS_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == active && ! -e /etc/euryphos/nats/activation.pending ]]; then NATS_DONE=1; break; fi
  sleep 1
done
[[ "$NATS_DONE" == 1 ]] || fail "NATS activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/activate-nats "$NATS_REQUEST"
jq -e --arg fp "$NATS_FP" '.AlreadyActive==true and .Enabled==true and .Active==true and .ServerFingerprint==$fp and .Probe=="mTLS_authorized_publish_subscribe"' "$RESPONSE" >/dev/null || fail "Setup retry did not return a valid AlreadyActive receipt"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created before Master mTLS"

WRONG_MASTER_SERVER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$WRONG" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER_SERVER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master server fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master server fingerprint created a journal"
WRONG_MASTER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master fingerprint created a journal"
MASTER_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"

# Master failure + failed rollback must preserve the journal and block admin.
mkdir -p /etc/systemd/system/euryphos.service.d
cat >/etc/systemd/system/euryphos.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStartPre=
ExecStartPre=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-master-nats "$MASTER_REQUEST"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==true' "$RESPONSE" >/dev/null || fail "Master rollback failure did not retain its journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator created after failed Master activation"

# Restart the systemd unit with the pending journal after removing the injected
# fault. Its real ExecStartPre recovery hook must restore the prior safe state.
rm -f /etc/systemd/system/euryphos.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master systemd pre-start recovery failed"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "pre-start recovery did not restore disabled messaging"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Setup did not confirm the cleared Master journal"

# Kill the Master activation helper during a delayed service restart. The
# consumed one-use start permit plus durable journal must cause the next
# systemd pre-start recovery to restore the exact prior disabled environment.
cat >/etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$MASTER_REQUEST" \
  -o "$WORK/master-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-master-nats" >"$WORK/master-interrupted-status" 2>"$WORK/master-interrupted-curl.log" &
INTERRUPTED_MASTER_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/master-nats-activation.pending ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "Master helper did not persist its interruption journal"
MASTER_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  MASTER_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos.service 2>/dev/null || true)"
  [[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "Master systemd restart did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_MASTER_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-master-nats || true)"
[[ "$INTERRUPTED_MASTER_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running Master activation helper for interruption injection"
kill -KILL "$INTERRUPTED_MASTER_HELPER_PID"
wait "$INTERRUPTED_MASTER_CURL_PID" || true
[[ "$(cat "$WORK/master-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed Master helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "killed Master helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator was created while Master activation recovery was pending"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_MASTER_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_MASTER_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_MASTER_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master boot-style pre-start recovery failed after helper interruption"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "Master interruption recovery did not restore the exact previous disabled state"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "Master interruption recovery retained the enabled product flag"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Master interruption journal was not fully cleared"
echo "[setup-ci] PASS: killed Master activation helper left a durable journal and systemd pre-start recovery restored disabled messaging."

# Lose the successful Master activation response too. Reconcile by inspection,
# not replay: once enabled, a duplicate Master activation is intentionally denied.
cat >/etc/systemd/system/euryphos.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-master-nats "$MASTER_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "Master response was not lost at the Setup client"
MASTER_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == true &&
        "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active &&
        ! -e /etc/euryphos/master-nats-activation.pending ]]; then MASTER_DONE=1; break; fi
  sleep 1
done
[[ "$MASTER_DONE" == 1 ]] || fail "Master activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==true and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="nats-mtls"' "$RESPONSE" >/dev/null || fail "Setup inspection did not reconcile Master activation"

HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==true and .messaging=="nats-mtls"' <<<"$HEALTH" >/dev/null || fail "Master health is not Ready after activation"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-after.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 200 ]] || fail "Master readiness did not return HTTP 200"
jq -e '.ready==true and .messaging=="nats-mtls"' "$WORK/ready-after.json" >/dev/null || fail "Master readiness receipt is invalid"

echo "[setup-ci] Creating the first administrator through Setup after all readiness checks."
post_expect 200 /api/bootstrap-admin "$ADMIN" 60
jq -e '.status=="admin_created" and .username=="setup-ci-admin"' "$RESPONSE" >/dev/null || fail "Setup did not confirm first-admin creation"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed after bootstrap"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 1 ]] || fail "Setup did not create exactly one first administrator"
get_status
jq -e '.installed==true and .admin_created==true and .connected==true' "$RESPONSE" >/dev/null || fail "final Setup status is incomplete"

echo "[setup-ci] PASS: pinned Setup planned, approved and installed Master + SQLite + staged NATS over verified OpenSSH 10.6p1."
echo "[setup-ci] PASS: source pin, installer SHA-256, deployment manifest and Master health/readiness were verified."
echo "[setup-ci] PASS: Setup rejected wrong fingerprints, recovered failed NATS activation and reconciled a lost NATS response."
echo "[setup-ci] PASS: Setup retained a Master journal after rollback failure, exercised pre-start recovery and reconciled a lost Master response."
echo "[setup-ci] PASS: killed NATS and Master activation helpers left durable journals and exercised fail-closed/systemd pre-start recovery."
echo "[setup-ci] PASS: Setup created exactly one first administrator after NATS and Master mTLS readiness."
echo "[setup-ci] LIMIT: systemd pre-start restart recovery is exercised in a privileged Debian 13 container; a real VM/bare-metal reboot, SELinux-Enforcing host, owner-workstation trust and SSH loss during install remain unqualified."
 /var/tmp/euryphos-setup.log && break
  kill -0 "$SETUP_PID" >/dev/null 2>&1 || fail "Setup exited on startup"
  sleep 1
done
read_setup_startup /var/tmp/euryphos-setup.log "$WORK/setup-root.pem" "$WORK/setup-trust-helper.html"
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup.html" || fail "Setup served its session token in the HTML page"

api() {
  local method="$1" path="$2" body="${3:-}" limit="${4:-60}" code="" rc=0
  if [[ "$method" == GET ]]; then
    if code="$(curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  else
    if code="$(printf '%s' "$body" | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  fi
  if (( rc == 28 )); then CODE=000; return 0; fi
  (( rc == 0 )) || fail "Setup API transport failed at $path (curl=$rc)"
  CODE="$code"
}
post_expect() {
  local expected="$1" path="$2" body="$3" limit="${4:-60}"
  api POST "$path" "$body" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_expect() {
  local expected="$1" path="$2" limit="${3:-60}"
  api GET "$path" "" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_status() { api GET /api/status; }

# Establish SSH, display the host fingerprint, explicitly approve it, then keep
# the authenticated session. This uses Setup's real host-key callback/storage.
CONNECT="$(jq -cn --arg host "$BIND_IP" --argjson port "$PORT" --arg user "$SSH_USER" \
  --arg key "$WORK/user_key" '{host:$host,port:$port,username:$user,auth_method:"private_key",private_key_path:$key}')"
post_expect 202 /api/connect "$CONNECT"
PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$PRESENTED_FP" == "$HOST_FP" ]] || fail "Setup presented a different SSH host fingerprint"
post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$PRESENTED_FP" '{fingerprint:$fingerprint}')"
get_status
[[ "$CODE" == 200 ]] || fail "Setup status failed after host-key approval"
jq -e '.connected == true and .target.connected == true and .target.distribution == "debian" and .target.version == "13" and .target.package_manager == "apt" and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_method == "publickey"' "$RESPONSE" >/dev/null || fail "Setup did not retain the verified Debian 13 SSH target with the required hybrid/composite algorithms"

# The Setup binary and the downloaded installer must be from the same immutable
# commit. Compare the plan hash with an independent download before approval.
PLAN_REQUEST="$(jq -cn --arg listen "${BIND_IP}:18443" '{profile:"basic",management_https_listen:$listen}')"
jq -e --arg listen "${BIND_IP}:18443" '.profile == "basic" and .management_https_listen == $listen' <<<"$PLAN_REQUEST" >/dev/null || fail "Setup plan request JSON did not preserve the configured management listener"
post_expect 200 /api/plan "$PLAN_REQUEST" 180
PLAN_ID="$(jq -er '.plan.id' "$RESPONSE")"
PLAN_DIGEST="$(jq -er '.plan.digest' "$RESPONSE")"
PLAN_SHA="$(jq -er '.plan.source_commit' "$RESPONSE")"
INSTALLER_SHA="$(jq -er '.plan.installer_sha256' "$RESPONSE")"
[[ "$PLAN_SHA" == "$SOURCE_SHA" ]] || fail "Setup and installer source pins differ"
[[ "$PLAN_ID" =~ ^[[:xdigit:]]{32}$ && "$PLAN_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$INSTALLER_SHA" =~ ^[[:xdigit:]]{64}$ ]] || fail "malformed Setup plan identity/digest"
curl --fail --show-error --location --retry 3 \
  "https://raw.githubusercontent.com/gitarman94/Euryphos/$SOURCE_SHA/scripts/install.sh" -o "$WORK/installer.sh"
INDEPENDENT_SHA="$(sha256sum "$WORK/installer.sh" | awk '{print $1}')"
[[ "${INDEPENDENT_SHA,,}" == "${INSTALLER_SHA,,}" ]] || fail "plan installer SHA-256 differs from the pinned artifact"

echo "[setup-ci] Approving plan $PLAN_ID and starting the remote install."

post_expect 202 /api/install "$(jq -cn --arg id "$PLAN_ID" --arg digest "$PLAN_DIGEST" '{plan_id:$id,digest:$digest}')"

if [[ "$FAULT_INJECTION" == "ssh-loss" ]]; then
  echo "[setup-ci] Waiting for the remote installer command and its authenticated SSH session."
  INSTALLER_PID=""
  SESSION_PID=""
  for _ in $(seq 1 600); do
    INSTALLER_PID="$(find_setup_installer_pid || true)"
    if [[ -n "$INSTALLER_PID" ]]; then
      SESSION_PID="$(find_setup_ssh_session_pid || true)"
      [[ -n "$SESSION_PID" ]] && break
    fi
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed during SSH-loss injection"
    if jq -e '.installing == false' "$RESPONSE" >/dev/null; then
      fail "the first-install command completed before the SSH-loss injection point was reached"
    fi
    sleep 0.1
  done
  [[ "$INSTALLER_PID" =~ ^[0-9]+$ && "$SESSION_PID" =~ ^[0-9]+$ ]] || fail "could not identify the live installer process and its OpenSSH session worker"
  echo "[setup-ci] Resetting only the Setup-to-OpenSSH TCP connection (port=$PORT) while installer pid=$INSTALLER_PID is running."
  command -v ss >/dev/null 2>&1 || fail "iproute2 ss is required for precise SSH transport fault injection"
  ss -K dst "$BIND_IP" dport = "$PORT" >"$WORK/ss-kill.log" 2>&1 || fail "could not reset the Setup-to-OpenSSH TCP connection"
  RESET_CONFIRMED=0
  for _ in $(seq 1 50); do
    if ! ss -Htn state established dst "$BIND_IP" dport = "$PORT" | grep -q .; then
      RESET_CONFIRMED=1
      break
    fi
    sleep 0.1
  done
  [[ "$RESET_CONFIRMED" == 1 ]] || fail "the Setup-to-OpenSSH TCP connection remained established after the reset"
  STOPPED=0
  for _ in $(seq 1 300); do
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed after SSH transport loss"
    if jq -e --arg id "$PLAN_ID" '.installing == false and (.operations | any(.[]; .id == $id and .status == "needs_inspection" and .requires_inspection == true))' "$RESPONSE" >/dev/null; then
      STOPPED=1
      break
    fi
    sleep 1
  done
  [[ "$STOPPED" == 1 ]] || fail "Setup did not durably quarantine the interrupted install after SSH transport loss"
  jq -e '.target.connected == false' "$RESPONSE" >/dev/null || fail "Setup still reported the lost SSH target as connected"
  [[ "$(jq -er --arg id "$PLAN_ID" '.operations[] | select(.id == $id) | .steps[] | select(.name == "installer_execution") | .status' "$RESPONSE")" == "unknown" ]] || fail "interrupted installer step was not marked unknown"

  echo "[setup-ci] Reconnecting to the exact SSH endpoint and fingerprint."
  post_expect 200 /api/connect "$CONNECT"
  jq -e --arg fingerprint "$PRESENTED_FP" '.target.connected == true and .target.fingerprint == $fingerprint and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519"' "$RESPONSE" >/dev/null || fail "Setup reconnect did not preserve the verified target identity and PQC SSH algorithms"

  INSPECTION_REQUEST="$(jq -cn --arg id "$PLAN_ID" '{operation_id:$id}')"
  api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  if [[ "$CODE" == 502 ]] && jq -e '.error | contains("Setup bootstrap script process is still active")' "$RESPONSE" >/dev/null; then
    echo "[setup-ci] PASS: read-only recovery refused to inspect while the remote installer process remained active."
    INSTALLER_STOPPED=0
    for _ in $(seq 1 600); do
      if [[ -z "$(find_setup_installer_pid || true)" ]]; then INSTALLER_STOPPED=1; break; fi
      sleep 1
    done
    [[ "$INSTALLER_STOPPED" == 1 ]] || fail "remote installer process remained active after the bounded recovery wait"
    api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  fi
  [[ "$CODE" == 200 || "$CODE" == 409 ]] || fail "read-only interrupted-install inspection returned unexpected HTTP $CODE"
  DISPOSITION="$(jq -er '.disposition' "$RESPONSE")"
  case "$DISPOSITION" in
    clean|installed|partial) ;;
    *) fail "read-only inspection returned an unknown disposition: $DISPOSITION" ;;
  esac
  echo "[setup-ci] PASS: live SSH session loss during remote installation was detected; Setup durably blocked retry and reconnected only to the exact approved host key."
  case "$DISPOSITION" in
    clean)
      jq -e '.status == "inspection_complete" and .disposition == "clean"' "$RESPONSE" >/dev/null || fail "clean-target recovery receipt is invalid"
      ;;
    installed)
      jq -e '.status == "inspection_complete" and .disposition == "installed"' "$RESPONSE" >/dev/null || fail "installed-target recovery receipt is invalid"
      ;;
    partial)
      jq -e '.disposition == "partial"' "$RESPONSE" >/dev/null || fail "partial-target recovery receipt is invalid"
      echo "[setup-ci] PASS: partial installation remains quarantined for manual recovery; no automatic continuation was attempted."
      ;;
  esac
  echo "[setup-ci] PASS: Setup completed exact-host read-only recovery inspection with disposition=$DISPOSITION."
  echo "[setup-ci] LIMIT: this transport interruption runs in a privileged Debian 13 systemd container; native VM/bare-metal reboot and SELinux-Enforcing qualification remain separate gates."
  exit 0
fi

DONE=0
for _ in $(seq 1 900); do
  get_status
  [[ "$CODE" == 200 ]] || fail "Setup status polling failed"
  if jq -e '.installed == true and .installing == false' "$RESPONSE" >/dev/null; then DONE=1; break; fi
  if jq -e '.installing == false and (.last_error // "") != ""' "$RESPONSE" >/dev/null; then
    fail "Setup install failed: $(jq -r '.last_error' "$RESPONSE")"
  fi
  sleep 3
done
[[ "$DONE" == 1 ]] || fail "Setup install did not complete in 45 minutes"
jq -e '.operations | any(.[]; .status == "installed" and (any(.steps[]; .name == "installer_transfer" and .status == "succeeded")) and (any(.steps[]; .name == "installer_execution" and .status == "succeeded")) and (any(.steps[]; .name == "master_health_check" and .status == "succeeded")))' "$RESPONSE" >/dev/null || fail "Setup operation journal lacks verified transfer/execution/health receipts"
[[ "$(cat /opt/euryphos/current/VERSION)" == "main-${SOURCE_SHA:0:12}" ]] || fail "installed release source SHA differs from Setup pin"
[[ -s /var/lib/euryphos/deployment/manifest.json ]] || fail "deployment manifest is missing"
jq -e '.profile == "single-node-sqlite"' /var/lib/euryphos/deployment/manifest.json >/dev/null || fail "deployment is not single-node SQLite"
DEPLOYMENT_ID="$(jq -er '.deployment_id' /var/lib/euryphos/deployment/manifest.json)"
NODE_ID="$(jq -er '.master_node_id' /var/lib/euryphos/deployment/manifest.json)"
DB="$(awk -F= '$1=="EURYPHOS_DB_PATH" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
SERVER_NAME="$(awk -F= '$1=="EURYPHOS_HTTPS_SERVER_NAME" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_LISTEN="$(awk -F= '$1=="EURYPHOS_HTTPS_LISTEN" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_PORT="${HTTPS_LISTEN##*:}"
TRUST=/etc/euryphos/pki/services/master/tls.crt
[[ -s "$DB" && -s "$TRUST" ]] || fail "Master SQLite/trust material missing"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin exists before activation"
[[ "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active ]] || fail "Master service inactive after install"
[[ "$(systemctl is-enabled euryphos.service 2>/dev/null || true)" == enabled ]] || fail "Master service not enabled"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS not staged inactive"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS not staged disabled"
CONNECT_TO="$SERVER_NAME:$HTTPS_PORT:$BIND_IP:$HTTPS_PORT"
MASTER_URL="https://$SERVER_NAME:$HTTPS_PORT"
HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==false and .messaging=="disabled"' <<<"$HEALTH" >/dev/null || fail "Master liveness is not healthy-but-not-ready"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-before.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 503 ]] || fail "Master readiness was not denied before activation"

# Exercise the production Setup CA and internal-service issuance workflow. The
# offline root key is age-encrypted at the Setup workstation; the intermediate
# private key and all service private keys are generated and retained on target.
echo "[setup-ci] Creating the offline root and target-held intermediate through Setup."
ROOT_PASSPHRASE="$(openssl rand -hex 32)"
ROOT_REQUEST="$(jq -cn --arg pass "$ROOT_PASSPHRASE" '{passphrase:$pass,confirm_passphrase:$pass}')"
post_expect 200 /api/pki/create-offline-root "$ROOT_REQUEST" 120
ROOT_CERT="$(jq -er '.root_certificate_pem' "$RESPONSE")"
ROOT_KEY_AGE="$(jq -er '.encrypted_root_key_age_base64' "$RESPONSE")"
[[ "$ROOT_CERT" == *"-----BEGIN CERTIFICATE-----"* && "$ROOT_KEY_AGE" =~ ^[A-Za-z0-9+/]+=*$ ]] || fail "Setup did not return a public root certificate and encrypted root-key export"
unset ROOT_REQUEST

post_expect 200 /api/pki/create-intermediate-csr '{}' 120
INTERMEDIATE_CSR="$(jq -er '.csr_pem' "$RESPONSE")"
[[ "$INTERMEDIATE_CSR" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target did not generate an intermediate CSR"
SIGN_REQUEST="$(jq -cn --arg root "$ROOT_CERT" --arg encrypted "$ROOT_KEY_AGE" --arg csr "$INTERMEDIATE_CSR" --arg pass "$ROOT_PASSPHRASE" '{root_certificate_pem:$root,encrypted_root_key_age_base64:$encrypted,csr_pem:$csr,passphrase:$pass}')"
post_expect 200 /api/pki/sign-intermediate "$SIGN_REQUEST" 180
CA_CHAIN="$(jq -er '.ca_chain_pem' "$RESPONSE")"
[[ "$CA_CHAIN" == *"-----BEGIN CERTIFICATE-----"* ]] || fail "Setup did not return the signed intermediate/root chain"
unset ROOT_PASSPHRASE ROOT_KEY_AGE ROOT_CERT INTERMEDIATE_CSR SIGN_REQUEST

post_expect 200 /api/pki/install-intermediate "$(jq -cn --arg chain "$CA_CHAIN" '{ca_chain_pem:$chain}')" 120
INTERMEDIATE_INSTALL_RECEIPT="$WORK/intermediate-install-response.json"
cp -- "$RESPONSE" "$INTERMEDIATE_INSTALL_RECEIPT"
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "Setup did not confirm the signed initial CRL during intermediate installation"
INITIAL_CRL_SHA256="$(jq -er '.initial_crl_sha256' "$INTERMEDIATE_INSTALL_RECEIPT")"
unset CA_CHAIN

issue_service_certificate() {
  local identity_request="$1" csr issue_request fingerprint
  post_expect 200 /api/pki/create-service-csr "$identity_request" 120
  csr="$(jq -er '.csr_pem' "$RESPONSE")"
  [[ "$csr" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target returned a malformed service CSR"
  issue_request="$(jq -cn --argjson identity "$identity_request" --arg csr "$csr" '$identity + {csr_pem:$csr}')"
  post_expect 200 /api/pki/issue-service-certificate "$issue_request" 120
  fingerprint="$(jq -er '.fingerprint_sha256' "$RESPONSE")"
  [[ "$fingerprint" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup returned an invalid service-certificate fingerprint"
  printf '%s' "$fingerprint"
}

IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" --arg ip "$BIND_IP" \
  '{service:"nats",purpose:"internal_service_server",deployment_id:$deployment,node_id:$node,dns_names:["nats.euryphos.invalid"],ip_addresses:["127.0.0.1",$ip]}')"
MASTER_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"master",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
AUTH_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"nats-auth",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
NATS_FP="$(issue_service_certificate "$IDENTITY")"
MASTER_FP="$(issue_service_certificate "$MASTER_IDENTITY")"
AUTH_FP="$(issue_service_certificate "$AUTH_IDENTITY")"
[[ "$NATS_FP" =~ ^[[:xdigit:]]{64}$ && "$MASTER_FP" =~ ^[[:xdigit:]]{64}$ && "$AUTH_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup PKI issuance returned an invalid NATS, Master or auth-responder fingerprint"

# Initial CRL #1 is created as part of the verified Setup install-intermediate
# operation. Setup journals the operation locally before SSH mutation and
# verifies the returned issuer, freshness, empty revocation set and file hash.
# This bootstrap is available only on a journaled first install; existing-
# deployment refresh and revocation continue to require central Maintenance
# audit through POST /api/pki/ensure-crl.
# Read the saved intermediate-install receipt, not the shared RESPONSE file:
# subsequent service-certificate calls have overwritten that file.
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "saved Setup initial CRL receipt was lost or invalid"
get_expect 200 /api/pki/crl
jq -e --arg digest "$INITIAL_CRL_SHA256" '.status == "current" and .number == "1" and .revoked_count == 0 and .refresh_available == false and .sha256 == $digest' "$RESPONSE" >/dev/null || fail "Setup's remote PKI inventory did not confirm the exact initial CRL bytes"
echo "[setup-ci] PASS: Setup installed the intermediate and bootstrapped/inspected the signed initial CRL through its verified SSH workflow."

# Exercise the separate privileged CRL-bootstrap capability path against this
# disposable test target. The ordinary first-install path above creates CRL #1
# atomically with the intermediate; removing only that fixture file simulates
# an interrupted/missing initial-CRL state. The Setup API must then obtain a
# root-helper proof over its already verified SSH session, present it through
# pinned HTTPS, and record the narrowly scoped central audit start/result.
CRL_FILE=/etc/euryphos/pki/trust/intermediate.crl.pem
[[ -f "$CRL_FILE" && ! -L "$CRL_FILE" ]] || fail "disposable target initial CRL path is missing or not a regular file"
CRL_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$CRL_FILE")"
[[ "$CRL_FILE_META" == "regular file:0:0:644:1" ]] || fail "disposable target initial CRL ownership/mode/link count is unexpected: $CRL_FILE_META"
rm -- "$CRL_FILE"
get_expect 200 /api/pki/crl
jq -e '.status=="not_initialized" and .refresh_available==true and .audit_recovery_required==false' "$RESPONSE" >/dev/null || fail "Setup did not detect the intentionally missing CRL before bootstrap"

# Replace only the disposable target's PKI helper with a one-shot wrapper that
# lets the CRL mutation complete, then kills Setup before it can persist or
# submit the result receipt. Restart must reconcile the already-current CRL #1
# against the original operation and the existing Master start receipt.
[[ -x "$PKI_PATH" && ! -L "$PKI_PATH" ]] || fail "installed PKI helper path is not a regular executable"
cp -L -- "$PKI_PATH" "$PKI_REAL_HELPER"
chmod 0755 "$PKI_REAL_HELPER"
touch "$PKI_RESTART_SENTINEL"
cat >"$PKI_PATH" <<EOF
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "\${1:-}" == "ensure-crl" && -e "$PKI_RESTART_SENTINEL" ]]; then
  rm -f "$PKI_RESTART_SENTINEL"
  "$PKI_REAL_HELPER" "\$@"
  kill -KILL "$SETUP_PID" 2>/dev/null || true
  exit 75
fi
exec "$PKI_REAL_HELPER" "\$@"
EOF
chmod 0755 "$PKI_PATH"
PKI_WRAPPER_ACTIVE=1

if INTERRUPTED_HTTP_CODE="$(printf '{}' | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 120 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' \
  "$BASE/api/pki/ensure-crl" 2>"$WORK/setup-restart-curl.log")"; then
  INTERRUPTED_CURL_RC=0
else
  INTERRUPTED_CURL_RC=$?
fi
[[ "$INTERRUPTED_CURL_RC" != 0 || "$INTERRUPTED_HTTP_CODE" == "000" ]] ||
  fail "Setup returned an HTTP response instead of being terminated after CRL mutation and before its result receipt"
SETUP_PROCESS_STATE=""
for _ in $(seq 1 100); do
  if [[ ! -r "/proc/$SETUP_PID/stat" ]]; then
    SETUP_PROCESS_STATE="gone"
    break
  fi
  SETUP_PROCESS_STAT=""
  IFS= read -r SETUP_PROCESS_STAT <"/proc/$SETUP_PID/stat" || {
    SETUP_PROCESS_STATE="gone"
    break
  }
  SETUP_PROCESS_REST="${SETUP_PROCESS_STAT##*) }"
  SETUP_PROCESS_STATE="${SETUP_PROCESS_REST%% *}"
  [[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" ]] && break
  sleep 0.1
done
[[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" || "$SETUP_PROCESS_STATE" == "gone" ]] ||
  fail "Setup process did not terminate at the injected post-mutation/pre-result boundary (state=$SETUP_PROCESS_STATE)"
wait "$SETUP_PID" 2>/dev/null || true
SETUP_PID=""
[[ -s "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ]] ||
  fail "Setup did not durably persist the initial-CRL audit journal before process termination"
JOURNAL_META="$(stat -c '%u:%g:%a' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json")"
[[ "$JOURNAL_META" == "$(id -u):$(id -g):600" ]] || fail "Setup audit journal ownership/mode is unsafe: $JOURNAL_META"
shopt -s nullglob
PRE_RESTART_PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PRE_RESTART_PROOF_FILES[@]}" == 1 )) || fail "expected exactly one root-helper proof before process-restart recovery"
PRE_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$PRE_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] || fail "pre-restart root-helper proof digest is malformed"
! grep -Eq '"(token|bearer|proof_token)"' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ||
  fail "durable Setup audit journal contains bearer-token fields"

# Restore the real helper before relaunching Setup. The new process must load
# the same XDG journal, reconnect to the same exact SSH key, reauthorize the
# original operation with a fresh root-helper proof, and then finish CRL #1.
install -o root -g root -m 0755 "$PKI_REAL_HELPER" "$PKI_PATH"
PKI_WRAPPER_ACTIVE=0
rm -f "$PKI_RESTART_SENTINEL"
echo "[setup-ci] Restarting Setup after CRL #1 was written but before its result receipt was journaled."
rm -f /var/tmp/euryphos-setup-recovery.log
"$SETUP" -listen 127.0.0.1:17443 -no-browser >/var/tmp/euryphos-setup-recovery.log 2>&1 &
SETUP_PID=$!
for _ in $(seq 1 60); do
  grep -q 'Temporary public Setup root CA certificate file:' /var/tmp/euryphos-setup-recovery.log && break
  kill -0 "$SETUP_PID" >/dev/null 2>&1 || fail "restarted Setup exited on startup"
  sleep 1
done
CA="$(sed -n 's/^Temporary public Setup root CA certificate file: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
CA_FP="$(sed -n 's/^Temporary Setup root CA SHA-256 fingerprint: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
[[ -s "$CA" && "$CA_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "restarted Setup root CA path/fingerprint is missing"
ACTUAL_CA_FP="$(openssl x509 -in "$CA" -outform DER | sha256sum | awk '{print $1}')"
[[ "${ACTUAL_CA_FP,,}" == "${CA_FP,,}" ]] || fail "restarted Setup root CA fingerprint mismatch"
SETUP_URL="$(sed -n 's/^Open this complete HTTPS address from the browser workstation: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
TOKEN="${SETUP_URL##*#access=}"
[[ "$SETUP_URL" == "$BASE/#access=$TOKEN" && "$TOKEN" =~ ^[[:xdigit:]]{64}$ ]] || fail "restarted Setup did not publish its local URL and 256-bit session token"
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup-recovery.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup-recovery.html" || fail "restarted Setup served its session token in the HTML page"
api POST /api/connect "$CONNECT"
[[ "$CODE" == "200" || "$CODE" == "202" ]] || fail "restarted Setup SSH reconnect returned HTTP $CODE, expected verified-connected 200 or first-contact approval 202"
RECOVERY_PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$RECOVERY_PRESENTED_FP" == "$HOST_FP" ]] || fail "restarted Setup presented a different SSH host fingerprint"
if [[ "$CODE" == "202" ]]; then
  jq -e --arg fingerprint "$HOST_FP" '.status == "host_key_confirmation_required" and .target.fingerprint == $fingerprint and .target.needs_trust == true' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not present the exact untrusted host key for explicit approval"
  post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$RECOVERY_PRESENTED_FP" '{fingerprint:$fingerprint}')"
else
  jq -e --arg fingerprint "$HOST_FP" '.status == "connected" and .target.connected == true and .target.fingerprint == $fingerprint' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not reconnect to the previously approved exact SSH host key"
fi

# Setup deliberately marks every previously installed operation interrupted
# when the workstation process exits. Before continuing PKI or administrator
# bootstrap, exercise the same explicit read-only inspection action exposed in
# the Recent Setup operations UI. It must verify the exact original SSH target,
# protected manifest, installed release/service, HTTPS health and SQLite
# integrity before restoring a.installed and its operation ID in memory.
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed before installed-state recovery"
mapfile -t INTERRUPTED_INSTALL_IDS < <(jq -r '.operations[] | select(.kind=="initial_install" and .status=="interrupted" and .requires_inspection==true) | .id' "$RESPONSE")
(( "${#INTERRUPTED_INSTALL_IDS[@]}" == 1 )) ||
  fail "restarted Setup did not expose exactly one interrupted initial-install operation for read-only recovery"
INSTALL_OPERATION_ID="${INTERRUPTED_INSTALL_IDS[0]}"
post_expect 200 /api/inspect-initial-install "$(jq -cn --arg id "$INSTALL_OPERATION_ID" '{operation_id:$id}')" 120
jq -e '.status=="inspection_complete" and .disposition=="installed" and .deployment_identity.profile=="single-node-sqlite"' "$RESPONSE" >/dev/null ||
  fail "read-only initial-install inspection did not restore the verified single-node installation"
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed after installed-state recovery"
jq -e --arg id "$INSTALL_OPERATION_ID" '.installed==true and any(.operations[]; .id==$id and .status=="installed" and .requires_inspection==false)' "$RESPONSE" >/dev/null ||
  fail "Setup did not restore the existing installed operation after successful read-only inspection"
echo "[setup-ci] PASS: restarted Setup restored the existing installation only after exact-target, manifest, active-service, HTTPS and SQLite read-only verification."

get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .audit_recovery_required==true and (.audit_recovery_operation_id | test("^[[:xdigit:]]{32}$"))' "$RESPONSE" >/dev/null ||
  fail "restarted Setup did not detect the already-written CRL #1 with its original pending audit journal entry"
RECOVERY_OPERATION_ID="$(jq -er '.audit_recovery_operation_id' "$RESPONSE")"
MASTER_PENDING_OPERATION_ID="$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")"
[[ "$MASTER_PENDING_OPERATION_ID" == "$RECOVERY_OPERATION_ID" ]] || fail "restarted Setup operation differs from the exact Master pending operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase='started';")" == "1" ]] ||
  fail "pre-restart Master start receipt was missing or duplicated"
post_expect 200 /api/pki/ensure-crl '{}' 120
jq -e '.status=="reconciled" and .changed==false and .number=="1" and .revoked_count==0 and .central_audit=="recorded"' "$RESPONSE" >/dev/null ||
  fail "same-operation direct reconciliation of the already-written initial CRL after Setup restart did not complete successfully"
get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .refresh_available==false and .audit_recovery_required==false' "$RESPONSE" >/dev/null ||
  fail "initial CRL proof flow did not leave a verified current CRL and completed journal"
[[ "$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")" == "$RECOVERY_OPERATION_ID" ]] ||
  fail "Setup process restart created or completed a different Master operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase IN ('started','reconciled');")" == "2" ]] ||
  fail "same-operation restart recovery did not retain exactly one start/reconciled receipt pair"
jq -e --arg id "$RECOVERY_OPERATION_ID" '.records | any(.[]; .operation_id == $id and .state == "completed" and .result_event.phase == "reconciled" and .result_event.outcome == "success" and .result_event.result_crl_number == "1")' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" >/dev/null ||
  fail "Setup did not durably complete the same-operation direct reconciliation event"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.reauthorized';")" == "1" ]] ||
  fail "Setup process restart did not obtain exactly one freshly reauthorized Master capability"
POST_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$POST_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$POST_RESTART_PROOF_DIGEST" != "$PRE_RESTART_PROOF_DIGEST" ]] ||
  fail "Setup process restart did not replace the old root-helper proof with a fresh same-binding proof"
BOOTSTRAP_RECEIPTS="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE action='crl.initialization' AND prior_crl_number='0';")"
[[ "$BOOTSTRAP_RECEIPTS" == "2" ]] || fail "initial CRL proof flow did not record exactly one central start/reconciled receipt pair"
BOOTSTRAP_COMPLETED="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
[[ "$BOOTSTRAP_COMPLETED" == "1" ]] || fail "initial CRL proof flow did not complete its one-operation capability"
PROOF_DIR=/run/euryphos-setup-bootstrap
[[ -d "$PROOF_DIR" && ! -L "$PROOF_DIR" ]] || fail "privileged one-time proof directory was not retained as a real directory"
PROOF_GROUP="$(getent group euryphos | cut -d: -f3)"
PROOF_DIR_META="$(stat -c '%u:%g:%a' "$PROOF_DIR")"
[[ "$PROOF_DIR_META" == "0:$PROOF_GROUP:710" ]] || fail "privileged proof directory ownership/mode is unsafe: $PROOF_DIR_META"
shopt -s nullglob
PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PROOF_FILES[@]}" == 1 )) || fail "expected exactly one short-lived root-helper proof record after transactional Master redemption"
PROOF_FILE="${PROOF_FILES[0]}"
[[ -f "$PROOF_FILE" && ! -L "$PROOF_FILE" ]] || fail "retained initial Setup proof is not a regular non-symlink file"
PROOF_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$PROOF_FILE")"
[[ "$PROOF_FILE_META" == "regular file:0:$PROOF_GROUP:640:1" ]] || fail "retained proof ownership/mode/link count is unsafe: $PROOF_FILE_META"
CAPABILITY_BINDING="$(sqlite3 -readonly "$DB" "SELECT operation_id || '|' || target_host || '|' || host_key_fingerprint || '|' || token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
IFS='|' read -r PROOF_OPERATION PROOF_TARGET PROOF_FINGERPRINT PROOF_DIGEST <<<"$CAPABILITY_BINDING"
[[ -n "$PROOF_OPERATION" && "$PROOF_TARGET" == "$BIND_IP" && "$PROOF_FINGERPRINT" == "$HOST_FP" && "$PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] ||
  fail "completed capability is not bound to the exact verified SSH target and host key"
jq -e --arg operation "$PROOF_OPERATION" --arg target "$PROOF_TARGET" --arg fingerprint "$PROOF_FINGERPRINT" --arg digest "$PROOF_DIGEST" '
  .version == 1 and .operation_id == $operation and .target_host == $target and
  .host_key_fingerprint == $fingerprint and .token_sha256 == $digest and
  (.token_sha256 | test("^[[:xdigit:]]{64}$")) and
  (.expires_at | type == "string" and length > 0)
' "$PROOF_FILE" >/dev/null || fail "retained proof is not digest-only or does not match the completed deployment capability"
PROOF_EXPIRES="$(jq -r '.expires_at' "$PROOF_FILE")"
PROOF_EXPIRES_EPOCH="$(date -u -d "$PROOF_EXPIRES" +%s 2>/dev/null)" || fail "retained proof expiry is malformed"
NOW_EPOCH="$(date -u +%s)"
(( PROOF_EXPIRES_EPOCH > NOW_EPOCH && PROOF_EXPIRES_EPOCH <= NOW_EPOCH + 120 )) ||
  fail "retained root-helper proof is not within its bounded two-minute lifetime"
echo "[setup-ci] PASS: privileged SSH-scoped proof redemption, central audit, root-only proof storage, exact target/fingerprint binding and two-minute expiry."

ID_REQUEST="$(jq -cn --argjson id "$IDENTITY" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses}')"
post_expect 200 /api/pki/configure-nats "$ID_REQUEST"
jq -e '.ready==true and .config_path=="/etc/euryphos/nats/nats.conf" and .listen=="127.0.0.1:4222" and .service_started==false and .authentication=="mutual_tls_uri_san_mapping" and .websocket_authentication=="mutual_tls_uri_san_mapping"' "$RESPONSE" >/dev/null || fail "Setup NATS configuration receipt is invalid"

ADMIN_PASSWORD="$(openssl rand -hex 24)"
ADMIN="$(jq -cn --arg user setup-ci-admin --arg password "$ADMIN_PASSWORD" '{username:$user,password:$password}')"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "Setup created an administrator before NATS readiness"

WRONG="$(printf '%064d' 0)"
[[ "$WRONG" != "$NATS_FP" ]] || WRONG="$(printf '%064d' 1)"
WRONG_NATS="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"
post_expect 502 /api/pki/activate-nats "$WRONG_NATS"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "wrong NATS fingerprint mutated active state"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "wrong NATS fingerprint mutated enablement"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "wrong NATS fingerprint created a journal"

NATS_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$NATS_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"

# NATS unavailable: force service startup to fail; Setup must fail closed and
# its recovery route must confirm the old disabled/stopped state.
mkdir -p /etc/systemd/system/euryphos-nats.service.d
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStart=
ExecStart=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-nats "$NATS_REQUEST"
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '(.Recovered==true and .State=="disabled_stopped") or (.Recovered==false and .State=="no_pending_activation")' "$RESPONSE" >/dev/null || fail "Setup NATS recovery did not confirm a safe state"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS journal remains after explicit recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS did not return to inactive"

# Kill the remote PKI helper after it has durably written the activation journal
# and systemd has entered a deliberately delayed start. The journal must remain,
# unauthorized service restart must be blocked, and explicit recovery must
# restore the recorded disabled/stopped state.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$NATS_REQUEST" \
  -o "$WORK/nats-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-nats" >"$WORK/nats-interrupted-status" 2>"$WORK/nats-interrupted-curl.log" &
INTERRUPTED_NATS_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/nats/activation.pending ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "NATS helper did not persist its interruption journal"
NATS_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  NATS_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos-nats.service 2>/dev/null || true)"
  [[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "NATS systemd start did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_NATS_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-nats || true)"
[[ "$INTERRUPTED_NATS_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running NATS activation helper for interruption injection"
kill -KILL "$INTERRUPTED_NATS_HELPER_PID"
wait "$INTERRUPTED_NATS_CURL_PID" || true
[[ "$(cat "$WORK/nats-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed NATS helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "killed NATS helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created while NATS activation recovery was pending"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_NATS_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_NATS_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_NATS_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
if systemctl restart euryphos-nats.service >/dev/null 2>&1; then
  fail "NATS pending journal did not block an unapproved systemd restart after helper interruption"
fi
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '.Recovered==true and .Service=="euryphos-nats.service" and .State=="disabled_stopped"' "$RESPONSE" >/dev/null || fail "NATS helper-interruption recovery did not restore disabled/stopped state"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS interruption journal remains after recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS interruption recovery left the service active"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS interruption recovery left the service enabled"
echo "[setup-ci] PASS: killed NATS activation helper left a durable journal, blocked an unauthorized restart, and recovered to disabled/stopped."

# Deliberately lose the Setup HTTP response while the remote activation finishes.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-nats "$NATS_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "NATS response was not lost at the Setup client"
NATS_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == active && ! -e /etc/euryphos/nats/activation.pending ]]; then NATS_DONE=1; break; fi
  sleep 1
done
[[ "$NATS_DONE" == 1 ]] || fail "NATS activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/activate-nats "$NATS_REQUEST"
jq -e --arg fp "$NATS_FP" '.AlreadyActive==true and .Enabled==true and .Active==true and .ServerFingerprint==$fp and .Probe=="mTLS_authorized_publish_subscribe"' "$RESPONSE" >/dev/null || fail "Setup retry did not return a valid AlreadyActive receipt"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created before Master mTLS"

WRONG_MASTER_SERVER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$WRONG" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER_SERVER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master server fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master server fingerprint created a journal"
WRONG_MASTER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master fingerprint created a journal"
MASTER_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"

# Master failure + failed rollback must preserve the journal and block admin.
mkdir -p /etc/systemd/system/euryphos.service.d
cat >/etc/systemd/system/euryphos.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStartPre=
ExecStartPre=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-master-nats "$MASTER_REQUEST"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==true' "$RESPONSE" >/dev/null || fail "Master rollback failure did not retain its journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator created after failed Master activation"

# Restart the systemd unit with the pending journal after removing the injected
# fault. Its real ExecStartPre recovery hook must restore the prior safe state.
rm -f /etc/systemd/system/euryphos.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master systemd pre-start recovery failed"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "pre-start recovery did not restore disabled messaging"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Setup did not confirm the cleared Master journal"

# Kill the Master activation helper during a delayed service restart. The
# consumed one-use start permit plus durable journal must cause the next
# systemd pre-start recovery to restore the exact prior disabled environment.
cat >/etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$MASTER_REQUEST" \
  -o "$WORK/master-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-master-nats" >"$WORK/master-interrupted-status" 2>"$WORK/master-interrupted-curl.log" &
INTERRUPTED_MASTER_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/master-nats-activation.pending ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "Master helper did not persist its interruption journal"
MASTER_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  MASTER_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos.service 2>/dev/null || true)"
  [[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "Master systemd restart did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_MASTER_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-master-nats || true)"
[[ "$INTERRUPTED_MASTER_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running Master activation helper for interruption injection"
kill -KILL "$INTERRUPTED_MASTER_HELPER_PID"
wait "$INTERRUPTED_MASTER_CURL_PID" || true
[[ "$(cat "$WORK/master-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed Master helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "killed Master helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator was created while Master activation recovery was pending"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_MASTER_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_MASTER_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_MASTER_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master boot-style pre-start recovery failed after helper interruption"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "Master interruption recovery did not restore the exact previous disabled state"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "Master interruption recovery retained the enabled product flag"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Master interruption journal was not fully cleared"
echo "[setup-ci] PASS: killed Master activation helper left a durable journal and systemd pre-start recovery restored disabled messaging."

# Lose the successful Master activation response too. Reconcile by inspection,
# not replay: once enabled, a duplicate Master activation is intentionally denied.
cat >/etc/systemd/system/euryphos.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-master-nats "$MASTER_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "Master response was not lost at the Setup client"
MASTER_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == true &&
        "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active &&
        ! -e /etc/euryphos/master-nats-activation.pending ]]; then MASTER_DONE=1; break; fi
  sleep 1
done
[[ "$MASTER_DONE" == 1 ]] || fail "Master activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==true and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="nats-mtls"' "$RESPONSE" >/dev/null || fail "Setup inspection did not reconcile Master activation"

HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==true and .messaging=="nats-mtls"' <<<"$HEALTH" >/dev/null || fail "Master health is not Ready after activation"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-after.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 200 ]] || fail "Master readiness did not return HTTP 200"
jq -e '.ready==true and .messaging=="nats-mtls"' "$WORK/ready-after.json" >/dev/null || fail "Master readiness receipt is invalid"

echo "[setup-ci] Creating the first administrator through Setup after all readiness checks."
post_expect 200 /api/bootstrap-admin "$ADMIN" 60
jq -e '.status=="admin_created" and .username=="setup-ci-admin"' "$RESPONSE" >/dev/null || fail "Setup did not confirm first-admin creation"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed after bootstrap"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 1 ]] || fail "Setup did not create exactly one first administrator"
get_status
jq -e '.installed==true and .admin_created==true and .connected==true' "$RESPONSE" >/dev/null || fail "final Setup status is incomplete"

echo "[setup-ci] PASS: pinned Setup planned, approved and installed Master + SQLite + staged NATS over verified OpenSSH 10.6p1."
echo "[setup-ci] PASS: source pin, installer SHA-256, deployment manifest and Master health/readiness were verified."
echo "[setup-ci] PASS: Setup rejected wrong fingerprints, recovered failed NATS activation and reconciled a lost NATS response."
echo "[setup-ci] PASS: Setup retained a Master journal after rollback failure, exercised pre-start recovery and reconciled a lost Master response."
echo "[setup-ci] PASS: killed NATS and Master activation helpers left durable journals and exercised fail-closed/systemd pre-start recovery."
echo "[setup-ci] PASS: Setup created exactly one first administrator after NATS and Master mTLS readiness."
echo "[setup-ci] LIMIT: systemd pre-start restart recovery is exercised in a privileged Debian 13 container; a real VM/bare-metal reboot, SELinux-Enforcing host, owner-workstation trust and SSH loss during install remain unqualified."
 /var/tmp/euryphos-setup-recovery.log && break
  kill -0 "$SETUP_PID" >/dev/null 2>&1 || fail "restarted Setup exited on startup"
  sleep 1
done
read_setup_startup /var/tmp/euryphos-setup-recovery.log "$WORK/setup-recovery-root.pem" "$WORK/setup-recovery-trust-helper.html"
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup-recovery.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup-recovery.html" || fail "restarted Setup served its session token in the HTML page"
api POST /api/connect "$CONNECT"
[[ "$CODE" == "200" || "$CODE" == "202" ]] || fail "restarted Setup SSH reconnect returned HTTP $CODE, expected verified-connected 200 or first-contact approval 202"
RECOVERY_PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$RECOVERY_PRESENTED_FP" == "$HOST_FP" ]] || fail "restarted Setup presented a different SSH host fingerprint"
if [[ "$CODE" == "202" ]]; then
  jq -e --arg fingerprint "$HOST_FP" '.status == "host_key_confirmation_required" and .target.fingerprint == $fingerprint and .target.needs_trust == true' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not present the exact untrusted host key for explicit approval"
  post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$RECOVERY_PRESENTED_FP" '{fingerprint:$fingerprint}')"
else
  jq -e --arg fingerprint "$HOST_FP" '.status == "connected" and .target.connected == true and .target.fingerprint == $fingerprint' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not reconnect to the previously approved exact SSH host key"
fi

# Setup deliberately marks every previously installed operation interrupted
# when the workstation process exits. Before continuing PKI or administrator
# bootstrap, exercise the same explicit read-only inspection action exposed in
# the Recent Setup operations UI. It must verify the exact original SSH target,
# protected manifest, installed release/service, HTTPS health and SQLite
# integrity before restoring a.installed and its operation ID in memory.
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed before installed-state recovery"
mapfile -t INTERRUPTED_INSTALL_IDS < <(jq -r '.operations[] | select(.kind=="initial_install" and .status=="interrupted" and .requires_inspection==true) | .id' "$RESPONSE")
(( "${#INTERRUPTED_INSTALL_IDS[@]}" == 1 )) ||
  fail "restarted Setup did not expose exactly one interrupted initial-install operation for read-only recovery"
INSTALL_OPERATION_ID="${INTERRUPTED_INSTALL_IDS[0]}"
post_expect 200 /api/inspect-initial-install "$(jq -cn --arg id "$INSTALL_OPERATION_ID" '{operation_id:$id}')" 120
jq -e '.status=="inspection_complete" and .disposition=="installed" and .deployment_identity.profile=="single-node-sqlite"' "$RESPONSE" >/dev/null ||
  fail "read-only initial-install inspection did not restore the verified single-node installation"
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed after installed-state recovery"
jq -e --arg id "$INSTALL_OPERATION_ID" '.installed==true and any(.operations[]; .id==$id and .status=="installed" and .requires_inspection==false)' "$RESPONSE" >/dev/null ||
  fail "Setup did not restore the existing installed operation after successful read-only inspection"
echo "[setup-ci] PASS: restarted Setup restored the existing installation only after exact-target, manifest, active-service, HTTPS and SQLite read-only verification."

get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .audit_recovery_required==true and (.audit_recovery_operation_id | test("^[[:xdigit:]]{32}$"))' "$RESPONSE" >/dev/null ||
  fail "restarted Setup did not detect the already-written CRL #1 with its original pending audit journal entry"
RECOVERY_OPERATION_ID="$(jq -er '.audit_recovery_operation_id' "$RESPONSE")"
MASTER_PENDING_OPERATION_ID="$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")"
[[ "$MASTER_PENDING_OPERATION_ID" == "$RECOVERY_OPERATION_ID" ]] || fail "restarted Setup operation differs from the exact Master pending operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase='started';")" == "1" ]] ||
  fail "pre-restart Master start receipt was missing or duplicated"
post_expect 200 /api/pki/ensure-crl '{}' 120
jq -e '.status=="reconciled" and .changed==false and .number=="1" and .revoked_count==0 and .central_audit=="recorded"' "$RESPONSE" >/dev/null ||
  fail "same-operation direct reconciliation of the already-written initial CRL after Setup restart did not complete successfully"
get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .refresh_available==false and .audit_recovery_required==false' "$RESPONSE" >/dev/null ||
  fail "initial CRL proof flow did not leave a verified current CRL and completed journal"
[[ "$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")" == "$RECOVERY_OPERATION_ID" ]] ||
  fail "Setup process restart created or completed a different Master operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase IN ('started','reconciled');")" == "2" ]] ||
  fail "same-operation restart recovery did not retain exactly one start/reconciled receipt pair"
jq -e --arg id "$RECOVERY_OPERATION_ID" '.records | any(.[]; .operation_id == $id and .state == "completed" and .result_event.phase == "reconciled" and .result_event.outcome == "success" and .result_event.result_crl_number == "1")' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" >/dev/null ||
  fail "Setup did not durably complete the same-operation direct reconciliation event"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.reauthorized';")" == "1" ]] ||
  fail "Setup process restart did not obtain exactly one freshly reauthorized Master capability"
POST_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$POST_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$POST_RESTART_PROOF_DIGEST" != "$PRE_RESTART_PROOF_DIGEST" ]] ||
  fail "Setup process restart did not replace the old root-helper proof with a fresh same-binding proof"
BOOTSTRAP_RECEIPTS="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE action='crl.initialization' AND prior_crl_number='0';")"
[[ "$BOOTSTRAP_RECEIPTS" == "2" ]] || fail "initial CRL proof flow did not record exactly one central start/reconciled receipt pair"
BOOTSTRAP_COMPLETED="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
[[ "$BOOTSTRAP_COMPLETED" == "1" ]] || fail "initial CRL proof flow did not complete its one-operation capability"
PROOF_DIR=/run/euryphos-setup-bootstrap
[[ -d "$PROOF_DIR" && ! -L "$PROOF_DIR" ]] || fail "privileged one-time proof directory was not retained as a real directory"
PROOF_GROUP="$(getent group euryphos | cut -d: -f3)"
PROOF_DIR_META="$(stat -c '%u:%g:%a' "$PROOF_DIR")"
[[ "$PROOF_DIR_META" == "0:$PROOF_GROUP:710" ]] || fail "privileged proof directory ownership/mode is unsafe: $PROOF_DIR_META"
shopt -s nullglob
PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PROOF_FILES[@]}" == 1 )) || fail "expected exactly one short-lived root-helper proof record after transactional Master redemption"
PROOF_FILE="${PROOF_FILES[0]}"
[[ -f "$PROOF_FILE" && ! -L "$PROOF_FILE" ]] || fail "retained initial Setup proof is not a regular non-symlink file"
PROOF_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$PROOF_FILE")"
[[ "$PROOF_FILE_META" == "regular file:0:$PROOF_GROUP:640:1" ]] || fail "retained proof ownership/mode/link count is unsafe: $PROOF_FILE_META"
CAPABILITY_BINDING="$(sqlite3 -readonly "$DB" "SELECT operation_id || '|' || target_host || '|' || host_key_fingerprint || '|' || token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
IFS='|' read -r PROOF_OPERATION PROOF_TARGET PROOF_FINGERPRINT PROOF_DIGEST <<<"$CAPABILITY_BINDING"
[[ -n "$PROOF_OPERATION" && "$PROOF_TARGET" == "$BIND_IP" && "$PROOF_FINGERPRINT" == "$HOST_FP" && "$PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] ||
  fail "completed capability is not bound to the exact verified SSH target and host key"
jq -e --arg operation "$PROOF_OPERATION" --arg target "$PROOF_TARGET" --arg fingerprint "$PROOF_FINGERPRINT" --arg digest "$PROOF_DIGEST" '
  .version == 1 and .operation_id == $operation and .target_host == $target and
  .host_key_fingerprint == $fingerprint and .token_sha256 == $digest and
  (.token_sha256 | test("^[[:xdigit:]]{64}$")) and
  (.expires_at | type == "string" and length > 0)
' "$PROOF_FILE" >/dev/null || fail "retained proof is not digest-only or does not match the completed deployment capability"
PROOF_EXPIRES="$(jq -r '.expires_at' "$PROOF_FILE")"
PROOF_EXPIRES_EPOCH="$(date -u -d "$PROOF_EXPIRES" +%s 2>/dev/null)" || fail "retained proof expiry is malformed"
NOW_EPOCH="$(date -u +%s)"
(( PROOF_EXPIRES_EPOCH > NOW_EPOCH && PROOF_EXPIRES_EPOCH <= NOW_EPOCH + 120 )) ||
  fail "retained root-helper proof is not within its bounded two-minute lifetime"
echo "[setup-ci] PASS: privileged SSH-scoped proof redemption, central audit, root-only proof storage, exact target/fingerprint binding and two-minute expiry."

ID_REQUEST="$(jq -cn --argjson id "$IDENTITY" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses}')"
post_expect 200 /api/pki/configure-nats "$ID_REQUEST"
jq -e '.ready==true and .config_path=="/etc/euryphos/nats/nats.conf" and .listen=="127.0.0.1:4222" and .service_started==false and .authentication=="mutual_tls_uri_san_mapping" and .websocket_authentication=="mutual_tls_uri_san_mapping"' "$RESPONSE" >/dev/null || fail "Setup NATS configuration receipt is invalid"

ADMIN_PASSWORD="$(openssl rand -hex 24)"
ADMIN="$(jq -cn --arg user setup-ci-admin --arg password "$ADMIN_PASSWORD" '{username:$user,password:$password}')"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "Setup created an administrator before NATS readiness"

WRONG="$(printf '%064d' 0)"
[[ "$WRONG" != "$NATS_FP" ]] || WRONG="$(printf '%064d' 1)"
WRONG_NATS="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"
post_expect 502 /api/pki/activate-nats "$WRONG_NATS"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "wrong NATS fingerprint mutated active state"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "wrong NATS fingerprint mutated enablement"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "wrong NATS fingerprint created a journal"

NATS_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$NATS_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"

# NATS unavailable: force service startup to fail; Setup must fail closed and
# its recovery route must confirm the old disabled/stopped state.
mkdir -p /etc/systemd/system/euryphos-nats.service.d
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStart=
ExecStart=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-nats "$NATS_REQUEST"
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '(.Recovered==true and .State=="disabled_stopped") or (.Recovered==false and .State=="no_pending_activation")' "$RESPONSE" >/dev/null || fail "Setup NATS recovery did not confirm a safe state"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS journal remains after explicit recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS did not return to inactive"

# Kill the remote PKI helper after it has durably written the activation journal
# and systemd has entered a deliberately delayed start. The journal must remain,
# unauthorized service restart must be blocked, and explicit recovery must
# restore the recorded disabled/stopped state.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$NATS_REQUEST" \
  -o "$WORK/nats-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-nats" >"$WORK/nats-interrupted-status" 2>"$WORK/nats-interrupted-curl.log" &
INTERRUPTED_NATS_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/nats/activation.pending ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "NATS helper did not persist its interruption journal"
NATS_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  NATS_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos-nats.service 2>/dev/null || true)"
  [[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "NATS systemd start did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_NATS_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-nats || true)"
[[ "$INTERRUPTED_NATS_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running NATS activation helper for interruption injection"
kill -KILL "$INTERRUPTED_NATS_HELPER_PID"
wait "$INTERRUPTED_NATS_CURL_PID" || true
[[ "$(cat "$WORK/nats-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed NATS helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "killed NATS helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created while NATS activation recovery was pending"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_NATS_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_NATS_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_NATS_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
if systemctl restart euryphos-nats.service >/dev/null 2>&1; then
  fail "NATS pending journal did not block an unapproved systemd restart after helper interruption"
fi
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '.Recovered==true and .Service=="euryphos-nats.service" and .State=="disabled_stopped"' "$RESPONSE" >/dev/null || fail "NATS helper-interruption recovery did not restore disabled/stopped state"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS interruption journal remains after recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS interruption recovery left the service active"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS interruption recovery left the service enabled"
echo "[setup-ci] PASS: killed NATS activation helper left a durable journal, blocked an unauthorized restart, and recovered to disabled/stopped."

# Deliberately lose the Setup HTTP response while the remote activation finishes.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-nats "$NATS_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "NATS response was not lost at the Setup client"
NATS_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == active && ! -e /etc/euryphos/nats/activation.pending ]]; then NATS_DONE=1; break; fi
  sleep 1
done
[[ "$NATS_DONE" == 1 ]] || fail "NATS activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/activate-nats "$NATS_REQUEST"
jq -e --arg fp "$NATS_FP" '.AlreadyActive==true and .Enabled==true and .Active==true and .ServerFingerprint==$fp and .Probe=="mTLS_authorized_publish_subscribe"' "$RESPONSE" >/dev/null || fail "Setup retry did not return a valid AlreadyActive receipt"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created before Master mTLS"

WRONG_MASTER_SERVER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$WRONG" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER_SERVER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master server fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master server fingerprint created a journal"
WRONG_MASTER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master fingerprint created a journal"
MASTER_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"

# Master failure + failed rollback must preserve the journal and block admin.
mkdir -p /etc/systemd/system/euryphos.service.d
cat >/etc/systemd/system/euryphos.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStartPre=
ExecStartPre=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-master-nats "$MASTER_REQUEST"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==true' "$RESPONSE" >/dev/null || fail "Master rollback failure did not retain its journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator created after failed Master activation"

# Restart the systemd unit with the pending journal after removing the injected
# fault. Its real ExecStartPre recovery hook must restore the prior safe state.
rm -f /etc/systemd/system/euryphos.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master systemd pre-start recovery failed"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "pre-start recovery did not restore disabled messaging"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Setup did not confirm the cleared Master journal"

# Kill the Master activation helper during a delayed service restart. The
# consumed one-use start permit plus durable journal must cause the next
# systemd pre-start recovery to restore the exact prior disabled environment.
cat >/etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$MASTER_REQUEST" \
  -o "$WORK/master-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-master-nats" >"$WORK/master-interrupted-status" 2>"$WORK/master-interrupted-curl.log" &
INTERRUPTED_MASTER_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/master-nats-activation.pending ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "Master helper did not persist its interruption journal"
MASTER_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  MASTER_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos.service 2>/dev/null || true)"
  [[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "Master systemd restart did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_MASTER_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-master-nats || true)"
[[ "$INTERRUPTED_MASTER_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running Master activation helper for interruption injection"
kill -KILL "$INTERRUPTED_MASTER_HELPER_PID"
wait "$INTERRUPTED_MASTER_CURL_PID" || true
[[ "$(cat "$WORK/master-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed Master helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "killed Master helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator was created while Master activation recovery was pending"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_MASTER_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_MASTER_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_MASTER_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master boot-style pre-start recovery failed after helper interruption"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "Master interruption recovery did not restore the exact previous disabled state"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "Master interruption recovery retained the enabled product flag"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Master interruption journal was not fully cleared"
echo "[setup-ci] PASS: killed Master activation helper left a durable journal and systemd pre-start recovery restored disabled messaging."

# Lose the successful Master activation response too. Reconcile by inspection,
# not replay: once enabled, a duplicate Master activation is intentionally denied.
cat >/etc/systemd/system/euryphos.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-master-nats "$MASTER_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "Master response was not lost at the Setup client"
MASTER_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == true &&
        "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active &&
        ! -e /etc/euryphos/master-nats-activation.pending ]]; then MASTER_DONE=1; break; fi
  sleep 1
done
[[ "$MASTER_DONE" == 1 ]] || fail "Master activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==true and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="nats-mtls"' "$RESPONSE" >/dev/null || fail "Setup inspection did not reconcile Master activation"

HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==true and .messaging=="nats-mtls"' <<<"$HEALTH" >/dev/null || fail "Master health is not Ready after activation"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-after.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 200 ]] || fail "Master readiness did not return HTTP 200"
jq -e '.ready==true and .messaging=="nats-mtls"' "$WORK/ready-after.json" >/dev/null || fail "Master readiness receipt is invalid"

echo "[setup-ci] Creating the first administrator through Setup after all readiness checks."
post_expect 200 /api/bootstrap-admin "$ADMIN" 60
jq -e '.status=="admin_created" and .username=="setup-ci-admin"' "$RESPONSE" >/dev/null || fail "Setup did not confirm first-admin creation"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed after bootstrap"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 1 ]] || fail "Setup did not create exactly one first administrator"
get_status
jq -e '.installed==true and .admin_created==true and .connected==true' "$RESPONSE" >/dev/null || fail "final Setup status is incomplete"

echo "[setup-ci] PASS: pinned Setup planned, approved and installed Master + SQLite + staged NATS over verified OpenSSH 10.6p1."
echo "[setup-ci] PASS: source pin, installer SHA-256, deployment manifest and Master health/readiness were verified."
echo "[setup-ci] PASS: Setup rejected wrong fingerprints, recovered failed NATS activation and reconciled a lost NATS response."
echo "[setup-ci] PASS: Setup retained a Master journal after rollback failure, exercised pre-start recovery and reconciled a lost Master response."
echo "[setup-ci] PASS: killed NATS and Master activation helpers left durable journals and exercised fail-closed/systemd pre-start recovery."
echo "[setup-ci] PASS: Setup created exactly one first administrator after NATS and Master mTLS readiness."
echo "[setup-ci] LIMIT: systemd pre-start restart recovery is exercised in a privileged Debian 13 container; a real VM/bare-metal reboot, SELinux-Enforcing host, owner-workstation trust and SSH loss during install remain unqualified."
 /var/tmp/euryphos-setup.log && break
  kill -0 "$SETUP_PID" >/dev/null 2>&1 || fail "Setup exited on startup"
  sleep 1
done
read_setup_startup /var/tmp/euryphos-setup.log "$WORK/setup-root.pem" "$WORK/setup-trust-helper.html"
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup.html" || fail "Setup served its session token in the HTML page"

api() {
  local method="$1" path="$2" body="${3:-}" limit="${4:-60}" code="" rc=0
  if [[ "$method" == GET ]]; then
    if code="$(curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  else
    if code="$(printf '%s' "$body" | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
      --connect-timeout 3 --max-time "$limit" -H "X-Euryphos-Setup-Token: $TOKEN" \
      -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' "$BASE$path")"; then
      rc=0
    else
      rc=$?
    fi
  fi
  if (( rc == 28 )); then CODE=000; return 0; fi
  (( rc == 0 )) || fail "Setup API transport failed at $path (curl=$rc)"
  CODE="$code"
}
post_expect() {
  local expected="$1" path="$2" body="$3" limit="${4:-60}"
  api POST "$path" "$body" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_expect() {
  local expected="$1" path="$2" limit="${3:-60}"
  api GET "$path" "" "$limit"
  [[ "$CODE" == "$expected" ]] || fail "$path returned HTTP $CODE, expected $expected"
}
get_status() { api GET /api/status; }

# Establish SSH, display the host fingerprint, explicitly approve it, then keep
# the authenticated session. This uses Setup's real host-key callback/storage.
CONNECT="$(jq -cn --arg host "$BIND_IP" --argjson port "$PORT" --arg user "$SSH_USER" \
  --arg key "$WORK/user_key" '{host:$host,port:$port,username:$user,auth_method:"private_key",private_key_path:$key}')"
post_expect 202 /api/connect "$CONNECT"
PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$PRESENTED_FP" == "$HOST_FP" ]] || fail "Setup presented a different SSH host fingerprint"
post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$PRESENTED_FP" '{fingerprint:$fingerprint}')"
get_status
[[ "$CODE" == 200 ]] || fail "Setup status failed after host-key approval"
jq -e '.connected == true and .target.connected == true and .target.distribution == "debian" and .target.version == "13" and .target.package_manager == "apt" and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_method == "publickey"' "$RESPONSE" >/dev/null || fail "Setup did not retain the verified Debian 13 SSH target with the required hybrid/composite algorithms"

# The Setup binary and the downloaded installer must be from the same immutable
# commit. Compare the plan hash with an independent download before approval.
PLAN_REQUEST="$(jq -cn --arg listen "${BIND_IP}:18443" '{profile:"basic",management_https_listen:$listen}')"
jq -e --arg listen "${BIND_IP}:18443" '.profile == "basic" and .management_https_listen == $listen' <<<"$PLAN_REQUEST" >/dev/null || fail "Setup plan request JSON did not preserve the configured management listener"
post_expect 200 /api/plan "$PLAN_REQUEST" 180
PLAN_ID="$(jq -er '.plan.id' "$RESPONSE")"
PLAN_DIGEST="$(jq -er '.plan.digest' "$RESPONSE")"
PLAN_SHA="$(jq -er '.plan.source_commit' "$RESPONSE")"
INSTALLER_SHA="$(jq -er '.plan.installer_sha256' "$RESPONSE")"
[[ "$PLAN_SHA" == "$SOURCE_SHA" ]] || fail "Setup and installer source pins differ"
[[ "$PLAN_ID" =~ ^[[:xdigit:]]{32}$ && "$PLAN_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$INSTALLER_SHA" =~ ^[[:xdigit:]]{64}$ ]] || fail "malformed Setup plan identity/digest"
curl --fail --show-error --location --retry 3 \
  "https://raw.githubusercontent.com/gitarman94/Euryphos/$SOURCE_SHA/scripts/install.sh" -o "$WORK/installer.sh"
INDEPENDENT_SHA="$(sha256sum "$WORK/installer.sh" | awk '{print $1}')"
[[ "${INDEPENDENT_SHA,,}" == "${INSTALLER_SHA,,}" ]] || fail "plan installer SHA-256 differs from the pinned artifact"

echo "[setup-ci] Approving plan $PLAN_ID and starting the remote install."

post_expect 202 /api/install "$(jq -cn --arg id "$PLAN_ID" --arg digest "$PLAN_DIGEST" '{plan_id:$id,digest:$digest}')"

if [[ "$FAULT_INJECTION" == "ssh-loss" ]]; then
  echo "[setup-ci] Waiting for the remote installer command and its authenticated SSH session."
  INSTALLER_PID=""
  SESSION_PID=""
  for _ in $(seq 1 600); do
    INSTALLER_PID="$(find_setup_installer_pid || true)"
    if [[ -n "$INSTALLER_PID" ]]; then
      SESSION_PID="$(find_setup_ssh_session_pid || true)"
      [[ -n "$SESSION_PID" ]] && break
    fi
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed during SSH-loss injection"
    if jq -e '.installing == false' "$RESPONSE" >/dev/null; then
      fail "the first-install command completed before the SSH-loss injection point was reached"
    fi
    sleep 0.1
  done
  [[ "$INSTALLER_PID" =~ ^[0-9]+$ && "$SESSION_PID" =~ ^[0-9]+$ ]] || fail "could not identify the live installer process and its OpenSSH session worker"
  echo "[setup-ci] Resetting only the Setup-to-OpenSSH TCP connection (port=$PORT) while installer pid=$INSTALLER_PID is running."
  command -v ss >/dev/null 2>&1 || fail "iproute2 ss is required for precise SSH transport fault injection"
  ss -K dst "$BIND_IP" dport = "$PORT" >"$WORK/ss-kill.log" 2>&1 || fail "could not reset the Setup-to-OpenSSH TCP connection"
  RESET_CONFIRMED=0
  for _ in $(seq 1 50); do
    if ! ss -Htn state established dst "$BIND_IP" dport = "$PORT" | grep -q .; then
      RESET_CONFIRMED=1
      break
    fi
    sleep 0.1
  done
  [[ "$RESET_CONFIRMED" == 1 ]] || fail "the Setup-to-OpenSSH TCP connection remained established after the reset"
  STOPPED=0
  for _ in $(seq 1 300); do
    get_status
    [[ "$CODE" == 200 ]] || fail "Setup status polling failed after SSH transport loss"
    if jq -e --arg id "$PLAN_ID" '.installing == false and (.operations | any(.[]; .id == $id and .status == "needs_inspection" and .requires_inspection == true))' "$RESPONSE" >/dev/null; then
      STOPPED=1
      break
    fi
    sleep 1
  done
  [[ "$STOPPED" == 1 ]] || fail "Setup did not durably quarantine the interrupted install after SSH transport loss"
  jq -e '.target.connected == false' "$RESPONSE" >/dev/null || fail "Setup still reported the lost SSH target as connected"
  [[ "$(jq -er --arg id "$PLAN_ID" '.operations[] | select(.id == $id) | .steps[] | select(.name == "installer_execution") | .status' "$RESPONSE")" == "unknown" ]] || fail "interrupted installer step was not marked unknown"

  echo "[setup-ci] Reconnecting to the exact SSH endpoint and fingerprint."
  post_expect 200 /api/connect "$CONNECT"
  jq -e --arg fingerprint "$PRESENTED_FP" '.target.connected == true and .target.fingerprint == $fingerprint and .target.ssh_key_exchange == "mlkem768x25519-sha256" and .target.ssh_host_key_algorithm == "ssh-mldsa44-ed25519" and .target.ssh_user_auth_algorithm == "ssh-mldsa44-ed25519"' "$RESPONSE" >/dev/null || fail "Setup reconnect did not preserve the verified target identity and PQC SSH algorithms"

  INSPECTION_REQUEST="$(jq -cn --arg id "$PLAN_ID" '{operation_id:$id}')"
  api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  if [[ "$CODE" == 502 ]] && jq -e '.error | contains("Setup bootstrap script process is still active")' "$RESPONSE" >/dev/null; then
    echo "[setup-ci] PASS: read-only recovery refused to inspect while the remote installer process remained active."
    INSTALLER_STOPPED=0
    for _ in $(seq 1 600); do
      if [[ -z "$(find_setup_installer_pid || true)" ]]; then INSTALLER_STOPPED=1; break; fi
      sleep 1
    done
    [[ "$INSTALLER_STOPPED" == 1 ]] || fail "remote installer process remained active after the bounded recovery wait"
    api POST /api/inspect-initial-install "$INSPECTION_REQUEST" 180
  fi
  [[ "$CODE" == 200 || "$CODE" == 409 ]] || fail "read-only interrupted-install inspection returned unexpected HTTP $CODE"
  DISPOSITION="$(jq -er '.disposition' "$RESPONSE")"
  case "$DISPOSITION" in
    clean|installed|partial) ;;
    *) fail "read-only inspection returned an unknown disposition: $DISPOSITION" ;;
  esac
  echo "[setup-ci] PASS: live SSH session loss during remote installation was detected; Setup durably blocked retry and reconnected only to the exact approved host key."
  case "$DISPOSITION" in
    clean)
      jq -e '.status == "inspection_complete" and .disposition == "clean"' "$RESPONSE" >/dev/null || fail "clean-target recovery receipt is invalid"
      ;;
    installed)
      jq -e '.status == "inspection_complete" and .disposition == "installed"' "$RESPONSE" >/dev/null || fail "installed-target recovery receipt is invalid"
      ;;
    partial)
      jq -e '.disposition == "partial"' "$RESPONSE" >/dev/null || fail "partial-target recovery receipt is invalid"
      echo "[setup-ci] PASS: partial installation remains quarantined for manual recovery; no automatic continuation was attempted."
      ;;
  esac
  echo "[setup-ci] PASS: Setup completed exact-host read-only recovery inspection with disposition=$DISPOSITION."
  echo "[setup-ci] LIMIT: this transport interruption runs in a privileged Debian 13 systemd container; native VM/bare-metal reboot and SELinux-Enforcing qualification remain separate gates."
  exit 0
fi

DONE=0
for _ in $(seq 1 900); do
  get_status
  [[ "$CODE" == 200 ]] || fail "Setup status polling failed"
  if jq -e '.installed == true and .installing == false' "$RESPONSE" >/dev/null; then DONE=1; break; fi
  if jq -e '.installing == false and (.last_error // "") != ""' "$RESPONSE" >/dev/null; then
    fail "Setup install failed: $(jq -r '.last_error' "$RESPONSE")"
  fi
  sleep 3
done
[[ "$DONE" == 1 ]] || fail "Setup install did not complete in 45 minutes"
jq -e '.operations | any(.[]; .status == "installed" and (any(.steps[]; .name == "installer_transfer" and .status == "succeeded")) and (any(.steps[]; .name == "installer_execution" and .status == "succeeded")) and (any(.steps[]; .name == "master_health_check" and .status == "succeeded")))' "$RESPONSE" >/dev/null || fail "Setup operation journal lacks verified transfer/execution/health receipts"
[[ "$(cat /opt/euryphos/current/VERSION)" == "main-${SOURCE_SHA:0:12}" ]] || fail "installed release source SHA differs from Setup pin"
[[ -s /var/lib/euryphos/deployment/manifest.json ]] || fail "deployment manifest is missing"
jq -e '.profile == "single-node-sqlite"' /var/lib/euryphos/deployment/manifest.json >/dev/null || fail "deployment is not single-node SQLite"
DEPLOYMENT_ID="$(jq -er '.deployment_id' /var/lib/euryphos/deployment/manifest.json)"
NODE_ID="$(jq -er '.master_node_id' /var/lib/euryphos/deployment/manifest.json)"
DB="$(awk -F= '$1=="EURYPHOS_DB_PATH" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
SERVER_NAME="$(awk -F= '$1=="EURYPHOS_HTTPS_SERVER_NAME" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_LISTEN="$(awk -F= '$1=="EURYPHOS_HTTPS_LISTEN" {print substr($0,index($0,"=")+1)}' /etc/euryphos/euryphos.env)"
HTTPS_PORT="${HTTPS_LISTEN##*:}"
TRUST=/etc/euryphos/pki/services/master/tls.crt
[[ -s "$DB" && -s "$TRUST" ]] || fail "Master SQLite/trust material missing"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin exists before activation"
[[ "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active ]] || fail "Master service inactive after install"
[[ "$(systemctl is-enabled euryphos.service 2>/dev/null || true)" == enabled ]] || fail "Master service not enabled"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS not staged inactive"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS not staged disabled"
CONNECT_TO="$SERVER_NAME:$HTTPS_PORT:$BIND_IP:$HTTPS_PORT"
MASTER_URL="https://$SERVER_NAME:$HTTPS_PORT"
HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==false and .messaging=="disabled"' <<<"$HEALTH" >/dev/null || fail "Master liveness is not healthy-but-not-ready"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-before.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 503 ]] || fail "Master readiness was not denied before activation"

# Exercise the production Setup CA and internal-service issuance workflow. The
# offline root key is age-encrypted at the Setup workstation; the intermediate
# private key and all service private keys are generated and retained on target.
echo "[setup-ci] Creating the offline root and target-held intermediate through Setup."
ROOT_PASSPHRASE="$(openssl rand -hex 32)"
ROOT_REQUEST="$(jq -cn --arg pass "$ROOT_PASSPHRASE" '{passphrase:$pass,confirm_passphrase:$pass}')"
post_expect 200 /api/pki/create-offline-root "$ROOT_REQUEST" 120
ROOT_CERT="$(jq -er '.root_certificate_pem' "$RESPONSE")"
ROOT_KEY_AGE="$(jq -er '.encrypted_root_key_age_base64' "$RESPONSE")"
[[ "$ROOT_CERT" == *"-----BEGIN CERTIFICATE-----"* && "$ROOT_KEY_AGE" =~ ^[A-Za-z0-9+/]+=*$ ]] || fail "Setup did not return a public root certificate and encrypted root-key export"
unset ROOT_REQUEST

post_expect 200 /api/pki/create-intermediate-csr '{}' 120
INTERMEDIATE_CSR="$(jq -er '.csr_pem' "$RESPONSE")"
[[ "$INTERMEDIATE_CSR" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target did not generate an intermediate CSR"
SIGN_REQUEST="$(jq -cn --arg root "$ROOT_CERT" --arg encrypted "$ROOT_KEY_AGE" --arg csr "$INTERMEDIATE_CSR" --arg pass "$ROOT_PASSPHRASE" '{root_certificate_pem:$root,encrypted_root_key_age_base64:$encrypted,csr_pem:$csr,passphrase:$pass}')"
post_expect 200 /api/pki/sign-intermediate "$SIGN_REQUEST" 180
CA_CHAIN="$(jq -er '.ca_chain_pem' "$RESPONSE")"
[[ "$CA_CHAIN" == *"-----BEGIN CERTIFICATE-----"* ]] || fail "Setup did not return the signed intermediate/root chain"
unset ROOT_PASSPHRASE ROOT_KEY_AGE ROOT_CERT INTERMEDIATE_CSR SIGN_REQUEST

post_expect 200 /api/pki/install-intermediate "$(jq -cn --arg chain "$CA_CHAIN" '{ca_chain_pem:$chain}')" 120
INTERMEDIATE_INSTALL_RECEIPT="$WORK/intermediate-install-response.json"
cp -- "$RESPONSE" "$INTERMEDIATE_INSTALL_RECEIPT"
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "Setup did not confirm the signed initial CRL during intermediate installation"
INITIAL_CRL_SHA256="$(jq -er '.initial_crl_sha256' "$INTERMEDIATE_INSTALL_RECEIPT")"
unset CA_CHAIN

issue_service_certificate() {
  local identity_request="$1" csr issue_request fingerprint
  post_expect 200 /api/pki/create-service-csr "$identity_request" 120
  csr="$(jq -er '.csr_pem' "$RESPONSE")"
  [[ "$csr" == *"-----BEGIN CERTIFICATE REQUEST-----"* ]] || fail "target returned a malformed service CSR"
  issue_request="$(jq -cn --argjson identity "$identity_request" --arg csr "$csr" '$identity + {csr_pem:$csr}')"
  post_expect 200 /api/pki/issue-service-certificate "$issue_request" 120
  fingerprint="$(jq -er '.fingerprint_sha256' "$RESPONSE")"
  [[ "$fingerprint" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup returned an invalid service-certificate fingerprint"
  printf '%s' "$fingerprint"
}

IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" --arg ip "$BIND_IP" \
  '{service:"nats",purpose:"internal_service_server",deployment_id:$deployment,node_id:$node,dns_names:["nats.euryphos.invalid"],ip_addresses:["127.0.0.1",$ip]}')"
MASTER_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"master",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
AUTH_IDENTITY="$(jq -cn --arg deployment "$DEPLOYMENT_ID" --arg node "$NODE_ID" \
  '{service:"nats-auth",purpose:"internal_service_client",deployment_id:$deployment,node_id:$node,dns_names:[],ip_addresses:[]}')"
NATS_FP="$(issue_service_certificate "$IDENTITY")"
MASTER_FP="$(issue_service_certificate "$MASTER_IDENTITY")"
AUTH_FP="$(issue_service_certificate "$AUTH_IDENTITY")"
[[ "$NATS_FP" =~ ^[[:xdigit:]]{64}$ && "$MASTER_FP" =~ ^[[:xdigit:]]{64}$ && "$AUTH_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "Setup PKI issuance returned an invalid NATS, Master or auth-responder fingerprint"

# Initial CRL #1 is created as part of the verified Setup install-intermediate
# operation. Setup journals the operation locally before SSH mutation and
# verifies the returned issuer, freshness, empty revocation set and file hash.
# This bootstrap is available only on a journaled first install; existing-
# deployment refresh and revocation continue to require central Maintenance
# audit through POST /api/pki/ensure-crl.
# Read the saved intermediate-install receipt, not the shared RESPONSE file:
# subsequent service-certificate calls have overwritten that file.
jq -e '.installed == true and .initial_crl.number == "1" and .initial_crl.revoked_count == 0 and .initial_crl_created == true and (.initial_crl_sha256 | test("^[[:xdigit:]]{64}$"))' "$INTERMEDIATE_INSTALL_RECEIPT" >/dev/null || fail "saved Setup initial CRL receipt was lost or invalid"
get_expect 200 /api/pki/crl
jq -e --arg digest "$INITIAL_CRL_SHA256" '.status == "current" and .number == "1" and .revoked_count == 0 and .refresh_available == false and .sha256 == $digest' "$RESPONSE" >/dev/null || fail "Setup's remote PKI inventory did not confirm the exact initial CRL bytes"
echo "[setup-ci] PASS: Setup installed the intermediate and bootstrapped/inspected the signed initial CRL through its verified SSH workflow."

# Exercise the separate privileged CRL-bootstrap capability path against this
# disposable test target. The ordinary first-install path above creates CRL #1
# atomically with the intermediate; removing only that fixture file simulates
# an interrupted/missing initial-CRL state. The Setup API must then obtain a
# root-helper proof over its already verified SSH session, present it through
# pinned HTTPS, and record the narrowly scoped central audit start/result.
CRL_FILE=/etc/euryphos/pki/trust/intermediate.crl.pem
[[ -f "$CRL_FILE" && ! -L "$CRL_FILE" ]] || fail "disposable target initial CRL path is missing or not a regular file"
CRL_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$CRL_FILE")"
[[ "$CRL_FILE_META" == "regular file:0:0:644:1" ]] || fail "disposable target initial CRL ownership/mode/link count is unexpected: $CRL_FILE_META"
rm -- "$CRL_FILE"
get_expect 200 /api/pki/crl
jq -e '.status=="not_initialized" and .refresh_available==true and .audit_recovery_required==false' "$RESPONSE" >/dev/null || fail "Setup did not detect the intentionally missing CRL before bootstrap"

# Replace only the disposable target's PKI helper with a one-shot wrapper that
# lets the CRL mutation complete, then kills Setup before it can persist or
# submit the result receipt. Restart must reconcile the already-current CRL #1
# against the original operation and the existing Master start receipt.
[[ -x "$PKI_PATH" && ! -L "$PKI_PATH" ]] || fail "installed PKI helper path is not a regular executable"
cp -L -- "$PKI_PATH" "$PKI_REAL_HELPER"
chmod 0755 "$PKI_REAL_HELPER"
touch "$PKI_RESTART_SENTINEL"
cat >"$PKI_PATH" <<EOF
#!/usr/bin/env bash
set -Eeuo pipefail
if [[ "\${1:-}" == "ensure-crl" && -e "$PKI_RESTART_SENTINEL" ]]; then
  rm -f "$PKI_RESTART_SENTINEL"
  "$PKI_REAL_HELPER" "\$@"
  kill -KILL "$SETUP_PID" 2>/dev/null || true
  exit 75
fi
exec "$PKI_REAL_HELPER" "\$@"
EOF
chmod 0755 "$PKI_PATH"
PKI_WRAPPER_ACTIVE=1

if INTERRUPTED_HTTP_CODE="$(printf '{}' | curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 120 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary @- -o "$RESPONSE" -w '%{http_code}' \
  "$BASE/api/pki/ensure-crl" 2>"$WORK/setup-restart-curl.log")"; then
  INTERRUPTED_CURL_RC=0
else
  INTERRUPTED_CURL_RC=$?
fi
[[ "$INTERRUPTED_CURL_RC" != 0 || "$INTERRUPTED_HTTP_CODE" == "000" ]] ||
  fail "Setup returned an HTTP response instead of being terminated after CRL mutation and before its result receipt"
SETUP_PROCESS_STATE=""
for _ in $(seq 1 100); do
  if [[ ! -r "/proc/$SETUP_PID/stat" ]]; then
    SETUP_PROCESS_STATE="gone"
    break
  fi
  SETUP_PROCESS_STAT=""
  IFS= read -r SETUP_PROCESS_STAT <"/proc/$SETUP_PID/stat" || {
    SETUP_PROCESS_STATE="gone"
    break
  }
  SETUP_PROCESS_REST="${SETUP_PROCESS_STAT##*) }"
  SETUP_PROCESS_STATE="${SETUP_PROCESS_REST%% *}"
  [[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" ]] && break
  sleep 0.1
done
[[ "$SETUP_PROCESS_STATE" == "Z" || "$SETUP_PROCESS_STATE" == "X" || "$SETUP_PROCESS_STATE" == "gone" ]] ||
  fail "Setup process did not terminate at the injected post-mutation/pre-result boundary (state=$SETUP_PROCESS_STATE)"
wait "$SETUP_PID" 2>/dev/null || true
SETUP_PID=""
[[ -s "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ]] ||
  fail "Setup did not durably persist the initial-CRL audit journal before process termination"
JOURNAL_META="$(stat -c '%u:%g:%a' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json")"
[[ "$JOURNAL_META" == "$(id -u):$(id -g):600" ]] || fail "Setup audit journal ownership/mode is unsafe: $JOURNAL_META"
shopt -s nullglob
PRE_RESTART_PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PRE_RESTART_PROOF_FILES[@]}" == 1 )) || fail "expected exactly one root-helper proof before process-restart recovery"
PRE_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$PRE_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] || fail "pre-restart root-helper proof digest is malformed"
! grep -Eq '"(token|bearer|proof_token)"' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" ||
  fail "durable Setup audit journal contains bearer-token fields"

# Restore the real helper before relaunching Setup. The new process must load
# the same XDG journal, reconnect to the same exact SSH key, reauthorize the
# original operation with a fresh root-helper proof, and then finish CRL #1.
install -o root -g root -m 0755 "$PKI_REAL_HELPER" "$PKI_PATH"
PKI_WRAPPER_ACTIVE=0
rm -f "$PKI_RESTART_SENTINEL"
echo "[setup-ci] Restarting Setup after CRL #1 was written but before its result receipt was journaled."
rm -f /var/tmp/euryphos-setup-recovery.log
"$SETUP" -listen 127.0.0.1:17443 -no-browser >/var/tmp/euryphos-setup-recovery.log 2>&1 &
SETUP_PID=$!
for _ in $(seq 1 60); do
  grep -q 'Temporary public Setup root CA certificate file:' /var/tmp/euryphos-setup-recovery.log && break
  kill -0 "$SETUP_PID" >/dev/null 2>&1 || fail "restarted Setup exited on startup"
  sleep 1
done
CA="$(sed -n 's/^Temporary public Setup root CA certificate file: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
CA_FP="$(sed -n 's/^Temporary Setup root CA SHA-256 fingerprint: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
[[ -s "$CA" && "$CA_FP" =~ ^[[:xdigit:]]{64}$ ]] || fail "restarted Setup root CA path/fingerprint is missing"
ACTUAL_CA_FP="$(openssl x509 -in "$CA" -outform DER | sha256sum | awk '{print $1}')"
[[ "${ACTUAL_CA_FP,,}" == "${CA_FP,,}" ]] || fail "restarted Setup root CA fingerprint mismatch"
SETUP_URL="$(sed -n 's/^Open this complete HTTPS address from the browser workstation: //p' /var/tmp/euryphos-setup-recovery.log | tail -1)"
TOKEN="${SETUP_URL##*#access=}"
[[ "$SETUP_URL" == "$BASE/#access=$TOKEN" && "$TOKEN" =~ ^[[:xdigit:]]{64}$ ]] || fail "restarted Setup did not publish its local URL and 256-bit session token"
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --output "$WORK/setup-recovery.html" "$BASE/"
! grep -Fq "$TOKEN" "$WORK/setup-recovery.html" || fail "restarted Setup served its session token in the HTML page"
api POST /api/connect "$CONNECT"
[[ "$CODE" == "200" || "$CODE" == "202" ]] || fail "restarted Setup SSH reconnect returned HTTP $CODE, expected verified-connected 200 or first-contact approval 202"
RECOVERY_PRESENTED_FP="$(jq -er '.target.fingerprint' "$RESPONSE")"
[[ "$RECOVERY_PRESENTED_FP" == "$HOST_FP" ]] || fail "restarted Setup presented a different SSH host fingerprint"
if [[ "$CODE" == "202" ]]; then
  jq -e --arg fingerprint "$HOST_FP" '.status == "host_key_confirmation_required" and .target.fingerprint == $fingerprint and .target.needs_trust == true' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not present the exact untrusted host key for explicit approval"
  post_expect 200 /api/trust-host-key "$(jq -cn --arg fingerprint "$RECOVERY_PRESENTED_FP" '{fingerprint:$fingerprint}')"
else
  jq -e --arg fingerprint "$HOST_FP" '.status == "connected" and .target.connected == true and .target.fingerprint == $fingerprint' "$RESPONSE" >/dev/null ||
    fail "restarted Setup did not reconnect to the previously approved exact SSH host key"
fi

# Setup deliberately marks every previously installed operation interrupted
# when the workstation process exits. Before continuing PKI or administrator
# bootstrap, exercise the same explicit read-only inspection action exposed in
# the Recent Setup operations UI. It must verify the exact original SSH target,
# protected manifest, installed release/service, HTTPS health and SQLite
# integrity before restoring a.installed and its operation ID in memory.
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed before installed-state recovery"
mapfile -t INTERRUPTED_INSTALL_IDS < <(jq -r '.operations[] | select(.kind=="initial_install" and .status=="interrupted" and .requires_inspection==true) | .id' "$RESPONSE")
(( "${#INTERRUPTED_INSTALL_IDS[@]}" == 1 )) ||
  fail "restarted Setup did not expose exactly one interrupted initial-install operation for read-only recovery"
INSTALL_OPERATION_ID="${INTERRUPTED_INSTALL_IDS[0]}"
post_expect 200 /api/inspect-initial-install "$(jq -cn --arg id "$INSTALL_OPERATION_ID" '{operation_id:$id}')" 120
jq -e '.status=="inspection_complete" and .disposition=="installed" and .deployment_identity.profile=="single-node-sqlite"' "$RESPONSE" >/dev/null ||
  fail "read-only initial-install inspection did not restore the verified single-node installation"
get_status
[[ "$CODE" == "200" ]] || fail "Setup status failed after installed-state recovery"
jq -e --arg id "$INSTALL_OPERATION_ID" '.installed==true and any(.operations[]; .id==$id and .status=="installed" and .requires_inspection==false)' "$RESPONSE" >/dev/null ||
  fail "Setup did not restore the existing installed operation after successful read-only inspection"
echo "[setup-ci] PASS: restarted Setup restored the existing installation only after exact-target, manifest, active-service, HTTPS and SQLite read-only verification."

get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .audit_recovery_required==true and (.audit_recovery_operation_id | test("^[[:xdigit:]]{32}$"))' "$RESPONSE" >/dev/null ||
  fail "restarted Setup did not detect the already-written CRL #1 with its original pending audit journal entry"
RECOVERY_OPERATION_ID="$(jq -er '.audit_recovery_operation_id' "$RESPONSE")"
MASTER_PENDING_OPERATION_ID="$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")"
[[ "$MASTER_PENDING_OPERATION_ID" == "$RECOVERY_OPERATION_ID" ]] || fail "restarted Setup operation differs from the exact Master pending operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase='started';")" == "1" ]] ||
  fail "pre-restart Master start receipt was missing or duplicated"
post_expect 200 /api/pki/ensure-crl '{}' 120
jq -e '.status=="reconciled" and .changed==false and .number=="1" and .revoked_count==0 and .central_audit=="recorded"' "$RESPONSE" >/dev/null ||
  fail "same-operation direct reconciliation of the already-written initial CRL after Setup restart did not complete successfully"
get_expect 200 /api/pki/crl
jq -e '.status=="current" and .number=="1" and .revoked_count==0 and .refresh_available==false and .audit_recovery_required==false' "$RESPONSE" >/dev/null ||
  fail "initial CRL proof flow did not leave a verified current CRL and completed journal"
[[ "$(sqlite3 -readonly "$DB" "SELECT operation_id FROM setup_pki_bootstrap_crl_capabilities LIMIT 1;")" == "$RECOVERY_OPERATION_ID" ]] ||
  fail "Setup process restart created or completed a different Master operation"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id='$RECOVERY_OPERATION_ID' AND phase IN ('started','reconciled');")" == "2" ]] ||
  fail "same-operation restart recovery did not retain exactly one start/reconciled receipt pair"
jq -e --arg id "$RECOVERY_OPERATION_ID" '.records | any(.[]; .operation_id == $id and .state == "completed" and .result_event.phase == "reconciled" and .result_event.outcome == "success" and .result_event.result_crl_number == "1")' "$XDG_CONFIG_HOME/Euryphos/Setup/pki-initial-crl-audits.json" >/dev/null ||
  fail "Setup did not durably complete the same-operation direct reconciliation event"
[[ "$(sqlite3 -readonly "$DB" "SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.reauthorized';")" == "1" ]] ||
  fail "Setup process restart did not obtain exactly one freshly reauthorized Master capability"
POST_RESTART_PROOF_DIGEST="$(jq -er '.token_sha256' "${PRE_RESTART_PROOF_FILES[0]}")"
[[ "$POST_RESTART_PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ && "$POST_RESTART_PROOF_DIGEST" != "$PRE_RESTART_PROOF_DIGEST" ]] ||
  fail "Setup process restart did not replace the old root-helper proof with a fresh same-binding proof"
BOOTSTRAP_RECEIPTS="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_audit_receipts WHERE action='crl.initialization' AND prior_crl_number='0';")"
[[ "$BOOTSTRAP_RECEIPTS" == "2" ]] || fail "initial CRL proof flow did not record exactly one central start/reconciled receipt pair"
BOOTSTRAP_COMPLETED="$(sqlite3 -readonly "$DB" "SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
[[ "$BOOTSTRAP_COMPLETED" == "1" ]] || fail "initial CRL proof flow did not complete its one-operation capability"
PROOF_DIR=/run/euryphos-setup-bootstrap
[[ -d "$PROOF_DIR" && ! -L "$PROOF_DIR" ]] || fail "privileged one-time proof directory was not retained as a real directory"
PROOF_GROUP="$(getent group euryphos | cut -d: -f3)"
PROOF_DIR_META="$(stat -c '%u:%g:%a' "$PROOF_DIR")"
[[ "$PROOF_DIR_META" == "0:$PROOF_GROUP:710" ]] || fail "privileged proof directory ownership/mode is unsafe: $PROOF_DIR_META"
shopt -s nullglob
PROOF_FILES=( "$PROOF_DIR"/* )
shopt -u nullglob
(( "${#PROOF_FILES[@]}" == 1 )) || fail "expected exactly one short-lived root-helper proof record after transactional Master redemption"
PROOF_FILE="${PROOF_FILES[0]}"
[[ -f "$PROOF_FILE" && ! -L "$PROOF_FILE" ]] || fail "retained initial Setup proof is not a regular non-symlink file"
PROOF_FILE_META="$(stat -c '%F:%u:%g:%a:%h' "$PROOF_FILE")"
[[ "$PROOF_FILE_META" == "regular file:0:$PROOF_GROUP:640:1" ]] || fail "retained proof ownership/mode/link count is unsafe: $PROOF_FILE_META"
CAPABILITY_BINDING="$(sqlite3 -readonly "$DB" "SELECT operation_id || '|' || target_host || '|' || host_key_fingerprint || '|' || token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE completed_at IS NOT NULL AND completed_at<>'';")"
IFS='|' read -r PROOF_OPERATION PROOF_TARGET PROOF_FINGERPRINT PROOF_DIGEST <<<"$CAPABILITY_BINDING"
[[ -n "$PROOF_OPERATION" && "$PROOF_TARGET" == "$BIND_IP" && "$PROOF_FINGERPRINT" == "$HOST_FP" && "$PROOF_DIGEST" =~ ^[[:xdigit:]]{64}$ ]] ||
  fail "completed capability is not bound to the exact verified SSH target and host key"
jq -e --arg operation "$PROOF_OPERATION" --arg target "$PROOF_TARGET" --arg fingerprint "$PROOF_FINGERPRINT" --arg digest "$PROOF_DIGEST" '
  .version == 1 and .operation_id == $operation and .target_host == $target and
  .host_key_fingerprint == $fingerprint and .token_sha256 == $digest and
  (.token_sha256 | test("^[[:xdigit:]]{64}$")) and
  (.expires_at | type == "string" and length > 0)
' "$PROOF_FILE" >/dev/null || fail "retained proof is not digest-only or does not match the completed deployment capability"
PROOF_EXPIRES="$(jq -r '.expires_at' "$PROOF_FILE")"
PROOF_EXPIRES_EPOCH="$(date -u -d "$PROOF_EXPIRES" +%s 2>/dev/null)" || fail "retained proof expiry is malformed"
NOW_EPOCH="$(date -u +%s)"
(( PROOF_EXPIRES_EPOCH > NOW_EPOCH && PROOF_EXPIRES_EPOCH <= NOW_EPOCH + 120 )) ||
  fail "retained root-helper proof is not within its bounded two-minute lifetime"
echo "[setup-ci] PASS: privileged SSH-scoped proof redemption, central audit, root-only proof storage, exact target/fingerprint binding and two-minute expiry."

ID_REQUEST="$(jq -cn --argjson id "$IDENTITY" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses}')"
post_expect 200 /api/pki/configure-nats "$ID_REQUEST"
jq -e '.ready==true and .config_path=="/etc/euryphos/nats/nats.conf" and .listen=="127.0.0.1:4222" and .service_started==false and .authentication=="mutual_tls_uri_san_mapping" and .websocket_authentication=="mutual_tls_uri_san_mapping"' "$RESPONSE" >/dev/null || fail "Setup NATS configuration receipt is invalid"

ADMIN_PASSWORD="$(openssl rand -hex 24)"
ADMIN="$(jq -cn --arg user setup-ci-admin --arg password "$ADMIN_PASSWORD" '{username:$user,password:$password}')"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "Setup created an administrator before NATS readiness"

WRONG="$(printf '%064d' 0)"
[[ "$WRONG" != "$NATS_FP" ]] || WRONG="$(printf '%064d' 1)"
WRONG_NATS="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"
post_expect 502 /api/pki/activate-nats "$WRONG_NATS"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "wrong NATS fingerprint mutated active state"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "wrong NATS fingerprint mutated enablement"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "wrong NATS fingerprint created a journal"

NATS_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg fp "$NATS_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$fp}')"

# NATS unavailable: force service startup to fail; Setup must fail closed and
# its recovery route must confirm the old disabled/stopped state.
mkdir -p /etc/systemd/system/euryphos-nats.service.d
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStart=
ExecStart=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-nats "$NATS_REQUEST"
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '(.Recovered==true and .State=="disabled_stopped") or (.Recovered==false and .State=="no_pending_activation")' "$RESPONSE" >/dev/null || fail "Setup NATS recovery did not confirm a safe state"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS journal remains after explicit recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS did not return to inactive"

# Kill the remote PKI helper after it has durably written the activation journal
# and systemd has entered a deliberately delayed start. The journal must remain,
# unauthorized service restart must be blocked, and explicit recovery must
# restore the recorded disabled/stopped state.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$NATS_REQUEST" \
  -o "$WORK/nats-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-nats" >"$WORK/nats-interrupted-status" 2>"$WORK/nats-interrupted-curl.log" &
INTERRUPTED_NATS_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/nats/activation.pending ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "NATS helper did not persist its interruption journal"
NATS_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  NATS_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos-nats.service 2>/dev/null || true)"
  [[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_NATS_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$NATS_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "NATS systemd start did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_NATS_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-nats || true)"
[[ "$INTERRUPTED_NATS_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running NATS activation helper for interruption injection"
kill -KILL "$INTERRUPTED_NATS_HELPER_PID"
wait "$INTERRUPTED_NATS_CURL_PID" || true
[[ "$(cat "$WORK/nats-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed NATS helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/nats/activation.pending ]] || fail "killed NATS helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created while NATS activation recovery was pending"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_NATS_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_NATS_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_NATS_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos-nats.service >/dev/null 2>&1 || true
if systemctl restart euryphos-nats.service >/dev/null 2>&1; then
  fail "NATS pending journal did not block an unapproved systemd restart after helper interruption"
fi
post_expect 200 /api/pki/recover-nats-activation '{}'
jq -e '.Recovered==true and .Service=="euryphos-nats.service" and .State=="disabled_stopped"' "$RESPONSE" >/dev/null || fail "NATS helper-interruption recovery did not restore disabled/stopped state"
[[ ! -e /etc/euryphos/nats/activation.pending ]] || fail "NATS interruption journal remains after recovery"
[[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == inactive ]] || fail "NATS interruption recovery left the service active"
[[ "$(systemctl is-enabled euryphos-nats.service 2>/dev/null || true)" == disabled ]] || fail "NATS interruption recovery left the service enabled"
echo "[setup-ci] PASS: killed NATS activation helper left a durable journal, blocked an unauthorized restart, and recovered to disabled/stopped."

# Deliberately lose the Setup HTTP response while the remote activation finishes.
cat >/etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-nats "$NATS_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "NATS response was not lost at the Setup client"
NATS_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(systemctl is-active euryphos-nats.service 2>/dev/null || true)" == active && ! -e /etc/euryphos/nats/activation.pending ]]; then NATS_DONE=1; break; fi
  sleep 1
done
[[ "$NATS_DONE" == 1 ]] || fail "NATS activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos-nats.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/activate-nats "$NATS_REQUEST"
jq -e --arg fp "$NATS_FP" '.AlreadyActive==true and .Enabled==true and .Active==true and .ServerFingerprint==$fp and .Probe=="mTLS_authorized_publish_subscribe"' "$RESPONSE" >/dev/null || fail "Setup retry did not return a valid AlreadyActive receipt"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "admin was created before Master mTLS"

WRONG_MASTER_SERVER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$WRONG" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER_SERVER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master server fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master server fingerprint created a journal"
WRONG_MASTER="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$WRONG" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"
post_expect 502 /api/pki/activate-master-nats "$WRONG_MASTER"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "wrong Master fingerprint changed NATS configuration"
[[ ! -e /etc/euryphos/master-nats-activation.pending ]] || fail "wrong Master fingerprint created a journal"
MASTER_REQUEST="$(jq -cn --argjson id "$ID_REQUEST" --arg server "$NATS_FP" --arg client "$MASTER_FP" '{service:$id.service,purpose:$id.purpose,deployment_id:$id.deployment_id,node_id:$id.node_id,dns_names:$id.dns_names,ip_addresses:$id.ip_addresses,confirm_fingerprint:$server,confirm_client_fingerprint:$client}')"

# Master failure + failed rollback must preserve the journal and block admin.
mkdir -p /etc/systemd/system/euryphos.service.d
cat >/etc/systemd/system/euryphos.service.d/90-ci-fail.conf <<'EOF'
[Service]
ExecStartPre=
ExecStartPre=/usr/bin/false
EOF
systemctl daemon-reload
post_expect 502 /api/pki/activate-master-nats "$MASTER_REQUEST"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==true' "$RESPONSE" >/dev/null || fail "Master rollback failure did not retain its journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator created after failed Master activation"

# Restart the systemd unit with the pending journal after removing the injected
# fault. Its real ExecStartPre recovery hook must restore the prior safe state.
rm -f /etc/systemd/system/euryphos.service.d/90-ci-fail.conf
systemctl daemon-reload; systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master systemd pre-start recovery failed"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "pre-start recovery did not restore disabled messaging"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Setup did not confirm the cleared Master journal"

# Kill the Master activation helper during a delayed service restart. The
# consumed one-use start permit plus durable journal must cause the next
# systemd pre-start recovery to restore the exact prior disabled environment.
cat >/etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 30
EOF
systemctl daemon-reload
curl --silent --show-error --noproxy '*' --tlsv1.3 --tls-max 1.3 --cacert "$CA" \
  --connect-timeout 3 --max-time 60 -H "X-Euryphos-Setup-Token: $TOKEN" \
  -H 'Content-Type: application/json' --data-binary "$MASTER_REQUEST" \
  -o "$WORK/master-interrupted-response.json" -w '%{http_code}' \
  "$BASE/api/pki/activate-master-nats" >"$WORK/master-interrupted-status" 2>"$WORK/master-interrupted-curl.log" &
INTERRUPTED_MASTER_CURL_PID=$!
for _ in $(seq 1 200); do
  [[ -f /etc/euryphos/master-nats-activation.pending ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "Master helper did not persist its interruption journal"
MASTER_INTERRUPTED_SUBSTATE=""
for _ in $(seq 1 200); do
  MASTER_INTERRUPTED_SUBSTATE="$(systemctl show -p SubState --value euryphos.service 2>/dev/null || true)"
  [[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] && break
  kill -0 "$INTERRUPTED_MASTER_CURL_PID" 2>/dev/null || break
  sleep 0.1
done
[[ "$MASTER_INTERRUPTED_SUBSTATE" == "start-post" ]] || fail "Master systemd restart did not reach the delayed ExecStartPost state before interruption"
INTERRUPTED_MASTER_HELPER_PID="$(find_proc_pid euryphos-pki euryphos-pki activate-master-nats || true)"
[[ "$INTERRUPTED_MASTER_HELPER_PID" =~ ^[0-9]+$ ]] || fail "could not locate the running Master activation helper for interruption injection"
kill -KILL "$INTERRUPTED_MASTER_HELPER_PID"
wait "$INTERRUPTED_MASTER_CURL_PID" || true
[[ "$(cat "$WORK/master-interrupted-status" 2>/dev/null || true)" == 502 ]] || fail "killed Master helper did not return the expected uncertain HTTP 502 outcome"
[[ -f /etc/euryphos/master-nats-activation.pending ]] || fail "killed Master helper removed its unfinished activation journal"
post_expect 409 /api/bootstrap-admin "$ADMIN"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 0 ]] || fail "administrator was created while Master activation recovery was pending"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-interrupt.conf
systemctl daemon-reload
INTERRUPTED_MASTER_SLEEP_PID="$(find_proc_pid sleep sleep 30 || true)"
[[ -z "$INTERRUPTED_MASTER_SLEEP_PID" ]] || kill -TERM "$INTERRUPTED_MASTER_SLEEP_PID" 2>/dev/null || true
systemctl reset-failed euryphos.service >/dev/null 2>&1 || true
systemctl restart euryphos.service || fail "Master boot-style pre-start recovery failed after helper interruption"
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==false and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="disabled"' "$RESPONSE" >/dev/null || fail "Master interruption recovery did not restore the exact previous disabled state"
[[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == false ]] || fail "Master interruption recovery retained the enabled product flag"
post_expect 200 /api/pki/recover-master-nats '{}'
jq -e '.recovered==false and .state=="no_pending_activation"' "$RESPONSE" >/dev/null || fail "Master interruption journal was not fully cleared"
echo "[setup-ci] PASS: killed Master activation helper left a durable journal and systemd pre-start recovery restored disabled messaging."

# Lose the successful Master activation response too. Reconcile by inspection,
# not replay: once enabled, a duplicate Master activation is intentionally denied.
cat >/etc/systemd/system/euryphos.service.d/90-ci-slow.conf <<'EOF'
[Service]
ExecStartPost=/usr/bin/sleep 5
EOF
systemctl daemon-reload
api POST /api/pki/activate-master-nats "$MASTER_REQUEST" 1
[[ "$CODE" == 000 ]] || fail "Master response was not lost at the Setup client"
MASTER_DONE=0
for _ in $(seq 1 30); do
  if [[ "$(awk -F= '$1=="EURYPHOS_NATS_ENABLED" {print $2}' /etc/euryphos/euryphos.env)" == true &&
        "$(systemctl is-active euryphos.service 2>/dev/null || true)" == active &&
        ! -e /etc/euryphos/master-nats-activation.pending ]]; then MASTER_DONE=1; break; fi
  sleep 1
done
[[ "$MASTER_DONE" == 1 ]] || fail "Master activation did not complete after response loss"
rm -f /etc/systemd/system/euryphos.service.d/90-ci-slow.conf
systemctl daemon-reload
post_expect 200 /api/pki/inspect-master-nats '{}'
jq -e '.journal_pending==false and .environment_enabled==true and .service=="euryphos.service" and .unit_file_state=="enabled" and .active_state=="active" and .messaging=="nats-mtls"' "$RESPONSE" >/dev/null || fail "Setup inspection did not reconcile Master activation"

HEALTH="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" "$MASTER_URL/api/health")"
jq -e '.status=="ok" and .ready==true and .messaging=="nats-mtls"' <<<"$HEALTH" >/dev/null || fail "Master health is not Ready after activation"
READY="$(curl --silent --show-error --noproxy '*' --cacert "$TRUST" --connect-to "$CONNECT_TO" \
  -o "$WORK/ready-after.json" -w '%{http_code}' "$MASTER_URL/api/ready")"
[[ "$READY" == 200 ]] || fail "Master readiness did not return HTTP 200"
jq -e '.ready==true and .messaging=="nats-mtls"' "$WORK/ready-after.json" >/dev/null || fail "Master readiness receipt is invalid"

echo "[setup-ci] Creating the first administrator through Setup after all readiness checks."
post_expect 200 /api/bootstrap-admin "$ADMIN" 60
jq -e '.status=="admin_created" and .username=="setup-ci-admin"' "$RESPONSE" >/dev/null || fail "Setup did not confirm first-admin creation"
[[ "$(sqlite3 -readonly "$DB" 'PRAGMA integrity_check;')" == ok ]] || fail "SQLite integrity check failed after bootstrap"
[[ "$(sqlite3 -readonly "$DB" 'SELECT count(*) FROM users;')" == 1 ]] || fail "Setup did not create exactly one first administrator"
get_status
jq -e '.installed==true and .admin_created==true and .connected==true' "$RESPONSE" >/dev/null || fail "final Setup status is incomplete"

echo "[setup-ci] PASS: pinned Setup planned, approved and installed Master + SQLite + staged NATS over verified OpenSSH 10.6p1."
echo "[setup-ci] PASS: source pin, installer SHA-256, deployment manifest and Master health/readiness were verified."
echo "[setup-ci] PASS: Setup rejected wrong fingerprints, recovered failed NATS activation and reconciled a lost NATS response."
echo "[setup-ci] PASS: Setup retained a Master journal after rollback failure, exercised pre-start recovery and reconciled a lost Master response."
echo "[setup-ci] PASS: killed NATS and Master activation helpers left durable journals and exercised fail-closed/systemd pre-start recovery."
echo "[setup-ci] PASS: Setup created exactly one first administrator after NATS and Master mTLS readiness."
echo "[setup-ci] LIMIT: systemd pre-start restart recovery is exercised in a privileged Debian 13 container; a real VM/bare-metal reboot, SELinux-Enforcing host, owner-workstation trust and SSH loss during install remain unqualified."
