package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// retryIndeterminateJobTarget creates a fresh claim for one explicitly
// stopped, retry-safe Job target whose prior outcome is indeterminate.
// Successful targets in the same Job are never changed.
func (s *Server) retryIndeterminateJobTarget(w http.ResponseWriter, r *http.Request) {
	jobID := strings.TrimSpace(r.PathValue("job"))
	deviceID := strings.TrimSpace(r.PathValue("device"))
	if jobID == "" || deviceID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_target"})
		return
	}

	var in struct {
		ExpectedClaimID                 string `json:"expected_claim_id"`
		Reason                          string `json:"reason"`
		Confirm                         bool   `json:"confirm"`
		ConfirmPreviousExecutionStopped bool   `json:"confirm_previous_execution_stopped"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.ExpectedClaimID = strings.TrimSpace(in.ExpectedClaimID)
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.ExpectedClaimID) != 36 || len(in.Reason) < 10 || len(in.Reason) > 1000 ||
		!in.Confirm || !in.ConfirmPreviousExecutionStopped {
		write(w, http.StatusBadRequest, response{
			"error": "invalid_job_target_retry",
			"required": "confirm=true, confirm_previous_execution_stopped=true, expected_claim_id, and a 10-1000 character reason",
		})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_retry_failed"})
		return
	}
	defer tx.Rollback()

	var targetStatus, currentClaim, action string
	var payload []byte
	var attemptCount int
	err = tx.QueryRowContext(ctx, `SELECT t.status,COALESCE(t.claim_id,''),j.action,j.payload,t.attempt_count
		FROM job_targets t JOIN jobs j ON j.id=t.job_id
		WHERE t.job_id=? AND t.device_id=?`, jobID, deviceID).
		Scan(&targetStatus, &currentClaim, &action, &payload, &attemptCount)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "job_target_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_read_failed"})
		return
	}
	if targetStatus != "indeterminate" || currentClaim == "" || currentClaim != in.ExpectedClaimID {
		write(w, http.StatusConflict, response{
			"error": "job_target_not_indeterminate_or_claim_changed",
			"target_status": targetStatus,
		})
		return
	}

	// A cancelled Job is terminal by administrator intent. Never let a retry
	// race a pending or completed Force Cancel request for the same target.
	var forceCancelCount int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM job_force_cancel_targets
		WHERE job_id=? AND device_id=?`, jobID, deviceID).Scan(&forceCancelCount); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "force_cancel_state_read_failed"})
		return
	}
	if forceCancelCount > 0 {
		if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db),
			"job.target.retry_rejected", "denied", "job_target", jobID+"/"+deviceID,
			map[string]any{
				"previous_claim_id": in.ExpectedClaimID,
				"reason": "a Force Cancel request already exists for this target",
				"administrator_reason": in.Reason,
			}); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_target_retry_failed"})
			return
		}
		write(w, http.StatusConflict, response{"error": "force_cancel_prevents_retry"})
		return
	}

	retryAllowed, retryReason := safeJobRetry(action, payload)
	if !retryAllowed {
		if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db),
			"job.target.retry_rejected", "denied", "job_target", jobID+"/"+deviceID,
			map[string]any{
				"previous_claim_id": in.ExpectedClaimID,
				"action": action,
				"reason": retryReason,
				"administrator_reason": in.Reason,
			}); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_target_retry_failed"})
			return
		}
		write(w, http.StatusConflict, response{"error": "retry_not_safe", "reason": retryReason})
		return
	}

	// A Task target may resume only the exact indeterminate step. The
	// advanceTaskRunForJob path stops Task progression at an indeterminate
	// result, so any later step would indicate a conflicting state.
	var taskRunID, taskRunStatus, taskTargetStatus, currentJobID, stepStatus string
	var stepNumber, currentStepNumber, laterStepCount int
	taskErr := tx.QueryRowContext(ctx, `SELECT tr.id,tr.status,tt.status,COALESCE(tt.current_job_id,''),
		tt.current_step_number,st.step_number,st.status,
		(SELECT count(*) FROM task_run_steps later
		 WHERE later.run_id=st.run_id AND later.device_id=st.device_id AND later.step_number>st.step_number)
		FROM task_run_steps st
		JOIN task_runs tr ON tr.id=st.run_id
		JOIN task_run_targets tt ON tt.run_id=st.run_id AND tt.device_id=st.device_id
		WHERE st.job_id=? AND st.device_id=?`, jobID, deviceID).
		Scan(&taskRunID, &taskRunStatus, &taskTargetStatus, &currentJobID,
			&currentStepNumber, &stepNumber, &stepStatus, &laterStepCount)
	hasTaskStep := taskErr == nil
	if taskErr != nil && !errors.Is(taskErr, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "task_retry_state_read_failed"})
		return
	}
	if hasTaskStep {
		if (taskRunStatus != "indeterminate" && taskRunStatus != "running") || taskTargetStatus != "indeterminate" ||
			currentJobID != "" || currentStepNumber != stepNumber ||
			stepStatus != "indeterminate" || laterStepCount != 0 {
			write(w, http.StatusConflict, response{"error": "task_step_not_recoverable"})
			return
		}
	}

	result, err := tx.ExecContext(ctx, `UPDATE job_targets
		SET status='queued',claim_id=NULL,result=NULL,error=NULL,
			last_heartbeat_sequence=0,last_progress_sequence=0,
			accepted_at=NULL,acceptance_id=NULL,acceptance_recorded_at=NULL,
			delivery_expires_at=NULL,updated_at=CURRENT_TIMESTAMP
		WHERE job_id=? AND device_id=? AND status='indeterminate' AND claim_id=?`,
		jobID, deviceID, in.ExpectedClaimID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_retry_failed"})
		return
	}
	changed, _ := result.RowsAffected()
	if changed != 1 {
		write(w, http.StatusConflict, response{"error": "job_target_not_indeterminate_or_claim_changed"})
		return
	}

	if hasTaskStep {
		stepUpdate, err := tx.ExecContext(ctx, `UPDATE task_run_steps
			SET status='queued',error='',finished_at=NULL,updated_at=CURRENT_TIMESTAMP
			WHERE run_id=? AND device_id=? AND step_number=? AND job_id=? AND status='indeterminate'`,
			taskRunID, deviceID, stepNumber, jobID)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_step_retry_failed"})
			return
		}
		stepChanged, _ := stepUpdate.RowsAffected()
		if stepChanged != 1 {
			write(w, http.StatusConflict, response{"error": "task_step_not_recoverable"})
			return
		}
		targetUpdate, err := tx.ExecContext(ctx, `UPDATE task_run_targets
			SET status='queued',current_job_id=?,had_error=0,last_error='',
				finished_at=NULL,updated_at=CURRENT_TIMESTAMP
			WHERE run_id=? AND device_id=? AND status='indeterminate'
				AND current_job_id IS NULL AND current_step_number=?`,
			jobID, taskRunID, deviceID, stepNumber)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_target_retry_failed"})
			return
		}
		targetChanged, _ := targetUpdate.RowsAffected()
		if targetChanged != 1 {
			write(w, http.StatusConflict, response{"error": "task_target_not_recoverable"})
			return
		}
		if err := refreshTaskRunStatus(ctx, tx, taskRunID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_run_retry_aggregation_failed"})
			return
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status=CASE
		WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('queued','received','running'))
			THEN CASE WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status='running')
				THEN 'running' ELSE 'queued' END
		WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('failed','cancelled','indeterminate','expired'))
			THEN 'completed_with_errors'
		ELSE 'completed' END WHERE id=?`,
		jobID, jobID, jobID, jobID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_aggregation_failed"})
		return
	}

	notificationID, err := enqueueNATSWorkAvailableMessage(ctx, tx, jobID, deviceID, s.serverNowUTC())
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_retry_notification_failed"})
		return
	}
	details := map[string]any{
		"previous_status": "indeterminate",
		"previous_claim_id": in.ExpectedClaimID,
		"previous_execution_confirmed_stopped": true,
		"retry_class": "idempotent_or_read_only",
		"next_attempt": attemptCount + 1,
		"reason": in.Reason,
		"notification_message_id": notificationID,
	}
	if hasTaskStep {
		details["task_run_id"] = taskRunID
		details["task_step_number"] = stepNumber
	}
	if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db),
		"job.target.retry_authorized", "success", "job_target", jobID+"/"+deviceID, details); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_retry_failed"})
		return
	}

	body := response{
		"status": "queued",
		"job_id": jobID,
		"device_id": deviceID,
		"previous_claim_id": in.ExpectedClaimID,
		"next_attempt": attemptCount + 1,
		"notification_message_id": notificationID,
	}
	if hasTaskStep {
		body["task_run_id"] = taskRunID
		body["task_step_number"] = stepNumber
	}
	write(w, http.StatusAccepted, body)
}
