package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gitarman94/euryphos/internal/pki"
)

type setupAgentMTLSActivationRequest struct {
	Service string `json:"service"`
	Purpose pki.Purpose `json:"purpose"`
	DeploymentID string `json:"deployment_id"`
	NodeID string `json:"node_id"`
	DNSNames []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	ListenAddress string `json:"listen_address"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
}

type setupAgentMTLSRemoteRequest struct {
	Identity pki.Identity `json:"identity"`
	ListenAddress string `json:"listen_address"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
}

type setupAgentMTLSReceipt struct {
	Activated bool `json:"activated"`
	Service string `json:"service"`
	Enabled bool `json:"enabled"`
	Active bool `json:"active"`
	ListenAddress string `json:"listen_address"`
	ServerName string `json:"server_name"`
	ServerFingerprint string `json:"server_fingerprint"`
	TLSProfile string `json:"tls_profile"`
	Probe string `json:"probe"`
}

// activateAgentMTLS activates the protected Agent API mTLS listener on the selected target.
func (a *setupApp) activateAgentMTLS(w http.ResponseWriter, r *http.Request) {
	var request setupAgentMTLSActivationRequest
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	identity, err := setupInternalServiceIdentity(setupPKIServiceIdentityRequest{
		Service: request.Service, Purpose: request.Purpose, DeploymentID: request.DeploymentID,
		NodeID: request.NodeID, DNSNames: request.DNSNames, IPAddresses: request.IPAddresses,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	if identity.Service != "agent" || identity.Purpose != pki.PurposeInternalServiceServer ||
		len(identity.DNSNames) != 1 || len(identity.IPAddresses) != 0 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("Agent mTLS activation requires the agent internal-service server identity with exactly one DNS SAN"))
		return
	}
	fingerprint := strings.TrimSpace(request.ConfirmFingerprint)
	if len(fingerprint) != 64 {
		writeSetupPKIError(w, http.StatusBadRequest, errors.New("enter the exact 64-character SHA-256 fingerprint of the Agent API server certificate"))
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	payload, err := json.Marshal(setupAgentMTLSRemoteRequest{
		Identity: identity, ListenAddress: strings.TrimSpace(request.ListenAddress),
		ConfirmFingerprint: fingerprint,
	})
	if err != nil {
		writeSetupPKIError(w, http.StatusInternalServerError, err)
		return
	}
	output, err := runSetupPKIHelper(client, "activate-agent-mtls", useSudo, payload, 64<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var receipt setupAgentMTLSReceipt
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &receipt); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if !receipt.Activated || receipt.Service != "euryphos.service" || !receipt.Enabled || !receipt.Active ||
		receipt.ServerName != identity.DNSNames[0] ||
		!strings.EqualFold(receipt.ServerFingerprint, fingerprint) ||
		receipt.TLSProfile != "TLS1.3_P384_ML-KEM-1024" || receipt.Probe != "hybrid_mTLS_handshake" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned an unexpected Agent mTLS activation receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, receipt)
}

// recoverAgentMTLSActivation recovers an interrupted Agent API mTLS activation.
func (a *setupApp) recoverAgentMTLSActivation(w http.ResponseWriter, r *http.Request) {
	var request struct{}
	if err := decodeSetupPKIJSON(r.Body, &request); err != nil {
		writeSetupPKIError(w, http.StatusBadRequest, err)
		return
	}
	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetupPKIError(w, http.StatusConflict, err)
		return
	}
	output, err := runSetupPKIHelper(client, "recover-agent-mtls-activation", useSudo, []byte("{}"), 16<<10)
	if err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	var receipt agentMTLSRecoveryReceiptForSetup
	if err := decodeSetupPKIJSON(strings.NewReader(string(output)), &receipt); err != nil {
		writeSetupPKIError(w, http.StatusBadGateway, err)
		return
	}
	if receipt.Service != "euryphos.service" {
		writeSetupPKIError(w, http.StatusBadGateway, errors.New("remote PKI helper returned an unexpected Agent mTLS recovery receipt"))
		return
	}
	writeSetupPKIJSON(w, http.StatusOK, receipt)
}

type agentMTLSRecoveryReceiptForSetup struct {
	Recovered bool `json:"recovered"`
	Service string `json:"service"`
	State string `json:"state"`
}
