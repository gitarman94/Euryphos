package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// deploymentRecovery reports execution state against the immutable target plan,
// retaining original plan identity when execution uses a merged canonical device.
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
			WHERE o.job_id=t.job_id AND o.status='pending' AND
				(o.device_id=t.device_id OR EXISTS(
					SELECT 1 FROM devices outbox_alias
					WHERE outbox_alias.id=o.device_id AND outbox_alias.merged_into=t.device_id)))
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
		LEFT JOIN job_force_cancel_targets fc ON fc.job_id=t.job_id AND
			(fc.device_id=t.device_id OR EXISTS(
				SELECT 1 FROM devices force_cancel_alias
				WHERE force_cancel_alias.id=fc.device_id AND force_cancel_alias.merged_into=t.device_id))
		LEFT JOIN task_run_steps trs ON trs.job_id=t.job_id AND
			(trs.device_id=t.device_id OR EXISTS(
				SELECT 1 FROM devices task_step_alias
				WHERE task_step_alias.id=trs.device_id AND task_step_alias.merged_into=t.device_id))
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
	manualReviewCode := ""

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
				manualReviewCode = "delivery_expired_not_auto_reissued"
				retryReason = "Delivery expired before a durable acceptance; this endpoint does not automatically reissue expired work."
			} else {
				manualReviewCode = "failed_operation_requires_manual_review"
				retryReason = "Failed work is not replayed automatically; review the result and operation semantics."
			}
		case "indeterminate":
			retryAllowed, retryReason = safeJobRetry(action, payload)
			if !retryAllowed {
				manualReviewCode = "operation_not_in_retry_allowlist"
			}
			if forceCancelStatus != "" {
				retryAllowed = false
				manualReviewCode = "force_cancel_conflict"
				retryReason = "A Force Cancel request exists for this target; retry is blocked."
			}
			if claimID == "" {
				retryAllowed = false
				manualReviewCode = "missing_claim_identity"
				retryReason = "The prior claim identity is missing; manual reconciliation is required."
			}
			if taskStepNumber > 0 {
				taskRecoverable := (taskRunStatus == "indeterminate" || taskRunStatus == "running") &&
					taskTargetStatus == "indeterminate" && taskCurrentJobID == "" &&
					taskCurrentStep == taskStepNumber && taskStepStatus == "indeterminate" &&
					laterStepCount == 0
				if !taskRecoverable {
					retryAllowed = false
					manualReviewCode = "task_step_position_not_recoverable"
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
					manualReviewCode = "operation_not_in_retry_allowlist"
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
			"manual_review_code": manualReviewCode,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_targets_read_failed"})
		return
	}
	if err := rows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_targets_read_failed"})
		return
	}

	// Preserve a plan-level view for every originally selected device, including
	// targets with no Job yet. Job-target rows alone cannot describe partial
	// Task runs or devices that have not reached their first step.
	executionByKey := make(map[string]map[string]any, len(targets))
	for _, target := range targets {
		jobID, _ := target["job_id"].(string)
		deviceID, _ := target["device_id"].(string)
		if jobID != "" && deviceID != "" {
			executionByKey[jobID+"/"+deviceID] = target
		}
	}

	stepHistory := make(map[string][]map[string]any)
	if objectType == "task" {
		stepRows, err := s.db.QueryContext(r.Context(), `SELECT dt.device_id,st.step_number,st.step_type,
			st.status,COALESCE(st.job_id,''),COALESCE(j.action,''),st.error
			FROM task_run_steps st JOIN task_runs tr ON tr.id=st.run_id
			JOIN deployment_targets dt ON dt.deployment_id=tr.deployment_id
			JOIN devices plan_device ON plan_device.id=dt.device_id
			LEFT JOIN jobs j ON j.id=st.job_id
			WHERE tr.deployment_id=? AND
				st.device_id IN (dt.device_id,COALESCE(NULLIF(plan_device.merged_into,''),dt.device_id))
			ORDER BY dt.device_id,st.step_number`, deploymentID)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_steps_read_failed"})
			return
		}
		for stepRows.Next() {
			var deviceID, stepType, status, jobID, action, stepError string
			var stepNumber int
			if err := stepRows.Scan(&deviceID, &stepNumber, &stepType, &status, &jobID, &action, &stepError); err != nil {
				_ = stepRows.Close()
				write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_steps_read_failed"})
				return
			}
			stepHistory[deviceID] = append(stepHistory[deviceID], map[string]any{
				"step_number": stepNumber, "step_type": stepType, "status": status,
				"job_id": jobID, "action": action, "error": stepError,
			})
		}
		if err := stepRows.Err(); err != nil {
			_ = stepRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_steps_read_failed"})
			return
		}
		if err := stepRows.Close(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_steps_read_failed"})
			return
		}
	}

	planRows, err := s.db.QueryContext(r.Context(), `SELECT dt.device_id,COALESCE(d.merged_into,''),
		COALESCE(d.status,'missing'),COALESCE(cd.status,'missing'),cd.last_seen,
		COALESCE(trt.status,''),COALESCE(trt.current_job_id,''),COALESCE(trt.current_step_number,0),
		COALESCE((SELECT COUNT(*) FROM task_revision_steps rs
			WHERE rs.task_revision_id=tr.task_revision_id),0),
		COALESCE((SELECT COUNT(*) FROM task_run_steps st
			WHERE st.run_id=tr.id AND st.device_id IN (dt.device_id,COALESCE(NULLIF(d.merged_into,''),dt.device_id))
				AND st.status='succeeded'),0),
		COALESCE((SELECT COUNT(*) FROM task_run_steps st
			WHERE st.run_id=tr.id AND st.device_id IN (dt.device_id,COALESCE(NULLIF(d.merged_into,''),dt.device_id))
				AND st.status IN ('succeeded','failed','cancelled','indeterminate','expired')),0),
		COALESCE((SELECT ad.job_id FROM action_deployment_dispatches ad
			WHERE ad.deployment_id=dt.deployment_id LIMIT 1),''),
		COALESCE((SELECT qd.job_id FROM question_deployment_dispatches qdd
			JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id
			WHERE qdd.deployment_id=dt.deployment_id LIMIT 1),'')
		FROM deployment_targets dt
		LEFT JOIN devices d ON d.id=dt.device_id
		LEFT JOIN devices cd ON cd.id=COALESCE(NULLIF(d.merged_into,''),d.id)
		LEFT JOIN task_runs tr ON tr.deployment_id=dt.deployment_id
		LEFT JOIN task_run_targets trt ON trt.run_id=tr.id AND
			(trt.device_id=dt.device_id OR
				trt.device_id=COALESCE(NULLIF(d.merged_into,''),dt.device_id))
		WHERE dt.deployment_id=? ORDER BY dt.device_id`, deploymentID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_plan_targets_read_failed"})
		return
	}
	planTargets := make([]map[string]any, 0, snapshotTargetCount)
	planCounts := map[string]int{
		"not_started": 0, "waiting_for_reconnect": 0, "waiting_for_delivery": 0,
		"in_progress": 0, "completed": 0, "cancelled": 0, "manual_review": 0, "unavailable": 0,
	}
	for planRows.Next() {
		var originalID, mergedInto, originalStatus, canonicalStatus string
		var taskTargetStatus, taskJobID, actionJobID, questionJobID string
		var currentStep, stepCount, succeededStepCount, terminalStepCount int
		var lastSeen sql.NullString
		if err := planRows.Scan(&originalID, &mergedInto, &originalStatus, &canonicalStatus,
			&lastSeen, &taskTargetStatus, &taskJobID, &currentStep, &stepCount,
			&succeededStepCount, &terminalStepCount, &actionJobID, &questionJobID); err != nil {
			_ = planRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_plan_targets_read_failed"})
			return
		}
		canonicalID := originalID
		if mergedInto != "" {
			canonicalID = mergedInto
		}
		connection := s.connectionState(lastSeen)
		executionState := "not_started"
		recoveryAction := "not_started"
		currentJobID := taskJobID
		var currentExecution map[string]any

		switch objectType {
		case "task":
			if taskTargetStatus != "" && currentJobID != "" {
				currentExecution = executionByKey[currentJobID+"/"+canonicalID]
			}
			if taskTargetStatus == "" {
				executionState = "not_started"
			} else {
				executionState = taskTargetStatus
			}
		case "action":
			currentJobID = actionJobID
			if currentJobID != "" {
				currentExecution = executionByKey[currentJobID+"/"+canonicalID]
			}
		case "question":
			currentJobID = questionJobID
			if currentJobID != "" {
				currentExecution = executionByKey[currentJobID+"/"+canonicalID]
			}
		}

		if canonicalStatus != "approved" {
			executionState = "unavailable"
			recoveryAction = "device_unavailable"
			planCounts["unavailable"]++
		} else if objectType == "task" && taskTargetStatus != "" {
			switch taskTargetStatus {
			case "queued":
				if currentExecution != nil {
					recoveryAction, _ = currentExecution["recovery_action"].(string)
					executionState, _ = currentExecution["target_status"].(string)
				}
			case "running":
				recoveryAction = "monitor_execution"
			case "completed", "completed_with_errors":
				recoveryAction = "completed"
				executionState = "completed"
			case "cancelled":
				recoveryAction = "cancelled"
			case "indeterminate":
				recoveryAction = "manual_review"
			default:
				recoveryAction = "inspect"
			}
		} else if currentExecution != nil {
			recoveryAction, _ = currentExecution["recovery_action"].(string)
			executionState, _ = currentExecution["target_status"].(string)
		}

		switch recoveryAction {
		case "not_started":
			planCounts["not_started"]++
		case "wait_for_reconnect":
			planCounts["waiting_for_reconnect"]++
		case "wait_for_delivery":
			planCounts["waiting_for_delivery"]++
		case "monitor_execution":
			planCounts["in_progress"]++
		case "completed":
			planCounts["completed"]++
		case "cancelled":
			planCounts["cancelled"]++
		case "manual_review", "retry_requires_admin_confirmation":
			planCounts["manual_review"]++
		case "device_unavailable":
			planCounts["unavailable"]++
		default:
			planCounts["not_started"]++
		}
		planTargets = append(planTargets, map[string]any{
			"device_id": originalID,
			"canonical_device_id": canonicalID,
			"merged": mergedInto != "",
			"original_device_status": originalStatus,
			"canonical_device_status": canonicalStatus,
			"connection_state": connection,
			"execution_state": executionState,
			"current_job_id": currentJobID,
			"current_step_number": currentStep,
			"step_count": stepCount,
			"succeeded_step_count": succeededStepCount,
			"terminal_step_count": terminalStepCount,
			"step_history": stepHistory[originalID],
			"recovery_action": recoveryAction,
		})
	}
	if err := planRows.Err(); err != nil {
		_ = planRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_plan_targets_read_failed"})
		return
	}
	if err := planRows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_recovery_plan_targets_read_failed"})
		return
	}
	planCounts["partially_completed"] = 0
	if planCounts["completed"] > 0 &&
		(planCounts["not_started"]+planCounts["waiting_for_reconnect"]+
			planCounts["waiting_for_delivery"]+planCounts["in_progress"]+
			planCounts["cancelled"]+planCounts["manual_review"]+planCounts["unavailable"] > 0) {
		planCounts["partially_completed"] = 1
	}

	recoveryStatus := "not_started"
	if planCounts["partially_completed"] > 0 {
		recoveryStatus = "partially_completed"
	} else if planCounts["completed"] == len(planTargets) && len(planTargets) > 0 {
		recoveryStatus = "completed"
	} else if planCounts["cancelled"] == len(planTargets) && len(planTargets) > 0 {
		recoveryStatus = "cancelled"
	} else if len(planTargets) > 0 && planCounts["not_started"] == len(planTargets) {
		recoveryStatus = "not_started"
	} else if len(planTargets) > 0 {
		recoveryStatus = "attention_required"
	}
	write(w, http.StatusOK, response{
		"deployment": map[string]any{
			"id": deploymentID, "object_type": objectType, "status": deploymentStatus,
			"target_count": snapshotTargetCount, "execution_started": len(jobIDs) > 0,
		},
		"recovery": map[string]any{
			"status": recoveryStatus, "job_count": len(jobIDs),
			"job_target_count": len(targets), "plan_target_count": len(planTargets),
			"counts": counts, "plan_counts": planCounts,
			"automatic_replay": false,
			"notes": []string{
				"Queued offline targets remain on the existing durable NATS delivery path and should wait for reconnect; do not create duplicate work.",
				"Only indeterminate operations on the approved retry list can be retried, and only through the administrator-confirmed per-target retry route.",
				"Failed, expired, cancelled, and non-idempotent outcomes require review; this report never replays them.",
				"Group membership is not re-resolved. The original Deployment target snapshot remains authoritative for this execution.",
			},
		},
		"targets": targets,
		"plan_targets": planTargets,
	})
}
