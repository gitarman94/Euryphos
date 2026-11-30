#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

OWNER="gitarman94"
REPO="Euryphos"
API="https://api.github.com/repos/${OWNER}/${REPO}"
INSTALL_ROOT="/opt/euryphos"
RELEASES_DIR="${INSTALL_ROOT}/releases"
CURRENT_LINK="${INSTALL_ROOT}/current"
CONFIG_DIR="/etc/euryphos"
ENV_FILE="${CONFIG_DIR}/euryphos.env"
DATA_DIR="/var/lib/euryphos"
BACKUP_DIR="${DATA_DIR}/backups"
MANIFEST_DIR="${DATA_DIR}/deployment"
MANIFEST_FILE="${MANIFEST_DIR}/manifest.json"
SERVICE="euryphos.service"
MODE="${1:-install}"
INSTALLER_REVISION="2026-11-30.1"

log() { printf '[euryphos] %s\n' "$*"; }
die() { printf '[euryphos] ERROR: %s\n' "$*" >&2; exit 1; }

upgrade_installation() {
  local archive="${EURYPHOS_SOURCE_ARCHIVE_PATH:-}" archive_sha="${EURYPHOS_SOURCE_ARCHIVE_SHA256:-}" source_sha="${EURYPHOS_SOURCE_SHA:-}"
  local schema_version="${EURYPHOS_SOURCE_SCHEMA_VERSION:-}" operation_id="${EURYPHOS_UPGRADE_OPERATION_ID:-}"
  local active_state enabled_state old_target db_path db_schema api_addr ui_addr
  local api_port ui_port api_host ui_host api_probe_host ui_probe_host api_probe_base ui_probe_base
  local tmp_dir="" source_dir stage_dir new_release version archive_root member required
  local go_version go_major go_minor arch backup_root backup_path backup_sha version_check healthy=0
  local attempt current_state current_enabled rollback_failed=0 rollback_healthy=0 service_stopped=0 snapshot_complete=0 committed=0
  local temp_link VERSION STAGED_MANIFEST_FILE="" restore_tmp
  [[ "$EUID" -eq 0 ]] || die "Setup upgrade must run as root."
  [[ -d /run/systemd/system ]] || die "systemd is not running."
  [[ "${EURYPHOS_CONFIRM_UPGRADE:-}" == "1" ]] || die "Explicit Setup upgrade approval is required."
  [[ "$source_sha" =~ ^[[:xdigit:]]{40}$ && "$archive_sha" =~ ^[[:xdigit:]]{64}$ ]] || die "Pinned source or archive checksum is invalid."
  [[ "$schema_version" =~ ^[0-9]+$ && "$operation_id" =~ ^[[:xdigit:]]{32}$ ]] || die "Pinned schema version or operation ID is invalid."
  [[ "$archive" == /tmp/euryphos-setup-upgrade-*.tar.gz && -f "$archive" && ! -L "$archive" && -s "$archive" ]] || die "The transferred pinned source archive is missing or unsafe."
  for required in jq sqlite3 curl systemctl su runuser sha256sum awk stat readlink mktemp tar gzip go flock cmp; do
    command -v "$required" >/dev/null 2>&1 || die "Required upgrade utility is missing: $required. Packages are not installed automatically."
  done
  getent passwd euryphos >/dev/null 2>&1 || die "The Euryphos service account is missing."
  [[ -d "$INSTALL_ROOT" && ! -L "$INSTALL_ROOT" && -d "$RELEASES_DIR" && ! -L "$RELEASES_DIR" ]] || die "Managed release directories are missing or unsafe."
  [[ -L "$CURRENT_LINK" ]] || die "Active release link is missing or unsafe."
  old_target="$(readlink -e -- "$CURRENT_LINK" 2>/dev/null || true)"
  [[ "$old_target" == "$RELEASES_DIR/"* && -x "$old_target/euryphos-server" && -s "$old_target/VERSION" && -s "$old_target/euryphos.service" ]] || die "Active release identity is not safe."
  [[ -f "$ENV_FILE" && ! -L "$ENV_FILE" && -s "$ENV_FILE" && -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" && -s "$MANIFEST_FILE" ]] || die "Existing configuration or manifest is missing or unsafe."
  [[ -f "/etc/systemd/system/$SERVICE" && ! -L "/etc/systemd/system/$SERVICE" ]] || die "Installed systemd unit is missing or unsafe."
  [[ -d "$BACKUP_DIR" && ! -L "$BACKUP_DIR" && -d "$DATA_DIR" && ! -L "$DATA_DIR" ]] || die "Managed data or backup path is unsafe."
  [[ -d /run/lock && ! -L /run/lock ]] || die "The system lock directory is missing or unsafe."
  exec 9>/run/lock/euryphos-setup-upgrade.lock
  flock -n 9 || die "Another Euryphos Setup upgrade is already running on this host."
  jq -e 'type == "object" and .schema_version == 1 and .profile == "single-node-sqlite" and (.nodes | type == "array" and length == 1) and (.master_node_id as $master | any(.nodes[]; .id == $master))' "$MANIFEST_FILE" >/dev/null 2>&1 || die "Upgrade supports only a valid single-node SQLite Master."
  active_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
  [[ "$active_state" == "active" || "$active_state" == "inactive" ]] || die "Service must be active or inactive before upgrade; found '$active_state'."
  enabled_state="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
  [[ "$enabled_state" == "enabled" || "$enabled_state" == "disabled" ]] || die "Service enablement must be enabled or disabled; found '$enabled_state'."
  go_version="$(go env GOVERSION 2>/dev/null || true)"
  [[ "$go_version" =~ ^go[0-9]+\.[0-9]+ ]] || die "Could not determine the installed Go version."
  go_major="$(printf '%s' "$go_version" | sed -E 's/^go([0-9]+)\..*/\1/')"
  go_minor="$(printf '%s' "$go_version" | sed -E 's/^go[0-9]+\.([0-9]+).*/\1/')"
  (( go_major > 1 || (go_major == 1 && go_minor >= 23) )) || die "Upgrade requires Go 1.23 or later; found $go_version."

  db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" {count++; value=substr($0,index($0,"=")+1)} END {if (count>1) exit 42; print value}' "$ENV_FILE")" || die "Duplicate SQLite path settings exist."
  db_path="$(printf '%s' "$db_path" | sed -e 's/^"//' -e 's/"$//')"
  [[ -n "$db_path" ]] || db_path="$DATA_DIR/euryphos.db"
  [[ "$db_path" == "$DATA_DIR/"* && "$db_path" != *"'"* && "$db_path" != *" "* && -f "$db_path" && ! -L "$db_path" && -s "$db_path" ]] || die "Configured SQLite database is missing or outside managed data."
  [[ "$(readlink -e -- "$db_path" 2>/dev/null || true)" == "$db_path" ]] || die "SQLite database path resolves through a symlink."
  [[ "$(sqlite3 -readonly "$db_path" 'PRAGMA quick_check;' 2>/dev/null || true)" == "ok" ]] || die "SQLite quick_check failed."
  db_schema="$(sqlite3 -readonly "$db_path" 'SELECT COALESCE(MAX(version),0) FROM schema_migrations;' 2>/dev/null || printf '0')"
  [[ "$db_schema" =~ ^[0-9]+$ ]] || die "Could not read the current schema version."
  (( db_schema <= schema_version )) || die "Live schema is newer than the pinned source; downgrade is blocked."

  api_addr="$(awk -F= '$1=="EURYPHOS_API_LISTEN"{count++;value=substr($0,index($0,"=")+1)} END{if(count>1)exit 42;gsub(/^"|"$/,"",value);print value}' "$ENV_FILE")" || die "Duplicate API listener settings exist."
  ui_addr="$(awk -F= '$1=="EURYPHOS_LISTEN"{count++;value=substr($0,index($0,"=")+1)} END{if(count>1)exit 42;gsub(/^"|"$/,"",value);print value}' "$ENV_FILE")" || die "Duplicate UI listener settings exist."
  [[ -n "$api_addr" ]] || api_addr=":80"
  [[ -n "$ui_addr" ]] || ui_addr=":8080"
  api_port="$(printf '%s' "$api_addr" | awk -F: '{print $NF}')"
  ui_port="$(printf '%s' "$ui_addr" | awk -F: '{print $NF}')"
  [[ "$api_port" =~ ^[0-9]{1,5}$ && "$api_port" -gt 0 && "$api_port" -le 65535 ]] || die "API port is invalid."
  [[ "$ui_port" =~ ^[0-9]{1,5}$ && "$ui_port" -gt 0 && "$ui_port" -le 65535 ]] || die "UI port is invalid."
  api_host="$(printf '%s' "$api_addr" | sed 's/:[^:]*$//;s/^\[//;s/\]$//')"
  ui_host="$(printf '%s' "$ui_addr" | sed 's/:[^:]*$//;s/^\[//;s/\]$//')"
  for required in "$api_host" "$ui_host"; do [[ "$required" =~ ^[A-Za-z0-9._:-]*$ ]] || die "Unsupported listener bind address."; done
  api_probe_host="$api_host"; ui_probe_host="$ui_host"
  case "$api_probe_host" in ""|"0.0.0.0"|"::") api_probe_host="127.0.0.1";; esac
  case "$ui_probe_host" in ""|"0.0.0.0"|"::") ui_probe_host="127.0.0.1";; esac
  [[ "$api_probe_host" != *:* ]] || api_probe_host="[$api_probe_host]"
  [[ "$ui_probe_host" != *:* ]] || ui_probe_host="[$ui_probe_host]"
  api_probe_base="http://$api_probe_host:$api_port"; ui_probe_base="http://$ui_probe_host:$ui_port"

  restore_upgrade_file() {
    local source="$1" destination="$2" directory base
    directory="$(dirname "$destination")"
    base="$(basename "$destination")"
    restore_tmp="$(mktemp "$directory/.$base.upgrade-rollback.XXXXXX")" || return 1
    if ! cp -a -- "$source" "$restore_tmp"; then
      rm -f -- "$restore_tmp"
      return 1
    fi
    if ! mv -f -- "$restore_tmp" "$destination"; then
      rm -f -- "$restore_tmp"
      return 1
    fi
    return 0
  }

  upgrade_rollback() {
    set +e
    log "Restoring prior release and server configuration; the live database will not be overwritten."
    if ! systemctl stop "$SERVICE" >/dev/null 2>&1; then
      rollback_failed=1
      printf '__EURYPHOS_UPGRADE_ROLLBACK__=incomplete\n'
      log "ERROR: could not stop the candidate service; the active release link and configuration were not changed by rollback."
      set -e
      return 0
    fi
    current_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
    case "$current_state" in inactive|failed|dead) ;; *)
      rollback_failed=1
      printf '__EURYPHOS_UPGRADE_ROLLBACK__=incomplete\n'
      log "ERROR: candidate service state '$current_state' is not stopped; refusing to switch the active release link."
      set -e
      return 0
    esac
    temp_link="$CURRENT_LINK.rollback.${BASHPID}"; rm -f "$temp_link"
    ln -s "$old_target" "$temp_link" && mv -Tf "$temp_link" "$CURRENT_LINK" || rollback_failed=1
    restore_upgrade_file "$backup_path/euryphos.env" "$ENV_FILE" || rollback_failed=1
    restore_upgrade_file "$backup_path/manifest.json" "$MANIFEST_FILE" || rollback_failed=1
    restore_upgrade_file "$backup_path/euryphos.service" "/etc/systemd/system/$SERVICE" || rollback_failed=1
    systemctl daemon-reload >/dev/null 2>&1 || rollback_failed=1
    if [[ "$active_state" == "active" ]]; then
      systemctl start "$SERVICE" >/dev/null 2>&1
      for attempt in $(seq 1 60); do
        if curl -fsS --connect-timeout 2 --max-time 3 "$api_probe_base/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1 && curl -fsS --connect-timeout 2 --max-time 3 "$ui_probe_base/login" >/dev/null 2>&1; then rollback_healthy=1; break; fi
        sleep 1
      done
      [[ "$rollback_healthy" -eq 1 ]] || rollback_failed=1
    else
      current_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
      [[ "$current_state" != "active" ]] || systemctl stop "$SERVICE" >/dev/null 2>&1 || rollback_failed=1
    fi
    current_enabled="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
    [[ "$current_enabled" == "$enabled_state" ]] || rollback_failed=1
    if [[ "$rollback_failed" -eq 0 ]]; then
      printf '__EURYPHOS_UPGRADE_ROLLBACK__=application_restored_database_preserved\n'
    else
      printf '__EURYPHOS_UPGRADE_ROLLBACK__=incomplete\n'
      log "ERROR: application rollback is incomplete; backup retained at $backup_path."
    fi
    set -e
  }
  upgrade_exit_trap() {
    local status=$?
    trap - EXIT
    if [[ "$status" -ne 0 ]]; then
      if [[ "$snapshot_complete" -eq 1 && "$committed" -ne 1 ]]; then
        upgrade_rollback
      elif [[ "$service_stopped" -eq 1 && "$active_state" == "active" ]]; then
        healthy=0
        if systemctl start "$SERVICE" >/dev/null 2>&1; then
          for attempt in $(seq 1 60); do
            if curl -fsS --connect-timeout 2 --max-time 3 "$api_probe_base/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1 &&
               curl -fsS --connect-timeout 2 --max-time 3 "$ui_probe_base/login" >/dev/null 2>&1; then
              healthy=1
              break
            fi
            sleep 1
          done
        fi
        [[ "$healthy" -eq 1 ]] || log "ERROR: previous service restart after pre-activation failure did not pass API/UI health checks."
      fi
    fi
    [[ -z "$tmp_dir" ]] || rm -rf "$tmp_dir"
    if [[ -n "$stage_dir" && -d "$stage_dir" && "$stage_dir" == "$RELEASES_DIR/".* ]]; then rm -rf -- "$stage_dir"; fi
    [[ -z "$STAGED_MANIFEST_FILE" ]] || rm -f "$STAGED_MANIFEST_FILE"
    exit "$status"
  }

  tmp_dir="$(mktemp -d /var/tmp/euryphos-upgrade.XXXXXX)"
  chmod 0700 "$tmp_dir"
  trap upgrade_exit_trap EXIT
  printf '%s  %s\n' "$archive_sha" "$archive" | sha256sum -c - >/dev/null || die "Transferred source archive checksum does not match the approved plan."
  tar -tzf "$archive" > "$tmp_dir/archive.list" || die "Pinned source archive is not a valid gzip/tar archive."
  archive_root=""
  while IFS= read -r member; do
    member="$(printf '%s' "$member" | sed 's#/$##')"
    [[ -n "$member" ]] || die "Archive contains an empty path."
    case "$member" in /*|../*|*/../*|*/..|..) die "Archive contains unsafe path '$member'.";; esac
    [[ "$member" != *$'\\'* ]] || die "Archive contains unsupported path."
    if [[ -z "$archive_root" ]]; then IFS=/ read -r archive_root _ <<< "$member"; fi
    [[ "$member" == "$archive_root" || "$member" == "$archive_root/"* ]] || die "Archive contains multiple top-level directories."
  done < "$tmp_dir/archive.list"
  for required in go.mod go.sum cmd/euryphos-server/main.go deploy/euryphos.service LICENSE; do
    grep -Fxq "$archive_root/$required" "$tmp_dir/archive.list" || die "Pinned source archive is missing $required."
  done

  source_dir="$tmp_dir/source"; mkdir -m 0700 "$source_dir"
  tar --no-same-owner --no-same-permissions -xzf "$archive" --strip-components=1 -C "$source_dir" || die "Could not extract pinned source archive."
  for required in go.mod go.sum cmd/euryphos-server/main.go deploy/euryphos.service LICENSE; do [[ -f "$source_dir/$required" && ! -L "$source_dir/$required" ]] || die "Extracted source is missing safe file $required."; done
  case "$(uname -m)" in x86_64) arch="amd64";; aarch64) arch="arm64";; *) die "Unsupported server architecture.";; esac
  log "Building source commit $(printf '%.12s' "$source_sha") using $go_version."
  if ! (cd "$source_dir" && GOTOOLCHAIN=local GOMODCACHE="$tmp_dir/gomodcache" GOCACHE="$tmp_dir/gocache" CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$tmp_dir/euryphos-server" ./cmd/euryphos-server); then die "Pinned server source build failed."; fi
  version="main-$(printf '%.12s' "$source_sha")"; VERSION="$version"
  archive_prefix="$(printf '%.12s' "$archive_sha")"
  new_release="$RELEASES_DIR/$version-$archive_prefix"
  [[ ! -e "$new_release" && ! -L "$new_release" ]] || die "Candidate release path already exists; inspect a previous attempt before proceeding."
  stage_dir="$RELEASES_DIR/.$version-$archive_prefix.upgrade.$$"
  mkdir -m 0700 "$stage_dir"
  install -m 0755 "$tmp_dir/euryphos-server" "$stage_dir/euryphos-server"
  install -m 0644 "$source_dir/deploy/euryphos.service" "$stage_dir/euryphos.service"
  install -m 0644 "$source_dir/LICENSE" "$stage_dir/LICENSE"
  printf '%s\n' "$version" > "$stage_dir/VERSION"
  chown -R root:root "$stage_dir"; chmod 0755 "$stage_dir" "$stage_dir/euryphos-server"
  su -s /bin/sh euryphos -c 'test -x "$1" && test -r "$1"' sh "$stage_dir/euryphos-server" || die "Service account cannot access staged release."
  mv "$stage_dir" "$new_release" || die "Could not publish staged release."
  stage_dir=""

  backup_root="$BACKUP_DIR/upgrades"
  [[ ! -L "$backup_root" ]] || die "Upgrade backup path is a symlink."
  install -d -o root -g root -m 0700 "$backup_root"
  backup_path="$backup_root/$(date -u +%Y%m%dT%H%M%SZ)-$operation_id"
  mkdir -m 0700 "$backup_path" || die "Could not create protected upgrade snapshot."
  cp -a "$ENV_FILE" "$backup_path/euryphos.env" || die "Could not snapshot configuration."
  cp -a "$MANIFEST_FILE" "$backup_path/manifest.json" || die "Could not snapshot deployment manifest."
  cp -a "/etc/systemd/system/$SERVICE" "$backup_path/euryphos.service" || die "Could not snapshot systemd unit."
  printf '%s\n' "$old_target" > "$backup_path/previous-release"
  printf '%s\n' "$active_state" > "$backup_path/service-active-state"
  printf '%s\n' "$enabled_state" > "$backup_path/service-enabled-state"
  chmod 0700 "$backup_path"
  # The root-only directory protects the snapshot while cp -a preserves each
  # original file owner and mode for exact rollback restoration.
  cmp -s "$ENV_FILE" "$backup_path/euryphos.env" || die "Configuration snapshot verification failed."
  cmp -s "$MANIFEST_FILE" "$backup_path/manifest.json" || die "Deployment manifest snapshot verification failed."
  cmp -s "/etc/systemd/system/$SERVICE" "$backup_path/euryphos.service" || die "Systemd unit snapshot verification failed."
  [[ "$(cat "$backup_path/previous-release")" == "$old_target" ]] || die "Previous release snapshot verification failed."

  if [[ "$active_state" == "active" ]]; then
    systemctl stop "$SERVICE" || die "Could not stop Master for consistent backup."
    service_stopped=1
  fi
  [[ "$(sqlite3 -readonly "$db_path" 'PRAGMA quick_check;' 2>/dev/null || true)" == "ok" ]] || die "SQLite quick_check failed before backup."
  sqlite3 "$db_path" ".backup '$backup_path/database.sqlite'" || die "Pre-upgrade SQLite backup failed."
  [[ -s "$backup_path/database.sqlite" && "$(sqlite3 -readonly "$backup_path/database.sqlite" 'PRAGMA integrity_check;' 2>/dev/null || true)" == "ok" ]] || die "Pre-upgrade SQLite backup failed integrity_check."
  backup_sha="$(sha256sum "$backup_path/database.sqlite" | awk '{print $1}')"
  chmod 0600 "$backup_path/database.sqlite"; chown root:root "$backup_path/database.sqlite"
  printf '%s\n' "$backup_sha" > "$backup_path/database.sqlite.sha256"
  printf '%s\n' "$db_schema" > "$backup_path/database-schema-before"
  printf '__EURYPHOS_UPGRADE_BACKUP_PATH__=%s\n' "$backup_path/database.sqlite"
  printf '__EURYPHOS_UPGRADE_BACKUP_SHA256__=%s\n' "$backup_sha"
  snapshot_complete=1

  temp_link="$CURRENT_LINK.upgrade.$$"; ln -s "$new_release" "$temp_link"; mv -Tf "$temp_link" "$CURRENT_LINK" || die "Could not switch active release."
  install -o root -g root -m 0644 "$new_release/euryphos.service" "/etc/systemd/system/$SERVICE" || die "Could not install updated systemd unit."
  systemctl daemon-reload || die "systemd daemon-reload failed after release switch."
  if [[ "$active_state" == "active" ]]; then
    systemctl start "$SERVICE" || die "Upgraded Master did not start."
    for attempt in $(seq 1 120); do
      if curl -fsS --connect-timeout 2 --max-time 3 "$api_probe_base/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1 && curl -fsS --connect-timeout 2 --max-time 3 "$ui_probe_base/login" >/dev/null 2>&1; then healthy=1; break; fi
      current_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
      [[ "$current_state" != "failed" ]] || break
      sleep 1
    done
    [[ "$healthy" -eq 1 ]] || die "Upgraded Master failed API/UI health checks."
  else
    current_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
    [[ "$current_state" == "inactive" ]] || die "Previously inactive service unexpectedly became active."
  fi
  db_after="$(sqlite3 -readonly "$db_path" 'PRAGMA quick_check;' 2>/dev/null || true)"
  [[ "$db_after" == "ok" ]] || die "SQLite quick_check failed after upgrade."
  version_check="$(sqlite3 -readonly "$db_path" 'SELECT COALESCE(MAX(version),0) FROM schema_migrations;' 2>/dev/null || printf '0')"
  [[ "$version_check" =~ ^[0-9]+$ ]] || die "Could not verify database schema after upgrade."
  if [[ "$active_state" == "active" ]]; then
    [[ "$version_check" -eq "$schema_version" ]] || die "Active service did not complete the pinned database schema migration (found $version_check; expected $schema_version)."
  else
    [[ "$version_check" -eq "$db_schema" ]] || die "Previously inactive service unexpectedly changed its database schema."
    log "The service was inactive before upgrade; database migrations are deferred until the operator next starts the service."
  fi

  stage_deployment_manifest
  [[ -s "$STAGED_MANIFEST_FILE" ]] || die "Updated deployment manifest staging failed."
  chown euryphos:euryphos "$STAGED_MANIFEST_FILE"; chmod 0600 "$STAGED_MANIFEST_FILE"
  mv -f "$STAGED_MANIFEST_FILE" "$MANIFEST_FILE" || die "Could not publish updated deployment manifest."
  STAGED_MANIFEST_FILE=""
  current_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
  [[ "$current_state" == "$active_state" ]] || die "Original active/inactive state was not preserved."
  current_enabled="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
  [[ "$current_enabled" == "$enabled_state" ]] || die "Original service enablement was not preserved."

  printf '__EURYPHOS_UPGRADE_RESULT__=ok\n'
  printf '__EURYPHOS_UPGRADE_VERSION__=%s\n' "$version"
  printf '__EURYPHOS_UPGRADE_RELEASE_PATH__=%s\n' "$new_release"


  printf '__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=%s\n' "$version_check"
  printf '__EURYPHOS_UPGRADE_SERVICE_STATE__=%s\n' "$active_state"
  printf '__EURYPHOS_UPGRADE_SERVICE_ENABLED__=%s\n' "$enabled_state"
  printf '__EURYPHOS_UPGRADE_DATABASE_POLICY__=verified_backup_retained_live_database_not_replaced\n'
  committed=1
  log "Upgrade to $version completed; verified SQLite backup retained at $backup_path/database.sqlite."
}

repair_installation() {
  local active_release db_path db_parent api_addr api_port ui_addr ui_port requested_api requested_ui
  local api_host ui_host requested_api_host requested_ui_host requested_api_port requested_ui_port
  local backup_path unit_file="/etc/systemd/system/$SERVICE" active_state enabled_state final_active final_enabled
  local unit_changed=0 config_changed=0 restart_required=0 was_active=0 healthy=0 attempt
  local temp_unit config_tmp path uid gid mode sidecar listener host api_probe_host ui_probe_host
  local requested_api_probe_host requested_ui_probe_host api_probe_base ui_probe_base
  local requested_api_probe_base requested_ui_probe_base repair_snapshot_complete=0 repair_committed=0

  repair_rollback() {
    local path uid gid mode current current_enabled rollback_healthy=0 attempt rollback_failed=0
    set +e
    log "Repair failed; restoring previous configuration, systemd unit, managed-path metadata and service state."
    config_tmp="$(mktemp "$CONFIG_DIR/.euryphos.env.rollback.XXXXXX")"
    if cp -a -- "$backup_path/euryphos.env" "$config_tmp" && mv -f -- "$config_tmp" "$ENV_FILE"; then :; else
      rollback_failed=1
      log "ERROR: original environment file could not be restored."
    fi
    if [[ "$(cat "$backup_path/systemd-unit-state" 2>/dev/null)" == "present" ]]; then
      temp_unit="$(mktemp "/etc/systemd/system/.$SERVICE.rollback.XXXXXX")"
      if cp -a -- "$backup_path/euryphos.service" "$temp_unit" && mv -f -- "$temp_unit" "$unit_file"; then :; else
        rollback_failed=1
        log "ERROR: previous systemd unit could not be restored."
      fi
    else
      rm -f -- "$unit_file" || rollback_failed=1
    fi
    systemctl daemon-reload >/dev/null 2>&1 || rollback_failed=1
    while IFS=$'\t' read -r path uid gid mode; do
      [[ -n "$path" && -n "$uid" && -n "$gid" && -n "$mode" ]] || continue
      chown "$uid:$gid" -- "$path" 2>/dev/null || rollback_failed=1
      chmod "$mode" -- "$path" 2>/dev/null || rollback_failed=1
    done < "$backup_path/path-metadata.tsv"
    if [[ "$active_state" == "active" ]]; then
      if systemctl restart "$SERVICE" >/dev/null 2>&1; then
        for attempt in $(seq 1 45); do
          if curl -fsS --connect-timeout 2 --max-time 3 "$api_probe_base/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1 &&
             curl -fsS --connect-timeout 2 --max-time 3 "$ui_probe_base/login" >/dev/null 2>&1; then
            rollback_healthy=1; break
          fi
          sleep 1
        done
      fi
      [[ "$rollback_healthy" -eq 1 ]] || { rollback_failed=1; log "ERROR: prior active service failed its original API/UI health checks after rollback."; }
    else
      current="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
      [[ "$current" != "active" ]] || systemctl stop "$SERVICE" >/dev/null 2>&1 || rollback_failed=1
    fi
    current_enabled="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
    [[ "$current_enabled" == "$enabled_state" ]] || rollback_failed=1
    if [[ "$rollback_failed" -eq 0 ]]; then
      printf '__EURYPHOS_REPAIR_ROLLBACK__=ok\n'
      log "Rollback restored the prior configuration and service state. Snapshot retained at $backup_path."
    else
      printf '__EURYPHOS_REPAIR_ROLLBACK__=incomplete\n'
      log "ERROR: rollback was incomplete. Preserve $backup_path and inspect the host manually."
    fi
    set -e
  }

  repair_exit_trap() {
    local status=$?
    trap - EXIT
    if [[ "$status" -ne 0 && "$repair_snapshot_complete" -eq 1 && "$repair_committed" -ne 1 ]]; then repair_rollback; fi
    exit "$status"
  }

  [[ "$EUID" -eq 0 ]] || die "Run repair as root inside the Debian 13 server."
  for required in jq sqlite3 curl systemctl su sha256sum awk stat readlink cmp mktemp ss; do
    command -v "$required" >/dev/null 2>&1 || die "Required repair utility is missing: $required"
  done
  getent passwd euryphos >/dev/null 2>&1 || die "The Euryphos service account is missing."
  [[ -d "$INSTALL_ROOT" && ! -L "$INSTALL_ROOT" ]] || die "The managed install directory is missing or unsafe."
  [[ -d "$RELEASES_DIR" && ! -L "$RELEASES_DIR" ]] || die "The releases directory is missing or unsafe."
  [[ -L "$CURRENT_LINK" ]] || die "The active release link is missing or is not a symbolic link."
  active_release="$(readlink -e -- "$CURRENT_LINK" 2>/dev/null || true)"
  [[ -n "$active_release" && "$active_release" == "$RELEASES_DIR/"* && -d "$active_release" && ! -L "$active_release" ]] || die "The active release does not resolve inside the managed releases directory."
  [[ -f "$active_release/euryphos-server" && ! -L "$active_release/euryphos-server" && -x "$active_release/euryphos-server" ]] || die "The active server binary is missing or unsafe; repair will not replace it."
  [[ -f "$active_release/euryphos.service" && ! -L "$active_release/euryphos.service" && -s "$active_release/euryphos.service" ]] || die "The active release has no valid systemd unit."
  [[ -f "$active_release/VERSION" && ! -L "$active_release/VERSION" && -s "$active_release/VERSION" ]] || die "The active release version marker is missing."
  [[ -f "$ENV_FILE" && ! -L "$ENV_FILE" && -s "$ENV_FILE" ]] || die "The existing server configuration is missing or unsafe."
  [[ -d "$DATA_DIR" && ! -L "$DATA_DIR" ]] || die "The Euryphos data directory is missing or unsafe."
  [[ -d "$MANIFEST_DIR" && ! -L "$MANIFEST_DIR" ]] || die "The deployment manifest directory is missing or unsafe."
  [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" && -s "$MANIFEST_FILE" ]] || die "The deployment manifest is missing or unsafe."
  [[ -d "$BACKUP_DIR" && ! -L "$BACKUP_DIR" ]] || die "The Euryphos backup directory is missing or unsafe."
  jq -e 'type == "object" and .schema_version == 1 and .profile == "single-node-sqlite" and (.deployment_id | type == "string" and length > 0) and (.master_node_id | type == "string" and length > 0) and (.nodes | type == "array" and length == 1) and (.master_node_id as $master | any(.nodes[]; .id == $master))' "$MANIFEST_FILE" >/dev/null 2>&1 || die "Repair supports only a valid single-node SQLite Master manifest."

  db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { value=substr($0,index($0,"=")+1) } END { print value }' "$ENV_FILE" | sed -e 's/^"//' -e 's/"$//')"
  [[ -n "$db_path" ]] || db_path="$DATA_DIR/euryphos.db"
  [[ "$db_path" == "$DATA_DIR/"* && "$db_path" != *"'"* && "$db_path" != *$'\n'* && "$db_path" != *$'\t'* ]] || die "The SQLite path is outside managed data or has unsupported characters."
  [[ -f "$db_path" && ! -L "$db_path" && -s "$db_path" ]] || die "The configured SQLite database is missing or unsafe."
  resolved_db="$(readlink -e -- "$db_path" 2>/dev/null || true)"
  [[ "$resolved_db" == "$DATA_DIR/"* ]] || die "The SQLite database resolves outside managed data."
  db_parent="$(dirname "$resolved_db")"
  [[ -d "$db_parent" && ! -L "$db_parent" ]] || die "The SQLite database parent is missing or unsafe."
  [[ "$(sqlite3 -readonly "$resolved_db" 'PRAGMA quick_check;' 2>/dev/null || true)" == "ok" ]] || die "SQLite quick_check failed; database contents will not be changed."

  api_addr="$(awk -F= '$1 == "EURYPHOS_API_LISTEN" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) exit 42; gsub(/^"|"$/, "", value); print value }' "$ENV_FILE")" || die "Duplicate EURYPHOS_API_LISTEN entries exist."
  ui_addr="$(awk -F= '$1 == "EURYPHOS_LISTEN" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) exit 42; gsub(/^"|"$/, "", value); print value }' "$ENV_FILE")" || die "Duplicate EURYPHOS_LISTEN entries exist."
  [[ -n "$api_addr" ]] || api_addr=":80"
  [[ -n "$ui_addr" ]] || ui_addr=":8080"
  api_host="$(printf '%s' "$api_addr" | rev | cut -d: -f2- | rev)"
  ui_host="$(printf '%s' "$ui_addr" | rev | cut -d: -f2- | rev)"
  api_port="$(printf '%s' "$api_addr" | awk -F: '{print $NF}')"
  ui_port="$(printf '%s' "$ui_addr" | awk -F: '{print $NF}')"
  for listener in "$api_port" "$ui_port"; do
    [[ "$listener" =~ ^[0-9]{1,5}$ && "$listener" -gt 0 && "$listener" -le 65535 ]] || die "The existing API/UI listener configuration is invalid."
  done
  for host in "$api_host" "$ui_host"; do
    [[ "$host" =~ ^([A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+\])$ ]] || die "The existing bind address is unsupported; repair will not rewrite it."
  done
  api_probe_host="$api_host"
  ui_probe_host="$ui_host"
  case "$api_probe_host" in ""|"0.0.0.0"|"::"|"[::]") api_probe_host="127.0.0.1" ;; esac
  case "$ui_probe_host" in ""|"0.0.0.0"|"::"|"[::]") ui_probe_host="127.0.0.1" ;; esac
  if [[ "$api_probe_host" == *:* && "$api_probe_host" != \[*\] ]]; then api_probe_host="[$api_probe_host]"; fi
  if [[ "$ui_probe_host" == *:* && "$ui_probe_host" != \[*\] ]]; then ui_probe_host="[$ui_probe_host]"; fi
  api_probe_base="http://$api_probe_host:$api_port"
  ui_probe_base="http://$ui_probe_host:$ui_port"

  requested_api="$EURYPHOS_REPAIR_API_LISTEN"
  requested_ui="$EURYPHOS_REPAIR_UI_LISTEN"
  [[ -n "$requested_api" && -n "$requested_ui" ]] || die "Approved API and UI listener addresses are required."
  requested_api_host="$(printf '%s' "$requested_api" | rev | cut -d: -f2- | rev)"
  requested_ui_host="$(printf '%s' "$requested_ui" | rev | cut -d: -f2- | rev)"
  requested_api_port="$(printf '%s' "$requested_api" | awk -F: '{print $NF}')"
  requested_ui_port="$(printf '%s' "$requested_ui" | awk -F: '{print $NF}')"
  [[ "$requested_api_host" == "$api_host" && "$requested_ui_host" == "$ui_host" ]] || die "Repair may change listener ports only; bind addresses must remain unchanged."
  requested_api_probe_host="$requested_api_host"
  requested_ui_probe_host="$requested_ui_host"
  case "$requested_api_probe_host" in ""|"0.0.0.0"|"::"|"[::]") requested_api_probe_host="127.0.0.1" ;; esac
  case "$requested_ui_probe_host" in ""|"0.0.0.0"|"::"|"[::]") requested_ui_probe_host="127.0.0.1" ;; esac
  if [[ "$requested_api_probe_host" == *:* && "$requested_api_probe_host" != \[*\] ]]; then requested_api_probe_host="[$requested_api_probe_host]"; fi
  if [[ "$requested_ui_probe_host" == *:* && "$requested_ui_probe_host" != \[*\] ]]; then requested_ui_probe_host="[$requested_ui_probe_host]"; fi
  requested_api_probe_base="http://$requested_api_probe_host:$requested_api_port"
  requested_ui_probe_base="http://$requested_ui_probe_host:$requested_ui_port"
  for listener in "$requested_api_port" "$requested_ui_port"; do
    [[ "$listener" =~ ^[0-9]{1,5}$ && "$listener" -gt 0 && "$listener" -le 65535 ]] || die "Approved listener ports must be from 1 to 65535."
  done
  [[ "$requested_api_port" != "$requested_ui_port" ]] || die "API and UI listeners must use different TCP ports."
  if [[ "$requested_api_port" != "$api_port" || "$requested_ui_port" != "$ui_port" ]]; then
    ss -H -ltn > "/tmp/euryphos-repair-listeners.$$" || die "Could not inspect current TCP listeners."
    for listener in "$requested_api_port" "$requested_ui_port"; do
      if [[ "$listener" != "$api_port" && "$listener" != "$ui_port" ]] &&
         awk -v suffix=":$listener" '$4 ~ (suffix "$") { found=1 } END { exit !found }' "/tmp/euryphos-repair-listeners.$$"; then
        rm -f "/tmp/euryphos-repair-listeners.$$"
        die "Requested listener port $listener is already in use."
      fi
    done
    rm -f "/tmp/euryphos-repair-listeners.$$"
  fi

  [[ ! -L "$unit_file" && ( ! -e "$unit_file" || -f "$unit_file" ) ]] || die "The installed systemd unit is not a regular file."
  active_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
  enabled_state="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
  [[ "$active_state" == "active" || "$active_state" == "inactive" || "$active_state" == "failed" ]] || die "Could not determine settled systemd state."
  [[ "$enabled_state" != "masked" ]] || die "The service is masked; repair will not override operator intent."
  [[ "$active_state" == "active" ]] && was_active=1

  printf '\n[euryphos] SINGLE-NODE REPAIR REVIEW\n'
  printf '[euryphos] Active release: %s\n' "$(cat "$active_release/VERSION")"
  printf '[euryphos] Service state: %s (%s)\n' "$active_state" "$enabled_state"
  printf '[euryphos] API listener: %s -> %s\n' "$api_addr" "$requested_api"
  printf '[euryphos] UI listener: %s -> %s\n' "$ui_addr" "$requested_ui"
  printf '[euryphos] Only managed path ownership/modes, the systemd unit and listener ports may change.\n'
  printf '[euryphos] Bind addresses are preserved. Binary, SQLite contents, manifest, accounts, packages and topology are not modified.\n'
  printf '[euryphos] A protected snapshot is verified before the first mutation; errors trigger automatic rollback.\n'
  [[ "$EURYPHOS_CONFIRM_REPAIR" == "1" ]] || die "Repair requires explicit workstation approval."

  backup_path="$BACKUP_DIR/euryphos-repair-$(date -u +%Y%m%dT%H%M%SZ)-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')"
  install -d -o root -g root -m 0700 "$backup_path"
  cp -a -- "$ENV_FILE" "$backup_path/euryphos.env"
  if [[ -f "$unit_file" ]]; then cp -a -- "$unit_file" "$backup_path/euryphos.service"; printf 'present\n' > "$backup_path/systemd-unit-state"; else printf 'absent\n' > "$backup_path/systemd-unit-state"; fi
  printf '%s\n' "$active_state" > "$backup_path/service-active-state"
  printf '%s\n' "$enabled_state" > "$backup_path/service-enabled-state"
  : > "$backup_path/path-metadata.tsv"
  chmod 0600 "$backup_path/"*
  for path in "$INSTALL_ROOT" "$RELEASES_DIR" "$active_release" "$active_release/euryphos-server" "$CONFIG_DIR" "$ENV_FILE" "$DATA_DIR" "$MANIFEST_DIR" "$MANIFEST_FILE" "$BACKUP_DIR" "$db_parent" "$resolved_db"; do
    read -r uid gid mode < <(stat -c '%u %g %a' -- "$path") || die "Could not snapshot metadata for a managed path."
    printf '%s\t%s\t%s\t%s\n' "$path" "$uid" "$gid" "$mode" >> "$backup_path/path-metadata.tsv"
  done
  for sidecar in "$resolved_db-wal" "$resolved_db-shm"; do
    if [[ -e "$sidecar" ]]; then
      [[ -f "$sidecar" && ! -L "$sidecar" ]] || die "SQLite sidecar is not a regular file."
      read -r uid gid mode < <(stat -c '%u %g %a' -- "$sidecar") || die "Could not snapshot SQLite sidecar metadata."
      printf '%s\t%s\t%s\t%s\n' "$sidecar" "$uid" "$gid" "$mode" >> "$backup_path/path-metadata.tsv"
    fi
  done
  if [[ -f "$unit_file" ]]; then
    read -r uid gid mode < <(stat -c '%u %g %a' -- "$unit_file") || die "Could not snapshot systemd unit metadata."
    printf '%s\t%s\t%s\t%s\n' "$unit_file" "$uid" "$gid" "$mode" >> "$backup_path/path-metadata.tsv"
  fi
  cmp -s "$ENV_FILE" "$backup_path/euryphos.env" || die "The environment snapshot did not verify."
  if [[ -f "$unit_file" ]]; then cmp -s "$unit_file" "$backup_path/euryphos.service" || die "The systemd unit snapshot did not verify."; fi
  chmod 0600 "$backup_path/path-metadata.tsv"
  log "Protected repair snapshot verified at $backup_path."
  repair_snapshot_complete=1
  trap 'repair_exit_trap $?' EXIT

  chown root:root "$INSTALL_ROOT" "$RELEASES_DIR" "$active_release" "$active_release/euryphos-server"
  chmod 0755 "$INSTALL_ROOT" "$RELEASES_DIR" "$active_release" "$active_release/euryphos-server"
  chown root:root "$CONFIG_DIR" "$ENV_FILE"
  chmod 0750 "$CONFIG_DIR"; chmod 0600 "$ENV_FILE"
  chown euryphos:euryphos "$DATA_DIR" "$MANIFEST_DIR" "$MANIFEST_FILE" "$BACKUP_DIR" "$db_parent" "$resolved_db"
  chmod 0700 "$DATA_DIR" "$MANIFEST_DIR" "$BACKUP_DIR" "$db_parent"
  chmod 0600 "$MANIFEST_FILE" "$resolved_db"
  for sidecar in "$resolved_db-wal" "$resolved_db-shm"; do
    if [[ -e "$sidecar" ]]; then chown euryphos:euryphos "$sidecar"; chmod 0600 "$sidecar"; fi
  done
  su -s /bin/sh euryphos -c 'test -x "$1" && test -r "$1" && test -r "$2"' sh "$active_release/euryphos-server" "$resolved_db" || die "The service account cannot access the active server binary or database."

  if [[ "$requested_api" != "$api_addr" || "$requested_ui" != "$ui_addr" ]]; then
    config_tmp="$(mktemp "$CONFIG_DIR/.euryphos.env.repair.XXXXXX")"
    if ! awk -F= -v api="$requested_api" -v ui="$requested_ui" '
      BEGIN { api_count=0; ui_count=0 }
      $1 == "EURYPHOS_API_LISTEN" { api_count++; if (api_count > 1) exit 42; print "EURYPHOS_API_LISTEN=" api; next }
      $1 == "EURYPHOS_LISTEN" { ui_count++; if (ui_count > 1) exit 42; print "EURYPHOS_LISTEN=" ui; next }
      { print }
      END { if (api_count == 0) print "EURYPHOS_API_LISTEN=" api; if (ui_count == 0) print "EURYPHOS_LISTEN=" ui }
    ' "$ENV_FILE" > "$config_tmp"; then
      rm -f "$config_tmp"
      die "Could not safely update listener keys; the snapshot will be restored."
    fi
    install -o root -g root -m 0600 "$config_tmp" "$config_tmp.private"
    mv -f -- "$config_tmp.private" "$ENV_FILE"
    rm -f -- "$config_tmp"
    config_changed=1
    log "Updated only EURYPHOS_API_LISTEN and EURYPHOS_LISTEN; all other configuration entries were preserved."
  fi

  if ! cmp -s "$active_release/euryphos.service" "$unit_file" 2>/dev/null; then
    temp_unit="$(mktemp "/etc/systemd/system/.$SERVICE.repair.XXXXXX")"
    install -o root -g root -m 0644 "$active_release/euryphos.service" "$temp_unit"
    mv -f -- "$temp_unit" "$unit_file"
    unit_changed=1
  fi
  if [[ "$unit_changed" -eq 1 ]]; then systemctl daemon-reload || die "systemd could not reload the repaired unit."; fi

  restart_required="$((unit_changed + config_changed))"
  if [[ "$was_active" -eq 1 ]]; then
    if ! curl -fsS --connect-timeout 2 --max-time 3 "$requested_api_probe_base/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1; then restart_required=1; fi
    if [[ "$restart_required" -gt 0 ]]; then systemctl restart "$SERVICE" || die "The repaired service failed to restart."; fi
    healthy=0
    for attempt in $(seq 1 45); do
      if curl -fsS --connect-timeout 2 --max-time 3 "http://127.0.0.1:$requested_api_port/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1 &&
         curl -fsS --connect-timeout 2 --max-time 3 "$requested_ui_probe_base/login" >/dev/null 2>&1; then healthy=1; break; fi
      sleep 1
    done
    [[ "$healthy" -eq 1 ]] || die "The API/UI health checks failed after repair."
  else
    log "Preserved the pre-repair inactive/failed service state; no service start was attempted."
  fi

  final_active="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
  final_enabled="$(systemctl is-enabled "$SERVICE" 2>/dev/null || true)"
  [[ "$final_enabled" == "$enabled_state" ]] || die "Service enablement changed during repair."
  if [[ "$was_active" -eq 1 ]]; then [[ "$final_active" == "active" ]] || die "The service was active before repair but is now $final_active."; else [[ "$final_active" != "active" ]] || die "Repair unexpectedly started the service."; fi
  [[ "$(awk -F= '$1 == "EURYPHOS_API_LISTEN" { print substr($0,index($0,"=")+1) }' "$ENV_FILE" | sed -e 's/^"//' -e 's/"$//')" == "$requested_api" ]] || die "Persisted API listener does not match the approved value."
  [[ "$(awk -F= '$1 == "EURYPHOS_LISTEN" { print substr($0,index($0,"=")+1) }' "$ENV_FILE" | sed -e 's/^"//' -e 's/"$//')" == "$requested_ui" ]] || die "Persisted UI listener does not match the approved value."

  log "Repair and listener reconfiguration passed verification. SQLite contents were not changed."
  log "Protected pre-repair snapshot retained at $backup_path."
  repair_committed=1
  trap - EXIT
  printf '__EURYPHOS_REPAIR_RESULT__=ok\n'
  printf '__EURYPHOS_REPAIR_SERVICE_STATE__=%s\n' "$final_active"
  printf '__EURYPHOS_REPAIR_API_LISTEN__=%s\n' "$requested_api"
  printf '__EURYPHOS_REPAIR_UI_LISTEN__=%s\n' "$requested_ui"
}

# Small terminal UI built from Bash and standard Debian utilities; no extra TUI
# framework is required, so it works both in a console and when piped to Bash.
if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
  UI_RESET=$'\033[0m'
  UI_BOLD=$'\033[1m'
  UI_CYAN=$'\033[36m'
  UI_GREEN=$'\033[32m'
  UI_YELLOW=$'\033[33m'
  UI_RED=$'\033[31m'
else
  UI_RESET=''
  UI_BOLD=''
  UI_CYAN=''
  UI_GREEN=''
  UI_YELLOW=''
  UI_RED=''
fi
ui_header() {
  printf '\n%s%s============================================================%s\n' "$UI_BOLD" "$UI_CYAN" "$UI_RESET"
  printf '%s  EURYPHOS SERVER INSTALLER  |  revision %s%s\n' "$UI_BOLD" "$INSTALLER_REVISION" "$UI_RESET"
  printf '%s  Debian 13 Proxmox CT  |  Go server  |  Embedded SQLite%s\n' "$UI_CYAN" "$UI_RESET"
  printf '%s============================================================%s\n\n' "$UI_BOLD" "$UI_CYAN" "$UI_RESET"
}
ui_section() { printf '\n%s== %s ==%s\n' "$UI_BOLD" "$*" "$UI_RESET"; }
ui_ok() { printf '  %s[OK]%s   %s\n' "$UI_GREEN" "$UI_RESET" "$*"; }
ui_warn() { printf '  %s[WARN]%s %s\n' "$UI_YELLOW" "$UI_RESET" "$*"; }
ui_info() { printf '  %s[INFO]%s %s\n' "$UI_CYAN" "$UI_RESET" "$*"; }
ui_fail() { printf '  %s[FAIL]%s %s\n' "$UI_RED" "$UI_RESET" "$*"; }
format_gib() { awk -v bytes="$1" 'BEGIN { printf "%.1f GiB", bytes/1073741824 }'; }

detect_cpu_count() {
  local count quota period limited quota_file period_file
  count="$(nproc 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || printf '1')"
  [[ "$count" =~ ^[0-9]+$ ]] || count=1
  if [[ -r /sys/fs/cgroup/cpu.max ]]; then
    read -r quota period < /sys/fs/cgroup/cpu.max || true
    if [[ "${quota:-max}" != "max" && "${quota:-}" =~ ^[0-9]+$ && "${period:-}" =~ ^[0-9]+$ && "$period" -gt 0 ]]; then
      limited=$(( (quota + period - 1) / period ))
      (( limited < 1 )) && limited=1
      (( limited < count )) && count="$limited"
    fi
  else
    for quota_file in /sys/fs/cgroup/cpu/cpu.cfs_quota_us /sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us; do
      [[ -r "$quota_file" ]] || continue
      quota="$(cat "$quota_file" 2>/dev/null || true)"
      period_file="${quota_file%/*}/cpu.cfs_period_us"
      period="$(cat "$period_file" 2>/dev/null || true)"
      if [[ "$quota" =~ ^[0-9]+$ && "$period" =~ ^[0-9]+$ && "$period" -gt 0 ]]; then
        limited=$(( (quota + period - 1) / period ))
        (( limited < 1 )) && limited=1
        (( limited < count )) && count="$limited"
      fi
      break
    done
  fi
  printf '%s' "$count"
}
detect_memory_bytes() {
  local value memory_file
  # Prefer the real container ceiling (cgroup v2, then common cgroup v1 paths).
  for memory_file in /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory/memory.limit_in_bytes /sys/fs/cgroup/memory.limit_in_bytes; do
    [[ -r "$memory_file" ]] || continue
    value="$(cat "$memory_file" 2>/dev/null || true)"
    if [[ "$value" =~ ^[0-9]+$ ]] && (( value > 0 && value < 1152921504606846976 )); then
      printf '%s|container memory limit' "$value"
      return 0
    fi
  done
  # Some LXC configurations do not expose a cgroup ceiling. MemTotal may then
  # describe host-visible RAM, so surface that uncertainty rather than guessing.
  value="$(awk '/^MemTotal:/ { printf "%.0f", $2 * 1024; exit }' /proc/meminfo 2>/dev/null || true)"
  if [[ "$value" =~ ^[0-9]+$ && "$value" -gt 0 ]]; then
    printf '%s|visible system memory (container limit not exposed)' "$value"
    return 0
  fi
  return 1
}
preflight_resources() {
  local cpu_count memory_info memory_bytes memory_source disk_probe disk_stats
  local disk_total_kib disk_free_kib disk_total_bytes disk_free_bytes
  local warnings=0
  ui_section "PRE-FLIGHT  System and resource checks"
  ui_ok "Operating system: Debian ${VERSION_ID}; systemd is running."
  ui_ok "Architecture: $(uname -m)."
  cpu_count="$(detect_cpu_count)"
  if (( cpu_count < 2 )); then
    ui_warn "CPU: ${cpu_count} vCPU visible. Increase to at least 2; 4 is recommended for larger fleets."
    warnings=$((warnings + 1))
  elif (( cpu_count < 4 )); then
    ui_ok "CPU: ${cpu_count} vCPU available (2 minimum; 4 recommended for larger fleets)."
  else
    ui_ok "CPU: ${cpu_count} vCPU available."
  fi
  if memory_info="$(detect_memory_bytes)"; then
    memory_bytes="${memory_info%%|*}"
    memory_source="${memory_info#*|}"
    if (( memory_bytes < 2147483648 )); then
      ui_warn "RAM: $(format_gib "$memory_bytes") detected (${memory_source}). Increase the CT to at least 2 GiB; 4 GiB is recommended."
      warnings=$((warnings + 1))
    elif (( memory_bytes < 4294967296 )); then
      ui_ok "RAM: $(format_gib "$memory_bytes") detected (2 GiB baseline met; 4 GiB recommended)."
    else
      ui_ok "RAM: $(format_gib "$memory_bytes") detected."
    fi
    if [[ "$memory_source" == *"not exposed"* ]]; then
      ui_info "The CT memory limit is not exposed through cgroups; the displayed RAM value is the visible-memory fallback, not a verified container limit."
    fi
  else
    ui_warn "RAM: unable to determine memory from cgroups or /proc/meminfo."
    warnings=$((warnings + 1))
  fi
  disk_probe="/var/lib/euryphos"
  while [[ ! -d "$disk_probe" && "$disk_probe" != "/" ]]; do disk_probe="$(dirname "$disk_probe")"; done
  disk_stats="$(df -Pk "$disk_probe" 2>/dev/null | awk 'END { if (NF >= 4) print $2, $4 }')"
  read -r disk_total_kib disk_free_kib <<< "$disk_stats" || true
  if [[ "${disk_total_kib:-}" =~ ^[0-9]+$ && "${disk_free_kib:-}" =~ ^[0-9]+$ ]]; then
    disk_total_bytes=$((disk_total_kib * 1024))
    disk_free_bytes=$((disk_free_kib * 1024))
    # Proxmox storage allocations are conventionally stated in decimal GB;
    # compare decimal byte thresholds so a 20 GB CT disk is not misreported
    # as undersized merely because the filesystem reports fewer than 20 GiB.
    if (( disk_total_bytes < 10000000000 || disk_free_bytes < 5000000000 )); then
      ui_warn "Disk at ${disk_probe}: $(format_gib "$disk_total_bytes") total, $(format_gib "$disk_free_bytes") available."
      ui_warn "Baseline: at least 10 GB total and 5 GB free. Recommended: 20 GB total and 10 GB free."
      warnings=$((warnings + 1))
    elif (( disk_total_bytes < 20000000000 || disk_free_bytes < 10000000000 )); then
      ui_ok "Disk at ${disk_probe}: $(format_gib "$disk_total_bytes") total, $(format_gib "$disk_free_bytes") available (baseline met)."
      ui_warn "Recommended: 20 GB total and 10 GB free; fleet inventory growth depends on device count and retention."
    else
      ui_ok "Disk at ${disk_probe}: $(format_gib "$disk_total_bytes") total, $(format_gib "$disk_free_bytes") available."
    fi
  else
    ui_warn "Disk: could not read filesystem capacity for ${disk_probe}."
    warnings=$((warnings + 1))
  fi
  if (( warnings > 0 )); then
    printf '\n'
    ui_warn "Pre-flight found ${warnings} warning(s). They do not automatically block a small test deployment, but undersized resources can make builds, startup, and database operations unreliable."
    ui_warn "Continuing without another confirmation; review the resource warnings above and size the CT appropriately."
  else
    ui_ok "Resource pre-flight passed the baseline checks."
  fi
}
offer_container_reboot() {
  local reboot_file=""
  if [[ -e /run/reboot-required ]]; then
    reboot_file="/run/reboot-required"
  elif [[ -e /var/run/reboot-required ]]; then
    reboot_file="/var/run/reboot-required"
  fi
  if [[ -n "$reboot_file" ]]; then
    printf '\n'
    ui_warn "Debian reports that this container requires a reboot after package maintenance."
    if [[ -s "$reboot_file" ]]; then
      printf '[euryphos] Reboot marker details:\n'
      sed 's/^/[euryphos]   /' "$reboot_file"
    fi
    ui_warn "No reboot was performed. A reboot interrupts every service in this Debian container, but does not reboot the Proxmox hypervisor."
    ui_warn "Schedule a separate maintenance window and reboot manually with: systemctl reboot"
  else
    ui_ok "No Debian container reboot is currently required."
  fi
}

show_web_access() {
  local listen_addr port api_addr api_port addresses ip found=0 cookie_secure api_host api_base
  listen_addr="$(read_env_value EURYPHOS_LISTEN)"
  listen_addr="${listen_addr:-:8080}"
  port="${listen_addr##*:}"
  api_addr="$(read_env_value EURYPHOS_API_LISTEN)"
  api_addr="${api_addr:-:80}"
  api_port="${api_addr##*:}"
  cookie_secure="$(read_env_value EURYPHOS_COOKIE_SECURE)"
  ui_section "5/5  Installation complete"
  if systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
    ui_ok "Euryphos service is active; API and web UI health checks passed."
  else
    ui_warn "The update is staged; the service was inactive before upgrade and remains stopped."
    ui_warn "Start it when ready with: systemctl start $SERVICE"
  fi
  printf '  Service:  systemctl status %s\n' "$SERVICE"
  printf '  Logs:     journalctl -u %s -f\n' "$SERVICE"
  printf '  Accounts: local user accounts; manage them in Access.\n'
  printf '  %sWeb and API access%s\n' "$UI_BOLD" "$UI_RESET"
  addresses="$(hostname -I 2>/dev/null || true)"
  for ip in $addresses; do
    case "$ip" in *:*|127.*|169.254.*) continue ;; esac
    api_host="$ip"
    printf '  Web UI:   http://%s:%s/login\n' "$ip" "$port"
    if [[ "$api_port" == "80" ]]; then
      api_base="http://${api_host}"
    else
      api_base="http://${api_host}:${api_port}"
    fi
    printf '  Agent API: %s\n' "$api_base"
    found=1
  done
  if (( found == 0 )); then
    printf '  Web UI:   http://<CT-IPv4>:%s/login\n' "$port"
    if [[ "$api_port" == "80" ]]; then
      printf '  Agent API: http://<CT-IPv4>\n'
    else
      printf '  Agent API: http://<CT-IPv4>:%s\n' "$api_port"
    fi
    printf '  Find the CT IPv4 address in Proxmox or run: ip -4 -brief address\n'
  fi
  if [[ "$cookie_secure" == "true" ]]; then
    printf '\n'
    ui_warn "Secure cookies are enabled. Authenticated browser sessions require HTTPS."
    ui_warn "Use a trusted HTTPS reverse proxy before normal browser login or external exposure."
  else
    printf '\n'
    ui_warn "Secure cookies are disabled. Use the HTTP UI/API only on an isolated trusted network; enable HTTPS before exposure."
  fi
  ui_warn "Both listeners are IPv4-only: web UI TCP ${port}; agent/API TCP ${api_port}."
  ui_warn "Do not expose either raw HTTP listener directly to the public internet."
}

case "$MODE" in
  install|upgrade)
    [[ "$#" -eq 1 ]] || die "Usage: install.sh [install|upgrade]"
    ;;
  repair)
    [[ "$#" -eq 1 ]] || die "Usage: install.sh repair"
    ;;
  uninstall)
    [[ "$#" -le 2 && ( "${2:-}" == "" || "${2:-}" == "--purge" ) ]] || die "Usage: install.sh uninstall [--purge]"
    ;;
  reinstall)
    [[ "$#" -eq 2 && ( "${2:-}" == "--purge" || "${2:-}" == "--preserve-data" ) ]] || die "Usage: install.sh reinstall --preserve-data|--purge"
    ;;
  reset-password)
    [[ "$#" -eq 1 ]] || die "Usage: install.sh reset-password"
    ;;
  restore-database)
    [[ "$#" -eq 2 && "${2:-}" =~ ^euryphos-(backup|pre-restore)-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$ ]] || die "Usage: install.sh restore-database <verified-backup-file-name>"
    ;;
  *)
    die "Usage: install.sh install|upgrade|repair|reset-password|restore-database <backup-file>|uninstall [--purge]|reinstall --preserve-data|--purge"
    ;;
esac
log "Installer revision ${INSTALLER_REVISION}."

confirm_data_purge() {
  local answer
  [[ -r /dev/tty && -w /dev/tty ]] || die "Destructive purge requires an interactive terminal."
  printf '\n[euryphos] DESTRUCTIVE ACTION: this removes the server, local accounts, configuration, SQLite database, and database backups.\n' > /dev/tty
  printf '[euryphos] Type DELETE EURYPHOS DATA to continue: ' > /dev/tty
  read -r answer < /dev/tty || answer=""
  [[ "$answer" == "DELETE EURYPHOS DATA" ]] || die "Purge cancelled; no Euryphos data was removed."
}

confirm_upgrade_window() {
  local answer active_state reboot_note="No Debian reboot is currently flagged."
  active_state="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
  if [[ -e /run/reboot-required || -e /var/run/reboot-required ]]; then
    reboot_note="Debian already has a pending reboot flag; the installer will not reboot automatically."
  fi
  printf '\n[euryphos] MAINTENANCE IMPACT REVIEW\n'
  printf '[euryphos] Operation: %s\n' "$MODE"
  printf '[euryphos] Current service state: %s\n' "${active_state:-unknown}"
  printf '[euryphos] - System and resource pre-flight checks are complete; review the results above before approving.\n'
  printf '[euryphos] - Approval authorizes dependency installation, download, build, release staging, verified database backup, service restart, health checks and automatic rollback if activation fails.\n'
  printf '[euryphos] - The web UI/API will be briefly unavailable during the service restart.\n'
  printf '[euryphos] - The Debian container and Proxmox host will NOT be rebooted by this installer.\n'
  printf '[euryphos] - Existing accounts, browser sessions, device records, configuration, and history are to be preserved.\n'
  printf '[euryphos] - %s\n' "$reboot_note"
  if [[ "${EURYPHOS_CONFIRM_UPGRADE:-0}" == "1" ]]; then
    log "Maintenance approval supplied by the authorized controller; staging and service activation are approved."
  elif [[ -r /dev/tty && -w /dev/tty ]]; then
    printf '\n[euryphos] Proceed with this maintenance operation? [y/N] ' > /dev/tty
    read -r answer < /dev/tty || answer=""
    case "$answer" in
      y|Y|yes|YES) log "Maintenance approved by the operator; this single approval covers service activation." ;;
      *) die "Upgrade cancelled before package changes; the running service was not intentionally interrupted." ;;
    esac
  else
    die "Upgrade requires interactive approval or an explicit EURYPHOS_CONFIRM_UPGRADE=1 approval from a trusted controller."
  fi
}

confirm_service_activation() {
  [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]] || return 0
  log "Using the existing maintenance approval for service activation; no second approval is required."
}

reset_primary_password() {
  local db_path primary_count new_password confirm_password
  [[ -f "$ENV_FILE" && -s "$ENV_FILE" ]] || die "Euryphos configuration was not found; install the server before resetting its administrator password."
  [[ -L "$CURRENT_LINK" && -x "$CURRENT_LINK/euryphos-server" ]] || die "The active Euryphos server binary was not found at $CURRENT_LINK."
  grep -aFq "reset-primary-password" "$CURRENT_LINK/euryphos-server" || die "The installed server binary does not support password reset yet. Upgrade Euryphos first, then run reset-password again."
  getent passwd euryphos >/dev/null 2>&1 || die "The euryphos service account does not exist."
  command -v sqlite3 >/dev/null 2>&1 || die "sqlite3 is required for reset-password; install the server dependencies first."
  db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { value=substr($0,index($0,"=")+1) } END { print value }' "$ENV_FILE")"
  db_path="${db_path#\"}"
  db_path="${db_path%\"}"
  db_path="${db_path:-${DATA_DIR}/euryphos.db}"
  [[ "$db_path" == /var/lib/euryphos/* && -s "$db_path" ]] || die "The configured Euryphos SQLite database was not found under $DATA_DIR."
  primary_count="$(sqlite3 -readonly "$db_path" "SELECT count(*) FROM users WHERE is_primary=1 AND role='admin' AND disabled=0;" 2>/dev/null)" || die "Could not inspect the primary administrator account."
  [[ "$primary_count" == "1" ]] || die "Exactly one active primary administrator account must exist before its password can be reset."
  [[ -r /dev/tty && -w /dev/tty ]] || die "Password reset requires an interactive terminal."
  printf '\n[euryphos] Reset the primary administrator password. This action does not stop or restart euryphos.service; current sessions for this administrator will be revoked.\n' > /dev/tty
  printf '[euryphos] New password (at least 15 characters): ' > /dev/tty
  IFS= read -r -s new_password < /dev/tty || new_password=""
  printf '\n[euryphos] Confirm new password: ' > /dev/tty
  IFS= read -r -s confirm_password < /dev/tty || confirm_password=""
  printf '\n' > /dev/tty
  [[ ${#new_password} -ge 15 ]] || die "The new password must contain at least 15 characters."
  [[ "$new_password" == "$confirm_password" ]] || die "The passwords do not match; no account changes were made."
  if ! printf '%s\n' "$new_password" | runuser -u euryphos -- env EURYPHOS_DB_PATH="$db_path" "$CURRENT_LINK/euryphos-server" reset-primary-password; then
    unset new_password confirm_password
    die "The primary administrator password could not be reset; no success was reported."
  fi
  unset new_password confirm_password
  ui_ok "Primary administrator password reset. Sign in with the new password."
}

restore_database() {
  local backup_name="$2" db_path primary_count quick_check active_admins
  local service_was_active=0 restore_output rollback_name api_addr api_port attempt healthy=0
  [[ -f "$ENV_FILE" && -s "$ENV_FILE" ]] || die "Euryphos configuration was not found; install the server before restoring a database."
  [[ -L "$CURRENT_LINK" && -x "$CURRENT_LINK/euryphos-server" ]] || die "The active Euryphos server binary was not found at $CURRENT_LINK."
  grep -aFq "restore-database" "$CURRENT_LINK/euryphos-server" || die "The installed server binary does not support database restore yet. Upgrade Euryphos first."
  command -v sqlite3 >/dev/null 2>&1 || die "sqlite3 is required to validate the selected backup."
  db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { value=substr($0,index($0,"=")+1) } END { print value }' "$ENV_FILE")"
  db_path="${db_path#\"}"
  db_path="${db_path%\"}"
  db_path="${db_path:-${DATA_DIR}/euryphos.db}"
  [[ "$db_path" == /var/lib/euryphos/* && -s "$db_path" && ! -L "$db_path" ]] || die "The configured Euryphos SQLite database was not found as a regular file under $DATA_DIR."
  [[ -d "$BACKUP_DIR" && ! -L "$BACKUP_DIR" ]] || die "The Euryphos backup directory is missing or unsafe."
  [[ -f "$BACKUP_DIR/$backup_name" && ! -L "$BACKUP_DIR/$backup_name" && -s "$BACKUP_DIR/$backup_name" ]] || die "The selected backup is missing, empty, or not a regular file."
  quick_check="$(sqlite3 -readonly "$BACKUP_DIR/$backup_name" "PRAGMA quick_check;" 2>/dev/null)" || die "The selected backup could not be opened read-only."
  [[ "$quick_check" == "ok" ]] || die "The selected backup failed SQLite quick_check; the live database was not changed."
  active_admins="$(sqlite3 -readonly "$BACKUP_DIR/$backup_name" "SELECT count(*) FROM users WHERE role='admin' AND disabled=0;" 2>/dev/null)" || die "Could not inspect administrator accounts in the selected backup."
  [[ "$active_admins" =~ ^[0-9]+$ && "$active_admins" -ge 1 ]] || die "The selected backup has no active administrator account."
  primary_count="$(sqlite3 -readonly "$BACKUP_DIR/$backup_name" "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log');" 2>/dev/null)" || die "Could not inspect the selected backup schema."
  [[ "$primary_count" == "4" ]] || die "The selected file does not contain the required Euryphos database tables."

  [[ -r /dev/tty && -w /dev/tty ]] || die "Database restore requires an interactive terminal."
  printf '\n[euryphos] DESTRUCTIVE DATABASE RESTORE\n' > /dev/tty
  printf '[euryphos] Selected backup: %s\n' "$backup_name" > /dev/tty
  printf '[euryphos] A verified snapshot of the current database will be saved before replacement.\n' > /dev/tty
  printf '[euryphos] This replaces current users, devices, settings, jobs, inventory and audit history with the selected backup state.\n' > /dev/tty
  printf '[euryphos] Type RESTORE EURYPHOS DATABASE to continue: ' > /dev/tty
  IFS= read -r confirmation < /dev/tty || confirmation=""
  [[ "$confirmation" == "RESTORE EURYPHOS DATABASE" ]] || die "Database restore cancelled; no database changes were made."

  if systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
    service_was_active=1
    log "Stopping $SERVICE before database replacement."
    systemctl stop "$SERVICE" || die "Could not stop $SERVICE; the database was not replaced."
  fi
  if ! restore_output="$(env EURYPHOS_DB_PATH="$db_path" EURYPHOS_BACKUP_DIR="$BACKUP_DIR" "$CURRENT_LINK/euryphos-server" restore-database "$backup_name")"; then
    if [[ "$service_was_active" -eq 1 ]]; then systemctl start "$SERVICE" || log "WARNING: the original service could not be restarted."; fi
    die "Database restore failed. The restore utility preserves the original database and verifies the rollback snapshot."
  fi
  printf '%s\n' "$restore_output"
  rollback_name="$(printf '%s\n' "$restore_output" | sed -n 's/^Database restored\. A pre-restore snapshot was saved as \(.*\)\.$/\1/p')"
  [[ "$rollback_name" =~ ^euryphos-pre-restore-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\.sqlite$ ]] || die "Restore completed, but the rollback snapshot name could not be confirmed. Keep the service stopped and inspect $BACKUP_DIR."

  if [[ "$service_was_active" -eq 1 ]]; then
    systemctl start "$SERVICE" || true
    api_addr="$(awk -F= '$1 == "EURYPHOS_API_LISTEN" { value=substr($0,index($0,"=")+1) } END { print value }' "$ENV_FILE")"
    api_port="${api_addr##*:}"
    [[ "$api_port" =~ ^[0-9]+$ ]] || api_port=80
    for attempt in $(seq 1 45); do
      if curl -4 -fsS --max-time 2 "http://127.0.0.1:$api_port/api/health" >/dev/null 2>&1; then healthy=1; break; fi
      sleep 1
    done
    if [[ "$healthy" -ne 1 ]]; then
      log "Restored database did not pass the local health probe; rolling back to the pre-restore snapshot."
      systemctl stop "$SERVICE" >/dev/null 2>&1 || true
      if ! env EURYPHOS_DB_PATH="$db_path" EURYPHOS_BACKUP_DIR="$BACKUP_DIR" "$CURRENT_LINK/euryphos-server" restore-database "$rollback_name"; then
        die "Automatic database rollback failed. The verified pre-restore snapshot remains at $BACKUP_DIR/$rollback_name; keep the service stopped."
      fi
      systemctl start "$SERVICE" || true
      die "The restored database failed its health check. The pre-restore database was restored instead."
    fi
    ui_ok "Database restored, service restarted, and the local API health check passed."
  else
    ui_ok "Database restored. The service was inactive before restore and remains stopped."
    ui_info "Start and verify the service when ready: systemctl start $SERVICE"
  fi
}

remove_installation() {
  local purge="${1:-0}"
  ui_section "Removing Euryphos server"
  if systemctl is-active --quiet "$SERVICE" 2>/dev/null; then
    log "Stopping ${SERVICE}."
    systemctl stop "$SERVICE" || die "Could not stop ${SERVICE}; nothing was deleted."
  fi
  systemctl disable "$SERVICE" >/dev/null 2>&1 || true
  rm -f -- "/etc/systemd/system/${SERVICE}"
  systemctl daemon-reload || die "systemd could not reload after removing the Euryphos unit."
  systemctl reset-failed "$SERVICE" >/dev/null 2>&1 || true
  rm -rf -- "$INSTALL_ROOT"
  if [[ "$purge" == "1" ]]; then
    log "Removing Euryphos configuration, SQLite database, backups, and service account."
    rm -rf -- "$CONFIG_DIR" "$DATA_DIR"
    if getent passwd euryphos >/dev/null 2>&1; then
      userdel euryphos || die "Could not remove the euryphos service account."
    fi
    if getent group euryphos >/dev/null 2>&1; then
      groupdel euryphos || die "Could not remove the euryphos service group."
    fi
    ui_ok "Euryphos and all local data have been removed."
  else
    ui_ok "Euryphos binaries and systemd service have been removed."
    ui_warn "Configuration, local accounts, device credentials, SQLite database, backups, and the euryphos service account were preserved."
    printf '  Preserved configuration: %s\n  Preserved data:          %s\n' "$CONFIG_DIR" "$DATA_DIR"
  fi
}


[[ "${EUID}" -eq 0 ]] || die "Run as root inside the Debian 13 Proxmox CT."
[[ -r /etc/os-release ]] || die "Cannot identify the operating system."
. /etc/os-release
[[ "${ID:-}" == "debian" && "${VERSION_ID:-}" == "13" ]] || die "This installer targets Debian 13 only."
[[ -d /run/systemd/system ]] || die "systemd is not running. Enable systemd in the Proxmox CT before installing."

ui_header
log "Requested action: ${MODE}"

if [[ "$MODE" == "setup-upgrade" ]]; then
  upgrade_installation
  exit 0
fi

if [[ "$MODE" == "repair" ]]; then
  repair_installation
  exit 0
fi

if [[ "$MODE" == "reset-password" ]]; then
  reset_primary_password
  exit 0
fi
if [[ "$MODE" == "restore-database" ]]; then
  restore_database "$@"
  exit 0
fi

if [[ "$MODE" == "uninstall" ]]; then
  if [[ "${2:-}" == "--purge" ]]; then
    confirm_data_purge
    remove_installation 1
  else
    remove_installation 0
  fi
  exit 0
fi

if [[ "$MODE" == "reinstall" && "${2:-}" == "--purge" ]]; then
  log "Checking resources before any destructive action."
  preflight_resources
  confirm_data_purge
  remove_installation 1
  MODE="install"
  ui_warn "Starting a clean installation with a new database. Create the primary administrator from the web setup page."
elif [[ "$MODE" == "reinstall" && "${2:-}" == "--preserve-data" ]]; then
  log "Reinstalling server software while preserving the SQLite database and accounts."
  preflight_resources
  MODE="upgrade"
else
  log "Install mode: ${MODE}"
  preflight_resources
fi

# Resource and operating-system pre-flight is read-only. Complete it before
# asking the operator to authorize package changes and release staging.
if [[ "$MODE" == "upgrade" ]]; then
  confirm_upgrade_window
fi

ui_section "1/5  Install operating-system dependencies"
export DEBIAN_FRONTEND=noninteractive
log "Refreshing Debian package indexes."
apt-get update
log "Installing required runtime and verification tools."
apt-get install -y --no-install-recommends ca-certificates curl jq sqlite3 util-linux

for command_name in curl jq sqlite3 sha256sum systemctl su runuser; do
  command -v "$command_name" >/dev/null 2>&1 || die "Required command not found after package installation: $command_name"
done

if ! getent passwd euryphos >/dev/null 2>&1; then
  useradd --system --home-dir "$DATA_DIR" --create-home --shell /usr/sbin/nologin --user-group euryphos
fi

install -d -o root -g root -m 0755 "$INSTALL_ROOT" "$RELEASES_DIR"
install -d -o root -g root -m 0750 "$CONFIG_DIR"
install -d -o euryphos -g euryphos -m 0700 "$DATA_DIR"
install -d -o euryphos -g euryphos -m 0700 "$MANIFEST_DIR"
install -d -o euryphos -g euryphos -m 0700 "$BACKUP_DIR"

if [[ -f "$ENV_FILE" ]]; then
  [[ "$MODE" != "upgrade" || -s "$ENV_FILE" ]] || die "The existing configuration file is empty; refusing to replace it."
  log "Existing server configuration found; listener and database settings will be preserved."
else
  [[ "$MODE" != "upgrade" ]] || die "No existing installation configuration found; use install for a first installation."
  tmp_config="$(mktemp "${CONFIG_DIR}/euryphos.env.XXXXXX")"
  cat > "$tmp_config" <<EOF
EURYPHOS_DB_PATH=${DATA_DIR}/euryphos.db
EURYPHOS_LISTEN=0.0.0.0:8080
EURYPHOS_API_LISTEN=0.0.0.0:80
EURYPHOS_AUTO_MIGRATE=true
EURYPHOS_COOKIE_SECURE=true
EOF
  chown root:root "$tmp_config"
  chmod 0600 "$tmp_config"
  mv "$tmp_config" "$ENV_FILE"
  log "Created server configuration at $ENV_FILE."
fi

read_env_value() {
  local key="$1"
  awk -F= -v key="$key" '$1 == key { value=substr($0,index($0,"=")+1) } END { print value }' "$ENV_FILE"
}

# The online-presence and stale-job values now live in the database-backed
# configuration service. Remove only the old installer-seeded defaults so the
# Maintenance UI can manage them. Preserve non-default operator overrides.
migrate_runtime_setting_defaults() {
  local key="$1" default="$2" current temporary
  current="$(read_env_value "$key")"
  [[ "$current" == "$default" ]] || return 0
  temporary="$(mktemp "\${CONFIG_DIR}/euryphos.env.XXXXXX")"
  awk -F= -v key="$key" '$1 != key' "$ENV_FILE" > "$temporary" || {
    rm -f "$temporary"
    die "Could not migrate default runtime setting $key."
  }
  chown root:root "$temporary"
  chmod 0600 "$temporary"
  mv "$temporary" "$ENV_FILE"
  log "Moved the default $key value into the database-backed server configuration."
}
if [[ "$MODE" == "install" || "$MODE" == "upgrade" ]]; then
  migrate_runtime_setting_defaults EURYPHOS_ONLINE_GRACE_SECONDS 90
  migrate_runtime_setting_defaults EURYPHOS_JOB_STALE_SECONDS 180
fi

validate_deployment_manifest() {
  [[ -e "$MANIFEST_FILE" ]] || return 0
  [[ -f "$MANIFEST_FILE" && ! -L "$MANIFEST_FILE" ]] || die "The deployment manifest must be a regular file, not a symlink or special file."
  local manifest_size
  manifest_size="$(stat -c '%s' -- "$MANIFEST_FILE" 2>/dev/null || printf '0')"
  [[ "$manifest_size" =~ ^[0-9]+$ && "$manifest_size" -gt 0 && "$manifest_size" -le 1048576 ]] || die "The existing deployment manifest is empty or exceeds the 1 MiB safety limit."
  jq -e '
    type == "object" and
    .schema_version == 1 and
    (.deployment_id | type == "string" and length > 0) and
    (.master_node_id | type == "string" and length > 0) and
    (.nodes | type == "array" and length > 0 and length <= 1024) and
    (.master_node_id as $master | any(.nodes[]; .id == $master)) and
    ([.nodes[].id] | length == (unique | length))
  ' "$MANIFEST_FILE" >/dev/null 2>&1 || die "The existing deployment manifest is invalid or uses an unsupported schema. It was not overwritten."
}

stage_deployment_manifest() {
  local now hostname_value fqdn_value addresses_json architecture node_id deployment_id master_node_id
  now="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  hostname_value="$(hostname 2>/dev/null || printf 'unknown')"
  fqdn_value="$(hostname -f 2>/dev/null || printf '%s' "$hostname_value")"
  addresses_json="$(hostname -I 2>/dev/null | awk '{$1=$1; print}' | jq -Rsc 'split(" ") | map(select(length > 0))')"
  architecture="$(uname -m)"
  case "$architecture" in
    x86_64|amd64) architecture="amd64" ;;
    aarch64|arm64) architecture="arm64" ;;
  esac

  STAGED_MANIFEST_FILE="$(mktemp "${MANIFEST_DIR}/.manifest.json.XXXXXX")"
  if [[ -e "$MANIFEST_FILE" || -L "$MANIFEST_FILE" ]]; then
    validate_deployment_manifest
    master_node_id="$(jq -er '.master_node_id' "$MANIFEST_FILE")" || die "Could not read the master node identity from the deployment manifest."
    jq -e --arg master "$master_node_id" '.nodes | any(.[]; .id == $master)' "$MANIFEST_FILE" >/dev/null || die "The deployment manifest does not contain its declared master node."
    jq --arg master "$master_node_id" --arg now "$now" --arg version "$VERSION" '
      .updated_at = $now
      | .nodes |= map(
          if .id == $master then
            .last_observed_at = $now
            | .components = (
                (.components // [])
                | if any(.[]; .name == "master") then
                    map(if .name == "master" then .state = "installed" | .version = $version else . end)
                  else
                    . + [{"name":"master","state":"installed","version":$version}]
                  end
              )
          else . end
        )
    ' "$MANIFEST_FILE" > "$STAGED_MANIFEST_FILE" || die "Could not stage the updated deployment manifest."
  else
    deployment_id="$(cat /proc/sys/kernel/random/uuid 2>/dev/null)" || die "Could not generate a deployment identity."
    node_id="$(cat /proc/sys/kernel/random/uuid 2>/dev/null)" || die "Could not generate a master node identity."
    jq -n \
      --arg deployment_id "$deployment_id" \
      --arg node_id "$node_id" \
      --arg now "$now" \
      --arg hostname "$hostname_value" \
      --arg fqdn "$fqdn_value" \
      --arg architecture "$architecture" \
      --arg version "$VERSION" \
      --argjson addresses "$addresses_json" '
      {
        schema_version: 1,
        deployment_id: $deployment_id,
        profile: "single-node-sqlite",
        created_at: $now,
        updated_at: $now,
        master_node_id: $node_id,
        nodes: [{
          id: $node_id,
          hostname: $hostname,
          fqdn: $fqdn,
          addresses: $addresses,
          platform: {family:"debian", version:"13", architecture:$architecture},
          roles: ["master", "database"],
          management: {
            transport:"ssh",
            host:$fqdn,
            port:22,
            auth_method:"ssh_agent_or_client_config",
            privilege_escalation:"sudo"
          },
          components: [
            {name:"master", state:"installed", version:$version},
            {name:"database", state:"active", engine:"sqlite", placement:"embedded"}
          ],
          last_observed_at: $now
        }]
      }
    ' > "$STAGED_MANIFEST_FILE" || die "Could not create the initial deployment manifest."
  fi

  jq -e '
    type == "object" and
    .schema_version == 1 and
    (.deployment_id | type == "string" and length > 0) and
    (.master_node_id | type == "string" and length > 0) and
    (.nodes | type == "array" and length > 0) and
    (.master_node_id as $master | any(.nodes[]; .id == $master))
  ' "$STAGED_MANIFEST_FILE" >/dev/null 2>&1 || die "The staged deployment manifest failed validation."
  chown euryphos:euryphos "$STAGED_MANIFEST_FILE"
  chmod 0600 "$STAGED_MANIFEST_FILE"
  log "Deployment manifest staged with the installed Master version; cluster topology and credentials remain untouched."
}

# Retire legacy server-wide bearer secrets when upgrading from older versions.
if grep -qE '^EURYPHOS_(ADMIN|ENROLLMENT)_TOKEN=' "$ENV_FILE"; then
  legacy_tmp="$(mktemp "${CONFIG_DIR}/euryphos.env.XXXXXX")"
  awk '$0 !~ /^EURYPHOS_(ADMIN|ENROLLMENT)_TOKEN=/' "$ENV_FILE" > "$legacy_tmp"
  chown root:root "$legacy_tmp"
  chmod 0600 "$legacy_tmp"
  mv "$legacy_tmp" "$ENV_FILE"
  log "Removed retired global administrator and enrollment tokens."
fi

if ! grep -q '^EURYPHOS_API_LISTEN=' "$ENV_FILE"; then
  printf '\nEURYPHOS_API_LISTEN=0.0.0.0:80\n' >> "$ENV_FILE"
  chown root:root "$ENV_FILE"
  chmod 0600 "$ENV_FILE"
  log "Added the API listener on TCP port 80; existing secrets and database settings were preserved."
fi

DB_PATH="$(read_env_value EURYPHOS_DB_PATH)"
DB_PATH="${DB_PATH:-${DATA_DIR}/euryphos.db}"
DB_PATH="${DB_PATH#\"}"
DB_PATH="${DB_PATH%\"}"
[[ "$DB_PATH" == /var/lib/euryphos/* ]] || die "EURYPHOS_DB_PATH must remain under /var/lib/euryphos for service sandboxing and automatic backups."
[[ "$DB_PATH" != *"'"* && "$DB_PATH" != *$'\n'* ]] || die "EURYPHOS_DB_PATH contains unsupported characters."
install -d -o euryphos -g euryphos -m 0700 "$(dirname "$DB_PATH")"

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) die "Unsupported Proxmox CT architecture: $(uname -m). Supported architectures are amd64 and arm64." ;;
esac

TMP_DIR="$(mktemp -d)"
STAGED_MANIFEST_FILE=""
trap '[[ -z "${STAGED_MANIFEST_FILE:-}" ]] || rm -f -- "$STAGED_MANIFEST_FILE"; rm -rf "$TMP_DIR"' EXIT
ARCHIVE="euryphos-linux-${ARCH}.tar.gz"

ui_section "2/5  Obtain server software"
if [[ "${EURYPHOS_SOURCE_BUILD:-0}" == "1" ]]; then
  log "Source-build mode enabled; resolving the current main commit."
  apt-get install -y --no-install-recommends golang-go

  GO_VERSION="$(go env GOVERSION)"
  if [[ "$GO_VERSION" =~ ^go([0-9]+)\.([0-9]+) ]]; then
    GO_MAJOR="${BASH_REMATCH[1]}"
    GO_MINOR="${BASH_REMATCH[2]}"
  else
    die "Could not parse the installed Go version: $GO_VERSION"
  fi
  if (( GO_MAJOR < 1 || (GO_MAJOR == 1 && GO_MINOR < 23) )); then
    die "Source builds require Go 1.23 or later; found $GO_VERSION."
  fi

  api_headers=(-H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28")
  if [[ -n "${GITHUB_TOKEN:-}" ]]; then
    api_headers+=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
  fi
  if [[ -n "${EURYPHOS_SOURCE_SHA:-}" ]]; then
    SOURCE_SHA="$EURYPHOS_SOURCE_SHA"
    log "Using the source commit pinned by the remote deployment updater."
  else
    SOURCE_SHA="$(curl -fsSL "${api_headers[@]}" "${API}/commits/main" | jq -er '.sha')" || die "Could not resolve the current public main commit."
  fi
  [[ "$SOURCE_SHA" =~ ^[[:xdigit:]]{40}$ ]] || die "GitHub returned an invalid source commit SHA."

  SOURCE_DIR="${TMP_DIR}/source"
  PACKAGE_DIR="${TMP_DIR}/package"
  mkdir -m 0700 "$SOURCE_DIR" "$PACKAGE_DIR"
  log "Downloading source commit ${SOURCE_SHA:0:12} and building Linux $ARCH."
  curl -fsSL "${API}/tarball/${SOURCE_SHA}" -o "${TMP_DIR}/source.tar.gz" || die "Could not download the source archive."
  tar -tzf "${TMP_DIR}/source.tar.gz" >/dev/null || die "The source archive is invalid."
  tar --no-same-owner --no-same-permissions -xzf "${TMP_DIR}/source.tar.gz" --strip-components=1 -C "$SOURCE_DIR"
  for required_source in go.mod cmd/euryphos-server/main.go deploy/euryphos.service LICENSE; do
    [[ -f "${SOURCE_DIR}/${required_source}" ]] || die "Source archive is missing ${required_source}."
  done

  if ! (
    cd "$SOURCE_DIR"
    GOTOOLCHAIN=local GOMODCACHE="${TMP_DIR}/gomodcache" GOCACHE="${TMP_DIR}/gocache" \
      CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
      go build -trimpath -ldflags="-s -w" -o "${TMP_DIR}/euryphos-server" ./cmd/euryphos-server
  ); then
    die "Building the Euryphos server from source failed."
  fi

  install -m 0755 "${TMP_DIR}/euryphos-server" "${PACKAGE_DIR}/euryphos-server"
  install -m 0644 "${SOURCE_DIR}/deploy/euryphos.service" "${PACKAGE_DIR}/euryphos.service"
  install -m 0644 "${SOURCE_DIR}/LICENSE" "${PACKAGE_DIR}/LICENSE"
  VERSION="main-${SOURCE_SHA:0:12}"
  printf '%s\n' "$VERSION" > "${PACKAGE_DIR}/VERSION"
  tar -C "$PACKAGE_DIR" -czf "${TMP_DIR}/${ARCHIVE}" .
  EXPECTED_SHA="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
  log "Built test package $VERSION from source."
else
  api_headers=(-H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28")
  asset_headers=(-H "Accept: application/octet-stream" -H "X-GitHub-Api-Version: 2022-11-28")
  if [[ -n "${GITHUB_TOKEN:-}" ]]; then
    api_headers+=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
    asset_headers+=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
  fi

  if [[ -n "${EURYPHOS_VERSION:-}" ]]; then
    RELEASE_URL="${API}/releases/tags/${EURYPHOS_VERSION}"
  else
    RELEASE_URL="${API}/releases/latest"
  fi

  log "Resolving the GitHub release."
  if ! RELEASE_JSON="$(curl -fsSL "${api_headers[@]}" "$RELEASE_URL")"; then
    die "Could not read the requested GitHub release. A published release is required; use EURYPHOS_SOURCE_BUILD=1 for an untagged test build."
  fi

  VERSION="$(jq -er '.tag_name' <<< "$RELEASE_JSON")" || die "GitHub response did not contain a release tag."
  ARCHIVE_ID="$(jq -er --arg name "$ARCHIVE" '.assets[] | select(.name == $name) | .id' <<< "$RELEASE_JSON")" || die "Release $VERSION has no asset named $ARCHIVE."
  CHECKSUM_ID="$(jq -er '.assets[] | select(.name == "SHA256SUMS") | .id' <<< "$RELEASE_JSON")" || die "Release $VERSION has no SHA256SUMS asset."

  log "Downloading $VERSION for Linux $ARCH."
  curl -fsSL -L "${asset_headers[@]}" "${API}/releases/assets/${ARCHIVE_ID}" -o "${TMP_DIR}/${ARCHIVE}"
  curl -fsSL -L "${asset_headers[@]}" "${API}/releases/assets/${CHECKSUM_ID}" -o "${TMP_DIR}/SHA256SUMS"

  EXPECTED_SHA="$(awk -v name="$ARCHIVE" '$2 == name { print $1; exit }' "${TMP_DIR}/SHA256SUMS")"
fi

ui_section "3/5  Verify and stage server package"
[[ "$EXPECTED_SHA" =~ ^[[:xdigit:]]{64}$ ]] || die "The expected SHA-256 checksum is missing or invalid."
printf '%s  %s\n' "$EXPECTED_SHA" "$ARCHIVE" | (cd "$TMP_DIR" && sha256sum -c -) || die "Package checksum verification failed."

VERSION_DIR_NAME="${VERSION//[^A-Za-z0-9._-]/_}-${EXPECTED_SHA:0:12}"
NEW_RELEASE="${RELEASES_DIR}/${VERSION_DIR_NAME}"
if [[ ! -d "$NEW_RELEASE" ]]; then
  STAGE_DIR="${RELEASES_DIR}/.${VERSION_DIR_NAME}.tmp.$$"
  mkdir -m 0755 "$STAGE_DIR"
  if ! tar -tzf "${TMP_DIR}/${ARCHIVE}" > "${TMP_DIR}/archive.list"; then
    rm -rf "$STAGE_DIR"
    die "Could not read the GitHub release archive."
  fi
  if grep -Eq '(^/|(^|/)\.\.(/|$))' "${TMP_DIR}/archive.list"; then
    rm -rf "$STAGE_DIR"
    die "Release archive contains an unsafe path."
  fi
  for required_file in ./euryphos-server ./euryphos.service ./LICENSE ./VERSION; do
    grep -Fxq "$required_file" "${TMP_DIR}/archive.list" || {
      rm -rf "$STAGE_DIR"
      die "Release archive is missing $required_file."
    }
  done
  if ! tar --no-same-owner --no-same-permissions -xzf "${TMP_DIR}/${ARCHIVE}" -C "$STAGE_DIR"; then
    rm -rf "$STAGE_DIR"
    die "Could not unpack the GitHub release."
  fi
  [[ -x "${STAGE_DIR}/euryphos-server" ]] || { rm -rf "$STAGE_DIR"; die "Release archive is missing euryphos-server."; }
  [[ -f "${STAGE_DIR}/euryphos.service" ]] || { rm -rf "$STAGE_DIR"; die "Release archive is missing euryphos.service."; }
  [[ "$(cat "${STAGE_DIR}/VERSION")" == "$VERSION" ]] || { rm -rf "$STAGE_DIR"; die "Release archive version does not match the GitHub release tag."; }
  chmod 0755 "${STAGE_DIR}/euryphos-server"
  chown -R root:root "$STAGE_DIR"
  # The installer runs with umask 077; explicitly restore traversal permissions
  # after staging so the unprivileged systemd account can enter the release.
  chmod 0755 "$STAGE_DIR"
  mv "$STAGE_DIR" "$NEW_RELEASE"
fi

# Also repair a previously staged release that was created with the restrictive
# umask by an earlier installer revision. The executable bit alone is not enough:
# every parent directory must be searchable by the service account.
chmod 0755 "$INSTALL_ROOT" "$RELEASES_DIR" "$NEW_RELEASE"
chmod 0755 "${NEW_RELEASE}/euryphos-server"
chown root:root "$NEW_RELEASE" "${NEW_RELEASE}/euryphos-server"
if ! su -s /bin/sh euryphos -c 'test -x "$1" && test -r "$1"' sh "${NEW_RELEASE}/euryphos-server"; then
  die "The euryphos service account cannot traverse to or execute the staged server binary; refusing to switch the active installation."
fi
log "Verified that the euryphos service account can access the server binary."

# Stage the authoritative cluster manifest before the maintenance window. The
# live file is replaced only after the updated Master passes its health checks.
stage_deployment_manifest

ui_section "4/5  Preserve data and activate service"
OLD_TARGET="$(readlink -f "$CURRENT_LINK" 2>/dev/null || true)"
if [[ -e "$CURRENT_LINK" && ! -L "$CURRENT_LINK" ]]; then
  die "$CURRENT_LINK exists but is not a symbolic link; refusing to replace it."
fi

# Refresh systemd's view before deciding whether there is a service to stop.
systemctl daemon-reload || die "Could not reload systemd unit definitions."

UNIT_LOAD_STATE="$(systemctl show "$SERVICE" --property=LoadState --value 2>/dev/null || true)"
UNIT_ACTIVE_STATE="not-loaded"
if [[ "$UNIT_LOAD_STATE" == "loaded" ]]; then
  UNIT_ACTIVE_STATE="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
fi

WAS_INSTALLED=0
SERVICE_WAS_ACTIVE=0
if [[ -n "$OLD_TARGET" || "$UNIT_LOAD_STATE" == "loaded" ]]; then
  WAS_INSTALLED=1
fi

case "$UNIT_ACTIVE_STATE" in
  active|activating|reloading|deactivating)
    SERVICE_WAS_ACTIVE=1
    log "The active Euryphos service remains online until release staging is complete and the final maintenance window begins."
    ;;
  inactive|failed|dead|not-loaded)
    log "The Euryphos service is not active (systemd state: $UNIT_ACTIVE_STATE); its inactive state will be preserved."
    ;;
  *)
    die "Cannot safely determine whether $SERVICE is running (load state: $UNIT_LOAD_STATE; active state: $UNIT_ACTIVE_STATE)."
    ;;
esac

# Binary download, checksum validation, build, and release staging are complete.
# The single operator approval authorizes activation after a verified backup; do not prompt again.
confirm_service_activation

# Stop only the Euryphos application service after the operator approves activation.
# SQLite is embedded in this process, so it has no separate daemon to restart.
if [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]]; then
  log "Stopping $SERVICE for the final database backup and release activation."
  systemctl stop "$SERVICE" || die "Could not stop active $SERVICE; the active release link was not changed."
fi

BACKUP_PATH=""
if [[ -s "$DB_PATH" ]]; then
  BACKUP_PATH="${BACKUP_DIR}/euryphos-$(date -u +%Y%m%dT%H%M%SZ)-${VERSION_DIR_NAME}.sqlite"
  log "Creating the final pre-upgrade SQLite backup with the application stopped: $BACKUP_PATH."
  if ! sqlite3 "$DB_PATH" ".backup '$BACKUP_PATH'"; then
    if [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]]; then
      systemctl start "$SERVICE" || log "WARNING: the previous Euryphos service could not be restarted after backup failure."
    fi
    die "SQLite backup failed; the previous release remains active."
  fi
  BACKUP_CHECK="$(sqlite3 "$BACKUP_PATH" 'PRAGMA integrity_check;' 2>/dev/null || true)"
  if [[ "$BACKUP_CHECK" != "ok" ]]; then
    rm -f "$BACKUP_PATH"
    if [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]]; then
      systemctl start "$SERVICE" || log "WARNING: the previous Euryphos service could not be restarted after backup validation failure."
    fi
    die "SQLite backup integrity check failed; the previous release remains active."
  fi
  chown root:root "$BACKUP_PATH"
  chmod 0600 "$BACKUP_PATH"
fi

atomic_link() {
  local target="$1"
  local temporary="${CURRENT_LINK}.tmp.$$"
  rm -f "$temporary"
  ln -s "$target" "$temporary"
  mv -Tf "$temporary" "$CURRENT_LINK"
}

restore_previous_installation() {
  log "The new service did not become healthy; restoring the previous installation."
  systemctl stop "$SERVICE" >/dev/null 2>&1 || true
  if [[ -n "$OLD_TARGET" && -x "${OLD_TARGET}/euryphos-server" ]]; then
    atomic_link "$OLD_TARGET"
    if [[ -f "${OLD_TARGET}/euryphos.service" ]]; then
      install -o root -g root -m 0644 "${OLD_TARGET}/euryphos.service" "/etc/systemd/system/${SERVICE}"
    fi
  else
    rm -f "$CURRENT_LINK"
  fi
  if [[ -n "$BACKUP_PATH" && -s "$BACKUP_PATH" ]]; then
    rm -f "${DB_PATH}-wal" "${DB_PATH}-shm"
    install -o euryphos -g euryphos -m 0600 "$BACKUP_PATH" "$DB_PATH"
    log "Restored the pre-upgrade SQLite backup."
  fi
  systemctl daemon-reload
  if [[ -n "$OLD_TARGET" && -x "${OLD_TARGET}/euryphos-server" ]]; then
    if [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]]; then
      systemctl start "$SERVICE" || log "WARNING: the previous service version did not restart automatically."
    else
      log "The previous service was not running before the update; leaving it stopped after rollback."
    fi
  else
    systemctl disable "$SERVICE" >/dev/null 2>&1 || true
  fi
}

show_service_diagnostics() {
  log "Service diagnostics:"
  systemctl status "$SERVICE" --no-pager -l 2>&1 | tail -n 60 || true
  log "Recent service journal:"
  journalctl -u "$SERVICE" -n 80 --no-pager 2>&1 | tail -n 80 || true
}

if ! atomic_link "$NEW_RELEASE"; then
  show_service_diagnostics
  restore_previous_installation
  die "Could not switch the active release link; the previous installation was restored when available."
fi
if ! install -o root -g root -m 0644 "${NEW_RELEASE}/euryphos.service" "/etc/systemd/system/${SERVICE}"; then
  show_service_diagnostics
  restore_previous_installation
  die "Could not install the updated systemd unit; the previous installation was restored when available."
fi
log "Reloading systemd and enabling ${SERVICE}."
if ! systemctl daemon-reload; then
  show_service_diagnostics
  restore_previous_installation
  die "systemd could not reload the updated service definition; the previous installation was restored when available."
fi
if ! systemctl enable "$SERVICE"; then
  show_service_diagnostics
  restore_previous_installation
  die "systemd could not enable the updated service; the previous installation was restored when available."
fi

VERIFY_SERVICE=1
if [[ "$SERVICE_WAS_ACTIVE" -eq 1 ]]; then
  log "Restarting only $SERVICE to activate $VERSION."
  if ! systemctl restart "$SERVICE"; then
    show_service_diagnostics
    restore_previous_installation
    die "The updated Euryphos service failed to restart. The previous installation was restored when available."
  fi
elif [[ "$WAS_INSTALLED" -eq 1 ]]; then
  VERIFY_SERVICE=0
  log "Preserving the previously inactive service state; the updated release will be used on its next start."
else
  log "Starting $SERVICE for the first installation."
  if ! systemctl start "$SERVICE"; then
    show_service_diagnostics
    restore_previous_installation
    die "The initial Euryphos service start failed."
  fi
fi

API_LISTEN_ADDR="$(read_env_value EURYPHOS_API_LISTEN)"
API_LISTEN_ADDR="${API_LISTEN_ADDR:-:80}"
API_PORT="${API_LISTEN_ADDR##*:}"
UI_LISTEN_ADDR="$(read_env_value EURYPHOS_LISTEN)"
UI_LISTEN_ADDR="${UI_LISTEN_ADDR:-:8080}"
UI_PORT="${UI_LISTEN_ADDR##*:}"
for listener in "$API_PORT" "$UI_PORT"; do
  [[ "$listener" =~ ^[0-9]{1,5}$ && "$listener" -gt 0 && "$listener" -le 65535 ]] || {
    show_service_diagnostics
    restore_previous_installation
    die "Both EURYPHOS_API_LISTEN and EURYPHOS_LISTEN must end in valid TCP port numbers."
  }
done
if [[ "$VERIFY_SERVICE" -eq 1 ]]; then
  log "Waiting for API health on 127.0.0.1:${API_PORT} (up to 120 seconds)."
  HEALTHY=0
  for attempt in {1..120}; do
    if curl -fsS --connect-timeout 2 --max-time 3 "http://127.0.0.1:${API_PORT}/api/health" 2>/dev/null | jq -e '.status == "ok"' >/dev/null 2>&1; then
      HEALTHY=1
      break
    fi
    if (( attempt % 10 == 0 )); then
      ACTIVE_STATE="$(systemctl show "$SERVICE" --property=ActiveState --value 2>/dev/null || true)"
      SUB_STATE="$(systemctl show "$SERVICE" --property=SubState --value 2>/dev/null || true)"
      log "API health check pending (${attempt}/120 seconds; systemd state: ${ACTIVE_STATE:-unknown}/${SUB_STATE:-unknown})."
      if [[ "$ACTIVE_STATE" == "failed" ]]; then break; fi
    fi
    sleep 1
  done
  if [[ "$HEALTHY" -ne 1 ]]; then
    show_service_diagnostics
    restore_previous_installation
    die "API health check failed for $VERSION. The diagnostics above show why the service did not become healthy."
  fi
  if ! curl -fsS --connect-timeout 2 --max-time 3 "http://127.0.0.1:${UI_PORT}/login" >/dev/null 2>&1; then
    show_service_diagnostics
    restore_previous_installation
    die "Web UI check failed on TCP port ${UI_PORT}; the previous installation was restored when available."
  fi
  log "API and web UI listener checks passed."
else
  ui_warn "The service was inactive before this upgrade and remains inactive; listener checks were skipped to preserve operator intent."
fi

chown euryphos:euryphos "$DATA_DIR"
chmod 0700 "$DATA_DIR"
log "Euryphos $VERSION is active and passed its local SQLite health check."
if [[ -n "$STAGED_MANIFEST_FILE" && -s "$STAGED_MANIFEST_FILE" ]]; then
  chown euryphos:euryphos "$STAGED_MANIFEST_FILE"
  chmod 0600 "$STAGED_MANIFEST_FILE"
  mv -f -- "$STAGED_MANIFEST_FILE" "$MANIFEST_FILE" || die "Could not atomically publish the updated deployment manifest."
  STAGED_MANIFEST_FILE=""
  log "Deployment manifest updated at $MANIFEST_FILE; existing cluster node and connection entries were preserved."
fi
if [[ -n "$BACKUP_PATH" ]]; then
  log "Pre-upgrade database backup retained at $BACKUP_PATH."
fi
log "Sign in with a local administrator username and password."
log "Administrator account management is currently transitional; the target location is Main Server → Maintenance."
log "Service status: systemctl status $SERVICE"
log "Logs: journalctl -u $SERVICE -f"
show_web_access
offer_container_reboot
