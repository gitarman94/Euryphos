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

const (
	maxQuestionDefinitionBytes = 64 * 1024
	maxTaskSteps                = 100
)

type questionInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Definition  json.RawMessage `json:"definition"`
}

func normalizeQuestionDefinition(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "{}", nil
	}
	if len(raw) > maxQuestionDefinitionBytes {
		return "", errors.New("question definition exceeds size limit")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return "", errors.New("question definition must be a JSON object")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", errors.New("invalid question definition")
	}
	return compact.String(), nil
}

// createQuestion creates a Question and its first immutable definition revision.
func (s *Server) createQuestion(w http.ResponseWriter, r *http.Request) {
	var in questionInput
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	definition, err := normalizeQuestionDefinition(in.Definition)
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 || err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_question"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	id, revisionID := uuid(), uuid()
	actor := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO questions(id,name,description,created_by) VALUES(?,?,?,?)",
		id, in.Name, in.Description, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO question_revisions(id,question_id,revision_number,definition_json,created_by) VALUES(?,?,1,?,?)",
		revisionID, id, definition, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "question.created", "success", "question", id,
		map[string]any{"revision_number": 1}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"question_id": id, "revision_id": revisionID, "revision_number": 1})
}

// createQuestionRevision appends a new immutable Question definition revision.
func (s *Server) createQuestionRevision(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_question_id"})
		return
	}
	var in questionInput
	if !decode(w, r, &in) {
		return
	}
	definition, err := normalizeQuestionDefinition(in.Definition)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_question_revision"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM questions WHERE id=?", id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "question_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "question_read_failed"})
		}
		return
	}
	var number int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision_number),0)+1 FROM question_revisions WHERE question_id=?", id).Scan(&number); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_number_failed"})
		return
	}
	revisionID, actor := uuid(), sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO question_revisions(id,question_id,revision_number,definition_json,created_by) VALUES(?,?,?,?,?)",
		revisionID, id, number, definition, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, "UPDATE questions SET updated_at=CURRENT_TIMESTAMP WHERE id=?", id); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "question.revision.created", "success", "question", id,
		map[string]any{"revision_id": revisionID, "revision_number": number}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"question_id": id, "revision_id": revisionID, "revision_number": number})
}

// listQuestions returns the Question catalog and latest revision numbers.
func (s *Server) listQuestions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT q.id,q.name,q.description,q.created_by,q.created_at,q.updated_at,COALESCE(MAX(v.revision_number),0) FROM questions q LEFT JOIN question_revisions v ON v.question_id=q.id GROUP BY q.id ORDER BY q.updated_at DESC,q.id LIMIT 100")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, description, actor, created, updated string
		var latest int64
		if err := rows.Scan(&id, &name, &description, &actor, &created, &updated, &latest); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_list_failed"})
			return
		}
		items = append(items, map[string]any{"id": id, "name": name, "description": description, "created_by": actor, "created_at": created, "updated_at": updated, "latest_revision": latest})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getQuestion returns the Question definition and its complete revision history.
func (s *Server) getQuestion(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var name, description, actor, created, updated string
	if err := s.db.QueryRowContext(r.Context(), "SELECT name,description,created_by,created_at,updated_at FROM questions WHERE id=?", id).
		Scan(&name, &description, &actor, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "question_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "question_read_failed"})
		}
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,revision_number,definition_json,created_by,created_at FROM question_revisions WHERE question_id=? ORDER BY revision_number", id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "question_revision_list_failed"})
		return
	}
	revisions := make([]map[string]any, 0)
	for rows.Next() {
		var revisionID, definition, author, timestamp string
		var number int64
		if err := rows.Scan(&revisionID, &number, &definition, &author, &timestamp); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "question_revision_list_failed"})
			return
		}
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal([]byte(definition), &parsed); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "question_revision_definition_invalid"})
			return
		}
		revisions = append(revisions, map[string]any{"id": revisionID, "revision_number": number, "definition": parsed, "created_by": author, "created_at": timestamp})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		write(w, http.StatusInternalServerError, response{"error": "question_revision_list_failed"})
		return
	}
	_ = rows.Close()
	write(w, http.StatusOK, response{
		"question": map[string]any{"id": id, "name": name, "description": description, "created_by": actor, "created_at": created, "updated_at": updated},
		"revisions": revisions, "revision_count": len(revisions),
	})
}

type taskStepInput struct {
	Type               string          `json:"type"`
	QuestionRevisionID string          `json:"question_revision_id"`
	ActionRevisionID   string          `json:"action_revision_id"`
	Payload            json.RawMessage `json:"payload,omitempty"`
}

type taskStepValidationError struct {
	Code string
}

func (e *taskStepValidationError) Error() string { return e.Code }

type taskInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	FailureMode string          `json:"failure_mode"`
	Steps       []taskStepInput `json:"steps"`
}

func validTaskRevisionInput(in taskInput) bool {
	if (in.FailureMode != "stop_on_error" && in.FailureMode != "continue_on_failure") ||
		len(in.Steps) == 0 || len(in.Steps) > maxTaskSteps {
		return false
	}
	for _, step := range in.Steps {
		switch step.Type {
		case "question":
			if strings.TrimSpace(step.QuestionRevisionID) == "" || strings.TrimSpace(step.ActionRevisionID) != "" ||
				len(step.Payload) != 0 {
				return false
			}
		case "action":
			if strings.TrimSpace(step.ActionRevisionID) == "" || strings.TrimSpace(step.QuestionRevisionID) != "" ||
				!validTaskPayloadObject(step.Payload) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validTaskInput(in taskInput) bool {
	return strings.TrimSpace(in.Name) != "" && len(strings.TrimSpace(in.Name)) <= 100 &&
		len(strings.TrimSpace(in.Description)) <= 500 && validTaskRevisionInput(in)
}

func insertTaskRevision(ctx context.Context, tx *sql.Tx, taskID string, number int64, in taskInput, actor string) (string, int, error) {
	revisionID := uuid()
	if _, err := tx.ExecContext(ctx, "INSERT INTO task_revisions(id,task_id,revision_number,failure_mode,created_by) VALUES(?,?,?,?,?)",
		revisionID, taskID, number, in.FailureMode, actor); err != nil {
		return "", 0, err
	}
	for index, step := range in.Steps {
		if step.Type == "question" {
			var exists int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM question_revisions WHERE id=?", step.QuestionRevisionID).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				return "", index + 1, errors.New("question_revision_not_found")
			}
			if err != nil {
				return "", index + 1, err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO task_revision_steps(task_revision_id,step_number,step_type,question_revision_id) VALUES(?,?,'question',?)",
				revisionID, index+1, step.QuestionRevisionID); err != nil {
				return "", index + 1, err
			}
		} else {
			var actionID string
			err := tx.QueryRowContext(ctx, "SELECT action_id FROM action_revisions WHERE id=?", step.ActionRevisionID).Scan(&actionID)
			if errors.Is(err, sql.ErrNoRows) {
				return "", index + 1, errors.New("action_revision_not_found")
			}
			if err != nil {
				return "", index + 1, err
			}
			payload, err := normalizeTaskActionPayload(actionID, step.Payload)
			if err != nil {
				return "", index + 1, &taskStepValidationError{Code: "task_step_payload_invalid"}
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO task_revision_steps(task_revision_id,step_number,step_type,action_revision_id,action_payload_json) VALUES(?,?,'action',?,?)",
				revisionID, index+1, step.ActionRevisionID, string(payload)); err != nil {
				return "", index + 1, err
			}
		}
	}
	return revisionID, 0, nil
}

// createTask creates a reusable ordered workflow and pins exact Question/Action revisions.
func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if !validTaskInput(in) {
		write(w, http.StatusBadRequest, response{"error": "invalid_task", "allowed_failure_modes": []string{"stop_on_error", "continue_on_failure"}, "maximum_steps": maxTaskSteps})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	id, actor := uuid(), sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO tasks(id,name,description,created_by) VALUES(?,?,?,?)", id, in.Name, in.Description, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_create_failed"})
		return
	}
	revisionID, step, err := insertTaskRevision(ctx, tx, id, 1, in, actor)
	if err != nil {
		if step > 0 {
			errorCode := "task_step_revision_not_found"
			var validationErr *taskStepValidationError
			if errors.As(err, &validationErr) {
				errorCode = validationErr.Code
			}
			write(w, http.StatusBadRequest, response{"error": errorCode, "step_number": step})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "task_revision_create_failed"})
		}
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "task.created", "success", "task", id, map[string]any{"revision_number": 1, "step_count": len(in.Steps)}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"task_id": id, "revision_id": revisionID, "revision_number": 1})
}

// createTaskRevision appends an immutable workflow revision without changing prior pins.
func (s *Server) createTaskRevision(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var in taskInput
	if id == "" || !decode(w, r, &in) {
		if id == "" {
			write(w, http.StatusBadRequest, response{"error": "invalid_task_id"})
		}
		return
	}
	if !validTaskRevisionInput(in) {
		write(w, http.StatusBadRequest, response{"error": "invalid_task_revision"})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM tasks WHERE id=?", id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "task_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "task_read_failed"})
		}
		return
	}
	var number int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision_number),0)+1 FROM task_revisions WHERE task_id=?", id).Scan(&number); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_revision_number_failed"})
		return
	}
	actor := sessionUserID(r, s.db)
	revisionID, step, err := insertTaskRevision(ctx, tx, id, number, in, actor)
	if err != nil {
		if step > 0 {
			errorCode := "task_step_revision_not_found"
			var validationErr *taskStepValidationError
			if errors.As(err, &validationErr) {
				errorCode = validationErr.Code
			}
			write(w, http.StatusBadRequest, response{"error": errorCode, "step_number": step})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "task_revision_create_failed"})
		}
		return
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET updated_at=CURRENT_TIMESTAMP WHERE id=?", id); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "task.revision.created", "success", "task", id, map[string]any{"revision_id": revisionID, "revision_number": number, "step_count": len(in.Steps)}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_revision_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"task_id": id, "revision_id": revisionID, "revision_number": number})
}

// listTasks returns the Task catalog and latest revision/step counts.
func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT t.id,t.name,t.description,t.created_by,t.created_at,t.updated_at,COALESCE(MAX(v.revision_number),0),COALESCE((SELECT count(*) FROM task_revision_steps step JOIN task_revisions latest ON latest.id=step.task_revision_id WHERE latest.task_id=t.id AND latest.revision_number=COALESCE((SELECT MAX(v2.revision_number) FROM task_revisions v2 WHERE v2.task_id=t.id),0)),0) FROM tasks t LEFT JOIN task_revisions v ON v.task_id=t.id GROUP BY t.id ORDER BY t.updated_at DESC,t.id LIMIT 100")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, description, actor, created, updated string
		var latest, steps int64
		if err := rows.Scan(&id, &name, &description, &actor, &created, &updated, &latest, &steps); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_list_failed"})
			return
		}
		items = append(items, map[string]any{"id": id, "name": name, "description": description, "created_by": actor, "created_at": created, "updated_at": updated, "latest_revision": latest, "latest_step_count": steps})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getTask returns every Task revision and the exact revision IDs pinned by each ordered step.
func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var name, description, actor, created, updated string
	if err := s.db.QueryRowContext(r.Context(), "SELECT name,description,created_by,created_at,updated_at FROM tasks WHERE id=?", id).
		Scan(&name, &description, &actor, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "task_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "task_read_failed"})
		}
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,revision_number,failure_mode,created_by,created_at FROM task_revisions WHERE task_id=? ORDER BY revision_number", id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_revision_list_failed"})
		return
	}
	type revision struct {
		ID          string `json:"id"`
		Number      int64  `json:"revision_number"`
		FailureMode string `json:"failure_mode"`
		CreatedBy   string `json:"created_by"`
		CreatedAt   string `json:"created_at"`
		Steps       []map[string]any `json:"steps"`
	}
	revisions := make([]revision, 0)
	for rows.Next() {
		var v revision
		if err := rows.Scan(&v.ID, &v.Number, &v.FailureMode, &v.CreatedBy, &v.CreatedAt); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_revision_list_failed"})
			return
		}
		v.Steps = make([]map[string]any, 0)
		revisions = append(revisions, v)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		write(w, http.StatusInternalServerError, response{"error": "task_revision_list_failed"})
		return
	}
	_ = rows.Close()
	for i := range revisions {
		stepRows, err := s.db.QueryContext(r.Context(), "SELECT s.step_number,s.step_type,COALESCE(qr.question_id,''),COALESCE(q.name,''),COALESCE(qr.revision_number,0),COALESCE(qr.id,''),COALESCE(ar.action_id,''),COALESCE(ar.name,''),COALESCE(ar.revision_number,0),COALESCE(ar.id,''),COALESCE(s.action_payload_json,'{}') FROM task_revision_steps s LEFT JOIN question_revisions qr ON qr.id=s.question_revision_id LEFT JOIN questions q ON q.id=qr.question_id LEFT JOIN action_revisions ar ON ar.id=s.action_revision_id WHERE s.task_revision_id=? ORDER BY s.step_number", revisions[i].ID)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_steps_read_failed"})
			return
		}
		for stepRows.Next() {
			var number, questionNumber, actionNumber int64
			var kind, questionID, questionName, questionRevisionID, actionID, actionName, actionRevisionID, actionPayload string
			if err := stepRows.Scan(&number, &kind, &questionID, &questionName, &questionNumber, &questionRevisionID, &actionID, &actionName, &actionNumber, &actionRevisionID, &actionPayload); err != nil {
				_ = stepRows.Close()
				write(w, http.StatusInternalServerError, response{"error": "task_steps_read_failed"})
				return
			}
			step := map[string]any{"step_number": number, "type": kind}
			if kind == "question" {
				step["question_id"], step["question_name"], step["question_revision"], step["question_revision_id"] = questionID, questionName, questionNumber, questionRevisionID
			} else {
				step["action_id"], step["action_name"], step["action_revision"], step["action_revision_id"] = actionID, actionName, actionNumber, actionRevisionID
				step["payload"] = json.RawMessage(actionPayload)
			}
			revisions[i].Steps = append(revisions[i].Steps, step)
		}
		if err := stepRows.Err(); err != nil {
			_ = stepRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "task_steps_read_failed"})
			return
		}
		_ = stepRows.Close()
	}
	write(w, http.StatusOK, response{
		"task": map[string]any{"id": id, "name": name, "description": description, "created_by": actor, "created_at": created, "updated_at": updated},
		"revisions": revisions, "revision_count": len(revisions),
	})
}
