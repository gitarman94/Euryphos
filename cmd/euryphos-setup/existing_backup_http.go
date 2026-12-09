package main

import (
	"errors"
	"fmt"
	"net/http"
	"time"

)

type existingBackupRequest struct {
	ReviewID string `json:"review_id"`
	Digest   string `json:"digest"`
}

// createExistingDeploymentBackup creates a verified backup of the existing remote deployment.
func (a *setupApp) createExistingDeploymentBackup(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable; a recovery backup cannot be recorded safely"})
		return
	}
	var req existingBackupRequest
	if !decodeSetupJSON(w, r, &req) {
		return
	}
	if !setupPlanIDPattern.MatchString(req.ReviewID) || !setupPlanDigestPattern.MatchString(req.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid review ID and plan digest are required"})
		return
	}

	var review setupOperation
	found := false
	for _, operation := range a.journal.list() {
		if operation.ID == req.ReviewID {
			review = operation
			found = true
			break
		}
	}
	if !found || review.Kind != "existing_review" || review.Status != setupOperationReviewed ||
		review.PlanDigest != req.Digest {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the read-only review is not present, is not eligible, or its digest does not match; generate a fresh review"})
		return
	}
	if review.Readiness != "reviewable_profile" || !existingLiveHashPattern.MatchString(review.LiveIdentitySHA256) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the review does not identify a supported, verified Basic deployment with an installed SQLite database"})
		return
	}
	now := time.Now().UTC()
	age := now.Sub(review.CreatedAt)
	if age < -time.Minute || age > existingReviewBackupMaxAge {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the review is older than the recovery-backup window; generate a fresh live review before creating a backup"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to and verify the existing Euryphos server over SSH first"})
		return
	}
	client := target.client
	useSudo := target.useSudo
	currentTarget := target.state
	if currentTarget.Host != review.Target.Host || currentTarget.Port != review.Target.Port ||
		currentTarget.Username != review.Target.Username || currentTarget.Fingerprint == "" ||
		currentTarget.Fingerprint != review.Target.Fingerprint {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the current SSH target or verified host-key fingerprint differs from the saved review"})
		return
	}
	a.mu.Unlock()

	manifest, err := inspectRemoteDeploymentManifest(client, useSudo)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not revalidate the Master deployment manifest before backup"})
		return
	}
	if calculateDeploymentManifestFingerprint(manifest) != review.ManifestSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest changed after this review; generate a fresh review before creating a backup"})
		return
	}
	master, ok := setupManifestMasterNode(manifest)
	if !ok {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the manifest no longer identifies one Master node"})
		return
	}
	database, ok := setupManifestComponent(master, "database")
	if !ok || database.Engine != "sqlite" || database.Placement != "embedded" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the Master manifest no longer declares embedded SQLite"})
		return
	}
	live, err := inspectRemoteExistingDeployment(client, useSudo, true)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "could not revalidate live service, release, storage and SQLite state before backup"})
		return
	}
	if calculateExistingLiveIdentityFingerprint(live) != review.LiveIdentitySHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the installed release, binary or database path changed after this review; generate a fresh review"})
		return
	}
	if live.DatabaseHealth.Status != "passed" || live.DatabasePath == "" || live.DatabaseSizeBytes == 0 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "SQLite quick_check and foreign_key_check must pass and the active database file must be identified before backup"})
		return
	}
	if len(live.Storage) != 2 || !existingBackupHasHeadroom(live) {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "available data-filesystem space must exceed the current database size plus at least 10% or 64 MiB of headroom"})
		return
	}

	name, err := existingDatabaseBackupName(review)
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": err.Error()})
		return
	}
	err = a.journal.update(review.ID, func(operation *setupOperation) error {
		if operation.Kind != "existing_review" || operation.PlanDigest != req.Digest ||
			operation.ManifestSHA256 != review.ManifestSHA256 || operation.LiveIdentitySHA256 != review.LiveIdentitySHA256 {
			return errors.New("the persisted review changed before backup execution")
		}
		if operation.BackupName != "" && operation.BackupName != name {
			return errors.New("the review already records a different recovery backup name")
		}
		clearExistingReviewOffHostVerification(operation)
		operation.RequiresInspection = true
		operation.LastError = ""
		operation.UpdatedAt = now
		backupStep := -1
		for i := range operation.Steps {
			if operation.Steps[i].Name == "recovery_backup" {
				backupStep = i
				break
			}
		}
		if backupStep < 0 {
			if len(operation.Steps) >= 20 {
				return errors.New("the persisted review has no room for a recovery-backup step")
			}
			operation.Steps = append(operation.Steps, setupOperationStep{Name: "recovery_backup", Status: "pending", Detail: "No recovery backup has been created for this review."})
			backupStep = len(operation.Steps) - 1
		}
		operation.Steps[backupStep].Status = "running"
		started := now
		operation.Steps[backupStep].StartedAt = &started
		operation.Steps[backupStep].FinishedAt = nil
		operation.Steps[backupStep].Detail = "Creating or re-verifying " + name + " in the protected target backup directory. A repeated request verifies and reuses the same file; it never overwrites it."
		operation.Events = appendSetupOperationEvent(operation.Events, now, "Explicit recovery-backup action started after fresh manifest and live-state revalidation.")
		return nil
	})
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "could not persist the backup step before remote work"})
		return
	}

	metadata, err := createRemoteExistingDatabaseBackup(client, name, useSudo)
	if err != nil {
		failedAt := time.Now().UTC()
		_ = a.journal.update(review.ID, func(operation *setupOperation) error {
			operation.RequiresInspection = true
			operation.LastError = "The remote recovery-backup result was not confirmed. Reconnect and re-inspect before retrying."
			operation.UpdatedAt = failedAt
			for i := range operation.Steps {
				if operation.Steps[i].Name == "recovery_backup" {
					operation.Steps[i].Status = "unknown"
					finished := failedAt
					operation.Steps[i].FinishedAt = &finished
					operation.Steps[i].Detail = "The SSH operation did not confirm backup metadata for " + name + ". The deterministic remote file may or may not exist; the next attempt must verify it before reuse."
				}
			}
			operation.Events = appendSetupOperationEvent(operation.Events, failedAt, "Recovery-backup outcome is unknown; no database or service change was performed.")
			return nil
		})
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": "the remote recovery backup could not be confirmed; the journal now requires inspection before retry"})
		return
	}

	a.mu.Lock()
	stillConnected := a.target != nil && a.target.client == client && a.target.state.Connected &&
		a.target.state.Fingerprint == review.Target.Fingerprint
	a.mu.Unlock()
	if !stillConnected {
		_ = a.journal.update(review.ID, func(operation *setupOperation) error {
			operation.RequiresInspection = true
			operation.LastError = "The remote backup was created, but the SSH target changed before the result was recorded."
			operation.UpdatedAt = time.Now().UTC()
			for i := range operation.Steps {
				if operation.Steps[i].Name == "recovery_backup" {
					operation.Steps[i].Status = "unknown"
					finished := operation.UpdatedAt
					operation.Steps[i].FinishedAt = &finished
					operation.Steps[i].Detail = "Remote backup metadata was received but the connected target changed before journal confirmation."
				}
			}
			return nil
		})
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the backup may exist on the original target, but the SSH target changed before the result could be confirmed"})
		return
	}

	verifiedAt := time.Now().UTC()
	if err := a.journal.update(review.ID, func(operation *setupOperation) error {
		if operation.PlanDigest != req.Digest || operation.Kind != "existing_review" {
			return errors.New("the review changed before backup metadata could be recorded")
		}
		operation.BackupName = metadata.Name
		operation.BackupSHA256 = metadata.SHA256
		operation.BackupSizeBytes = metadata.SizeBytes
		operation.RequiresInspection = false
		operation.LastError = ""
		operation.UpdatedAt = verifiedAt
		for i := range operation.Steps {
			if operation.Steps[i].Name == "recovery_backup" {
				operation.Steps[i].Status = "succeeded"
				finished := verifiedAt
				operation.Steps[i].FinishedAt = &finished
				operation.Steps[i].Detail = fmt.Sprintf("Verified same-host SQLite snapshot %s · %d bytes · SHA-256 %s. An off-host copy is still required before any future upgrade approval.", metadata.Name, metadata.SizeBytes, metadata.SHA256)
			}
		}
		operation.Events = appendSetupOperationEvent(operation.Events, verifiedAt, "SQLite recovery snapshot created or re-verified; checksum and required schema/data invariants passed. The backup remains on the target host.")
		return nil
	}); err != nil {
		a.setError(err)
		writeSetup(w, http.StatusInsufficientStorage, apiResponse{"error": "the remote backup was verified, but its result could not be persisted to the workstation journal; re-inspect before proceeding"})
		return
	}

	a.appendLog("Verified SQLite recovery backup " + metadata.Name + " created or re-used on the existing target. No service restart or database mutation was performed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "backup_verified",
		"backup": metadata,
		"off_host_copy_required": true,
		"approval_enabled": false,
		"execution_enabled": false,
	})
}

