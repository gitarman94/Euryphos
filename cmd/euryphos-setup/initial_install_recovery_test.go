package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const recoveryHostFingerprint = "SHA256:verified-recovery-host-key"

func validRecoveryLiveInspectionOutput() string {
	hash := strings.Repeat("a", 64)
	release := "/opt/euryphos/releases/main-abcdefabcdef"
	return strings.Join([]string{
		"__EURYPHOS_LIVE_SERVICE_LOAD__=loaded",
		"__EURYPHOS_LIVE_SERVICE_ACTIVE__=active",
		"__EURYPHOS_LIVE_SERVICE_SUB__=running",
		"__EURYPHOS_LIVE_SERVICE_ENABLED__=enabled",
		"__EURYPHOS_LIVE_SERVICE_PID__=1234",
		"__EURYPHOS_LIVE_RELEASE_PATH__=" + release,
		"__EURYPHOS_LIVE_RELEASE_VERSION__=main-abcdefabcdef",
		"__EURYPHOS_LIVE_BINARY_SHA256__=" + hash,
		"__EURYPHOS_LIVE_PROCESS_EXE__=" + release + "/euryphos-server",
		"__EURYPHOS_LIVE_STORAGE_VARLIB__=/dev/vda1|10000000|5000000|50",
		"__EURYPHOS_LIVE_STORAGE_OPT__=/dev/vda1|10000000|5000000|50",
		"__EURYPHOS_LIVE_MASTER_HEALTH__=ok",
		"__EURYPHOS_LIVE_DATABASE_HEALTH__=healthy",
		"__EURYPHOS_LIVE_DATABASE_PATH__=/var/lib/euryphos/euryphos.db",
		"__EURYPHOS_LIVE_DATABASE_SIZE_BYTES__=1024",
	}, "\n") + "\n"
}

func restartFirstInstallAppForRecovery(t *testing.T, fixture *firstInstallSSHFixture, host string) (*setupApp, *targetConnection, string) {
	t.Helper()
	oldApp, oldTarget, plan := newFirstInstallAcceptanceApp(t, fixture)
	oldTarget.state.Host = host
	oldTarget.state.Fingerprint = recoveryHostFingerprint
	now := time.Now().UTC()
	if err := oldApp.journal.update(plan.ID, func(operation *setupOperation) error {
		operation.Target.Host = host
		operation.Target.Fingerprint = recoveryHostFingerprint
		operation.Status = setupOperationRunning
		operation.StartedAt = &now
		for i := range operation.Steps {
			if operation.Steps[i].Name == "installer_execution" {
				operation.Steps[i].Status = "running"
				operation.Steps[i].StartedAt = &now
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("mark first-install operation as running before simulated restart: %v", err)
	}

	configDir := filepath.Dir(filepath.Dir(oldApp.journal.dir))
	state := oldTarget.state
	token := oldApp.token
	oldApp.close()

	journal, err := openSetupJournalStoreAt(configDir)
	if err != nil {
		t.Fatalf("reopen Setup journal after simulated workstation restart: %v", err)
	}
	operations := journal.list()
	if len(operations) != 1 || operations[0].ID != plan.ID ||
		operations[0].Status != setupOperationInterrupted || !operations[0].RequiresInspection {
		t.Fatalf("reopened journal did not quarantine the interrupted operation: %+v", operations)
	}

	state.Connected = true
	client := startFirstInstallSSHFixture(t, fixture)
	target := &targetConnection{client: client, state: state}
	app := &setupApp{token: token, target: target, journal: journal, logs: []string{}}
	t.Cleanup(app.close)
	return app, target, plan.ID
}

func inspectRecoveredFirstInstall(t *testing.T, app *setupApp, operationID string) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"operation_id": operationID})
	if err != nil {
		t.Fatal(err)
	}
	recorder := invokeFirstInstallHandler(app, "/api/inspect-initial-install", app.inspectInitialInstall, body)
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode recovery response (HTTP %d): %v; body=%s", recorder.Code, err, recorder.Body.String())
	}
	return recorder.Code, response
}

func TestInitialInstallRecoveryAllowsNewPlanOnlyAfterReadOnlyCleanInspection(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "none"}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")
	before := app.journal.list()[0]
	if !hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("an interrupted operation must block new plans before inspection")
	}

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != 200 || response["disposition"] != "clean" {
		t.Fatalf("clean-target inspection status=%d response=%v", status, response)
	}
	after := app.journal.list()[0]
	if after.Status != setupOperationInspectedClean || after.RequiresInspection || after.ID != before.ID {
		t.Fatalf("clean inspection did not persist a terminal non-replayable disposition: %+v", after)
	}
	if hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("a proven-clean target should no longer be blocked from creating a new reviewed plan")
	}
	if target.state.ExistingInstallation || app.plan != nil || app.installed {
		t.Fatal("clean inspection must not synthesize an install plan or claim an installed service")
	}
	fixture.mu.Lock()
	commands := append([]string(nil), fixture.commands...)
	fixture.mu.Unlock()
	if len(commands) == 0 || !strings.Contains(strings.Join(commands, "\n"), "EURYPHOS_INITIAL_INSTALL_INSPECTION") {
		t.Fatal("clean recovery did not perform a remote read-only artifact inspection")
	}
}

func TestInitialInstallCleanInspectionClearsRestoredInstalledState(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "none"}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")
	app.mu.Lock()
	app.installed = true
	app.adminCreated = true
	app.operationID = operationID
	app.deploymentIdentity = &setupDeploymentIdentity{
		DeploymentID: strings.Repeat("a", 32),
		MasterNodeID: strings.Repeat("b", 32),
		Profile: "single-node-sqlite",
	}
	target.state.ExistingInstallation = true
	app.mu.Unlock()

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != http.StatusOK || response["disposition"] != "clean" {
		t.Fatalf("clean-target inspection status=%d response=%v", status, response)
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	if app.installed || app.adminCreated || app.operationID != "" ||
		app.deploymentIdentity != nil || app.plan != nil || target.state.ExistingInstallation {
		t.Fatalf("clean-target inspection left stale installed/admin state in Setup: installed=%t admin=%t operation=%q identity=%+v plan=%+v existing=%t",
			app.installed, app.adminCreated, app.operationID, app.deploymentIdentity, app.plan, target.state.ExistingInstallation)
	}
}

func TestCreatePlanRejectsTargetWithUnresolvedFirstInstallInspection(t *testing.T) {
	fixture := &firstInstallSSHFixture{}
	app, _, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")
	body := []byte(`{"profile":"basic","management_https_listen":"192.0.2.10:443"}`)
	recorder := invokeFirstInstallHandler(app, "/api/plan", app.createPlan, body)
	if recorder.Code != 409 || !strings.Contains(recorder.Body.String(), "interrupted first-install operation") {
		t.Fatalf("new plan was not blocked by unresolved operation %s: HTTP %d %s", operationID, recorder.Code, recorder.Body.String())
	}
	if app.plan != nil {
		t.Fatal("Setup must not create a replacement plan before the old target outcome is inspected")
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if len(fixture.commands) != 0 {
		t.Fatalf("plan guard must reject before any remote command: %v", fixture.commands)
	}
}

func TestInitialInstallRecoveryKeepsPartialTargetBlocked(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "config_root"}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != 409 || response["disposition"] != "partial" {
		t.Fatalf("partial-target inspection status=%d response=%v", status, response)
	}
	operation := app.journal.list()[0]
	if operation.Status != setupOperationInterrupted || !operation.RequiresInspection {
		t.Fatalf("partial target was incorrectly marked recoverable: %+v", operation)
	}
	if !hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("partial target must remain blocked from a new install plan")
	}
	if app.installed || target.state.ExistingInstallation {
		t.Fatal("partial target must not unlock PKI or be claimed as installed")
	}
}

func TestInitialInstallRecoveryRejectsOversizedManifestOutput(t *testing.T) {
	artifacts := strings.Join([]string{
		"install_root", "active_release", "master_binary", "pki_helper", "nats_runtime",
		"config_root", "nats_config", "data_root", "manifest", "nats_data",
		"master_unit", "nats_unit", "euryphos_user", "euryphos_group", "nats_user", "nats_group",
	}, ",")
	fixture := &firstInstallSSHFixture{
		initialInstallArtifacts: artifacts,
		manifestOutput: []byte(strings.Repeat("X", setupRemoteManifestInspectionOutputLimit+1)),
	}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != http.StatusConflict || response["disposition"] != "partial" {
		t.Fatalf("oversized-manifest recovery status=%d response=%v", status, response)
	}
	operation := app.journal.list()[0]
	if operation.Status != setupOperationInterrupted || !operation.RequiresInspection {
		t.Fatalf("oversized manifest must leave the operation quarantined: %+v", operation)
	}
	if app.installed || target.state.ExistingInstallation {
		t.Fatal("oversized remote manifest must not restore installed state or unlock PKI")
	}
}

func TestInitialInstallRecoveryRestoresOnlyFullyVerifiedInstalledState(t *testing.T) {
	fixture := &firstInstallSSHFixture{
		initialInstallArtifacts: strings.Join([]string{
			"install_root", "active_release", "master_binary", "pki_helper", "nats_runtime",
			"config_root", "nats_config", "data_root", "manifest", "nats_data",
			"master_unit", "nats_unit", "euryphos_user", "euryphos_group", "nats_user", "nats_group",
		}, ","),
		liveInspectionResponse: validRecoveryLiveInspectionOutput(),
	}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != 200 || response["disposition"] != "installed" {
		t.Fatalf("installed-target inspection status=%d response=%v", status, response)
	}
	if !app.installed || app.adminCreated || app.deploymentIdentity == nil ||
		app.deploymentIdentity.DeploymentID != "deployment-1" ||
		app.deploymentIdentity.MasterNodeID != "node-1" ||
		!target.state.ExistingInstallation || app.operationID != operationID {
		t.Fatalf("fully verified base state was not restored correctly: app=%+v target=%+v", app.statusSnapshot(), target.state)
	}
	operation := app.journal.list()[0]
	if operation.Status != setupOperationInstalled || operation.RequiresInspection || operation.InstalledAt == nil {
		t.Fatalf("verified installed state was not persisted: %+v", operation)
	}
	if hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("verified installed state should no longer be classified as unresolved")
	}
	if app.adminCreated {
		t.Fatal("recovery must not bypass the NATS mTLS readiness gate or create the first administrator")
	}
}

func TestInitialInstallRecoveryRequiresExactVerifiedSSHHostKey(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "none"}
	app, target, operationID := restartFirstInstallAppForRecovery(t, fixture, "192.0.2.10")
	target.state.Fingerprint = "SHA256:unexpected-host-key"

	status, response := inspectRecoveredFirstInstall(t, app, operationID)
	if status != 409 || !strings.Contains(response["error"].(string), "host-key fingerprint") {
		t.Fatalf("changed SSH host key was not rejected: status=%d response=%v", status, response)
	}
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	for _, command := range fixture.commands {
		if strings.Contains(command, "EURYPHOS_INITIAL_INSTALL_INSPECTION") {
			t.Fatal("remote inspection must not occur after SSH target identity mismatch")
		}
	}
}

func TestInitialInstallArtifactInspectionScriptAcceptsCleanTarget(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.Mkdir(binDir, 0700); err != nil {
		t.Fatalf("create isolated command directory: %v", err)
	}
	getent := filepath.Join(binDir, "getent")
	if err := os.WriteFile(getent, []byte("#!/bin/sh\nexit 2\n"), 0700); err != nil {
		t.Fatalf("write isolated getent stub: %v", err)
	}

	// Run the real scanner through its inventory and clean-target branch, while
	// mapping its fixed production paths into an empty temporary filesystem tree.
	// The fake getent reports that neither Euryphos service identity exists.
	end := strings.Index(initialInstallArtifactsScript, "for protected_dir in")
	if end < 0 {
		t.Fatal("scanner no longer contains its protected-directory validation block")
	}
	script := initialInstallArtifactsScript[:end]
	for _, path := range []string{
		"/opt/euryphos",
		"/etc/euryphos",
		"/var/lib/euryphos",
		"/var/lib/nats",
		"/etc/systemd/system/euryphos.service",
		"/etc/systemd/system/euryphos-nats.service",
		"/usr/lib/systemd/system/euryphos.service",
		"/usr/lib/systemd/system/euryphos-nats.service",
		"/etc/systemd/system/multi-user.target.wants/euryphos.service",
		"/etc/systemd/system/multi-user.target.wants/euryphos-nats.service",
	} {
		script = strings.ReplaceAll(script, path, filepath.Join(root, path))
	}

	command := exec.Command(bash, "-c", script)
	command.Env = []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("clean-target artifact inspection failed: %v\n%s", err, output)
	}
	parsed, err := parseInitialInstallArtifactInspectionOutput(string(output))
	if err != nil {
		t.Fatalf("clean-target scanner emitted an invalid protocol response: %v; output=%q", err, output)
	}
	if len(parsed) != 0 {
		t.Fatalf("clean-target scanner returned unexpected artifacts: %v", parsed)
	}
	if got, want := strings.TrimSpace(string(output)), initialInstallArtifactsMarker+"none"; got != want {
		t.Fatalf("clean-target inspection result = %q, want %q", got, want)
	}
}

func TestInitialInstallArtifactInspectionScriptRejectsNSSLookupErrors(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}

	// Run only the inventory/identity portion against a temporary path tree.
	// NSS status 2 means the identity is absent; all other non-zero statuses
	// are lookup failures and must not be converted into a clean-target result.
	for _, status := range []int{1, 3, 4} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			root := t.TempDir()
			binDir := filepath.Join(root, "bin")
			if err := os.Mkdir(binDir, 0700); err != nil {
				t.Fatalf("create isolated command directory: %v", err)
			}
			getent := filepath.Join(binDir, "getent")
			stub := "#!/bin/sh\nexit " + strconv.Itoa(status) + "\n"
			if err := os.WriteFile(getent, []byte(stub), 0700); err != nil {
				t.Fatalf("write isolated getent stub: %v", err)
			}

			end := strings.Index(initialInstallArtifactsScript, "validate_initial_install_directory() {")
			if end < 0 {
				t.Fatal("scanner no longer contains its protected-directory validation block")
			}
			script := initialInstallArtifactsScript[:end]
			for _, path := range []string{
				"/opt/euryphos",
				"/opt/euryphos/current",
				"/opt/euryphos/current/euryphos-server",
				"/opt/euryphos/current/euryphos-pki",
				"/opt/euryphos/components/nats/v2.15.3/nats-server",
				"/etc/euryphos",
				"/etc/euryphos/nats",
				"/var/lib/euryphos",
				"/var/lib/euryphos/deployment/manifest.json",
				"/var/lib/nats",
				"/etc/systemd/system/euryphos.service",
				"/etc/systemd/system/euryphos-nats.service",
				"/usr/lib/systemd/system/euryphos.service",
				"/usr/lib/systemd/system/euryphos-nats.service",
				"/etc/systemd/system/multi-user.target.wants/euryphos.service",
				"/etc/systemd/system/multi-user.target.wants/euryphos-nats.service",
			} {
				script = strings.ReplaceAll(script, path, filepath.Join(root, path))
			}

			command := exec.Command(bash, "-c", script)
			command.Env = []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")}
			output, err := command.CombinedOutput()
			if err == nil {
				t.Fatalf("NSS getent status %d was incorrectly accepted as a clean target; output=%s", status, output)
			}
			if !strings.Contains(string(output), "could not inspect the passwd identity database for euryphos") ||
				!strings.Contains(string(output), "getent status "+strconv.Itoa(status)) {
				t.Fatalf("NSS failure status %d did not produce the fail-closed diagnostic: %v\n%s", status, err, output)
			}
		})
	}
}

func TestInitialInstallArtifactInspectionScriptReusesVerifiedServiceIdentitiesForGroupIsolation(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.Mkdir(binDir, 0700); err != nil {
		t.Fatalf("create isolated command directory: %v", err)
	}
	getentLog := filepath.Join(root, "getent.log")
	idLog := filepath.Join(root, "id.log")
	getent := filepath.Join(binDir, "getent")
	getentStub := `#!/bin/sh
printf '%s %s\n' "$1" "$2" >> "$GETENT_LOG"
case "$1:$2" in
  passwd:euryphos)
    marker="$GETENT_LOG.euryphos"
    if [ -e "$marker" ]; then exit 1; fi
    : > "$marker"
    exit 0
    ;;
  passwd:nats)
    marker="$GETENT_LOG.nats"
    if [ -e "$marker" ]; then exit 1; fi
    : > "$marker"
    exit 0
    ;;
  group:euryphos|group:nats) exit 0 ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(getent, []byte(getentStub), 0700); err != nil {
		t.Fatalf("write isolated getent stub: %v", err)
	}
	id := filepath.Join(binDir, "id")
	idStub := `#!/bin/sh
printf '%s\n' "$*" >> "$ID_LOG"
case "$*" in
  "-gn euryphos") printf 'euryphos\n' ;;
  "-gn nats") printf 'nats\n' ;;
  "-nG euryphos") printf 'euryphos\n' ;;
  "-nG nats") printf 'nats\n' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(id, []byte(idStub), 0700); err != nil {
		t.Fatalf("write isolated id stub: %v", err)
	}

	end := strings.Index(initialInstallArtifactsScript, "validate_initial_install_directory() {")
	if end < 0 {
		t.Fatal("scanner no longer contains its protected-directory validation block")
	}
	script := initialInstallArtifactsScript[:end]
	for _, path := range []string{
		"/opt/euryphos",
		"/opt/euryphos/current",
		"/opt/euryphos/current/euryphos-server",
		"/opt/euryphos/current/euryphos-pki",
		"/opt/euryphos/components/nats/v2.15.3/nats-server",
		"/etc/euryphos",
		"/etc/euryphos/nats",
		"/var/lib/euryphos",
		"/var/lib/euryphos/deployment/manifest.json",
		"/var/lib/nats",
		"/etc/systemd/system/euryphos.service",
		"/etc/systemd/system/euryphos-nats.service",
		"/usr/lib/systemd/system/euryphos.service",
		"/usr/lib/systemd/system/euryphos-nats.service",
		"/etc/systemd/system/multi-user.target.wants/euryphos.service",
		"/etc/systemd/system/multi-user.target.wants/euryphos-nats.service",
	} {
		script = strings.ReplaceAll(script, path, filepath.Join(root, path))
	}

	command := exec.Command(bash, "-c", script)
	command.Env = []string{
		"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GETENT_LOG=" + getentLog,
		"ID_LOG=" + idLog,
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("service identity group isolation inspection failed: %v\n%s", err, output)
	}

	getentCalls, err := os.ReadFile(getentLog)
	if err != nil {
		t.Fatalf("read getent call log: %v", err)
	}
	for _, expected := range []string{
		"passwd euryphos\n",
		"group euryphos\n",
		"passwd nats\n",
		"group nats\n",
	} {
		if got := strings.Count(string(getentCalls), expected); got != 1 {
			t.Fatalf("getent lookup %q ran %d times, want exactly once; log=%s", strings.TrimSpace(expected), got, getentCalls)
		}
	}
	idCalls, err := os.ReadFile(idLog)
	if err != nil {
		t.Fatalf("read id call log: %v", err)
	}
	for _, expected := range []string{"-gn euryphos\n", "-gn nats\n", "-nG euryphos\n", "-nG nats\n"} {
		if !strings.Contains(string(idCalls), expected) {
			t.Fatalf("group isolation verification %q was skipped; id log=%s", strings.TrimSpace(expected), idCalls)
		}
	}
}

func TestInitialInstallArtifactInspectionBlocksAnActiveInstallerProcess(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}
	if _, err := os.Stat("/proc/self/cmdline"); err != nil {
		t.Skip("procfs is unavailable")
	}

	const startMarker = "# BEGIN active Setup bootstrap process guard"
	const endMarker = "# END active Setup bootstrap process guard"
	start := strings.Index(initialInstallArtifactsScript, startMarker)
	end := strings.Index(initialInstallArtifactsScript, endMarker)
	if start < 0 || end <= start {
		t.Fatal("artifact scanner does not contain the active-installer process guard")
	}
	guard := initialInstallArtifactsScript[start : end+len(endMarker)]

	installerPath := filepath.Join("/tmp", "euryphos-setup-test-"+strconv.Itoa(os.Getpid())+".sh")
	if err := os.WriteFile(installerPath, []byte("#!/usr/bin/env bash\nsleep 30\n"), 0700); err != nil {
		t.Fatalf("write active installer fixture: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(installerPath) })
	installer := exec.Command(bash, installerPath, "install")
	if err := installer.Start(); err != nil {
		t.Fatalf("start active installer fixture: %v", err)
	}
	t.Cleanup(func() {
		_ = installer.Process.Kill()
		_ = installer.Wait()
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cmdline, readErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(installer.Process.Pid), "cmdline"))
		if readErr == nil && strings.Contains(string(cmdline), installerPath) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cmdline, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(installer.Process.Pid), "cmdline"))
	if err != nil || !strings.Contains(string(cmdline), installerPath) {
		t.Fatal("active installer process did not become visible through procfs")
	}

	check := exec.Command(bash, "-c", guard)
	output, err := check.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "a Setup bootstrap script process is still active") {
		t.Fatalf("artifact scanner did not fail closed for a running installer: err=%v output=%s", err, output)
	}
}

func TestInitialInstallArtifactInspectionScriptHasValidBashSyntax(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}
	command := exec.Command(bash, "-n")
	command.Stdin = strings.NewReader(initialInstallArtifactsScript)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("first-install artifact inspection script has invalid Bash syntax: %v\n%s", err, output)
	}
}

func TestInitialInstallRecoveryArtifactResponseRejectsUnknownAndDuplicateMarkers(t *testing.T) {
	for _, value := range []string{
		"unknown_artifact",
		"config_root,config_root",
		"config_root,",
		" config_root",
	} {
		if _, err := parseInitialInstallArtifactInspectionOutput(initialInstallArtifactsMarker + value); err == nil {
			t.Errorf("invalid artifact response %q was accepted", value)
		}
	}
}

func TestInitialInstallRecoveryBlocksSameVerifiedHostKeyAcrossAliases(t *testing.T) {
	operation := setupOperation{
		Kind: "initial_install",
		ID: "0123456789abcdef0123456789abcdef",
		Status: setupOperationInterrupted,
		RequiresInspection: true,
		Target: setupOperationTarget{Host: "old-name.example.test", Port: 22, Fingerprint: recoveryHostFingerprint},
	}
	if !hasUnresolvedInitialInstallInspection([]setupOperation{operation}, targetState{
		Host: "192.0.2.10", Port: 22, Fingerprint: recoveryHostFingerprint,
	}) {
		t.Fatal("a verified SSH host-key alias must remain blocked until the interrupted operation is inspected")
	}
	if hasUnresolvedInitialInstallInspection([]setupOperation{operation}, targetState{
		Host: "192.0.2.20", Port: 22, Fingerprint: "SHA256:different-host",
	}) {
		t.Fatal("an unrelated target must not be blocked by another host's interrupted operation")
	}
}



func TestInitialInstallRecoveryDirectoryAndReleaseChecksRejectUnsafeTargets(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable; CI validates the remote inspection script on Linux")
	}
	start := strings.Index(initialInstallArtifactsScript, "validate_initial_install_directory() {")
	end := strings.Index(initialInstallArtifactsScript, "\nfor protected_dir in /etc/euryphos/nats")
	if start < 0 || end <= start {
		t.Fatal("first-install scanner no longer contains the protected parent/release validation block")
	}
	validator := initialInstallArtifactsScript[start:end]
	root := t.TempDir()
	paths := []string{
		"/opt/euryphos/components/nats",
		"/opt/euryphos/components",
		"/opt/euryphos/releases",
		"/opt/euryphos/current",
		"/opt/euryphos",
		"/etc/euryphos/euryphos.env",
		"/etc/euryphos",
		"/var/lib/euryphos/deployment",
		"/var/lib/euryphos/backups",
		"/var/lib/euryphos",
	}
	for i, path := range paths {
		validator = strings.ReplaceAll(validator, path, "__EURYPHOS_FIXTURE_PATH_"+strconv.Itoa(i)+"__")
	}
	for i, path := range paths {
		placeholder := "__EURYPHOS_FIXTURE_PATH_" + strconv.Itoa(i) + "__"
		validator = strings.ReplaceAll(validator, placeholder, filepath.Join(root, strings.TrimPrefix(path, "/")))
	}

	binDir := filepath.Join(root, "test-bin")
	if err := os.Mkdir(binDir, 0700); err != nil {
		t.Fatalf("create isolated command directory: %v", err)
	}
	statStub := "#!/bin/sh\n" +
		"[ \"$1\" = \"-c\" ] && [ \"$2\" = \"%U:%G:%a\" ] && [ \"$3\" = \"--\" ] || exit 90\n" +
		"path=\"$4\"\n" +
		"case \"$path\" in\n" +
		"  */var/lib/euryphos|*/var/lib/euryphos/deployment|*/var/lib/euryphos/backups) value=\"euryphos:euryphos:700\" ;;\n" +
		"  */etc/euryphos/euryphos.env) value=\"root:root:600\" ;;\n" +
		"  */euryphos-server|*/euryphos-pki) value=\"root:root:755\" ;;\n" +
		"  */VERSION) value=\"root:root:600\" ;;\n" +
		"  *) value=\"root:root:755\" ;;\n" +
		"esac\n" +
		"if [ \"$EURYPHOS_TEST_BAD_PATH\" = \"$path\" ]; then value=\"bad:bad:777\"; fi\n" +
		"printf '%s\n' \"$value\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "stat"), []byte(statStub), 0700); err != nil {
		t.Fatalf("write isolated stat stub: %v", err)
	}

	fixtureRoot := filepath.Join(root, "opt", "euryphos")
	release := filepath.Join(fixtureRoot, "releases", "main-abcdef012345")
	directories := []string{
		filepath.Join(fixtureRoot, "releases"),
		filepath.Join(fixtureRoot, "components", "nats"),
		filepath.Join(root, "etc", "euryphos"),
		filepath.Join(root, "var", "lib", "euryphos", "deployment"),
		filepath.Join(root, "var", "lib", "euryphos", "backups"),
		release,
	}
	for _, dir := range directories {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("create fixture directory %s: %v", dir, err)
		}
	}
	for _, file := range []string{"euryphos-server", "euryphos-pki"} {
		if err := os.WriteFile(filepath.Join(release, file), []byte("fixture executable\n"), 0755); err != nil {
			t.Fatalf("write fixture executable %s: %v", file, err)
		}
	}
	if err := os.WriteFile(filepath.Join(release, "VERSION"), []byte("main-abcdef012345\n"), 0600); err != nil {
		t.Fatalf("write fixture version: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc", "euryphos", "euryphos.env"), []byte("fixture=true\n"), 0600); err != nil {
		t.Fatalf("write fixture environment file: %v", err)
	}
	current := filepath.Join(fixtureRoot, "current")
	if err := os.Symlink(release, current); err != nil {
		t.Fatalf("create active release symlink: %v", err)
	}

	run := func(name, badPath, wantErr string) {
		t.Helper()
		if name == "active release outside protected root" {
			outside := filepath.Join(fixtureRoot, "untrusted-release")
			if err := os.Mkdir(outside, 0755); err != nil {
				t.Fatalf("create out-of-tree release: %v", err)
			}
			if err := os.Remove(current); err != nil {
				t.Fatalf("remove valid active release link: %v", err)
			}
			if err := os.Symlink(outside, current); err != nil {
				t.Fatalf("create out-of-tree active release link: %v", err)
			}
		}
		if name == "symlinked config parent" {
			realConfig := filepath.Join(root, "etc", "euryphos-real")
			if err := os.Rename(filepath.Join(root, "etc", "euryphos"), realConfig); err != nil {
				t.Fatalf("move fixture config directory: %v", err)
			}
			if err := os.Symlink(realConfig, filepath.Join(root, "etc", "euryphos")); err != nil {
				t.Fatalf("create symlinked config parent: %v", err)
			}
		}
		cmd := exec.Command(bash, "-c", validator)
		cmd.Env = append(os.Environ(),
			"PATH="+binDir+string(os.PathListSeparator)+"/usr/bin:/bin",
			"EURYPHOS_TEST_BAD_PATH="+badPath,
		)
		output, err := cmd.CombinedOutput()
		if wantErr == "" {
			if err != nil {
				t.Fatalf("%s: secure directory/release checks failed: %v\n%s", name, err, output)
			}
			return
		}
		if err == nil || !strings.Contains(strings.ToLower(string(output)), strings.ToLower(wantErr)) {
			t.Fatalf("%s: unsafe directory/release state was not rejected as expected; err=%v output=%s", name, err, output)
		}
	}

	run("valid installed paths", "", "")
	run("wrong protected directory mode", filepath.Join(root, "var", "lib", "euryphos", "deployment"), "unexpected ownership or permissions")
	run("active release outside protected root", "", "outside the protected releases directory")
	run("symlinked config parent", "", "symlink")
}

func TestInitialInstallArtifactInspectionCommandIsReadOnlyAndPinned(t *testing.T) {
	command := initialInstallArtifactsCommand(true)
	for _, required := range []string{
		"sudo -n bash -s",
		"/opt/euryphos",
		"/opt/euryphos/releases",
		"/opt/euryphos/components",
		"/opt/euryphos/components/nats",
		"/opt/euryphos/current",
		"/etc/euryphos",
		"/etc/euryphos/euryphos.env",
		"/var/lib/euryphos",
		"/var/lib/euryphos/deployment",
		"/var/lib/euryphos/backups",
		"root:root:755",
		"euryphos:euryphos:700",
		"root:root:600",
		"readlink -f -- \"$current_link\"",
		"dirname -- \"$active_release\"",
		"active Euryphos release resolves outside the protected releases directory",
		"active Euryphos release is not a direct child of the protected releases directory",
		"/var/lib/nats",
		"euryphos.service",
		"euryphos-nats.service",
		"add_identity passwd euryphos euryphos_user",
		"add_identity group euryphos euryphos_group",
		"add_identity passwd nats nats_user",
		"add_identity group nats nats_group",
		"ARCHIVE_SHA256",
		"UPSTREAM_URL",
		"expected_archive_sha=32e18c1e78d7ef4f86e483070eef3abb2647c3d4d67e29668077c7ad81da0797",
		"expected_upstream_url",
		"UPSTREAM_URL",
		"expected_architecture=linux-amd64",
		"expected_architecture=linux-arm64",
		"4a2088b3ec7103bf79d6484f55e80ab5d10204811d9ae6f7a33e8544d98dd45d",
		"nats-server-v2.15.3-$expected_architecture.tar.gz",
		`! -L "$nats_version_dir/UPSTREAM_URL"`,
		`! -L "$nats_version_dir/VERSION"`,
		`! -L "$nats_version_dir/ARCHIVE_SHA256"`,
		`! -L "$nats_version_dir/LICENSE"`,
		"euryphos_primary_group",
		"nats_primary_group",
		"euryphos_groups",
		"nats_groups",
		"/etc/euryphos/nats",
		"root:nats:750",
		"root:root:755",
		"root:root:644",
		"nats:nats:700",
		"/etc/systemd/system/euryphos.service",
		"/etc/systemd/system/euryphos-nats.service",
		"root:root:644",
		"v2.15.3",
	} {
		if !strings.Contains(command, required) {
			t.Errorf("artifact inspection command is missing %q", required)
		}
	}
	for _, forbidden := range []string{
		"systemctl stop", "systemctl start", "systemctl restart", "rm -rf", "userdel", "groupdel",
		"chmod ", "chown ", "install ", "apt-get", "dnf ",
	} {
		if strings.Contains(command, forbidden) {
			t.Errorf("artifact inspection command contains a mutation: %q", forbidden)
		}
	}
}

func TestParseInitialInstallArtifactInspectionOutputStrictProtocol(t *testing.T) {
	validCases := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "clean target", raw: initialInstallArtifactsMarker + "none\n", want: []string{}},
		{name: "partial footprint", raw: initialInstallArtifactsMarker + "install_root,nats_data\n", want: []string{"install_root", "nats_data"}},
	}
	for _, test := range validCases {
		t.Run("valid/"+test.name, func(t *testing.T) {
			got, err := parseInitialInstallArtifactInspectionOutput(test.raw)
			if err != nil {
				t.Fatalf("valid protocol response rejected: %v", err)
			}
			if strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Fatalf("parsed artifacts = %v, want %v", got, test.want)
			}
		})
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{name: "missing final newline", raw: initialInstallArtifactsMarker + "none"},
		{name: "extra trailing newline", raw: initialInstallArtifactsMarker + "none\n\n"},
		{name: "leading blank line", raw: "\n" + initialInstallArtifactsMarker + "none\n"},
		{name: "leading diagnostic", raw: "warning: remote shell banner\n" + initialInstallArtifactsMarker + "none\n"},
		{name: "trailing diagnostic", raw: initialInstallArtifactsMarker + "none\nwarning: trailing output\n"},
		{name: "wrong marker", raw: "__UNEXPECTED_MARKER__=none\n"},
		{name: "duplicate result", raw: initialInstallArtifactsMarker + "none\n" + initialInstallArtifactsMarker + "none\n"},
		{name: "empty value", raw: initialInstallArtifactsMarker + "\n"},
		{name: "whitespace-padded value", raw: initialInstallArtifactsMarker + " none \n"},
		{name: "CRLF record", raw: initialInstallArtifactsMarker + "none\r\n"},
		{name: "unknown artifact", raw: initialInstallArtifactsMarker + "unknown_path\n"},
		{name: "duplicate artifact", raw: initialInstallArtifactsMarker + "nats_data,nats_data\n"},
		{name: "empty artifact element", raw: initialInstallArtifactsMarker + "nats_data,\n"},
		{name: "oversized value", raw: initialInstallArtifactsMarker + strings.Repeat("x", 2049) + "\n"},
	}
	for _, test := range invalidCases {
		t.Run("invalid/"+test.name, func(t *testing.T) {
			if got, err := parseInitialInstallArtifactInspectionOutput(test.raw); err == nil {
				t.Fatalf("malformed protocol response accepted: parsed=%v", got)
			}
		})
	}
}
