package main

import (
	"strings"
	"testing"
	"time"
)

func TestRollbackInputsCaptureScriptIsPrivateAndNonMutating(t *testing.T) {
	for _, required := range []string{
		"data_root='/var/lib/euryphos'", 'data_root"/staging' , "root:root:700", "root:root:600:1",
		"/etc/systemd/system/euryphos.service", "/etc/euryphos/euryphos.env",
		"systemctl show euryphos.service", "ActiveState", "MainPID",
		"readlink -f", "sha256sum", "install -o root -g root -m 0600",
		"mv -Tn", "sync -f", "rollback-inputs",
	} {
		if !strings.Contains(existingOperationRollbackInputsScript, required) {
			t.Errorf("rollback-input capture script is missing %q", required)
		}
	}
	for _, forbidden := range []string{
		"systemctl stop", "systemctl start", "systemctl restart", "ln -s", "mv -Tf",
		"sqlite3", "PRAGMA", "UPDATE ", "DELETE ", "/opt/euryphos/current.tmp",
	} {
		if strings.Contains(existingOperationRollbackInputsScript, forbidden) {
			t.Errorf("rollback-input capture script contains live mutation %q", forbidden)
		}
	}
}

func TestRollbackInputsReceiptBindsBothFilesAndQuiescence(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil { t.Fatal(err) }
	operation.Status = setupOperationApproved
	activation := &existingOperationActivationBaseline{
		CapturedAt: now.Add(2*time.Minute),
		TargetReleasePath: "/opt/euryphos/releases/v1.2.3-"+strings.Repeat("2",12),
		TargetReleaseVersion: evidence.VersionTag,
		TargetReleaseManifest: strings.Repeat("3",64),
		PreviousReleasePath: "/opt/euryphos/releases/v1.0.0-"+strings.Repeat("4",12),
		PreviousReleaseVersion: "v1.0.0",
		PreviousBinarySize: 1024,
		PreviousBinarySHA256: strings.Repeat("5",64),
		ServiceLoadState: "loaded", ServiceActiveState: "active",
		ServiceEnabledState: "enabled", ServiceMainPID: 123,
		ServiceUnitSHA256: strings.Repeat("6",64),
		ConfigSHA256: strings.Repeat("7",64),
		DatabasePath: "/var/lib/euryphos/euryphos.db",
		DatabaseSizeBytes: 8192, DatabaseSHA256: strings.Repeat("8",64),
		SQLiteUserVersion: 4,
		Digest: strings.Repeat("9",64),
	}
	operation.ExistingOperation.ActivationBaseline = activation
	quiescedAt := now.Add(3*time.Minute)
	operation.ExistingOperation.ServiceQuiescedAt = &quiescedAt
	operation.ExistingOperation.ServiceQuiescenceMode = "stopped_active"
	operation.ExistingOperation.ServiceQuiescenceReceiptSHA256 = strings.Repeat("a",64)
	stepAt := quiescedAt.Add(time.Second)
	operation.Steps = append(operation.Steps,setupOperationStep{Name:"rollback_inputs_capture",Status:"running",StartedAt:&stepAt})
	receipt:=existingOperationRollbackInputsReceipt{
		State:"created",Path:"/var/lib/euryphos/staging/"+operation.ID+"/rollback-inputs",
		UnitSizeBytes:1024,UnitSHA256:activation.ServiceUnitSHA256,
		ConfigSizeBytes:2048,ConfigSHA256:activation.ConfigSHA256,
		CapturedAt:stepAt.Add(time.Second),
	}
	digest,err:=calculateExistingOperationRollbackInputsReceiptDigest(operation,receipt);if err!=nil{t.Fatal(err)}
	receipt.ReceiptSHA256=digest
	if err:=recordExistingOperationRollbackInputs(&operation,receipt,receipt.CapturedAt.Add(time.Second));err!=nil{t.Fatal(err)}
	if operation.ExistingOperation.RollbackInputsAt==nil ||
		operation.ExistingOperation.RollbackInputsPath!=receipt.Path ||
		operation.ExistingOperation.RollbackInputsReceiptSHA256!=digest ||
		!successfulExistingOperationStep(operation,"rollback_inputs_capture") {
		t.Fatal("rollback-input receipt was not persisted")
	}
}
