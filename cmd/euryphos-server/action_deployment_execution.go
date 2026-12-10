package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// migrateActionDeploymentExecution creates durable Action Deployment-to-Job records.
func migrateActionDeploymentExecution(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS action_deployment_dispatches (
			id TEXT PRIMARY KEY,
			deployment_id TEXT NOT NULL UNIQUE REFERENCES deployments(id) ON DELETE RESTRICT,
			action_id TEXT NOT NULL,
			action_revision_id TEXT NOT NULL REFERENCES action_revisions(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			job_id TEXT NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE RESTRICT,
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_action_deployment_dispatches_history
			ON action_deployment_dispatches(action_id,created_at DESC)`,
		`CREATE TRIGGER IF NOT EXISTS trg_action_deployment_dispatches_immutable_update
			BEFORE UPDATE ON action_deployment_dispatches
			BEGIN SELECT RAISE(ABORT, 'Action Deployment dispatches are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_action_deployment_dispatches_immutable_delete
			BEFORE DELETE ON action_deployment_dispatches
			BEGIN SELECT RAISE(ABORT, 'Action Deployment dispatches are immutable'); END`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (34)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize Action Deployment execution schema: %w", err)
		}
	}
	return nil
}

// activateDeployment routes immutable Deployment plans to their supported
// execution handlers without changing the original target snapshot.
func (s *Server) activateDeployment(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	var objectType string
	err := s.db.QueryRowContext(r.Context(), "SELECT object_type FROM deployments WHERE id=?", deploymentID).Scan(&objectType)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"})
		return
	}
	switch objectType {
	case "task":
		s.activateTaskDeployment(w, r)
	case "action":
		s.activateActionDeployment(w, r)
	case "question":
		s.activateQuestionDeployment(w, r)
	default:
		write(w, http.StatusConflict, response{"error": "deployment_object_type_not_supported"})
	}
}

// actionDeploymentAllowed limits the first Action Deployment executor to read-only, parameter-free operations.
func actionDeploymentAllowed(actionID string) string {
	switch actionID {
	case "inventory.refresh", "patch.scan":
		return ""
	case "service.control":
		return "action_deployment_payload_required"
	case "patch.install":
		return "action_deployment_approval_policy_required"
	default:
		return "action_deployment_action_not_supported"
	}
}

// activateActionDeployment activates only the implemented, read-only Action
// subset whose Deployment contract does not require a parameter payload.
func (s *Server) activateActionDeployment(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_create_failed"})
		return
	}
	defer tx.Rollback()

	var objectType, actionID, actionRevisionID, deploymentStatus string
	var revisionNumber int64
	if err := tx.QueryRowContext(ctx, `SELECT object_type,object_id,object_revision_id,revision_number,status
		FROM deployments WHERE id=?`, deploymentID).
		Scan(&objectType, &actionID, &actionRevisionID, &revisionNumber, &deploymentStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"})
		}
		return
	}
	if objectType != "action" {
		write(w, http.StatusConflict, response{"error": "deployment_is_not_an_action"})
		return
	}

	var existingDispatchID, existingJobID string
	err = tx.QueryRowContext(ctx, `SELECT id,job_id FROM action_deployment_dispatches
		WHERE deployment_id=?`, deploymentID).Scan(&existingDispatchID, &existingJobID)
	if err == nil {
		_ = tx.Rollback()
		s.writeActionDeploymentAccepted(w, http.StatusOK, existingDispatchID, existingJobID, true)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_lookup_failed"})
		return
	}
	if deploymentStatus != "planned" {
		write(w, http.StatusConflict, response{"error": "deployment_not_activatable"})
		return
	}

	var pinnedActionID, implementationStatus string
	var approvalRequired sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT action_id,implementation_status,approval_required
		FROM action_revisions WHERE id=? AND revision_number=?`, actionRevisionID, revisionNumber).
		Scan(&pinnedActionID, &implementationStatus, &approvalRequired); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusConflict, response{"error": "action_revision_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "action_revision_read_failed"})
		}
		return
	}
	if pinnedActionID != actionID {
		write(w, http.StatusConflict, response{"error": "action_revision_pin_mismatch"})
		return
	}
	if approvalRequired.Valid && approvalRequired.Int64 != 0 {
		write(w, http.StatusConflict, response{"error": "action_approval_required"})
		return
	}
	if requiredError := actionDeploymentAllowed(actionID); requiredError != "" {
		write(w, http.StatusConflict, response{"error": requiredError})
		return
	}
	if !supportedInstructionAction(actionID) || implementationStatus == "not_implemented" {
		write(w, http.StatusConflict, response{"error": "action_not_implemented"})
		return
	}
	deviceIDs, err := loadDeploymentTargetIDs(ctx, tx, deploymentID)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "action_deployment_has_no_targets"})
		return
	}
	if err := validateActionDispatchTargets(ctx, tx, actionRevisionID, actionID, deviceIDs); err != nil {
		var eligibilityErr *actionDispatchEligibilityError
		if errors.As(err, &eligibilityErr) {
			write(w, http.StatusConflict, response{"error": eligibilityErr.Code,
				"action": eligibilityErr.Action, "unsupported_targets": eligibilityErr.Targets})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "action_dispatch_validation_failed"})
		}
		return
	}

	jobID := uuid()
	dispatchID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,'{}')", jobID, actionID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_job_create_failed"})
		return
	}
	for _, deviceID := range deviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_job_target_create_failed"})
			return
		}
	}
	if err := insertDeploymentJobTargetSources(ctx, tx, jobID, deploymentID, ""); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_job_source_snapshot_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO job_group_targets(job_id,group_id,group_name)
		SELECT ?,group_id,group_name FROM deployment_group_targets WHERE deployment_id=?`, jobID, deploymentID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_job_group_snapshot_failed"})
		return
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_job_outbox_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO action_deployment_dispatches(
		id,deployment_id,action_id,action_revision_id,revision_number,job_id,created_by
	) VALUES(?,?,?,?,?,?,?)`, dispatchID, deploymentID, actionID, actionRevisionID, revisionNumber, jobID, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_record_create_failed"})
		return
	}
	if err := recordInstructionExecutionTargets(ctx, tx, instructionExecutionRecord{
		SourceType: "action", SourceID: actionID, SourceRevisionID: actionRevisionID,
		SourceRevisionNumber: revisionNumber, DeploymentID: deploymentID,
		JobID: jobID, DeviceIDs: deviceIDs, ActionID: actionID,
		ActionRevisionID: actionRevisionID, CreatedBy: actorID,
	}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_execution_record_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "action.deployment.activated", "success",
		"deployment", deploymentID, map[string]any{"action_id": actionID,
			"action_revision_id": actionRevisionID, "revision_number": revisionNumber,
			"job_id": jobID, "target_count": len(deviceIDs)}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_commit_failed"})
		return
	}
	s.writeActionDeploymentAccepted(w, http.StatusAccepted, dispatchID, jobID, false)
}

// writeActionDeploymentAccepted returns the immutable dispatch pin and current Job progress.
func (s *Server) writeActionDeploymentAccepted(w http.ResponseWriter, status int, dispatchID, jobID string, alreadyStarted bool) {
	var deploymentID, actionID, actionRevisionID, jobStatus string
	var revisionNumber, targetCount, completedCount int64
	err := s.db.QueryRow(`SELECT ad.deployment_id,ad.action_id,ad.action_revision_id,ad.revision_number,j.status,
		(SELECT COUNT(*) FROM job_targets jt WHERE jt.job_id=ad.job_id),
		(SELECT COUNT(*) FROM job_targets jt WHERE jt.job_id=ad.job_id AND jt.status IN
			('succeeded','completed','failed','cancelled','indeterminate','expired'))
		FROM action_deployment_dispatches ad JOIN jobs j ON j.id=ad.job_id WHERE ad.id=? AND ad.job_id=?`,
		dispatchID, jobID).Scan(&deploymentID, &actionID, &actionRevisionID, &revisionNumber,
		&jobStatus, &targetCount, &completedCount)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_read_failed"})
		return
	}
	write(w, status, response{"action_dispatch_id": dispatchID, "deployment_id": deploymentID,
		"action_id": actionID, "action_revision_id": actionRevisionID, "revision_number": revisionNumber,
		"job_id": jobID, "job_status": jobStatus, "target_count": targetCount,
		"completed_count": completedCount, "already_started": alreadyStarted})
}
