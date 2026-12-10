package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// migratePolicyAssignmentLifecycle stores the non-enforcing assignment
// lifecycle separately from immutable Policy plans and their target snapshots.
func migratePolicyAssignmentLifecycle(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS policy_assignments (
			id TEXT PRIMARY KEY,
			plan_id TEXT NOT NULL UNIQUE REFERENCES policy_assignment_plans(id) ON DELETE RESTRICT,
			policy_id TEXT NOT NULL,
			policy_revision_id TEXT NOT NULL,
			policy_name TEXT NOT NULL,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			status TEXT NOT NULL DEFAULT 'assigned' CHECK(status IN ('assigned','withdrawn')),
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			withdrawn_by TEXT NOT NULL DEFAULT '',
			withdrawn_at TEXT,
			FOREIGN KEY(policy_id,policy_revision_id)
				REFERENCES policy_revisions(policy_id,id) ON DELETE RESTRICT,
			CHECK((status='assigned' AND withdrawn_by='' AND withdrawn_at IS NULL) OR
				(status='withdrawn' AND withdrawn_at IS NOT NULL))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignments_policy_history
			ON policy_assignments(policy_id,created_at DESC,id)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignments_status
			ON policy_assignments(status,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS policy_assignment_targets (
			assignment_id TEXT NOT NULL REFERENCES policy_assignments(id) ON DELETE RESTRICT,
			device_id TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'assigned' CHECK(status IN ('assigned','withdrawn')),
			assigned_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			withdrawn_at TEXT,
			PRIMARY KEY(assignment_id,device_id),
			CHECK((status='assigned' AND withdrawn_at IS NULL) OR
				(status='withdrawn' AND withdrawn_at IS NOT NULL))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignment_targets_device
			ON policy_assignment_targets(device_id,assignment_id)`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignments_immutable_identity
			BEFORE UPDATE ON policy_assignments
			WHEN OLD.id IS NOT NEW.id OR OLD.plan_id IS NOT NEW.plan_id OR
				OLD.policy_id IS NOT NEW.policy_id OR
				OLD.policy_revision_id IS NOT NEW.policy_revision_id OR
				OLD.policy_name IS NOT NEW.policy_name OR
				OLD.revision_number IS NOT NEW.revision_number OR
				OLD.created_by IS NOT NEW.created_by OR OLD.created_at IS NOT NEW.created_at
			BEGIN SELECT RAISE(ABORT, 'Policy assignment identity is immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignments_one_way_withdrawal
			BEFORE UPDATE ON policy_assignments
			WHEN NOT (OLD.status='assigned' AND NEW.status='withdrawn' AND
				OLD.withdrawn_by='' AND OLD.withdrawn_at IS NULL AND NEW.withdrawn_at IS NOT NULL)
			BEGIN SELECT RAISE(ABORT, 'Policy assignments can only transition once from assigned to withdrawn'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignments_immutable_delete
			BEFORE DELETE ON policy_assignments
			BEGIN SELECT RAISE(ABORT, 'Policy assignment history is immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_targets_one_way_withdrawal
			BEFORE UPDATE ON policy_assignment_targets
			WHEN NOT (OLD.status='assigned' AND NEW.status='withdrawn' AND
				OLD.assignment_id IS NEW.assignment_id AND OLD.device_id IS NEW.device_id AND
				OLD.assigned_at IS NEW.assigned_at AND OLD.withdrawn_at IS NULL AND
				NEW.withdrawn_at IS NOT NULL AND
				EXISTS(SELECT 1 FROM policy_assignments a
					WHERE a.id=OLD.assignment_id AND a.status='withdrawn'))
			BEGIN SELECT RAISE(ABORT, 'Policy assignment targets can only be withdrawn with their assignment'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_targets_immutable_delete
			BEFORE DELETE ON policy_assignment_targets
			BEGIN SELECT RAISE(ABORT, 'Policy assignment target history is immutable'); END`,
		`CREATE TABLE IF NOT EXISTS nats_policy_wake_outbox (
			message_id TEXT PRIMARY KEY,
			assignment_id TEXT NOT NULL,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			change_type TEXT NOT NULL CHECK(change_type IN ('assigned','withdrawn')),
			subject TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','published','acknowledged','retired')),
			publish_attempts INTEGER NOT NULL DEFAULT 0,
			last_published_at TEXT,
			acknowledged_at TEXT,
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_policy_wake_dispatch ON nats_policy_wake_outbox(status, updated_at, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_policy_wake_device ON nats_policy_wake_outbox(device_id, status, created_at)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (37)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize Policy assignment lifecycle schema: %w", err)
		}
	}
	return nil
}

// assignPolicyAssignmentPlan creates a lifecycle record from the plan's
// immutable Policy revision and resolved target snapshot. Assignment does not
// evaluate a Policy, create Jobs, or deliver policy state to Agents.
func (s *Server) assignPolicyAssignmentPlan(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("id"))
	if planID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_assignment_plan_id"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_begin_failed"})
		return
	}
	defer tx.Rollback()

	var existingID, existingStatus string
	err = tx.QueryRowContext(ctx, "SELECT id,status FROM policy_assignments WHERE plan_id=?", planID).
		Scan(&existingID, &existingStatus)
	if err == nil {
		if existingStatus == "withdrawn" {
			write(w, http.StatusConflict, response{
				"error": "policy_assignment_withdrawn_plan_cannot_be_reactivated",
				"assignment_id": existingID,
			})
			return
		}
		_ = tx.Rollback()
		s.writePolicyAssignmentAccepted(w, http.StatusOK, existingID, true)
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_lookup_failed"})
		return
	}

	var policyID, revisionID, policyName, planStatus string
	var revisionNumber int64
	err = tx.QueryRowContext(ctx, `SELECT policy_id,policy_revision_id,policy_name,revision_number,status
		FROM policy_assignment_plans WHERE id=?`, planID).
		Scan(&policyID, &revisionID, &policyName, &revisionNumber, &planStatus)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "policy_assignment_plan_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_read_failed"})
		return
	}
	if planStatus != "planned" {
		write(w, http.StatusConflict, response{"error": "policy_assignment_plan_not_assignable"})
		return
	}
	var targetCount, groupCount int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM policy_assignment_plan_targets WHERE plan_id=?", planID).
		Scan(&targetCount); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_target_count_failed"})
		return
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM policy_assignment_plan_groups WHERE plan_id=?", planID).
		Scan(&groupCount); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_plan_group_count_failed"})
		return
	}
	if targetCount == 0 {
		write(w, http.StatusConflict, response{"error": "policy_assignment_plan_has_no_targets"})
		return
	}

	assignmentID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignments(
		id,plan_id,policy_id,policy_revision_id,policy_name,revision_number,status,created_by
	) VALUES(?,?,?,?,?,?,'assigned',?)`,
		assignmentID, planID, policyID, revisionID, policyName, revisionNumber, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO policy_assignment_targets(assignment_id,device_id)
		SELECT ?,device_id FROM policy_assignment_plan_targets WHERE plan_id=? ORDER BY device_id`,
		assignmentID, planID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_snapshot_failed"})
		return
	}
	if _, err := enqueueNATSPolicySyncWakeMessages(ctx, tx, assignmentID, "assigned", s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_nats_wake_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "policy.assignment.assigned", "success",
		"policy_assignment", assignmentID, map[string]any{
			"plan_id": planID, "policy_id": policyID, "policy_revision_id": revisionID,
			"revision_number": revisionNumber, "target_count": targetCount, "group_count": groupCount,
			"enforcement_started": false,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_commit_failed"})
		return
	}
	s.writePolicyAssignmentAccepted(w, http.StatusCreated, assignmentID, false)
}

// writePolicyAssignmentAccepted returns assignment state without implying that
// Policy evaluation or endpoint enforcement has started.
func (s *Server) writePolicyAssignmentAccepted(w http.ResponseWriter, status int, assignmentID string, alreadyAssigned bool) {
	var planID, policyID, revisionID, policyName, assignmentStatus, createdBy, createdAt string
	var revisionNumber, targetCount, groupCount int64
	var withdrawnBy, withdrawnAt string
	err := s.db.QueryRow(`SELECT a.plan_id,a.policy_id,a.policy_revision_id,a.policy_name,a.revision_number,
		a.status,a.created_by,a.created_at,a.withdrawn_by,COALESCE(a.withdrawn_at,''),
		(SELECT count(*) FROM policy_assignment_targets t WHERE t.assignment_id=a.id),
		(SELECT count(*) FROM policy_assignment_plan_groups g WHERE g.plan_id=a.plan_id)
		FROM policy_assignments a WHERE a.id=?`, assignmentID).Scan(
		&planID, &policyID, &revisionID, &policyName, &revisionNumber, &assignmentStatus,
		&createdBy, &createdAt, &withdrawnBy, &withdrawnAt, &targetCount, &groupCount)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_read_failed"})
		return
	}
	write(w, status, response{
		"assignment_id": assignmentID, "plan_id": planID, "policy_id": policyID,
		"policy_revision_id": revisionID, "policy_name": policyName, "revision_number": revisionNumber,
		"status": assignmentStatus, "created_by": createdBy, "created_at": createdAt,
		"withdrawn_by": withdrawnBy, "withdrawn_at": withdrawnAt,
		"target_count": targetCount, "group_count": groupCount,
		"already_assigned": alreadyAssigned, "enforcement_started": false,
		"evaluation_status": "not_implemented",
	})
}

// listPolicyAssignments returns current and withdrawn assignment records.
func (s *Server) listPolicyAssignments(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.plan_id,a.policy_id,a.policy_revision_id,
		a.policy_name,a.revision_number,a.status,a.created_by,a.created_at,a.withdrawn_by,
		COALESCE(a.withdrawn_at,''),COUNT(DISTINCT t.device_id),COUNT(DISTINCT g.group_id)
		FROM policy_assignments a
		LEFT JOIN policy_assignment_targets t ON t.assignment_id=a.id
		LEFT JOIN policy_assignment_plan_groups g ON g.plan_id=a.plan_id
		GROUP BY a.id ORDER BY a.created_at DESC,a.id DESC LIMIT 100`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, planID, policyID, revisionID, policyName, status, actor, createdAt, withdrawnBy, withdrawnAt string
		var revisionNumber, targetCount, groupCount int64
		if err := rows.Scan(&id, &planID, &policyID, &revisionID, &policyName, &revisionNumber,
			&status, &actor, &createdAt, &withdrawnBy, &withdrawnAt, &targetCount, &groupCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "plan_id": planID, "policy_id": policyID, "policy_revision_id": revisionID,
			"policy_name": policyName, "revision_number": revisionNumber, "status": status,
			"created_by": actor, "created_at": createdAt, "withdrawn_by": withdrawnBy,
			"withdrawn_at": withdrawnAt, "target_count": targetCount, "group_count": groupCount,
			"enforcement_started": false, "evaluation_status": "not_implemented",
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getPolicyAssignment returns the frozen target set, original inclusion sources,
// and selected group-name snapshots for an assignment.
func (s *Server) getPolicyAssignment(w http.ResponseWriter, r *http.Request) {
	assignmentID := strings.TrimSpace(r.PathValue("id"))
	if assignmentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_assignment_id"})
		return
	}
	var planID, policyID, revisionID, policyName, status, actor, createdAt, withdrawnBy, withdrawnAt string
	var revisionNumber int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT plan_id,policy_id,policy_revision_id,policy_name,
		revision_number,status,created_by,created_at,withdrawn_by,COALESCE(withdrawn_at,'')
		FROM policy_assignments WHERE id=?`, assignmentID).Scan(
		&planID, &policyID, &revisionID, &policyName, &revisionNumber,
		&status, &actor, &createdAt, &withdrawnBy, &withdrawnAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "policy_assignment_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_read_failed"})
		}
		return
	}

	sourceRows, err := s.db.QueryContext(r.Context(), `SELECT device_id,source_type,source_id,source_name
		FROM policy_assignment_plan_target_sources WHERE plan_id=? ORDER BY device_id,source_type,source_id`, planID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_source_read_failed"})
		return
	}
	sources := make(map[string][]deviceTargetSource)
	for sourceRows.Next() {
		var deviceID string
		var source deviceTargetSource
		if err := sourceRows.Scan(&deviceID, &source.Type, &source.ID, &source.Name); err != nil {
			_ = sourceRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_source_read_failed"})
			return
		}
		sources[deviceID] = append(sources[deviceID], source)
	}
	if err := sourceRows.Err(); err != nil {
		_ = sourceRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_source_read_failed"})
		return
	}
	_ = sourceRows.Close()

	targetRows, err := s.db.QueryContext(r.Context(), `SELECT device_id,status,COALESCE(withdrawn_at,'')
		FROM policy_assignment_targets WHERE assignment_id=? ORDER BY device_id`, assignmentID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_read_failed"})
		return
	}
	targets := make([]map[string]any, 0)
	for targetRows.Next() {
		var deviceID, targetStatus, targetWithdrawnAt string
		if err := targetRows.Scan(&deviceID, &targetStatus, &targetWithdrawnAt); err != nil {
			_ = targetRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_read_failed"})
			return
		}
		targets = append(targets, map[string]any{
			"device_id": deviceID, "status": targetStatus,
			"withdrawn_at": targetWithdrawnAt, "sources": sources[deviceID],
		})
	}
	if err := targetRows.Err(); err != nil {
		_ = targetRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_read_failed"})
		return
	}
	_ = targetRows.Close()

	groupRows, err := s.db.QueryContext(r.Context(), `SELECT group_id,group_name
		FROM policy_assignment_plan_groups WHERE plan_id=? ORDER BY group_id`, planID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_group_read_failed"})
		return
	}
	groups := make([]map[string]any, 0)
	for groupRows.Next() {
		var groupID int64
		var groupName string
		if err := groupRows.Scan(&groupID, &groupName); err != nil {
			_ = groupRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_group_read_failed"})
			return
		}
		groups = append(groups, map[string]any{"group_id": groupID, "group_name": groupName})
	}
	if err := groupRows.Err(); err != nil {
		_ = groupRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_group_read_failed"})
		return
	}
	_ = groupRows.Close()

	write(w, http.StatusOK, response{
		"assignment": map[string]any{
			"id": assignmentID, "plan_id": planID, "policy_id": policyID,
			"policy_revision_id": revisionID, "policy_name": policyName, "revision_number": revisionNumber,
			"status": status, "created_by": actor, "created_at": createdAt,
			"withdrawn_by": withdrawnBy, "withdrawn_at": withdrawnAt,
			"target_count": len(targets), "group_count": len(groups),
			"enforcement_started": false, "evaluation_status": "not_implemented",
		},
		"groups": groups, "targets": targets,
	})
}

// withdrawPolicyAssignment performs a one-way withdrawal of the assignment
// record and every target captured by its immutable source plan. It does not
// send an unenforcement command; the current Policy runtime is non-enforcing.
func (s *Server) withdrawPolicyAssignment(w http.ResponseWriter, r *http.Request) {
	assignmentID := strings.TrimSpace(r.PathValue("id"))
	if assignmentID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_assignment_id"})
		return
	}
	var input struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if len(input.Reason) < 10 || len(input.Reason) > 1000 {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_withdrawal_reason"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_withdrawal_begin_failed"})
		return
	}
	defer tx.Rollback()

	var status, policyID, revisionID string
	var revisionNumber int64
	if err := tx.QueryRowContext(ctx, `SELECT status,policy_id,policy_revision_id,revision_number
		FROM policy_assignments WHERE id=?`, assignmentID).Scan(
		&status, &policyID, &revisionID, &revisionNumber); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "policy_assignment_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_assignment_read_failed"})
		}
		return
	}
	if status == "withdrawn" {
		_ = tx.Rollback()
		s.writePolicyAssignmentAccepted(w, http.StatusOK, assignmentID, true)
		return
	}

	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `UPDATE policy_assignments
		SET status='withdrawn',withdrawn_by=?,withdrawn_at=CURRENT_TIMESTAMP
		WHERE id=? AND status='assigned'`, actorID, assignmentID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_withdrawal_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE policy_assignment_targets
		SET status='withdrawn',withdrawn_at=CURRENT_TIMESTAMP
		WHERE assignment_id=? AND status='assigned'`, assignmentID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_target_withdrawal_failed"})
		return
	}
	if _, err := enqueueNATSPolicySyncWakeMessages(ctx, tx, assignmentID, "withdrawn", s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_withdrawal_nats_wake_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "policy.assignment.withdrawn", "success",
		"policy_assignment", assignmentID, map[string]any{
			"policy_id": policyID, "policy_revision_id": revisionID,
			"revision_number": revisionNumber, "reason": input.Reason,
			"policy_evaluation_or_endpoint_enforcement": "not_implemented",
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_assignment_withdrawal_commit_failed"})
		return
	}
	s.writePolicyAssignmentAccepted(w, http.StatusOK, assignmentID, false)
}
