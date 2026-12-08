package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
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
	insertTargetTestDevice(t, db, "target-merged", "merged", "target-a")

	staticGroup := insertTargetTestGroup(t, db, "Static Fleet", "static")
	dynamicGroup := insertTargetTestGroup(t, db, "Dynamic Fleet", "dynamic")
	emptyGroup := insertTargetTestGroup(t, db, "Empty Fleet", "static")
	addTargetTestMembership(t, db, staticGroup, "target-b")
	addTargetTestMembership(t, db, staticGroup, "target-c")
	addTargetTestMembership(t, db, dynamicGroup, "target-b")
	addTargetTestMembership(t, db, dynamicGroup, "target-pending")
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
}
