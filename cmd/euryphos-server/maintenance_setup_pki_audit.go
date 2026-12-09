package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	maintenancePKIAuditOperationPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	maintenancePKIAuditFingerprintPattern = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	maintenancePKIAuditSerialPattern = regexp.MustCompile("^[a-fA-F0-9]{1,40}$")
	maintenancePKIAuditUUIDPattern = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")
)

type maintenancePKIAuditEvent struct {
	EventID            string `json:"event_id"`
	OperationID        string `json:"operation_id"`
	Phase              string `json:"phase"`
	Action             string `json:"action"`
	TargetHost         string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	Slot               string `json:"slot,omitempty"`
	DeviceID           string `json:"device_id,omitempty"`
	RotationID         string `json:"rotation_id,omitempty"`
	ReplacementFingerprintSHA256 string `json:"replacement_fingerprint_sha256,omitempty"`
	SerialNumber       string `json:"serial_number,omitempty"`
	FingerprintSHA256  string `json:"fingerprint_sha256,omitempty"`
	ReasonCode         int    `json:"reason_code,omitempty"`
	PriorCRLNumber     string `json:"prior_crl_number"`
	ResultCRLNumber    string `json:"result_crl_number,omitempty"`
	OccurredAt         string `json:"occurred_at"`
	Outcome            string `json:"outcome"`
}

// maintenancePKIAuditEventID returns the stable identifier for a PKI audit event.
func maintenancePKIAuditEventID(operationID, phase string) string {
	sum := sha256.Sum256([]byte(operationID + "\x00" + phase))
	return hex.EncodeToString(sum[:16])
}

// validMaintenancePKIAuditPositiveDecimal validates a positive decimal audit field.
func validMaintenancePKIAuditPositiveDecimal(value string, allowZero bool) bool {
	number, ok := new(big.Int).SetString(value, 10)
	return ok && (number.Sign() > 0 || allowZero && number.Sign() == 0) && len(number.Bytes()) <= 20
}

// validateMaintenancePKIAuditEvent validates a protected PKI audit event before submission.
func validateMaintenancePKIAuditEvent(event maintenancePKIAuditEvent) error {
	if !maintenancePKIAuditOperationPattern.MatchString(event.OperationID) ||
		!maintenancePKIAuditOperationPattern.MatchString(event.EventID) ||
		event.EventID != maintenancePKIAuditEventID(event.OperationID, event.Phase) {
		return errors.New("invalid or non-deterministic PKI audit event identity")
	}
	switch event.Phase {
	case "started":
		if event.Outcome != "started" || event.ResultCRLNumber != "" {
			return errors.New("started PKI audit receipt has an invalid outcome")
		}
	case "result":
		if event.Outcome != "success" && event.Outcome != "failed" && event.Outcome != "unknown" {
			return errors.New("invalid PKI audit result outcome")
		}
	case "reconciled":
		if event.Outcome != "success" && event.Outcome != "failed" {
			return errors.New("invalid PKI audit reconciliation outcome")
		}
	default:
		return errors.New("unsupported PKI audit phase")
	}
	switch event.Action {
	case "certificate.revocation":
		if !validMaintenancePKIAuditSerial(event.SerialNumber) ||
			!maintenancePKIAuditFingerprintPattern.MatchString(event.FingerprintSHA256) ||
			!validMaintenancePKIAuditSlot(event.Slot) ||
			event.ReasonCode < 0 || event.ReasonCode > 10 || event.ReasonCode == 7 || event.ReasonCode == 8 ||
			!validMaintenancePKIAuditPositiveDecimal(event.PriorCRLNumber, false) {
			return errors.New("invalid certificate revocation audit metadata")
		}
		if event.Slot == "endpoint-device" {
			if !maintenancePKIAuditUUIDPattern.MatchString(event.DeviceID) ||
				!maintenancePKIAuditUUIDPattern.MatchString(event.RotationID) ||
				!maintenancePKIAuditFingerprintPattern.MatchString(event.ReplacementFingerprintSHA256) ||
				strings.EqualFold(event.FingerprintSHA256, event.ReplacementFingerprintSHA256) {
				return errors.New("endpoint certificate retirement audit metadata is incomplete")
			}
		} else if event.DeviceID != "" || event.RotationID != "" || event.ReplacementFingerprintSHA256 != "" {
			return errors.New("non-endpoint certificate audit contains endpoint retirement metadata")
		}
	case "crl.initialization":
		if event.Slot != "" || event.SerialNumber != "" || event.FingerprintSHA256 != "" ||
			event.ReasonCode != 0 || event.PriorCRLNumber != "0" {
			return errors.New("invalid CRL initialization audit metadata")
		}
	case "crl.refresh":
		if event.Slot != "" || event.SerialNumber != "" || event.FingerprintSHA256 != "" ||
			event.ReasonCode != 0 || !validMaintenancePKIAuditPositiveDecimal(event.PriorCRLNumber, false) {
			return errors.New("invalid CRL refresh audit metadata")
		}
	default:
		return errors.New("unsupported PKI audit action")
	}
	if event.Outcome == "success" {
		if !validMaintenancePKIAuditPositiveDecimal(event.ResultCRLNumber, false) ||
			!maintenancePKIAuditCRLResultValid(event.Action, event.PriorCRLNumber, event.ResultCRLNumber) {
			return errors.New("successful PKI audit receipt has an invalid result CRL number")
		}
	} else if event.ResultCRLNumber != "" {
		return errors.New("unsuccessful PKI audit receipt cannot claim a result CRL number")
	}
	if event.TargetHost == "" || len(event.TargetHost) > 253 ||
		!strings.HasPrefix(event.HostKeyFingerprint, "SHA256:") || len(event.HostKeyFingerprint) > 128 {
		return errors.New("invalid PKI audit target binding")
	}
	occurred, err := time.Parse(time.RFC3339Nano, event.OccurredAt)
	if err != nil || occurred.IsZero() {
		return errors.New("invalid PKI audit occurrence timestamp")
	}
	return nil
}

// validMaintenancePKIAuditSerial validates a certificate serial number in audit data.
func validMaintenancePKIAuditSerial(value string) bool {
	if !maintenancePKIAuditSerialPattern.MatchString(value) {
		return false
	}
	number, ok := new(big.Int).SetString(value, 16)
	return ok && number.Sign() > 0 && len(number.Bytes()) <= 20
}

// validMaintenancePKIAuditSlot validates a protected certificate slot name.
func validMaintenancePKIAuditSlot(value string) bool {
	switch value {
	case "master-browser", "master-nats-client", "nats-server", "nats-cluster-client", "endpoint-device":
		return true
	default:
		return false
	}
}

// maintenancePKIAuditCRLResultValid checks whether a recorded CRL operation result is valid.
func maintenancePKIAuditCRLResultValid(action, prior, result string) bool {
	if action == "crl.initialization" {
		return result == "1"
	}
	before, okBefore := new(big.Int).SetString(prior, 10)
	after, okAfter := new(big.Int).SetString(result, 10)
	return okBefore && okAfter && after.Cmp(before) > 0
}

// sameMaintenancePKIAuditOperation checks whether two audit records describe the same operation.
func sameMaintenancePKIAuditOperation(start maintenancePKIAuditEvent, next maintenancePKIAuditEvent) bool {
	return start.OperationID == next.OperationID &&
		start.Action == next.Action &&
		start.TargetHost == next.TargetHost &&
		start.HostKeyFingerprint == next.HostKeyFingerprint &&
		start.Slot == next.Slot &&
		start.DeviceID == next.DeviceID &&
		start.RotationID == next.RotationID &&
		strings.EqualFold(start.ReplacementFingerprintSHA256, next.ReplacementFingerprintSHA256) &&
		strings.EqualFold(start.SerialNumber, next.SerialNumber) &&
		strings.EqualFold(start.FingerprintSHA256, next.FingerprintSHA256) &&
		start.ReasonCode == next.ReasonCode &&
		start.PriorCRLNumber == next.PriorCRLNumber
}

// submitMaintenancePKIAudit submits a validated PKI audit record to the Server.
func (s *Server) submitMaintenancePKIAudit(w http.ResponseWriter, r *http.Request) {
	if !loopbackRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_pki_audit_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_audit_unavailable"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_audit_unavailable"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 16<<10+1))
	if err != nil || len(body) > 16<<10 {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_audit_receipt"})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var event maintenancePKIAuditEvent
	if err := decoder.Decode(&event); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_audit_receipt"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_audit_receipt"})
		return
	}
	if err := validateMaintenancePKIAuditEvent(event); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_audit_receipt"})
		return
	}
	payload, err := json.Marshal(event)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_setup_pki_audit_receipt"})
		return
	}

	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_unavailable"})
		return
	}
	defer tx.Rollback()

	var actorID, deploymentID, masterNodeID, capabilityCreated, capabilityExpires string
	err = tx.QueryRowContext(r.Context(), `SELECT created_by,deployment_id,master_node_id,created_at,expires_at
		FROM setup_pki_audit_capabilities WHERE token_hash=? AND revoked_at IS NULL`, hash(token)).
		Scan(&actorID, &deploymentID, &masterNodeID, &capabilityCreated, &capabilityExpires)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_audit_unavailable"})
		return
	}
	expires, err := time.Parse(time.RFC3339Nano, capabilityExpires)
	created, createdErr := time.Parse(time.RFC3339Nano, capabilityCreated)
	if err != nil || createdErr != nil || !now.Before(expires) ||
		!timeParseWithinAuditCapability(event.OccurredAt, created, now) {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_audit_unavailable"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID || manifest.MasterNodeID != masterNodeID {
		write(w, http.StatusConflict, response{"error": "setup_pki_audit_deployment_mismatch"})
		return
	}

	var priorPayload, priorRecordedAt, priorActorID, priorDeploymentID, priorMasterNodeID string
	err = tx.QueryRowContext(r.Context(), `SELECT payload_json,recorded_at,actor_id,deployment_id,master_node_id
		FROM setup_pki_audit_receipts WHERE event_id=?`, event.EventID).
		Scan(&priorPayload, &priorRecordedAt, &priorActorID, &priorDeploymentID, &priorMasterNodeID)
	if err == nil {
		if priorPayload != string(payload) || priorActorID != actorID ||
			priorDeploymentID != deploymentID || priorMasterNodeID != masterNodeID {
			write(w, http.StatusConflict, response{"error": "setup_pki_audit_replay_conflict"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_commit_failed"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		write(w, http.StatusOK, response{"status": "accepted", "event_id": event.EventID,
			"receipt_id": event.EventID, "duplicate": true, "recorded_at": priorRecordedAt})
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_lookup_failed"})
		return
	}
	var phaseExists int
	err = tx.QueryRowContext(r.Context(), "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=? AND phase=?",
		event.OperationID, event.Phase).Scan(&phaseExists)
	if err != nil || phaseExists != 0 {
		write(w, http.StatusConflict, response{"error": "setup_pki_audit_phase_replay"})
		return
	}

	if event.Phase == "started" {
		var existing int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=?", event.OperationID).Scan(&existing); err != nil || existing != 0 {
			write(w, http.StatusConflict, response{"error": "setup_pki_audit_operation_already_started"})
			return
		}
	} else {
		var startPayload, startActorID, startDeploymentID, startMasterNodeID string
		err := tx.QueryRowContext(r.Context(), `SELECT payload_json,actor_id,deployment_id,master_node_id
			FROM setup_pki_audit_receipts WHERE operation_id=? AND phase='started'`, event.OperationID).
			Scan(&startPayload, &startActorID, &startDeploymentID, &startMasterNodeID)
		if err != nil {
			write(w, http.StatusConflict, response{"error": "setup_pki_audit_start_receipt_required"})
			return
		}
		var startEvent maintenancePKIAuditEvent
		if json.Unmarshal([]byte(startPayload), &startEvent) != nil || !sameMaintenancePKIAuditOperation(startEvent, event) ||
			startActorID != actorID || startDeploymentID != deploymentID || startMasterNodeID != masterNodeID {
			write(w, http.StatusConflict, response{"error": "setup_pki_audit_operation_binding_mismatch"})
			return
		}
		if event.Phase == "reconciled" {
			var priorOutcome string
			err := tx.QueryRowContext(r.Context(), "SELECT outcome FROM setup_pki_audit_receipts WHERE operation_id=? AND phase='result'", event.OperationID).Scan(&priorOutcome)
			if err == nil && priorOutcome != "unknown" {
				write(w, http.StatusConflict, response{"error": "setup_pki_audit_reconciliation_not_permitted"})
				return
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_lookup_failed"})
				return
			}
		}
	}
	if event.Phase == "reconciled" && event.Outcome == "success" && event.ResultCRLNumber == "" {
		write(w, http.StatusBadRequest, response{"error": "setup_pki_audit_reconciliation_missing_result"})
		return
	}

	recordedAt := nowText
	_, err = tx.ExecContext(r.Context(), `INSERT INTO setup_pki_audit_receipts
		(event_id,operation_id,phase,action,actor_id,deployment_id,master_node_id,target_host,host_key_fingerprint,
		 slot,serial_number,fingerprint_sha256,reason_code,prior_crl_number,result_crl_number,occurred_at,recorded_at,outcome,payload_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		event.EventID, event.OperationID, event.Phase, event.Action, actorID, deploymentID, masterNodeID,
		event.TargetHost, event.HostKeyFingerprint, event.Slot, strings.ToUpper(event.SerialNumber),
		strings.ToUpper(event.FingerprintSHA256), event.ReasonCode, event.PriorCRLNumber, event.ResultCRLNumber,
		event.OccurredAt, recordedAt, event.Outcome, string(payload))
	if err != nil {
		write(w, http.StatusConflict, response{"error": "setup_pki_audit_receipt_conflict"})
		return
	}
	eventType := "maintenance.setup.pki." + strings.ReplaceAll(event.Action, ".", "_") + "." + event.Phase
	details := map[string]any{
		"operation_id": event.OperationID, "event_id": event.EventID, "phase": event.Phase, "action": event.Action,
		"master_node_id": masterNodeID, "target_host": event.TargetHost,
		"host_key_fingerprint": event.HostKeyFingerprint, "slot": event.Slot,
		"serial_number": strings.ToUpper(event.SerialNumber), "fingerprint_sha256": strings.ToUpper(event.FingerprintSHA256),
		"device_id": event.DeviceID, "rotation_id": event.RotationID,
		"replacement_fingerprint_sha256": strings.ToUpper(event.ReplacementFingerprintSHA256),
		"reason_code": event.ReasonCode, "prior_crl_number": event.PriorCRLNumber,
		"result_crl_number": event.ResultCRLNumber, "occurred_at": event.OccurredAt,
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, eventType, event.Outcome,
		"deployment", deploymentID, details); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_pki_audit_commit_failed"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, response{"status": "accepted", "event_id": event.EventID,
		"receipt_id": event.EventID, "duplicate": false, "recorded_at": recordedAt})
}

// timeParseWithinAuditCapability parses a timestamp within the allowed audit time window.
func timeParseWithinAuditCapability(value string, created, now time.Time) bool {
	occurred, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || occurred.Before(created.Add(-5*time.Minute)) || occurred.After(now.Add(5*time.Minute)) {
		return false
	}
	return true
}
