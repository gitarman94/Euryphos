#!/usr/bin/env bash
# Load and remove the compiled, narrowly scoped Euryphos SELinux policy.
# This script never changes the host SELinux mode and never generates allow
# rules from AVC records.
set -Eeuo pipefail

log() { printf '[euryphos-selinux] %s\n' "$*"; }
die() { printf '[euryphos-selinux] ERROR: %s\n' "$*" >&2; return 1; }

euryphos_selinux_require_tools() {
  [[ "${EUID}" -eq 0 ]] || { die "SELinux policy operations must run as root."; return 1; }
  local command_name
  for command_name in getenforce semodule semanage restorecon matchpathcon; do
    command -v "$command_name" >/dev/null 2>&1 || {
      die "Required SELinux command is unavailable: $command_name"
      return 1
    }
  done
  local mode
  mode="$(getenforce 2>/dev/null || true)"
  case "$mode" in
    Enforcing|Permissive) ;;
    Disabled)
      die "SELinux is disabled. Euryphos will not change the host SELinux mode."
      return 1
      ;;
    *)
      die "Could not determine SELinux mode (getenforce returned: ${mode:-empty})."
      return 1
      ;;
  esac
  if [[ "$mode" == "Permissive" ]]; then
    log "SELinux is Permissive; labels and policy will be installed, but access denials are not enforced."
  fi
}

euryphos_selinux_module_installed() {
  semodule -l 2>/dev/null | awk '$1 == "euryphos" { found=1 } END { exit !found }'
}

# Remove only the exact local fcontext mappings introduced by the older
# baseline-label adapter. Unknown operator mappings are never overwritten.
euryphos_selinux_remove_legacy_fcontexts() {
  local listing pattern expected actual
  listing="$(semanage fcontext -l -C 2>/dev/null)" || {
    die "Could not inspect administrator-defined SELinux file-context mappings."
    return 1
  }
  while IFS='|' read -r pattern expected; do
    [[ -n "$pattern" ]] || continue
    actual="$(EURYPHOS_WANTED_FCONTEXT="$pattern" awk '$1 == ENVIRON["EURYPHOS_WANTED_FCONTEXT"] { print $NF; found=1 } END { if (!found) exit 1 }' <<< "$listing" 2>/dev/null || true)"
    [[ -n "$actual" ]] || continue
    if [[ "$actual" != *":$expected:"* ]]; then
      die "Refusing to replace an operator SELinux file-context mapping for $pattern ($actual)."
      return 1
    fi
    semanage fcontext -d "$pattern" || { die "Could not remove the verified legacy file-context mapping for $pattern."; return 1; }
  done <<'LEGACY'
/opt/euryphos(/.*)?|usr_t
/etc/euryphos(/.*)?|etc_t
/var/lib/euryphos(/.*)?|var_lib_t
/var/lib/nats(/.*)?|var_lib_t
/etc/systemd/system/euryphos(-nats)?\.service|systemd_unit_file_t
LEGACY
}

euryphos_selinux_custom_nats_port_type() {
  local target_port="$1"
  local listing
  [[ "$target_port" == "4222" || "$target_port" == "4223" ]] || {
    die "Unsupported Euryphos NATS SELinux port: $target_port"
    return 1
  }
  listing="$(semanage port -l -C 2>/dev/null)" || {
    die "Could not inspect administrator-defined SELinux port mappings."
    return 1
  }
  awk -v target_port="$target_port" '
    $2 == "tcp" {
      count = split($3, entries, ",")
      for (i = 1; i <= count; i++) {
        gsub(/[[:space:]]/, "", entries[i])
        if (entries[i] == target_port) {
          print $1
          exit
        }
        split(entries[i], bounds, "-")
        if (bounds[2] != "" && target_port >= bounds[1] && target_port <= bounds[2]) {
          print $1
          exit
        }
      }
    }
  ' <<< "$listing"
}

euryphos_selinux_check_nats_port() {
  local port current
  for port in 4222 4223; do
    current="$(euryphos_selinux_custom_nats_port_type "$port")" || return 1
    if [[ -n "$current" && "$current" != "euryphos_nats_port_t" ]]; then
      die "TCP port $port is covered by an operator-defined SELinux mapping ($current); refusing to replace it."
      return 1
    fi
  done
}

euryphos_selinux_ensure_nats_port() {
  local port current
  for port in 4222 4223; do
    current="$(euryphos_selinux_custom_nats_port_type "$port")" || return 1
    if [[ "$current" == "euryphos_nats_port_t" ]]; then
      continue
    fi
    if [[ -n "$current" ]]; then
      die "TCP port $port is covered by an operator-defined SELinux mapping ($current); refusing to replace it."
      return 1
    fi
    semanage port -a -t euryphos_nats_port_t -p tcp "$port" || {
      die "Could not add the Euryphos NATS SELinux port mapping for TCP $port."
      return 1
    }
  done
}

# Remove only legacy local overrides from the earlier installer adapter.
# The current port label is part of the compiled policy module itself.
euryphos_selinux_remove_legacy_nats_port() {
  local port current
  for port in 4222 4223; do
    current="$(euryphos_selinux_custom_nats_port_type "$port")" || return 1
    if [[ "$current" == "euryphos_nats_port_t" ]]; then
      semanage port -d -p tcp "$port" || {
        die "Could not remove the legacy Euryphos NATS SELinux override for TCP $port."
        return 1
      }
    elif [[ -n "$current" ]]; then
      die "TCP port $port is now covered by a different operator-defined mapping ($current); refusing to remove it."
      return 1
    fi
  done
}

euryphos_selinux_restore_contexts() {
  local install_root="${1:-/opt/euryphos}"
  local config_dir="${2:-/etc/euryphos}"
  local data_dir="${3:-/var/lib/euryphos}"
  local systemd_dir="${4:-/etc/systemd/system}"
  local setup_proof_dir="${5:-/run/euryphos-setup-bootstrap}"
  local nats_data="/var/lib/nats"
  local -a paths=()
  local path
  for path in "$install_root" "$config_dir" "$data_dir" "$nats_data" \
    "$systemd_dir/euryphos.service" "$systemd_dir/euryphos-nats.service" \
    "$systemd_dir/multi-user.target.wants/euryphos.service" \
    "$systemd_dir/multi-user.target.wants/euryphos-nats.service" "$setup_proof_dir"; do
    [[ -e "$path" || -L "$path" ]] && paths+=("$path")
  done
  if (("${#paths[@]}" > 0)); then
    restorecon -RF -- "${paths[@]}" || { die "restorecon failed while applying Euryphos labels."; return 1; }
    for path in "${paths[@]}"; do
      [[ -e "$path" || -L "$path" ]] || continue
      matchpathcon -V "$path" >/dev/null || {
        die "SELinux context verification failed for $path."
        return 1
      }
    done
  fi
}

euryphos_selinux_install() {
  local module="${1:-}" install_root="${2:-/opt/euryphos}" config_dir="${3:-/etc/euryphos}" data_dir="${4:-/var/lib/euryphos}" systemd_dir="${5:-/etc/systemd/system}" setup_proof_dir="${6:-/run/euryphos-setup-bootstrap}"
  [[ -n "$module" && -f "$module" && ! -L "$module" && -s "$module" ]] || {
    die "Compiled Euryphos SELinux policy module is missing or unsafe."
    return 1
  }
  [[ "$(stat -c '%u:%g:%a' "$module" 2>/dev/null || true)" == "0:0:644" ]] || {
    die "Compiled SELinux policy module must be root-owned mode 0644."
    return 1
  }
  euryphos_selinux_require_tools || return 1
  euryphos_selinux_check_nats_port || return 1
  euryphos_selinux_remove_legacy_fcontexts || return 1
  semodule -i "$module" || { die "Could not load the Euryphos SELinux policy module."; return 1; }
  euryphos_selinux_ensure_nats_port || return 1
  euryphos_selinux_restore_contexts "$install_root" "$config_dir" "$data_dir" "$systemd_dir" "$setup_proof_dir" || return 1
  log "Dedicated Euryphos server, PKI-helper and NATS SELinux domains are installed."
}

euryphos_selinux_remove() {
  local install_root="${1:-/opt/euryphos}" config_dir="${2:-/etc/euryphos}" data_dir="${3:-/var/lib/euryphos}" systemd_dir="${4:-/etc/systemd/system}" setup_proof_dir="${5:-/run/euryphos-setup-bootstrap}"
  euryphos_selinux_require_tools || return 1
  euryphos_selinux_remove_legacy_nats_port || return 1
  if euryphos_selinux_module_installed; then
    semodule -r euryphos || { die "Could not unload the Euryphos SELinux policy module."; return 1; }
  fi
  euryphos_selinux_remove_legacy_fcontexts || return 1
  euryphos_selinux_restore_contexts "$install_root" "$config_dir" "$data_dir" "$systemd_dir" "$setup_proof_dir" || return 1
  log "Dedicated Euryphos SELinux policy has been removed; preserved files were relabeled using the remaining host policy."
}

# This file is sourced by the root installer and is also directly executable
# for controlled qualification/uninstall operations.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  action="${1:-}"
  shift || true
  case "$action" in
    install) euryphos_selinux_install "$@" ;;
    remove) euryphos_selinux_remove "$@" ;;
    status)
      euryphos_selinux_require_tools
      if euryphos_selinux_module_installed; then
        log "Euryphos policy module is installed."
      else
        log "Euryphos policy module is not installed."
      fi
      ;;
    *) die "Usage: selinux-policy.sh install <module.pp> [install-root] [config-dir] [data-dir] [systemd-dir] [setup-proof-dir] | remove [install-root] [config-dir] [data-dir] [systemd-dir] [setup-proof-dir] | status" ;;
  esac
fi
