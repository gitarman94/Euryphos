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
	"net/http"
	"path"
	"reflect"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type upgradeExecutionResult struct {
	Status          string
	Version        string
	ReleasePath    string
	BackupPath     string
	BackupSHA256   string
	SchemaVersion  int
	ServiceState   string
	ServiceEnabled string
	DatabasePolicy string
}

func (a *setupApp) inspectUpgradeBaseline(ctx context.Context, target *targetConnection, targetSchema int) (upgradeBaseline, error) {
	inspection, err := a.inspectExistingTarget(ctx, target)
	if err != nil {
		return upgradeBaseline{}, err
	}
	output, err := remoteOutputWithContext(ctx, target.client, buildUpgradeFactsCommand(target.useSudo))
	if err != nil {
		return upgradeBaseline{}, fmt.Errorf("read active release and SQLite facts: %w", err)
	}
	facts, err := parseUpgradeHostFacts(output)
	if err != nil {
		return upgradeBaseline{}, err
	}
	if facts.ServiceState != inspection.ServiceState {
		return upgradeBaseline{}, errors.New("systemd service state changed during upgrade inspection")
	}
	baseline := upgradeBaseline{
		Inspection: inspection, ReleasePath: facts.ReleasePath,
		ReleaseVersion: facts.ReleaseVersion, DatabasePath: facts.DatabasePath,
		DatabaseCheck: facts.DatabaseCheck, DatabaseSchemaVersion: facts.DatabaseSchemaVersion,
		TargetSchemaVersion: targetSchema, BuildGoVersion: facts.BuildGoVersion,
		ServiceEnabled: facts.ServiceEnabled,
	}
	if err := validateUpgradeBaseline(baseline); err != nil {
		return upgradeBaseline{}, err
	}
	return baseline, nil
}

func parseUpgradeExecutionOutput(output string) (upgradeExecutionResult, error) {
	prefixes := map[string]string{
		"__EURYPHOS_UPGRADE_RESULT__=": "result",
		"__EURYPHOS_UPGRADE_VERSION__=": "version",
		"__EURYPHOS_UPGRADE_RELEASE_PATH__=": "release_path",
		"__EURYPHOS_UPGRADE_BACKUP_PATH__=": "backup_path",
		"__EURYPHOS_UPGRADE_BACKUP_SHA256__=": "backup_sha256",
		"__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=": "database_schema",
		"__EURYPHOS_UPGRADE_SERVICE_STATE__=": "service_state",
		"__EURYPHOS_UPGRADE_SERVICE_ENABLED__=": "service_enabled",
		"__EURYPHOS_UPGRADE_DATABASE_POLICY__=": "database_policy",
	}
	values := make(map[string]string, len(prefixes))
	for _, line := range strings.Split(output, "\n") {
		for prefix, key := range prefixes {
			if strings.HasPrefix(line, prefix) {
				if _, exists := values[key]; exists {
					return upgradeExecutionResult{}, fmt.Errorf("upgrade output repeated marker %s", key)
				}
				values[key] = strings.TrimSpace(strings.TrimPrefix(line, prefix))
			}
		}
	}
	for _, key := range []string{"result", "version", "release_path", "backup_path", "backup_sha256", "database_schema", "service_state", "service_enabled", "database_policy"} {
		if values[key] == "" {
			return upgradeExecutionResult{}, fmt.Errorf("upgrade output is missing marker %s", key)
		}
	}
	schema, err := strconv.Atoi(values["database_schema"])
	if err != nil || schema < 0 {
		return upgradeExecutionResult{}, errors.New("upgrade output contains an invalid database schema marker")
	}
	if values["result"] != "ok" {
		return upgradeExecutionResult{}, fmt.Errorf("upgrade result marker is %q, not ok", values["result"])
	}
	return upgradeExecutionResult{
		Status: values["result"], Version: values["version"], ReleasePath: values["release_path"],
		BackupPath: values["backup_path"], BackupSHA256: values["backup_sha256"],
		SchemaVersion: schema, ServiceState: values["service_state"],
		ServiceEnabled: values["service_enabled"], DatabasePolicy: values["database_policy"],
	}, nil
}

func validateUpgradeExecutionResult(plan *setupPlan, result upgradeExecutionResult) error {
	if result.Status != "ok" {
		return errors.New("upgrade result status is not ok")
	}
	if plan == nil || plan.UpgradeBaseline == nil || !setupCommitPattern.MatchString(plan.SourceCommit) ||
		!setupPlanDigestPattern.MatchString(plan.SourceArchiveSHA256) {
		return errors.New("upgrade result has no complete approved baseline or artifact identity")
	}
	expectedVersion := "main-" + plan.SourceCommit[:12]
	expectedRelease := "/opt/euryphos/releases/" + expectedVersion + "-" + plan.SourceArchiveSHA256[:12]
	if result.Version != expectedVersion || result.ReleasePath != expectedRelease || path.Clean(result.ReleasePath) != result.ReleasePath {
		return errors.New("upgrade result does not identify the exact approved release path and version")
	}
	if !strings.HasPrefix(result.BackupPath, "/var/lib/euryphos/backups/upgrades/") ||
		!strings.HasSuffix(result.BackupPath, "/database.sqlite") ||
		path.Clean(result.BackupPath) != result.BackupPath {
		return errors.New("upgrade result backup path is outside the protected upgrade backup area")
	}
	if !setupPlanDigestPattern.MatchString(result.BackupSHA256) {
		return errors.New("upgrade result backup SHA-256 is missing or invalid")
	}
	expectedSchema := plan.UpgradeBaseline.TargetSchemaVersion
	if plan.UpgradeBaseline.Inspection.ServiceState == "inactive" {
		expectedSchema = plan.UpgradeBaseline.DatabaseSchemaVersion
	}
	if result.SchemaVersion != expectedSchema {
		return fmt.Errorf("upgrade result schema version %d does not match the expected post-upgrade version %d", result.SchemaVersion, expectedSchema)
	}
	if result.ServiceState != plan.UpgradeBaseline.Inspection.ServiceState ||
		result.ServiceEnabled != plan.UpgradeBaseline.ServiceEnabled {
		return errors.New("upgrade result did not preserve the prior systemd active/enablement state")
	}
	if result.DatabasePolicy != "verified_backup_retained_live_database_not_replaced" {
		return errors.New("upgrade result does not confirm the approved database-preservation policy")
	}
	return nil
}

func sameUpgradePostconditions(expected upgradeBaseline, result upgradeExecutionResult, current upgradeBaseline) error {
	if err := validateUpgradeBaseline(current); err != nil {
		return err
	}
	if current.ReleasePath != result.ReleasePath || current.ReleaseVersion != result.Version {
		return errors.New("active release path or version differs from the upgrade result")
	}
	expectedSchema := expected.TargetSchemaVersion
	if expected.Inspection.ServiceState == "inactive" {
		// The installer deliberately preserves the inactive state and does not
		// start the candidate just to run automatic schema migrations.
		expectedSchema = expected.DatabaseSchemaVersion
	}
	if current.DatabasePath != expected.DatabasePath || current.DatabaseCheck != "ok" ||
		current.DatabaseSchemaVersion != expectedSchema {
		return fmt.Errorf("SQLite database path, integrity or schema postcondition failed (got schema %d, expected %d)", current.DatabaseSchemaVersion, expectedSchema)
	}
	if current.ServiceEnabled != expected.ServiceEnabled ||
		current.Inspection.ServiceState != expected.Inspection.ServiceState {
		return errors.New("service active or enablement state changed during upgrade")
	}
	if current.Inspection.APIListen != expected.Inspection.APIListen ||
		current.Inspection.UIListen != expected.Inspection.UIListen {
		return errors.New("API/UI listener configuration changed during upgrade")
	}
	if !current.Inspection.TargetMatchesMaster ||
		current.Inspection.Manifest.DeploymentID != expected.Inspection.Manifest.DeploymentID ||
		current.Inspection.Manifest.MasterNodeID != expected.Inspection.Manifest.MasterNodeID ||
		current.Inspection.Manifest.Profile != expected.Inspection.Manifest.Profile ||
		len(current.Inspection.Manifest.Nodes) != len(expected.Inspection.Manifest.Nodes) {
		return errors.New("deployment identity or topology changed during upgrade")
	}
	expectedManifest, currentManifest := expected.Inspection.Manifest, current.Inspection.Manifest
	expectedManifest.UpdatedAt = currentManifest.UpdatedAt
	for index := range expectedManifest.Nodes {
		expectedNode := &expectedManifest.Nodes[index]
		currentNode := currentManifest.Nodes[index]
		if expectedNode.ID != currentNode.ID {
			return errors.New("deployment node ordering or identity changed during upgrade")
		}
		expectedNode.LastObservedAt = currentNode.LastObservedAt
		for componentIndex := range expectedNode.Components {
			if expectedNode.Components[componentIndex].Name == "master" &&
				componentIndex < len(currentNode.Components) &&
				currentNode.Components[componentIndex].Name == "master" {
				expectedNode.Components[componentIndex].Version = currentNode.Components[componentIndex].Version
			}
		}
	}
	if !reflect.DeepEqual(expectedManifest, currentManifest) {
		return errors.New("deployment manifest changed beyond the approved Master version and observation timestamp")
	}
	return nil
}

func transferUpgradeArtifact(ctx context.Context, client *ssh.Client, remotePath string, data []byte) error {
	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("open remote artifact transfer session: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return fmt.Errorf("open remote artifact stream: %w", err)
	}
	var stderr bytes.Buffer
	session.Stderr = &stderr
	if err := session.Start("umask 077; set -C; cat > " + quoteRemoteShell(remotePath)); err != nil {
		_ = session.Close()
		return fmt.Errorf("start remote artifact transfer: %w", err)
	}
	if _, err := io.Copy(stdin, bytes.NewReader(data)); err != nil {
		_ = stdin.Close()
		_ = session.Close()
		return fmt.Errorf("transfer pinned artifact: %w", err)
	}
	if err := stdin.Close(); err != nil {
		_ = session.Close()
		return fmt.Errorf("finish pinned artifact transfer: %w", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- session.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			return fmt.Errorf("remote artifact transfer failed: %w %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil
	case <-ctx.Done():
		_ = session.Close()
		return fmt.Errorf("remote artifact transfer timed out: %w", ctx.Err())
	}
}

func captureUpgradeRollbackMarker(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "__EURYPHOS_UPGRADE_ROLLBACK__=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "__EURYPHOS_UPGRADE_ROLLBACK__="))
		}
	}
	return ""
}


func (a *setupApp) upgrade(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PlanID string `json:"plan_id"`
		Digest string `json:"digest"`
	}
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.PlanID) || !setupPlanDigestPattern.MatchString(req.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid upgrade plan identity and digest are required"})
		return
	}
	a.mu.Lock()
	target, plan, journal := a.target, a.plan, a.journal
	if a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "another Setup operation is already running"})
		return
	}
	if target == nil || target.client == nil || !target.state.Connected ||
		plan == nil || plan.OperationType != upgradeOperationType ||
		plan.targetRef != target || plan.ID != req.PlanID || plan.Digest != req.Digest || journal == nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the upgrade plan is missing, changed or belongs to another SSH target"})
		return
	}
	if time.Now().UTC().After(plan.ExpiresAt) {
		a.plan = nil
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the upgrade plan expired; generate and review a new plan"})
		return
	}
	digest, digestErr := calculateSetupPlanDigest(plan)
	installerHash := sha256.Sum256(plan.installer)
	archiveHash := sha256.Sum256(plan.sourceArchive)
	if digestErr != nil || digest != plan.Digest ||
		hex.EncodeToString(installerHash[:]) != plan.InstallerSHA256 ||
		hex.EncodeToString(archiveHash[:]) != plan.SourceArchiveSHA256 ||
		plan.UpgradeBaseline == nil || !setupCommitPattern.MatchString(plan.SourceCommit) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the approved source artifact or upgrade plan failed its integrity check"})
		return
	}
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	current, inspectErr := a.inspectUpgradeBaseline(ctx, target, plan.UpgradeBaseline.TargetSchemaVersion)
	cancel()
	if inspectErr != nil {
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not re-inspect the target before upgrade approval: " + inspectErr.Error()})
		return
	}
	if err := sameUpgradeBaseline(*plan.UpgradeBaseline, current); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the reviewed upgrade baseline changed; generate a new plan: " + err.Error()})
		return
	}

	a.mu.Lock()
	if a.target != target || target.client == nil || a.plan != plan || a.installing {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "target or upgrade plan changed before approval; review a new plan"})
		return
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	if err := journal.start(plan.ID); err != nil {
		a.mu.Unlock()
		writeSetup(w, http.StatusInternalServerError, apiResponse{"error": "upgrade approval was recorded but execution could not be journaled: " + err.Error()})
		return
	}
	a.installing = true
	a.lastError = ""
	a.lastOperationResult = ""
	a.plan = nil
	a.installWG.Add(1)
	a.mu.Unlock()
	go a.runUpgradeOperation(plan)
	writeSetup(w, http.StatusAccepted, apiResponse{"status": "upgrade_started", "plan_id": plan.ID, "source_commit": plan.SourceCommit})
}

func (a *setupApp) runUpgradeOperation(plan *setupPlan) {
	defer a.installWG.Done()
	defer func() {
		a.mu.Lock()
		a.installing = false
		a.mu.Unlock()
	}()
	fail := func(err error, output string) {
		if a.journal != nil {
			_ = a.journal.fail(plan.ID, err.Error())
			backupPath, backupSHA := captureUpgradeBackupMarkers(output)
			if backupPath != "" && backupSHA != "" {
				_ = a.journal.recordUpgradeBackupReference(plan.ID, backupPath, backupSHA)
			}
			rollback := captureUpgradeRollbackMarker(output)
			if rollback != "" {
				_ = a.journal.recordUpgradeRollbackOutcome(plan.ID, rollback)
			}
		}
		a.setError(err)
		a.appendLog("Single-node upgrade did not complete. The operation was not replayed; inspect the journal and remote snapshot before taking another action.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	target := plan.targetRef
	if target == nil || target.client == nil || plan.UpgradeBaseline == nil ||
		len(plan.installer) == 0 || len(plan.sourceArchive) == 0 {
		fail(errors.New("approved upgrade operation is incomplete or its SSH connection is unavailable"), "")
		return
	}
	if err := validateUpgradeBaseline(*plan.UpgradeBaseline); err != nil {
		fail(fmt.Errorf("approved upgrade baseline is invalid: %w", err), "")
		return
	}
	verifyCtx, verifyCancel := context.WithTimeout(ctx, 2*time.Minute)
	currentBaseline, err := a.inspectUpgradeBaseline(verifyCtx, target, plan.UpgradeBaseline.TargetSchemaVersion)
	verifyCancel()
	if err != nil {
		fail(fmt.Errorf("pre-execution upgrade inspection failed: %w", err), "")
		return
	}
	if err := sameUpgradeBaseline(*plan.UpgradeBaseline, currentBaseline); err != nil {
		fail(fmt.Errorf("target changed after approval and before artifact transfer: %w", err), "")
		return
	}
	randomSuffix := make([]byte, 12)
	if _, err := rand.Read(randomSuffix); err != nil {
		fail(fmt.Errorf("generate remote upgrade temporary name: %w", err), "")
		return
	}
	suffix := hex.EncodeToString(randomSuffix)
	installerPath := "/tmp/euryphos-setup-upgrade-" + plan.SourceCommit[:12] + "-" + suffix + ".sh"
	archivePath := "/tmp/euryphos-setup-upgrade-" + plan.SourceCommit[:12] + "-" + suffix + ".tar.gz"

	if err := a.runJournaledStep(plan.ID, "transfer_installer", func() error {
		return transferUpgradeArtifact(ctx, target.client, installerPath, plan.installer)
	}); err != nil {
		fail(err, "")
		return
	}
	if err := a.runJournaledStep(plan.ID, "transfer_source_archive", func() error {
		return transferUpgradeArtifact(ctx, target.client, archivePath, plan.sourceArchive)
	}); err != nil {
		fail(err, "")
		return
	}

	var output bytes.Buffer
	var executionResult upgradeExecutionResult
	if err := a.runJournaledStep(plan.ID, "run_upgrade", func() error {
		installerHash := sha256.Sum256(plan.installer)
		archiveHash := sha256.Sum256(plan.sourceArchive)
		if hex.EncodeToString(installerHash[:]) != plan.InstallerSHA256 ||
			hex.EncodeToString(archiveHash[:]) != plan.SourceArchiveSHA256 {
			return errors.New("pinned installer or source archive changed before remote execution")
		}
		assignments := []string{
			"EURYPHOS_CONFIRM_UPGRADE=1",
			"EURYPHOS_SOURCE_SHA=" + plan.SourceCommit,
			"EURYPHOS_SOURCE_SCHEMA_VERSION=" + strconv.Itoa(plan.UpgradeBaseline.TargetSchemaVersion),
			"EURYPHOS_SOURCE_ARCHIVE_PATH=" + quoteRemoteShell(archivePath),
			"EURYPHOS_SOURCE_ARCHIVE_SHA256=" + plan.SourceArchiveSHA256,
			"EURYPHOS_UPGRADE_OPERATION_ID=" + plan.ID,
		}
		command := "chmod 700 -- " + quoteRemoteShell(installerPath) + " && env " +
			strings.Join(assignments, " ") + " bash " + quoteRemoteShell(installerPath) + " setup-upgrade"
		if target.useSudo {
			command = "chmod 700 -- " + quoteRemoteShell(installerPath) + " && sudo -n env " +
				strings.Join(assignments, " ") + " bash " + quoteRemoteShell(installerPath) + " setup-upgrade"
		}
		command += "; status=$?; rm -f -- " + quoteRemoteShell(installerPath) + " " + quoteRemoteShell(archivePath) + "; exit $status"
		session, err := target.client.NewSession()
		if err != nil {
			return fmt.Errorf("open remote upgrade execution session: %w", err)
		}
		defer session.Close()
		logWriter := &setupLogWriter{app: a}
		session.Stdout = io.MultiWriter(&output, logWriter)
		session.Stderr = io.MultiWriter(&output, logWriter)
		if err := session.Start(command); err != nil {
			return fmt.Errorf("start approved remote upgrade: %w", err)
		}
		done := make(chan error, 1)
		go func() { done <- session.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				return fmt.Errorf("remote upgrade failed: %w", err)
			}
		case <-ctx.Done():
			_ = session.Close()
			return fmt.Errorf("remote upgrade timed out: %w", ctx.Err())
		}
		result, err := parseUpgradeExecutionOutput(output.String())
		if err != nil {
			return err
		}
		if err := validateUpgradeExecutionResult(plan, result); err != nil {
			return err
		}
		executionResult = result
		return a.journal.recordUpgradeOutcome(plan.ID, result)
	}); err != nil {
		fail(err, output.String())
		return
	}

	if err := a.runJournaledStep(plan.ID, "verify_upgrade", func() error {
		verifyCtx, verifyCancel := context.WithTimeout(ctx, 2*time.Minute)
		defer verifyCancel()
		current, err := a.inspectUpgradeBaseline(verifyCtx, target, plan.UpgradeBaseline.TargetSchemaVersion)
		if err != nil {
			return fmt.Errorf("post-upgrade read-only inspection failed: %w", err)
		}
		if err := sameUpgradePostconditions(*plan.UpgradeBaseline, executionResult, current); err != nil {
			return fmt.Errorf("upgraded deployment did not match the approved postconditions: %w", err)
		}
		a.mu.Lock()
		if a.target != target || target.client == nil {
			a.mu.Unlock()
			return errors.New("SSH target changed during post-upgrade verification")
		}
		a.deployment = &current.Inspection
		a.deploymentErr = ""
		a.mu.Unlock()
		return nil
	}); err != nil {
		fail(err, output.String())
		return
	}
	if err := a.journal.complete(plan.ID); err != nil {
		fail(fmt.Errorf("upgrade passed remote verification but journal completion failed: %w", err), output.String())
		return
	}
	a.mu.Lock()
	if plan.UpgradeBaseline.Inspection.ServiceState == "inactive" {
		a.lastOperationResult = fmt.Sprintf("Single-node upgrade to %s completed with the service left inactive. Verified SQLite backup is stored at %s. Database schema migration is deferred until the service is next started; the live database was not replaced.", executionResult.Version, executionResult.BackupPath)
	} else {
		a.lastOperationResult = fmt.Sprintf("Single-node upgrade to %s completed. Verified SQLite backup is stored at %s. Database schema migration and API/UI health were verified; the live database was not replaced during rollback.", executionResult.Version, executionResult.BackupPath)
	}
	a.lastError = ""
	a.mu.Unlock()
	a.appendLog("Single-node upgrade completed; active release, deployment identity, SQLite schema/integrity, listeners and service state were reverified.")
}

func (j *operationJournal) recordUpgradeOutcome(id string, result upgradeExecutionResult) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.Type != upgradeOperationType || record.State != operationRunning {
			return errors.New("upgrade outcome can only be recorded while an upgrade operation is running")
		}
		record.UpgradeBackupPath = result.BackupPath
		record.UpgradeBackupSHA256 = result.BackupSHA256
		record.UpgradeReleasePath = result.ReleasePath
		record.UpgradeVersion = result.Version
		record.UpgradeRollbackOutcome = "not_needed"
		record.RollbackEligibility = operationRollbackNotAvailable
		record.RollbackNotes = "The prior application release and configuration can be restored after a failed activation; the verified SQLite backup is retained and the live database is never automatically replaced."
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), "run_upgrade",
			"Upgrade transaction completed; verified database backup retained and live database not replaced.")
		return nil
	})
}

func (j *operationJournal) recordUpgradeRollbackOutcome(id, outcome string) error {
	if outcome != "application_restored_database_preserved" && outcome != "incomplete" {
		return errors.New("unknown upgrade rollback outcome")
	}
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.Type != upgradeOperationType || (record.State != operationFailed && record.State != operationInterrupted) {
			return errors.New("upgrade rollback outcome requires a failed or interrupted upgrade record")
		}
		record.UpgradeRollbackOutcome = outcome
		record.RollbackEligibility = operationRollbackNotAvailable
		if outcome == "application_restored_database_preserved" {
			record.RollbackNotes = "Previous application release, configuration, manifest, systemd unit and service state were restored. SQLite was deliberately not overwritten; the verified pre-upgrade backup remains available for manual recovery."
		} else {
			record.RollbackNotes = "Application rollback reported incomplete. The verified pre-upgrade SQLite backup remains preserved. Inspect the remote host manually; no mutation will be replayed."
		}
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), "run_upgrade", "Upgrade rollback outcome recorded: "+outcome+".")
		return nil
	})
}

func captureUpgradeBackupMarkers(output string) (string, string) {
	var backupPath, backupSHA string
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "__EURYPHOS_UPGRADE_BACKUP_PATH__=") {
			backupPath = strings.TrimSpace(strings.TrimPrefix(line, "__EURYPHOS_UPGRADE_BACKUP_PATH__="))
		}
		if strings.HasPrefix(line, "__EURYPHOS_UPGRADE_BACKUP_SHA256__=") {
			backupSHA = strings.TrimSpace(strings.TrimPrefix(line, "__EURYPHOS_UPGRADE_BACKUP_SHA256__="))
		}
	}
	return backupPath, backupSHA
}

func (j *operationJournal) recordUpgradeBackupReference(id, backupPath, backupSHA string) error {
	if !strings.HasPrefix(backupPath, "/var/lib/euryphos/backups/upgrades/") ||
		!strings.HasSuffix(backupPath, "/database.sqlite") ||
		path.Clean(backupPath) != backupPath ||
		!setupPlanDigestPattern.MatchString(backupSHA) {
		return errors.New("upgrade backup reference is invalid")
	}
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.Type != upgradeOperationType ||
			(record.State != operationRunning && record.State != operationFailed && record.State != operationInterrupted) {
			return errors.New("upgrade backup reference requires a running, failed or interrupted upgrade")
		}
		record.UpgradeBackupPath = backupPath
		record.UpgradeBackupSHA256 = backupSHA
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), "run_upgrade", "Verified pre-upgrade database backup reference recorded.")
		return nil
	})
}
