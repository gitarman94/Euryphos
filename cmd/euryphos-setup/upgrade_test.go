package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validUpgradeBaseline() upgradeBaseline {
	inspection := validRepairInspection()
	return upgradeBaseline{
		Inspection: inspection,
		ReleasePath: "/opt/euryphos/releases/main-0123456789ab-abcdef123456",
		ReleaseVersion: inspection.InstalledVersion,
		DatabasePath: "/var/lib/euryphos/euryphos.db",
		DatabaseCheck: "ok",
		DatabaseSchemaVersion: 14,
		TargetSchemaVersion: 14,
		BuildGoVersion: "go1.23.0",
		ServiceEnabled: "enabled",
	}
}

func TestValidateUpgradeBaselineRequiresVerifiedSingleNodeSQLite(t *testing.T) {
	base := validUpgradeBaseline()
	if err := validateUpgradeBaseline(base); err != nil {
		t.Fatalf("valid upgrade baseline rejected: %v", err)
	}
	tests := []struct {
		name string
		change func(*upgradeBaseline)
	}{
		{"unknown release marker", func(v *upgradeBaseline) { v.ReleaseVersion = "unknown" }},
		{"release outside managed root", func(v *upgradeBaseline) { v.ReleasePath = "/tmp/euryphos-server" }},
		{"release path traversal", func(v *upgradeBaseline) { v.ReleasePath = "/opt/euryphos/releases/../current" }},
		{"database outside data root", func(v *upgradeBaseline) { v.DatabasePath = "/tmp/euryphos.db" }},
		{"database path traversal", func(v *upgradeBaseline) { v.DatabasePath = "/var/lib/euryphos/../other/db" }},
		{"failed SQLite integrity", func(v *upgradeBaseline) { v.DatabaseCheck = "malformed" }},
		{"unsupported systemd enablement", func(v *upgradeBaseline) { v.ServiceEnabled = "masked" }},
		{"identity mismatch", func(v *upgradeBaseline) { v.Inspection.TargetMatchesMaster = false }},
		{"multiple nodes", func(v *upgradeBaseline) { v.Inspection.Manifest.Nodes = append(v.Inspection.Manifest.Nodes, v.Inspection.Manifest.Nodes[0]) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := base
			value.Inspection = cloneRepairInspection(t, base.Inspection)
			test.change(&value)
			if err := validateUpgradeBaseline(value); err == nil {
				t.Fatal("unsafe upgrade baseline was accepted")
			}
		})
	}
}

func TestSameUpgradeBaselineRejectsReleaseDatabaseAndServiceDrift(t *testing.T) {
	base := validUpgradeBaseline()
	if err := sameUpgradeBaseline(base, base); err != nil {
		t.Fatalf("unchanged baseline rejected: %v", err)
	}
	tests := []struct {
		name string
		change func(*upgradeBaseline)
	}{
		{"release path", func(v *upgradeBaseline) { v.ReleasePath += "-other" }},
		{"release version", func(v *upgradeBaseline) { v.ReleaseVersion = "main-deadbeefdead" }},
		{"database path", func(v *upgradeBaseline) { v.DatabasePath = "/var/lib/euryphos/other.db" }},
		{"database integrity", func(v *upgradeBaseline) { v.DatabaseCheck = "not-ok" }},
		{"service enablement", func(v *upgradeBaseline) { v.ServiceEnabled = "disabled" }},
		{"listener", func(v *upgradeBaseline) { v.Inspection.APIListen = ":81" }},
		{"manifest component", func(v *upgradeBaseline) { v.Inspection.Manifest.Nodes[0].Components[0].Version = "main-deadbeefdead" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := base
			current.Inspection = cloneRepairInspection(t, base.Inspection)
			test.change(&current)
			if err := sameUpgradeBaseline(base, current); err == nil {
				t.Fatal("baseline drift was accepted")
			}
		})
	}
}

func TestUpgradeFactsCommandIsReadOnlyAndValidatesSQLite(t *testing.T) {
	command := buildUpgradeFactsCommand(false)
	for _, required := range []string{
		"readlink -e", "/opt/euryphos/releases/", "EURYPHOS_UPGRADE_RELEASE",
		"EURYPHOS_UPGRADE_VERSION", "EURYPHOS_UPGRADE_DATABASE",
		"test -s \"$db_path\"", "sqlite3 -readonly", "PRAGMA quick_check", "systemctl show",
		"systemctl is-enabled",
	} {
		if !strings.Contains(command, required) {
			t.Fatalf("read-only upgrade inspection is missing %q", required)
		}
	}
	for _, forbidden := range []string{"apt-get", "systemctl stop", "systemctl restart", "systemctl enable", "mv ", "rm "} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("read-only upgrade inspection contains mutating command %q", forbidden)
		}
	}
	sudoCommand := buildUpgradeFactsCommand(true)
	if !strings.HasPrefix(sudoCommand, "sudo -n sh -c ") {
		t.Fatal("sudo target must run upgrade facts through non-interactive sudo")
	}
}

func TestParseUpgradeHostFactsRequiresCompleteUniqueMarkers(t *testing.T) {
	output := "__EURYPHOS_UPGRADE_RELEASE__=/opt/euryphos/releases/r1\n" +
		"__EURYPHOS_UPGRADE_VERSION__=v1.2.3\n" +
		"__EURYPHOS_UPGRADE_DATABASE__=/var/lib/euryphos/euryphos.db\n" +
		"__EURYPHOS_UPGRADE_DATABASE_CHECK__=ok\n" +
		"__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=14\n" +
		"__EURYPHOS_UPGRADE_GO_VERSION__=go1.24.1\n" +
		"__EURYPHOS_UPGRADE_SERVICE_STATE__=active\n" +
		"__EURYPHOS_UPGRADE_SERVICE_ENABLED__=enabled\n"
	facts, err := parseUpgradeHostFacts(output)
	if err != nil {
		t.Fatalf("valid host facts rejected: %v", err)
	}
	if facts.ReleaseVersion != "v1.2.3" || facts.DatabaseCheck != "ok" ||
		facts.DatabaseSchemaVersion != 14 || facts.BuildGoVersion != "go1.24.1" || facts.ServiceState != "active" {
		t.Fatalf("parsed host facts are incomplete: %+v", facts)
	}
	if _, err := parseUpgradeHostFacts(strings.Replace(output, "__EURYPHOS_UPGRADE_DATABASE_CHECK__=ok\n", "", 1)); err == nil {
		t.Fatal("missing database integrity marker was accepted")
	}
	duplicate := output + "__EURYPHOS_UPGRADE_VERSION__=v9\n"
	if _, err := parseUpgradeHostFacts(duplicate); err == nil {
		t.Fatal("duplicate version marker was accepted")
	}
}

func makeUpgradeTestArchive(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for name, data := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func upgradeMigrationFixture(destructive bool) []byte {
	statement := "INSERT OR IGNORE INTO schema_migrations(version) VALUES (14)"
	if destructive {
		statement += "; DROP TABLE IF EXISTS legacy_tokens"
	}
	return []byte(
		"package main\n" +
			"func migrate(ctx context.Context, db *sql.DB) error {\n" +
			" statements := []string{\"" + statement + "\"}\n" +
			" _ = statements\n return nil\n}\n" +
			"func ensureDeviceColumn(ctx context.Context, tx *sql.Tx, name, definition string) error { return nil }\n" +
			"func ensureTableColumn(ctx context.Context, tx *sql.Tx, tableName, columnName, definition string) error {\n" +
			" _, err := tx.ExecContext(ctx, \"ALTER TABLE \"+tableName+\" ADD COLUMN \"+columnName+\" \"+definition)\n return err\n}\n" +
			"func archiveFixtureEnd() {}\n",
	)
}

func TestValidateUpgradeSourceArchiveRequiresSafePinnedSourceLayout(t *testing.T) {
	valid := map[string][]byte{
		"repo-01234567/go.mod": []byte("module example"),
		"repo-01234567/go.sum": []byte("example checksum"),
		"repo-01234567/cmd/euryphos-server/main.go": upgradeMigrationFixture(false),
		"repo-01234567/deploy/euryphos.service": []byte("[Unit]"),
		"repo-01234567/LICENSE": []byte("license"),
	}
	if err := validateUpgradeSourceArchive(makeUpgradeTestArchive(t, valid)); err != nil {
		t.Fatalf("valid source archive rejected: %v", err)
	}
	missing := map[string][]byte{"repo/go.mod": []byte("module example")}
	if err := validateUpgradeSourceArchive(makeUpgradeTestArchive(t, missing)); err == nil {
		t.Fatal("archive missing required source files was accepted")
	}
	unsafe := map[string][]byte{
		"repo/go.mod": []byte("module example"),
		"repo/go.sum": []byte("checksum"),
		"repo/cmd/euryphos-server/main.go": upgradeMigrationFixture(false),
		"repo/deploy/euryphos.service": []byte("[Unit]"),
		"repo/LICENSE": []byte("license"),
		"repo/../../escape": []byte("bad"),
	}
	if err := validateUpgradeSourceArchive(makeUpgradeTestArchive(t, unsafe)); err == nil {
		t.Fatal("archive path traversal was accepted")
	}
	maskedTraversal := map[string][]byte{
		"repo/go.mod": []byte("module example"),
		"repo/go.sum": []byte("checksum"),
		"repo/cmd/euryphos-server/main.go": upgradeMigrationFixture(false),
		"repo/deploy/euryphos.service": []byte("[Unit]"),
		"repo/LICENSE": []byte("license"),
		"repo/../repo/escape": []byte("bad"),
	}
	if err := validateUpgradeSourceArchive(makeUpgradeTestArchive(t, maskedTraversal)); err == nil {
		t.Fatal("path traversal hidden by path.Clean was accepted")
	}
	var invalid bytes.Buffer
	invalid.WriteString("not-gzip")
	if err := validateUpgradeSourceArchive(invalid.Bytes()); err == nil {
		t.Fatal("invalid gzip stream was accepted")
	}
}

func TestUpgradePlanDigestBindsSourceArchiveAndBaseline(t *testing.T) {
	now := time.Now().UTC()
	base := validUpgradeBaseline()
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: now, ExpiresAt: now.Add(15*time.Minute),
		Profile: "single-node-sqlite", OperationType: upgradeOperationType,
		UpgradeBaseline: &base,
		SourceArchiveSHA256: strings.Repeat("a", 64),
		SourceCommit: strings.Repeat("b", 40), InstallerSHA256: strings.Repeat("c", 64),
		Target: targetState{Host: "192.0.2.10", Port: 22, Username: "root", OS: "Debian", Version: "13", Architecture: "amd64"},
		Actions: []string{"Upgrade only the reviewed one-node SQLite Master"},
	}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.SourceArchiveSHA256 = strings.Repeat("d", 64)
	second, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("changing the exact source archive did not change the plan digest")
	}
	plan.SourceArchiveSHA256 = strings.Repeat("a", 64)
	changed := *plan.UpgradeBaseline
	changed.DatabasePath = "/var/lib/euryphos/other.db"
	plan.UpgradeBaseline = &changed
	third, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("changing the inspected upgrade baseline did not change the plan digest")
	}
}

func TestUpgradeOperationJournalStoresPinnedArtifactAndManualMutationBoundary(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	baseline := validUpgradeBaseline()
	plan.OperationType = upgradeOperationType
	plan.Profile = "single-node-sqlite"
	plan.UpgradeBaseline = &baseline
	plan.SourceArchiveSHA256 = strings.Repeat("a", 64)
	plan.Actions = []string{"Read-only planning only"}
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.Digest = digest
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	record, err := journal.get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.SourceArchiveSHA256 != plan.SourceArchiveSHA256 || record.UpgradeBaseline == nil {
		t.Fatalf("journal did not retain pinned archive/baseline: %+v", record)
	}
	want := []string{"transfer_installer", "transfer_source_archive", "run_upgrade", "verify_upgrade"}
	if len(record.Steps) != len(want) {
		t.Fatalf("upgrade journal steps = %d, want %d", len(record.Steps), len(want))
	}
	for i, step := range record.Steps {
		if step.ID != want[i] {
			t.Fatalf("step %d = %q, want %q", i, step.ID, want[i])
		}
	}
	if record.RollbackEligibility != operationRollbackNotAvailable {
		t.Fatalf("upgrade plan rollback eligibility = %q, want not available", record.RollbackEligibility)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	result := upgradeExecutionResult{
		Status: "ok",
		Version: "main-0123456789ab",
		ReleasePath: "/opt/euryphos/releases/main-0123456789ab-aaaaaaaaaaaa",
		BackupPath: "/var/lib/euryphos/backups/upgrades/20261130T120000Z-0123456789abcdef0123456789abcdef/database.sqlite",
		BackupSHA256: strings.Repeat("c", 64),
		SchemaVersion: baseline.TargetSchemaVersion,
		ServiceState: baseline.Inspection.ServiceState,
		ServiceEnabled: baseline.ServiceEnabled,
		DatabasePolicy: "verified_backup_retained_live_database_not_replaced",
	}
	if err := journal.recordUpgradeOutcome(plan.ID, result); err != nil {
		t.Fatalf("record verified upgrade outcome: %v", err)
	}
	for _, stepID := range want {
		if err := journal.startStep(plan.ID, stepID); err != nil {
			t.Fatalf("start %s: %v", stepID, err)
		}
		if err := journal.completeStep(plan.ID, stepID); err != nil {
			t.Fatalf("complete %s: %v", stepID, err)
		}
	}
	if err := journal.complete(plan.ID); err != nil {
		t.Fatalf("complete upgrade journal: %v", err)
	}
	record, err = journal.get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.UpgradeBackupPath != result.BackupPath || record.UpgradeBackupSHA256 != result.BackupSHA256 ||
		record.UpgradeReleasePath != result.ReleasePath || record.UpgradeVersion != result.Version {
		t.Fatalf("completed upgrade journal omitted outcome metadata: %+v", record)
	}
}

func TestFailedUpgradeJournalRetainsBackupAndRollbackOutcome(t *testing.T) {
	journal, _ := newTestOperationJournal(t)
	plan := testJournalPlan(t)
	baseline := validUpgradeBaseline()
	plan.OperationType = upgradeOperationType
	plan.Profile = "single-node-sqlite"
	plan.UpgradeBaseline = &baseline
	plan.SourceArchiveSHA256 = strings.Repeat("b", 64)
	digest, err := calculateSetupPlanDigest(plan)
	if err != nil {
		t.Fatal(err)
	}
	plan.Digest = digest
	if err := journal.createPlan(plan); err != nil {
		t.Fatal(err)
	}
	if err := journal.approve(plan.ID, plan.Digest); err != nil {
		t.Fatal(err)
	}
	if err := journal.start(plan.ID); err != nil {
		t.Fatal(err)
	}
	if err := journal.fail(plan.ID, "candidate failed health check"); err != nil {
		t.Fatal(err)
	}
	backup := "/var/lib/euryphos/backups/upgrades/20261130T120000Z-0123456789abcdef0123456789abcdef/database.sqlite"
	backupSHA := strings.Repeat("c", 64)
	if err := journal.recordUpgradeBackupReference(plan.ID, backup, backupSHA); err != nil {
		t.Fatalf("record verified backup reference after failure: %v", err)
	}
	if err := journal.recordUpgradeRollbackOutcome(plan.ID, "application_restored_database_preserved"); err != nil {
		t.Fatalf("record application-only rollback result: %v", err)
	}
	record, err := journal.get(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.State != operationFailed ||
		record.UpgradeBackupPath != backup ||
		record.UpgradeBackupSHA256 != backupSHA ||
		record.UpgradeRollbackOutcome != "application_restored_database_preserved" {
		t.Fatalf("failed upgrade did not retain backup/rollback evidence: %+v", record)
	}
	if !strings.Contains(record.RollbackNotes, "SQLite was deliberately not overwritten") {
		t.Fatalf("rollback notes do not state database preservation: %q", record.RollbackNotes)
	}
}

func TestUpgradeRouteRequiresLocalTokenAndExistingTarget(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.createUpgradePlan))
	request := httptest.NewRequest(http.MethodPost, "/api/upgrade-plan", strings.NewReader("{}"))
	request.RemoteAddr = "127.0.0.1:5000"
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("request without local token status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/upgrade-plan", strings.NewReader("{}"))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("upgrade plan without an SSH target status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	handler = app.localOnly(app.requireLocalToken(app.upgrade))
	request = httptest.NewRequest(http.MethodPost, "/api/upgrade", strings.NewReader(`{"plan_id":"0123456789abcdef0123456789abcdef","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("upgrade execution without local token status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodPost, "/api/upgrade", strings.NewReader(`{"plan_id":"0123456789abcdef0123456789abcdef","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("upgrade execution without an SSH target status = %d, want %d", recorder.Code, http.StatusConflict)
	}
}
func TestRepositoryServerSQLiteMigrationRemainsAdditiveForUpgrade(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "euryphos-server", "main.go"))
	if err != nil {
		t.Fatalf("read repository server migration source: %v", err)
	}
	version, err := sourceArchiveSchemaVersion(source)
	if err != nil {
		t.Fatalf("current repository migration failed the upgrade additive-only gate: %v", err)
	}
	if version < 1 {
		t.Fatalf("current source schema version = %d, want a positive version", version)
	}
}

func TestSourceArchiveSchemaVersionAllowsOnlyAdditiveMigrationOperations(t *testing.T) {
	version, err := sourceArchiveSchemaVersion(upgradeMigrationFixture(false))
	if err != nil {
		t.Fatalf("additive migration fixture rejected: %v", err)
	}
	if version != 14 {
		t.Fatalf("schema version = %d, want 14", version)
	}
	if _, err := sourceArchiveSchemaVersion(upgradeMigrationFixture(true)); err == nil {
		t.Fatal("destructive migration source was accepted")
	}
}

func TestSameUpgradePostconditionsRequireVerifiedReleaseAndOnlyExpectedManifestChanges(t *testing.T) {
	expected := validUpgradeBaseline()
	current := expected
	current.Inspection = cloneRepairInspection(t, expected.Inspection)
	result := upgradeExecutionResult{
		Status: "ok",
		Version: "main-aaaaaaaaaaaa",
		ReleasePath: "/opt/euryphos/releases/main-aaaaaaaaaaaa-bbbbbbbbbbbb",
		BackupPath: "/var/lib/euryphos/backups/upgrades/20261130T120000Z-0123456789abcdef0123456789abcdef/database.sqlite",
		BackupSHA256: strings.Repeat("c", 64),
		SchemaVersion: expected.TargetSchemaVersion,
		ServiceState: expected.Inspection.ServiceState,
		ServiceEnabled: expected.ServiceEnabled,
		DatabasePolicy: "verified_backup_retained_live_database_not_replaced",
	}
	current.ReleaseVersion = result.Version
	current.ReleasePath = result.ReleasePath
	current.Inspection.InstalledVersion = result.Version
	current.Inspection.Manifest.UpdatedAt = "2026-11-30T12:00:00Z"
	current.Inspection.Manifest.Nodes[0].LastObservedAt = "2026-11-30T12:00:00Z"
	current.Inspection.Manifest.Nodes[0].Components[0].Version = result.Version
	if err := sameUpgradePostconditions(expected, result, current); err != nil {
		t.Fatalf("expected additive upgrade postconditions rejected: %v", err)
	}
	bad := current
	bad.Inspection = cloneRepairInspection(t, current.Inspection)
	bad.Inspection.Manifest.Nodes[0].Roles = append(bad.Inspection.Manifest.Nodes[0].Roles, "unexpected")
	if err := sameUpgradePostconditions(expected, result, bad); err == nil {
		t.Fatal("unexpected topology/role change was accepted")
	}
	bad = current
	bad.DatabaseCheck = "corrupt"
	if err := sameUpgradePostconditions(expected, result, bad); err == nil {
		t.Fatal("post-upgrade SQLite integrity failure was accepted")
	}
}

func TestInactiveUpgradePreservesServiceAndDefersSchemaMigration(t *testing.T) {
	baseline := validUpgradeBaseline()
	baseline.Inspection.ServiceState = "inactive"
	baseline.DatabaseSchemaVersion = 13
	baseline.TargetSchemaVersion = 14
	result := upgradeExecutionResult{
		Status: "ok",
		Version: "main-aaaaaaaaaaaa",
		ReleasePath: "/opt/euryphos/releases/main-aaaaaaaaaaaa-bbbbbbbbbbbb",
		BackupPath: "/var/lib/euryphos/backups/upgrades/20261130T120000Z-0123456789abcdef0123456789abcdef/database.sqlite",
		BackupSHA256: strings.Repeat("c", 64),
		SchemaVersion: 13,
		ServiceState: "inactive",
		ServiceEnabled: "enabled",
		DatabasePolicy: "verified_backup_retained_live_database_not_replaced",
	}
	plan := &setupPlan{
		SourceCommit: strings.Repeat("a", 40),
		SourceArchiveSHA256: strings.Repeat("b", 64),
		UpgradeBaseline: &baseline,
	}
	if err := validateUpgradeExecutionResult(plan, result); err != nil {
		t.Fatalf("inactive upgrade with deferred schema migration rejected: %v", err)
	}
	current := baseline
	current.Inspection = cloneRepairInspection(t, baseline.Inspection)
	current.ReleasePath = result.ReleasePath
	current.ReleaseVersion = result.Version
	current.Inspection.InstalledVersion = result.Version
	if err := sameUpgradePostconditions(baseline, result, current); err != nil {
		t.Fatalf("inactive postconditions rejected: %v", err)
	}
	current.DatabaseSchemaVersion = 14
	if err := sameUpgradePostconditions(baseline, result, current); err == nil {
		t.Fatal("inactive upgrade unexpectedly migrated a database while service remained stopped")
	}
}

func TestUpgradeInstallerModeProvidesBackupActivationAndDatabasePreservation(t *testing.T) {
	installer, err := os.ReadFile(filepath.Join("..", "..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(installer)
	start := strings.Index(source, "upgrade_installation() {")
	end := strings.Index(source[start:], "\nrepair_installation() {")
	if start < 0 || end < 0 {
		t.Fatal("dedicated Setup upgrade installer mode is missing")
	}
	upgrade := source[start : start+end]
	for _, required := range []string{
		"EURYPHOS_SOURCE_ARCHIVE_PATH", "EURYPHOS_SOURCE_ARCHIVE_SHA256",
		"EURYPHOS_CONFIRM_UPGRADE", "sha256sum -c -", "go build",
		"flock -n 9", "cmp -s", "restore_upgrade_file", "candidate service state",
		"PRAGMA integrity_check", "database.sqlite.sha256",
		"upgrade_rollback", "daemon-reload",
		"__EURYPHOS_UPGRADE_ROLLBACK__=application_restored_database_preserved",
		"__EURYPHOS_UPGRADE_ROLLBACK__=incomplete",
		"__EURYPHOS_UPGRADE_RESULT__=ok",
		"__EURYPHOS_UPGRADE_DATABASE_POLICY__=verified_backup_retained_live_database_not_replaced",
		"PRAGMA quick_check", "systemctl is-enabled", "/api/health", "/login",
	} {
		if !strings.Contains(upgrade, required) {
			t.Fatalf("upgrade installer transaction is missing %q", required)
		}
	}
	for _, forbidden := range []string{"apt-get", "restore-database", "rm -f -- \"$db_path\"", "install -m 0600 \"$backup_path/database.sqlite\" \"$db_path\""} {
		if strings.Contains(upgrade, forbidden) {
			t.Fatalf("upgrade transaction contains unsafe automatic data replacement %q", forbidden)
		}
	}
	if !strings.Contains(source, "if [[ \"$MODE\" == \"setup-upgrade\" ]]; then") {
		t.Fatal("dedicated setup-upgrade mode is not dispatched before the legacy installer modes")
	}
}

func TestUpgradeExecutionOutputRequiresExactBackupAndRollbackPolicy(t *testing.T) {
	base := validUpgradeBaseline()
	plan := &setupPlan{
		SourceCommit: strings.Repeat("a", 40),
		SourceArchiveSHA256: strings.Repeat("b", 64),
		UpgradeBaseline: &base,
	}
	output := strings.Join([]string{
		"__EURYPHOS_UPGRADE_RESULT__=ok",
		"__EURYPHOS_UPGRADE_VERSION__=main-aaaaaaaaaaaa",
		"__EURYPHOS_UPGRADE_RELEASE_PATH__=/opt/euryphos/releases/main-aaaaaaaaaaaa-bbbbbbbbbbbb",
		"__EURYPHOS_UPGRADE_BACKUP_PATH__=/var/lib/euryphos/backups/upgrades/20261130T120000Z-0123456789abcdef0123456789abcdef/database.sqlite",
		"__EURYPHOS_UPGRADE_BACKUP_SHA256__=" + strings.Repeat("c", 64),
		"__EURYPHOS_UPGRADE_DATABASE_SCHEMA__=14",
		"__EURYPHOS_UPGRADE_SERVICE_STATE__=active",
		"__EURYPHOS_UPGRADE_SERVICE_ENABLED__=enabled",
		"__EURYPHOS_UPGRADE_DATABASE_POLICY__=verified_backup_retained_live_database_not_replaced",
	}, "\n")
	result, err := parseUpgradeExecutionOutput(output)
	if err != nil {
		t.Fatalf("valid upgrade result rejected: %v", err)
	}
	if err := validateUpgradeExecutionResult(plan, result); err != nil {
		t.Fatalf("valid upgrade result failed validation: %v", err)
	}
	result.BackupSHA256 = "not-a-hash"
	if err := validateUpgradeExecutionResult(plan, result); err == nil {
		t.Fatal("invalid database backup digest was accepted")
	}
}

