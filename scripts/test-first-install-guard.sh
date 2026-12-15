#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
GUARD="$ROOT/scripts/first-install-guard.sh"
WORK="$(mktemp -d)"
trap 'rm -rf -- "$WORK"' EXIT
FAKE_BIN="$WORK/bin"
mkdir -m 0700 "$FAKE_BIN"

fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }
pass() { printf 'PASS: %s\n' "$*"; }

cat > "$FAKE_BIN/getent" <<'FAKE_GETENT'
#!/usr/bin/env bash
set -eu
[[ "${EURYPHOS_GUARD_GETENT_FAILURE:-0}" != "1" ]] || exit 1
[[ "$#" -eq 2 ]] || exit 1
database="$1"
identity="$2"
case "$database:$identity" in
  passwd:euryphos|group:euryphos|passwd:nats|group:nats)
    marker="${EURYPHOS_GUARD_TEST_ROOT}/.identity-${database}-${identity}"
    [[ -e "$marker" ]] && exit 0 || exit 2
    ;;
  *)
    exit 1
    ;;
esac
FAKE_GETENT
chmod 0700 "$FAKE_BIN/getent"

run_guard() {
  local root="$1"
  shift
  env PATH="$FAKE_BIN:$PATH" EURYPHOS_GUARD_TEST_ROOT="$root" "$@" \
    bash -c 'source "$1"; shift; euryphos_assert_clean_first_install_target "$@"' \
    _ "$GUARD" "$root"
}

fresh="$WORK/fresh"
mkdir -m 0700 "$fresh"
run_guard "$fresh" || fail "a genuinely clean target was rejected"
pass "clean target accepted"

# Keep this inventory aligned with the Setup read-only artifact scan.
while IFS='|' read -r label relative kind; do
  [[ -n "$label" ]] || continue
  target="$WORK/target-$label"
  mkdir -m 0700 "$target"
  case "$kind" in
    directory) mkdir -p "$target$relative" ;;
    symlink)
      mkdir -p "$(dirname "$target$relative")"
      ln -s "$WORK/missing-$label" "$target$relative"
      ;;
    file)
      mkdir -p "$(dirname "$target$relative")"
      : > "$target$relative"
      ;;
    *) fail "invalid test fixture kind for $label" ;;
  esac
  output="$WORK/$label.log"
  if run_guard "$target" >"$output" 2>&1; then
    fail "$label footprint was accepted"
  fi
  grep -Fq "$label" "$output" || { cat "$output" >&2; fail "$label diagnostic was missing"; }
done <<'ARTIFACTS'
install_root|/opt/euryphos|directory
active_release|/opt/euryphos/current|symlink
master_binary|/opt/euryphos/current/euryphos-server|file
pki_helper|/opt/euryphos/current/euryphos-pki|file
nats_runtime|/opt/euryphos/components/nats/v2.15.3/nats-server|file
config_root|/etc/euryphos|directory
nats_config|/etc/euryphos/nats|directory
data_root|/var/lib/euryphos|directory
manifest|/var/lib/euryphos/deployment/manifest.json|file
nats_data|/var/lib/nats|directory
master_unit|/etc/systemd/system/euryphos.service|file
nats_unit|/etc/systemd/system/euryphos-nats.service|file
master_vendor_unit|/usr/lib/systemd/system/euryphos.service|file
nats_vendor_unit|/usr/lib/systemd/system/euryphos-nats.service|file
master_enabled_unit|/etc/systemd/system/multi-user.target.wants/euryphos.service|symlink
nats_enabled_unit|/etc/systemd/system/multi-user.target.wants/euryphos-nats.service|symlink
ARTIFACTS
pass "all Euryphos/NATS paths, units and dangling symlinks fail closed"

for identity in passwd:euryphos group:euryphos passwd:nats group:nats; do
  target="$WORK/identity-${identity//:/-}"
  mkdir -m 0700 "$target"
  : > "$target/.identity-${identity//:/-}"
  case "$identity" in
    passwd:euryphos) expected=euryphos_user ;;
    group:euryphos) expected=euryphos_group ;;
    passwd:nats) expected=nats_user ;;
    group:nats) expected=nats_group ;;
  esac
  output="$WORK/identity-${identity//:/-}.log"
  if run_guard "$target" >"$output" 2>&1; then
    fail "$identity was accepted"
  fi
  grep -Fq "$expected" "$output" || { cat "$output" >&2; fail "$identity marker was missing"; }
done
pass "Euryphos/NATS passwd and group identities fail closed"

if run_guard "$fresh" EURYPHOS_GUARD_GETENT_FAILURE=1 >"$WORK/getent-failure.log" 2>&1; then
  fail "an unavailable identity database was accepted"
fi
grep -Fq "could not verify the passwd identity database" "$WORK/getent-failure.log" ||
  { cat "$WORK/getent-failure.log" >&2; fail "identity database failure diagnostic missing"; }
pass "identity database errors fail closed"

grep -Fq 'Unsupported installer action:' "$ROOT/scripts/install.sh" ||
  fail "installer does not reject unknown/direct upgrade modes before host mutation"
grep -Fq 'Reinstall requires exactly --purge or --preserve-data' "$ROOT/scripts/install.sh" ||
  fail "installer does not require an explicit reinstall data-handling mode"
grep -Fq 'euryphos_assert_clean_first_install_target || die' "$ROOT/scripts/install.sh" ||
  fail "installer does not enforce the clean-target guard"
[[ "$(grep -Fc 'euryphos_assert_clean_first_install_target || die' "$ROOT/scripts/install.sh")" -eq 2 ]] ||
  fail "installer must check the target before and after prerequisites"
[[ "$(grep -Fc 'if [[ "$MODE" != "upgrade" ]]; then' "$ROOT/scripts/install.sh")" -eq 2 ]] ||
  fail "all install-sequence modes except the explicit preserve-data upgrade path must be guarded"
! grep -Fq 'if [[ "$MODE" == "install" ]]; then' "$ROOT/scripts/install.sh" ||
  fail "the old literal-install-only guard must not remain"
awk '
  /euryphos_assert_clean_first_install_target \|\| die/ {
    count++
    if (count == 1) initial = NR
    if (count == 2) before_identities = NR
  }
  /euryphos_install_base_packages "\$PLATFORM_PACKAGE_MANAGER"/ { packages = NR }
  /if ! getent passwd euryphos/ { identities = NR }
  END {
    if (count != 2 || !initial || !packages || !before_identities || !identities ||
        initial >= packages || before_identities <= packages || before_identities >= identities) exit 1
  }
' "$ROOT/scripts/install.sh" || fail "clean-target checks do not bracket prerequisite installation and identity creation"
pass "installer checks the target before and after prerequisites, before creating identities"


# The production installer must serialize all state-mutating modes before it
# downloads helpers or changes host state. Verify both source ordering and the
# non-blocking lock behavior used to reject a competing invocation.
grep -Fq 'flock -n 9' "$ROOT/scripts/install.sh" ||
  fail "installer does not acquire a non-blocking exclusive lock"
grep -Fq '/run/lock/euryphos-installer.lock' "$ROOT/scripts/install.sh" ||
  fail "installer lock path is not stable across invocations"
awk '
  /command -v flock/ { dependency = NR }
  /flock -n 9/ { acquire = NR }
  /bootstrap_deployment_helpers$/ { bootstrap = NR }
  END { if (!dependency || !acquire || !bootstrap || dependency >= bootstrap || acquire >= bootstrap) exit 1 }
' "$ROOT/scripts/install.sh" || fail "installer lock must be checked and acquired before bootstrap/network activity"

lock_file="$WORK/installer.lock"
exec {lock_fd}>"$lock_file"
flock -n "$lock_fd" || fail "first installer lock acquisition unexpectedly failed"
if flock -n "$lock_file" -c true >/dev/null 2>&1; then
  fail "a second installer lock holder was not rejected"
fi
flock -u "$lock_fd"
flock -n "$lock_file" -c true || fail "installer lock was not released after the owning process exited"
pass "installer operations are serialized with a non-blocking exclusive lock"

echo "All first-install clean-target guard regressions passed."
