package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	defaultInstructionExecutionPageSize = 25
	maxInstructionExecutionPageSize     = 100
)

// instructionExecutionRecord identifies one device-scoped invocation of a
// revision-pinned Question, Action or generic Instruction. Task steps retain
// their child object/revision here and link to the parent Task run.
type instructionExecutionRecord struct {
	SourceType           string
	SourceID             string
	SourceRevisionID     string
	SourceRevisionNumber int64
	DeploymentID         string
	TaskRunID            string
	TaskStepNumber       int64
	JobID                string
	DeviceIDs            []string
	ActionID             string
	ActionRevisionID     string
	CreatedBy            string
}

// migrateInstructionExecutions creates the common per-device execution
// registry and indexes existing first-class dispatch records without changing
// the existing Job, target, cancellation or result state.
func migrateInstructionExecutions(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS instruction_executions (
			id TEXT PRIMARY KEY,
			source_type TEXT NOT NULL CHECK(source_type IN ('instruction','question','action')),
			source_id TEXT NOT NULL,
			source_revision_id TEXT NOT NULL,
			source_revision_number INTEGER NOT NULL CHECK(source_revision_number>0),
			deployment_id TEXT REFERENCES deployments(id) ON DELETE RESTRICT,
			task_run_id TEXT REFERENCES task_runs(id) ON DELETE RESTRICT,
			task_step_number INTEGER CHECK(task_step_number IS NULL OR task_step_number>0),
			job_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			action_id TEXT NOT NULL,
			action_revision_id TEXT NOT NULL REFERENCES action_revisions(id) ON DELETE RESTRICT,
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(job_id,device_id),
			CHECK((task_run_id IS NULL AND task_step_number IS NULL) OR
				(task_run_id IS NOT NULL AND task_step_number IS NOT NULL))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_executions_created
			ON instruction_executions(created_at DESC,id)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_executions_source
			ON instruction_executions(source_type,source_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_executions_deployment
			ON instruction_executions(deployment_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_executions_task_step
			ON instruction_executions(task_run_id,device_id,task_step_number)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_executions_device
			ON instruction_executions(device_id,created_at DESC)`,
		`CREATE TRIGGER IF NOT EXISTS trg_instruction_executions_immutable_update
			BEFORE UPDATE ON instruction_executions
			BEGIN SELECT RAISE(ABORT, 'instruction executions are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_instruction_executions_immutable_delete
			BEFORE DELETE ON instruction_executions
			BEGIN SELECT RAISE(ABORT, 'instruction executions are immutable'); END`,
		// Task steps are inserted before Question dispatches so a Task Question
		// keeps its parent run/step relationship in this canonical index.
		`INSERT OR IGNORE INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			deployment_id,task_run_id,task_step_number,job_id,device_id,
			action_id,action_revision_id,created_by,created_at
		)
		SELECT 'legacy-'||st.job_id||'-'||replace(st.device_id,'-',''),
			st.step_type,
			CASE WHEN st.step_type='question' THEN qr.question_id ELSE ar.action_id END,
			CASE WHEN st.step_type='question' THEN st.question_revision_id ELSE st.action_revision_id END,
			CASE WHEN st.step_type='question' THEN qr.revision_number ELSE ar.revision_number END,
			tr.deployment_id,st.run_id,st.step_number,st.job_id,st.device_id,
			j.action,
			CASE WHEN st.step_type='question' THEN qd.refresh_action_revision_id ELSE st.action_revision_id END,
			tr.created_by,st.created_at
		FROM task_run_steps st
		JOIN task_runs tr ON tr.id=st.run_id
		JOIN job_targets jt ON jt.job_id=st.job_id AND jt.device_id=st.device_id
		JOIN jobs j ON j.id=st.job_id
		LEFT JOIN question_revisions qr ON qr.id=st.question_revision_id
		LEFT JOIN action_revisions ar ON ar.id=st.action_revision_id
		LEFT JOIN question_dispatches qd ON qd.job_id=st.job_id
		WHERE st.job_id IS NOT NULL
			AND ((st.step_type='question' AND qr.id IS NOT NULL AND qd.refresh_action_revision_id IS NOT NULL)
				OR (st.step_type='action' AND ar.id IS NOT NULL))`,
		`INSERT OR IGNORE INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			deployment_id,job_id,device_id,action_id,action_revision_id,created_by,created_at
		)
		SELECT 'legacy-'||ad.job_id||'-'||replace(jt.device_id,'-',''),
			'action',ad.action_id,ad.action_revision_id,ad.revision_number,
			ad.deployment_id,ad.job_id,jt.device_id,j.action,ad.action_revision_id,
			ad.created_by,ad.created_at
		FROM action_deployment_dispatches ad
		JOIN jobs j ON j.id=ad.job_id
		JOIN job_targets jt ON jt.job_id=ad.job_id`,
		`INSERT OR IGNORE INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			deployment_id,job_id,device_id,action_id,action_revision_id,created_by,created_at
		)
		SELECT 'legacy-'||qd.job_id||'-'||replace(jt.device_id,'-',''),
			'question',qd.question_id,qd.question_revision_id,qd.revision_number,
			qdd.deployment_id,qd.job_id,jt.device_id,j.action,qd.refresh_action_revision_id,
			qd.created_by,qd.created_at
		FROM question_dispatches qd
		JOIN jobs j ON j.id=qd.job_id
		JOIN job_targets jt ON jt.job_id=qd.job_id
		LEFT JOIN question_deployment_dispatches qdd ON qdd.question_dispatch_id=qd.id
		WHERE NOT EXISTS(SELECT 1 FROM task_run_steps st WHERE st.job_id=qd.job_id)`,
		`INSERT OR IGNORE INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			job_id,device_id,action_id,action_revision_id,created_by,created_at
		)
		SELECT 'legacy-'||d.job_id||'-'||replace(jt.device_id,'-',''),
			'instruction',d.instruction_id,d.revision_id,ir.revision_number,
			d.job_id,jt.device_id,j.action,ir.action_revision_id,d.created_by,d.dispatched_at
		FROM instruction_dispatches d
		JOIN instruction_revisions ir ON ir.instruction_id=d.instruction_id AND ir.id=d.revision_id
		JOIN jobs j ON j.id=d.job_id
		JOIN job_targets jt ON jt.job_id=d.job_id
		WHERE ir.action_revision_id IS NOT NULL`,
		-- Legacy direct Jobs predate a first-class Action/Deployment link. Recover
		-- the most recent catalog revision available for the Job's registered
		-- action; explicit typed dispatches above take precedence via NOT EXISTS.
		`INSERT OR IGNORE INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			job_id,device_id,action_id,action_revision_id,created_by,created_at
		)
		SELECT 'legacy-'||j.id||'-'||replace(jt.device_id,'-',''),
			'action',j.action,ar.id,ar.revision_number,
			j.id,jt.device_id,j.action,ar.id,'',j.created_at
		FROM jobs j
		JOIN job_targets jt ON jt.job_id=j.id
		JOIN action_revisions ar ON ar.id=(
			SELECT candidate.id FROM action_revisions candidate
			WHERE candidate.action_id=j.action
			ORDER BY candidate.revision_number DESC LIMIT 1
		)
		WHERE NOT EXISTS(
			SELECT 1 FROM instruction_executions ie
			WHERE ie.job_id=j.id AND ie.device_id=jt.device_id
		)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (38)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize common instruction execution schema: %w", err)
		}
	}
	return nil
}

// recordInstructionExecutionTargets writes one immutable invocation per Job
// target in the same SQL transaction as the source dispatch and NATS outbox.
func recordInstructionExecutionTargets(ctx context.Context, tx *sql.Tx, record instructionExecutionRecord) error {
	if (record.SourceType != "instruction" && record.SourceType != "question" && record.SourceType != "action") ||
		strings.TrimSpace(record.SourceID) == "" ||
		strings.TrimSpace(record.SourceRevisionID) == "" ||
		record.SourceRevisionNumber < 1 ||
		strings.TrimSpace(record.JobID) == "" ||
		strings.TrimSpace(record.ActionID) == "" ||
		strings.TrimSpace(record.ActionRevisionID) == "" ||
		len(record.DeviceIDs) == 0 {
		return errors.New("instruction execution identity or revision is invalid")
	}
	if (record.TaskRunID == "") != (record.TaskStepNumber == 0) {
		return errors.New("Task instruction execution requires both run ID and positive step number")
	}
	var deploymentID, taskRunID, taskStepNumber any
	if record.DeploymentID != "" {
		deploymentID = record.DeploymentID
	}
	if record.TaskRunID != "" {
		taskRunID = record.TaskRunID
		taskStepNumber = record.TaskStepNumber
	}
	for _, deviceID := range record.DeviceIDs {
		if strings.TrimSpace(deviceID) == "" {
			return errors.New("instruction execution device ID is empty")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_executions(
			id,source_type,source_id,source_revision_id,source_revision_number,
			deployment_id,task_run_id,task_step_number,job_id,device_id,
			action_id,action_revision_id,created_by
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			uuid(), record.SourceType, record.SourceID, record.SourceRevisionID,
			record.SourceRevisionNumber, deploymentID, taskRunID, taskStepNumber,
			record.JobID, deviceID, record.ActionID, record.ActionRevisionID, record.CreatedBy); err != nil {
			return fmt.Errorf("record %s instruction execution for device %s: %w", record.SourceType, deviceID, err)
		}
	}
	return nil
}

const instructionExecutionSelect = `SELECT
	ie.id,ie.source_type,ie.source_id,
	COALESCE(CASE ie.source_type
		WHEN 'instruction' THEN i.name
		WHEN 'question' THEN q.name
		WHEN 'action' THEN ar.name
	END,''),
	ie.source_revision_id,ie.source_revision_number,
	ie.deployment_id,ie.task_run_id,ie.task_step_number,
	tr.task_id,tr.task_revision_id,tr.revision_number,
	ie.job_id,j.action,ie.action_revision_id,ie.device_id,COALESCE(d.hostname,''),
	COALESCE(NULLIF(d.merged_into,''),ie.device_id),COALESCE(jt.status,cjt.status,'merged'),j.status,
	COALESCE(jt.result,cjt.result),COALESCE(jt.error,cjt.error),ie.created_at,COALESCE(jt.updated_at,cjt.updated_at,ie.created_at),qda.result_json
	FROM instruction_executions ie
	JOIN jobs j ON j.id=ie.job_id
	LEFT JOIN job_targets jt ON jt.job_id=ie.job_id AND jt.device_id=ie.device_id
	JOIN devices d ON d.id=ie.device_id
	LEFT JOIN devices cd ON cd.id=COALESCE(NULLIF(d.merged_into,''),d.id)
	LEFT JOIN job_targets cjt ON cjt.job_id=ie.job_id AND cjt.device_id=cd.id
	LEFT JOIN instructions i ON ie.source_type='instruction' AND i.id=ie.source_id
	LEFT JOIN questions q ON ie.source_type='question' AND q.id=ie.source_id
	LEFT JOIN action_revisions ar ON ie.source_type='action' AND ar.id=ie.source_revision_id
	LEFT JOIN task_runs tr ON tr.id=ie.task_run_id
	LEFT JOIN question_dispatches qd ON ie.source_type='question' AND qd.job_id=ie.job_id
	LEFT JOIN question_dispatch_answers qda ON qda.dispatch_id=qd.id AND qda.device_id=ie.device_id`

// readInstructionExecutionRows returns bounded, structured per-device results
// from the common execution registry. Job targets remain the transitional
// result store; the API shape is independent of the authoring object type.
func readInstructionExecutionRows(ctx context.Context, db *sql.DB, where string, args []any, limit, offset int) ([]map[string]any, error) {
	query := instructionExecutionSelect + " WHERE " + where + " ORDER BY ie.created_at DESC,ie.id LIMIT ? OFFSET ?"
	queryArgs := append(append([]any(nil), args...), limit, offset)
	rows, err := db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]map[string]any, 0, limit)
	for rows.Next() {
		var id, sourceType, sourceID, sourceName, sourceRevisionID string
		var sourceRevisionNumber int64
		var deploymentID, taskRunID sql.NullString
		var taskStepNumber sql.NullInt64
		var taskID, taskRevisionID sql.NullString
		var taskRevisionNumber sql.NullInt64
		var jobID, actionID, actionRevisionID, deviceID, hostname, canonicalDeviceID string
		var targetStatus, jobStatus, createdAt, updatedAt string
		var resultJSON, errorText, questionAnswer sql.NullString
		if err := rows.Scan(
			&id, &sourceType, &sourceID, &sourceName, &sourceRevisionID, &sourceRevisionNumber,
			&deploymentID, &taskRunID, &taskStepNumber,
			&taskID, &taskRevisionID, &taskRevisionNumber,
			&jobID, &actionID, &actionRevisionID, &deviceID, &hostname, &canonicalDeviceID,
			&targetStatus, &jobStatus, &resultJSON, &errorText, &createdAt, &updatedAt, &questionAnswer,
		); err != nil {
			return nil, err
		}
		var resultValue, answerValue any
		hasResult := resultJSON.Valid && strings.TrimSpace(resultJSON.String) != ""
		if hasResult {
			if !json.Valid([]byte(resultJSON.String)) {
				return nil, errors.New("stored instruction execution result is invalid JSON")
			}
			resultValue = json.RawMessage(resultJSON.String)
		}
		if questionAnswer.Valid && strings.TrimSpace(questionAnswer.String) != "" {
			if !json.Valid([]byte(questionAnswer.String)) {
				return nil, errors.New("stored Question answer is invalid JSON")
			}
			answerValue = json.RawMessage(questionAnswer.String)
		}
		item := map[string]any{
			"id": id, "source_type": sourceType, "source_id": sourceID, "source_name": sourceName,
			"source_revision_id": sourceRevisionID, "source_revision_number": sourceRevisionNumber,
			"deployment_id": nil, "task_run_id": nil, "task_step_number": nil,
			"job_id": jobID, "action": actionID, "action_revision_id": actionRevisionID,
			"device_id": deviceID, "canonical_device_id": canonicalDeviceID, "hostname": hostname, "status": targetStatus,
			"job_status": jobStatus, "result": resultValue, "has_result": hasResult,
			"question_answer": answerValue, "error": errorText.String,
			"created_at": createdAt, "updated_at": updatedAt,
		}
		if deploymentID.Valid {
			item["deployment_id"] = deploymentID.String
		}
		if taskRunID.Valid {
			item["task_run_id"] = taskRunID.String
			item["task"] = map[string]any{
				"id": taskID.String, "revision_id": taskRevisionID.String,
				"revision_number": taskRevisionNumber.Int64,
			}
		}
		if taskStepNumber.Valid {
			item["task_step_number"] = taskStepNumber.Int64
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// listInstructionExecutions returns a unified, paginated per-device execution
// and result view across Questions, Actions, Task steps and Instructions.
func (s *Server) listInstructionExecutions(w http.ResponseWriter, r *http.Request) {
	page, err := positivePageParameter(r, "page", 1, int(^uint(0)>>1))
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	pageSize, err := positivePageParameter(r, "page_size", defaultInstructionExecutionPageSize, maxInstructionExecutionPageSize)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "maximum": maxInstructionExecutionPageSize})
		return
	}
	maxInt := int(^uint(0) >> 1)
	if page-1 > maxInt/pageSize {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}

	clauses := []string{"1=1"}
	args := make([]any, 0, 5)
	for _, filter := range []struct {
		name string
		column string
		max int
	}{
		{name: "deployment_id", column: "ie.deployment_id", max: 128},
		{name: "task_run_id", column: "ie.task_run_id", max: 128},
		{name: "device_id", column: "ie.device_id", max: 128},
		{name: "source_id", column: "ie.source_id", max: 128},
	} {
		value := strings.TrimSpace(r.URL.Query().Get(filter.name))
		if value == "" {
			continue
		}
		if len(value) > filter.max {
			write(w, http.StatusBadRequest, response{"error": "invalid_" + filter.name})
			return
		}
		clauses = append(clauses, filter.column+"=?")
		args = append(args, value)
	}
	sourceType := strings.TrimSpace(r.URL.Query().Get("source_type"))
	if sourceType != "" {
		if sourceType != "instruction" && sourceType != "question" && sourceType != "action" {
			write(w, http.StatusBadRequest, response{"error": "invalid_source_type"})
			return
		}
		clauses = append(clauses, "ie.source_type=?")
		args = append(args, sourceType)
	}
	where := strings.Join(clauses, " AND ")
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM instruction_executions ie WHERE "+where, args...).Scan(&total); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_execution_count_failed"})
		return
	}
	offset := (page - 1) * pageSize
	items, err := readInstructionExecutionRows(r.Context(), s.db, where, args, pageSize, offset)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_execution_list_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"items": items, "count": len(items), "total": total,
		"page": page, "page_size": pageSize, "has_more": offset+len(items) < total,
	})
}

// getInstructionExecution returns one immutable invocation with its current
// per-device outcome and any immutable Question answer captured from the Job.
func (s *Server) getInstructionExecution(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || len(id) > 128 {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_execution_id"})
		return
	}
	items, err := readInstructionExecutionRows(r.Context(), s.db, "ie.id=?", []any{id}, 1, 0)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_execution_read_failed"})
		return
	}
	if len(items) == 0 {
		write(w, http.StatusNotFound, response{"error": "instruction_execution_not_found"})
		return
	}
	write(w, http.StatusOK, response{"execution": items[0]})
}
