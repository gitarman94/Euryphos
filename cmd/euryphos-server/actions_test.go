package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestActionCatalogReportsAgentExecutorCoverageAndUnsetApproval(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	body := performRequest(t, handler, http.MethodGet, "/api/v1/actions", "admin-test-token", "", http.StatusOK)
	var list struct {
		Count int `json:"count"`
		Items []struct {
			ID                   string   `json:"id"`
			ImplementationStatus string   `json:"implementation_status"`
			SupportedPlatforms   []string `json:"supported_platforms"`
			LatestRevision       int64    `json:"latest_revision"`
			ApprovalRequired     *bool    `json:"approval_required"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode Action catalog: %v", err)
	}
	if list.Count != len(builtInActionDescriptors) || len(list.Items) != len(builtInActionDescriptors) {
		t.Fatalf("Action catalog count=%d items=%d, want %d", list.Count, len(list.Items), len(builtInActionDescriptors))
	}
	got := make(map[string]struct {
		status    string
		platforms []string
		latest    int64
		approval  *bool
	}, len(list.Items))
	for _, item := range list.Items {
		got[item.ID] = struct {
			status    string
			platforms []string
			latest    int64
			approval  *bool
		}{item.ImplementationStatus, item.SupportedPlatforms, item.LatestRevision, item.ApprovalRequired}
	}
	want := map[string]struct {
		status    string
		platforms []string
	}{
		"inventory.refresh": {"implemented", []string{"linux", "windows", "darwin"}},
		"patch.scan":        {"platform_limited", []string{"linux"}},
		"patch.install":     {"platform_limited", []string{"linux"}},
		"service.control":   {"implemented", []string{"linux", "windows"}},
		"configuration.apply": {"not_implemented", []string{}},
		"device.reboot":       {"not_implemented", []string{}},
		"device.shutdown":     {"not_implemented", []string{}},
		"agent.update":        {"not_implemented", []string{}},
	}
	if len(got) != len(want) {
		t.Fatalf("Action catalog keys=%v", got)
	}
	for key, expected := range want {
		actual, ok := got[key]
		if !ok {
			t.Fatalf("Action %q is missing", key)
		}
		if actual.status != expected.status || !reflect.DeepEqual(actual.platforms, expected.platforms) {
			t.Errorf("%s status/platforms=%q/%v, want %q/%v", key, actual.status, actual.platforms, expected.status, expected.platforms)
		}
		if actual.latest != 1 {
			t.Errorf("%s latest revision=%d, want initial revision 1", key, actual.latest)
		}
		if actual.approval != nil {
			t.Errorf("%s approval metadata=%v, want unset until owner policy is configured", key, *actual.approval)
		}
	}
}

func TestActionDetailAndInstructionRevisionPinCatalogRevision(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{
		db: db, testAdminToken: "admin-test-token", onlineGrace: 60,
	}))

	createdRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		`{"name":"Update scan","description":"Scan endpoints","action":"patch.scan","payload":{"include_security":true}}`,
		http.StatusCreated)
	var created struct {
		InstructionID string `json:"instruction_id"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil || created.InstructionID == "" {
		t.Fatalf("decode created Instruction id: id=%q err=%v", created.InstructionID, err)
	}
	var actionRevisionID, actionID string
	var actionRevisionNumber int64
	if err := db.QueryRow(`SELECT ir.action_revision_id,ar.action_id,ar.revision_number
		FROM instruction_revisions ir JOIN action_revisions ar ON ar.id=ir.action_revision_id
		WHERE ir.instruction_id=?`, created.InstructionID).Scan(&actionRevisionID, &actionID, &actionRevisionNumber); err != nil {
		t.Fatalf("read pinned Action revision: %v", err)
	}
	if actionRevisionID == "" || actionID != "patch.scan" || actionRevisionNumber != 1 {
		t.Fatalf("Instruction revision pinned action=%q revision=%d id=%q", actionID, actionRevisionNumber, actionRevisionID)
	}

	instructionRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/instructions/"+created.InstructionID, "admin-test-token", "", http.StatusOK)
	var instructionDetail struct {
		Revisions []struct {
			ActionRevisionID string `json:"action_revision_id"`
			ApprovalRequired *bool `json:"approval_required"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(instructionRaw, &instructionDetail); err != nil {
		t.Fatalf("decode Instruction Action revision link: %v", err)
	}
	if len(instructionDetail.Revisions) != 1 ||
		instructionDetail.Revisions[0].ActionRevisionID != actionRevisionID ||
		instructionDetail.Revisions[0].ApprovalRequired != nil {
		t.Fatalf("Instruction detail Action revision metadata = %+v", instructionDetail.Revisions)
	}

	detailRaw := performRequest(t, handler, http.MethodGet, "/api/v1/actions/patch.scan", "admin-test-token", "", http.StatusOK)
	var detail struct {
		Action struct {
			ID               string `json:"id"`
			LatestRevision   int64  `json:"latest_revision"`
			ApprovalRequired *bool  `json:"approval_required"`
		} `json:"action"`
		Revisions []struct {
			ID                     string `json:"id"`
			RevisionNumber         int64  `json:"revision_number"`
			InstructionRevisionCount int64 `json:"instruction_revision_count"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(detailRaw, &detail); err != nil {
		t.Fatalf("decode Action detail: %v", err)
	}
	if detail.Action.ID != "patch.scan" || detail.Action.LatestRevision != 1 ||
		detail.Action.ApprovalRequired != nil || len(detail.Revisions) != 1 ||
		detail.Revisions[0].ID != actionRevisionID || detail.Revisions[0].RevisionNumber != 1 ||
		detail.Revisions[0].InstructionRevisionCount != 1 {
		t.Fatalf("Action detail does not reflect the pinned Instruction revision: %+v", detail)
	}
}

func TestActionCatalogAppendsMetadataRevisionAndPreservesInstructionPin(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: 60}))
	createdRaw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		`{"name":"Legacy patch scan","action":"patch.scan","payload":{}}`, http.StatusCreated)
	var created struct {
		InstructionID string `json:"instruction_id"`
	}
	if err := json.Unmarshal(createdRaw, &created); err != nil || created.InstructionID == "" {
		t.Fatalf("decode created Instruction: id=%q err=%v", created.InstructionID, err)
	}
	var originalRevisionID string
	if err := db.QueryRow("SELECT action_revision_id FROM instruction_revisions WHERE instruction_id=?", created.InstructionID).Scan(&originalRevisionID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE action_revisions SET name='Legacy patch scan descriptor',approval_required=1
		WHERE action_id='patch.scan' AND revision_number=1`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("sync changed Agent descriptor: %v", err)
	}

	var revisionCount int
	if err := db.QueryRow("SELECT count(*) FROM action_revisions WHERE action_id='patch.scan'").Scan(&revisionCount); err != nil {
		t.Fatal(err)
	}
	if revisionCount != 2 {
		t.Fatalf("Action metadata revisions=%d, want old and new immutable versions", revisionCount)
	}
	var oldName, newName string
	var oldApproval, newApproval int
	var oldRevisionID string
	if err := db.QueryRow(`SELECT id,name,approval_required FROM action_revisions
		WHERE action_id='patch.scan' AND revision_number=1`).Scan(&oldRevisionID, &oldName, &oldApproval); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT name,approval_required FROM action_revisions
		WHERE action_id='patch.scan' AND revision_number=2`).Scan(&newName, &newApproval); err != nil {
		t.Fatal(err)
	}
	if oldRevisionID != originalRevisionID || oldName != "Legacy patch scan descriptor" ||
		newName != "Scan for operating-system updates" || oldApproval != 1 || newApproval != 1 {
		t.Fatalf("Action revision history old=%q/%d new=%q/%d old_id_preserved=%t",
			oldName, oldApproval, newName, newApproval, oldRevisionID == originalRevisionID)
	}
	var stillPinned string
	if err := db.QueryRow("SELECT action_revision_id FROM instruction_revisions WHERE instruction_id=?", created.InstructionID).Scan(&stillPinned); err != nil {
		t.Fatal(err)
	}
	if stillPinned != originalRevisionID {
		t.Fatalf("existing Instruction pin changed from %q to %q", originalRevisionID, stillPinned)
	}
}

func TestInstructionDispatchRejectsUnimplementedAndUnsupportedActionTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	for _, device := range []struct{ id, os string }{
		{"action-linux", "linux"},
		{"action-windows", "windows"},
		{"action-macos", "macos"},
		{"action-unknown", ""},
	} {
		insertTargetTestDevice(t, db, device.id, "approved", "")
		setTargetTestOSFamily(t, db, device.id, device.os)
	}
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: 60}))

	createInstruction := func(name, action string) string {
		t.Helper()
		raw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
			`{"name":"`+name+`","action":"`+action+`","payload":{}}`, http.StatusCreated)
		var result struct {
			InstructionID string `json:"instruction_id"`
		}
		if err := json.Unmarshal(raw, &result); err != nil || result.InstructionID == "" {
			t.Fatalf("create %s Instruction: id=%q err=%v", action, result.InstructionID, err)
		}
		return result.InstructionID
	}
	dispatch := func(instructionID string, expectedStatus int, devices ...string) []byte {
		t.Helper()
		body, err := json.Marshal(map[string]any{"revision_number": 1, "device_ids": devices})
		if err != nil { t.Fatal(err) }
		return performRequest(t, handler, http.MethodPost,
			"/api/v1/instructions/"+instructionID+"/dispatch", "admin-test-token", string(body), expectedStatus)
	}

	patchInstruction := createInstruction("Linux patch scan", "patch.scan")
	unsupported := dispatch(patchInstruction, http.StatusConflict, "action-linux", "action-windows", "action-unknown")
	var rejected struct {
		Error   string                   `json:"error"`
		Action  string                   `json:"action"`
		Targets []unsupportedActionTarget `json:"unsupported_targets"`
	}
	if err := json.Unmarshal(unsupported, &rejected); err != nil { t.Fatal(err) }
	unsupportedByID := make(map[string]string, len(rejected.Targets))
	for _, target := range rejected.Targets {
		unsupportedByID[target.DeviceID] = target.OSFamily
	}
	if rejected.Error != "unsupported_target_platforms" || rejected.Action != "patch.scan" ||
		len(unsupportedByID) != 2 || unsupportedByID["action-windows"] != "windows" {
		t.Fatalf("unsupported target response = %+v", rejected)
	}
	if osFamily, ok := unsupportedByID["action-unknown"]; !ok || osFamily != "" {
		t.Fatalf("unknown OS family was not rejected: %+v", rejected.Targets)
	}
	dispatch(patchInstruction, http.StatusAccepted, "action-linux")

	rebootInstruction := createInstruction("Unsupported reboot", "device.reboot")
	reboot := dispatch(rebootInstruction, http.StatusConflict, "action-linux")
	var rebootRejected struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(reboot, &rebootRejected); err != nil { t.Fatal(err) }
	if rebootRejected.Error != "action_not_implemented" {
		t.Fatalf("unimplemented reboot response=%+v", rebootRejected)
	}

	inventoryInstruction := createInstruction("Mac inventory refresh", "inventory.refresh")
	dispatch(inventoryInstruction, http.StatusAccepted, "action-macos")

	mismatchedInstruction := createInstruction("Mismatched Action pin", "inventory.refresh")
	if _, err := db.Exec(`UPDATE instruction_revisions SET action_revision_id=(
		SELECT id FROM action_revisions WHERE action_id='device.reboot' AND revision_number=1
	) WHERE instruction_id=?`, mismatchedInstruction); err != nil {
		t.Fatal(err)
	}
	mismatched := dispatch(mismatchedInstruction, http.StatusInternalServerError, "action-linux")
	var mismatchResponse struct { Error string `json:"error"` }
	if err := json.Unmarshal(mismatched, &mismatchResponse); err != nil { t.Fatal(err) }
	if mismatchResponse.Error != "action_dispatch_validation_failed" {
		t.Fatalf("mismatched Action revision response=%+v", mismatchResponse)
	}

	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil { t.Fatal(err) }
	if jobs != 2 {
		t.Fatalf("created execution jobs=%d, want only supported patch and inventory dispatches", jobs)
	}
}

func TestGenericJobAPIUsesActionDispatchEligibility(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "legacy-job-linux", "approved", "")
	insertTargetTestDevice(t, db, "legacy-job-windows", "approved", "")
	setTargetTestOSFamily(t, db, "legacy-job-linux", "linux")
	setTargetTestOSFamily(t, db, "legacy-job-windows", "windows")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	mixed := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"patch.scan","device_ids":["legacy-job-linux","legacy-job-windows"],"payload":{}}`,
		http.StatusConflict)
	var rejected struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(mixed, &rejected); err != nil { t.Fatal(err) }
	if rejected.Error != "unsupported_target_platforms" {
		t.Fatalf("legacy Job mixed-platform response=%+v", rejected)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"patch.scan","device_ids":["legacy-job-linux"],"payload":{}}`, http.StatusAccepted)
	unimplemented := performRequest(t, handler, http.MethodPost, "/api/v1/jobs", "admin-test-token",
		`{"action":"device.reboot","device_ids":["legacy-job-linux"],"payload":{}}`, http.StatusConflict)
	if err := json.Unmarshal(unimplemented, &rejected); err != nil { t.Fatal(err) }
	if rejected.Error != "action_not_implemented" {
		t.Fatalf("legacy Job unimplemented-action response=%+v", rejected)
	}
	var jobs int
	if err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil { t.Fatal(err) }
	if jobs != 1 {
		t.Fatalf("legacy Job API persisted %d jobs, want only supported Linux patch scan", jobs)
	}
}

func TestLegacyDarwinActionRevisionStillMatchesMacOSEnrollment(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "legacy-macos-device", "approved", "")
	setTargetTestOSFamily(t, db, "legacy-macos-device", "macos")
	if _, err := db.Exec(`UPDATE action_revisions SET supported_platforms_json='["linux","windows","darwin"]'
		WHERE action_id='inventory.refresh' AND revision_number=1`); err != nil {
		t.Fatal(err)
	}
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token", onlineGrace: 60}))
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/instructions", "admin-test-token",
		`{"name":"Legacy macOS inventory","action":"inventory.refresh","payload":{}}`, http.StatusCreated)
	var created struct { InstructionID string `json:"instruction_id"` }
	if err := json.Unmarshal(raw, &created); err != nil || created.InstructionID == "" {
		t.Fatalf("create legacy pinned Instruction: id=%q err=%v", created.InstructionID, err)
	}
	body, err := json.Marshal(map[string]any{"revision_number": 1, "device_ids": []string{"legacy-macos-device"}})
	if err != nil { t.Fatal(err) }
	performRequest(t, handler, http.MethodPost, "/api/v1/instructions/"+created.InstructionID+"/dispatch",
		"admin-test-token", string(body), http.StatusAccepted)
}

func TestActionCatalogEndpointsRequireAdminAndRejectUnknownActions(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	performRequest(t, handler, http.MethodGet, "/api/v1/actions", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/actions/not-a-real-action", "admin-test-token", "", http.StatusNotFound)
}

func TestActionCatalogMigrationIsIdempotent(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("repeat server schema initialization: %v", err)
	}
	var actions, revisions, schemaVersion int
	if err := db.QueryRow("SELECT count(*) FROM actions").Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM action_revisions").Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&schemaVersion); err != nil {
		t.Fatal(err)
	}
	if actions != len(builtInActionDescriptors) || revisions != len(builtInActionDescriptors) || schemaVersion < 26 {
		t.Fatalf("repeat migration actions=%d revisions=%d schema=%d; want %d/%d/at least 26", actions, revisions, schemaVersion, len(builtInActionDescriptors), len(builtInActionDescriptors))
	}
	rows, err := db.Query("PRAGMA table_info(instruction_revisions)")
	if err != nil { t.Fatal(err) }
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		if name == "action_revision_id" { found = true }
	}
	if err := rows.Err(); err != nil { rows.Close(); t.Fatal(err) }
	if err := rows.Close(); err != nil { t.Fatal(err) }
	if !found {
		t.Fatal("instruction_revisions.action_revision_id is absent")
	}
}
