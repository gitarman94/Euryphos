package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

var errActionArchived = errors.New("action_archived")

const (
	actionApprovalUnspecified = "unspecified"
	actionApprovalNotRequired = "not_required"
	actionApprovalRequired    = "required"
)

type actionDraftInput struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	ExecutorAction  string `json:"executor_action"`
	ApprovalPolicy  string `json:"approval_policy"`
}

type actionRevisionInput struct {
	ExecutorAction string `json:"executor_action"`
	ApprovalPolicy string `json:"approval_policy"`
}

type actionRevisionBinding struct {
	ActionID       string
	RevisionID     string
	RevisionNumber int64
	ExecutorAction string
	ApprovalPolicy string
	ActionStatus   string
	ActionName     string
}

// normalizeActionApprovalPolicy validates the metadata without implying an
// approval override or implementing a workflow that has not been specified.
func normalizeActionApprovalPolicy(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		value = actionApprovalUnspecified
	}
	switch value {
	case actionApprovalUnspecified, actionApprovalNotRequired, actionApprovalRequired:
		return value, true
	default:
		return "", false
	}
}

// createAction creates a first-class operation definition and immutable revision 1.
func (s *Server) createAction(w http.ResponseWriter, r *http.Request) {
	var in actionDraftInput
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	policy, policyOK := normalizeActionApprovalPolicy(in.ApprovalPolicy)
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 ||
		!supportedInstructionAction(in.ExecutorAction) || !policyOK {
		write(w, http.StatusBadRequest, response{"error": "invalid_action"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	actionID, revisionID := uuid(), uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO actions(
		id,name,description,status,created_by) VALUES(?,?,?,'active',?)`,
		actionID, in.Name, in.Description, actorID); err != nil {
		write(w, http.StatusConflict, response{"error": "action_name_conflict_or_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO action_revisions(
		id,action_id,revision_number,executor_action,approval_policy,created_by)
		VALUES(?,?,1,?,?,?)`, revisionID, actionID, in.ExecutorAction, policy, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "action.created", "success",
		"action", actionID, map[string]any{
			"name": in.Name, "revision_number": 1,
			"executor_action": in.ExecutorAction, "approval_policy": policy,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"action_id": actionID, "revision_id": revisionID,
		"revision_number": 1, "status": "active",
	})
}

// createActionRevision appends a new immutable version of an existing Action.
func (s *Server) createActionRevision(w http.ResponseWriter, r *http.Request) {
	actionID := strings.TrimSpace(r.PathValue("id"))
	if actionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_action_id"})
		return
	}
	var in actionRevisionInput
	if !decode(w, r, &in) {
		return
	}
	policy, policyOK := normalizeActionApprovalPolicy(in.ApprovalPolicy)
	if !supportedInstructionAction(in.ExecutorAction) || !policyOK {
		write(w, http.StatusBadRequest, response{"error": "invalid_action_revision"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	var status string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM actions WHERE id=?", actionID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "action_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "action_read_failed"})
		}
		return
	}
	if status == "archived" {
		write(w, http.StatusConflict, response{"error": "action_archived"})
		return
	}
	var revisionNumber int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision_number),0)+1
		FROM action_revisions WHERE action_id=?`, actionID).Scan(&revisionNumber); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_number_failed"})
		return
	}
	revisionID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO action_revisions(
		id,action_id,revision_number,executor_action,approval_policy,created_by)
		VALUES(?,?,?,?,?,?)`, revisionID, actionID, revisionNumber,
		in.ExecutorAction, policy, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, "UPDATE actions SET updated_at=CURRENT_TIMESTAMP WHERE id=?", actionID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "action.revision.created", "success",
		"action", actionID, map[string]any{
			"revision_id": revisionID, "revision_number": revisionNumber,
			"executor_action": in.ExecutorAction, "approval_policy": policy,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"action_id": actionID, "revision_id": revisionID,
		"revision_number": revisionNumber, "status": "created",
	})
}

// archiveAction prevents new instructions from referencing an Action while
// preserving all immutable revisions and historical instruction bindings.
func (s *Server) archiveAction(w http.ResponseWriter, r *http.Request) {
	actionID := strings.TrimSpace(r.PathValue("id"))
	if actionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_action_id"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, `UPDATE actions SET status='archived',updated_at=CURRENT_TIMESTAMP
		WHERE id=? AND status<>'archived'`, actionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_archive_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_archive_failed"})
		return
	}
	if changed == 0 {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM actions WHERE id=?", actionID).Scan(&exists); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_read_failed"})
			return
		}
		if exists == 0 {
			write(w, http.StatusNotFound, response{"error": "action_not_found"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_archive_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{"action_id": actionID, "status": "archived"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(ctx, tx, r, "user", actorID, "action.archived", "success",
		"action", actionID, map[string]any{"status": "archived"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_archive_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"action_id": actionID, "status": "archived"})
}

// listActions returns active and archived Action definitions with their latest revision summary.
func (s *Server) listActions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.name,a.description,a.status,a.created_by,
		a.created_at,a.updated_at,
		COALESCE((SELECT MAX(v.revision_number) FROM action_revisions v WHERE v.action_id=a.id),0),
		COALESCE((SELECT v.executor_action FROM action_revisions v WHERE v.action_id=a.id
			ORDER BY v.revision_number DESC LIMIT 1),''),
		COALESCE((SELECT v.approval_policy FROM action_revisions v WHERE v.action_id=a.id
			ORDER BY v.revision_number DESC LIMIT 1),'unspecified'),
		(SELECT count(*) FROM action_revisions v WHERE v.action_id=a.id)
		FROM actions a ORDER BY a.updated_at DESC,a.id LIMIT 200`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, description, status, createdBy, createdAt, updatedAt, executorAction, approvalPolicy string
		var latestRevision, revisionCount int64
		if err := rows.Scan(&id, &name, &description, &status, &createdBy, &createdAt, &updatedAt,
			&latestRevision, &executorAction, &approvalPolicy, &revisionCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "name": name, "description": description, "status": status,
			"created_by": createdBy, "created_at": createdAt, "updated_at": updatedAt,
			"latest_revision": latestRevision, "revision_count": revisionCount,
			"executor_action": executorAction, "approval_policy": approvalPolicy,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 200})
}

// getAction returns one Action and its immutable revision history.
func (s *Server) getAction(w http.ResponseWriter, r *http.Request) {
	actionID := strings.TrimSpace(r.PathValue("id"))
	if actionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_action_id"})
		return
	}
	var action map[string]any
	var id, name, description, status, createdBy, createdAt, updatedAt string
	if err := s.db.QueryRowContext(r.Context(), `SELECT id,name,description,status,created_by,created_at,updated_at
		FROM actions WHERE id=?`, actionID).
		Scan(&id, &name, &description, &status, &createdBy, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "action_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "action_read_failed"})
		}
		return
	}
	action = map[string]any{
		"id": id, "name": name, "description": description, "status": status,
		"created_by": createdBy, "created_at": createdAt, "updated_at": updatedAt,
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,revision_number,executor_action,approval_policy,created_by,created_at
		FROM action_revisions WHERE action_id=? ORDER BY revision_number`, actionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
		return
	}
	defer rows.Close()
	revisions := make([]map[string]any, 0)
	for rows.Next() {
		var revisionID, executorAction, approvalPolicy, author, created string
		var number int64
		if err := rows.Scan(&revisionID, &number, &executorAction, &approvalPolicy, &author, &created); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
			return
		}
		revisions = append(revisions, map[string]any{
			"id": revisionID, "revision_number": number, "executor_action": executorAction,
			"approval_policy": approvalPolicy, "created_by": author, "created_at": created,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"action": action, "revisions": revisions})
}

// loadActionRevision resolves one exact Action revision for an Instruction binding.
func loadActionRevision(ctx context.Context, tx *sql.Tx, actionID string, revisionNumber int64) (actionRevisionBinding, error) {
	var binding actionRevisionBinding
	if actionID == "" || revisionNumber < 1 {
		return binding, errors.New("action ID and positive revision number are required")
	}
	err := tx.QueryRowContext(ctx, `SELECT a.id,r.id,r.revision_number,r.executor_action,r.approval_policy,a.status,a.name
		FROM actions a JOIN action_revisions r ON r.action_id=a.id
		WHERE a.id=? AND r.revision_number=?`, actionID, revisionNumber).
		Scan(&binding.ActionID, &binding.RevisionID, &binding.RevisionNumber,
			&binding.ExecutorAction, &binding.ApprovalPolicy, &binding.ActionStatus, &binding.ActionName)
	if err != nil {
		return binding, err
	}
	if binding.ActionStatus == "archived" {
		return binding, errActionArchived
	}
	return binding, nil
}
