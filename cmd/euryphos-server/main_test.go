package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestValidateExplicitHTTPSListenAddress(t *testing.T) {
	for _, tc := range []struct {
		name string
		address string
		wantErr bool
	}{
		{name: "specific IPv4", address: "192.0.2.10:443"},
		{name: "IPv6 rejected for tcp4 listener", address: "[2001:db8::10]:443", wantErr: true},
		{name: "loopback for local profile", address: "127.0.0.1:18443"},
		{name: "wildcard IPv4", address: "0.0.0.0:443", wantErr: true},
		{name: "wildcard IPv6", address: "[::]:443", wantErr: true},
		{name: "empty host", address: ":443", wantErr: true},
		{name: "hostname", address: "master.example.test:443", wantErr: true},
		{name: "invalid port", address: "192.0.2.10:0", wantErr: true},
		{name: "port out of range", address: "192.0.2.10:65536", wantErr: true},
		{name: "multicast", address: "224.0.0.1:443", wantErr: true},
		{name: "broadcast", address: "255.255.255.255:443", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateExplicitHTTPSListenAddress(tc.address)
			if tc.wantErr && err == nil {
				t.Fatalf("invalid HTTPS bind %q was accepted", tc.address)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("valid HTTPS bind %q was rejected: %v", tc.address, err)
			}
		})
	}
}

// legacyAgentJobTestRoutes exposes retired device Job HTTP handlers only to
// tests that still exercise their shared SQL logic. Production routes do not
// register these endpoints; Agents use authenticated per-device NATS instead.
func legacyAgentJobTestRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", routes(s))
	mux.HandleFunc("GET /api/v1/devices/{id}/jobs/next", s.deviceAuth(s.nextJob))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/accept", s.deviceAuth(s.acceptJob))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/result", s.deviceAuth(s.jobResult))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/progress", s.deviceAuth(s.jobProgress))
	return mux
}

// recordNATSForceCancelResultForTest exercises the shared transactional result
// recorder used by the authenticated NATS result handler without restoring an
// Agent-facing HTTPS route.
func recordNATSForceCancelResultForTest(t *testing.T, server *Server, result natsJobForceCancelResultMessage) (string, error) {
	t.Helper()
	if server == nil {
		return "", errors.New("NATS Force Cancel result test requires a Server")
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	request := httptest.NewRequest(http.MethodPost,
		"http://nats.local/api/v1/devices/"+result.DeviceID+"/jobs/"+result.JobID+"/force-cancel-result",
		bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Euryphos Agent NATS Force Cancel test")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", result.DeviceID)
	request.SetPathValue("job", result.JobID)
	return server.recordJobForceCancelResult(request.Context(), request, result)
}

func TestSystemInventoryPreservesLargeIntegerFacts(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "numbers.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO devices(id) VALUES('device-numeric')"); err != nil { t.Fatal(err) }
	payload, err := json.Marshal(map[string]any{
		"hostname": "numeric-host", "architecture": "amd64", "uptime_seconds": 12345.125,
		"hardware": map[string]any{"physical_cores": 12, "logical_processors": 24},
		"memory": map[string]any{"total_bytes": int64(17179869185)},
		"root_filesystem": map[string]any{"total_bytes": int64(1099511627777), "free_bytes": int64(549755813889), "available_bytes": int64(549755813888)},
	})
	if err != nil { t.Fatal(err) }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { t.Fatal(err) }
	if err := (&Server{}).applySystemInventory(ctx, tx, "device-numeric", payload, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		tx.Rollback()
		t.Fatalf("normalize system inventory: %v", err)
	}
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	var memory, total, free, available int64
	var uptime float64
	var cores, threads int
	if err := db.QueryRow("SELECT memory_total_bytes,root_total_bytes,root_free_bytes,root_available_bytes,uptime_seconds,cpu_physical_cores,cpu_logical_processors FROM devices WHERE id='device-numeric'").Scan(&memory, &total, &free, &available, &uptime, &cores, &threads); err != nil { t.Fatal(err) }
	if memory != 17179869185 || total != 1099511627777 || free != 549755813889 || available != 549755813888 {
		t.Fatalf("integer byte facts lost precision: memory=%d total=%d free=%d available=%d", memory, total, free, available)
	}
	if uptime != 12345.125 || cores != 12 || threads != 24 {
		t.Fatalf("numeric system facts normalized incorrectly: uptime=%v cores=%d threads=%d", uptime, cores, threads)
	}
}

func TestInventoryHistoryFingerprintIgnoresLiveMetrics(t *testing.T) {
	before := []byte(`{"hostname":"host-1","uptime_seconds":1000,"last_boot":"2026-11-25T01:00:00Z","hardware":{"serial_number":"S-1"},"memory":{"total_bytes":17179869184,"available_bytes":8000000000,"used_bytes":9000000000},"root_filesystem":{"total_bytes":1000000000000,"free_bytes":500000000000,"available_bytes":450000000000},"batteries":[{"status":"Discharging","capacity_percent":80,"health_percent":95}]}`)
	after := []byte(`{"hostname":"host-1","uptime_seconds":1900,"last_boot":"2026-11-25T01:00:01Z","hardware":{"serial_number":"S-1"},"memory":{"total_bytes":17179869184,"available_bytes":7000000000,"used_bytes":10000000000},"root_filesystem":{"total_bytes":1000000000000,"free_bytes":490000000000,"available_bytes":440000000000},"batteries":[{"status":"Charging","capacity_percent":82,"health_percent":95}]}`)
	if !bytes.Equal(inventoryHistoryFingerprint("system", before), inventoryHistoryFingerprint("system", after)) {
		t.Fatal("live uptime, capacity, and charge changes should not create inventory history snapshots")
	}
	identityChange := []byte(`{"hostname":"host-1","hardware":{"serial_number":"S-2"}}`)
	if bytes.Equal(inventoryHistoryFingerprint("system", before), inventoryHistoryFingerprint("system", identityChange)) {
		t.Fatal("identity changes must create inventory history snapshots")
	}
	if !bytes.Equal(inventoryHistoryFingerprint("network", before), before) {
		t.Fatal("non-system categories must retain their full payload for exact change detection")
	}
	if bytes.Equal(inventoryHistoryFingerprint("network", before), inventoryHistoryFingerprint("network", after)) {
		t.Fatal("different non-system payloads must remain different history fingerprints")
	}
}
func TestConnectionState(t *testing.T) {
	s := &Server{onlineGrace: time.Minute}
	if got := s.connectionState(sql.NullString{}); got != "never_connected" {
		t.Fatalf("empty last-seen should be never_connected, got %q", got)
	}
	recent := sql.NullString{String: time.Now().UTC().Format(time.RFC3339Nano), Valid: true}
	if got := s.connectionState(recent); got != "online" {
		t.Fatalf("recent heartbeat should be online, got %q", got)
	}
	old := sql.NullString{String: time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339Nano), Valid: true}
	if got := s.connectionState(old); got != "offline" {
		t.Fatalf("stale heartbeat should be offline, got %q", got)
	}
}

func TestMigrationAddsConnectionColumnsToExistingDatabase(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE devices (
		id TEXT PRIMARY KEY,
		hostname TEXT NOT NULL DEFAULT '',
		os_family TEXT NOT NULL DEFAULT '',
		os_version TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'pending',
		token_hash TEXT,
		last_seen TEXT,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		t.Fatalf("create legacy devices table: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("upgrade legacy database: %v", err)
	}
	columns := map[string]bool{}
	rows, err := db.Query("PRAGMA table_info(devices)")
	if err != nil {
		t.Fatalf("inspect migrated devices table: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan table metadata: %v", err)
		}
		columns[name] = true
	}
	for _, column := range []string{
		"first_connected_at", "last_connected_at", "database_id", "serial_number",
		"smbios_uuid", "directory_domain", "organizational_unit", "os_distribution",
		"cpu_model", "memory_total_bytes", "local_ip",
	} {
		if !columns[column] {
			t.Fatalf("migration did not add device column %q: %#v", column, columns)
		}
	}
	if _, err := db.Exec("INSERT INTO devices(id,hostname) VALUES('legacy-device','legacy-host')"); err != nil {
		t.Fatalf("insert migrated device: %v", err)
	}
	var databaseID int64
	if err := db.QueryRow("SELECT database_id FROM devices WHERE id='legacy-device'").Scan(&databaseID); err != nil || databaseID < 1 {
		t.Fatalf("database-generated device ID missing: id=%d error=%v", databaseID, err)
	}
}

func TestUUIDFormat(t *testing.T) {
	id := uuid()
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		t.Fatalf("invalid UUID format: %q", id)
	}
}

func TestCredentialHash(t *testing.T) {
	secret := "test-device-secret"
	if !constantHashMatch(hash(secret), secret) {
		t.Fatal("expected matching credential hash")
	}
	if constantHashMatch(hash(secret), "different-secret") {
		t.Fatal("different credential unexpectedly matched")
	}
}

func TestBearerComparison(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	if !bearer(req, "admin-token") {
		t.Fatal("matching bearer token rejected")
	}
	if bearer(req, "other-token") {
		t.Fatal("different bearer token accepted")
	}
}

func TestSQLiteServerAgentProtocol(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "euryphos.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	server := withReadyNATSForSetupTest(&Server{db: db, testAdminToken: "admin-test-token", agentBootstrapTokenHash: hash("test-agent-bootstrap-token-0123456789")})
	handler := securityHeaders(legacyAgentJobTestRoutes(server))
		setupBody := `{"username":"test-admin","password":"correct-horse-battery"}`
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusConflict)

	// The same transactional device-creation helper is used only by the NATS
	// bootstrap handler. HTTP Agent enrollment is deliberately not registered.
	facts := enrollmentFacts{Hostname: "test-linux", OSFamily: "linux", OSVersion: "Debian 13"}
	if err := normalizeEnrollmentFacts(&facts); err != nil {
		t.Fatalf("normalize NATS enrollment facts: %v", err)
	}
	enrollmentRequest := httptest.NewRequest(http.MethodPost, "/nats/bootstrap/enroll", nil)
	deviceID, deviceToken, errorCode, err := server.createEnrolledDevice(ctx, enrollmentRequest, facts, "nats")
	if err != nil || errorCode != "" {
		t.Fatalf("create device through NATS bootstrap transaction: code=%s error=%v", errorCode, err)
	}
	enrollment := struct {
		DeviceID    string
		DeviceToken string
		Status      string
	}{DeviceID: deviceID, DeviceToken: deviceToken, Status: "approved"}
	if enrollment.DeviceID == "" || enrollment.DeviceToken == "" || enrollment.Status != "approved" {
		t.Fatalf("unexpected NATS enrollment identity: %+v", enrollment)
	}

	// The former HTTPS enrollment endpoint is absent, regardless of the shared
	// bootstrap credential supplied by a client.
	performRequest(t, handler, http.MethodPost, "/api/v1/enrollment", "wrong-bootstrap-token",
			`{"hostname":"blocked","os_family":"linux"}`, http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/heartbeat", enrollment.DeviceToken,
		`{"hostname":"test-linux","os_family":"linux","os_version":"Debian 13"}`, http.StatusOK)

	// Agent Force Cancel control and outcome are NATS-only. These former
	// device-authenticated HTTPS endpoints must remain absent.
	performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID+"/force-cancellations", enrollment.DeviceToken, "", http.StatusNotFound)
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/jobs/33333333-3333-4333-8333-333333333333/force-cancel-result", enrollment.DeviceToken,
		`{"claim_id":"44444444-4444-4444-8444-444444444444","status":"stopped"}`, http.StatusNotFound)
	if _, err := db.Exec(`UPDATE devices SET local_ip='192.0.2.44', serial_number='SN-TEST-44', manufacturer='Example', model='Test VM', last_boot='2026-12-01T08:30:00Z' WHERE id=?`, enrollment.DeviceID); err != nil { t.Fatal(err) }
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/inventory", enrollment.DeviceToken,
		`{"category":"system","payload":{"cpu":"test-cpu","memory_bytes":8192},"observed_at":"2026-11-24T12:00:00Z"}`, http.StatusAccepted)
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/inventory", enrollment.DeviceToken,
		`{"category":"software","payload":[{"name":"Example","version":"1.2.3"}]}`, http.StatusAccepted)

	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/inventory", enrollment.DeviceToken,
		`{"category":"system","payload":{"cpu":"test-cpu-v2","memory_bytes":16384},"observed_at":"2026-11-24T12:05:00Z"}`, http.StatusAccepted)

	var categories int
	if err := db.QueryRow(`SELECT count(*) FROM device_inventory WHERE device_id = ?`, enrollment.DeviceID).Scan(&categories); err != nil {
		t.Fatalf("query received inventory: %v", err)
	}
	if categories != 2 {
		t.Fatalf("expected two inventory categories, received %d", categories)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/inventory", enrollment.DeviceToken,
		`{"category":"system","payload":{"cpu":"test-cpu-v2","memory_bytes":16384},"observed_at":"2026-11-24T12:10:00Z"}`, http.StatusAccepted)
	var historyRows int
	if err := db.QueryRow(`SELECT count(*) FROM device_inventory_history WHERE device_id=? AND category='system'`, enrollment.DeviceID).Scan(&historyRows); err != nil {
		t.Fatalf("count system history snapshots: %v", err)
	}
	if historyRows != 2 {
		t.Fatalf("unchanged inventory should not add another history snapshot; got %d rows", historyRows)
	}
	// A delayed snapshot must not overwrite newer normalized state or append
	// misleading history after a newer observation has already been accepted.
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+enrollment.DeviceID+"/inventory", enrollment.DeviceToken,
		`{"category":"system","payload":{"cpu":"stale-cpu","memory_bytes":4096},"observed_at":"2026-11-24T12:04:00Z"}`, http.StatusConflict)
	var currentPayload string
	if err := db.QueryRow("SELECT payload FROM device_inventory WHERE device_id=? AND category='system'", enrollment.DeviceID).Scan(&currentPayload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(currentPayload, `"cpu":"test-cpu-v2"`) || strings.Contains(currentPayload, "stale-cpu") {
		t.Fatalf("stale inventory overwrote the latest snapshot: %s", currentPayload)
	}
	if err := db.QueryRow("SELECT count(*) FROM device_inventory_history WHERE device_id=? AND category='system'", enrollment.DeviceID).Scan(&historyRows); err != nil {
		t.Fatal(err)
	}
	if historyRows != 2 {
		t.Fatalf("stale inventory created a history snapshot: %d rows", historyRows)
	}

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID, "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(detail), `"cpu":"test-cpu-v2"`) || strings.Contains(string(detail), "token_hash") {
		t.Fatalf("device detail did not return latest inventory safely: %s", detail)
	}
	history := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID+"/inventory/history?category=system&limit=1", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(history), `"has_more":true`) || !strings.Contains(string(history), `"cpu":"test-cpu-v2"`) {
		t.Fatalf("inventory history pagination failed: %s", history)
	}
	var historyPage struct {
		NextBeforeID int64 `json:"next_before_id"`
	}
	if err := json.Unmarshal(history, &historyPage); err != nil || historyPage.NextBeforeID < 1 {
		t.Fatalf("invalid inventory history cursor: %s (error: %v)", history, err)
	}
	pageTwo := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID+"/inventory/history?category=system&limit=1&before_id="+strconv.FormatInt(historyPage.NextBeforeID, 10), "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(pageTwo), `"cpu":"test-cpu"`) {
		t.Fatalf("inventory history cursor did not return older snapshot: %s", pageTwo)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID, "", "", http.StatusUnauthorized)

	devices := performRequest(t, handler, http.MethodGet, "/api/v1/devices", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(devices), `"hostname":"test-linux"`) || !strings.Contains(string(devices), `"status":"approved"`) {
		t.Fatalf("device inventory not visible through admin API: %s", devices)
	}
	if !strings.Contains(string(devices), `"local_ip":"192.0.2.44"`) || !strings.Contains(string(devices), `"last_boot":"2026-12-01T08:30:00Z"`) { t.Fatalf("device list omitted operator context: %s", devices) }
	if !strings.Contains(string(devices), `"connection_state":"online"`) || !strings.Contains(string(devices), `"first_connected_at":`) || !strings.Contains(string(devices), `"last_connected_at":`) {
		t.Fatalf("server-derived endpoint connection state is missing: %s", devices)
	}
	filtered := performRequest(t, handler, http.MethodGet, "/api/v1/devices?q=192.0.2.44&status=approved&os_family=linux&page=1&page_size=1&connection_state=online&sort=hostname&direction=desc", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(filtered), `"total":1`) || !strings.Contains(string(filtered), `"page_size":1`) || !strings.Contains(string(filtered), `"hostname":"test-linux"`) {
		t.Fatalf("device search/filter/pagination failed: %s", filtered)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/devices?page_size=201", "admin-test-token", "", http.StatusBadRequest)
	stale := time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, "UPDATE devices SET last_seen = ?, last_connected_at = ? WHERE id = ?", stale, stale, enrollment.DeviceID); err != nil {
		t.Fatalf("set stale device contact for presence filter test: %v", err)
	}
	offline := performRequest(t, handler, http.MethodGet, "/api/v1/devices?status=approved&connection_state=offline", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(offline), `"total":1`) || !strings.Contains(string(offline), `"connection_state":"offline"`) {
		t.Fatalf("offline connection-state filter failed: %s", offline)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/devices?connection_state=invalid", "admin-test-token", "", http.StatusBadRequest)

	// The server queues work, the agent claims it, then returns the execution result.
	jobResponse := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"inventory.refresh","device_ids":["`+enrollment.DeviceID+`"]}`, http.StatusAccepted)
	var jobCreated struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(jobResponse, &jobCreated); err != nil || jobCreated.JobID == "" {
		t.Fatalf("invalid job creation response: %s (error: %v)", jobResponse, err)
	}
	commonExecution := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?source_type=action&source_id=inventory.refresh&device_id="+enrollment.DeviceID,
		"admin-test-token", "", http.StatusOK)
	var commonItems []json.RawMessage
	if err := json.Unmarshal(readJSONField(t, commonExecution, "items"), &commonItems); err != nil ||
		len(commonItems) != 1 || readJSONText(t, commonItems[0], "job_id") != jobCreated.JobID ||
		readJSONText(t, commonItems[0], "action_revision_id") == "" {
		t.Fatalf("direct Job invocation is absent from common execution index: %s err=%v", commonExecution, err)
	}

	nextJob := performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+enrollment.DeviceID+"/jobs/next", enrollment.DeviceToken, "", http.StatusOK)
	var claimed struct {
		Job *struct {
			ID string `json:"id"`
			Action string `json:"action"`
			ClaimID string `json:"claim_id"`
			Attempt int `json:"attempt"`
		} `json:"job"`
	}
	if err := json.Unmarshal(nextJob, &claimed); err != nil {
		t.Fatalf("decode claimed job: %v", err)
	}
	if claimed.Job == nil || claimed.Job.ID != jobCreated.JobID || claimed.Job.Action != "inventory.refresh" ||
		len(claimed.Job.ClaimID) != 36 || claimed.Job.Attempt != 1 {
		t.Fatalf("agent did not receive a unique first-attempt claim: %s", nextJob)
	}
	resultBody, err := json.Marshal(map[string]any{
		"claim_id": claimed.Job.ClaimID,
		"status": "succeeded",
		"result": map[string]any{"message": "refreshed"},
	})
	if err != nil {
		t.Fatalf("encode job result: %v", err)
	}
	resultPath := "/api/v1/devices/"+enrollment.DeviceID+"/jobs/"+jobCreated.JobID+"/result"
	performRequest(t, handler, http.MethodPost, resultPath, enrollment.DeviceToken, string(resultBody), http.StatusOK)
	duplicateResult := performRequest(t, handler, http.MethodPost, resultPath, enrollment.DeviceToken, string(resultBody), http.StatusOK)
	if !strings.Contains(string(duplicateResult), `"status":"already_recorded"`) {
		t.Fatalf("duplicate result should be idempotently acknowledged: %s", duplicateResult)
	}
	jobStatus := performRequest(t, handler, http.MethodGet, "/api/v1/jobs/"+jobCreated.JobID, "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(jobStatus), `"status":"completed"`) {
		t.Fatalf("job did not reach completed state: %s", jobStatus)
	}
	commonResults := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?source_type=action&source_id=inventory.refresh&device_id="+enrollment.DeviceID,
		"admin-test-token", "", http.StatusOK)
	commonItems = nil
	if err := json.Unmarshal(readJSONField(t, commonResults, "items"), &commonItems); err != nil ||
		len(commonItems) != 1 || readJSONText(t, commonItems[0], "status") != "succeeded" {
		t.Fatalf("common Results API did not reflect direct Job outcome: %s err=%v", commonResults, err)
	}
	var jobAuditRows int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.execution.result' AND target_id=?", jobCreated.JobID).Scan(&jobAuditRows); err != nil || jobAuditRows != 1 {
		t.Fatalf("job result audit event missing: rows=%d error=%v", jobAuditRows, err)
	}
}


func seedOverdueJobAlertFixture(t *testing.T, db *sql.DB, jobID, deviceID, action, payload, claimID, deviceToken string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO devices(id,status,token_hash,hostname) VALUES(?,'approved',?,?)",
		deviceID, hash(deviceToken), deviceID+"-host"); err != nil {
		t.Fatalf("insert device: %v", err)
	}
	if _, err := db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",
		jobID, action, payload); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	if _, err := db.Exec("INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,updated_at) VALUES(?,?,'running',?,1,datetime('now','-5 minutes'))",
		jobID, deviceID, claimID); err != nil {
		t.Fatalf("insert overdue target: %v", err)
	}
}

func requestJobAlertQueue(t *testing.T, handler http.Handler) (int64, string, string) {
	t.Helper()
	raw := performRequest(t, handler, http.MethodGet, "/api/v1/job-alerts?page=1&page_size=20",
		"admin-test-token", "", http.StatusOK)
	var queue struct {
		Total int `json:"total"`
		OpenCount int `json:"open_count"`
		Items []struct {
			ID int64 `json:"id"`
			ClaimID string `json:"claim_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &queue); err != nil {
		t.Fatalf("decode job alert queue: %v", err)
	}
	if queue.Total < 1 || queue.OpenCount < 1 || len(queue.Items) < 1 || queue.Items[0].ID < 1 {
		t.Fatalf("expected an open overdue alert in queue: %s", raw)
	}
	return queue.Items[0].ID, queue.Items[0].ClaimID, string(raw)
}

func TestJobClaimResolutionOnlyRetiresReclaimedUnstartedClaims(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-claim-resolution.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	const jobID = "55555555-5555-4555-8555-555555555555"
	const deviceID = "22222222-2222-4222-8222-222222222222"
	const claimID = "66666666-6666-4666-8666-666666666666"
	const deviceToken = "claim-resolution-device-token"
	seedOverdueJobAlertFixture(t, db, jobID, deviceID, "inventory.refresh", "{}", claimID, deviceToken)
	if _, err := db.ExecContext(ctx, "UPDATE job_targets SET status='queued',claim_id=NULL,updated_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id=?", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
	ack := resolveNATSJobClaimForTest(t, db, deviceID, jobID, claimID)
	if !ack.Accepted || ack.JournalAction != "retire_if_not_started" {
		t.Fatalf("reclaimed unstarted claim did not return restricted NATS retirement instruction: %+v", ack)
	}
	var currentClaim sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT claim_id FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&currentClaim); err != nil {
		t.Fatal(err)
	}
	if currentClaim.Valid && currentClaim.String != "" {
		t.Fatalf("reclaimed target retained active claim %q", currentClaim.String)
	}
}

func TestJobAlertQueueAcknowledgementAndHeartbeatRecovery(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-alert-ack.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	const jobID = "job-alert-ack"
	const deviceID = "device-alert-ack"
	const claimID = "22222222-2222-4222-8222-222222222222"
	seedOverdueJobAlertFixture(t, db, jobID, deviceID, "inventory.refresh", "{}", claimID, "alert-token")
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",jobStaleAfter:time.Minute}))
	alertID, gotClaimID, queue := requestJobAlertQueue(t, handler)
	if gotClaimID != claimID || !strings.Contains(queue, "\"retry_allowed\":true") {
		t.Fatalf("queue did not expose the active claim and safe retry classification: %s", queue)
	}
	ackBody := "{\"reason\":\"Reviewed endpoint heartbeat and contacted the operator.\"}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID,10)+"/acknowledge",
		"admin-test-token", ackBody, http.StatusOK)
	var targetStatus string
	if err := db.QueryRowContext(ctx, "SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&targetStatus); err != nil {
		t.Fatal(err)
	}
	if targetStatus != "running" {
		t.Fatalf("acknowledging an alert must not change target execution state: %q", targetStatus)
	}
	var ackAudit int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.alert.acknowledged' AND target_id=?", jobID+"/"+deviceID).Scan(&ackAudit); err != nil || ackAudit != 1 {
		t.Fatalf("acknowledgement audit missing: rows=%d err=%v", ackAudit, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE job_targets SET updated_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id=?", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
	// A new handler instance simulates a server process restart while SQLite
	// retains the outstanding alert record.
	restartedHandler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",jobStaleAfter:time.Minute}))
	raw := performRequest(t, restartedHandler, http.MethodGet, "/api/v1/job-alerts?page=1&page_size=20",
		"admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(raw), "\"total\":0") {
		t.Fatalf("recovered alert should leave the active review queue: %s", raw)
	}
	var alertStatus, resolution string
	if err := db.QueryRowContext(ctx, "SELECT status,resolution FROM job_alerts WHERE id=?", alertID).Scan(&alertStatus,&resolution); err != nil {
		t.Fatal(err)
	}
	if alertStatus != "recovered" || resolution != "heartbeat_resumed" {
		t.Fatalf("heartbeat recovery was not persisted: status=%q resolution=%q", alertStatus, resolution)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.alert.recovered' AND target_id=?", jobID+"/"+deviceID).Scan(&ackAudit); err != nil || ackAudit != 1 {
		t.Fatalf("heartbeat recovery audit missing: rows=%d err=%v", ackAudit, err)
	}
}

func TestJobAlertResolutionMarksOutcomeIndeterminateAndRejectsLateResult(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-alert-indeterminate.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	const jobID = "77777777-7777-4777-8777-777777777777"
	const deviceID = "88888888-8888-4888-8888-888888888888"
	const claimID = "33333333-3333-4333-8333-333333333333"
	const deviceToken = "indeterminate-device-token"
	seedOverdueJobAlertFixture(t, db, jobID, deviceID, "inventory.refresh", "{}", claimID, deviceToken)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",jobStaleAfter:time.Minute}))
	alertID, _, _ := requestJobAlertQueue(t, handler)
	body := "{\"decision\":\"mark_indeterminate\",\"expected_claim_id\":\"33333333-3333-4333-8333-333333333333\",\"reason\":\"Endpoint could not be reached; execution outcome cannot be verified.\",\"confirm\":true}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID,10)+"/resolve",
		"admin-test-token", body, http.StatusOK)
	var targetStatus, jobStatus, alertStatus string
	if err := db.QueryRowContext(ctx, "SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&targetStatus); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT status FROM jobs WHERE id=?", jobID).Scan(&jobStatus); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT status FROM job_alerts WHERE id=?", alertID).Scan(&alertStatus); err != nil { t.Fatal(err) }
	if targetStatus != "indeterminate" || jobStatus != "completed_with_errors" || alertStatus != "resolved" {
		t.Fatalf("unexpected indeterminate resolution: target=%q job=%q alert=%q", targetStatus, jobStatus, alertStatus)
	}
	lateResult := "{\"claim_id\":\"33333333-3333-4333-8333-333333333333\",\"status\":\"succeeded\",\"result\":{\"message\":\"late success\"}}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", deviceToken, lateResult, http.StatusConflict)
	resolution := resolveNATSJobClaimForTest(t, db, deviceID, jobID, claimID)
	if !resolution.Accepted || resolution.JournalAction != "retire" {
		t.Fatalf("explicit indeterminate decision did not authorize NATS journal retirement: %+v", resolution)
	}
	var eventCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.target.marked_indeterminate' AND target_id=?", jobID+"/"+deviceID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("indeterminate resolution audit missing: rows=%d err=%v", eventCount, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.execution.result' AND target_id=?", jobID).Scan(&eventCount); err != nil || eventCount != 0 {
		t.Fatalf("late agent result must not be audited as accepted: rows=%d err=%v", eventCount, err)
	}
}

func TestJobAlertRetryRequiresSafeActionAndStoppedConfirmation(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-alert-retry.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	const jobID = "99999999-9999-4999-8999-999999999999"
	const deviceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const claimID = "44444444-4444-4444-8444-444444444444"
	const deviceToken = "retry-device-token"
	seedOverdueJobAlertFixture(t, db, jobID, deviceID, "inventory.refresh", "{}", claimID, deviceToken)
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",jobStaleAfter:time.Minute}))
	alertID, _, _ := requestJobAlertQueue(t, handler)
	base := "{\"decision\":\"retry\",\"expected_claim_id\":\"44444444-4444-4444-8444-444444444444\",\"reason\":\"Confirmed the old worker process is no longer running.\"}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID,10)+"/resolve",
		"admin-test-token", base, http.StatusBadRequest)
	valid := "{\"decision\":\"retry\",\"expected_claim_id\":\"44444444-4444-4444-8444-444444444444\",\"reason\":\"Confirmed the old worker process is no longer running.\",\"confirm\":true,\"confirm_previous_execution_stopped\":true}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID,10)+"/resolve",
		"admin-test-token", valid, http.StatusOK)
	var status string
	var activeClaim sql.NullString
	var attempts int
	if err := db.QueryRowContext(ctx, "SELECT status,claim_id,attempt_count FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&status,&activeClaim,&attempts); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || activeClaim.Valid || attempts != 1 {
		t.Fatalf("safe retry did not create a fresh queued delivery: status=%q claim=%#v attempts=%d", status, activeClaim, attempts)
	}
	lateResult := "{\"claim_id\":\"44444444-4444-4444-8444-444444444444\",\"status\":\"succeeded\",\"result\":{\"message\":\"late old result\"}}"
	performRequest(t, handler, http.MethodPost,
		"/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result", deviceToken, lateResult, http.StatusConflict)
	resolution := resolveNATSJobClaimForTest(t, db, deviceID, jobID, claimID)
	if !resolution.Accepted || resolution.JournalAction != "retire" {
		t.Fatalf("explicit retry decision did not authorize old NATS journal retirement: %+v", resolution)
	}
	next := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", deviceToken, "", http.StatusOK)
	var delivery struct {
		Job *struct {
			ClaimID string `json:"claim_id"`
			Attempt int `json:"attempt"`
		} `json:"job"`
	}
	if err := json.Unmarshal(next,&delivery); err != nil { t.Fatal(err) }
	if delivery.Job == nil || delivery.Job.ClaimID == claimID || delivery.Job.Attempt != 2 {
		t.Fatalf("retry did not issue a new claim generation: %s", next)
	}
	var retryAudit int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.target.retry_authorized' AND target_id=?", jobID+"/"+deviceID).Scan(&retryAudit); err != nil || retryAudit != 1 {
		t.Fatalf("retry authorization audit missing: rows=%d err=%v", retryAudit, err)
	}
}

func TestJobAlertRetryRejectsNonIdempotentActions(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-alert-no-retry.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	const jobID = "job-alert-no-retry"
	const deviceID = "device-alert-no-retry"
	const claimID = "55555555-5555-4555-8555-555555555555"
	seedOverdueJobAlertFixture(t, db, jobID, deviceID, "device.reboot", "{}", claimID, "no-retry-device-token")
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",jobStaleAfter:time.Minute}))
	alertID, _, queue := requestJobAlertQueue(t, handler)
	if !strings.Contains(queue, "\"retry_allowed\":false") {
		t.Fatalf("non-idempotent action was exposed as retryable: %s", queue)
	}
	body := "{\"decision\":\"retry\",\"expected_claim_id\":\"55555555-5555-4555-8555-555555555555\",\"reason\":\"Confirmed previous execution stopped before retry request.\",\"confirm\":true,\"confirm_previous_execution_stopped\":true}"
	raw := performRequest(t, handler, http.MethodPost,
		"/api/v1/job-alerts/"+strconv.FormatInt(alertID,10)+"/resolve",
		"admin-test-token", body, http.StatusConflict)
	if !strings.Contains(string(raw), "\"retry_not_safe\"") {
		t.Fatalf("non-idempotent retry was not explicitly blocked: %s", raw)
	}
	var status string
	if err := db.QueryRowContext(ctx, "SELECT status FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&status); err != nil || status != "running" {
		t.Fatalf("blocked retry changed target state: status=%q err=%v", status, err)
	}
	var rejectedAudit int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='job.target.retry_rejected' AND target_id=?", jobID+"/"+deviceID).Scan(&rejectedAudit); err != nil || rejectedAudit != 1 {
		t.Fatalf("blocked non-idempotent retry audit missing: rows=%d err=%v", rejectedAudit, err)
	}
}

func TestCreateJobRejectsOutOfScopeSoftwareDistribution(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "software-actions.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx,
		"INSERT INTO devices(id,hostname,os_family,os_version,status) VALUES(?,?,?,?,?)",
		"device-software-scope", "test-endpoint", "linux", "test", "approved"); err != nil {
		t.Fatal(err)
	}
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	for _, action := range []string{"software.install", "software.uninstall"} {
		body := fmt.Sprintf(`{"action":%q,"device_ids":["device-software-scope"],"payload":{}}`, action)
		raw := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token", body, http.StatusBadRequest)
		if !strings.Contains(string(raw), "invalid_action_or_targets") {
			t.Fatalf("out-of-scope action %q was not rejected by the action allow-list: %s", action, raw)
		}
	}
	// OS patch management remains a separate, approved action surface.
	patchBody := `{"action":"patch.install","device_ids":["device-software-scope"],"payload":{}}`
	patchResult := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token", patchBody, http.StatusAccepted)
	if !strings.Contains(string(patchResult), `"status":"queued"`) {
		t.Fatalf("patch.install was incorrectly removed with general software distribution: %s", patchResult)
	}
}

func TestSafeJobRetryClassification(t *testing.T) {
	cases := []struct {
		action, payload string
		want bool
	}{
		{"inventory.refresh", "{}", true},
		{"service.control", "{\"service_name\":\"spooler\",\"operation\":\"start\"}", true},
		{"service.control", "{\"service_name\":\"spooler\",\"operation\":\"disable\"}", true},
		{"service.control", "{\"service_name\":\"spooler\",\"operation\":\"restart\"}", false},
		{"patch.install", "{}", false},
		{"device.reboot", "{}", false},
		{"agent.update", "{}", false},
	}
	for _, item := range cases {
		got, _ := safeJobRetry(item.action, []byte(item.payload))
		if got != item.want {
			t.Errorf("safeJobRetry(%q,%s)=%v, want %v", item.action, item.payload, got, item.want)
		}
	}
}

func TestJobAPIReportsOverdueRunningTargetsWithoutChangingExecutionState(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "stale-jobs.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate database: %v", err)
	}

	for _, deviceID := range []string{"device-stale", "device-current"} {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO devices(id,status) VALUES(?, 'approved')", deviceID); err != nil {
			t.Fatalf("insert %s: %v", deviceID, err)
		}
	}
	const jobID = "job-stale-heartbeat"
	if _, err := db.ExecContext(ctx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?, 'service.control', '{}', 'running')", jobID); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO job_targets(job_id,device_id,status,updated_at)
		VALUES(?, 'device-stale', 'running', datetime('now','-5 minutes')),
		      (?, 'device-current', 'running', CURRENT_TIMESTAMP)`, jobID, jobID); err != nil {
		t.Fatalf("insert job targets: %v", err)
	}

	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token", jobStaleAfter: time.Minute}))
	list := performRequest(t, handler, http.MethodGet, "/api/v1/jobs?page=1&page_size=10", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(list), `"stale_running":1`) {
		t.Fatalf("job list did not report exactly one overdue running target: %s", list)
	}

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/jobs/"+jobID, "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(detail), `"heartbeat_state":"overdue"`) ||
		!strings.Contains(string(detail), `"heartbeat_state":"current"`) {
		t.Fatalf("job detail did not distinguish overdue and current heartbeats: %s", detail)
	}
	var running int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM job_targets WHERE job_id=? AND status='running'", jobID).Scan(&running); err != nil {
		t.Fatalf("query execution state: %v", err)
	}
	if running != 2 {
		t.Fatalf("stale heartbeat indicator changed real execution state; running targets=%d, want 2", running)
	}
}

func TestJobClaimsRejectStaleResultsAndAcceptDuplicateTerminalResults(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-claims.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate database: %v", err)
	}

	const deviceID = "device-claim-test"
	const jobID = "job-claim-test"
	const token = "claim-test-token"
	const oldClaimID = "11111111-1111-4111-8111-111111111111"
	if _, err := db.ExecContext(ctx,
		"INSERT INTO devices(id,status,token_hash) VALUES(?, 'approved', ?)", deviceID, hash(token)); err != nil {
		t.Fatalf("insert device: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?, 'inventory.refresh', '{}', 'queued')", jobID); err != nil {
		t.Fatalf("insert job: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO job_targets(
		job_id,device_id,status,claim_id,attempt_count,updated_at)
		VALUES(?,?,'received',?,1,datetime('now','-16 minutes'))`,
		jobID, deviceID, oldClaimID); err != nil {
		t.Fatalf("insert expired delivery claim: %v", err)
	}

	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db}))
	claimedBody := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/"+deviceID+"/jobs/next", token, "", http.StatusOK)
	var claimed struct {
		Job *struct {
			ID string `json:"id"`
			ClaimID string `json:"claim_id"`
			Attempt int `json:"attempt"`
		} `json:"job"`
	}
	if err := json.Unmarshal(claimedBody, &claimed); err != nil {
		t.Fatalf("decode reclaimed job: %v", err)
	}
	if claimed.Job == nil || claimed.Job.ID != jobID || claimed.Job.ClaimID == "" ||
		claimed.Job.ClaimID == oldClaimID || claimed.Job.Attempt != 2 {
		t.Fatalf("reclaimed job did not receive a new claim and incremented attempt: %s", claimedBody)
	}

	resultPath := "/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result"
	oldResult := `{"claim_id":"`+oldClaimID+`","status":"succeeded","result":{"message":"stale"}}`
	performRequest(t, handler, http.MethodPost, resultPath, token, oldResult, http.StatusConflict)

	var status, activeClaim string
	var attempts int
	if err := db.QueryRowContext(ctx,
		"SELECT status,claim_id,attempt_count FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).
		Scan(&status, &activeClaim, &attempts); err != nil {
		t.Fatalf("read active delivery attempt: %v", err)
	}
	if status != "received" || activeClaim != claimed.Job.ClaimID || attempts != 2 {
		t.Fatalf("stale result changed active attempt: status=%q claim=%q attempts=%d", status, activeClaim, attempts)
	}

	startedBody := `{"claim_id":"`+claimed.Job.ClaimID+`","status":"started","result":{"message":"started"}}`
	performRequest(t, handler, http.MethodPost, resultPath, token, startedBody, http.StatusOK)
	if _, err := db.ExecContext(ctx,
		"UPDATE job_targets SET updated_at=datetime('now','-3 minutes') WHERE job_id=? AND device_id=?", jobID, deviceID); err != nil {
		t.Fatalf("age running job timestamp: %v", err)
	}
	var beforeHeartbeat string
	if err := db.QueryRowContext(ctx,
		"SELECT updated_at FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&beforeHeartbeat); err != nil {
		t.Fatalf("read aged running timestamp: %v", err)
	}
	duplicateStarted := performRequest(t, handler, http.MethodPost, resultPath, token, startedBody, http.StatusOK)
	if !strings.Contains(string(duplicateStarted), `"status":"heartbeat_recorded"`) {
		t.Fatalf("duplicate started acknowledgement did not renew running timestamp: %s", duplicateStarted)
	}
	var renewedAt string
	if err := db.QueryRowContext(ctx,
		"SELECT updated_at FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).Scan(&renewedAt); err != nil {
		t.Fatalf("read renewed running timestamp: %v", err)
	}
	if renewedAt <= beforeHeartbeat {
		t.Fatalf("running timestamp was not renewed: before=%q after=%q", beforeHeartbeat, renewedAt)
	}
	succeededBody := `{"claim_id":"`+claimed.Job.ClaimID+`","status":"succeeded","result":{"message":"done"}}`
	performRequest(t, handler, http.MethodPost, resultPath, token, succeededBody, http.StatusOK)
	duplicate := performRequest(t, handler, http.MethodPost, resultPath, token, succeededBody, http.StatusOK)
	if !strings.Contains(string(duplicate), `"status":"already_recorded"`) {
		t.Fatalf("duplicate terminal result was not idempotently acknowledged: %s", duplicate)
	}
	conflictingTerminal := `{"claim_id":"`+claimed.Job.ClaimID+`","status":"failed","error":"late-conflict"}`
	performRequest(t, handler, http.MethodPost, resultPath, token, conflictingTerminal, http.StatusConflict)

	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='job.execution.result' AND target_id=?", jobID).Scan(&attempts); err != nil {
		t.Fatalf("count accepted result audit events: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected only started and succeeded audit events, got %d", attempts)
	}
}

func TestMigrationAddsJobClaimColumnsToExistingDatabase(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-claim-migration.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `CREATE TABLE job_targets (
		job_id TEXT NOT NULL,
		device_id TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'queued',
		result TEXT,
		error TEXT,
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY(job_id,device_id)
	)`); err != nil {
		t.Fatalf("create previous-version job_targets table: %v", err)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("upgrade previous-version database in place: %v", err)
	}
	var claimID sql.NullString
	var attemptCount int
	if err := db.QueryRowContext(ctx,
		"SELECT claim_id,attempt_count FROM job_targets LIMIT 1").Scan(&claimID, &attemptCount); err != nil && err != sql.ErrNoRows {
		t.Fatalf("query additive job claim columns: %v", err)
	}
	var columns int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM pragma_table_info('job_targets') WHERE name IN ('claim_id','attempt_count')").Scan(&columns); err != nil {
		t.Fatalf("inspect job_targets schema: %v", err)
	}
	if columns != 2 {
		t.Fatalf("expected additive claim columns on existing table, got %d", columns)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM schema_migrations WHERE version=13").Scan(&columns); err != nil || columns != 1 {
		t.Fatalf("schema version 13 marker missing: count=%d error=%v", columns, err)
	}
}

func TestNextJobReclaimsExpiredReceiveAndDispatchesRunningJobs(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-leases.db"))
	if err != nil {
		t.Fatalf("open SQLite database: %v", err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate database: %v", err)
	}

	devices := []struct {
		id    string
		token string
	}{
		{"device-expired", "expired-token"},
		{"device-active", "active-token"},
		{"device-running", "running-token"},
		{"device-running-queued", "running-queued-token"},
	}
	for _, device := range devices {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO devices(id,status,token_hash) VALUES(?, 'approved', ?)",
			device.id, hash(device.token)); err != nil {
			t.Fatalf("insert %s: %v", device.id, err)
		}
	}
	jobs := []struct {
		id     string
		status string
	}{
		{"job-expired", "queued"},
		{"job-active", "queued"},
		{"job-running", "running"},
	}
	for _, job := range jobs {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO jobs(id,action,payload,status) VALUES(?, 'inventory.refresh', '{}', ?)",
			job.id, job.status); err != nil {
			t.Fatalf("insert %s: %v", job.id, err)
		}
	}
	for _, target := range []struct {
		jobID     string
		deviceID  string
		status    string
		updatedAt string
	}{
		{"job-expired", "device-expired", "received", "datetime('now','-16 minutes')"},
		{"job-active", "device-active", "received", "CURRENT_TIMESTAMP"},
		{"job-running", "device-running", "running", "CURRENT_TIMESTAMP"},
		{"job-running", "device-running-queued", "queued", "CURRENT_TIMESTAMP"},
	} {
		query := "INSERT INTO job_targets(job_id,device_id,status,updated_at) VALUES(?,?,?, " + target.updatedAt + ")"
		if _, err := db.ExecContext(ctx, query, target.jobID, target.deviceID, target.status); err != nil {
			t.Fatalf("insert target %s/%s: %v", target.jobID, target.deviceID, err)
		}
	}

	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db}))
	var expiredResponse struct {
		Job *struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	expiredBody := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/device-expired/jobs/next", "expired-token", "", http.StatusOK)
	if err := json.Unmarshal(expiredBody, &expiredResponse); err != nil {
		t.Fatalf("decode recovered job response: %v", err)
	}
	if expiredResponse.Job == nil || expiredResponse.Job.ID != "job-expired" {
		t.Fatalf("expired received job was not reclaimed: %s", expiredBody)
	}

	var activeResponse struct {
		Job *json.RawMessage `json:"job"`
	}
	activeBody := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/device-active/jobs/next", "active-token", "", http.StatusOK)
	if err := json.Unmarshal(activeBody, &activeResponse); err != nil {
		t.Fatalf("decode active lease response: %v", err)
	}
	if activeResponse.Job != nil {
		t.Fatalf("unexpired received job was delivered twice: %s", activeBody)
	}

	var runningResponse struct {
		Job *struct {
			ID string `json:"id"`
		} `json:"job"`
	}
	runningBody := performRequest(t, handler, http.MethodGet,
		"/api/v1/devices/device-running-queued/jobs/next", "running-queued-token", "", http.StatusOK)
	if err := json.Unmarshal(runningBody, &runningResponse); err != nil {
		t.Fatalf("decode running job response: %v", err)
	}
	if runningResponse.Job == nil || runningResponse.Job.ID != "job-running" {
		t.Fatalf("queued target was not dispatched while another target was running: %s", runningBody)
	}

	var recoveryAuditCount int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='job.target.requeued' AND target_id='device-expired'").Scan(&recoveryAuditCount); err != nil {
		t.Fatalf("count job recovery audit events: %v", err)
	}
	if recoveryAuditCount != 1 {
		t.Fatalf("expected one recovery audit event, got %d", recoveryAuditCount)
	}
}

func TestGroupsUseDirectoryAndLinuxCompatibleAttributes(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "groups.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,hostname,os_family,os_version,os_distribution,directory_type,directory_domain,organizational_unit,directory_site) VALUES(?,?,?,?,?,?,?,?,?)",
		"group-device","linux-workstation","linux","Debian 13","debian","active_directory","corp.example","Engineering/Linux","HQ")
	if err != nil { t.Fatal(err) }
	server := &Server{db:db,testAdminToken:"admin-test-token",onlineGrace:time.Minute}
	handler := securityHeaders(legacyAgentJobTestRoutes(server))
	raw := performRequest(t,handler,http.MethodPost,"/api/v1/groups","admin-test-token",
		"{\"name\":\"Linux Directory Fleet\",\"group_type\":\"dynamic\",\"match_operator\":\"all\",\"rules\":[{\"field\":\"os_family\",\"operator\":\"eq\",\"value\":\"linux\"},{\"field\":\"directory_domain\",\"operator\":\"eq\",\"value\":\"corp.example\"},{\"field\":\"organizational_unit\",\"operator\":\"contains\",\"value\":\"Engineering\"},{\"field\":\"directory_site\",\"operator\":\"eq\",\"value\":\"HQ\"}]}",
		http.StatusCreated)
	var group map[string]any
	if err:=json.Unmarshal(raw,&group);err!=nil { t.Fatal(err) }
	id:=int64(group["id"].(float64))
	members:=performRequest(t,handler,http.MethodGet,"/api/v1/groups/"+strconv.FormatInt(id,10)+"/members","admin-test-token","",http.StatusOK)
	if !strings.Contains(string(members),"group-device") {
		t.Fatalf("dynamic group did not evaluate cross-platform attributes: %s",members)
	}
	performRequest(t,handler,http.MethodPost,"/api/v1/groups","admin-test-token",
		"{\"name\":\"Bad Rule\",\"group_type\":\"dynamic\",\"rules\":[{\"field\":\"token_hash\",\"operator\":\"eq\",\"value\":\"secret\"}]}",
		http.StatusBadRequest)
	var auditCount int
	if err:=db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='group.created'").Scan(&auditCount);err!=nil || auditCount!=1 {
		t.Fatalf("group creation audit missing: count=%d error=%v",auditCount,err)
	}
}

func TestDuplicateMergePreservesAgentCredential(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "merge.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatal(err) }
	canonical, source := "canonical-device", "duplicate-device"
	_,err=db.Exec("INSERT INTO devices(id,hostname,manufacturer,model,serial_number,smbios_uuid,status,token_hash) VALUES(?,?,?,?,?,?,?,?)",
		canonical,"workstation-a","Contoso","Model X","SERIAL-77","11111111-2222-3333-4444-555555555555","approved",hash("canonical-token"))
	if err!=nil { t.Fatal(err) }
	_,err=db.Exec(`INSERT INTO devices(id,hostname,manufacturer,model,serial_number,smbios_uuid,
		directory_domain,organizational_unit,os_distribution,cpu_model,memory_total_bytes,status,token_hash)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		source,"workstation-b","Contoso","Model X","SERIAL-77","11111111-2222-3333-4444-555555555555",
		"corp.example","Servers/Finance","windows","Example CPU",17179869184,"approved",hash("source-token"))
	if err!=nil { t.Fatal(err) }
	_,err=db.Exec(`INSERT INTO device_storage_disks(device_id,disk_key,name,model,capacity_bytes,observed_at)
		VALUES(?,?,?,?,?,?)`,source,"disk0","nvme0n1","Merge Test NVMe",1099511627777,time.Now().UTC().Format(time.RFC3339Nano))
	if err!=nil { t.Fatal(err) }
	_,err=db.Exec(`INSERT INTO device_storage_volumes(device_id,volume_key,name,filesystem,mount_point,capacity_bytes,free_bytes,observed_at)
		VALUES(?,?,?,?,?,?,?,?)`,source,"rootfs","root","ext4","/",1099511627777,549755813889,time.Now().UTC().Format(time.RFC3339Nano))
	if err!=nil { t.Fatal(err) }
	_,err=db.Exec(`INSERT INTO device_services(device_id,service_key,name,manager,active_state,start_type,status,observed_at)
		VALUES(?,?,?,?,?,?,?,?)`,source,"sshd.service","sshd.service","systemd","active","enabled","active",time.Now().UTC().Format(time.RFC3339Nano))
	if err!=nil { t.Fatal(err) }
	tx,err:=db.BeginTx(ctx,nil)
	if err!=nil { t.Fatal(err) }
	if err:=(&Server{db:db}).recordDuplicateCandidates(ctx,tx,source);err!=nil { tx.Rollback();t.Fatal(err) }
	if err:=tx.Commit();err!=nil { t.Fatal(err) }
	server:=&Server{db:db,testAdminToken:"admin-test-token",onlineGrace:time.Minute}
	handler:=securityHeaders(legacyAgentJobTestRoutes(server))
	candidates:=performRequest(t,handler,http.MethodGet,"/api/v1/devices/"+source+"/duplicates","admin-test-token","",http.StatusOK)
	if !strings.Contains(string(candidates),canonical) { t.Fatalf("duplicate candidate not returned: %s",candidates) }
	performRequest(t,handler,http.MethodPost,"/api/v1/devices/"+source+"/merge","admin-test-token",
		"{\"canonical_device_id\":\""+canonical+"\"}",http.StatusOK)
	performRequest(t,handler,http.MethodPost,"/api/v1/devices/"+source+"/heartbeat","source-token",
		"{\"hostname\":\"merged-host\",\"os_family\":\"linux\"}",http.StatusOK)
	var hostname,status,mergedInto string
	if err:=db.QueryRow("SELECT hostname,status,COALESCE(merged_into,'') FROM devices WHERE id=?",canonical).Scan(&hostname,&status,&mergedInto);err!=nil {
		t.Fatal(err)
	}
	if hostname!="merged-host" || status!="approved" || mergedInto!="" {
		t.Fatalf("old credential did not route to canonical device: hostname=%q status=%q merged_into=%q",hostname,status,mergedInto)
	}
	if err:=db.QueryRow("SELECT status,merged_into FROM devices WHERE id=?",source).Scan(&status,&mergedInto);err!=nil {
		t.Fatal(err)
	}
	if status!="merged" || mergedInto!=canonical { t.Fatalf("source alias not retained: status=%q merged_into=%q",status,mergedInto) }
	var directoryDomain,ou,distribution,cpuModel string
	var memoryTotal int64
	if err:=db.QueryRow("SELECT directory_domain,organizational_unit,os_distribution,cpu_model,memory_total_bytes FROM devices WHERE id=?",canonical).
		Scan(&directoryDomain,&ou,&distribution,&cpuModel,&memoryTotal);err!=nil { t.Fatal(err) }
	if directoryDomain!="corp.example" || ou!="Servers/Finance" || distribution!="windows" ||
		cpuModel!="Example CPU" || memoryTotal!=17179869184 {
		t.Fatalf("merge did not fill canonical typed fields: domain=%q ou=%q distro=%q cpu=%q memory=%d",
			directoryDomain,ou,distribution,cpuModel,memoryTotal)
	}
	var diskCount,volumeCount int
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_disks WHERE device_id=?",canonical).Scan(&diskCount);err!=nil { t.Fatal(err) }
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_volumes WHERE device_id=?",canonical).Scan(&volumeCount);err!=nil { t.Fatal(err) }
	if diskCount!=1 || volumeCount!=1 { t.Fatalf("merge did not preserve storage rows: disks=%d volumes=%d",diskCount,volumeCount) }
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_disks WHERE device_id=?",source).Scan(&diskCount);err!=nil { t.Fatal(err) }
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_volumes WHERE device_id=?",source).Scan(&volumeCount);err!=nil { t.Fatal(err) }
	if diskCount!=0 || volumeCount!=0 { t.Fatalf("merged source still owns storage rows: disks=%d volumes=%d",diskCount,volumeCount) }
	var serviceCount int
	if err:=db.QueryRow("SELECT count(*) FROM device_services WHERE device_id=?",canonical).Scan(&serviceCount);err!=nil { t.Fatal(err) }
	if serviceCount!=1 { t.Fatalf("merge did not preserve service rows: %d",serviceCount) }
	if err:=db.QueryRow("SELECT count(*) FROM device_services WHERE device_id=?",source).Scan(&serviceCount);err!=nil { t.Fatal(err) }
	if serviceCount!=0 { t.Fatalf("merged source still owns service rows: %d",serviceCount) }
}

func TestDuplicateDetectionFallsBackToSerialManufacturerModel(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "serial-duplicates.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid,status) VALUES(?,?,?,?,?,?)",
		"serial-canonical", "Acme", "Widget", "ser-123", "", "approved")
	if err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid) VALUES(?,?,?,?,?)",
		"serial-duplicate", "ACME", "Widget", "SER-123", "")
	if err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid) VALUES(?,?,?,?,?)",
		"placeholder-one", "OEM", "Default String", "To be filled by O.E.M.", "00000000-0000-0000-0000-000000000000")
	if err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid) VALUES(?,?,?,?,?)",
		"placeholder-two", "OEM", "Default String", "to be filled by o.e.m.", "00000000-0000-0000-0000-000000000000")
	if err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid) VALUES(?,?,?,?,?)",
		"unknown-uuid-one", "OEM A", "Model A", "", "unknown")
	if err != nil { t.Fatal(err) }
	_, err = db.Exec("INSERT INTO devices(id,manufacturer,model,serial_number,smbios_uuid) VALUES(?,?,?,?,?)",
		"unknown-uuid-two", "OEM B", "Model B", "", "UNKNOWN")
	if err != nil { t.Fatal(err) }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { t.Fatal(err) }
	server := withReadyNATSForSetupTest(&Server{db: db})
	if err := server.recordDuplicateCandidates(ctx, tx, "serial-duplicate"); err != nil { tx.Rollback(); t.Fatal(err) }
	if err := server.recordDuplicateCandidates(ctx, tx, "placeholder-two"); err != nil { tx.Rollback(); t.Fatal(err) }
	if err := server.recordDuplicateCandidates(ctx, tx, "unknown-uuid-two"); err != nil { tx.Rollback(); t.Fatal(err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	var matchedOn string
	if err := db.QueryRow("SELECT matched_on FROM device_duplicate_candidates WHERE device_id='serial-duplicate' AND candidate_device_id='serial-canonical'").Scan(&matchedOn); err != nil {
		t.Fatalf("serial fallback candidate not found: %v", err)
	}
	if matchedOn != "serial_manufacturer_model" { t.Fatalf("unexpected duplicate match reason: %q", matchedOn) }
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token"}))
	sourceView := performRequest(t,handler,http.MethodGet,"/api/v1/devices/serial-duplicate/duplicates","admin-test-token","",http.StatusOK)
	if !strings.Contains(string(sourceView), `"merge_source_id":"serial-duplicate"`) ||
		!strings.Contains(string(sourceView), `"merge_canonical_id":"serial-canonical"`) ||
		!strings.Contains(string(sourceView), `"merge_allowed":true`) {
		t.Fatalf("duplicate source view did not expose the safe merge direction: %s",sourceView)
	}
	canonicalView := performRequest(t,handler,http.MethodGet,"/api/v1/devices/serial-canonical/duplicates","admin-test-token","",http.StatusOK)
	if !strings.Contains(string(canonicalView), `"device_id":"serial-duplicate"`) ||
		!strings.Contains(string(canonicalView), `"merge_source_id":"serial-duplicate"`) ||
		!strings.Contains(string(canonicalView), `"merge_canonical_id":"serial-canonical"`) {
		t.Fatalf("canonical-side duplicate view failed: %s",canonicalView)
	}
	var placeholderMatches int
	if err := db.QueryRow("SELECT count(*) FROM device_duplicate_candidates WHERE device_id='placeholder-two'").Scan(&placeholderMatches); err != nil { t.Fatal(err) }
	if placeholderMatches != 0 { t.Fatalf("OEM placeholder identifiers must not create duplicate candidates, got %d", placeholderMatches) }
	if err := db.QueryRow("SELECT count(*) FROM device_duplicate_candidates WHERE device_id='unknown-uuid-two'").Scan(&placeholderMatches); err != nil { t.Fatal(err) }
	if placeholderMatches != 0 { t.Fatalf("placeholder SMBIOS UUIDs must not create duplicate candidates, got %d", placeholderMatches) }
}
func TestAdminSessionAuditSuccessAndFailure(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"audit.db"))
	if err!=nil { t.Fatal(err) }
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatal(err) }
	handler:=securityHeaders(legacyAgentJobTestRoutes(withReadyNATSForSetupTest(&Server{db:db,testAdminToken:"admin-test-token"})))
		setupBody := `{"username":"audit-admin","password":"correct-horse-battery"}`
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)
	performRequest(t,handler,http.MethodPost,"/api/v1/auth/session","bad-token",`{"username":"audit-admin","password":"incorrect-password"}`,http.StatusUnauthorized)
	performRequest(t,handler,http.MethodGet,"/api/v1/groups","bad-token","",http.StatusUnauthorized)
	performRequest(t,handler,http.MethodPost,"/api/v1/auth/session","",`{"username":"audit-admin","password":"correct-horse-battery"}`,http.StatusOK)
	var failures,successes int
	if err:=db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type IN ('auth.admin.failure','auth.login.failure')").Scan(&failures);err!=nil { t.Fatal(err) }
	if err:=db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='auth.login.success'").Scan(&successes);err!=nil { t.Fatal(err) }
	if failures!=2 || successes!=1 { t.Fatalf("unexpected auth audit rows: failures=%d successes=%d",failures,successes) }
}

func TestDynamicGroupMembershipRemovesWhenAttributeIsCleared(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "dynamic-group-null.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO devices(id,hostname,os_family,status) VALUES(?,?,?,?)",
		"nullable-device", "nullable-host", "linux", "approved"); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "admin-test-token"}
	handler := securityHeaders(legacyAgentJobTestRoutes(server))
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		`{"name":"Linux Devices","group_type":"dynamic","match_operator":"all","rules":[{"field":"os_family","operator":"eq","value":"linux"}]}`,
		http.StatusCreated)
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID < 1 {
		t.Fatalf("invalid group creation response: %s (%v)", raw, err)
	}

	var before int
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id=?",
		created.ID, "nullable-device").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if before != 1 {
		t.Fatalf("expected device to match before attribute was cleared; membership count=%d", before)
	}
	if _, err := db.Exec("UPDATE devices SET os_family='' WHERE id=?", "nullable-device"); err != nil {
		t.Fatal(err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.refreshDynamicMemberships(ctx, tx, "nullable-device"); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var after int
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id=?",
		created.ID, "nullable-device").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != 0 {
		t.Fatalf("stale dynamic membership remained after its attribute was cleared; membership count=%d", after)
	}

	// A blank attribute must not satisfy "not equal" either.
	negativeRaw := performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		`{"name":"Non-Windows Devices","group_type":"dynamic","match_operator":"all","rules":[{"field":"os_family","operator":"ne","value":"windows"}]}`,
		http.StatusCreated)
	var negativeGroup struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(negativeRaw, &negativeGroup); err != nil || negativeGroup.ID < 1 {
		t.Fatalf("invalid negative group creation response: %s (%v)", negativeRaw, err)
	}
	var negativeMemberships int
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id=?",
		negativeGroup.ID, "nullable-device").Scan(&negativeMemberships); err != nil {
		t.Fatal(err)
	}
	if negativeMemberships != 0 {
		t.Fatalf("blank inventory attribute incorrectly matched a not-equal rule; membership count=%d", negativeMemberships)
	}
}

func TestDynamicGroupUpdateAndGroupTargetedJobs(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "group-jobs.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO devices(id,hostname,os_family,status) VALUES
		('linux-1','linux-one','linux','approved'),
		('windows-1','windows-one','windows','approved')`)
	if err != nil { t.Fatal(err) }
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token",onlineGrace:time.Minute}))

	performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		`{"name":"Invalid Blank Rule","group_type":"dynamic","match_operator":"all","rules":[{"field":"os_family","operator":"eq","value":"   "}]}`,
		http.StatusBadRequest)

	raw := performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		`{"name":"Linux Servers","group_type":"dynamic","match_operator":"all","rules":[{"field":"os_family","operator":"eq","value":"linux"}]}`,
		http.StatusCreated)
	var created struct { ID int64 `json:"id"` }
	if err := json.Unmarshal(raw, &created); err != nil || created.ID < 1 {
		t.Fatalf("invalid group creation response: %s (%v)", raw, err)
	}
	groupPath := "/api/v1/groups/" + strconv.FormatInt(created.ID, 10)
	members := performRequest(t, handler, http.MethodGet, groupPath+"/members", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(members), "linux-1") || strings.Contains(string(members), "windows-1") {
		t.Fatalf("initial dynamic membership is incorrect: %s", members)
	}

	performRequest(t, handler, http.MethodPut, groupPath, "admin-test-token",
		`{"name":"Windows Servers","description":"Updated rule","group_type":"dynamic","match_operator":"all","rules":[{"field":"os_family","operator":"eq","value":"windows"}]}`,
		http.StatusOK)
	members = performRequest(t, handler, http.MethodGet, groupPath+"/members", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(members), "windows-1") || strings.Contains(string(members), "linux-1") {
		t.Fatalf("updated dynamic membership is incorrect: %s", members)
	}

	jobRaw := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"inventory.refresh","group_ids":[`+strconv.FormatInt(created.ID,10)+`]}`, http.StatusAccepted)
	var job struct { ID string `json:"job_id"`; TargetCount int `json:"target_count"` }
	if err := json.Unmarshal(jobRaw, &job); err != nil || job.ID == "" || job.TargetCount != 1 {
		t.Fatalf("group job did not expand to exactly one approved device: %s (%v)", jobRaw, err)
	}
	jobList := performRequest(t, handler, http.MethodGet, "/api/v1/jobs?page=1&page_size=10", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(jobList), job.ID) || !strings.Contains(string(jobList), `"target_count":1`) || !strings.Contains(string(jobList), `"pending":1`) || !strings.Contains(string(jobList), `"last_updated_at":`) {
		t.Fatalf("paginated job listing did not expose target state: %s", jobList)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/jobs?page_size=201", "admin-test-token", "", http.StatusBadRequest)

	var targetID string
	if err := db.QueryRow("SELECT device_id FROM job_targets WHERE job_id=?", job.ID).Scan(&targetID); err != nil || targetID != "windows-1" {
		t.Fatalf("group job selected wrong target: %q (%v)", targetID, err)
	}

	// Merged devices must not inflate the group summary count or appear in the
	// member detail response, even while their historical membership row exists.
	if _, err := db.Exec("UPDATE devices SET status='merged',merged_into='linux-1' WHERE id='windows-1'"); err != nil {
		t.Fatal(err)
	}
	groupList := performRequest(t, handler, http.MethodGet, "/api/v1/groups", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(groupList), `"member_count":0`) {
		t.Fatalf("group count included a merged device: %s", groupList)
	}
	members = performRequest(t, handler, http.MethodGet, groupPath+"/members", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(members), `"count":0`) {
		t.Fatalf("group member list included a merged device: %s", members)
	}
	if _, err := db.Exec("UPDATE machine_groups SET name='Renamed Group' WHERE id=?", created.ID); err != nil { t.Fatal(err) }
	performRequest(t, handler, http.MethodDelete, groupPath, "admin-test-token", "", http.StatusOK)

	jobDetail := performRequest(t, handler, http.MethodGet, "/api/v1/jobs/"+job.ID, "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(jobDetail), `"name":"Windows Servers"`) || !strings.Contains(string(jobDetail), "windows-1") || !strings.Contains(string(jobDetail), `"updated_at":`) {
		t.Fatalf("job history did not retain group name and expanded target after deletion: %s", jobDetail)
	}
	var groupAudit, jobGroupSnapshot int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='group.updated' AND target_id=?", strconv.FormatInt(created.ID,10)).Scan(&groupAudit); err != nil { t.Fatal(err) }
	if err := db.QueryRow("SELECT count(*) FROM job_group_targets WHERE job_id=?", job.ID).Scan(&jobGroupSnapshot); err != nil { t.Fatal(err) }
	if groupAudit != 1 || jobGroupSnapshot != 1 {
		t.Fatalf("expected group update audit and durable job-group snapshot; audit=%d snapshot=%d",groupAudit,jobGroupSnapshot)
	}
}

func TestBrowserSessionRequiresCSRFAndSupportsConsole(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "browser-session.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	server := withReadyNATSForSetupTest(&Server{db:db,testAdminToken:"admin-test-token",cookieSecure:false})
	handler := securityHeaders(legacyAgentJobTestRoutes(server))

	rootResponse := httptest.NewRecorder()
	handler.ServeHTTP(rootResponse, httptest.NewRequest(http.MethodGet, "/", nil))
	if rootResponse.Code != http.StatusSeeOther || rootResponse.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated root did not redirect to login: status=%d location=%q", rootResponse.Code, rootResponse.Header().Get("Location"))
	}

	loginPage := httptest.NewRecorder()
	handler.ServeHTTP(loginPage, httptest.NewRequest(http.MethodGet, "/login", nil))
	if loginPage.Code != http.StatusSeeOther || loginPage.Header().Get("Location") != "/login?setup-required=1" {
		t.Fatalf("login should direct an uninitialized server to workstation Setup: status=%d location=%q", loginPage.Code, loginPage.Header().Get("Location"))
	}
	setupNotice := httptest.NewRecorder()
	handler.ServeHTTP(setupNotice, httptest.NewRequest(http.MethodGet, "/login?setup-required=1", nil))
	if setupNotice.Code != http.StatusOK || !strings.Contains(setupNotice.Body.String(), "login.js") {
		t.Fatalf("login page should render for a not-yet-initialized server: status=%d", setupNotice.Code)
	}
	loginSetupScript := httptest.NewRecorder()
	handler.ServeHTTP(loginSetupScript, httptest.NewRequest(http.MethodGet, "/assets/login.js", nil))
	if loginSetupScript.Code != http.StatusOK || !strings.Contains(loginSetupScript.Body.String(), "Run Euryphos Setup from an administrator workstation") {
		t.Fatalf("login script should explain that initial setup is performed from the workstation: status=%d", loginSetupScript.Code)
	}
	setupPage := httptest.NewRecorder()
	handler.ServeHTTP(setupPage, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupPage.Code != http.StatusNotFound {
		t.Fatalf("main server must not host the initial Setup UI: status=%d", setupPage.Code)
	}
	setupScript := httptest.NewRecorder()
	handler.ServeHTTP(setupScript, httptest.NewRequest(http.MethodGet, "/assets/setup.js", nil))
	if setupScript.Code != http.StatusNotFound {
		t.Fatalf("main server must not host the initial Setup script: status=%d", setupScript.Code)
	}
	loginScript := httptest.NewRecorder()
	handler.ServeHTTP(loginScript, httptest.NewRequest(http.MethodGet, "/assets/login.js", nil))
	if loginScript.Code != http.StatusOK || !strings.Contains(loginScript.Body.String(), "username") {
		t.Fatalf("login script was not served: status=%d",loginScript.Code)
	}
	consoleScript := httptest.NewRecorder()
	handler.ServeHTTP(consoleScript, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if consoleScript.Code != http.StatusOK || !strings.Contains(consoleScript.Body.String(), "function devicesView") {
		t.Fatalf("console script was not served: status=%d",consoleScript.Code)
	}
	consoleStyle := httptest.NewRecorder()
	handler.ServeHTTP(consoleStyle, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if consoleStyle.Code != http.StatusOK || !strings.Contains(consoleStyle.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("console stylesheet was not served: status=%d",consoleStyle.Code)
	}

		setupBody := `{"username":"browser-admin","password":"correct-horse-battery"}`
	setupRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", strings.NewReader(setupBody))
	setupRequest.RemoteAddr = "127.0.0.1:54322"
	setupResponse := httptest.NewRecorder()
	handler.ServeHTTP(setupResponse, setupRequest)
	if setupResponse.Code != http.StatusOK { t.Fatalf("initial administrator setup failed: %d %s", setupResponse.Code, setupResponse.Body.String()) }
	loginPageAfterSetup := httptest.NewRecorder()
	handler.ServeHTTP(loginPageAfterSetup, httptest.NewRequest(http.MethodGet, "/login", nil))
	if loginPageAfterSetup.Code != http.StatusOK || !strings.Contains(loginPageAfterSetup.Body.String(), "Sign in to Euryphos") {
		t.Fatalf("configured server did not render the sign-in page: status=%d", loginPageAfterSetup.Code)
	}
	setupPageAfterSetup := httptest.NewRecorder()
	handler.ServeHTTP(setupPageAfterSetup, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupPageAfterSetup.Code != http.StatusNotFound {
		t.Fatalf("Main Server must not expose initial administrator Setup: status=%d", setupPageAfterSetup.Code)
	}
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session", strings.NewReader(`{"username":"browser-admin","password":"correct-horse-battery"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK { t.Fatalf("login failed: %d %s",loginResponse.Code,loginResponse.Body.String()) }
	var sessionCookie, csrfCookie *http.Cookie
	for _, cookie := range loginResponse.Result().Cookies() {
		switch cookie.Name {
		case "euryphos_admin_session": sessionCookie = cookie
		case "euryphos_csrf": csrfCookie = cookie
		}
	}
	if sessionCookie == nil || csrfCookie == nil || !sessionCookie.HttpOnly ||
		sessionCookie.SameSite != http.SameSiteStrictMode || csrfCookie.HttpOnly {
		t.Fatalf("session cookies missing or insecure: session=%#v csrf=%#v",sessionCookie,csrfCookie)
	}

	authenticatedRoot := httptest.NewRequest(http.MethodGet, "/", nil)
	authenticatedRoot.AddCookie(sessionCookie)
	authenticatedRootResponse := httptest.NewRecorder()
	handler.ServeHTTP(authenticatedRootResponse, authenticatedRoot)
	if authenticatedRootResponse.Code != http.StatusSeeOther || authenticatedRootResponse.Header().Get("Location") != "/console" {
		t.Fatalf("authenticated root did not redirect to console: status=%d location=%q", authenticatedRootResponse.Code, authenticatedRootResponse.Header().Get("Location"))
	}

	consoleRequest := httptest.NewRequest(http.MethodGet, "/console", nil)
	consoleRequest.AddCookie(sessionCookie)
	consoleResponse := httptest.NewRecorder()
	handler.ServeHTTP(consoleResponse, consoleRequest)
	if consoleResponse.Code != http.StatusOK || !strings.Contains(consoleResponse.Body.String(), "Euryphos Console") {
		t.Fatalf("authenticated browser console failed: status=%d body=%s",consoleResponse.Code,consoleResponse.Body.String())
	}

	readRequest := httptest.NewRequest(http.MethodGet, "/api/v1/groups", nil)
	readRequest.AddCookie(sessionCookie)
	readResponse := httptest.NewRecorder()
	handler.ServeHTTP(readResponse, readRequest)
	if readResponse.Code != http.StatusOK {
		t.Fatalf("session cookie did not authorize safe API request: %d %s",readResponse.Code,readResponse.Body.String())
	}

	unsafeWithoutCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/groups", strings.NewReader(`{"name":"No CSRF","group_type":"static"}`))
	unsafeWithoutCSRF.AddCookie(sessionCookie)
	unsafeWithoutCSRF.Header.Set("Content-Type","application/json")
	unsafeResponse := httptest.NewRecorder()
	handler.ServeHTTP(unsafeResponse,unsafeWithoutCSRF)
	if unsafeResponse.Code != http.StatusForbidden {
		t.Fatalf("session mutation without CSRF token returned %d, expected 403: %s",unsafeResponse.Code,unsafeResponse.Body.String())
	}

	createRequest := httptest.NewRequest(http.MethodPost, "/api/v1/groups", strings.NewReader(`{"name":"Browser Group","group_type":"static"}`))
	createRequest.AddCookie(sessionCookie)
	createRequest.AddCookie(csrfCookie)
	createRequest.Header.Set("X-Euryphos-CSRF",csrfCookie.Value)
	createRequest.Header.Set("Content-Type","application/json")
	createResponse := httptest.NewRecorder()
	handler.ServeHTTP(createResponse,createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("valid CSRF protected mutation failed: %d %s",createResponse.Code,createResponse.Body.String())
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader("{}"))
	logoutRequest.AddCookie(sessionCookie)
	logoutRequest.AddCookie(csrfCookie)
	logoutRequest.Header.Set("X-Euryphos-CSRF",csrfCookie.Value)
	logoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(logoutResponse,logoutRequest)
	if logoutResponse.Code != http.StatusOK { t.Fatalf("logout failed: %d %s",logoutResponse.Code,logoutResponse.Body.String()) }

	afterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/groups", nil)
	afterLogout.AddCookie(sessionCookie)
	afterLogoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(afterLogoutResponse,afterLogout)
	if afterLogoutResponse.Code != http.StatusUnauthorized {
		t.Fatalf("logged-out session remained authorized: %d",afterLogoutResponse.Code)
	}
}

func TestAdminSessionPersistsAcrossDatabaseReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session-restart.db")
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}

	handler := securityHeaders(legacyAgentJobTestRoutes(withReadyNATSForSetupTest(&Server{db: db, cookieSecure: false})))
		setupBody := `{"username":"restart-admin","password":"restart-test-password"}`
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)

	loginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session",
		strings.NewReader(`{"username":"restart-admin","password":"restart-test-password"}`))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginResponse := httptest.NewRecorder()
	handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusOK {
		_ = db.Close()
		t.Fatalf("login failed before simulated restart: %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, cookie := range loginResponse.Result().Cookies() {
		if cookie.Name == "euryphos_admin_session" {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil {
		_ = db.Close()
		t.Fatal("login did not issue an administrator session cookie")
	}

	// A service restart closes the process's database handles. Reopen the same
	// SQLite file and build a fresh handler to prove authorization is persistent.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restartedDB, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restartedDB.Close()
	if err := migrate(ctx, restartedDB); err != nil {
		t.Fatal(err)
	}
	restartedHandler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: restartedDB, cookieSecure: false}))
	request := httptest.NewRequest(http.MethodGet, "/api/v1/groups", nil)
	request.AddCookie(sessionCookie)
	response := httptest.NewRecorder()
	restartedHandler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("administrator session did not survive SQLite reopen: status=%d body=%s", response.Code, response.Body.String())
	}
}
 
func TestStaticGroupMembershipAddAndRemove(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "static-groups.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	_, err = db.Exec(`INSERT INTO devices(id,hostname,os_family,status) VALUES
		('device-a','workstation-a','windows','approved'),
		('device-b','workstation-b','linux','approved')`)
	if err != nil { t.Fatal(err) }
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token"}))
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/groups", "admin-test-token",
		`{"name":"Manually Selected","group_type":"static"}`, http.StatusCreated)
	var group struct { ID int64 `json:"id"` }
	if err := json.Unmarshal(raw, &group); err != nil || group.ID < 1 { t.Fatalf("invalid group response: %s (%v)",raw,err) }
	path := "/api/v1/groups/"+strconv.FormatInt(group.ID,10)
	performRequest(t, handler, http.MethodPost, path+"/members", "admin-test-token",
		`{"device_ids":["device-a","device-b","device-a"]}`, http.StatusOK)
	members := performRequest(t, handler, http.MethodGet, path+"/members", "admin-test-token", "", http.StatusOK)
	if !strings.Contains(string(members),"device-a") || !strings.Contains(string(members),"device-b") || strings.Count(string(members),`"id":`) != 2 {
		t.Fatalf("static group membership add/dedup failed: %s",members)
	}
	performRequest(t, handler, http.MethodDelete, path+"/members/device-a", "admin-test-token", "", http.StatusOK)
	members = performRequest(t, handler, http.MethodGet, path+"/members", "admin-test-token", "", http.StatusOK)
	if strings.Contains(string(members),"device-a") || !strings.Contains(string(members),"device-b") {
		t.Fatalf("static group member removal failed: %s",members)
	}
	var added, removed int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='group.members.added'").Scan(&added); err != nil { t.Fatal(err) }
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='group.member.removed'").Scan(&removed); err != nil { t.Fatal(err) }
	if added != 1 || removed != 1 { t.Fatalf("static membership audit missing: added=%d removed=%d",added,removed) }
}

func TestDuplicateIdentityQueriesUseIndexes(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "identity-indexes.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	checkPlan := func(query string, args ...any) string {
		t.Helper()
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil { t.Fatal(err) }
		defer rows.Close()
		var details []string
		for rows.Next() {
			var id, parent, notUsed int
			var detail string
			if err := rows.Scan(&id,&parent,&notUsed,&detail); err != nil { t.Fatal(err) }
			details = append(details, detail)
		}
		if err := rows.Err(); err != nil { t.Fatal(err) }
		return strings.Join(details," ")
	}
	uuidPlan := checkPlan(`SELECT id FROM devices
		WHERE lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ',''))=?`, "11112222333344445555666677778888")
	if !strings.Contains(uuidPlan,"idx_devices_smbios_uuid_normalized") {
		t.Fatalf("SMBIOS duplicate lookup is not using its expression index: %s",uuidPlan)
	}
	serialPlan := checkPlan(`SELECT id FROM devices
		WHERE lower(trim(serial_number))=? AND lower(trim(manufacturer))=? AND lower(trim(model))=?`,
		"serial-1","vendor","model")
	if !strings.Contains(serialPlan,"idx_devices_hardware_identity") {
		t.Fatalf("serial/manufacturer/model duplicate lookup is not using its composite expression index: %s",serialPlan)
	}
}

func TestEmbeddedBrowserScriptsHaveValidSyntax(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is not installed; browser script syntax check is optional locally")
	}
	for name, script := range map[string]string{"console": consoleJS, "login": loginJS} {
		path := filepath.Join(t.TempDir(), name+".js")
		if err := os.WriteFile(path, []byte(script), 0600); err != nil {
			t.Fatalf("write %s browser script: %v", name, err)
		}
		output, err := exec.Command(node, "--check", path).CombinedOutput()
		if err != nil {
			t.Fatalf("%s browser script has invalid JavaScript syntax: %v\n%s", name, err, output)
		}
	}
}

func TestNetworkInventoryNormalizesDHCPAndDeviceDetailReturnsIt(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "dhcp.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO devices(id,hostname,status) VALUES('dhcp-device','windows-host','approved')"); err != nil { t.Fatal(err) }
	payload := []byte(`{
		"default_gateway":"192.168.50.1",
		"dns_servers":["192.168.50.1","1.1.1.1"],
		"interfaces":[{"name":"Ethernet","index":12,"mac_address":"00-11-22-33-44-55","connection_type":"ethernet","status":"up","addresses":["192.168.50.22/24"]}],
		"dhcp_interfaces":[{"name":"Ethernet","interface_index":12,"dhcp_enabled":true,"dhcp_server":"192.168.50.1","dhcp_lease_expires":"2026-11-25T12:00:00Z","dhcp_lease_expiry_estimated":true}]
	}`)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil { t.Fatal(err) }
	server := &Server{db:db}
	if err := server.applyNetworkInventory(ctx, tx, "dhcp-device", payload, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		tx.Rollback()
		t.Fatalf("apply network inventory: %v",err)
	}
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	var dhcpEnabled, leaseEstimated int
	var dhcpServer, lease, gateway, dns string
	if err := db.QueryRow(`SELECT n.dhcp_enabled,n.dhcp_server,n.dhcp_lease_expires,n.dhcp_lease_expiry_estimated,d.default_gateway,d.dns_servers_json
		FROM device_network_interfaces n JOIN devices d ON d.id=n.device_id WHERE n.device_id='dhcp-device'`).
		Scan(&dhcpEnabled,&dhcpServer,&lease,&leaseEstimated,&gateway,&dns); err != nil {
		t.Fatal(err)
	}
	if dhcpEnabled != 1 || leaseEstimated != 1 || dhcpServer != "192.168.50.1" || lease != "2026-11-25T12:00:00Z" ||
		gateway != "192.168.50.1" || !strings.Contains(dns,"1.1.1.1") {
		t.Fatalf("normalized network data mismatch: dhcp=%d server=%q lease=%q gateway=%q dns=%q",
			dhcpEnabled,dhcpServer,lease,gateway,dns)
	}
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token"}))
	detail := performRequest(t,handler,http.MethodGet,"/api/v1/devices/dhcp-device","admin-test-token","",http.StatusOK)
	for _, expected := range []string{`"network_interfaces"`,`"dhcp_enabled":true`,`"dhcp_server":"192.168.50.1"`,`"dhcp_lease_expires":"2026-11-25T12:00:00Z"`,`"dhcp_lease_expiry_estimated":true`} {
		if !strings.Contains(string(detail),expected) { t.Fatalf("device detail missing %s: %s",expected,detail) }
	}
}

func TestMigrationAddsDHCPColumnsToExistingNetworkTable(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "old-network.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE devices (
		id TEXT PRIMARY KEY, hostname TEXT NOT NULL DEFAULT '', os_family TEXT NOT NULL DEFAULT '',
		os_version TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending', token_hash TEXT,
		last_seen TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil { t.Fatal(err) }
	_, err = db.Exec(`CREATE TABLE device_network_interfaces (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		interface_key TEXT NOT NULL,name TEXT NOT NULL DEFAULT '',mac_address TEXT NOT NULL DEFAULT '',
		connection_type TEXT NOT NULL DEFAULT '',state TEXT NOT NULL DEFAULT '',
		addresses_json TEXT NOT NULL DEFAULT '[]',mtu INTEGER,observed_at TEXT NOT NULL,
		UNIQUE(device_id,interface_key)
	)`)
	if err != nil { t.Fatal(err) }
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatalf("upgrade old network table: %v",err) }
	columns:=map[string]bool{}
	rows,err:=db.Query("PRAGMA table_info(device_network_interfaces)")
	if err!=nil { t.Fatal(err) }
	defer rows.Close()
	for rows.Next() {
		var cid,notNull,primaryKey int
		var name,dataType string
		var defaultValue sql.NullString
		if err:=rows.Scan(&cid,&name,&dataType,&notNull,&defaultValue,&primaryKey);err!=nil { t.Fatal(err) }
		columns[name]=true
	}
	for _,name:=range []string{"dhcp_enabled","dhcp_server","dhcp_lease_expires","dhcp_lease_expiry_estimated"} {
		if !columns[name] { t.Fatalf("migration did not add %s: %#v",name,columns) }
	}
}

func TestStorageInventoryNormalizationDetailAndUnavailablePreservation(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "storage.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatal(err) }
	if _,err:=db.Exec("INSERT INTO devices(id,hostname,status) VALUES('storage-device','storage-host','approved')");err!=nil { t.Fatal(err) }
	observedAt:=time.Now().UTC().Format(time.RFC3339Nano)
	payload:=[]byte(`{
		"schema_version":1,"collection_status":"collected",
		"disks":[
			{"key":"disk0","name":"nvme0n1","model":"Example NVMe","manufacturer":"Example","serial_number":"NVME-123","interface_type":"nvme","capacity_bytes":18014398509481985,"logical_block_size":4096,"is_removable":false,"is_rotational":false,"status":"present"}
		],
		"volumes":[
			{"key":"rootfs","name":"root","parent_key":"disk0","device":"/dev/nvme0n1p2","filesystem":"ext4","mount_point":"/","capacity_bytes":1099511627777,"free_bytes":549755813889,"available_bytes":549755800000,"used_bytes":549755813888,"block_size":4096,"is_read_only":false,"status":"mounted"},
			{"key":"data-volume","name":"data","parent_key":"disk0","device":"/dev/nvme0n1p3","filesystem":"xfs","mount_point":"/data","capacity_bytes":107374182400,"free_bytes":53687091200,"available_bytes":53687000000,"used_bytes":53687091200,"block_size":4096,"is_read_only":true,"status":"mounted"}
		]
	}`)
	tx,err:=db.BeginTx(ctx,nil)
	if err!=nil { t.Fatal(err) }
	if err:=(&Server{db:db}).applyStorageInventory(ctx,tx,"storage-device",payload,observedAt);err!=nil {
		tx.Rollback()
		t.Fatalf("apply storage inventory: %v",err)
	}
	if err:=tx.Commit();err!=nil { t.Fatal(err) }

	var diskCapacity,volumeCapacity,volumeFree int64
	if err:=db.QueryRow("SELECT capacity_bytes FROM device_storage_disks WHERE device_id='storage-device' AND disk_key='disk0'").Scan(&diskCapacity);err!=nil { t.Fatal(err) }
	if err:=db.QueryRow("SELECT capacity_bytes,free_bytes FROM device_storage_volumes WHERE device_id='storage-device' AND volume_key='rootfs'").Scan(&volumeCapacity,&volumeFree);err!=nil { t.Fatal(err) }
	if diskCapacity!=18014398509481985 || volumeCapacity!=1099511627777 || volumeFree!=549755813889 {
		t.Fatalf("storage byte values lost precision: disk=%d volume=%d free=%d",diskCapacity,volumeCapacity,volumeFree)
	}

	unavailable:=[]byte(`{"schema_version":1,"collection_status":"unavailable","disks":[],"volumes":[]}`)
	tx,err=db.BeginTx(ctx,nil)
	if err!=nil { t.Fatal(err) }
	if err:=(&Server{db:db}).applyStorageInventory(ctx,tx,"storage-device",unavailable,time.Now().UTC().Format(time.RFC3339Nano));err!=nil {
		tx.Rollback()
		t.Fatalf("unavailable storage should be accepted without clearing known data: %v",err)
	}
	if err:=tx.Commit();err!=nil { t.Fatal(err) }
	var diskCount,volumeCount int
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_disks WHERE device_id='storage-device'").Scan(&diskCount);err!=nil { t.Fatal(err) }
	if err:=db.QueryRow("SELECT count(*) FROM device_storage_volumes WHERE device_id='storage-device'").Scan(&volumeCount);err!=nil { t.Fatal(err) }
	if diskCount!=1 || volumeCount!=2 { t.Fatalf("unavailable collection erased known storage: disks=%d volumes=%d",diskCount,volumeCount) }

	handler:=securityHeaders(legacyAgentJobTestRoutes(withReadyNATSForSetupTest(&Server{db:db,testAdminToken:"admin-test-token"})))
	detail:=performRequest(t,handler,http.MethodGet,"/api/v1/devices/storage-device","admin-test-token","",http.StatusOK)
	for _,expected:=range []string{`"storage_disks"`,`"storage_volumes"`,`"model":"Example NVMe"`,`"mount_point":"/data"`,`"is_read_only":true`} {
		if !strings.Contains(string(detail),expected) { t.Fatalf("device detail missing %s: %s",expected,detail) }
	}
}

func TestStorageMigrationCreatesNormalizedTables(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"storage-migration.db"))
	if err!=nil { t.Fatal(err) }
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatal(err) }
	for _,table:=range []string{"device_storage_disks","device_storage_volumes"} {
		var count int
		if err:=db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?",table).Scan(&count);err!=nil { t.Fatal(err) }
		if count!=1 { t.Fatalf("storage migration did not create table %s",table) }
	}
}

func TestServicesInventoryNormalizationAndUnavailablePreservation(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"services.db"))
	if err!=nil { t.Fatal(err) }
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil { t.Fatal(err) }
	if _,err:=db.Exec("INSERT INTO devices(id,hostname,status) VALUES('service-device','service-host','approved')");err!=nil { t.Fatal(err) }
	payload:=[]byte(`{
		"schema_version":1,"collection_status":"collected","manager":"systemd",
		"services":[
			{"key":"ssh.service","name":"ssh.service","display_name":"OpenSSH server","manager":"systemd","load_state":"loaded","active_state":"active","sub_state":"running","start_type":"enabled","description":"Secure shell daemon","status":"active"},
			{"key":"disabled.service","name":"disabled.service","manager":"systemd","active_state":"","start_type":"disabled","status":""}
		]
	}`)
	server:=&Server{db:db}
	tx,err:=db.BeginTx(ctx,nil)
	if err!=nil { t.Fatal(err) }
	if err:=server.applyServicesInventory(ctx,tx,"service-device",payload,time.Now().UTC().Format(time.RFC3339Nano));err!=nil {
		tx.Rollback()
		t.Fatalf("apply services inventory: %v",err)
	}
	if err:=tx.Commit();err!=nil { t.Fatal(err) }
	var active,startType,description string
	if err:=db.QueryRow("SELECT active_state,start_type,description FROM device_services WHERE device_id='service-device' AND service_key='ssh.service'").Scan(&active,&startType,&description);err!=nil { t.Fatal(err) }
	if active!="active" || startType!="enabled" || description!="Secure shell daemon" {
		t.Fatalf("normalized service values incorrect: active=%q start=%q desc=%q",active,startType,description)
	}
	unavailable:=[]byte(`{"schema_version":1,"collection_status":"unavailable","manager":"systemd","services":[]}`)
	tx,err=db.BeginTx(ctx,nil)
	if err!=nil { t.Fatal(err) }
	if err:=server.applyServicesInventory(ctx,tx,"service-device",unavailable,time.Now().UTC().Format(time.RFC3339Nano));err!=nil {
		tx.Rollback()
		t.Fatalf("unavailable service collection should not clear known rows: %v",err)
	}
	if err:=tx.Commit();err!=nil { t.Fatal(err) }
	var count int
	if err:=db.QueryRow("SELECT count(*) FROM device_services WHERE device_id='service-device'").Scan(&count);err!=nil { t.Fatal(err) }
	if count!=2 { t.Fatalf("unavailable collection erased known services: count=%d",count) }
	handler:=securityHeaders(legacyAgentJobTestRoutes(withReadyNATSForSetupTest(&Server{db:db,testAdminToken:"admin-test-token"})))
	detail:=performRequest(t,handler,http.MethodGet,"/api/v1/devices/service-device","admin-test-token","",http.StatusOK)
	for _,expected:=range []string{`"services"`,`"ssh.service"`,`"OpenSSH server"`,`"start_type":"disabled"`} {
		if !strings.Contains(string(detail),expected) { t.Fatalf("device detail missing %s: %s",expected,detail) }
	}
}

func TestServiceControlJobPayloadIsStrictlyTyped(t *testing.T) {
	valid:=[]byte(`{"service_name":"ssh.service","operation":"restart"}`)
	if !validServiceControlPayload(valid) { t.Fatal("valid service-control payload was rejected") }
	invalid:=[][]byte{
		[]byte(`{"service_name":"../sshd","operation":"start"}`),
		[]byte(`{"service_name":"--help","operation":"start"}`),
		[]byte(`{"service_name":"systemctl","operation":"start"}`),
		[]byte(`{"service_name":"SYSTEMCTL","operation":"start"}`),
		[]byte(`{"service_name":"sshd;touch /tmp/x","operation":"start"}`),
		[]byte(`{"service_name":"sshd","operation":"exec"}`),
		[]byte(`{"service_name":"","operation":"stop"}`),
		[]byte(`{"service_name":"sshd","operation":"start;stop"}`),
	}
	for _,payload:=range invalid {
		if validServiceControlPayload(payload) { t.Errorf("unsafe service-control payload accepted: %s",payload) }
	}
}

func withReadyNATSForSetupTest(server *Server) *Server {
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	return server
}

func performRequest(t *testing.T, handler http.Handler, method, path, token, body string, expectedStatus int) []byte {
	t.Helper()
	var requestBody *bytes.Reader
	requestBody = bytes.NewReader([]byte(body))
	req := httptest.NewRequest(method, path, requestBody)
	if path == "/api/v1/auth/setup" {
		// First-admin bootstrap is intentionally restricted to the target host's loopback.
		req.RemoteAddr = "127.0.0.1:54321"
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != expectedStatus {
		t.Fatalf("%s %s returned HTTP %d, expected %d: %s", method, path, response.Code, expectedStatus, response.Body.String())
	}
	return response.Body.Bytes()
}

func TestInitialAdministratorSetupRouteLifecycle(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "initial-setup.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	server := withReadyNATSForSetupTest(&Server{db: db})
	ui := uiRoutes(server)

	loginBefore := httptest.NewRecorder()
	ui.ServeHTTP(loginBefore, httptest.NewRequest(http.MethodGet, "/login", nil))
	if loginBefore.Code != http.StatusSeeOther || loginBefore.Header().Get("Location") != "/login?setup-required=1" {
		t.Fatalf("login without an administrator should direct the operator to workstation Setup: status=%d location=%q", loginBefore.Code, loginBefore.Header().Get("Location"))
	}
	setupBefore := httptest.NewRecorder()
	ui.ServeHTTP(setupBefore, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupBefore.Code != http.StatusNotFound {
		t.Fatalf("main server must not host the Setup UI: status=%d", setupBefore.Code)
	}

	setupBody := `{"username":"first-admin","password":"first-admin-password-long"}`
	performRequest(t, apiRoutes(server), http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)

	loginAfter := httptest.NewRecorder()
	ui.ServeHTTP(loginAfter, httptest.NewRequest(http.MethodGet, "/login", nil))
	if loginAfter.Code != http.StatusOK || !strings.Contains(loginAfter.Body.String(), "Sign in to Euryphos") {
		t.Fatalf("login should be the only available page after Setup bootstrap: status=%d body=%s", loginAfter.Code, loginAfter.Body.String())
	}
	setupAfter := httptest.NewRecorder()
	ui.ServeHTTP(setupAfter, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupAfter.Code != http.StatusNotFound {
		t.Fatalf("Setup route must remain unavailable on the Main Server UI: status=%d", setupAfter.Code)
	}
}

func TestResetPrimaryAdminPasswordRevokesSessions(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "password-reset.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	server := withReadyNATSForSetupTest(&Server{db: db})
	setupBody := `{"username":"reset-admin","password":"original-admin-password"}`
	performRequest(t, apiRoutes(server), http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)
	user, err := loadUserByUsername(ctx, db, "reset-admin")
	if err != nil { t.Fatal(err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at) VALUES(?,?,?,?)", hash("session-token"), hash("csrf-token"), user.ID, time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)); err != nil { t.Fatal(err) }

	newPassword := "a-new-strong-admin-password"
	if err := resetPrimaryAdminPassword(ctx, db, newPassword); err != nil { t.Fatal(err) }
	updated, err := loadUserByUsername(ctx, db, "reset-admin")
	if err != nil { t.Fatal(err) }
	if !verifyPassword(updated.PasswordHash, newPassword) || verifyPassword(updated.PasswordHash, "original-admin-password") {
		t.Fatal("primary administrator password was not replaced correctly")
	}
	var sessions, auditEvents int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM admin_sessions WHERE user_id=?", user.ID).Scan(&sessions); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='auth.admin.password_reset' AND target_id=? AND outcome='success'", user.ID).Scan(&auditEvents); err != nil { t.Fatal(err) }
	if sessions != 0 || auditEvents != 1 {
		t.Fatalf("reset side effects incorrect: remaining sessions=%d audit events=%d", sessions, auditEvents)
	}
}

func TestSingleHTTPSListenerAndBrowserCORS(t *testing.T) {
	server := &Server{uiPort: "8443"}
	handler := browserHTTPSRoutes(server)

	uiRequest := httptest.NewRequest(http.MethodGet, "https://node.example:8443/assets/login.js", nil)
	uiRequest.TLS = &tls.ConnectionState{}
	uiRecorder := httptest.NewRecorder()
	handler.ServeHTTP(uiRecorder, uiRequest)
	if uiRecorder.Code != http.StatusOK {
		t.Fatalf("HTTPS UI route status=%d want=%d", uiRecorder.Code, http.StatusOK)
	}

	apiRequest := httptest.NewRequest(http.MethodOptions, "https://node.example:8443/api/v1/auth/session", nil)
	apiRequest.TLS = &tls.ConnectionState{}
	apiRequest.Header.Set("Origin", "https://node.example:8443")
	apiRequest.Header.Set("Access-Control-Request-Method", "POST")
	apiRequest.Header.Set("Access-Control-Request-Headers", "content-type")
	apiRecorder := httptest.NewRecorder()
	handler.ServeHTTP(apiRecorder, apiRequest)
	if apiRecorder.Code != http.StatusNoContent {
		t.Fatalf("same-origin HTTPS API preflight status=%d body=%s", apiRecorder.Code, apiRecorder.Body.String())
	}
	if got := apiRecorder.Header().Get("Access-Control-Allow-Origin"); got != "https://node.example:8443" {
		t.Fatalf("allowed origin=%q", got)
	}

	for _, test := range []struct{name, origin string; secure bool}{
		{name:"plaintext origin", origin:"http://node.example:8443", secure:true},
		{name:"cleartext request", origin:"https://node.example:8443", secure:false},
		{name:"untrusted HTTPS origin", origin:"https://untrusted.example:8443", secure:true},
	} {
		t.Run(test.name,func(t *testing.T){
			request:=httptest.NewRequest(http.MethodOptions,"https://node.example:8443/api/v1/auth/session",nil)
			if test.secure { request.TLS=&tls.ConnectionState{} } else { request.TLS=nil }
			request.Header.Set("Origin",test.origin)
			request.Header.Set("Access-Control-Request-Method","POST")
			recorder:=httptest.NewRecorder()
			handler.ServeHTTP(recorder,request)
			if recorder.Code!=http.StatusForbidden { t.Fatalf("status=%d want=%d",recorder.Code,http.StatusForbidden) }
		})
	}
}


func TestInitialAdministratorSetupRequiresNoCodeAndLocksAfterFirstAccount(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "initial-admin.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	server := withReadyNATSForSetupTest(&Server{db: db})
	ui := uiRoutes(server)
	setupPage := httptest.NewRecorder()
	ui.ServeHTTP(setupPage, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupPage.Code != http.StatusNotFound {
		t.Fatalf("initial administrator Setup must live on the workstation, not the Main Server: status=%d", setupPage.Code)
	}
	setupScript := httptest.NewRecorder()
	ui.ServeHTTP(setupScript, httptest.NewRequest(http.MethodGet, "/assets/setup.js", nil))
	if setupScript.Code != http.StatusNotFound {
		t.Fatalf("Main Server must not host workstation Setup assets: status=%d", setupScript.Code)
	}

	handler := apiRoutes(server)
	setupBody := `{"username":"primary-admin","password":"first-password-123"}`
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusConflict)

	var userID, displayName, passwordHash string
	if err := db.QueryRow("SELECT id,display_name,password_hash FROM users WHERE username='primary-admin'").Scan(&userID, &displayName, &passwordHash); err != nil { t.Fatal(err) }
	if displayName != "primary-admin" {
		t.Fatalf("display name should default to username, got %q", displayName)
	}
	if !verifyPassword(passwordHash, "first-password-123") || verifyPassword(passwordHash, "different-password-123") {
		t.Fatal("initial administrator password was not stored as a verifiable one-way hash")
	}
	var primaryCount, setupTableCount int
	if err := db.QueryRow("SELECT count(*) FROM users WHERE is_primary=1 AND role='admin'").Scan(&primaryCount); err != nil { t.Fatal(err) }
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='setup_tokens'").Scan(&setupTableCount); err != nil { t.Fatal(err) }
	if primaryCount != 1 || setupTableCount != 0 {
		t.Fatalf("unexpected initial setup state: primary admins=%d setup token tables=%d", primaryCount, setupTableCount)
	}

	setupAfter := httptest.NewRecorder()
	ui.ServeHTTP(setupAfter, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if setupAfter.Code != http.StatusNotFound {
		t.Fatalf("Main Server must never host the workstation Setup page: status=%d", setupAfter.Code)
	}
}

func TestPasswordHashUsesArgon2idAndUniqueSalts(t *testing.T) {
	password := "this-is-a-long-test-passphrase"
	first, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("new password verifier does not use the selected Argon2id profile: %q", first)
	}
	if first == second {
		t.Fatal("identical passwords received identical stored verifiers; salts must be unique")
	}
	if !verifyPassword(first, password) || verifyPassword(first, "incorrect-test-passphrase") {
		t.Fatal("Argon2id password verification accepted the wrong credential or rejected the correct one")
	}
	if strings.Contains(first, password) {
		t.Fatal("stored password verifier contains the original password")
	}
}

func TestLegacyPBKDF2PasswordIsUpgradedAfterSuccessfulVerification(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "legacy-password.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := withReadyNATSForSetupTest(&Server{db: db})
	handler := apiRoutes(server)
	password := "legacy-account-password-passphrase"
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"legacy-admin","password":"legacy-account-password-passphrase"}`, http.StatusOK)

	var userID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='legacy-admin'").Scan(&userID); err != nil {
		t.Fatal(err)
	}
	salt := []byte("legacy-test-salt-16")
	legacyDerived := pbkdf2SHA256([]byte(password), salt, 600000, 32)
	legacyHash := fmt.Sprintf("pbkdf2-sha256$600000$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(legacyDerived))
	if _, err := db.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=?", legacyHash, userID); err != nil {
		t.Fatal(err)
	}

	verified, err := verifyAndUpgradePassword(ctx, db, userID, legacyHash, password)
	if err != nil || !verified {
		t.Fatalf("legacy password verification/upgrade failed: verified=%v err=%v", verified, err)
	}
	var upgradedHash string
	if err := db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=?", userID).Scan(&upgradedHash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(upgradedHash, "$argon2id$") || !verifyPassword(upgradedHash, password) {
		t.Fatal("successful legacy authentication did not replace the PBKDF2 verifier with Argon2id")
	}
	if verifyPassword(upgradedHash, "incorrect-legacy-password") {
		t.Fatal("upgraded verifier accepted an incorrect password")
	}
}

func TestPasswordMinimumLengthUsesCharacters(t *testing.T) {
	if err := validatePassword("12345678901234"); err == nil {
		t.Fatal("14-character password was accepted")
	}
	if err := validatePassword("123456789012345"); err != nil {
		t.Fatalf("15-character passphrase was rejected: %v", err)
	}
	if err := validatePassword(strings.Repeat("界", 15)); err != nil {
		t.Fatalf("15-character Unicode passphrase was rejected: %v", err)
	}
}

func TestAdministratorCanResetAnotherAdministratorsPassword(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "admin-password-reset.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

		server := withReadyNATSForSetupTest(&Server{db: db, testAdminToken: "test-admin-token"})
	handler := securityHeaders(legacyAgentJobTestRoutes(server))
	setupBody := `{"username":"first-admin","password":"first-admin-password"}`
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "", setupBody, http.StatusOK)

	var primaryID string
	if err := db.QueryRow("SELECT id FROM users WHERE is_primary=1 AND role='admin'").Scan(&primaryID); err != nil { t.Fatal(err) }
	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+primaryID+"/disable", "test-admin-token", "{}", http.StatusConflict)

	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "test-admin-token",
		`{"username":"second-admin","display_name":"Second Admin","role":"admin","password":"second-admin-password"}`,
		http.StatusCreated)
	var account struct { ID string }
	if err := json.Unmarshal(created, &account); err != nil || account.ID == "" {
		t.Fatalf("could not decode second administrator ID: %s (%v)", created, err)
	}
	var oldHash string
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id=?", account.ID).Scan(&oldHash); err != nil { t.Fatal(err) }
	if !verifyPassword(oldHash, "second-admin-password") { t.Fatal("second administrator was not created with the supplied password") }
	if _, err := db.Exec("INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at) VALUES(?,?,?,?)",
		hash("second-admin-session"), hash("second-csrf"), account.ID, time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)); err != nil { t.Fatal(err) }

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+account.ID+"/password", "test-admin-token",
		`{"password":"second-admin-new-password"}`, http.StatusOK)
	var newHash string
	if err := db.QueryRow("SELECT password_hash FROM users WHERE id=?", account.ID).Scan(&newHash); err != nil { t.Fatal(err) }
	if verifyPassword(newHash, "second-admin-password") || !verifyPassword(newHash, "second-admin-new-password") {
		t.Fatal("administrator password reset did not replace the previous password")
	}
	var sessions int
	if err := db.QueryRow("SELECT count(*) FROM admin_sessions WHERE user_id=?", account.ID).Scan(&sessions); err != nil || sessions != 0 {
		t.Fatalf("administrator password reset left active sessions: count=%d err=%v", sessions, err)
	}
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='user.password_reset' AND target_id=?", account.ID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("password reset was not audited: count=%d err=%v", auditCount, err)
	}
}

func TestMaintenanceAccountRoleAndEnableLifecycle(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "maintenance-accounts.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	server := withReadyNATSForSetupTest(&Server{db: db, testAdminToken: "maintenance-admin-token"})
	handler := securityHeaders(legacyAgentJobTestRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-maintainer","password":"primary-maintainer-password"}`, http.StatusOK)

	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "maintenance-admin-token",
		`{"username":"maintenance-enroller","display_name":"Maintenance Enroller","role":"enroller","password":"maintenance-enroller-password"}`, http.StatusCreated)
	var account struct { ID string }
	if err := json.Unmarshal(created, &account); err != nil || account.ID == "" {
		t.Fatalf("could not decode created account ID: %s (%v)", created, err)
	}

	performRequest(t, handler, http.MethodPut, "/api/v1/users/"+account.ID, "maintenance-admin-token",
		`{"role":"admin"}`, http.StatusOK)
	var role string
	if err := db.QueryRow("SELECT role FROM users WHERE id=?", account.ID).Scan(&role); err != nil || role != "admin" {
		t.Fatalf("account promotion failed: role=%q err=%v", role, err)
	}
	var creationAudit int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='user.created' AND target_id=? AND outcome='success'", account.ID).Scan(&creationAudit); err != nil || creationAudit != 1 {
		t.Fatalf("account creation audit missing: count=%d err=%v", creationAudit, err)
	}

	if _, err := db.Exec("INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at) VALUES(?,?,?,?)",
		hash("maintenance-role-session"), hash("maintenance-role-csrf"), account.ID, time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodPut, "/api/v1/users/"+account.ID, "maintenance-admin-token",
		`{"role":"enroller"}`, http.StatusOK)
	var sessions, roleAudit int
	if err := db.QueryRow("SELECT count(*) FROM admin_sessions WHERE user_id=?", account.ID).Scan(&sessions); err != nil { t.Fatal(err) }
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='user.role_changed' AND target_id=? AND outcome='success'", account.ID).Scan(&roleAudit); err != nil { t.Fatal(err) }
	if sessions != 0 || roleAudit != 2 {
		t.Fatalf("role-change side effects incorrect: sessions=%d role audit events=%d", sessions, roleAudit)
	}

	performRequest(t, handler, http.MethodPut, "/api/v1/users/"+account.ID, "maintenance-admin-token",
		`{"role":"owner"}`, http.StatusBadRequest)
	var primaryID string
	if err := db.QueryRow("SELECT id FROM users WHERE is_primary=1 AND role='admin'").Scan(&primaryID); err != nil { t.Fatal(err) }
	performRequest(t, handler, http.MethodPut, "/api/v1/users/"+primaryID, "maintenance-admin-token",
		`{"role":"enroller"}`, http.StatusConflict)

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+account.ID+"/disable", "maintenance-admin-token", "{}", http.StatusOK)
	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+account.ID+"/enable", "maintenance-admin-token", "{}", http.StatusOK)
	var disabled, enableAudit int
	if err := db.QueryRow("SELECT disabled FROM users WHERE id=?", account.ID).Scan(&disabled); err != nil { t.Fatal(err) }
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='user.enabled' AND target_id=? AND outcome='success'", account.ID).Scan(&enableAudit); err != nil { t.Fatal(err) }
	if disabled != 0 || enableAudit != 1 {
		t.Fatalf("account re-enable side effects incorrect: disabled=%d enable audit=%d", disabled, enableAudit)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+account.ID+"/enable", "maintenance-admin-token", "{}", http.StatusOK)
}


func TestSelfServicePasswordChangeVerifiesCurrentPasswordAndRevokesSessions(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "self-service-password.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	server := withReadyNATSForSetupTest(&Server{db: db, cookieSecure: false, testAdminToken: "test-admin-token"})
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"password-owner","password":"original-password-long"}`, http.StatusOK)
	user, err := loadUserByUsername(ctx, db, "password-owner")
	if err != nil { t.Fatal(err) }

	sessionToken := "current-password-change-session"
	csrfToken := "current-password-change-csrf"
	otherSessionToken := "other-browser-password-change-session"
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	for _, token := range []string{sessionToken, otherSessionToken} {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at) VALUES(?,?,?,?)",
			hash(token), hash(csrfToken), user.ID, expires); err != nil {
			t.Fatal(err)
		}
	}

	request := func(body string, includeCSRF bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "euryphos_admin_session", Value: sessionToken})
		req.AddCookie(&http.Cookie{Name: "euryphos_csrf", Value: csrfToken})
		if includeCSRF { req.Header.Set("X-Euryphos-CSRF", csrfToken) }
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}

	missingCSRF := request(`{"current_password":"original-password-long","new_password":"new-password-long-123"}`, false)
	if missingCSRF.Code != http.StatusForbidden {
		t.Fatalf("password change without CSRF proof returned %d, want %d", missingCSRF.Code, http.StatusForbidden)
	}
	wrongCurrent := request(`{"current_password":"incorrect-password","new_password":"new-password-long-123"}`, true)
	if wrongCurrent.Code != http.StatusForbidden || !strings.Contains(wrongCurrent.Body.String(), "current_password_incorrect") {
		t.Fatalf("incorrect current password was not rejected: status=%d body=%s", wrongCurrent.Code, wrongCurrent.Body.String())
	}
	shortPassword := request(`{"current_password":"original-password-long","new_password":"too-short"}`, true)
	if shortPassword.Code != http.StatusBadRequest {
		t.Fatalf("weak new password returned %d, want %d: %s", shortPassword.Code, http.StatusBadRequest, shortPassword.Body.String())
	}
	samePassword := request(`{"current_password":"original-password-long","new_password":"original-password-long"}`, true)
	if samePassword.Code != http.StatusBadRequest || !strings.Contains(samePassword.Body.String(), "new_password_must_differ") {
		t.Fatalf("unchanged password was not rejected: status=%d body=%s", samePassword.Code, samePassword.Body.String())
	}
	var sessionsBefore int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM admin_sessions WHERE user_id=?", user.ID).Scan(&sessionsBefore); err != nil {
		t.Fatal(err)
	}
	if sessionsBefore != 2 {
		t.Fatalf("failed attempts unexpectedly changed sessions: %d remain", sessionsBefore)
	}

	success := request(`{"current_password":"original-password-long","new_password":"replacement-password-long-456"}`, true)
	if success.Code != http.StatusOK || !strings.Contains(success.Body.String(), `"status":"password_changed"`) {
		t.Fatalf("valid password change failed: status=%d body=%s", success.Code, success.Body.String())
	}
	updated, err := loadUserByUsername(ctx, db, "password-owner")
	if err != nil { t.Fatal(err) }
	if !verifyPassword(updated.PasswordHash, "replacement-password-long-456") ||
		verifyPassword(updated.PasswordHash, "original-password-long") {
		t.Fatal("self-service password change did not replace the password verifier")
	}
	var sessionsAfter, successAudits, failureAudits int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM admin_sessions WHERE user_id=?", user.ID).Scan(&sessionsAfter); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='user.password_changed' AND target_id=? AND outcome='success'", user.ID).Scan(&successAudits); err != nil { t.Fatal(err) }
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='auth.password_change.failure' AND actor_id=? AND outcome='denied'", user.ID).Scan(&failureAudits); err != nil { t.Fatal(err) }
	if sessionsAfter != 0 || successAudits != 1 || failureAudits != 1 {
		t.Fatalf("password-change side effects incorrect: sessions=%d success audits=%d failure audits=%d", sessionsAfter, successAudits, failureAudits)
	}
	clearedCookies := 0
	for _, cookie := range success.Result().Cookies() {
		if (cookie.Name == "euryphos_admin_session" || cookie.Name == "euryphos_csrf") && cookie.MaxAge < 0 {
			clearedCookies++
		}
	}
	if clearedCookies != 2 {
		t.Fatalf("successful password change did not clear both browser cookies: cleared=%d", clearedCookies)
	}

	bearerOnly := httptest.NewRequest(http.MethodPost, "/api/v1/auth/password",
		strings.NewReader(`{"current_password":"replacement-password-long-456","new_password":"another-replacement-password-long"}`))
	bearerOnly.Header.Set("Authorization", "Bearer test-admin-token")
	bearerOnly.Header.Set("Content-Type", "application/json")
	bearerResult := httptest.NewRecorder()
	handler.ServeHTTP(bearerResult, bearerOnly)
	if bearerResult.Code != http.StatusUnauthorized {
		t.Fatalf("test-only bearer authorization must not substitute for a user session: status=%d body=%s", bearerResult.Code, bearerResult.Body.String())
	}
}


func TestReadinessRequiresNATSWhileLivenessRemainsAvailable(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "readiness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	server := withReadyNATSForSetupTest(&Server{db: db})
	handler := apiRoutes(server)

	health := performRequest(t, handler, http.MethodGet, "/api/health", "", "", http.StatusOK)
	if !strings.Contains(string(health), `"status":"ok"`) ||
		!strings.Contains(string(health), `"ready":false`) ||
		!strings.Contains(string(health), `"messaging":"disabled"`) {
		t.Fatalf("liveness response must report the live HTTP/SQLite process separately from readiness: %s", health)
	}

	ready := performRequest(t, handler, http.MethodGet, "/api/ready", "", "", http.StatusServiceUnavailable)
	if !strings.Contains(string(ready), `"status":"not_ready"`) ||
		!strings.Contains(string(ready), `"ready":false`) ||
		!strings.Contains(string(ready), `"database":"sqlite"`) ||
		!strings.Contains(string(ready), `"messaging":"disabled"`) {
		t.Fatalf("deployment readiness must fail closed while NATS is disabled: %s", ready)
	}
	complete := []bool{true, true, true, true, true, true, false}
	if !natsMessagingComponentsReady(complete[0], complete[1], complete[2], complete[3], complete[4], complete[5], complete[6]) {
		t.Fatal("complete Master+responder messaging state was not considered ready")
	}
	for index, name := range []string{"Master disconnected", "responder disconnected", "auth subscription missing", "bootstrap subscription missing", "account issuer missing", "XKey missing", "responder shutdown"} {
		state := append([]bool(nil), complete...)
		if index == 6 {
			state[index] = true
		} else {
			state[index] = false
		}
		if natsMessagingComponentsReady(state[0], state[1], state[2], state[3], state[4], state[5], state[6]) {
			t.Errorf("messaging readiness ignored %s", name)
		}
	}

}

func TestMaintenanceDatabaseHealthCheckOptimizeAndBackup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "maintenance-db.db")
	db, err := openDatabase(dbPath)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	server := withReadyNATSForSetupTest(&Server{db: db, dbPath: dbPath, backupDir: filepath.Join(t.TempDir(), "backups"), testAdminToken: "maintenance-db-token"})
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		"{\"username\":\"db-maintainer\",\"password\":\"database-maintainer-password\"}", http.StatusOK)

	performRequest(t, handler, http.MethodGet, "/api/v1/maintenance/database", "", "", http.StatusUnauthorized)
	status := performRequest(t, handler, http.MethodGet, "/api/v1/maintenance/database", "maintenance-db-token", "", http.StatusOK)
	for _, expected := range []string{"\"status\":\"connected\"", "\"engine\":\"SQLite\"", "\"journal_mode\":\"wal\"", "\"database_bytes\":"} {
		if !strings.Contains(string(status), expected) { t.Fatalf("database status missing %s: %s", expected, status) }
	}

	quick := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/database/check",
		"maintenance-db-token", "{\"mode\":\"quick\"}", http.StatusOK)
	if !strings.Contains(string(quick), "\"status\":\"success\"") || !strings.Contains(string(quick), "\"results\":[\"ok\"]") {
		t.Fatalf("quick integrity check did not pass: %s", quick)
	}
	full := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/database/check",
		"maintenance-db-token", "{\"mode\":\"full\"}", http.StatusOK)
	if !strings.Contains(string(full), "\"status\":\"success\"") {
		t.Fatalf("full integrity check did not pass: %s", full)
	}
	optimized := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/database/optimize",
		"maintenance-db-token", "{}", http.StatusOK)
	if !strings.Contains(string(optimized), "\"status\":\"success\"") && !strings.Contains(string(optimized), "\"status\":\"partial\"") {
		t.Fatalf("SQLite optimize/checkpoint did not report a result: %s", optimized)
	}

	created := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/database/backups",
		"maintenance-db-token", "{}", http.StatusCreated)
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(created, &decoded); err != nil { t.Fatal(err) }
	var backup maintenanceBackup
	if err := json.Unmarshal(decoded["backup"], &backup); err != nil { t.Fatal(err) }
	if !maintenanceBackupName.MatchString(backup.Name) || backup.SizeBytes <= 0 || len(backup.SHA256) != 64 {
		t.Fatalf("backup metadata is invalid: %#v", backup)
	}
	if err := verifySQLiteBackup(filepath.Join(server.backupDir, backup.Name)); err != nil {
		t.Fatalf("created backup did not pass verification: %v", err)
	}

	listed := performRequest(t, handler, http.MethodGet, "/api/v1/maintenance/database/backups",
		"maintenance-db-token", "", http.StatusOK)
	if !strings.Contains(string(listed), backup.Name) || !strings.Contains(string(listed), "\"count\":1") {
		t.Fatalf("backup list omitted created backup: %s", listed)
	}
	downloaded := performRequest(t, handler, http.MethodGet,
		"/api/v1/maintenance/database/backups/"+backup.Name, "maintenance-db-token", "", http.StatusOK)
	if len(downloaded) < 100 || string(downloaded[:15]) != "SQLite format 3" {
		t.Fatalf("backup download did not return a SQLite database: %d bytes", len(downloaded))
	}
	badBackupRequest := httptest.NewRequest(http.MethodGet, "/api/v1/maintenance/database/backups/invalid", nil)
	badBackupRequest.SetPathValue("name", "../../etc/passwd")
	badBackupResponse := httptest.NewRecorder()
	server.downloadMaintenanceBackup(badBackupResponse, badBackupRequest)
	if badBackupResponse.Code != http.StatusBadRequest {
		t.Fatalf("backup filename path traversal returned HTTP %d, expected %d", badBackupResponse.Code, http.StatusBadRequest)
	}

	var auditCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type IN ('database.integrity_check','database.maintenance.executed','database.backup.created')").Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 4 { t.Fatalf("database operations were not fully audited: got %d audit entries, want 4", auditCount) }
	if err := db.Close(); err != nil { t.Fatal(err) }
}

func createMaintenanceRetentionTestBackup(t *testing.T, db *sql.DB, backupDir string, createdAt time.Time, id string) string {
	t.Helper()
	name := "euryphos-backup-" + createdAt.UTC().Format("20060102T150405Z") + "-" + id + ".sqlite"
	if !maintenanceBackupName.MatchString(name) {
		t.Fatalf("test backup name is invalid: %s", name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	path := filepath.Join(backupDir, name)
	if err := sqliteSnapshot(ctx, db, path); err != nil {
		t.Fatalf("create test backup %s: %v", name, err)
	}
	if err := verifySQLiteBackup(path); err != nil {
		t.Fatalf("test backup %s did not verify: %v", name, err)
	}
	return name
}

func TestMaintenanceBackupCleanupRequiresOffHostConfirmationAndPreservesTwoNewest(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "maintenance-cleanup.db")
	backupDir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := withReadyNATSForSetupTest(&Server{
		db: db, dbPath: dbPath, backupDir: backupDir,
		testAdminToken: "maintenance-cleanup-admin",
	})
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"cleanup-admin","password":"cleanup-admin-password-long"}`, http.StatusOK)

	now := time.Now().UTC().Truncate(time.Second)
	oldest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -130), "00000001")
	middle := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -120), "00000002")
	newest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -110), "00000003")

	listed := performRequest(t, handler, http.MethodGet, "/api/v1/maintenance/database/backups",
		"maintenance-cleanup-admin", "", http.StatusOK)
	var listing struct {
		Items []maintenanceBackup `json:"items"`
	}
	if err := json.Unmarshal(listed, &listing); err != nil {
		t.Fatal(err)
	}
	candidateByName := make(map[string]maintenanceBackup, len(listing.Items))
	for _, item := range listing.Items {
		candidateByName[item.Name] = item
	}
	if !candidateByName[oldest].CleanupCandidate || !candidateByName[middle].CleanupCandidate {
		t.Fatalf("old server backups should be cleanup candidates: %#v", candidateByName)
	}
	if candidateByName[newest].CleanupCandidate {
		t.Fatalf("newest verified server backup must be protected: %#v", candidateByName[newest])
	}

	path := "/api/v1/maintenance/database/backups/" + oldest
	payload := `{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP ` + oldest + `"}`
	performRequest(t, handler, http.MethodDelete, path, "", payload, http.StatusUnauthorized)
	performRequest(t, handler, http.MethodDelete, path, "maintenance-cleanup-admin",
		`{"off_host_copy_confirmed":false,"confirmation":"DELETE BACKUP `+oldest+`"}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodDelete, path, "maintenance-cleanup-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP wrong-name"}`, http.StatusBadRequest)

	deleted := performRequest(t, handler, http.MethodDelete, path, "maintenance-cleanup-admin", payload, http.StatusOK)
	var result map[string]any
	if err := json.Unmarshal(deleted, &result); err != nil {
		t.Fatal(err)
	}
	if result["status"] != "deleted" || result["remaining_verified_backups"] != float64(2) {
		t.Fatalf("backup cleanup result did not preserve exactly two verified backups: %s", deleted)
	}
	if _, err := os.Lstat(filepath.Join(backupDir, oldest)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("selected old backup was not removed: %v", err)
	}
	for _, keep := range []string{middle, newest} {
		if err := verifySQLiteBackup(filepath.Join(backupDir, keep)); err != nil {
			t.Fatalf("retained backup %s was damaged or removed: %v", keep, err)
		}
	}
	var auditCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='database.backup.deleted' AND target_id=?", oldest).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("successful cleanup was not audited exactly once: %d", auditCount)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMaintenanceBackupCleanupProtectsNewestYoungSetupAndPreRestoreFiles(t *testing.T) {
	backupDir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "maintenance-cleanup-protection.db")
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := withReadyNATSForSetupTest(&Server{db: db, dbPath: dbPath, backupDir: backupDir, testAdminToken: "cleanup-protection-admin"})
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"cleanup-protection","password":"cleanup-protection-password-long"}`, http.StatusOK)
	now := time.Now().UTC().Truncate(time.Second)
	oldest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -140), "00000011")
	newest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -130), "00000012")

	// A file younger than 90 days is never deletable.
	young := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -20), "00000013")
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+young,
		"cleanup-protection-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+young+`"}`, http.StatusConflict)

	// Setup-created snapshots have mode 0640 and must remain outside this
	// service-owned mode-0600 cleanup path.
	setupName := "euryphos-backup-" + now.AddDate(0, 0, -150).Format("20060102T150405Z") + "-00000014.sqlite"
	setupPath := filepath.Join(backupDir, setupName)
	if err := sqliteSnapshot(ctx, db, setupPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(setupPath, 0640); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+setupName,
		"cleanup-protection-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+setupName+`"}`, http.StatusConflict)

	// Pre-restore rollback snapshots are never accepted by the delete route.
	preRestoreName := "euryphos-pre-restore-" + now.AddDate(0, 0, -160).Format("20060102T150405Z") + "-00000015.sqlite"
	preRestorePath := filepath.Join(backupDir, preRestoreName)
	if err := sqliteSnapshot(ctx, db, preRestorePath); err != nil {
		t.Fatal(err)
	}
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+preRestoreName,
		"cleanup-protection-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+preRestoreName+`"}`, http.StatusBadRequest)

	// Add one more young copy. The newest verified server backup is protected,
	// and a different young backup is also rejected by the 90-day threshold.
	youngest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -10), "00000016")
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+youngest,
		"cleanup-protection-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+youngest+`"}`, http.StatusConflict)
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+young,
		"cleanup-protection-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+young+`"}`, http.StatusConflict)
	for _, protected := range []string{oldest, newest, young, youngest, setupName, preRestoreName} {
		if _, err := os.Lstat(filepath.Join(backupDir, protected)); err != nil {
			t.Fatalf("protected backup %s was removed: %v", protected, err)
		}
	}
}

func TestMaintenanceBackupCleanupRequiresAtLeastThreeVerifiedServerBackups(t *testing.T) {
	backupDir := filepath.Join(t.TempDir(), "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(filepath.Join(t.TempDir(), "maintenance-cleanup-minimum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := withReadyNATSForSetupTest(&Server{db: db, backupDir: backupDir, testAdminToken: "cleanup-minimum-admin"})
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"cleanup-minimum","password":"cleanup-minimum-password-long"}`, http.StatusOK)
	now := time.Now().UTC().Truncate(time.Second)
	oldest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -140), "00000021")
	newest := createMaintenanceRetentionTestBackup(t, db, backupDir, now.AddDate(0, 0, -130), "00000022")
	performRequest(t, handler, http.MethodDelete, "/api/v1/maintenance/database/backups/"+oldest,
		"cleanup-minimum-admin",
		`{"off_host_copy_confirmed":true,"confirmation":"DELETE BACKUP `+oldest+`"}`, http.StatusConflict)
	for _, keep := range []string{oldest, newest} {
		if _, err := os.Lstat(filepath.Join(backupDir, keep)); err != nil {
			t.Fatalf("minimum-copy safeguard removed %s: %v", keep, err)
		}
	}
}

func TestRestoreSQLiteDatabaseValidatesAndPreservesRollbackSnapshot(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "restore.db")
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil { t.Fatal(err) }
	db, err := openDatabase(dbPath)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	performRequest(t, apiRoutes(withReadyNATSForSetupTest(&Server{db: db})), http.MethodPost, "/api/v1/auth/setup", "",
		"{\"username\":\"restore-admin\",\"password\":\"restore-admin-password-long\"}", http.StatusOK)

	if _, err := db.ExecContext(ctx, "INSERT INTO machine_groups(name,description,group_type) VALUES('Included in snapshot','snapshot row','static')"); err != nil {
		t.Fatal(err)
	}
	backupName := "euryphos-backup-" + time.Now().UTC().Format("20060102T150405Z") + "-abcdef12.sqlite"
	backupPath := filepath.Join(backupDir, backupName)
	if err := sqliteSnapshot(ctx, db, backupPath); err != nil { t.Fatal(err) }
	// Setup publishes its verified snapshots as root:euryphos mode 0640 so
	// the unprivileged Main Server can download them but cannot modify them.
	if err := os.Chmod(backupPath, 0640); err != nil { t.Fatal(err) }
	backupInfo, err := os.Stat(backupPath)
	if err != nil { t.Fatal(err) }
	if backupInfo.Mode().Perm() != 0640 {
		t.Fatalf("Setup backup mode = %04o, want 0640", backupInfo.Mode().Perm())
	}
	if err := verifySQLiteBackup(backupPath); err != nil { t.Fatalf("mode-0640 Setup backup invalid: %v", err) }
	if _, err := db.ExecContext(ctx, "INSERT INTO machine_groups(name,description,group_type) VALUES('Created after snapshot','later row','static')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil { t.Fatal(err) }

	rollbackName, err := restoreSQLiteDatabase(dbPath, backupDir, backupName)
	if err != nil { t.Fatalf("restore backup: %v", err) }
	if !maintenanceBackupName.MatchString(rollbackName) || !strings.Contains(rollbackName, "pre-restore") {
		t.Fatalf("restore did not create a named rollback snapshot: %q", rollbackName)
	}
	if err := verifySQLiteBackup(filepath.Join(backupDir, rollbackName)); err != nil { t.Fatalf("pre-restore snapshot is invalid: %v", err) }

	restored, err := openDatabase(dbPath)
	if err != nil { t.Fatal(err) }
	defer restored.Close()
	var included, later, restoreAudit int
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Included in snapshot'").Scan(&included); err != nil { t.Fatal(err) }
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Created after snapshot'").Scan(&later); err != nil { t.Fatal(err) }
	if err := restored.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='database.restore.completed' AND target_id=?", backupName).Scan(&restoreAudit); err != nil { t.Fatal(err) }
	if included != 1 || later != 0 || restoreAudit != 1 {
		t.Fatalf("restored database contents or audit are wrong: included=%d later=%d restore_audit=%d", included, later, restoreAudit)
	}
}


func TestRestoreRejectsSQLiteSidecarSymlinkBeforeOpeningLiveDatabase(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "restore-sidecar.db")
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	performRequest(t, apiRoutes(withReadyNATSForSetupTest(&Server{db: db})), http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"sidecar-admin","password":"sidecar-admin-password-long"}`, http.StatusOK)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO machine_groups(name,description,group_type) VALUES('Preserve before sidecar check','must remain','static')"); err != nil {
		t.Fatal(err)
	}
	backupName := "euryphos-backup-" + time.Now().UTC().Format("20060102T150405Z") + "-51deca01.sqlite"
	backupPath := filepath.Join(backupDir, backupName)
	if err := sqliteSnapshot(ctx, db, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	targetPath := filepath.Join(root, "wal-target")
	targetContents := []byte("do not modify a symlink target")
	if err := os.WriteFile(targetPath, targetContents, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetPath, dbPath+"-wal"); err != nil {
		t.Fatal(err)
	}
	if _, err := restoreSQLiteDatabase(dbPath, backupDir, backupName); err == nil ||
		!strings.Contains(err.Error(), "unsafe SQLite sidecar file") {
		t.Fatalf("expected unsafe WAL symlink to be rejected before open, got %v", err)
	}
	afterTarget, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterTarget) != string(targetContents) {
		t.Fatalf("SQLite touched the symlink target before rejecting the sidecar: %q", afterTarget)
	}
	// Remove the deliberately planted unsafe path before proving the database
	// remains readable; the restore routine must not remove it itself.
	if err := os.Remove(dbPath + "-wal"); err != nil {
		t.Fatalf("remove injected WAL symlink after rejection: %v", err)
	}

	restored, err := openDatabase(dbPath)
	if err != nil {
		t.Fatalf("live database was changed by sidecar rejection: %v", err)
	}
	defer restored.Close()
	var preserved int
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Preserve before sidecar check'").Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatalf("live database row changed after sidecar rejection: %d", preserved)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != backupName {
		t.Fatalf("sidecar rejection left an unexpected rollback/staging file: %+v", entries)
	}
}

func TestRestoreAuditFailureRollsBackOriginalDatabase(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "restore-audit-failure.db")
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	performRequest(t, apiRoutes(withReadyNATSForSetupTest(&Server{db: db})), http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"restore-admin","password":"restore-admin-password-long"}`, http.StatusOK)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO machine_groups(name,description,group_type) VALUES('Before snapshot','snapshot row','static')"); err != nil {
		t.Fatal(err)
	}
	backupName := "euryphos-backup-" + time.Now().UTC().Format("20060102T150405Z") + "-a11d1e01.sqlite"
	backupPath := filepath.Join(backupDir, backupName)
	if err := sqliteSnapshot(ctx, db, backupPath); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO machine_groups(name,description,group_type) VALUES('Current after snapshot','must survive failed restore','static')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Make the otherwise-valid selected backup reject the restore audit write.
	backupDB, err := openDatabase(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = backupDB.ExecContext(ctx, `CREATE TRIGGER reject_restore_audit
		BEFORE INSERT ON audit_log
		WHEN NEW.event_type='database.restore.completed'
		BEGIN SELECT RAISE(ABORT, 'forced restore audit failure'); END;`)
	if err != nil {
		_ = backupDB.Close()
		t.Fatalf("create restore-audit failure trigger: %v", err)
	}
	var busy, walPages, checkpointed int
	if err := backupDB.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &walPages, &checkpointed); err != nil || busy != 0 {
		_ = backupDB.Close()
		t.Fatalf("checkpoint failure-injection backup before restore: busy=%d err=%v", busy, err)
	}
	if err := backupDB.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(backupPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("remove test backup sidecar %s: %v", suffix, err)
		}
	}
	if err := os.Chmod(backupPath, 0640); err != nil {
		t.Fatal(err)
	}
	if err := verifySQLiteBackup(backupPath); err != nil {
		t.Fatalf("failure-injection backup should pass preflight: %v", err)
	}

	if _, err := restoreSQLiteDatabase(dbPath, backupDir, backupName); err == nil ||
		!strings.Contains(err.Error(), "record database restore audit event") {
		t.Fatalf("expected injected audit failure after activation, got %v", err)
	}

	restored, err := openDatabase(dbPath)
	if err != nil {
		t.Fatalf("original database was not restored after audit failure: %v", err)
	}
	defer restored.Close()
	var beforeSnapshot, currentAfterSnapshot, restoreAudit int
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Before snapshot'").Scan(&beforeSnapshot); err != nil {
		t.Fatal(err)
	}
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Current after snapshot'").Scan(&currentAfterSnapshot); err != nil {
		t.Fatal(err)
	}
	if err := restored.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='database.restore.completed'").Scan(&restoreAudit); err != nil {
		t.Fatal(err)
	}
	if beforeSnapshot != 1 || currentAfterSnapshot != 1 || restoreAudit != 0 {
		t.Fatalf("restore rollback did not preserve the original state: before=%d current=%d restore_audit=%d",
			beforeSnapshot, currentAfterSnapshot, restoreAudit)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != backupName {
		t.Fatalf("failed restore left temporary rollback/staging files: %+v", entries)
	}
}

func TestRestoreRejectsInvalidSnapshotWithoutChangingLiveDatabase(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "restore-invalid.db")
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO machine_groups(name,description,group_type) VALUES('Keep current data','must remain','static')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	backupName := "euryphos-backup-" + time.Now().UTC().Format("20060102T150405Z") + "-badc0ffe.sqlite"
	backupPath := filepath.Join(backupDir, backupName)
	if err := os.WriteFile(backupPath, []byte("not a SQLite database"), 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := restoreSQLiteDatabase(dbPath, backupDir, backupName); err == nil {
		t.Fatal("invalid SQLite snapshot must be rejected")
	}

	restored, err := openDatabase(dbPath)
	if err != nil {
		t.Fatalf("live database was not left openable after rejected restore: %v", err)
	}
	defer restored.Close()
	var preserved int
	if err := restored.QueryRow("SELECT count(*) FROM machine_groups WHERE name='Keep current data'").Scan(&preserved); err != nil {
		t.Fatal(err)
	}
	if preserved != 1 {
		t.Fatalf("invalid snapshot changed current database contents: preserved row count=%d", preserved)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != backupName {
		t.Fatalf("rejected snapshot unexpectedly created or removed backup files: %+v", entries)
	}
}

func TestAuditScopesSeparateMaintenanceAndFleetEvents(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "audit-scopes.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	for _, event := range []string{
		"auth.login.success", "user.password_reset", "database.backup.created",
		"device.enrolled", "job.execution.result", "group.created",
	} {
		if _, err := db.ExecContext(ctx, "INSERT INTO audit_log(occurred_at,actor_type,event_type,outcome,target_type,target_id) VALUES(?,?,?,?,?,?)",
			time.Now().UTC().Format(time.RFC3339Nano), "test", event, "success", "test", event); err != nil {
			t.Fatal(err)
		}
	}
	handler := securityHeaders(apiRoutes(&Server{db: db, testAdminToken: "audit-scope-token"}))
	maintenance := performRequest(t, handler, http.MethodGet, "/api/v1/audit?scope=maintenance&limit=50",
		"audit-scope-token", "", http.StatusOK)
	if strings.Contains(string(maintenance), `"has_more"`) {
		t.Fatalf("legacy limit response unexpectedly advertises cursor metadata: %s", maintenance)
	}
	for _, expected := range []string{"auth.login.success", "user.password_reset", "database.backup.created"} {
		if !strings.Contains(string(maintenance), expected) { t.Fatalf("Maintenance audit is missing %s: %s", expected, maintenance) }
	}
	for _, excluded := range []string{"device.enrolled", "job.execution.result", "group.created"} {
		if strings.Contains(string(maintenance), excluded) { t.Fatalf("Maintenance audit leaked fleet event %s: %s", excluded, maintenance) }
	}
	fleet := performRequest(t, handler, http.MethodGet, "/api/v1/audit?scope=fleet&limit=50",
		"audit-scope-token", "", http.StatusOK)
	for _, expected := range []string{"device.enrolled", "job.execution.result", "group.created"} {
		if !strings.Contains(string(fleet), expected) { t.Fatalf("Fleet audit is missing %s: %s", expected, fleet) }
	}
	for _, excluded := range []string{"auth.login.success", "user.password_reset", "database.backup.created"} {
		if strings.Contains(string(fleet), excluded) { t.Fatalf("Fleet audit leaked Maintenance event %s: %s", excluded, fleet) }
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/audit?scope=unknown",
		"audit-scope-token", "", http.StatusBadRequest)
}

func TestMaintenanceUIExposesRecoveryAndImplementedModules(t *testing.T) {
	if !strings.Contains(loginHTML, "reset-password") || !strings.Contains(loginHTML, "without reinstalling") {
		t.Fatal("login page does not explain the host-administrator password recovery path")
	}
	for _, expected := range []string{
		"maintenance/database", "maintenance/settings", "maintenance/deployment",
		"function databaseView()", "function settingsView()", "function deploymentView()",
		"/api/v1/maintenance/database/backups", "/api/v1/settings/",
		"/api/v1/deployment/manifest", "scope=maintenance", "API_BASE+\"/api/v1/maintenance/database/backups/",
		"if(setting.editable)", "Persisted setting only", "Environment override",
	} {
		if !strings.Contains(consoleJS, expected) {
			t.Fatalf("Maintenance UI is missing %q", expected)
		}
	}
}


func TestMaintenanceRuntimeSettingsApplyImmediatelyAndRejectPlannedKeys(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "maintenance-settings.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	config, err := NewConfigManager(ctx, db)
	if err != nil { t.Fatal(err) }

	server := &Server{
		db: db, config: config, testAdminToken: "runtime-settings-admin",
		onlineGrace: 90*time.Second, jobStaleAfter: 180*time.Second,
	}
	handler := securityHeaders(apiRoutes(server))
	performRequest(t, handler, http.MethodGet, "/api/v1/settings", "", "", http.StatusUnauthorized)

	performRequest(t, handler, http.MethodPut, "/api/v1/settings/devices.online_grace_seconds",
		"runtime-settings-admin", `{"value":120}`, http.StatusOK)
	performRequest(t, handler, http.MethodPut, "/api/v1/settings/jobs.stale_after_seconds",
		"runtime-settings-admin", `{"value":300}`, http.StatusOK)
	if got := server.onlineGraceDuration(); got != 120*time.Second {
		t.Fatalf("online grace was not applied immediately: got %s", got)
	}
	if got := server.jobStaleDuration(); got != 300*time.Second {
		t.Fatalf("job stale threshold was not applied immediately: got %s", got)
	}

	performRequest(t, handler, http.MethodPut, "/api/v1/settings/retention.default_days",
		"runtime-settings-admin", `{"value":45}`, http.StatusBadRequest)
	var persistedRetention int
	if err := db.QueryRowContext(ctx, "SELECT CAST(setting_value AS INTEGER) FROM server_config WHERE setting_key='retention.default_days'").Scan(&persistedRetention); err != nil {
		t.Fatal(err)
	}
	if persistedRetention != 90 {
		t.Fatalf("unimplemented retention setting was changed despite no runtime consumer: %d", persistedRetention)
	}

	settings := performRequest(t, handler, http.MethodGet, "/api/v1/settings", "runtime-settings-admin", "", http.StatusOK)
	var result struct {
		Items []ServerSetting `json:"items"`
	}
	if err := json.Unmarshal(settings, &result); err != nil { t.Fatal(err) }
	found := map[string]ServerSetting{}
	for _, item := range result.Items { found[item.Key] = item }
	for _, key := range []string{"devices.online_grace_seconds","jobs.stale_after_seconds"} {
		item, ok := found[key]
		if !ok || !item.Editable || item.RuntimeStatus != "active" {
			t.Fatalf("runtime setting %q is not marked active/editable: %#v", key, item)
		}
	}
	retention, ok := found["retention.default_days"]
	if !ok || retention.Editable || retention.RuntimeStatus != "planned" {
		t.Fatalf("planned retention setting incorrectly appears active/editable: %#v", retention)
	}

	envOverrideServer := &Server{
		db: db, config: config, testAdminToken: "runtime-settings-env-admin",
		onlineGrace: 75*time.Second, onlineGraceEnvOverride: true,
		jobStaleAfter: 180*time.Second,
	}
	envHandler := securityHeaders(apiRoutes(envOverrideServer))
	envSettings := performRequest(t, envHandler, http.MethodGet, "/api/v1/settings", "runtime-settings-env-admin", "", http.StatusOK)
	var envResult struct { Items []ServerSetting `json:"items"` }
	if err := json.Unmarshal(envSettings, &envResult); err != nil { t.Fatal(err) }
	for _, item := range envResult.Items {
		if item.Key == "devices.online_grace_seconds" && (item.Editable || item.RuntimeStatus != "environment_override") {
			t.Fatalf("environment-overridden setting should be read-only: %#v", item)
		}
	}
	performRequest(t, envHandler, http.MethodPut, "/api/v1/settings/devices.online_grace_seconds",
		"runtime-settings-env-admin", `{"value":150}`, http.StatusConflict)
	if got := envOverrideServer.onlineGraceDuration(); got != 75*time.Second {
		t.Fatalf("environment override was changed through UI: %s", got)
	}
}

func TestMainConsoleSeparatesMaintenanceFromFleetNavigation(t *testing.T) {
	if strings.Contains(consoleHTML, `data-nav="access"`) {
		t.Fatal("account administration must not remain in fleet management navigation")
	}
	if !strings.Contains(consoleHTML, `data-nav="maintenance"`) || !strings.Contains(consoleHTML, "SERVER MAINTENANCE") {
		t.Fatal("Main Server must expose a separate Maintenance navigation area")
	}
	if !strings.Contains(consoleHTML, `data-nav="actions"`) ||
		!strings.Contains(consoleJS, "function actionsView()") ||
		!strings.Contains(consoleJS, "function actionDetail(id)") {
		t.Fatal("Main Console must expose the built-in Actions catalog")
	}
	if !strings.Contains(consoleJS, "function maintenanceView()") ||
		!strings.Contains(consoleJS, "function accessView()") ||
		!strings.Contains(consoleJS, "/api/v1/users/") {
		t.Fatal("Maintenance account-management views are missing")
	}
}

func TestServerListenerUsesIPv4Only(t *testing.T) {
	listener, err := net.Listen(serverListenNetwork, "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen on IPv4 failed: %v", err)
	}
	defer listener.Close()
	tcpAddress, ok := listener.Addr().(*net.TCPAddr)
	if !ok || tcpAddress.IP.To4() == nil {
		t.Fatalf("listener did not bind an IPv4 address: %#v", listener.Addr())
	}
}

func TestInitialAdministratorBootstrapRequiresNATSReadiness(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "bootstrap-nats-readiness.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db}
	body := strings.NewReader(`{"username":"bootstrap-admin","password":"a-long-enough-bootstrap-password"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", body)
	request.RemoteAddr = "127.0.0.1:43210"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	apiRoutes(server).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("loopback bootstrap without NATS mTLS readiness returned HTTP %d, want %d: %s", recorder.Code, http.StatusServiceUnavailable, recorder.Body.String())
	}

	var users, deniedEvents int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log WHERE event_type='auth.setup.failure' AND outcome='denied' AND details_json LIKE '%required_nats_mtls_not_ready%'").Scan(&deniedEvents); err != nil {
		t.Fatal(err)
	}
	if users != 0 || deniedEvents != 1 {
		t.Fatalf("pre-readiness bootstrap had side effects: users=%d denied audit events=%d", users, deniedEvents)
	}
}

func TestLocalHostAddressRequiresLoopbackOrAssignedInterfaceIP(t *testing.T) {
	localIP := net.ParseIP("192.0.2.10")
	for _, test := range []struct {
		name string
		remoteAddr string
		localIPs []net.IP
		want bool
	}{
		{name: "IPv4 loopback", remoteAddr: "127.0.0.1:43210", want: true},
		{name: "IPv6 loopback", remoteAddr: "[::1]:43210", want: true},
		{name: "assigned management IPv4", remoteAddr: "192.0.2.10:43210", localIPs: []net.IP{localIP}, want: true},
		{name: "external peer", remoteAddr: "192.0.2.25:43210", localIPs: []net.IP{localIP}, want: false},
		{name: "malformed peer", remoteAddr: "192.0.2.10", localIPs: []net.IP{localIP}, want: false},
		{name: "invalid peer IP", remoteAddr: "not-an-ip:43210", localIPs: []net.IP{localIP}, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := isLocalHostAddress(test.remoteAddr, test.localIPs); got != test.want {
				t.Fatalf("isLocalHostAddress(%q) = %t, want %t", test.remoteAddr, got, test.want)
			}
		})
	}
}

func TestInitialAdministratorBootstrapAcceptsAssignedManagementAddress(t *testing.T) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatalf("enumerate local interface addresses: %v", err)
	}
	var managementIP net.IP
	for _, address := range addresses {
		ip, _, parseErr := net.ParseCIDR(address.String())
		if parseErr == nil && ip.To4() != nil && !ip.IsLoopback() {
			managementIP = ip
			break
		}
	}
	if managementIP == nil {
		t.Skip("no non-loopback IPv4 address is assigned to this test host")
	}

	db, err := openDatabase(filepath.Join(t.TempDir(), "bootstrap-management-address.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := withReadyNATSForSetupTest(&Server{db: db})
	body := strings.NewReader(`{"username":"bootstrap-admin","password":"a-long-enough-bootstrap-password"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", body)
	request.RemoteAddr = net.JoinHostPort(managementIP.String(), "43210")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	apiRoutes(server).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("same-host management-address bootstrap returned HTTP %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
}

func TestInitialAdministratorBootstrapRejectsRemoteCallers(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "bootstrap-loopback.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := withReadyNATSForSetupTest(&Server{db: db})
	body := strings.NewReader(`{"username":"bootstrap-admin","password":"a-long-enough-bootstrap-password"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/setup", body)
	request.RemoteAddr = "192.0.2.25:43210"
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	apiRoutes(server).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("remote bootstrap request status = %d, want %d: %s", recorder.Code, http.StatusForbidden, recorder.Body.String())
	}
}


func TestAuditCursorPaginationAndFilters(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "audit-cursor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		occurred := time.Date(2026, 12, 1, 12, 0, i, 0, time.UTC).Format(time.RFC3339Nano)
		if _, err := db.ExecContext(ctx, `INSERT INTO audit_log(
			occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id
		) VALUES(?,?,?,?,?,?,?)`, occurred, "user", "actor-A", "device.inventory.updated", "success", "device", fmt.Sprintf("device-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO audit_log(
		occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id
	) VALUES(?,?,?,?,?,?,?)`, "2026-12-01T12:00:00Z", "user", "actor-B", "device.inventory.updated", "success", "device", "other-actor"); err != nil {
		t.Fatal(err)
	}

	handler := securityHeaders(apiRoutes(&Server{db: db, testAdminToken: "audit-cursor-token"}))
	first := performRequest(t, handler, http.MethodGet,
		"/api/v1/audit?actor_id=actor-A&from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z&before_id=999999&limit=2",
		"audit-cursor-token", "", http.StatusOK)
	var page struct {
		Items []struct { ID int64 `json:"id"`; TargetID string `json:"target_id"` } `json:"items"`
		Count int `json:"count"`
		HasMore bool `json:"has_more"`
		NextBeforeID int64 `json:"next_before_id"`
	}
	if err := json.Unmarshal(first, &page); err != nil {
		t.Fatal(err)
	}
	if page.Count != 2 || !page.HasMore || page.NextBeforeID < 1 {
		t.Fatalf("first cursor page metadata invalid: %s", first)
	}
	seen := map[int64]bool{}
	for _, item := range page.Items {
		if item.TargetID == "other-actor" || seen[item.ID] {
			t.Fatalf("first page returned a duplicate or wrong actor: %#v", item)
		}
		seen[item.ID] = true
	}
	secondURL := fmt.Sprintf("/api/v1/audit?actor_id=actor-A&from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z&before_id=%d&limit=2", page.NextBeforeID)
	second := performRequest(t, handler, http.MethodGet, secondURL, "audit-cursor-token", "", http.StatusOK)
	if err := json.Unmarshal(second, &page); err != nil {
		t.Fatal(err)
	}
	if page.Count != 2 || !page.HasMore || page.NextBeforeID >= page.Items[0].ID {
		t.Fatalf("second cursor page did not advance monotonically: %s", second)
	}
	for _, item := range page.Items {
		if seen[item.ID] {
			t.Fatalf("cursor pagination repeated audit row %d", item.ID)
		}
		seen[item.ID] = true
	}
	thirdURL := fmt.Sprintf("/api/v1/audit?actor_id=actor-A&before_id=%d&limit=2", page.NextBeforeID)
	third := performRequest(t, handler, http.MethodGet, thirdURL, "audit-cursor-token", "", http.StatusOK)
	if !strings.Contains(string(third), `"count":1`) || !strings.Contains(string(third), `"has_more":false`) {
		t.Fatalf("last cursor page metadata invalid: %s", third)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/audit?before_id=0", "audit-cursor-token", "", http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/audit?before_id=10&page=1", "audit-cursor-token", "", http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet, "/api/v1/audit?from=not-a-time", "audit-cursor-token", "", http.StatusBadRequest)
}

func TestAgentEnrollmentHTTPRouteRemoved(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "http-enrollment-disabled.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }

	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db}))
	performRequest(t, handler, http.MethodPost, "/api/v1/enrollment",
		"test-agent-bootstrap-token-0123456789",
		`{"hostname":"blocked-host","os_family":"linux","os_version":"Debian 13"}`,
		http.StatusNotFound)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM devices").Scan(&count); err != nil { t.Fatal(err) }
	if count != 0 { t.Fatalf("removed HTTP enrollment route created %d devices", count) }
}

func TestJobResultAcceptsIndeterminateCrashRecoveryOutcome(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-indeterminate.db"))
	if err != nil { t.Fatal(err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO devices(id,status,token_hash,os_family) VALUES('device-indeterminate','approved',?,'linux')", hash("device-indeterminate-token")); err != nil { t.Fatal(err) }
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db: db, testAdminToken: "admin-test-token"}))
	created := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"inventory.refresh","device_ids":["device-indeterminate"]}`, http.StatusAccepted)
	var job struct { JobID string `json:"job_id"` }
	if err := json.Unmarshal(created, &job); err != nil { t.Fatal(err) }
	next := performRequest(t, handler, http.MethodGet, "/api/v1/devices/device-indeterminate/jobs/next", "device-indeterminate-token", "", http.StatusOK)
	var delivery struct { Job *struct { ClaimID string `json:"claim_id"` } `json:"job"` }
	if err := json.Unmarshal(next, &delivery); err != nil { t.Fatal(err) }
	if delivery.Job == nil || delivery.Job.ClaimID == "" { t.Fatalf("job was not claimed: %s", next) }
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/device-indeterminate/jobs/"+job.JobID+"/result",
		"device-indeterminate-token",
		`{"claim_id":"`+delivery.Job.ClaimID+`","status":"indeterminate","error":"agent_interrupted_outcome_unknown","result":{"message":"Agent restarted during execution"}}`,
		http.StatusOK)
	var status, jobStatus string
	if err := db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id='device-indeterminate'", job.JobID).Scan(&status); err != nil { t.Fatal(err) }
	if status != "indeterminate" { t.Fatalf("target status = %q, want indeterminate", status) }
	if err := db.QueryRow("SELECT status FROM jobs WHERE id=?", job.JobID).Scan(&jobStatus); err != nil { t.Fatal(err) }
	if jobStatus != "completed_with_errors" { t.Fatalf("aggregate job status = %q, want completed_with_errors", jobStatus) }
	var auditOutcome, auditDetails string
	if err := db.QueryRow("SELECT outcome,details_json FROM audit_log WHERE event_type='job.execution.result' AND target_id=?", job.JobID).Scan(&auditOutcome, &auditDetails); err != nil { t.Fatal(err) }
	if auditOutcome != "indeterminate" { t.Fatalf("job result audit outcome = %q, want indeterminate", auditOutcome) }
	var details map[string]any
	if err := json.Unmarshal([]byte(auditDetails), &details); err != nil { t.Fatal(err) }
	if details["error"] != "agent_interrupted_outcome_unknown" || details["claim_id"] != delivery.Job.ClaimID {
		t.Fatalf("job result audit details lost stable error or claim identity: %#v", details)
	}
}



func TestJobResultRejectsDelayedResultFromPreviousClaimAfterRetry(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-delayed-result.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const jobID = "22222222-2222-4222-8222-222222222222"
	const deviceID = "33333333-3333-4333-8333-333333333333"
	const oldClaim = "44444444-4444-4444-8444-444444444444"
	const currentClaim = "55555555-5555-4555-8555-555555555555"
	const deviceToken = "delayed-result-device-token"
	if _, err := db.ExecContext(ctx,
		"INSERT INTO devices(id,hostname,status,token_hash) VALUES(?,?,'approved',?)",
		deviceID, "delayed-result-host", hash(deviceToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",
		jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count) VALUES(?,?,'running',?,2)",
		jobID, deviceID, currentClaim); err != nil {
		t.Fatal(err)
	}
	handler := securityHeaders(legacyAgentJobTestRoutes(&Server{db:db,testAdminToken:"admin-test-token"}))
	path := "/api/v1/devices/"+deviceID+"/jobs/"+jobID+"/result"
	late := `{"claim_id":"`+oldClaim+`","status":"succeeded","result":{"message":"late attempt one"}}`
	body := performRequest(t, handler, http.MethodPost, path, deviceToken, late, http.StatusConflict)
	if !strings.Contains(string(body), `"error":"stale_job_claim"`) {
		t.Fatalf("delayed previous-claim result was not rejected: %s", body)
	}
	var status, claim, result string
	if err := db.QueryRowContext(ctx,
		"SELECT status,claim_id,COALESCE(result,'') FROM job_targets WHERE job_id=? AND device_id=?",
		jobID,deviceID).Scan(&status,&claim,&result); err != nil {
		t.Fatal(err)
	}
	if status!="running"||claim!=currentClaim||result!="" {
		t.Fatalf("delayed result mutated current target: status=%q claim=%q result=%q",status,claim,result)
	}

	current := `{"claim_id":"`+currentClaim+`","status":"succeeded","result":{"message":"attempt two completed"}}`
	performRequest(t, handler, http.MethodPost, path, deviceToken, current, http.StatusOK)
	duplicate := performRequest(t, handler, http.MethodPost, path, deviceToken, current, http.StatusOK)
	if !strings.Contains(string(duplicate), `"status":"already_recorded"`) {
		t.Fatalf("duplicate current terminal result was not idempotently acknowledged: %s",duplicate)
	}
	// A later response from attempt one must still be rejected after the new
	// claim reaches terminal state; it cannot replace the committed result.
	lateAgain := `{"claim_id":"`+oldClaim+`","status":"failed","result":{"message":"old attempt failed"}}`
	lateBody := performRequest(t, handler, http.MethodPost, path, deviceToken, lateAgain, http.StatusConflict)
	if !strings.Contains(string(lateBody), `"error":"stale_job_claim"`) {
		t.Fatalf("delayed previous-claim result after completion was not rejected: %s",lateBody)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT status,claim_id,result FROM job_targets WHERE job_id=? AND device_id=?",
		jobID,deviceID).Scan(&status,&claim,&result); err != nil {
		t.Fatal(err)
	}
	if status!="succeeded"||claim!=currentClaim||!strings.Contains(result,"attempt two completed") {
		t.Fatalf("delayed result overwrote current terminal state: status=%q claim=%q result=%q",status,claim,result)
	}
}


func TestJobForceCancelPersistsOutboxAndWaitsForAgentConfirmation(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"job-force-cancel.db"))
	if err!=nil{t.Fatal(err)}
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
	defer cancel()
	if err:=migrate(ctx,db);err!=nil{t.Fatal(err)}
	const jobID="22222222-2222-4222-8222-222222222222"
	const onlineID="33333333-3333-4333-8333-333333333333"
	const offlineID="44444444-4444-4444-8444-444444444444"
	const onlineClaim="55555555-5555-4555-8555-555555555555"
	const onlineToken="force-cancel-online-token"
	const offlineToken="force-cancel-offline-token"
	now:=time.Now().UTC().Format(time.RFC3339Nano)
	old:=time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339Nano)
	for _,device:=range []struct{id,token,seen string}{
		{onlineID,onlineToken,now},{offlineID,offlineToken,old},
	}{
		if _,err:=db.ExecContext(ctx,"INSERT INTO devices(id,status,token_hash,hostname,last_seen) VALUES(?,'approved',?,?,?)",device.id,hash(device.token),device.id+"-host",device.seen);err!=nil{t.Fatal(err)}
	}
	if _,err:=db.ExecContext(ctx,"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",jobID,"patch.install","{}");err!=nil{t.Fatal(err)}
	if _,err:=db.ExecContext(ctx,"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)",jobID,onlineID,onlineClaim);err!=nil{t.Fatal(err)}
	if _,err:=db.ExecContext(ctx,"INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')",jobID,offlineID);err!=nil{t.Fatal(err)}
	server:=&Server{db:db,testAdminToken:"admin-test-token",onlineGrace:time.Minute}
	handler:=securityHeaders(legacyAgentJobTestRoutes(server))
	created:=performRequest(t,handler,http.MethodPost,"/api/v1/jobs/"+jobID+"/force-cancel","admin-test-token",`{"reason":"Operator requested cancellation during incident response."}`,http.StatusAccepted)
	var responseBody struct{RequestID string `json:"request_id"`;Status string `json:"status"`;TargetCount int `json:"target_count"`}
	if err:=json.Unmarshal(created,&responseBody);err!=nil{t.Fatal(err)}
	if responseBody.RequestID==""||responseBody.Status!="requested"||responseBody.TargetCount!=2{t.Fatalf("Force cancel response=%s",created)}
	var targetOnline,targetOffline string
	if err:=db.QueryRowContext(ctx,"SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?",responseBody.RequestID,onlineID).Scan(&targetOnline);err!=nil{t.Fatal(err)}
	if err:=db.QueryRowContext(ctx,"SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?",responseBody.RequestID,offlineID).Scan(&targetOffline);err!=nil{t.Fatal(err)}
	if targetOnline!="requested"||targetOffline!="pending_reconnect"{t.Fatalf("online/offline Force cancel states=%q/%q",targetOnline,targetOffline)}
	var messageID,subject,payload string
	if err:=db.QueryRowContext(ctx,"SELECT message_id,subject,payload_json FROM nats_message_outbox WHERE job_id=? AND device_id=? AND message_type=?",jobID,onlineID,natsJobForceCancelType).Scan(&messageID,&subject,&payload);err!=nil{t.Fatal(err)}
	expectedSubject,err:=natsJobForceCancelSubject(onlineID);if err!=nil{t.Fatal(err)}
	control,err:=decodeNATSJobForceCancelMessage([]byte(payload));if err!=nil{t.Fatal(err)}
	if subject!=expectedSubject||control.MessageID!=messageID||control.RequestID!=responseBody.RequestID||control.JobID!=jobID||control.DeviceID!=onlineID||control.ClaimID!=onlineClaim{t.Fatalf("persisted Force cancel outbox message/subject mismatch: subject=%q message=%+v",subject,control)}
	var outboxCount int
	if err:=db.QueryRowContext(ctx,"SELECT count(*) FROM nats_message_outbox WHERE job_id=? AND message_type=?",jobID,natsJobForceCancelType).Scan(&outboxCount);err!=nil{t.Fatal(err)}
	if outboxCount!=2{t.Fatalf("Force cancel outbox rows=%d, want 2 (including offline retry)",outboxCount)}
	var offlineOutboxPayload, offlineOutboxSubject, offlineOutboxStatus string
	var offlinePublishAttempts int
	if err := db.QueryRowContext(ctx,
		"SELECT payload_json,subject,status,publish_attempts FROM nats_message_outbox WHERE job_id=? AND device_id=? AND message_type=?",
		jobID, offlineID, natsJobForceCancelType,
	).Scan(&offlineOutboxPayload, &offlineOutboxSubject, &offlineOutboxStatus, &offlinePublishAttempts); err != nil {
		t.Fatalf("load offline NATS Force Cancel outbox row: %v", err)
	}
	expectedOfflineSubject, err := natsJobForceCancelSubject(offlineID)
	if err != nil {
		t.Fatal(err)
	}
	offlineControl, err := decodeNATSJobForceCancelMessage([]byte(offlineOutboxPayload))
	if err != nil {
		t.Fatalf("decode offline NATS Force Cancel outbox payload: %v", err)
	}
	if err := validateNATSJobForceCancelMessage(offlineControl); err != nil {
		t.Fatalf("offline NATS outbox returned an invalid control envelope: %v", err)
	}
	if offlineOutboxStatus != "pending" || offlinePublishAttempts != 0 ||
		offlineOutboxSubject != expectedOfflineSubject ||
		offlineControl.RequestID != responseBody.RequestID ||
		offlineControl.JobID != jobID || offlineControl.DeviceID != offlineID ||
		offlineControl.ClaimID != "" {
		t.Fatalf("offline Force Cancel NATS outbox row does not preserve the reconnect control: status=%q attempts=%d subject=%q control=%+v",
			offlineOutboxStatus, offlinePublishAttempts, offlineOutboxSubject, offlineControl)
	}
	performRequest(t, handler, http.MethodGet, "/api/v1/devices/"+offlineID+"/force-cancellations", offlineToken, "", http.StatusNotFound)
	next:=performRequest(t,handler,http.MethodGet,"/api/v1/devices/"+offlineID+"/jobs/next",offlineToken,"",http.StatusOK)
	if !strings.Contains(string(next),`"job":null`){t.Fatalf("Agent claimed ordinary work while Force cancel was outstanding: %s",next)}
	duplicate:=performRequest(t,handler,http.MethodPost,"/api/v1/jobs/"+jobID+"/force-cancel","admin-test-token",`{"reason":"A different retry reason must not replace the original request."}`,http.StatusOK)
	if !strings.Contains(string(duplicate),`"idempotent":true`)||!strings.Contains(string(duplicate),responseBody.RequestID){t.Fatalf("duplicate Force cancel was not idempotent: %s",duplicate)}

	result:=natsJobForceCancelResultMessage{
		ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelResultType,
		MessageID:messageID,RequestID:responseBody.RequestID,JobID:jobID,ClaimID:onlineClaim,
		DeviceID:onlineID,Outcome:"stopped",Detail:"The managed process group was terminated.",ReportedAt:time.Now().UTC(),
	}
	acceptedStatus,err:=recordNATSForceCancelResultForTest(t,server,result)
	if err!=nil||acceptedStatus!="requested"{t.Fatalf("request must remain open while offline device is pending: status=%q err=%v",acceptedStatus,err)}
	var jobTargetStatus,jobTargetError,forceStatus string
	if err:=db.QueryRowContext(ctx,"SELECT status,error FROM job_targets WHERE job_id=? AND device_id=?",jobID,onlineID).Scan(&jobTargetStatus,&jobTargetError);err!=nil{t.Fatal(err)}
	if jobTargetStatus!="cancelled"||jobTargetError!="force_cancelled"{t.Fatalf("Agent-confirmed stop not applied: %q/%q",jobTargetStatus,jobTargetError)}
	if err:=db.QueryRowContext(ctx,"SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?",responseBody.RequestID,onlineID).Scan(&forceStatus);err!=nil{t.Fatal(err)}
	if forceStatus!="stopped"{t.Fatalf("Force cancel outcome=%q, want stopped",forceStatus)}
	var outboxStatus string
	if err:=db.QueryRowContext(ctx,"SELECT status FROM nats_message_outbox WHERE message_id=?",messageID).Scan(&outboxStatus);err!=nil{t.Fatal(err)}
	if outboxStatus!="acknowledged"{t.Fatalf("control outbox status=%q, want acknowledged",outboxStatus)}
	duplicateStatus,err:=recordNATSForceCancelResultForTest(t,server,result)
	if err!=nil||duplicateStatus!="already_recorded"{t.Fatalf("duplicate outcome was not idempotent: status=%q err=%v",duplicateStatus,err)}
	stale:=result;stale.MessageID="66666666-6666-4666-8666-666666666666";stale.ClaimID="77777777-7777-4777-8777-777777777777"
	if _,err:=recordNATSForceCancelResultForTest(t,server,stale);err==nil {
		t.Fatal("stale Force Cancel result was accepted")
	}else{
		var conflict *forceCancelHTTPError
		if !errors.As(err,&conflict)||conflict.status!=http.StatusConflict{t.Fatalf("stale Force Cancel result error=%v, want claim-conflict",err)}
	}
}

func TestJobForceCancelRejectsAlreadyCompletedInstruction(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"job-force-cancel-terminal.db"));if err!=nil{t.Fatal(err)}
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
	if err:=migrate(ctx,db);err!=nil{t.Fatal(err)}
	const jobID="22222222-2222-4222-8222-222222222222"
	const deviceID="33333333-3333-4333-8333-333333333333"
	if _,err:=db.ExecContext(ctx,"INSERT INTO devices(id,status,token_hash,hostname,last_seen) VALUES(?,'approved',?,?,'')",deviceID,hash("terminal-force-token"),"terminal-host");err!=nil{t.Fatal(err)}
	if _,err:=db.ExecContext(ctx,"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'completed')",jobID,"inventory.refresh","{}");err!=nil{t.Fatal(err)}
	if _,err:=db.ExecContext(ctx,"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'succeeded',?)",jobID,deviceID,"44444444-4444-4444-8444-444444444444");err!=nil{t.Fatal(err)}
	handler:=securityHeaders(legacyAgentJobTestRoutes(withReadyNATSForSetupTest(&Server{db:db,testAdminToken:"admin-test-token"})))
	performRequest(t,handler,http.MethodPost,"/api/v1/jobs/"+jobID+"/force-cancel","admin-test-token",`{"reason":"Too late"}`,http.StatusConflict)
	var requests int
	if err:=db.QueryRowContext(ctx,"SELECT count(*) FROM job_force_cancel_requests WHERE job_id=?",jobID).Scan(&requests);err!=nil{t.Fatal(err)}
	if requests!=0{t.Fatalf("terminal job created %d Force cancel requests",requests)}
}


func TestJobForceCancelIndeterminateRequiresConfirmedStop(t *testing.T) {
	db,err:=openDatabase(filepath.Join(t.TempDir(),"job-force-cancel-indeterminate.db"))
	if err!=nil{t.Fatal(err)}
	defer db.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
	if err:=migrate(ctx,db);err!=nil{t.Fatal(err)}
	server:=&Server{db:db}
	cases:=[]struct{
		jobID,deviceID,requestID,messageID,claimID,token string
		outcome,wantTarget,wantForce,wantRequest string
	}{
		{"22222222-2222-4222-8222-222222222222","33333333-3333-4333-8333-333333333333","44444444-4444-4444-8444-444444444444","55555555-5555-4555-8555-555555555555","66666666-6666-4666-8666-666666666666","fc-indeterminate-stop-token","stopped","cancelled","stopped","completed"},
		{"77777777-7777-4777-8777-777777777777","88888888-8888-4888-8888-888888888888","99999999-9999-4999-8999-999999999999","aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","fc-indeterminate-unknown-token","already_completed","indeterminate","failed","completed_with_errors"},
	}
	for index,item:=range cases{
		if _,err:=db.ExecContext(ctx,"INSERT INTO devices(id,hostname,status,token_hash) VALUES(?,?,'approved',?)",item.deviceID,"fc-indeterminate-"+strconv.Itoa(index),hash(item.token));err!=nil{t.Fatal(err)}
		if _,err:=db.ExecContext(ctx,"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'completed_with_errors')",item.jobID,"patch.install","{}");err!=nil{t.Fatal(err)}
		if _,err:=db.ExecContext(ctx,"INSERT INTO job_targets(job_id,device_id,status,claim_id,error) VALUES(?,?,'indeterminate',?,'agent_interrupted_outcome_unknown')",item.jobID,item.deviceID,item.claimID);err!=nil{t.Fatal(err)}
		if _,err:=db.ExecContext(ctx,"INSERT INTO job_force_cancel_requests(id,job_id,requested_by,reason,status) VALUES(?,?,?,'test','requested')",item.requestID,item.jobID,"test-admin");err!=nil{t.Fatal(err)}
		if _,err:=db.ExecContext(ctx,"INSERT INTO job_force_cancel_targets(request_id,message_id,job_id,device_id,claim_id,status) VALUES(?,?,?,?,?,'requested')",item.requestID,item.messageID,item.jobID,item.deviceID,item.claimID);err!=nil{t.Fatal(err)}
		control:=natsJobForceCancelMessage{
			ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelType,
			MessageID:item.messageID,RequestID:item.requestID,JobID:item.jobID,
			ClaimID:item.claimID,DeviceID:item.deviceID,Reason:"test",RequestedAt:time.Now().UTC(),
		}
		payload,err:=encodeNATSJobForceCancelMessage(control);if err!=nil{t.Fatal(err)}
		subject,err:=natsJobForceCancelSubject(item.deviceID);if err!=nil{t.Fatal(err)}
		if _,err:=db.ExecContext(ctx,"INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,publish_attempts,last_error) VALUES(?,?,?,?,?,?,'published',1,'')",item.messageID,item.jobID,item.deviceID,natsJobForceCancelType,subject,string(payload));err!=nil{t.Fatal(err)}
		result:=natsJobForceCancelResultMessage{
			ProtocolVersion:natsWorkMessageVersion,Type:natsJobForceCancelResultType,
			MessageID:item.messageID,RequestID:item.requestID,JobID:item.jobID,
			ClaimID:item.claimID,DeviceID:item.deviceID,Outcome:item.outcome,
			Detail:"Test Force cancel outcome",ReportedAt:time.Now().UTC(),
		}
		if _,err:=recordNATSForceCancelResultForTest(t,server,result);err!=nil{t.Fatalf("record NATS Force Cancel outcome %q: %v",item.outcome,err)}
		var targetStatus,forceStatus,requestStatus,outboxStatus string
		if err:=db.QueryRowContext(ctx,"SELECT status FROM job_targets WHERE job_id=? AND device_id=?",item.jobID,item.deviceID).Scan(&targetStatus);err!=nil{t.Fatal(err)}
		if err:=db.QueryRowContext(ctx,"SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?",item.requestID,item.deviceID).Scan(&forceStatus);err!=nil{t.Fatal(err)}
		if err:=db.QueryRowContext(ctx,"SELECT status FROM job_force_cancel_requests WHERE id=?",item.requestID).Scan(&requestStatus);err!=nil{t.Fatal(err)}
		if err:=db.QueryRowContext(ctx,"SELECT status FROM nats_message_outbox WHERE message_id=?",item.messageID).Scan(&outboxStatus);err!=nil{t.Fatal(err)}
		if targetStatus!=item.wantTarget||forceStatus!=item.wantForce||requestStatus!=item.wantRequest||outboxStatus!="acknowledged"{
			t.Fatalf("outcome %q produced target/force/request/outbox=%q/%q/%q/%q; want %q/%q/%q/acknowledged",
				item.outcome,targetStatus,forceStatus,requestStatus,outboxStatus,item.wantTarget,item.wantForce,item.wantRequest)
		}
	}
}


// TestAgentJobHTTPRoutesRemoved ensures device Job transport is NATS-only.
// The legacy handlers remain callable internally by NATS request processors,
// but no Agent-facing HTTP route may expose claim, acceptance, result or progress.
func TestAgentJobHTTPRoutesRemoved(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "agent-job-http-routes-disabled.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	handler := securityHeaders(routes(&Server{db: db}))
	const deviceID = "22222222-2222-4222-8222-222222222222"
	const jobID = "33333333-3333-4333-8333-333333333333"
	const claimID = "44444444-4444-4444-8444-444444444444"
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/devices/" + deviceID + "/jobs/next"},
		{http.MethodPost, "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/accept"},
		{http.MethodPost, "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/result"},
		{http.MethodPost, "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/progress"},
		{http.MethodGet, "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/claims/" + claimID},
	} {
		performRequest(t, handler, tc.method, tc.path, "retired-agent-token", "", http.StatusNotFound)
	}
}

func TestMigrateNATSControlIdentityPreservesExistingSessions(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "legacy-nats-sessions.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	legacySchema := []string{
		`CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE nats_authenticated_sessions (
			broker_server_id TEXT NOT NULL,
			connection_id TEXT NOT NULL CHECK(length(connection_id) BETWEEN 1 AND 20 AND connection_id NOT GLOB '*[^0-9]*'),
			client_name TEXT NOT NULL,
			identity_type TEXT NOT NULL CHECK(identity_type IN ('device','master')),
			identity_id TEXT NOT NULL,
			certificate_fingerprint_sha256 TEXT NOT NULL CHECK(length(certificate_fingerprint_sha256)=64 AND certificate_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			issuer_fingerprint_sha256 TEXT NOT NULL CHECK(length(issuer_fingerprint_sha256)=64 AND issuer_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			certificate_serial_hex TEXT NOT NULL CHECK(length(certificate_serial_hex) BETWEEN 1 AND 512 AND certificate_serial_hex NOT GLOB '*[^0-9a-f]*'),
			certificate_not_after_unix INTEGER NOT NULL,
			user_jwt_expires_unix INTEGER NOT NULL,
			authenticated_at_unix INTEGER NOT NULL,
			session_tag TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(broker_server_id, connection_id),
			CHECK(user_jwt_expires_unix < certificate_not_after_unix)
		) WITHOUT ROWID`,
	}
	for _, statement := range legacySchema {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("create legacy NATS session schema: %v", err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO nats_authenticated_sessions (
		broker_server_id, connection_id, client_name, identity_type, identity_id,
		certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
		certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag
	) VALUES ('broker-generation-1','1','legacy-device','device','device-001',?,?, 'a', 2000, 1999, 1000, 'legacy-session-tag')`,
		strings.Repeat("a", 64), strings.Repeat("b", 64)); err != nil {
		t.Fatalf("seed legacy NATS session before migration: %v", err)
	}

	if err := migrate(ctx, db); err != nil {
		t.Fatalf("upgrade legacy NATS session identity constraint: %v", err)
	}
	var preservedType, preservedID string
	if err := db.QueryRowContext(ctx,
		"SELECT identity_type, identity_id FROM nats_authenticated_sessions WHERE broker_server_id=? AND connection_id=?",
		"broker-generation-1", "1",
	).Scan(&preservedType, &preservedID); err != nil {
		t.Fatalf("read pre-existing session after schema migration: %v", err)
	}
	if preservedType != "device" || preservedID != "device-001" {
		t.Fatalf("legacy session changed during migration: identity_type=%q identity_id=%q", preservedType, preservedID)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO nats_authenticated_sessions (
		broker_server_id, connection_id, client_name, identity_type, identity_id,
		certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
		certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag
	) VALUES ('broker-generation-1','2','broker-control','control',
		'spiffe://euryphos/deployment-01/master-01/nats-control',?,?, 'b', 2000, 1999, 1001, 'control-session-tag')`,
		strings.Repeat("c", 64), strings.Repeat("d", 64)); err != nil {
		t.Fatalf("insert broker-control session after schema migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO nats_authenticated_sessions (
		broker_server_id, connection_id, client_name, identity_type, identity_id,
		certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
		certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag
	) VALUES ('broker-generation-1','3','unexpected','auth','unexpected',?,?, 'c', 2000, 1999, 1002, 'unexpected-session-tag')`,
		strings.Repeat("e", 64), strings.Repeat("f", 64)); err == nil {
		t.Fatal("migration accepted an unsupported NATS session identity type")
	}
	for _, index := range []string{
		"idx_nats_authenticated_sessions_certificate",
		"idx_nats_authenticated_sessions_expiry",
	} {
		var count int
		if err := db.QueryRowContext(ctx,
			"SELECT count(*) FROM sqlite_master WHERE type='index' AND name=?", index,
		).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected rebuilt session index %q (count=%d, err=%v)", index, count, err)
		}
	}
	var migrationCount int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM schema_migrations WHERE version=35",
	).Scan(&migrationCount); err != nil || migrationCount != 1 {
		t.Fatalf("NATS control identity schema version count=%d, err=%v", migrationCount, err)
	}

	if err := migrate(ctx, db); err != nil {
		t.Fatalf("repeat NATS control identity migration: %v", err)
	}
	var sessionCount int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM nats_authenticated_sessions").Scan(&sessionCount); err != nil {
		t.Fatal(err)
	}
	if sessionCount != 2 {
		t.Fatalf("repeat migration changed session rows: got %d, want 2", sessionCount)
	}
}

