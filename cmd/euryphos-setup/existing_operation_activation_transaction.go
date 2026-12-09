package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	existingOperationActivationTransactionTimeout = 9 * time.Minute
	existingOperationActivationTransactionOutput  = 4096
)

type existingOperationActivationTransactionReceipt struct {
	State                  string
	FailureReason          string
	CurrentReleasePath     string
	CurrentReleaseVersion  string
	ServiceActiveState     string
	ServiceMainPID         uint64
	ServiceEnabledState    string
	DatabasePath           string
	DatabaseSizeBytes      uint64
	DatabaseSHA256         string
	SQLiteUserVersion      uint64
	APIHealth              string
	UIHealth               string
	PublishedAt            time.Time
	ReceiptSHA256          string
}

type existingOperationActivationTransactionDigestPayload struct {
	OperationID          string
	Target                setupOperationTarget
	ManifestSHA256        string
	LiveIdentitySHA256    string
	ActivationBaselineSHA string
	ExecutionPreflightSHA string
	QuiescenceReceiptSHA  string
	RollbackInputsSHA     string
	FinalBackupSHA        string
	FinalBackupName       string
	FinalBackupOffHostSHA string
	FinalBackupDestination string
	PublishedReceiptSHA   string
	Outcome               string
	FailureReason         string
	CurrentReleasePath    string
	CurrentReleaseVersion string
	ServiceActiveState    string
	ServiceMainPID        uint64
	ServiceEnabledState   string
	DatabasePath          string
	DatabaseSizeBytes     uint64
	DatabaseSHA256        string
	SQLiteUserVersion     uint64
	APIHealth             string
	UIHealth              string
	PublishedAt           time.Time
}

const existingOperationActivationTransactionScript = `set -Eeuo pipefail
umask 077
operation_id="${1:-}"
old_release="${2:-}"
old_binary_sha="${3:-}"
new_release="${4:-}"
new_version="${5:-}"
new_server_size="${6:-}"
new_server_sha="${7:-}"
new_unit_size="${8:-}"
new_unit_sha="${9:-}"
new_license_size="${10:-}"
new_license_sha="${11:-}"
new_version_size="${12:-}"
new_version_sha="${13:-}"
old_unit_sha="${14:-}"
old_config_sha="${15:-}"
rollback_inputs="${16:-}"
backup_name="${17:-}"
backup_size="${18:-}"
backup_sha="${19:-}"
database_path="${20:-}"
old_user_version="${21:-}"
service_was_active="${22:-}"
enabled_expected="${23:-}"
nonce="${24:-}"

[[ "$operation_id" =~ ^[a-f0-9]{32}$ ]] || exit 20
[[ "$old_release" == /opt/euryphos/releases/* && "$old_release" != *'/../'* ]] || exit 21
[[ "$old_binary_sha" =~ ^[a-f0-9]{64}$ ]] || exit 22
[[ "$new_release" == /opt/euryphos/releases/* && "$new_release" != *'/../'* ]] || exit 23
[[ "$new_version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] || exit 24
[[ "$new_server_size" =~ ^[1-9][0-9]{1,8}$ && "$new_server_size" -le 268435456 ]] || exit 25
[[ "$new_server_sha" =~ ^[a-f0-9]{64}$ ]] || exit 26
[[ "$new_unit_size" =~ ^[1-9][0-9]{0,4}$ && "$new_unit_size" -le 65536 ]] || exit 27
[[ "$new_unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 28
[[ "$new_license_size" =~ ^[1-9][0-9]{0,6}$ && "$new_license_size" -le 1048576 ]] || exit 29
[[ "$new_license_sha" =~ ^[a-f0-9]{64}$ ]] || exit 30
[[ "$new_version_size" =~ ^[1-9][0-9]{0,2}$ && "$new_version_size" -le 128 ]] || exit 31
[[ "$new_version_sha" =~ ^[a-f0-9]{64}$ ]] || exit 32
[[ "$old_unit_sha" =~ ^[a-f0-9]{64}$ ]] || exit 33
[[ "$old_config_sha" =~ ^[a-f0-9]{64}$ ]] || exit 34
[[ "$rollback_inputs" == /var/lib/euryphos/staging/"$operation_id"/rollback-inputs ]] || exit 35
[[ "$backup_name" =~ ^euryphos-backup-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$ ]] || exit 36
[[ "$backup_size" =~ ^[1-9][0-9]{0,14}$ ]] || exit 37
[[ "$backup_sha" =~ ^[a-f0-9]{64}$ ]] || exit 38
[[ "$database_path" == /var/lib/euryphos/* && "$database_path" != *'/../'* && "$database_path" != *"'"* ]] || exit 39
[[ "$old_user_version" =~ ^[0-9]{1,9}$ ]] || exit 40
[[ "$service_was_active" == active || "$service_was_active" == inactive ]] || exit 41
[[ "$enabled_expected" == enabled || "$enabled_expected" == disabled ]] || exit 42
[[ "$nonce" =~ ^[a-f0-9]{16}$ ]] || exit 43
[[ "$old_release" != "$new_release" ]] || exit 44

install_root='/opt/euryphos'
release_root='/opt/euryphos/releases'
current_link='/opt/euryphos/current'
unit_file='/etc/systemd/system/euryphos.service'
config_file='/etc/euryphos/euryphos.env'
data_root='/var/lib/euryphos'
backup_dir="$data_root/backups"
backup_path="$backup_dir/$backup_name"
# Serialize activation attempts for this operation on the target host.
lock_file="/run/lock/euryphos-setup-${operation_id}.lock"
[[ -d /run/lock && ! -L /run/lock ]] || exit 44
command -v flock >/dev/null 2>&1 || exit 45
if [[ ! -e "$lock_file" && ! -L "$lock_file" ]]; then
  (set -o noclobber; : > "$lock_file") 2>/dev/null || true
fi
[[ -f "$lock_file" && ! -L "$lock_file" ]] || exit 46
[[ "$(stat -c '%U:%G:%a:%h' -- "$lock_file" 2>/dev/null || true)" == root:root:600:1 ]] || exit 47
exec 9>>"$lock_file"
flock -n 9 || exit 48
# Final rollback snapshot and private unit/config inputs are mandatory before any activation mutation.

[[ -d /opt && ! -L /opt ]] || exit 45
[[ -d "$install_root" && ! -L "$install_root" ]] || exit 46
[[ -d "$release_root" && ! -L "$release_root" ]] || exit 47
[[ "$(stat -c '%U:%G:%a' -- "$install_root" 2>/dev/null || true)" == root:root:755 ]] || exit 48
[[ "$(stat -c '%U:%G:%a' -- "$release_root" 2>/dev/null || true)" == root:root:755 ]] || exit 49
[[ -L "$current_link" && "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$old_release" ]] || exit 50

verify_release() {
  local dir="$1" version="$2" server_size="$3" server_sha="$4"
  local unit_size="$5" unit_sha="$6" license_size="$7" license_sha="$8" version_size="$9" version_sha="${10}"
  [[ -d "$dir" && ! -L "$dir" ]] || return 1
  [[ "$(stat -c '%U:%G:%a' -- "$dir" 2>/dev/null || true)" == root:root:755 ]] || return 1
  shopt -s nullglob dotglob
  local entries=("$dir"/*)
  [[ "${#entries[@]}" -eq 4 ]] || return 1
  for entry in "${entries[@]}"; do
    name="${entry##*/}"
    case "$name" in euryphos-server|euryphos.service|LICENSE|VERSION) ;; *) return 1 ;; esac
    [[ -f "$entry" && ! -L "$entry" ]] || return 1
    [[ "$(stat -c '%U:%G:%h' -- "$entry" 2>/dev/null || true)" == root:root:1 ]] || return 1
  done
  [[ "$(stat -c '%a' -- "$dir/euryphos-server")" == 755 ]] || return 1
  for name in euryphos.service LICENSE VERSION; do
    [[ "$(stat -c '%a' -- "$dir/$name")" == 644 ]] || return 1
  done
  [[ "$(stat -c '%s' -- "$dir/euryphos-server")" == "$server_size" ]] || return 1
  [[ "$(sha256sum -- "$dir/euryphos-server" | awk '{print $1}')" == "$server_sha" ]] || return 1
  [[ "$(stat -c '%s' -- "$dir/euryphos.service")" == "$unit_size" ]] || return 1
  [[ "$(sha256sum -- "$dir/euryphos.service" | awk '{print $1}')" == "$unit_sha" ]] || return 1
  [[ "$(stat -c '%s' -- "$dir/LICENSE")" == "$license_size" ]] || return 1
  [[ "$(sha256sum -- "$dir/LICENSE" | awk '{print $1}')" == "$license_sha" ]] || return 1
  [[ "$(stat -c '%s' -- "$dir/VERSION")" == "$version_size" ]] || return 1
  [[ "$(sha256sum -- "$dir/VERSION" | awk '{print $1}')" == "$version_sha" ]] || return 1
  [[ "$(cat -- "$dir/VERSION")" == "$version" ]] || return 1
  grep -Fxq 'User=euryphos' "$dir/euryphos.service" || return 1
  grep -Fxq 'Group=euryphos' "$dir/euryphos.service" || return 1
  grep -Fxq 'EnvironmentFile=/etc/euryphos/euryphos.env' "$dir/euryphos.service" || return 1
  grep -Fxq 'ExecStart=/opt/euryphos/current/euryphos-server' "$dir/euryphos.service" || return 1
  return 0
}

verify_release "$new_release" "$new_version" "$new_server_size" "$new_server_sha" "$new_unit_size" "$new_unit_sha" "$new_license_size" "$new_license_sha" "$new_version_size" "$new_version_sha" || exit 51
[[ -d "$old_release" && ! -L "$old_release" ]] || exit 52
[[ "$(sha256sum -- "$old_release/euryphos-server" | awk '{print $1}')" == "$old_binary_sha" ]] || exit 53

[[ -f "$unit_file" && ! -L "$unit_file" ]] || exit 54
[[ "$(stat -c '%U:%G:%a:%h' -- "$unit_file" 2>/dev/null || true)" == root:root:644:1 ]] || exit 55
[[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$old_unit_sha" ]] || exit 56
[[ -f "$config_file" && ! -L "$config_file" ]] || exit 57
[[ "$(stat -c '%U:%G:%a:%h' -- "$config_file" 2>/dev/null || true)" == root:root:600:1 ]] || exit 58
[[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$old_config_sha" ]] || exit 59
[[ -d "$rollback_inputs" && ! -L "$rollback_inputs" ]] || exit 60
[[ "$(stat -c '%U:%G:%a' -- "$rollback_inputs" 2>/dev/null || true)" == root:root:700 ]] || exit 61
[[ "$(stat -c '%U:%G:%a:%h' -- "$rollback_inputs/euryphos.service" 2>/dev/null || true)" == root:root:600:1 ]] || exit 62
[[ "$(stat -c '%U:%G:%a:%h' -- "$rollback_inputs/euryphos.env" 2>/dev/null || true)" == root:root:600:1 ]] || exit 63
[[ "$(sha256sum -- "$rollback_inputs/euryphos.service" | awk '{print $1}')" == "$old_unit_sha" ]] || exit 64
[[ "$(sha256sum -- "$rollback_inputs/euryphos.env" | awk '{print $1}')" == "$old_config_sha" ]] || exit 65

[[ -d "$backup_dir" && ! -L "$backup_dir" ]] || exit 66
[[ -f "$backup_path" && ! -L "$backup_path" && -s "$backup_path" ]] || exit 67
[[ "$(stat -c '%U:%G:%a:%h' -- "$backup_path" 2>/dev/null || true)" == root:euryphos:640:1 ]] || exit 68
[[ "$(stat -c '%s' -- "$backup_path")" == "$backup_size" ]] || exit 69
[[ "$(sha256sum -- "$backup_path" | awk '{print $1}')" == "$backup_sha" ]] || exit 70
[[ -f "$database_path" && ! -L "$database_path" ]] || exit 71
[[ "$(stat -c '%U:%G:%h' -- "$database_path" 2>/dev/null || true)" == euryphos:euryphos:1 ]] || exit 72

load_state="$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)"
active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
enabled_state="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
main_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
[[ "$load_state" == loaded && "$active_state" == inactive && "$main_pid" == 0 && "$enabled_state" == "$enabled_expected" ]] || exit 73

backup_quick="$(timeout -k 5 300 sqlite3 -readonly "$backup_path" 'PRAGMA quick_check;' 2>/dev/null)" || exit 74
[[ "$backup_quick" == ok ]] || exit 75
backup_foreign="$(timeout -k 5 300 sqlite3 -readonly "$backup_path" 'PRAGMA foreign_key_check;' 2>/dev/null)" || exit 76
[[ -z "$backup_foreign" ]] || exit 77
backup_user_version="$(timeout -k 5 30 sqlite3 -readonly "$backup_path" 'PRAGMA user_version;' 2>/dev/null)" || exit 78
[[ "$backup_user_version" == "$old_user_version" ]] || exit 79

config_db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" {v=substr($0,index($0,"=")+1)} END {print v}' "$rollback_inputs/euryphos.env")"
config_db_path="${config_db_path#\"}"
config_db_path="${config_db_path%\"}"
config_db_path="${config_db_path:-$data_root/euryphos.db}"
[[ "$config_db_path" == "$database_path" ]] || exit 80

atomic_link() {
  local target="$1"
  local temporary="${current_link}.tmp.$nonce"
  [[ ! -e "$temporary" && ! -L "$temporary" ]] || return 1
  ln -s -- "$target" "$temporary" || return 1
  mv -Tf -- "$temporary" "$current_link" || return 1
  sync -f "$install_root" || return 1
  [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$target" ]]
}

https_config() {
  HTTPS_SERVER_NAME="$(awk -F= '$1 == "EURYPHOS_HTTPS_SERVER_NAME" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file")"
  HTTPS_LISTEN_ADDR="$(awk -F= '$1 == "EURYPHOS_HTTPS_LISTEN" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file")"
  HTTPS_LISTEN_ADDR="${HTTPS_LISTEN_ADDR:-0.0.0.0:443}"
  HTTPS_PORT="${HTTPS_LISTEN_ADDR##*:}"
  TRUST_BUNDLE="/etc/euryphos/pki/services/master/tls.crt"
  [[ -n "$HTTPS_SERVER_NAME" && "$HTTPS_SERVER_NAME" != *[!A-Za-z0-9.:-]* &&
     "$HTTPS_PORT" =~ ^[0-9]{1,5}$ && "$HTTPS_PORT" -gt 0 && "$HTTPS_PORT" -le 65535 &&
     "$HTTPS_PORT" != "80" && -s "$TRUST_BUNDLE" ]] || return 1
}
api_health() {
  https_config || return 1
  curl -4 -fsS --noproxy '*' --cacert "$TRUST_BUNDLE" --resolve "${HTTPS_SERVER_NAME}:${HTTPS_PORT}:127.0.0.1" --connect-timeout 2 --max-time 4 "https://${HTTPS_SERVER_NAME}:${HTTPS_PORT}/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null
}
ui_health() {
  https_config || return 1
  curl -4 -fsS --noproxy '*' --cacert "$TRUST_BUNDLE" --resolve "${HTTPS_SERVER_NAME}:${HTTPS_PORT}:127.0.0.1" --connect-timeout 2 --max-time 4 "https://${HTTPS_SERVER_NAME}:${HTTPS_PORT}/login" >/dev/null 2>&1
}
wait_health() {
  local attempt
  for attempt in $(seq 1 120); do
    [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == active ]] || {
      sleep 1
      continue
    }
    if api_health && ui_health; then return 0; fi
    sleep 1
  done
  return 1
}
verify_live_database() {
  local quick foreign tables admins primary
  [[ -f "$database_path" && ! -L "$database_path" ]] || return 1
  quick="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA quick_check;' 2>/dev/null)" || return 1
  [[ "$quick" == ok ]] || return 1
  foreign="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA foreign_key_check;' 2>/dev/null)" || return 1
  [[ -z "$foreign" ]] || return 1
  tables="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || return 1
  [[ "$tables" == 4 ]] || return 1
  admins="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$admins" =~ ^[0-9]+$ && "$admins" -ge 1 ]] || return 1
  primary="$(timeout -k 5 30 sqlite3 -readonly "$database_path" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || return 1
  [[ "$primary" == 1 ]] || return 1
  return 0
}
verify_activated_state() {
  local active_state pid process_exe
  [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$new_release" ]] || return 1
  [[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$new_unit_sha" ]] || return 1
  [[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$old_config_sha" ]] || return 1
  [[ "$(systemctl show euryphos.service --property=LoadState --value 2>/dev/null || true)" == loaded ]] || return 1
  [[ "$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)" == "$enabled_expected" ]] || return 1
  active_state="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
  pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
  if [[ "$service_was_active" == active ]]; then
    [[ "$active_state" == active && "$pid" =~ ^[1-9][0-9]*$ ]] || return 1
    process_exe="$(readlink -f -- "/proc/$pid/exe" 2>/dev/null || true)"
    [[ "$process_exe" == "$new_release/euryphos-server" ]] || return 1
  else
    [[ "$active_state" == inactive && "$pid" == 0 ]] || return 1
  fi
  verify_live_database
}

rollback_activation() {
  local db_temp db_quick db_foreign db_version wal_path shm_path
  if [[ "$service_was_active" == active ]]; then
    timeout -k 5 45 systemctl stop euryphos.service >/dev/null 2>&1 || {
      [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == inactive ]] || return 1
    }
  else
    [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == inactive ]] || return 1
  fi
  [[ "$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)" == 0 ]] || return 1
  atomic_link "$old_release" || return 1

  install -o root -g root -m 0644 -- "$rollback_inputs/euryphos.service" "${unit_file}.rollback.$nonce" || return 1
  [[ "$(sha256sum -- "${unit_file}.rollback.$nonce" | awk '{print $1}')" == "$old_unit_sha" ]] || return 1
  mv -Tf -- "${unit_file}.rollback.$nonce" "$unit_file" || return 1

  install -o root -g root -m 0600 -- "$rollback_inputs/euryphos.env" "${config_file}.rollback.$nonce" || return 1
  [[ "$(sha256sum -- "${config_file}.rollback.$nonce" | awk '{print $1}')" == "$old_config_sha" ]] || return 1
  mv -Tf -- "${config_file}.rollback.$nonce" "$config_file" || return 1

  wal_path="${database_path}-wal"
  shm_path="${database_path}-shm"
  [[ ! -L "$wal_path" && ! -L "$shm_path" ]] || return 1
  if [[ -e "$wal_path" ]]; then
    [[ -f "$wal_path" && "$(stat -c '%U:%G' -- "$wal_path")" == euryphos:euryphos ]] || return 1
  fi
  if [[ -e "$shm_path" ]]; then
    [[ -f "$shm_path" && "$(stat -c '%U:%G' -- "$shm_path")" == euryphos:euryphos ]] || return 1
  fi
  db_temp="${database_path}.rollback.$nonce"
  [[ ! -e "$db_temp" && ! -L "$db_temp" ]] || return 1
  install -o euryphos -g euryphos -m 0600 -- "$backup_path" "$db_temp" || return 1
  [[ "$(sha256sum -- "$db_temp" | awk '{print $1}')" == "$backup_sha" ]] || return 1
  sync -f "$db_temp" || return 1
  rm -f -- "$wal_path" "$shm_path" || return 1
  mv -Tf -- "$db_temp" "$database_path" || return 1
  sync -f "$(dirname -- "$database_path")" || return 1
  db_quick="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA quick_check;' 2>/dev/null)" || return 1
  [[ "$db_quick" == ok ]] || return 1
  db_foreign="$(timeout -k 5 300 sqlite3 -readonly "$database_path" 'PRAGMA foreign_key_check;' 2>/dev/null)" || return 1
  [[ -z "$db_foreign" ]] || return 1
  db_version="$(timeout -k 5 30 sqlite3 -readonly "$database_path" 'PRAGMA user_version;' 2>/dev/null)" || return 1
  [[ "$db_version" == "$old_user_version" ]] || return 1
  systemctl daemon-reload || return 1
  [[ "$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)" == "$enabled_expected" ]] || return 1

  if [[ "$service_was_active" == active ]]; then
    systemctl start euryphos.service || return 1
    wait_health || return 1
  else
    [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == inactive ]] || return 1
    [[ "$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)" == 0 ]] || return 1
  fi
  [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$old_release" ]] || return 1
  [[ "$(sha256sum -- "$unit_file" | awk '{print $1}')" == "$old_unit_sha" ]] || return 1
  [[ "$(sha256sum -- "$config_file" | awk '{print $1}')" == "$old_config_sha" ]] || return 1
  return 0
}

activation_mutated=0
api_state=not_checked
ui_state=not_checked
transaction_state=rollback_failed
failure_reason=activation_failed

if atomic_link "$new_release"; then
  activation_mutated=1
else
  # mv may have switched current before a later fsync/verification failed.
  if [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$new_release" ]]; then
    activation_mutated=1
    failure_reason=release_link_switch_durability_failed
  else
    failure_reason=release_link_switch_failed
  fi
fi

if [[ "$activation_mutated" -eq 1 ]]; then
  unit_tmp="${unit_file}.activate.$nonce"
  if install -o root -g root -m 0644 -- "$new_release/euryphos.service" "$unit_tmp" &&
     [[ "$(sha256sum -- "$unit_tmp" | awk '{print $1}')" == "$new_unit_sha" ]] &&
     mv -Tf -- "$unit_tmp" "$unit_file" &&
     systemctl daemon-reload; then
    if [[ "$service_was_active" == active ]]; then
      if systemctl start euryphos.service && wait_health; then
        api_state=passed
        ui_state=passed
        if verify_activated_state; then
          transaction_state=activated_running
          failure_reason=none
        else
          failure_reason=sqlite_post_activation_check_failed
        fi
      else
        failure_reason=service_or_health_check_failed
      fi
    else
      if verify_activated_state; then
        transaction_state=activated_inactive
        failure_reason=none
        api_state=not_run_service_was_inactive
        ui_state=not_run_service_was_inactive
      else
        failure_reason=originally_inactive_service_state_changed
      fi
    fi
  else
    failure_reason=systemd_unit_or_reload_failed
  fi
fi

if [[ "$transaction_state" != activated_running && "$transaction_state" != activated_inactive ]]; then
  if [[ "$activation_mutated" -eq 1 ]]; then
    if rollback_activation; then
      transaction_state=rolled_back
    else
      transaction_state=rollback_failed
    fi
  else
    # Quiescence has already stopped an originally active service. Even if
    # the current symlink never changed, restore that original service state.
    if [[ "$service_was_active" == active ]]; then
      if [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$old_release" ]] &&
         [[ "$(sha256sum -- "$unit_file" 2>/dev/null | awk '{print $1}')" == "$old_unit_sha" ]] &&
         [[ "$(sha256sum -- "$config_file" 2>/dev/null | awk '{print $1}')" == "$old_config_sha" ]] &&
         systemctl start euryphos.service && wait_health &&
         [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$old_release" ]] &&
         [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == active ]]; then
        restored_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
        restored_exe=""
        if [[ "$restored_pid" =~ ^[1-9][0-9]*$ ]]; then
          restored_exe="$(readlink -f -- "/proc/$restored_pid/exe" 2>/dev/null || true)"
        fi
        if [[ "$restored_exe" == "$old_release/euryphos-server" ]] && verify_live_database; then
          transaction_state=not_activated
        else
          failure_reason=original_service_restore_failed
          transaction_state=rollback_failed
        fi
      else
        failure_reason=original_service_restore_failed
        transaction_state=rollback_failed
      fi
    elif [[ "$(readlink -f -- "$current_link" 2>/dev/null || true)" == "$old_release" ]] &&
         [[ "$(sha256sum -- "$unit_file" 2>/dev/null | awk '{print $1}')" == "$old_unit_sha" ]] &&
         [[ "$(sha256sum -- "$config_file" 2>/dev/null | awk '{print $1}')" == "$old_config_sha" ]] &&
         [[ "$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)" == inactive ]] &&
         [[ "$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)" == 0 ]] &&
         verify_live_database; then
      transaction_state=not_activated
    else
      failure_reason=original_inactive_state_restore_failed
      transaction_state=rollback_failed
    fi
  fi
fi

current_path="$(readlink -f -- "$current_link" 2>/dev/null || true)"
service_active="$(systemctl show euryphos.service --property=ActiveState --value 2>/dev/null || true)"
service_pid="$(systemctl show euryphos.service --property=MainPID --value 2>/dev/null || true)"
service_enabled="$(systemctl show euryphos.service --property=UnitFileState --value 2>/dev/null || true)"
database_size="$(stat -c '%s' -- "$database_path" 2>/dev/null || printf '0')"
database_sha="$(sha256sum -- "$database_path" 2>/dev/null | awk '{print $1}' || true)"
database_user_version="$(timeout -k 5 30 sqlite3 -readonly "$database_path" 'PRAGMA user_version;' 2>/dev/null || printf '0')"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_STATE__=%s\n' "$transaction_state"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_FAILURE__=%s\n' "$failure_reason"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_CURRENT_PATH__=%s\n' "$current_path"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_VERSION__=%s\n' "$(cat -- "$current_path/VERSION" 2>/dev/null || true)"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_SERVICE_ACTIVE__=%s\n' "$service_active"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_SERVICE_PID__=%s\n' "$service_pid"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_SERVICE_ENABLED__=%s\n' "$service_enabled"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_DB_PATH__=%s\n' "$database_path"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_DB_SIZE__=%s\n' "$database_size"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_DB_SHA256__=%s\n' "$database_sha"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_SQLITE_USER_VERSION__=%s\n' "$database_user_version"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_API_HEALTH__=%s\n' "$api_state"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_UI_HEALTH__=%s\n' "$ui_state"
printf '__EURYPHOS_ACTIVATION_TRANSACTION_AT__=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"`

type existingOperationActivationTransactionReceiptPayload struct {
	Outcome               string
	CurrentReleasePath    string
	CurrentReleaseVersion string
	ServiceActiveState    string
	ServiceMainPID        uint64
	ServiceEnabledState   string
	DatabasePath          string
	DatabaseSizeBytes     uint64
	DatabaseSHA256        string
	SQLiteUserVersion     uint64
	APIHealth             string
	UIHealth              string
	PublishedAt           time.Time
}

// calculateExistingOperationActivationTransactionReceiptDigest calculates the digest of a verified activation transaction receipt.
func calculateExistingOperationActivationTransactionReceiptDigest(
	operation setupOperation,
	receipt existingOperationActivationTransactionReceipt,
) (string, error) {
	record := operation.ExistingOperation
	if operation.Kind != "existing_operation" || record == nil ||
		record.ActivationBaseline == nil || record.ServiceQuiescedAt == nil ||
		record.RollbackInputsAt == nil || record.FinalRollbackBackupAt == nil ||
		record.FinalRollbackOffHostVerifiedAt == nil ||
		!setupPlanDigestPattern.MatchString(record.ServiceQuiescenceReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.RollbackInputsReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.FinalRollbackBackupReceiptSHA256) ||
		!setupPlanDigestPattern.MatchString(record.FinalRollbackOffHostSHA256) ||
		!setupPlanDigestPattern.MatchString(record.PublishedReceiptSHA256) ||
		receipt.PublishedAt.IsZero() ||
		receipt.DatabasePath != record.ActivationBaseline.DatabasePath ||
		receipt.ServiceEnabledState != record.ActivationBaseline.ServiceEnabledState ||
		receipt.CurrentReleasePath != record.PublishedReleasePath &&
			receipt.State != "rolled_back" &&
			receipt.State != "not_activated" &&
			receipt.State != "rollback_failed" {
		return "", errors.New("activation transaction receipt is not bound to completed release and recovery prerequisites")
	}
	if receipt.State != "activated_running" && receipt.State != "activated_inactive" &&
		receipt.State != "rolled_back" && receipt.State != "not_activated" && receipt.State != "rollback_failed" {
		return "", errors.New("activation transaction outcome is invalid")
	}
	if receipt.CurrentReleasePath != record.PublishedReleasePath &&
		receipt.CurrentReleasePath != record.ActivationBaseline.PreviousReleasePath {
		return "", errors.New("activation transaction current release is neither the published nor original release")
	}
	if !setupPlanDigestPattern.MatchString(receipt.DatabaseSHA256) || receipt.DatabaseSizeBytes == 0 ||
		(receipt.ServiceActiveState != "active" && receipt.ServiceActiveState != "inactive") ||
		(receipt.ServiceActiveState == "active" && receipt.ServiceMainPID == 0) ||
		(receipt.ServiceActiveState == "inactive" && receipt.ServiceMainPID != 0) {
		return "", errors.New("activation transaction receipt has invalid service or database state")
	}
	if receipt.State == "activated_running" && (receipt.CurrentReleasePath != record.PublishedReleasePath ||
		receipt.CurrentReleaseVersion != record.PublishedVersion ||
		receipt.ServiceActiveState != "active" || receipt.APIHealth != "passed" || receipt.UIHealth != "passed") {
		return "", errors.New("activated-running receipt does not prove the target release and health checks")
	}
	if receipt.State == "activated_inactive" && (receipt.CurrentReleasePath != record.PublishedReleasePath ||
		receipt.CurrentReleaseVersion != record.PublishedVersion ||
		receipt.ServiceActiveState != "inactive" || receipt.APIHealth != "not_run_service_was_inactive" ||
		receipt.UIHealth != "not_run_service_was_inactive") {
		return "", errors.New("activated-inactive receipt does not preserve the original inactive state")
	}
	if receipt.State == "rolled_back" && (receipt.CurrentReleasePath != record.ActivationBaseline.PreviousReleasePath ||
		receipt.CurrentReleaseVersion != record.ActivationBaseline.PreviousReleaseVersion ||
		receipt.ServiceActiveState != record.ActivationBaseline.ServiceActiveState ||
		receipt.ServiceEnabledState != record.ActivationBaseline.ServiceEnabledState ||
		receipt.SQLiteUserVersion != record.ActivationBaseline.SQLiteUserVersion) {
		return "", errors.New("rolled-back receipt does not match the original deployment state")
	}
if receipt.State == "not_activated" && (receipt.CurrentReleasePath != record.ActivationBaseline.PreviousReleasePath ||
		receipt.CurrentReleaseVersion != record.ActivationBaseline.PreviousReleaseVersion ||
		receipt.ServiceActiveState != record.ActivationBaseline.ServiceActiveState ||
		receipt.ServiceEnabledState != record.ActivationBaseline.ServiceEnabledState ||
		receipt.SQLiteUserVersion != record.ActivationBaseline.SQLiteUserVersion) {
		return "", errors.New("not-activated receipt does not preserve the original deployment state")
	}
	payload := existingOperationActivationTransactionDigestPayload{
		OperationID: operation.ID,
		Target: operation.Target,
		ManifestSHA256: operation.ManifestSHA256,
		LiveIdentitySHA256: operation.LiveIdentitySHA256,
		ActivationBaselineSHA: record.ActivationBaseline.Digest,
		ExecutionPreflightSHA: record.ActivationExecutionPreflightSHA256,
		QuiescenceReceiptSHA: record.ServiceQuiescenceReceiptSHA256,
		RollbackInputsSHA: record.RollbackInputsReceiptSHA256,
		FinalBackupSHA: record.FinalRollbackBackupSHA256,
		FinalBackupName: record.FinalRollbackBackupName,
		FinalBackupOffHostSHA: record.FinalRollbackOffHostSHA256,
		FinalBackupDestination: record.FinalRollbackOffHostDestination,
		PublishedReceiptSHA: record.PublishedReceiptSHA256,
		Outcome: receipt.State,
		FailureReason: receipt.FailureReason,
		CurrentReleasePath: receipt.CurrentReleasePath,
		CurrentReleaseVersion: receipt.CurrentReleaseVersion,
		ServiceActiveState: receipt.ServiceActiveState,
		ServiceMainPID: receipt.ServiceMainPID,
		ServiceEnabledState: receipt.ServiceEnabledState,
		DatabasePath: receipt.DatabasePath,
		DatabaseSizeBytes: receipt.DatabaseSizeBytes,
		DatabaseSHA256: receipt.DatabaseSHA256,
		SQLiteUserVersion: receipt.SQLiteUserVersion,
		APIHealth: receipt.APIHealth,
		UIHealth: receipt.UIHealth,
		PublishedAt: receipt.PublishedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode activation transaction receipt: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// parseExistingOperationActivationTransactionOutput parses and validates the remote activation transaction output.
func parseExistingOperationActivationTransactionOutput(
	output string,
	operation setupOperation,
) (existingOperationActivationTransactionReceipt, error) {
	var receipt existingOperationActivationTransactionReceipt
	if len(output) == 0 || len(output) > existingOperationActivationTransactionOutput {
		return receipt, errors.New("activation transaction response is empty or exceeds its bound")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 && strings.HasPrefix(parts[0], "__EURYPHOS_ACTIVATION_TRANSACTION_") {
			if _, duplicate := fields[parts[0]]; duplicate {
				return receipt, errors.New("activation transaction returned duplicate metadata")
			}
			fields[parts[0]] = parts[1]
		}
	}
	value := func(name string) string { return fields["__EURYPHOS_ACTIVATION_TRANSACTION_"+name+"__"] }
	receipt.State = value("STATE")
	receipt.FailureReason = value("FAILURE")
	if len(receipt.FailureReason) == 0 || len(receipt.FailureReason) > 64 ||
		strings.Trim(receipt.FailureReason, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
		return receipt, errors.New("activation transaction returned an invalid failure classification")
	}
	if (receipt.State == "activated_running" || receipt.State == "activated_inactive") && receipt.FailureReason != "none" {
		return receipt, errors.New("successful activation returned a failure classification")
	}
	if receipt.State != "activated_running" && receipt.State != "activated_inactive" && receipt.FailureReason == "none" {
		return receipt, errors.New("unsuccessful activation returned no failure classification")
	}
	receipt.CurrentReleasePath = value("CURRENT_PATH")
	receipt.CurrentReleaseVersion = value("VERSION")
	receipt.ServiceActiveState = value("SERVICE_ACTIVE")
	pid, err := strconv.ParseUint(value("SERVICE_PID"), 10, 32)
	if err != nil {
		return receipt, errors.New("activation transaction returned an invalid service PID")
	}
	receipt.ServiceMainPID = pid
	receipt.ServiceEnabledState = value("SERVICE_ENABLED")
	receipt.DatabasePath = value("DB_PATH")
	receipt.DatabaseSizeBytes, err = strconv.ParseUint(value("DB_SIZE"), 10, 64)
	if err != nil || receipt.DatabaseSizeBytes == 0 {
		return receipt, errors.New("activation transaction returned an invalid database size")
	}
	receipt.DatabaseSHA256 = value("DB_SHA256")
	if !setupPlanDigestPattern.MatchString(receipt.DatabaseSHA256) {
		return receipt, errors.New("activation transaction returned an invalid database checksum")
	}
	receipt.SQLiteUserVersion, err = strconv.ParseUint(value("SQLITE_USER_VERSION"), 10, 32)
	if err != nil {
		return receipt, errors.New("activation transaction returned an invalid SQLite user_version")
	}
	receipt.APIHealth = value("API_HEALTH")
	receipt.UIHealth = value("UI_HEALTH")
	receipt.PublishedAt, err = time.Parse(time.RFC3339Nano, value("AT"))
	if err != nil {
		return receipt, errors.New("activation transaction returned an invalid timestamp")
	}
	if receipt.DatabasePath != operation.ExistingOperation.ActivationBaseline.DatabasePath {
		return receipt, errors.New("activation transaction returned a different configured SQLite path")
	}
	return receipt, nil
}

// buildExistingOperationActivationTransactionCommand builds the remote command for the activation transaction.
func buildExistingOperationActivationTransactionCommand(
	operation setupOperation,
	files []existingOperationPayloadFile,
	nonce string,
	useSudo bool,
) (string, error) {
	if operation.Kind != "existing_operation" || operation.ExistingOperation == nil ||
		operation.Status != setupOperationApproved || operation.RequiresInspection ||
		operation.ExistingOperation.ActivationBaseline == nil ||
		operation.ExistingOperation.ActivationExecutionPreflightAt == nil ||
		!setupPlanDigestPattern.MatchString(operation.ExistingOperation.ActivationExecutionPreflightSHA256) ||
		!successfulExistingOperationStep(operation, "activation_execution_preflight") ||
		operation.ExistingOperation.ServiceQuiescedAt == nil ||
		operation.ExistingOperation.RollbackInputsAt == nil ||
		operation.ExistingOperation.FinalRollbackBackupAt == nil ||
		operation.ExistingOperation.FinalRollbackOffHostVerifiedAt == nil ||
		operation.ExistingOperation.ActivationTransactionAt != nil ||
		!successfulExistingOperationStep(operation, "service_quiescence") ||
		!successfulExistingOperationStep(operation, "rollback_inputs_capture") ||
		!successfulExistingOperationStep(operation, "final_recovery_snapshot") ||
		!successfulExistingOperationStep(operation, "final_recovery_offhost_verification") ||
		!successfulExistingOperationStep(operation, "release_publication") ||
		!existingOperationStageNoncePattern.MatchString(nonce) {
		return "", errors.New("approved operation has not completed the required activation and rollback prerequisites")
	}
	manifestDigest, err := calculateExistingOperationPayloadManifestDigest(files)
	if err != nil {
		return "", err
	}
	record := operation.ExistingOperation
	if manifestDigest != record.PayloadManifestSHA256 ||
		manifestDigest != record.PublishedManifestSHA256 ||
		record.PublishedReleasePath != existingOperationReleaseRoot+"/"+existingOperationVersionDirectoryName(
			record.Artifact.VersionTag, record.Artifact.AssetSHA256,
		) {
		return "", errors.New("the exact published release file manifest does not match the saved payload")
	}
	byName := make(map[string]existingOperationPayloadFile, len(files))
	for _, file := range files {
		byName[file.Name] = file
	}
	server, okServer := byName["euryphos-server"]
	unit, okUnit := byName["euryphos.service"]
	license, okLicense := byName["LICENSE"]
	version, okVersion := byName["VERSION"]
	if !okServer || !okUnit || !okLicense || !okVersion {
		return "", errors.New("published release is missing a required package file")
	}
	baseline := record.ActivationBaseline
	args := []string{
		operation.ID,
		baseline.PreviousReleasePath,
		baseline.PreviousBinarySHA256,
		record.PublishedReleasePath,
		record.PublishedVersion,
		strconv.FormatUint(server.SizeBytes, 10), server.SHA256,
		strconv.FormatUint(unit.SizeBytes, 10), unit.SHA256,
		strconv.FormatUint(license.SizeBytes, 10), license.SHA256,
		strconv.FormatUint(version.SizeBytes, 10), version.SHA256,
		baseline.ServiceUnitSHA256, baseline.ConfigSHA256,
		record.RollbackInputsPath,
		record.FinalRollbackBackupName,
		strconv.FormatUint(record.FinalRollbackBackupSizeBytes, 10),
		record.FinalRollbackBackupSHA256,
		baseline.DatabasePath,
		strconv.FormatUint(baseline.SQLiteUserVersion, 10),
		baseline.ServiceActiveState,
		baseline.ServiceEnabledState,
		nonce,
	}
	quoted := make([]string, len(args))
	for i, value := range args {
		quoted[i] = existingOperationShellQuote(value)
	}
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s -- " + strings.Join(quoted, " ") + " <<'EURYPHOS_ACTIVATION_TRANSACTION'\n" +
		existingOperationActivationTransactionScript + "\nEURYPHOS_ACTIVATION_TRANSACTION", nil
}

// runExistingOperationActivationTransaction executes the remote deployment activation transaction.
func runExistingOperationActivationTransaction(
	client *ssh.Client,
	operation setupOperation,
	files []existingOperationPayloadFile,
	nonce string,
	useSudo bool,
) (existingOperationActivationTransactionReceipt, error) {
	command, err := buildExistingOperationActivationTransactionCommand(operation, files, nonce, useSudo)
	if err != nil {
		return existingOperationActivationTransactionReceipt{}, err
	}
	output, err := remoteOutputWithTimeout(client, command, existingOperationActivationTransactionTimeout, existingOperationActivationTransactionOutput)
	if err != nil {
		return existingOperationActivationTransactionReceipt{}, fmt.Errorf("run journaled Euryphos activation/rollback transaction: %w", err)
	}
	receipt, err := parseExistingOperationActivationTransactionOutput(output, operation)
	if err != nil {
		return existingOperationActivationTransactionReceipt{}, err
	}
	return receipt, nil
}
