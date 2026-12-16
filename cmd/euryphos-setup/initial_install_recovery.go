package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const initialInstallArtifactsMarker = "__EURYPHOS_INITIAL_INSTALL_ARTIFACTS__="

// Remote NSS lookups and filesystem inspection must not hold Setup indefinitely.
// A timeout is treated as an unverified target and follows the inspection-only
// recovery path; it never authorizes installation.
const initialInstallArtifactInspectionTimeout = 2 * time.Minute
const initialInstallArtifactInspectionOutputLimit = 64 * 1024

const initialInstallArtifactsScript = `set -euo pipefail
command -v getent >/dev/null 2>&1 || { echo "getent is required to inspect Euryphos service identities" >&2; exit 41; }

artifacts=()
euryphos_user_present=false
nats_user_present=false

add_path() {
  local name="$1" path="$2"
  if [[ -e "$path" || -L "$path" ]]; then
    artifacts+=("$name")
  fi
}
add_identity() {
  local kind="$1" name="$2" marker="$3" status
  if getent "$kind" "$name" >/dev/null 2>&1; then
    artifacts+=("$marker")
    # Reuse this verified lookup later; a second NSS query could fail and
    # accidentally skip the service-group isolation check.
    case "$kind:$name" in
      passwd:euryphos) euryphos_user_present=true ;;
      passwd:nats) nats_user_present=true ;;
    esac
  else
    status="$?"
    # glibc getent uses status 2 for a key that is not present. Other
    # failures mean NSS could not reliably establish whether the identity
    # exists, so the inspection must stop instead of declaring the target clean.
    [[ "$status" -eq 2 ]] || {
      echo "could not inspect the $kind identity database for $name (getent status $status)" >&2
      exit 50
    }
  fi
}

add_path install_root /opt/euryphos
add_path active_release /opt/euryphos/current
add_path master_binary /opt/euryphos/current/euryphos-server
add_path pki_helper /opt/euryphos/current/euryphos-pki
add_path nats_runtime /opt/euryphos/components/nats/v2.15.3/nats-server
add_path config_root /etc/euryphos
add_path nats_config /etc/euryphos/nats
add_path data_root /var/lib/euryphos
add_path manifest /var/lib/euryphos/deployment/manifest.json
add_path nats_data /var/lib/nats
add_path master_unit /etc/systemd/system/euryphos.service
add_path nats_unit /etc/systemd/system/euryphos-nats.service
add_path master_vendor_unit /usr/lib/systemd/system/euryphos.service
add_path nats_vendor_unit /usr/lib/systemd/system/euryphos-nats.service
add_path master_enabled_unit /etc/systemd/system/multi-user.target.wants/euryphos.service
add_path nats_enabled_unit /etc/systemd/system/multi-user.target.wants/euryphos-nats.service
add_identity passwd euryphos euryphos_user
add_identity group euryphos euryphos_group
add_identity passwd nats nats_user
add_identity group nats nats_group

if [[ "$euryphos_user_present" == true && "$nats_user_present" == true ]]; then
  euryphos_primary_group="$(id -gn euryphos)" || { echo "could not inspect the Euryphos primary group" >&2; exit 50; }
  nats_primary_group="$(id -gn nats)" || { echo "could not inspect the NATS primary group" >&2; exit 51; }
  euryphos_groups=" $(id -nG euryphos) " || { echo "could not inspect Euryphos group isolation" >&2; exit 52; }
  nats_groups=" $(id -nG nats) " || { echo "could not inspect NATS group isolation" >&2; exit 53; }
  [[ "$euryphos_primary_group" == "euryphos" && "$nats_primary_group" == "nats" ]] || {
    echo "Euryphos and NATS service identities must retain their dedicated primary groups" >&2
    exit 54
  }
  [[ "$euryphos_groups" != *" nats "* && "$nats_groups" != *" euryphos "* ]] || {
    echo "Euryphos and NATS service identities must not share each other's private-key group" >&2
    exit 55
  }
fi


# BEGIN active Setup first-install process guard
# A lost SSH channel does not prove the target-side command was terminated.
# Never report a clean or recoverable state while the exact staged installer
# is still executing; the operator must wait and then repeat read-only inspection.
for proc in /proc/[0-9]*; do
  [[ -r "$proc/comm" && -r "$proc/cmdline" ]] || continue
  IFS= read -r process_comm <"$proc/comm" || continue
  [[ "$process_comm" == "bash" ]] || continue
  process_args=()
  mapfile -d '' -t process_args <"$proc/cmdline" 2>/dev/null || continue
  (("${#process_args[@]}" >= 3)) || continue
  [[ "${process_args[1]}" == /tmp/euryphos-setup-*.sh && "${process_args[2]}" == "install" ]] || continue
  echo "a Setup first-install installer process is still active; the remote outcome cannot yet be inspected safely" >&2
  exit 72
done
# END active Setup first-install process guard

# A clean target has no Euryphos-owned paths or service identities. Return before
# requiring the protected NATS directories, which are correctly absent on a clean
# machine. Any partial Euryphos footprint continues through the strict checks below.
if ((${#artifacts[@]} == 0)); then
  printf '%snone\n' '__EURYPHOS_INITIAL_INSTALL_ARTIFACTS__='
  exit 0
fi


validate_initial_install_directory() {
  local directory="$1" expected="$2" metadata
  [[ -d "$directory" && ! -L "$directory" ]] || {
    echo "an installed Euryphos parent directory is missing, unsafe or a symlink: $directory" >&2
    exit 60
  }
  metadata="$(stat -c '%U:%G:%a' -- "$directory")" || {
    echo "could not inspect ownership and permissions for installed Euryphos directory: $directory" >&2
    exit 61
  }
  [[ "$metadata" == "$expected" ]] || {
    echo "an installed Euryphos parent directory has unexpected ownership or permissions: $directory" >&2
    exit 62
  }
}

validate_initial_install_file() {
  local file="$1" expected="$2" metadata alternate
  alternate=""
  if [[ "$#" -ge 3 ]]; then alternate="$3"; fi
  [[ -f "$file" && ! -L "$file" ]] || {
    echo "an installed Euryphos protected file is missing, unsafe or a symlink: $file" >&2
    exit 63
  }
  metadata="$(stat -c '%U:%G:%a' -- "$file")" || {
    echo "could not inspect ownership and permissions for installed Euryphos file: $file" >&2
    exit 64
  }
  [[ "$metadata" == "$expected" || ( -n "$alternate" && "$metadata" == "$alternate" ) ]] || {
    echo "an installed Euryphos protected file has unexpected ownership or permissions: $file" >&2
    exit 65
  }
}

# Match the permissions created by install.sh, not merely the presence of the
# leaf paths. Every parent must be a real directory with its dedicated owner.
validate_initial_install_directory /opt/euryphos root:root:755
validate_initial_install_directory /opt/euryphos/releases root:root:755
validate_initial_install_directory /opt/euryphos/components root:root:755
validate_initial_install_directory /opt/euryphos/components/nats root:root:755
validate_initial_install_directory /etc/euryphos root:root:755
validate_initial_install_directory /var/lib/euryphos euryphos:euryphos:700
validate_initial_install_directory /var/lib/euryphos/deployment euryphos:euryphos:700
validate_initial_install_directory /var/lib/euryphos/backups euryphos:euryphos:700

# Setup's env file contains deployment configuration and must remain root-only.
validate_initial_install_file /etc/euryphos/euryphos.env root:root:600

# The active release must be a direct child of the protected releases directory.
# readlink -f prevents an apparently in-tree symlink from escaping through another
# symlinked parent or a nested path.
current_link=/opt/euryphos/current
[[ -L "$current_link" ]] || {
  echo "the active Euryphos release pointer is missing or is not a symlink" >&2
  exit 66
}
active_release="$(readlink -f -- "$current_link" 2>/dev/null)" || {
  echo "the active Euryphos release pointer cannot be resolved" >&2
  exit 67
}
case "$active_release" in
  /opt/euryphos/releases/*) ;;
  *)
    echo "the active Euryphos release resolves outside the protected releases directory" >&2
    exit 68
    ;;
esac
release_parent="$(dirname -- "$active_release")"
[[ "$release_parent" == /opt/euryphos/releases ]] || {
  echo "the active Euryphos release is not a direct child of the protected releases directory" >&2
  exit 69
}
release_name="$(basename -- "$active_release")"
[[ -n "$release_name" && "$release_name" != "." && "$release_name" != ".." ]] || {
  echo "the active Euryphos release has an invalid versioned directory name" >&2
  exit 70
}
validate_initial_install_directory "$active_release" root:root:755
validate_initial_install_file "$active_release/euryphos-server" root:root:755
validate_initial_install_file "$active_release/euryphos-pki" root:root:755
# Source-build staging creates VERSION under umask 077; signed release packaging
# creates it as 0644. Both are root-owned and non-writable by group/other.
validate_initial_install_file "$active_release/VERSION" root:root:600 root:root:644

for protected_dir in /etc/euryphos/nats /var/lib/nats; do
  [[ -d "$protected_dir" && ! -L "$protected_dir" ]] || {
    echo "a protected NATS configuration or data directory is missing or unsafe" >&2
    exit 56
  }
done
[[ "$(stat -c '%U:%G:%a' /etc/euryphos/nats)" == "root:nats:750" ]] || {
  echo "NATS configuration directory ownership or permissions are unsafe" >&2
  exit 57
}
[[ "$(stat -c '%U:%G:%a' /var/lib/nats)" == "nats:nats:700" ]] || {
  echo "NATS data directory ownership or permissions are unsafe" >&2
  exit 58
}
for unit in /etc/systemd/system/euryphos.service /etc/systemd/system/euryphos-nats.service; do
  [[ -f "$unit" && ! -L "$unit" && "$(stat -c '%U:%G:%a' "$unit")" == "root:root:644" ]] || {
    echo "an installed Euryphos systemd unit is missing, unsafe or not root-owned mode 0644" >&2
    exit 59
  }
done

nats_version_dir=/opt/euryphos/components/nats/v2.15.3
if [[ -e "$nats_version_dir" || -L "$nats_version_dir" ]]; then
  [[ -d "$nats_version_dir" && ! -L "$nats_version_dir" ]] || {
    echo "the pinned NATS version path is not a real directory" >&2
    exit 42
  }
  [[ -f "$nats_version_dir/nats-server" && ! -L "$nats_version_dir/nats-server" && -x "$nats_version_dir/nats-server" ]] || {
    echo "the pinned NATS server binary is missing, unsafe or not executable" >&2
    exit 43
  }
  [[ -f "$nats_version_dir/LICENSE" && ! -L "$nats_version_dir/LICENSE" &&
     -f "$nats_version_dir/VERSION" && ! -L "$nats_version_dir/VERSION" &&
     -f "$nats_version_dir/ARCHIVE_SHA256" && ! -L "$nats_version_dir/ARCHIVE_SHA256" ]] || {
    echo "the pinned NATS runtime metadata or license is missing or unsafe" >&2
    exit 44
  }
  machine="$(uname -m)"
  case "$machine" in
    x86_64|amd64)
      expected_archive_sha=32e18c1e78d7ef4f86e483070eef3abb2647c3d4d67e29668077c7ad81da0797
      expected_architecture=linux-amd64
      ;;
    aarch64|arm64)
      expected_archive_sha=4a2088b3ec7103bf79d6484f55e80ab5d10204811d9ae6f7a33e8544d98dd45d
      expected_architecture=linux-arm64
      ;;
    *)
      echo "the pinned NATS runtime is not qualified for architecture $machine" >&2
      exit 45
      ;;
  esac
  expected_upstream_url="https://github.com/nats-io/nats-server/releases/download/v2.15.3/nats-server-v2.15.3-$expected_architecture.tar.gz"
  [[ -f "$nats_version_dir/UPSTREAM_URL" && ! -L "$nats_version_dir/UPSTREAM_URL" ]] || {
    echo "the pinned NATS upstream URL metadata is missing or unsafe" >&2
    exit 46
  }
  [[ "$(cat "$nats_version_dir/VERSION")" == "v2.15.3" &&
     "$(cat "$nats_version_dir/ARCHIVE_SHA256")" == "$expected_archive_sha" &&
     "$(cat "$nats_version_dir/UPSTREAM_URL")" == "$expected_upstream_url" ]] || {
    echo "the staged NATS runtime version or archive fingerprint does not match the approved pin" >&2
    exit 46
  }
  [[ "$(stat -c '%U:%G:%a' "$nats_version_dir")" == "root:root:755" &&
     "$(stat -c '%U:%G:%a' "$nats_version_dir/nats-server")" == "root:root:755" &&
     "$(stat -c '%U:%G:%a' "$nats_version_dir/LICENSE")" == "root:root:644" &&
     "$(stat -c '%U:%G:%a' "$nats_version_dir/VERSION")" == "root:root:644" &&
     "$(stat -c '%U:%G:%a' "$nats_version_dir/ARCHIVE_SHA256")" == "root:root:644" &&
     "$(stat -c '%U:%G:%a' "$nats_version_dir/UPSTREAM_URL")" == "root:root:644" ]] || {
    echo "the pinned NATS runtime ownership or permissions are unsafe" >&2
    exit 47
  }
  version_output="$("$nats_version_dir/nats-server" --version 2>&1)" || {
    echo "the staged NATS binary could not report its version" >&2
    exit 48
  }
  printf '%s' "$version_output" | grep -Fq "v2.15.3" || {
    echo "the staged NATS binary does not report the pinned v2.15.3 version" >&2
    exit 49
  }
fi

result=""
if ((${#artifacts[@]})); then
  for artifact in "${artifacts[@]}"; do
    if [[ -n "$result" ]]; then result+=","; fi
    result+="$artifact"
  done
fi
if [[ -z "$result" ]]; then result="none"; fi
printf '__EURYPHOS_INITIAL_INSTALL_ARTIFACTS__=%s\n' "$result"
`

// initialInstallArtifactsCommand performs a read-only scan for files and identities
// created by install.sh. It intentionally treats any partial footprint as unsafe
// for an automatic clean-install retry.
func initialInstallArtifactsCommand(useSudo bool) string {
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	return prefix + "bash -s <<'EURYPHOS_INITIAL_INSTALL_INSPECTION'\n" +
		initialInstallArtifactsScript + "\nEURYPHOS_INITIAL_INSTALL_INSPECTION"
}

func parseInitialInstallArtifactInspectionOutput(output string) ([]string, error) {
	if len(output) == 0 || len(output) > initialInstallArtifactInspectionOutputLimit {
		return nil, errors.New("remote first-install inspection result is missing or oversized")
	}
	// The remote scanner emits exactly one protocol record and one final newline.
	// Reject banners, blank records, CRLF conversion, truncation and trailing data:
	// none of those may be normalized into a clean-target result.
	if !strings.HasSuffix(output, "\n") || strings.Count(output, "\n") != 1 {
		return nil, errors.New("remote first-install inspection must contain exactly one newline-terminated result")
	}
	line := strings.TrimSuffix(output, "\n")
	if !strings.HasPrefix(line, initialInstallArtifactsMarker) {
		return nil, errors.New("remote first-install inspection returned an unexpected result marker")
	}
	value := strings.TrimPrefix(line, initialInstallArtifactsMarker)
	if value == "" || strings.TrimSpace(value) != value || len(value) > 2048 {
		return nil, errors.New("remote first-install inspection result is blank, malformed or oversized")
	}
	if value == "none" {
		return []string{}, nil
	}
	allowed := map[string]bool{
		"install_root": true, "active_release": true, "master_binary": true, "pki_helper": true,
		"nats_runtime": true, "config_root": true, "nats_config": true, "data_root": true,
		"manifest": true, "nats_data": true, "master_unit": true, "nats_unit": true,
		"master_vendor_unit": true, "nats_vendor_unit": true, "master_enabled_unit": true,
		"nats_enabled_unit": true, "euryphos_user": true, "euryphos_group": true,
		"nats_user": true, "nats_group": true,
	}
	seen := make(map[string]bool)
	artifacts := strings.Split(value, ",")
	for _, artifact := range artifacts {
		if !allowed[artifact] || seen[artifact] {
			return nil, errors.New("remote first-install inspection returned an unknown or duplicate artifact marker")
		}
		seen[artifact] = true
	}
	return artifacts, nil
}

func inspectInitialInstallArtifactsWithTimeout(client *ssh.Client, useSudo bool, timeout time.Duration) ([]string, error) {
	if client == nil {
		return nil, errors.New("remote SSH session is not connected")
	}
	output, err := remoteOutputWithDeadline(client, initialInstallArtifactsCommand(useSudo), timeout, initialInstallArtifactInspectionOutputLimit)
	if err != nil {
		return nil, fmt.Errorf("inspect first-install artifacts over the verified SSH session: %w", err)
	}
	return parseInitialInstallArtifactInspectionOutput(output)
}

// markTargetDisconnectedOnTimeout keeps the verified target identity for recovery
// but never reports a client closed by the bounded inspection helper as connected.
func (a *setupApp) markTargetDisconnectedOnTimeout(target *targetConnection, err error) {
	if target == nil || (!errors.Is(err, errRemoteCommandTimeout) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)) {
		return
	}
	a.mu.Lock()
	if a.target == target {
		target.state.Connected = false
		if target.authCloser != nil {
			_ = target.authCloser.Close()
			target.authCloser = nil
		}
	}
	a.mu.Unlock()
}

// markTargetDisconnectedIfSSHUnavailable checks whether a new authenticated
// session can still be opened after an installer command fails. A command-level
// non-zero exit does not by itself mean the SSH transport is lost; an unavailable
// or unresponsive connection is marked disconnected so the UI cannot offer it as
// a usable recovery session. The verified target identity remains in memory and
// in the durable journal for exact-host reconnection and read-only inspection.
func (a *setupApp) markTargetDisconnectedIfSSHUnavailable(target *targetConnection) {
	if target == nil {
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil {
		a.mu.Unlock()
		return
	}
	client := target.client
	a.mu.Unlock()

	type probeResult struct {
		session *ssh.Session
		err     error
	}
	probe := make(chan probeResult, 1)
	go func() {
		session, err := client.NewSession()
		probe <- probeResult{session: session, err: err}
	}()

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	var result probeResult
	unavailable := false
	select {
	case result = <-probe:
		unavailable = result.err != nil
	case <-timer.C:
		unavailable = true
	}

	if !unavailable {
		_ = result.session.Close()
		return
	}

	// Closing the client bounds any late channel-open attempt and ensures later
	// status/reconnect handling does not mistake a half-open socket for a session.
	_ = client.Close()
	a.mu.Lock()
	if a.target == target && target.client == client {
		target.state.Connected = false
		if target.authCloser != nil {
			_ = target.authCloser.Close()
			target.authCloser = nil
		}
	}
	a.mu.Unlock()
}

func (a *setupApp) inspectInitialInstallArtifacts(target *targetConnection) ([]string, error) {
	return a.inspectInitialInstallArtifactsWithTimeout(target, initialInstallArtifactInspectionTimeout)
}

func (a *setupApp) inspectInitialInstallArtifactsWithTimeout(target *targetConnection, timeout time.Duration) ([]string, error) {
	if target == nil {
		return nil, errors.New("remote SSH target is not connected")
	}
	artifacts, err := inspectInitialInstallArtifactsWithTimeout(target.client, target.useSudo, timeout)
	a.markTargetDisconnectedOnTimeout(target, err)
	return artifacts, err
}


// quarantineInitialInstallPlan consumes a reviewed plan when the target can no
// longer be proven clean. The operator must reconnect to the exact SSH identity
// and complete the read-only inspection workflow before another plan is allowed.
func (a *setupApp) quarantineInitialInstallPlan(plan *setupPlan, reason string) error {
	if plan == nil {
		return errors.New("cannot quarantine an empty initial-install plan")
	}
	updateErr := a.updateOperation(plan.ID, func(current *setupOperation) error {
		if current.Kind != "initial_install" || current.Status != setupOperationPlanned ||
			current.PlanDigest != plan.Digest {
			return errors.New("the durable first-install operation no longer matches the reviewed plan")
		}
		now := time.Now().UTC()
		current.Status = setupOperationNeedsInspection
		current.RequiresInspection = true
		current.LastError = reason
		for i := range current.Steps {
			if current.Steps[i].Name == "target_preflight" {
				current.Steps[i].Status = "failed"
				current.Steps[i].FinishedAt = &now
				current.Steps[i].Detail = reason
				break
			}
		}
		current.Events = appendSetupOperationEvent(current.Events, now, reason)
		return nil
	})
	a.mu.Lock()
	if a.plan == plan {
		a.plan = nil
	}
	a.mu.Unlock()
	return updateErr
}


func newInitialInstallInspectionOperation(target targetState, artifacts []string) (setupOperation, error) {
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return setupOperation{}, fmt.Errorf("create first-install inspection identity: %w", err)
	}
	now := time.Now().UTC()
	targetRecord := setupOperationTarget{
		Host: target.Host, Port: target.Port, Username: target.Username,
		OS: target.OS, Version: target.Version, Architecture: target.Architecture,
		Fingerprint: target.Fingerprint,
	}
	reason := "The clean-install artifact inventory could not be verified. Reconnect to the exact target and complete read-only inspection before creating a plan."
	if len(artifacts) != 0 {
		reason = "The clean-install artifact inventory found existing or partial Euryphos artifacts: " +
			strings.Join(artifacts, ", ") + ". Reconnect to the exact target and complete read-only inspection before creating a plan."
	}
	return setupOperation{
		ID: hex.EncodeToString(idBytes),
		Kind: "initial_install_inspection",
		Status: setupOperationNeedsInspection,
		CreatedAt: now,
		UpdatedAt: now,
		Target: targetRecord,
		Profile: "basic",
		Actions: []string{
			"Inspection-only record; no installer source was downloaded or transferred and no remote changes were started.",
			"Reconnect to the exact SSH host, port, account and verified host-key fingerprint and complete read-only first-install inspection.",
		},
		Steps: []setupOperationStep{{
			Name: "target_preflight", Status: "failed",
			StartedAt: &now, FinishedAt: &now, Detail: reason,
		}},
		Events: []setupOperationEvent{{At: now, Message: reason}},
		RequiresInspection: true,
		LastError: reason,
	}, nil
}

func isInitialInstallInspectionPending(operation setupOperation) bool {
	kind := operation.Kind
	if kind == "" {
		kind = "initial_install"
	}
	return (kind == "initial_install" || kind == "initial_install_inspection") && operation.RequiresInspection &&
		(operation.Status == setupOperationNeedsInspection || operation.Status == setupOperationInterrupted)
}

// hasUnresolvedInitialInstallInspection prevents a fresh plan from bypassing an
// ambiguous operation on the same SSH endpoint or the same verified host key.
func hasUnresolvedInitialInstallInspection(operations []setupOperation, target targetState) bool {
	for _, operation := range operations {
		if !isInitialInstallInspectionPending(operation) {
			continue
		}
		sameAddress := strings.EqualFold(operation.Target.Host, target.Host) &&
			operation.Target.Port == target.Port
		sameHostKey := operation.Target.Fingerprint != "" && target.Fingerprint != "" &&
			operation.Target.Fingerprint == target.Fingerprint
		if sameAddress || sameHostKey {
			return true
		}
	}
	return false
}

func (a *setupApp) inspectInitialInstall(w http.ResponseWriter, r *http.Request) {
	var request struct {
		OperationID string `json:"operation_id"`
	}
	if !decodeSetupJSON(w, r, &request) {
		return
	}
	if !setupPlanIDPattern.MatchString(request.OperationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid first-install operation ID is required"})
		return
	}
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the durable Setup journal is unavailable; remote recovery cannot be authorized"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the original remote target over verified SSH before inspecting the interrupted first install"})
		return
	}
	a.mu.Unlock()

	var operation *setupOperation
	for _, candidate := range a.journal.list() {
		if candidate.ID == request.OperationID {
			copy := candidate
			operation = &copy
			break
		}
	}
	if operation == nil || !isInitialInstallInspectionPending(*operation) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the requested operation is not an unresolved first-install operation"})
		return
	}
	if operation.Target.Host != target.state.Host || operation.Target.Port != target.state.Port ||
		operation.Target.Username != target.state.Username || operation.Target.Fingerprint == "" ||
		target.state.Fingerprint == "" || operation.Target.Fingerprint != target.state.Fingerprint {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the connected target does not exactly match the original SSH host, port, account and verified host-key fingerprint; no inspection or retry was performed"})
		return
	}

	artifacts, err := a.inspectInitialInstallArtifacts(target)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "first-install artifact inspection failed; preserve the remote state and do not retry: " + err.Error()})
		return
	}
	if len(artifacts) == 0 {
		a.mu.Lock()
		stillConnected := a.target == target && target.client != nil && target.state.Connected
		a.mu.Unlock()
		if !stillConnected {
			writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during inspection; reconnect to the original target and inspect again"})
			return
		}
		if err := a.updateOperation(operation.ID, func(current *setupOperation) error {
			if !isInitialInstallInspectionPending(*current) {
				return errors.New("the first-install operation changed during remote inspection")
			}
			current.Status = setupOperationInspectedClean
			current.RequiresInspection = false
			current.LastError = ""
			current.Events = appendSetupOperationEvent(current.Events, time.Now().UTC(),
				"Read-only SSH inspection found no Euryphos install directories, deployment manifest, systemd units, NATS runtime or service identities. The consumed plan remains non-replayable; a new reviewed plan may be created.")
			return nil
		}); err != nil {
			writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "could not persist the clean-target inspection; no new plan may be created: " + err.Error()})
			return
		}
		a.mu.Lock()
		if a.target == target {
			// The target has no Euryphos footprint. Clear any in-memory state
			// restored from an earlier successful install before allowing a new plan.
			a.installed = false
			a.adminCreated = false
			a.operationID = ""
			a.deploymentIdentity = nil
			a.plan = nil
			target.state.ExistingInstallation = false
			a.lastError = ""
		}
		a.mu.Unlock()
		a.appendLog("Read-only first-install recovery inspection proved that the original target has no Euryphos installation artifacts. The old plan remains consumed; a new plan must be reviewed.")
		writeSetup(w, http.StatusOK, apiResponse{
			"status": "inspection_complete",
			"disposition": "clean",
			"artifacts": []string{},
			"message": "No Euryphos-specific files, service units, NATS runtime or service identities were found. The previous plan remains consumed. You may create and review a new plan for this target.",
		})
		return
	}

	required := []string{
		"install_root", "active_release", "master_binary", "pki_helper", "nats_runtime",
		"config_root", "nats_config", "data_root", "manifest", "nats_data",
		"master_unit", "nats_unit", "euryphos_user", "euryphos_group", "nats_user", "nats_group",
	}
	for _, name := range required {
		if !containsExactString(artifacts, name) {
			writeSetup(w, http.StatusConflict, apiResponse{
				"error": fmt.Sprintf("the remote target contains a partial Euryphos installation (missing required artifact %s); the state is not safe for an automatic retry or PKI continuation", name),
				"disposition": "partial",
				"artifacts": artifacts,
			})
			return
		}
	}
	manifest, err := inspectRemoteDeploymentManifest(target.client, target.useSudo)
	a.markTargetDisconnectedOnTimeout(target, err)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{
			"error": "Euryphos files or service identities exist, but the protected deployment manifest could not be validated. Preserve the host and journal; do not reinstall or continue to PKI: " + err.Error(),
			"disposition": "partial",
			"artifacts": artifacts,
		})
		return
	}
	master, found := setupManifestMasterNode(manifest)
	if !found || manifest.Profile != "single-node-sqlite" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the remote manifest does not describe the supported single-node Master profile; automatic first-install recovery is blocked", "disposition": "partial", "artifacts": artifacts})
		return
	}
	if !setupManifestTargetMatches(master, target.state.Host) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the validated deployment manifest does not identify the connected SSH target; automatic first-install recovery is blocked", "disposition": "partial", "artifacts": artifacts})
		return
	}
	database, found := setupManifestComponent(master, "database")
	if !found || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the protected manifest does not declare embedded SQLite; automatic first-install recovery is blocked", "disposition": "partial", "artifacts": artifacts})
		return
	}

	live, err := inspectRemoteExistingDeployment(target.client, target.useSudo, true)
	a.markTargetDisconnectedOnTimeout(target, err)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the deployment manifest is valid, but live Master/SQLite verification failed; preserve state and inspect manually: " + err.Error(), "disposition": "partial", "artifacts": artifacts})
		return
	}
	if live.Service.Status != "passed" || !strings.Contains(live.Service.Detail, "enabled=enabled") ||
		live.InstalledRelease.Status != "passed" || live.RunningProcess.Status != "passed" ||
		live.MasterHealth.Status != "passed" || live.DatabaseHealth.Status != "passed" {
		writeSetup(w, http.StatusConflict, apiResponse{
			"error": "the manifest exists, but the Master service must be loaded, enabled and active, its running process must match the validated release, HTTPS health must pass, and SQLite integrity checks must pass before PKI continuation",
			"disposition": "partial",
			"artifacts": artifacts,
			"live_inspection": live,
		})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client != nil && target.state.Connected
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed during live inspection; reconnect to the original target and inspect again"})
		return
	}
	now := time.Now().UTC()
	if err := a.updateOperation(operation.ID, func(current *setupOperation) error {
		if !isInitialInstallInspectionPending(*current) {
			return errors.New("the first-install operation changed during live inspection")
		}
		current.Status = setupOperationInstalled
		current.InstalledAt = &now
		current.RequiresInspection = false
		current.LastError = ""
		current.Events = appendSetupOperationEvent(current.Events, now,
			"Read-only recovery verified the protected service-owned mode-0600 deployment manifest, supported embedded-SQLite profile, installed directory ownership and modes, active release integrity, enabled/active Master service, running release identity, HTTPS health and SQLite integrity. First-install base state is restored; NATS activation and first-administrator readiness remain separate gates.")
		return nil
	}); err != nil {
		writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "remote base installation was verified, but its recovered state could not be persisted to the workstation journal; do not continue to PKI: " + err.Error()})
		return
	}

	identity := &setupDeploymentIdentity{
		DeploymentID: manifest.DeploymentID,
		MasterNodeID: manifest.MasterNodeID,
		Profile: manifest.Profile,
	}
	a.mu.Lock()
	if a.target == target {
		a.installed = true
		a.operationID = operation.ID
		a.deploymentIdentity = identity
		target.state.ExistingInstallation = true
		a.lastError = ""
	}
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Recovered verified base installation for deployment %s / Master node %s. NATS mTLS and first-administrator gates remain mandatory.", manifest.DeploymentID, manifest.MasterNodeID))
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "inspection_complete",
		"disposition": "installed",
		"deployment_identity": identity,
		"message": "The protected deployment manifest, Master release/service, HTTPS health and embedded SQLite checks passed. The base installation is restored; continue only with the separate NATS and Master mTLS readiness workflow.",
	})
}
