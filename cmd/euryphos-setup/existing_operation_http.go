package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type createExistingDeploymentOperationRequest struct {
	ReviewID  string `json:"review_id"`
	Digest    string `json:"digest"`
	VersionTag string `json:"version_tag"`
}

type approveExistingDeploymentOperationRequest struct {
	OperationID string `json:"operation_id"`
	Confirmation string `json:"confirmation"`
}

func (a *setupApp) createExistingDeploymentOperation(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	var request createExistingDeploymentOperationRequest
	if !decodeSetupJSON(w, r, &request) {
		return
	}
	request.ReviewID = strings.TrimSpace(request.ReviewID)
	request.Digest = strings.TrimSpace(request.Digest)
	request.VersionTag = strings.TrimSpace(request.VersionTag)
	if !setupPlanIDPattern.MatchString(request.ReviewID) || !setupPlanDigestPattern.MatchString(request.Digest) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid saved review ID and digest are required"})
		return
	}
	if !existingOperationVersionTagPattern.MatchString(request.VersionTag) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "enter an exact semantic version tag such as v1.2.3"})
		return
	}

	var review setupOperation
	found := false
	for _, operation := range a.journal.list() {
		if operation.ID == request.ReviewID {
			review = operation
			found = true
			break
		}
	}
	if !found || review.Kind != "existing_review" || review.Status != setupOperationReviewed ||
		review.PlanDigest != request.Digest || review.Readiness != "reviewable_profile" ||
		review.RequiresInspection || review.LastError != "" {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the exact saved review is missing, stale or not eligible; generate a fresh live review"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "connect to the existing server over its verified SSH session first"})
		return
	}
	if target.state.Host != review.Target.Host || target.state.Port != review.Target.Port ||
		target.state.Username != review.Target.Username || target.state.Fingerprint != review.Target.Fingerprint {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the active SSH target or verified host-key fingerprint differs from the saved review"})
		return
	}
	targetState := target.state
	a.mu.Unlock()

	verifier := a.releaseVerifier
	if verifier == nil {
		verifier = newSetupReleaseVerifier()
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupReleaseVerifierTimeout)
	defer cancel()
	evidence, err := verifier.Verify(ctx, request.VersionTag, targetState.Architecture)
	if err != nil {
		a.setError(err)
		writeSetup(w, http.StatusBadGateway, apiResponse{"error": err.Error()})
		return
	}

	a.mu.Lock()
	stillConnected := a.target == target && target.client != nil && target.state.Connected &&
		target.state.Host == review.Target.Host && target.state.Port == review.Target.Port &&
		target.state.Username == review.Target.Username && target.state.Fingerprint == review.Target.Fingerprint
	a.mu.Unlock()
	if !stillConnected {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the verified SSH session changed during release verification; reconnect and review again"})
		return
	}

	operation, err := a.journal.createExistingDeploymentOperationFromJournal(
		request.ReviewID, request.Digest, evidence, time.Now().UTC(),
	)
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	a.appendLog("Verified the selected signed release archive and SHA256SUMS, then created a separate approval-pending operation record. No remote change was executed.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "approval_pending",
		"operation": operation,
		"execution_enabled": false,
	})
}

func (a *setupApp) approveExistingDeploymentOperation(w http.ResponseWriter, r *http.Request) {
	if a.journal == nil {
		writeSetup(w, http.StatusServiceUnavailable, apiResponse{"error": "the private workstation operation journal is unavailable"})
		return
	}
	var request approveExistingDeploymentOperationRequest
	if !decodeSetupJSON(w, r, &request) {
		return
	}
	request.OperationID = strings.TrimSpace(request.OperationID)
	if !setupPlanIDPattern.MatchString(request.OperationID) || len(request.Confirmation) > 128 {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error": "a valid operation ID and typed confirmation are required"})
		return
	}

	var existing *setupOperation
	for _, operation := range a.journal.list() {
		if operation.ID == request.OperationID {
			candidate := operation
			existing = &candidate
			break
		}
	}
	if existing == nil || existing.Kind != "existing_operation" ||
		existing.Status != setupOperationApprovalPending || existing.ExistingOperation == nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error": "the saved operation is not awaiting approval"})
		return
	}

	a.mu.Lock()
	target := a.target
	if target == nil || target.client == nil || !target.state.Connected || !target.state.ExistingInstallation {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "reconnect to the same existing server before recording approval"})
		return
	}
	if target.state.Host != existing.Target.Host || target.state.Port != existing.Target.Port ||
		target.state.Username != existing.Target.Username || target.state.Fingerprint != existing.Target.Fingerprint ||
		target.state.Username != existing.ExistingOperation.InitiatingPrincipal {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error": "approval must be recorded through the same verified SSH target and initiating account"})
		return
	}
	principal := target.state.Username
	a.mu.Unlock()

	err := a.journal.update(request.OperationID, func(operation *setupOperation) error {
		return approveExistingDeploymentOperation(operation, principal, request.Confirmation, time.Now().UTC())
	})
	if err != nil {
		if errors.Is(err, ErrSetupOperationNotFound) {
			writeSetup(w, http.StatusNotFound, apiResponse{"error": "the saved operation no longer exists"})
			return
		}
		writeSetup(w, http.StatusConflict, apiResponse{"error": err.Error()})
		return
	}
	a.appendLog("Recorded explicit typed approval for an existing-deployment operation. Approval did not start remote execution.")
	writeSetup(w, http.StatusOK, apiResponse{
		"status": "approved",
		"operation_id": request.OperationID,
		"execution_enabled": false,
		"message": "Approval is recorded. Remote mutation remains disabled until staged execution and rollback are implemented.",
	})
}
