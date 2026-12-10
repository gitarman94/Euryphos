package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// deploymentRecovery reports execution state against the immutable target plan.
// It does not mutate Jobs, re-resolve groups, or replay work.
func (s *Server) deploymentRecovery(w http.ResponseWriter, r *http.Request) {
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	var objectType, deploymentStatus string
	var snapshotTargetCount int
	err := s.db.QueryRowContext(r.Context(), `SELECT object_type,status,
		(SELECT count(*) FROM deployment_targets t WHERE t.deployment_id=deployments.id)
		FROM deployments WHERE id=?`, deploymentID).Scan(&objectType, &deploymentStatus, &snapshotTargetCount)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_read_failed"})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT source.job_id,COALESCE(source.step_number,0),
		j.status,j.action,j.payload,t.device_id,t.status,COALESCE(t.claim_id,''),t.attempt_count,t.updated_at,
		d.last_seen,COALESCE(fc.status,''),COALESCE(trs.status,''),COALESCE(trun.status,''),
		COALESCE(tt.status,''),COALESCE(tt.current_job_id,''),COALESCE(tt.current_step_number,0),
		(SELECT count(*) FROM task_run_steps later
		 WHERE later.run_id=trs.run_id AND later.device_id=trs.device_id
			AND later.step_number>trs.step_number),
		EXISTS(SELECT 1 FROM nats_message_outbox o
			WHERE o.job_id=t.job_id AND o.device_id=t.device_id AND o.status='pending')
		FROM (
			SELECT st.job_id,st.step_number
				FROM task_run_steps st JOIN task_runs tr ON tr.id=st.run_id
				WHERE tr.deployment_id=? AND st.job_id IS NOT NULL
			UNION
			SELECT ad.job_id,0 FROM action_deployment_dispatches ad WHERE ad.deployment_id=?
			UNION
			SELECT qd.job_id,0 FROM question_deployment_dispatches qdd
				JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id
				WHERE qdd.deployment_id=?
		) source
		JOIN jobs j ON j.id=source.job_id
		JOIN job_targets t ON t.job_id=j.id
		LEFT JOIN devices d ON d.id=t.device_id
		LEFT JOIN job_force_cancel_targets fc ON fc.job_id=t.job_id AND fc.device_id=t.device_id
		LEFT JOIN task_run_steps trs ON trs.job_id=t.job_id AND trs.device_id=t.device_id
		LEFT JOIN task_runs trun ON trun.id=trs.run_id
		LEFT JOIN task_run_targets tt ON tt.run_id=trs.run_id AND tt.device_id=trs.device_id
		ORDER BY t.device_id,source.job_id`, deploymentID, deploymentID, deploymentID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_targets_read_failed"})
		return
	}
	defer rows.Close()

	targets := make([]map[string]any, 0)
	jobIDs := make(map[string]struct{})
	counts := map[string]int{
		"waiting_for_reconnect": 0,
		"waiting_for_delivery": 0,
		"in_progress": 0,
		"completed": 0,
		"retryable": 0,
		"manual_review": 0,
		"cancelled": 0,
		"pending_outbox": 0,
	}
	for rows.Next() {
		var jobID, jobStatus, action, deviceID, targetStatus, claimID, updatedAt string
		var forceCancelStatus, taskStepStatus, taskRunStatus, taskTargetStatus, taskCurrentJobID string
		var payload []byte
		var attemptCount, taskStepNumber, taskCurrentStep, laterStepCount int
		var lastSeen sql.NullString
		var pendingOutbox bool
		if err := rows.Scan(&jobID, &taskStepNumber, &jobStatus, &action, &payload,
			&deviceID, &targetStatus, &claimID, &attemptCount, &updatedAt, &lastSeen,
			&forceCancelStatus, &taskStepStatus, &taskRunStatus, &taskTargetStatus,
			&taskCurrentJobID, &taskCurrentStep, &laterStepCount, &pendingOutbox); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_targets_read_failed"})
			return
		}
		jobIDs[jobID] = struct{}{}
		connection := s.connectionState(lastSeen)
		recoveryAction := "inspect"
		retryAllowed := false
		retryReason := ""
		retryURL := ""

		switch targetStatus {
		case "queued":
			if connection == "offline" || connection == "never_connected" {
				recoveryAction = "wait_for_reconnect"
				counts["waiting_for_reconnect"]++
			} else {
				recoveryAction = "wait_for_delivery"
				counts["waiting_for_delivery"]++
			}
		case "received", "running":
			recoveryAction = "monitor_execution"
			counts["in_progress"]++
		case "succeeded", "completed":
			recoveryAction = "completed"
			counts["completed"]++
		case "cancelled":
			recoveryAction = "cancelled"
			counts["cancelled"]++
		case "failed", "expired":
			recoveryAction = "manual_review"
			counts["manual_review"]++
			if targetStatus == "expired" {
				retryReason = "Delivery expired before a durable acceptance; this endpoint does not automatically reissue expired work."
			} else {
				retryReason = "Failed work is not replayed automatically; review the result and operation semantics."
			}
		case "indeterminate":
			retryAllowed, retryReason = safeJobRetry(action, payload)
			if forceCancelStatus != "" {
				retryAllowed = false
				retryReason = "A Force Cancel request exists for this target; retry is blocked."
			}
			if claimID == "" {
				retryAllowed = false
				retryReason = "The prior claim identity is missing; manual reconciliation is required."
			}
			if taskStepNumber > 0 {
				taskRecoverable := (taskRunStatus == "indeterminate" || taskRunStatus == "running") &&
					taskTargetStatus == "indeterminate" && taskCurrentJobID == "" &&
					taskCurrentStep == taskStepNumber && taskStepStatus == "indeterminate" &&
					laterStepCount == 0
				if !taskRecoverable {
					retryAllowed = false
					retryReason = "The Task target is not at its exact final indeterminate step; automatic Task progression is blocked."
				}
			}
			if retryAllowed {
				recoveryAction = "retry_requires_admin_confirmation"
				counts["retryable"]++
				retryURL = "/api/v1/jobs/" + jobID + "/targets/" + deviceID + "/retry"
				retryReason += " Retry still requires the exact previous claim ID, an administrator reason, and explicit confirmation that execution stopped."
			} else {
				recoveryAction = "manual_review"
				counts["manual_review"]++
				if retryReason == "" {
					retryReason = "This operation has no approved retry classification."
				}
			}
		default:
			recoveryAction = "inspect"
		}
		if pendingOutbox {
			counts["pending_outbox"]++
		}
		targets = append(targets, map[string]any{
			"job_id": jobID, "job_status": jobStatus, "action": action,
			"device_id": deviceID, "target_status": targetStatus, "claim_id": claimID,
			"attempt_count": attemptCount, "updated_at": updatedAt,
			"connection_state": connection, "pending_outbox": pendingOutbox,
			"force_cancel_status": forceCancelStatus,
			"task_step_number": taskStepNumber, "task_step_status": taskStepStatus,
			"recovery_action": recoveryAction, "retry_allowed": retryAllowed,
			"retry_reason": retryReason, "retry_url": retryURL,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_targets_read_failed"})
		return
	}

	recoveryStatus := "not_started"
	if len(targets) > 0 {
		recoveryStatus = "execution_present"
		if counts["waiting_for_reconnect"] > 0 || counts["waiting_for_delivery"] > 0 ||
			counts["in_progress"] > 0 || counts["retryable"] > 0 || counts["manual_review"] > 0 {
			recoveryStatus = "attention_required"
		} else if counts["completed"] == len(targets) {
			recoveryStatus = "completed"
		} else if counts["cancelled"] == len(targets) {
			recoveryStatus = "cancelled"
		}
	}
	write(w, http.StatusOK, response{
		"deployment": map[string]any{
			"id": deploymentID, "object_type": objectType, "status": deploymentStatus,
			"target_count": snapshotTargetCount, "execution_started": len(jobIDs) > 0,
		},
		"recovery": map[string]any{
			"status": recoveryStatus, "job_count": len(jobIDs),
			"job_target_count": len(targets), "counts": counts,
			"automatic_replay": false,
			"notes": []string{
				"Queued offline targets remain on the existing durable NATS delivery path and should wait for reconnect; do not create duplicate work.",
				"Only indeterminate operations on the approved retry list can be retried, and only through the administrator-confirmed per-target retry route.",
				"Failed, expired, cancelled, and non-idempotent outcomes require review; this report never replays them.",
				"Group membership is not re-resolved. The original Deployment target snapshot remains authoritative for this execution.",
			},
		},
		"targets": targets,
	})
}
