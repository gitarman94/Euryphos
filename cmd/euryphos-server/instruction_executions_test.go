package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestInstructionExecutionMigrationBackfillsHistoricalDispatchesAndIsIdempotent(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	insertTargetTestDevice(t, db, "execution-backfill-device", "approved", "")
	setTargetTestOSFamily(t, db, "execution-backfill-device", "linux")
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))

	created := performRequest(t, handler, http.MethodPost, "/api/v1/instructions",
		"admin-test-token", `{"name":"Backfill test","action":"inventory.refresh","payload":{}}`,
		http.StatusCreated)
	instructionID := readJSONText(t, created, "instruction_id")
	revisionID := readJSONText(t, created, "revision_id")
	dispatched := performRequest(t, handler, http.MethodPost,
		"/api/v1/instructions/"+instructionID+"/dispatch", "admin-test-token",
		`{"revision_number":1,"device_ids":["execution-backfill-device"]}`, http.StatusAccepted)
	jobID := readJSONText(t, dispatched, "job_id")

	if _, err := db.Exec("DROP TABLE instruction_executions"); err != nil {
		t.Fatalf("drop schema-v38 registry to simulate a pre-migration database: %v", err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version=38"); err != nil {
		t.Fatalf("remove schema-v38 marker: %v", err)
	}
	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("reapply schema migration with historical dispatches: %v", err)
	}

	var count int
	var sourceType, sourceID, sourceRevisionID, storedJobID, storedDeviceID string
	var revisionNumber int64
	if err := db.QueryRow(`SELECT count(*) FROM instruction_executions`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("backfilled execution count=%d err=%v", count, err)
	}
	if err := db.QueryRow(`SELECT source_type,source_id,source_revision_id,source_revision_number,
		job_id,device_id FROM instruction_executions`).Scan(
		&sourceType, &sourceID, &sourceRevisionID, &revisionNumber, &storedJobID, &storedDeviceID); err != nil {
		t.Fatal(err)
	}
	if sourceType != "instruction" || sourceID != instructionID || sourceRevisionID != revisionID ||
		revisionNumber != 1 || storedJobID != jobID || storedDeviceID != "execution-backfill-device" {
		t.Fatalf("backfilled execution source/revision/target=%q/%q/%q/%d/%q/%q",
			sourceType, sourceID, sourceRevisionID, revisionNumber, storedJobID, storedDeviceID)
	}
	if _, err := db.Exec("UPDATE instruction_executions SET source_revision_number=2"); err == nil {
		t.Fatal("common instruction execution record update was not blocked")
	}
	if _, err := db.Exec("DELETE FROM instruction_executions"); err == nil {
		t.Fatal("common instruction execution record deletion was not blocked")
	}

	if err := migrate(context.Background(), db); err != nil {
		t.Fatalf("idempotent second migration: %v", err)
	}
	if err := db.QueryRow("SELECT count(*) FROM instruction_executions").Scan(&count); err != nil || count != 1 {
		t.Fatalf("second migration duplicated historical execution: count=%d err=%v", count, err)
	}

	list := performRequest(t, handler, http.MethodGet,
		"/api/v1/instruction-executions?source_type=instruction&source_id="+instructionID,
		"admin-test-token", "", http.StatusOK)
	var page struct {
		Total int `json:"total"`
		Items []struct {
			SourceType string `json:"source_type"`
			SourceID string `json:"source_id"`
			RevisionID string `json:"source_revision_id"`
			RevisionNumber int64 `json:"source_revision_number"`
			DeviceID string `json:"device_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list, &page); err != nil || page.Total != 1 || len(page.Items) != 1 ||
		page.Items[0].SourceType != "instruction" || page.Items[0].SourceID != instructionID ||
		page.Items[0].RevisionID != revisionID || page.Items[0].RevisionNumber != 1 ||
		page.Items[0].DeviceID != "execution-backfill-device" {
		t.Fatalf("backfilled common Results API=%s err=%v", list, err)
	}

	performRequest(t, handler, http.MethodGet, "/api/v1/instruction-executions",
		"", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodGet, "/api/v1/instruction-executions?source_type=policy",
		"admin-test-token", "", http.StatusBadRequest)
}
