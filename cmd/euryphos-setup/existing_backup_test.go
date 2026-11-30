package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
	"net/http"
	"net/http/httptest"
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
			"/var/lib/euryphos/backups",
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
	required, ok := existingBackupRequiredFreeBytes(1024 * 1024 * 1024)
	if !ok || required != 1024*1024*1024+1024*1024*102 {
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

func TestExistingBackupHeadroomCalculation(t *testing.T) {
	required, ok := existingBackupRequiredFreeBytes(1024 * 1024 * 1024)
	if !ok || required != 1024*1024*1024+1024*1024*102 {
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
