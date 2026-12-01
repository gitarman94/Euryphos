package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"golang.org/x/crypto/ssh"
)

type setupPKICRLMetadata struct {
	Issuer string `json:"issuer"`
	Number string `json:"number"`
	ThisUpdate time.Time `json:"this_update"`
	NextUpdate time.Time `json:"next_update"`
	RevokedCount int `json:"revoked_count"`
}

func (a *setupApp) inspectPKICRL(w http.ResponseWriter,r *http.Request) {
	client,useSudo,_,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{
		"status":inventory.CRLStatus,"issuer":inventory.CRLIssuer,"number":inventory.CRLNumber,
		"next_update":inventory.CRLNextUpdate,"revoked_count":inventory.CRLRevokedCount,
		"refresh_available":inventory.CRLStatus=="not_initialized" || inventory.CRLStatus=="stale",
	})
}

func (a *setupApp) ensurePKICRL(w http.ResponseWriter,r *http.Request) {
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	before,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	if before.CRLStatus=="current" {
		writeSetupPKIJSON(w,http.StatusOK,map[string]any{"status":"current","changed":false,
			"number":before.CRLNumber,"next_update":before.CRLNextUpdate,"revoked_count":before.CRLRevokedCount})
		return
	}
	if before.CRLStatus!="not_initialized" && before.CRLStatus!="stale" {
		writeSetupPKIError(w,http.StatusConflict,errors.New("CRL is invalid or unavailable; automatic initialization/refresh is blocked"))
		return
	}
	if !setupPKIRenewalTargetMatches(setupPKIRenewalTarget(state),state) {
		writeSetupPKIError(w,http.StatusConflict,errors.New("verified target identity is unavailable")); return
	}
	output,err:=runSetupPKIHelper(client,"ensure-crl",useSudo,[]byte("{}"),16<<10)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	var receipt setupPKICRLMetadata
	decoder:=json.NewDecoder(bytes.NewReader(output)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&receipt); err!=nil { writeSetupPKIError(w,http.StatusBadGateway,errors.New("remote CRL helper returned invalid metadata")); return }
	if err:=decoder.Decode(new(any)); err!=io.EOF { writeSetupPKIError(w,http.StatusBadGateway,errors.New("remote CRL helper returned trailing metadata")); return }
	after,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,errors.New("CRL helper completed but post-operation inventory is unavailable; inspect the target")); return }
	if err:=validateSetupPKICRLRefresh(before,after,receipt,time.Now().UTC()); err!=nil {
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("CRL helper result could not be verified: "+err.Error())); return
	}
	action:="initialized"
	if before.CRLStatus=="stale" { action="refreshed" }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"status":action,"changed":true,"issuer":receipt.Issuer,
		"number":receipt.Number,"next_update":receipt.NextUpdate,"revoked_count":receipt.RevokedCount})
}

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

var _ *ssh.Client
