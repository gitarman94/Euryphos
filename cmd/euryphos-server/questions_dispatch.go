package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxInventoryQuestionFields = 64

type questionDispatchInput struct {
	RevisionNumber int64    `json:"revision_number"`
	DeviceIDs      []string `json:"device_ids"`
	GroupIDs       []int64  `json:"group_ids"`
}

type inventoryQuestionDefinition struct {
	Kind   string   `json:"kind"`
	Fields []string `json:"fields"`
}

// inventoryQuestionFieldExpressions is the complete read-only projection
// exposed by the first inventory Question evaluator. Values are fixed SQL
// expressions; Question JSON is never used as SQL or an Agent command.
var inventoryQuestionFieldExpressions = map[string]string{
	"hostname":                 "d.hostname",
	"fqdn":                     "d.fqdn",
	"os_family":                "d.os_family",
	"os_version":               "d.os_version",
	"os_architecture":          "d.os_architecture",
	"os_build":                 "d.os_build",
	"os_distribution":          "d.os_distribution",
	"os_distribution_version":  "d.os_distribution_version",
	"directory_domain":         "d.directory_domain",
	"organizational_unit":      "d.organizational_unit",
	"manufacturer":             "d.manufacturer",
	"model":                    "d.model",
	"serial_number":            "d.serial_number",
	"smbios_uuid":              "d.smbios_uuid",
	"chassis_type":             "d.chassis_type",
	"cpu_model":                "d.cpu_model",
	"cpu_vendor":               "d.cpu_vendor",
	"cpu_architecture":         "d.cpu_architecture",
	"cpu_physical_cores":       "d.cpu_physical_cores",
	"cpu_logical_processors":   "d.cpu_logical_processors",
	"memory_total_bytes":       "d.memory_total_bytes",
	"bios_version":             "d.bios_version",
	"bios_release_date":        "d.bios_release_date",
	"root_total_bytes":         "d.root_total_bytes",
	"root_free_bytes":          "d.root_free_bytes",
	"root_available_bytes":     "d.root_available_bytes",
	"free_bytes":               "d.root_free_bytes",
	"last_boot":                "d.last_boot",
	"uptime_seconds":           "d.uptime_seconds",
	"timezone":                 "d.timezone",
	"agent_version":            "d.agent_version",
	"local_ip":                 "d.local_ip",
	"mac_address":              "d.mac_address",
	"default_gateway":          "d.default_gateway",
	"connection_type":          "d.connection_type",
}

// parseInventoryQuestionDefinition fails closed for unknown Question kinds,
// unknown fields, empty projections and duplicate fields.
func parseInventoryQuestionDefinition(raw string) (inventoryQuestionDefinition, error) {
	var definition inventoryQuestionDefinition
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&definition); err != nil {
		return definition, errors.New("question_definition_invalid")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return definition, errors.New("question_definition_invalid")
	}
	if definition.Kind != "inventory" {
		return definition, errors.New("question_kind_not_supported")
	}
	if len(definition.Fields) == 0 || len(definition.Fields) > maxInventoryQuestionFields {
		return definition, errors.New("question_fields_required_or_limit_exceeded")
	}
	seen := make(map[string]struct{}, len(definition.Fields))
	for i, field := range definition.Fields {
		field = strings.TrimSpace(field)
		if field == "" || field != definition.Fields[i] {
			return definition, errors.New("question_field_invalid")
		}
		if _, ok := inventoryQuestionFieldExpressions[field]; !ok {
			return definition, errors.New("question_field_not_supported")
		}
		if _, duplicate := seen[field]; duplicate {
			return definition, errors.New("question_fields_duplicate")
		}
		seen[field] = struct{}{}
	}
	return definition, nil
}

type questionDispatchQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// createQuestionDispatch runs an immutable inventory Question revision by
// creating the existing Agent inventory.refresh Job. It preserves Job delivery
// semantics and snapshots field answers when each target reports success.
func (s *Server) createQuestionDispatch(w http.ResponseWriter, r *http.Request) {
	questionID := strings.TrimSpace(r.PathValue("id"))
	if questionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_question_id"})
		return
	}
	var in questionDispatchInput
	if !decode(w, r, &in) {
		return
	}
	if in.RevisionNumber < 1 || len(in.DeviceIDs) > maxDeviceTargetIDs ||
		len(in.GroupIDs) > maxDeviceTargetGroupIDs ||
		(len(in.DeviceIDs) == 0 && len(in.GroupIDs) == 0) {
		write(w, http.StatusBadRequest, response{"error": "invalid_question_dispatch_revision_or_targets"})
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

	var questionName, revisionID, definitionJSON string
	var revisionNumber int64
	err = tx.QueryRowContext(ctx, `SELECT q.name,r.id,r.revision_number,r.definition_json
		FROM questions q JOIN question_revisions r ON r.question_id=q.id
		WHERE q.id=? AND r.revision_number=?`, questionID, in.RevisionNumber).
		Scan(&questionName, &revisionID, &revisionNumber, &definitionJSON)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "question_revision_read_failed"})
			return
		}
		var exists int
		if readErr := tx.QueryRowContext(ctx, "SELECT 1 FROM questions WHERE id=?", questionID).Scan(&exists); readErr != nil {
			if errors.Is(readErr, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "question_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "question_read_failed"})
			}
		} else {
			write(w, http.StatusNotFound, response{"error": "question_revision_not_found"})
		}
		return
	}
	definition, err := parseInventoryQuestionDefinition(definitionJSON)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "question_not_executable", "reason": err.Error()})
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
				write(w, http.StatusBadRequest, response{"error": "invalid_question_dispatch_targets"})
			}
		} else {
			write(w, http.StatusInternalServerError, response{"error": "question_target_resolution_failed"})
		}
		return
	}
	if len(resolution.DeviceIDs) == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
		return
	}

	const refreshAction = "inventory.refresh"
	actionRevisionID, err := latestActionRevisionID(ctx, tx, refreshAction)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_refresh_action_revision_unavailable"})
		return
	}
	if err := validateActionDispatchTargets(ctx, tx, actionRevisionID, refreshAction, resolution.DeviceIDs); err != nil {
		if eligibilityErr, ok := err.(*actionDispatchEligibilityError); ok {
			write(w, http.StatusConflict, response{
				"error": eligibilityErr.Code, "action": eligibilityErr.Action,
				"unsupported_targets": eligibilityErr.Targets,
			})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "inventory_refresh_target_validation_failed"})
		}
		return
	}

	jobID, dispatchID := uuid(), uuid()
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?, '{}')", jobID, refreshAction); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_create_failed"})
		return
	}
	for _, group := range resolution.Groups {
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_group_targets(job_id,group_id,group_name)
			VALUES(?,?,?)`, jobID, group.ID, group.Name); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_job_group_target_failed"})
			return
		}
	}
	for _, deviceID := range resolution.DeviceIDs {
		if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", jobID, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_job_target_failed"})
			return
		}
		for _, source := range resolution.Sources[deviceID] {
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_target_sources(
				job_id,device_id,source_type,source_id,source_name
			) VALUES(?,?,?,?,?)`, jobID, deviceID, source.Type, source.ID, source.Name); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "question_job_target_source_failed"})
				return
			}
		}
	}
	fieldsJSON, err := json.Marshal(definition.Fields)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_field_encoding_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO question_dispatches(
		id,question_id,question_revision_id,revision_number,refresh_action_revision_id,
		job_id,fields_json,created_by
	) VALUES(?,?,?,?,?,?,?,?)`,
		dispatchID, questionID, revisionID, revisionNumber, actionRevisionID, jobID, string(fieldsJSON), actorID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_create_failed"})
		return
	}
	if err := recordInstructionExecutionTargets(ctx, tx, instructionExecutionRecord{
		SourceType: "question", SourceID: questionID, SourceRevisionID: revisionID,
		SourceRevisionNumber: revisionNumber, JobID: jobID, DeviceIDs: resolution.DeviceIDs,
		ActionID: refreshAction, ActionRevisionID: actionRevisionID, CreatedBy: actorID,
	}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_execution_record_create_failed"})
		return
	}
	if _, err := enqueueNATSWorkAvailableMessages(ctx, tx, jobID, s.serverNowUTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_job_outbox_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actorID, "question.dispatched", "success", "question", questionID,
		map[string]any{
			"question_revision_id": revisionID, "revision_number": revisionNumber,
			"dispatch_id": dispatchID, "job_id": jobID, "target_count": len(resolution.DeviceIDs),
			"group_ids": in.GroupIDs, "fields": definition.Fields,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_commit_failed"})
		return
	}
	write(w, http.StatusAccepted, response{
		"dispatch_id": dispatchID, "question_id": questionID, "question_name": questionName,
		"question_revision_id": revisionID, "revision_number": revisionNumber,
		"job_id": jobID, "action": refreshAction, "status": "queued",
		"target_count": len(resolution.DeviceIDs), "group_count": len(resolution.Groups),
		"fields": definition.Fields,
	})
}

// captureQuestionDispatchAnswer records the requested field projection in the
// same transaction that records a successful inventory.refresh Job result.
// Later inventory changes cannot rewrite this answer.
func captureQuestionDispatchAnswer(ctx context.Context, tx *sql.Tx, jobID, deviceID string) error {
	var dispatchID, fieldsJSON string
	err := tx.QueryRowContext(ctx, `SELECT id,fields_json FROM question_dispatches WHERE job_id=?`, jobID).
		Scan(&dispatchID, &fieldsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var fields []string
	if err := json.Unmarshal([]byte(fieldsJSON), &fields); err != nil || len(fields) == 0 || len(fields) > maxInventoryQuestionFields {
		return errors.New("stored Question field projection is invalid")
	}
	expressions := make([]string, len(fields))
	for i, field := range fields {
		expression, ok := inventoryQuestionFieldExpressions[field]
		if !ok {
			return errors.New("stored Question field projection contains an unsupported field")
		}
		expressions[i] = expression
	}
	query := "SELECT COALESCE(d.last_inventory_at,'')" 
	if len(expressions) > 0 {
		query += "," + strings.Join(expressions, ",")
	}
	query += " FROM devices d WHERE d.id=?"
	destinations := make([]any, len(fields)+1)
	scanArgs := make([]any, len(destinations))
	for i := range destinations {
		scanArgs[i] = &destinations[i]
	}
	if err := tx.QueryRowContext(ctx, query, deviceID).Scan(scanArgs...); err != nil {
		return err
	}
	observedAt, ok := destinations[0].(string)
	if !ok || strings.TrimSpace(observedAt) == "" {
		return errors.New("successful inventory.refresh result has no recorded inventory timestamp")
	}
	values := make(map[string]any, len(fields))
	for i, field := range fields {
		value := destinations[i+1]
		if raw, isBytes := value.([]byte); isBytes {
			value = string(raw)
		}
		values[field] = value
	}
	answer, err := json.Marshal(map[string]any{"fields": values, "observed_at": observedAt})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO question_dispatch_answers(
		dispatch_id,device_id,result_json,observed_at
	) VALUES(?,?,?,?)`, dispatchID, deviceID, string(answer), observedAt)
	return err
}

type questionDispatchSummary struct {
	ID                    string
	QuestionID            string
	QuestionRevisionID    string
	RevisionNumber        int64
	RefreshActionRevision string
	JobID                 string
	JobStatus             string
	CreatedBy             string
	CreatedAt             string
	Fields                []string
	TargetCount           int64
	CompletedCount        int64
	AnswerCount           int64
}

func loadQuestionDispatchSummary(ctx context.Context, queryer questionDispatchQueryer, dispatchID string) (questionDispatchSummary, error) {
	var summary questionDispatchSummary
	var fieldsJSON string
	err := queryer.QueryRowContext(ctx, `SELECT qd.id,qd.question_id,qd.question_revision_id,qd.revision_number,
		qd.refresh_action_revision_id,qd.job_id,j.status,qd.created_by,qd.created_at,qd.fields_json,
		(SELECT COUNT(*) FROM job_targets t WHERE t.job_id=qd.job_id),
		(SELECT COUNT(*) FROM job_targets t WHERE t.job_id=qd.job_id
			AND t.status IN ('succeeded','failed','cancelled','indeterminate','expired')),
		(SELECT COUNT(*) FROM question_dispatch_answers a WHERE a.dispatch_id=qd.id)
		FROM question_dispatches qd JOIN jobs j ON j.id=qd.job_id WHERE qd.id=?`, dispatchID).Scan(
		&summary.ID, &summary.QuestionID, &summary.QuestionRevisionID, &summary.RevisionNumber,
		&summary.RefreshActionRevision, &summary.JobID, &summary.JobStatus, &summary.CreatedBy,
		&summary.CreatedAt, &fieldsJSON, &summary.TargetCount, &summary.CompletedCount, &summary.AnswerCount)
	if err != nil {
		return summary, err
	}
	if err := json.Unmarshal([]byte(fieldsJSON), &summary.Fields); err != nil {
		return summary, err
	}
	return summary, nil
}

func questionDispatchSummaryJSON(summary questionDispatchSummary) map[string]any {
	return map[string]any{
		"id": summary.ID, "question_id": summary.QuestionID,
		"question_revision_id": summary.QuestionRevisionID, "revision_number": summary.RevisionNumber,
		"refresh_action_revision_id": summary.RefreshActionRevision, "job_id": summary.JobID,
		"job_status": summary.JobStatus, "created_by": summary.CreatedBy, "created_at": summary.CreatedAt,
		"fields": summary.Fields, "target_count": summary.TargetCount,
		"completed_count": summary.CompletedCount, "answer_count": summary.AnswerCount,
	}
}

// getQuestionDispatch returns the execution and answer-capture state for one dispatch.
func (s *Server) getQuestionDispatch(w http.ResponseWriter, r *http.Request) {
	dispatchID := strings.TrimSpace(r.PathValue("id"))
	if dispatchID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_dispatch_id"})
		return
	}
	summary, err := loadQuestionDispatchSummary(r.Context(), s.db, dispatchID)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "question_dispatch_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_read_failed"})
		return
	}
	write(w, http.StatusOK, response{"dispatch": questionDispatchSummaryJSON(summary)})
}

// listQuestionDispatches returns the newest 100 dispatches for a Question.
func (s *Server) listQuestionDispatches(w http.ResponseWriter, r *http.Request) {
	questionID := strings.TrimSpace(r.PathValue("id"))
	if questionID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_question_id"})
		return
	}
	var exists int
	if err := s.db.QueryRowContext(r.Context(), "SELECT 1 FROM questions WHERE id=?", questionID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "question_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "question_read_failed"})
		}
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT qd.id,qd.question_id,qd.question_revision_id,
		qd.revision_number,qd.refresh_action_revision_id,qd.job_id,j.status,qd.created_by,qd.created_at,
		qd.fields_json,
		(SELECT COUNT(*) FROM job_targets t WHERE t.job_id=qd.job_id),
		(SELECT COUNT(*) FROM job_targets t WHERE t.job_id=qd.job_id
			AND t.status IN ('succeeded','failed','cancelled','indeterminate','expired')),
		(SELECT COUNT(*) FROM question_dispatch_answers a WHERE a.dispatch_id=qd.id)
		FROM question_dispatches qd JOIN jobs j ON j.id=qd.job_id
		WHERE qd.question_id=? ORDER BY qd.created_at DESC,qd.id LIMIT 100`, questionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var summary questionDispatchSummary
		var fieldsJSON string
		if err := rows.Scan(
			&summary.ID, &summary.QuestionID, &summary.QuestionRevisionID, &summary.RevisionNumber,
			&summary.RefreshActionRevision, &summary.JobID, &summary.JobStatus, &summary.CreatedBy,
			&summary.CreatedAt, &fieldsJSON, &summary.TargetCount, &summary.CompletedCount, &summary.AnswerCount,
		); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_dispatch_list_failed"})
			return
		}
		if err := json.Unmarshal([]byte(fieldsJSON), &summary.Fields); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_dispatch_list_failed"})
			return
		}
		items = append(items, questionDispatchSummaryJSON(summary))
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getQuestionDispatchResults returns a paginated per-device execution and answer view.
func (s *Server) getQuestionDispatchResults(w http.ResponseWriter, r *http.Request) {
	dispatchID := strings.TrimSpace(r.PathValue("id"))
	if dispatchID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_dispatch_id"})
		return
	}
	summary, err := loadQuestionDispatchSummary(r.Context(), s.db, dispatchID)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "question_dispatch_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_read_failed"})
		return
	}
	page, err := positivePageParameter(r, "page", 1, int(^uint(0)>>1))
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	pageSize, err := positivePageParameter(r, "page_size", defaultJobResultsPageSize, maxJobResultsPageSize)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "maximum": maxJobResultsPageSize})
		return
	}
	maxInt := int(^uint(0) >> 1)
	if page-1 > maxInt/pageSize {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	offset := (page - 1) * pageSize
	rows, err := s.db.QueryContext(r.Context(), `SELECT t.device_id,COALESCE(d.hostname,''),t.status,
		COALESCE(t.error,''),t.updated_at,a.result_json,a.observed_at
		FROM job_targets t
		LEFT JOIN devices d ON d.id=t.device_id
		LEFT JOIN question_dispatch_answers a ON a.dispatch_id=? AND a.device_id=t.device_id
		WHERE t.job_id=? ORDER BY t.device_id LIMIT ? OFFSET ?`,
		dispatchID, summary.JobID, pageSize, offset)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_results_read_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0, pageSize)
	for rows.Next() {
		var deviceID, hostname, status, failure, updatedAt string
		var result, observedAt sql.NullString
		if err := rows.Scan(&deviceID, &hostname, &status, &failure, &updatedAt, &result, &observedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_dispatch_results_read_failed"})
			return
		}
		var answer any
		if result.Valid {
			if !json.Valid([]byte(result.String)) {
				write(w, http.StatusInternalServerError, response{"error": "stored_question_answer_invalid"})
				return
			}
			answer = json.RawMessage(result.String)
		}
		items = append(items, map[string]any{
			"device_id": deviceID, "hostname": hostname, "status": status,
			"error": failure, "updated_at": updatedAt,
			"answer": answer, "observed_at": observedAt.String,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_dispatch_results_read_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"dispatch": questionDispatchSummaryJSON(summary), "items": items, "count": len(items),
		"total": summary.TargetCount, "page": page, "page_size": pageSize,
		"has_more": offset+len(items) < int(summary.TargetCount),
	})
}
