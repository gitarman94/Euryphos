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

// migrateQuestionDeploymentExecution creates the immutable link between a
// Question Deployment plan and the existing Question dispatch/Job lifecycle.
func migrateQuestionDeploymentExecution(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS question_deployment_dispatches (
			id TEXT PRIMARY KEY,
			deployment_id TEXT NOT NULL UNIQUE REFERENCES deployments(id) ON DELETE RESTRICT,
			question_dispatch_id TEXT NOT NULL UNIQUE REFERENCES question_dispatches(id) ON DELETE RESTRICT,
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_question_deployment_dispatches_history
			ON question_deployment_dispatches(created_at DESC)`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_deployment_dispatches_immutable_update
			BEFORE UPDATE ON question_deployment_dispatches
			BEGIN SELECT RAISE(ABORT, 'Question Deployment dispatches are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_deployment_dispatches_immutable_delete
			BEFORE DELETE ON question_deployment_dispatches
			BEGIN SELECT RAISE(ABORT, 'Question Deployment dispatches are immutable'); END`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (35)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize Question Deployment execution schema: %w", err)
		}
	}
	return nil
}

// activateQuestionDeployment executes only supported inventory Questions and
// uses the immutable direct/group target snapshot captured by the plan.
func (s *Server) activateQuestionDeployment(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_deployment_activation_failed"})
		return
	}
	defer tx.Rollback()

	var objectType, questionID, questionRevisionID, deploymentStatus string
	var revisionNumber int64
	if err := tx.QueryRowContext(ctx, `SELECT object_type,object_id,object_revision_id,revision_number,status
		FROM deployments WHERE id=?`, deploymentID).
		Scan(&objectType, &questionID, &questionRevisionID, &revisionNumber, &deploymentStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"})
		}
		return
	}
	if objectType != "question" {
		write(w, http.StatusConflict, response{"error": "deployment_is_not_a_question"})
		return
	}

	var existingDispatchID string
	err = tx.QueryRowContext(ctx, "SELECT question_dispatch_id FROM question_deployment_dispatches WHERE deployment_id=?",
		deploymentID).Scan(&existingDispatchID)
	if err == nil {
		_ = tx.Rollback()
		s.writeQuestionDeploymentAccepted(r.Context(), w, http.StatusOK, deploymentID, existingDispatchID, true)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_lookup_failed"})
		return
	}
	if deploymentStatus != "planned" {
		write(w, http.StatusConflict, response{"error": "deployment_not_activatable"})
		return
	}

	var pinnedRevisionID, definitionJSON string
	var pinnedRevisionNumber int64
	err = tx.QueryRowContext(ctx, `SELECT qr.id,qr.revision_number,qr.definition_json
		FROM questions q JOIN question_revisions qr ON qr.question_id=q.id
		WHERE q.id=? AND qr.id=? AND qr.revision_number=?`,
		questionID, questionRevisionID, revisionNumber).
		Scan(&pinnedRevisionID, &pinnedRevisionNumber, &definitionJSON)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusConflict, response{"error": "question_revision_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_read_failed"})
		return
	}
	definition, err := parseInventoryQuestionDefinition(definitionJSON)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "question_not_executable", "reason": err.Error()})
		return
	}
	deviceIDs, err := loadDeploymentTargetIDs(ctx, tx, deploymentID)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "question_deployment_has_no_targets"})
		return
	}
	const refreshAction = "inventory.refresh"
	refreshActionRevisionID, err := latestActionRevisionID(ctx, tx, refreshAction)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_refresh_action_revision_unavailable"})
		return
	}
	if err := validateActionDispatchTargets(ctx, tx, refreshActionRevisionID, refreshAction, deviceIDs); err != nil {
		var eligibilityErr *actionDispatchEligibilityError
		if errors.As(err, &eligibilityErr) {
			write(w, http.StatusConflict, response{"error": eligibilityErr.Code,
				"action": eligibilityErr.Action, "unsupported_targets": eligibilityErr.Targets})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "inventory_refresh_target_validation_failed"})
		}
		return
	}

	fieldsJSON, err := json.Marshal(definition.Fields)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_field_encoding_failed"})
		return
	}
	jobID, questionDispatchID := uuid(), uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?, '{}')", jobID, refreshAction); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_create_failed"})
		return
	}
	for _, deviceID := range deviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_job_target_failed"})
			return
		}
	}
	if err := insertDeploymentJobTargetSources(ctx, tx, jobID, deploymentID, ""); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_source_snapshot_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO job_group_targets(job_id,group_id,group_name)
		SELECT ?,group_id,group_name FROM deployment_group_targets WHERE deployment_id=?`, jobID, deploymentID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_group_snapshot_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO question_dispatches(
		id,question_id,question_revision_id,revision_number,refresh_action_revision_id,
		job_id,fields_json,created_by
	) VALUES(?,?,?,?,?,?,?,?)`, questionDispatchID, questionID, pinnedRevisionID,
		pinnedRevisionNumber, refreshActionRevisionID, jobID, string(fieldsJSON), actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO question_deployment_dispatches(
		id,deployment_id,question_dispatch_id,created_by
	) VALUES(?,?,?,?)`, uuid(), deploymentID, questionDispatchID, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_deployment_dispatch_create_failed"})
		return
	}
	if err := recordInstructionExecutionTargets(ctx, tx, instructionExecutionRecord{
		SourceType: "question", SourceID: questionID, SourceRevisionID: pinnedRevisionID,
		SourceRevisionNumber: pinnedRevisionNumber, DeploymentID: deploymentID,
		JobID: jobID, DeviceIDs: deviceIDs, ActionID: refreshAction,
		ActionRevisionID: refreshActionRevisionID, CreatedBy: actorID,
	}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_execution_record_create_failed"})
		return
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_outbox_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "question.deployment.activated", "success",
		"deployment", deploymentID, map[string]any{
			"question_id": questionID, "question_revision_id": pinnedRevisionID,
			"revision_number": pinnedRevisionNumber, "question_dispatch_id": questionDispatchID,
			"refresh_action_revision_id": refreshActionRevisionID, "job_id": jobID,
			"target_count": len(deviceIDs), "fields": definition.Fields,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_deployment_activation_commit_failed"})
		return
	}
	s.writeQuestionDeploymentAccepted(r.Context(), w, http.StatusAccepted, deploymentID, questionDispatchID, false)
}

func (s *Server) writeQuestionDeploymentAccepted(ctx context.Context, w http.ResponseWriter, status int,
	deploymentID, questionDispatchID string, alreadyStarted bool) {
	summary, err := loadQuestionDispatchSummary(ctx, s.db, questionDispatchID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_read_failed"})
		return
	}
	write(w, status, response{
		"deployment_id": deploymentID, "question_dispatch_id": summary.ID,
		"question_id": summary.QuestionID, "question_revision_id": summary.QuestionRevisionID,
		"revision_number": summary.RevisionNumber, "refresh_action_revision_id": summary.RefreshActionRevision,
		"job_id": summary.JobID, "job_status": summary.JobStatus,
		"target_count": summary.TargetCount, "completed_count": summary.CompletedCount,
		"answer_count": summary.AnswerCount, "fields": summary.Fields,
		"already_started": alreadyStarted,
	})
}
