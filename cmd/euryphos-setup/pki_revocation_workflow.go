package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type setupPKIInventoryCertificate struct {
	Slot string `json:"slot"`
	Status string `json:"status"`
	RevocationStatus string `json:"revocation_status"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	SerialNumber string `json:"serial_number"`
	Subject string `json:"subject"`
	Issuer string `json:"issuer"`
	NotBefore time.Time `json:"not_before"`
	NotAfter time.Time `json:"not_after"`
	DNSNames []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	URISANs []string `json:"uri_sans,omitempty"`
}

type setupPKIInventory struct {
	GeneratedAt time.Time `json:"generated_at"`
	CRLStatus string `json:"crl_status"`
	CRLIssuer string `json:"crl_issuer,omitempty"`
	CRLNumber string `json:"crl_number,omitempty"`
	CRLNextUpdate time.Time `json:"crl_next_update,omitempty"`
	CRLRevokedCount int `json:"crl_revoked_count,omitempty"`
	CRLSHA256 string `json:"crl_sha256,omitempty"`
	Certificates []setupPKIInventoryCertificate `json:"certificates"`
	PrivateKeysExposed bool `json:"private_keys_exposed"`
}

type setupPKIRevocationReviewRequest struct {
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	ReasonCode int `json:"reason_code"`
}

type setupPKIRevocationApprovalRequest struct {
	OperationID string `json:"operation_id"`
	ApprovalPhrase string `json:"approval_phrase"`
}

type setupPKIRevocationOperationRequest struct {
	OperationID string `json:"operation_id"`
}

type setupPKIRevocationReview struct {
	OperationID string `json:"operation_id"`
	Target setupOperationTarget `json:"target"`
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	CertificateChainSHA256 string `json:"certificate_chain_sha256,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	ExpectedCRLNumber string `json:"expected_crl_number"`
	ReasonCode int `json:"reason_code"`
	ReviewDigestSHA256 string `json:"review_digest_sha256"`
	ExpiresAt time.Time `json:"expires_at"`
	ApprovalPhrase string `json:"approval_phrase"`
	Impact []string `json:"impact"`
	Warning string `json:"warning"`
}

type setupPKIRevocationResult struct {
	Status string `json:"status"`
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	CRLNumber string `json:"crl_number"`
	RevokedCount int `json:"revoked_count"`
	NextUpdate time.Time `json:"next_update"`
}

type setupPKIRevocationDigestPayload struct {
	OperationID string `json:"operation_id"`
	Target setupOperationTarget `json:"target"`
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	CertificateChainSHA256 string `json:"certificate_chain_sha256,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	ExpectedCRLNumber string `json:"expected_crl_number"`
	ReasonCode int `json:"reason_code"`
	ExpiresAt time.Time `json:"expires_at"`
}

// setupPKITargetSnapshot captures the verified PKI identity of the selected target.
func (a *setupApp) setupPKITargetSnapshot() (*ssh.Client,bool,targetState,error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.installing { return nil,false,targetState{},errors.New("PKI operations are unavailable while an installation is running") }
	if a.target==nil || a.target.client==nil || !a.target.state.Connected {
		return nil,false,targetState{},errors.New("connect to the target and verify its SSH host key first")
	}
	if !a.target.state.ExistingInstallation { return nil,false,targetState{},errors.New("PKI setup is available only for an existing Euryphos deployment") }
	if !a.target.state.CanRoot { return nil,false,targetState{},errors.New("the verified SSH account must have root access") }
	return a.target.client,a.target.useSudo,a.target.state,nil
}

// fetchRemotePKIInventory fetches and validates the remote protected PKI inventory.
func (a *setupApp) fetchRemotePKIInventory(client *ssh.Client,useSudo bool) (setupPKIInventory,error) {
	var inventory setupPKIInventory
	output,err:=runSetupPKIHelper(client,"inspect-pki-inventory",useSudo,[]byte("{}"),1<<20)
	if err!=nil { return inventory,err }
	decoder:=json.NewDecoder(bytes.NewReader(output)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&inventory); err!=nil { return inventory,fmt.Errorf("decode remote PKI inventory: %w",err) }
	if err:=decoder.Decode(new(any)); err!=io.EOF { return inventory,errors.New("remote PKI inventory contains trailing data") }
	if inventory.PrivateKeysExposed { return inventory,errors.New("remote PKI inventory violated the public-metadata-only contract") }
	return inventory,nil
}

// findSetupPKIInventoryCertificate finds the requested certificate in the verified PKI inventory.
func findSetupPKIInventoryCertificate(inventory setupPKIInventory,slot string) (setupPKIInventoryCertificate,bool) {
	for _,certificate:=range inventory.Certificates { if certificate.Slot==slot { return certificate,true } }
	return setupPKIInventoryCertificate{},false
}

// createPKIRevocationReview creates a review record for a planned certificate revocation.
func (a *setupApp) createPKIRevocationReview(w http.ResponseWriter,r *http.Request) {
	var request setupPKIRevocationReviewRequest
	if err:=decodeSetupPKIJSON(r.Body,&request); err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	if request.Slot == "endpoint-device" {
		a.createRetiredDevicePKIRevocationReview(w, r, request)
		return
	}
	if request.DeviceID != "" || request.RotationID != "" {
		writeSetupPKIError(w,http.StatusBadRequest,errors.New("device and rotation IDs are accepted only for retired endpoint certificates"))
		return
	}
	if !validSetupRevocationSlot(request.Slot) { writeSetupPKIError(w,http.StatusBadRequest,errors.New("select a supported installed certificate slot")); return }
	serial,ok:=new(big.Int).SetString(strings.TrimSpace(request.SerialNumber),16)
	if !ok || serial.Sign()<=0 || len(serial.Bytes())>20 { writeSetupPKIError(w,http.StatusBadRequest,errors.New("certificate serial number must be positive hexadecimal")); return }
	fingerprint:=strings.ToUpper(strings.TrimSpace(request.FingerprintSHA256))
	if !validSetupFingerprint(fingerprint) { writeSetupPKIError(w,http.StatusBadRequest,errors.New("certificate fingerprint must be a SHA-256 hex value")); return }
	if request.ReasonCode<0 || request.ReasonCode>10 || request.ReasonCode==7 || request.ReasonCode==8 { writeSetupPKIError(w,http.StatusBadRequest,errors.New("select a valid certificate revocation reason")); return }
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	if inventory.CRLStatus!="current" || inventory.CRLNumber=="" {
		writeSetupPKIError(w,http.StatusConflict,errors.New("the target internal CRL must be current before a revocation review can be created"))
		return
	}
	certificate,ok:=findSetupPKIInventoryCertificate(inventory,request.Slot)
	if !ok || certificate.Status!="installed" { writeSetupPKIError(w,http.StatusConflict,errors.New("selected certificate slot is not installed")); return }
	if !strings.EqualFold(certificate.SerialNumber,serial.Text(16)) || !strings.EqualFold(certificate.FingerprintSHA256,fingerprint) {
		writeSetupPKIError(w,http.StatusConflict,errors.New("selected serial and fingerprint do not match the current target certificate"))
		return
	}
	if certificate.RevocationStatus!="not_revoked" {
		writeSetupPKIError(w,http.StatusConflict,errors.New("selected certificate is not confirmed as a current, non-revoked Euryphos-issued identity"))
		return
	}
	now:=time.Now().UTC()
	idBytes:=make([]byte,16)
	if _,err:=rand.Read(idBytes); err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	operationID:=hex.EncodeToString(idBytes)
	target:=setupPKIRenewalTarget(state)
	expires:=now.Add(15*time.Minute)
	payload:=setupPKIRevocationDigestPayload{OperationID:operationID,Target:target,Slot:request.Slot,
		SerialNumber:strings.ToUpper(serial.Text(16)),FingerprintSHA256:fingerprint,
		ExpectedCRLNumber:inventory.CRLNumber,ReasonCode:request.ReasonCode,ExpiresAt:expires}
	digest,phrase,phraseHash,err:=setupPKIRevocationApprovalMaterial(payload)
	if err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	record:=setupPKIRevocationRecord{OperationID:operationID,Target:target,Slot:payload.Slot,
		SerialNumber:payload.SerialNumber,FingerprintSHA256:fingerprint,ExpectedCRLNumber:inventory.CRLNumber,
		ReasonCode:request.ReasonCode,ReviewDigestSHA256:digest,ApprovalPhraseSHA256:phraseHash,
		ExpiresAt:expires,State:"approval_pending",CreatedAt:now,UpdatedAt:now,
		Detail:"Review is bound to the verified SSH target, exact certificate serial/fingerprint and current CRL number. No remote mutation has occurred."}
	if a.revocationJournal==nil { writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("private workstation revocation journal is unavailable: "+a.revocationJournalError)); return }
	if err:=a.revocationJournal.upsert(record); err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	writeSetupPKIJSON(w,http.StatusOK,setupPKIRevocationReview{OperationID:operationID,Target:target,Slot:payload.Slot,
		SerialNumber:payload.SerialNumber,FingerprintSHA256:fingerprint,ExpectedCRLNumber:inventory.CRLNumber,
		ReasonCode:request.ReasonCode,ReviewDigestSHA256:digest,ExpiresAt:expires,ApprovalPhrase:phrase,
		Impact:[]string{"The selected certificate serial will be permanently added to the internal CA revocation list.",
			"Existing TLS sessions are not terminated by CRL publication; the change applies to new TLS handshakes.",
			"No certificate is automatically replaced and no service is automatically restarted."},
		Warning:"Certificate revocation is irreversible. Confirm the target, certificate fingerprint, reason and CRL number before approval."})
}

// setupPKIRevocationApprovalMaterial builds the evidence required to approve a revocation.
func setupPKIRevocationApprovalMaterial(payload setupPKIRevocationDigestPayload) (digest,phrase,phraseHash string,err error) {
	encoded,err:=json.Marshal(payload); if err!=nil { return "","","",err }
	digestBytes:=sha256.Sum256(encoded)
	digest=hex.EncodeToString(digestBytes[:])
	if payload.Slot=="endpoint-device" {
		phrase="REVOKE EURYPHOS ENDPOINT CERTIFICATE "+payload.SerialNumber+
			" DEVICE "+payload.DeviceID+" ROTATION "+payload.RotationID+
			" ON "+payload.Target.Host+" REVIEW "+payload.OperationID
	} else {
		phrase="REVOKE EURYPHOS CERTIFICATE "+payload.SerialNumber+" ON "+payload.Target.Host+" REVIEW "+payload.OperationID
	}
	phraseBytes:=sha256.Sum256([]byte(phrase))
	phraseHash=hex.EncodeToString(phraseBytes[:])
	return digest,phrase,phraseHash,nil
}

type setupPKIRevocationOperationView struct {
	setupPKIRevocationRecord
	ApprovalPhrase string `json:"approval_phrase,omitempty"`
}

// listPKIRevocationOperations lists certificate revocation operations.
func (a *setupApp) listPKIRevocationOperations(w http.ResponseWriter,r *http.Request) {
	if a.revocationJournal==nil { writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("private workstation revocation journal is unavailable: "+a.revocationJournalError)); return }
	records:=a.revocationJournal.list()
	views:=make([]setupPKIRevocationOperationView,0,len(records))
	now:=time.Now().UTC()
	for _,record:=range records {
		view:=setupPKIRevocationOperationView{setupPKIRevocationRecord:record}
		if record.State=="approval_pending" && record.ExpiresAt.After(now) {
			_,phrase,_,err:=setupPKIRevocationApprovalMaterial(setupPKIRevocationDigestPayload{
				OperationID:record.OperationID,Target:record.Target,Slot:record.Slot,DeviceID:record.DeviceID,
				RotationID:record.RotationID,CertificateChainSHA256:record.CertificateChainSHA256,
				SerialNumber:record.SerialNumber,FingerprintSHA256:record.FingerprintSHA256,ExpectedCRLNumber:record.ExpectedCRLNumber,
				ReasonCode:record.ReasonCode,ExpiresAt:record.ExpiresAt,
			})
			if err==nil { view.ApprovalPhrase=phrase }
		}
		views=append(views,view)
	}
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operations":views,"journal_available":true})
}

// approvePKIRevocation approves a reviewed certificate revocation operation.
func (a *setupApp) approvePKIRevocation(w http.ResponseWriter,r *http.Request) {
	var request setupPKIRevocationApprovalRequest
	if err:=decodeSetupPKIJSON(r.Body,&request); err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	record,ok:=a.revocationJournal.get(request.OperationID)
	if !ok { writeSetupPKIError(w,http.StatusNotFound,errors.New("revocation review was not found")); return }
	now:=time.Now().UTC()
	if record.State!="approval_pending" || !record.ExpiresAt.After(now) {
		writeSetupPKIError(w,http.StatusConflict,errors.New("revocation review is no longer pending or has expired")); return
	}
	digest,phrase,phraseHash,err:=setupPKIRevocationApprovalMaterial(setupPKIRevocationDigestPayload{
		OperationID:record.OperationID,Target:record.Target,Slot:record.Slot,DeviceID:record.DeviceID,
		RotationID:record.RotationID,CertificateChainSHA256:record.CertificateChainSHA256,
		SerialNumber:record.SerialNumber,FingerprintSHA256:record.FingerprintSHA256,ExpectedCRLNumber:record.ExpectedCRLNumber,
		ReasonCode:record.ReasonCode,ExpiresAt:record.ExpiresAt,
	})
	if err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	if len(request.ApprovalPhrase)>512 || request.ApprovalPhrase!=phrase || phraseHash!=record.ApprovalPhraseSHA256 || digest!=record.ReviewDigestSHA256 {
		writeSetupPKIError(w,http.StatusForbidden,errors.New("typed approval phrase does not match this exact certificate review")); return
	}
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	if !setupPKIRenewalTargetMatches(record.Target,state) { writeSetupPKIError(w,http.StatusConflict,errors.New("verified SSH target changed since this review was created")); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	if err:=a.validatePKIRevocationTarget(client,useSudo,state,record,inventory); err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	approved:=now
	if err:=a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
		if current.State!="approval_pending" || !current.ExpiresAt.After(now) { return errors.New("revocation review changed or expired before approval was recorded") }
		current.State="approved"; current.ApprovedAt=&approved
		current.Detail="Exact typed approval recorded locally after rechecking the target, certificate and CRL number. Remote revocation has not yet executed."
		return nil
	}); err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation_id":record.OperationID,"state":"approved","approved_at":approved})
}

// validatePKIRevocationReviewAgainstInventory checks that revocation review evidence matches the current inventory.
func validatePKIRevocationReviewAgainstInventory(record setupPKIRevocationRecord,inventory setupPKIInventory) error {
	if inventory.CRLStatus!="current" || inventory.CRLNumber!=record.ExpectedCRLNumber {
		return errors.New("target CRL changed or is no longer current; create a new revocation review")
	}
	certificate,ok:=findSetupPKIInventoryCertificate(inventory,record.Slot)
	if !ok || certificate.Status!="installed" || !strings.EqualFold(certificate.SerialNumber,record.SerialNumber) ||
		!strings.EqualFold(certificate.FingerprintSHA256,record.FingerprintSHA256) {
		return errors.New("target certificate changed after review; create a new review")
	}
	if certificate.RevocationStatus!="not_revoked" { return errors.New("target certificate is no longer confirmed as non-revoked") }
	return nil
}

// executePKIRevocation executes the approved certificate revocation on the remote target.
func (a *setupApp) executePKIRevocation(w http.ResponseWriter,r *http.Request) {
	var request setupPKIRevocationOperationRequest
	if err:=decodeSetupPKIJSON(r.Body,&request); err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	record,ok:=a.revocationJournal.get(request.OperationID)
	if !ok || record.State!="approved" { writeSetupPKIError(w,http.StatusConflict,errors.New("an explicitly approved revocation operation is required")); return }
	now:=time.Now().UTC()
	if !record.ExpiresAt.After(now) { writeSetupPKIError(w,http.StatusConflict,errors.New("approved revocation review expired; create a new review")); return }
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	if !setupPKIRenewalTargetMatches(record.Target,state) { writeSetupPKIError(w,http.StatusConflict,errors.New("verified SSH target changed after approval")); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	if err:=a.validatePKIRevocationTarget(client,useSudo,state,record,inventory); err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	payloadFields:=map[string]any{"slot":record.Slot,"serial_number":record.SerialNumber,
		"fingerprint_sha256":record.FingerprintSHA256,"expected_crl_number":record.ExpectedCRLNumber,"reason_code":record.ReasonCode}
	if record.Slot=="endpoint-device" {
		retired,fetchErr:=a.fetchPairedRetiredDeviceCertificates(client,state,1,100,record.RotationID)
		if fetchErr!=nil || retired.Count!=1 || len(retired.Items)!=1 {
			writeSetupPKIError(w,http.StatusConflict,errors.New("could not retrieve the exact reviewed retired endpoint chain; no remote mutation was issued"))
			return
		}
		item:=retired.Items[0]
		chainDigest:=sha256.Sum256([]byte(item.CertificateChainPEM))
		if item.DeviceID!=record.DeviceID || item.RotationID!=record.RotationID || hex.EncodeToString(chainDigest[:])!=record.CertificateChainSHA256 {
			writeSetupPKIError(w,http.StatusConflict,errors.New("retired endpoint chain changed after approval; no remote mutation was issued"))
			return
		}
		payloadFields["device_id"]=record.DeviceID
		payloadFields["rotation_id"]=record.RotationID
		payloadFields["certificate_chain_pem"]=[]byte(item.CertificateChainPEM)
	}
	payload,_:=json.Marshal(payloadFields)
	started:=now
	startAudit := setupPKIRevocationAuditEvent(record, "started", "started", started)
	if _, err := a.submitMaintenancePKIAudit(startAudit); err != nil {
		writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("central Maintenance audit did not accept the start receipt; certificate revocation was not started"))
		return
	}
	if err:=a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
		if current.State!="approved" || !current.ExpiresAt.After(now) { return errors.New("revocation approval changed or expired before execution") }
		current.State="running"; current.StartedAt=&started
		current.CentralAuditPhase="started"
		current.Detail="Central Maintenance accepted the operation start receipt. Remote revocation is running; an interrupted result requires inspection."
		return nil
	}); err!=nil {
		failedAt:=time.Now().UTC()
		_,_ = a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(record,"result","failed",failedAt))
		writeSetupPKIError(w,http.StatusConflict,errors.New("could not persist the approved revocation start state; no remote revocation was issued"))
		return
	}
	output,runErr:=runSetupPKIHelper(client,"revoke-identity",useSudo,payload,64<<10)
	if runErr!=nil {
		completedAt:=time.Now().UTC()
		_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
			current.State="needs_inspection"; current.CentralAuditResultAt=&completedAt; current.CentralAuditPhase="result"
			current.Detail="Remote command outcome is uncertain. Central Maintenance has the start receipt; inspect the target CRL and certificate slot before any retry."
			return nil
		})
		auditRecord,_:=a.revocationJournal.get(record.OperationID)
		resultAudit:=setupPKIRevocationAuditEvent(auditRecord,"result","unknown",completedAt)
		if _,auditErr:=a.submitMaintenancePKIAudit(resultAudit); auditErr==nil {
			_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{current.CentralAuditPhase="result";return nil})
		}
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("revocation command outcome is uncertain; inspect the target before retrying; central audit status remains pending if the result receipt was not accepted"))
		return
	}
	var result setupPKIRevocationResult
	decoder:=json.NewDecoder(bytes.NewReader(output)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&result); err!=nil || decoder.Decode(new(any))!=io.EOF ||
		result.Status!="revoked" || result.Slot!=record.Slot ||
		(record.Slot=="endpoint-device" && (result.DeviceID!=record.DeviceID || result.RotationID!=record.RotationID)) ||
		!strings.EqualFold(result.SerialNumber,record.SerialNumber) ||
		!strings.EqualFold(result.FingerprintSHA256,record.FingerprintSHA256) ||
		!validPositiveDecimal(result.CRLNumber) {
		completedAt:=time.Now().UTC()
		_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
			current.State="needs_inspection"; current.CentralAuditResultAt=&completedAt
			current.Detail="Remote output did not satisfy the expected public revocation receipt; inspect the target before retrying."
			return nil
		})
		auditRecord,_:=a.revocationJournal.get(record.OperationID)
		if _,auditErr:=a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(auditRecord,"result","unknown",completedAt)); auditErr==nil {
			_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{current.CentralAuditPhase="result";return nil})
		}
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("revocation result could not be verified; inspect the target; central audit may remain pending"))
		return
	}
	after,inspectErr:=a.fetchRemotePKIInventory(client,useSudo)
	verified:=false
	if inspectErr==nil && after.CRLNumber==result.CRLNumber &&
		decimalGreaterThan(result.CRLNumber,record.ExpectedCRLNumber) && after.CRLStatus=="current" {
		if record.Slot=="endpoint-device" {
			verified=a.retiredDeviceRevocationConfirmed(client,state,record,result.CRLNumber)==nil
		} else {
			certificate,found:=findSetupPKIInventoryCertificate(after,record.Slot)
			verified=found && certificate.RevocationStatus=="revoked" &&
				strings.EqualFold(certificate.SerialNumber,record.SerialNumber) &&
				strings.EqualFold(certificate.FingerprintSHA256,record.FingerprintSHA256)
		}
	}
	if !verified {
		completedAt:=time.Now().UTC()
		_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
			current.State="needs_inspection"; current.CentralAuditResultAt=&completedAt
			current.Detail="The remote result was received but the subsequent inventory did not confirm the exact revoked serial and CRL number."
			return nil
		})
		auditRecord,_:=a.revocationJournal.get(record.OperationID)
		if _,auditErr:=a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(auditRecord,"result","unknown",completedAt)); auditErr==nil {
			_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{current.CentralAuditPhase="result";return nil})
		}
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("revocation was issued but post-operation verification is incomplete; inspect the target; central audit may remain pending"))
		return
	}
	completed:=time.Now().UTC()
	if err:=a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
		current.State="completed"; current.CompletedAt=&completed; current.CentralAuditResultAt=&completed; current.CentralAuditPhase="result"; current.ResultCRLNumber=result.CRLNumber
		current.Detail="Revocation was confirmed in the newer signed CRL and the target inventory reports the selected certificate as revoked."
		return nil
	}); err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
	auditRecord,_:=a.revocationJournal.get(record.OperationID)
	if _,auditErr:=a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(auditRecord,"result","success",completed)); auditErr!=nil {
		writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("revocation was verified, but the central Maintenance result receipt is pending; do not repeat the revocation"))
		return
	}
	_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{current.CentralAuditPhase="result";return nil})
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation_id":record.OperationID,"state":"completed","result":result,"central_audit":"recorded"})
}

// inspectPKIRevocation inspects the remote certificate revocation state.
func (a *setupApp) inspectPKIRevocation(w http.ResponseWriter,r *http.Request) {
	var request setupPKIRevocationOperationRequest
	if err:=decodeSetupPKIJSON(r.Body,&request); err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	record,ok:=a.revocationJournal.get(request.OperationID)
	if !ok { writeSetupPKIError(w,http.StatusNotFound,errors.New("revocation operation was not found")); return }
	if record.State=="cancelled" { writeSetupPKIJSON(w,http.StatusOK,record); return }
	if record.State=="completed" {
		if record.CentralAuditPhase == "" {
			writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation":record,"central_audit":"not_linked"})
			return
		}
		phase:="result"
		if record.CentralAuditPhase=="reconciled" { phase="reconciled" }
		when:=record.CentralAuditResultAt
		if when==nil { when=record.CompletedAt }
		if when==nil { t:=record.UpdatedAt; when=&t }
		if _,auditErr:=a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(record,phase,"success",*when)); auditErr!=nil {
			writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("revocation is verified locally, but central Maintenance audit acceptance is still pending"))
			return
		}
		writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation":record,"central_audit":"recorded"})
		return
	}
	client,useSudo,state,err:=a.setupPKITargetSnapshot()
	if err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	if !setupPKIRenewalTargetMatches(record.Target,state) { writeSetupPKIError(w,http.StatusConflict,errors.New("verified SSH target differs from the reviewed revocation target")); return }
	inventory,err:=a.fetchRemotePKIInventory(client,useSudo)
	if err!=nil { writeSetupPKIError(w,http.StatusBadGateway,err); return }
	confirmed := false
	if inventory.CRLStatus=="current" && decimalGreaterThan(inventory.CRLNumber,record.ExpectedCRLNumber) {
		if record.Slot=="endpoint-device" {
			confirmed = a.retiredDeviceRevocationConfirmed(client,state,record,inventory.CRLNumber)==nil
		} else {
			certificate,found:=findSetupPKIInventoryCertificate(inventory,record.Slot)
			confirmed = found && certificate.RevocationStatus=="revoked" &&
				strings.EqualFold(certificate.SerialNumber,record.SerialNumber) &&
				strings.EqualFold(certificate.FingerprintSHA256,record.FingerprintSHA256)
		}
	}
	if confirmed {
		if record.State=="running" || record.State=="needs_inspection" {
			completed:=time.Now().UTC()
			if err:=a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
				current.State="completed"; current.CompletedAt=&completed; current.CentralAuditResultAt=&completed; current.CentralAuditPhase="reconciled"; current.ResultCRLNumber=inventory.CRLNumber
				current.Detail="Target inspection confirmed that the reviewed certificate is revoked in the current signed CRL."
				return nil
			}); err!=nil { writeSetupPKIError(w,http.StatusInternalServerError,err); return }
			record,_=a.revocationJournal.get(record.OperationID)
			phase:="reconciled"
			if _,auditErr:=a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(record,phase,"success",completed)); auditErr!=nil {
				writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("target inspection verified revocation, but central Maintenance reconciliation is pending"))
				return
			}
			_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{current.CentralAuditPhase=phase;return nil})
			record,_=a.revocationJournal.get(record.OperationID)
		}
	} else if record.State=="running" {
		_ = a.revocationJournal.update(record.OperationID,func(current *setupPKIRevocationRecord)error{
			current.State="needs_inspection"; current.Detail="Target inspection did not confirm revocation. Do not replay automatically; reconcile the certificate and CRL before taking further action."
			return nil
		})
		record,_=a.revocationJournal.get(record.OperationID)
	}
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation":record,"crl_status":inventory.CRLStatus,"crl_number":inventory.CRLNumber})
}

// decimalGreaterThan compares two validated positive decimal values.
func decimalGreaterThan(candidate,baseline string) bool {
	left,okLeft:=new(big.Int).SetString(candidate,10)
	right,okRight:=new(big.Int).SetString(baseline,10)
	return okLeft && okRight && left.Cmp(right)>0
}

// cancelPKIRevocation cancels a revocation operation that has not been executed.
func (a *setupApp) cancelPKIRevocation(w http.ResponseWriter,r *http.Request) {
	var request setupPKIRevocationOperationRequest
	if err:=decodeSetupPKIJSON(r.Body,&request); err!=nil { writeSetupPKIError(w,http.StatusBadRequest,err); return }
	if err:=a.revocationJournal.update(request.OperationID,func(record *setupPKIRevocationRecord)error{
		if record.State!="approval_pending" { return errors.New("only a pending revocation review can be cancelled") }
		record.State="cancelled"; record.Detail="The operator cancelled this review before approval; no remote mutation occurred."
		record.CompletedAt=nil; record.ResultCRLNumber=""
		return nil
	}); err!=nil { writeSetupPKIError(w,http.StatusConflict,err); return }
	writeSetupPKIJSON(w,http.StatusOK,map[string]any{"operation_id":request.OperationID,"state":"cancelled"})
}
