package main

import (
	"strings"
	"testing"
	"time"
	"os/exec"
)

const validExistingLiveOutput = `__EURYPHOS_LIVE_SERVICE_LOAD__=loaded
__EURYPHOS_LIVE_SERVICE_ACTIVE__=active
__EURYPHOS_LIVE_SERVICE_SUB__=running
__EURYPHOS_LIVE_SERVICE_ENABLED__=enabled
__EURYPHOS_LIVE_SERVICE_PID__=4321
__EURYPHOS_LIVE_RELEASE_PATH__=/opt/euryphos/releases/main-abc123-0123456789ab
__EURYPHOS_LIVE_RELEASE_VERSION__=main-abc123
__EURYPHOS_LIVE_BINARY_SHA256__=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
__EURYPHOS_LIVE_PROCESS_EXE__=/opt/euryphos/releases/main-abc123-0123456789ab/euryphos-server
__EURYPHOS_LIVE_STORAGE_VARLIB__=/dev/mapper/data|102400000000|51200000000|50
__EURYPHOS_LIVE_STORAGE_OPT__=/dev/mapper/apps|51200000000|25600000000|50
__EURYPHOS_LIVE_MASTER_HEALTH__=ok
__EURYPHOS_LIVE_DATABASE_HEALTH__=healthy
__EURYPHOS_LIVE_DATABASE_PATH__=/var/lib/euryphos/euryphos.db
__EURYPHOS_LIVE_DATABASE_SIZE_BYTES__=104857600
`

func TestParseExistingLiveInspectionOutput(t *testing.T) {
	now := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)
	got, err := parseExistingLiveInspectionOutput(validExistingLiveOutput, now)
	if err != nil {
		t.Fatalf("parse live inspection: %v", err)
	}
	if got.Service.Status != "passed" || got.InstalledRelease.Value != "main-abc123" ||
		got.RunningProcess.Status != "passed" || got.MasterHealth.Status != "passed" ||
		got.DatabaseHealth.Status != "passed" {
		t.Fatalf("unexpected live inspection statuses: %+v", got)
	}
	if !strings.Contains(got.Service.Detail, "systemd load=loaded; enabled=enabled; MainPID=4321") {
		t.Fatalf("live service result did not preserve the enabled state needed by recovery: %+v", got.Service)
	}
	disabled := strings.ReplaceAll(validExistingLiveOutput,
		"__EURYPHOS_LIVE_SERVICE_ENABLED__=enabled",
		"__EURYPHOS_LIVE_SERVICE_ENABLED__=disabled")
	disabledInspection, err := parseExistingLiveInspectionOutput(disabled, now)
	if err != nil {
		t.Fatalf("parse active but disabled Master service: %v", err)
	}
	if !strings.Contains(disabledInspection.Service.Detail, "enabled=disabled") {
		t.Fatalf("active but disabled service state was lost: %+v", disabledInspection.Service)
	}
	if len(got.Storage) != 2 || got.Storage[0].FreeBytes != 51200000000 {
		t.Fatalf("storage results were not parsed: %+v", got.Storage)
	}
	if got.DatabaseSizeBytes != 104857600 || !got.InspectedAt.Equal(now) {
		t.Fatalf("database size or inspection time was not retained: %+v", got)
	}
}

func TestExistingLiveIdentityFingerprintIgnoresInspectionTimeButBindsReleaseAndDatabase(t *testing.T) {
	live, err := parseExistingLiveInspectionOutput(validExistingLiveOutput, time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	live.InstalledRelease.Value = "0.1.0"
	first := calculateExistingLiveIdentityFingerprint(live)
	if !existingLiveHashPattern.MatchString(first) {
		t.Fatalf("live identity fingerprint is invalid: %q", first)
	}
	later := live
	later.InspectedAt = later.InspectedAt.Add(10 * time.Minute)
	if got := calculateExistingLiveIdentityFingerprint(later); got != first {
		t.Fatal("inspection timestamp must not invalidate an otherwise identical live identity")
	}
	changedRelease := live
	changedRelease.InstalledRelease.Value = "0.2.0"
	if calculateExistingLiveIdentityFingerprint(changedRelease) == first {
		t.Fatal("installed release version is not bound into the live identity fingerprint")
	}
	changedPath := live
	changedPath.DatabasePath = "/var/lib/euryphos/other.db"
	if calculateExistingLiveIdentityFingerprint(changedPath) == first {
		t.Fatal("database path is not bound into the live identity fingerprint")
	}
	changedBinary := live
	changedBinary.InstalledBinarySHA256 = strings.Repeat("b", 64)
	if calculateExistingLiveIdentityFingerprint(changedBinary) == first {
		t.Fatal("installed binary checksum is not bound into the live identity fingerprint")
	}
}

func TestParseExistingLiveInspectionDistinguishesUnavailableChecks(t *testing.T) {
	output := strings.ReplaceAll(validExistingLiveOutput, "__EURYPHOS_LIVE_MASTER_HEALTH__=ok", "__EURYPHOS_LIVE_MASTER_HEALTH__=unavailable")
	output = strings.ReplaceAll(output, "__EURYPHOS_LIVE_DATABASE_HEALTH__=healthy", "__EURYPHOS_LIVE_DATABASE_HEALTH__=unavailable")
	got, err := parseExistingLiveInspectionOutput(output, time.Now())
	if err != nil {
		t.Fatalf("parse unavailable live checks: %v", err)
	}
	if got.MasterHealth.Status != "unknown" || got.DatabaseHealth.Status != "unknown" {
		t.Fatalf("unavailable checks must not be represented as successful: %+v", got)
	}
}

func TestParseExistingLiveInspectionMarksUnsupportedDatabaseAsNotApplicable(t *testing.T) {
	output := strings.ReplaceAll(validExistingLiveOutput, "__EURYPHOS_LIVE_DATABASE_HEALTH__=healthy", "__EURYPHOS_LIVE_DATABASE_HEALTH__=not_applicable")
	output = strings.ReplaceAll(output, "__EURYPHOS_LIVE_DATABASE_PATH__=/var/lib/euryphos/euryphos.db", "__EURYPHOS_LIVE_DATABASE_PATH__=")
	output = strings.ReplaceAll(output, "__EURYPHOS_LIVE_DATABASE_SIZE_BYTES__=104857600", "__EURYPHOS_LIVE_DATABASE_SIZE_BYTES__=0")
	got, err := parseExistingLiveInspectionOutput(output, time.Now())
	if err != nil {
		t.Fatalf("parse unsupported database result: %v", err)
	}
	if got.DatabaseHealth.Status != "unknown" || got.DatabaseHealth.Value != "not_applicable" {
		t.Fatalf("unsupported backend must not be reported as a SQLite pass: %+v", got.DatabaseHealth)
	}
}

func TestParseExistingLiveInspectionRejectsUnsafePathsAndMalformedData(t *testing.T) {
	for _, test := range []struct {
		name string
		mutate func(string) string
	}{
		{name: "release path traversal", mutate: func(s string) string {
			return strings.ReplaceAll(s, "/opt/euryphos/releases/main-abc123-0123456789ab", "/opt/euryphos/releases/../etc")
		}},
		{name: "invalid checksum", mutate: func(s string) string {
			return strings.ReplaceAll(s, strings.Repeat("a", 64), "not-a-checksum")
		}},
		{name: "missing marker", mutate: func(s string) string {
			return strings.ReplaceAll(s, "__EURYPHOS_LIVE_SERVICE_ACTIVE__=active\n", "")
		}},
		{name: "duplicate marker", mutate: func(s string) string {
			return strings.TrimSuffix(s, "\n") + "\n__EURYPHOS_LIVE_SERVICE_ACTIVE__=inactive\n"
		}},
		{name: "unknown marker", mutate: func(s string) string {
			return strings.TrimSuffix(s, "\n") + "\n__EURYPHOS_LIVE_UNRECOGNIZED__=value\n"
		}},
		{name: "unexpected diagnostic output", mutate: func(s string) string {
			return strings.TrimSuffix(s, "\n") + "\nwarning: remote command emitted extra output\n"
		}},
		{name: "blank record", mutate: func(s string) string {
			return strings.Replace(s, "__EURYPHOS_LIVE_SERVICE_ACTIVE__=active", "\n__EURYPHOS_LIVE_SERVICE_ACTIVE__=active", 1)
		}},
		{name: "malformed marker record", mutate: func(s string) string {
			return strings.Replace(s, "__EURYPHOS_LIVE_SERVICE_ACTIVE__=active", "__EURYPHOS_LIVE_SERVICE_ACTIVE__active", 1)
		}},
		{name: "extra trailing blank record", mutate: func(s string) string {
			return s + "\n"
		}},
		{name: "missing final newline", mutate: func(s string) string {
			return strings.TrimSuffix(s, "\n")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseExistingLiveInspectionOutput(test.mutate(validExistingLiveOutput), time.Now()); err == nil {
				t.Fatal("expected malformed or unsafe live inspection to be rejected")
			}
		})
	}
}

func TestExistingLiveInspectionCommandIsReadOnlyAndUsesFixedTargets(t *testing.T) {
	for _, useSudo := range []bool{false, true} {
		command := existingLiveInspectionCommand(useSudo, true)
		for _, required := range []string{
			"/opt/euryphos/current",
			"/opt/euryphos/releases/",
			"/var/lib/euryphos",
			"/etc/euryphos/euryphos.env",
			"systemctl show",
			"PRAGMA quick_check",
			"PRAGMA foreign_key_check",
			"curl -fsS",
			"--cacert",
			"--connect-to",
			"https://$url_host:$https_port/api/health",
			"${https_listen_addr%:*}",
			"connect_to=\"$url_host:$https_port:$bind_host:$https_port\"",
			"export-master-certificate",
			"df -Pk",
			"${db_path}-wal",
			"wal_valid",
			"database_size=$((database_size + wal_size))",
		} {
			if !strings.Contains(command, required) {
				t.Fatalf("live inspection command is missing %q", required)
			}
		}
		for _, forbidden := range []string{
			"systemctl stop", "systemctl start", "systemctl restart", "daemon-reload",
			"127.0.0.1:$https_port", "${https_listen_addr:-0.0.0.0:443}", "0.0.0.0:443",
			"VACUUM", "UPDATE ", "DELETE ", "INSERT ", "curl -X", "http://", "--insecure", ":80/api/health", "trust-roots.pem",
		} {
			if strings.Contains(command, forbidden) {
				t.Fatalf("live inspection command contains mutating or external action %q", forbidden)
			}
		}
		if useSudo && !strings.HasPrefix(command, "sudo -n bash -s -- embedded_sqlite") {
			t.Fatalf("privileged live inspection command does not use non-interactive sudo: %q", command[:48])
		}
	}
	unsupported := existingLiveInspectionCommand(false, false)
	if !strings.Contains(unsupported, "bash -s -- unsupported") ||
		!strings.Contains(unsupported, `if [[ "$database_mode" == 'embedded_sqlite' ]]`) {
		t.Fatal("unsupported database manifest must not activate SQLite probes")
	}
}

func TestExistingLiveInspectionShellSyntax(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable; remote script syntax is validated in the Linux CI environment")
	}
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(existingLiveInspectionScript)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("live inspection shell script is not valid Bash: %v: %s", err, output)
	}
}

func TestExistingLiveInspectionKeepsCoreChecksOutsideDatabaseGate(t *testing.T) {
	databaseGate := strings.Index(existingLiveInspectionScript, `if [[ "$database_mode" == 'embedded_sqlite' ]]`)
	serviceChecks := strings.Index(existingLiveInspectionScript, `emit 'SERVICE_LOAD' "$service_load"`)
	databaseChecks := strings.Index(existingLiveInspectionScript, `emit 'DATABASE_HEALTH' "$database_health"`)
	if databaseGate < 0 || serviceChecks < 0 || databaseChecks < 0 {
		t.Fatal("live inspection script is missing a required output block")
	}
	if serviceChecks <= databaseGate || databaseChecks <= serviceChecks {
		t.Fatal("service, release, process and storage checks must run for every database backend; only SQLite checks belong inside the database-specific block")
	}
	unsupported := existingLiveInspectionCommand(false, false)
	if !strings.Contains(unsupported, "bash -s -- unsupported") {
		t.Fatal("unsupported manifest backend must be passed explicitly to the remote script")
	}
}

func TestParseExistingLiveInspectionRedactsDatabasePathOutsideDataRoot(t *testing.T) {
	output := strings.ReplaceAll(validExistingLiveOutput,
		"__EURYPHOS_LIVE_DATABASE_PATH__=/var/lib/euryphos/euryphos.db",
		"__EURYPHOS_LIVE_DATABASE_PATH__=/etc/shadow")
	output = strings.ReplaceAll(output,
		"__EURYPHOS_LIVE_DATABASE_HEALTH__=healthy",
		"__EURYPHOS_LIVE_DATABASE_HEALTH__=unavailable")
	got, err := parseExistingLiveInspectionOutput(output, time.Now())
	if err != nil {
		t.Fatalf("unsafe database path should be redacted, not returned: %v", err)
	}
	if got.DatabasePath != "" || got.DatabaseHealth.Status != "unknown" {
		t.Fatalf("unsafe database path was not redacted or check was incorrectly passed: %+v", got)
	}
}

func TestParseExistingLiveInspectionFlagsRunningBinaryMismatch(t *testing.T) {
	output := strings.ReplaceAll(validExistingLiveOutput,
		"/opt/euryphos/releases/main-abc123-0123456789ab/euryphos-server",
		"/opt/euryphos/releases/old-release/euryphos-server")
	got, err := parseExistingLiveInspectionOutput(output, time.Now())
	if err != nil {
		t.Fatalf("parse mismatched process: %v", err)
	}
	if got.RunningProcess.Status != "failed" {
		t.Fatalf("running binary mismatch status = %q, want failed", got.RunningProcess.Status)
	}
}
