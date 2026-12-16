package main

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type createOfflineRootRequest struct {
	Passphrase        string `json:"passphrase"`
	ConfirmPassphrase string `json:"confirm_passphrase"`
}

type offlineRootMaterialOutput struct {
	RootCertificatePEM string `json:"root_certificate_pem"`
	EncryptedRootKeyBase64 string `json:"encrypted_root_key_age_base64"`
}

type signIntermediateRequest struct {
	RootCertificatePEM string `json:"root_certificate_pem"`
	EncryptedRootKeyBase64 string `json:"encrypted_root_key_age_base64"`
	CSRPEM             string `json:"csr_pem"`
	Passphrase         string `json:"passphrase"`
}

type signIntermediateOutput struct {
	IntermediateCertificatePEM string `json:"intermediate_certificate_pem"`
	CAChainPEM                  string `json:"ca_chain_pem"`
}

type intermediateCSROutput struct {
	CSRPEM string `json:"csr_pem"`
}

type intermediateInstallOutput struct {
	Installed         bool                  `json:"installed"`
	InitialCRL        setupPKICRLMetadata  `json:"initial_crl"`
	InitialCRLCreated bool                  `json:"initial_crl_created"`
	InitialCRLSHA256  string                `json:"initial_crl_sha256"`
}

// createOfflineRoot creates the offline root CA material for the deployment.
func (a *setupApp) createOfflineRoot(w http.ResponseWriter, r *http.Request) {
	var request createOfflineRootRequest
	defer func() { request.Passphrase = ""; request.ConfirmPassphrase = "" }()
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if len(request.Passphrase) < 16 || len(request.Passphrase) > 4096 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("offline root passphrase must be between 16 and 4096 characters"))
		return
	}
	if request.Passphrase != request.ConfirmPassphrase {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("offline root passphrases do not match"))
		return
	}
	root, err := pki.GenerateRootCA(time.Now().UTC())
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	defer wipe(root.PrivateKeyPEM)
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, request.Passphrase)
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	defer wipe(encrypted)
	writeSetupPKIJSON(w, http.StatusOK, offlineRootMaterialOutput{
		RootCertificatePEM: string(root.CertificatePEM),
		EncryptedRootKeyBase64: base64.StdEncoding.EncodeToString(encrypted),
	})
}

// signOfflineIntermediate signs the intermediate CA request using the offline root.
func (a *setupApp) signOfflineIntermediate(w http.ResponseWriter, r *http.Request) {
	var request signIntermediateRequest
	defer func() { request.Passphrase = "" }()
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	rootCertificate := []byte(strings.TrimSpace(request.RootCertificatePEM))
	encryptedText := strings.TrimSpace(request.EncryptedRootKeyBase64)
	if len(encryptedText) > base64.StdEncoding.EncodedLen(pki.OfflineRootExportMaxBytes) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("encrypted offline root key is oversized"))
		return
	}
	encryptedRootKey, err := base64.StdEncoding.DecodeString(encryptedText)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("encrypted offline root key is not valid base64"))
		return
	}
	defer wipe(encryptedRootKey)
	csr := []byte(strings.TrimSpace(request.CSRPEM))
	if len(rootCertificate) == 0 || len(rootCertificate) > pki.MaxPEMBytes ||
		!bytes.Contains(rootCertificate, []byte("-----BEGIN CERTIFICATE-----")) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("offline root certificate is empty, malformed or oversized"))
		return
	}
	if len(encryptedRootKey) == 0 || len(encryptedRootKey) > pki.OfflineRootExportMaxBytes {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("encrypted offline root key is empty or oversized"))
		return
	}
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("online intermediate CSR is empty, malformed or oversized"))
		return
	}
	if len(request.Passphrase) < 1 || len(request.Passphrase) > 4096 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("offline root passphrase is empty or oversized"))
		return
	}

	rootKey, err := pki.DecryptOfflineRootKey(encryptedRootKey, request.Passphrase)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	defer wipe(rootKey)
	intermediate, err := pki.SignIntermediateCSR(rootCertificate, rootKey, csr, time.Now().UTC())
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, fmt.Errorf("sign online intermediate CSR: %w", err))
		return
	}
	chain := append(append([]byte(nil), intermediate...), bytes.TrimSpace(rootCertificate)...)
	chain = append(chain, byte(10))
	writeSetupPKIJSON(w, http.StatusOK, signIntermediateOutput{
		IntermediateCertificatePEM: string(intermediate),
		CAChainPEM:                  string(chain),
	})
}

// createIntermediatePKICSR creates a certificate request for the intermediate CA.
func (a *setupApp) createIntermediatePKICSR(w http.ResponseWriter, r *http.Request) {
	var empty struct{}
	if err := decodeSetupPKIJSON(r.Body, &empty); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	csr, err := runSetupPKIHelper(client, "init-intermediate", useSudo, []byte("{}"), pki.MaxCSRBytes)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) ||
		!bytes.Contains(csr, []byte("-----END CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned an invalid or oversized intermediate CSR"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, intermediateCSROutput{CSRPEM: string(csr)})
}

// installIntermediatePKI installs and verifies the intermediate CA on the target.
func (a *setupApp) installIntermediatePKI(w http.ResponseWriter, r *http.Request) {
	var request struct {
		CAChainPEM string `json:"ca_chain_pem"`
	}
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	chain, _, err := validateSetupPKIPublicMaterial(request.CAChainPEM, "")
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}

	// A new install has no Maintenance-issued audit capability yet: first-admin
	// creation is gated on NATS mTLS readiness, while NATS activation requires
	// the initial CRL. Record this one-time bootstrap inside the durable local
	// initial-install operation before the only remote mutation. Existing-
	// deployment refresh/revocation continues through the centrally audited
	// /api/pki/ensure-crl workflow and is never routed through this exception.
	a.mu.Lock()
	operationID := a.operationID
	journalAvailable := a.journal != nil
	var targetIdentity setupOperationTarget
	if a.target != nil && a.target.client == client {
		targetIdentity = setupOperationTarget{
			Host: a.target.state.Host, Port: a.target.state.Port,
			Username: a.target.state.Username, Fingerprint: a.target.state.Fingerprint,
		}
	}
	a.mu.Unlock()
	if operationID == "" || !journalAvailable {
		writeSetupPKIError(w, http.StatusConflict, errors.New("initial CRL bootstrap is available only during a journaled first installation; use the centrally audited Maintenance PKI workflow for an existing deployment"))
		return
	}
	startedAt := time.Now().UTC()
	if err := a.updateOperation(operationID, func(operation *setupOperation) error {
		if operation.Kind != "initial_install" || operation.Status != setupOperationInstalled {
			return errors.New("initial CRL bootstrap requires the verified, completed base-install operation")
		}
		if targetIdentity.Host == "" || operation.Target.Host != targetIdentity.Host ||
			operation.Target.Port != targetIdentity.Port || operation.Target.Username != targetIdentity.Username ||
			!strings.EqualFold(operation.Target.Fingerprint, targetIdentity.Fingerprint) {
			return errors.New("initial CRL bootstrap target does not match the original journaled SSH host, account and approved host-key fingerprint")
		}
		operation.Events = appendSetupOperationEvent(
			operation.Events,
			startedAt,
			"Setup started the one-time empty-CRL bootstrap as part of the verified SSH install-intermediate operation; existing CRL state will not be refreshed or replaced.",
		)
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("persist initial CRL bootstrap intent before remote mutation: %w", err))
		return
	}
	recordUncertain := func(reason string) error {
		return a.updateOperation(operationID, func(operation *setupOperation) error {
			return markInitialCRLBootstrapUncertain(operation, reason, time.Now().UTC())
		})
	}
	writeUncertain := func(message, reason string) {
		if journalErr := recordUncertain(reason); journalErr != nil {
			writeSetupPKIError(w, http.StatusServiceUnavailable, fmt.Errorf("%s; Setup could not persist the required inspection flag: %w", message, journalErr))
			return
		}
		writeSetupPKIError(w, http.StatusBadGateway, errors.New(message))
	}

	output, err := runSetupPKIHelper(client, "install-intermediate", useSudo, chain, 64<<10)
	if err != nil {
		writeUncertain("intermediate/initial-CRL helper outcome is uncertain; inspect the protected CA chain, CRL and Setup journal before retrying", "the verified SSH helper did not return a confirmed result; no automatic retry was issued.")
		return
	}
	var result intermediateInstallOutput
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil || !result.Installed {
		if err == nil {
			err = errors.New("remote PKI helper did not confirm intermediate installation")
		}
		writeUncertain(fmt.Sprintf("remote PKI helper returned an invalid intermediate/initial-CRL receipt: %v", err), "the helper response was malformed or incomplete; the target must be inspected before retrying.")
		return
	}
	if err := validateSetupInitialCRLReceipt(chain, result.InitialCRL, result.InitialCRLCreated, result.InitialCRLSHA256, time.Now().UTC()); err != nil {
		writeUncertain(fmt.Sprintf("remote PKI helper returned an invalid initial CRL receipt: %v", err), "the CRL receipt failed issuer, freshness, number, entry-count or digest validation.")
		return
	}
	inventory, err := a.fetchRemotePKIInventory(client, useSudo)
	if err != nil {
		writeUncertain("initial CRL was created but its protected inventory readback is unavailable; inspect the target before further operations", "the helper returned a receipt, but Setup could not independently read back the protected CRL inventory.")
		return
	}
	if err := validateSetupInitialCRLInventory(result.InitialCRL, result.InitialCRLSHA256, inventory, time.Now().UTC()); err != nil {
		writeUncertain(fmt.Sprintf("initial CRL protected inventory verification failed: %v", err), "the independent protected CRL inventory does not match the SSH helper receipt.")
		return
	}
	completedAt := time.Now().UTC()
	if err := a.updateOperation(operationID, func(operation *setupOperation) error {
		operation.RequiresInspection = false
		operation.LastError = ""
		operation.Events = appendSetupOperationEvent(
			operation.Events,
			completedAt,
			fmt.Sprintf(
				"Verified the initial CRL receipt over the pinned SSH connection (issuer=%q number=%s revoked=%d next_update=%s created=%t sha256=%s). Subsequent CRL refresh and revocation remain subject to central Maintenance audit.",
				result.InitialCRL.Issuer,
				result.InitialCRL.Number,
				result.InitialCRL.RevokedCount,
				result.InitialCRL.NextUpdate.UTC().Format(time.RFC3339),
				result.InitialCRLCreated,
				result.InitialCRLSHA256,
			),
		)
		return nil
	}); err != nil {
		writeSetupPKIError(w, http.StatusServiceUnavailable, errors.New("the initial CRL was installed and verified, but the durable Setup journal could not record its receipt; inspect the target before further PKI operations"))
		return
	}
	a.appendLog(fmt.Sprintf("Verified the target's initial CRL metadata and SHA-256 fingerprint (number %s, %d revoked entries).", result.InitialCRL.Number, result.InitialCRL.RevokedCount))
	writeSetupPKIJSON(w, http.StatusOK, result)
}

// markInitialCRLBootstrapUncertain moves the durable first-install operation
// into the same inspection state consumed by inspectInitialInstall. The caller
// must persist this mutation before returning an uncertain remote outcome.
func markInitialCRLBootstrapUncertain(operation *setupOperation, reason string, at time.Time) error {
	if operation == nil || operation.Kind != "initial_install" ||
		(operation.Status != setupOperationInstalled && operation.Status != setupOperationNeedsInspection) ||
		strings.TrimSpace(reason) == "" || at.IsZero() {
		return errors.New("a valid initial-install operation, uncertainty reason and timestamp are required")
	}
	operation.Events = appendSetupOperationEvent(
		operation.Events,
		at,
		"Initial CRL bootstrap outcome requires target inspection: "+reason,
	)
	operation.Status = setupOperationNeedsInspection
	operation.RequiresInspection = true
	operation.LastError = reason
	return nil
}

// validateSetupInitialCRLInventory independently binds the helper receipt to
// the CRL bytes read from the protected target inventory over the same pinned SSH
// connection. The digest is over the exact stored PEM file, not a re-encoding.
func validateSetupInitialCRLInventory(
	metadata setupPKICRLMetadata,
	fingerprint string,
	inventory setupPKIInventory,
	now time.Time,
) error {
	if now.IsZero() || inventory.GeneratedAt.IsZero() || inventory.GeneratedAt.After(now.Add(5*time.Minute)) {
		return errors.New("protected CRL inventory timestamp is missing or invalid")
	}
	if inventory.CRLStatus != "current" ||
		inventory.CRLIssuer != metadata.Issuer ||
		inventory.CRLNumber != metadata.Number ||
		!inventory.CRLNextUpdate.Equal(metadata.NextUpdate) ||
		inventory.CRLRevokedCount != metadata.RevokedCount {
		return errors.New("protected CRL inventory status or metadata differs from the helper receipt")
	}
	digest, digestErr := hex.DecodeString(fingerprint)
	if digestErr != nil || len(digest) != 32 ||
		!strings.EqualFold(inventory.CRLSHA256, fingerprint) {
		return errors.New("protected CRL inventory SHA-256 does not match the exact helper receipt")
	}
	if !metadata.NextUpdate.After(now) {
		return errors.New("protected CRL inventory is not current")
	}
	return nil
}

// validSetupPositiveCRLNumber accepts only canonical positive CRL numbers
// within the X.509 CRLNumber bound used by the PKI package.
func validSetupPositiveCRLNumber(value string) bool {
	number, ok := new(big.Int).SetString(value, 10)
	return ok && number.Sign() > 0 && len(number.Bytes()) <= 20 && number.Text(10) == value
}

// validateSetupInitialCRLReceipt binds the initial-CRL helper receipt to the
// exact offline-signed intermediate supplied by Setup and its current validity.
func validateSetupInitialCRLReceipt(
	caChain []byte,
	metadata setupPKICRLMetadata,
	created bool,
	fingerprint string,
	now time.Time,
) error {
	if now.IsZero() {
		return errors.New("initial CRL validation time is required")
	}
	block, rest := pem.Decode(caChain)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) == 0 {
		return errors.New("signed CA chain does not contain the issuing intermediate and root")
	}
	issuer, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse issuing intermediate: %w", err)
	}
	if !issuer.IsCA || !issuer.BasicConstraintsValid || issuer.KeyUsage&x509.KeyUsageCRLSign == 0 {
		return errors.New("installed intermediate is not a valid CRL-signing CA")
	}
	if metadata.Issuer == "" || metadata.Issuer != issuer.Subject.String() {
		return errors.New("initial CRL issuer does not match the supplied intermediate")
	}
	if !validSetupPositiveCRLNumber(metadata.Number) || metadata.RevokedCount < 0 || metadata.RevokedCount > pki.MaxCRLEntries {
		return errors.New("initial CRL number or revoked-entry count is invalid")
	}
	if metadata.ThisUpdate.IsZero() || metadata.NextUpdate.IsZero() ||
		metadata.ThisUpdate.After(now.Add(5*time.Minute)) ||
		!metadata.NextUpdate.After(now) ||
		!metadata.NextUpdate.After(metadata.ThisUpdate) ||
		metadata.NextUpdate.Sub(metadata.ThisUpdate) > pki.MaxCRLValidity {
		return errors.New("initial CRL validity window is not current or exceeds the permitted maximum")
	}
	digest, err := hex.DecodeString(fingerprint)
	if err != nil || len(digest) != 32 {
		return errors.New("initial CRL SHA-256 fingerprint is invalid")
	}
	if created && (metadata.Number != "1" || metadata.RevokedCount != 0) {
		return errors.New("a newly created initial CRL must be number 1 with no revoked entries")
	}
	return nil
}

