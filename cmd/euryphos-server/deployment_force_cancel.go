package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type jobForceCancelRequestSummary struct {
	RequestID   string
	JobID       string
	Status      string
	TargetCount int
	Idempotent  bool
}

func (s jobForceCancelRequestSummary) responseMap() map[string]any {
	return map[string]any{"request_id": s.RequestID, "job_id": s.JobID, "status": s.Status,
		"target_count": s.TargetCount, "idempotent": s.Idempotent}
}

// createJobForceCancelRequestInTx persists a Force Cancel request and its
// device-scoped NATS outbox messages in the caller's transaction.
func (s *Server) createJobForceCancelRequestInTx(ctx context.Context, tx *sql.Tx, r *http.Request,
	jobID, requestedBy, reason string, now time.Time) (jobForceCancelRequestSummary, error) {
	var summary jobForceCancelRequestSummary
	summary.JobID = jobID

	var existingID, existingStatus string
	err := tx.QueryRowContext(ctx, "SELECT id,status FROM job_force_cancel_requests WHERE job_id=?", jobID).
		Scan(&existingID, &existingStatus)
	if err == nil {
		var targetCount int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM job_force_cancel_targets WHERE request_id=?", existingID).
			Scan(&targetCount); err != nil {
			return summary, fmt.Errorf("read existing Force Cancel target count: %w", err)
		}
		summary.RequestID, summary.Status, summary.TargetCount, summary.Idempotent =
			existingID, existingStatus, targetCount, true
		return summary, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return summary, fmt.Errorf("look up existing Force Cancel request: %w", err)
	}

	var jobStatus string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM jobs WHERE id=?", jobID).Scan(&jobStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return summary, &forceCancelHTTPError{status: http.StatusNotFound}
		}
		return summary, fmt.Errorf("read Job before Force Cancel: %w", err)
	}

	type target struct {
		deviceID string
		status   string
		claimID  string
		lastSeen sql.NullString
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.device_id,t.status,COALESCE(t.claim_id,''),d.last_seen
		FROM job_targets t JOIN devices d ON d.id=t.device_id
		WHERE t.job_id=? ORDER BY t.device_id`, jobID)
	if err != nil {
		return summary, fmt.Errorf("read Force Cancel targets: %w", err)
	}
	targets := make([]target, 0)
	activeCount := 0
	for rows.Next() {
		var item target
		if err := rows.Scan(&item.deviceID, &item.status, &item.claimID, &item.lastSeen); err != nil {
			_ = rows.Close()
			return summary, fmt.Errorf("scan Force Cancel target: %w", err)
		}
		if item.status == "queued" || item.status == "received" || item.status == "running" || item.status == "indeterminate" {
			activeCount++
		}
		targets = append(targets, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return summary, fmt.Errorf("iterate Force Cancel targets: %w", err)
	}
	if err := rows.Close(); err != nil {
		return summary, fmt.Errorf("close Force Cancel target rows: %w", err)
	}
	if len(targets) == 0 || activeCount == 0 {
		return summary, &forceCancelHTTPError{status: http.StatusConflict}
	}

	requestID := uuid()
	if _, err := tx.ExecContext(ctx, `INSERT INTO job_force_cancel_requests(
		id,job_id,requested_by,reason,status) VALUES(?,?,?,?,'requested')`, requestID, jobID, requestedBy, reason); err != nil {
		return summary, fmt.Errorf("insert Force Cancel request: %w", err)
	}
	for _, item := range targets {
		messageID := uuid()
		state := "already_completed"
		detail := "The Server already has a terminal result for this device."
		if item.status == "queued" || item.status == "received" || item.status == "running" || item.status == "indeterminate" {
			state = "requested"
			if s.connectionState(item.lastSeen) != "online" {
				state = "pending_reconnect"
				detail = "The endpoint is offline; cancellation is retained until reconnect."
			} else {
				detail = "Cancellation requested; awaiting Agent confirmation."
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_force_cancel_targets(
			request_id,message_id,job_id,device_id,claim_id,status,detail,result_json,reconciled_at
		) VALUES(?,?,?,?,?,?,?,'{}',CASE WHEN ?='already_completed' THEN CURRENT_TIMESTAMP ELSE NULL END)`,
			requestID, messageID, jobID, item.deviceID, item.claimID, state, detail, state); err != nil {
			return summary, fmt.Errorf("insert Force Cancel target: %w", err)
		}
		if state == "already_completed" {
			continue
		}
		message := natsJobForceCancelMessage{
			ProtocolVersion: natsWorkMessageVersion, Type: natsJobForceCancelType,
			MessageID: messageID, RequestID: requestID, JobID: jobID,
			ClaimID: item.claimID, DeviceID: item.deviceID, Reason: reason, RequestedAt: now,
		}
		payload, err := encodeNATSJobForceCancelMessage(message)
		if err != nil {
			return summary, fmt.Errorf("encode Force Cancel message: %w", err)
		}
		subject, err := natsJobForceCancelSubject(item.deviceID)
		if err != nil {
			return summary, fmt.Errorf("build Force Cancel subject: %w", err)
		}
		created := now.UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx, `INSERT INTO nats_message_outbox(
			message_id,job_id,device_id,message_type,subject,payload_json,status,publish_attempts,last_error,created_at,updated_at
		) VALUES(?,?,?,?,?,?,'pending',0,'',?,?)`,
			messageID, jobID, item.deviceID, natsJobForceCancelType, subject, string(payload), created, created); err != nil {
			return summary, fmt.Errorf("insert Force Cancel outbox message: %w", err)
		}
	}

	requestStatus, err := refreshJobForceCancelRequestStatus(ctx, tx, requestID)
	if err != nil {
		return summary, fmt.Errorf("refresh Force Cancel request status: %w", err)
	}
	if err := auditEvent(ctx, tx, r, "user", requestedBy, "job.force_cancel.requested", "success",
		"job", jobID, map[string]any{"request_id": requestID, "reason": reason, "target_count": len(targets)}); err != nil {
		return summary, fmt.Errorf("audit Force Cancel request: %w", err)
	}
	summary.RequestID, summary.Status, summary.TargetCount = requestID, requestStatus, len(targets)
	return summary, nil
}

// cancelDeployment fans a Deployment cancellation request out to its active
// Jobs. Agents remain authoritative for confirming that execution has stopped.
func (s *Server) cancelDeployment(w http.ResponseWriter, r *http.Request) {
	var input struct { Reason string `json:"reason"` }
	if !decode(w, r, &input) {
		return
	}
	if len(input.Reason) > maxNATSJobForceCancelReason ||
		strings.TrimSpace(input.Reason) != input.Reason ||
		strings.ContainsAny(input.Reason, "\r\n") {
		write(w, http.StatusBadRequest, response{"error": "invalid_force_cancel_reason"})
		return
	}
	deploymentID := strings.TrimSpace(r.PathValue("id"))
	if deploymentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_id"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_begin_failed"})
		return
	}
	defer tx.Rollback()

	var objectType, deploymentStatus string
	if err := tx.QueryRowContext(ctx, "SELECT object_type,status FROM deployments WHERE id=?", deploymentID).
		Scan(&objectType, &deploymentStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "deployment_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"})
		}
		return
	}

	rows, err := tx.QueryContext(ctx, `SELECT job_id FROM (
		SELECT st.job_id AS job_id FROM task_run_steps st
			JOIN task_runs tr ON tr.id=st.run_id WHERE tr.deployment_id=?
		UNION
		SELECT ad.job_id AS job_id FROM action_deployment_dispatches ad WHERE ad.deployment_id=?
		UNION
		SELECT qd.job_id AS job_id FROM question_deployment_dispatches qdd
			JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id WHERE qdd.deployment_id=?
	) WHERE job_id IS NOT NULL ORDER BY job_id`, deploymentID, deploymentID, deploymentID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_jobs_read_failed"})
		return
	}
	jobIDs := make([]string, 0)
	for rows.Next() {
		var jobID string
		if err := rows.Scan(&jobID); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_jobs_read_failed"})
			return
		}
		jobIDs = append(jobIDs, jobID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_jobs_read_failed"})
		return
	}
	if err := rows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_jobs_read_failed"})
		return
	}
	if len(jobIDs) == 0 {
		write(w, http.StatusConflict, response{"error": "deployment_has_no_execution_jobs", "status": deploymentStatus})
		return
	}

	requestedBy := sessionUserID(r, s.db)
	now := time.Now().UTC()
	summaries := make([]jobForceCancelRequestSummary, 0, len(jobIDs))
	for _, jobID := range jobIDs {
		summary, err := s.createJobForceCancelRequestInTx(ctx, tx, r, jobID, requestedBy, input.Reason, now)
		if err != nil {
			var httpErr *forceCancelHTTPError
			if errors.As(err, &httpErr) && httpErr.status == http.StatusConflict {
				continue
			}
			if errors.As(err, &httpErr) {
				write(w, httpErr.status, response{"error": "deployment_cancel_job_not_found", "job_id": jobID})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_job_failed", "job_id": jobID})
			}
			return
		}
		summaries = append(summaries, summary)
	}
	if len(summaries) == 0 {
		write(w, http.StatusConflict, response{"error": "deployment_not_active", "status": deploymentStatus})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", requestedBy, "deployment.force_cancel.requested", "success",
		"deployment", deploymentID, map[string]any{"object_type": objectType,
			"reason": input.Reason, "job_count": len(summaries)}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_cancel_commit_failed"})
		return
	}
	requestMaps := make([]map[string]any, 0, len(summaries))
	alreadyRequested := true
	for _, summary := range summaries {
		requestMaps = append(requestMaps, summary.responseMap())
		if !summary.Idempotent {
			alreadyRequested = false
		}
	}
	status := http.StatusAccepted
	if alreadyRequested {
		status = http.StatusOK
	}
	write(w, status, response{
		"deployment_id": deploymentID, "status": "cancellation_requested",
		"already_requested": alreadyRequested, "job_count": len(summaries), "requests": requestMaps,
		"message": "Cancellation is pending Agent confirmation; offline devices may continue until reconnect.",
	})
}
