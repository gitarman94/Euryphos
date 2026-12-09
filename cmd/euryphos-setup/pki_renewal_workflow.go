package main

import (
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type setupRenewalCSRResponse struct {
	OperationID         string                  `json:"operation_id"`
	CSRPEM              string                  `json:"csr_pem"`
	PreviousCertificate pki.CertificateMetadata `json:"previous_certificate"`
}

type setupRenewalInspection struct {
	OperationID string `json:"operation_id"`
	Identity pki.Identity `json:"identity"`
	CreatedAt time.Time `json:"created_at"`
	PreviousFingerprintSHA256 string `json:"previous_fingerprint_sha256"`
	ActiveCertificate *pki.CertificateMetadata `json:"active_certificate,omitempty"`
	PreviousCertificate *pki.CertificateMetadata `json:"previous_certificate,omitempty"`
	ActiveMatches bool `json:"active_matches"`
	CSRPEM string `json:"csr_pem,omitempty"`
	CandidatePresent bool `json:"candidate_present"`
	CandidateCertificate *pki.CertificateMetadata `json:"candidate_certificate,omitempty"`
	Approval *pki.PendingLeafApproval `json:"approval,omitempty"`
	Activation *pki.PendingLeafActivation `json:"activation,omitempty"`
	State string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

type setupLeafRenewalRequest struct {
	Identity            pki.Identity `json:"identity"`
	OperationID         string       `json:"operation_id"`
	CertificateChainPEM string       `json:"certificate_chain_pem,omitempty"`
	TrustBundlePEM      string       `json:"trust_bundle_pem,omitempty"`
}

// setupRenewalIdentity builds the certificate identity approved for renewal.
func setupRenewalIdentity(identity pki.Identity) error {
	switch identity.Purpose {
	case pki.PurposeBrowserHTTPS:
		return validateMasterIdentityForSetup(identity)
	case pki.PurposeInternalServiceServer, pki.PurposeInternalServiceClient:
		if err := identity.Validate(); err != nil {
			return err
		}
		if identity.Service != "master" && identity.Service != "nats" {
			return errors.New("Setup renewal supports only the currently provisioned Master and NATS service slots")
		}
		return nil
	default:
		return errors.New("Setup renewal supports Master browser and internal service identities only")
	}
}

// validateMasterIdentityForSetup validates the Master identity before Setup changes its certificate.
func validateMasterIdentityForSetup(identity pki.Identity) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	if identity.Service != "master" {
		return errors.New("browser renewal identity must belong to the Master")
	}
	return nil
}

// newSetupPKIOperationID generates a unique identifier for a Setup PKI operation.
func newSetupPKIOperationID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate renewal operation ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// createLeafRenewalCSR creates a staged leaf certificate request on the remote target.
func (a *setupApp) createLeafRenewalCSR(w http.ResponseWriter, r *http.Request) {
	var request struct { Identity pki.Identity `json:"identity"` }
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err); return
	}
	if err := setupRenewalIdentity(request.Identity); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err); return
	}
	if a.renewalJournal == nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("durable workstation PKI renewal journal unavailable: "+a.renewalJournalError)); return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil { writeSetupPKIError(w, http.StatusConflict, err); return }
	target, err := currentSetupPKIRenewalTarget(a, client)
	if err != nil { writeSetupPKIError(w, http.StatusConflict, err); return }
	operationID, err := newSetupPKIOperationID()
	if err != nil { writeSetupPKIError(w, http.StatusInternalServerError, err); return }
	now := time.Now().UTC()
	record := setupPKIRenewalRecord{
		OperationID: operationID, Identity: request.Identity,
		Target: setupPKIRenewalTarget(target), State: "preparing",
		CreatedAt: now, UpdatedAt: now,
	}
	// Persist the operation ID and host binding before target-side key generation.
	if err := a.renewalJournal.upsert(record); err != nil {
		writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("persist renewal operation before target key generation: %w", err)); return
	}
	payload, err := json.Marshal(struct {
		Identity pki.Identity `json:"identity"`
		OperationID string `json:"operation_id"`
	}{request.Identity, operationID})
	if err != nil { writeSetupPKIError(w, http.StatusInternalServerError, err); return }
	output, err := runSetupPKIHelper(client, "create-renewal-csr", useSudo, payload, 2*pki.MaxCSRBytes)
	if err != nil { writeSetupPKIError(w, http.StatusBadGateway, err); return }
	var result setupRenewalCSRResponse
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid renewal CSR data: %w", err)); return
	}
	if result.OperationID != operationID || len(result.CSRPEM) == 0 || len(result.CSRPEM) > pki.MaxCSRBytes ||
		!strings.Contains(result.CSRPEM, "-----BEGIN CERTIFICATE REQUEST-----") ||
		!strings.Contains(result.CSRPEM, "-----END CERTIFICATE REQUEST-----") ||
		!validSetupCertificateMetadata(result.PreviousCertificate) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned incomplete or mismatched renewal material")); return
	}
	if err := a.renewalJournal.update(operationID, func(current *setupPKIRenewalRecord) error {
		if !pkiIdentityEqualSetup(current.Identity, request.Identity) || current.Target != setupPKIRenewalTarget(target) {
			return errors.New("workstation renewal record changed during target preparation")
		}
		current.PreviousCertificate = result.PreviousCertificate
		current.PreviousFingerprintSHA256 = result.PreviousCertificate.FingerprintSHA256
		current.State = "prepared"
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("target CSR exists but its result could not be persisted locally; re-inspect the operation: %w", err)); return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

// issueLeafRenewalCertificate requests issuance of the staged leaf certificate.
func (a *setupApp) issueLeafRenewalCertificate(w http.ResponseWriter, r *http.Request) {
	var request setupLeafRenewalRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil { writeSetupPKIError(w, http.StatusBadRequest, err); return }
	if err := setupRenewalIdentity(request.Identity); err != nil { writeSetupPKIError(w, http.StatusBadRequest, err); return }
	if !pki.ValidPendingLeafOperationID(request.OperationID) || request.CertificateChainPEM != "" || request.TrustBundlePEM != "" {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("internal-CA renewal requires a valid operation ID and typed identity only")); return
	}
	record, client, useSudo, err := a.existingSetupRenewalTarget(request.OperationID, request.Identity)
	if err != nil { writeSetupPKIError(w, http.StatusConflict, err); return }
	payload, err := json.Marshal(struct {
		Identity pki.Identity `json:"identity"`
		OperationID string `json:"operation_id"`
	}{request.Identity, request.OperationID})
	if err != nil { writeSetupPKIError(w, http.StatusInternalServerError, err); return }
	output, err := runSetupPKIHelper(client, "issue-renewal-certificate", useSudo, payload, 64<<10)
	if err != nil { writeSetupPKIError(w, http.StatusBadGateway, err); return }
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &metadata); err != nil || !validSetupCertificateMetadata(metadata) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned invalid or incomplete renewal metadata")); return
	}
	if err := a.renewalJournal.update(request.OperationID, func(current *setupPKIRenewalRecord) error {
		if current.Target != record.Target || !pkiIdentityEqualSetup(current.Identity, request.Identity) { return errors.New("workstation renewal binding changed") }
		if current.CandidateCertificate != nil && current.CandidateCertificate.FingerprintSHA256 != metadata.FingerprintSHA256 {
			return errors.New("a different candidate fingerprint is already recorded for this operation")
		}
		current.CandidateCertificate = &metadata
		current.State = "staged"
		current.Detail = ""
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("candidate was staged remotely but local journal update failed; inspect before continuing: %w", err)); return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}

// stageLeafRenewalCertificate stages the issued leaf certificate without replacing the active identity.
func (a *setupApp) stageLeafRenewalCertificate(w http.ResponseWriter, r *http.Request) {
	var request setupLeafRenewalRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil { writeSetupPKIError(w, http.StatusBadRequest, err); return }
	if err := setupRenewalIdentity(request.Identity); err != nil { writeSetupPKIError(w, http.StatusBadRequest, err); return }
	if !pki.ValidPendingLeafOperationID(request.OperationID) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("a valid renewal operation ID is required")); return
	}
	chain, trust, err := validateSetupPKIPublicMaterial(request.CertificateChainPEM, request.TrustBundlePEM)
	if err != nil { writeSetupPKIError(w, http.StatusBadRequest, err); return }
	if len(trust) != 0 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("renewal staging cannot change installed trust roots")); return
	}
	record, client, useSudo, err := a.existingSetupRenewalTarget(request.OperationID, request.Identity)
	if err != nil { writeSetupPKIError(w, http.StatusConflict, err); return }
	payload, err := json.Marshal(struct {
		Identity pki.Identity `json:"identity"`
		OperationID string `json:"operation_id"`
		CertificateChainPEM []byte `json:"certificate_chain_pem"`
	}{request.Identity, request.OperationID, chain})
	if err != nil { writeSetupPKIError(w, http.StatusInternalServerError, err); return }
	output, err := runSetupPKIHelper(client, "stage-renewal-certificate", useSudo, payload, 64<<10)
	if err != nil { writeSetupPKIError(w, http.StatusBadGateway, err); return }
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &metadata); err != nil || !validSetupCertificateMetadata(metadata) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned invalid or incomplete staged certificate metadata")); return
	}
	if err := a.renewalJournal.update(request.OperationID, func(current *setupPKIRenewalRecord) error {
		if current.Target != record.Target || !pkiIdentityEqualSetup(current.Identity, request.Identity) { return errors.New("workstation renewal binding changed") }
		if current.CandidateCertificate != nil && current.CandidateCertificate.FingerprintSHA256 != metadata.FingerprintSHA256 {
			return errors.New("a different candidate fingerprint is already recorded for this operation")
		}
		current.CandidateCertificate = &metadata
		current.State = "staged"
		current.Detail = ""
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("candidate was staged remotely but local journal update failed; inspect before continuing: %w", err)); return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}


 
// listLeafRenewals lists the staged leaf certificate renewals.
func (a *setupApp) listLeafRenewals(w http.ResponseWriter, r *http.Request) {
	if a.renewalJournal == nil {
		writeSetupPKIJSON(w, http.StatusServiceUnavailable, map[string]any{"journal_available":false,"journal_error":a.renewalJournalError,"records":[]setupPKIRenewalRecord{}})
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{"journal_available":true,"records":a.renewalJournal.list()})
}

// currentSetupPKIRenewalTarget returns the currently connected target for a renewal operation.
func currentSetupPKIRenewalTarget(a *setupApp, client *ssh.Client) (targetState, error) {
	if a == nil || client == nil { return targetState{}, errors.New("verified SSH target is unavailable") }
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.target == nil || a.target.client != client || !a.target.state.Connected ||
		!a.target.state.ExistingInstallation || !a.target.state.CanRoot {
		return targetState{}, errors.New("verified SSH target changed or is no longer eligible for PKI renewal")
	}
	return a.target.state, nil
}

// existingSetupRenewalTarget resolves the target stored in an existing renewal record.
func (a *setupApp) existingSetupRenewalTarget(operationID string, identity pki.Identity) (setupPKIRenewalRecord, *ssh.Client, bool, error) {
	var empty setupPKIRenewalRecord
	if a == nil || a.renewalJournal == nil { return empty,nil,false,errors.New("durable workstation PKI renewal journal is unavailable") }
	if !pki.ValidPendingLeafOperationID(operationID) { return empty,nil,false,errors.New("invalid renewal operation ID") }
	record,ok:=a.renewalJournal.get(operationID)
	if !ok { return empty,nil,false,errors.New("renewal operation is not recorded on this workstation; inspect the original Setup journal") }
	if !pkiIdentityEqualSetup(record.Identity,identity) { return empty,nil,false,errors.New("renewal identity does not match the workstation operation record") }
	client,useSudo,err:=a.setupPKITarget()
	if err!=nil{return empty,nil,false,err}
	target,err:=currentSetupPKIRenewalTarget(a,client)
	if err!=nil{return empty,nil,false,err}
	if !setupPKIRenewalTargetMatches(record.Target,target) {
		return empty,nil,false,errors.New("connected SSH host key, host, account or port does not match the renewal operation target")
	}
	return record,client,useSudo,nil
}

// inspectLeafRenewal inspects and reconciles the remote leaf renewal state.
func (a *setupApp) inspectLeafRenewal(w http.ResponseWriter,r *http.Request) {
	var request struct { OperationID string `json:"operation_id"` }
	if err:=decodeSetupPKIJSON(r.Body,&request);err!=nil{writeSetupPKIError(w,http.StatusBadRequest,err);return}
	if a==nil||a.renewalJournal==nil{writeSetupPKIError(w,http.StatusServiceUnavailable,errors.New("durable workstation PKI renewal journal is unavailable"));return}
	record,client,useSudo,err:=a.existingSetupRenewalTarget(request.OperationID,mustHaveRenewalIdentity(a,request.OperationID))
	if err!=nil{writeSetupPKIError(w,http.StatusConflict,err);return}
	payload,err:=json.Marshal(struct{OperationID string `json:"operation_id"`}{request.OperationID})
	if err!=nil{writeSetupPKIError(w,http.StatusInternalServerError,err);return}
	output,err:=runSetupPKIHelper(client,"inspect-renewal",useSudo,payload,2*pki.MaxPEMBytes)
	if err!=nil{writeSetupPKIError(w,http.StatusBadGateway,err);return}
	var inspection setupRenewalInspection
	if err:=decodeSetupPKIJSON(strings.NewReader(string(output)),&inspection);err!=nil{
		writeSetupPKIError(w,http.StatusBadGateway,fmt.Errorf("remote renewal inspection is malformed: %w",err));return
	}
	if inspection.OperationID!=request.OperationID||!pkiIdentityEqualSetup(inspection.Identity,record.Identity)||
		!validSetupFingerprint(inspection.PreviousFingerprintSHA256)||(record.PreviousFingerprintSHA256!=""&&inspection.PreviousFingerprintSHA256!=record.PreviousFingerprintSHA256)||(record.PreviousFingerprintSHA256==""&&record.State!="preparing")||inspection.CreatedAt.IsZero()||
		(inspection.CandidatePresent&&(inspection.CandidateCertificate==nil||!validSetupCertificateMetadata(*inspection.CandidateCertificate))) {
		writeSetupPKIError(w,http.StatusConflict,errors.New("remote pending operation does not match the durable workstation operation record"));return
	}
	if err:=a.reconcileLeafRenewalRecord(request.OperationID,inspection);err!=nil{
		writeSetupPKIError(w,http.StatusInsufficientStorage,fmt.Errorf("remote operation inspected but local recovery state could not be persisted: %w",err));return
	}
	writeSetupPKIJSON(w,http.StatusOK,inspection)
}

// mustHaveRenewalIdentity requires a valid renewal identity from the request.
func mustHaveRenewalIdentity(a *setupApp,operationID string) pki.Identity {
	if a==nil||a.renewalJournal==nil{return pki.Identity{}}
	record,ok:=a.renewalJournal.get(operationID);if !ok{return pki.Identity{}}
	return record.Identity
}

// reconcileLeafRenewalRecord reconciles the local renewal journal with the verified remote state.
func (a *setupApp) reconcileLeafRenewalRecord(operationID string, inspection setupRenewalInspection) error {
	return a.renewalJournal.update(operationID, func(record *setupPKIRenewalRecord) error {
		if !pkiIdentityEqualSetup(record.Identity, inspection.Identity) {
			return errors.New("pending operation identity changed")
		}
		if record.PreviousFingerprintSHA256 != "" &&
			record.PreviousFingerprintSHA256 != inspection.PreviousFingerprintSHA256 {
			return errors.New("pending operation previous certificate fingerprint changed")
		}
		if !validSetupFingerprint(inspection.PreviousFingerprintSHA256) {
			return errors.New("remote operation returned an invalid previous certificate fingerprint")
		}
		record.PreviousFingerprintSHA256 = inspection.PreviousFingerprintSHA256
		if inspection.PreviousCertificate != nil {
			if !validSetupCertificateMetadata(*inspection.PreviousCertificate) ||
				inspection.PreviousCertificate.FingerprintSHA256 != inspection.PreviousFingerprintSHA256 {
				return errors.New("remote retained previous certificate metadata does not match the recorded fingerprint")
			}
			record.PreviousCertificate = *inspection.PreviousCertificate
		} else if inspection.ActiveCertificate != nil && inspection.Activation == nil {
			if !validSetupCertificateMetadata(*inspection.ActiveCertificate) ||
				inspection.ActiveCertificate.FingerprintSHA256 != inspection.PreviousFingerprintSHA256 {
				return errors.New("remote active certificate metadata does not match the recorded previous fingerprint")
			}
			record.PreviousCertificate = *inspection.ActiveCertificate
		}
		if inspection.ActiveCertificate != nil {
			if !validSetupCertificateMetadata(*inspection.ActiveCertificate) {
				return errors.New("remote active certificate metadata is invalid")
			}
			expectedActive := inspection.PreviousFingerprintSHA256
			if inspection.State == "activated" {
				if inspection.CandidateCertificate == nil { return errors.New("activated inspection has no candidate metadata") }
				expectedActive = inspection.CandidateCertificate.FingerprintSHA256
			} else if inspection.State == "activation_pending" && inspection.Activation != nil {
				switch inspection.Activation.State {
				case "switched", "restart_authorized", "start_attempted":
					expectedActive = inspection.CandidateCertificate.FingerprintSHA256
				}
			}
			if inspection.ActiveCertificate.FingerprintSHA256 != expectedActive {
				return errors.New("remote live certificate fingerprint is inconsistent with the activation state")
			}
		}
		if record.PreviousCertificate.FingerprintSHA256 != "" &&
			record.PreviousCertificate.FingerprintSHA256 != inspection.PreviousFingerprintSHA256 {
			return errors.New("local previous certificate metadata does not match the pending operation")
		}
		now := time.Now().UTC()
		record.LastInspectedAt = &now
		record.Detail = inspection.Detail
		switch inspection.State {
		case "prepared":
			record.CandidateCertificate = nil
			if record.ApprovalIntentAt == nil {
				record.State = "prepared"
			} else {
				record.State = "needs_inspection"
				record.Detail = "The remote candidate is missing after a local approval intent; a fresh staging review is required."
			}
		case "staged":
			if inspection.CandidateCertificate == nil {
				return errors.New("remote staged state has no candidate metadata")
			}
			if record.CandidateCertificate != nil &&
				record.CandidateCertificate.FingerprintSHA256 != inspection.CandidateCertificate.FingerprintSHA256 {
				return errors.New("remote candidate fingerprint changed since the local review")
			}
			record.CandidateCertificate = inspection.CandidateCertificate
			if record.ApprovalIntentAt == nil {
				record.State = "staged"
			} else if record.ApprovedAt != nil {
				record.State = "needs_inspection"
				record.Detail = "The target approval receipt is missing even though this workstation recorded it previously."
			} else {
				record.State = "approval_pending"
				record.Detail = "Local approval intent exists but the target receipt is not yet confirmed."
			}
		case "approved":
			if inspection.CandidateCertificate == nil || inspection.Approval == nil {
				return errors.New("remote approved state has no candidate or approval receipt")
			}
			if record.ApprovalIntentAt == nil {
				record.State = "needs_inspection"
				record.Detail = "Target approval exists without a matching durable local approval intent; automatic continuation is blocked."
				return nil
			}
			if record.CandidateCertificate != nil &&
				record.CandidateCertificate.FingerprintSHA256 != inspection.CandidateCertificate.FingerprintSHA256 {
				return errors.New("target approval receipt is bound to a different candidate")
			}
			record.CandidateCertificate = inspection.CandidateCertificate
			approvedAt := inspection.Approval.ApprovedAt
			record.ApprovedAt = &approvedAt
			record.ApprovalDigestSHA256 = inspection.Approval.ApprovalDigestSHA256
			record.State = "approved"
		case "activated":
			if inspection.Activation == nil || inspection.Activation.State != "active" {
				return errors.New("remote activated state has no verified activation journal")
			}
			record.Activation = inspection.Activation
			record.State = "activated"
			record.Detail = inspection.Activation.Detail
		case "activation_pending":
			if inspection.Activation == nil {
				return errors.New("remote activation-pending state has no activation journal")
			}
			record.Activation = inspection.Activation
			record.State = "activation_pending"
			record.Detail = inspection.Activation.Detail
		case "activation_rolled_back":
			if inspection.Activation == nil || inspection.Activation.State != "rolled_back" {
				return errors.New("remote rollback state has no verified rollback journal")
			}
			record.Activation = inspection.Activation
			record.State = "activation_rolled_back"
			record.Detail = inspection.Activation.Detail
		case "activation_needs_inspection":
			if inspection.Activation == nil || inspection.Activation.State != "rollback_failed" {
				return errors.New("remote unresolved activation state has no failure journal")
			}
			record.Activation = inspection.Activation
			record.State = "activation_needs_inspection"
			record.Detail = inspection.Activation.Detail
		case "stale":
			record.State = "stale"
		default:
			record.State = "needs_inspection"
		}
		return nil
	})
}

// approveLeafRenewal approves the staged leaf certificate renewal.
func (a *setupApp) approveLeafRenewal(w http.ResponseWriter,r *http.Request) {
	var request struct {
		OperationID string `json:"operation_id"`
		CandidateFingerprint string `json:"candidate_fingerprint"`
		OperatorConfirmed bool `json:"operator_confirmed"`
	}
	if err:=decodeSetupPKIJSON(r.Body,&request);err!=nil{writeSetupPKIError(w,http.StatusBadRequest,err);return}
	if !request.OperatorConfirmed||!validSetupFingerprint(request.CandidateFingerprint){
		writeSetupPKIError(w,http.StatusBadRequest,errors.New("explicit operator confirmation and exact candidate SHA-256 fingerprint are required"));return
	}
	record,client,useSudo,err:=a.existingSetupRenewalTarget(request.OperationID,mustHaveRenewalIdentity(a,request.OperationID))
	if err!=nil{writeSetupPKIError(w,http.StatusConflict,err);return}
	if record.CandidateCertificate==nil||record.CandidateCertificate.FingerprintSHA256!=request.CandidateFingerprint||
		(record.State!="staged"&&record.State!="approval_pending"){
		writeSetupPKIError(w,http.StatusConflict,errors.New("candidate is not staged for this approval or its fingerprint changed; inspect again"));return
	}
	if record.ApprovalIntentAt==nil {
		now:=time.Now().UTC()
		if err:=a.renewalJournal.update(request.OperationID,func(current *setupPKIRenewalRecord)error{
			if current.State!="staged"||current.CandidateCertificate==nil||current.CandidateCertificate.FingerprintSHA256!=request.CandidateFingerprint{
				return errors.New("candidate changed before approval intent could be persisted")
			}
			current.State="approval_pending"
			current.ApprovalIntentAt=&now
			current.Detail="Operator explicitly confirmed this exact candidate; target receipt is not yet confirmed."
			return nil
		});err!=nil{writeSetupPKIError(w,http.StatusInsufficientStorage,fmt.Errorf("persist local approval intent before target receipt: %w",err));return}
	}
	payload,err:=json.Marshal(struct{
		OperationID string `json:"operation_id"`
		ExpectedPreviousFingerprint string `json:"expected_previous_fingerprint"`
		ExpectedCandidateFingerprint string `json:"expected_candidate_fingerprint"`
	}{request.OperationID,record.PreviousCertificate.FingerprintSHA256,request.CandidateFingerprint})
	if err!=nil{writeSetupPKIError(w,http.StatusInternalServerError,err);return}
	output,err:=runSetupPKIHelper(client,"approve-renewal",useSudo,payload,64<<10)
	if err!=nil{
		writeSetupPKIError(w,http.StatusBadGateway,fmt.Errorf("approval intent is durable locally but target receipt is unconfirmed; inspect before retrying: %w",err));return
	}
	var approval pki.PendingLeafApproval
	if err:=decodeSetupPKIJSON(strings.NewReader(string(output)),&approval);err!=nil||
		approval.OperationID!=request.OperationID||approval.PreviousFingerprintSHA256!=record.PreviousCertificate.FingerprintSHA256||
		approval.CandidateFingerprintSHA256!=request.CandidateFingerprint||!pkiIdentityEqualSetup(approval.Identity,record.Identity)||
		!validSetupFingerprint(approval.ApprovalDigestSHA256)||approval.ApprovedAt.IsZero(){
		writeSetupPKIError(w,http.StatusBadGateway,errors.New("target returned an incomplete or mismatched renewal approval receipt"));return
	}
	if err:=a.renewalJournal.update(request.OperationID,func(current *setupPKIRenewalRecord)error{
		if current.State!="approval_pending"||current.ApprovalIntentAt==nil||current.CandidateCertificate==nil||
			current.CandidateCertificate.FingerprintSHA256!=request.CandidateFingerprint{return errors.New("local approval intent or candidate changed before receipt persistence")}
		approvedAt:=approval.ApprovedAt
		current.ApprovedAt=&approvedAt
		current.ApprovalDigestSHA256=approval.ApprovalDigestSHA256
		current.State="approved"
		current.Detail="Target approval receipt verified. Candidate remains inactive."
		return nil
	});err!=nil{
		writeSetupPKIError(w,http.StatusInsufficientStorage,fmt.Errorf("target receipt exists but local journal could not record it; inspect before proceeding: %w",err));return
	}
	writeSetupPKIJSON(w,http.StatusOK,approval)
}

// activateLeafRenewal activates the approved leaf certificate renewal.
func (a *setupApp) activateLeafRenewal(w http.ResponseWriter, r *http.Request) {
	var request struct {
		OperationID       string `json:"operation_id"`
		CandidateFingerprint string `json:"candidate_fingerprint"`
		OperatorConfirmed bool   `json:"operator_confirmed"`
	}
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if !request.OperatorConfirmed || !validSetupFingerprint(request.CandidateFingerprint) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("explicit activation confirmation and the exact candidate SHA-256 fingerprint are required"))
		return
	}
	record, client, useSudo, err := a.existingSetupRenewalTarget(request.OperationID, mustHaveRenewalIdentity(a, request.OperationID))
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if record.State == "activated" && record.Activation != nil && record.Activation.State == "active" {
		writeSetupPKIJSON(w, http.StatusOK, *record.Activation)
		return
	}
	if record.State == "activation_rolled_back" && record.Activation != nil {
		writeSetupPKIJSON(w, http.StatusOK, *record.Activation)
		return
	}
	if record.State == "activation_needs_inspection" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the target reports an unresolved certificate rollback; automatic activation is blocked pending manual recovery"))
		return
	}
	if record.State != "approved" && record.State != "activation_pending" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("only an exactly approved certificate candidate can be activated; inspect and approve the operation first"))
		return
	}
	if record.Identity.Purpose != pki.PurposeBrowserHTTPS || record.Identity.Service != "master" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("only the Master browser HTTPS identity has an implemented service runtime and health check; internal service activation remains disabled"))
		return
	}
	if record.CandidateCertificate == nil ||
		record.CandidateCertificate.FingerprintSHA256 != request.CandidateFingerprint ||
		!validSetupFingerprint(record.PreviousFingerprintSHA256) ||
		!validSetupFingerprint(record.ApprovalDigestSHA256) ||
		record.ApprovedAt == nil || record.ApprovalIntentAt == nil {
		writeSetupPKIError(w, http.StatusConflict, errors.New("candidate fingerprint or durable local approval receipt does not match this activation request"))
		return
	}
	if record.State == "approved" {
		if err := a.renewalJournal.update(request.OperationID, func(current *setupPKIRenewalRecord) error {
			if current.State != "approved" || current.CandidateCertificate == nil ||
				current.CandidateCertificate.FingerprintSHA256 != request.CandidateFingerprint ||
				current.ApprovalDigestSHA256 != record.ApprovalDigestSHA256 {
				return errors.New("approved candidate changed before activation intent could be recorded")
			}
			current.State = "activation_pending"
			current.Detail = "Operator explicitly confirmed activation of this exact candidate; target activation result is not yet reconciled."
			return nil
		}); err != nil {
			writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("persist local activation intent before target mutation: %w", err))
			return
		}
	}
	payload, err := json.Marshal(struct {
		OperationID                     string `json:"operation_id"`
		ExpectedPreviousFingerprint     string `json:"expected_previous_fingerprint"`
		ExpectedCandidateFingerprint    string `json:"expected_candidate_fingerprint"`
		ExpectedApprovalDigestSHA256    string `json:"expected_approval_digest_sha256"`
	}{
		request.OperationID,
		record.PreviousFingerprintSHA256,
		request.CandidateFingerprint,
		record.ApprovalDigestSHA256,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "activate-renewal", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("activation intent is durable locally but the target result is unconfirmed; inspect before retrying: %w", err))
		return
	}
	var activation pki.PendingLeafActivation
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &activation); err != nil ||
		activation.Version != 1 || activation.OperationID != request.OperationID ||
		!pkiIdentityEqualSetup(activation.Identity, record.Identity) ||
		activation.PreviousFingerprintSHA256 != record.PreviousFingerprintSHA256 ||
		activation.CandidateFingerprintSHA256 != request.CandidateFingerprint ||
		activation.ApprovalDigestSHA256 != record.ApprovalDigestSHA256 ||
		activation.CreatedAt.IsZero() || activation.UpdatedAt.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("target returned an incomplete or mismatched certificate activation receipt"))
		return
	}
	localState := ""
	switch activation.State {
	case "active":
		localState = "activated"
	case "rolled_back":
		localState = "activation_rolled_back"
	case "prepared", "switched", "restart_authorized", "start_attempted", "rollback_restart_authorized":
		localState = "activation_pending"
	case "rollback_failed":
		localState = "activation_needs_inspection"
	default:
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("target returned an unsupported activation state"))
		return
	}
	if err := a.renewalJournal.update(request.OperationID, func(current *setupPKIRenewalRecord) error {
		if current.State != "activation_pending" || current.CandidateCertificate == nil ||
			current.CandidateCertificate.FingerprintSHA256 != request.CandidateFingerprint ||
			current.ApprovalDigestSHA256 != activation.ApprovalDigestSHA256 {
			return errors.New("local activation intent or approved candidate changed before target result persistence")
		}
		current.Activation = &activation
		current.State = localState
		current.Detail = activation.Detail
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusInsufficientStorage, fmt.Errorf("target activation receipt exists but local journal could not persist it; inspect before continuing: %w", err))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, activation)
}

// pkiIdentityEqualSetup checks whether two Setup PKI identities are equivalent.
func pkiIdentityEqualSetup(left,right pki.Identity)bool{
	if left.Purpose!=right.Purpose||left.Service!=right.Service||left.DeploymentID!=right.DeploymentID||left.NodeID!=right.NodeID||
		len(left.DNSNames)!=len(right.DNSNames)||len(left.IPAddresses)!=len(right.IPAddresses){return false}
	for i:=range left.DNSNames{if left.DNSNames[i]!=right.DNSNames[i]{return false}}
	for i:=range left.IPAddresses{if left.IPAddresses[i]!=right.IPAddresses[i]{return false}}
	return true
}
