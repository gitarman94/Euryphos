#!/usr/bin/env bash
# Shared clean-target guard for the first-install shell entrypoint.
#
# The optional root argument exists only so CI can test the production path
# inventory inside a disposable directory. Production calls this function
# without arguments and therefore checks the fixed system paths.
euryphos_assert_clean_first_install_target() {
  local root="\${1:-}"
  local index path database identity identity_marker rc
  local -a artifacts=()
  local -a labels=(
    install_root active_release master_binary pki_helper nats_runtime
    config_root nats_config data_root manifest nats_data
    master_unit nats_unit master_vendor_unit nats_vendor_unit
    master_enabled_unit nats_enabled_unit
  )
  local -a paths=(
    /opt/euryphos
    /opt/euryphos/current
    /opt/euryphos/current/euryphos-server
    /opt/euryphos/current/euryphos-pki
    /opt/euryphos/components/nats/v2.15.3/nats-server
    /etc/euryphos
    /etc/euryphos/nats
    /var/lib/euryphos
    /var/lib/euryphos/deployment/manifest.json
    /var/lib/nats
    /etc/systemd/system/euryphos.service
    /etc/systemd/system/euryphos-nats.service
    /usr/lib/systemd/system/euryphos.service
    /usr/lib/systemd/system/euryphos-nats.service
    /etc/systemd/system/multi-user.target.wants/euryphos.service
    /etc/systemd/system/multi-user.target.wants/euryphos-nats.service
  )

  if [[ "$#" -gt 1 ]]; then
    printf '[euryphos] ERROR: clean-target guard accepts at most one test root.\n' >&2
    return 2
  fi
  if [[ -n "$root" ]]; then
    [[ "$root" == /* && "$root" != "/" && -d "$root" && ! -L "$root" ]] || {
      printf '[euryphos] ERROR: clean-target guard test root must be an existing non-symlink absolute directory.\n' >&2
      return 2
    }
    root="\${root%/}"
  fi

  for index in "\${!paths[@]}"; do
    path="\${root}\${paths[$index]}"
    if [[ -e "$path" || -L "$path" ]]; then
      artifacts+=("\${labels[$index]}")
    fi
  done

  command -v getent >/dev/null 2>&1 || {
    printf '[euryphos] ERROR: getent is required to verify a clean first-install target.\n' >&2
    return 1
  }
  for identity in "passwd:euryphos:euryphos_user" "group:euryphos:euryphos_group" \
                  "passwd:nats:nats_user" "group:nats:nats_group"; do
    IFS=: read -r database path identity_marker <<< "$identity"
    if getent "$database" "$path" >/dev/null 2>&1; then
      artifacts+=("$identity_marker")
    else
      rc=$?
      # glibc getent returns 2 when a key is absent. Other status codes mean
      # the identity database could not be checked, so fail closed.
      if [[ "$rc" -ne 2 ]]; then
        printf '[euryphos] ERROR: could not verify the %s identity database for %s (getent status %s).\n' "$database" "$path" "$rc" >&2
        return 1
      fi
    fi
  done

  if (("\${#artifacts[@]}" != 0)); then
    printf '[euryphos] ERROR: refusing clean installation; existing or partial Euryphos/NATS artifacts were found: %s\n' \
      "$(IFS=,; printf '%s' "\${artifacts[*]}")" >&2
    return 1
  fi
  return 0
}
