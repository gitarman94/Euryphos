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
func (s *Server) verifyInitialSetupPKICRLBootstrapProof(input initialSetupPKICRLBootstrapRequest, now time.Time) error {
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
	if err := pki.VerifySetupBootstrapProofAt(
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
func validatePendingInitialSetupPKIAuditReceipts(
	tx *sql.Tx,
	operationID, deploymentID, masterNodeID, targetHost, hostKeyFingerprint string,
) (started bool, completed bool, err error) {
	rows, err := tx.Query("SELECT event_id,phase,payload_json,actor_id,deployment_id,master_node_id FROM setup_pki_audit_receipts WHERE operation_id=? ORDER BY recorded_at,event_id", operationID)
	if err != nil {
		return false, false, err
	}
	defer rows.Close()
	events := make(map[string]maintenancePKIAuditEvent, 2)
	for rows.Next() {
		var storedEventID, phase, payload, actorID, receiptDeploymentID, receiptMasterNodeID string
		if err := rows.Scan(&storedEventID, &phase, &payload, &actorID, &receiptDeploymentID, &receiptMasterNodeID); err != nil {
			return false, false, err
		}
		if len(events) >= 3 || actorID != "initial-setup" ||
			receiptDeploymentID != deploymentID || receiptMasterNodeID != masterNodeID {
			return false, false, errors.New("initial Setup CRL audit receipt lifecycle is not eligible for same-operation reauthorization")
		}
		if _, duplicatePhase := events[phase]; duplicatePhase {
			return false, false, errors.New("initial Setup CRL audit contains a duplicate receipt phase")
		}
		var event maintenancePKIAuditEvent
		decoder := json.NewDecoder(strings.NewReader(payload))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&event); err != nil || decoder.Decode(new(any)) != io.EOF ||
			validateMaintenancePKIAuditEvent(event) != nil || event.Phase != phase ||
			event.EventID != storedEventID || event.OperationID != operationID || event.Action != "crl.initialization" ||
			event.TargetHost != targetHost || event.HostKeyFingerprint != hostKeyFingerprint ||
			event.PriorCRLNumber != "0" {
			return false, false, errors.New("initial Setup CRL audit receipt binding is invalid")
		}
		events[phase] = event
	}
	if err := rows.Err(); err != nil {
		return false, false, err
	}
	if len(events) == 0 {
		return false, false, nil
	}
	startEvent, ok := events["started"]
	if !ok || startEvent.Outcome != "started" || startEvent.ResultCRLNumber != "" {
		return false, false, errors.New("initial Setup CRL audit is missing its exact started receipt")
	}
	started = true
	if len(events) == 1 {
		return started, false, nil
	}
	if len(events) < 2 || len(events) > 3 {
		return false, false, errors.New("initial Setup CRL audit has an unsupported receipt count")
	}
	resultEvent, hasResult := events["result"]
	reconciledEvent, hasReconciled := events["reconciled"]
	if hasResult && (resultEvent.Outcome != "unknown" && resultEvent.Outcome != "success" ||
		resultEvent.Outcome == "unknown" && resultEvent.ResultCRLNumber != "" ||
		resultEvent.Outcome == "success" && !validMaintenancePKIAuditPositiveDecimal(resultEvent.ResultCRLNumber, false)) ||
		hasReconciled && (reconciledEvent.Outcome != "success" ||
			!validMaintenancePKIAuditPositiveDecimal(reconciledEvent.ResultCRLNumber, false)) ||
		!hasResult && !hasReconciled {
		return false, false, errors.New("initial Setup CRL audit result receipt is not eligible for reauthorization")
	}
	if hasResult && hasReconciled && (len(events) != 3 || resultEvent.Outcome != "unknown") {
		return false, false, errors.New("initial Setup CRL reconciliation is not preceded by an unknown result")
	}
	if hasResult && !hasReconciled && len(events) != 2 ||
		!hasResult && hasReconciled && len(events) != 2 {
		return false, false, errors.New("initial Setup CRL audit receipt phases are incomplete")
	}
	result := resultEvent
	if hasReconciled {
		result = reconciledEvent
	}
	if !sameMaintenancePKIAuditOperation(startEvent, result) ||
		hasResult && hasReconciled && !sameMaintenancePKIAuditOperation(startEvent, resultEvent) {
		return false, false, errors.New("initial Setup CRL audit result is not bound to its started operation")
	}
	completed = result.Outcome == "success"
	return started, completed, nil
}

// createInitialSetupPKICRLBootstrapCapability issues or reauthorizes one
// narrowly scoped capability. Reauthorization requires a fresh root-helper
// proof and the exact original operation, deployment, target and SSH key.
func (s *Server) createInitialSetupPKICRLBootstrapCapability(w http.ResponseWriter, r *http.Request) {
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
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&users); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
		return
	}

	now := time.Now().UTC()
	var priorOperationID, priorTargetHost, priorHostKeyFingerprint, priorCreated, priorExpires, priorTokenHash, priorMasterNodeID string
	var priorCompleted sql.NullString
	err = tx.QueryRowContext(r.Context(), "SELECT operation_id,target_host,host_key_fingerprint,created_at,token_hash,expires_at,completed_at,master_node_id FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?",
		manifest.DeploymentID).Scan(&priorOperationID, &priorTargetHost, &priorHostKeyFingerprint, &priorCreated, &priorTokenHash, &priorExpires, &priorCompleted, &priorMasterNodeID)
	createdAt := now.Format(time.RFC3339Nano)
	reauthorized := false
	replayOnly := false
	priorReceipts := false
	if err == nil {
		if priorOperationID != input.OperationID || priorTargetHost != input.TargetHost ||
			priorHostKeyFingerprint != input.HostKeyFingerprint || priorMasterNodeID != manifest.MasterNodeID {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_operation_requires_reconciliation"})
			return
		}
		if _, parseErr := time.Parse(time.RFC3339Nano, priorCreated); parseErr != nil {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_state_invalid"})
			return
		}
		createdAt = priorCreated
		started, terminal, lifecycleErr := validatePendingInitialSetupPKIAuditReceipts(
			tx, priorOperationID, manifest.DeploymentID, manifest.MasterNodeID,
			priorTargetHost, priorHostKeyFingerprint,
		)
		if lifecycleErr != nil {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_operation_requires_reconciliation"})
			return
		}
		priorReceipts = started
		if priorCompleted.Valid && priorCompleted.String != "" {
			if !terminal {
				write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_state_invalid"})
				return
			}
			replayOnly = true
		} else if terminal {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_state_invalid"})
			return
		}
		priorExpiry, parseErr := time.Parse(time.RFC3339Nano, priorExpires)
		if !priorReceipts && !replayOnly && parseErr == nil && now.Before(priorExpiry) &&
			priorTokenHash == hash(input.ProofToken) {
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_commit_failed"})
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			write(w, http.StatusOK, response{
				"status": "issued", "token": input.ProofToken, "operation_id": input.OperationID,
				"deployment_id": manifest.DeploymentID, "master_node_id": manifest.MasterNodeID,
				"created_at": priorCreated, "expires_at": priorExpires, "duplicate": true,
			})
			return
		}
		if priorTokenHash == hash(input.ProofToken) {
			write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_fresh_proof_required"})
			return
		}
		reauthorized = true
		if users != 0 && !replayOnly {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_requires_no_administrator"})
			return
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
		return
	} else if users != 0 {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_requires_no_administrator"})
		return
	}

	// This read-only root proof must be newly issued for same-operation
	// recovery. Its digest is the only proof material ever retained by Master.
	if err := s.verifyInitialSetupPKICRLBootstrapProof(input, now); err != nil {
		write(w, http.StatusUnauthorized, response{"error": "initial_setup_pki_proof_unavailable"})
		return
	}
	expiresText := now.Add(initialSetupPKICRLBootstrapTTL).Format(time.RFC3339Nano)
	if reauthorized {
		result, err := tx.ExecContext(r.Context(), "UPDATE setup_pki_bootstrap_crl_capabilities SET token_hash=?,expires_at=? WHERE deployment_id=? AND operation_id=? AND target_host=? AND host_key_fingerprint=?",
			hash(input.ProofToken), expiresText, manifest.DeploymentID, input.OperationID, input.TargetHost, input.HostKeyFingerprint)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_unavailable"})
			return
		}
		changed, err := result.RowsAffected()
		if err != nil || changed != 1 {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_conflict"})
			return
		}
	} else {
		if _, err := tx.ExecContext(r.Context(), "INSERT INTO setup_pki_bootstrap_crl_capabilities "+
			"(deployment_id,token_hash,operation_id,master_node_id,target_host,host_key_fingerprint,created_at,expires_at) "+
			"VALUES(?,?,?,?,?,?,?,?)",
			manifest.DeploymentID, hash(input.ProofToken), input.OperationID, manifest.MasterNodeID,
			input.TargetHost, input.HostKeyFingerprint, createdAt, expiresText); err != nil {
			write(w, http.StatusConflict, response{"error": "initial_setup_pki_capability_conflict"})
			return
		}
	}
	eventType := "maintenance.setup.initial_pki_crl_capability.issued"
	if reauthorized {
		eventType = "maintenance.setup.initial_pki_crl_capability.reauthorized"
	}
	if err := auditEvent(r.Context(), tx, r, "bootstrap", "initial-setup",
		eventType, "success", "deployment", manifest.DeploymentID,
		map[string]any{
			"operation_id": input.OperationID, "master_node_id": manifest.MasterNodeID,
			"target_host": input.TargetHost, "host_key_fingerprint": input.HostKeyFingerprint,
			"expires_at": expiresText, "scope": "initial_crl_initialization_only",
			"reauthorized": reauthorized, "replay_only": replayOnly, "prior_audit_receipts": priorReceipts,
		}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "initial_setup_pki_capability_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	statusCode := http.StatusCreated
	if reauthorized {
		statusCode = http.StatusOK
	}
	write(w, statusCode, response{
		"status": "issued", "token": input.ProofToken, "operation_id": input.OperationID,
		"deployment_id": manifest.DeploymentID, "master_node_id": manifest.MasterNodeID,
		"created_at": createdAt, "expires_at": expiresText, "duplicate": false,
		"reauthorized": reauthorized, "replay_only": replayOnly,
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
	// Exact receipt replay is read-only and remains permitted after the first
	// administrator is created. The administrator gate below still blocks all
	// new receipt phases and any change to the central audit lifecycle.
	var users int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&users); err != nil || users != 0 {
		write(w, http.StatusConflict, response{"error": "initial_setup_pki_audit_requires_no_administrator"})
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
