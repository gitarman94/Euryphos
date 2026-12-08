package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/crypto/ssh"
)

const (
	setupPKIRequestMaxBytes = 3 << 20
	setupPKICommandPath     = "/opt/euryphos/current/euryphos-pki"
	setupPKIErrorMaxBytes   = 64 << 10
)

type setupPKICSRRequest struct {
	DNSNames    []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
}

type setupPKIServiceIdentityRequest struct {
	Service             string     `json:"service"`
	Purpose             pki.Purpose `json:"purpose"`
	DeploymentID        string     `json:"deployment_id"`
	NodeID              string     `json:"node_id"`
	DNSNames            []string   `json:"dns_names,omitempty"`
	IPAddresses         []string   `json:"ip_addresses,omitempty"`
	CSRPEM              string     `json:"csr_pem,omitempty"`
	CertificateChainPEM string     `json:"certificate_chain_pem,omitempty"`
	TrustBundlePEM      string     `json:"trust_bundle_pem,omitempty"`
}

type setupPKIImportRequest struct {
	DNSNames            []string `json:"dns_names,omitempty"`
	IPAddresses         []string `json:"ip_addresses,omitempty"`
	CertificateChainPEM string   `json:"certificate_chain_pem"`
	TrustBundlePEM      string   `json:"trust_bundle_pem,omitempty"`
}

type setupPKIRemoteRequest struct {
	Identity            pki.Identity `json:"identity"`
	CSRPEM              []byte       `json:"csr_pem,omitempty"`
	CertificateChainPEM []byte       `json:"certificate_chain_pem,omitempty"`
	TrustBundlePEM      []byte       `json:"trust_bundle_pem,omitempty"`
}

type setupPKIOutput struct {
	CSRPEM string `json:"csr_pem"`
}

type boundedSetupPKIBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (b *boundedSetupPKIBuffer) Write(value []byte) (int, error) {
	if b.limit < 0 || len(value) > b.limit-b.buffer.Len() {
		return 0, errors.New("remote PKI helper output exceeded the size limit")
	}
	return b.buffer.Write(value)
}

func decodeSetupPKIJSON(reader io.Reader, target any) error {
	payload, err := io.ReadAll(io.LimitReader(reader, setupPKIRequestMaxBytes+1))
	if err != nil {
		return fmt.Errorf("read PKI request: %w", err)
	}
	defer wipe(payload)
	if len(payload) == 0 || len(payload) > setupPKIRequestMaxBytes {
		return errors.New("PKI request is empty or exceeds the size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode PKI request: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("PKI request contains trailing JSON data")
	}
	return nil
}

func setupMasterBrowserIdentity(dnsNames, ipAddresses []string) (pki.Identity, error) {
	identity := pki.Identity{
		Purpose:     pki.PurposeBrowserHTTPS,
		Service:     "master",
		DNSNames:    cleanSetupPKIStrings(dnsNames),
		IPAddresses: cleanSetupPKIStrings(ipAddresses),
	}
	if err := identity.Validate(); err != nil {
		return pki.Identity{}, err
	}
	return identity, nil
}

func cleanSetupPKIStrings(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			cleaned = append(cleaned, value)
		}
	}
	return cleaned
}

func validateSetupPKIPublicMaterial(chainText, trustText string) ([]byte, []byte, error) {
	chain := []byte(strings.TrimSpace(chainText))
	trust := []byte(strings.TrimSpace(trustText))
	if len(chain) == 0 || len(chain) > pki.MaxPEMBytes {
		return nil, nil, errors.New("certificate chain is empty or exceeds the 1 MiB limit")
	}
	if !bytes.Contains(chain, []byte("-----BEGIN CERTIFICATE-----")) {
		return nil, nil, errors.New("certificate chain must contain PEM-encoded certificates")
	}
	if len(trust) > pki.MaxPEMBytes {
		return nil, nil, errors.New("trust bundle exceeds the 1 MiB limit")
	}
	if len(trust) > 0 && !bytes.Contains(trust, []byte("-----BEGIN CERTIFICATE-----")) {
		return nil, nil, errors.New("trust bundle must contain PEM-encoded certificates")
	}
	for _, material := range [][]byte{chain, trust} {
		if bytes.Contains(material, []byte("PRIVATE KEY")) {
			return nil, nil, errors.New("private-key material is not accepted by the certificate import workflow")
		}
	}
	return chain, trust, nil
}

func setupPKIHelperCommand(operation string, useSudo bool) (string, error) {
	switch operation {
	case "create-master-csr", "install-master-certificate", "issue-master-certificate", "init-intermediate", "install-intermediate",
		"create-service-csr", "issue-service-certificate", "install-service-certificate", "configure-nats", "activate-nats", "recover-nats-activation", "activate-master-nats", "inspect-master-nats", "recover-master-nats", "activate-agent-mtls", "recover-agent-mtls-activation", "ensure-crl", "inspect-crl", "revoke-certificates", "inspect-pki-inventory", "revoke-identity",
		"create-renewal-csr", "issue-renewal-certificate", "stage-renewal-certificate", "inspect-renewal", "approve-renewal", "activate-renewal":
	default:
		return "", fmt.Errorf("unsupported Setup PKI helper operation %q", operation)
	}
	command := setupPKICommandPath + " " + operation
	if useSudo {
		command = "sudo -n " + command
	}
	return command, nil
}

func runSetupPKIHelper(client *ssh.Client, operation string, useSudo bool, input []byte, outputLimit int) ([]byte, error) {
	if client == nil {
		return nil, errors.New("no verified SSH connection is available")
	}
	if len(input) == 0 || len(input) > setupPKIRequestMaxBytes {
		return nil, errors.New("remote PKI request is empty or exceeds the size limit")
	}
	command, err := setupPKIHelperCommand(operation, useSudo)
	if err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("open verified SSH session for PKI operation: %w", err)
	}
	defer session.Close()

	var stdout, stderr boundedSetupPKIBuffer
	stdout.limit = outputLimit
	stderr.limit = setupPKIErrorMaxBytes
	session.Stdin = bytes.NewReader(input)
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Run(command); err != nil {
		detail := strings.TrimSpace(stderr.buffer.String())
		if detail != "" {
			return nil, fmt.Errorf("remote PKI helper failed: %s", detail)
		}
		return nil, fmt.Errorf("remote PKI helper failed: %w", err)
	}
	return append([]byte(nil), stdout.buffer.Bytes()...), nil
}

func (a *setupApp) setupPKITarget() (*ssh.Client, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.installing {
		return nil, false, errors.New("PKI operations are unavailable while an installation is running")
	}
	if a.target == nil || a.target.client == nil || !a.target.state.Connected {
		return nil, false, errors.New("connect to the target and verify its SSH host key first")
	}
	if !a.target.state.ExistingInstallation {
		return nil, false, errors.New("PKI setup is available only for an existing Euryphos deployment")
	}
	if !a.target.state.CanRoot {
		return nil, false, errors.New("the verified SSH account must have root access")
	}
	return a.target.client, a.target.useSudo, nil
}

func (a *setupApp) createMasterPKICSR(w http.ResponseWriter, r *http.Request) {
	var request setupPKICSRRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupMasterBrowserIdentity(request.DNSNames, request.IPAddresses)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{Identity: identity})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	csr, err := runSetupPKIHelper(client, "create-master-csr", useSudo, payload, pki.MaxCSRBytes)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) ||
		!bytes.Contains(csr, []byte("-----END CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned an invalid or oversized CSR"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, setupPKIOutput{CSRPEM: string(csr)})
}

type setupPKIIssueMasterRequest struct {
	DNSNames    []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	CSRPEM      string   `json:"csr_pem"`
}

func (a *setupApp) issueMasterPKICertificate(w http.ResponseWriter, r *http.Request) {
	var request setupPKIIssueMasterRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupMasterBrowserIdentity(request.DNSNames, request.IPAddresses)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	csr := []byte(strings.TrimSpace(request.CSRPEM))
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) ||
		!bytes.Contains(csr, []byte("-----END CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("Master CSR is empty, malformed or oversized"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	// helperRequest uses csr_pem for the requested CSR; keep its wire shape
	// explicit instead of allowing the browser to supply paths or commands.
	payload, err := json.Marshal(struct {
		Identity pki.Identity `json:"identity"`
		CSRPEM   []byte       `json:"csr_pem"`
	}{Identity: identity, CSRPEM: csr})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "issue-master-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote PKI helper returned invalid certificate metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned incomplete certificate metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}

func (a *setupApp) importMasterPKICertificate(w http.ResponseWriter, r *http.Request) {
	var request setupPKIImportRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupMasterBrowserIdentity(request.DNSNames, request.IPAddresses)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	chain, trust, err := validateSetupPKIPublicMaterial(request.CertificateChainPEM, request.TrustBundlePEM)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{
		Identity: identity, CertificateChainPEM: chain, TrustBundlePEM: trust,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "install-master-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote PKI helper returned invalid certificate metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned incomplete certificate metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}


func setupInternalServiceIdentity(request setupPKIServiceIdentityRequest) (pki.Identity, error) {
	identity := pki.Identity{
		Purpose: request.Purpose, Service: strings.TrimSpace(request.Service),
		DeploymentID: strings.TrimSpace(request.DeploymentID), NodeID: strings.TrimSpace(request.NodeID),
		DNSNames: cleanSetupPKIStrings(request.DNSNames), IPAddresses: cleanSetupPKIStrings(request.IPAddresses),
	}
	if identity.Purpose != pki.PurposeInternalServiceServer && identity.Purpose != pki.PurposeInternalServiceClient {
		return pki.Identity{}, errors.New("Setup service workflow accepts only internal service server or client identities")
	}
	if err := identity.Validate(); err != nil {
		return pki.Identity{}, err
	}
	return identity, nil
}

func (a *setupApp) createInternalServicePKICSR(w http.ResponseWriter, r *http.Request) {
	var request setupPKIServiceIdentityRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{Identity: identity})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	csr, err := runSetupPKIHelper(client, "create-service-csr", useSudo, payload, pki.MaxCSRBytes)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) ||
		!bytes.Contains(csr, []byte("-----END CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned an invalid or oversized internal service CSR"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, setupPKIOutput{CSRPEM: string(csr)})
}

func (a *setupApp) issueInternalServicePKICertificate(w http.ResponseWriter, r *http.Request) {
	var request setupPKIServiceIdentityRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	csr := []byte(strings.TrimSpace(request.CSRPEM))
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes ||
		!bytes.Contains(csr, []byte("-----BEGIN CERTIFICATE REQUEST-----")) ||
		!bytes.Contains(csr, []byte("-----END CERTIFICATE REQUEST-----")) {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("internal service CSR is empty, malformed or oversized"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{Identity: identity, CSRPEM: csr})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "issue-service-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote PKI helper returned invalid service certificate metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned incomplete service certificate metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}



type setupNATSActivationRequest struct {
	Service string `json:"service"`
	Purpose pki.Purpose `json:"purpose"`
	DeploymentID string `json:"deployment_id"`
	NodeID string `json:"node_id"`
	DNSNames []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
}

type setupNATSActivationRemoteRequest struct {
	Identity pki.Identity `json:"identity"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
}

func setupNATSActivationIdentity(request setupPKIServiceIdentityRequest) (pki.Identity, error) {
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		return pki.Identity{}, err
	}
	if identity.Service != "nats" || identity.Purpose != pki.PurposeInternalServiceServer ||
		len(identity.DNSNames) != 0 || len(identity.IPAddresses) != 1 || identity.IPAddresses[0] != "127.0.0.1" {
		return pki.Identity{}, errors.New("NATS activation requires the nats server identity with exactly the 127.0.0.1 IP SAN")
	}
	return identity, nil
}

func validateNATSActivationFingerprint(raw string) (string, error) {
	fingerprint := strings.ToLower(strings.TrimSpace(raw))
	if len(fingerprint) != 64 {
		return "", errors.New("confirm_fingerprint must be the 64-character SHA-256 fingerprint shown for the NATS server leaf")
	}
	if decoded, err := hex.DecodeString(fingerprint); err != nil || len(decoded) != 32 {
		return "", errors.New("confirm_fingerprint must be a 32-byte hexadecimal SHA-256 value")
	}
	return fingerprint, nil
}

func (a *setupApp) activateNATS(w http.ResponseWriter, r *http.Request) {
	var request setupNATSActivationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupNATSActivationIdentity(setupPKIServiceIdentityRequest{
		Service: request.Service, Purpose: request.Purpose, DeploymentID: request.DeploymentID,
		NodeID: request.NodeID, DNSNames: request.DNSNames, IPAddresses: request.IPAddresses,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	fingerprint, err := validateNATSActivationFingerprint(request.ConfirmFingerprint)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupNATSActivationRemoteRequest{Identity: identity, ConfirmFingerprint: fingerprint})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "activate-nats", useSudo, payload, 16<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result struct {
		Activated bool `json:"Activated"`
		AlreadyActive bool `json:"AlreadyActive"`
		Service string `json:"Service"`
		Enabled bool `json:"Enabled"`
		Active bool `json:"Active"`
		ServerFingerprint string `json:"ServerFingerprint"`
		Probe string `json:"Probe"`
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned an invalid NATS activation receipt: %w", err))
		return
	}
	if (!result.Activated && !result.AlreadyActive) || result.Service != "euryphos-nats.service" ||
		!result.Enabled || !result.Active || !strings.EqualFold(result.ServerFingerprint, fingerprint) ||
		result.Probe != "mTLS_authorized_publish_subscribe" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned an unexpected NATS activation receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) recoverNATSActivation(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 0 {
		var request struct{}
		if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
			writeSetupPKIError(w, http.StatusBadRequest, err)
			return
		}
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	output, err := runSetupPKIHelper(client, "recover-nats-activation", useSudo, []byte("{}"), 8<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result struct {
		Recovered bool `json:"Recovered"`
		Service string `json:"Service"`
		State string `json:"State"`
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned an invalid NATS recovery receipt: %w", err))
		return
	}
	if result.Service != "euryphos-nats.service" ||
		(result.Recovered && result.State != "disabled_stopped") ||
		(!result.Recovered && result.State != "no_pending_activation") {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned an unexpected NATS recovery receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

type setupMasterNATSActivationRequest struct {
	Service string `json:"service"`
	Purpose pki.Purpose `json:"purpose"`
	DeploymentID string `json:"deployment_id"`
	NodeID string `json:"node_id"`
	DNSNames []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
	ConfirmClientFingerprint string `json:"confirm_client_fingerprint"`
}

type setupMasterNATSActivationRemoteRequest struct {
	Identity pki.Identity `json:"identity"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
	ConfirmClientFingerprint string `json:"confirm_client_fingerprint"`
}

func (a *setupApp) activateMasterNATS(w http.ResponseWriter, r *http.Request) {
	var request setupMasterNATSActivationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupNATSActivationIdentity(setupPKIServiceIdentityRequest{
		Service: request.Service, Purpose: request.Purpose, DeploymentID: request.DeploymentID,
		NodeID: request.NodeID, DNSNames: request.DNSNames, IPAddresses: request.IPAddresses,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	serverFingerprint, err := validateNATSActivationFingerprint(request.ConfirmFingerprint)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	clientFingerprint, err := validateNATSActivationFingerprint(request.ConfirmClientFingerprint)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, fmt.Errorf("Master client fingerprint: %w", err))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupMasterNATSActivationRemoteRequest{
		Identity: identity, ConfirmFingerprint: serverFingerprint, ConfirmClientFingerprint: clientFingerprint,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "activate-master-nats", useSudo, payload, 16<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result struct {
		Activated bool `json:"activated"`
		Service string `json:"service"`
		Enabled bool `json:"enabled"`
		Active bool `json:"active"`
		ServerFingerprint string `json:"server_fingerprint"`
		ClientFingerprint string `json:"client_fingerprint"`
		Messaging string `json:"messaging"`
		Probe string `json:"probe"`
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned an invalid Master NATS activation receipt: %w", err))
		return
	}
	if !result.Activated || result.Service != "euryphos.service" || !result.Active ||
		!strings.EqualFold(result.ServerFingerprint, serverFingerprint) ||
		!strings.EqualFold(result.ClientFingerprint, clientFingerprint) ||
		result.Messaging != "nats-mtls" || result.Probe != "mTLS_authorized_publish_subscribe" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned an unexpected Master NATS activation receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

type setupMasterNATSInspection struct {
	JournalPending     bool   `json:"journal_pending"`
	EnvironmentEnabled bool   `json:"environment_enabled"`
	Service            string `json:"service"`
	UnitFileState      string `json:"unit_file_state"`
	ActiveState        string `json:"active_state"`
	Messaging          string `json:"messaging"`
	ServerFingerprint  string `json:"server_fingerprint"`
	ClientFingerprint  string `json:"client_fingerprint"`
}

func (inspection setupMasterNATSInspection) ready() bool {
	return !inspection.JournalPending &&
		inspection.EnvironmentEnabled &&
		inspection.Service == "euryphos.service" &&
		inspection.UnitFileState == "enabled" &&
		inspection.ActiveState == "active" &&
		inspection.Messaging == "nats-mtls"
}

func readSetupMasterNATSInspection(client *ssh.Client, useSudo bool) (setupMasterNATSInspection, error) {
	var result setupMasterNATSInspection
	output, err := runSetupPKIHelper(client, "inspect-master-nats", useSudo, []byte("{}"), 8<<10)
	if err != nil {
		return result, err
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		return result, fmt.Errorf("remote helper returned an invalid Master NATS inspection receipt: %w", err)
	}
	if result.Service != "euryphos.service" ||
		(result.Messaging != "unknown" && result.Messaging != "disabled" && result.Messaging != "nats-mtls") ||
		(result.JournalPending && (!validSetupPKIFingerprint(result.ServerFingerprint) || !validSetupPKIFingerprint(result.ClientFingerprint))) {
		return result, errors.New("remote helper returned an unexpected Master NATS inspection receipt")
	}
	return result, nil
}

func validSetupPKIFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func (a *setupApp) inspectMasterNATS(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 0 {
		var request struct{}
		if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
			writeSetupPKIError(w, http.StatusBadRequest, err)
			return
		}
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	result, err := readSetupMasterNATSInspection(client, useSudo)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) recoverMasterNATS(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength > 0 {
		var request struct{}
		if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
			writeSetupPKIError(w, http.StatusBadRequest, err)
			return
		}
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	output, err := runSetupPKIHelper(client, "recover-master-nats", useSudo, []byte("{}"), 8<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result struct {
		Recovered bool `json:"recovered"`
		Service string `json:"service"`
		State string `json:"state"`
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned an invalid Master NATS recovery receipt: %w", err))
		return
	}
	if result.Service != "euryphos.service" ||
		(result.Recovered && result.State != "restored_previous_environment") ||
		(!result.Recovered && result.State != "no_pending_activation") {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned an unexpected Master NATS recovery receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) configureNATS(w http.ResponseWriter, r *http.Request) {
	var request setupPKIServiceIdentityRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if identity.Service != "nats" || identity.Purpose != pki.PurposeInternalServiceServer ||
		len(identity.DNSNames) != 0 || len(identity.IPAddresses) != 1 || identity.IPAddresses[0] != "127.0.0.1" {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("NATS configuration requires the nats server identity with exactly the 127.0.0.1 IP SAN"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{Identity: identity})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "configure-nats", useSudo, payload, 16<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result struct {
		Ready           bool     `json:"ready"`
		ConfigPath      string   `json:"config_path"`
		Listen          string   `json:"listen"`
		Authentication  string   `json:"authentication"`
		AllowedSubjects []string `json:"allowed_subjects"`
		ServiceStarted  bool     `json:"service_started"`
	}
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid NATS configuration receipt: %w", err))
		return
	}
	if !result.Ready || result.ConfigPath != "/etc/euryphos/nats/nats.conf" ||
		result.Listen != "127.0.0.1:4222" || result.Authentication != "mutual_tls_uri_san_mapping" ||
		result.ServiceStarted || len(result.AllowedSubjects) != 1 || result.AllowedSubjects[0] != "euryphos.v1.health.probe" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote helper returned an unexpected NATS configuration receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) importInternalServicePKICertificate(w http.ResponseWriter, r *http.Request) {
	var request setupPKIServiceIdentityRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	chain, trust, err := validateSetupPKIPublicMaterial(request.CertificateChainPEM, request.TrustBundlePEM)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupPKIRemoteRequest{
		Identity: identity, CertificateChainPEM: chain, TrustBundlePEM: trust,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "install-service-certificate", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var metadata pki.CertificateMetadata
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &metadata); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote PKI helper returned invalid service certificate metadata: %w", err))
		return
	}
	fingerprint, err := hex.DecodeString(metadata.FingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || metadata.SerialNumber == "" || metadata.NotAfter.IsZero() {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned incomplete service certificate metadata"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, metadata)
}

func writeSetupPKIError(w http.ResponseWriter, status int, err error) {
	writeSetupPKIJSON(w, status, map[string]string{"error": err.Error()})
}

func writeSetupPKIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}


type setupInstructionSigningKeyRequest struct {
	KeyID string "json:\"key_id\""
}

type setupInstructionSigningKeyReceipt struct {
	Status string "json:\"status\""
	KeyID string "json:\"key_id\""
	Algorithm string "json:\"algorithm\""
	PublicKeyBase64 string "json:\"public_key_base64\""
	PublicKeySHA256 string "json:\"public_key_sha256\""
}

type setupInstructionSigningOperationRequest struct {
	CapabilityToken string "json:\"capability_token\""
	DeploymentID string "json:\"deployment_id\""
	MasterNodeID string "json:\"master_node_id\""
	KeyID string "json:\"key_id\""
	Algorithm string "json:\"algorithm,omitempty\""
	PublicKeyBase64 string "json:\"public_key_base64,omitempty\""
	FingerprintSHA256 string "json:\"fingerprint_sha256\""
	Confirmation string "json:\"confirmation,omitempty\""
	Reason string "json:\"reason,omitempty\""
}

type setupInstructionSigningOperationResponse struct {
	Status string "json:\"status\""
	KeyID string "json:\"key_id\""
	FingerprintSHA256 string "json:\"fingerprint_sha256\""
	KeyStatus string "json:\"key_status,omitempty\""
}

type setupInstructionSigningContext struct {
	client *ssh.Client
	token string
	deploymentID string
	masterNodeID string
}

const setupInstructionSigningReasonLimit = 256
const setupInstructionSigningBodyLimit = 16 << 10

func validateSetupInstructionSigningKeyID(keyID string) error {
	if len(keyID) == 0 || len(keyID) > 64 || strings.TrimSpace(keyID) != keyID {
		return errors.New("key ID must contain 1 to 64 ASCII letters, digits, dots, underscores or hyphens")
	}
	for _, character := range keyID {
		if !(character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' || character == '.' || character == '_' || character == '-') {
			return errors.New("key ID must contain 1 to 64 ASCII letters, digits, dots, underscores or hyphens")
		}
	}
	return nil
}

func setupInstructionSigningHelperCommand(keyID string, useSudo bool) (string, error) {
	if err := validateSetupInstructionSigningKeyID(keyID); err != nil {
		return "", err
	}
	command := setupPKICommandPath + " ensure-instruction-signing-key --key-id " + keyID
	if useSudo {
		command = "sudo -n " + command
	}
	return command, nil
}

func runSetupInstructionSigningKeyHelper(client *ssh.Client, keyID string, useSudo bool) (setupInstructionSigningKeyReceipt, error) {
	if client == nil {
		return setupInstructionSigningKeyReceipt{}, errors.New("verified SSH connection is required")
	}
	command, err := setupInstructionSigningHelperCommand(keyID, useSudo)
	if err != nil {
		return setupInstructionSigningKeyReceipt{}, err
	}
	session, err := client.NewSession()
	if err != nil {
		return setupInstructionSigningKeyReceipt{}, fmt.Errorf("open verified SSH session for signer initialization: %w", err)
	}
	defer session.Close()
	var stdout, stderr boundedSetupPKIBuffer
	stdout.limit = 16 << 10
	stderr.limit = setupPKIErrorMaxBytes
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Run(command); err != nil {
		detail := strings.TrimSpace(stderr.buffer.String())
		if detail != "" {
			return setupInstructionSigningKeyReceipt{}, fmt.Errorf("remote instruction signer initialization failed: %s", detail)
		}
		return setupInstructionSigningKeyReceipt{}, fmt.Errorf("remote instruction signer initialization failed: %w", err)
	}
	var receipt setupInstructionSigningKeyReceipt
	decoder := json.NewDecoder(bytes.NewReader(stdout.buffer.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&receipt); err != nil || decoder.Decode(new(any)) != io.EOF {
		return setupInstructionSigningKeyReceipt{}, errors.New("remote PKI helper returned invalid signer receipt JSON")
	}
	if receipt.KeyID != keyID || receipt.Algorithm != "ML-DSA-87" ||
		(receipt.Status != "created" && receipt.Status != "existing") ||
		receipt.PublicKeySHA256 == "" || receipt.PublicKeyBase64 == "" {
		return setupInstructionSigningKeyReceipt{}, errors.New("remote PKI helper returned incomplete or mismatched signer identity")
	}
	publicKey, err := base64.StdEncoding.Strict().DecodeString(receipt.PublicKeyBase64)
	if err != nil || len(publicKey) != mldsa.MLDSA87PublicKeySize {
		return setupInstructionSigningKeyReceipt{}, errors.New("remote PKI helper returned invalid ML-DSA-87 public key material")
	}
	if _, err := mldsa.NewPublicKey(mldsa.MLDSA87(), publicKey); err != nil {
		return setupInstructionSigningKeyReceipt{}, errors.New("remote PKI helper returned malformed ML-DSA-87 public key")
	}
	digest := sha256.Sum256(publicKey)
	if hex.EncodeToString(digest[:]) != receipt.PublicKeySHA256 {
		return setupInstructionSigningKeyReceipt{}, errors.New("remote PKI helper public-key fingerprint does not match")
	}
	return receipt, nil
}

func (a *setupApp) setupInstructionSigningCapability() (setupInstructionSigningContext, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	target, handoff := a.target, a.handoff
	if target == nil || target.client == nil || !target.state.Connected ||
		!target.state.ExistingInstallation || handoff == nil ||
		target.state.Host != handoff.TargetHost || target.state.Fingerprint != handoff.HostKey {
		return setupInstructionSigningContext{}, errors.New("pair Setup with Maintenance on this verified SSH target first")
	}
	if handoff.InstructionSigningToken == "" ||
		!handoff.InstructionSigningExpiresAt.After(time.Now().UTC()) {
		return setupInstructionSigningContext{}, errors.New("the scoped instruction-signing capability is expired; request and redeem a new Maintenance handoff")
	}
	return setupInstructionSigningContext{
		client: target.client, token: handoff.InstructionSigningToken,
		deploymentID: handoff.DeploymentID, masterNodeID: handoff.MasterNodeID,
	}, nil
}

func postSetupInstructionSigningOverSSH(client *ssh.Client, endpoint string, payload []byte) (setupInstructionSigningOperationResponse, error) {
	var result setupInstructionSigningOperationResponse
	if client == nil || len(payload) == 0 || len(payload) > setupInstructionSigningBodyLimit {
		return result, errors.New("verified SSH client and bounded signer request are required")
	}
	switch endpoint {
	case "register", "activate", "revoke":
	default:
		return result, errors.New("unsupported Setup instruction-signing operation")
	}
	curl := "curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 " +
		"--header \"Accept: application/json\" --header \"Content-Type: application/json\" " +
		"--data-binary @- \"https://$url_host:$https_port/api/v1/setup/instruction-signing/" + endpoint + "\""
	body, err := remoteMasterHTTPSRequestOverSSH(client, remoteMasterHTTPSCommand(curl), payload, 32<<10)
	if err != nil {
		return result, fmt.Errorf("submit Setup instruction-signing request over verified HTTPS: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil || decoder.Decode(new(any)) != io.EOF {
		return result, errors.New("Master returned an invalid instruction-signing response")
	}
	if strings.TrimSpace(result.Status) == "" || strings.TrimSpace(result.KeyID) == "" ||
		len(result.FingerprintSHA256) != 64 {
		return result, errors.New("Master returned an incomplete instruction-signing response")
	}
	return result, nil
}

func (a *setupApp) ensureInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var input setupInstructionSigningKeyRequest
	if err := decodeSetupPKIJSON(r.Body, &input); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if err := validateSetupInstructionSigningKeyID(input.KeyID); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	target, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	capability, err := a.setupInstructionSigningCapability()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if capability.client != target {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the verified SSH target changed while preparing instruction signer setup"))
		return
	}
	receipt, err := runSetupInstructionSigningKeyHelper(target, input.KeyID, useSudo)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	request := setupInstructionSigningOperationRequest{
		CapabilityToken: capability.token, DeploymentID: capability.deploymentID,
		MasterNodeID: capability.masterNodeID, KeyID: receipt.KeyID,
		Algorithm: receipt.Algorithm, PublicKeyBase64: receipt.PublicKeyBase64,
		FingerprintSHA256: receipt.PublicKeySHA256,
	}
	payload, err := json.Marshal(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	result, err := postSetupInstructionSigningOverSSH(target, "register", payload)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if result.KeyID != receipt.KeyID || result.FingerprintSHA256 != receipt.PublicKeySHA256 {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("Master registration did not match the target-held public key"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, map[string]any{
		"status": result.Status, "key_id": result.KeyID,
		"algorithm": receipt.Algorithm, "fingerprint_sha256": result.FingerprintSHA256,
		"key_status": result.KeyStatus,
	})
}

func (a *setupApp) activateInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		KeyID string "json:\"key_id\""
		Fingerprint string "json:\"fingerprint_sha256\""
		Confirmation string "json:\"confirmation\""
	}
	if err := decodeSetupPKIJSON(r.Body, &input); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	capability, err := a.setupInstructionSigningCapability()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if err := validateSetupInstructionSigningKeyID(input.KeyID); err != nil ||
		input.Confirmation != "ACTIVATE "+input.Fingerprint {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("type the exact activation phrase ACTIVATE followed by the displayed SHA-256 fingerprint"))
		return
	}
	target, _, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if capability.client != target {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the verified SSH target changed during signer activation"))
		return
	}
	request, _ := json.Marshal(setupInstructionSigningOperationRequest{
		CapabilityToken: capability.token, DeploymentID: capability.deploymentID,
		MasterNodeID: capability.masterNodeID, KeyID: input.KeyID,
		FingerprintSHA256: input.Fingerprint, Confirmation: input.Confirmation,
	})
	result, err := postSetupInstructionSigningOverSSH(target, "activate", request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if result.KeyID != input.KeyID || result.FingerprintSHA256 != input.Fingerprint || result.Status != "active" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("Master activation response does not match the confirmed signer"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

func (a *setupApp) revokeInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var input struct {
		KeyID string "json:\"key_id\""
		Fingerprint string "json:\"fingerprint_sha256\""
		Reason string "json:\"reason\""
		Confirmation string "json:\"confirmation\""
	}
	if err := decodeSetupPKIJSON(r.Body, &input); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	capability, err := a.setupInstructionSigningCapability()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if err := validateSetupInstructionSigningKeyID(input.KeyID); err != nil ||
		input.Confirmation != "REVOKE "+input.Fingerprint {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("type the exact revocation phrase REVOKE followed by the displayed SHA-256 fingerprint"))
		return
	}
	if len(strings.TrimSpace(input.Reason)) > setupInstructionSigningReasonLimit {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("revocation reason exceeds the 256-character limit"))
		return
	}
	target, _, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	if capability.client != target {
		writeSetupPKIError(w, http.StatusConflict, errors.New("the verified SSH target changed during signer revocation"))
		return
	}
	request, _ := json.Marshal(setupInstructionSigningOperationRequest{
		CapabilityToken: capability.token, DeploymentID: capability.deploymentID,
		MasterNodeID: capability.masterNodeID, KeyID: input.KeyID,
		FingerprintSHA256: input.Fingerprint, Reason: strings.TrimSpace(input.Reason),
		Confirmation: input.Confirmation,
	})
	result, err := postSetupInstructionSigningOverSSH(target, "revoke", request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if result.KeyID != input.KeyID || result.FingerprintSHA256 != input.Fingerprint || result.Status != "revoked" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("Master revocation response does not match the confirmed signer"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}
