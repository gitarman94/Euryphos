package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

type deploymentInput struct {
	RevisionNumber int64    `json:"revision_number"`
	DeviceIDs      []string `json:"device_ids"`
	GroupIDs       []int64  `json:"group_ids"`
}

type deploymentActionReference struct { revisionID, actionID string }

type deploymentObjectRevision struct {
	objectID, objectName, revisionID string
	revisionNumber int64
	actionRefs []deploymentActionReference
}

func loadDeploymentObjectRevision(ctx context.Context, tx *sql.Tx, objectType, objectID string, revisionNumber int64) (deploymentObjectRevision, error) {
	var item deploymentObjectRevision
	item.objectID = objectID
	switch objectType {
	case "question":
		err := tx.QueryRowContext(ctx, "SELECT q.name,r.id,r.revision_number FROM questions q JOIN question_revisions r ON r.question_id=q.id WHERE q.id=? AND r.revision_number=?", objectID, revisionNumber).Scan(&item.objectName, &item.revisionID, &item.revisionNumber)
		if err != nil { return item, err }
	case "task":
		err := tx.QueryRowContext(ctx, "SELECT t.name,r.id,r.revision_number FROM tasks t JOIN task_revisions r ON r.task_id=t.id WHERE t.id=? AND r.revision_number=?", objectID, revisionNumber).Scan(&item.objectName, &item.revisionID, &item.revisionNumber)
		if err != nil { return item, err }
		rows, err := tx.QueryContext(ctx, "SELECT s.action_revision_id,a.action_id FROM task_revision_steps s JOIN action_revisions a ON a.id=s.action_revision_id WHERE s.task_revision_id=? ORDER BY s.step_number", item.revisionID)
		if err != nil { return item, err }
		item.actionRefs = make([]deploymentActionReference, 0)
		for rows.Next() {
			var ref deploymentActionReference
			if err := rows.Scan(&ref.revisionID, &ref.actionID); err != nil { _ = rows.Close(); return item, err }
			item.actionRefs = append(item.actionRefs, ref)
		}
		if err := rows.Err(); err != nil { _ = rows.Close(); return item, err }
		if err := rows.Close(); err != nil { return item, err }
	case "action":
		err := tx.QueryRowContext(ctx, "SELECT r.name,r.id,r.revision_number FROM actions a JOIN action_revisions r ON r.action_id=a.id WHERE a.id=? AND r.revision_number=?", objectID, revisionNumber).Scan(&item.objectName, &item.revisionID, &item.revisionNumber)
		if err != nil { return item, err }
		item.actionRefs = []deploymentActionReference{{revisionID: item.revisionID, actionID: objectID}}
	default:
		return item, errors.New("unsupported deployment object type")
	}
	return item, nil
}

func writeDeploymentObjectLookupError(w http.ResponseWriter, tx *sql.Tx, objectType, objectID string, err error) {
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "deployment_object_read_failed"})
		return
	}
	table := map[string]string{"question": "questions", "task": "tasks", "action": "actions"}[objectType]
	var exists int
	if table == "" || tx.QueryRow("SELECT 1 FROM "+table+" WHERE id=?", objectID).Scan(&exists) != nil {
		write(w, http.StatusNotFound, response{"error": objectType + "_not_found"})
		return
	}
	write(w, http.StatusNotFound, response{"error": objectType + "_revision_not_found"})
}

func validateDeploymentActionReferences(ctx context.Context, tx *sql.Tx, refs []deploymentActionReference, deviceIDs []string, w http.ResponseWriter) bool {
	for _, ref := range refs {
		if err := validateActionDispatchTargets(ctx, tx, ref.revisionID, ref.actionID, deviceIDs); err != nil {
			if eligibilityErr, ok := err.(*actionDispatchEligibilityError); ok {
				write(w, http.StatusConflict, response{"error": eligibilityErr.Code, "action": eligibilityErr.Action, "unsupported_targets": eligibilityErr.Targets})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "deployment_action_validation_failed"})
			}
			return false
		}
	}
	return true
}

func insertDeploymentTargetSnapshot(ctx context.Context, tx *sql.Tx, deploymentID string, resolution deviceTargetResolution) error {
	for _, group := range resolution.Groups {
		if _, err := tx.ExecContext(ctx, "INSERT INTO deployment_group_targets(deployment_id,group_id,group_name) VALUES(?,?,?)", deploymentID, group.ID, group.Name); err != nil { return err }
	}
	for _, deviceID := range resolution.DeviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO deployment_targets(deployment_id,device_id) VALUES(?,?)", deploymentID, deviceID); err != nil { return err }
		for _, source := range resolution.Sources[deviceID] {
			if _, err := tx.ExecContext(ctx, "INSERT INTO deployment_target_sources(deployment_id,device_id,source_type,source_id,source_name) VALUES(?,?,?,?,?)", deploymentID, deviceID, source.Type, source.ID, source.Name); err != nil { return err }
		}
	}
	return nil
}

// createObjectDeployment records a revision-pinned, immutable target plan.
// It does not enqueue or execute work; Jobs remain the delivery substrate.

// insertDeploymentJobTargetSources copies immutable provenance from the original
// Deployment plan while resolving merged source devices to their current canonical
// device IDs for execution. It never edits the Deployment's historical snapshot.
func insertDeploymentJobTargetSources(ctx context.Context, tx *sql.Tx, jobID, deploymentID string, canonicalDeviceID string) error {
	query := `INSERT OR IGNORE INTO job_target_sources(job_id,device_id,source_type,source_id,source_name)
		SELECT ?,COALESCE(NULLIF(d.merged_into,''),d.id),s.source_type,s.source_id,s.source_name
		FROM deployment_target_sources s
		JOIN devices d ON d.id=s.device_id
		WHERE s.deployment_id=?`
	args := []any{jobID, deploymentID}
	if canonicalDeviceID != "" {
		query += " AND COALESCE(NULLIF(d.merged_into,''),d.id)=?"
		args = append(args, canonicalDeviceID)
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

func (s *Server) createObjectDeployment(w http.ResponseWriter, r *http.Request, objectType string) {
	objectID := strings.TrimSpace(r.PathValue("id"))
	if objectID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_" + objectType + "_id"})
		return
	}
	var in deploymentInput
	if !decode(w, r, &in) { return }
	if in.RevisionNumber < 1 || len(in.DeviceIDs) > maxDeviceTargetIDs || len(in.GroupIDs) > maxDeviceTargetGroupIDs ||
		(len(in.DeviceIDs) == 0 && len(in.GroupIDs) == 0) {
		write(w, http.StatusBadRequest, response{"error": "invalid_deployment_revision_or_targets"})
		return
	}
	for _, deviceID := range in.DeviceIDs {
		if strings.TrimSpace(deviceID) == "" {
			write(w, http.StatusBadRequest, response{"error": "invalid_device_ids"})
			return
		}
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	item, err := loadDeploymentObjectRevision(ctx, tx, objectType, objectID, in.RevisionNumber)
	if err != nil {
		writeDeploymentObjectLookupError(w, tx, objectType, objectID, err)
		return
	}
	resolution, err := resolveDeviceTargets(ctx, tx, in.DeviceIDs, in.GroupIDs)
	if err != nil {
		if selectionErr, ok := err.(*deviceTargetSelectionError); ok {
			switch selectionErr.code {
			case "invalid_group_ids": write(w, http.StatusBadRequest, response{"error": "invalid_group_ids"})
			case "group_not_found": write(w, http.StatusBadRequest, response{"error": "group_not_found", "group_id": selectionErr.groupID})
			case "target_limits_exceeded": write(w, http.StatusBadRequest, response{"error": "target_limits_exceeded"})
			default: write(w, http.StatusBadRequest, response{"error": "invalid_deployment_targets"})
			}
		} else {
			write(w, http.StatusInternalServerError, response{"error": "deployment_target_resolution_failed"})
		}
		return
	}
	if len(resolution.DeviceIDs) == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
		return
	}
	if !validateDeploymentActionReferences(ctx, tx, item.actionRefs, resolution.DeviceIDs, w) { return }

	deploymentID := uuid()
	actorID := sessionUserID(r, s.db)
	var questionID, questionRevisionID, taskID, taskRevisionID, actionID, actionRevisionID any
	switch objectType {
	case "question": questionID, questionRevisionID = objectID, item.revisionID
	case "task": taskID, taskRevisionID = objectID, item.revisionID
	case "action": actionID, actionRevisionID = objectID, item.revisionID
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO deployments(id,object_type,object_id,object_name,object_revision_id,revision_number,status,created_by,question_id,question_revision_id,task_id,task_revision_id,action_id,action_revision_id) VALUES(?,?,?,?,?,?,'planned',?,?,?,?,?,?,?)",
		deploymentID, objectType, objectID, item.objectName, item.revisionID, item.revisionNumber, actorID,
		questionID, questionRevisionID, taskID, taskRevisionID, actionID, actionRevisionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_create_failed"})
		return
	}
	if err := insertDeploymentTargetSnapshot(ctx, tx, deploymentID, resolution); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_target_snapshot_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "deployment.planned", "success", "deployment", deploymentID,
		map[string]any{"object_type": objectType, "object_id": objectID, "revision_number": item.revisionNumber,
			"target_count": len(resolution.DeviceIDs), "group_ids": in.GroupIDs}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "deployment_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"deployment_id": deploymentID, "object_type": objectType, "object_id": objectID,
		"object_name": item.objectName, "revision_id": item.revisionID, "revision_number": item.revisionNumber,
		"status": "planned", "target_count": len(resolution.DeviceIDs), "group_count": len(resolution.Groups),
		"execution_started": false,
	})
}

func (s *Server) createQuestionDeployment(w http.ResponseWriter, r *http.Request) { s.createObjectDeployment(w, r, "question") }
func (s *Server) createTaskDeployment(w http.ResponseWriter, r *http.Request) { s.createObjectDeployment(w, r, "task") }
func (s *Server) createActionDeployment(w http.ResponseWriter, r *http.Request) { s.createObjectDeployment(w, r, "action") }

// listDeployments returns the most recent immutable deployment target plans.
func (s *Server) listDeployments(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT d.id,d.object_type,d.object_id,d.object_name,d.object_revision_id,d.revision_number,d.status,d.created_by,d.created_at,d.target_resolved_at,COUNT(DISTINCT t.device_id),COUNT(DISTINCT g.group_id),COALESCE((SELECT tr.id FROM task_runs tr WHERE tr.deployment_id=d.id),''),COALESCE((SELECT ad.id FROM action_deployment_dispatches ad WHERE ad.deployment_id=d.id),''),COALESCE((SELECT ad.job_id FROM action_deployment_dispatches ad WHERE ad.deployment_id=d.id),''),COALESCE((SELECT j.status FROM action_deployment_dispatches ad JOIN jobs j ON j.id=ad.job_id WHERE ad.deployment_id=d.id),''),COALESCE((SELECT qdd.question_dispatch_id FROM question_deployment_dispatches qdd WHERE qdd.deployment_id=d.id),''),COALESCE((SELECT qd.job_id FROM question_deployment_dispatches qdd JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id WHERE qdd.deployment_id=d.id),''),COALESCE((SELECT j.status FROM question_deployment_dispatches qdd JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id JOIN jobs j ON j.id=qd.job_id WHERE qdd.deployment_id=d.id),''),CASE WHEN EXISTS(SELECT 1 FROM task_runs tr WHERE tr.deployment_id=d.id) OR EXISTS(SELECT 1 FROM action_deployment_dispatches ad WHERE ad.deployment_id=d.id) OR EXISTS(SELECT 1 FROM question_deployment_dispatches qdd WHERE qdd.deployment_id=d.id) THEN 1 ELSE 0 END FROM deployments d LEFT JOIN deployment_targets t ON t.deployment_id=d.id LEFT JOIN deployment_group_targets g ON g.deployment_id=d.id GROUP BY d.id ORDER BY d.created_at DESC,d.id LIMIT 100")
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "deployment_list_failed"}); return }
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, objectType, objectID, objectName, revisionID, status, createdBy, createdAt, resolvedAt,
			taskRunID, actionDispatchID, actionJobID, actionJobStatus,
			questionDispatchID, questionJobID, questionJobStatus string
		var revisionNumber, targetCount, groupCount int64
		var executionStarted int
		if err := rows.Scan(&id, &objectType, &objectID, &objectName, &revisionID, &revisionNumber, &status, &createdBy, &createdAt, &resolvedAt, &targetCount, &groupCount,
			&taskRunID, &actionDispatchID, &actionJobID, &actionJobStatus, &questionDispatchID, &questionJobID, &questionJobStatus, &executionStarted); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "deployment_list_failed"}); return
		}
		jobID, jobStatus := actionJobID, actionJobStatus
		if jobID == "" {
			jobID, jobStatus = questionJobID, questionJobStatus
		}
		items = append(items, map[string]any{"id": id, "object_type": objectType, "object_id": objectID, "object_name": objectName,
			"object_revision_id": revisionID, "revision_number": revisionNumber, "status": status, "created_by": createdBy,
			"created_at": createdAt, "target_resolved_at": resolvedAt, "target_count": targetCount, "group_count": groupCount,
			"execution_started": executionStarted != 0, "task_run_id": taskRunID,
			"action_dispatch_id": actionDispatchID, "question_dispatch_id": questionDispatchID,
			"job_id": jobID, "job_status": jobStatus})
	}
	if err := rows.Err(); err != nil { write(w, http.StatusInternalServerError, response{"error": "deployment_list_failed"}); return }
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

func (s *Server) getDeployment(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var objectType, objectID, objectName, revisionID, status, createdBy, createdAt, resolvedAt string
	var revisionNumber int64
	var taskRunID, actionDispatchID, actionJobID, actionJobStatus,
		questionDispatchID, questionJobID, questionJobStatus string
	if err := s.db.QueryRowContext(r.Context(), `SELECT object_type,object_id,object_name,object_revision_id,revision_number,status,created_by,created_at,target_resolved_at,
		COALESCE((SELECT tr.id FROM task_runs tr WHERE tr.deployment_id=deployments.id),''),
		COALESCE((SELECT ad.id FROM action_deployment_dispatches ad WHERE ad.deployment_id=deployments.id),''),
		COALESCE((SELECT ad.job_id FROM action_deployment_dispatches ad WHERE ad.deployment_id=deployments.id),''),
		COALESCE((SELECT j.status FROM action_deployment_dispatches ad JOIN jobs j ON j.id=ad.job_id WHERE ad.deployment_id=deployments.id),''),
		COALESCE((SELECT qdd.question_dispatch_id FROM question_deployment_dispatches qdd WHERE qdd.deployment_id=deployments.id),''),
		COALESCE((SELECT qd.job_id FROM question_deployment_dispatches qdd JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id WHERE qdd.deployment_id=deployments.id),''),
		COALESCE((SELECT j.status FROM question_deployment_dispatches qdd JOIN question_dispatches qd ON qd.id=qdd.question_dispatch_id JOIN jobs j ON j.id=qd.job_id WHERE qdd.deployment_id=deployments.id),'')
		FROM deployments WHERE id=?`, id).
		Scan(&objectType, &objectID, &objectName, &revisionID, &revisionNumber, &status, &createdBy, &createdAt, &resolvedAt, &taskRunID,
			&actionDispatchID, &actionJobID, &actionJobStatus, &questionDispatchID, &questionJobID, &questionJobStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) { write(w, http.StatusNotFound, response{"error": "deployment_not_found"}) } else { write(w, http.StatusInternalServerError, response{"error": "deployment_read_failed"}) }
		return
	}
	sourceRows, err := s.db.QueryContext(r.Context(), "SELECT device_id,source_type,source_id,source_name FROM deployment_target_sources WHERE deployment_id=? ORDER BY device_id,source_type,source_id", id)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "deployment_source_read_failed"}); return }
	sources := make(map[string][]deviceTargetSource)
	for sourceRows.Next() {
		var deviceID string
		var source deviceTargetSource
		if err := sourceRows.Scan(&deviceID, &source.Type, &source.ID, &source.Name); err != nil { _ = sourceRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_source_read_failed"}); return }
		sources[deviceID] = append(sources[deviceID], source)
	}
	if err := sourceRows.Err(); err != nil { _ = sourceRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_source_read_failed"}); return }
	_ = sourceRows.Close()

	targetRows, err := s.db.QueryContext(r.Context(), "SELECT device_id FROM deployment_targets WHERE deployment_id=? ORDER BY device_id", id)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "deployment_target_read_failed"}); return }
	targets := make([]map[string]any, 0)
	for targetRows.Next() {
		var deviceID string
		if err := targetRows.Scan(&deviceID); err != nil { _ = targetRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_target_read_failed"}); return }
		targets = append(targets, map[string]any{"device_id": deviceID, "sources": sources[deviceID]})
	}
	if err := targetRows.Err(); err != nil { _ = targetRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_target_read_failed"}); return }
	_ = targetRows.Close()

	groupRows, err := s.db.QueryContext(r.Context(), "SELECT group_id,group_name FROM deployment_group_targets WHERE deployment_id=? ORDER BY group_id", id)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "deployment_group_read_failed"}); return }
	groups := make([]map[string]any, 0)
	for groupRows.Next() {
		var groupID int64
		var groupName string
		if err := groupRows.Scan(&groupID, &groupName); err != nil { _ = groupRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_group_read_failed"}); return }
		groups = append(groups, map[string]any{"group_id": groupID, "group_name": groupName})
	}
	if err := groupRows.Err(); err != nil { _ = groupRows.Close(); write(w, http.StatusInternalServerError, response{"error": "deployment_group_read_failed"}); return }
	_ = groupRows.Close()
	jobID, jobStatus := actionJobID, actionJobStatus
	if jobID == "" {
		jobID, jobStatus = questionJobID, questionJobStatus
	}
	write(w, http.StatusOK, response{
		"deployment": map[string]any{"id": id, "object_type": objectType, "object_id": objectID, "object_name": objectName,
			"object_revision_id": revisionID, "revision_number": revisionNumber, "status": status, "created_by": createdBy,
			"created_at": createdAt, "target_resolved_at": resolvedAt, "target_count": len(targets), "group_count": len(groups),
			"execution_started": taskRunID != "" || actionDispatchID != "" || questionDispatchID != "", "task_run_id": taskRunID,
			"action_dispatch_id": actionDispatchID, "question_dispatch_id": questionDispatchID, "job_id": jobID, "job_status": jobStatus},
		"groups": groups, "targets": targets,
	})
}
