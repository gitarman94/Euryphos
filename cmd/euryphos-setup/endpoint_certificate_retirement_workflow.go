package main

import (
	"bytes"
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

type setupEndpointCertificateRetirementReviewRequest struct {
	DeviceID   string `json:"device_id"`
	RotationID string `json:"rotation_id"`
	ReasonCode int    `json:"reason_code"`
}

type setupEndpointCertificateRetirementApprovalRequest struct {
	OperationID    string `json:"operation_id"`
	ApprovalPhrase string `json:"approval_phrase"`
}

type setupEndpointCertificateRetirementOperationRequest struct {
	OperationID string `json:"operation_id"`
}

type setupEndpointCertificateRetirementDigestPayload struct {
	OperationID                 string               `json:"operation_id"`
	Target                      setupOperationTarget `json:"target"`
	DeviceID                    string               `json:"device_id"`
	RotationID                  string               `json:"rotation_id"`
	SerialNumber                string               `json:"serial_number"`
	FingerprintSHA256           string               `json:"fingerprint_sha256"`
	ReplacementFingerprint      string               `json:"replacement_fingerprint_sha256"`
	CertificateChainSHA256      string               `json:"certificate_chain_sha256"`
	FinalizedAt                 string               `json:"finalized_at"`
	RollbackDeadline            string               `json:"rollback_deadline"`
	ExpectedCRLNumber           string               `json:"expected_crl_number"`
	ExpectedRevokedCount        int                  `json:"expected_revoked_count"`
	ReasonCode                  int                  `json:"reason_code"`
	ExpiresAt                   time.Time            `json:"expires_at"`
}

type setupEndpointCertificateRetirementReview struct {
	OperationID            string               `json:"operation_id"`
	Target                 setupOperationTarget `json:"target"`
	DeviceID               string               `json:"device_id"`
	RotationID             string               `json:"rotation_id"`
	SerialNumber           string               `json:"serial_number"`
	FingerprintSHA256      string               `json:"fingerprint_sha256"`
	ReplacementFingerprint string               `json:"replacement_fingerprint_sha256"`
	ExpectedCRLNumber      string               `json:"expected_crl_number"`
	ExpectedRevokedCount   int                  `json:"expected_revoked_count"`
	ReasonCode             int                  `json:"reason_code"`
	ReviewDigestSHA256     string               `json:"review_digest_sha256"`
	ExpiresAt              time.Time            `json:"expires_at"`
	ApprovalPhrase         string               `json:"approval_phrase"`
	FinalizedAt            string               `json:"finalized_at"`
	Impact                 []string             `json:"impact"`
	Warning                string               `json:"warning"`
}

type setupEndpointCertificateRetirementOperationView struct {
	setupPKIRevocationRecord
	ApprovalPhrase string `json:"approval_phrase,omitempty"`
}

type endpointDeviceRevocationHelperRequest struct {
	DeviceID            string `json:"device_id"`
	RotationID          string `json:"rotation_id"`
	CertificateChainPEM string `json:"certificate_chain_pem"`
	SerialNumber        string `json:"serial_number"`
	FingerprintSHA256   string `json:"fingerprint_sha256"`
	ExpectedCRLNumber   string `json:"expected_crl_number"`
	ReasonCode          int    `json:"reason_code"`
}

type endpointDeviceRevocationHelperResult struct {
	Status             string    `json:"status"`
	DeviceID           string    `json:"device_id"`
	RotationID         string    `json:"rotation_id"`
	SerialNumber       string    `json:"serial_number"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	CRLNumber          string    `json:"crl_number"`
	RevokedCount       int       `json:"revoked_count"`
	NextUpdate         time.Time `json:"next_update"`
}

type setupEndpointDeviceRevocationInspection struct {
	Status       string    `json:"status"`
	SerialNumber string    `json:"serial_number"`
	CRLNumber    string    `json:"crl_number"`
	RevokedCount int       `json:"revoked_count"`
	NextUpdate   time.Time `json:"next_update"`
}

// endpointCertificateRetirementApprovalMaterial binds explicit approval to the
// pinned SSH host, finalized Server rotation, exact old certificate and CRL.
func endpointCertificateRetirementApprovalMaterial(
	payload setupEndpointCertificateRetirementDigestPayload,
) (digest, phrase, phraseHash string, err error) {
	if payload.OperationID == "" || payload.Target.Host == "" || payload.Target.Fingerprint == "" ||
		!validSetupUUID(payload.DeviceID) || !validSetupUUID(payload.RotationID) ||
		!validPositiveHexSerial(payload.SerialNumber) || !validSetupFingerprint(payload.FingerprintSHA256) ||
		!validSetupFingerprint(payload.ReplacementFingerprint) || !validSetupFingerprint(payload.CertificateChainSHA256) ||
		!validPositiveDecimal(payload.ExpectedCRLNumber) || payload.ExpectedRevokedCount < 0 ||
		payload.ReasonCode < 0 || payload.ReasonCode > 10 || payload.ReasonCode == 7 || payload.ReasonCode == 8 ||
		payload.ExpiresAt.IsZero() || strings.EqualFold(payload.FingerprintSHA256, payload.ReplacementFingerprint) {
		return "", "", "", errors.New("endpoint certificate retirement review binding is incomplete or invalid")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", "", "", err
	}
	sum := sha256.Sum256(encoded)
	digest = hex.EncodeToString(sum[:])
	phrase = "REVOKE EURYPHOS ENDPOINT CERTIFICATE " + strings.ToUpper(payload.SerialNumber) +
		" FOR DEVICE " + payload.DeviceID + " ROTATION " + payload.RotationID +
		" ON " + payload.Target.Host + " REVIEW " + payload.OperationID
	phraseSum := sha256.Sum256([]byte(phrase))
	phraseHash = hex.EncodeToString(phraseSum[:])
	return digest, phrase, phraseHash, nil
}

// endpointCertificateRetirementDigestPayload selects the immutable fields shown to the operator.
func endpointCertificateRetirementDigestPayload(record setupPKIRevocationRecord) setupEndpointCertificateRetirementDigestPayload {
	chainSum := sha256.Sum256([]byte(record.CertificateChainPEM))
	return setupEndpointCertificateRetirementDigestPayload{
		OperationID: record.OperationID, Target: record.Target, DeviceID: record.DeviceID, RotationID: record.RotationID,
		SerialNumber: strings.ToUpper(record.SerialNumber), FingerprintSHA256: strings.ToUpper(record.FingerprintSHA256),
		ReplacementFingerprint: strings.ToUpper(record.ReplacementFingerprint),
		CertificateChainSHA256: hex.EncodeToString(chainSum[:]), FinalizedAt: record.FinalizedAt, RollbackDeadline: record.RollbackDeadline,
		ExpectedCRLNumber: record.ExpectedCRLNumber, ExpectedRevokedCount: record.ExpectedRevokedCount,
		ReasonCode: record.ReasonCode, ExpiresAt: record.ExpiresAt,
	}
}

// endpointRetirementEvidenceMatchesRecord ensures Server evidence has not changed since review.
func endpointRetirementEvidenceMatchesRecord(evidence setupEndpointCertificateRetirementEvidence, record setupPKIRevocationRecord) bool {
	chainSum := sha256.Sum256([]byte(evidence.PreviousCertificatePEM))
	return evidence.DeviceID == record.DeviceID && evidence.RotationID == record.RotationID &&
		strings.EqualFold(evidence.PreviousSerialNumber, record.SerialNumber) &&
		strings.EqualFold(evidence.PreviousFingerprint, record.FingerprintSHA256) &&
		strings.EqualFold(evidence.ReplacementFingerprint, record.ReplacementFingerprint) &&
		evidence.FinalizedAt == record.FinalizedAt && evidence.RollbackDeadline == record.RollbackDeadline &&
		hex.EncodeToString(chainSum[:]) == hex.EncodeToString(sha256Bytes([]byte(record.CertificateChainPEM)))
}

// sha256Bytes returns a fresh SHA-256 digest slice for byte-for-byte evidence comparison.
func sha256Bytes(value []byte) []byte {
	sum := sha256.Sum256(value)
	return sum[:]
}

// decodeEndpointDeviceRevocationHelperResult strictly parses the privileged helper receipt.
func decodeEndpointDeviceRevocationHelperResult(output []byte) (endpointDeviceRevocationHelperResult, error) {
	var result endpointDeviceRevocationHelperResult
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, fmt.Errorf("decode endpoint revocation helper receipt: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, errors.New("endpoint revocation helper receipt contains trailing data")
	}
	if result.Status != "revoked" || !validSetupUUID(result.DeviceID) || !validSetupUUID(result.RotationID) ||
		!validPositiveHexSerial(result.SerialNumber) || !validSetupFingerprint(result.FingerprintSHA256) ||
		!validPositiveDecimal(result.CRLNumber) || result.RevokedCount < 1 || result.NextUpdate.IsZero() {
		return result, errors.New("endpoint revocation helper receipt is incomplete or invalid")
	}
	return result, nil
}

// inspectRemoteEndpointDeviceRevocation reads one serial's status from the protected signed CRL.
func inspectRemoteEndpointDeviceRevocation(client *ssh.Client, useSudo bool, serialNumber string) (setupEndpointDeviceRevocationInspection, error) {
	var inspection setupEndpointDeviceRevocationInspection
	if client == nil {
		return inspection, errors.New("verified SSH client is required")
	}
	payload, err := json.Marshal(map[string]string{"serial_number": serialNumber})
	if err != nil {
		return inspection, err
	}
	output, err := runSetupPKIHelper(client, "inspect-endpoint-device-revocation", useSudo, payload, 16<<10)
	if err != nil {
		return inspection, err
	}
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&inspection); err != nil || decoder.Decode(new(any)) != io.EOF {
		return inspection, errors.New("remote endpoint CRL inspection returned malformed data")
	}
	if (inspection.Status != "revoked" && inspection.Status != "not_revoked") ||
		!strings.EqualFold(inspection.SerialNumber, serialNumber) ||
		!validPositiveDecimal(inspection.CRLNumber) || inspection.RevokedCount < 0 ||
		inspection.NextUpdate.IsZero() {
		return inspection, errors.New("remote endpoint CRL inspection returned incomplete metadata")
	}
	return inspection, nil
}

// createEndpointCertificateRetirementReview creates a durable, time-limited
// review after retrieving finalized evidence and validating the current CRL.
func (a *setupApp) createEndpointCertificateRetirementReview(w http.ResponseWriter, r *http.Request) {
	var request setupEndpointCertificateRetirementReviewRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if !validSetupUUID(request.DeviceID) || !validSetupUUID(request.RotationID) ||
		request.ReasonCode < 0 || request.ReasonCode > 10 || request.ReasonCode == 7 || request.ReasonCode == 8 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("valid device/rotation IDs and revocation reason are required"))
		return
	}
	client, useSudo, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	evidence, err := a.fetchEndpointCertificateRetirementEvidence(request.DeviceID, request.RotationID)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if err := validateEndpointCertificateRetirementEvidence(evidence, request.DeviceID, request.RotationID, time.Now().UTC()); err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	inventory, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if inventory.CRLStatus != "current" || !validPositiveDecimal(inventory.CRLNumber) {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the target internal CRL must be current before retiring an endpoint certificate"))
		return
	}
	inspection, err := inspectRemoteEndpointDeviceRevocation(client, useSudo, evidence.PreviousSerialNumber)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if inspection.Status != "not_revoked" || inspection.CRLNumber != inventory.CRLNumber ||
		inspection.RevokedCount != inventory.CRLRevokedCount {
		writeSetupPKIError(w, http.StatusConflict, errors.New("previous endpoint certificate is already revoked or the CRL changed during review"))
		return
	}
	currentClient, _, currentState, err := a.setupPKITargetSnapshot()
	if err != nil || currentClient != client || !setupPKIRenewalTargetMatches(setupPKIRenewalTarget(state), currentState) {
		writeSetupPKIError(w, http.StatusConflict, errors.New("verified Setup target changed while retirement evidence was being collected"))
		return
	}
	now := time.Now().UTC()
	operationID, err := newSetupPKIAuditOperationID()
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	record := setupPKIRevocationRecord{
		OperationID: operationID, Target: setupPKIRenewalTarget(state), Slot: "endpoint-device",
		DeviceID: evidence.DeviceID, RotationID: evidence.RotationID,
		CertificateChainPEM: evidence.PreviousCertificatePEM,
		SerialNumber: strings.ToUpper(evidence.PreviousSerialNumber),
		FingerprintSHA256: strings.ToUpper(evidence.PreviousFingerprint),
		ReplacementFingerprint: strings.ToUpper(evidence.ReplacementFingerprint),
		FinalizedAt: evidence.FinalizedAt, RollbackDeadline: evidence.RollbackDeadline,
		ExpectedCRLNumber: inventory.CRLNumber,
		ExpectedRevokedCount: inventory.CRLRevokedCount, ReasonCode: request.ReasonCode,
		ExpiresAt: now.Add(15 * time.Minute), State: "approval_pending",
		CreatedAt: now, UpdatedAt: now,
		Detail: "Review is bound to finalized Server rotation evidence, the exact previous endpoint leaf, the verified SSH host and the current signed CRL. No remote mutation has occurred.",
	}
	digest, phrase, phraseHash, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	record.ReviewDigestSHA256 = digest
	record.ApprovalPhraseSHA256 = phraseHash
	if a.revocationJournal == nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("private workstation revocation journal is unavailable: "+a.revocationJournalError))
		return
	}
	if err := a.revocationJournal.upsert(record); err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, setupEndpointCertificateRetirementReview{
		OperationID: record.OperationID, Target: record.Target, DeviceID: record.DeviceID,
		RotationID: record.RotationID, SerialNumber: record.SerialNumber,
		FingerprintSHA256: record.FingerprintSHA256, ReplacementFingerprint: record.ReplacementFingerprint,
		ExpectedCRLNumber: record.ExpectedCRLNumber, ExpectedRevokedCount: record.ExpectedRevokedCount,
		ReasonCode: record.ReasonCode, ReviewDigestSHA256: record.ReviewDigestSHA256,
		ExpiresAt: record.ExpiresAt, ApprovalPhrase: phrase, FinalizedAt: record.FinalizedAt,
		Impact: []string{
			"The exact previous endpoint-device certificate serial will be permanently added to the signed internal CRL.",
			"The active replacement certificate and Agent private key are not changed by this operation.",
			"Publishing a CRL affects new TLS handshakes; already-established TLS/NATS sessions are not terminated.",
			"The CA private key remains inside the protected root-only PKI helper; Setup receives only public certificate evidence.",
		},
		Warning: "This revocation is irreversible. Confirm the device, rotation, previous fingerprint, replacement fingerprint and CRL number before approval.",
	})
}

// listEndpointCertificateRetirements returns only endpoint-device records from the private journal.
func (a *setupApp) listEndpointCertificateRetirements(w http.ResponseWriter, r *http.Request) {
	_ = r
	if a.revocationJournal == nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("private workstation revocation journal is unavailable: "+a.revocationJournalError))
		return
	}
	records := a.revocationJournal.list()
	views := make([]setupEndpointCertificateRetirementOperationView, 0)
	now := time.Now().UTC()
	for _, record := range records {
		if record.Slot != "endpoint-device" {
			continue
		}
		view := setupEndpointCertificateRetirementOperationView{setupPKIRevocationRecord: record}
		if record.State == "approval_pending" && record.ExpiresAt.After(now) {
			_, phrase, _, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
			if err == nil {
				view.ApprovalPhrase = phrase
			}
		}
		views = append(views, view)
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operations": views, "journal_available": true})
}

// getEndpointCertificateRetirementRecord resolves an operation without exposing generic revocation routes.
func getEndpointCertificateRetirementRecord(store *setupPKIRevocationJournalStore, operationID string) (setupPKIRevocationRecord, error) {
	if store == nil {
		return setupPKIRevocationRecord{}, errors.New("private workstation revocation journal is unavailable")
	}
	record, ok := store.get(operationID)
	if !ok || record.Slot != "endpoint-device" {
		return setupPKIRevocationRecord{}, errors.New("endpoint certificate retirement operation was not found")
	}
	return record, nil
}

// fetchAndValidateEndpointRetirementEvidence rechecks finalized Server evidence
// against the exact certificate material captured in the review.
func (a *setupApp) fetchAndValidateEndpointRetirementEvidence(record setupPKIRevocationRecord) error {
	evidence, err := a.fetchEndpointCertificateRetirementEvidence(record.DeviceID, record.RotationID)
	if err != nil {
		return err
	}
	if err := validateEndpointCertificateRetirementEvidence(evidence, record.DeviceID, record.RotationID, time.Now().UTC()); err != nil {
		return err
	}
	if !endpointRetirementEvidenceMatchesRecord(evidence, record) {
		return errors.New("finalized Server rotation evidence changed after the retirement review; create a new review")
	}
	return nil
}

// endpointRetirementPreflight revalidates the exact target and current CRL
// immediately before a privileged mutation.
func (a *setupApp) endpointRetirementPreflight(record setupPKIRevocationRecord) (*ssh.Client, bool, targetState, error) {
	client, useSudo, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		return nil, false, targetState{}, err
	}
	if !setupPKIRenewalTargetMatches(record.Target, state) {
		return nil, false, targetState{}, errors.New("verified SSH target changed since the retirement review")
	}
	if err := a.fetchAndValidateEndpointRetirementEvidence(record); err != nil {
		return nil, false, targetState{}, err
	}
	currentClient, _, currentState, targetErr := a.setupPKITargetSnapshot()
	if targetErr != nil || currentClient != client ||
		!setupPKIRenewalTargetMatches(record.Target, currentState) {
		return nil, false, targetState{}, errors.New("verified SSH target changed while finalized rotation evidence was being rechecked")
	}
	inventory, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		return nil, false, targetState{}, err
	}
	if inventory.CRLStatus != "current" || inventory.CRLNumber != record.ExpectedCRLNumber ||
		inventory.CRLRevokedCount != record.ExpectedRevokedCount {
		return nil, false, targetState{}, errors.New("target CRL changed or is no longer current; create a new retirement review")
	}
	inspection, err := inspectRemoteEndpointDeviceRevocation(client, useSudo, record.SerialNumber)
	if err != nil {
		return nil, false, targetState{}, err
	}
	if inspection.Status != "not_revoked" || inspection.CRLNumber != record.ExpectedCRLNumber ||
		inspection.RevokedCount != record.ExpectedRevokedCount {
		return nil, false, targetState{}, errors.New("previous endpoint certificate is already revoked or the signed CRL changed")
	}
	return client, useSudo, state, nil
}

// approveEndpointCertificateRetirement persists exact typed approval after a fresh remote preflight.
func (a *setupApp) approveEndpointCertificateRetirement(w http.ResponseWriter, r *http.Request) {
	var request setupEndpointCertificateRetirementApprovalRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	record, err := getEndpointCertificateRetirementRecord(a.revocationJournal, request.OperationID)
	if err != nil {
		writeSetupPKIError(w, http.StatusNotFound, err)
		return
	}
	now := time.Now().UTC()
	if record.State != "approval_pending" || !record.ExpiresAt.After(now) {
		writeSetupPKIError(w, http.StatusConflict, errors.New("endpoint retirement review is no longer pending or has expired"))
		return
	}
	digest, phrase, phraseHash, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	if len(request.ApprovalPhrase) > 512 || request.ApprovalPhrase != phrase ||
		phraseHash != record.ApprovalPhraseSHA256 || digest != record.ReviewDigestSHA256 {
		writeSetupPKIError(w, http.StatusForbidden, errors.New("typed approval phrase does not match this exact endpoint certificate retirement review"))
		return
	}
	if _, _, _, err := a.endpointRetirementPreflight(record); err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	approved := now
	if err := a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		if current.Slot != "endpoint-device" || current.State != "approval_pending" || !current.ExpiresAt.After(now) ||
			current.ReviewDigestSHA256 != record.ReviewDigestSHA256 {
			return errors.New("endpoint retirement review changed or expired before approval was recorded")
		}
		current.State = "approved"
		current.ApprovedAt = &approved
		current.Detail = "Exact typed approval recorded after rechecking finalized Server evidence, the verified SSH target and the current CRL. Remote revocation has not yet executed."
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operation_id": record.OperationID, "state": "approved", "approved_at": approved})
}

// decodeEndpointDeviceRevocationInspection strictly validates the helper's read-only CRL response.
func decodeEndpointDeviceRevocationInspection(output []byte) (setupEndpointDeviceRevocationInspection, error) {
	var inspection setupEndpointDeviceRevocationInspection
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&inspection); err != nil || decoder.Decode(new(any)) != io.EOF {
		return inspection, errors.New("remote endpoint CRL inspection returned malformed metadata")
	}
	if (inspection.Status != "revoked" && inspection.Status != "not_revoked") ||
		!validPositiveHexSerial(inspection.SerialNumber) || !validPositiveDecimal(inspection.CRLNumber) ||
		inspection.RevokedCount < 0 || inspection.NextUpdate.IsZero() {
		return inspection, errors.New("remote endpoint CRL inspection returned incomplete metadata")
	}
	return inspection, nil
}

// markEndpointCertificateRetirementUncertain records an unknown helper result without replaying it.
func (a *setupApp) markEndpointCertificateRetirementUncertain(record setupPKIRevocationRecord, detail string) {
	now := time.Now().UTC()
	_ = a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		current.State = "needs_inspection"
		current.CentralAuditResultAt = &now
		current.Detail = detail
		return nil
	})
	updated, ok := a.revocationJournal.get(record.OperationID)
	if !ok {
		return
	}
	event := setupPKIRevocationAuditEvent(updated, "result", "unknown", now)
	if _, err := a.submitMaintenancePKIAudit(event); err == nil {
		_ = a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
			current.CentralAuditPhase = "result"
			return nil
		})
	}
}

// executeEndpointCertificateRetirement invokes the root-only CRL helper after approval and audit.
func (a *setupApp) executeEndpointCertificateRetirement(w http.ResponseWriter, r *http.Request) {
	var request setupEndpointCertificateRetirementOperationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	record, err := getEndpointCertificateRetirementRecord(a.revocationJournal, request.OperationID)
	if err != nil || record.State != "approved" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("an explicitly approved endpoint certificate retirement operation is required"))
		return
	}
	now := time.Now().UTC()
	if !record.ExpiresAt.After(now) {
		writeSetupPKIError(w, http.StatusConflict, errors.New("approved endpoint retirement review expired; create a new review"))
		return
	}
	digest, _, phraseHash, bindingErr := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
	if bindingErr != nil || digest != record.ReviewDigestSHA256 || phraseHash != record.ApprovalPhraseSHA256 || record.ApprovedAt == nil {
		writeSetupPKIError(w, http.StatusConflict, errors.New("saved endpoint retirement approval no longer matches its recorded review binding"))
		return
	}
	client, useSudo, _, err := a.endpointRetirementPreflight(record)
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	startAudit := setupPKIRevocationAuditEvent(record, "started", "started", now)
	if _, err := a.submitMaintenancePKIAudit(startAudit); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("central Maintenance audit did not accept the start receipt; endpoint certificate revocation was not started"))
		return
	}
	if err := a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		if current.Slot != "endpoint-device" || current.State != "approved" || !current.ExpiresAt.After(now) {
			return errors.New("endpoint retirement approval changed or expired before execution")
		}
		current.State = "running"
		current.StartedAt = &now
		current.CentralAuditPhase = "started"
		current.Detail = "Central Maintenance accepted the operation start receipt. The privileged endpoint certificate CRL update is running; interruptions require inspection."
		return nil
	}); err != nil {
		failedAt := time.Now().UTC()
		_, _ = a.submitMaintenancePKIAudit(setupPKIRevocationAuditEvent(record, "result", "failed", failedAt))
		writeSetupPKIError(w, http.StatusConflict, errors.New("could not persist the approved endpoint retirement start state; no helper command was issued"))
		return
	}
	payload, err := json.Marshal(endpointDeviceRevocationHelperRequest{
		DeviceID: record.DeviceID, RotationID: record.RotationID,
		CertificateChainPEM: record.CertificateChainPEM, SerialNumber: record.SerialNumber,
		FingerprintSHA256: record.FingerprintSHA256, ExpectedCRLNumber: record.ExpectedCRLNumber,
		ReasonCode: record.ReasonCode,
	})
	if err != nil {
		a.markEndpointCertificateRetirementUncertain(record, "Could not encode the privileged request after the central start receipt. Inspect the target before any retry.")
		writeSetupPKIError(w, http.StatusInternalServerError, errors.New("could not encode endpoint retirement request; inspect the target before proceeding"))
		return
	}
	output, runErr := runSetupPKIHelper(client, "revoke-endpoint-device", useSudo, payload, 64<<10)
	if runErr != nil {
		a.markEndpointCertificateRetirementUncertain(record, "The remote helper outcome is uncertain. Inspect the signed CRL for the exact old endpoint serial; this operation will not be replayed automatically.")
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("endpoint certificate revocation outcome is uncertain; inspect the target CRL before taking further action"))
		return
	}
	result, err := decodeEndpointDeviceRevocationHelperResult(output)
	if err != nil || result.DeviceID != record.DeviceID || result.RotationID != record.RotationID ||
		!strings.EqualFold(result.SerialNumber, record.SerialNumber) ||
		!strings.EqualFold(result.FingerprintSHA256, record.FingerprintSHA256) ||
		!decimalGreaterThan(result.CRLNumber, record.ExpectedCRLNumber) ||
		result.RevokedCount != record.ExpectedRevokedCount+1 {
		a.markEndpointCertificateRetirementUncertain(record, "The privileged helper receipt did not match the reviewed device, rotation, old certificate and CRL progression. Inspect the target before any retry.")
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("endpoint revocation receipt could not be verified; inspect the target before proceeding"))
		return
	}
	inspectionOutput, err := json.Marshal(map[string]string{"serial_number": record.SerialNumber})
	if err != nil {
		a.markEndpointCertificateRetirementUncertain(record, "Could not encode the post-operation CRL inspection request. Inspect the target before any retry.")
		writeSetupPKIError(w, http.StatusInternalServerError, errors.New("could not prepare post-operation CRL inspection"))
		return
	}
	inspectionRaw, inspectErr := runSetupPKIHelper(client, "inspect-endpoint-device-revocation", useSudo, inspectionOutput, 16<<10)
	inspection, inspectDecodeErr := decodeEndpointDeviceRevocationInspection(inspectionRaw)
	if inspectErr != nil || inspectDecodeErr != nil || inspection.Status != "revoked" ||
		!strings.EqualFold(inspection.SerialNumber, record.SerialNumber) ||
		!decimalGreaterThan(inspection.CRLNumber, record.ExpectedCRLNumber) ||
		inspection.RevokedCount < record.ExpectedRevokedCount+1 ||
		!decimalAtLeast(inspection.CRLNumber, result.CRLNumber) || inspection.RevokedCount < result.RevokedCount {
		a.markEndpointCertificateRetirementUncertain(record, "Post-operation inspection did not confirm the exact previous endpoint serial in the current signed CRL. Inspect the target; do not replay automatically.")
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("endpoint revocation was issued but the post-operation CRL inspection did not confirm it; inspect the target"))
		return
	}
	completed := time.Now().UTC()
	if err := a.completeEndpointCertificateRetirement(record, inspection.CRLNumber, "result", completed); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{
		"operation_id": record.OperationID, "state": "completed",
		"serial_number": record.SerialNumber, "crl_number": inspection.CRLNumber,
		"revoked_count": inspection.RevokedCount, "central_audit": "recorded",
	})
}

// decimalAtLeast compares non-negative decimal CRL numbers without integer-width limits.
func decimalAtLeast(candidate, baseline string) bool {
	left, okLeft := new(big.Int).SetString(candidate, 10)
	right, okRight := new(big.Int).SetString(baseline, 10)
	return okLeft && okRight && left.Cmp(right) >= 0
}

// completeEndpointCertificateRetirement persists and centrally audits a verified CRL inclusion.
func (a *setupApp) completeEndpointCertificateRetirement(record setupPKIRevocationRecord, resultCRLNumber, auditPhase string, completed time.Time) error {
	if !validPositiveDecimal(resultCRLNumber) || !completed.After(record.CreatedAt) ||
		(auditPhase != "result" && auditPhase != "reconciled") {
		return errors.New("verified endpoint retirement completion metadata is invalid")
	}
	if err := a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		current.State = "completed"
		current.CompletedAt = &completed
		current.CentralAuditResultAt = &completed
		current.ResultCRLNumber = resultCRLNumber
		current.Detail = "The exact previous endpoint certificate serial was confirmed in the current signed CRL after finalized rotation evidence and explicit local approval."
		return nil
	}); err != nil {
		return err
	}
	updated, ok := a.revocationJournal.get(record.OperationID)
	if !ok {
		return errors.New("completed endpoint retirement record disappeared from the workstation journal")
	}
	event := setupPKIRevocationAuditEvent(updated, auditPhase, "success", completed)
	if _, err := a.submitMaintenancePKIAudit(event); err != nil {
		return errors.New("endpoint certificate revocation is verified, but the central Maintenance result receipt is pending; do not repeat the operation")
	}
	if err := a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		current.CentralAuditPhase = auditPhase
		return nil
	}); err != nil {
		return fmt.Errorf("central Maintenance accepted the result, but the local audit phase could not be persisted: %w", err)
	}
	return nil
}

// inspectEndpointCertificateRetirement reconciles interrupted execution from the signed CRL state.
func (a *setupApp) inspectEndpointCertificateRetirement(w http.ResponseWriter, r *http.Request) {
	var request setupEndpointCertificateRetirementOperationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	record, err := getEndpointCertificateRetirementRecord(a.revocationJournal, request.OperationID)
	if err != nil {
		writeSetupPKIError(w, http.StatusNotFound, err)
		return
	}
	if record.State == "cancelled" {
		writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operation": record})
		return
	}
	if record.State == "completed" {
		if record.CentralAuditPhase == "started" {
			when := record.CentralAuditResultAt
			if when == nil {
				when = record.CompletedAt
			}
			if when == nil {
				fallback := record.UpdatedAt
				when = &fallback
			}
			event := setupPKIRevocationAuditEvent(record, "result", "success", *when)
			if _, auditErr := a.submitMaintenancePKIAudit(event); auditErr != nil {
				writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("endpoint revocation is verified locally, but central Maintenance result acceptance remains pending"))
				return
			}
			_ = a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
				current.CentralAuditPhase = "result"
				return nil
			})
		}
		updated, _ := a.revocationJournal.get(record.OperationID)
		writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operation": updated, "central_audit": "recorded"})
		return
	}
	if record.State != "running" && record.State != "needs_inspection" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("only an interrupted or uncertain endpoint retirement can be inspected"))
		return
	}
	client, useSudo, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if !setupPKIRenewalTargetMatches(record.Target, state) {
		writeSetupPKIError(w, http.StatusConflict, errors.New("verified SSH target differs from the endpoint retirement review target"))
		return
	}
	inspection, err := inspectRemoteEndpointDeviceRevocation(client, useSudo, record.SerialNumber)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if inspection.Status == "revoked" && decimalGreaterThan(inspection.CRLNumber, record.ExpectedCRLNumber) &&
		inspection.RevokedCount >= record.ExpectedRevokedCount+1 {
		completed := time.Now().UTC()
		if err := a.completeEndpointCertificateRetirement(record, inspection.CRLNumber, "reconciled", completed); err != nil {
			writeSetupPKIError(w, http.StatusServiceUnavailable, err)
			return
		}
		updated, _ := a.revocationJournal.get(record.OperationID)
		writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operation": updated, "crl_status": "current", "central_audit": "recorded"})
		return
	}
	if record.State == "running" {
		_ = a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
			current.State = "needs_inspection"
			current.Detail = "Target inspection did not confirm that the previous endpoint serial is revoked. Do not replay automatically; create a new reviewed operation only after resolving the current state."
			return nil
		})
		record, _ = a.revocationJournal.get(record.OperationID)
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{
		"operation": record, "crl_status": "current", "crl_number": inspection.CRLNumber,
		"serial_status": inspection.Status, "revoked_count": inspection.RevokedCount,
	})
}

// cancelEndpointCertificateRetirement cancels only an unapproved review.
func (a *setupApp) cancelEndpointCertificateRetirement(w http.ResponseWriter, r *http.Request) {
	var request setupEndpointCertificateRetirementOperationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	record, err := getEndpointCertificateRetirementRecord(a.revocationJournal, request.OperationID)
	if err != nil {
		writeSetupPKIError(w, http.StatusNotFound, err)
		return
	}
	if err := a.revocationJournal.update(record.OperationID, func(current *setupPKIRevocationRecord) error {
		if current.Slot != "endpoint-device" || current.State != "approval_pending" {
			return errors.New("only a pending endpoint retirement review can be cancelled")
		}
		current.State = "cancelled"
		current.Detail = "The operator cancelled this endpoint retirement review before approval; no remote mutation occurred."
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{"operation_id": record.OperationID, "state": "cancelled"})
}
