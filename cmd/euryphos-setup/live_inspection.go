package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const existingLiveInspectionTimeout = 60 * time.Second
const existingLiveInspectionOutputLimit = 16 << 10

type existingLiveCheck struct {
	Status string `json:"status"`
	Value  string `json:"value"`
	Detail string `json:"detail"`
}

type existingLiveStorage struct {
	Path          string `json:"path"`
	Filesystem    string `json:"filesystem"`
	TotalBytes    uint64 `json:"total_bytes"`
	FreeBytes     uint64 `json:"free_bytes"`
	UsedPercent   int    `json:"used_percent"`
	Status        string `json:"status"`
	Detail        string `json:"detail"`
}

type existingLiveInspection struct {
	InspectedAt       time.Time             `json:"inspected_at"`
	Service           existingLiveCheck     `json:"service"`
	InstalledRelease  existingLiveCheck     `json:"installed_release"`
	InstalledBinarySHA256 string             `json:"installed_binary_sha256,omitempty"`
	RunningProcess    existingLiveCheck     `json:"running_process"`
	MasterHealth      existingLiveCheck     `json:"master_health"`
	DatabaseHealth    existingLiveCheck     `json:"database_health"`
	DatabasePath      string                `json:"database_path,omitempty"`
	DatabaseSizeBytes uint64                `json:"database_size_bytes"`
	Storage           []existingLiveStorage `json:"storage"`
}

const existingLiveInspectionScript = `set -uo pipefail
database_mode="${1:-unsupported}"

emit() {
  local name="$1" value="$2"
  value="${value//$'\r'/ }"
  value="${value//$'\n'/ }"
  printf '__EURYPHOS_LIVE_%s__=%s\n' "$name" "$value"
}

service='euryphos.service'
service_load="$(systemctl show "$service" --property=LoadState --value 2>/dev/null || printf 'unknown')"
service_active="$(systemctl show "$service" --property=ActiveState --value 2>/dev/null || printf 'unknown')"
service_sub="$(systemctl show "$service" --property=SubState --value 2>/dev/null || printf 'unknown')"
service_enabled="$(systemctl show "$service" --property=UnitFileState --value 2>/dev/null || printf 'unknown')"
service_pid="$(systemctl show "$service" --property=MainPID --value 2>/dev/null || printf '0')"
[[ -n "$service_load" ]] || service_load='unknown'
[[ -n "$service_active" ]] || service_active='unknown'
[[ -n "$service_sub" ]] || service_sub='unknown'
[[ -n "$service_enabled" ]] || service_enabled='unknown'
[[ "$service_pid" =~ ^[0-9]+$ ]] || service_pid='0'

current='/opt/euryphos/current'
release_path=''
release_version=''
binary_sha=''
binary_path=''
if [[ -L "$current" ]]; then
  release_path="$(readlink -f -- "$current" 2>/dev/null || true)"
fi
case "$release_path" in
  /opt/euryphos/releases/*)
    binary_path="$release_path/euryphos-server"
    if [[ -f "$release_path/VERSION" && ! -L "$release_path/VERSION" &&
          -x "$binary_path" && ! -L "$binary_path" ]]; then
      release_version="$(head -c 128 -- "$release_path/VERSION" 2>/dev/null | tr -d '\r\n')"
      binary_sha="$(sha256sum -- "$binary_path" 2>/dev/null | awk '{print $1}')"
    fi
    ;;
  *)
    release_path=''
    ;;
esac

process_exe='unknown'
if [[ "$service_pid" =~ ^[0-9]+$ ]] && (( service_pid > 1 )) && [[ -e "/proc/$service_pid/exe" ]]; then
  process_exe="$(readlink -f -- "/proc/$service_pid/exe" 2>/dev/null || printf 'unknown')"
fi

storage_stats() {
  local path="$1"
  df -Pk -- "$path" 2>/dev/null | awk 'NR == 2 { gsub(/%/, "", $5); printf "%s|%.0f|%.0f|%s", $1, $2 * 1024, $4 * 1024, $5 }'
}
varlib_storage="$(storage_stats /var/lib/euryphos || true)"
opt_storage="$(storage_stats /opt/euryphos || true)"

health='unavailable'
if command -v curl >/dev/null 2>&1; then
  health='failed'
  config_file=/etc/euryphos/euryphos.env
  https_server_name="$(awk -F= '$1 == "EURYPHOS_HTTPS_SERVER_NAME" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file" 2>/dev/null || true)"
  https_listen_addr="$(awk -F= '$1 == "EURYPHOS_HTTPS_LISTEN" {v=substr($0,index($0,"=")+1)} END {print v}' "$config_file" 2>/dev/null || true)"
  https_port="${https_listen_addr##*:}"
  bind_host="${https_listen_addr%:*}"
  if [[ -n "$https_server_name" && "$https_server_name" != *[!A-Za-z0-9.:-]* &&
        "$https_listen_addr" == *:* &&
        "$bind_host" =~ ^([0-9]{1,3}[.]){3}[0-9]{1,3}$ &&
        "$https_port" =~ ^[0-9]{1,5}$ && "$https_port" -gt 0 && "$https_port" -le 65535 &&
        "$https_port" != "80" ]] &&
      command -v ip >/dev/null 2>&1 &&
      ip -o -4 address show | awk -v wanted="$bind_host" '{split($4, pair, "/"); if (pair[1] == wanted) found=1} END {exit !found}'; then
    trust_bundle="$(mktemp 2>/dev/null || true)"
    if [[ -n "$trust_bundle" ]]; then
      if [[ -x /opt/euryphos/current/euryphos-pki ]]; then
        /opt/euryphos/current/euryphos-pki export-master-certificate > "$trust_bundle" 2>/dev/null || true
      fi
      case "$https_server_name" in *:*) url_host="[$https_server_name]" ;; *) url_host="$https_server_name" ;; esac
      connect_to="$url_host:$https_port:$bind_host:$https_port"
      if [[ -s "$trust_bundle" ]]; then
        health_body="$(curl -fsS --noproxy '*' --cacert "$trust_bundle" --connect-to "$connect_to" --connect-timeout 2 --max-time 8 -H 'Accept: application/json' "https://$url_host:$https_port/api/health" 2>/dev/null || true)"
        if printf '%s' "$health_body" | grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"'; then health='ok'; fi
      fi
      rm -f -- "$trust_bundle"
    fi
  fi
fi

database_health='not_applicable'
database_size='0'
database_path=''
if [[ "$database_mode" == 'embedded_sqlite' ]]; then
db_path='/var/lib/euryphos/euryphos.db'
if [[ -r /etc/euryphos/euryphos.env ]]; then
  configured_db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { sub(/^[^=]*=/, ""); print; exit }' /etc/euryphos/euryphos.env 2>/dev/null || true)"
  if [[ -n "$configured_db_path" ]]; then
    case "$configured_db_path" in
      \"*\") configured_db_path="${configured_db_path#\"}"; configured_db_path="${configured_db_path%\"}" ;;
    esac
    db_path="$configured_db_path"
  fi
fi

database_health='unavailable'
database_path="$db_path"
if [[ "$db_path" =~ ^/var/lib/euryphos/[A-Za-z0-9._/-]+$ &&
      "$db_path" != *'/../'* && "$db_path" != */.. ]]; then
  if [[ -f "$db_path" && ! -L "$db_path" ]]; then
    database_size="$(stat -c '%s' -- "$db_path" 2>/dev/null || printf '0')"
    [[ "$database_size" =~ ^[0-9]+$ ]] || database_size='0'
    wal_path="${db_path}-wal"
    wal_size='0'
    wal_valid=1
    if [[ -e "$wal_path" || -L "$wal_path" ]]; then
      if [[ -f "$wal_path" && ! -L "$wal_path" ]]; then
        wal_size="$(stat -c '%s' -- "$wal_path" 2>/dev/null || printf '0')"
        [[ "$wal_size" =~ ^[0-9]+$ ]] || wal_valid=0
      else
        wal_valid=0
      fi
    fi
    if (( wal_valid == 1 )); then
      database_size=$((database_size + wal_size))
      if command -v sqlite3 >/dev/null 2>&1 && command -v timeout >/dev/null 2>&1; then
        database_result="$(timeout 40 sqlite3 -readonly -batch -cmd '.timeout 5000' "$db_path" 'PRAGMA quick_check; PRAGMA foreign_key_check;' 2>/dev/null)"
        database_rc=$?
        if (( database_rc == 0 )) && [[ "$database_result" == 'ok' ]]; then
          database_health='healthy'
        else
          database_health='failed'
        fi
      fi
    else
      database_health='failed'
    fi
  else
    database_health='failed'
  fi
fi
fi

emit 'SERVICE_LOAD' "$service_load"
emit 'SERVICE_ACTIVE' "$service_active"
emit 'SERVICE_SUB' "$service_sub"
emit 'SERVICE_ENABLED' "$service_enabled"
emit 'SERVICE_PID' "$service_pid"
emit 'RELEASE_PATH' "$release_path"
emit 'RELEASE_VERSION' "$release_version"
emit 'BINARY_SHA256' "$binary_sha"
emit 'PROCESS_EXE' "$process_exe"
emit 'STORAGE_VARLIB' "$varlib_storage"
emit 'STORAGE_OPT' "$opt_storage"
emit 'MASTER_HEALTH' "$health"

emit 'DATABASE_HEALTH' "$database_health"
emit 'DATABASE_PATH' "$database_path"
emit 'DATABASE_SIZE_BYTES' "$database_size"
`

var existingLiveHashPattern = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
var existingLiveVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+:-]{0,127}$`)

// existingLiveInspectionCommand builds the read-only remote command for live deployment inspection.
func existingLiveInspectionCommand(useSudo, useSQLite bool) string {
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	databaseMode := "unsupported"
	if useSQLite {
		databaseMode = "embedded_sqlite"
	}
	return prefix + "bash -s -- " + databaseMode + " <<'EURYPHOS_LIVE_INSPECTION'\n" + existingLiveInspectionScript + "\nEURYPHOS_LIVE_INSPECTION"
}

// inspectRemoteExistingDeployment collects live deployment state from the remote target.
func inspectRemoteExistingDeployment(client *ssh.Client, useSudo, useSQLite bool) (existingLiveInspection, error) {
	if client == nil {
		return existingLiveInspection{}, errors.New("remote SSH session is not connected")
	}
	output, err := remoteOutputWithTimeout(client, existingLiveInspectionCommand(useSudo, useSQLite), existingLiveInspectionTimeout, existingLiveInspectionOutputLimit)
	if err != nil {
		return existingLiveInspection{}, fmt.Errorf("inspect live Euryphos service, release, storage and health over SSH: %w", err)
	}
	return parseExistingLiveInspectionOutput(output, time.Now().UTC())
}

// parseExistingLiveInspectionOutput parses and validates the live inspection response.
func parseExistingLiveInspectionOutput(output string, inspectedAt time.Time) (existingLiveInspection, error) {
	var inspection existingLiveInspection
	if len(output) == 0 || len(output) > existingLiveInspectionOutputLimit {
		return inspection, errors.New("live inspection response is empty or exceeds its size limit")
	}
	value := func(name string) (string, error) {
		marker := "__EURYPHOS_LIVE_" + name + "__="
		for _, line := range strings.Split(output, "\n") {
			if strings.HasPrefix(line, marker) {
				return strings.TrimSpace(strings.TrimPrefix(line, marker)), nil
			}
		}
		return "", fmt.Errorf("live inspection response is missing %s", name)
	}
	var err error
	load, err := value("SERVICE_LOAD")
	if err != nil { return inspection, err }
	active, err := value("SERVICE_ACTIVE")
	if err != nil { return inspection, err }
	sub, err := value("SERVICE_SUB")
	if err != nil { return inspection, err }
	enabled, err := value("SERVICE_ENABLED")
	if err != nil { return inspection, err }
	pid, err := value("SERVICE_PID")
	if err != nil { return inspection, err }
	releasePath, err := value("RELEASE_PATH")
	if err != nil { return inspection, err }
	releaseVersion, err := value("RELEASE_VERSION")
	if err != nil { return inspection, err }
	binarySHA, err := value("BINARY_SHA256")
	if err != nil { return inspection, err }
	processExe, err := value("PROCESS_EXE")
	if err != nil { return inspection, err }
	varlibStats, err := value("STORAGE_VARLIB")
	if err != nil { return inspection, err }
	optStats, err := value("STORAGE_OPT")
	if err != nil { return inspection, err }
	health, err := value("MASTER_HEALTH")
	if err != nil { return inspection, err }
	databaseHealth, err := value("DATABASE_HEALTH")
	if err != nil { return inspection, err }
	databasePath, err := value("DATABASE_PATH")
	if err != nil { return inspection, err }
	databaseSizeRaw, err := value("DATABASE_SIZE_BYTES")
	if err != nil { return inspection, err }

	if len(load) > 32 || len(active) > 32 || len(sub) > 64 || len(enabled) > 32 {
		return inspection, errors.New("live inspection returned oversized systemd state")
	}
	pidNumber, pidErr := strconv.ParseUint(pid, 10, 32)
	if pidErr != nil {
		return inspection, errors.New("live inspection returned an invalid service process ID")
	}
	if releasePath != "" {
		clean := filepath.Clean(releasePath)
		if !strings.HasPrefix(clean, "/opt/euryphos/releases/") || strings.Contains(clean, "/../") {
			return inspection, errors.New("live inspection returned an unsafe installed release path")
		}
	}
	if releaseVersion != "" && !existingLiveVersionPattern.MatchString(releaseVersion) {
		return inspection, errors.New("live inspection returned an invalid installed release version")
	}
	if binarySHA != "" && !existingLiveHashPattern.MatchString(binarySHA) {
		return inspection, errors.New("live inspection returned an invalid installed binary checksum")
	}
	if len(processExe) > 512 {
		return inspection, errors.New("live inspection returned an oversized process executable path")
	}
	if databasePath != "" && (!strings.HasPrefix(databasePath, "/var/lib/euryphos/") ||
		strings.Contains(databasePath, "/../") || len(databasePath) > 512) {
		// Do not return a configured path outside the protected data root to the UI.
		databasePath = ""
		databaseHealth = "unavailable"
	}
	databaseSize, sizeErr := strconv.ParseUint(databaseSizeRaw, 10, 64)
	if sizeErr != nil {
		return inspection, errors.New("live inspection returned an invalid database size")
	}

	inspection.InspectedAt = inspectedAt.UTC()
	inspection.DatabasePath = databasePath
	inspection.DatabaseSizeBytes = databaseSize
	inspection.Service = existingLiveCheck{Status: "warning", Value: active + " (" + sub + ")", Detail: "systemd load=" + load + "; enabled=" + enabled + "; MainPID=" + strconv.FormatUint(pidNumber, 10)}
	if load != "loaded" {
		inspection.Service.Status = "failed"
		inspection.Service.Detail = "The Euryphos systemd unit is not loaded; systemd load=" + load + "; enabled=" + enabled + "."
	} else if active == "active" {
		inspection.Service.Status = "passed"
		inspection.Service.Detail = "The Euryphos systemd unit is active; systemd load=" + load + "; enabled=" + enabled + "; MainPID=" + strconv.FormatUint(pidNumber, 10) + "."
	}
	inspection.InstalledRelease = existingLiveCheck{Status: "failed", Value: "not identified", Detail: "The active release link, VERSION file, executable or binary checksum could not be verified."}
	if releasePath != "" && releaseVersion != "" && existingLiveHashPattern.MatchString(binarySHA) {
		inspection.InstalledRelease = existingLiveCheck{Status: "passed", Value: releaseVersion, Detail: "Active release " + releasePath + "; executable SHA-256 " + strings.ToLower(binarySHA) + "."}
		inspection.InstalledBinarySHA256 = strings.ToLower(binarySHA)
	}
	inspection.RunningProcess = existingLiveCheck{Status: "warning", Value: processExe, Detail: "The service process is not currently running or its executable path could not be read."}
	activeBinary := filepath.Join(filepath.Clean(releasePath), "euryphos-server")
	if active == "active" && pidNumber > 1 && processExe == activeBinary {
		inspection.RunningProcess = existingLiveCheck{Status: "passed", Value: processExe, Detail: "The running Master process executable matches the active release link."}
	} else if active == "active" {
		inspection.RunningProcess = existingLiveCheck{Status: "failed", Value: processExe, Detail: "The running Master process does not match the executable selected by the active release link."}
	}
	inspection.MasterHealth = mapLiveHealth(health, "ok", "The local Master health endpoint returned status=ok.", "The local Master health endpoint did not return status=ok.")
	inspection.DatabaseHealth = mapLiveHealth(databaseHealth, "healthy", "SQLite quick_check and foreign_key_check passed in read-only mode.", "The SQLite health checks failed or reported integrity violations.")
	if databaseHealth == "not_applicable" {
		inspection.DatabaseHealth = existingLiveCheck{Status: "unknown", Value: databaseHealth, Detail: "SQLite checks were skipped because the validated manifest does not declare embedded SQLite; no external database health result is claimed."}
	}
	inspection.Storage = []existingLiveStorage{}
	for _, item := range []struct{ path, raw string }{
		{path: "/var/lib/euryphos", raw: varlibStats},
		{path: "/opt/euryphos", raw: optStats},
	} {
		storage, parseErr := parseExistingLiveStorage(item.path, item.raw)
		if parseErr != nil {
			storage = existingLiveStorage{Path: item.path, Status: "unknown", Detail: "Storage capacity could not be measured; no available-space value is assumed."}
		}
		inspection.Storage = append(inspection.Storage, storage)
	}
	return inspection, nil
}

// calculateExistingLiveIdentityFingerprint calculates a fingerprint for the inspected deployment identity.
func calculateExistingLiveIdentityFingerprint(inspection existingLiveInspection) string {
	if inspection.InstalledRelease.Status != "passed" ||
		!existingLiveVersionPattern.MatchString(inspection.InstalledRelease.Value) ||
		!existingLiveHashPattern.MatchString(inspection.InstalledBinarySHA256) ||
		inspection.DatabasePath == "" {
		return ""
	}
	payload := struct {
		InstalledReleaseVersion string `json:"installed_release_version"`
		InstalledBinarySHA256   string `json:"installed_binary_sha256"`
		DatabasePath            string `json:"database_path"`
	}{
		InstalledReleaseVersion: inspection.InstalledRelease.Value,
		InstalledBinarySHA256: strings.ToLower(inspection.InstalledBinarySHA256),
		DatabasePath: inspection.DatabasePath,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// mapLiveHealth maps live service state to a normalized health status.
func mapLiveHealth(value, healthyValue, healthyDetail, failedDetail string) existingLiveCheck {
	switch value {
	case healthyValue:
		return existingLiveCheck{Status: "passed", Value: value, Detail: healthyDetail}
	case "failed":
		return existingLiveCheck{Status: "failed", Value: value, Detail: failedDetail}
	default:
		return existingLiveCheck{Status: "unknown", Value: value, Detail: "This check could not be completed; no successful health result is claimed."}
	}
}

// parseExistingLiveStorage parses and validates the inspected storage facts.
func parseExistingLiveStorage(path, raw string) (existingLiveStorage, error) {
	parts := strings.Split(raw, "|")
	if len(parts) != 4 || parts[0] == "" || len(parts[0]) > 256 {
		return existingLiveStorage{}, errors.New("invalid storage result")
	}
	total, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil || total == 0 {
		return existingLiveStorage{}, errors.New("invalid storage capacity")
	}
	free, err := strconv.ParseUint(parts[2], 10, 64)
	if err != nil || free > total {
		return existingLiveStorage{}, errors.New("invalid storage availability")
	}
	used, err := strconv.Atoi(parts[3])
	if err != nil || used < 0 || used > 100 {
		return existingLiveStorage{}, errors.New("invalid storage utilization")
	}
	return existingLiveStorage{
		Path: path, Filesystem: parts[0], TotalBytes: total, FreeBytes: free,
		UsedPercent: used, Status: "passed", Detail: "Filesystem capacity and available bytes were read from df.",
	}, nil
}

type boundedOutputBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

// Write captures remote inspection output while enforcing the size limit.
func (b *boundedOutputBuffer) Write(data []byte) (int, error) {
	original := len(data)
	remaining := b.limit - b.buffer.Len()
	if remaining > 0 {
		if len(data) > remaining {
			_, _ = b.buffer.Write(data[:remaining])
			b.exceeded = true
		} else {
			_, _ = b.buffer.Write(data)
		}
	} else if len(data) > 0 {
		b.exceeded = true
	}
	return original, nil
}

// remoteOutputWithTimeout runs a read-only remote command with a bounded timeout.
func remoteOutputWithTimeout(client *ssh.Client, command string, timeout time.Duration, outputLimit int) (string, error) {
	if client == nil {
		return "", errors.New("remote SSH session is not connected")
	}
	if timeout <= 0 || outputLimit < 1 {
		return "", errors.New("invalid remote inspection limits")
	}
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	stdout := &boundedOutputBuffer{limit: outputLimit}
	stderr := &boundedOutputBuffer{limit: outputLimit}
	session.Stdout = stdout
	session.Stderr = stderr
	if err := session.Start(command); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case waitErr := <-done:
		if stdout.exceeded || stderr.exceeded {
			return "", errors.New("remote inspection response exceeded its output limit")
		}
		if waitErr != nil {
			return "", errors.New("remote inspection command failed")
		}
		return stdout.buffer.String(), nil
	case <-timer.C:
		_ = session.Close()
		return "", errors.New("remote inspection timed out")
	}
}
