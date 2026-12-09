package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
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
	Installed bool `json:"installed"`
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
	output, err := runSetupPKIHelper(client, "install-intermediate", useSudo, chain, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result intermediateInstallOutput
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil || !result.Installed {
		if err == nil {
			err = errors.New("remote PKI helper did not confirm intermediate installation")
		}
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

