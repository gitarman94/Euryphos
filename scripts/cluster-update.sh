#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

OWNER="gitarman94"
REPO="Euryphos"
GITHUB_API="https://api.github.com/repos/${OWNER}/${REPO}"
MASTER_URL=""
USERNAME=""
VERSION="${EURYPHOS_VERSION:-}"
SOURCE_BUILD=0
PLAN_ONLY=0

log() { printf '[euryphos-cluster-update] %s\n' "$*"; }
die() { printf '[euryphos-cluster-update] ERROR: %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage:
  cluster-update.sh --master-url https://euryphos.example.com [options]

Options:
  --master-url URL   HTTPS base URL for the Euryphos Master API/reverse proxy.
  --username NAME    Master administrator username (password is prompted).
  --version TAG      Install a specific published Euryphos release.
  --source-build     Build the selected pinned main commit on the remote Debian host (development mode).
  --plan-only        Authenticate and display the Master deployment plan without changes.
  --help             Show this help.

The client runs on an administrator workstation. It retrieves the authoritative
cluster manifest from the Master over HTTPS, then connects to supported Linux
Master nodes through the workstation's OpenSSH configuration and agent.

The Master login currently uses a local Euryphos administrator account;
AD/Entra federation is not implemented yet. Remote host credentials are not
saved by this script. Configure host keys, SSH user, identity and supported
AD/Kerberos authentication in the workstation's normal OpenSSH configuration.
Entra/Azure SSH authentication requires a customer-specific SSH integration.
The remote account must have the configured privilege level (root, or sudo
access where the manifest requests sudo).
EOF
}

while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --master-url)
      [[ "$#" -ge 2 ]] || die "--master-url requires a value"
      MASTER_URL="$2"; shift 2 ;;
    --username)
      [[ "$#" -ge 2 ]] || die "--username requires a value"
      USERNAME="$2"; shift 2 ;;
    --version)
      [[ "$#" -ge 2 ]] || die "--version requires a value"
      VERSION="$2"; shift 2 ;;
    --source-build)
      SOURCE_BUILD=1; shift ;;
    --plan-only)
      PLAN_ONLY=1; shift ;;
    --help|-h)
      usage; exit 0 ;;
    *)
      die "Unknown option: $1" ;;
  esac
done

[[ -n "$MASTER_URL" ]] || { usage >&2; die "The Master HTTPS URL is required."; }
case "$MASTER_URL" in
  https://*) ;;
  *) die "The Master URL must use HTTPS. The cluster manifest and administrator session must not travel over plain HTTP." ;;
esac
[[ "$MASTER_URL" != *"?"* && "$MASTER_URL" != *"#"* && "$MASTER_URL" != *"@"* ]] || die "The Master URL must not contain user information, query parameters or fragments."
while [[ "$MASTER_URL" == */ ]]; do MASTER_URL="${MASTER_URL%/}"; done

[[ "$VERSION" == "" || "$VERSION" =~ ^[A-Za-z0-9._-]{1,80}$ ]] || die "The release version contains unsupported characters."
[[ "$SOURCE_BUILD" == "0" || -z "$VERSION" ]] || die "--source-build cannot be combined with --version."
for required in curl jq ssh scp bash; do
  command -v "$required" >/dev/null 2>&1 || die "Required workstation command not found: $required"
done

TMP_DIR="$(mktemp -d)"
COOKIE_JAR="${TMP_DIR}/cookies.txt"
LOGIN_RESPONSE="${TMP_DIR}/login.json"
MANIFEST_FILE="${TMP_DIR}/manifest.json"
REMOTE_INSTALLER="${TMP_DIR}/install.sh"
chmod 0700 "$TMP_DIR"

cleanup() {
  if [[ -s "$COOKIE_JAR" && -n "$MASTER_URL" ]]; then
    local csrf_token
    csrf_token="$(awk '$6 == "euryphos_csrf" { value=$7 } END { print value }' "$COOKIE_JAR" 2>/dev/null || true)"
    if [[ -n "$csrf_token" ]]; then
      printf 'header = "X-Euryphos-CSRF: %s"\n' "$csrf_token" | \
        curl --config - --silent --show-error --max-time 10 --cookie "$COOKIE_JAR" --cookie-jar "$COOKIE_JAR" \
          --request POST "$MASTER_URL/api/v1/auth/logout" >/dev/null 2>&1 || true
      unset csrf_token
    fi
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

if [[ -z "$USERNAME" ]]; then
  [[ -r /dev/tty && -w /dev/tty ]] || die "Interactive authentication is required; supply --username and run from a terminal."
  printf 'Master administrator username: ' > /dev/tty
  IFS= read -r USERNAME < /dev/tty || USERNAME=""
fi
[[ -n "$USERNAME" ]] || die "A Master administrator username is required."
[[ -r /dev/tty && -w /dev/tty ]] || die "The Master password must be entered through a terminal."
printf 'Master administrator password: ' > /dev/tty
IFS= read -r -s PASSWORD < /dev/tty || PASSWORD=""
printf '\n' > /dev/tty
[[ -n "$PASSWORD" ]] || die "The Master password was empty."

# Build the JSON request through a pipe so the password is not placed in jq's
# command-line arguments. The temporary cookie jar is private and removed on exit.
HTTP_STATUS="$(printf '%s\0%s' "$USERNAME" "$PASSWORD" | jq -Rs 'split("\u0000") | {username:.[0],password:.[1]}' | \
  curl --silent --show-error --output "$LOGIN_RESPONSE" --write-out '%{http_code}' \
    --connect-timeout 10 --max-time 30 --cookie-jar "$COOKIE_JAR" --cookie "$COOKIE_JAR" \
    --header 'Content-Type: application/json' --data-binary @- \
    "$MASTER_URL/api/v1/auth/session")" || die "Could not connect to the Master login API."
unset PASSWORD
[[ "$HTTP_STATUS" == "200" ]] || die "Master authentication failed (HTTP ${HTTP_STATUS}). Check credentials and the configured identity provider."

log "Authenticated to the Master. Retrieving its authoritative deployment manifest."
HTTP_STATUS="$(curl --silent --show-error --output "$MANIFEST_FILE" --write-out '%{http_code}' \
  --connect-timeout 10 --max-time 30 --cookie "$COOKIE_JAR" \
  "$MASTER_URL/api/v1/deployment/manifest")" || die "Could not retrieve the deployment manifest."
[[ "$HTTP_STATUS" == "200" ]] || die "The Master did not return a deployment manifest (HTTP ${HTTP_STATUS}). Upgrade the Master installer/server first."
MANIFEST_SIZE="$(wc -c < "$MANIFEST_FILE" | tr -d '[:space:]')"
[[ -s "$MANIFEST_FILE" && "$MANIFEST_SIZE" =~ ^[0-9]+$ && "$MANIFEST_SIZE" -le 1048576 ]] || die "The deployment manifest is empty or exceeds the 1 MiB limit."
jq -e '
  type == "object" and
  .schema_version == 1 and
  (.deployment_id | type == "string" and length > 0) and
  (.master_node_id | type == "string" and length > 0) and
  (.nodes | type == "array" and length > 0 and length <= 1024) and
  (.master_node_id as $id | any(.nodes[]; .id == $id))
' "$MANIFEST_FILE" >/dev/null || die "The Master returned an invalid or unsupported deployment manifest."

MASTER_COUNT="$(jq '[.nodes[] | select(any(.components[]?; .name == "master" and (.state == "installed" or .state == "active")) )] | length' "$MANIFEST_FILE")"
[[ "$MASTER_COUNT" == "1" ]] || die "This updater currently supports one active Master node. Multi-Master/HA rolling upgrades are not supported by the current server."

MASTER_NODE="$(jq -c '.nodes[] | select(any(.components[]?; .name == "master" and (.state == "installed" or .state == "active")))' "$MANIFEST_FILE")"
NODE_ID="$(jq -r '.id' <<< "$MASTER_NODE")"
NODE_NAME="$(jq -r '.fqdn // .hostname // empty' <<< "$MASTER_NODE")"
REMOTE_HOST="$(jq -r '.management.host // .fqdn // .hostname // empty' <<< "$MASTER_NODE")"
REMOTE_PORT="$(jq -r '.management.port // 22' <<< "$MASTER_NODE")"
TRANSPORT="$(jq -r '.management.transport // empty' <<< "$MASTER_NODE")"
ELEVATION="$(jq -r '.management.privilege_escalation // "sudo"' <<< "$MASTER_NODE")"

[[ "$TRANSPORT" == "ssh" ]] || die "Master node transport '$TRANSPORT' is not supported by this workstation updater."
[[ "$REMOTE_HOST" =~ ^[A-Za-z0-9][A-Za-z0-9._:-]*$ ]] || die "Master management host is missing or contains unsupported characters; configure a DNS name, IP address or SSH host alias in Setup."
[[ "$REMOTE_PORT" =~ ^[0-9]{1,5}$ ]] && (( REMOTE_PORT >= 1 && REMOTE_PORT <= 65535 )) || die "Master management SSH port is invalid."
case "$ELEVATION" in
  sudo|none) ;;
  *) die "Unsupported privilege escalation mode '$ELEVATION' in the Master manifest." ;;
esac

# The current server supports an embedded SQLite database and a single Master.
# Never attempt to update a separate messaging/database service until its
# component-specific installer and runtime integration have shipped.
UNSUPPORTED_COMPONENTS="$(jq -r '
  [.nodes[].components[]? | select(.state == "installed" or .state == "active") | select(((.name == "database") and (.engine == "sqlite") and (.placement == "embedded")) | not) | select(.name != "master")] | map(.name) | unique | join(",")
' "$MANIFEST_FILE")"
[[ -z "$UNSUPPORTED_COMPONENTS" ]] || die "The manifest contains server components without an implemented updater: ${UNSUPPORTED_COMPONENTS}. No hosts were changed."

printf '\nEuryphos deployment update plan\n'
printf '  Deployment:      %s\n' "$(jq -r '.deployment_id' "$MANIFEST_FILE")"
printf '  Profile:         %s\n' "$(jq -r '.profile // "unspecified"' "$MANIFEST_FILE")"
printf '  Master node:     %s (%s)\n' "$NODE_NAME" "$NODE_ID"
printf '  SSH destination: %s:%s\n' "$REMOTE_HOST" "$REMOTE_PORT"
printf '  Privilege mode:  %s\n' "$ELEVATION"
printf '  Release:         %s\n' "${VERSION:-latest published release}"
printf '\n'
log "Remote authentication uses the workstation's SSH agent/configuration. No SSH password, key or Master login password is written to the manifest."

if [[ "$PLAN_ONLY" -eq 1 ]]; then
  log "Plan-only requested. No remote host was changed."
  exit 0
fi

[[ -r /dev/tty && -w /dev/tty ]] || die "Executing a cluster update requires an interactive terminal for explicit approval and any remote sudo prompt."
printf 'Type UPDATE EURYPHOS CLUSTER to approve this operation: ' > /dev/tty
IFS= read -r APPROVAL < /dev/tty || APPROVAL=""
[[ "$APPROVAL" == "UPDATE EURYPHOS CLUSTER" ]] || die "Update cancelled; no remote host was changed."

log "Resolving the current installer source revision."
SOURCE_SHA="$(curl --silent --show-error --fail --connect-timeout 10 --max-time 30 "$GITHUB_API/commits/main" | jq -er '.sha')" || die "Could not resolve the current installer source revision."
[[ "$SOURCE_SHA" =~ ^[[:xdigit:]]{40}$ ]] || die "GitHub returned an invalid installer source revision."
curl --silent --show-error --fail --location --connect-timeout 10 --max-time 60 \
  "https://raw.githubusercontent.com/${OWNER}/${REPO}/${SOURCE_SHA}/scripts/install.sh" -o "$REMOTE_INSTALLER" || die "Could not download the pinned server installer."
bash -n "$REMOTE_INSTALLER" || die "The downloaded installer did not pass Bash syntax validation."

REMOTE_SCRIPT="/tmp/euryphos-installer-$SOURCE_SHA-$$.sh"
SCP_ARGS=(-o StrictHostKeyChecking=yes -o BatchMode=no -o ConnectTimeout=15 -P "$REMOTE_PORT")
log "Transferring the pinned installer to $REMOTE_HOST using SCP with strict host-key verification."
if ! scp "${SCP_ARGS[@]}" "$REMOTE_INSTALLER" "$REMOTE_HOST:$REMOTE_SCRIPT"; then
  die "Could not transfer the installer to $REMOTE_HOST. No update was started."
fi

REMOTE_COMMAND="chmod 700 '$REMOTE_SCRIPT' || exit 1; "
REMOTE_ENV="EURYPHOS_CONFIRM_UPGRADE=1"
if [[ "$SOURCE_BUILD" == "1" ]]; then
  REMOTE_ENV+=" EURYPHOS_SOURCE_BUILD=1 EURYPHOS_SOURCE_SHA=$SOURCE_SHA"
elif [[ -n "$VERSION" ]]; then
  REMOTE_ENV+=" EURYPHOS_VERSION=$VERSION"
fi
if [[ "$ELEVATION" == "sudo" ]]; then
  REMOTE_COMMAND+="sudo env $REMOTE_ENV bash '$REMOTE_SCRIPT' upgrade; "
else
  REMOTE_COMMAND+="$REMOTE_ENV bash '$REMOTE_SCRIPT' upgrade; "
fi
REMOTE_COMMAND+="status=\$?; rm -f '$REMOTE_SCRIPT'; exit \$status"
log "Connecting to $REMOTE_HOST over SSH. Host-key verification is required; an interactive terminal is allocated only for remote administrator/sudo prompts."
SSH_ARGS=(-tt -o StrictHostKeyChecking=yes -o BatchMode=no -o ConnectTimeout=15 -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -p "$REMOTE_PORT")
if ! ssh "${SSH_ARGS[@]}" "$REMOTE_HOST" "$REMOTE_COMMAND"; then
  ssh "${SSH_ARGS[@]}" "$REMOTE_HOST" "rm -f '$REMOTE_SCRIPT'" >/dev/null 2>&1 || true
  die "Remote upgrade failed on $REMOTE_HOST. The remote installer reports its backup, health-check and rollback result; no additional nodes were changed."
fi
log "The remote Master installer completed successfully. Verify service health with the Master health endpoint and systemd journal."
log "This early updater currently upgrades the single Master only. NATS and external database component updaters will be enabled after those runtimes are implemented."
