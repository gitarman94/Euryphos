package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gitarman94/euryphos/internal/pki"
)

type setupRenewalCSRResponse struct {
	OperationID         string                  `json:"operation_id"`
	CSRPEM              string                  `json:"csr_pem"`
	PreviousCertificate pki.CertificateMetadata `json:"previous_certificate"`
}

type setupLeafRenewalRequest struct {
	Identity            pki.Identity `json:"identity"`
	OperationID         string       `json:"operation_id"`
	CertificateChainPEM string       `json:"certificate_chain_pem,omitempty"`
	TrustBundlePEM      string       `json:"trust_bundle_pem,omitempty"`
}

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

func validateMasterIdentityForSetup(identity pki.Identity) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	if identity.Service != "master" {
		return errors.New("browser renewal identity must belong to the Master")
	}
	return nil
}

func newSetupPKIOperationID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate renewal operation ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func (a *setupApp) createLeafRenewalCSR(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Identity pki.Identity `json:"identity"`
	}
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if err := setupRenewalIdentity(request.Identity); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	operationID, err := newSetupPKIOperationID()
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	payload, err := json.Marshal(struct {
		Identity    pki.Identity `json:"identity"`
		OperationID string       `json:"operation_id"`
	}{Identity: request.Identity, OperationID: operationID})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "create-renewal-csr", useSudo, payload, 2*pki.MaxCSRBytes)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result setupRenewalCSRResponse
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid renewal CSR data: %w", err))
		return
	}
	if result.OperationID != operationID ||
		len(result.CSRPEM) == 0 || len(result.CSRPEM) > pki.MaxCSRBytes ||
		!strings.Contains(result.CSRPEM, "-----BEGIN CERTIFICATE REQUEST-----") ||
		!strings.Contains(result.CSRPEM, "-----END CERTIFICATE REQUEST-----") ||
		len(result.PreviousCertificate.FingerprintSHA256) != 64 ||
		result.PreviousCertificate.SerialNumber == "" || result.PreviousCertificate.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned incomplete or mismatched renewal material"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) issueLeafRenewalCertificate(w http.ResponseWriter, r *http.Request) {
	var request setupLeafRenewalRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if err := setupRenewalIdentity(request.Identity); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if !setupPlanIDPattern.MatchString(request.OperationID) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("a valid renewal operation ID is required"))
		return
	}
	if request.CertificateChainPEM != "" || request.TrustBundlePEM != "" {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("internal-CA renewal accepts only an operation ID and typed identity"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(struct {
		Identity    pki.Identity `json:"identity"`
		OperationID string       `json:"operation_id"`
	}{Identity: request.Identity, OperationID: request.OperationID})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "issue-renewal-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid renewal metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned incomplete renewal metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}

func (a *setupApp) stageLeafRenewalCertificate(w http.ResponseWriter, r *http.Request) {
	var request setupLeafRenewalRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if err := setupRenewalIdentity(request.Identity); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if !setupPlanIDPattern.MatchString(request.OperationID) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("a valid renewal operation ID is required"))
		return
	}
	chain, trust, err := validateSetupPKIPublicMaterial(request.CertificateChainPEM, request.TrustBundlePEM)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if len(trust) != 0 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("renewal staging cannot change the installed trust bundle"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(struct {
		Identity            pki.Identity `json:"identity"`
		OperationID         string       `json:"operation_id"`
		CertificateChainPEM []byte       `json:"certificate_chain_pem"`
	}{Identity: request.Identity, OperationID: request.OperationID, CertificateChainPEM: chain})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "stage-renewal-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid staged certificate metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned incomplete staged certificate metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}
