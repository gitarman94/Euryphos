package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

const maxInstructionPayloadBytes = 64 * 1024

var supportedInstructionActions = map[string]struct{}{
	"inventory.refresh": {},
	"patch.scan": {},
	"patch.install": {},
	"configuration.apply": {},
	"service.control": {},
	"device.reboot": {},
	"device.shutdown": {},
	"agent.update": {},
}

// normalizeInstructionPayload validates and normalizes an instruction payload.
func normalizeInstructionPayload(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "{}", nil
	}
	if len(raw) > maxInstructionPayloadBytes {
		return "", errors.New("instruction payload exceeds size limit")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return "", errors.New("instruction payload must be a JSON object")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", errors.New("instruction payload is invalid JSON")
	}
	return compact.String(), nil
}

// supportedInstructionAction checks whether an instruction action is supported.
func supportedInstructionAction(action string) bool {
	_, ok := supportedInstructionActions[action]
	return ok
}

type instructionDraftInput struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	Action               string          `json:"action,omitempty"`
	ActionID             string          `json:"action_id,omitempty"`
	ActionRevisionNumber int64           `json:"action_revision_number,omitempty"`
	Payload              json.RawMessage `json:"payload"`
}

type instructionRevisionInput struct {
	Action               string          `json:"action,omitempty"`
	ActionID             string          `json:"action_id,omitempty"`
	ActionRevisionNumber int64           `json:"action_revision_number,omitempty"`
	Payload              json.RawMessage `json:"payload"`
}

type instructionDispatchInput struct {
	RevisionNumber int64    `json:"revision_number"`
	DeviceIDs      []string `json:"device_ids"`
	GroupIDs       []int64  `json:"group_ids"`
}

// createInstruction creates an instruction and its initial revision.
func (s *Server) createInstruction(w http.ResponseWriter, r *http.Request) {
	var in instructionDraftInput
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	payload, payloadErr := normalizeInstructionPayload(in.Payload)
	legacyAction := in.ActionID == "" && in.ActionRevisionNumber == 0 && supportedInstructionAction(in.Action)
	catalogAction := in.ActionID != "" && in.Action == "" && in.ActionRevisionNumber > 0
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 ||
		(!legacyAction && !catalogAction) || payloadErr != nil ||
		(in.Action == "service.control" && !validServiceControlPayload([]byte(payload))) {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	action := in.Action
	var actionBinding *actionRevisionBinding
	if catalogAction {
		binding, loadErr := loadActionRevision(ctx, tx, in.ActionID, in.ActionRevisionNumber)
		if loadErr != nil {
			if errors.Is(loadErr, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "action_revision_not_found"})
			} else if errors.Is(loadErr, errActionArchived) {
				write(w, http.StatusConflict, response{"error": "action_archived"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "action_revision_read_failed"})
			}
			return
		}
		action = binding.ExecutorAction
		actionBinding = &binding
	}
	if !supportedInstructionAction(action) ||
		(action == "service.control" && !validServiceControlPayload([]byte(payload))) {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_action_payload"})
		return
	}
	instructionID := uuid()
	revisionID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO instructions(
		id,name,description,status,created_by) VALUES(?,?,?,'draft',?)`,
		instructionID, in.Name, in.Description, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_revisions(
		id,instruction_id,revision_number,action,payload_json,created_by)
		VALUES(?,?,1,?,?,?)`, revisionID, instructionID, action, payload, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_create_failed"})
		return
	}
	if actionBinding != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_action_bindings(
			instruction_revision_id,action_id,action_revision_id) VALUES(?,?,?)`,
			revisionID, actionBinding.ActionID, actionBinding.RevisionID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "instruction_action_binding_failed"})
			return
		}
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "instruction.created", "success",
		"instruction", instructionID, map[string]any{
			"name": in.Name, "revision_number": 1, "action": action,
			"action_id": func() string { if actionBinding == nil { return "" }; return actionBinding.ActionID }(),
			"action_revision_id": func() string { if actionBinding == nil { return "" }; return actionBinding.RevisionID }(),
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"instruction_id": instructionID, "revision_id": revisionID,
		"revision_number": 1, "status": "draft",
	})
}

// createInstructionRevision creates a numbered revision of an instruction.
func (s *Server) createInstructionRevision(w http.ResponseWriter, r *http.Request) {
	instructionID := strings.TrimSpace(r.PathValue("id"))
	if instructionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_id"})
		return
	}
	var in instructionRevisionInput
	if !decode(w, r, &in) {
		return
	}
	payload, payloadErr := normalizeInstructionPayload(in.Payload)
	legacyAction := in.ActionID == "" && in.ActionRevisionNumber == 0 && supportedInstructionAction(in.Action)
	catalogAction := in.ActionID != "" && in.Action == "" && in.ActionRevisionNumber > 0
	if (!legacyAction && !catalogAction) || payloadErr != nil ||
		(in.Action == "service.control" && !validServiceControlPayload([]byte(payload))) {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_revision"})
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
	if err := tx.QueryRowContext(ctx, "SELECT status FROM instructions WHERE id=?", instructionID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_read_failed"})
		}
		return
	}
	if status == "archived" {
		write(w, http.StatusConflict, response{"error": "instruction_archived"})
		return
	}
	action := in.Action
	var actionBinding *actionRevisionBinding
	if catalogAction {
		binding, loadErr := loadActionRevision(ctx, tx, in.ActionID, in.ActionRevisionNumber)
		if loadErr != nil {
			if errors.Is(loadErr, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "action_revision_not_found"})
			} else if errors.Is(loadErr, errActionArchived) {
				write(w, http.StatusConflict, response{"error": "action_archived"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "action_revision_read_failed"})
			}
			return
		}
		action = binding.ExecutorAction
		actionBinding = &binding
	}
	if !supportedInstructionAction(action) ||
		(action == "service.control" && !validServiceControlPayload([]byte(payload))) {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_action_payload"})
		return
	}
	var revisionNumber int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision_number),0)+1
		FROM instruction_revisions WHERE instruction_id=?`, instructionID).Scan(&revisionNumber); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_number_failed"})
		return
	}
	revisionID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_revisions(
		id,instruction_id,revision_number,action,payload_json,created_by)
		VALUES(?,?,?,?,?,?)`, revisionID, instructionID, revisionNumber, action, payload, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_create_failed"})
		return
	}
	if actionBinding != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_action_bindings(
			instruction_revision_id,action_id,action_revision_id) VALUES(?,?,?)`,
			revisionID, actionBinding.ActionID, actionBinding.RevisionID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "instruction_action_binding_failed"})
			return
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE instructions SET updated_at=CURRENT_TIMESTAMP WHERE id=?", instructionID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "instruction.revision.created", "success",
		"instruction", instructionID, map[string]any{
			"revision_id": revisionID, "revision_number": revisionNumber, "action": action,
			"action_id": func() string { if actionBinding == nil { return "" }; return actionBinding.ActionID }(),
			"action_revision_id": func() string { if actionBinding == nil { return "" }; return actionBinding.RevisionID }(),
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{
		"instruction_id": instructionID, "revision_id": revisionID,
		"revision_number": revisionNumber, "status": "created",
	})
}

// dispatchInstruction dispatches an instruction to its selected device targets.
func (s *Server) dispatchInstruction(w http.ResponseWriter, r *http.Request) {
	instructionID := strings.TrimSpace(r.PathValue("id"))
	var in instructionDispatchInput
	if instructionID == "" || !decode(w, r, &in) {
		if instructionID == "" {
			write(w, http.StatusBadRequest, response{"error": "invalid_instruction_id"})
		}
		return
	}
	if in.RevisionNumber < 1 || len(in.DeviceIDs) > maxDeviceTargetIDs ||
		len(in.GroupIDs) > maxDeviceTargetGroupIDs ||
		(len(in.DeviceIDs) == 0 && len(in.GroupIDs) == 0) {
		write(w, http.StatusBadRequest, response{"error": "invalid_instruction_targets_or_revision"})
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	var instructionStatus string
	if err := tx.QueryRowContext(ctx, "SELECT status FROM instructions WHERE id=?", instructionID).Scan(&instructionStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_read_failed"})
		}
		return
	}
	if instructionStatus == "archived" {
		write(w, http.StatusConflict, response{"error": "instruction_archived"})
		return
	}

	var revisionID, action, payload, actionApprovalPolicy, boundActionStatus string
	if err := tx.QueryRowContext(ctx, `SELECT v.id,v.action,v.payload_json,
		COALESCE(ar.approval_policy,''),COALESCE(a.status,'')
		FROM instruction_revisions v
		LEFT JOIN instruction_action_bindings b ON b.instruction_revision_id=v.id
		LEFT JOIN action_revisions ar ON ar.action_id=b.action_id AND ar.id=b.action_revision_id
		LEFT JOIN actions a ON a.id=b.action_id
		WHERE v.instruction_id=? AND v.revision_number=?`, instructionID, in.RevisionNumber).
		Scan(&revisionID, &action, &payload, &actionApprovalPolicy, &boundActionStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_revision_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_revision_read_failed"})
		}
		return
	}
	if boundActionStatus == "archived" {
		write(w, http.StatusConflict, response{"error": "action_archived"})
		return
	}
	if actionApprovalPolicy == actionApprovalRequired {
		write(w, http.StatusConflict, response{
			"error": "action_approval_required",
			"message": "This Action revision requires an approval workflow that is not yet available; dispatch is blocked.",
		})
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
			default:
				write(w, http.StatusBadRequest, response{"error": "invalid_instruction_targets"})
			}
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "instruction_target_resolution_failed"})
		return
	}
	if len(resolution.DeviceIDs) == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
		return
	}

	jobID := uuid()
	dispatchID := uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)",
		jobID, action, payload); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_job_create_failed"})
		return
	}
	for _, group := range resolution.Groups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_group_targets(job_id,group_id,group_name)
			VALUES(?,?,?)`, jobID, group.ID, group.Name); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_group_target_failed"})
			return
		}
	}
	for _, deviceID := range resolution.DeviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_target_failed"})
			return
		}
		for _, source := range resolution.Sources[deviceID] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_target_sources(
				job_id,device_id,source_type,source_id,source_name) VALUES(?,?,?,?,?)`,
				jobID, deviceID, source.Type, source.ID, source.Name); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_target_source_failed"})
				return
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO instruction_dispatches(
		id,instruction_id,revision_id,job_id,created_by) VALUES(?,?,?,?,?)`,
		dispatchID, instructionID, revisionID, jobID, actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_create_failed"})
		return
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_outbox_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE instructions SET status='dispatched',updated_at=CURRENT_TIMESTAMP
		WHERE id=? AND status<>'archived'`, instructionID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "instruction.dispatched", "success",
		"instruction", instructionID, map[string]any{
			"revision_number": in.RevisionNumber, "job_id": jobID,
			"target_count": len(resolution.DeviceIDs), "group_ids": in.GroupIDs,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_commit_failed"})
		return
	}
	write(w, http.StatusAccepted, response{
		"instruction_id": instructionID, "revision_id": revisionID,
		"revision_number": in.RevisionNumber, "dispatch_id": dispatchID,
		"job_id": jobID, "status": "queued",
		"target_count": len(resolution.DeviceIDs), "group_count": len(resolution.Groups),
	})
}

// listInstructions returns instructions matching the requested filters.
func (s *Server) listInstructions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT i.id,i.name,i.description,i.status,i.created_by,
		i.created_at,i.updated_at,COALESCE(MAX(v.revision_number),0),
		(SELECT count(*) FROM instruction_dispatches d WHERE d.instruction_id=i.id)
		FROM instructions i LEFT JOIN instruction_revisions v ON v.instruction_id=i.id
		GROUP BY i.id ORDER BY i.updated_at DESC,i.id LIMIT 100`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, description, status, createdBy, createdAt, updatedAt string
		var latestRevision, dispatchCount int64
		if err := rows.Scan(&id, &name, &description, &status, &createdBy,
			&createdAt, &updatedAt, &latestRevision, &dispatchCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "instruction_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "name": name, "description": description, "status": status,
			"created_by": createdBy, "created_at": createdAt, "updated_at": updatedAt,
			"latest_revision": latestRevision, "dispatch_count": dispatchCount,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getInstruction returns one instruction with its revision and dispatch details.
func (s *Server) getInstruction(w http.ResponseWriter, r *http.Request) {
	instructionID := strings.TrimSpace(r.PathValue("id"))
	var instruction map[string]any
	var id, name, description, status, createdBy, createdAt, updatedAt string
	if err := s.db.QueryRowContext(r.Context(), `SELECT id,name,description,status,created_by,created_at,updated_at
		FROM instructions WHERE id=?`, instructionID).
		Scan(&id, &name, &description, &status, &createdBy, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "instruction_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "instruction_read_failed"})
		}
		return
	}
	instruction = map[string]any{
		"id": id, "name": name, "description": description, "status": status,
		"created_by": createdBy, "created_at": createdAt, "updated_at": updatedAt,
	}

	revisionRows, err := s.db.QueryContext(r.Context(), `SELECT v.id,v.revision_number,v.action,v.payload_json,v.created_by,v.created_at,
		COALESCE(b.action_id,''),COALESCE(b.action_revision_id,''),COALESCE(a.name,''),
		COALESCE(ar.revision_number,0),COALESCE(ar.approval_policy,'')
		FROM instruction_revisions v
		LEFT JOIN instruction_action_bindings b ON b.instruction_revision_id=v.id
		LEFT JOIN actions a ON a.id=b.action_id
		LEFT JOIN action_revisions ar ON ar.action_id=b.action_id AND ar.id=b.action_revision_id
		WHERE v.instruction_id=? ORDER BY v.revision_number`, instructionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_list_failed"})
		return
	}
	revisions := make([]map[string]any, 0)
	for revisionRows.Next() {
		var revisionID, action, payload, author, created string
		var actionID, actionRevisionID, actionName, approvalPolicy string
		var number, actionRevisionNumber int64
		if err := revisionRows.Scan(&revisionID, &number, &action, &payload, &author, &created,
			&actionID, &actionRevisionID, &actionName, &actionRevisionNumber, &approvalPolicy); err != nil {
			_ = revisionRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "instruction_revision_list_failed"})
			return
		}
		var parsedPayload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(payload), &parsedPayload); err != nil {
			_ = revisionRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "instruction_revision_payload_invalid"})
			return
		}
		revision := map[string]any{
			"id": revisionID, "revision_number": number, "action": action,
			"payload": parsedPayload, "created_by": author, "created_at": created,
		}
		if actionID != "" {
			revision["action_reference"] = map[string]any{
				"action_id": actionID, "action_revision_id": actionRevisionID,
				"name": actionName, "revision_number": actionRevisionNumber,
				"approval_policy": approvalPolicy,
			}
		}
		revisions = append(revisions, revision)
	}
	if err := revisionRows.Err(); err != nil {
		_ = revisionRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_list_failed"})
		return
	}
	if err := revisionRows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_revision_list_failed"})
		return
	}

	dispatchRows, err := s.db.QueryContext(r.Context(), `SELECT d.id,d.revision_id,v.revision_number,d.job_id,j.status,d.created_by,d.dispatched_at
		FROM instruction_dispatches d
		JOIN instruction_revisions v ON v.id=d.revision_id
		JOIN jobs j ON j.id=d.job_id
		WHERE d.instruction_id=? ORDER BY d.dispatched_at DESC,d.id LIMIT 200`, instructionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_list_failed"})
		return
	}
	dispatches := make([]map[string]any, 0)
	for dispatchRows.Next() {
		var dispatchID, revisionID, jobID, jobStatus, author, dispatchedAt string
		var revisionNumber int64
		if err := dispatchRows.Scan(&dispatchID, &revisionID, &revisionNumber,
			&jobID, &jobStatus, &author, &dispatchedAt); err != nil {
			_ = dispatchRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_list_failed"})
			return
		}
		dispatches = append(dispatches, map[string]any{
			"id": dispatchID, "revision_id": revisionID, "revision_number": revisionNumber,
			"job_id": jobID, "job_status": jobStatus, "created_by": author, "dispatched_at": dispatchedAt,
		})
	}
	if err := dispatchRows.Err(); err != nil {
		_ = dispatchRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_list_failed"})
		return
	}
	if err := dispatchRows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "instruction_dispatch_list_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"instruction": instruction, "revisions": revisions,
		"dispatches": dispatches, "revision_count": len(revisions),
		"dispatch_count": len(dispatches),
	})
}

// loadInstructionDispatchSummary returns aggregated dispatch outcomes for an instruction.
func loadInstructionDispatchSummary(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, jobID string) (map[string]any, error) {
	var instructionID, name, revisionID, action string
	var revisionNumber int64
	err := queryer.QueryRowContext(ctx, `SELECT i.id,i.name,v.id,v.revision_number,v.action
		FROM instruction_dispatches d
		JOIN instructions i ON i.id=d.instruction_id
		JOIN instruction_revisions v ON v.id=d.revision_id
		WHERE d.job_id=?`, jobID).Scan(&instructionID, &name, &revisionID, &revisionNumber, &action)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": instructionID, "name": name, "revision_id": revisionID,
		"revision_number": revisionNumber, "action": action,
	}, nil
}
