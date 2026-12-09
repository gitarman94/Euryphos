package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

type policyAssignmentPlanInput struct {
	RevisionNumber int64    `json:"revision_number"`
	DeviceIDs      []string `json:"device_ids"`
	GroupIDs       []int64  `json:"group_ids"`
}

// createPolicyAssignmentPlan records an immutable, revision-pinned target plan.
// It does not activate or evaluate a Policy; runtime semantics remain separate.
func (s *Server) createPolicyAssignmentPlan(w http.ResponseWriter, r *http.Request) {
	policyID := strings.TrimSpace(r.PathValue("id"))
	if policyID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_id"})
		return
	}
	var in policyAssignmentPlanInput
	if !decode(w, r, &in) {
		return
	}
	if in.RevisionNumber < 1 || len(in.DeviceIDs) > maxDeviceTargetIDs ||
		len(in.GroupIDs) > maxDeviceTargetGroupIDs ||
		(len(in.DeviceIDs) == 0 && len(in.GroupIDs) == 0) {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_assignment_revision_or_targets"})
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

	var policyName, revisionID string
	var revisionNumber int64
	err = tx.QueryRowContext(ctx, `SELECT p.name,r.id,r.revision_number
		FROM policies p JOIN policy_revisions r ON r.policy_id=p.id
		WHERE p.id=? AND r.revision_number=?`, policyID, in.RevisionNumber).
		Scan(&policyName, &revisionID, &revisionNumber)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_revision_read_failed"})
			return
		}
		var exists int
		if readErr := tx.QueryRowContext(ctx, "SELECT 1 FROM policies WHERE id=?", policyID).Scan(&exists); readErr != nil {
			if errors.Is(readErr, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "policy_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "policy_read_failed"})
			}
		} else {
			write(w, http.StatusNotFound, response{"error": "policy_revision_not_found"})
		}
		return
	}

	resolution, err := resolveDeviceTargets(ctx, tx, in.DeviceIDs, in.GroupIDs)
	if err != nil {
		if selectionErr, ok := err.(*deviceTargetSelectionError); ok {
			switch selectionErr.code {
			case "invalid_group_ids":
				write(w, http.StatusBadRequest, response{"error": "invalid_group_ids"})
			case "group_not_found":
				write(w, http.StatusBadRequest, response{"error": "group_not_found", "group_id": selectionErr.groupID})
			case "target_limits_exceeded":
				write(w, http.StatusBadRequest, response{"error": "target_limits_exceeded"})
			default:
				write(w, http.StatusBadRequest, response{"error": "invalid_policy_assignment_targets"})
			}
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_resolution_failed"})
		}
		return
	}
	if len(resolution.DeviceIDs) == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
		return
	}

	planID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignment_plans(
		id,policy_id,policy_revision_id,policy_name,revision_number,status,created_by
	) VALUES(?,?,?,?,?,'planned',?)`, planID, policyID, revisionID, policyName, revisionNumber, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_create_failed"})
		return
	}
	if err := insertPolicyAssignmentPlanTargetSnapshot(ctx, tx, planID, resolution); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_snapshot_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "policy.assignment.planned", "success",
		"policy_assignment_plan", planID, map[string]any{
			"policy_id": policyID, "policy_revision_id": revisionID,
			"revision_number": revisionNumber, "target_count": len(resolution.DeviceIDs),
			"group_ids": in.GroupIDs,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"assignment_plan_id": planID, "policy_id": policyID, "policy_name": policyName,
		"policy_revision_id": revisionID, "revision_number": revisionNumber,
		"status": "planned", "target_count": len(resolution.DeviceIDs),
		"group_count": len(resolution.Groups), "enforcement_started": false,
	})
}

// insertPolicyAssignmentPlanTargetSnapshot stores the deduplicated devices and
// every direct/group inclusion source selected when the plan was created.
func insertPolicyAssignmentPlanTargetSnapshot(
	ctx context.Context,
	tx *sql.Tx,
	planID string,
	resolution deviceTargetResolution,
) error {
	for _, group := range resolution.Groups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignment_plan_groups(
			plan_id,group_id,group_name
		) VALUES(?,?,?)`, planID, group.ID, group.Name); err != nil {
			return err
		}
	}
	for _, deviceID := range resolution.DeviceIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignment_plan_targets(
			plan_id,device_id
		) VALUES(?,?)`, planID, deviceID); err != nil {
			return err
		}
		for _, source := range resolution.Sources[deviceID] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignment_plan_target_sources(
				plan_id,device_id,source_type,source_id,source_name
			) VALUES(?,?,?,?,?)`, planID, deviceID, source.Type, source.ID, source.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// listPolicyAssignmentPlans returns recent non-enforcing plans and their target counts.
func (s *Server) listPolicyAssignmentPlans(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT p.id,p.policy_id,p.policy_revision_id,p.policy_name,
		p.revision_number,p.status,p.created_by,p.created_at,p.target_resolved_at,
		COUNT(DISTINCT t.device_id),COUNT(DISTINCT g.group_id)
		FROM policy_assignment_plans p
		LEFT JOIN policy_assignment_plan_targets t ON t.plan_id=p.id
		LEFT JOIN policy_assignment_plan_groups g ON g.plan_id=p.id
		GROUP BY p.id ORDER BY p.created_at DESC,p.id LIMIT 100`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_list_failed"})
		return
	}
	defer rows.Close()

	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, policyID, revisionID, policyName, status, createdBy, createdAt, resolvedAt string
		var revisionNumber, targetCount, groupCount int64
		if err := rows.Scan(&id, &policyID, &revisionID, &policyName, &revisionNumber,
			&status, &createdBy, &createdAt, &resolvedAt, &targetCount, &groupCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "policy_id": policyID, "policy_name": policyName,
			"policy_revision_id": revisionID, "revision_number": revisionNumber,
			"status": status, "created_by": createdBy, "created_at": createdAt,
			"target_resolved_at": resolvedAt, "target_count": targetCount,
			"group_count": groupCount, "enforcement_started": false,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getPolicyAssignmentPlan returns the immutable revision, group and device snapshots.
func (s *Server) getPolicyAssignmentPlan(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var policyID, revisionID, policyName, status, createdBy, createdAt, resolvedAt string
	var revisionNumber int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT policy_id,policy_revision_id,policy_name,
		revision_number,status,created_by,created_at,target_resolved_at
		FROM policy_assignment_plans WHERE id=?`, id).Scan(
		&policyID, &revisionID, &policyName, &revisionNumber, &status, &createdBy, &createdAt, &resolvedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "policy_assignment_plan_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_read_failed"})
		}
		return
	}

	sourceRows, err := s.db.QueryContext(r.Context(), `SELECT device_id,source_type,source_id,source_name
		FROM policy_assignment_plan_target_sources WHERE plan_id=? ORDER BY device_id,source_type,source_id`, id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_source_read_failed"})
		return
	}
	sources := make(map[string][]deviceTargetSource)
	for sourceRows.Next() {
		var deviceID string
		var source deviceTargetSource
		if err := sourceRows.Scan(&deviceID, &source.Type, &source.ID, &source.Name); err != nil {
			_ = sourceRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_source_read_failed"})
			return
		}
		sources[deviceID] = append(sources[deviceID], source)
	}
	if err := sourceRows.Err(); err != nil {
		_ = sourceRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_source_read_failed"})
		return
	}
	_ = sourceRows.Close()

	targetRows, err := s.db.QueryContext(r.Context(), `SELECT device_id FROM policy_assignment_plan_targets
		WHERE plan_id=? ORDER BY device_id`, id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_target_read_failed"})
		return
	}
	targets := make([]map[string]any, 0)
	for targetRows.Next() {
		var deviceID string
		if err := targetRows.Scan(&deviceID); err != nil {
			_ = targetRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_target_read_failed"})
			return
		}
		targets = append(targets, map[string]any{"device_id": deviceID, "sources": sources[deviceID]})
	}
	if err := targetRows.Err(); err != nil {
		_ = targetRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_target_read_failed"})
		return
	}
	_ = targetRows.Close()

	groupRows, err := s.db.QueryContext(r.Context(), `SELECT group_id,group_name
		FROM policy_assignment_plan_groups WHERE plan_id=? ORDER BY group_id`, id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_group_read_failed"})
		return
	}
	groups := make([]map[string]any, 0)
	for groupRows.Next() {
		var groupID int64
		var groupName string
		if err := groupRows.Scan(&groupID, &groupName); err != nil {
			_ = groupRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_group_read_failed"})
			return
		}
		groups = append(groups, map[string]any{"group_id": groupID, "group_name": groupName})
	}
	if err := groupRows.Err(); err != nil {
		_ = groupRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_group_read_failed"})
		return
	}
	_ = groupRows.Close()

	write(w, http.StatusOK, response{
		"assignment_plan": map[string]any{
			"id": id, "policy_id": policyID, "policy_name": policyName,
			"policy_revision_id": revisionID, "revision_number": revisionNumber,
			"status": status, "created_by": createdBy, "created_at": createdAt,
			"target_resolved_at": resolvedAt, "target_count": len(targets),
			"group_count": len(groups), "enforcement_started": false,
		},
		"groups": groups, "targets": targets,
	})
}
