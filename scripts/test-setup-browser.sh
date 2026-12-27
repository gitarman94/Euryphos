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
trust_helper_attempt=0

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
command -v python3 >/dev/null 2>&1 || fail "Python 3 is required to verify the DER certificate fingerprint"
playwright_python="${EURYPHOS_PLAYWRIGHT_PYTHON:-python3}"
command -v "$playwright_python" >/dev/null 2>&1 || fail "Python with Playwright is required (set EURYPHOS_PLAYWRIGHT_PYTHON)"
command -v "$chrome_bin" >/dev/null 2>&1 || fail "Google Chrome is required (set EURYPHOS_CHROME_BIN to its executable path)"

"$playwright_python" - <<'PY'
from importlib.metadata import version
import sys

expected = "1.66.0"
actual = version("playwright")
if actual != expected:
    raise SystemExit(f"Playwright {expected} is required for reproducible browser qualification (found {actual})")
PY

chrome_version="$("$chrome_bin" --version 2>&1)"
chrome_major="$(printf '%s\n' "$chrome_version" | sed -nE 's/^[^0-9]*([0-9]+).*/\1/p')"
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
    if grep -Fq "Complete HTTPS Setup address (keep the #access token):" "$log_file" &&
       grep -Fq "Open this temporary certificate helper on the browser workstation:" "$log_file" &&
       grep -Fq "Expected root certificate SHA-256 fingerprint:" "$log_file"; then
      break
    fi
    if [[ -n "$setup_pid" ]] && ! kill -0 "$setup_pid" 2>/dev/null; then
      cat "$log_file" >&2
      fail "Setup exited before publishing its HTTPS identity"
    fi
    sleep 0.1
  done

  SETUP_URL="$(sed -n 's/^Complete HTTPS Setup address (keep the #access token): //p' "$log_file" | tail -n 1)"
  TRUST_HELPER_URL="$(sed -n 's/^Open this temporary certificate helper on the browser workstation: //p' "$log_file" | tail -n 1)"
  ROOT_FINGERPRINT="$(sed -n 's/^Expected root certificate SHA-256 fingerprint: //p' "$log_file" | tail -n 1)"
  ROOT_PEM="$(find "$tmp_root" -maxdepth 1 -type f -name 'euryphos-setup-https-*.pem' -print -quit)"

  [[ "$SETUP_URL" =~ ^https://[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+:[0-9]+/#access=[a-f0-9]{64}$ ]] || {
    cat "$log_file" >&2
    fail "Setup did not print an IPv4 HTTPS URL with a 256-bit token fragment"
  }
  actual_url_host="${SETUP_URL#https://}"
  actual_url_host="${actual_url_host%%:*}"
  [[ "$actual_url_host" == "$expected_setup_ipv4" ]] || {
    cat "$log_file" >&2
    fail "Setup bound to $actual_url_host; expected $expected_setup_ipv4"
  }
  [[ "$TRUST_HELPER_URL" =~ ^http://[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+:[0-9]+/$ ]] || fail "Setup did not print a valid HTTP certificate helper URL"
  helper_url_host="${TRUST_HELPER_URL#http://}"
  helper_url_host="${helper_url_host%%:*}"
  [[ "$helper_url_host" == "$expected_setup_ipv4" ]] || fail "certificate helper bound to $helper_url_host; expected $expected_setup_ipv4"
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
  expected_setup_ipv4="$2"
  shift 2
  "$setup_bin" "$@" --no-browser >"$log_file" 2>&1 &
  setup_pid="$!"
  read_setup_identity "$log_file"
}

stop_setup() {
  local expected_pem="$1"
  local log_file="$2"
  local status=0
  [[ -n "$setup_pid" ]] || fail "Setup process tracking was lost"
  kill -TERM "$setup_pid" || fail "could not send SIGTERM to Setup"
  wait "$setup_pid" || status=$?
  setup_pid=""
  (( status == 0 )) || {
    cat "$log_file" >&2 || true
    fail "Setup did not exit cleanly after SIGTERM (status $status)"
  }
  grep -Fq "Euryphos Setup closed. Temporary credentials and SSH sessions have been cleared." "$log_file" ||
    fail "Setup did not confirm normal shutdown"
  [[ ! -e "$expected_pem" && ! -L "$expected_pem" ]] ||
    fail "Setup left its temporary public root PEM on disk: $expected_pem"
}

verify_trust_helper() {
  local profile="$tmp_root/chrome-trust-helper-profile-$((++trust_helper_attempt))"
  local download_path="$tmp_root/trust-helper-download-$trust_helper_attempt.pem"
  mkdir -m 0700 "$profile"
  "$playwright_python" - "$chrome_bin" "$TRUST_HELPER_URL" "$ROOT_PEM" "$download_path" "$profile" <<'PY'
from pathlib import Path
from playwright.sync_api import sync_playwright
import sys

chrome_path, url, source_path, download_path, profile = sys.argv[1:6]
source = Path(source_path).read_text(encoding="ascii").strip() + "\n"
with sync_playwright() as playwright:
    context = playwright.chromium.launch_persistent_context(
        user_data_dir=profile,
        executable_path=chrome_path,
        headless=True,
        ignore_https_errors=False,
        accept_downloads=True,
        args=["--no-sandbox", "--disable-dev-shm-usage", "--disable-background-networking", "--disable-component-update", "--disable-extensions"],
    )
    try:
        page = context.new_page()
        page.goto(url, wait_until="domcontentloaded", timeout=20000)
        if page.title() != "Euryphos Setup · Certificate Trust":
            raise SystemExit("Unexpected certificate helper page title")
        text = page.locator("body").inner_text()
        for phrase in ("Paste that block into the box below", "DER SHA-256 fingerprint", "does not install or trust"):
            if phrase not in text:
                raise SystemExit(f"Certificate helper missing instruction: {phrase}")
        if "sessionStorage" in page.content() or "/api/connect" in page.content():
            raise SystemExit("Certificate helper must not expose Setup session or API code")
        page.locator("#root-certificate").fill(source)
        with page.expect_download() as item:
            page.locator("#download-certificate").click()
        item.value.save_as(download_path)
        downloaded = Path(download_path).read_text(encoding="ascii")
        if downloaded != source:
            raise SystemExit("Certificate helper download changed the pasted public certificate")
        print("PASS: browser helper downloads only the pasted public PEM and exposes no Setup credentials or API")
    finally:
        context.close()
PY
}

browser_load() {
  local trust_state="$1"
  local profile="$tmp_root/chrome-profile-$((++chrome_attempt))"
  mkdir -m 0700 "$profile"

  "$playwright_python" - "$chrome_bin" "$SETUP_URL" "$trust_state" "$profile" <<'PY'
from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import sync_playwright
import sys

chrome_path, url, trust_state, profile = sys.argv[1:5]
with sync_playwright() as playwright:
    context = playwright.chromium.launch_persistent_context(
        user_data_dir=profile,
        executable_path=chrome_path,
        headless=True,
        timeout=20000,
        ignore_https_errors=False,
        args=[
            "--no-sandbox",
            "--disable-dev-shm-usage",
            "--disable-background-networking",
            "--disable-component-update",
            "--disable-extensions",
        ],
    )
    try:
        page = context.new_page()
        try:
            page.goto(url, wait_until="domcontentloaded", timeout=20000)
        except PlaywrightError as error:
            message = str(error)
            if trust_state == "untrusted" and "ERR_CERT_AUTHORITY_INVALID" in message:
                print("PASS: Chrome rejected the untrusted Setup root CA")
                raise SystemExit(0)
            raise SystemExit(f"Chrome navigation failed unexpectedly: {message}") from error

        title = page.title()
        if trust_state == "untrusted":
            raise SystemExit(
                "Chrome accepted the Setup certificate without its matching root CA "
                f"(page title: {title!r})"
            )
        if title != "Euryphos Setup":
            raise SystemExit(f"Chrome loaded an unexpected page after trust import: {title!r}")
        body = page.locator("body").inner_text(timeout=5000)
        if "Install to a remote server" not in body:
            raise SystemExit("Chrome did not render the expected Setup UI body")
        expected_token = url.partition("#access=")[2]
        if not expected_token or page.url.find("#access=") >= 0:
            raise SystemExit("Setup did not remove the access token fragment from the address bar")
        stored_token = page.evaluate("sessionStorage.getItem(\'euryphosSetupAccessToken\')")
        if stored_token != expected_token:
            raise SystemExit("Setup did not retain the session token in this browser tab")
        if expected_token in page.content():
            raise SystemExit("Setup page source exposes the session token")
        print("PASS: Chrome loaded Setup with the exact ML-DSA root trusted and kept the token out of page source")
    finally:
        context.close()
PY
}

expect_untrusted() {
  browser_load "untrusted"
}

expect_trusted() {
  browser_load "trusted"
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

echo "Starting default Workstation Setup with a fresh temporary ML-DSA root CA."
expected_setup_ipv4="127.0.0.1"
start_setup "$tmp_root/setup.log" "$expected_setup_ipv4"
first_fingerprint="$ROOT_FINGERPRINT"
first_pem="$ROOT_PEM"

expect_untrusted
echo "PASS: Chrome rejects the default loopback Setup certificate before the matching root is trusted."

import_setup_root "$first_fingerprint" "$first_pem"
first_nickname="$ROOT_NICKNAME"
expect_trusted
echo "PASS: Chrome loads default loopback Setup after the exact ML-DSA root is imported."

remove_setup_root "$first_nickname"
expect_untrusted
stop_setup "$first_pem" "$tmp_root/setup.log"
echo "PASS: default Setup shutdown removes its temporary public root PEM and trust can be removed."

remote_ipv4="$(ip -o -4 address show scope global | awk '{split($4, address, "/"); print address[1]; exit}')"
[[ "$remote_ipv4" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "could not discover a non-loopback IPv4 address for remote Setup browser qualification"
echo "Starting remote Workstation Setup bound to $remote_ipv4."
start_setup "$tmp_root/setup-remote.log" "$remote_ipv4" --ipv4 "$remote_ipv4"
second_fingerprint="$ROOT_FINGERPRINT"
second_pem="$ROOT_PEM"

expect_untrusted
import_setup_root "$second_fingerprint" "$second_pem"
second_nickname="$ROOT_NICKNAME"
expect_trusted
remove_setup_root "$second_nickname"
expect_untrusted
stop_setup "$second_pem" "$tmp_root/setup-remote.log"

echo "PASS: explicit --ipv4 Setup was reachable via the selected remote IPv4, its certificate SAN was trusted, and its temporary root was removed."
echo "All headless Chrome/NSS loopback and remote Setup browser trust-lifecycle checks passed."