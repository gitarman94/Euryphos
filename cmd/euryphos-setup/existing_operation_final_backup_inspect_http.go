package main

import (
	"net/http"
	"strings"
)

// inspectFinalRollbackSnapshot inspects the final rollback snapshot on the remote target.
func (a *setupApp) inspectFinalRollbackSnapshot(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	operationID := strings.TrimSpace(r.URL.Query().Get("operation_id"))
	if !setupPlanIDPattern.MatchString(operationID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID is required"})
		return
	}
	var operation setupOperation
	found := false
	for _, candidate := range a.journal.list() {
		if candidate.ID == operationID {
			operation, found = candidate, true
			break
		}
	}
	if !found || operation.Kind != "existing_operation" || operation.ExistingOperation == nil {
		writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved existing-deployment operation was not found"})
		return
	}
	if err := validateSetupOperation(operation); err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is invalid: " + err.Error()})
		return
	}
	record := operation.ExistingOperation
	if record.ActivationBaseline == nil || record.FinalRollbackBackupName == "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "no deterministic final rollback snapshot attempt is recorded"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation ||
		target.state.Host != operation.Target.Host || target.state.Port != operation.Target.Port ||
		target.state.Username != operation.Target.Username || target.state.Fingerprint != operation.Target.Fingerprint ||
		target.state.Username != record.InitiatingPrincipal ||
		!strings.EqualFold(target.state.OS, operation.Target.OS) ||
		target.state.Version != operation.Target.Version || target.state.Architecture != operation.Target.Architecture {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same verified SSH target before inspecting the final rollback snapshot"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	a.mu.Unlock()

	inspection, err := inspectRemoteExistingOperationFinalBackup(client, operation, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not safely inspect the deterministic final rollback snapshot"})
		return
	}
	state := inspection.State
	verified := false
	requiresInspection := false
	message := ""
	if state == "missing" {
		message = "The deterministic final snapshot file is not present. No backup file was changed. The interrupted operation remains blocked."
	} else if record.FinalRollbackBackupAt == nil {
		state = "present_unrecorded"
		requiresInspection = true
		message = "A structurally valid final SQLite snapshot exists, but this workstation has no durable receipt for it. It has not been adopted; manual inspection is required."
	} else {
		verified = inspection.Metadata.Name == record.FinalRollbackBackupName &&
			inspection.Metadata.SizeBytes == record.FinalRollbackBackupSizeBytes &&
			inspection.Metadata.SHA256 == record.FinalRollbackBackupSHA256
		if verified {
			message = "The final SQLite rollback snapshot matches the exact saved filename, size and SHA-256. No remote file was changed."
		} else {
			state = "conflict"
			requiresInspection = true
			message = "The final SQLite snapshot no longer matches the workstation's saved receipt. Manual inspection is required."
		}
	}
	a.mu.Lock()
	stillConnected := a.target == target && target.client == client && target.state.Connected &&
		target.state.ExistingInstallation && target.state.Host == operation.Target.Host &&
		target.state.Port == operation.Target.Port && target.state.Username == operation.Target.Username &&
		target.state.Fingerprint == operation.Target.Fingerprint &&
		strings.EqualFold(target.state.OS, operation.Target.OS) &&
		target.state.Version == operation.Target.Version && target.state.Architecture == operation.Target.Architecture
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during snapshot inspection; reconnect and inspect again"})
		return
	}
	a.appendLog("Read-only final rollback snapshot inspection for operation "+operationID+" returned state "+state+". No remote file was changed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": state,
		"backup_name": record.FinalRollbackBackupName,
		"backup_path": inspection.Metadata.Location,
		"backup_size_bytes": inspection.Metadata.SizeBytes,
		"backup_sha256": inspection.Metadata.SHA256,
		"receipt_verified": verified,
		"requires_manual_inspection": requiresInspection,
		"activation_enabled": false,
		"execution_enabled": false,
		"message": message,
	})
}
