package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPublishedReleaseDirectoryNameMatchesDebianInstaller(t *testing.T) {
	cases := []struct{ tag, digest, expected string }{
		{"v1.2.3", strings.Repeat("a",64), "v1.2.3-aaaaaaaaaaaa"},
		{"v1.2.3-rc.1", strings.Repeat("b",64), "v1.2.3-rc.1-bbbbbbbbbbbb"},
		{"v1.2.3+build.4", strings.Repeat("c",64), "v1.2.3_build.4-cccccccccccc"},
	}
	for _, test := range cases {
		if got:=existingOperationVersionDirectoryName(test.tag,test.digest);got!=test.expected {
			t.Errorf("version directory = %q, want %q",got,test.expected)
		}
	}
	if existingOperationVersionDirectoryName("invalid",strings.Repeat("d",64))!="" {
		t.Fatal("invalid version tag was accepted")
	}
}

func TestPublishedReleaseScriptIsInactiveAndVerifiesExactPayload(t *testing.T) {
	for _, required := range []string{
		"/opt/euryphos/releases", "/opt/euryphos/current", "readlink -f", "root:root:755", "install -o root -g root -m 0755",
		"install -o root -g root -m 0644", "sha256sum", "sync -f", "mv -Tn",
		"euryphos-server", "euryphos.service", "LICENSE", "VERSION",
	} {
		if !strings.Contains(existingOperationPublishReleaseScript,required) {
			t.Errorf("publication script is missing %q",required)
		}
	}
	for _, forbidden := range []string{
		"ln -s", "mv -Tf", "systemctl", "sqlite3", "/etc/euryphos",
		"restore-database", "rm -rf",
	} {
		if strings.Contains(existingOperationPublishReleaseScript,forbidden) {
			t.Errorf("non-activating publication script contains %q",forbidden)
		}
	}
}

func TestPublishedReleaseCommandUsesExactFourFileManifest(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	operation,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	if err=approveExistingDeploymentOperation(&operation,"root","APPROVE EURYPHOS OPERATION "+operation.ID,now.Add(time.Minute));err!=nil{t.Fatal(err)}
	preflightAt:=now.Add(2*time.Minute)
	offHost:=existingOperationOffHostFingerprint{SizeBytes:operation.BackupSizeBytes,SHA256:operation.BackupSHA256,Destination:operation.OffHostDestination}
	if err=recordExistingOperationPreflight(&operation,evidence,offHost,preflightAt);err!=nil{t.Fatal(err)}
	stagedAt:=preflightAt.Add(time.Second)
	operation.ExistingOperation.StagedAt=&stagedAt
	operation.ExistingOperation.StagedPreflightSHA256=operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.StagedPreflightAt=&preflightAt
	operation.ExistingOperation.StagedPath="/var/lib/euryphos/staging/"+operation.ID+"/"+evidence.AssetName
	operation.ExistingOperation.StagedSizeBytes=uint64(evidence.AssetSizeBytes)
	operation.ExistingOperation.StagedSHA256=evidence.AssetSHA256
	stageReceipt:=existingOperationStageReceipt{State:"created",Path:operation.ExistingOperation.StagedPath,SizeBytes:uint64(evidence.AssetSizeBytes),SHA256:evidence.AssetSHA256,StagedAt:stagedAt}
	operation.ExistingOperation.StagedReceiptSHA256,err=calculateExistingOperationStageReceiptDigest(operation,stageReceipt);if err!=nil{t.Fatal(err)}
	operation.Steps=append(operation.Steps,setupOperationStep{Name:"artifact_staging",Status:"succeeded",StartedAt:&preflightAt,FinishedAt:&stagedAt})
	payloadPreflightAt:=stagedAt.Add(time.Minute)
	if err=recordExistingOperationPreflight(&operation,evidence,offHost,payloadPreflightAt);err!=nil{t.Fatal(err)}
	files:=[]existingOperationPayloadFile{
		{Name:"euryphos-server",SizeBytes:100000,SHA256:strings.Repeat("1",64)},
		{Name:"euryphos.service",SizeBytes:2048,SHA256:strings.Repeat("2",64)},
		{Name:"LICENSE",SizeBytes:1024,SHA256:strings.Repeat("3",64)},
		{Name:"VERSION",SizeBytes:uint64(len(evidence.VersionTag)+1),SHA256:strings.Repeat("4",64)},
	}
	manifest,err:=calculateExistingOperationPayloadManifestDigest(files);if err!=nil{t.Fatal(err)}
	operation.ExistingOperation.PayloadPreflightSHA256=operation.ExistingOperation.PreflightSHA256
	operation.ExistingOperation.PayloadPreflightAt=&payloadPreflightAt
	operation.ExistingOperation.PayloadPreparedAt=&payloadPreflightAt
	operation.ExistingOperation.PayloadPath="/var/lib/euryphos/staging/"+operation.ID+"/payload"
	operation.ExistingOperation.PayloadVersion=evidence.VersionTag
	operation.ExistingOperation.PayloadManifestSHA256=manifest
	operation.ExistingOperation.PayloadReceiptSHA256=strings.Repeat("e",64)
	operation.Steps=append(operation.Steps,setupOperationStep{Name:"payload_preparation",Status:"succeeded",StartedAt:&stagedAt,FinishedAt:&payloadPreflightAt})
	command,err:=buildExistingOperationPublishReleaseCommandWithFiles(operation,files,strings.Repeat("f",16),true);if err!=nil{t.Fatal(err)}
	for _, expected := range []string{
		"sudo -n bash -s --",operation.ID,existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256),
		manifest,strconv.FormatUint(files[0].SizeBytes,10),files[0].SHA256,
		strconv.FormatUint(files[3].SizeBytes,10),files[3].SHA256,"EURYPHOS_PUBLISH_RELEASE",
	} {
		if !strings.Contains(command,expected){t.Errorf("publish command is missing %q",expected)}
	}
	if _,err:=buildExistingOperationPublishReleaseCommandWithFiles(operation,files[:3],strings.Repeat("f",16),true);err==nil {
		t.Fatal("incomplete payload file manifest was accepted")
	}
}


func TestPublishedReleaseInspectionScriptIsReadOnly(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	operation,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	files:=[]existingOperationPayloadFile{
		{Name:"euryphos-server",SizeBytes:100000,SHA256:strings.Repeat("1",64)},
		{Name:"euryphos.service",SizeBytes:2048,SHA256:strings.Repeat("2",64)},
		{Name:"LICENSE",SizeBytes:1024,SHA256:strings.Repeat("3",64)},
		{Name:"VERSION",SizeBytes:uint64(len(evidence.VersionTag)+1),SHA256:strings.Repeat("4",64)},
	}
	manifest,err:=calculateExistingOperationPayloadManifestDigest(files);if err!=nil{t.Fatal(err)}
	operation.ExistingOperation.PayloadManifestSHA256=manifest
	command,err:=buildExistingOperationInspectPublishedReleaseCommand(operation,files,true);if err!=nil{t.Fatal(err)}
	for _,required:=range []string{"sudo -n bash -s --","/opt/euryphos/current","readlink -f","root:root:755",evidence.VersionTag,manifest,"sha256sum","published","partial","conflict"}{
		if !strings.Contains(command,required){t.Errorf("read-only published release inspection is missing %q",required)}
	}
	for _,forbidden:=range []string{"install -d","mkdir","rm ","mv ","chmod","chown","ln -s","systemctl","sqlite3"}{
		if strings.Contains(existingOperationInspectPublishedReleaseScript,forbidden){t.Errorf("read-only published release inspection contains %q",forbidden)}
	}
}

func TestParsePublishedReleaseOutputBindsExactPathAndPayloadManifest(t *testing.T) {
	review,evidence,now:=existingOperationTestInputs(t)
	operation,err:=newExistingDeploymentOperation(review,evidence,now);if err!=nil{t.Fatal(err)}
	files:=[]existingOperationPayloadFile{
		{Name:"euryphos-server",SizeBytes:100000,SHA256:strings.Repeat("1",64)},
		{Name:"euryphos.service",SizeBytes:2048,SHA256:strings.Repeat("2",64)},
		{Name:"LICENSE",SizeBytes:1024,SHA256:strings.Repeat("3",64)},
		{Name:"VERSION",SizeBytes:uint64(len(evidence.VersionTag)+1),SHA256:strings.Repeat("4",64)},
	}
	manifest,err:=calculateExistingOperationPayloadManifestDigest(files);if err!=nil{t.Fatal(err)}
	operation.ExistingOperation.PayloadManifestSHA256=manifest
	dir:=existingOperationVersionDirectoryName(evidence.VersionTag,evidence.AssetSHA256)
	path:="/opt/euryphos/releases/"+dir
	output:="__EURYPHOS_PUBLISH_STATE__=created\\n"+
		"__EURYPHOS_PUBLISH_PATH__="+path+"\\n"+
		"__EURYPHOS_PUBLISH_VERSION__="+evidence.VersionTag+"\\n"+
		"__EURYPHOS_PUBLISH_MANIFEST_SHA256__="+manifest+"\\n"+
		"__EURYPHOS_PUBLISH_SERVER_SIZE__=100000\\n"+
		"__EURYPHOS_PUBLISH_SERVER_SHA256__="+strings.Repeat("1",64)+"\\n"+
		"__EURYPHOS_PUBLISH_SERVICE_SIZE__=2048\\n"+
		"__EURYPHOS_PUBLISH_SERVICE_SHA256__="+strings.Repeat("2",64)+"\\n"+
		"__EURYPHOS_PUBLISH_LICENSE_SIZE__=1024\\n"+
		"__EURYPHOS_PUBLISH_LICENSE_SHA256__="+strings.Repeat("3",64)+"\\n"+
		"__EURYPHOS_PUBLISH_VERSION_SIZE__="+strconv.Itoa(len(evidence.VersionTag)+1)+"\\n"+
		"__EURYPHOS_PUBLISH_VERSION_SHA256__="+strings.Repeat("4",64)+"\\n"
	receipt,err:=parseExistingOperationPublishedReleaseOutput(output,operation,now);if err!=nil{t.Fatal(err)}
	if receipt.Path!=path||receipt.VersionDirName!=dir||receipt.ManifestSHA256!=manifest{
		t.Fatalf("unexpected published release receipt: %+v",receipt)
	}
	bad:=strings.Replace(output,"__EURYPHOS_PUBLISH_PATH__="+path,"__EURYPHOS_PUBLISH_PATH__=/opt/euryphos/releases/attacker",1)
	if _,err:=parseExistingOperationPublishedReleaseOutput(bad,operation,now);err==nil{
		t.Fatal("published release path outside deterministic version directory was accepted")
	}
	bad=strings.Replace(output,"__EURYPHOS_PUBLISH_MANIFEST_SHA256__="+manifest,"__EURYPHOS_PUBLISH_MANIFEST_SHA256__="+strings.Repeat("f",64),1)
	if _,err:=parseExistingOperationPublishedReleaseOutput(bad,operation,now);err==nil{
		t.Fatal("different published payload manifest was accepted")
	}
}
