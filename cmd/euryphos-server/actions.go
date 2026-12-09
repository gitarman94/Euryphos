package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

type builtInActionDescriptor struct {
	ID                     string
	Name                   string
	Description            string
	ImplementationStatus   string
	SupportedPlatforms     []string
}

var builtInActionDescriptors = []builtInActionDescriptor{
	{
		ID: "inventory.refresh",
		Name: "Refresh inventory",
		Description: "Collect and submit an updated device inventory through the Agent.",
		ImplementationStatus: "implemented",
		SupportedPlatforms: []string{"linux", "windows", "darwin"},
	},
	{
		ID: "patch.scan",
		Name: "Scan for operating-system updates",
		Description: "Ask the Agent platform package manager to report available operating-system updates.",
		ImplementationStatus: "platform_limited",
		SupportedPlatforms: []string{"linux"},
	},
	{
		ID: "patch.install",
		Name: "Install operating-system updates",
		Description: "Ask the Agent platform package manager to install available operating-system updates.",
		ImplementationStatus: "platform_limited",
		SupportedPlatforms: []string{"linux"},
	},
	{
		ID: "configuration.apply",
		Name: "Apply configuration",
		Description: "Reserved operation identifier; no Agent executor is implemented yet.",
		ImplementationStatus: "not_implemented",
		SupportedPlatforms: []string{},
	},
	{
		ID: "service.control",
		Name: "Control operating-system service",
		Description: "Start, stop, restart, enable or disable a named operating-system service.",
		ImplementationStatus: "implemented",
		SupportedPlatforms: []string{"linux", "windows"},
	},
	{
		ID: "device.reboot",
		Name: "Reboot device",
		Description: "Reserved operation identifier; no Agent executor is implemented yet.",
		ImplementationStatus: "not_implemented",
		SupportedPlatforms: []string{},
	},
	{
		ID: "device.shutdown",
		Name: "Shut down device",
		Description: "Reserved operation identifier; no Agent executor is implemented yet.",
		ImplementationStatus: "not_implemented",
		SupportedPlatforms: []string{},
	},
	{
		ID: "agent.update",
		Name: "Update Agent",
		Description: "Reserved operation identifier; no Agent self-update executor is implemented yet.",
		ImplementationStatus: "not_implemented",
		SupportedPlatforms: []string{},
	},
}

// seedActionCatalog records the built-in operation descriptors and their first
// immutable metadata revision. Approval is deliberately unset until the
// owner-defined approval policy and workflow are implemented.
func seedActionCatalog(ctx context.Context, tx *sql.Tx) error {
	for _, descriptor := range builtInActionDescriptors {
		platforms, err := json.Marshal(descriptor.SupportedPlatforms)
		if err != nil {
			return fmt.Errorf("encode supported platforms for action %s: %w", descriptor.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO actions(
			id,name,description,implementation_status,supported_platforms_json,created_by)
			VALUES(?,?,?,?,?,'system')
			ON CONFLICT(id) DO UPDATE SET
				name=excluded.name,
				description=excluded.description,
				implementation_status=excluded.implementation_status,
				supported_platforms_json=excluded.supported_platforms_json`,
			descriptor.ID, descriptor.Name, descriptor.Description,
			descriptor.ImplementationStatus, string(platforms)); err != nil {
			return fmt.Errorf("seed built-in action %s: %w", descriptor.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO action_revisions(
			id,action_id,revision_number,approval_required,created_by)
			VALUES(?,?,1,NULL,'system')`, uuid(), descriptor.ID); err != nil {
			return fmt.Errorf("seed initial revision for action %s: %w", descriptor.ID, err)
		}
	}
	return nil
}

// latestActionRevisionID returns the exact current metadata revision used by
// a newly-authored Instruction revision.
func latestActionRevisionID(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, actionID string) (string, error) {
	var revisionID string
	err := queryer.QueryRowContext(ctx, `SELECT id FROM action_revisions
		WHERE action_id=? ORDER BY revision_number DESC LIMIT 1`, actionID).Scan(&revisionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("action %q is not present in the built-in catalog", actionID)
	}
	if err != nil {
		return "", err
	}
	return revisionID, nil
}

// nullableApproval converts SQLite's nullable approval metadata into either a
// JSON boolean or null. Null means the owner has not configured the requirement.
func nullableApproval(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64 != 0
}

// listActions returns the built-in Action catalog and its current metadata.
func (s *Server) listActions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.name,a.description,
		a.implementation_status,a.supported_platforms_json,
		ar.id,ar.revision_number,ar.approval_required,
		(SELECT count(*) FROM instruction_revisions ir WHERE ir.action_revision_id=ar.id)
		FROM actions a
		JOIN action_revisions ar ON ar.action_id=a.id
		 AND ar.revision_number=(SELECT MAX(latest.revision_number) FROM action_revisions latest WHERE latest.action_id=a.id)
		ORDER BY a.name,a.id`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
		return
	}
	defer rows.Close()

	items := make([]map[string]any, 0, len(builtInActionDescriptors))
	for rows.Next() {
		var id, name, description, implementationStatus, platformsJSON, revisionID string
		var revisionNumber, instructionRevisionCount int64
		var approvalRequired sql.NullInt64
		if err := rows.Scan(&id, &name, &description, &implementationStatus, &platformsJSON,
			&revisionID, &revisionNumber, &approvalRequired, &instructionRevisionCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
			return
		}
		var platforms []string
		if err := json.Unmarshal([]byte(platformsJSON), &platforms); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_platform_metadata_invalid"})
			return
		}
		items = append(items, map[string]any{
			"id": id,
			"name": name,
			"description": description,
			"implementation_status": implementationStatus,
			"supported_platforms": platforms,
			"latest_revision_id": revisionID,
			"latest_revision": revisionNumber,
			"approval_required": nullableApproval(approvalRequired),
			"instruction_revision_count": instructionRevisionCount,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items)})
}

// getAction returns one built-in Action with its immutable metadata revisions.
func (s *Server) getAction(w http.ResponseWriter, r *http.Request) {
	actionID := r.PathValue("id")
	var id, name, description, implementationStatus, platformsJSON string
	if err := s.db.QueryRowContext(r.Context(), `SELECT id,name,description,
		implementation_status,supported_platforms_json FROM actions WHERE id=?`, actionID).
		Scan(&id, &name, &description, &implementationStatus, &platformsJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "action_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "action_read_failed"})
		}
		return
	}
	var platforms []string
	if err := json.Unmarshal([]byte(platformsJSON), &platforms); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_platform_metadata_invalid"})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT ar.id,ar.revision_number,
		ar.approval_required,ar.created_by,ar.created_at,
		(SELECT count(*) FROM instruction_revisions ir WHERE ir.action_revision_id=ar.id)
		FROM action_revisions ar WHERE ar.action_id=? ORDER BY ar.revision_number`, actionID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
		return
	}
	defer rows.Close()
	revisions := make([]map[string]any, 0)
	var latestApproval sql.NullInt64
	var latestRevision int64
	for rows.Next() {
		var revisionID, createdBy, createdAt string
		var revisionNumber, instructionRevisionCount int64
		var approvalRequired sql.NullInt64
		if err := rows.Scan(&revisionID, &revisionNumber, &approvalRequired,
			&createdBy, &createdAt, &instructionRevisionCount); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
			return
		}
		if revisionNumber >= latestRevision {
			latestRevision = revisionNumber
			latestApproval = approvalRequired
		}
		revisions = append(revisions, map[string]any{
			"id": revisionID,
			"revision_number": revisionNumber,
			"approval_required": nullableApproval(approvalRequired),
			"created_by": createdBy,
			"created_at": createdAt,
			"instruction_revision_count": instructionRevisionCount,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_list_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"action": map[string]any{
			"id": id,
			"name": name,
			"description": description,
			"implementation_status": implementationStatus,
			"supported_platforms": platforms,
			"latest_revision": latestRevision,
			"approval_required": nullableApproval(latestApproval),
		},
		"revisions": revisions,
		"revision_count": len(revisions),
	})
}
