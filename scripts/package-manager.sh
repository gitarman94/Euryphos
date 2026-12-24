#!/usr/bin/env bash
# Shared, narrow OS package operations. Never perform a general OS upgrade.
euryphos_install_base_packages() {
  local manager="${1:-}"
  case "$manager" in
    apt)
      apt-get update
      DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        ca-certificates curl jq sqlite3 util-linux iproute2
      ;;
    dnf)
      dnf install -y --setopt=gpgcheck=1 \
        ca-certificates curl jq sqlite util-linux iproute shadow-utils coreutils \
        tar gzip policycoreutils policycoreutils-python-utils \
        selinux-policy-targeted gnupg2 rpm rpm-build cpio
      ;;
    *)
      printf 'Unsupported Euryphos package manager: %s\n' "$manager" >&2
      return 2
      ;;
  esac
}

euryphos_install_go_build_dependency() {
  local manager="${1:-}"
  case "$manager" in
    apt) apt-get install -y --no-install-recommends golang-go ;;
    dnf) dnf install -y --setopt=gpgcheck=1 golang ;;
    *)
      printf 'Unsupported Euryphos package manager: %s\n' "$manager" >&2
      return 2
      ;;
  esac
}


# SELinux policy compilation is a source-build-only dependency. Normal
# release installs use the precompiled, attested .pp module in the package.
euryphos_install_selinux_policy_build_dependency() {
  local manager="${1:-}"
  case "$manager" in
    dnf)
      dnf install -y --setopt=gpgcheck=1 selinux-policy-devel make
      ;;
    *)
      printf 'SELinux policy compilation is not configured for package manager: %s\n' "$manager" >&2
      return 2
      ;;
  esac
}

# Verify GitHub CLI's official RPM repository key against the current official
# fingerprints and keyring checksum before enabling its package repository.
euryphos_install_gh_cli_dnf() {
  local key_file repo_file actual_fingerprints fingerprint
  local repo_url="https://cli.github.com/packages/rpm/gh-cli.repo"
  local key_url="https://cli.github.com/packages/githubcli-archive-keyring.asc"
  local key_sha256="cec6e9ed82d3949ca5f4428cc968b41ef5e7416cb3653cdfc2a421977663bbfd"
  local expected_fingerprints=(
    "2C6106201985B60E6C7AC87323F3D4EA75716059"
    "7F38BBB59D064DBCB3D84D725612B36462313325"
  )

  key_file="$(mktemp)"
  repo_file="$(mktemp)"
  if ! curl -fsSL "$key_url" -o "$key_file"; then
    rm -f -- "$key_file" "$repo_file"
    printf 'Could not download the official GitHub CLI RPM signing key.\n' >&2
    return 1
  fi
  if ! printf '%s  %s\n' "$key_sha256" "$key_file" | sha256sum -c --status -; then
    rm -f -- "$key_file" "$repo_file"
    printf 'GitHub CLI RPM signing key checksum did not match the official value.\n' >&2
    return 1
  fi
  if ! actual_fingerprints="$(gpg --show-keys --with-colons "$key_file" 2>/dev/null | awk -F: '$1 == "fpr" { print toupper($10) }' | sort -u)"; then
    rm -f -- "$key_file" "$repo_file"
    printf 'Could not inspect the GitHub CLI RPM signing key.\n' >&2
    return 1
  fi
  for fingerprint in "${expected_fingerprints[@]}"; do
    if ! grep -Fxq "$fingerprint" <<<"$actual_fingerprints"; then
      rm -f -- "$key_file" "$repo_file"
      printf 'GitHub CLI RPM key fingerprint %s is missing.\n' "$fingerprint" >&2
      return 1
    fi
  done

  if ! curl -fsSL "$repo_url" -o "$repo_file"; then
    rm -f -- "$key_file" "$repo_file"
    printf 'Could not download the official GitHub CLI RPM repository definition.\n' >&2
    return 1
  fi
  if ! grep -Fxq '[gh-cli]' "$repo_file" ||
     ! grep -Eq '^baseurl=https://cli\.github\.com/packages/rpm/' "$repo_file" ||
     ! grep -Fxq 'gpgcheck=1' "$repo_file" ||
     ! grep -Eq '^gpgkey=' "$repo_file" ||
     [[ "$(grep -c '^gpgkey=' "$repo_file")" -ne 1 ]]; then
    rm -f -- "$key_file" "$repo_file"
    printf 'Official GitHub CLI RPM repository definition failed validation.\n' >&2
    return 1
  fi

  install -d -o root -g root -m 0755 /etc/pki/rpm-gpg /etc/yum.repos.d
  install -o root -g root -m 0644 "$key_file" /etc/pki/rpm-gpg/RPM-GPG-KEY-GitHub-CLI
  sed 's|^gpgkey=.*$|gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-GitHub-CLI|' "$repo_file" > "${repo_file}.local"
  install -o root -g root -m 0644 "${repo_file}.local" /etc/yum.repos.d/gh-cli.repo
  rm -f -- "$key_file" "$repo_file" "${repo_file}.local"

  # Refresh only the GitHub CLI repository and install only gh. Never run dnf
  # upgrade or change unrelated host packages.
  dnf makecache --refresh --disablerepo='*' --enablerepo=gh-cli
  dnf install -y --setopt=gpgcheck=1 --repo=gh-cli gh
}

# Numeric dotted version check, shared by APT and DNF hosts.
euryphos_version_at_least() {
  local actual="${1:-}" minimum="${2:-}" first
  [[ "$actual" =~ ^[0-9]+(\.[0-9]+){1,3}$ ]] || return 1
  [[ "$minimum" =~ ^[0-9]+(\.[0-9]+){1,3}$ ]] || return 1
  first="$(printf '%s\n%s\n' "$minimum" "$actual" | LC_ALL=C sort -V | head -n 1)"
  [[ "$first" == "$minimum" ]]
}
