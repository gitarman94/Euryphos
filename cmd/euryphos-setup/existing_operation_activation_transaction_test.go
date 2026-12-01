package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestActivationTransactionScriptIncludesAutomaticRollbackAndPreservesOriginalState(t *testing.T) {
	for _, required := range []string{
		"atomic_link", "systemctl start euryphos.service", "wait_health",
		"systemctl stop euryphos.service", "rollback_activation",
		"rollback_inputs/euryphos.service", "rollback_inputs/euryphos.env",
		"mv -Tf", "PRAGMA quick_check", "PRAGMA foreign_key_check",
		"old_user_version", "enabled_expected", "activated_running",
		"activated_inactive", "rolled_back", "rollback_failed",
		"/api/health", "/login", "Final rollback",
	} {
		if !strings.Contains(existingOperationActivationTransactionScript, required) {
			t.Errorf("activation transaction script is missing %q", required)
		}
	}
	 for _, required := range []string{
		"flock -n 9", "release_link_switch_durability_failed",
		"__EURYPHOS_ACTIVATION_TRANSACTION_FAILURE__", "original_service_restore_failed",
		"original_inactive_state_restore_failed", "systemctl start euryphos.service",
		"PRAGMA foreign_key_check", "PRAGMA quick_check",
		"schema_migrations','users','devices','audit_log", "is_primary=1",
	} {
		if !strings.Contains(existingOperationActivationTransactionScript, required) {
			t.Errorf("activation transaction safety logic is missing %q", required)
		}
	}
	for _, forbidden := range []string{"systemctl enable", "systemctl disable", "apt-get", "curl -fsSL", "gh attestation verify"} {
		if strings.Contains(existingOperationActivationTransactionScript, forbidden) {
			t.Errorf("activation transaction script contains an unapproved install or enablement action %q", forbidden)
		}
	}
	finalName, err := existingOperationFinalBackupName(
		setupOperation{ID: strings.Repeat("a", 32)},
		time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(existingOperationActivationTransactionScript, "^"+strings.TrimSuffix(finalName, ".sqlite")) &&
		!strings.Contains(existingOperationActivationTransactionScript, "^euryphos-backup-") {
		t.Fatal("activation transaction backup filename contract does not match final snapshot naming")
	}
}

func TestActivationTransactionCommandRequiresEveryRecoveryGateAndExactPublishedFiles(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	operation,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	operation.Status=setupOperationApproved
	operation.ExistingOperation.ActivationBaseline=&existingOperationActivationBaseline{
		CapturedAt:now.Add(2*time.Minute),PreflightAt:now.Add(time.Minute),
		TargetReleasePath:"/opt/euryphos/releases/v1.2.3-"+strings.Repeat("a",12),
		TargetReleaseVersion:evidence.VersionTag,TargetReleaseManifest:strings.Repeat("b",64),
		PreviousReleasePath:"/opt/euryphos/releases/v1.0.0-"+strings.Repeat("c",12),
		PreviousReleaseVersion:"v1.0.0",PreviousBinarySize:2048,PreviousBinarySHA256:strings.Repeat("d",64),
		ServiceActiveState:"active",ServiceEnabledState:"enabled",ServiceUnitSHA256:strings.Repeat("e",64),
		ConfigSHA256:strings.Repeat("f",64),DatabasePath:"/var/lib/euryphos/euryphos.db",
		DatabaseSizeBytes:4096,DatabaseSHA256:strings.Repeat("1",64),SQLiteUserVersion:4,Digest:strings.Repeat("2",64),
	}
	op:=operation.ExistingOperation
	publishedDirName:=existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	op.ActivationBaseline.TargetReleasePath="/opt/euryphos/releases/"+publishedDirName
	op.ActivationBaseline.TargetReleaseVersion=evidence.VersionTag
	op.ServiceQuiescedAt=ptrTime(now.Add(3*time.Minute))
	op.ServiceQuiescenceReceiptSHA256=strings.Repeat("3",64)
	op.RollbackInputsAt=ptrTime(now.Add(4*time.Minute))
	op.RollbackInputsPath="/var/lib/euryphos/staging/"+operation.ID+"/rollback-inputs"
	op.RollbackInputsUnitSizeBytes=2048;op.RollbackInputsUnitSHA256=op.ActivationBaseline.ServiceUnitSHA256
	op.RollbackInputsConfigSizeBytes=4096;op.RollbackInputsConfigSHA256=op.ActivationBaseline.ConfigSHA256
	op.RollbackInputsReceiptSHA256=strings.Repeat("4",64)
	op.FinalRollbackBackupAt=ptrTime(now.Add(5*time.Minute))
	op.FinalRollbackBackupName="euryphos-backup-20261130T230000Z-12345678.sqlite"
	op.FinalRollbackBackupSizeBytes=5000;op.FinalRollbackBackupSHA256=strings.Repeat("5",64)
	op.FinalRollbackBackupReceiptSHA256=strings.Repeat("6",64)
	op.FinalRollbackOffHostVerifiedAt=ptrTime(now.Add(6*time.Minute))
	op.FinalRollbackOffHostSizeBytes=5000;op.FinalRollbackOffHostSHA256=op.FinalRollbackBackupSHA256
	op.FinalRollbackOffHostDestination=operation.OffHostDestination
	operation.Steps=append(operation.Steps,
		setupOperationStep{Name:"activation_preflight",Status:"succeeded",StartedAt:ptrTime(now.Add(time.Minute)),FinishedAt:ptrTime(now.Add(2*time.Minute))},
		setupOperationStep{Name:"service_quiescence",Status:"succeeded",StartedAt:ptrTime(now.Add(3*time.Minute)),FinishedAt:ptrTime(now.Add(3*time.Minute+10*time.Second))},
		setupOperationStep{Name:"rollback_inputs_capture",Status:"succeeded",StartedAt:ptrTime(now.Add(3*time.Minute+30*time.Second)),FinishedAt:ptrTime(now.Add(4*time.Minute))},
		setupOperationStep{Name:"final_recovery_snapshot",Status:"succeeded",StartedAt:ptrTime(now.Add(4*time.Minute+30*time.Second)),FinishedAt:ptrTime(now.Add(5*time.Minute))},
		setupOperationStep{Name:"final_recovery_offhost_verification",Status:"succeeded",StartedAt:ptrTime(now.Add(5*time.Minute+30*time.Second)),FinishedAt:ptrTime(now.Add(6*time.Minute))},
		setupOperationStep{Name:"release_publication",Status:"succeeded",StartedAt:ptrTime(now.Add(time.Minute)),FinishedAt:ptrTime(now.Add(90*time.Second))},
	)
	executionPreflightAt:=now.Add(6*time.Minute+30*time.Second)
	op.ActivationExecutionPreflightAt=&executionPreflightAt
	op.ActivationExecutionPreflightSHA256=strings.Repeat("e",64)
	op.PublishedAt=ptrTime(now.Add(90*time.Second))
	operation.Steps=append(operation.Steps,setupOperationStep{
		Name:"activation_execution_preflight",Status:"succeeded",
		StartedAt:&executionPreflightAt,FinishedAt:&executionPreflightAt,
	})
	op.PublishedReleasePath=op.ActivationBaseline.TargetReleasePath
	op.PublishedVersionDirName=publishedDirName
	op.PublishedVersion=evidence.VersionTag
	op.PublishedManifestSHA256=strings.Repeat("7",64)
	op.PublishedReceiptSHA256=strings.Repeat("8",64)
	op.PayloadManifestSHA256=op.PublishedManifestSHA256
	files:=[]existingOperationPayloadFile{
		{Name:"euryphos-server",SizeBytes:100000,SHA256:strings.Repeat("9",64)},
		{Name:"euryphos.service",SizeBytes:2048,SHA256:strings.Repeat("a",64)},
		{Name:"LICENSE",SizeBytes:1024,SHA256:strings.Repeat("b",64)},
		{Name:"VERSION",SizeBytes:uint64(len(evidence.VersionTag)+1),SHA256:strings.Repeat("c",64)},
	}
	manifest,err:=calculateExistingOperationPayloadManifestDigest(files);if err!=nil{t.Fatal(err)}
	op.PayloadManifestSHA256=manifest;op.PublishedManifestSHA256=manifest
	command,err:=buildExistingOperationActivationTransactionCommand(operation,files,strings.Repeat("d",16),true)
	if err!=nil{t.Fatal(err)}
	for _,required:=range []string{
		"sudo -n bash -s --",operation.ID,op.ActivationBaseline.PreviousReleasePath,op.PublishedReleasePath,
		strconv.FormatUint(files[0].SizeBytes,10),files[0].SHA256,op.FinalRollbackBackupName,op.FinalRollbackBackupSHA256,
		"rollback-inputs","EURYPHOS_ACTIVATION_TRANSACTION",
	}{
		if !strings.Contains(command,required){t.Errorf("activation transaction command is missing %q",required)}
	}
	op.ActivationTransactionAt=ptrTime(now.Add(7*time.Minute))
	if _,err:=buildExistingOperationActivationTransactionCommand(operation,files,strings.Repeat("d",16),true);err==nil{
		t.Fatal("activation transaction replay was accepted")
	}
	operation.ExistingOperation.ActivationTransactionAt = nil
	operation.ExistingOperation.ActivationExecutionPreflightAt = ptrTime(now.Add(6*time.Minute+30*time.Second))
	operation.ExistingOperation.ActivationExecutionPreflightSHA256 = strings.Repeat("e",64)
	dangerousDBPath := "/var/lib/euryphos/db file;$(touch should-not-run).sqlite"
	operation.ExistingOperation.ActivationBaseline.DatabasePath = dangerousDBPath
	quotedCommand, quoteErr := buildExistingOperationActivationTransactionCommand(
		operation, files, strings.Repeat("d",16), true,
	)
	if quoteErr != nil { t.Fatal(quoteErr) }
	if !strings.Contains(quotedCommand, existingOperationShellQuote(dangerousDBPath)) {
		t.Fatal("database path was not passed as a single shell-quoted argument")
	}
}

func TestActivationTransactionUsesBracedSixteenthPositionalArgument(t *testing.T) {
	if !strings.Contains(existingOperationActivationTransactionScript, `rollback_inputs="${16:-}"`) {
		t.Fatal("rollback-input path must be read from the complete sixteenth positional argument")
	}
	if strings.Contains(existingOperationActivationTransactionScript, `rollback_inputs="$16"`) {
		t.Fatal("unbraced $16 expands as $1 followed by a literal 6 in Bash")
	}
}

func TestExistingOperationRecordAllowsCompletedTransactionState(t *testing.T) {
	operation := setupOperation{
		Kind: "existing_operation",
		Status: setupOperationCompleted,
		ExistingOperation: &setupExistingOperationRecord{},
	}
	err := validateExistingOperationRecord(operation)
	if err == nil {
		t.Fatal("an empty existing-deployment record unexpectedly passed validation")
	}
	if strings.Contains(err.Error(), "unsupported existing-deployment operation state") {
		t.Fatal("completed transaction state was rejected before record validation")
	}
}

func TestActivationTransactionParserRejectsMissingOrUnsafeFailureClassification(t *testing.T) {
	operation := setupOperation{ExistingOperation: &setupExistingOperationRecord{
		ActivationBaseline: &existingOperationActivationBaseline{DatabasePath: "/var/lib/euryphos/euryphos.db"},
	}}
	base := "__EURYPHOS_ACTIVATION_TRANSACTION_STATE__=rolled_back\n"
	if _, err := parseExistingOperationActivationTransactionOutput(base, operation); err == nil ||
		!strings.Contains(err.Error(), "failure classification") {
		t.Fatalf("missing failure classification was not rejected clearly: %v", err)
	}
	bad := base + "__EURYPHOS_ACTIVATION_TRANSACTION_FAILURE__=oops;touch\n"
	if _, err := parseExistingOperationActivationTransactionOutput(bad, operation); err == nil ||
		!strings.Contains(err.Error(), "failure classification") {
		t.Fatalf("unsafe failure classification was not rejected: %v", err)
	}
}

func TestActivationTransactionBuilderRequiresFreshExecutionPreflight(t *testing.T) {
	review, evidence, now := existingOperationTestInputs(t)
	operation, err := newExistingDeploymentOperation(review, evidence, now)
	if err != nil { t.Fatal(err) }
	operation.Status = setupOperationApproved
	operation.ExistingOperation.ActivationBaseline = &existingOperationActivationBaseline{
		Digest: strings.Repeat("1", 64),
		PreviousReleasePath: "/opt/euryphos/releases/v1.0.0-" + strings.Repeat("c", 12),
		PreviousBinarySHA256: strings.Repeat("d", 64),
		ServiceUnitSHA256: strings.Repeat("e", 64),
		ConfigSHA256: strings.Repeat("f", 64),
		DatabasePath: "/var/lib/euryphos/euryphos.db",
		SQLiteUserVersion: 4,
	}
	files := []existingOperationPayloadFile{
		{Name:"euryphos-server",SizeBytes:100000,SHA256:strings.Repeat("9",64)},
		{Name:"euryphos.service",SizeBytes:2048,SHA256:strings.Repeat("a",64)},
		{Name:"LICENSE",SizeBytes:1024,SHA256:strings.Repeat("b",64)},
		{Name:"VERSION",SizeBytes:uint64(len(evidence.VersionTag)+1),SHA256:strings.Repeat("c",64)},
	}
	if _, err := buildExistingOperationActivationTransactionCommand(operation, files, strings.Repeat("d",16), true); err == nil {
		t.Fatal("activation command was accepted without a fresh execution preflight and recovery receipts")
	}
}


func TestActivationTransactionInspectionClassifiesCandidateRollbackAndUnknownStates(t *testing.T) {
	baseline := &existingOperationActivationBaseline{
		PreviousReleasePath: "/opt/euryphos/releases/v1.0.0-" + strings.Repeat("a", 12),
		PreviousReleaseVersion: "v1.0.0",
		PreviousBinarySHA256: strings.Repeat("a", 64),
		ServiceActiveState: "active",
		ServiceEnabledState: "enabled",
		ServiceUnitSHA256: strings.Repeat("b", 64),
		ConfigSHA256: strings.Repeat("c", 64),
		DatabasePath: "/var/lib/euryphos/euryphos.db",
		SQLiteUserVersion: 0,
	}
	newPath := "/opt/euryphos/releases/v1.1.0-" + strings.Repeat("d", 12)
	newServerSHA := strings.Repeat("f", 64)
	newUnitSHA := strings.Repeat("e", 64)
	op := setupOperation{Kind: "existing_operation", ExistingOperation: &setupExistingOperationRecord{
		ActivationBaseline: baseline,
		PublishedReleasePath: newPath,
		PublishedVersion: "v1.1.0",
	}}
	base := existingOperationActivationTransactionInspection{
		CurrentPath: newPath, CurrentVersion: "v1.1.0",
		BinarySHA256: newServerSHA, UnitSHA256: newUnitSHA, ConfigSHA256: baseline.ConfigSHA256,
		LoadState: "loaded", ActiveState: "active", EnabledState: "enabled",
		MainPID: 123, ProcessPath: newPath + "/euryphos-server",
		DatabaseSize: 8192, DatabaseSHA256: strings.Repeat("f", 64),
		DatabaseQuick: "ok", DatabaseForeign: "", DatabaseVersion: baseline.SQLiteUserVersion,
		APIHealth: "passed", UIHealth: "passed",
	}
	if got := classifyExistingOperationActivationTransactionInspection(op, base, newServerSHA, newUnitSHA); got != "candidate_release_active" {
		t.Fatalf("candidate active state classified as %q", got)
	}
	inactiveBaseline := *baseline
	inactiveBaseline.ServiceActiveState = "inactive"
	op.ExistingOperation.ActivationBaseline = &inactiveBaseline
	inactive := base
	inactive.ActiveState = "inactive"
	inactive.MainPID = 0
	inactive.ProcessPath = ""
	inactive.APIHealth = "not_run"
	inactive.UIHealth = "not_run"
	if got := classifyExistingOperationActivationTransactionInspection(op, inactive, newServerSHA, newUnitSHA); got != "candidate_release_selected_service_remains_inactive" {
		t.Fatalf("candidate inactive state classified as %q", got)
	}
	op.ExistingOperation.ActivationBaseline = baseline
	old := base
	old.CurrentPath = baseline.PreviousReleasePath
	old.BinarySHA256 = baseline.PreviousBinarySHA256
	old.CurrentVersion = baseline.PreviousReleaseVersion
	old.UnitSHA256 = baseline.ServiceUnitSHA256
	old.ProcessPath = baseline.PreviousReleasePath + "/euryphos-server"
	if got := classifyExistingOperationActivationTransactionInspection(op, old, newServerSHA, newUnitSHA); got != "previous_release_restored" {
		t.Fatalf("restored old release classified as %q", got)
	}
	mixed := base
	mixed.ConfigSHA256 = strings.Repeat("9", 64)
	if got := classifyExistingOperationActivationTransactionInspection(op, mixed, newServerSHA, newUnitSHA); got != "mixed_or_unknown" {
		t.Fatalf("drifted activation state classified as %q", got)
	}
}

func TestActivationTransactionScriptDeclaresFailureAndCompensationForEachBoundary(t *testing.T) {
	for _, required := range []string{
		"release_link_switch_failed", "release_link_switch_durability_failed",
		"systemd_unit_or_reload_failed", "service_or_health_check_failed",
		"sqlite_post_activation_check_failed", "original_service_restore_failed",
		"original_inactive_state_restore_failed", "rollback_activation",
		"atomic_link \"$old_release\"", `"${unit_file}.rollback.$nonce"`,
		`"${config_file}.rollback.$nonce"`, "mv -Tf -- \"$db_temp\" \"$database_path\"",
		"systemctl daemon-reload", "verify_live_database",
	} {
		if !strings.Contains(existingOperationActivationTransactionScript, required) {
			t.Errorf("activation rollback boundary is missing %q", required)
		}
	}
}

func TestActivationReceiptCanBeBuiltOnlyFromVerifiedInspectionState(t *testing.T) {
	preflightAt := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	baseline := &existingOperationActivationBaseline{
		PreviousReleasePath: "/opt/euryphos/releases/v1.0.0-" + strings.Repeat("a", 12),
		PreviousReleaseVersion: "v1.0.0",
		PreviousBinarySHA256: strings.Repeat("a", 64),
		ServiceActiveState: "active", ServiceEnabledState: "enabled",
		DatabasePath: "/var/lib/euryphos/euryphos.db", SQLiteUserVersion: 14,
	}
	op := setupOperation{Kind:"existing_operation", ExistingOperation:&setupExistingOperationRecord{
		ActivationBaseline: baseline,
		ActivationExecutionPreflightAt: &preflightAt,
		PublishedReleasePath: "/opt/euryphos/releases/v1.1.0-" + strings.Repeat("b", 12),
		PublishedVersion: "v1.1.0",
	}}
	inspection := existingOperationActivationTransactionInspection{
		CurrentPath: op.ExistingOperation.PublishedReleasePath, CurrentVersion:"v1.1.0",
		BinarySHA256: strings.Repeat("c",64), UnitSHA256:strings.Repeat("d",64),
		ConfigSHA256:strings.Repeat("e",64), LoadState:"loaded",
		ActiveState:"active", EnabledState:"enabled", MainPID:123,
		ProcessPath:op.ExistingOperation.PublishedReleasePath+"/euryphos-server",
		DatabaseSize:4096, DatabaseSHA256:strings.Repeat("f",64),
		DatabaseQuick:"ok", DatabaseVersion:14, APIHealth:"passed", UIHealth:"passed",
	}
	now:=preflightAt.Add(time.Minute)
	receipt,err:=activationReceiptFromVerifiedInspection(op,"candidate_release_active",inspection,now)
	if err!=nil{t.Fatal(err)}
	if receipt.State!="activated_running"||receipt.FailureReason!="none"||receipt.CurrentReleasePath!=op.ExistingOperation.PublishedReleasePath{
		t.Fatalf("unexpected active receipt: %#v",receipt)
	}
	inspection.ActiveState="inactive";inspection.MainPID=0;inspection.ProcessPath=""
	inspection.APIHealth="not_run";inspection.UIHealth="not_run"
	if _,err:=activationReceiptFromVerifiedInspection(op,"candidate_release_active",inspection,now);err==nil{
		t.Fatal("candidate-active reconciliation accepted an inactive service")
	}
	inspection.CurrentPath=baseline.PreviousReleasePath;inspection.CurrentVersion=baseline.PreviousReleaseVersion
	inspection.BinarySHA256=baseline.PreviousBinarySHA256;inspection.UnitSHA256=baseline.ServiceUnitSHA256
	inspection.ActiveState="active";inspection.MainPID=9;inspection.ProcessPath=baseline.PreviousReleasePath+"/euryphos-server"
	inspection.APIHealth="passed";inspection.UIHealth="passed"
	receipt,err=activationReceiptFromVerifiedInspection(op,"previous_release_restored",inspection,now)
	if err!=nil{t.Fatal(err)}
	if receipt.State!="rolled_back"||receipt.FailureReason!="reconciled_previous_release"{
		t.Fatalf("unexpected restored receipt: %#v",receipt)
	}
	if _,err:=activationReceiptFromVerifiedInspection(op,"mixed_or_unknown",inspection,now);err==nil{
		t.Fatal("mixed state was eligible for reconciliation")
	}
}

