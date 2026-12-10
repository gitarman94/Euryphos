package main

import (
	"context"
	"fmt"
	"testing"
)

func TestInstructionJobMaterializerIsAtomicAndSnapshotsResolvedTargets(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	ctx := context.Background()
	const deviceID = "materializer-device"
	insertTargetTestDevice(t, db, deviceID, "approved", "")
	setTargetTestOSFamily(t, db, deviceID, "linux")
	groupID := insertTargetTestGroup(t, db, "Materializer group", "static")

	actionRevisionID, err := latestActionRevisionID(ctx, db, "inventory.refresh")
	if err != nil || actionRevisionID == "" {
		t.Fatalf("load pinned inventory Action revision: revision=%q err=%v", actionRevisionID, err)
	}
	resolution := deviceTargetResolution{
		DeviceIDs: []string{deviceID},
		Groups:    []deviceTargetGroupSnapshot{{ID: groupID, Name: "Materializer group"}},
		Sources: map[string][]deviceTargetSource{
			deviceID: {
				{Type: "direct", ID: deviceID},
				{Type: "group", ID: fmt.Sprint(groupID), Name: "Materializer group"},
			},
		},
	}

	// Force a typed-source failure after the helper has inserted the Job,
	// device target and source snapshot. The caller owns the transaction and
	// must be able to roll back every row as one unit.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = materializeInstructionJob(ctx, tx, instructionJobMaterialization{
		JobID: "materializer-rollback-job", ActionID: "inventory.refresh",
		Payload: `{}`, Resolution: &resolution,
		Execution: instructionExecutionRecord{
			SourceType: "policy", SourceID: "policy-id", SourceRevisionID: "policy-revision",
			SourceRevisionNumber: 1, ActionRevisionID: actionRevisionID,
		},
	})
	if err == nil {
		_ = tx.Rollback()
		t.Fatal("invalid typed instruction source unexpectedly materialized")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback partial materialization: %v", err)
	}
	for _, item := range []struct {
		query string
		args  []any
	}{
		{"SELECT count(*) FROM jobs WHERE id=?", []any{"materializer-rollback-job"}},
		{"SELECT count(*) FROM job_targets WHERE job_id=?", []any{"materializer-rollback-job"}},
		{"SELECT count(*) FROM job_target_sources WHERE job_id=?", []any{"materializer-rollback-job"}},
		{"SELECT count(*) FROM instruction_executions WHERE job_id=?", []any{"materializer-rollback-job"}},
	} {
		var count int
		if err := db.QueryRowContext(ctx, item.query, item.args...).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial materialization survived transaction rollback: query=%q count=%d err=%v", item.query, count, err)
		}
	}

	// A valid typed invocation must create the Job, all frozen provenance and
	// its per-device common execution record using that exact Action revision.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	jobID, err := materializeInstructionJob(ctx, tx, instructionJobMaterialization{
		JobID: "materializer-success-job", ActionID: "inventory.refresh",
		Payload: `{}`, Resolution: &resolution,
		Execution: instructionExecutionRecord{
			SourceType: "action", SourceID: "inventory.refresh",
			SourceRevisionID: actionRevisionID, SourceRevisionNumber: 1,
			ActionRevisionID: actionRevisionID, CreatedBy: "materializer-test",
		},
	})
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("materialize valid instruction Job: %v", err)
	}
	if jobID != "materializer-success-job" {
		_ = tx.Rollback()
		t.Fatalf("materializer Job ID=%q", jobID)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit valid instruction materialization: %v", err)
	}

	var action, payload string
	if err := db.QueryRowContext(ctx, "SELECT action,payload FROM jobs WHERE id=?", jobID).Scan(&action, &payload); err != nil {
		t.Fatal(err)
	}
	if action != "inventory.refresh" || payload != `{}` {
		t.Fatalf("materialized Job action/payload=%q/%q", action, payload)
	}
	var targetCount, sourceCount, groupCount, executionCount int
	for _, item := range []struct {
		query string
		dst   *int
	}{
		{"SELECT count(*) FROM job_targets WHERE job_id=?", &targetCount},
		{"SELECT count(*) FROM job_target_sources WHERE job_id=?", &sourceCount},
		{"SELECT count(*) FROM job_group_targets WHERE job_id=?", &groupCount},
		{"SELECT count(*) FROM instruction_executions WHERE job_id=?", &executionCount},
	} {
		if err := db.QueryRowContext(ctx, item.query, jobID).Scan(item.dst); err != nil {
			t.Fatal(err)
		}
	}
	if targetCount != 1 || sourceCount != 2 || groupCount != 1 || executionCount != 1 {
		t.Fatalf("materializer target/provenance/group/execution counts=%d/%d/%d/%d",
			targetCount, sourceCount, groupCount, executionCount)
	}
	var sourceType, sourceID, sourceRevisionID, storedActionRevisionID, storedDeviceID string
	if err := db.QueryRowContext(ctx, `SELECT source_type,source_id,source_revision_id,
		action_revision_id,device_id FROM instruction_executions WHERE job_id=?`, jobID).
		Scan(&sourceType, &sourceID, &sourceRevisionID, &storedActionRevisionID, &storedDeviceID); err != nil {
		t.Fatal(err)
	}
	if sourceType != "action" || sourceID != "inventory.refresh" ||
		sourceRevisionID != actionRevisionID || storedActionRevisionID != actionRevisionID ||
		storedDeviceID != deviceID {
		t.Fatalf("materialized typed execution source/revision/action/device=%q/%q/%q/%q/%q",
			sourceType, sourceID, sourceRevisionID, storedActionRevisionID, storedDeviceID)
	}
}
