package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const initialSetupPKICRLBootstrapTTL = 8 * time.Hour

var initialSetupPKIHostPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,252}$")
var initialSetupPKIHostKeyFingerprintPattern = regexp.MustCompile("^SHA256:[A-Za-z0-9+/]{43}$")

type initialSetupPKICRLBootstrapRequest struct {
	OperationID        string `json:"operation_id"`
	TargetHost         string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	ProofToken          string `json:"proof_token"`
}

// initialSetupPKICRLTargetMatchesManifest binds the asserted SSH target to
// the Master node recorded in the protected deployment manifest.
func initialSetupPKICRLTargetMatchesManifest(manifest deploymentManifest, target string) bool {
	for _, node := range manifest.Nodes {
		if node.ID != manifest.MasterNodeID {
			continue
		}
		if strings.EqualFold(target, node.Hostname) ||
			strings.EqualFold(target, node.FQDN) ||
			strings.EqualFold(target, node.Management.Host) {
			return true
		}
		for _, address := range node.Addresses {
			if strings.EqualFold(target, address) {
				return true
			}
		}
		return false
	}
	return false
}

// consumeInitialSetupPKICRLBootstrapProof verifies and atomically consumes the
// short-lived proof created by the root PKI helper over Setup's verified SSH
// session. The fixed production path is root-owned; tests inject a private
// temporary directory with the current test UID/GID.
func (s *Server) consumeInitialSetupPKICRLBootstrapProof(input initialSetupPKICRLBootstrapRequest, now time.Time) error {
	directory := pki.SetupBootstrapProofDirectory
	ownerUID := uint32(0)
	serviceGID := uint32(0)
	if s != nil && s.initialSetupBootstrapProofDirectory != "" {
		directory = s.initialSetupBootstrapProofDirectory
		ownerUID = s.initialSetupBootstrapProofOwnerUID
		serviceGID = s.initialSetupBootstrapProofServiceGID
	} else {
		group, err := user.LookupGroup("euryphos")
		if err != nil {
			return errors.New("the Euryphos service group is unavailable for initial Setup proof verification")
		}
		gid, err := strconv.ParseUint(group.Gid, 10, 32)
		if err != nil {
			return errors.New("the Euryphos service group has an invalid numeric ID")
		}
		serviceGID = uint32(gid)
	}
	if err := pki.ConsumeSetupBootstrapProofAt(
		directory, ownerUID, serviceGID, input.ProofToken,
		input.OperationID, input.TargetHost, input.HostKeyFingerprint, now,
	); err != nil {
		return errors.New("initial Setup CRL bootstrap proof is missing, expired, mismatched or already consumed")
	}
	return nil
}

// createInitialSetupPKICRLBootstrapCapability issues a one-operation audit
// capability only while the deployment has no administrator. The capability
// is bound to the manifest, Setup SSH target, host-key fingerprint and exact
// initial-CRL operation; it cannot authorize general Maintenance actions.
func (s *Server) createInitialSetupPKICRLBootstrapCapability(w http.ResponseWriter, r *http.Request) {
	// This source check is defense in depth only. It is not SSH authentication;
	// the one-time root-helper proof below is the authorization boundary.
	if !localHostRequest(r) {
		write(w, http.StatusForbidden, response{"error": "initial_setup_pki_capability_requires_local_request"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_capability_request"})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var input initialSetupPKICRLBootstrapRequest
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_capability_request"})
		return
	}
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.TargetHost = strings.TrimSpace(input.TargetHost)
	input.HostKeyFingerprint = strings.TrimSpace(input.HostKeyFingerprint)
	if !maintenancePKIAuditOperationPattern.MatchString(input.OperationID) ||
		!initialSetupPKIHostPattern.MatchString(input.TargetHost) ||
		!initialSetupPKIHostKeyFingerprintPattern.MatchString(input.HostKeyFingerprint) {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_capability_binding"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || !initialSetupPKICRLTargetMatchesManifest(manifest, input.TargetHost) {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_target_does_not_match_master_manifest"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
		return
	}
	defer tx.Rollback()
	var users int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&users); err != nil || users != 0 {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_requires_no_administrator"})
		return
	}

	now := time.Now().UTC()
	var priorOperationID, priorTargetHost, priorHostKeyFingerprint, priorExpires, priorTokenHash string
	var priorCompleted sql.NullString
	err = tx.QueryRowContext(r.Context(), "SELECT operation_id,target_host,host_key_fingerprint,token_hash,expires_at,completed_at FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?",
		manifest.DeploymentID).Scan(&priorOperationID, &priorTargetHost, &priorHostKeyFingerprint, &priorTokenHash, &priorExpires, &priorCompleted)
	if err == nil {
		if priorCompleted.Valid && priorCompleted.String != "" {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_already_completed"})
			return
		}
		var receipts int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=?", priorOperationID).Scan(&receipts); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_lookup_failed"})
			return
		}
		if receipts != 0 {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_operation_requires_reconciliation"})
			return
		}
		priorExpiry, parseErr := time.Parse(time.RFC3339Nano, priorExpires)
		if parseErr == nil && now.Before(priorExpiry) && priorOperationID == input.OperationID &&
			priorTargetHost == input.TargetHost && priorHostKeyFingerprint == input.HostKeyFingerprint &&
			priorTokenHash == hash(input.ProofToken) {
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_commit_failed"})
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			write(w, http.StatusOK, response{
				"status": "issued", "token": input.ProofToken, "operation_id": input.OperationID,
				"deployment_id": manifest.DeploymentID, "master_node_id": manifest.MasterNodeID,
				"expires_at": priorExpires, "duplicate": true,
			})
			return
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
		return
	}
	// Consume the privileged proof only after all non-destructive preconditions
	// pass and before any bearer capability or audit row is minted. The proof
	// token itself becomes the scoped bearer capability, so a lost successful
	// response can be retried idempotently by the same caller.
	if err := s.consumeInitialSetupPKICRLBootstrapProof(input, now); err != nil {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_proof_unavailable"})
		return
	}
	if priorOperationID != "" {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?", manifest.DeploymentID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
			return
		}
	}
	createdAt := now.Format(time.RFC3339Nano)
	expiresText := now.Add(initialSetupPKICRLBootstrapTTL).Format(time.RFC3339Nano)
	createdAt := now.Format(time.RFC3339Nano)
	expiresText := now.Add(initialSetupPKICRLBootstrapTTL).Format(time.RFC3339Nano)

	if _, err := tx.ExecContext(r.Context(), "INSERT INTO setup_pki_bootstrap_crl_capabilities "+
		"(deployment_id,token_hash,operation_id,master_node_id,target_host,host_key_fingerprint,created_at,expires_at) "+
		"VALUES(?,?,?,?,?,?,?,?)",
		manifest.DeploymentID, hash(input.ProofToken), input.OperationID, manifest.MasterNodeID,
		input.TargetHost, input.HostKeyFingerprint, createdAt, expiresText); err != nil {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_conflict"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "bootstrap", "initial-setup",
		"maintenance.setup.initial_pki_crl_capability.issued", "success", "deployment", manifest.DeploymentID,
		map[string]any{
			"operation_id": input.OperationID, "master_node_id": manifest.MasterNodeID,
			"target_host": input.TargetHost, "host_key_fingerprint": input.HostKeyFingerprint,
			"expires_at": expiresText, "scope": "initial_crl_initialization_only",
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusCreated, response{
		"status": "issued", "token": input.ProofToken, "operation_id": input.OperationID,
		"deployment_id": manifest.DeploymentID, "master_node_id": manifest.MasterNodeID,
		"expires_at": expiresText, "duplicate": false,
	})
}

// submitInitialSetupPKICRLAudit accepts only the started/result lifecycle for
// the one initial CRL operation authorized by the scoped bootstrap capability.
func (s *Server) submitInitialSetupPKICRLAudit(w http.ResponseWriter, r *http.Request) {
	if !localHostRequest(r) {
		write(w, http.StatusForbidden, response{"error": "initial_setup_pki_audit_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_audit_unavailable"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_audit_unavailable"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, (16<<10)+1))
	if err != nil || len(body) > 16<<10 {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_audit_receipt"})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var event maintenancePKIAuditEvent
	if err := decoder.Decode(&event); err != nil || decoder.Decode(new(any)) != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_audit_receipt"})
		return
	}
	if err := validateMaintenancePKIAuditEvent(event); err != nil ||
		event.Action != "crl.initialization" || event.PriorCRLNumber != "0" {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_audit_receipt"})
		return
	}
	payload, err := json.Marshal(event)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_initial_setup_pki_audit_receipt"})
		return
	}
	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_unavailable"})
		return
	}
	defer tx.Rollback()

	var operationID, deploymentID, masterNodeID, targetHost, hostKeyFingerprint, createdText, expiresText, completedText sql.NullString
	err = tx.QueryRowContext(r.Context(), "SELECT operation_id,deployment_id,master_node_id,target_host,"+
		"host_key_fingerprint,created_at,expires_at,completed_at "+
		"FROM setup_pki_bootstrap_crl_capabilities WHERE token_hash=?", hash(token)).
		Scan(&operationID, &deploymentID, &masterNodeID, &targetHost, &hostKeyFingerprint, &createdText, &expiresText, &completedText)
	if err != nil || !operationID.Valid || !deploymentID.Valid {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_audit_unavailable"})
		return
	}
	created, createdErr := time.Parse(time.RFC3339Nano, createdText.String)
	expires, expiresErr := time.Parse(time.RFC3339Nano, expiresText.String)
	if createdErr != nil || expiresErr != nil || !now.Before(expires) ||
		!timeParseWithinAuditCapability(event.OccurredAt, created, now) ||
		event.OperationID != operationID.String || event.TargetHost != targetHost.String ||
		event.HostKeyFingerprint != hostKeyFingerprint.String {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_audit_binding_mismatch"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID.String ||
		manifest.MasterNodeID != masterNodeID.String ||
		!initialSetupPKICRLTargetMatchesManifest(manifest, event.TargetHost) {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_deployment_mismatch"})
		return
	}
	var users int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&users); err != nil || users != 0 {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_requires_no_administrator"})
		return
	}

	var priorPayload, priorRecordedAt, priorActorID, priorDeploymentID, priorMasterNodeID string
	err = tx.QueryRowContext(r.Context(), "SELECT payload_json,recorded_at,actor_id,deployment_id,master_node_id "+
		"FROM setup_pki_audit_receipts WHERE event_id=?", event.EventID).
		Scan(&priorPayload, &priorRecordedAt, &priorActorID, &priorDeploymentID, &priorMasterNodeID)
	if err == nil {
		if priorPayload != string(payload) || priorActorID != "initial-setup" ||
			priorDeploymentID != deploymentID.String || priorMasterNodeID != masterNodeID.String {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_replay_conflict"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_commit_failed"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		write(w, http.StatusOK, response{"status": "accepted", "event_id": event.EventID,
			"receipt_id": event.EventID, "duplicate": true, "recorded_at": priorRecordedAt})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_lookup_failed"})
		return
	}
	if completedText.Valid && completedText.String != "" {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_capability_completed"})
		return
	}
	var phaseExists int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=? AND phase=?",
		event.OperationID, event.Phase).Scan(&phaseExists); err != nil || phaseExists != 0 {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_phase_replay"})
		return
	}
	if event.Phase == "started" {
		var existing int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=?", event.OperationID).Scan(&existing); err != nil || existing != 0 {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_operation_already_started"})
			return
		}
	} else {
		var startPayload, startActorID, startDeploymentID, startMasterNodeID string
		if err := tx.QueryRowContext(r.Context(), "SELECT payload_json,actor_id,deployment_id,master_node_id "+
			"FROM setup_pki_audit_receipts WHERE operation_id=? AND phase='started'", event.OperationID).
			Scan(&startPayload, &startActorID, &startDeploymentID, &startMasterNodeID); err != nil {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_start_receipt_required"})
			return
		}
		var startEvent maintenancePKIAuditEvent
		if json.Unmarshal([]byte(startPayload), &startEvent) != nil ||
			!sameMaintenancePKIAuditOperation(startEvent, event) ||
			startActorID != "initial-setup" || startDeploymentID != deploymentID.String ||
			startMasterNodeID != masterNodeID.String {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_operation_binding_mismatch"})
			return
		}
		if event.Phase == "reconciled" {
			var priorOutcome string
			err := tx.QueryRowContext(r.Context(), "SELECT outcome FROM setup_pki_audit_receipts WHERE operation_id=? AND phase='result'", event.OperationID).Scan(&priorOutcome)
			if err == nil && priorOutcome != "unknown" || err != nil && !errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_reconciliation_not_permitted"})
				return
			}
		}
	}
	if event.Phase == "reconciled" && event.Outcome == "success" && event.ResultCRLNumber == "" {
		write(w, http.StatusBadRequest, response{"error": "initial_setup_pki_audit_reconciliation_missing_result"})
		return
	}
	_, err = tx.ExecContext(r.Context(), "INSERT INTO setup_pki_audit_receipts "+
		"(event_id,operation_id,phase,action,actor_id,deployment_id,master_node_id,target_host,host_key_fingerprint,"+
		"slot,serial_number,fingerprint_sha256,reason_code,prior_crl_number,result_crl_number,occurred_at,recorded_at,outcome,payload_json) "+
		"VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		event.EventID, event.OperationID, event.Phase, event.Action, "initial-setup", deploymentID.String,
		masterNodeID.String, event.TargetHost, event.HostKeyFingerprint, "", "", "", 0,
		event.PriorCRLNumber, event.ResultCRLNumber, event.OccurredAt, nowText, event.Outcome, string(payload))
	if err != nil {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_receipt_conflict"})
		return
	}
	eventType := "maintenance.setup.initial.pki.crl.initialization." + event.Phase
	details := map[string]any{
		"operation_id": event.OperationID, "event_id": event.EventID, "phase": event.Phase,
		"action": event.Action, "master_node_id": masterNodeID.String,
		"target_host": event.TargetHost, "host_key_fingerprint": event.HostKeyFingerprint,
		"prior_crl_number": event.PriorCRLNumber, "result_crl_number": event.ResultCRLNumber,
		"occurred_at": event.OccurredAt, "scope": "initial_crl_initialization_only",
	}
	if err := auditEvent(r.Context(), tx, r, "bootstrap", "initial-setup", eventType,
		event.Outcome, "deployment", deploymentID.String, details); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_write_failed"})
		return
	}
	if event.Phase == "reconciled" || event.Phase == "result" && event.Outcome != "unknown" {
		if _, err := tx.ExecContext(r.Context(), "UPDATE setup_pki_bootstrap_crl_capabilities SET completed_at=? WHERE deployment_id=? AND token_hash=?",
			nowText, deploymentID.String, hash(token)); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_completion_failed"})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_audit_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, response{"status": "accepted", "event_id": event.EventID,
		"receipt_id": event.EventID, "duplicate": false, "recorded_at": nowText})
}
