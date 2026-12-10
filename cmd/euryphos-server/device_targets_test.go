package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newDeviceTargetTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "device-targets.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func insertTargetTestGroup(t *testing.T, db *sql.DB, name, kind string) int64 {
	t.Helper()
	result, err := db.Exec("INSERT INTO machine_groups(name,group_type) VALUES(?,?)", name, kind)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func insertTargetTestDevice(t *testing.T, db *sql.DB, id, status, mergedInto string) {
	t.Helper()
	if _, err := db.Exec(
		"INSERT INTO devices(id,hostname,status,merged_into) VALUES(?,?,?,NULLIF(?,''))",
		id, id, status, mergedInto,
	); err != nil {
		t.Fatal(err)
	}
}

func setTargetTestOSFamily(t *testing.T, db *sql.DB, deviceID, osFamily string) {
	t.Helper()
	if _, err := db.Exec("UPDATE devices SET os_family=? WHERE id=?", osFamily, deviceID); err != nil {
		t.Fatal(err)
	}
}

func addTargetTestMembership(t *testing.T, db *sql.DB, groupID int64, deviceID string) {
	t.Helper()
	if _, err := db.Exec(
		"INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by) VALUES(?,?,?)",
		groupID, deviceID, "test",
	); err != nil {
		t.Fatal(err)
	}
}

func TestResolveDeviceTargetsDeduplicatesAndFiltersDevices(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "target-a", "approved", "")
	insertTargetTestDevice(t, db, "target-b", "approved", "")
	insertTargetTestDevice(t, db, "target-c", "approved", "")
	insertTargetTestDevice(t, db, "target-pending", "pending", "")
	insertTargetTestDevice(t, db, "target-revoked", "revoked", "")
	insertTargetTestDevice(t, db, "target-merged", "merged", "target-a")

	staticGroup := insertTargetTestGroup(t, db, "Static Fleet", "static")
	dynamicGroup := insertTargetTestGroup(t, db, "Dynamic Fleet", "dynamic")
	emptyGroup := insertTargetTestGroup(t, db, "Empty Fleet", "static")
	addTargetTestMembership(t, db, staticGroup, "target-b")
	addTargetTestMembership(t, db, staticGroup, "target-c")
	addTargetTestMembership(t, db, dynamicGroup, "target-b")
	addTargetTestMembership(t, db, dynamicGroup, "target-pending")
	addTargetTestMembership(t, db, dynamicGroup, "target-revoked")
	addTargetTestMembership(t, db, dynamicGroup, "target-merged")

	first, err := resolveDeviceTargets(context.Background(), db,
		[]string{"target-a", "target-b", "target-a", "missing-device"},
		[]int64{staticGroup, dynamicGroup, emptyGroup})
	if err != nil {
		t.Fatalf("resolve device and group targets: %v", err)
	}
	want := []string{"target-a", "target-b", "target-c"}
	if !reflect.DeepEqual(first.DeviceIDs, want) {
		t.Fatalf("resolved device IDs = %v, want %v", first.DeviceIDs, want)
	}
	if got, wantSources := first.Sources["target-a"], []deviceTargetSource{{Type: "direct", ID: "target-a"}}; !reflect.DeepEqual(got, wantSources) {
		t.Fatalf("direct target source = %+v, want %+v", got, wantSources)
	}
	if got, wantSources := first.Sources["target-b"], []deviceTargetSource{
		{Type: "direct", ID: "target-b"},
		{Type: "group", ID: "1", Name: "Static Fleet"},
		{Type: "group", ID: "2", Name: "Dynamic Fleet"},
	}; !reflect.DeepEqual(got, wantSources) {
		t.Fatalf("overlapping target sources = %+v, want %+v", got, wantSources)
	}
	if got, wantSources := first.Sources["target-c"], []deviceTargetSource{
		{Type: "group", ID: "1", Name: "Static Fleet"},
	}; !reflect.DeepEqual(got, wantSources) {
		t.Fatalf("group-only target sources = %+v, want %+v", got, wantSources)
	}
	if len(first.Groups) != 3 ||
		first.Groups[0] != (deviceTargetGroupSnapshot{ID: staticGroup, Name: "Static Fleet"}) ||
		first.Groups[1] != (deviceTargetGroupSnapshot{ID: dynamicGroup, Name: "Dynamic Fleet"}) ||
		first.Groups[2] != (deviceTargetGroupSnapshot{ID: emptyGroup, Name: "Empty Fleet"}) {
		t.Fatalf("group selection snapshots = %+v", first.Groups)
	}

	// A later membership change affects a fresh resolution only. The original
	// result remains a stable snapshot suitable for job or policy history.
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=? AND device_id='target-c'", staticGroup); err != nil {
		t.Fatal(err)
	}
	insertTargetTestDevice(t, db, "target-d", "approved", "")
	addTargetTestMembership(t, db, dynamicGroup, "target-d")
	second, err := resolveDeviceTargets(context.Background(), db,
		[]string{"target-a", "target-b", "target-a", "missing-device"},
		[]int64{staticGroup, dynamicGroup, emptyGroup})
	if err != nil {
		t.Fatalf("resolve updated membership: %v", err)
	}
	if !reflect.DeepEqual(first.DeviceIDs, want) {
		t.Fatalf("original resolution changed after membership update: %v", first.DeviceIDs)
	}
	if !reflect.DeepEqual(second.DeviceIDs, []string{"target-a", "target-b", "target-d"}) {
		t.Fatalf("new resolution did not reflect updated membership: %v", second.DeviceIDs)
	}
}

func TestResolveDeviceTargetsRejectsDuplicateAndMissingGroups(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "target-a", "approved", "")

	_, err := resolveDeviceTargets(context.Background(), db, nil, []int64{1, 1})
	selectionErr, ok := err.(*deviceTargetSelectionError)
	if !ok || selectionErr.code != "invalid_group_ids" {
		t.Fatalf("duplicate groups error = %v, want invalid_group_ids", err)
	}

	_, err = resolveDeviceTargets(context.Background(), db, nil, []int64{999})
	selectionErr, ok = err.(*deviceTargetSelectionError)
	if !ok || selectionErr.code != "group_not_found" || selectionErr.groupID != 999 {
		t.Fatalf("missing group error = %#v, want group_not_found for 999", err)
	}
}

func TestCreateJobUsesSharedTargetResolverAndSnapshotsOverlappingGroups(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "unassigned-device", "approved", "")
	insertTargetTestDevice(t, db, "member-one", "approved", "")
	insertTargetTestDevice(t, db, "member-two", "approved", "")
	setTargetTestOSFamily(t, db, "unassigned-device", "linux")
	setTargetTestOSFamily(t, db, "member-one", "linux")
	setTargetTestOSFamily(t, db, "member-two", "linux")
	insertTargetTestDevice(t, db, "pending-device", "pending", "")
	insertTargetTestDevice(t, db, "merged-device", "merged", "member-one")

	staticGroup := insertTargetTestGroup(t, db, "Static Operations", "static")
	dynamicGroup := insertTargetTestGroup(t, db, "Dynamic Operations", "dynamic")
	addTargetTestMembership(t, db, staticGroup, "member-one")
	addTargetTestMembership(t, db, staticGroup, "member-two")
	addTargetTestMembership(t, db, dynamicGroup, "member-one")
	addTargetTestMembership(t, db, dynamicGroup, "member-two")
	addTargetTestMembership(t, db, dynamicGroup, "pending-device")
	addTargetTestMembership(t, db, dynamicGroup, "merged-device")

	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))
	body := `{"action":"inventory.refresh","device_ids":["unassigned-device","member-one"],"group_ids":[` +
		strconv.FormatInt(staticGroup, 10) + "," + strconv.FormatInt(dynamicGroup, 10) + "]}"
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token", body, http.StatusAccepted)
	var response struct {
		JobID       string `json:"job_id"`
		TargetCount int    `json:"target_count"`
		GroupCount  int    `json:"group_count"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		t.Fatalf("decode job response: %v", err)
	}
	if response.JobID == "" || response.TargetCount != 3 || response.GroupCount != 2 {
		t.Fatalf("job result = %+v, want 3 distinct devices and 2 group snapshots", response)
	}

	readTargets := func() []string {
		t.Helper()
		rows, err := db.Query("SELECT device_id FROM job_targets WHERE job_id=? ORDER BY device_id", response.JobID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	wantTargets := []string{"member-one", "member-two", "unassigned-device"}
	if got := readTargets(); !reflect.DeepEqual(got, wantTargets) {
		t.Fatalf("persisted job targets = %v, want %v", got, wantTargets)
	}

	// Membership changes after job creation must not rewrite the target set.
	if _, err := db.Exec("DELETE FROM device_group_memberships WHERE group_id=? AND device_id='member-two'", staticGroup); err != nil {
		t.Fatal(err)
	}
	insertTargetTestDevice(t, db, "late-member", "approved", "")
	addTargetTestMembership(t, db, dynamicGroup, "late-member")
	if got := readTargets(); !reflect.DeepEqual(got, wantTargets) {
		t.Fatalf("job target snapshot changed after group membership update: %v", got)
	}

	var groupSnapshots int
	if err := db.QueryRow("SELECT count(*) FROM job_group_targets WHERE job_id=?", response.JobID).Scan(&groupSnapshots); err != nil {
		t.Fatal(err)
	}
	if groupSnapshots != 2 {
		t.Fatalf("persisted group snapshots = %d, want 2", groupSnapshots)
	}

	detailRaw := performRequest(t, handler, http.MethodGet, "/api/v1/jobs/"+response.JobID,
		"admin-test-token", "", http.StatusOK)
	var detail struct {
		Executions []struct {
			DeviceID string `json:"device_id"`
			Sources  []deviceTargetSource `json:"target_sources"`
		} `json:"executions"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil {
		t.Fatalf("decode job detail target source snapshot: %v", err)
	}
	gotSources := make(map[string][]deviceTargetSource, len(detail.Executions))
	for _, execution := range detail.Executions {
		gotSources[execution.DeviceID] = execution.Sources
	}
	wantSources := map[string][]deviceTargetSource{
		"unassigned-device": {{Type: "direct", ID: "unassigned-device"}},
		"member-one": {
			{Type: "direct", ID: "member-one"},
			{Type: "group", ID: strconv.FormatInt(staticGroup, 10), Name: "Static Operations"},
			{Type: "group", ID: strconv.FormatInt(dynamicGroup, 10), Name: "Dynamic Operations"},
		},
		"member-two": {
			{Type: "group", ID: strconv.FormatInt(staticGroup, 10), Name: "Static Operations"},
			{Type: "group", ID: strconv.FormatInt(dynamicGroup, 10), Name: "Dynamic Operations"},
		},
	}
	if !reflect.DeepEqual(gotSources, wantSources) {
		t.Fatalf("job detail target source history = %+v, want %+v", gotSources, wantSources)
	}

	var lateTargetSourceCount int
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id='late-member'",
		response.JobID).Scan(&lateTargetSourceCount); err != nil {
		t.Fatal(err)
	}
	if lateTargetSourceCount != 0 {
		t.Fatalf("post-creation member unexpectedly gained historical source rows: %d", lateTargetSourceCount)
	}
}

func TestDeviceMergePreservesHistoricalJobTargetSources(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "canonical", "approved", "")
	insertTargetTestDevice(t, db, "duplicate", "approved", "")
	setTargetTestOSFamily(t, db, "duplicate", "linux")
	groupID := insertTargetTestGroup(t, db, "Source Membership", "static")
	addTargetTestMembership(t, db, groupID, "duplicate")

	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: time.Minute,
	}))
	requestBody := `{"action":"inventory.refresh","device_ids":["duplicate"],"group_ids":[` +
		strconv.FormatInt(groupID, 10) + "]}"
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		requestBody, http.StatusAccepted)
	var created struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.JobID == "" {
		t.Fatalf("decode source-attributed job response: %s (%v)", raw, err)
	}
	// A merge must not move a queued delivery while its outbox can still address
	// the duplicate identity. Complete the target before exercising history merge.
	if _, err := db.Exec("UPDATE job_targets SET status='succeeded' WHERE job_id=?", created.JobID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE jobs SET status='completed' WHERE id=?", created.JobID); err != nil {
		t.Fatal(err)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/devices/duplicate/merge",
		"admin-test-token", `{"canonical_device_id":"canonical"}`, http.StatusOK)

	var targetCount int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id='canonical'",
		created.JobID).Scan(&targetCount); err != nil {
		t.Fatal(err)
	}
	if targetCount != 1 {
		t.Fatalf("merged historical target not moved to canonical device: count=%d", targetCount)
	}
	var sourceRows int
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id='canonical'",
		created.JobID).Scan(&sourceRows); err != nil {
		t.Fatal(err)
	}
	if sourceRows != 2 {
		t.Fatalf("expected direct and group sources after merge, got %d", sourceRows)
	}
	var staleRows int
	if err := db.QueryRow("SELECT count(*) FROM job_target_sources WHERE job_id=? AND device_id='duplicate'",
		created.JobID).Scan(&staleRows); err != nil {
		t.Fatal(err)
	}
	if staleRows != 0 {
		t.Fatalf("merged source device retained target source rows: %d", staleRows)
	}

	detail := performRequest(t, handler, http.MethodGet, "/api/v1/jobs/"+created.JobID,
		"admin-test-token", "", http.StatusOK)
	var result struct {
		Executions []struct {
			DeviceID string `json:"device_id"`
			Sources []deviceTargetSource `json:"target_sources"`
		} `json:"executions"`
	}
	if err := json.Unmarshal(detail, &result); err != nil {
		t.Fatalf("decode merged job detail: %v", err)
	}
	if len(result.Executions) != 1 || result.Executions[0].DeviceID != "canonical" {
		t.Fatalf("merged job history executions = %+v", result.Executions)
	}
	want := []deviceTargetSource{
		{Type: "direct", ID: "duplicate"},
		{Type: "group", ID: strconv.FormatInt(groupID, 10), Name: "Source Membership"},
	}
	if !reflect.DeepEqual(result.Executions[0].Sources, want) {
		t.Fatalf("merged target source history = %+v, want %+v", result.Executions[0].Sources, want)
	}
	var canonicalMembership, duplicateMembership int
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id='canonical'", groupID).Scan(&canonicalMembership); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM device_group_memberships WHERE group_id=? AND device_id='duplicate'", groupID).Scan(&duplicateMembership); err != nil {
		t.Fatal(err)
	}
	if canonicalMembership != 1 || duplicateMembership != 0 {
		t.Fatalf("merge group membership canonical/duplicate=%d/%d", canonicalMembership, duplicateMembership)
	}
}



func TestDeviceMergeRejectsOutstandingJobAndTaskExecution(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "merge-active-source", "approved", "")
	insertTargetTestDevice(t, db, "merge-active-canonical", "approved", "")
	setTargetTestOSFamily(t, db, "merge-active-source", "linux")
	setTargetTestOSFamily(t, db, "merge-active-canonical", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	created := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"inventory.refresh","device_ids":["merge-active-source"]}`, http.StatusAccepted)
	jobID := readJSONText(t, created, "job_id")
	if jobID == "" {
		t.Fatalf("active Job creation=%s", created)
	}
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/devices/merge-active-source/merge",
		"admin-test-token", `{"canonical_device_id":"merge-active-canonical"}`, http.StatusConflict)
	if !strings.Contains(string(raw), "device_merge_active_execution_conflict") {
		t.Fatalf("merge did not reject a queued Job target: %s", raw)
	}
	var sourceStatus, mergedInto string
	if err := db.QueryRow("SELECT status,COALESCE(merged_into,'') FROM devices WHERE id='merge-active-source'").
		Scan(&sourceStatus, &mergedInto); err != nil {
		t.Fatal(err)
	}
	if sourceStatus != "approved" || mergedInto != "" {
		t.Fatalf("rejected merge changed source device: status=%q merged_into=%q", sourceStatus, mergedInto)
	}
	var pendingOutbox int
	if err := db.QueryRow("SELECT count(*) FROM nats_message_outbox WHERE job_id=? AND status='pending'", jobID).Scan(&pendingOutbox); err != nil {
		t.Fatal(err)
	}
	if pendingOutbox == 0 {
		t.Fatal("rejected merge did not preserve the original pending outbox")
	}
}


func TestDeploymentPlannedBeforeDeviceMergeActivatesCanonicalTarget(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "planned-merge-source", "approved", "")
	insertTargetTestDevice(t, db, "planned-merge-canonical", "approved", "")
	setTargetTestOSFamily(t, db, "planned-merge-source", "linux")
	setTargetTestOSFamily(t, db, "planned-merge-canonical", "linux")
	groupID := insertTargetTestGroup(t, db, "Merge Before Activation", "static")
	addTargetTestMembership(t, db, groupID, "planned-merge-source")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	planned := performRequest(t, handler, http.MethodPost, "/api/v1/actions/inventory.refresh/deployments",
		"admin-test-token", `{"revision_number":1,"group_ids":[`+strconv.FormatInt(groupID,10)+`]}`, http.StatusCreated)
	deploymentID := readJSONText(t, planned, "deployment_id")
	if deploymentID == "" {
		t.Fatalf("Deployment plan=%s", planned)
	}
	performRequest(t, handler, http.MethodPost, "/api/v1/devices/planned-merge-source/merge",
		"admin-test-token", `{"canonical_device_id":"planned-merge-canonical"}`, http.StatusOK)

	activated := performRequest(t, handler, http.MethodPost,
		"/api/v1/deployments/"+deploymentID+"/activate", "admin-test-token", "{}", http.StatusAccepted)
	jobID := readJSONText(t, activated, "job_id")
	if jobID == "" {
		t.Fatalf("Deployment activation=%s", activated)
	}
	var targetCount int
	if err := db.QueryRow("SELECT count(*) FROM job_targets WHERE job_id=? AND device_id='planned-merge-canonical'", jobID).Scan(&targetCount); err != nil || targetCount != 1 {
		t.Fatalf("execution target did not canonicalize: count=%d err=%v", targetCount, err)
	}
	var sourceDevice, sourceType, sourceID string
	if err := db.QueryRow("SELECT device_id,source_type,source_id FROM job_target_sources WHERE job_id=?", jobID).
		Scan(&sourceDevice, &sourceType, &sourceID); err != nil {
		t.Fatal(err)
	}
	if sourceDevice != "planned-merge-canonical" || sourceType != "group" || sourceID != strconv.FormatInt(groupID,10) {
		t.Fatalf("execution provenance = %q/%q/%q", sourceDevice, sourceType, sourceID)
	}
	// The administrator's original targeting decision remains immutable and
	// continues to identify the duplicate record chosen at plan time.
	var snapshotCount int
	if err := db.QueryRow("SELECT count(*) FROM deployment_targets WHERE deployment_id=? AND device_id='planned-merge-source'", deploymentID).Scan(&snapshotCount); err != nil || snapshotCount != 1 {
		t.Fatalf("Deployment history was rewritten by merge: count=%d err=%v", snapshotCount, err)
	}
}



func TestDeviceMergeBlocksQueuedTaskRunEvenWhenStepJobIsTerminal(t *testing.T) {
	db, handler, sourceID, _, deploymentID := createTaskExecutionFixture(t, "stop_on_error", "inventory.refresh")
	canonicalID := "merge-task-active-canonical"
	insertTargetTestDevice(t, db, canonicalID, "approved", "")
	runID := activateTaskExecutionFixture(t, handler, deploymentID)
	var currentJobID string
	if err := db.QueryRow("SELECT current_job_id FROM task_run_targets WHERE run_id=? AND device_id=?", runID, sourceID).
		Scan(&currentJobID); err != nil || currentJobID == "" {
		t.Fatalf("read active Task Job id=%q err=%v", currentJobID, err)
	}
	// A terminal Job row alone must not make an unfinished Task target safe to
	// merge. The Task run remains queued and still owns an active workflow step.
	if _, err := db.Exec("UPDATE job_targets SET status='succeeded' WHERE job_id=? AND device_id=?", currentJobID, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE jobs SET status='completed' WHERE id=?", currentJobID); err != nil {
		t.Fatal(err)
	}
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/devices/"+sourceID+"/merge",
		"admin-test-token", "{\"canonical_device_id\":\""+canonicalID+"\"}", http.StatusConflict)
	var body struct {
		Error string `json:"error"`
		OutstandingJobs int `json:"outstanding_job_targets"`
		OutstandingTaskTargets int `json:"outstanding_task_targets"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Error != "device_merge_active_execution_conflict" ||
		body.OutstandingJobs != 0 || body.OutstandingTaskTargets != 1 {
		t.Fatalf("Task-specific merge guard=%s err=%v", raw, err)
	}
	var status, mergedInto string
	if err := db.QueryRow("SELECT status,COALESCE(merged_into,'') FROM devices WHERE id=?", sourceID).Scan(&status, &mergedInto); err != nil {
		t.Fatal(err)
	}
	if status != "approved" || mergedInto != "" {
		t.Fatalf("Task-conflicted merge changed source device: %q/%q", status, mergedInto)
	}
}
