package main

import (
	"strings"
	"testing"
	"time"
)

func TestServiceQuiescenceScriptStopsOnlyActiveServiceAndPreservesIdentity(t *testing.T) {
	for _, required := range []string{
		"systemctl stop euryphos.service", "ActiveState", "MainPID", "UnitFileState",
		"readlink -f", "previous_release", "unit_file='/etc/systemd/system/euryphos.service'", "config_file", "timeout -k 5 60",
		"root:root:644:1", "sha256sum", "inactive", "printf '__EURYPHOS_QUIESCENCE_STATE__=stopped",
	} {
		if !strings.Contains(existingOperationServiceQuiescenceScript, required) {
			t.Errorf("service-quiescence script is missing %q", required)
		}
	}
	for _, forbidden := range []string{
		"systemctl start", "systemctl restart", "ln -s", "mv -Tf",
		"sqlite3", "PRAGMA", "/var/lib/euryphos/backups", "current.tmp",
	} {
		if strings.Contains(existingOperationServiceQuiescenceScript, forbidden) {
			t.Errorf("service-quiescence script contains unrelated mutation %q", forbidden)
		}
	}
}

func TestBuildServiceQuiescenceCommandRequiresOriginallyActiveBaseline(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil { t.Fatal(err) }
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil { t.Fatal(err) }
	baseline := activationBaselineFixture(operation, now.Add(2*time.Minute))
	baseline.ServiceActiveState = "active"
	baseline.ServiceMainPID = 1
	operation.ExistingOperation.ActivationBaseline = &baseline
	command, err := buildExistingOperationServiceQuiescenceCommand(operation, true)
	if err != nil { t.Fatal(err) }
	for _, value := range []string{
		"sudo -n bash -s --", operation.ID, baseline.PreviousReleasePath,
		baseline.PreviousBinarySHA256, baseline.ServiceUnitSHA256,
		baseline.ConfigSHA256, baseline.ServiceEnabledState,
	} {
		if !strings.Contains(command, value) { t.Errorf("quiescence command missing %q", value) }
	}
	baseline.ServiceActiveState = "inactive"
	baseline.ServiceMainPID = 0
	operation.ExistingOperation.ActivationBaseline = &baseline
	if _, err := buildExistingOperationServiceQuiescenceCommand(operation, true); err == nil {
		t.Fatal("already inactive service was given a stop command")
	}
}

func TestServiceQuiescenceReceiptBindsBaselineAndInactiveState(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil { t.Fatal(err) }
	if err := approveExistingDeploymentOperation(&operation, "root", "APPROVE EURYPHOS OPERATION "+operation.ID, now.Add(time.Minute)); err != nil { t.Fatal(err) }
	baseline := activationBaselineFixture(operation, now.Add(2*time.Minute))
	baseline.ServiceActiveState = "active"
	baseline.ServiceMainPID = 1
	baseline.Digest = strings.Repeat("1",64)
	operation.ExistingOperation.ActivationBaseline = &baseline
	at := now.Add(3*time.Minute)
	inspection := existingOperationActivationInspection{
		PreviousReleasePath: baseline.PreviousReleasePath,
		PreviousReleaseVersion: baseline.PreviousReleaseVersion,
		PreviousBinarySize: baseline.PreviousBinarySize,
		PreviousBinarySHA256: baseline.PreviousBinarySHA256,
		ServiceLoadState: "loaded", ServiceActiveState: "inactive",
		ServiceEnabledState: baseline.ServiceEnabledState, ServiceMainPID: 0,
		ServiceUnitSHA256: baseline.ServiceUnitSHA256, ConfigSHA256: baseline.ConfigSHA256,
		DatabasePath: baseline.DatabasePath, DatabaseSizeBytes: baseline.DatabaseSizeBytes,
		DatabaseSHA256: baseline.DatabaseSHA256, SQLiteUserVersion: baseline.SQLiteUserVersion,
	}
	operation.Steps = append(operation.Steps, setupOperationStep{
		Name:"service_quiescence",Status:"running",StartedAt:&at,
	})
	receipt := existingOperationServiceQuiescenceReceipt{
		Mode:"stopped_active",QuiescedAt:at.Add(time.Second),
		PreviousPath:baseline.PreviousReleasePath,UnitSHA256:baseline.ServiceUnitSHA256,
		ConfigSHA256:baseline.ConfigSHA256,EnabledState:baseline.ServiceEnabledState,
	}
	digest, err := calculateExistingOperationServiceQuiescenceReceiptDigest(operation, receipt, inspection)
	if err != nil { t.Fatal(err) }
	receipt.ReceiptSHA256 = digest
	if err := recordExistingOperationServiceQuiescence(&operation, receipt, inspection, at.Add(2*time.Second)); err != nil {
		t.Fatalf("record service quiescence: %v", err)
	}
	if operation.ExistingOperation.ServiceQuiescedAt == nil ||
		operation.ExistingOperation.ServiceQuiescenceMode != "stopped_active" ||
		operation.ExistingOperation.ServiceQuiescenceReceiptSHA256 != digest ||
		!successfulExistingOperationStep(operation,"service_quiescence") {
		t.Fatal("service-quiescence receipt was not persisted")
	}
}
