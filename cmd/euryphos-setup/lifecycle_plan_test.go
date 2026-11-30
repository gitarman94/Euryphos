package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func existingUpgradeFixture() (targetState, setupDeploymentManifest, setupExistingServiceInfo) {
	state := targetState{
		Host: "euryphos-master.example.test", Port: 22, Username: "root",
		OS: "Debian", Version: "13", Architecture: "x86_64",
		CanRoot: true, Connected: true, ExistingInstallation: true,
		Fingerprint: "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		GitHubAccess: "https_verified", PackageMirrors: "verified",
	}
	manifest := validSetupDeploymentManifest()
	service := setupExistingServiceInfo{
		ActiveState: "active", Version: "1.0.0",
		DatabasePath: "/var/lib/euryphos/euryphos.db", DatabaseSizeBytes: 4096,
		ConfigSHA256: strings.Repeat("a", 64), ConfigSizeBytes: 256, ConfigMode: "600",
		APIListenPort: 80, UIListenPort: 8080,
	}
	return state, manifest, service
}

func existingUpgradeInstallerFixture() []byte {
	return []byte(`#!/usr/bin/env bash
case "$MODE" in install|upgrade)
confirm_upgrade_window
EURYPHOS_CONFIRM_UPGRADE
EURYPHOS_SOURCE_BUILD
stage_deployment_manifest
restore_previous_installation()
PRAGMA integrity_check
systemctl restart "$SERVICE"
API health check failed
pre-upgrade SQLite backup
migrate_runtime_setting_defaults EURYPHOS_ONLINE_GRACE_SECONDS 90
migrate_runtime_setting_defaults EURYPHOS_JOB_STALE_SECONDS 180
EURYPHOS_(ADMIN|ENROLLMENT)_TOKEN=
EURYPHOS_API_LISTEN=0.0.0.0:80
`)
}

func TestExistingServiceInspectionParsesReadOnlyMetadata(t *testing.T) {
	output := setupExistingServiceStatusMarker + "ready|active|main-0123456789ab|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|80|8080\n"
	got, err := parseExistingServiceInspectionOutput(output)
	if err != nil {
		t.Fatalf("parse valid service status: %v", err)
	}
	if got.ActiveState != "active" || got.Version != "main-0123456789ab" ||
		got.DatabasePath != "/var/lib/euryphos/euryphos.db" || got.DatabaseSizeBytes != 4096 ||
		got.APIListenPort != 80 || got.UIListenPort != 8080 {
		t.Fatalf("unexpected service status: %+v", got)
	}
}

func TestExistingServiceInspectionRejectsUnsafeOrIncompleteMetadata(t *testing.T) {
	tests := []struct {
		name   string
		output string
	}{
		{"missing marker", "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded\n"},
		{"unexpected trailing output", setupExistingServiceStatusMarker + "unsafe_config\nunexpected output\n"},
		{"unsafe config", setupExistingServiceStatusMarker + "unsafe_config\n"},
		{"unsafe config directory", setupExistingServiceStatusMarker + "unsafe_config_directory\n"},
		{"unsafe config directory permissions", setupExistingServiceStatusMarker + "unsafe_config_directory_permissions\n"},
		{"duplicate database path", setupExistingServiceStatusMarker + "duplicate_database_path\n"},
		{"duplicate listener config", setupExistingServiceStatusMarker + "duplicate_listener_config\n"},
		{"invalid listener config", setupExistingServiceStatusMarker + "invalid_listener_config\n"},
		{"invalid API listener port", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|0|8080\n"},
		{"invalid web listener port", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|80|65536\n"},
		{"unsafe config permissions", setupExistingServiceStatusMarker + "unsafe_config_permissions\n"},
		{"unsafe config digest", setupExistingServiceStatusMarker + "unsafe_config_digest\n"},
		{"release outside managed tree", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/etc/passwd|4096|loaded|" + strings.Repeat("a", 64) + "|256|600\n"},
		{"database traversal", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/../etc/passwd|4096|loaded|" + strings.Repeat("a", 64) + "|256|600\n"},
		{"invalid database size", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|0|loaded|" + strings.Repeat("a", 64) + "|256|600\n"},
		{"unknown service state", setupExistingServiceStatusMarker + "ready|unknown|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|80|8080\n"},
		{"service transitioning", setupExistingServiceStatusMarker + "ready|reloading|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|80|8080\n"},
		{"not systemd loaded", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|not-loaded|" + strings.Repeat("a", 64) + "|256|600|80|8080\n"},
		{"invalid config digest", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|bad|256|600\n"},
		{"insecure config permissions", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|640\n"},
		{"trailing metadata", setupExistingServiceStatusMarker + "ready|active|main-123456789abc|/var/lib/euryphos/euryphos.db|4096|loaded|" + strings.Repeat("a", 64) + "|256|600|extra\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseExistingServiceInspectionOutput(test.output); err == nil {
				t.Fatal("unsafe or incomplete service metadata was accepted")
			}
		})
	}
}

func TestExistingServiceInspectionScriptHasValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not available; embedded remote script syntax is checked on Linux CI")
	}
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(setupExistingServiceStatusScript)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("embedded remote inspection script has invalid bash syntax: %v: %s", err, output)
	}
}

func TestExistingServiceInspectionScriptIsReadOnly(t *testing.T) {
	for _, forbidden := range []string{
		"chmod ", "chown ", "mkdir ", "touch ", "rm ", "mv ",
		"apt-get ", "systemctl stop", "systemctl restart", "systemctl start",
		"curl ", "wget ", "tee ", ">>", "> /etc/", "> /var/", "> /opt/", "> /tmp/",
	} {
		if strings.Contains(setupExistingServiceStatusScript, forbidden) {
			t.Fatalf("existing-service inspection script contains mutating or network command %q", forbidden)
		}
	}
	if strings.Contains(setupExistingServiceStatusScript, "cat -- \"$config\"") {
		t.Fatal("inspection script must not emit protected server configuration")
	}
}

func TestExistingUpgradeInstallerRequiresBackupAndRollbackContract(t *testing.T) {
	if err := validateExistingUpgradeInstaller(existingUpgradeInstallerFixture()); err != nil {
		t.Fatalf("supported installer contract rejected: %v", err)
	}
	incomplete := strings.ReplaceAll(string(existingUpgradeInstallerFixture()), "restore_previous_installation()", "")
	if err := validateExistingUpgradeInstaller([]byte(incomplete)); err == nil {
		t.Fatal("installer without rollback contract was accepted")
	}
	if err := validateExistingUpgradeInstaller([]byte("install|upgrade)")); err == nil {
		t.Fatal("installer without the required upgrade safeguards was accepted")
	}
	if err := validateExistingUpgradeInstaller(make([]byte, (2<<20)+1)); err == nil {
		t.Fatal("oversized installer was accepted")
	}
}

func TestExistingUpgradePreflightRequiresConsistentSupportedDeployment(t *testing.T) {
	state, manifest, service := existingUpgradeFixture()
	if err := validateExistingUpgradePreflight(state, manifest, service); err != nil {
		t.Fatalf("valid existing deployment rejected: %v", err)
	}
	tests := []struct {
		name   string
		change func(*targetState, *setupDeploymentManifest, *setupExistingServiceInfo)
	}{
		{"not root-capable", func(s *targetState, _ *setupDeploymentManifest, _ *setupExistingServiceInfo) { s.CanRoot = false }},
		{"not connected", func(s *targetState, _ *setupDeploymentManifest, _ *setupExistingServiceInfo) { s.Connected = false }},
		{"different deployment profile", func(_ *targetState, m *setupDeploymentManifest, _ *setupExistingServiceInfo) { m.Profile = "multi-node" }},
		{"multiple nodes", func(_ *targetState, m *setupDeploymentManifest, _ *setupExistingServiceInfo) { m.Nodes = append(m.Nodes, m.Nodes[0]) }},
		{"wrong architecture", func(s *targetState, _ *setupDeploymentManifest, _ *setupExistingServiceInfo) { s.Architecture = "aarch64" }},
		{"release differs from manifest", func(_ *targetState, _ *setupDeploymentManifest, v *setupExistingServiceInfo) { v.Version = "0.9.9" }},
		{"GitHub HTTPS unavailable", func(s *targetState, _ *setupDeploymentManifest, _ *setupExistingServiceInfo) { s.GitHubAccess = "tcp_only" }},
		{"APT signature check failed", func(s *targetState, _ *setupDeploymentManifest, _ *setupExistingServiceInfo) { s.PackageMirrors = "failed" }},
		{"unsupported service state", func(_ *targetState, _ *setupDeploymentManifest, v *setupExistingServiceInfo) { v.ActiveState = "unknown" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s, m, v := existingUpgradeFixture()
			test.change(&s, &m, &v)
			if err := validateExistingUpgradePreflight(s, m, v); err == nil {
				t.Fatal("unsupported or inconsistent deployment was accepted")
			}
		})
	}
}

func TestExistingDeploymentManifestDigestBindsObservedFileMetadata(t *testing.T) {
	manifest := validSetupDeploymentManifest()
	file := setupManifestFileInfo{Owner: "euryphos:euryphos", Mode: "0600", SizeBytes: 1024, DataDirectoryMode: "0700", DeploymentDirectoryMode: "0700"}
	first, err := deploymentManifestDigest(manifest, file)
	if err != nil { t.Fatal(err) }
	second, err := deploymentManifestDigest(manifest, file)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatal("identical inspected state must have a stable digest") }
	file.SizeBytes++
	changedFile, err := deploymentManifestDigest(manifest, file)
	if err != nil { t.Fatal(err) }
	if changedFile == first { t.Fatal("manifest digest did not bind protected file metadata") }
	manifest.UpdatedAt = "2026-11-30T11:00:00Z"
	changedManifest, err := deploymentManifestDigest(manifest, file)
	if err != nil { t.Fatal(err) }
	if changedManifest == changedFile { t.Fatal("manifest digest did not bind deployment manifest contents") }
}

func TestExistingUpgradeOperationJournalPersistsExplicitApproval(t *testing.T) {
	state, manifest, service := existingUpgradeFixture()
	manifestHash, err := deploymentManifestDigest(manifest, setupManifestFileInfo{
		Owner: "euryphos:euryphos", Mode: "0600", SizeBytes: 1024,
		DataDirectoryMode: "0700", DeploymentDirectoryMode: "0700",
	})
	if err != nil { t.Fatal(err) }
	now := time.Now().UTC()
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now, ExpiresAt: now.Add(15*time.Minute),
		Profile: manifest.Profile, Operation: "upgrade",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Target: state, targetRef: &targetConnection{},
		Existing: &setupExistingDeploymentFacts{
			ManifestSHA256: manifestHash, DeploymentID: manifest.DeploymentID,
			MasterNodeID: manifest.MasterNodeID, MasterVersion: service.Version,
			AfterMasterVersion: "main-0123456789ab", ServiceState: service.ActiveState,
			DatabasePath: service.DatabasePath, DatabaseSizeBytes: service.DatabaseSizeBytes,
			ConfigSHA256: service.ConfigSHA256, ConfigSizeBytes: service.ConfigSizeBytes, ConfigMode: service.ConfigMode,
			APIListenPort: service.APIListenPort, UIListenPort: service.UIListenPort,
		},
		Actions: []string{"Create a verified backup", "Activate a pinned upgrade and verify health"},
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	record, err := newSetupOperationRecord(plan, "upgrade")
	if err != nil { t.Fatalf("create upgrade journal record: %v", err) }
	if len(record.Steps) != 6 || record.Steps[0].ID != "verify_plan" {
		t.Fatalf("upgrade-specific steps were not journaled: %+v", record.Steps)
	}
	store, err := openSetupOperationStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	if err := store.Create(record); err != nil { t.Fatalf("persist plan: %v", err) }
	record.State = "approved_pending_execution"
	approvedAt := time.Now().UTC()
	record.ApprovedAt = &approvedAt
	record.UpdatedAt = approvedAt
	if err := store.Update(record); err != nil { t.Fatalf("persist explicit approval: %v", err) }
	got, err := store.Get(plan.ID)
	if err != nil { t.Fatalf("read approved journal record: %v", err) }
	if got.State != "approved_pending_execution" || got.ApprovedAt == nil ||
		got.Plan.ManifestSHA256 != manifestHash || got.Plan.BeforeMasterVersion != "1.0.0" ||
		got.Plan.AfterMasterVersion != "main-0123456789ab" ||
		got.Plan.ConfigSHA256 != strings.Repeat("a", 64) ||
		got.Plan.ConfigSizeBytes != 256 || got.Plan.ConfigMode != "600" ||
		got.Plan.APIListenPort != 80 || got.Plan.UIListenPort != 8080 {
		t.Fatalf("approved upgrade state was not durable: %+v", got)
	}
}


func TestExistingUpgradePlanDigestBindsProtectedConfig(t *testing.T) {
	state, manifest, service := existingUpgradeFixture()
	manifestHash, err := deploymentManifestDigest(manifest, setupManifestFileInfo{
		Owner: "euryphos:euryphos", Mode: "0600", SizeBytes: 1024,
		DataDirectoryMode: "0700", DeploymentDirectoryMode: "0700",
	})
	if err != nil { t.Fatal(err) }
	plan := &setupPlan{
		ID: "abcdef0123456789abcdef0123456789",
		CreatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 11, 30, 12, 15, 0, 0, time.UTC),
		Profile: manifest.Profile, Operation: "upgrade",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: strings.Repeat("b", 64), Target: state,
		Existing: &setupExistingDeploymentFacts{
			ManifestSHA256: manifestHash, DeploymentID: manifest.DeploymentID,
			MasterNodeID: manifest.MasterNodeID, MasterVersion: service.Version,
			AfterMasterVersion: "main-0123456789ab", ServiceState: service.ActiveState,
			DatabasePath: service.DatabasePath, DatabaseSizeBytes: service.DatabaseSizeBytes,
			ConfigSHA256: service.ConfigSHA256, ConfigSizeBytes: service.ConfigSizeBytes, ConfigMode: service.ConfigMode,
		},
		Actions: []string{"Review the protected configuration and preserve the database"},
	}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	plan.Existing.ConfigSHA256 = strings.Repeat("c", 64)
	changed, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if changed == first { t.Fatal("changing the protected configuration fingerprint must change the upgrade plan digest") }
}


func TestLifecycleBackupAndRestoreScriptsAreBoundAndValidBash(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	hash := strings.Repeat("a", 64)
	backup, err := existingUpgradeConfigBackupScript(id, hash, "600", 256)
	if err != nil { t.Fatal(err) }
	restore, err := existingUpgradeConfigRestoreScript(id, hash, "600", 256)
	if err != nil { t.Fatal(err) }
	for name, script := range map[string]string{"backup": backup, "restore": restore} {
		if strings.Contains(script, "__OPERATION_ID__") || strings.Contains(script, "__EXPECTED_SHA__") || strings.Contains(script, "__MARKER__") {
			t.Fatalf("%s helper contains unresolved template markers", name)
		}
		if !strings.Contains(script, id) || !strings.Contains(script, hash) {
			t.Fatalf("%s helper is not bound to the journaled operation and configuration digest", name)
		}
		bash, err := exec.LookPath("bash")
		if err != nil { t.Skip("bash is unavailable") }
		cmd := exec.Command(bash, "-n")
		cmd.Stdin = strings.NewReader(script)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s helper has invalid Bash syntax: %v: %s", name, err, output)
		}
	}
	if strings.Contains(backup, "cat -- \"$config\"") || strings.Contains(restore, "cat -- \"$backup\"") {
		t.Fatal("configuration helper must never print protected file contents")
	}
}

func TestRetainedConfigBackupVerificationScriptAndParser(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	hash := strings.Repeat("a", 64)
	script, err := existingUpgradeConfigBackupVerificationScript(id, hash, 256)
	if err != nil { t.Fatal(err) }
	for _, marker := range []string{
		"euryphos-config-" + id + ".env",
		"0:0:600", "backup_directory_permissions", "backup_digest_mismatch", "var_dir=\"/var\"", "backups_root=\"$var_dir/backups\"", "backup_dir=\"$backups_root/euryphos-setup\"", hash,
	} {
		if !strings.Contains(script, marker) { t.Fatalf("backup verification script missing %q", marker) }
	}
	bash, err := exec.LookPath("bash")
	if err != nil { t.Skip("bash is unavailable") }
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("backup verification script has invalid Bash syntax: %v: %s", err, output)
	}
	output := lifecycleHelperMarker + "verified|/var/backups/euryphos-setup/euryphos-config-" + id + ".env|" + hash + "|256\n"
	if err := parseLifecycleBackupVerificationOutput(output, id, hash, 256); err != nil {
		t.Fatalf("valid retained backup response rejected: %v", err)
	}
	if err := parseLifecycleBackupVerificationOutput(strings.ReplaceAll(output, hash, strings.Repeat("b", 64)), id, hash, 256); err == nil {
		t.Fatal("retained backup response with wrong digest was accepted")
	}
	if _, err := existingUpgradeConfigBackupVerificationScript("../bad", hash, 256); err == nil {
		t.Fatal("backup verification accepted invalid operation identity")
	}
}

func TestLifecycleRemoteBackupAndRestoreParsersFailClosed(t *testing.T) {
	id := "0123456789abcdef0123456789abcdef"
	hash := strings.Repeat("a", 64)
	output := lifecycleHelperMarker + "ready|/var/backups/euryphos-setup/euryphos-config-" + id + ".env|" + hash + "|256|600\n"
	path, err := parseLifecycleBackupOutput(output, id, hash, 256)
	if err != nil || path == "" { t.Fatalf("valid config backup response rejected: %v", err) }
	if _, err := parseLifecycleBackupOutput(strings.ReplaceAll(output, "|600", "|640"), id, hash, 256); err == nil {
		t.Fatal("backup with unsafe mode was accepted")
	}
	if _, err := parseLifecycleBackupOutput(strings.ReplaceAll(output, hash, strings.Repeat("b", 64)), id, hash, 256); err == nil {
		t.Fatal("backup with wrong digest was accepted")
	}
	restore := lifecycleHelperMarker + "restored|" + hash + "\n"
	if outcome, err := parseConfigRestoreOutput(restore, hash); err != nil || outcome != "restored" {
		t.Fatalf("valid config restore response rejected: %v", err)
	}
	if _, err := parseConfigRestoreOutput(lifecycleHelperMarker+"restored|"+strings.Repeat("b",64)+"\n",hash); err == nil {
		t.Fatal("restore response with wrong digest was accepted")
	}
}

func TestLifecycleRecoveryRejectsUnexpectedOutputAndShellInjectionIdentity(t *testing.T) {
	if _, err := existingUpgradeConfigBackupScript("../bad", strings.Repeat("a",64), "600", 256); err == nil {
		t.Fatal("backup helper accepted an invalid operation identity")
	}
	if _, err := existingUpgradeConfigRestoreScript("0123456789abcdef0123456789abcdef", "bad", "600", 256); err == nil {
		t.Fatal("restore helper accepted an invalid digest")
	}
	hash := strings.Repeat("a",64)
	if _, err := parseConfigRestoreOutput(lifecycleHelperMarker+"unchanged|"+hash+"\nunexpected\n",hash); err == nil {
		t.Fatal("restore parser accepted trailing remote output")
	}
}

func TestExistingDeploymentPlanRejectsUnsupportedOperationsAndMissingTarget(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.createExistingDeploymentPlan))
	request := httptest.NewRequest(http.MethodPost, "/api/deployment/plan", strings.NewReader(`{"operation":"repair"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("unsupported lifecycle operation status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/deployment/plan", strings.NewReader(`{"operation":"upgrade"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("missing target status = %d, want %d", recorder.Code, http.StatusConflict)
	}
}

func TestExistingDeploymentApprovalNeverStartsExecution(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.approveExistingDeploymentPlan))
	request := httptest.NewRequest(http.MethodPost, "/api/deployment/approve", strings.NewReader(`{"plan_id":"0123456789abcdef0123456789abcdef","digest":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("approval without a connected target/plan status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	if app.installing {
		t.Fatal("approval handler must not start the remote lifecycle executor")
	}
}
