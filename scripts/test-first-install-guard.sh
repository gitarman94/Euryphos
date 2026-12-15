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
# The production installer must use the shared lock before any helper
# bootstrap. Extract the exact function body from install.sh so these tests
# exercise production logic rather than a separately reimplemented fixture.
awk '
  /^euryphos_acquire_installer_lock\(\) \{$/ { capture = 1 }
  capture { print }
  capture && /^}$/ { exit }
' "$ROOT/scripts/install.sh" > "$WORK/installer-lock-function.sh"
[[ -s "$WORK/installer-lock-function.sh" ]] || fail "installer lock function could not be extracted"
source "$WORK/installer-lock-function.sh"

grep -Fq 'flock -n 9' "$ROOT/scripts/install.sh" ||
  fail "installer does not acquire a non-blocking exclusive lock"
grep -Fq '/run/lock/euryphos-installer.lock' "$ROOT/scripts/install.sh" ||
  fail "installer lock path is not stable across invocations"
grep -Fq 'dir_owner' "$ROOT/scripts/install.sh" ||
  fail "installer does not verify lock-directory ownership"
grep -Fq '0022' "$ROOT/scripts/install.sh" ||
  fail "installer does not reject group/world-writable lock directories"
grep -Fq '[[ ! -L "$lock_file" ]]' "$ROOT/scripts/install.sh" ||
  fail "installer does not reject a symlink at the lock path"
awk '
  /euryphos_acquire_installer_lock "\$INSTALLER_LOCK_FILE"/ { acquire = NR }
  /bootstrap_deployment_helpers$/ { bootstrap = NR }
  END { if (!acquire || !bootstrap || acquire >= bootstrap) exit 1 }
' "$ROOT/scripts/install.sh" || fail "installer lock must be acquired before bootstrap/network activity"

awk '
  /euryphos_acquire_installer_lock "\$INSTALLER_LOCK_FILE"/ { acquire = NR }
  /^\($/ { worker = NR }
  /exec 9>&-/ { close_fd = NR }
  /bootstrap_deployment_helpers$/ { bootstrap = NR }
  END {
    if (!acquire || !worker || !close_fd || !bootstrap ||
        acquire >= worker || worker >= close_fd || close_fd >= bootstrap) exit 1
  }
' "$ROOT/scripts/install.sh" || fail "installer worker must close the parent-held lock descriptor before bootstrap"
[[ "$(grep -c '^)
# Exercise the exact production lock function with a private test directory.
secure_lock_dir="$WORK/secure-lock"
mkdir -m 0700 "$secure_lock_dir"
lock_file="$secure_lock_dir/euryphos-installer.lock"
euryphos_acquire_installer_lock "$lock_file" || fail "first installer lock acquisition unexpectedly failed"
[[ "$(stat -c '%a' "$lock_file")" == "600" ]] || fail "installer lock file is not mode 0600"
[[ "$(stat -c '%u' "$lock_file")" == "$EUID" ]] || fail "installer lock file is not owned by the effective user"

# A separate process must fail non-blockingly while the current process holds
# the lock. Its descriptor 9 is opened independently of this process's lock.
if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" >"$WORK/lock-contention.log" 2>&1; then
  fail "a competing installer operation was not rejected"
fi
grep -Fq 'already running' "$WORK/lock-contention.log" || {
  cat "$WORK/lock-contention.log" >&2
  fail "lock contention did not produce an actionable diagnostic"
}

# Match the production parent/worker boundary: close FD 9 in the worker only.
# The parent must retain the lock while ordinary descendants see no lock fd.
(
  exec 9>&-
  [[ ! -e "/proc/${BASHPID}/fd/9" ]] || exit 1
  bash -c '[[ ! -e "/proc/${BASHPID}/fd/9" ]]' || exit 1
) || fail "worker process tree inherited the installer lock descriptor"
if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" >"$WORK/parent-lock.log" 2>&1; then
  fail "closing the worker descriptor also released the parent's lock"
fi
grep -Fq 'already running' "$WORK/parent-lock.log" || fail "parent lost its installer lock while worker ran"

exec 9>&-
bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" ||
  fail "installer lock was not released when its owning process exited"
pass "production installer lock enforces exclusive non-blocking ownership and release"

# Reject unsafe lock directories before creating a lock file.
unsafe_lock_dir="$WORK/unsafe-lock"
mkdir -m 0770 "$unsafe_lock_dir"
if euryphos_acquire_installer_lock "$unsafe_lock_dir/lock" >"$WORK/unsafe-dir.log" 2>&1; then
  fail "group-writable installer lock directory was accepted"
fi
[[ ! -e "$unsafe_lock_dir/lock" ]] || fail "unsafe lock directory caused a lock file to be created"
grep -Fq 'must not be group- or world-writable' "$WORK/unsafe-dir.log" ||
  fail "unsafe lock directory did not produce a clear diagnostic"
pass "installer rejects group/world-writable lock directories"

# A symlink lock path must not be opened, chmodded or modified.
symlink_dir="$WORK/symlink-lock"
mkdir -m 0700 "$symlink_dir"
printf 'preserve-this-content\n' > "$WORK/lock-target"
ln -s "$WORK/lock-target" "$symlink_dir/lock"
if euryphos_acquire_installer_lock "$symlink_dir/lock" >"$WORK/symlink.log" 2>&1; then
  fail "symlinked installer lock path was accepted"
fi
[[ "$(cat "$WORK/lock-target")" == "preserve-this-content" ]] ||
  fail "symlink rejection modified the target file"
grep -Fq 'must not be a symlink' "$WORK/symlink.log" ||
  fail "symlinked lock path did not produce a clear diagnostic"
pass "installer rejects symlinked lock paths without touching their targets"

echo "All first-install clean-target guard regressions passed."
 "$ROOT/scripts/install.sh")" -eq 1 ]] ||
  fail "installer must close exactly one lock-owning worker subshell"

# Exercise the exact production lock function with a private test directory.
secure_lock_dir="$WORK/secure-lock"
mkdir -m 0700 "$secure_lock_dir"
lock_file="$secure_lock_dir/euryphos-installer.lock"
euryphos_acquire_installer_lock "$lock_file" || fail "first installer lock acquisition unexpectedly failed"
[[ "$(stat -c '%a' "$lock_file")" == "600" ]] || fail "installer lock file is not mode 0600"
[[ "$(stat -c '%u' "$lock_file")" == "$EUID" ]] || fail "installer lock file is not owned by the effective user"

# A separate process must fail non-blockingly while the current process holds
# the lock. Its descriptor 9 is opened independently of this process's lock.
if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" >"$WORK/lock-contention.log" 2>&1; then
  fail "a competing installer operation was not rejected"
fi
grep -Fq 'already running' "$WORK/lock-contention.log" || {
  cat "$WORK/lock-contention.log" >&2
  fail "lock contention did not produce an actionable diagnostic"
}

# Match the production parent/worker boundary: close FD 9 in the worker only.
# The parent must retain the lock while ordinary descendants see no lock fd.
(
  exec 9>&-
  [[ ! -e "/proc/${BASHPID}/fd/9" ]] || exit 1
  bash -c '[[ ! -e "/proc/${BASHPID}/fd/9" ]]' || exit 1
) || fail "worker process tree inherited the installer lock descriptor"
if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" >"$WORK/parent-lock.log" 2>&1; then
  fail "closing the worker descriptor also released the parent's lock"
fi
grep -Fq 'already running' "$WORK/parent-lock.log" || fail "parent lost its installer lock while worker ran"

exec 9>&-
bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" ||
  fail "installer lock was not released when its owning process exited"
pass "production installer lock enforces exclusive non-blocking ownership and release"

# Reject unsafe lock directories before creating a lock file.
unsafe_lock_dir="$WORK/unsafe-lock"
mkdir -m 0770 "$unsafe_lock_dir"
if euryphos_acquire_installer_lock "$unsafe_lock_dir/lock" >"$WORK/unsafe-dir.log" 2>&1; then
  fail "group-writable installer lock directory was accepted"
fi
[[ ! -e "$unsafe_lock_dir/lock" ]] || fail "unsafe lock directory caused a lock file to be created"
grep -Fq 'must not be group- or world-writable' "$WORK/unsafe-dir.log" ||
  fail "unsafe lock directory did not produce a clear diagnostic"
pass "installer rejects group/world-writable lock directories"

# A symlink lock path must not be opened, chmodded or modified.
symlink_dir="$WORK/symlink-lock"
mkdir -m 0700 "$symlink_dir"
printf 'preserve-this-content\n' > "$WORK/lock-target"
ln -s "$WORK/lock-target" "$symlink_dir/lock"
if euryphos_acquire_installer_lock "$symlink_dir/lock" >"$WORK/symlink.log" 2>&1; then
  fail "symlinked installer lock path was accepted"
fi
[[ "$(cat "$WORK/lock-target")" == "preserve-this-content" ]] ||
  fail "symlink rejection modified the target file"
grep -Fq 'must not be a symlink' "$WORK/symlink.log" ||
  fail "symlinked lock path did not produce a clear diagnostic"
pass "installer rejects symlinked lock paths without touching their targets"

echo "All first-install clean-target guard regressions passed."
