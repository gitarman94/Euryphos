package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type taskExecutionStep struct {
	Number             int64
	Type               string
	QuestionRevisionID sql.NullString
	ActionRevisionID   sql.NullString
	ActionPayload      string
}

type taskExecutionValidationError struct {
	Code   string
	Reason string
}

func (e *taskExecutionValidationError) Error() string { return e.Code }

// validTaskPayloadObject accepts an omitted payload or a JSON object.
func validTaskPayloadObject(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	if !json.Valid(raw) {
		return false
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	return payload != nil
}

// normalizeTaskActionPayload reuses the Job payload contract and refuses
// parameters for Actions that do not yet define a typed payload.
func normalizeTaskActionPayload(actionID string, raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if !validTaskPayloadObject(raw) {
		return nil, errors.New("Task Action payload must be a JSON object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if actionID != "service.control" {
		if len(fields) != 0 {
			return nil, errors.New("Task Action does not accept parameters")
		}
		return []byte(`{}`), nil
	}
	var request struct {
		ServiceName string `json:"service_name"`
		Operation   string `json:"operation"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || !validServiceControlPayload(raw) {
		return nil, errors.New("invalid service.control payload")
	}
	normalized, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	return normalized, nil
}

// migrateTaskActionPayload upgrades existing Task step rows with the default
// empty payload while preserving every immutable Task revision.
func migrateTaskActionPayload(ctx context.Context, tx *sql.Tx) error {
	if err := ensureTableColumn(ctx, tx, "task_revision_steps", "action_payload_json",
		`TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(action_payload_json))`); err != nil {
		return fmt.Errorf("add Task Action payload column: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO schema_migrations(version) VALUES (33)"); err != nil {
		return fmt.Errorf("record Task Action payload schema version: %w", err)
	}
	return nil
}

type taskExecutionQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func migrateTaskExecution(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS task_runs (
			id TEXT PRIMARY KEY,
			deployment_id TEXT NOT NULL UNIQUE REFERENCES deployments(id) ON DELETE RESTRICT,
			task_id TEXT NOT NULL,
			task_revision_id TEXT NOT NULL,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			failure_mode TEXT NOT NULL CHECK(failure_mode IN ('stop_on_error','continue_on_failure')),
			status TEXT NOT NULL DEFAULT 'running' CHECK(status IN ('running','completed','completed_with_errors','cancelled','indeterminate')),
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at TEXT,
			FOREIGN KEY(task_id,task_revision_id) REFERENCES task_revisions(task_id,id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_runs_status_created ON task_runs(status,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS task_run_targets (
			run_id TEXT NOT NULL REFERENCES task_runs(id) ON DELETE RESTRICT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE RESTRICT,
			current_step_number INTEGER NOT NULL DEFAULT 0 CHECK(current_step_number>=0),
			current_job_id TEXT REFERENCES jobs(id) ON DELETE RESTRICT,
			status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','running','completed','completed_with_errors','cancelled','indeterminate')),
			had_error INTEGER NOT NULL DEFAULT 0 CHECK(had_error IN (0,1)),
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at TEXT,
			PRIMARY KEY(run_id,device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_run_targets_device ON task_run_targets(device_id,run_id)`,
		`CREATE INDEX IF NOT EXISTS idx_task_run_targets_status ON task_run_targets(run_id,status)`,
		`CREATE TABLE IF NOT EXISTS task_run_steps (
			run_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			step_number INTEGER NOT NULL CHECK(step_number>0),
			step_type TEXT NOT NULL CHECK(step_type IN ('question','action')),
			question_revision_id TEXT REFERENCES question_revisions(id) ON DELETE RESTRICT,
			action_revision_id TEXT REFERENCES action_revisions(id) ON DELETE RESTRICT,
			job_id TEXT UNIQUE REFERENCES jobs(id) ON DELETE RESTRICT,
			status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','failed','cancelled','indeterminate','expired')),
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			finished_at TEXT,
			PRIMARY KEY(run_id,device_id,step_number),
			FOREIGN KEY(run_id,device_id) REFERENCES task_run_targets(run_id,device_id) ON DELETE RESTRICT,
			CHECK((step_type='question' AND question_revision_id IS NOT NULL AND action_revision_id IS NULL) OR
				(step_type='action' AND action_revision_id IS NOT NULL AND question_revision_id IS NULL))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_run_steps_job ON task_run_steps(job_id)`,
		`CREATE INDEX IF NOT EXISTS idx_task_run_steps_history ON task_run_steps(run_id,device_id,step_number)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (32)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize Task execution schema: %w", err)
		}
	}
	return nil
}

func loadTaskExecutionSteps(ctx context.Context, queryer taskExecutionQueryer, revisionID string) ([]taskExecutionStep, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT step_number,step_type,question_revision_id,action_revision_id,
		COALESCE(action_payload_json,'{}') FROM task_revision_steps
		WHERE task_revision_id=? ORDER BY step_number`, revisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	steps := make([]taskExecutionStep, 0)
	for rows.Next() {
		var step taskExecutionStep
		if err := rows.Scan(&step.Number, &step.Type, &step.QuestionRevisionID, &step.ActionRevisionID, &step.ActionPayload); err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(steps) == 0 || len(steps) > maxTaskSteps {
		return nil, errors.New("Task revision has no executable steps or exceeds the step limit")
	}
	return steps, nil
}

func loadDeploymentTargetIDs(ctx context.Context, queryer taskExecutionQueryer, deploymentID string) ([]string, error) {
	rows, err := queryer.QueryContext(ctx, `SELECT DISTINCT COALESCE(NULLIF(d.merged_into,''),d.id)
		FROM deployment_targets dt JOIN devices d ON d.id=dt.device_id
		WHERE dt.deployment_id=? ORDER BY 1`, deploymentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deviceIDs := make([]string, 0)
	for rows.Next() {
		var deviceID string
		if err := rows.Scan(&deviceID); err != nil {
			return nil, err
		}
		deviceIDs = append(deviceIDs, deviceID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(deviceIDs) == 0 {
		return nil, errors.New("Task Deployment has no resolved device targets")
	}
	return deviceIDs, nil
}

// validateTaskExecutionSteps refuses unsupported Question evaluators and
// Actions that need a payload the current Task step contract cannot express.
func validateTaskExecutionSteps(ctx context.Context, tx *sql.Tx, steps []taskExecutionStep, deviceIDs []string) error {
	var refreshRevisionID string
	for _, step := range steps {
		switch step.Type {
		case "question":
			if !step.QuestionRevisionID.Valid || step.ActionRevisionID.Valid {
				return &taskExecutionValidationError{Code: "task_step_revision_invalid", Reason: "Question step revision pin is invalid"}
			}
			var definitionJSON string
			if err := tx.QueryRowContext(ctx, "SELECT definition_json FROM question_revisions WHERE id=?",
				step.QuestionRevisionID.String).Scan(&definitionJSON); err != nil {
				return fmt.Errorf("read pinned Task Question revision: %w", err)
			}
			if _, err := parseInventoryQuestionDefinition(definitionJSON); err != nil {
				return &taskExecutionValidationError{Code: "question_not_executable", Reason: err.Error()}
			}
			if refreshRevisionID == "" {
				var err error
				refreshRevisionID, err = latestActionRevisionID(ctx, tx, "inventory.refresh")
				if err != nil {
					return fmt.Errorf("load inventory refresh Action revision: %w", err)
				}
			}
		case "action":
			if !step.ActionRevisionID.Valid || step.QuestionRevisionID.Valid {
				return &taskExecutionValidationError{Code: "task_step_revision_invalid", Reason: "Action step revision pin is invalid"}
			}
			var actionID string
			if err := tx.QueryRowContext(ctx, "SELECT action_id FROM action_revisions WHERE id=?",
				step.ActionRevisionID.String).Scan(&actionID); err != nil {
				return fmt.Errorf("read pinned Task Action revision: %w", err)
			}
			if !supportedInstructionAction(actionID) {
				return &taskExecutionValidationError{Code: "task_action_not_supported", Reason: "Task Action is not in the supported built-in Action set"}
			}
			if _, err := normalizeTaskActionPayload(actionID, json.RawMessage(step.ActionPayload)); err != nil {
				return &taskExecutionValidationError{Code: "task_action_payload_invalid", Reason: err.Error()}
			}
			if err := validateActionDispatchTargets(ctx, tx, step.ActionRevisionID.String, actionID, deviceIDs); err != nil {
				return err
			}
		default:
			return &taskExecutionValidationError{Code: "task_step_type_invalid", Reason: "Task contains an unsupported step type"}
		}
	}
	if refreshRevisionID != "" {
		if err := validateActionDispatchTargets(ctx, tx, refreshRevisionID, "inventory.refresh", deviceIDs); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) activateTaskDeployment(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_create_failed"})
		return
	}
	defer tx.Rollback()

	var objectType, taskID, taskRevisionID, deploymentStatus string
	var revisionNumber int64
	err = tx.QueryRowContext(ctx, `SELECT object_type,object_id,object_revision_id,revision_number,status
		FROM deployments WHERE id=?`, deploymentID).
		Scan(&objectType, &taskID, &taskRevisionID, &revisionNumber, &deploymentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"})
		return
	}
	if objectType != "task" {
		write(w, http.StatusConflict, response{"error": "deployment_is_not_a_task"})
		return
	}
	var existingRunID string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM task_runs WHERE deployment_id=?", deploymentID).Scan(&existingRunID); err == nil {
		_ = tx.Rollback()
		s.writeTaskRunAccepted(w, http.StatusOK, existingRunID, true)
		return
	} else if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "task_run_lookup_failed"})
		return
	}
	if deploymentStatus != "planned" {
		write(w, http.StatusConflict, response{"error": "deployment_not_activatable"})
		return
	}

	var failureMode string
	if err := tx.QueryRowContext(ctx, "SELECT failure_mode FROM task_revisions WHERE id=? AND task_id=?",
		taskRevisionID, taskID).Scan(&failureMode); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusConflict, response{"error": "task_revision_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "task_revision_read_failed"})
		}
		return
	}
	steps, err := loadTaskExecutionSteps(ctx, tx, taskRevisionID)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "task_revision_not_executable", "reason": err.Error()})
		return
	}
	deviceIDs, err := loadDeploymentTargetIDs(ctx, tx, deploymentID)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "task_deployment_has_no_targets"})
		return
	}
	if err := validateTaskExecutionSteps(ctx, tx, steps, deviceIDs); err != nil {
		var eligibilityErr *actionDispatchEligibilityError
		var validationErr *taskExecutionValidationError
		switch {
		case errors.As(err, &eligibilityErr):
			write(w, http.StatusConflict, response{"error": eligibilityErr.Code, "action": eligibilityErr.Action, "unsupported_targets": eligibilityErr.Targets})
		case errors.As(err, &validationErr):
			write(w, http.StatusConflict, response{"error": validationErr.Code, "reason": validationErr.Reason})
		default:
			write(w, http.StatusInternalServerError, response{"error": "task_execution_validation_failed"})
		}
		return
	}

	runID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_runs(
		id,deployment_id,task_id,task_revision_id,revision_number,failure_mode,status,created_by
	) VALUES(?,?,?,?,?,?,'running',?)`, runID, deploymentID, taskID, taskRevisionID, revisionNumber, failureMode, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_create_failed"})
		return
	}
	for _, deviceID := range deviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO task_run_targets(run_id,device_id,status) VALUES(?,?,'queued')", runID, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_run_target_create_failed"})
			return
		}
	}
	for _, deviceID := range deviceIDs {
		if err := s.startTaskRunStep(ctx, tx, r, runID, deviceID, steps[0]); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_step_dispatch_failed"})
			return
		}
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "task.activated", "success", "task_run", runID,
		map[string]any{"deployment_id": deploymentID, "task_id": taskID, "task_revision_id": taskRevisionID,
			"revision_number": revisionNumber, "failure_mode": failureMode, "target_count": len(deviceIDs),
			"step_count": len(steps)}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_commit_failed"})
		return
	}
	s.writeTaskRunAccepted(w, http.StatusAccepted, runID, false)
}

func (s *Server) writeTaskRunAccepted(w http.ResponseWriter, status int, runID string, alreadyStarted bool) {
	var taskID, taskRevisionID, state string
	var revisionNumber, targetCount, stepCount int64
	err := s.db.QueryRow(`SELECT task_id,task_revision_id,status,revision_number,
		(SELECT COUNT(*) FROM task_run_targets WHERE run_id=task_runs.id),
		(SELECT COUNT(*) FROM task_revision_steps WHERE task_revision_id=task_runs.task_revision_id)
		FROM task_runs WHERE id=?`, runID).Scan(&taskID, &taskRevisionID, &state, &revisionNumber, &targetCount, &stepCount)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_read_failed"})
		return
	}
	write(w, status, response{"task_run_id": runID, "task_id": taskID, "task_revision_id": taskRevisionID,
		"revision_number": revisionNumber, "status": state, "target_count": targetCount,
		"step_count": stepCount, "already_started": alreadyStarted})
}

// startTaskRunStep creates one Job for one device and one pinned Task step.
// Existing Job state and the durable NATS outbox remain the delivery substrate.
func (s *Server) startTaskRunStep(ctx context.Context, tx *sql.Tx, r *http.Request, runID, deviceID string, step taskExecutionStep) error {
	var deploymentID, actorID string
	if err := tx.QueryRowContext(ctx, "SELECT deployment_id,created_by FROM task_runs WHERE id=?", runID).
		Scan(&deploymentID, &actorID); err != nil {
		return fmt.Errorf("read Task run identity: %w", err)
	}
	var jobAction, jobPayload, questionID, questionRevisionID, refreshActionRevisionID, fieldsJSON string
	var sourceID, sourceRevisionID string
	var questionRevisionNumber, sourceRevisionNumber int64
	var actionRevisionID string
	jobPayload = `{}`
	switch step.Type {
	case "question":
		if !step.QuestionRevisionID.Valid {
			return errors.New("Task Question step has no pinned revision")
		}
		questionRevisionID = step.QuestionRevisionID.String
		var definitionJSON string
		if err := tx.QueryRowContext(ctx, `SELECT question_id,revision_number,definition_json
			FROM question_revisions WHERE id=?`, questionRevisionID).
			Scan(&questionID, &questionRevisionNumber, &definitionJSON); err != nil {
			return fmt.Errorf("read Task Question revision: %w", err)
		}
		sourceID, sourceRevisionID, sourceRevisionNumber = questionID, questionRevisionID, questionRevisionNumber
		definition, err := parseInventoryQuestionDefinition(definitionJSON)
		if err != nil {
			return fmt.Errorf("parse Task Question revision: %w", err)
		}
		raw, err := json.Marshal(definition.Fields)
		if err != nil {
			return fmt.Errorf("encode Task Question fields: %w", err)
		}
		fieldsJSON = string(raw)
		jobAction = "inventory.refresh"
		refreshActionRevisionID, err = latestActionRevisionID(ctx, tx, jobAction)
		if err != nil {
			return fmt.Errorf("load Task Question refresh Action revision: %w", err)
		}
	case "action":
		if !step.ActionRevisionID.Valid {
			return errors.New("Task Action step has no pinned revision")
		}
		actionRevisionID = step.ActionRevisionID.String
		if err := tx.QueryRowContext(ctx, "SELECT action_id,revision_number FROM action_revisions WHERE id=?", actionRevisionID).
			Scan(&jobAction, &sourceRevisionNumber); err != nil {
			return fmt.Errorf("read Task Action revision: %w", err)
		}
		sourceID, sourceRevisionID = jobAction, actionRevisionID
		var err error
		var normalized []byte
		normalized, err = normalizeTaskActionPayload(jobAction, json.RawMessage(step.ActionPayload))
		if err != nil {
			return fmt.Errorf("validate Task Action payload: %w", err)
		}
		jobPayload = string(normalized)
	default:
		return errors.New("unsupported Task step type")
	}

	jobID := uuid()
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", jobID, jobAction, jobPayload); err != nil {
		return fmt.Errorf("create Task step Job: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
		return fmt.Errorf("create Task step Job target: %w", err)
	}
	if err := insertDeploymentJobTargetSources(ctx, tx, jobID, deploymentID, deviceID); err != nil {
		return fmt.Errorf("copy Task step target provenance: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO job_group_targets(job_id,group_id,group_name)
		SELECT ?,CAST(s.source_id AS INTEGER),s.source_name
		FROM deployment_target_sources s JOIN devices d ON d.id=s.device_id
		WHERE s.deployment_id=? AND COALESCE(NULLIF(d.merged_into,''),d.id)=?
			AND s.source_type='group'`, jobID, deploymentID, deviceID); err != nil {
		return fmt.Errorf("copy Task step group snapshot: %w", err)
	}
	if step.Type == "question" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO question_dispatches(
			id,question_id,question_revision_id,revision_number,refresh_action_revision_id,
			job_id,fields_json,created_by
		) VALUES(?,?,?,?,?,?,?,?)`, uuid(), questionID, questionRevisionID, questionRevisionNumber,
			refreshActionRevisionID, jobID, fieldsJSON, actorID); err != nil {
			return fmt.Errorf("record Task Question dispatch: %w", err)
		}
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, s.serverNowUTC()); err != nil {
		return fmt.Errorf("enqueue Task step Job notification: %w", err)
	}
	var questionPin, actionPin any
	if step.Type == "question" {
		questionPin = questionRevisionID
	} else {
		actionPin = actionRevisionID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_run_steps(
		run_id,device_id,step_number,step_type,question_revision_id,action_revision_id,job_id,status
	) VALUES(?,?,?,?,?,?,?,'queued')`, runID, deviceID, step.Number, step.Type, questionPin, actionPin, jobID); err != nil {
		return fmt.Errorf("record Task run step: %w", err)
	}
	executionActionRevisionID := actionRevisionID
	if step.Type == "question" {
		executionActionRevisionID = refreshActionRevisionID
	}
	if err := recordInstructionExecutionTargets(ctx, tx, instructionExecutionRecord{
		SourceType: step.Type, SourceID: sourceID, SourceRevisionID: sourceRevisionID,
		SourceRevisionNumber: sourceRevisionNumber, DeploymentID: deploymentID,
		TaskRunID: runID, TaskStepNumber: step.Number, JobID: jobID,
		DeviceIDs: []string{deviceID}, ActionID: jobAction,
		ActionRevisionID: executionActionRevisionID, CreatedBy: actorID,
	}); err != nil {
		return fmt.Errorf("record Task instruction execution: %w", err)
	}
	result, err := tx.ExecContext(ctx, `UPDATE task_run_targets
		SET current_step_number=?,current_job_id=?,status='queued',updated_at=CURRENT_TIMESTAMP
		WHERE run_id=? AND device_id=? AND status IN ('queued','running')`, step.Number, jobID, runID, deviceID)
	if err != nil {
		return fmt.Errorf("update Task run target: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return errors.New("Task run target is no longer active")
	}
	if err := auditEvent(ctx, tx, r, "system", "task-runner", "task.step.dispatched", "success",
		"task_run", runID, map[string]any{"device_id": deviceID, "step_number": step.Number,
			"step_type": step.Type, "job_id": jobID, "action": jobAction,
			"question_revision_id": questionRevisionID, "action_revision_id": actionRevisionID}); err != nil {
		return fmt.Errorf("audit Task step dispatch: %w", err)
	}
	return nil
}

func (s *Server) updateTaskRunStepRunning(ctx context.Context, tx *sql.Tx, jobID, deviceID string) error {
	result, err := tx.ExecContext(ctx, `UPDATE task_run_steps SET status='running',updated_at=CURRENT_TIMESTAMP
		WHERE job_id=? AND device_id=? AND status='queued'`, jobID, deviceID)
	if err != nil {
		return err
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE task_run_targets SET status='running',updated_at=CURRENT_TIMESTAMP
		WHERE current_job_id=? AND device_id=? AND status='queued'`, jobID, deviceID)
	return err
}

// advanceTaskRunForJob advances one device's ordered Task after its Job reaches
// a terminal state. It shares the Job update transaction so result retries are safe.
func (s *Server) advanceTaskRunForJob(ctx context.Context, tx *sql.Tx, r *http.Request,
	jobID, deviceID, terminalStatus, failure string) error {
	var runID, taskRevisionID, failureMode, stepStatus string
	var stepNumber int64
	err := tx.QueryRowContext(ctx, `SELECT st.run_id,tr.task_revision_id,tr.failure_mode,st.step_number,st.status
		FROM task_run_steps st JOIN task_runs tr ON tr.id=st.run_id
		WHERE st.job_id=? AND st.device_id=?`, jobID, deviceID).
		Scan(&runID, &taskRevisionID, &failureMode, &stepNumber, &stepStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find Task run step for Job: %w", err)
	}
	if terminalStatus == "running" {
		return s.updateTaskRunStepRunning(ctx, tx, jobID, deviceID)
	}
	switch terminalStatus {
	case "succeeded", "failed", "cancelled", "indeterminate", "expired":
	default:
		return nil
	}
	if stepStatus == "succeeded" || stepStatus == "failed" || stepStatus == "cancelled" ||
		stepStatus == "indeterminate" || stepStatus == "expired" {
		return nil
	}
	if len(failure) > 2000 {
		failure = failure[:2000]
	}
	result, err := tx.ExecContext(ctx, `UPDATE task_run_steps SET status=?,error=?,updated_at=CURRENT_TIMESTAMP,
		finished_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id=? AND status IN ('queued','running')`,
		terminalStatus, failure, jobID, deviceID)
	if err != nil {
		return fmt.Errorf("record Task step outcome: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return nil
	}
	if terminalStatus == "cancelled" || terminalStatus == "indeterminate" {
		if _, err := tx.ExecContext(ctx, `UPDATE task_run_targets SET status=?,current_job_id=NULL,
			had_error=1,last_error=?,updated_at=CURRENT_TIMESTAMP,finished_at=CURRENT_TIMESTAMP
			WHERE run_id=? AND device_id=?`, terminalStatus, failure, runID, deviceID); err != nil {
			return fmt.Errorf("finish interrupted Task target: %w", err)
		}
		return refreshTaskRunStatus(ctx, tx, runID)
	}
	if terminalStatus == "failed" || terminalStatus == "expired" {
		if _, err := tx.ExecContext(ctx, `UPDATE task_run_targets SET had_error=1,last_error=?,updated_at=CURRENT_TIMESTAMP
			WHERE run_id=? AND device_id=?`, failure, runID, deviceID); err != nil {
			return fmt.Errorf("record Task target failure: %w", err)
		}
		if failureMode == "stop_on_error" {
			if _, err := tx.ExecContext(ctx, `UPDATE task_run_targets SET status='completed_with_errors',
				current_job_id=NULL,updated_at=CURRENT_TIMESTAMP,finished_at=CURRENT_TIMESTAMP
				WHERE run_id=? AND device_id=?`, runID, deviceID); err != nil {
				return fmt.Errorf("stop Task target after step failure: %w", err)
			}
			return refreshTaskRunStatus(ctx, tx, runID)
		}
	}
	var next taskExecutionStep
	err = tx.QueryRowContext(ctx, `SELECT step_number,step_type,question_revision_id,action_revision_id,
		COALESCE(action_payload_json,'{}') FROM task_revision_steps
		WHERE task_revision_id=? AND step_number=?`, taskRevisionID, stepNumber+1).
		Scan(&next.Number, &next.Type, &next.QuestionRevisionID, &next.ActionRevisionID, &next.ActionPayload)
	if errors.Is(err, sql.ErrNoRows) {
		var hadError int
		if err := tx.QueryRowContext(ctx, "SELECT had_error FROM task_run_targets WHERE run_id=? AND device_id=?",
			runID, deviceID).Scan(&hadError); err != nil {
			return fmt.Errorf("read Task target final outcome: %w", err)
		}
		targetStatus := "completed"
		if hadError != 0 {
			targetStatus = "completed_with_errors"
		}
		if _, err := tx.ExecContext(ctx, `UPDATE task_run_targets SET status=?,current_job_id=NULL,
			updated_at=CURRENT_TIMESTAMP,finished_at=CURRENT_TIMESTAMP WHERE run_id=? AND device_id=?`,
			targetStatus, runID, deviceID); err != nil {
			return fmt.Errorf("finish Task target: %w", err)
		}
		return refreshTaskRunStatus(ctx, tx, runID)
	}
	if err != nil {
		return fmt.Errorf("read next Task step: %w", err)
	}
	if err := s.startTaskRunStep(ctx, tx, r, runID, deviceID, next); err != nil {
		return fmt.Errorf("dispatch next Task step %d: %w", next.Number, err)
	}
	return refreshTaskRunStatus(ctx, tx, runID)
}

func refreshTaskRunStatus(ctx context.Context, tx *sql.Tx, runID string) error {
	var total, active, completedWithErrors, cancelled, indeterminate int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),
		COALESCE(SUM(CASE WHEN status IN ('queued','running') THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='completed_with_errors' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='cancelled' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status='indeterminate' THEN 1 ELSE 0 END),0)
		FROM task_run_targets WHERE run_id=?`, runID).
		Scan(&total, &active, &completedWithErrors, &cancelled, &indeterminate); err != nil {
		return fmt.Errorf("aggregate Task run targets: %w", err)
	}
	if total == 0 || active > 0 {
		_, err := tx.ExecContext(ctx, "UPDATE task_runs SET status='running',finished_at=NULL WHERE id=?", runID)
		return err
	}
	status := "completed"
	switch {
	case indeterminate > 0:
		status = "indeterminate"
	case cancelled == total:
		status = "cancelled"
	case completedWithErrors > 0 || cancelled > 0:
		status = "completed_with_errors"
	}
	_, err := tx.ExecContext(ctx, "UPDATE task_runs SET status=?,finished_at=CURRENT_TIMESTAMP WHERE id=?", status, runID)
	return err
}

func (s *Server) listTaskRuns(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT tr.id,tr.deployment_id,tr.task_id,t.name,
		tr.task_revision_id,tr.revision_number,tr.failure_mode,tr.status,tr.created_by,tr.created_at,
		COALESCE(tr.finished_at,''),(SELECT COUNT(*) FROM task_run_targets tt WHERE tt.run_id=tr.id),
		(SELECT COUNT(*) FROM task_run_targets tt WHERE tt.run_id=tr.id AND tt.status IN
			('completed','completed_with_errors','cancelled','indeterminate'))
		FROM task_runs tr JOIN tasks t ON t.id=tr.task_id
		ORDER BY tr.created_at DESC,tr.id DESC LIMIT 100`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, deploymentID, taskID, taskName, revisionID, failureMode, status, actor, createdAt, finishedAt string
		var revisionNumber, targetCount, completedCount int64
		if err := rows.Scan(&id, &deploymentID, &taskID, &taskName, &revisionID, &revisionNumber,
			&failureMode, &status, &actor, &createdAt, &finishedAt, &targetCount, &completedCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_run_list_failed"})
			return
		}
		items = append(items, map[string]any{"id": id, "deployment_id": deploymentID, "task_id": taskID,
			"task_name": taskName, "task_revision_id": revisionID, "revision_number": revisionNumber,
			"failure_mode": failureMode, "status": status, "created_by": actor, "created_at": createdAt,
			"finished_at": finishedAt, "target_count": targetCount, "completed_count": completedCount})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

func (s *Server) getTaskRun(w http.ResponseWriter, r *http.Request) {
	runID := strings.TrimSpace(r.PathValue("id"))
	if runID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_task_run_id"})
		return
	}
	var deploymentID, taskID, taskName, revisionID, failureMode, status, actor, createdAt, finishedAt string
	var revisionNumber int64
	var targetCount int
	err := s.db.QueryRowContext(r.Context(), `SELECT tr.deployment_id,tr.task_id,t.name,tr.task_revision_id,
		tr.revision_number,tr.failure_mode,tr.status,tr.created_by,tr.created_at,COALESCE(tr.finished_at,''),
		(SELECT COUNT(*) FROM task_run_targets tt WHERE tt.run_id=tr.id)
		FROM task_runs tr JOIN tasks t ON t.id=tr.task_id WHERE tr.id=?`, runID).
		Scan(&deploymentID,&taskID,&taskName,&revisionID,&revisionNumber,&failureMode,&status,&actor,&createdAt,&finishedAt,&targetCount)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "task_run_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_read_failed"})
		return
	}
	taskRun := map[string]any{"id":runID,"deployment_id":deploymentID,"task_id":taskID,"task_name":taskName,
		"task_revision_id":revisionID,"revision_number":revisionNumber,"failure_mode":failureMode,
		"status":status,"created_by":actor,"created_at":createdAt,"finished_at":finishedAt,"target_count":targetCount}

	page, err := positivePageParameter(r, "page", 1, int(^uint(0)>>1))
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	pageSize, err := positivePageParameter(r, "page_size", defaultJobResultsPageSize, maxJobResultsPageSize)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "maximum": maxJobResultsPageSize})
		return
	}
	maxInt := int(^uint(0) >> 1)
	if page-1 > maxInt/pageSize {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	offset := (page-1)*pageSize
	rows, err := s.db.QueryContext(r.Context(), `SELECT tt.device_id,COALESCE(d.hostname,''),tt.current_step_number,
		COALESCE(tt.current_job_id,''),tt.status,tt.had_error,tt.last_error,tt.created_at,tt.updated_at,
		COALESCE(tt.finished_at,'')
		FROM task_run_targets tt LEFT JOIN devices d ON d.id=tt.device_id
		WHERE tt.run_id=? ORDER BY tt.device_id LIMIT ? OFFSET ?`, runID,pageSize,offset)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_targets_read_failed"})
		return
	}
	targets := make([]map[string]any,0,pageSize)
	for rows.Next() {
		var deviceID, hostname, currentJobID, targetStatus, lastError, created, updated, finished string
		var currentStep int64
		var hadError int
		if err := rows.Scan(&deviceID,&hostname,&currentStep,&currentJobID,&targetStatus,&hadError,&lastError,&created,&updated,&finished); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_targets_read_failed"})
			return
		}
		stepRows, err := s.db.QueryContext(r.Context(), `SELECT st.step_number,st.step_type,
			COALESCE(st.question_revision_id,''),COALESCE(st.action_revision_id,''),COALESCE(st.job_id,''),
			st.status,st.error,st.created_at,st.updated_at,COALESCE(st.finished_at,''),
			COALESCE(qd.id,''),COALESCE(j.status,''),COALESCE(rs.action_payload_json,'{}')
			FROM task_run_steps st
			JOIN task_runs tr ON tr.id=st.run_id
			LEFT JOIN task_revision_steps rs ON rs.task_revision_id=tr.task_revision_id AND rs.step_number=st.step_number
			LEFT JOIN question_dispatches qd ON qd.job_id=st.job_id
			LEFT JOIN jobs j ON j.id=st.job_id
			WHERE st.run_id=? AND st.device_id=? ORDER BY st.step_number`,runID,deviceID)
		if err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_steps_read_failed"})
			return
		}
		steps := make([]map[string]any,0)
		for stepRows.Next() {
			var number int64
			var kind, questionRevisionID, actionRevisionID, jobID, stepStatus, failure, stepCreated, stepUpdated, stepFinished, questionDispatchID, jobStatus, actionPayload string
			if err := stepRows.Scan(&number,&kind,&questionRevisionID,&actionRevisionID,&jobID,&stepStatus,
				&failure,&stepCreated,&stepUpdated,&stepFinished,&questionDispatchID,&jobStatus,&actionPayload); err != nil {
				_ = stepRows.Close(); _ = rows.Close()
				write(w, http.StatusInternalServerError, response{"error": "task_run_steps_read_failed"})
				return
			}
			steps = append(steps,map[string]any{"step_number":number,"type":kind,
				"question_revision_id":questionRevisionID,"action_revision_id":actionRevisionID,"job_id":jobID,
				"status":stepStatus,"job_status":jobStatus,"error":failure,"created_at":stepCreated,
				"updated_at":stepUpdated,"finished_at":stepFinished,"question_dispatch_id":questionDispatchID,"payload":json.RawMessage(actionPayload)})
		}
		if err := stepRows.Err(); err != nil {
			_ = stepRows.Close(); _ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_steps_read_failed"})
			return
		}
		if err := stepRows.Close(); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_steps_read_failed"})
			return
		}
		sourceRows, err := s.db.QueryContext(r.Context(), `SELECT source_type,source_id,source_name
			FROM deployment_target_sources WHERE deployment_id=? AND device_id=? ORDER BY source_type,source_id`,
			deploymentID,deviceID)
		if err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_sources_read_failed"})
			return
		}
		sources := make([]map[string]any,0)
		for sourceRows.Next() {
			var kind, sourceID, sourceName string
			if err := sourceRows.Scan(&kind,&sourceID,&sourceName); err != nil {
				_ = sourceRows.Close(); _ = rows.Close()
				write(w, http.StatusInternalServerError, response{"error": "task_run_sources_read_failed"})
				return
			}
			sources = append(sources,map[string]any{"type":kind,"id":sourceID,"name":sourceName})
		}
		if err := sourceRows.Err(); err != nil {
			_ = sourceRows.Close(); _ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_sources_read_failed"})
			return
		}
		if err := sourceRows.Close(); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_run_sources_read_failed"})
			return
		}
		targets = append(targets,map[string]any{"device_id":deviceID,"hostname":hostname,
			"current_step_number":currentStep,"current_job_id":currentJobID,"status":targetStatus,
			"had_error":hadError!=0,"last_error":lastError,"created_at":created,"updated_at":updated,
			"finished_at":finished,"steps":steps,"target_sources":sources})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_targets_read_failed"})
		return
	}
	if err := rows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_targets_read_failed"})
		return
	}
	write(w, http.StatusOK, response{"task_run":taskRun,"targets":targets,"count":len(targets),
		"total":targetCount,"page":page,"page_size":pageSize,"has_more":offset+len(targets)<targetCount})
}
