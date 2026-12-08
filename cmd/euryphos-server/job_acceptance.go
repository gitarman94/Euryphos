package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// acceptJob records that the authenticated Agent has durably persisted this
// exact claim in its encrypted local state store. A notification receipt or
// Server-side claim is not sufficient evidence of durable Agent acceptance.
func (s *Server) acceptJob(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.db == nil || r == nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_unavailable"})
		return
	}
	var in struct {
		ClaimID      string    `json:"claim_id"`
		AcceptanceID string    `json:"acceptance_id"`
		AcceptedAt   time.Time `json:"accepted_at"`
	}
	if !decodeJobAcceptance(w, r, &in) {
		return
	}
	if !natsMessageUUIDPattern.MatchString(in.ClaimID) ||
		!natsMessageUUIDPattern.MatchString(in.AcceptanceID) ||
		in.AcceptedAt.IsZero() {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_acceptance"})
		return
	}

	deviceID, jobID := r.PathValue("id"), r.PathValue("job")
	if deviceID == "" || jobID == "" {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_acceptance_identity"})
		return
	}
	acceptedAt := in.AcceptedAt.UTC().Format(time.RFC3339Nano)

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_database_error"})
		return
	}
	defer tx.Rollback()

	var targetStatus, currentClaim, storedAcceptedAt, storedAcceptanceID, deliveryExpiresAt, deliverySignerKeyID, targetError string
	err = tx.QueryRowContext(r.Context(), `SELECT status,COALESCE(claim_id,''),
		COALESCE(accepted_at,''),COALESCE(acceptance_id,''),COALESCE(delivery_expires_at,''),
		COALESCE(delivery_signer_key_id,''),COALESCE(error,'')
		FROM job_targets WHERE job_id=? AND device_id=?`, jobID, deviceID).
		Scan(&targetStatus, &currentClaim, &storedAcceptedAt, &storedAcceptanceID,
			&deliveryExpiresAt, &deliverySignerKeyID, &targetError)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "job_target_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_lookup_failed"})
		return
	}
	if currentClaim != in.ClaimID {
		write(w, http.StatusConflict, response{"error": "stale_job_claim"})
		return
	}
	if deliveryExpiresAt != "" && !agentSupportsSignedDeliveryExpiry(r) {
		write(w, http.StatusUpgradeRequired, response{
			"error": "agent_upgrade_required",
			"required_capability": signedDeliveryExpiryCapability,
		})
		return
	}

	// The Agent persists a stable acceptance ID and timestamp before sending
	// this request. If the reply is lost, the same exact record is safe to
	// submit again, including after the target has advanced to running.
	if storedAcceptanceID != "" {
		if storedAcceptanceID != in.AcceptanceID || storedAcceptedAt != acceptedAt {
			write(w, http.StatusConflict, response{"error": "job_acceptance_already_recorded"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_acceptance_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{
			"status": "already_recorded",
			"acceptance_id": in.AcceptanceID,
			"accepted_at": acceptedAt,
		})
		return
	}
	if targetStatus == "expired" {
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_commit_failed"})
			return
		}
		if targetError == "delivery_signer_revoked" {
			write(w, http.StatusGone, response{"error": "delivery_signer_revoked", "status": "expired"})
		} else {
			write(w, http.StatusGone, response{"error": "delivery_expired", "status": "expired"})
		}
		return
	}
	if deliveryExpiresAt != "" {
		if deliverySignerKeyID == "" {
			write(w, http.StatusInternalServerError, response{"error": "job_delivery_signer_missing"})
			return
		}
		var signerStatus string
		if err := tx.QueryRowContext(r.Context(),
			"SELECT status FROM instruction_signing_keys WHERE key_id=?", deliverySignerKeyID).Scan(&signerStatus); err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_signer_lookup_failed"})
				return
			}
			signerStatus = "revoked"
		}
		if signerStatus != "active" && signerStatus != "retiring" {
			result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
				SET status='expired',error='delivery_signer_revoked',updated_at=CURRENT_TIMESTAMP
				WHERE job_id=? AND device_id=? AND claim_id=? AND status='received'
					AND accepted_at IS NULL AND delivery_signer_key_id=?`,
				jobID, deviceID, in.ClaimID, deliverySignerKeyID)
			if err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_signer_revocation_update_failed"})
				return
			}
			if changed, err := result.RowsAffected(); err != nil || changed != 1 {
				write(w, http.StatusConflict, response{"error": "job_acceptance_claim_changed"})
				return
			}
			if err := auditEvent(r.Context(), tx, r, "device", deviceID,
				"job.delivery.signer_revoked", "expired", "job", jobID,
				map[string]any{"claim_id": in.ClaimID, "signer_key_id": deliverySignerKeyID}); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_signer_revocation_audit_failed"})
				return
			}
			if err := refreshJobAggregatesForExpiredClaims(r.Context(), tx, []string{jobID}); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_aggregation_failed"})
				return
			}
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_signer_revocation_commit_failed"})
				return
			}
			write(w, http.StatusGone, response{"error": "delivery_signer_revoked", "status": "expired"})
			return
		}
	}
	if deliveryExpiresAt != "" {
		serverNow := s.serverNowUTC()
		expiresAt, err := parseStoredDeliveryExpiry(deliveryExpiresAt)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_invalid"})
			return
		}
		if !serverNow.Before(expiresAt) {
			result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
				SET status='expired',error='delivery_expired',updated_at=CURRENT_TIMESTAMP
				WHERE job_id=? AND device_id=? AND claim_id=? AND status='received'
					AND accepted_at IS NULL AND delivery_expires_at=?`,
				jobID, deviceID, in.ClaimID, deliveryExpiresAt)
			if err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_update_failed"})
				return
			}
			changed, err := result.RowsAffected()
			if err != nil || changed != 1 {
				write(w, http.StatusConflict, response{"error": "job_acceptance_claim_changed"})
				return
			}
			if err := auditEvent(r.Context(), tx, r, "device", deviceID,
				"job.delivery.expired", "expired", "job", jobID,
				map[string]any{"claim_id": in.ClaimID, "delivery_expires_at": deliveryExpiresAt, "server_rejected_at": serverNow.Format(time.RFC3339Nano)}); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_audit_failed"})
				return
			}
			if err := refreshJobAggregatesForExpiredClaims(r.Context(), tx, []string{jobID}); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_aggregation_failed"})
				return
			}
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_commit_failed"})
				return
			}
			write(w, http.StatusGone, response{"error": "delivery_expired", "status": "expired"})
			return
		}
	}

	if targetStatus != "received" {
		write(w, http.StatusConflict, response{"error": "job_target_not_receivable", "status": targetStatus})
		return
	}

	result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
		SET accepted_at=?,acceptance_id=?,acceptance_recorded_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP
		WHERE job_id=? AND device_id=? AND claim_id=? AND status='received' AND accepted_at IS NULL`,
		acceptedAt, in.AcceptanceID, jobID, deviceID, in.ClaimID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_record_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		write(w, http.StatusConflict, response{"error": "job_acceptance_claim_changed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", deviceID,
		"job.execution.accepted", "accepted", "job", jobID,
		map[string]any{"claim_id": in.ClaimID, "acceptance_id": in.AcceptanceID, "agent_accepted_at": acceptedAt}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_acceptance_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"status": "accepted",
		"acceptance_id": in.AcceptanceID,
		"accepted_at": acceptedAt,
	})
}

func decodeJobAcceptance(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	defer r.Body.Close()
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_acceptance_json"})
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_acceptance_json"})
		return false
	}
	return true
}
