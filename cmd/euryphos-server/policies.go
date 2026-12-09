package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type policyInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Definition  json.RawMessage `json:"definition"`
}

// createPolicy stores a persistent Policy definition and its first immutable revision.
// Policy definitions have no delivery TTL; assignment and runtime are separate objects.
func (s *Server) createPolicy(w http.ResponseWriter, r *http.Request) {
	var in policyInput
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	definition, err := normalizeQuestionDefinition(in.Definition)
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 || err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy"})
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
	if _, err := tx.ExecContext(ctx, "INSERT INTO policies(id,name,description,created_by) VALUES(?,?,?,?)",
		id, in.Name, in.Description, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO policy_revisions(id,policy_id,revision_number,definition_json,created_by) VALUES(?,?,1,?,?)",
		revisionID, id, definition, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_create_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "policy.created", "success", "policy", id,
		map[string]any{"revision_number": 1}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"policy_id": id, "revision_id": revisionID, "revision_number": 1, "persistence": "persistent"})
}

// createPolicyRevision appends an immutable Policy definition revision.
func (s *Server) createPolicyRevision(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_id"})
		return
	}
	var in policyInput
	if !decode(w, r, &in) {
		return
	}
	definition, err := normalizeQuestionDefinition(in.Definition)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_policy_revision"})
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
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM policies WHERE id=?", id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "policy_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_read_failed"})
		}
		return
	}
	var number int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(revision_number),0)+1 FROM policy_revisions WHERE policy_id=?", id).Scan(&number); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_number_failed"})
		return
	}
	revisionID, actor := uuid(), sessionUserID(r, s.db)
	if _, err := tx.ExecContext(ctx, "INSERT INTO policy_revisions(id,policy_id,revision_number,definition_json,created_by) VALUES(?,?,?,?,?)",
		revisionID, id, number, definition, actor); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_create_failed"})
		return
	}
	if _, err := tx.ExecContext(ctx, "UPDATE policies SET updated_at=CURRENT_TIMESTAMP WHERE id=?", id); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_update_failed"})
		return
	}
	if err := auditEvent(ctx, tx, r, "user", actor, "policy.revision.created", "success", "policy", id,
		map[string]any{"revision_id": revisionID, "revision_number": number}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"policy_id": id, "revision_id": revisionID, "revision_number": number, "persistence": "persistent"})
}

// listPolicies returns persistent Policy definitions and their latest revision number.
func (s *Server) listPolicies(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT p.id,p.name,p.description,p.created_by,p.created_at,p.updated_at,COALESCE(MAX(v.revision_number),0) FROM policies p LEFT JOIN policy_revisions v ON v.policy_id=p.id GROUP BY p.id ORDER BY p.updated_at DESC,p.id LIMIT 100")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, name, description, actor, created, updated string
		var latest int64
		if err := rows.Scan(&id, &name, &description, &actor, &created, &updated, &latest); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "policy_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "name": name, "description": description, "created_by": actor,
			"created_at": created, "updated_at": updated, "latest_revision": latest, "persistence": "persistent",
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items), "limit": 100})
}

// getPolicy returns a Policy and all immutable revisions.
func (s *Server) getPolicy(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var name, description, actor, created, updated string
	if err := s.db.QueryRowContext(r.Context(), "SELECT name,description,created_by,created_at,updated_at FROM policies WHERE id=?", id).
		Scan(&name, &description, &actor, &created, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "policy_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "policy_read_failed"})
		}
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,revision_number,definition_json,created_by,created_at FROM policy_revisions WHERE policy_id=? ORDER BY revision_number", id)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_list_failed"})
		return
	}
	revisions := make([]map[string]any, 0)
	for rows.Next() {
		var revisionID, definition, author, timestamp string
		var number int64
		if err := rows.Scan(&revisionID, &number, &definition, &author, &timestamp); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_revision_list_failed"})
			return
		}
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal([]byte(definition), &parsed); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "policy_revision_definition_invalid"})
			return
		}
		revisions = append(revisions, map[string]any{
			"id": revisionID, "revision_number": number, "definition": parsed,
			"created_by": author, "created_at": timestamp,
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		write(w, http.StatusInternalServerError, response{"error": "policy_revision_list_failed"})
		return
	}
	_ = rows.Close()
	write(w, http.StatusOK, response{
		"policy": map[string]any{
			"id": id, "name": name, "description": description, "created_by": actor,
			"created_at": created, "updated_at": updated, "persistence": "persistent",
		},
		"revisions": revisions, "revision_count": len(revisions),
	})
}
