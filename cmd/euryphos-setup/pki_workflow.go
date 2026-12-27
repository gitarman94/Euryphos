package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gitarman94/euryphos/internal/natsconfig"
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

type setupNATSConfigurationReceipt struct {
	Ready                     bool     `json:"ready"`
	ConfigPath                string   `json:"config_path"`
	Listen                    string   `json:"listen"`
	Authentication            string   `json:"authentication"`
	WebsocketAuthentication   string   `json:"websocket_authentication"`
	WebsocketListen           string   `json:"websocket_listen"`
	WebsocketURL              string   `json:"websocket_url"`
	WebsocketExposure         string   `json:"websocket_exposure"`
	BrokerControlIdentity     string   `json:"broker_control_identity"`
	BrokerControlPermissions  []string `json:"broker_control_permissions"`
	AllowedSubjects           []string `json:"allowed_subjects"`
	ServiceStarted            bool     `json:"service_started"`
}

func (r setupNATSConfigurationReceipt) validate(identity pki.Identity, expectedWSSListen string) error {
	expectedControlIdentity := "spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/nats-control"
	if !r.Ready || r.ConfigPath != "/etc/euryphos/nats/nats.conf" ||
		r.Listen != "127.0.0.1:4222" || r.Authentication != "mutual_tls_uri_san_mapping" ||
		r.WebsocketAuthentication != "mutual_tls_uri_san_mapping" ||
		r.WebsocketListen != expectedWSSListen ||
		r.WebsocketURL != "wss://" + identity.DNSNames[0] ||
		r.WebsocketExposure != "direct_nats_tls" ||
		r.BrokerControlIdentity != expectedControlIdentity ||
		len(r.BrokerControlPermissions) != 1 ||
		r.BrokerControlPermissions[0] != "$SYS.REQ.SERVER.<current-server-id>.KICK" ||
		r.ServiceStarted || len(r.AllowedSubjects) != 1 ||
		r.AllowedSubjects[0] != "euryphos.v1.health.probe" {
		return errors.New("remote helper returned an unexpected NATS configuration receipt")
	}
	return nil
}

type boundedSetupPKIBuffer struct {
	buffer bytes.Buffer
	limit  int
}

// Write writes bounded output from the remote PKI helper.
func (b *boundedSetupPKIBuffer) Write(value []byte) (int, error) {
	if b.limit < 0 || len(value) > b.limit-b.buffer.Len() {
		return 0, errors.New("remote PKI helper output exceeded the size limit")
	}
	return b.buffer.Write(value)
}

// decodeSetupPKIJSON decodes a bounded PKI request without unknown fields.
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

// setupMasterBrowserIdentity builds the expected Master browser certificate identity.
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

// cleanSetupPKIStrings trims and removes empty values from a string list.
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

// validateSetupPKIPublicMaterial validates the public certificate chain and trust material.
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

// setupPKIHelperCommand builds the approved remote PKI helper command.
func setupPKIHelperCommand(operation string, useSudo bool) (string, error) {
	switch operation {
	case "create-master-csr", "install-master-certificate", "issue-master-certificate", "init-intermediate", "install-intermediate",
		"create-service-csr", "issue-service-certificate", "install-service-certificate", "configure-nats", "activate-nats", "recover-nats-activation", "activate-master-nats", "inspect-master-nats", "recover-master-nats", "activate-agent-mtls", "recover-agent-mtls-activation", "authorize-initial-setup-crl", "ensure-crl", "inspect-crl", "revoke-certificates", "inspect-pki-inventory", "revoke-identity",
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

// runSetupPKIHelper runs an approved PKI operation over the verified SSH connection.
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

// setupPKITarget returns the verified SSH target for a PKI operation.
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

// createMasterPKICSR creates a certificate signing request for the Master browser identity.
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

// issueMasterPKICertificate requests issuance of the Master browser certificate.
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

// importMasterPKICertificate validates and imports the issued Master browser certificate.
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


// setupInternalServiceIdentity builds a validated internal service certificate identity.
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

// createInternalServicePKICSR creates a certificate request for an internal service.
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

// issueInternalServicePKICertificate requests issuance of an internal service certificate.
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

// setupNATSActivationIdentity builds the certificate identity used for NATS activation.
func setupNATSActivationIdentity(request setupPKIServiceIdentityRequest) (pki.Identity, error) {
	identity, err := setupInternalServiceIdentity(request)
	if err != nil {
		return pki.Identity{}, err
	}
	if _, err := natsconfig.AgentWSSListenAddress(identity); err != nil {
		return pki.Identity{}, err
	}
	return identity, nil
}

// validateNATSActivationFingerprint validates the operator-confirmed NATS certificate fingerprint.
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

// activateNATS activates NATS using the verified service identity.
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

// recoverNATSActivation recovers an interrupted NATS activation.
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

// activateMasterNATS activates the Master NATS connection and service.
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

// ready reports whether the Master NATS activation is complete.
func (inspection setupMasterNATSInspection) ready() bool {
	return !inspection.JournalPending &&
		inspection.EnvironmentEnabled &&
		inspection.Service == "euryphos.service" &&
		inspection.UnitFileState == "enabled" &&
		inspection.ActiveState == "active" &&
		inspection.Messaging == "nats-mtls"
}

// readSetupMasterNATSInspection reads the verified Master NATS activation state.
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

// validSetupPKIFingerprint validates a SHA-256 certificate fingerprint.
func validSetupPKIFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

// inspectMasterNATS returns the current Master NATS activation state.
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

// recoverMasterNATS recovers an interrupted Master NATS activation.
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

// configureNATS configures the NATS service identity and connection.
func (a *setupApp) configureNATS(w http.ResponseWriter, r *http.Request) {
	var request setupPKIServiceIdentityRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupNATSActivationIdentity(request)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	expectedWSSListen, err := natsconfig.AgentWSSListenAddress(identity)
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
	output, err := runSetupPKIHelper(client, "configure-nats", useSudo, payload, 16<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var result setupNATSConfigurationReceipt
	if err := decodeSetupPKIJSON(bytes.NewReader(output), &result); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, fmt.Errorf("remote helper returned invalid NATS configuration receipt: %w", err))
		return
	}
	if err := result.validate(identity, expectedWSSListen); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, result)
}

// importInternalServicePKICertificate validates and imports an internal service certificate.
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

// writeSetupPKIError writes a structured PKI error response.
func writeSetupPKIError(w http.ResponseWriter, status int, err error) {
	writeSetupPKIJSON(w, status, map[string]string{"error": err.Error()})
}

// writeSetupPKIJSON writes a no-cache JSON response for a PKI operation.
func writeSetupPKIJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
