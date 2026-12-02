#!/usr/bin/env bash
# Apply persistent SELinux file-context mappings for Euryphos host paths.
# This deliberately does not disable SELinux or generate allow rules from AVCs.
euryphos_ensure_fcontext() {
  local pattern="$1" type="$2" custom context
  custom="$(semanage fcontext -l -C 2>/dev/null || true)"
  context="$(EURYPHOS_WANTED_FCONTEXT="$pattern" awk '$1 == ENVIRON["EURYPHOS_WANTED_FCONTEXT"] { print $NF; found=1 } END { if (!found) exit 1 }' <<<"$custom" 2>/dev/null || true)"
  if [[ -n "$context" ]]; then
    if [[ "$context" == *":$type:"* ]]; then
      return 0
    fi
    semanage fcontext -m -t "$type" "$pattern"
  else
    semanage fcontext -a -t "$type" "$pattern"
  fi
}

euryphos_apply_selinux_file_contexts() {
  local mode path
  local -a existing=()
  command -v getenforce >/dev/null 2>&1 || {
    printf 'SELinux tools are unavailable; refusing an unlabelled RHEL-family install.\n' >&2
    return 1
  }
  command -v semanage >/dev/null 2>&1 || {
    printf 'semanage is required to maintain Euryphos SELinux file contexts.\n' >&2
    return 1
  }
  command -v restorecon >/dev/null 2>&1 || {
    printf 'restorecon is required to apply Euryphos SELinux file contexts.\n' >&2
    return 1
  }

  mode="$(getenforce 2>/dev/null || true)"
  case "$mode" in
    Enforcing|Permissive) ;;
    Disabled)
      printf 'SELinux is disabled. Euryphos will not change the host SELinux mode; enable SELinux and retry.\n' >&2
      return 1
      ;;
    *)
      printf 'Could not determine SELinux mode (getenforce returned: %s).\n' "$mode" >&2
      return 1
      ;;
  esac

  euryphos_ensure_fcontext '/opt/euryphos(/.*)?' usr_t
  euryphos_ensure_fcontext '/etc/euryphos(/.*)?' etc_t
  euryphos_ensure_fcontext '/var/lib/euryphos(/.*)?' var_lib_t
  euryphos_ensure_fcontext '/var/lib/nats(/.*)?' var_lib_t
  euryphos_ensure_fcontext '/etc/systemd/system/euryphos(-nats)?\.service' systemd_unit_file_t

  for path in "$@"; do
    [[ -e "$path" || -L "$path" ]] && existing+=("$path")
  done
  if (("${#existing[@]}" > 0)); then
    restorecon -RF "${existing[@]}"
  fi

  if [[ "$mode" == "Permissive" ]]; then
    printf 'SELinux is Permissive: expected file contexts were applied, but enforcement is not active.\n' >&2
  fi
}
