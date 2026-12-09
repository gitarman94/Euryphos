package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// listRetiredDeviceCertificates lists public certificate chains that the
// paired Master confirms were retired by a finalized endpoint rotation.
func (a *setupApp) listRetiredDeviceCertificates(w http.ResponseWriter, r *http.Request) {
	client, _, state, err := a.setupPKITargetSnapshot()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	pageNumber := 1
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 || parsed > 1000000 {
			writeSetupPKIError(w, http.StatusBadRequest, errors.New("retired certificate page must be between 1 and 1000000"))
			return
		}
		pageNumber = parsed
	}
	page, err := a.fetchPairedRetiredDeviceCertificates(client, state, pageNumber, 25, "")
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, page)
}

// createRetiredDevicePKIRevocationReview creates a typed-approval review from
// authoritative Master inventory; certificate bytes are never accepted from
// the browser.
func (a *setupApp) createRetiredDevicePKIRevocationReview(w http.ResponseWriter, r *http.Request, request setupPKIRevocationReviewRequest) {
	if !setupMaintenanceUUIDPattern.MatchString(request.DeviceID) ||
		!setupMaintenanceUUIDPattern.MatchString(request.RotationID) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("select a retired endpoint identity from the verified Master inventory"))
		return
	}
	if request.SerialNumber != "" || request.FingerprintSHA256 != "" {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("retired endpoint certificate serial and fingerprint must come from Master inventory"))
		return
	}
	if request.ReasonCode < 0 || request.ReasonCode > 10 || request.ReasonCode == 7 || request.ReasonCode == 8 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("select a valid certificate revocation reason"))
		return
	}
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
	if inventory.CRLStatus != "current" || inventory.CRLNumber == "" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the target internal CRL must be current before a revocation review can be created"))
		return
	}
	page, err := a.fetchPairedRetiredDeviceCertificates(client, state, 1, 100, request.RotationID)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if page.Count != 1 || len(page.Items) != 1 {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the requested certificate is not present as one exact finalized retired endpoint identity"))
		return
	}
	item := page.Items[0]
	if item.DeviceID != request.DeviceID || item.RotationID != request.RotationID ||
		item.RetirementState != "retired_previous_identity" || item.PrivateKeyIncluded ||
		item.RevocationStatus != "not_revoked" {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the requested endpoint certificate is not confirmed as a current, non-revoked retired identity"))
		return
	}
	serial, ok := new(big.Int).SetString(strings.TrimSpace(item.SerialNumber), 16)
	fingerprint := strings.ToUpper(strings.TrimSpace(item.FingerprintSHA256))
	if !ok || serial.Sign() <= 0 || len(serial.Bytes()) > 20 || !validSetupFingerprint(fingerprint) ||
		len(item.CertificateChainPEM) == 0 || len(item.CertificateChainPEM) > 32<<10 {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("Master returned invalid retired endpoint certificate metadata"))
		return
	}
	chainDigest := sha256.Sum256([]byte(item.CertificateChainPEM))
	chainFingerprint := hex.EncodeToString(chainDigest[:])
	now := time.Now().UTC()
	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	operationID := hex.EncodeToString(idBytes)
	target := setupPKIRenewalTarget(state)
	expires := now.Add(15 * time.Minute)
	payload := setupPKIRevocationDigestPayload{
		OperationID: operationID, Target: target, Slot: "endpoint-device",
		DeviceID: item.DeviceID, RotationID: item.RotationID, CertificateChainSHA256: chainFingerprint,
		SerialNumber: strings.ToUpper(serial.Text(16)), FingerprintSHA256: fingerprint,
		ExpectedCRLNumber: inventory.CRLNumber, ReasonCode: request.ReasonCode, ExpiresAt: expires,
	}
	digest, phrase, phraseHash, err := setupPKIRevocationApprovalMaterial(payload)
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	record := setupPKIRevocationRecord{
		OperationID: operationID, Target: target, Slot: payload.Slot, DeviceID: item.DeviceID,
		RotationID: item.RotationID, CertificateChainSHA256: chainFingerprint,
		SerialNumber: payload.SerialNumber, FingerprintSHA256: fingerprint,
		ExpectedCRLNumber: inventory.CRLNumber, ReasonCode: request.ReasonCode,
		ReviewDigestSHA256: digest, ApprovalPhraseSHA256: phraseHash,
		ExpiresAt: expires, State: "approval_pending", CreatedAt: now, UpdatedAt: now,
		Detail: "Review is bound to the verified SSH target, device UUID, finalized rotation UUID, exact retired certificate chain, serial/fingerprint and current CRL number. No remote mutation has occurred.",
	}
	if a.revocationJournal == nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("private workstation revocation journal is unavailable: "+a.revocationJournalError))
		return
	}
	if err := a.revocationJournal.upsert(record); err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, setupPKIRevocationReview{
		OperationID: operationID, Target: target, Slot: payload.Slot,
		DeviceID: item.DeviceID, RotationID: item.RotationID, CertificateChainSHA256: chainFingerprint,
		SerialNumber: payload.SerialNumber, FingerprintSHA256: fingerprint,
		ExpectedCRLNumber: inventory.CRLNumber, ReasonCode: request.ReasonCode,
		ReviewDigestSHA256: digest, ExpiresAt: expires, ApprovalPhrase: phrase,
		Impact: []string{
			"The exact retired endpoint certificate serial will be permanently added to the internal CA revocation list.",
			"The root-only PKI helper independently checks the Master SQLite rotation record and refuses a current device identity.",
			"Existing TLS sessions are not terminated by CRL publication; no certificate is automatically replaced and no service is restarted.",
		},
		Warning: "Certificate revocation is irreversible. Confirm the device, finalized rotation, certificate fingerprint and CRL number before approval.",
	})
}


// validatePKIRevocationTarget validates a reviewed identity against the
// current CRL and authoritative fixed-slot or retired-device inventory.
func (a *setupApp) validatePKIRevocationTarget(client *ssh.Client, useSudo bool, state targetState, record setupPKIRevocationRecord, inventory setupPKIInventory) error {
	if inventory.CRLStatus != "current" || inventory.CRLNumber != record.ExpectedCRLNumber {
		return errors.New("target CRL changed or is no longer current; create a new revocation review")
	}
	if record.Slot != "endpoint-device" {
		return validatePKIRevocationReviewAgainstInventory(record, inventory)
	}
	page, err := a.fetchPairedRetiredDeviceCertificates(client, state, 1, 100, record.RotationID)
	if err != nil {
		return err
	}
	if page.Count != 1 || len(page.Items) != 1 {
		return errors.New("the reviewed retired endpoint identity is no longer present in Master inventory")
	}
	item := page.Items[0]
	digest := sha256.Sum256([]byte(item.CertificateChainPEM))
	chainFingerprint := hex.EncodeToString(digest[:])
	if item.DeviceID != record.DeviceID || item.RotationID != record.RotationID ||
		chainFingerprint != record.CertificateChainSHA256 ||
		!strings.EqualFold(item.SerialNumber, record.SerialNumber) ||
		!strings.EqualFold(item.FingerprintSHA256, record.FingerprintSHA256) ||
		item.RevocationStatus != "not_revoked" || item.RetirementState != "retired_previous_identity" ||
		item.PrivateKeyIncluded {
		return errors.New("the reviewed retired endpoint identity changed or is no longer eligible for revocation")
	}
	return nil
}

// retiredDeviceRevocationConfirmed verifies a completed helper result against
// the current signed CRL and current retired certificate inventory.
func (a *setupApp) retiredDeviceRevocationConfirmed(client *ssh.Client, state targetState, record setupPKIRevocationRecord, crlNumber string) error {
	page, err := a.fetchPairedRetiredDeviceCertificates(client, state, 1, 100, record.RotationID)
	if err != nil {
		return err
	}
	if page.Count != 1 || len(page.Items) != 1 {
		return errors.New("retired endpoint certificate disappeared from Master inventory")
	}
	item := page.Items[0]
	digest := sha256.Sum256([]byte(item.CertificateChainPEM))
	if item.DeviceID != record.DeviceID || item.RotationID != record.RotationID ||
		hex.EncodeToString(digest[:]) != record.CertificateChainSHA256 ||
		!strings.EqualFold(item.SerialNumber, record.SerialNumber) ||
		!strings.EqualFold(item.FingerprintSHA256, record.FingerprintSHA256) ||
		item.RevocationStatus != "revoked" {
		return errors.New("Master inventory does not confirm the exact retired endpoint certificate as revoked")
	}
	_ = crlNumber // The caller validates the newer current CRL number from the protected inventory.
	return nil
}
