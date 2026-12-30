#!/usr/bin/env bash
set -euo pipefail

# Build the official OpenSSH 10.6p1 portable release, verify its published
# SHA-256 digest, and exercise Euryphos Setup's real Go SSH client against it.
readonly version="10.6p1"
readonly archive="openssh-${version}.tar.gz"
readonly expected_sha256="a9dc9565dffe8640f64d863cd29a32bc4a3dbdec0566a7fc44c5d6ee767d5f39"
readonly source_url="https://cdn.openbsd.org/pub/OpenBSD/OpenSSH/portable/${archive}"
readonly work="$(mktemp -d)"
ssh_user="euryphos-pqc-$(od -An -N4 -tx1 /dev/urandom | tr -d '[:space:]')"
ssh_user_created=0
sshd_launcher_pid=""
sshd_child_pid=""

cleanup() {
  local status=$?
  trap - EXIT
  if (( status != 0 )); then
    echo "OpenSSH PQC interoperability failed; preserving server diagnostics before cleanup." >&2
    if [[ -s "${work}/sshd.log" ]]; then
      sudo cat "${work}/sshd.log" >&2
    fi
    if [[ -s "${work}/sshd.pid" ]]; then
      echo "sshd child PID: $(cat "${work}/sshd.pid")" >&2
    fi
  fi
  if [[ -n "${sshd_child_pid}" ]]; then
    sudo kill "${sshd_child_pid}" >/dev/null 2>&1 || true
  fi
  if [[ -n "${sshd_launcher_pid}" ]]; then
    kill "${sshd_launcher_pid}" >/dev/null 2>&1 || true
    wait "${sshd_launcher_pid}" >/dev/null 2>&1 || true
  fi
  if [[ "${ssh_user_created}" == "1" ]]; then
    sudo userdel --remove "${ssh_user}" >/dev/null 2>&1 || true
  fi
  rm -rf "${work}"
  exit "$status"
}
trap cleanup EXIT
trap 'status=$?; printf "OpenSSH PQC qualification failed at line %s (exit %s): %s\n" "$LINENO" "$status" "$BASH_COMMAND" >&2; exit "$status"' ERR

if [[ "$(id -u)" -eq 0 ]]; then
  echo "Run this qualification as an unprivileged CI user with passwordless sudo." >&2
  exit 2
fi
sudo -n true

sudo apt-get update
sudo apt-get install -y --no-install-recommends build-essential libssl-dev zlib1g-dev

curl --fail --location --retry 3 --output "${work}/${archive}" "${source_url}"
actual_sha256="$(sha256sum "${work}/${archive}" | awk '{print $1}')"
if [[ "${actual_sha256}" != "${expected_sha256}" ]]; then
  echo "OpenSSH archive SHA-256 mismatch: ${actual_sha256}" >&2
  exit 1
fi

tar -xzf "${work}/${archive}" -C "${work}"
readonly source_dir="${work}/openssh-${version}"
(
  cd "${source_dir}"
  ./configure --prefix="${work}/prefix" --sysconfdir="${work}/etc" \
    --with-privsep-path=/var/empty --without-pam --without-selinux
  make -j"$(nproc)"
  install -d -m 0755 "${work}/prefix/libexec"
  install -m 0755 sshd-session sshd-auth "${work}/prefix/libexec/"
)

readonly sshd="${source_dir}/sshd"
readonly ssh_keygen="${source_dir}/ssh-keygen"
"${sshd}" -V 2>"${work}/sshd-version.txt"
if ! grep -q "OpenSSH_10.6" "${work}/sshd-version.txt"; then
  cat "${work}/sshd-version.txt" >&2
  echo "Expected the pinned OpenSSH 10.6p1 daemon." >&2
  exit 1
fi

if ! id sshd >/dev/null 2>&1; then
  sudo useradd --system --no-create-home --home-dir /var/empty \
    --shell /usr/sbin/nologin sshd
fi
sudo install -d -o root -g root -m 0755 /var/empty /run/sshd

# Use a disposable local account with an unlocked random password hash. The
# password is never used for SSH; a non-locked account is required to test
# composite public-key authentication instead of being rejected pre-auth.
while getent passwd "${ssh_user}" >/dev/null 2>&1; do
  ssh_user="euryphos-pqc-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
done
test_password_hash="$(openssl rand -hex 32 | openssl passwd -6 -stdin)"
if [[ -z "${test_password_hash}" ]]; then
  echo "Unable to generate an ephemeral SSH test-account password hash." >&2
  exit 1
fi
sudo useradd --user-group --create-home --shell /bin/bash "${ssh_user}"
ssh_user_created=1
printf '%s:%s\n' "${ssh_user}" "${test_password_hash}" | sudo chpasswd --encrypted
unset test_password_hash
"${ssh_keygen}" -q -t mldsa44-ed25519 -N "" -f "${work}/host_key"
"${ssh_keygen}" -q -t mldsa44-ed25519 -N "" -f "${work}/user_ca"
"${ssh_keygen}" -q -t mldsa44-ed25519 -N "" -f "${work}/user_key"
# The daemon trusts only the generated composite SSH User CA.
"${ssh_keygen}" -q -s "${work}/user_ca" \
  -I "euryphos-ci-${ssh_user}" -n "${ssh_user}" -V +10m -O clear "${work}/user_key.pub"
sudo install -o root -g root -m 0644 "${work}/user_ca.pub" "${work}/trusted_user_ca.pub"
# Choose a high, ephemeral TCP port and let sshd bind only to loopback.
port="$(shuf -i 22000-59000 -n 1)"
cat > "${work}/sshd_config" <<EOF
AddressFamily inet
ListenAddress 127.0.0.1
Port ${port}
HostKey ${work}/host_key
HostKeyAlgorithms ssh-mldsa44-ed25519
KexAlgorithms mlkem768x25519-sha256
PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519-cert
CASignatureAlgorithms ssh-mldsa44-ed25519
PubkeyAuthentication yes
AuthenticationMethods publickey
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin yes
AllowUsers ${ssh_user}
AuthorizedKeysFile none
TrustedUserCAKeys ${work}/trusted_user_ca.pub
StrictModes no
AllowTcpForwarding no
AllowAgentForwarding no
X11Forwarding no
PermitTTY no
PidFile ${work}/sshd.pid
LogLevel DEBUG3
EOF

: >"${work}/sshd.log"
chmod 0600 "${work}/sshd.log"
sudo "${sshd}" -t -f "${work}/sshd_config"
effective_config="$("${sshd}" -T -f "${work}/sshd_config")"
effective_algorithm_value() {
  local name="$1"
  awk -v expected_name="$name" '
    tolower($1) == expected_name {
      sub(/^[^[:space:]]+[[:space:]]+/, "")
      print
      found = 1
    }
    END { if (!found) exit 1 }
  ' <<< "$effective_config"
}
actual_kex="$(effective_algorithm_value kexalgorithms)" || {
  echo "OpenSSH did not report its effective KEX policy; relevant output follows:" >&2
  grep -iE '^(kexalgorithms|hostkeyalgorithms|pubkeyacceptedalgorithms) ' <<< "$effective_config" >&2 || true
  printf 'sshd -T output line count: %s\n' "$(wc -l <<< "$effective_config")" >&2
  sed -n '1,35p' <<< "$effective_config" >&2
  exit 1
}
actual_host_keys="$(effective_algorithm_value hostkeyalgorithms)" || {
  echo "OpenSSH did not report its effective host-key signature policy." >&2
  grep -iE '^(kexalgorithms|hostkeyalgorithms|pubkeyacceptedalgorithms) ' <<< "$effective_config" >&2 || true
  exit 1
}
actual_user_signatures="$(effective_algorithm_value pubkeyacceptedalgorithms)" || {
  echo "OpenSSH did not report its effective public-key authentication signature policy." >&2
  grep -iE '^(kexalgorithms|hostkeyalgorithms|pubkeyacceptedalgorithms|casignaturealgorithms) ' <<< "$effective_config" >&2 || true
  exit 1
}
actual_ca_signatures="$(effective_algorithm_value casignaturealgorithms)" || {
  echo "OpenSSH did not report its effective certificate-authority signature policy." >&2
  grep -iE '^(kexalgorithms|hostkeyalgorithms|pubkeyacceptedalgorithms|casignaturealgorithms) ' <<< "$effective_config" >&2 || true
  exit 1
}
printf 'OpenSSH effective KEX policy: %s\n' "$actual_kex"
printf 'OpenSSH effective host-key signature policy: %s\n' "$actual_host_keys"
printf 'OpenSSH effective user-certificate signature policy: %s\n' "$actual_user_signatures"
printf 'OpenSSH effective CA signature policy: %s\n' "$actual_ca_signatures"
[[ "$actual_kex" == "mlkem768x25519-sha256" ]] || {
  echo "OpenSSH effective KEX policy is not exactly the approved hybrid algorithm; classical KEX is not permitted." >&2
  exit 1
}
[[ "$actual_host_keys" == "ssh-mldsa44-ed25519" ]] || {
  echo "OpenSSH effective host-key signature policy is not exactly the approved composite algorithm." >&2
  exit 1
}
[[ "$actual_user_signatures" == "ssh-mldsa44-ed25519-cert" ]] || {
  echo "OpenSSH effective user-certificate policy is not exactly the approved composite certificate algorithm." >&2
  exit 1
}
[[ "$actual_ca_signatures" == "ssh-mldsa44-ed25519" ]] || {
  echo "OpenSSH effective CA signature policy is not exactly the approved composite algorithm." >&2
  exit 1
}
host_key_type="$(awk '{print $1}' "${work}/host_key.pub")"
user_key_type="$(awk '{print $1}' "${work}/user_key.pub")"
if [[ "${host_key_type}" != "ssh-mldsa44-ed25519" || "${user_key_type}" != "ssh-mldsa44-ed25519" ]]; then
  echo "OpenSSH generated an unexpected composite key type (host=${host_key_type}, user=${user_key_type})." >&2
  exit 1
fi
"${ssh_keygen}" -lf "${work}/host_key.pub"
"${ssh_keygen}" -lf "${work}/user_key.pub"
# A root-owned launcher records the exact child PID for deterministic cleanup.
sudo bash -c '
  "$1" -D -E "$2" -f "$3" &
  child=$!
  printf "%s\n" "$child" > "$4"
  wait "$child"
' _ "${sshd}" "${work}/sshd.log" "${work}/sshd_config" "${work}/sshd.pid" &
sshd_launcher_pid=$!

for _ in $(seq 1 30); do
  if [[ -s "${work}/sshd.pid" ]]; then
    sshd_child_pid="$(cat "${work}/sshd.pid")"
  fi
  if timeout 1 bash -c ":</dev/tcp/127.0.0.1/${port}" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "${sshd_launcher_pid}" >/dev/null 2>&1; then
    cat "${work}/sshd.log" >&2 || true
    echo "OpenSSH daemon exited before accepting connections." >&2
    exit 1
  fi
  sleep 1
done
if ! timeout 2 bash -c ":</dev/tcp/127.0.0.1/${port}" >/dev/null 2>&1; then
  cat "${work}/sshd.log" >&2 || true
  echo "OpenSSH daemon did not open its loopback listener." >&2
  exit 1
fi

host_key_fields="$(awk '{print $1, $2}' "${work}/host_key.pub")"
printf '[127.0.0.1]:%s %s\n' "${port}" "${host_key_fields}" > "${work}/known_hosts"
chmod 0600 "${work}/known_hosts" "${work}/user_key"

export EURY_OPENSSH_PQC_ADDR="127.0.0.1:${port}"
export EURY_OPENSSH_PQC_USER="${ssh_user}"
export EURY_OPENSSH_PQC_PRIVATE_KEY="${work}/user_key"
export EURY_OPENSSH_PQC_USER_CERT="${work}/user_key-cert.pub"
export EURY_OPENSSH_PQC_USER_CA="${work}/user_ca.pub"
export EURY_OPENSSH_PQC_KNOWN_HOSTS="${work}/known_hosts"

go test ./cmd/euryphos-setup -run '^TestOpenSSH10PQCInterop$' -count=1 -v

echo "OpenSSH ${version} hybrid KEX and composite host/user signature interoperability passed."
