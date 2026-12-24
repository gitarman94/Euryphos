package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type setupPKICRLMetadata struct {
	Issuer string `json:"issuer"`
	Number string `json:"number"`
	ThisUpdate time.Time `json:"this_update"`
	NextUpdate time.Time `json:"next_update"`
	RevokedCount int `json:"revoked_count"`
}

// inspectPKICRL inspects the current protected CRL and reports pending
// initial-CRL audit recovery without exposing any authorization material.
func (a *setupApp) inspectPKICRL(w http.ResponseWriter, r *http.Request) {
	client, useSudo, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	inventory, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if a.bootstrapCRLAuditJournal == nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("private initial-CRL audit journal is unavailable: "+a.bootstrapCRLAuditJournalError))
		return
	}
	recoveryRequired := false
	recoveryOperationID := ""
	if a.bootstrapCRLAuditJournal != nil {
		pending, found, pendingErr := a.bootstrapCRLAuditJournal.pendingForTarget(state)
		if pendingErr != nil {
			writeSetupPKIError(w, http.StatusConflict, pendingErr)
			return
		}
		if found {
			recoveryRequired = true
			recoveryOperationID = pending.OperationID
		}
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{
		"status": inventory.CRLStatus, "issuer": inventory.CRLIssuer, "number": inventory.CRLNumber,
		"next_update": inventory.CRLNextUpdate, "revoked_count": inventory.CRLRevokedCount, "sha256": inventory.CRLSHA256,
		"refresh_available": inventory.CRLStatus == "not_initialized" || inventory.CRLStatus == "stale",
		"audit_recovery_required": recoveryRequired, "audit_recovery_operation_id": recoveryOperationID,
	})
}

// ensurePKICRL initializes or refreshes the protected CRL. An interrupted
// initial-CRL audit is resumed under its original operation ID and exact SSH
// host-key binding; it is never replaced with a new operation.
func (a *setupApp) ensurePKICRL(w http.ResponseWriter, r *http.Request) {
	client, useSudo, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	before, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var pending setupPKIBootstrapCRLAuditJournalRecord
	hasPending := false
	if a.bootstrapCRLAuditJournal != nil {
		pending, hasPending, err = a.bootstrapCRLAuditJournal.pendingForTarget(state)
		if err != nil {
			writeSetupPKIError(w, http.StatusConflict, err)
			return
		}
	} else {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("private initial-CRL audit journal is unavailable: "+a.bootstrapCRLAuditJournalError))
		return
	}

	if before.CRLStatus == "current" {
		if !hasPending {
			writeSetupPKIJSON(w, http.StatusOK, map[string]any{
				"status": "current", "changed": false, "number": before.CRLNumber,
				"next_update": before.CRLNextUpdate, "revoked_count": before.CRLRevokedCount,
			})
			return
		}
		if before.CRLNumber != "1" || before.CRLRevokedCount != 0 {
			writeSetupPKIError(w, http.StatusConflict, errors.New("the pending initial-CRL audit no longer matches the target's expected empty CRL number 1; inspect the target and journal"))
			return
		}
		if err := a.submitSetupPKICRLAudit(client, useSudo, state, pending.StartedEvent); err != nil {
			writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("reauthorize the original initial-CRL audit operation: %w", err))
			return
		}
		current, _ := a.bootstrapCRLAuditJournal.get(pending.OperationID)
		if current.ResultEvent != nil {
			resultEvent := *current.ResultEvent
			if err := a.submitSetupPKICRLAudit(client, useSudo, state, resultEvent); err != nil {
				writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("replay the journaled initial-CRL result receipt: %w", err))
				return
			}
			current, _ = a.bootstrapCRLAuditJournal.get(pending.OperationID)
			if current.State == "completed" {
				writeSetupPKIJSON(w, http.StatusOK, map[string]any{
					"status": "reconciled", "changed": false, "number": before.CRLNumber,
					"next_update": before.CRLNextUpdate, "revoked_count": before.CRLRevokedCount,
					"central_audit": "recorded", "operation_id": pending.OperationID,
				})
				return
			}
		}
		reconciled, eventErr := setupPKICRLAuditEvent(
			pending.OperationID, "reconciled", "crl.initialization",
			state.Host, state.Fingerprint, "0", before.CRLNumber, "success", time.Now().UTC(),
		)
		if eventErr != nil {
			writeSetupPKIError(w, http.StatusInternalServerError, eventErr)
			return
		}
		if err := a.submitSetupPKICRLAudit(client, useSudo, state, reconciled); err != nil {
			writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("the initial CRL is current, but its pending central audit receipt could not be reconciled: %w", err))
			return
		}
		writeSetupPKIJSON(w, http.StatusOK, map[string]any{
			"status": "reconciled", "changed": false, "number": before.CRLNumber,
			"next_update": before.CRLNextUpdate, "revoked_count": before.CRLRevokedCount,
			"central_audit": "recorded", "operation_id": pending.OperationID,
		})
		return
	}

	if before.CRLStatus != "not_initialized" && before.CRLStatus != "stale" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("CRL is invalid or unavailable; automatic initialization/refresh is blocked"))
		return
	}
	if hasPending && before.CRLStatus != "not_initialized" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("a pending initial-CRL audit cannot be repurposed to refresh a stale CRL; inspect the original operation through the verified target"))
		return
	}
	if hasPending && pending.ResultEvent != nil &&
		(pending.ResultEvent.Outcome == "success" || pending.ResultEvent.Phase == "reconciled") {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the journal records a successful initial-CRL result but the target CRL is absent; inspect the target instead of replaying the mutation"))
		return
	}

	var operationID string
	auditAction := "crl.initialization"
	priorNumber := before.CRLNumber
	if hasPending {
		operationID = pending.OperationID
		priorNumber = "0"
	} else {
		operationID, err = newSetupPKIAuditOperationID()
		if err != nil {
			writeSetupPKIError(w, http.StatusInternalServerError, err)
			return
		}
	}
	if before.CRLStatus == "stale" {
		auditAction = "crl.refresh"
	}
	if priorNumber == "" {
		priorNumber = "0"
	}
	startAudit := time.Now().UTC()
	var startEvent setupPKIAuditEvent
	if hasPending {
		startEvent = pending.StartedEvent
	} else {
		startEvent, err = setupPKICRLAuditEvent(
			operationID, "started", auditAction, state.Host, state.Fingerprint,
			priorNumber, "", "started", startAudit,
		)
		if err != nil {
			writeSetupPKIError(w, http.StatusBadRequest, err)
			return
		}
	}
	if err := a.submitSetupPKICRLAudit(client, useSudo, state, startEvent); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("central Maintenance audit did not accept the start receipt; CRL initialization or refresh was not started: %w", err))
		return
	}
	if hasPending && pending.ResultEvent != nil {
		if pending.ResultEvent.Phase != "result" || pending.ResultEvent.Outcome != "unknown" {
			writeSetupPKIError(w, http.StatusConflict, errors.New("the pending initial-CRL result is not eligible for same-operation continuation; inspect the journal"))
			return
		}
		if err := a.submitSetupPKICRLAudit(client, useSudo, state, *pending.ResultEvent); err != nil {
			writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("replay the original unknown-result receipt before continuing the same initial-CRL operation: %w", err))
			return
		}
	}
	writeUnknown := func(message string) {
		unknownEvent, eventErr := setupPKICRLAuditEvent(
			operationID, "result", auditAction, state.Host, state.Fingerprint,
			priorNumber, "", "unknown", time.Now().UTC(),
		)
		if hasPending && pending.ResultEvent != nil &&
			pending.ResultEvent.Phase == "result" && pending.ResultEvent.Outcome == "unknown" {
			unknownEvent = *pending.ResultEvent
		}
		if eventErr == nil {
			_ = a.submitSetupPKICRLAudit(client, useSudo, state, unknownEvent)
		}
		writeSetupPKIError(w, http.StatusBadGateway, errors.New(message))
	}

	output, err := runSetupPKIHelper(client, "ensure-crl", useSudo, []byte("{}"), 16<<10)
	if err != nil {
		writeUnknown("CRL helper outcome is uncertain; inspect the target CRL; the central audit retains the accepted start receipt")
		return
	}
	var receipt setupPKICRLMetadata
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil {
		writeUnknown("remote CRL helper returned invalid metadata; central audit retains the accepted start receipt")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeUnknown("remote CRL helper returned trailing metadata; central audit retains the accepted start receipt")
		return
	}
	after, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		writeUnknown("CRL helper completed but post-operation inventory is unavailable; inspect the target; central audit retains the accepted start receipt")
		return
	}
	if err := validateSetupPKICRLRefresh(before, after, receipt, time.Now().UTC()); err != nil {
		writeUnknown("CRL helper result could not be verified: "+err.Error()+"; central audit retains the accepted start receipt")
		return
	}
	resultPhase := "result"
	if hasPending && pending.ResultEvent != nil && pending.ResultEvent.Outcome == "unknown" {
		resultPhase = "reconciled"
	}
	resultAudit, err := setupPKICRLAuditEvent(
		operationID, resultPhase, auditAction, state.Host, state.Fingerprint,
		priorNumber, receipt.Number, "success", time.Now().UTC(),
	)
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.submitSetupPKICRLAudit(client, useSudo, state, resultAudit); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("CRL change was verified, but the central Maintenance result receipt is pending"))
		return
	}
	statusAction := "initialized"
	if before.CRLStatus == "stale" {
		statusAction = "refreshed"
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{
		"status": statusAction, "changed": true, "issuer": receipt.Issuer,
		"number": receipt.Number, "next_update": receipt.NextUpdate,
		"revoked_count": receipt.RevokedCount, "central_audit": "recorded",
	})
}

// validateSetupPKICRLRefresh validates the CRL refresh result and issuer binding.
func validateSetupPKICRLRefresh(before,after setupPKIInventory,receipt setupPKICRLMetadata,now time.Time) error {
	if now.IsZero() || before.CRLStatus!="stale" && before.CRLStatus!="not_initialized" {
		return errors.New("CRL preflight state does not permit initialization or refresh")
	}
	if after.CRLStatus!="current" || !validPositiveDecimal(receipt.Number) ||
		receipt.Number!=after.CRLNumber || receipt.Issuer=="" || receipt.Issuer!=after.CRLIssuer ||
		receipt.RevokedCount!=after.CRLRevokedCount || !receipt.NextUpdate.After(now) ||
		!receipt.NextUpdate.Equal(after.CRLNextUpdate) {
		return errors.New("refreshed CRL metadata does not match a current verified inventory")
	}
	if before.CRLStatus=="stale" {
		if !decimalGreaterThan(after.CRLNumber,before.CRLNumber) || after.CRLRevokedCount!=before.CRLRevokedCount {
			return errors.New("refresh did not increase the CRL number while preserving every revoked entry")
		}
	} else if after.CRLNumber!="1" || after.CRLRevokedCount!=0 {
		return errors.New("initial CRL does not have the expected number and empty revocation set")
	}
	return nil
}

