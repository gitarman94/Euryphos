#!/usr/bin/env bash
set -euo pipefail

fail() {
  echo "ERROR: $*" >&2
  exit 1
}

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
chrome_bin="${EURYPHOS_CHROME_BIN:-google-chrome}"
tmp_root="$(mktemp -d "${TMPDIR:-/tmp}/euryphos-setup-browser.XXXXXX")"
chmod 0700 "$tmp_root"
export TMPDIR="$tmp_root"
export HOME="$tmp_root/home"
export XDG_CONFIG_HOME="$HOME/.config"
mkdir -p "$HOME" "$XDG_CONFIG_HOME"
chmod 0700 "$HOME" "$XDG_CONFIG_HOME"

setup_pid=""
chrome_attempt=0

cleanup() {
  if [[ -n "$setup_pid" ]] && kill -0 "$setup_pid" 2>/dev/null; then
    kill -TERM "$setup_pid" 2>/dev/null || true
    wait "$setup_pid" 2>/dev/null || true
  fi
  rm -rf -- "$tmp_root"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

command -v go >/dev/null 2>&1 || fail "Go is required to build Workstation Setup"
command -v certutil >/dev/null 2>&1 || fail "NSS certutil is required; install libnss3-tools"
command -v timeout >/dev/null 2>&1 || fail "coreutils timeout is required"
command -v python3 >/dev/null 2>&1 || fail "Python 3 is required to verify the DER certificate fingerprint"
command -v "$chrome_bin" >/dev/null 2>&1 || fail "Google Chrome is required (set EURYPHOS_CHROME_BIN to its executable path)"

chrome_version="$("$chrome_bin" --version 2>&1)"
chrome_major="$(printf '%s\n' "$chrome_version" | grep -oE '[0-9]+' | head -n 1 || true)"
[[ "$chrome_major" =~ ^[0-9]+$ ]] || fail "could not parse browser version: $chrome_version"
(( chrome_major >= 150 )) || fail "Chrome 150 or later is required for ML-DSA private-PKI TLS; found: $chrome_version"
echo "Browser qualification executable: $chrome_version"

setup_bin="$tmp_root/euryphos-setup"
if [[ -n "${EURYPHOS_SETUP_BIN:-}" ]]; then
  setup_bin="$EURYPHOS_SETUP_BIN"
  [[ -x "$setup_bin" ]] || fail "EURYPHOS_SETUP_BIN is not executable: $setup_bin"
else
  (
    cd "$repo_root"
    go build -trimpath -o "$setup_bin" ./cmd/euryphos-setup
  ) || fail "could not build Workstation Setup"
fi

nss_db="$HOME/.local/share/pki/nssdb"
mkdir -p "$nss_db"
chmod 0700 "$HOME/.local/share" "$HOME/.local/share/pki" "$nss_db"
certutil -N -d "sql:$nss_db" --empty-password

read_setup_identity() {
  local log_file="$1"
  local attempt
  for attempt in $(seq 1 100); do
    if grep -Fq "Open this HTTPS address in your browser:" "$log_file" &&
       grep -Fq "Temporary Setup root CA SHA-256 fingerprint:" "$log_file" &&
       grep -Fq "Temporary public Setup root CA certificate file:" "$log_file"; then
      break
    fi
    if [[ -n "$setup_pid" ]] && ! kill -0 "$setup_pid" 2>/dev/null; then
      cat "$log_file" >&2
      fail "Setup exited before publishing its HTTPS identity"
    fi
    sleep 0.1
  done

  SETUP_URL="$(sed -n 's/^Open this HTTPS address in your browser: //p' "$log_file" | tail -n 1)"
  ROOT_FINGERPRINT="$(sed -n 's/^Temporary Setup root CA SHA-256 fingerprint: //p' "$log_file" | tail -n 1)"
  ROOT_PEM="$(sed -n 's/^Temporary public Setup root CA certificate file: //p' "$log_file" | tail -n 1)"

  [[ "$SETUP_URL" =~ ^https://127\.0\.0\.1:[0-9]+/$ ]] || {
    cat "$log_file" >&2
    fail "Setup did not bind its browser UI to an ephemeral IPv4 loopback port"
  }
  [[ "$ROOT_FINGERPRINT" =~ ^[a-f0-9]{64}$ ]] || fail "Setup printed an invalid root fingerprint"
  [[ -f "$ROOT_PEM" && ! -L "$ROOT_PEM" ]] || fail "temporary Setup root PEM is missing or is not a regular file"
  [[ "$(stat -c '%a' "$ROOT_PEM")" == "600" ]] || fail "temporary Setup root PEM is not mode 0600"

  python3 - "$ROOT_PEM" "$ROOT_FINGERPRINT" <<'PY'
import base64
import hashlib
import re
import sys
from pathlib import Path

path = Path(sys.argv[1])
expected = sys.argv[2]
pem = path.read_text(encoding="ascii")
match = re.fullmatch(
    r"\s*-----BEGIN CERTIFICATE-----\s*(.*?)\s*-----END CERTIFICATE-----\s*",
    pem,
    re.DOTALL,
)
if match is None:
    raise SystemExit("temporary Setup root PEM is not exactly one certificate")
der = base64.b64decode(re.sub(r"\s+", "", match.group(1)), validate=True)
actual = hashlib.sha256(der).hexdigest()
if actual != expected:
    raise SystemExit(f"Setup root SHA-256 mismatch: printed={expected} file={actual}")
PY
}

start_setup() {
  local log_file="$1"
  "$setup_bin" --listen=127.0.0.1:0 --no-browser >"$log_file" 2>&1 &
  setup_pid="$!"
  read_setup_identity "$log_file"
}

stop_setup() {
  local expected_pem="$1"
  local status=0
  [[ -n "$setup_pid" ]] || fail "Setup process tracking was lost"
  kill -TERM "$setup_pid" || fail "could not send SIGTERM to Setup"
  wait "$setup_pid" || status=$?
  setup_pid=""
  (( status == 0 )) || {
    cat "$tmp_root/setup.log" >&2 || true
    fail "Setup did not exit cleanly after SIGTERM (status $status)"
  }
  grep -Fq "Euryphos Setup closed. Temporary credentials and SSH sessions have been cleared." "$tmp_root/setup.log" ||
    fail "Setup did not confirm normal shutdown"
  [[ ! -e "$expected_pem" && ! -L "$expected_pem" ]] ||
    fail "Setup left its temporary public root PEM on disk: $expected_pem"
}

browser_load() {
  local html_file="$tmp_root/chrome-$((++chrome_attempt)).html"
  local stderr_file="$tmp_root/chrome-$chrome_attempt.stderr"
  local profile="$tmp_root/chrome-profile-$chrome_attempt"
  local status=0
  mkdir -m 0700 "$profile"

  timeout 35s "$chrome_bin" \
    --headless=new \
    --no-sandbox \
    --disable-dev-shm-usage \
    --disable-background-networking \
    --disable-component-update \
    --disable-extensions \
    --no-first-run \
    --no-default-browser-check \
    --user-data-dir="$profile" \
    --dump-dom "$SETUP_URL" >"$html_file" 2>"$stderr_file" || status=$?

  [[ "$status" -ne 124 ]] || {
    cat "$stderr_file" >&2
    fail "headless Chrome timed out loading the local Setup page"
  }
  BROWSER_HTML="$html_file"
  BROWSER_STDERR="$stderr_file"
  BROWSER_EXIT_STATUS="$status"
}

expect_untrusted() {
  browser_load
  if grep -Fq "<title>Euryphos Setup</title>" "$BROWSER_HTML"; then
    fail "Chrome trusted Setup without the matching public root CA in its NSS database"
  fi
  if ! grep -Eqi 'ERR_CERT_AUTHORITY_INVALID|Your connection is not private|privacy-error' "$BROWSER_HTML"; then
    echo "Chrome exit status: $BROWSER_EXIT_STATUS" >&2
    echo "Chrome stderr:" >&2
    cat "$BROWSER_STDERR" >&2
    echo "Chrome DOM (first 100 lines):" >&2
    sed -n '1,100p' "$BROWSER_HTML" >&2
    fail "Chrome did not fail specifically on the untrusted Setup certificate"
  fi
}

expect_trusted() {
  browser_load
  grep -Fq "<title>Euryphos Setup</title>" "$BROWSER_HTML" || {
    echo "Chrome exit status: $BROWSER_EXIT_STATUS" >&2
    echo "Chrome stderr:" >&2
    cat "$BROWSER_STDERR" >&2
    echo "Chrome DOM (first 100 lines):" >&2
    sed -n '1,100p' "$BROWSER_HTML" >&2
    fail "Chrome could not load the Setup UI through the imported ML-DSA root CA"
  }
  if grep -Eqi 'ERR_CERT_AUTHORITY_INVALID|Your connection is not private|privacy-error' "$BROWSER_HTML"; then
    fail "Chrome reported a certificate warning after the root CA was imported"
  fi
}

import_setup_root() {
  local fingerprint="$1"
  local pem="$2"
  local nickname="Euryphos-Setup-${fingerprint:0:16}"
  certutil -A -d "sql:$nss_db" -n "$nickname" -t 'C,,' -i "$pem"
  certutil -L -d "sql:$nss_db" -n "$nickname" >/dev/null
  ROOT_NICKNAME="$nickname"
}

remove_setup_root() {
  local nickname="$1"
  certutil -D -d "sql:$nss_db" -n "$nickname"
  if certutil -L -d "sql:$nss_db" -n "$nickname" >/dev/null 2>&1; then
    fail "temporary Setup root remains trusted in the Chromium NSS database: $nickname"
  fi
}

echo "Starting Workstation Setup with a fresh temporary ML-DSA root CA."
start_setup "$tmp_root/setup.log"
first_url="$SETUP_URL"
first_fingerprint="$ROOT_FINGERPRINT"
first_pem="$ROOT_PEM"

expect_untrusted
echo "PASS: Chrome rejects the Setup certificate before the matching root is trusted."

import_setup_root "$first_fingerprint" "$first_pem"
first_nickname="$ROOT_NICKNAME"
expect_trusted
echo "PASS: a restarted Chrome process loads Setup after the exact ML-DSA root is imported."

remove_setup_root "$first_nickname"
expect_untrusted
echo "PASS: a restarted Chrome process rejects Setup after the exact root trust entry is removed."

stop_setup "$first_pem"
echo "PASS: normal Setup shutdown removes the temporary public root PEM."

echo "Restarting Workstation Setup; its ephemeral root identity must be fresh."
start_setup "$tmp_root/setup-restarted.log"
second_url="$SETUP_URL"
second_fingerprint="$ROOT_FINGERPRINT"
second_pem="$ROOT_PEM"
[[ "$second_url" != "$first_url" ]] || fail "Setup restart unexpectedly reused the previous listener address"
[[ "$second_fingerprint" != "$first_fingerprint" ]] || fail "Setup restart unexpectedly reused the previous ephemeral root CA"

expect_untrusted
import_setup_root "$second_fingerprint" "$second_pem"
second_nickname="$ROOT_NICKNAME"
expect_trusted
remove_setup_root "$second_nickname"
stop_setup "$second_pem"

echo "PASS: Setup restart generated a new ephemeral ML-DSA root and its PEM was removed on shutdown."
echo "All headless Chrome/NSS Setup browser trust-lifecycle checks passed."
