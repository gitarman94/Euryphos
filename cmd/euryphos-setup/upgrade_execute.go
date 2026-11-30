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
	return upgradeExecutionResult{
		Version: values["version"], ReleasePath: values["release_path"],
		BackupPath: values["backup_path"], BackupSHA256: values["backup_sha256"],
		SchemaVersion: schema, ServiceState: values["service_state"],
		ServiceEnabled: values["service_enabled"], DatabasePolicy: values["database_policy"],
	}, nil
}

func validateUpgradeExecutionResult(plan *setupPlan, result upgradeExecutionResult) error {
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
	if result.SchemaVersion != plan.UpgradeBaseline.TargetSchemaVersion {
		return fmt.Errorf("upgrade result schema version %d does not match the approved target version %d", result.SchemaVersion, plan.UpgradeBaseline.TargetSchemaVersion)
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
	if current.DatabasePath != expected.DatabasePath || current.DatabaseCheck != "ok" ||
		current.DatabaseSchemaVersion != expected.TargetSchemaVersion {
		return errors.New("SQLite database path, integrity or schema postcondition failed")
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
