package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const upgradeOperationType = "single_node_upgrade"

type upgradeBaseline struct {
	Inspection     deploymentInspection `json:"inspection"`
	ReleasePath    string                `json:"release_path"`
	ReleaseVersion string                `json:"release_version"`
	DatabasePath   string                `json:"database_path"`
	DatabaseCheck  string                `json:"database_check"`
	DatabaseSchemaVersion int            `json:"database_schema_version"`
	TargetSchemaVersion int               `json:"target_schema_version"`
	BuildGoVersion string                 `json:"build_go_version"`
	ServiceEnabled string                `json:"service_enabled"`
}

type upgradeHostFacts struct {
	ReleasePath     string
	ReleaseVersion  string
	DatabasePath    string
	DatabaseCheck   string
	DatabaseSchemaVersion int
	BuildGoVersion string
	ServiceState    string
	ServiceEnabled  string
}

func buildUpgradeFactsCommand(useSudo bool) string {
	script := `set -eu
current="/opt/euryphos/current"
test -L "$current"
release="$(readlink -e -- "$current")"
case "$release" in /opt/euryphos/releases/*) ;; *) exit 41 ;; esac
test -d "$release"
test ! -L "$release"
test -x "$release/euryphos-server"
test -s "$release/VERSION"
test -s "$release/euryphos.service"
version="$(head -c 128 "$release/VERSION")"
config="/etc/euryphos/euryphos.env"
test -f "$config"
test ! -L "$config"
db_path="$(awk -F= '$1 == "EURYPHOS_DB_PATH" { count++; value=substr($0,index($0,"=")+1) } END { if (count > 1) exit 42; gsub(/^"|"$/, "", value); if (value == "") value="/var/lib/euryphos/euryphos.db"; print value }' "$config")"
case "$db_path" in /var/lib/euryphos/*) ;; *) exit 43 ;; esac
case "$db_path" in *[!A-Za-z0-9/_.-]*|'') exit 44 ;; esac
test -f "$db_path"
test -s "$db_path"
test ! -L "$db_path"
resolved_db="$(readlink -e -- "$db_path")"
case "$resolved_db" in /var/lib/euryphos/*) ;; *) exit 45 ;; esac
test "$resolved_db" = "$db_path"
command -v sqlite3 >/dev/null 2>&1
quick_check="$(sqlite3 -readonly "$resolved_db" 'PRAGMA quick_check;')"
test "$quick_check" = "ok"
schema_version="$(sqlite3 -readonly "$resolved_db" 'SELECT COALESCE(MAX(version),0) FROM schema_migrations;' 2>/dev/null || printf '0')"
case "$schema_version" in *[!0-9]*|'') exit 46 ;; esac
go_version="$(go env GOVERSION)"
test -n "$go_version"
active="$(systemctl show euryphos.service --property=ActiveState --value)"
enabled="$(systemctl is-enabled euryphos.service 2>/dev/null || true)"
printf '__EURYPHOS_UPGRADE_RELEASE__=%s\n' "$release"
printf '__EURYPHOS_UPGRADE_VERSION__=%s\n' "$version"
printf '__EURYPHOS_UPGRADE_DATABASE__=%s\n' "$resolved_db"
printf '__EURYPHOS_UPGRADE_DATABASE_CHECK__=%s\n' "$quick_check"
printf '__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=%s\n' "$schema_version"
printf '__EURYPHOS_UPGRADE_GO_VERSION__=%s\n' "$go_version"
printf '__EURYPHOS_UPGRADE_SERVICE_STATE__=%s\n' "$active"
printf '__EURYPHOS_UPGRADE_SERVICE_ENABLED__=%s\n' "$enabled"`
	if useSudo {
		return "sudo -n sh -c " + quoteRemoteShell(script)
	}
	return script
}

func parseUpgradeHostFacts(output string) (upgradeHostFacts, error) {
	values := map[string]string{}
	prefixes := []string{
		"__EURYPHOS_UPGRADE_RELEASE__=",
		"__EURYPHOS_UPGRADE_VERSION__=",
		"__EURYPHOS_UPGRADE_DATABASE__=",
		"__EURYPHOS_UPGRADE_DATABASE_CHECK__=",
		"__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=",
		"__EURYPHOS_UPGRADE_GO_VERSION__=",
		"__EURYPHOS_UPGRADE_SERVICE_STATE__=",
		"__EURYPHOS_UPGRADE_SERVICE_ENABLED__=",
	}
	for _, line := range strings.Split(output, "\n") {
		for _, prefix := range prefixes {
			if strings.HasPrefix(line, prefix) {
				key := strings.TrimSuffix(strings.TrimPrefix(prefix, "__EURYPHOS_UPGRADE_"), "__=")
				if _, exists := values[key]; exists {
					return upgradeHostFacts{}, fmt.Errorf("remote upgrade inspection repeated %s", key)
				}
				values[key] = strings.TrimSpace(strings.TrimPrefix(line, prefix))
			}
		}
	}
	for _, key := range []string{"RELEASE", "VERSION", "DATABASE", "DATABASE_CHECK", "DATABASE_SCHEMA", "GO_VERSION", "SERVICE_STATE", "SERVICE_ENABLED"} {
		if values[key] == "" {
			return upgradeHostFacts{}, fmt.Errorf("remote upgrade inspection is missing %s", key)
		}
	}
	schemaVersion, err := strconv.Atoi(values["DATABASE_SCHEMA"])
	if err != nil || schemaVersion < 0 {
		return upgradeHostFacts{}, errors.New("remote upgrade inspection returned an invalid SQLite schema version")
	}
	return upgradeHostFacts{
		ReleasePath: values["RELEASE"], ReleaseVersion: values["VERSION"],
		DatabasePath: values["DATABASE"], DatabaseCheck: values["DATABASE_CHECK"],
		DatabaseSchemaVersion: schemaVersion,
		BuildGoVersion: values["GO_VERSION"],
		ServiceState: values["SERVICE_STATE"], ServiceEnabled: values["SERVICE_ENABLED"],
	}, nil
}

func supportedUpgradeGoVersion(value string) bool {
	if !strings.HasPrefix(value, "go") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(value, "go"), ".")
	if len(parts) < 2 {
		return false
	}
	major, errMajor := strconv.Atoi(parts[0])
	minor, errMinor := strconv.Atoi(parts[1])
	return errMajor == nil && errMinor == nil && (major > 1 || (major == 1 && minor >= 23))
}

func validateUpgradeBaseline(baseline upgradeBaseline) error {
	if err := validateRepairBaseline(baseline.Inspection); err != nil {
		return fmt.Errorf("upgrade requires a verified single-node SQLite Master baseline: %w", err)
	}
	if !strings.HasPrefix(baseline.ReleasePath, "/opt/euryphos/releases/") ||
		path.Clean(baseline.ReleasePath) != baseline.ReleasePath ||
		baseline.ReleasePath == "/opt/euryphos/releases" {
		return errors.New("active release path is missing or outside the managed releases directory")
	}
	if baseline.ReleaseVersion == "" || baseline.ReleaseVersion != baseline.Inspection.InstalledVersion {
		return errors.New("active release version marker does not match the inspected Master version")
	}
	if !strings.HasPrefix(baseline.DatabasePath, "/var/lib/euryphos/") ||
		path.Clean(baseline.DatabasePath) != baseline.DatabasePath {
		return errors.New("SQLite database path is missing or outside the managed data directory")
	}
	if baseline.DatabaseCheck != "ok" {
		return errors.New("SQLite PRAGMA quick_check did not return exactly ok")
	}
	if baseline.Inspection.ServiceState != "active" && baseline.Inspection.ServiceState != "inactive" {
		return fmt.Errorf("service state %q must be active or inactive for an upgrade", baseline.Inspection.ServiceState)
	}
	if baseline.DatabaseSchemaVersion < 0 || baseline.TargetSchemaVersion < baseline.DatabaseSchemaVersion {
		return errors.New("target SQLite schema is older than the inspected live schema")
	}
	if !supportedUpgradeGoVersion(baseline.BuildGoVersion) {
		return fmt.Errorf("target Go compiler %q is below the required Go 1.23", baseline.BuildGoVersion)
	}
	if baseline.ServiceEnabled != "enabled" && baseline.ServiceEnabled != "disabled" {
		return fmt.Errorf("systemd enablement state %q is unsupported or not settled", baseline.ServiceEnabled)
	}
	return nil
}

func sameUpgradeBaseline(expected, current upgradeBaseline) error {
	if err := validateUpgradeBaseline(current); err != nil {
		return err
	}
	if err := sameRepairBaseline(expected.Inspection, current.Inspection); err != nil {
		return err
	}
	if expected.ReleasePath != current.ReleasePath || expected.ReleaseVersion != current.ReleaseVersion {
		return errors.New("active release path or version changed after the upgrade plan was reviewed")
	}
	if expected.DatabasePath != current.DatabasePath || expected.DatabaseCheck != current.DatabaseCheck ||
		expected.DatabaseSchemaVersion != current.DatabaseSchemaVersion {
		return errors.New("SQLite database path, schema version or integrity result changed after the upgrade plan was reviewed")
	}
	if expected.BuildGoVersion != current.BuildGoVersion {
		return errors.New("target Go compiler version changed after the upgrade plan was reviewed")
	}
	if expected.TargetSchemaVersion != current.TargetSchemaVersion {
		return errors.New("pinned target schema version changed after the upgrade plan was reviewed")
	}
	if expected.ServiceEnabled != current.ServiceEnabled {
		return errors.New("systemd service enablement changed after the upgrade plan was reviewed")
	}
	return nil
}

func downloadSourceArchive(ctx context.Context, sha string) ([]byte, error) {
	if !setupCommitPattern.MatchString(sha) {
		return nil, errors.New("invalid source commit for the source archive")
	}
	url := "https://api.github.com/repos/gitarman94/Euryphos/tarball/" + sha
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "Euryphos-Setup")
	client := &http.Client{Timeout: 90 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download pinned source archive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download pinned source archive: GitHub returned HTTP %d", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, (64<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("read pinned source archive: %w", err)
	}
	if len(content) == 0 || len(content) > 64<<20 {
		return nil, errors.New("pinned source archive is empty or exceeds the 64 MiB safety limit")
	}
	if err := validateUpgradeSourceArchive(content); err != nil {
		return nil, fmt.Errorf("pinned source archive failed validation: %w", err)
	}
	return content, nil
}

func validateUpgradeSourceArchive(content []byte) error {
	if len(content) == 0 || len(content) > 64<<20 {
		return errors.New("archive size is outside the supported bounds")
	}
	gz, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	reader := tar.NewReader(gz)
	required := map[string]bool{
		"go.mod": false,
		"go.sum": false,
		"cmd/euryphos-server/main.go": false,
		"deploy/euryphos.service": false,
		"LICENSE": false,
	}
	root := ""
	var unpacked int64
	entries := 0
	var serverMain []byte
	for {
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			_ = gz.Close()
			return fmt.Errorf("read tar entry: %w", nextErr)
		}
		entries++
		if entries > 20000 {
			_ = gz.Close()
			return errors.New("archive contains too many entries")
		}
		name := strings.TrimSuffix(header.Name, "/")
		unsafeSegment := false
		for _, segment := range strings.Split(name, "/") {
			if segment == "" || segment == "." || segment == ".." {
				unsafeSegment = true
				break
			}
		}
		clean := path.Clean(name)
		if name == "" || unsafeSegment || path.IsAbs(name) || clean == "." || clean == ".." ||
			strings.HasPrefix(clean, "../") || strings.Contains(name, "\\") {
			_ = gz.Close()
			return fmt.Errorf("archive contains unsafe path %q", header.Name)
		}
		parts := strings.Split(clean, "/")
		if root == "" {
			root = parts[0]
			if root == "." || root == ".." || strings.Contains(root, ":") {
				_ = gz.Close()
				return errors.New("archive top-level directory is invalid")
			}
		} else if parts[0] != root {
			_ = gz.Close()
			return errors.New("archive contains more than one top-level directory")
		}
		if header.Typeflag != tar.TypeDir && header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			_ = gz.Close()
			return fmt.Errorf("archive entry %q is not a regular file or directory", header.Name)
		}
		if header.Size < 0 {
			_ = gz.Close()
			return fmt.Errorf("archive entry %q has a negative size", header.Name)
		}
		if path.Clean(clean) == path.Join(root, "cmd/euryphos-server/main.go") {
			serverMain, err = io.ReadAll(io.LimitReader(reader, 4<<20))
			if err != nil || len(serverMain) == 0 {
				_ = gz.Close()
				return errors.New("could not read the server migration source from the archive")
			}
		}
		unpacked += header.Size
		if unpacked > 128<<20 {
			_ = gz.Close()
			return errors.New("unpacked source archive exceeds the 128 MiB safety limit")
		}
		if len(parts) > 1 {
			rel := strings.Join(parts[1:], "/")
			if _, ok := required[rel]; ok && header.Typeflag != tar.TypeDir {
				required[rel] = true
			}
		}
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		_ = gz.Close()
		return fmt.Errorf("verify gzip stream: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("close gzip stream: %w", err)
	}
	if root == "" {
		return errors.New("archive has no top-level source directory")
	}
	for name, found := range required {
		if !found {
			return fmt.Errorf("archive is missing required source file %s", name)
		}
	}
	if _, err := sourceArchiveSchemaVersion(serverMain); err != nil {
		return err
	}
	return nil
}

func sourceArchiveSchemaVersion(serverMain []byte) (int, error) {
	if len(serverMain) == 0 {
		return 0, errors.New("server migration source is missing from the source archive")
	}
	text := string(serverMain)
	migrateStart := strings.Index(text, "func migrate(ctx context.Context, db *sql.DB) error {")
	migrateEnd := strings.Index(text, "func ensureDeviceColumn(")
	if migrateStart < 0 || migrateEnd <= migrateStart {
		return 0, errors.New("server source does not contain the expected SQLite migration contract")
	}
	migration := strings.ToUpper(text[migrateStart:migrateEnd])
	for _, forbidden := range []string{"DROP TABLE", "DROP INDEX", "DROP TRIGGER", "DROP COLUMN", "RENAME TO", "RENAME COLUMN", "DELETE FROM"} {
		if strings.Contains(migration, forbidden) {
			return 0, fmt.Errorf("source migration contains unsupported destructive operation %q; automatic application rollback is blocked", forbidden)
		}
	}
	helperStart := strings.Index(text, "func ensureTableColumn(")
	if helperStart < 0 {
		return 0, errors.New("source migration column helper is missing")
	}
	helperEnd := strings.Index(text[helperStart+1:], "\nfunc ")
	if helperEnd < 0 {
		return 0, errors.New("source migration column helper boundary is invalid")
	}
	helper := strings.ToUpper(text[helperStart : helperStart+1+helperEnd])
	if strings.Contains(helper, "DROP ") || strings.Contains(helper, "RENAME ") ||
		!strings.Contains(helper, "ALTER TABLE") || !strings.Contains(helper, "ADD COLUMN") {
		return 0, errors.New("source migration column helper is not additive-only")
	}
	re := regexp.MustCompile(`(?i)INSERT\s+OR\s+IGNORE\s+INTO\s+schema_migrations\s*\(version\)\s+VALUES\s*\(\s*([0-9]+)\s*\)`)
	matches := re.FindAllSubmatch(serverMain, -1)
	maxVersion := 0
	for _, match := range matches {
		version, err := strconv.Atoi(string(match[1]))
		if err != nil {
			return 0, errors.New("source migration version is invalid")
		}
		if version > maxVersion {
			maxVersion = version
		}
	}
	if maxVersion < 1 {
		return 0, errors.New("source archive has no versioned SQLite migration marker")
	}
	return maxVersion, nil
}

func upgradeArchiveSchemaVersion(content []byte) (int, error) {
	gz, err := gzip.NewReader(bytes.NewReader(content))
	if err != nil {
		return 0, fmt.Errorf("open source archive for schema inspection: %w", err)
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
		name := path.Clean(strings.TrimSuffix(header.Name, "/"))
		if strings.HasSuffix(name, "/cmd/euryphos-server/main.go") &&
			(header.Typeflag == tar.TypeReg || header.Typeflag == tar.TypeRegA) {
			data, err := io.ReadAll(io.LimitReader(reader, 4<<20))
			if err != nil {
				return 0, err
			}
			return sourceArchiveSchemaVersion(data)
		}
	}
	return 0, errors.New("source archive does not contain cmd/euryphos-server/main.go")
}

func (a *setupApp) createUpgradePlan(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	a.mu.Lock()
	target := a.target
	journal := a.journal
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already running"})
		return
	}
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to an existing Euryphos installation using its verified SSH host key first"})
		return
	}
	if journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "the durable Setup operation journal is unavailable"})
		return
	}
	a.plan = nil
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	inspection, err := a.inspectExistingTarget(ctx, target)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not inspect the existing deployment: " + err.Error()})
		return
	}
	factsOutput, err := remoteOutputWithContext(ctx, target.client, buildUpgradeFactsCommand(target.useSudo))
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not verify the active release and SQLite database read-only: " + err.Error()})
		return
	}
	facts, err := parseUpgradeHostFacts(factsOutput)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "upgrade preflight failed: " + err.Error()})
		return
	}
	baseline := upgradeBaseline{
		Inspection: inspection, ReleasePath: facts.ReleasePath,
		ReleaseVersion: facts.ReleaseVersion, DatabasePath: facts.DatabasePath,
		DatabaseCheck: facts.DatabaseCheck, DatabaseSchemaVersion: facts.DatabaseSchemaVersion,
		BuildGoVersion: facts.BuildGoVersion, ServiceEnabled: facts.ServiceEnabled,
	}
	if facts.ServiceState != inspection.ServiceState {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "systemd service state changed during read-only inspection; refresh and inspect again"})
		return
	}
	if err := validateUpgradeBaseline(baseline); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "upgrade plan blocked: " + err.Error()})
		return
	}
	sha, err := currentMainSHA(ctx)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	script, err := downloadInstaller(ctx, sha)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if !bytes.Contains(script, []byte("upgrade_installation()")) || !bytes.Contains(script, []byte(`"$MODE" == "setup-upgrade"`)) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the pinned installer does not expose the dedicated Setup upgrade transaction"})
		return
	}
	archive, err := downloadSourceArchive(ctx, sha)
	if err != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	targetSchemaVersion, err := upgradeArchiveSchemaVersion(archive)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "pinned source schema is not safe for application rollback: " + err.Error()})
		return
	}
	baseline.TargetSchemaVersion = targetSchemaVersion
	if targetSchemaVersion < baseline.DatabaseSchemaVersion {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "pinned source schema is older than the live SQLite database; downgrade is blocked"})
		return
	}
	if err := validateUpgradeBaseline(baseline); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "upgrade plan blocked by source schema or target build requirements: " + err.Error()})
		return
	}
	installerHash := sha256.Sum256(script)
	archiveHash := sha256.Sum256(archive)
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create a unique upgrade plan identity"})
		return
	}
	created := time.Now().UTC()
	archiveSHA := hex.EncodeToString(archiveHash[:])
	plan := &setupPlan{
		ID: hex.EncodeToString(idBytes), CreatedAt: created, ExpiresAt: created.Add(15 * time.Minute),
		Profile: "single-node-sqlite", OperationType: upgradeOperationType,
		UpgradeBaseline: &baseline, SourceArchiveSHA256: archiveSHA,
		SourceCommit: sha, InstallerSHA256: hex.EncodeToString(installerHash[:]),
		Target: target.state,
		Actions: []string{
			"Re-inspect the exact single-node SQLite Master identity and compare it with the reviewed manifest, active release, systemd state and listener configuration.",
			"Use the exact source commit " + sha + " and source archive SHA-256 " + archiveSHA + "; do not resolve a moving branch or download a different archive during execution.",
			"Retain the current release at " + facts.ReleasePath + " as the known-good application binary and service-unit source until the new release passes post-activation checks.",
			"Before activation, create a protected SQLite online backup while the application is quiesced, verify the backup with SQLite integrity_check, and record its immutable path and checksum.",
			"Stage the new release separately and validate its binary, unit, version marker, ownership and service-account access before changing the active-release link.",
			"Preserve the existing configuration, manifest, service enablement and initial active/inactive service state; do not apply unreviewed configuration changes.",
			"Allow only additive SQLite schema migrations. Reject a pinned source archive that introduces DROP, RENAME, DELETE or other destructive migration operations before approval.",
			"On activation or health failure, restore the previous release, configuration, manifest, systemd unit and service state. Retain the verified pre-upgrade SQLite backup and never overwrite the live database automatically.",
			"Recheck API/UI health, active release identity, SQLite schema/integrity, listeners and service enablement after activation. Interrupted remote mutations require read-only inspection and are never replayed automatically.",
		},
		targetRef: target, installer: append([]byte(nil), script...), sourceArchive: append([]byte(nil), archive...),
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not calculate the immutable upgrade plan digest"})
		return
	}
	a.mu.Lock()
	if a.target != target || target.client == nil || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed while the upgrade plan was being prepared; reconnect and review again"})
		return
	}
	if err := journal.createPlan(plan); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "could not persist the upgrade plan: " + err.Error()})
		return
	}
	a.plan = plan
	a.deployment = &inspection
	a.deploymentErr = ""
	a.lastError = ""
	a.lastOperationResult = ""
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Created single-node upgrade plan %s for %s, pinned to source commit %s, archive SHA-256 %s and SQLite schema %d → %d.", plan.ID, facts.ReleaseVersion, sha[:12], plan.SourceArchiveSHA256, baseline.DatabaseSchemaVersion, baseline.TargetSchemaVersion))
	writeSetup(w, http.StatusOK, apiResponse{"status": "upgrade_plan_ready", "plan": plan})
}
