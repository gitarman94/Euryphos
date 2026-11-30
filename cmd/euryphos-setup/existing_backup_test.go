package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestExistingDatabaseBackupNameIsDeterministicAndSafe(t *testing.T) {
	op := setupOperation{
		ID:        "0123456789abcdef0123456789abcdef",
		CreatedAt: time.Date(2026, 11, 30, 18, 42, 7, 0, time.FixedZone("local", -5*60*60)),
	}
	first, err := existingDatabaseBackupName(op)
	if err != nil {
		t.Fatal(err)
	}
	second, err := existingDatabaseBackupName(op)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || first != "euryphos-backup-20261130T234207Z-01234567.sqlite" {
		t.Fatalf("backup name is not deterministic UTC output: %q / %q", first, second)
	}
	op.ID = "../etc/passwd"
	if _, err := existingDatabaseBackupName(op); err == nil {
		t.Fatal("unsafe review ID must not become a backup path")
	}
}

func TestExistingDatabaseBackupCommandUsesFixedPathsAndVerification(t *testing.T) {
	name := "euryphos-backup-20261130T234207Z-01234567.sqlite"
	for _, useSudo := range []bool{false, true} {
		command, err := existingDatabaseBackupCommand(name, useSudo)
		if err != nil {
			t.Fatal(err)
		}
		for _, required := range []string{
			"data_dir='/var/lib/euryphos'",
			`backup_dir="$data_dir/backups"`,
			"euryphos:euryphos",
			"readlink -f",
			"${db_path}-wal",
			"source_bytes=$((db_size + wal_size))",
			"/etc/euryphos/euryphos.env",
			"sqlite3",
			`sqlite3 -readonly "$db_path"`,
			".backup",
			"PRAGMA quick_check",
			"PRAGMA foreign_key_check",
			"schema_migrations",
			"users WHERE role='admin' AND disabled=0",
			"users WHERE is_primary=1 AND role='admin' AND disabled=0",
			"root:euryphos",
			"chmod 0640",
			"sha256sum",
			"ln --",
			"stat -c",
		} {
			if !strings.Contains(command, required) {
				t.Fatalf("backup command is missing required safeguard %q", required)
			}
		}
		for _, forbidden := range []string{
			"systemctl stop", "systemctl restart", "systemctl start",
			"VACUUM", "UPDATE ", "DELETE ", "INSERT ", "DROP TABLE",
			"rm -f -- \"$db_path\"",
		} {
			if strings.Contains(command, forbidden) {
				t.Fatalf("backup command contains forbidden service/database mutation %q", forbidden)
			}
		}
		if useSudo && !strings.HasPrefix(command, "sudo -n bash -s -- "+name) {
			t.Fatalf("privileged backup command does not use non-interactive sudo: %q", command[:40])
		}
	}
	if _, err := existingDatabaseBackupCommand("../../etc/passwd", true); err == nil {
		t.Fatal("backup command must reject a path-like name")
	}
}

func TestParseExistingBackupOutput(t *testing.T) {
	name := "euryphos-backup-20261130T234207Z-01234567.sqlite"
	output := "__EURYPHOS_BACKUP_NAME__=" + name + "\n" +
		"__EURYPHOS_BACKUP_SIZE__=104857600\n" +
		"__EURYPHOS_BACKUP_SHA256__=" + strings.Repeat("a", 64) + "\n"
	got, err := parseExistingBackupOutput(output, name)
	if err != nil {
		t.Fatalf("parse remote backup result: %v", err)
	}
	if got.Name != name || got.SizeBytes != 104857600 ||
		got.SHA256 != strings.Repeat("a", 64) ||
		got.Location != "/var/lib/euryphos/backups/"+name {
		t.Fatalf("unexpected backup metadata: %+v", got)
	}
}

func TestParseExistingBackupOutputRejectsMalformedOrAmbiguousResults(t *testing.T) {
	name := "euryphos-backup-20261130T234207Z-01234567.sqlite"
	valid := "__EURYPHOS_BACKUP_NAME__=" + name + "\n" +
		"__EURYPHOS_BACKUP_SIZE__=104857600\n" +
		"__EURYPHOS_BACKUP_SHA256__=" + strings.Repeat("a", 64) + "\n"
	cases := []struct {
		name string
		output string
	}{
		{name: "missing checksum", output: strings.ReplaceAll(valid, "__EURYPHOS_BACKUP_SHA256__="+strings.Repeat("a",64)+"\n", "")},
		{name: "duplicate size", output: valid + "__EURYPHOS_BACKUP_SIZE__=1\n"},
		{name: "zero size", output: strings.ReplaceAll(valid, "104857600", "0")},
		{name: "wrong file name", output: strings.ReplaceAll(valid, name, "euryphos-backup-20261130T234208Z-01234567.sqlite")},
		{name: "invalid checksum", output: strings.ReplaceAll(valid, strings.Repeat("a",64), "bad")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseExistingBackupOutput(test.output, name); err == nil {
				t.Fatal("expected malformed backup result to be rejected")
			}
		})
	}
	if _, err := parseExistingBackupOutput(valid, "../backup.sqlite"); err == nil {
		t.Fatal("unsafe expected backup name must be rejected")
	}
}

func TestExistingBackupHeadroomCalculation(t *testing.T) {
	databaseSize := uint64(1024 * 1024 * 1024)
	required, ok := existingBackupRequiredFreeBytes(databaseSize)
	if !ok || required != databaseSize+databaseSize/10 {
		t.Fatalf("required free bytes = %d, ok=%v", required, ok)
	}
	small, ok := existingBackupRequiredFreeBytes(1024)
	if !ok || small != 64*1024*1024+1024 {
		t.Fatalf("minimum recovery headroom = %d, ok=%v", small, ok)
	}
	if _, ok := existingBackupRequiredFreeBytes(0); ok {
		t.Fatal("zero-sized database must not pass backup headroom")
	}
	if _, ok := existingBackupRequiredFreeBytes(^uint64(0)); ok {
		t.Fatal("overflow must not pass backup headroom")
	}
	inspection := existingLiveInspection{
		DatabaseSizeBytes: 1000,
		Storage: []existingLiveStorage{{Path: "/var/lib/euryphos", Status: "passed", FreeBytes: 64*1024*1024 + 1000}},
	}
	if existingBackupHasHeadroom(inspection) {
		t.Fatal("free space equal to required backup headroom must fail closed")
	}
	inspection.Storage[0].FreeBytes++
	if !existingBackupHasHeadroom(inspection) {
		t.Fatal("free space above required backup headroom should pass")
	}
}

func TestExistingBackupEndpointRequiresPersistedReviewAndVerifiedSSHTarget(t *testing.T) {
	journal, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := &setupApp{token: "local-token", journal: journal}
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: time.Now().UTC(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{
			Host: "debian01.example.test", Port: 22, Username: "root",
			Fingerprint: "SHA256:verified-host-key",
		},
	}
	if err := journal.upsert(newExistingReviewOperation(plan)); err != nil {
		t.Fatalf("persist review: %v", err)
	}
	handler := app.localOnly(app.requireLocalToken(app.createExistingDeploymentBackup))
	request := httptest.NewRequest(http.MethodPost, "/api/create-existing-deployment-backup",
		strings.NewReader(`{"review_id":"`+plan.ID+`","digest":"`+strings.Repeat("1",64)+`"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("mismatched review digest status = %d, want %d", recorder.Code, http.StatusConflict)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/create-existing-deployment-backup",
		strings.NewReader(`{"review_id":"`+plan.ID+`","digest":"`+plan.Digest+`"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("missing verified SSH target status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	if app.target != nil {
		t.Fatal("backup endpoint must not create a connection or execute a remote command when no target is connected")
	}
}

func TestExistingBackupEndpointRefusesWhenJournalUnavailable(t *testing.T) {
	app := &setupApp{token: "local-token"}
	handler := app.localOnly(app.requireLocalToken(app.createExistingDeploymentBackup))
	request := httptest.NewRequest(http.MethodPost, "/api/create-existing-deployment-backup",
		strings.NewReader(`{"review_id":"`+strings.Repeat("e",32)+`","digest":"`+strings.Repeat("f",64)+`"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing journal status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}


func offHostTestReview(t *testing.T, backup []byte) (*setupJournalStore, setupOperation) {
	t.Helper()
	store, err := openSetupJournalStoreAt(t.TempDir())
	if err != nil {
		t.Fatalf("open journal: %v", err)
	}
	sum := sha256.Sum256(backup)
	plan := existingDeploymentPlan{
		ID: strings.Repeat("e", 32),
		Digest: strings.Repeat("f", 64),
		GeneratedAt: testTime(),
		OperationLabel: "Master upgrade readiness review",
		DeploymentProfile: "single-node-sqlite",
		ManifestSHA256: strings.Repeat("a", 64),
		LiveIdentitySHA256: strings.Repeat("b", 64),
		Readiness: "reviewable_profile",
		Target: setupOperationTarget{Host:"debian01.example.test",Port:22,Username:"root",Fingerprint:"SHA256:verified-host-key"},
	}
	op := newExistingReviewOperation(plan)
	op.BackupName = "euryphos-backup-20261130T120000Z-eeeeeeee.sqlite"
	op.BackupSHA256 = hex.EncodeToString(sum[:])
	op.BackupSizeBytes = uint64(len(backup))
	for i := range op.Steps {
		if op.Steps[i].Name == "recovery_backup" {
			op.Steps[i].Status = "succeeded"
			finished := testTime()
			op.Steps[i].FinishedAt = &finished
			op.Steps[i].Detail = "Verified same-host test snapshot."
		}
	}
	if err := store.upsert(op); err != nil {
		t.Fatalf("persist review with same-host backup: %v", err)
	}
	return store, op
}

func TestConfirmExistingBackupOffHostCopyPersistsExactFileFingerprint(t *testing.T) {
	fileBytes := []byte("verified SQLite backup bytes for test")
	store, op := offHostTestReview(t, fileBytes)
	app := &setupApp{token:"local-token",journal:store}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("destination","Off-site encrypted backup vault"); err != nil { t.Fatal(err) }
	part,err:=writer.CreateFormFile("backup_file",op.BackupName)
	if err!=nil { t.Fatal(err) }
	if _,err:=part.Write(fileBytes);err!=nil { t.Fatal(err) }
	if err:=writer.Close();err!=nil { t.Fatal(err) }
	request:=httptest.NewRequest(http.MethodPost,
		"/api/confirm-existing-backup-copy?review_id="+op.ID+"&digest="+op.PlanDigest,&body)
	request.RemoteAddr="127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token","local-token")
	request.Header.Set("Content-Type",writer.FormDataContentType())
	recorder:=httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.confirmExistingBackupOffHostCopy)).ServeHTTP(recorder,request)
	if recorder.Code!=http.StatusOK {
		t.Fatalf("off-host copy verification status=%d body=%s",recorder.Code,recorder.Body.String())
	}
	var response map[string]any
	if err:=json.Unmarshal(recorder.Body.Bytes(),&response);err!=nil { t.Fatal(err) }
	if response["destination_location_independently_verified"]!=false {
		t.Fatal("endpoint must disclose that the supplied destination label is not independently verified")
	}
	saved:=store.list()[0]
	if saved.OffHostVerifiedAt==nil || saved.OffHostSHA256!=op.BackupSHA256 ||
		saved.OffHostSizeBytes!=op.BackupSizeBytes || saved.OffHostDestination!="Off-site encrypted backup vault" {
		t.Fatalf("off-host file fingerprint was not persisted: %+v",saved)
	}
	found:=false
	for _,step:=range saved.Steps {
		if step.Name=="offhost_copy_verification" && step.Status=="succeeded" { found=true }
	}
	if !found { t.Fatalf("off-host verification step did not succeed: %+v",saved.Steps) }
}

func TestConfirmExistingBackupOffHostCopyRejectsMismatchedFile(t *testing.T) {
	expected:=[]byte("expected verified snapshot")
	store,op:=offHostTestReview(t,expected)
	app:=&setupApp{token:"local-token",journal:store}
	var body bytes.Buffer
	writer:=multipart.NewWriter(&body)
	_ = writer.WriteField("destination","Remote backup vault")
	part,_:=writer.CreateFormFile("backup_file",op.BackupName)
	_,_=part.Write([]byte("different file bytes"))
	_ = writer.Close()
	request:=httptest.NewRequest(http.MethodPost,
		"/api/confirm-existing-backup-copy?review_id="+op.ID+"&digest="+op.PlanDigest,&body)
	request.RemoteAddr="127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token","local-token")
	request.Header.Set("Content-Type",writer.FormDataContentType())
	recorder:=httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.confirmExistingBackupOffHostCopy)).ServeHTTP(recorder,request)
	if recorder.Code!=http.StatusConflict {
		t.Fatalf("mismatched file status=%d, want conflict; body=%s",recorder.Code,recorder.Body.String())
	}
	saved:=store.list()[0]
	if saved.OffHostVerifiedAt!=nil || saved.OffHostSHA256!="" {
		t.Fatalf("mismatched downloaded file was persisted as verified: %+v",saved)
	}
}

func TestConfirmExistingBackupOffHostCopyRejectsWrongFilename(t *testing.T) {
	fileBytes:=[]byte("verified SQLite backup bytes")
	store,op:=offHostTestReview(t,fileBytes)
	app:=&setupApp{token:"local-token",journal:store}
	var body bytes.Buffer
	writer:=multipart.NewWriter(&body)
	_ = writer.WriteField("destination","Off-site backup vault")
	part,err:=writer.CreateFormFile("backup_file","renamed-backup.sqlite")
	if err!=nil { t.Fatal(err) }
	_,_=part.Write(fileBytes)
	_ = writer.Close()
	request:=httptest.NewRequest(http.MethodPost,
		"/api/confirm-existing-backup-copy?review_id="+op.ID+"&digest="+op.PlanDigest,&body)
	request.RemoteAddr="127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token","local-token")
	request.Header.Set("Content-Type",writer.FormDataContentType())
	recorder:=httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.confirmExistingBackupOffHostCopy)).ServeHTTP(recorder,request)
	if recorder.Code!=http.StatusConflict {
		t.Fatalf("wrong filename status=%d, want conflict; body=%s",recorder.Code,recorder.Body.String())
	}
	if saved:=store.list()[0]; saved.OffHostVerifiedAt!=nil {
		t.Fatalf("wrong filename was persisted as verified: %+v",saved)
	}
}

func TestValidOffHostDestinationLabel(t *testing.T) {
	for _,value:=range []string{"Encrypted backup vault","NAS backup share","S3 cold-storage bucket"} {
		if !validOffHostDestinationLabel(value) { t.Errorf("valid destination label rejected: %q",value) }
	}
	for _,value:=range []string{"","  ","ab",strings.Repeat("x",129),"line one\nline two","bad\x00label"} {
		if validOffHostDestinationLabel(value) { t.Errorf("invalid destination label accepted: %q",value) }
	}
}

func TestExistingBackupScriptShellSyntax(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable; script syntax is validated in Linux CI")
	}
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(existingBackupScript)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("existing backup script is not valid Bash: %v: %s", err, output)
	}
}
