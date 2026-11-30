package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestActivationInspectionScriptIsReadOnlyAndBindsInstallerPaths(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	op,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	if err=approveExistingDeploymentOperation(&op,"root","APPROVE EURYPHOS OPERATION "+op.ID,now.Add(time.Minute));err!=nil{t.Fatal(err)}
	op.ExistingOperation.PublishedAt=ptrTime(now.Add(2*time.Minute))
	op.ExistingOperation.PublishedReleasePath="/opt/euryphos/releases/"+existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	op.ExistingOperation.PublishedVersionDirName=existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	op.ExistingOperation.PublishedVersion=evidence.VersionTag
	op.ExistingOperation.PublishedManifestSHA256=strings.Repeat("d",64)
	op.ExistingOperation.PublishedReceiptSHA256=strings.Repeat("e",64)
	cmd,err:=existingOperationActivationInspectCommand(op,false);if err!=nil{t.Fatal(err)}
	for _,required:=range []string{"current_link='/opt/euryphos/current'","/etc/systemd/system/euryphos.service","/etc/euryphos/euryphos.env","/var/lib/euryphos","systemctl show","readlink -f","sqlite3 -readonly","PRAGMA quick_check","PRAGMA foreign_key_check","sha256sum"}{
		if !strings.Contains(cmd,required){t.Errorf("activation inspection command is missing %q",required)}
	}
	for _,forbidden:=range []string{"systemctl stop","systemctl restart","systemctl start","ln -s","mv -Tf","sqlite3 \"$db_path\" \".backup","rm -","chmod ","chown "}{
		if strings.Contains(existingOperationActivationInspectScript,forbidden){t.Errorf("read-only activation inspection contains mutation %q",forbidden)}
	}
}

func TestParseExistingOperationActivationInspectionRequiresStableCompleteState(t *testing.T) {
	output:=activationInspectionTestOutput()
	parsed,err:=parseExistingOperationActivationInspection(output);if err!=nil{t.Fatal(err)}
	if parsed.ServiceActiveState!="active"||parsed.ServiceEnabledState!="enabled"||
		parsed.PreviousReleaseVersion!="v1.2.2"||parsed.DatabasePath!="/var/lib/euryphos/euryphos.db"||
		parsed.DatabaseWALSizeBytes!=0||parsed.SQLiteUserVersion!=4{
		t.Fatalf("unexpected activation inspection: %+v",parsed)
	}
	bad:=strings.Replace(output,"__EURYPHOS_ACTIVATION_SERVICE_ACTIVE__=active","__EURYPHOS_ACTIVATION_SERVICE_ACTIVE__=activating",1)
	if _,err:=parseExistingOperationActivationInspection(bad);err==nil{t.Fatal("transitional systemd state was accepted")}
	bad=strings.Replace(output,"__EURYPHOS_ACTIVATION_DB_SHA256__="+strings.Repeat("c",64),"__EURYPHOS_ACTIVATION_DB_SHA256__=bad",1)
	if _,err:=parseExistingOperationActivationInspection(bad);err==nil{t.Fatal("invalid database digest was accepted")}
}

func TestActivationBaselineMustMatchApprovedLiveIdentityAndPublication(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	op,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	if err=approveExistingDeploymentOperation(&op,"root","APPROVE EURYPHOS OPERATION "+op.ID,now.Add(time.Minute));err!=nil{t.Fatal(err)}
	op.ExistingOperation.PublishedAt=ptrTime(now.Add(2*time.Minute))
	op.ExistingOperation.PublishedReleasePath="/opt/euryphos/releases/"+existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	op.ExistingOperation.PublishedVersionDirName=existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	op.ExistingOperation.PublishedVersion=evidence.VersionTag
	op.ExistingOperation.PublishedManifestSHA256=strings.Repeat("d",64)
	op.ExistingOperation.PublishedReceiptSHA256=strings.Repeat("e",64)
	op.ExistingOperation.PublishedPreflightSHA256=strings.Repeat("f",64)
	op.ExistingOperation.PublishedPreflightAt=ptrTime(now.Add(time.Minute+time.Second))
	op.ExistingOperation.PreflightSHA256=strings.Repeat("f",64)
	op.ExistingOperation.PreflightAt=ptrTime(now.Add(2*time.Minute+30*time.Second))
	op.Steps=append(op.Steps,setupOperationStep{Name:"release_publication",Status:"succeeded",StartedAt:ptrTime(now.Add(time.Minute)),FinishedAt:op.ExistingOperation.PublishedAt})
	// The baseline's live identity must match the review's exact release version,
	// executable digest and DB path. Use the same digest construction as production.
	livePayload:=struct{
		InstalledReleaseVersion string `json:"installed_release_version"`
		InstalledBinarySHA256 string `json:"installed_binary_sha256"`
		DatabasePath string `json:"database_path"`
	}{InstalledReleaseVersion:"v1.2.2",InstalledBinarySHA256:strings.Repeat("9",64),DatabasePath:"/var/lib/euryphos/euryphos.db"}
	raw,_:=json.Marshal(livePayload);sum:=sha256.Sum256(raw);op.LiveIdentitySHA256=hex.EncodeToString(sum[:])
	inspection:=existingOperationActivationInspection{
		PreviousReleasePath:"/opt/euryphos/releases/v1.2.2-"+strings.Repeat("9",12),
		PreviousReleaseVersion:"v1.2.2",PreviousBinarySize:1024,PreviousBinarySHA256:strings.Repeat("9",64),
		ServiceLoadState:"loaded",ServiceActiveState:"active",ServiceEnabledState:"enabled",ServiceMainPID:123,
		ServiceUnitSHA256:strings.Repeat("1",64),ConfigSHA256:strings.Repeat("2",64),
		DatabasePath:"/var/lib/euryphos/euryphos.db",DatabaseSizeBytes:8192,DatabaseSHA256:strings.Repeat("3",64),
		SQLiteUserVersion:4,
		TargetReleasePath:op.ExistingOperation.PublishedReleasePath,
		TargetReleaseVersion:op.ExistingOperation.PublishedVersion,
		TargetReleaseManifest:op.ExistingOperation.PublishedManifestSHA256,
	}
	baseline,err:=buildExistingOperationActivationBaseline(op,inspection,now.Add(4*time.Minute));if err!=nil{t.Fatal(err)}
	digest,err:=calculateExistingOperationActivationBaselineDigest(op,baseline);if err!=nil{t.Fatal(err)}
	if digest!=baseline.Digest||baseline.TargetReleasePath!=op.ExistingOperation.PublishedReleasePath{t.Fatal("activation baseline digest or target release binding is invalid")}
	inspection.ServiceActiveState="activating"
	if _,err:=buildExistingOperationActivationBaseline(op,inspection,now.Add(4*time.Minute));err==nil{t.Fatal("transitional service state was accepted")}
}

func activationInspectionTestOutput() string {
	return "__EURYPHOS_ACTIVATION_PREVIOUS_PATH__=/opt/euryphos/releases/v1.2.2-"+strings.Repeat("9",12)+"\n"+
		"__EURYPHOS_ACTIVATION_PREVIOUS_VERSION__=v1.2.2\n"+
		"__EURYPHOS_ACTIVATION_PREVIOUS_BINARY_SIZE__=1024\n"+
		"__EURYPHOS_ACTIVATION_PREVIOUS_BINARY_SHA256__="+strings.Repeat("a",64)+"\n"+
		"__EURYPHOS_ACTIVATION_SERVICE_LOAD__=loaded\n"+
		"__EURYPHOS_ACTIVATION_SERVICE_ACTIVE__=active\n"+
		"__EURYPHOS_ACTIVATION_SERVICE_ENABLED__=enabled\n"+
		"__EURYPHOS_ACTIVATION_SERVICE_PID__=123\n"+
		"__EURYPHOS_ACTIVATION_UNIT_SHA256__="+strings.Repeat("b",64)+"\n"+
		"__EURYPHOS_ACTIVATION_CONFIG_SHA256__="+strings.Repeat("c",64)+"\n"+
		"__EURYPHOS_ACTIVATION_DB_PATH__=/var/lib/euryphos/euryphos.db\n"+
		"__EURYPHOS_ACTIVATION_DB_SIZE__=8192\n"+
		"__EURYPHOS_ACTIVATION_DB_SHA256__="+strings.Repeat("c",64)+"\n"+
		"__EURYPHOS_ACTIVATION_WAL_SIZE__=0\n"+
		"__EURYPHOS_ACTIVATION_WAL_SHA256__=\n"+
		"__EURYPHOS_ACTIVATION_SHM_SIZE__=0\n"+
		"__EURYPHOS_ACTIVATION_SHM_SHA256__=\n"+
		"__EURYPHOS_ACTIVATION_SQLITE_USER_VERSION__=4\n"+
		"__EURYPHOS_ACTIVATION_TARGET_RELEASE_PATH__=/opt/euryphos/releases/v1.2.3-"+strings.Repeat("2",12)+"\n"+
		"__EURYPHOS_ACTIVATION_TARGET_RELEASE_VERSION__=v1.2.3\n"+
		"__EURYPHOS_ACTIVATION_TARGET_RELEASE_MANIFEST__="+strings.Repeat("d",64)+"\n"
}

func ptrTime(v time.Time) *time.Time { return &v }

