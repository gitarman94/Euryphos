package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const existingOffHostCopyRequestOverhead int64 = 1 << 20
const existingOffHostCopyTransferTimeout = 30 * time.Minute

// validOffHostDestinationLabel validates the label for an off-host backup destination.
func validOffHostDestinationLabel(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) < 3 || len(value) > 128 || !utf8.ValidString(value) {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return false
		}
	}
	return true
}

// confirmExistingBackupOffHostCopy records and verifies an off-host copy of the deployment backup.
func (a *setupApp) confirmExistingBackupOffHostCopy(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable; off-host verification cannot be recorded safely"})
		return
	}
	reviewID := r.URL.Query().Get("review_id")
	digest := r.URL.Query().Get("digest")
	if !setupPlanIDPattern.MatchString(reviewID) || !setupPlanDigestPattern.MatchString(digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid review ID and plan digest are required"})
		return
	}

	var review setupOperation
	found := false
	for _, operation := range a.journal.list() {
		if operation.ID == reviewID {
			review = operation
			found = true
			break
		}
	}
	if !found || review.Kind != "existing_review" || review.Status != setupOperationReviewed ||
		review.PlanDigest != digest || review.RequiresInspection || review.BackupName == "" ||
		!existingLiveHashPattern.MatchString(review.BackupSHA256) || review.BackupSizeBytes == 0 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved review has no currently verified same-host backup or requires inspection"})
		return
	}
	backupStepSucceeded := false
	for _, step := range review.Steps {
		if step.Name == "recovery_backup" && step.Status == "succeeded" {
			backupStepSucceeded = true
			break
		}
	}
	if !backupStepSucceeded {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the recovery-backup step is not in a verified state"})
		return
	}
	const maxSignedInt64 = uint64(^uint64(0) >> 1)
	if review.BackupSizeBytes > maxSignedInt64-uint64(existingOffHostCopyRequestOverhead) {
		writeSetup(w, http.StatusRequestEntityTooLarge, apiResponse{"error": "the verified backup is too large for the local copy-verification endpoint"})
		return
	}

	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(existingOffHostCopyTransferTimeout))
	_ = controller.SetWriteDeadline(time.Now().Add(existingOffHostCopyTransferTimeout))
	maxBody := int64(review.BackupSizeBytes) + existingOffHostCopyRequestOverhead
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	reader, err := r.MultipartReader()
	if err != nil {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "select the downloaded SQLite backup file and a destination label"})
		return
	}

	var (
		fileSeen        bool
		destinationSeen bool
		destination     string
		fileName        string
		fileSize        int64	)
	hash := sha256.New()
	for {
		part, nextErr := reader.NextPart()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			var maxErr *http.MaxBytesError
			if errors.As(nextErr, &maxErr) {
				writeSetup(w, http.StatusRequestEntityTooLarge, apiResponse{"error": "the selected file exceeded the expected backup size limit"})
				return
			}
			writeSetup(w, http.StatusBadRequest, apiResponse{"error": "could not read the selected backup upload"})
			return
		}
		switch part.FormName() {
		case "destination":
			if destinationSeen || part.FileName() != "" {
				_ = part.Close()
				writeSetup(w, http.StatusBadRequest, apiResponse{"error": "destination label must appear exactly once as a text field"})
				return
			}
			destinationSeen = true
			value, readErr := io.ReadAll(io.LimitReader(part, 130))
			_ = part.Close()
			if readErr != nil || len(value) > 128 || !utf8.Valid(value) {
				writeSetup(w, http.StatusBadRequest, apiResponse{"error": "destination label must be valid text no longer than 128 bytes"})
				return
			}
			destination = strings.TrimSpace(string(value))
		case "backup_file":
			if fileSeen || part.FileName() == "" {
				_ = part.Close()
				writeSetup(w, http.StatusBadRequest, apiResponse{"error": "select exactly one downloaded SQLite backup file"})
				return
			}
			fileSeen = true
			fileName = filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			fileSize, err = io.Copy(hash, part)
			closeErr := part.Close()
			if err != nil || closeErr != nil {
				var maxErr *http.MaxBytesError
				if errors.As(err, &maxErr) {
					writeSetup(w, http.StatusRequestEntityTooLarge, apiResponse{"error": "the selected file exceeded the expected backup size limit"})
					return
				}
				writeSetup(w, http.StatusBadRequest, apiResponse{"error": "the selected backup file could not be read completely"})
				return
			}
		default:
			_ = part.Close()
			writeSetup(w, http.StatusBadRequest, apiResponse{"error": "unexpected multipart field"})
			return
		}
	}

	if !fileSeen || !destinationSeen || !validOffHostDestinationLabel(destination) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "select the downloaded backup file and enter a non-secret destination label of 3 to 128 characters"})
		return
	}
	if fileName != review.BackupName {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the selected filename does not match the journaled same-host backup name"})
		return
	}
	actualSHA256 := hex.EncodeToString(hash.Sum(nil))
	if fileSize < 0 || uint64(fileSize) != review.BackupSizeBytes ||
		actualSHA256 != review.BackupSHA256 {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the selected file size or SHA-256 does not match the verified same-host snapshot; no off-host confirmation was recorded"})
		return
	}

	verifiedAt := time.Now().UTC()
	err = a.journal.update(review.ID, func(operation *setupOperation) error {
		if operation.Kind != "existing_review" || operation.Status != setupOperationReviewed ||
			operation.PlanDigest != digest || operation.RequiresInspection ||
			operation.BackupName != review.BackupName || operation.BackupSHA256 != actualSHA256 ||
			operation.BackupSizeBytes != uint64(fileSize) {
			return errors.New("the journaled recovery snapshot changed during off-host verification")
		}
		backupStepSucceeded := false
		for _, step := range operation.Steps {
			if step.Name == "recovery_backup" && step.Status == "succeeded" {
				backupStepSucceeded = true
			}
		}
		if !backupStepSucceeded {
			return errors.New("the recovery-backup step is no longer verified")
		}
		operation.OffHostVerifiedAt = &verifiedAt
		operation.OffHostSHA256 = actualSHA256
		operation.OffHostSizeBytes = uint64(fileSize)
		operation.OffHostDestination = destination
		for i := range operation.Steps {
			if operation.Steps[i].Name == "offhost_copy_verification" {
				operation.Steps[i].Status = "succeeded"
				operation.Steps[i].FinishedAt = &verifiedAt
				operation.Steps[i].Detail = fmt.Sprintf("Selected local file matched %s · %d bytes · SHA-256 %s. Operator-provided destination label: %s. The destination's physical location is not independently inspected by Setup.", fileName, fileSize, actualSHA256, destination)
			}
		}
		operation.Events = appendSetupOperationEvent(operation.Events, verifiedAt, "The selected downloaded file matched the journaled same-host backup size and SHA-256. The destination label is operator-provided and is not independently verified.")
		return nil
	})
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the backup copy matched, but its off-host verification could not be persisted: " + err.Error()})
		return
	}

	writeSetup(w, http.StatusOK, apiResponse{
		"status": "off_host_copy_fingerprint_verified",
		"backup_name": review.BackupName,
		"size_bytes": fileSize,
		"sha256": actualSHA256,
		"destination_label": destination,
		"destination_location_independently_verified": false,
		"approval_enabled": false,
		"execution_enabled": false,
	})
}
