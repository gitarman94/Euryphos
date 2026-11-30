package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"strconv"
	"testing"
	"time"
)

func TestFinalRollbackBackupScriptRequiresStoppedServiceAndMatchesBaseline(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	op,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	if err=approveExistingDeploymentOperation(&op,"root","APPROVE EURYPHOS OPERATION "+op.ID,now.Add(time.Minute));err!=nil{t.Fatal(err)}
	baseline:=prepareFinalBackupPublishedFixture(&op,evidence,now)
	op.ExistingOperation.PreflightAt=ptrTime(now.Add(time.Minute+30*time.Second))
	op.ExistingOperation.PreflightSHA256=baseline.PreflightSHA256
	baseline.Digest=""
	baselineDigest,err:=calculateExistingOperationActivationBaselineDigest(op,baseline);if err!=nil{t.Fatal(err)}
	baseline.Digest=baselineDigest
	op.ExistingOperation.ActivationBaseline=&baseline
	op.Steps=append(op.Steps,
		setupOperationStep{Name:"activation_preflight",Status:"succeeded",StartedAt:ptrTime(now.Add(time.Minute+31*time.Second)),FinishedAt:ptrTime(now.Add(2*time.Minute))},
		setupOperationStep{Name:"service_quiescence",Status:"succeeded",StartedAt:ptrTime(now.Add(2*time.Minute+5*time.Second)),FinishedAt:ptrTime(now.Add(2*time.Minute+30*time.Second)),Detail:"Test-only verified service quiescence."},
	)
	op.ExistingOperation.ServiceQuiescedAt=ptrTime(now.Add(2*time.Minute+30*time.Second))
	op.ExistingOperation.ServiceQuiescenceMode="stopped_active"
	op.ExistingOperation.ServiceQuiescenceReceiptSHA256=strings.Repeat("6",64)
	rollbackInputsAt:=now.Add(2*time.Minute+45*time.Second)
	op.ExistingOperation.RollbackInputsAt=&rollbackInputsAt
	op.ExistingOperation.RollbackInputsPath="/var/lib/euryphos/staging/"+op.ID+"/rollback-inputs"
	op.ExistingOperation.RollbackInputsUnitSizeBytes=2048
	op.ExistingOperation.RollbackInputsUnitSHA256=baseline.ServiceUnitSHA256
	op.ExistingOperation.RollbackInputsConfigSizeBytes=4096
	op.ExistingOperation.RollbackInputsConfigSHA256=baseline.ConfigSHA256
	op.ExistingOperation.RollbackInputsReceiptSHA256=strings.Repeat("b",64)
	op.Steps=append(op.Steps,setupOperationStep{
		Name:"rollback_inputs_capture",Status:"succeeded",
		StartedAt:ptrTime(now.Add(2*time.Minute+40*time.Second)),FinishedAt:&rollbackInputsAt,
		Detail:"Test-only exact unit/config rollback inputs.",
	})
	name,err:=existingOperationFinalBackupName(op,now.Add(3*time.Minute));if err!=nil{t.Fatal(err)}
	command,err:=existingOperationFinalBackupCommand(op,name,true);if err!=nil{t.Fatal(err)}
	for _,required:=range []string{"ActiveState","inactive","MainPID","/opt/euryphos/current","/etc/systemd/system/euryphos.service","/etc/euryphos/euryphos.env",`backup_dir="$data_root/backups"`,"root:euryphos:640:1","sqlite3 -readonly",".backup","PRAGMA quick_check","PRAGMA foreign_key_check","PRAGMA user_version","is_primary=1","sync -f"}{
		if !strings.Contains(command,required){t.Errorf("final rollback snapshot script is missing %q",required)}
	}
	for _,forbidden:=range []string{"systemctl stop","systemctl start","systemctl restart","ln -s","mv -Tf","rm -rf","PRAGMA journal_mode","UPDATE ","DELETE "}{
		if strings.Contains(existingOperationFinalBackupScript,forbidden){t.Errorf("final rollback snapshot contains forbidden mutation %q",forbidden)}
	}
}

func TestFinalRollbackBackupNameAndParserBindOperationBaseline(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	op,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	if err=approveExistingDeploymentOperation(&op,"root","APPROVE EURYPHOS OPERATION "+op.ID,now.Add(time.Minute));err!=nil{t.Fatal(err)}
	baseline:=prepareFinalBackupPublishedFixture(&op,evidence,now)
	baseline.Digest=""
	digest,err:=calculateExistingOperationActivationBaselineDigest(op,baseline);if err!=nil{t.Fatal(err)}
	baseline.Digest=digest
	op.ExistingOperation.ActivationBaseline=&baseline
	at:=now.Add(3*time.Minute)
	name,err:=existingOperationFinalBackupName(op,at);if err!=nil{t.Fatal(err)}
	output:="__EURYPHOS_FINAL_BACKUP_STATE__=created\n"+
		"__EURYPHOS_FINAL_BACKUP_NAME__="+name+"\n"+
		"__EURYPHOS_FINAL_BACKUP_PATH__=/var/lib/euryphos/backups/"+name+"\n"+
		"__EURYPHOS_FINAL_BACKUP_SIZE__=8192\n"+
		"__EURYPHOS_FINAL_BACKUP_SHA256__="+strings.Repeat("a",64)+"\n"+
		"__EURYPHOS_FINAL_BACKUP_USER_VERSION__="+strconv.FormatUint(baseline.SQLiteUserVersion,10)+"\n"
	receipt,err:=parseExistingOperationFinalBackupOutput(output,op,name,at);if err!=nil{t.Fatal(err)}
	receiptDigest,err:=calculateExistingOperationFinalBackupReceiptDigest(op,receipt);if err!=nil{t.Fatal(err)}
	receipt.ReceiptSHA256=receiptDigest
	if receipt.Name!=name||receipt.UserVersion!=baseline.SQLiteUserVersion||receipt.ReceiptSHA256==""{t.Fatal("final rollback snapshot receipt does not bind its baseline")}
	bad:=strings.Replace(output,"__EURYPHOS_FINAL_BACKUP_PATH__=/var/lib/euryphos/backups/"+name,"__EURYPHOS_FINAL_BACKUP_PATH__=/tmp/"+name,1)
	if _,err:=parseExistingOperationFinalBackupOutput(bad,op,name,at);err==nil{t.Fatal("snapshot path outside backup directory was accepted")}
}

func activationBaselineFixture(op setupOperation,at time.Time) existingOperationActivationBaseline {
	record:=op.ExistingOperation
	return existingOperationActivationBaseline{
		CapturedAt:at.UTC(),
		TargetReleasePath:record.PublishedReleasePath,
		TargetReleaseVersion:record.PublishedVersion,
		TargetReleaseManifest:record.PublishedManifestSHA256,
		PreviousReleasePath:"/opt/euryphos/releases/v1.0.0-"+strings.Repeat("9",12),
		PreviousReleaseVersion:"v1.0.0",
		PreviousBinarySize:1024,
		PreviousBinarySHA256:strings.Repeat("b",64),
		ServiceLoadState:"loaded",ServiceActiveState:"active",ServiceEnabledState:"enabled",ServiceMainPID:1,
		ServiceUnitSHA256:strings.Repeat("c",64),ConfigSHA256:strings.Repeat("d",64),
		DatabasePath:"/var/lib/euryphos/euryphos.db",DatabaseSizeBytes:8192,DatabaseSHA256:strings.Repeat("e",64),
		SQLiteUserVersion:4,
		PreflightSHA256:strings.Repeat("f",64),PreflightAt:at.Add(-time.Second),
		Digest:strings.Repeat("1",64),
	}
}

func prepareFinalBackupPublishedFixture(op *setupOperation,evidence setupReleaseVerificationEvidence,now time.Time) existingOperationActivationBaseline {
	record:=op.ExistingOperation
	publishedAt:=now.Add(90*time.Second)
	record.PublishedAt=&publishedAt
	record.PublishedReleasePath="/opt/euryphos/releases/"+existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	record.PublishedVersionDirName=existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	record.PublishedVersion=evidence.VersionTag
	record.PublishedManifestSHA256=strings.Repeat("d",64)
	record.PublishedReceiptSHA256=strings.Repeat("e",64)
	op.Steps=append(op.Steps,setupOperationStep{
		Name:"release_publication",Status:"succeeded",
		StartedAt:ptrTime(now.Add(time.Minute)),FinishedAt:&publishedAt,
	})
	baseline:=activationBaselineFixture(*op,now.Add(2*time.Minute))
	livePayload:=struct{
		InstalledReleaseVersion string `json:"installed_release_version"`
		InstalledBinarySHA256 string `json:"installed_binary_sha256"`
		DatabasePath string `json:"database_path"`
	}{
		InstalledReleaseVersion:baseline.PreviousReleaseVersion,
		InstalledBinarySHA256:strings.ToLower(baseline.PreviousBinarySHA256),
		DatabasePath:baseline.DatabasePath,
	}
	encoded,err:=json.Marshal(livePayload)
	if err!=nil{panic(err)}
	sum:=sha256.Sum256(encoded)
	op.LiveIdentitySHA256=hex.EncodeToString(sum[:])
	return baseline
}
