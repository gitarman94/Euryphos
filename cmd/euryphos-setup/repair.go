package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const repairOperationType = "single_node_repair"

func normalizeRepairListenPort(address, requestedPort string) (string, error) {
	host, currentPort, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return "", fmt.Errorf("listener address %q is invalid: %w", address, err)
	}
	if _, err := strconv.Atoi(currentPort); err != nil {
		return "", fmt.Errorf("listener address %q has an invalid current port", address)
	}
	port, err := strconv.Atoi(strings.TrimSpace(requestedPort))
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("listener port %q must be an integer from 1 to 65535", requestedPort)
	}
	if strings.TrimSpace(host) != host || strings.ContainsAny(host, " \t\r\n'\";$|&<>\\") {
		return "", errors.New("listener bind address contains unsupported characters")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func validateRepairBaseline(inspection deploymentInspection) error {
	if !inspection.TargetMatchesMaster {
		return errors.New("the connected SSH host does not match the manifest Master identity")
	}
	if inspection.Manifest.Profile != "single-node-sqlite" {
		return fmt.Errorf("repair supports only the single-node-sqlite profile; found %q", inspection.Manifest.Profile)
	}
	if len(inspection.Manifest.Nodes) != 1 {
		return fmt.Errorf("repair requires exactly one deployment node; found %d", len(inspection.Manifest.Nodes))
	}
	master, ok := inspection.Manifest.Master()
	if !ok {
		return errors.New("the deployment manifest does not contain its declared Master node")
	}
	if master.ID == "" || master.Platform.Family == "" || master.Platform.Version == "" {
		return errors.New("the manifest Master identity or platform metadata is incomplete")
	}
	if normalizeDeploymentArchitecture(master.Platform.Architecture) != "amd64" &&
		normalizeDeploymentArchitecture(master.Platform.Architecture) != "arm64" {
		return fmt.Errorf("repair does not support manifest architecture %q", master.Platform.Architecture)
	}
	if inspection.ServiceState != "active" && inspection.ServiceState != "inactive" && inspection.ServiceState != "failed" {
		return fmt.Errorf("service state %q is transitional or unknown; wait for systemd to settle and inspect again", inspection.ServiceState)
	}
	if inspection.InstalledVersion == "" || inspection.InstalledVersion == "unknown" {
		return errors.New("the active release version could not be verified")
	}
	apiHost, apiPort, apiErr := net.SplitHostPort(inspection.APIListen)
	uiHost, uiPort, uiErr := net.SplitHostPort(inspection.UIListen)
	if apiErr != nil || uiErr != nil || apiHost == "" && inspection.APIListen == "" || uiHost == "" && inspection.UIListen == "" {
		return errors.New("the current API or UI listener configuration could not be verified")
	}
	if apiPort == uiPort {
		return errors.New("the current API and UI listeners use the same TCP port")
	}
	apiPortNumber, err := strconv.Atoi(apiPort)
	if err != nil || apiPortNumber < 1 || apiPortNumber > 65535 {
		return errors.New("the current API listener port is invalid")
	}
	uiPortNumber, err := strconv.Atoi(uiPort)
	if err != nil || uiPortNumber < 1 || uiPortNumber > 65535 {
		return errors.New("the current UI listener port is invalid")
	}
	return nil
}

func sameRepairBaseline(expected, current deploymentInspection) error {
	if err := validateRepairBaseline(current); err != nil {
		return err
	}
	if !expected.TargetMatchesMaster || !reflect.DeepEqual(expected.Manifest, current.Manifest) {
		return errors.New("deployment manifest, identity, topology or component inventory changed after the repair plan was reviewed")
	}
	if expected.Master.ID != current.Master.ID {
		return errors.New("Master node identity changed after the repair plan was reviewed")
	}
	if expected.InstalledVersion != current.InstalledVersion {
		return fmt.Errorf("active release changed from %q to %q after plan review", expected.InstalledVersion, current.InstalledVersion)
	}
	if expected.ServiceState != current.ServiceState {
		return fmt.Errorf("service state changed from %q to %q after plan review", expected.ServiceState, current.ServiceState)
	}
	if expected.APIListen != current.APIListen || expected.UIListen != current.UIListen {
		return errors.New("API/UI listener configuration changed after plan review")
	}
	return nil
}

func sameRepairPostconditions(expected deploymentInspection, settings *repairSettings, current deploymentInspection) error {
	if err := validateRepairBaseline(current); err != nil {
		return err
	}
	if settings == nil {
		return errors.New("approved repair plan has no listener configuration")
	}
	if !reflect.DeepEqual(expected.Manifest, current.Manifest) {
		return errors.New("deployment manifest, topology or component inventory changed during repair")
	}
	if expected.InstalledVersion != current.InstalledVersion {
		return fmt.Errorf("active release changed from %q to %q during repair", expected.InstalledVersion, current.InstalledVersion)
	}
	if expected.ServiceState != current.ServiceState {
		return fmt.Errorf("service state changed from %q to %q during repair", expected.ServiceState, current.ServiceState)
	}
	if current.APIListen != settings.APIListen || current.UIListen != settings.UIListen {
		return fmt.Errorf("post-repair listener values %q / %q do not match approved values %q / %q",
			current.APIListen, current.UIListen, settings.APIListen, settings.UIListen)
	}
	return nil
}

func (a *setupApp) inspectExistingTarget(ctx context.Context, target *targetConnection) (deploymentInspection, error) {
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		return deploymentInspection{}, errors.New("connect to an existing Euryphos installation over verified SSH first")
	}
	output, err := remoteOutputWithContext(ctx, target.client, buildDeploymentManifestReadCommand(target.useSudo))
	if err != nil {
		return deploymentInspection{}, fmt.Errorf("read existing deployment manifest: %w", err)
	}
	manifest, facts, err := parseRemoteDeploymentManifest([]byte(output))
	if err != nil {
		return deploymentInspection{}, err
	}
	inspection, err := buildDeploymentInspection(manifest, target.state, facts)
	if err != nil {
		return deploymentInspection{}, err
	}
	return inspection, nil
}

func (a *setupApp) createRepairPlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIPort string `json:"api_port"`
		UIPort  string `json:"ui_port"`
	}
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

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	inspection, err := a.inspectExistingTarget(ctx, target)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not verify the current deployment before repair planning: " + err.Error()})
		return
	}
	if err := validateRepairBaseline(inspection); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "repair plan blocked: " + err.Error()})
		return
	}
	apiListen, err := normalizeRepairListenPort(inspection.APIListen, req.APIPort)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "invalid API listener reconfiguration: " + err.Error()})
		return
	}
	uiListen, err := normalizeRepairListenPort(inspection.UIListen, req.UIPort)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "invalid UI listener reconfiguration: " + err.Error()})
		return
	}
	_, apiPort, _ := net.SplitHostPort(apiListen)
	_, uiPort, _ := net.SplitHostPort(uiListen)
	if apiPort == uiPort {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "the API and UI listeners must use different TCP ports"})
		return
	}
	settings := &repairSettings{APIListen: apiListen, UIListen: uiListen}

	sha, err := currentMainSHA(ctx)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	script, err := downloadInstaller(ctx, sha)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}
	if !bytes.Contains(script, []byte("repair_installation()")) ||
		!bytes.Contains(script, []byte("__EURYPHOS_REPAIR_RESULT__=ok")) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the pinned installer does not contain the verified repair mode; no plan was created"})
		return
	}
	randomID := make([]byte, 16)
	if _, err := rand.Read(randomID); err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not create a unique repair plan identity"})
		return
	}
	installerHash := sha256.Sum256(script)
	created := time.Now().UTC()
	plan := &setupPlan{
		ID: hex.EncodeToString(randomID),
		CreatedAt: created,
		ExpiresAt: created.Add(15 * time.Minute),
		Profile: inspection.Manifest.Profile,
		OperationType: repairOperationType,
		Baseline: &inspection,
		RepairSettings: settings,
		SourceCommit: sha,
		InstallerSHA256: hex.EncodeToString(installerHash[:]),
		Target: target.state,
		Actions: []string{
			"Re-read the existing manifest over the verified SSH connection and require an exact single-node SQLite Master identity match.",
			"Validate the active release, existing protected configuration, manifest, service state and SQLite database integrity before changing anything.",
			"Create a protected snapshot of the current server configuration, systemd unit, managed path metadata and prior service active/enabled state.",
			"Reapply only the documented ownership and permission settings for the managed Euryphos installation, configuration, manifest, backup and SQLite paths.",
			fmt.Sprintf("Set the API listener to %s while preserving its existing bind address.", apiListen),
			fmt.Sprintf("Set the Web UI listener to %s while preserving its existing bind address.", uiListen),
			"Reject occupied TCP ports and identical API/UI ports before changing any managed file.",
			"If needed, restore the systemd unit from the already-active release; do not download or replace the server binary.",
			"Preserve the service's pre-repair active/inactive state; restart only a previously active service when unit/configuration reconciliation or failing health requires it.",
			"On any post-snapshot failure, restore the previous configuration, systemd unit, managed-path ownership/modes and prior service active state, then verify the old listener health when the service was active.",
			"Verify API/UI health and re-inspect deployment identity, active release, service state and the approved listener values after repair.",
			"Do not modify SQLite contents, restore a database, change bind addresses, install packages, create accounts or change deployment topology.",
		},
		targetRef: target,
		installer: append([]byte(nil), script...),
	}
	plan.Digest, err = calculateSetupPlanDigest(plan)
	if err != nil {
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "could not calculate the repair plan digest"})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target changed while the repair plan was being prepared; reconnect and review again"})
		return
	}
	if err := journal.createPlan(plan); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "could not persist the repair plan: " + err.Error()})
		return
	}
	a.plan = plan
	a.deployment = &inspection
	a.deploymentErr = ""
	a.lastError = ""
	a.lastOperationResult = ""
	a.mu.Unlock()
	a.appendLog(fmt.Sprintf("Created single-node repair plan %s for deployment %s, pinned to source commit %s.", plan.ID, inspection.Manifest.DeploymentID, sha[:12]))
	writeSetup(w, http.StatusOK, apiResponse{"status": "repair_plan_ready", "plan": plan})
}

func (a *setupApp) repair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlanID string `json:"plan_id"`
		Digest string `json:"digest"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.PlanID) || !setupPlanDigestPattern.MatchString(req.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid repair plan identity and digest are required"})
		return
	}
	a.mu.Lock()
	target, plan, journal := a.target, a.plan, a.journal
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already running"})
		return
	}
	if target == nil || target.client == nil || !target.state.Connected || plan == nil ||
		plan.OperationType != repairOperationType || plan.targetRef != target ||
		plan.ID != req.PlanID || plan.Digest != req.Digest || journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the repair plan is missing, changed or belongs to another SSH target; generate and review a new plan"})
		return
	}
	if time.Now().UTC().After(plan.ExpiresAt) {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the repair plan expired; generate and review a new plan"})
		return
	}
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil || digest != plan.Digest || req.Digest != plan.Digest {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the repair plan failed its digest integrity check; generate and review a new plan"})
		return
	}
	hash := sha256.Sum256(plan.installer)
	if len(plan.installer) == 0 || hex.EncodeToString(hash[:]) != plan.InstallerSHA256 ||
		plan.Baseline == nil || plan.RepairSettings == nil || plan.SourceCommit == "" {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the pinned repair installer or baseline is incomplete; generate and review a new plan"})
		return
	}
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	inspection, inspectErr := a.inspectExistingTarget(ctx, target)
	cancel()
	if inspectErr != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not revalidate the deployment before approval: " + inspectErr.Error()})
		return
	}
	if err := sameRepairBaseline(*plan.Baseline, inspection); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the deployment changed after the repair plan was reviewed; generate a new plan: " + err.Error()})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.plan != plan || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the SSH target or plan changed before approval; generate and review a new plan"})
		return
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if err := journal.start(plan.ID); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "repair approval was recorded but execution could not be journaled: " + err.Error()})
		return
	}
	a.installing = true
	a.lastError = ""
	a.lastOperationResult = ""
	a.plan = nil
	a.installWG.Add(1)
	a.mu.Unlock()

	go a.runRepairOperation(plan)
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "repair_started", "plan_id": plan.ID, "source_commit": plan.SourceCommit})
}

func (a *setupApp) runRepairOperation(plan *setupPlan) {
	defer a.installWG.Done()
	defer func() {
		a.mu.Lock()
		a.installing = false
		a.mu.Unlock()
	}()
	fail := func(err error) {
		if a.journal != nil {
			_ = a.journal.fail(plan.ID, err.Error())
		}
		a.setError(err)
		a.appendLog("Single-node repair did not complete. Review the remote repair snapshot and installer diagnostics before deciding on another action.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	target := plan.targetRef
	if target == nil || target.client == nil || len(plan.installer) == 0 || plan.Baseline == nil {
		fail(errors.New("approved repair operation is incomplete or the SSH connection is unavailable"))
		return
	}
	randomSuffix := make([]byte, 12)
	if _, err := rand.Read(randomSuffix); err != nil {
		fail(fmt.Errorf("generate temporary remote repair installer name: %w", err))
		return
	}
	tempName := "/tmp/euryphos-setup-" + plan.SourceCommit[:12] + "-" + hex.EncodeToString(randomSuffix) + ".sh"

	if err := a.runJournaledStep(plan.ID, "transfer_installer", func() error {
		session, err := target.client.NewSession()
		if err != nil {
			return fmt.Errorf("open remote repair installer upload session: %w", err)
		}
		stdin, err := session.StdinPipe()
		if err != nil {
			_ = session.Close()
			return fmt.Errorf("open remote repair installer stream: %w", err)
		}
		var stderr bytes.Buffer
		session.Stderr = &stderr
		if err := session.Start("umask 077; set -C; cat > " + tempName); err != nil {
			_ = session.Close()
			return fmt.Errorf("start remote repair installer transfer: %w", err)
		}
		if _, err := io.Copy(stdin, bytes.NewReader(plan.installer)); err != nil {
			_ = stdin.Close()
			_ = session.Close()
			return fmt.Errorf("transfer pinned repair installer: %w", err)
		}
		if err := stdin.Close(); err != nil {
			_ = session.Close()
			return fmt.Errorf("finish repair installer transfer: %w", err)
		}
		if err := session.Wait(); err != nil {
			return fmt.Errorf("remote repair installer transfer failed: %w %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil
	}); err != nil {
		fail(err)
		return
	}

	var repairOutput bytes.Buffer
	if err := a.runJournaledStep(plan.ID, "run_repair", func() error {
		if plan.RepairSettings == nil {
			return errors.New("approved repair plan has no listener configuration")
		}
		prefix := "env EURYPHOS_CONFIRM_REPAIR=1 EURYPHOS_REPAIR_API_LISTEN=" +
			quoteRemoteShell(plan.RepairSettings.APIListen) + " EURYPHOS_REPAIR_UI_LISTEN=" +
			quoteRemoteShell(plan.RepairSettings.UIListen) + " bash " + tempName + " repair"
		if target.useSudo {
			prefix = "sudo -n " + prefix
		}
		command := "chmod 700 " + tempName + " && " + prefix + "; status=$?; rm -f " + tempName + "; exit $status"
		session, err := target.client.NewSession()
		if err != nil {
			return fmt.Errorf("open remote repair execution session: %w", err)
		}
		defer session.Close()
		logWriter := &setupLogWriter{app: a}
		session.Stdout = io.MultiWriter(&repairOutput, logWriter)
		session.Stderr = io.MultiWriter(&repairOutput, logWriter)
		if err := session.Start(command); err != nil {
			return fmt.Errorf("start approved remote repair: %w", err)
		}
		done := make(chan error, 1)
		go func() { done <- session.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("remote repair failed: %w", err)
			}
		case <-ctx.Done():
			_ = session.Close()
			return fmt.Errorf("remote repair timed out: %w", ctx.Err())
		}
		if !strings.Contains(repairOutput.String(), "__EURYPHOS_REPAIR_RESULT__=ok") {
			return errors.New("remote repair exited without its success postcondition marker")
		}
		return nil
	}); err != nil {
		fail(err)
		return
	}

	if err := a.runJournaledStep(plan.ID, "verify_repair", func() error {
		verifyCtx, verifyCancel := context.WithTimeout(ctx, 45*time.Second)
		defer verifyCancel()
		inspection, err := a.inspectExistingTarget(verifyCtx, target)
		if err != nil {
			return fmt.Errorf("post-repair deployment inspection failed: %w", err)
		}
		if err := sameRepairPostconditions(*plan.Baseline, plan.RepairSettings, inspection); err != nil {
			return fmt.Errorf("post-repair state does not match the approved result: %w", err)
		}
		a.mu.Lock()
		if a.target != target || target.client == nil {
			a.mu.Unlock()
			return errors.New("SSH target changed during post-repair verification")
		}
		a.deployment = &inspection
		a.deploymentErr = ""
		a.mu.Unlock()
		return nil
	}); err != nil {
		fail(err)
		return
	}
	if err := a.journal.complete(plan.ID); err != nil {
		fail(fmt.Errorf("repair passed remote verification but journal completion failed: %w", err))
		return
	}
	a.mu.Lock()
	a.lastOperationResult = "Single-node repair completed. Deployment identity, active release, service state and approved API/UI listener values were reverified."
	a.lastError = ""
	a.mu.Unlock()
	a.appendLog("Single-node repair completed; deployment identity, active release, service state and approved listener values match the reviewed result.")
}
