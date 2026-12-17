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

// inspectPKICRL inspects the current protected CRL on the selected target.
func (a *setupApp) inspectPKICRL(w http.ResponseWriter,r *http.Request) {
	client,useSudo,_,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{
		"status":inventory.CRLStatus,"issuer":inventory.CRLIssuer,"number":inventory.CRLNumber,
		"next_update":inventory.CRLNextUpdate,"revoked_count":inventory.CRLRevokedCount,"sha256":inventory.CRLSHA256,
		"refresh_available":inventory.CRLStatus=="not_initialized" || inventory.CRLStatus=="stale",
	})
}

// ensurePKICRL creates or refreshes the protected CRL on the selected target.
func (a *setupApp) ensurePKICRL(w http.ResponseWriter,r *http.Request) {
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	before,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	if before.CRLStatus=="current" {
		a.mu.Lock()
		pendingBootstrapAudit := a.bootstrapCRLAudit
		a.mu.Unlock()
		if pendingBootstrapAudit != nil && pendingBootstrapAudit.TargetHost == state.Host &&
			pendingBootstrapAudit.HostKey == state.Fingerprint && pendingBootstrapAudit.ExpiresAt.After(time.Now().UTC()) {
			reconciled, auditErr := setupPKICRLAuditEvent(
				pendingBootstrapAudit.OperationID, "reconciled", "crl.initialization",
				state.Host, state.Fingerprint, "0", before.CRLNumber, "success", time.Now().UTC(),
			)
			if auditErr == nil {
				auditErr = a.submitSetupPKICRLAudit(client, useSudo, state, reconciled)
			}
			if auditErr != nil {
				writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("the initial CRL is current, but its pending central audit receipt could not be reconciled: "+auditErr.Error()))
				return
			}
		}
		writeSetupPKIJSON(w,http.StatusOK,map[string]any{"status":"current","changed":false,
			"number":before.CRLNumber,"next_update":before.CRLNextUpdate,"revoked_count":before.CRLRevokedCount})
		return
	}
	if before.CRLStatus!="not_initialized" && before.CRLStatus!="stale" {
		writeSetupPKIError(w,http.StatusConflict,errors.New("CRL is invalid or unavailable; automatic initialization/refresh is blocked"))
		return
	}
	a.mu.Lock()
	pendingBootstrapAudit := a.bootstrapCRLAudit
	a.mu.Unlock()
	var operationID string
	if pendingBootstrapAudit != nil && pendingBootstrapAudit.TargetHost == state.Host &&
		pendingBootstrapAudit.HostKey == state.Fingerprint && pendingBootstrapAudit.ExpiresAt.After(time.Now().UTC()) {
		operationID = pendingBootstrapAudit.OperationID
	} else {
		operationID,err = newSetupPKIAuditOperationID()
		if err != nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	}
	if err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	auditAction:="crl.initialization"
	priorNumber:=before.CRLNumber
	if before.CRLStatus=="stale" { auditAction="crl.refresh" }
	if priorNumber=="" { priorNumber="0" }
	started:=time.Now().UTC()
	startAudit,err:=setupPKICRLAuditEvent(operationID,"started",auditAction,state.Host,state.Fingerprint,priorNumber,"","started",started)
	if err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	if pendingBootstrapAudit != nil && pendingBootstrapAudit.OperationID == operationID && auditAction == "crl.initialization" {
		startAudit = pendingBootstrapAudit.StartedEvent
	}
	if err:=a.submitSetupPKICRLAudit(client,useSudo,state,startAudit); err!=nil {
		writeSetupPKIError(w,http.StatusServiceUnavailable,fmt.Errorf("central Maintenance audit did not accept the start receipt; CRL initialization or refresh was not started: %w",err))
		return
	}
	output,err:=runSetupPKIHelper(client,"ensure-crl",useSudo,[]byte("{}"),16<<10)
	if err!=nil {
		unknownEvent,_:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,"","unknown",time.Now().UTC())
		_ = a.submitSetupPKICRLAudit(client,useSudo,state,unknownEvent)
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("CRL helper outcome is uncertain; inspect the target CRL; the central audit retains the accepted start receipt"))
		return
	}
	var receipt setupPKICRLMetadata
	decoder:=json.NewDecoder(bytes.NewReader(output)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&receipt); err!=nil {
		unknownEvent,_:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,"","unknown",time.Now().UTC()); _ = a.submitSetupPKICRLAudit(client,useSudo,state,unknownEvent)
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("remote CRL helper returned invalid metadata; central audit retains the accepted start receipt")); return
	}
	if err:=decoder.Decode(new(any)); err!=io.EOF {
		unknownEvent,_:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,"","unknown",time.Now().UTC()); _ = a.submitSetupPKICRLAudit(client,useSudo,state,unknownEvent)
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("remote CRL helper returned trailing metadata; central audit retains the accepted start receipt")); return
	}
	after,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil {
		unknownEvent,_:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,"","unknown",time.Now().UTC()); _ = a.submitSetupPKICRLAudit(client,useSudo,state,unknownEvent)
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("CRL helper completed but post-operation inventory is unavailable; inspect the target; central audit retains the accepted start receipt")); return
	}
	if err:=validateSetupPKICRLRefresh(before,after,receipt,time.Now().UTC()); err!=nil {
		unknownEvent,_:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,"","unknown",time.Now().UTC()); _ = a.submitSetupPKICRLAudit(client,useSudo,state,unknownEvent)
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("CRL helper result could not be verified: "+err.Error()+"; central audit retains the accepted start receipt")); return
	}
	resultAudit,err:=setupPKICRLAuditEvent(operationID,"result",auditAction,state.Host,state.Fingerprint,priorNumber,receipt.Number,"success",time.Now().UTC())
	if err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	if err:=a.submitSetupPKICRLAudit(client,useSudo,state,resultAudit); err!=nil {
		writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("CRL change was verified, but the central Maintenance result receipt is pending"))
		return
	}
	statusAction:="initialized"
	if before.CRLStatus=="stale" { statusAction="refreshed" }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"status":statusAction,"changed":true,"issuer":receipt.Issuer,
		"number":receipt.Number,"next_update":receipt.NextUpdate,"revoked_count":receipt.RevokedCount,"central_audit":"recorded"})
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

