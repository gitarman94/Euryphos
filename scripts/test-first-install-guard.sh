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

# Execute the production CLI preflight with invalid public arguments. These
# cases must terminate before root validation, package-manager prerequisites,
# lock creation, helper downloads or any host probe.
assert_public_cli_rejected() {
  local expected="$1"
  local description="$2"
  shift 2
  local output
  if output="$(bash "$ROOT/scripts/install.sh" "$@" 2>&1)"; then
    fail "$description was unexpectedly accepted"
  fi
  [[ "$output" == *"$expected"* ]] || {
    printf '%s\n' "$output" >&2
    fail "$description did not fail at the public argument preflight"
  }
  [[ "$output" != *"Run as root"* ]] ||
    fail "$description reached host privilege validation before rejecting its arguments"
  [[ "$output" != *"Bootstrapping only installer lock prerequisites"* ]] ||
    fail "$description reached package bootstrap before rejecting its arguments"
}

assert_public_cli_rejected "Unsupported installer action: upgrade" "direct upgrade" upgrade
assert_public_cli_rejected "Unsupported installer action:" "unknown action" invalid-action
assert_public_cli_rejected "Usage: install.sh install" "extra install argument" install unexpected
assert_public_cli_rejected "Usage: install.sh reset-password" "extra reset-password argument" reset-password unexpected
assert_public_cli_rejected "Usage: install.sh restore-database" "malformed restore backup name" restore-database ../outside.sqlite
assert_public_cli_rejected "Usage: install.sh restore-database" "extra restore-database argument" restore-database euryphos-backup-20261215T173000Z-abcdef12.sqlite unexpected
assert_public_cli_rejected "Usage: install.sh uninstall" "invalid uninstall option" uninstall --unknown
assert_public_cli_rejected "Usage: install.sh uninstall" "extra uninstall argument" uninstall --purge unexpected
assert_public_cli_rejected "Reinstall requires exactly --purge or --preserve-data" "missing reinstall option" reinstall
assert_public_cli_rejected "Reinstall requires exactly --purge or --preserve-data" "invalid reinstall option" reinstall --unknown
assert_public_cli_rejected "Reinstall accepts only the action and its explicit data-handling option" "extra reinstall argument" reinstall --purge unexpected
pass "public installer arguments fail before root checks, package bootstrap, lock acquisition or helper fetch"

grep -Fq 'case "$MODE" in' "$ROOT/scripts/install.sh" ||
  fail "installer does not validate public action arguments before host mutation"
grep -Fq 'die "Usage: install.sh restore-database <verified-backup-file-name>"' "$ROOT/scripts/install.sh" ||
  fail "restore backup filename grammar is not validated in the public preflight"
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

# Keep the public installer modes explicit. A direct "upgrade" argument must
# fail before mutation; preserving reinstall is the only supported upgrade path.
grep -Fq 'restore-database)' "$ROOT/scripts/install.sh" ||
  fail "public installer restore action is missing from the early validation case"
grep -Fq 'reinstall)' "$ROOT/scripts/install.sh" ||
  fail "public installer reinstall action is missing from the early validation case"
grep -Fq 'elif [[ "$MODE" == "reinstall" && "${2:-}" == "--preserve-data" ]]; then' "$ROOT/scripts/install.sh" ||
  fail "preserve-data reinstall no longer selects the internal upgrade path"
grep -Fq 'MODE="upgrade"' "$ROOT/scripts/install.sh" ||
  fail "preserve-data reinstall no longer selects the internal upgrade path"
grep -Fq '  confirm_upgrade_window' "$ROOT/scripts/install.sh" ||
  fail "preserve-data reinstall does not require its explicit maintenance approval"

# Destructive reinstall must confirm, fully remove the prior data, and only
# then become a clean install. The clean-target guard still runs afterward.
awk '
  /reinstall.*--purge.*then/ { start = NR }
  /confirm_data_purge/ && start && !confirm { confirm = NR }
  /remove_installation 1/ && start && !remove { remove = NR }
  /MODE="install"/ && start && !mode { mode = NR }
  /ui_warn "Starting a clean installation/ && start { finish = NR }
  END {
    if (!start || !confirm || !remove || !mode || !finish ||
        !(start < confirm && confirm < remove && remove < mode && mode < finish)) exit 1
  }
' "$ROOT/scripts/install.sh" ||
  fail "purge reinstall must confirm data deletion, remove the old deployment, and only then enter clean-install mode"

# Uninstall has distinct non-purge and purge semantics; both remain testable
# from the pinned source checkout after the binary installation is removed.
grep -Fq '    remove_installation 0' "$ROOT/scripts/install.sh" ||
  fail "non-purge uninstall no longer preserves configuration/data"
grep -Fq '    confirm_data_purge' "$ROOT/scripts/install.sh" ||
  fail "purge uninstall no longer requires destructive confirmation"
grep -Fq '    remove_installation 1' "$ROOT/scripts/install.sh" ||
  fail "purge uninstall no longer removes the deployment and its data"
grep -Fq 'Configuration, local accounts, device credentials, SQLite database, backups, and both service accounts were preserved.' "$ROOT/scripts/install.sh" ||
  fail "non-purge uninstall no longer documents its preserved-state contract"
grep -Fq 'rm -rf -- "$CONFIG_DIR" "$DATA_DIR" /var/lib/nats' "$ROOT/scripts/install.sh" ||
  fail "purge removal no longer removes the protected configuration, database and NATS data paths"

# Restore is a separately validated mode. It requires a timestamped verified
# backup name and retains a pre-restore snapshot for health-check rollback.
grep -Fq 'restore-database)' "$ROOT/scripts/install.sh" ||
  fail "restore-database is not exposed as a distinct installer mode"
grep -Fq 'restore_database "$@"' "$ROOT/scripts/install.sh" ||
  fail "restore-database mode does not invoke the guarded restore transaction"
grep -Fq 'restore_output rollback_name' "$ROOT/scripts/install.sh" ||
  fail "database restore does not retain a rollback snapshot name"
grep -Fq 'Automatic database rollback failed.' "$ROOT/scripts/install.sh" ||
  fail "database restore no longer fails closed when health-check rollback fails"
pass "installer mode contract preserves explicit upgrade, restore, purge-reinstall and uninstall semantics"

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


# P0-A installer serialization: test the exact production lock routine.
# Extract the production function so the regression does not reimplement it.
awk '
  /^euryphos_ensure_lock_dependencies\(\) \{$/ ||
  /^euryphos_acquire_installer_lock\(\) \{$/ { capture = 1 }
  capture { print }
  capture && /^}$/ { capture = 0; print "" }
' "$ROOT/scripts/install.sh" > "$WORK/installer-lock-function.sh"
[[ -s "$WORK/installer-lock-function.sh" ]] || fail "installer lock function could not be extracted"
log() { printf 'TESTLOG: %s\n' "$*" >&2; }
source "$WORK/installer-lock-function.sh"

# Exercise the production pre-lock dependency bootstrap on a minimal
# RHEL-compatible image: microdnf must install util-linux (flock) and dnf.
bootstrap_root="$WORK/lock-bootstrap"
mock_bin="$bootstrap_root/bin"
mkdir -p "$mock_bin"
mock_stat="$(command -v stat)"
mock_bash="$(command -v bash)"
mock_chmod="$(command -v chmod)"
ln -s "$mock_stat" "$mock_bin/stat"
cat > "$mock_bin/microdnf" <<MOCK
#!$mock_bash
printf '%s\n' "\$*" >> "\$MOCK_PKG_LOG"
printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN/flock"
printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN/dnf"
"\$MOCK_CHMOD" 0755 "\$MOCK_BIN/flock" "\$MOCK_BIN/dnf"
MOCK
"$mock_chmod" 0755 "$mock_bin/microdnf"
printf 'ID=almalinux\nVERSION_ID=9.9\n' > "$bootstrap_root/os-release"
export MOCK_BIN="$mock_bin"
export MOCK_PKG_LOG="$bootstrap_root/package-manager.log"
export MOCK_CHMOD="$mock_chmod"
: > "$MOCK_PKG_LOG"
PATH="$mock_bin" euryphos_ensure_lock_dependencies "$bootstrap_root/os-release" ||
  fail "minimal RHEL lock dependency bootstrap did not complete"
grep -Fxq 'install -y util-linux dnf' "$MOCK_PKG_LOG" ||
  fail "minimal RHEL bootstrap did not install util-linux and the required dnf frontend"
[[ -x "$mock_bin/flock" && -x "$mock_bin/dnf" ]] ||
  fail "mock microdnf transaction did not provision flock and dnf"
pass "minimal RHEL bootstrap installs util-linux and DNF via microdnf before taking the Euryphos lock"
unset MOCK_BIN MOCK_PKG_LOG MOCK_CHMOD

# Rocky minimal already supplies flock but not the full DNF frontend. The
# production helper must still call microdnf to install dnf in that case.
rocky_root="$WORK/rocky-lock-bootstrap"
rocky_bin="$rocky_root/bin"
mkdir -p "$rocky_bin"
ln -s "$mock_stat" "$rocky_bin/stat"
printf '#!/bin/sh\nexit 0\n' > "$rocky_bin/flock"
"$mock_chmod" 0755 "$rocky_bin/flock"
cat > "$rocky_bin/microdnf" <<MOCK
#!$mock_bash
printf '%s\n' "\$*" >> "\$MOCK_PKG_LOG_ROCKY"
printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN_ROCKY/dnf"
"\$MOCK_CHMOD" 0755 "\$MOCK_BIN_ROCKY/dnf"
MOCK
"$mock_chmod" 0755 "$rocky_bin/microdnf"
printf 'ID=rocky\nVERSION_ID=9.5\n' > "$rocky_root/os-release"
export MOCK_BIN_ROCKY="$rocky_bin"
export MOCK_PKG_LOG_ROCKY="$rocky_root/package-manager.log"
export MOCK_CHMOD="$mock_chmod"
: > "$MOCK_PKG_LOG_ROCKY"
PATH="$rocky_bin" euryphos_ensure_lock_dependencies "$rocky_root/os-release" ||
  fail "Rocky minimal DNF frontend bootstrap did not complete"
grep -Fxq 'install -y dnf' "$MOCK_PKG_LOG_ROCKY" ||
  fail "Rocky minimal bootstrap did not install only the missing DNF frontend"
[[ -x "$rocky_bin/flock" && -x "$rocky_bin/dnf" ]] ||
  fail "Rocky minimal bootstrap did not preserve flock and provision dnf"
pass "Rocky minimal bootstrap installs DNF with microdnf when flock already exists"
unset MOCK_BIN_ROCKY MOCK_PKG_LOG_ROCKY



# Exercise the production Debian APT bootstrap when both lock tools are absent.
# The image-matrix job mirrors package-manager commands; this fixture executes
# euryphos_ensure_lock_dependencies itself and checks its exact arguments.
apt_root="$WORK/debian-lock-bootstrap"
apt_bin="$apt_root/bin"
mkdir -p "$apt_bin"
cat > "$apt_bin/apt-get" <<MOCK
#!$mock_bash
printf '%s\n' "\$*" >> "\$MOCK_PKG_LOG_APT"
if [[ "\$1" == "install" ]]; then
  printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN_APT/flock"
  printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN_APT/stat"
  "\$MOCK_CHMOD" 0755 "\$MOCK_BIN_APT/flock" "\$MOCK_BIN_APT/stat"
fi
MOCK
"$mock_chmod" 0755 "$apt_bin/apt-get"
printf 'ID=debian\nVERSION_ID=13\n' > "$apt_root/os-release"
export MOCK_BIN_APT="$apt_bin"
export MOCK_PKG_LOG_APT="$apt_root/package-manager.log"
export MOCK_CHMOD="$mock_chmod"
: > "$MOCK_PKG_LOG_APT"
PATH="$apt_bin" euryphos_ensure_lock_dependencies "$apt_root/os-release" ||
  fail "Debian APT lock prerequisite bootstrap did not complete"
grep -Fxq 'update' "$MOCK_PKG_LOG_APT" ||
  fail "Debian APT bootstrap did not refresh signed repository metadata"
grep -Fxq 'install -y --no-install-recommends util-linux coreutils' "$MOCK_PKG_LOG_APT" ||
  fail "Debian APT bootstrap did not install only the missing lock-tool packages"
[[ -x "$apt_bin/flock" && -x "$apt_bin/stat" ]] ||
  fail "mock APT transaction did not provide flock and stat"
pass "production Debian APT bootstrap refreshes metadata and installs only missing lock tools"
unset MOCK_BIN_APT MOCK_PKG_LOG_APT

# Exercise the production DNF branch, including mandatory RPM signature checks.
dnf_root="$WORK/rhel-lock-bootstrap"
dnf_bin="$dnf_root/bin"
mkdir -p "$dnf_bin"
cat > "$dnf_bin/dnf" <<MOCK
#!$mock_bash
printf '%s\n' "\$*" >> "\$MOCK_PKG_LOG_DNF"
if [[ "\$1" == "install" ]]; then
  printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN_DNF/flock"
  printf '#!/bin/sh\nexit 0\n' > "\$MOCK_BIN_DNF/stat"
  "\$MOCK_CHMOD" 0755 "\$MOCK_BIN_DNF/flock" "\$MOCK_BIN_DNF/stat"
fi
MOCK
"$mock_chmod" 0755 "$dnf_bin/dnf"
printf 'ID=rocky\nVERSION_ID=9.5\n' > "$dnf_root/os-release"
export MOCK_BIN_DNF="$dnf_bin"
export MOCK_PKG_LOG_DNF="$dnf_root/package-manager.log"
export MOCK_CHMOD="$mock_chmod"
: > "$MOCK_PKG_LOG_DNF"
PATH="$dnf_bin" euryphos_ensure_lock_dependencies "$dnf_root/os-release" ||
  fail "RHEL-family DNF lock prerequisite bootstrap did not complete"
grep -Fxq 'install -y --setopt=gpgcheck=1 util-linux coreutils' "$MOCK_PKG_LOG_DNF" ||
  fail "RHEL-family DNF bootstrap did not preserve package signature verification"
[[ -x "$dnf_bin/flock" && -x "$dnf_bin/stat" ]] ||
  fail "mock DNF transaction did not provide flock and stat"
pass "production DNF bootstrap installs missing lock tools with gpgcheck enabled"
unset MOCK_BIN_DNF MOCK_PKG_LOG_DNF


grep -Fq 'flock -n 9' "$ROOT/scripts/install.sh" ||
  fail "installer does not acquire a non-blocking exclusive lock"
grep -Fq '/run/euryphos-installer.lock' "$ROOT/scripts/install.sh" ||
  fail "installer lock path is not stable across invocations"
grep -Fq 'dir_owner' "$ROOT/scripts/install.sh" ||
  fail "installer does not verify lock-directory ownership"
grep -Fq '0022' "$ROOT/scripts/install.sh" ||
  fail "installer does not reject group/world-writable lock directories"
grep -Fq '[[ ! -L "$lock_file" ]]' "$ROOT/scripts/install.sh" ||
  fail "installer does not reject a symlink at the lock path"

awk '
  /euryphos_ensure_lock_dependencies "\/etc\/os-release"/ { prelock = NR }
  /euryphos_acquire_installer_lock "\$INSTALLER_LOCK_FILE"/ { acquire = NR }
  /bootstrap_deployment_helpers$/ { bootstrap = NR }
  END {
    if (!prelock || !acquire || !bootstrap || prelock >= acquire || acquire >= bootstrap) exit 1
  }
' "$ROOT/scripts/install.sh" || fail "lock dependencies must be bootstrapped before the Euryphos lock, and helper/network bootstrap must follow it"

awk '
  /euryphos_acquire_installer_lock "\$INSTALLER_LOCK_FILE"/ { acquire = NR }
  /bootstrap_deployment_helpers$/ { bootstrap = NR }
  END { if (!acquire || !bootstrap || acquire >= bootstrap) exit 1 }
' "$ROOT/scripts/install.sh" || fail "installer must acquire the mutex before helper bootstrap"
grep -Fq 'exec 9>&-' "$ROOT/scripts/install.sh" &&
  fail "installer must not close the mutex descriptor before active operations complete"

# Exercise safe acquisition, owner/mode, mutual exclusion, worker descriptor
# isolation, and release using a private test directory.
secure_lock_dir="$WORK/secure-lock"
mkdir -m 0700 "$secure_lock_dir"
lock_file="$secure_lock_dir/euryphos-installer.lock"
euryphos_acquire_installer_lock "$lock_file" || fail "first installer lock acquisition unexpectedly failed"
[[ "$(stat -c '%a' "$lock_file")" == "600" ]] || fail "installer lock file is not mode 0600"
[[ "$(stat -c '%u' "$lock_file")" == "$EUID" ]] || fail "installer lock file is not owned by the effective user"

if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" >"$WORK/lock-contention.log" 2>&1; then
  fail "a competing installer operation was not rejected"
fi
grep -Fq 'already running' "$WORK/lock-contention.log" || {
  cat "$WORK/lock-contention.log" >&2
  fail "lock contention did not produce an actionable diagnostic"
}

exec 9>&-
bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$lock_file" ||
  fail "installer lock was not released after its owning process exited"
pass "production installer lock enforces exclusive non-blocking ownership and release"

# Verify the lock survives owner-shell interruption while an active child
# operation continues. The child inherits FD 9 and must keep the flock alive.
interrupt_lock_dir="$WORK/interrupted-lock"
mkdir -m 0700 "$interrupt_lock_dir"
interrupt_lock_file="$interrupt_lock_dir/lock"
holder_started="$WORK/holder-started"
holder_finished="$WORK/holder-finished"
holder_child_pid="$WORK/holder-child.pid"
holder_script="$WORK/lock-holder.sh"
cat > "$holder_script" <<'HOLDER'
#!/usr/bin/env bash
set -Eeuo pipefail
source "$1"
euryphos_acquire_installer_lock "$2"
bash -c 'printf started > "$1"; sleep 3; printf finished > "$2"' _ "$3" "$4" &
printf '%s\\n' "$!" > "$5"
wait "$!"
HOLDER
chmod 0700 "$holder_script"
bash "$holder_script" "$WORK/installer-lock-function.sh" "$interrupt_lock_file" "$holder_started" "$holder_finished" "$holder_child_pid" &
holder_pid=$!
for attempt in {1..100}; do
  [[ -e "$holder_started" && -s "$holder_child_pid" ]] && break
  sleep 0.05
done
[[ -e "$holder_started" && -s "$holder_child_pid" ]] || {
  kill -KILL "$holder_pid" 2>/dev/null || true
  fail "lock-holder child did not start"
}
kill -TERM "$holder_pid" 2>/dev/null || true
wait "$holder_pid" 2>/dev/null || true
sleep 0.1
if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$interrupt_lock_file" >"$WORK/interrupted-contention.log" 2>&1; then
  fail "installer lock was released when its owner shell was interrupted while a child continued"
fi
grep -Fq 'already running' "$WORK/interrupted-contention.log" ||
  { cat "$WORK/interrupted-contention.log" >&2; fail "interrupted-owner lock contention did not produce the expected diagnostic"; }
for attempt in {1..100}; do
  [[ -e "$holder_finished" ]] && break
  sleep 0.05
done
[[ -e "$holder_finished" ]] || fail "active child did not finish after owner-shell interruption"
released=0
for attempt in {1..100}; do
  if bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$interrupt_lock_file" >"$WORK/after-interruption.log" 2>&1; then
    released=1
    break
  fi
  sleep 0.05
done
[[ "$released" -eq 1 ]] || { cat "$WORK/after-interruption.log" >&2; fail "lock did not release after the surviving child completed"; }
pass "installer mutex remains held across owner-shell SIGTERM until active child completion"

# Exercise the exact production lock helper under the real system /run
# directory. Debian 13 uses sticky/world-writable /run/lock, so the production
# lock deliberately lives directly under root-owned, non-writable /run.
if [[ "$EUID" -ne 0 ]]; then
  command -v sudo >/dev/null 2>&1 || fail "sudo is required for the real /run lock-path regression"
  run_as_root() { sudo "$@"; }
else
  run_as_root() { "$@"; }
fi
run_dir_owner="$(stat -c '%u' /run)"
run_dir_mode="$(stat -c '%a' /run)"
[[ -d /run && ! -L /run ]] || fail "/run is missing or is a symlink"
[[ "$run_dir_owner" == "0" ]] || fail "/run is not root-owned"
[[ "$run_dir_mode" =~ ^[0-7]{3,4}$ ]] || fail "/run permissions are unreadable"
(( (8#$run_dir_mode & 0022) == 0 )) || fail "/run is group- or world-writable"
system_lock_file="/run/euryphos-installer-test-${BASHPID}.lock"
[[ ! -e "$system_lock_file" && ! -L "$system_lock_file" ]] || fail "temporary /run lock path already exists"
if ! run_as_root bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$system_lock_file"; then
  run_as_root rm -f -- "$system_lock_file" || true
  fail "production installer lock rejected the actual /run directory"
fi
system_lock_metadata="$(run_as_root stat -c '%u %a' -- "$system_lock_file")"
if [[ "$system_lock_metadata" != "0 600" ]]; then
  run_as_root rm -f -- "$system_lock_file" || true
  fail "actual /run lock metadata was $system_lock_metadata, expected root-owned mode 0600"
fi
run_as_root rm -f -- "$system_lock_file" || fail "could not remove the temporary /run lock regression file"
pass "production installer lock creates a root-owned mode-0600 file directly under /run"

# Existing special files must be rejected before opening the path. In
# particular, opening a FIFO with append semantics can block indefinitely.
fifo_lock_dir="$WORK/fifo-lock"
mkdir -m 0700 "$fifo_lock_dir"
mkfifo "$fifo_lock_dir/lock"
if timeout 2 bash -c 'source "$1"; euryphos_acquire_installer_lock "$2"' _ "$WORK/installer-lock-function.sh" "$fifo_lock_dir/lock" >"$WORK/fifo-lock.log" 2>&1; then
  fail "FIFO installer lock path was accepted"
else
  fifo_status=$?
  [[ "$fifo_status" -ne 124 ]] || fail "installer blocked while opening a FIFO lock path"
fi
grep -Fq "must be a regular file" "$WORK/fifo-lock.log" ||
  { cat "$WORK/fifo-lock.log" >&2; fail "FIFO lock path did not fail with a regular-file diagnostic"; }
[[ -p "$fifo_lock_dir/lock" ]] || fail "FIFO lock fixture was unexpectedly modified"
pass "installer rejects FIFO lock paths without blocking"

# A hard-linked lock file must be rejected before chmod can alter the other
# name's inode permissions.
hardlink_lock_dir="$WORK/hardlink-lock"
mkdir -m 0700 "$hardlink_lock_dir"
printf 'preserve-hardlink-target\n' > "$WORK/hardlink-target"
chmod 0644 "$WORK/hardlink-target"
ln "$WORK/hardlink-target" "$hardlink_lock_dir/lock"
if euryphos_acquire_installer_lock "$hardlink_lock_dir/lock" >"$WORK/hardlink-lock.log" 2>&1; then
  fail "hard-linked installer lock path was accepted"
fi
[[ "$(stat -c '%a' "$WORK/hardlink-target")" == "644" ]] ||
  fail "hard-link rejection changed the linked target permissions"
[[ "$(stat -c '%h' "$hardlink_lock_dir/lock")" == "2" ]] ||
  fail "hard-link fixture did not retain its two-link count"
grep -Fq "exactly one hard link" "$WORK/hardlink-lock.log" ||
  { cat "$WORK/hardlink-lock.log" >&2; fail "hard-linked lock path did not produce the expected diagnostic"; }
pass "installer rejects hard-linked lock files before changing inode permissions"

# Unsafe lock directories must be rejected before a lock file is created.
unsafe_lock_dir="$WORK/unsafe-lock"
mkdir -m 0770 "$unsafe_lock_dir"
if euryphos_acquire_installer_lock "$unsafe_lock_dir/lock" >"$WORK/unsafe-dir.log" 2>&1; then
  fail "group-writable installer lock directory was accepted"
fi
[[ ! -e "$unsafe_lock_dir/lock" ]] || fail "unsafe lock directory caused a lock file to be created"
grep -Fq 'must not be group- or world-writable' "$WORK/unsafe-dir.log" ||
  fail "unsafe lock directory did not produce a clear diagnostic"
pass "installer rejects group/world-writable lock directories"

# Reject a symlinked lock directory before creating a file in its target.
real_lock_dir="$WORK/real-lock-dir"
mkdir -m 0700 "$real_lock_dir"
ln -s "$real_lock_dir" "$WORK/symlink-lock-dir"
if euryphos_acquire_installer_lock "$WORK/symlink-lock-dir/lock" >"$WORK/symlink-dir.log" 2>&1; then
  fail "symlinked installer lock directory was accepted"
fi
[[ ! -e "$real_lock_dir/lock" ]] || fail "symlinked lock directory caused a file to be created"
grep -Fq 'directory is missing or is a symlink' "$WORK/symlink-dir.log" ||
  fail "symlinked lock directory did not produce a clear diagnostic"

# A symlink lock file must not be opened, chmodded or modified.
symlink_file_dir="$WORK/symlink-lock-file"
mkdir -m 0700 "$symlink_file_dir"
printf 'preserve-this-content\n' > "$WORK/lock-target"
ln -s "$WORK/lock-target" "$symlink_file_dir/lock"
if euryphos_acquire_installer_lock "$symlink_file_dir/lock" >"$WORK/symlink-file.log" 2>&1; then
  fail "symlinked installer lock path was accepted"
fi
[[ "$(cat "$WORK/lock-target")" == "preserve-this-content" ]] ||
  fail "symlink rejection modified the target file"
grep -Fq 'must not be a symlink' "$WORK/symlink-file.log" ||
  fail "symlinked lock path did not produce a clear diagnostic"
pass "installer rejects symlinked lock directories/files without modifying targets"

# Test the exact production completion function: the Master HTTPS URL is an
# administrator-console endpoint only. Agent management is NATS WSS/TLS, and
# the Master HTTPS certificate must not be presented as Agent trust material.
awk '
  /^show_web_access\(\) \{$/ { capture = 1 }
  capture { print }
  capture && /^}$/ { exit }
' "$ROOT/scripts/install.sh" > "$WORK/show-web-access.sh"
[[ -s "$WORK/show-web-access.sh" ]] || fail "could not extract the production operator endpoint summary"
cat >> "$WORK/show-web-access.sh" <<'HARNESS'
read_env_value() {
  case "$1" in
    EURYPHOS_HTTPS_LISTEN) printf '%s' '192.0.2.10:443' ;;
    EURYPHOS_HTTPS_SERVER_NAME) printf '%s' 'master.example.test' ;;
    *) return 1 ;;
  esac
}
systemctl() {
  [[ "$1" == "is-active" && "$2" == "--quiet" && "$3" == "$SERVICE" ]]
}
ui_section() { printf '%s\n' "$*"; }
ui_ok() { printf '[OK] %s\n' "$*"; }
ui_warn() { printf '[WARN] %s\n' "$*"; }
ui_info() { printf '[INFO] %s\n' "$*"; }
SERVICE=euryphos.service
INSTALL_ROOT=/opt/euryphos
MODE=install
HTTPS_CERTIFICATE_TYPE=self_signed
HTTPS_CERT_FINGERPRINT=0123456789abcdef
show_web_access
HARNESS
bash "$WORK/show-web-access.sh" > "$WORK/operator-endpoints.log" ||
  fail "production operator endpoint summary did not execute in the isolated harness"
grep -Fq 'Management Console: https://master.example.test/login' "$WORK/operator-endpoints.log" ||
  fail "installer did not identify the Master HTTPS address as the Management Console"
grep -Fq 'Agent transport:    authenticated NATS WSS/TLS on TCP 443' "$WORK/operator-endpoints.log" ||
  fail "installer did not identify NATS WSS/TLS as the Agent transport"
grep -Fq 'Master HTTPS health alone does not prove deployment readiness; Setup must verify NATS and Master mTLS before first-administrator creation' "$WORK/operator-endpoints.log" ||
  fail "installer completion output did not disclose the separate NATS/Master mTLS readiness gate"
grep -Fq 'administrator browsers only' "$WORK/operator-endpoints.log" ||
  fail "self-signed Master certificate guidance does not restrict trust to administrator browsers"
grep -Fq 'Never use the Master HTTPS Console/API as an Agent transport or fallback' "$WORK/operator-endpoints.log" ||
  fail "installer did not explicitly prohibit Agent HTTPS fallback"
if grep -Eiq 'Agent API:|Setup API:|Agent install option:|Use the exact HTTPS name above when enrolling Agents|each Agent' "$WORK/operator-endpoints.log"; then
  cat "$WORK/operator-endpoints.log" >&2
  fail "installer still advertises Master HTTPS or its certificate as an Agent endpoint/trust input"
fi
pass "installer completion output separates Master HTTPS administration from Agent NATS WSS and preserves the not-Ready gate"

echo "All first-install clean-target guard regressions passed."
