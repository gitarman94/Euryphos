#!/usr/bin/env bash
# Read-only host platform classification. This does not install packages or
# mutate the host; deployment support is granted only by an explicit contract.
euryphos_platform_info() {
  local os_release="${1:-/etc/os-release}"
  [[ -r "$os_release" ]] || return 1

  (
    # os-release is the operating system's trusted, shell-compatible metadata.
    . "$os_release"
    local id="${ID:-}" version="${VERSION_ID:-}" family="unknown" manager="none" status="unsupported" major_version
    id="${id,,}"
    major_version="${version%%.*}"

    case "$id" in
      debian)
        family="debian"
        manager="apt"
        if [[ "$version" == "13" ]]; then status="supported"; fi
        ;;
      rhel|rocky|almalinux)
        family="rhel"
        manager="dnf"
        # The DNF adapter is limited to RHEL, Rocky and AlmaLinux major
        # versions 9 and 10. Real-host qualification remains a separate gate.
        if [[ "$version" =~ ^(9|10)(\.[0-9]+)?$ ]]; then status="supported"; fi
        ;;
      ol|centos)
        family="rhel"
        manager="dnf"
        case "$major_version" in 9|10) status="recognized-unsupported" ;; esac
        ;;
      *)
        case " ${ID_LIKE:-} " in
          *" debian "*) family="debian-compatible" ;;
          *" rhel "*|*" fedora "*) family="rhel-compatible" ;;
        esac
        ;;
    esac

    printf '%s|%s|%s|%s|%s\n' "$family" "$id" "$version" "$manager" "$status"
  )
}
