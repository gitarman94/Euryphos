package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/crypto/ssh"
)

const firstInstallPreflightResponse = `__EURYPHOS_CPU_COUNT__=4
__EURYPHOS_MEMORY_BYTES__=4294967296
__EURYPHOS_MEMORY_SOURCE__=fixture cgroup memory limit
__EURYPHOS_DISK_TOTAL_BYTES__=10737418240
__EURYPHOS_DISK_FREE_BYTES__=5368709120
__EURYPHOS_HTTPS_PORT__=443
__EURYPHOS_HTTPS_PORT_STATE__=free
__EURYPHOS_GITHUB_ACCESS__=https_verified
__EURYPHOS_PACKAGE_MANAGER__=apt
__EURYPHOS_PACKAGE_MIRRORS__=verified
__EURYPHOS_PACKAGE_DETAIL__=fixture APT repositories verified
`

type firstInstallSSHFixture struct {
	mu                  sync.Mutex
	commands            []string
	installer            []byte
	installerExit        uint32
	natsConfigReceipt    string
	natsCommandError     string
	natsCommandExit      uint32
	natsReceipt          string
	masterReceipt        string
	natsRecoveryReceipt  string
	masterRecoveryReceipt string
	inspectionReceipt    string
	initialInstallArtifacts string
	initialInstallArtifactsError string
	initialInstallArtifactsExit uint32
	manifestOutput []byte
	liveInspectionResponse string
	adminRequests        int
	dropInstallerSession bool
	dropInstallerTransport bool
	corruptInstallerTransfer bool
	installerTransferStarted chan struct{}
	installerTransferRelease chan struct{}
}

func (f *firstInstallSSHFixture) execute(command string, input []byte) ([]byte, []byte, uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commands = append(f.commands, command)

	switch {
	case strings.Contains(command, "EURYPHOS_SETUP_PREFLIGHT"):
		return []byte(firstInstallPreflightResponse), nil, 0
	case strings.Contains(command, "EURYPHOS_MANAGEMENT_BIND_PREFLIGHT"):
		return []byte("management-bind-ready\n"), nil, 0
	case strings.Contains(command, "cat > /tmp/euryphos-setup-"):
		f.installer = append([]byte(nil), input...)
		if f.corruptInstallerTransfer && len(f.installer) > 0 {
			f.installer[0] ^= 0xff
		}
		return nil, nil, 0
	case strings.Contains(command, "bash /tmp/euryphos-setup-"):
		if f.installerExit != 0 {
			return nil, []byte("simulated target source-build failure"), f.installerExit
		}
		remoteHash := sha256.Sum256(f.installer)
		remoteHashText := hex.EncodeToString(remoteHash[:])
		if !strings.Contains(command, "sha256sum --check --status") ||
			!strings.Contains(command, "printf '%s  %s\\n' '"+remoteHashText+"'") {
			return nil, []byte("remote installer SHA-256 verification failed"), 74
		}
		return nil, nil, 0
	case strings.Contains(command, "EURYPHOS_INITIAL_INSTALL_INSPECTION"):
		if f.initialInstallArtifactsExit != 0 {
			return nil, []byte(f.initialInstallArtifactsError), f.initialInstallArtifactsExit
		}
		artifacts := f.initialInstallArtifacts
		if artifacts == "" { artifacts = "none" }
		return []byte(initialInstallArtifactsMarker + artifacts + "\n"), nil, 0
	case strings.Contains(command, "EURYPHOS_LIVE_INSPECTION"):
		return []byte(f.liveInspectionResponse), nil, 0
	case strings.Contains(command, "/api/health"):
		return []byte(`{"status":"ok"}`), nil, 0
	case strings.Contains(command, "__EURYPHOS_MANIFEST_META__"):
		if f.manifestOutput != nil {
			return append([]byte(nil), f.manifestOutput...), nil, 0
		}
		return []byte(setupManifestResponse(
			validSetupManifestJSON, "euryphos", "600", fmt.Sprint(len(validSetupManifestJSON)),
		)), nil, 0
	case strings.Contains(command, setupPKICommandPath+" configure-nats"):
		if f.natsCommandExit != 0 {
			return nil, []byte(f.natsCommandError), f.natsCommandExit
		}
		return []byte(f.natsConfigReceipt), nil, 0
	case strings.Contains(command, setupPKICommandPath+" recover-nats-activation"):
		return []byte(f.natsRecoveryReceipt), nil, 0
	case strings.Contains(command, setupPKICommandPath+" recover-master-nats"):
		return []byte(f.masterRecoveryReceipt), nil, 0
	case strings.Contains(command, setupPKICommandPath+" activate-nats"):
		return []byte(f.natsReceipt), nil, 0
	case strings.Contains(command, setupPKICommandPath+" activate-master-nats"):
		return []byte(f.masterReceipt), nil, 0
	case strings.Contains(command, setupPKICommandPath+" inspect-master-nats"):
		return []byte(f.inspectionReceipt), nil, 0
	case strings.Contains(command, "/api/v1/auth/setup"):
		f.adminRequests++
		return []byte("{\"status\":\"account_created\"}\n__EURYPHOS_HTTPS_STATUS__:200"), nil, 0
	default:
		return nil, []byte("unexpected fixture SSH command: "+command), 127
	}
}

func (f *firstInstallSSHFixture) setNATSConfigReceipt(value string) {
	f.mu.Lock()
	f.natsConfigReceipt = value
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) setNATSCommandFailure(message string, exit uint32) {
	f.mu.Lock()
	f.natsCommandError = message
	f.natsCommandExit = exit
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) setNATSReceipt(value string) {
	f.mu.Lock()
	f.natsReceipt = value
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) setMasterReceipt(value string) {
	f.mu.Lock()
	f.masterReceipt = value
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) setInspectionReceipt(value string) {
	f.mu.Lock()
	f.inspectionReceipt = value
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) setRecoveryReceipts(nats, master string) {
	f.mu.Lock()
	f.natsRecoveryReceipt = nats
	f.masterRecoveryReceipt = master
	f.mu.Unlock()
}

func (f *firstInstallSSHFixture) shouldDropInstallerSession() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dropInstallerSession
}

func (f *firstInstallSSHFixture) shouldDropInstallerTransport() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dropInstallerTransport
}

func (f *firstInstallSSHFixture) waitForInstallerTransferRelease() {
	f.mu.Lock()
	started := f.installerTransferStarted
	release := f.installerTransferRelease
	f.mu.Unlock()
	if started != nil {
		close(started)
	}
	if release != nil {
		<-release
	}
}

func (f *firstInstallSSHFixture) uploadedInstaller() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.installer...)
}

func (f *firstInstallSSHFixture) adminRequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.adminRequests
}

func startFirstInstallSSHFixture(t *testing.T, fixture *firstInstallSSHFixture) *ssh.Client {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Setup SSH fixture: %v", err)
	}
	hostSigner := generateCompositeSSHSigner(t)
	serverConfig := &ssh.ServerConfig{
		Config:      ssh.Config{KeyExchanges: []string{ssh.KeyExchangeMLKEM768X25519}},
		NoClientAuth: true,
	}
	serverConfig.AddHostKey(hostSigner)

	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		serverConnection, channels, requests, handshakeErr := ssh.NewServerConn(connection, serverConfig)
		if handshakeErr != nil {
			_ = connection.Close()
			return
		}
		defer serverConnection.Close()
		go ssh.DiscardRequests(requests)
		for channelRequest := range channels {
			if channelRequest.ChannelType() != "session" {
				_ = channelRequest.Reject(ssh.UnknownChannelType, "only SSH sessions are accepted")
				continue
			}
			channel, channelRequests, channelErr := channelRequest.Accept()
			if channelErr != nil {
				continue
			}
			go serveFirstInstallSSHSession(channel, channelRequests, fixture, serverConnection)
		}
	}()

	client, _, err := dialSSH(listener.Addr().String(), &ssh.ClientConfig{
		User: "root",
		Auth: []ssh.AuthMethod{ssh.Password("fixture-only")},
		HostKeyCallback: ssh.FixedHostKey(hostSigner.PublicKey()),
		Timeout: 5 * time.Second,
	})
	if err != nil {
		_ = listener.Close()
		t.Fatalf("connect Setup to hybrid SSH fixture: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	t.Cleanup(func() { _ = listener.Close() })
	return client
}

func serveFirstInstallSSHSession(channel ssh.Channel, requests <-chan *ssh.Request, fixture *firstInstallSSHFixture, serverConnection *ssh.ServerConn) {
	for request := range requests {
		if request.Type != "exec" {
			_ = request.Reply(false, nil)
			continue
		}
		var payload struct {
			Command string
		}
		if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
			_ = request.Reply(false, nil)
			_ = channel.Close()
			return
		}
		_ = request.Reply(true, nil)
		if strings.Contains(payload.Command, "bash /tmp/euryphos-setup-") && fixture.shouldDropInstallerSession() {
			_ = channel.Close()
			if fixture.shouldDropInstallerTransport() {
				_ = serverConnection.Close()
			}
			return
		}
		go func(command string) {
			var input []byte
			needsInput := strings.Contains(command, "cat > /tmp/euryphos-setup-") ||
				strings.Contains(command, setupPKICommandPath+" ") ||
				strings.Contains(command, "--data-binary @-")
			if needsInput {
				input, _ = io.ReadAll(channel)
			}
			if strings.Contains(command, "cat > /tmp/euryphos-setup-") {
				fixture.waitForInstallerTransferRelease()
			}
			stdout, stderr, exitStatus := fixture.execute(command, input)
			if len(stdout) > 0 {
				_, _ = channel.Write(stdout)
			}
			if len(stderr) > 0 {
				_, _ = channel.Stderr().Write(stderr)
			}
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct {
				Status uint32
			}{Status: exitStatus}))
			_ = channel.Close()
		}(payload.Command)
		return
	}
}

func newFirstInstallAcceptanceApp(t *testing.T, fixture *firstInstallSSHFixture) (*setupApp, *targetConnection, *setupPlan) {
	t.Helper()
	client := startFirstInstallSSHFixture(t, fixture)
	target := &targetConnection{
		client: client,
		state: targetState{
			Host: "127.0.0.1", Port: 22, Username: "root",
			Fingerprint: "SHA256:fixture-pinned-host-key",
			OS: "Debian", Distribution: "debian", Version: "13",
			PackageManager: "apt", Architecture: "amd64",
			CanRoot: true, Connected: true,
			GitHubAccess: "https_verified", PackageMirrors: "verified",
			HTTPSPort: 443, HTTPSPortAvailable: true,
		},
	}
	journal, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open temporary Setup journal: %v", err)
	}

	installer := []byte("#!/usr/bin/env bash\n# fixture installer bytes; never executed on the workstation\n")
	installerHash := sha256SumHex(installer)
	sourceSHA := strings.Repeat("b", 40)
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: time.Now().UTC(),
		ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
		Profile: "basic",
		SourceCommit: sourceSHA,
		InstallerSHA256: installerHash,
		ManagementHTTPSListen: "192.0.2.10:443",
		Target: target.state,
		Actions: initialInstallPlanActions(
			"Verify fixture APT repositories", "Install fixture build prerequisites",
			sourceSHA, "amd64", "192.0.2.10:443",
		),
		targetRef: target,
		installer: installer,
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatalf("calculate fixture plan digest: %v", err)
	}
	if err := journal.upsert(newSetupOperationFromPlan(plan)); err != nil {
		t.Fatalf("seed fixture operation journal: %v", err)
	}
	app := &setupApp{
		token: "local-test-token", target: target, plan: plan,
		journal: journal, logs: []string{},
	}
	t.Cleanup(app.close)
	return app, target, plan
}

func sha256SumHex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func submitFirstInstallPlan(t *testing.T, app *setupApp, plan *setupPlan) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"plan_id": plan.ID, "digest": plan.Digest})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/install", bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:34567"
	request.Header.Set("X-Euryphos-Setup-Token", app.token)
	recorder := httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.install)).ServeHTTP(recorder, request)
	return recorder
}

func waitForFirstInstallStop(t *testing.T, app *setupApp) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		app.mu.Lock()
		installing := app.installing
		app.mu.Unlock()
		if !installing {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("Setup first-install operation did not stop within the test deadline")
}

func invokeFirstInstallHandler(app *setupApp, path string, handler http.HandlerFunc, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	request.RemoteAddr = "127.0.0.1:34567"
	request.Header.Set("X-Euryphos-Setup-Token", app.token)
	recorder := httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(handler)).ServeHTTP(recorder, request)
	return recorder
}

func newFirstInstallAcceptanceAppWithoutPlan(t *testing.T, fixture *firstInstallSSHFixture) (*setupApp, *targetConnection) {
	t.Helper()
	app, target, _ := newFirstInstallAcceptanceApp(t, fixture)
	journal, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open empty Setup journal: %v", err)
	}
	app.journal = journal
	app.plan = nil
	return app, target
}

func TestCreatePlanRejectsPartialEuryphosFootprintAndRecordsInspectableOperation(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "nats_data"}
	app, target := newFirstInstallAcceptanceAppWithoutPlan(t, fixture)
	body := []byte(`{"profile":"basic","management_https_listen":"192.0.2.10:443"}`)
	response := invokeFirstInstallHandler(app, "/api/plan", app.createPlan, body)
	if response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "existing_or_partial") ||
		!strings.Contains(response.Body.String(), "nats_data") {
		t.Fatalf("partial NATS footprint was not blocked during planning: HTTP %d %s", response.Code, response.Body.String())
	}
	if app.plan != nil {
		t.Fatal("Setup must not create a clean-install plan for a target with partial Euryphos artifacts")
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatalf("decode partial-target response: %v", err)
	}
	operationID, ok := responseBody["operation_id"].(string)
	if !ok || operationID == "" {
		t.Fatalf("partial-target response did not return a durable inspection operation ID: %v", responseBody)
	}
	var operation setupOperation
	found := false
	for _, candidate := range app.journal.list() {
		if candidate.ID == operationID {
			operation, found = candidate, true
			break
		}
	}
	if !found || operation.Kind != "initial_install_inspection" ||
		operation.Status != setupOperationNeedsInspection || !operation.RequiresInspection ||
		operation.PlanDigest != "" || operation.SourceCommit != "" || operation.InstallerSHA256 != "" ||
		operation.Target.Host != target.state.Host || operation.Target.Port != target.state.Port ||
		operation.Target.Username != target.state.Username ||
		operation.Target.Fingerprint != target.state.Fingerprint {
		t.Fatalf("partial-target inspection record has invalid kind, state, fake plan metadata or target binding: %+v", operation)
	}
	if !hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("the partial target must remain blocked until read-only inspection completes")
	}

	status, inspection := inspectRecoveredFirstInstall(t, app, operationID)
	if status != http.StatusConflict || inspection["disposition"] != "partial" {
		t.Fatalf("existing partial target inspection status=%d response=%v", status, inspection)
	}
	fixture.mu.Lock()
	fixture.initialInstallArtifacts = "none"
	fixture.mu.Unlock()
	status, inspection = inspectRecoveredFirstInstall(t, app, operationID)
	if status != http.StatusOK || inspection["disposition"] != "clean" {
		t.Fatalf("read-only clean inspection after remediation status=%d response=%v", status, inspection)
	}
	for _, candidate := range app.journal.list() {
		if candidate.ID == operationID {
			if candidate.Status != setupOperationInspectedClean || candidate.RequiresInspection {
				t.Fatalf("inspection-only record did not persist clean disposition: %+v", candidate)
			}
			break
		}
	}
	if hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("verified clean inspection should release the target for a new reviewed plan")
	}
	fixture.mu.Lock()
	commands := append([]string(nil), fixture.commands...)
	fixture.mu.Unlock()
	if len(commands) != 3 {
		t.Fatalf("expected planning and two read-only inspections, got commands: %v", commands)
	}
	for _, command := range commands {
		if !strings.Contains(command, "EURYPHOS_INITIAL_INSTALL_INSPECTION") {
			t.Fatalf("unexpected non-inspection command executed before a clean plan: %s", command)
		}
	}
}

func TestCreatePlanQuarantinesSupersededPlanWhenTargetBecomesDirty(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "nats_data"}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	body := []byte(`{"profile":"basic","management_https_listen":"192.0.2.10:443"}`)
	response := invokeFirstInstallHandler(app, "/api/plan", app.createPlan, body)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "existing_or_partial") {
		t.Fatalf("dirty target with a previously reviewed plan returned HTTP %d: %s", response.Code, response.Body.String())
	}
	if app.plan != nil {
		t.Fatal("superseded plan must be consumed when its target is no longer clean")
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].ID != plan.ID ||
		operations[0].Kind != "initial_install" ||
		operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("superseded plan was not durably quarantined without creating a duplicate inspection record: %+v", operations)
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatal(err)
	}
	if responseBody["operation_id"] != plan.ID {
		t.Fatalf("response does not identify the quarantined reviewed plan: %v", responseBody)
	}
	status, inspection := inspectRecoveredFirstInstall(t, app, plan.ID)
	if status != http.StatusConflict || inspection["disposition"] != "partial" {
		t.Fatalf("partial target inspection status=%d response=%v", status, inspection)
	}
	fixture.mu.Lock()
	fixture.initialInstallArtifacts = "none"
	fixture.mu.Unlock()
	status, inspection = inspectRecoveredFirstInstall(t, app, plan.ID)
	if status != http.StatusOK || inspection["disposition"] != "clean" {
		t.Fatalf("clean target inspection status=%d response=%v", status, inspection)
	}
	if hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatal("clean inspection should clear the previous-plan quarantine")
	}
}

func TestCreatePlanRecordsInspectionOperationWhenArtifactScanCannotBeVerified(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "unknown_marker"}
	app, target := newFirstInstallAcceptanceAppWithoutPlan(t, fixture)
	body := []byte(`{"profile":"basic","management_https_listen":"192.0.2.10:443"}`)
	response := invokeFirstInstallHandler(app, "/api/plan", app.createPlan, body)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("malformed artifact inventory returned HTTP %d, want bad gateway: %s", response.Code, response.Body.String())
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatal(err)
	}
	operationID, ok := responseBody["operation_id"].(string)
	if !ok || !hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatalf("unverified inventory did not create a blocking inspection operation: %v", responseBody)
	}
	fixture.mu.Lock()
	fixture.initialInstallArtifacts = "none"
	fixture.mu.Unlock()
	status, inspection := inspectRecoveredFirstInstall(t, app, operationID)
	if status != http.StatusOK || inspection["disposition"] != "clean" {
		t.Fatalf("read-only inspection after unverifiable scan status=%d response=%v", status, inspection)
	}
}

func TestCreatePlanRecordsInspectionOperationWhenNSSIdentityLookupFails(t *testing.T) {
	fixture := &firstInstallSSHFixture{
		initialInstallArtifactsError: "could not inspect the passwd identity database for euryphos (getent status 1)",
		initialInstallArtifactsExit: 50,
	}
	app, target := newFirstInstallAcceptanceAppWithoutPlan(t, fixture)
	body := []byte(`{"profile":"basic","management_https_listen":"192.0.2.10:443"}`)
	response := invokeFirstInstallHandler(app, "/api/plan", app.createPlan, body)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("NSS identity lookup failure returned HTTP %d, want bad gateway: %s", response.Code, response.Body.String())
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatal(err)
	}
	operationID, ok := responseBody["operation_id"].(string)
	if !ok || operationID == "" || !hasUnresolvedInitialInstallInspection(app.journal.list(), target.state) {
		t.Fatalf("NSS lookup failure did not create a blocking inspection operation: %v", responseBody)
	}
	if app.plan != nil {
		t.Fatal("Setup created a clean-install plan when NSS identity state could not be verified")
	}
	if uploaded := fixture.uploadedInstaller(); len(uploaded) != 0 {
		t.Fatal("Setup transferred installer content after NSS identity inspection failed")
	}
}

func TestInstallRechecksAndQuarantinesTargetCleanlinessBeforeExecution(t *testing.T) {
	fixture := &firstInstallSSHFixture{}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	// Simulate an artifact appearing after the plan was reviewed.
	fixture.initialInstallArtifacts = "nats_data"
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusConflict ||
		!strings.Contains(response.Body.String(), "existing_or_partial") {
		t.Fatalf("install did not reject a target that became dirty after plan review: HTTP %d %s", response.Code, response.Body.String())
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatal(err)
	}
	if responseBody["operation_id"] != plan.ID || responseBody["inspection_required"] != true {
		t.Fatalf("blocked install response did not identify its consumed plan for immediate inspection: %v", responseBody)
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("dirty-target recheck did not persist inspection quarantine: %+v", operations)
	}
	if app.plan != nil {
		t.Fatal("a plan whose target cleanliness changed must be consumed")
	}
	if !hasUnresolvedInitialInstallInspection(operations, target.state) {
		t.Fatal("the dirty target must remain blocked from creating another plan before read-only inspection")
	}
	if uploaded := fixture.uploadedInstaller(); len(uploaded) != 0 {
		t.Fatal("the installer must not be transferred after the pre-execution cleanliness check fails")
	}
}

func TestInstallFailsClosedAndQuarantinesWhenTargetCleanlinessCannotBeVerified(t *testing.T) {
	fixture := &firstInstallSSHFixture{initialInstallArtifacts: "unknown_marker"}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("malformed artifact-scan result returned HTTP %d, want bad gateway: %s", response.Code, response.Body.String())
	}
	var responseBody map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &responseBody); err != nil {
		t.Fatal(err)
	}
	if responseBody["operation_id"] != plan.ID || responseBody["inspection_required"] != true {
		t.Fatalf("unverifiable scan response did not identify the quarantined plan for immediate inspection: %v", responseBody)
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("unverifiable target did not persist inspection quarantine: %+v", operations)
	}
	if app.plan != nil || !hasUnresolvedInitialInstallInspection(operations, target.state) {
		t.Fatal("unverifiable target must consume its plan and remain inspection-blocked")
	}
	if uploaded := fixture.uploadedInstaller(); len(uploaded) != 0 {
		t.Fatal("the installer must not be transferred when target cleanliness cannot be verified")
	}
}

func TestFirstInstallAcceptanceUnlocksPKIAndRequiresNATSReadinessBeforeAdmin(t *testing.T) {
	const serverFingerprint = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const clientFingerprint = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	fixture := &firstInstallSSHFixture{}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	installResponse := submitFirstInstallPlan(t, app, plan)
	if installResponse.Code != http.StatusAccepted {
		t.Fatalf("install response = %d: %s", installResponse.Code, installResponse.Body.String())
	}
	waitForFirstInstallStop(t, app)

	app.mu.Lock()
	installed := app.installed
	targetIsExisting := target.state.ExistingInstallation
	identity := app.deploymentIdentity
	app.mu.Unlock()
	if !installed || !targetIsExisting {
		t.Fatalf("verified fresh install state = installed:%t existing:%t; both must be true before PKI setup", installed, targetIsExisting)
	}
	if identity == nil || identity.DeploymentID != "deployment-1" || identity.MasterNodeID != "node-1" {
		t.Fatalf("Setup did not publish the verified manifest identity: %+v", identity)
	}
	if uploaded := fixture.uploadedInstaller(); !bytes.Equal(uploaded, plan.installer) {
		t.Fatal("Setup did not transfer the exact installer bytes bound to the reviewed plan")
	}
	fixture.mu.Lock()
	commands := append([]string(nil), fixture.commands...)
	fixture.mu.Unlock()
	verifiedRemoteHash := false
	for _, command := range commands {
		if strings.Contains(command, "bash /tmp/euryphos-setup-") &&
			strings.Contains(command, "sha256sum --check --status") &&
			strings.Contains(command, plan.InstallerSHA256) {
			verifiedRemoteHash = true
			break
		}
	}
	if !verifiedRemoteHash {
		t.Fatal("Setup did not verify the staged installer SHA-256 on the target before execution")
	}
	if _, _, err := app.setupPKITarget(); err != nil {
		t.Fatalf("freshly installed and manifest-verified target was not enabled for PKI/NATS operations: %v", err)
	}

	fixture.setRecoveryReceipts(
		`{"Recovered":true,"Service":"euryphos-nats.service","State":"disabled_stopped"}`,
			`{"recovered":true,"service":"euryphos.service","state":"restored_previous_environment"}`,
	)
	response := invokeFirstInstallHandler(app, "/api/pki/recover-nats-activation", app.recoverNATSActivation, []byte("{}"))
	if response.Code != http.StatusOK {
		t.Fatalf("valid interrupted NATS activation recovery receipt returned %d: %s", response.Code, response.Body.String())
	}
	response = invokeFirstInstallHandler(app, "/api/pki/recover-master-nats", app.recoverMasterNATS, []byte("{}"))
	if response.Code != http.StatusOK {
		t.Fatalf("valid interrupted Master NATS recovery receipt returned %d: %s", response.Code, response.Body.String())
	}
	fixture.setRecoveryReceipts(
			`{"Recovered":true,"Service":"unexpected.service","State":"disabled_stopped"}`,
				`{"recovered":true,"service":"euryphos.service","state":"unknown"}`,
	)
	response = invokeFirstInstallHandler(app, "/api/pki/recover-nats-activation", app.recoverNATSActivation, []byte("{}"))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("invalid NATS recovery receipt returned %d, want bad gateway: %s", response.Code, response.Body.String())
	}
	response = invokeFirstInstallHandler(app, "/api/pki/recover-master-nats", app.recoverMasterNATS, []byte("{}"))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("invalid Master NATS recovery receipt returned %d, want bad gateway: %s", response.Code, response.Body.String())
	}

	natsIdentityRequest := setupPKIServiceIdentityRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-1", NodeID: "node-1",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
	}
	natsIdentity, err := setupNATSActivationIdentity(natsIdentityRequest)
	if err != nil {
		t.Fatalf("construct approved NATS service identity: %v", err)
	}
	wssListen, err := natsconfig.AgentWSSListenAddress(natsIdentity)
	if err != nil {
		t.Fatalf("derive expected direct WSS listen address: %v", err)
	}
	configReceipt, err := json.Marshal(map[string]any{
		"ready": true,
		"config_path": "/etc/euryphos/nats/nats.conf",
		"listen": "127.0.0.1:4222",
		"authentication": "mutual_tls_uri_san_mapping",
		"websocket_authentication": "mutual_tls_uri_san_mapping",
		"websocket_listen": wssListen,
		"websocket_url": "wss://nats.example.test",
		"websocket_exposure": "direct_nats_tls",
		"broker_control_identity": "spiffe://euryphos/deployment-1/node-1/nats-control",
		"broker_control_permissions": []string{"$SYS.REQ.SERVER.<current-server-id>.KICK"},
		"allowed_subjects": []string{"euryphos.v1.health.probe"},
		"service_started": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.setNATSConfigReceipt(string(configReceipt))
	configRequest, err := json.Marshal(natsIdentityRequest)
	if err != nil {
		t.Fatal(err)
	}
	fixture.setNATSCommandFailure("pinned NATS server binary is missing", 127)
	missingBroker := invokeFirstInstallHandler(app, "/api/pki/configure-nats", app.configureNATS, configRequest)
	if missingBroker.Code != http.StatusBadGateway {
		t.Fatalf("NATS configuration with a missing broker binary returned %d, want bad gateway: %s", missingBroker.Code, missingBroker.Body.String())
	}
	fixture.setNATSCommandFailure("", 0)
	response = invokeFirstInstallHandler(app, "/api/pki/configure-nats", app.configureNATS, configRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("valid stopped NATS configuration receipt returned %d: %s", response.Code, response.Body.String())
	}

	natsRequest, err := json.Marshal(setupNATSActivationRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-1", NodeID: "node-1",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
		ConfirmFingerprint: serverFingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	failedReceipts := []struct {
		name string
		body string
	}{
		{
			name: "wrong server leaf fingerprint",
			body: `{"Activated":true,"Service":"euryphos-nats.service","Enabled":true,"Active":true,"ServerFingerprint":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","Probe":"mTLS_authorized_publish_subscribe"}`,
		},
		{
			name: "failed authorized mTLS probe",
			body: `{"Activated":true,"Service":"euryphos-nats.service","Enabled":true,"Active":true,"ServerFingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Probe":"denied"}`,
		},
		{
			name: "NATS service restart failure",
			body: `{"Activated":true,"Service":"euryphos-nats.service","Enabled":true,"Active":false,"ServerFingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Probe":"mTLS_authorized_publish_subscribe"}`,
		},
	}
	for _, test := range failedReceipts {
		t.Run(test.name, func(t *testing.T) {
			fixture.setNATSReceipt(test.body)
			response := invokeFirstInstallHandler(app, "/api/pki/activate-nats", app.activateNATS, natsRequest)
			if response.Code != http.StatusBadGateway {
				t.Fatalf("NATS activation with %s returned %d, want %d: %s", test.name, response.Code, http.StatusBadGateway, response.Body.String())
			}
		})
	}

	fixture.setNATSReceipt(`{"Activated":true,"Service":"euryphos-nats.service","Enabled":true,"Active":true,"ServerFingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Probe":"mTLS_authorized_publish_subscribe"}`)
	response = invokeFirstInstallHandler(app, "/api/pki/activate-nats", app.activateNATS, natsRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("valid NATS activation receipt returned %d: %s", response.Code, response.Body.String())
	}

	masterRequest, err := json.Marshal(setupMasterNATSActivationRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-1", NodeID: "node-1",
		DNSNames: []string{"nats.example.test"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.20"},
		ConfirmFingerprint: serverFingerprint,
		ConfirmClientFingerprint: clientFingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	badMasterReceipts := []struct {
		name string
		body string
	}{
		{
			name: "wrong Master client leaf fingerprint",
			body: `{"activated":true,"service":"euryphos.service","enabled":true,"active":true,"server_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","client_fingerprint":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","messaging":"nats-mtls","probe":"mTLS_authorized_publish_subscribe"}`,
		},
		{
			name: "failed Master mTLS authorization probe",
			body: `{"activated":true,"service":"euryphos.service","enabled":true,"active":true,"server_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","client_fingerprint":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","messaging":"nats-mtls","probe":"denied"}`,
		},
		{
			name: "Master service restart failure",
			body: `{"activated":true,"service":"euryphos.service","enabled":true,"active":false,"server_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","client_fingerprint":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","messaging":"nats-mtls","probe":"mTLS_authorized_publish_subscribe"}`,
		},
	}
	for _, test := range badMasterReceipts {
		t.Run(test.name, func(t *testing.T) {
			fixture.setMasterReceipt(test.body)
			failed := invokeFirstInstallHandler(app, "/api/pki/activate-master-nats", app.activateMasterNATS, masterRequest)
			if failed.Code != http.StatusBadGateway {
				t.Fatalf("Master activation with %s returned %d, want bad gateway: %s", test.name, failed.Code, failed.Body.String())
			}
		})
	}
	fixture.setMasterReceipt(`{"activated":true,"service":"euryphos.service","enabled":true,"active":true,"server_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","client_fingerprint":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","messaging":"nats-mtls","probe":"mTLS_authorized_publish_subscribe"}`)
	response = invokeFirstInstallHandler(app, "/api/pki/activate-master-nats", app.activateMasterNATS, masterRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("valid Master mTLS activation receipt returned %d: %s", response.Code, response.Body.String())
	}

	adminRequest, err := json.Marshal(map[string]string{
		"username": "first.admin",
		"password": "correct horse battery staple 27",
	})
	if err != nil {
		t.Fatal(err)
	}
	pendingInspection := `{"journal_pending":true,"environment_enabled":false,"service":"euryphos.service","unit_file_state":"disabled","active_state":"inactive","messaging":"disabled","server_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","client_fingerprint":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}`
	fixture.setInspectionReceipt(pendingInspection)
	response = invokeFirstInstallHandler(app, "/api/bootstrap-admin", app.bootstrapAdmin, adminRequest)
	if response.Code != http.StatusConflict {
		t.Fatalf("first-admin bootstrap with pending activation journal returned %d, want conflict: %s", response.Code, response.Body.String())
	}
	if fixture.adminRequestCount() != 0 {
		t.Fatal("Setup contacted the Master first-admin endpoint while NATS activation recovery was pending")
	}

	fixture.setInspectionReceipt(`{"journal_pending":true,"service":"euryphos.service","messaging":"nats-mtls"}`)
	response = invokeFirstInstallHandler(app, "/api/bootstrap-admin", app.bootstrapAdmin, adminRequest)
	if response.Code != http.StatusConflict {
		t.Fatalf("first-admin bootstrap with malformed activation inspection returned %d, want conflict: %s", response.Code, response.Body.String())
	}
	if fixture.adminRequestCount() != 0 {
		t.Fatal("Setup contacted the Master first-admin endpoint after malformed activation inspection")
	}

	fixture.setInspectionReceipt(`{"journal_pending":false,"environment_enabled":true,"service":"euryphos.service","unit_file_state":"enabled","active_state":"active","messaging":"nats-mtls"}`)
	response = invokeFirstInstallHandler(app, "/api/bootstrap-admin", app.bootstrapAdmin, adminRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("first-admin bootstrap after complete NATS mTLS readiness returned %d: %s", response.Code, response.Body.String())
	}
	app.mu.Lock()
	adminCreated := app.adminCreated
	app.mu.Unlock()
	if !adminCreated || fixture.adminRequestCount() != 1 {
		t.Fatalf("admin bootstrap state: created=%t remote requests=%d", adminCreated, fixture.adminRequestCount())
	}
}

func TestInitialInstallContextCancelsBlockedInstallerTransfer(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	fixture := &firstInstallSSHFixture{
		installerTransferStarted: started,
		installerTransferRelease: release,
	}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	if err := app.updateOperation(plan.ID, func(op *setupOperation) error {
		op.Status = setupOperationApproved
		return nil
	}); err != nil {
		t.Fatalf("approve test operation: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		app.runInitialInstallWithContext(ctx, plan)
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Setup did not reach the deliberately blocked installer upload")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("canceling the install context did not interrupt the blocked SSH installer upload")
	}

	app.mu.Lock()
	connected := target.state.Connected
	installed := app.installed
	lastError := app.lastError
	app.mu.Unlock()
	if connected {
		t.Fatal("Setup still reported the timed-out SSH target as connected")
	}
	if installed {
		t.Fatal("Setup treated an interrupted installer transfer as a completed installation")
	}
	if !strings.Contains(lastError, context.Canceled.Error()) {
		t.Fatalf("Setup did not surface the canceled install context: %q", lastError)
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("interrupted upload operation = %+v; expected durable needs_inspection state", operations)
	}
}

func TestFirstInstallAcceptanceRejectsAlteredInstallerTransfer(t *testing.T) {
	fixture := &firstInstallSSHFixture{corruptInstallerTransfer: true}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusAccepted {
		t.Fatalf("install response = %d: %s", response.Code, response.Body.String())
	}
	waitForFirstInstallStop(t, app)

	app.mu.Lock()
	installed := app.installed
	connected := target.state.Connected
	lastError := app.lastError
	app.mu.Unlock()
	if installed {
		t.Fatal("Setup accepted a staged installer whose target-side SHA-256 did not match the reviewed plan")
	}
	if !connected {
		t.Fatal("a completed integrity rejection should retain the verified SSH connection for read-only inspection")
	}
	if !strings.Contains(lastError, "remote installer failed") {
		t.Fatalf("unexpected integrity rejection diagnostic: %q", lastError)
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("altered installer transfer operation = %+v; expected durable needs_inspection state", operations)
	}
	fixture.mu.Lock()
	commands := append([]string(nil), fixture.commands...)
	fixture.mu.Unlock()
	for _, command := range commands {
		if strings.Contains(command, "bash /tmp/euryphos-setup-") && !strings.Contains(command, "sha256sum --check --status") {
			t.Fatal("Setup attempted to execute a staged installer without target-side SHA-256 verification")
		}
	}
}

func TestFirstInstallAcceptanceRequiresInspectionAfterSSHSessionLoss(t *testing.T) {
	fixture := &firstInstallSSHFixture{dropInstallerSession: true}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusAccepted {
		t.Fatalf("install response = %d: %s", response.Code, response.Body.String())
	}
	waitForFirstInstallStop(t, app)

	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("SSH-disconnected install journal = %+v; expected needs_inspection", operations)
	}
	app.mu.Lock()
	installed := app.installed
	existing := target.state.ExistingInstallation
	app.mu.Unlock()
	if installed || existing {
		t.Fatalf("SSH-disconnected install was treated as complete: installed=%t existing=%t", installed, existing)
	}
	if replay := submitFirstInstallPlan(t, app, plan); replay.Code != http.StatusConflict {
		t.Fatalf("replaying the interrupted plan returned %d, want conflict: %s", replay.Code, replay.Body.String())
	}
}

func TestFirstInstallMarksTargetDisconnectedAfterSSHTransportLoss(t *testing.T) {
	fixture := &firstInstallSSHFixture{
		dropInstallerSession:    true,
		dropInstallerTransport: true,
	}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusAccepted {
		t.Fatalf("install response = %d: %s", response.Code, response.Body.String())
	}
	waitForFirstInstallStop(t, app)

	app.mu.Lock()
	connected := target.state.Connected
	installed := app.installed
	app.mu.Unlock()
	if connected {
		t.Fatal("Setup reported the SSH target connected after the underlying SSH transport was closed")
	}
	status := app.statusSnapshot()
	if status.Connected || status.Target.Connected {
		t.Fatalf("Setup status exposed a lost SSH transport as connected: top-level=%t target=%t", status.Connected, status.Target.Connected)
	}
	if installed {
		t.Fatal("Setup treated an installer interrupted by SSH transport loss as a completed installation")
	}
	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("SSH transport-loss journal = %+v; expected durable needs_inspection", operations)
	}
	if !hasUnresolvedInitialInstallInspection(operations, target.state) {
		t.Fatal("SSH transport loss must keep the exact target blocked until read-only recovery inspection")
	}
}

func TestFirstInstallAcceptanceRequiresInspectionAfterRemoteInstallerFailure(t *testing.T) {
	fixture := &firstInstallSSHFixture{installerExit: 23}
	app, target, plan := newFirstInstallAcceptanceApp(t, fixture)
	response := submitFirstInstallPlan(t, app, plan)
	if response.Code != http.StatusAccepted {
		t.Fatalf("install response = %d: %s", response.Code, response.Body.String())
	}
	waitForFirstInstallStop(t, app)

	operations := app.journal.list()
	if len(operations) != 1 || operations[0].Status != setupOperationNeedsInspection || !operations[0].RequiresInspection {
		t.Fatalf("failed remote install journal = %+v; expected needs_inspection with a durable inspection requirement", operations)
	}
	app.mu.Lock()
	installed := app.installed
	existing := target.state.ExistingInstallation
	app.mu.Unlock()
	if installed || existing {
		t.Fatalf("failed install was treated as installed: installed=%t existing=%t", installed, existing)
	}

	replay := submitFirstInstallPlan(t, app, plan)
	if replay.Code != http.StatusConflict {
		t.Fatalf("replaying consumed install plan returned %d, want conflict: %s", replay.Code, replay.Body.String())
	}
	if operations[0].Status != setupOperationNeedsInspection {
		t.Fatal("failed installation must remain inspection-gated until a new reviewed operation is created")
	}
}

func TestConfigureNATSValidatesInternalAndWebsocketAuthenticationReceipt(t *testing.T) {
	request := setupPKIServiceIdentityRequest{
		Service: "nats", Purpose: pki.PurposeInternalServiceServer,
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.euryphos.invalid"},
		IPAddresses: []string{"127.0.0.1", "192.0.2.10"},
	}
	identity, err := setupNATSActivationIdentity(request)
	if err != nil {
		t.Fatalf("build NATS service identity: %v", err)
	}
	websocketListen, err := natsconfig.AgentWSSListenAddress(identity)
	if err != nil {
		t.Fatalf("derive expected WSS listen address: %v", err)
	}
	validReceipt := map[string]any{
		"ready": true,
		"config_path": "/etc/euryphos/nats/nats.conf",
		"listen": "127.0.0.1:4222",
		"authentication": "mutual_tls_uri_san_mapping",
		"websocket_authentication": "mutual_tls_uri_san_mapping",
		"websocket_listen": websocketListen,
		"websocket_url": "wss://" + identity.DNSNames[0],
		"websocket_exposure": "direct_nats_tls",
		"broker_control_identity": "spiffe://euryphos/deployment-01/master-01/nats-control",
		"broker_control_permissions": []string{"$SYS.REQ.SERVER.<current-server-id>.KICK"},
		"allowed_subjects": []string{"euryphos.v1.health.probe"},
		"service_started": false,
	}
	for _, test := range []struct {
		name string
		mutate func(map[string]any)
		wantStatus int
	}{
		{name: "valid strict receipt", wantStatus: http.StatusOK},
		{name: "missing websocket authentication", wantStatus: http.StatusBadGateway, mutate: func(v map[string]any) {
			delete(v, "websocket_authentication")
		}},
		{name: "non-mTLS websocket authentication", wantStatus: http.StatusBadGateway, mutate: func(v map[string]any) {
			v["websocket_authentication"] = "token"
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			receipt := make(map[string]any, len(validReceipt))
			for key, value := range validReceipt { receipt[key] = value }
			if test.mutate != nil { test.mutate(receipt) }
			receiptJSON, err := json.Marshal(receipt)
			if err != nil { t.Fatal(err) }
			fixture := &firstInstallSSHFixture{natsConfigReceipt: string(receiptJSON)}
			app, target, _ := newFirstInstallAcceptanceApp(t, fixture)
			target.state.ExistingInstallation = true
			requestJSON, err := json.Marshal(request)
			if err != nil { t.Fatal(err) }
			response := invokeFirstInstallHandler(app, "/api/pki/configure-nats", app.configureNATS, requestJSON)
			if response.Code != test.wantStatus {
				t.Fatalf("configure NATS status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if test.wantStatus == http.StatusOK {
				var decoded map[string]any
				if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil { t.Fatal(err) }
				if decoded["websocket_authentication"] != "mutual_tls_uri_san_mapping" {
					t.Fatalf("successful response omitted the verified WSS authentication mode: %#v", decoded)
				}
			}
		})
	}
}

