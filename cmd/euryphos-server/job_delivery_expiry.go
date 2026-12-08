package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/signing"
)

const signedDeliveryExpiryCapability = "signed-delivery-expiry-v1"
const agentCapabilitiesHeader = "X-Euryphos-Agent-Capabilities"

type deviceMTLSAuthenticatedDeviceIDKey struct{}

func deviceMTLSAuthenticatedDeviceID(r *http.Request) string {
	if r == nil {
		return ""
	}
	deviceID, _ := r.Context().Value(deviceMTLSAuthenticatedDeviceIDKey{}).(string)
	if deviceID == "" || deviceID != r.PathValue("id") {
		return ""
	}
	return deviceID
}

func agentSupportsSignedDeliveryExpiry(r *http.Request) bool {
	if deviceMTLSAuthenticatedDeviceID(r) == "" {
		return false
	}
	for _, capability := range strings.Split(r.Header.Get(agentCapabilitiesHeader), ",") {
		if strings.TrimSpace(capability) == signedDeliveryExpiryCapability {
			return true
		}
	}
	return false
}

func (s *Server) requireSignedDeliveryCapability(w http.ResponseWriter, r *http.Request) bool {
	if !agentSupportsSignedDeliveryExpiry(r) {
		write(w, http.StatusUpgradeRequired, response{
			"error": "agent_upgrade_required",
			"required_capability": signedDeliveryExpiryCapability,
			"message": "This Server has delivery expiry enabled; use an Agent with the signed delivery expiry capability over device mTLS.",
		})
		return false
	}
	return true
}

func (s *Server) signClaimDeliveryExpiry(ctx context.Context, tx *sql.Tx,
	deviceID, jobID, claimID string, expiresAt time.Time) (signedInstructionExpiry, error) {
	manifest := signing.InstructionExpiryManifest{
		Version: 1,
		DeviceID: deviceID,
		JobID: jobID,
		ClaimID: claimID,
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339Nano),
	}
	if s != nil && s.testInstructionExpirySigner != nil {
		return s.testInstructionExpirySigner(ctx, tx, manifest)
	}
	return signActiveInstructionExpiryWithTx(ctx, tx, manifest)
}

// expireUnacceptedDeliveryClaims retires only unaccepted deliveries whose
// Server-issued absolute deadline has elapsed. A durable acceptance always
// wins over delivery expiry and is never changed by this recovery path.
func expireUnacceptedDeliveryClaims(ctx context.Context, tx *sql.Tx, r *http.Request,
	deviceID string, now time.Time) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT job_id,COALESCE(claim_id,''),delivery_expires_at
		FROM job_targets
		WHERE device_id=? AND status='received' AND accepted_at IS NULL
			AND delivery_expires_at IS NOT NULL
		ORDER BY delivery_expires_at,job_id`, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list unaccepted delivery claims with expiry: %w", err)
	}
	type expiredClaim struct{ jobID, claimID, expiresAt, errorCode, eventType string }
	expired := make([]expiredClaim, 0)
	for rows.Next() {
		var item expiredClaim
		if err := rows.Scan(&item.jobID, &item.claimID, &item.expiresAt); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read unaccepted delivery claim expiry: %w", err)
		}
		expiresAt, parseErr := parseStoredDeliveryExpiry(item.expiresAt)
		switch {
		case parseErr != nil:
			item.errorCode = "delivery_expiry_invalid"
			item.eventType = "job.delivery.expiry_invalid"
		case !now.UTC().Before(expiresAt):
			item.errorCode = "delivery_expired"
			item.eventType = "job.delivery.expired"
		default:
			continue
		}
		expired = append(expired, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate unaccepted delivery claim expiries: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close unaccepted delivery claim rows: %w", err)
	}

	jobIDs := make([]string, 0, len(expired))
	nowText := now.UTC().Format(time.RFC3339Nano)
	for _, item := range expired {
		result, err := tx.ExecContext(ctx, `UPDATE job_targets
			SET status='expired',error=?,updated_at=CURRENT_TIMESTAMP
			WHERE job_id=? AND device_id=? AND claim_id=? AND status='received'
				AND accepted_at IS NULL AND delivery_expires_at=?`,
			item.errorCode, item.jobID, deviceID, item.claimID, item.expiresAt)
		if err != nil {
			return nil, fmt.Errorf("mark delivery claim expired: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("inspect expired delivery claim update: %w", err)
		}
		if changed == 0 {
			continue
		}
		outcome := "expired"
		if item.errorCode == "delivery_expiry_invalid" {
			outcome = "invalid"
		}
		if err := auditEvent(ctx, tx, r, "system", "delivery-expiry",
			item.eventType, outcome, "job", item.jobID,
			map[string]any{"device_id": deviceID, "claim_id": item.claimID,
				"delivery_expires_at": item.expiresAt, "server_checked_at": nowText}); err != nil {
			return nil, fmt.Errorf("audit expired delivery claim: %w", err)
		}
		jobIDs = append(jobIDs, item.jobID)
	}
	return jobIDs, nil
}

func refreshJobAggregatesForExpiredClaims(ctx context.Context, tx *sql.Tx, jobIDs []string) error {
	for _, jobID := range jobIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status=CASE
			WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('queued','received','running')) THEN
				CASE WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status='running') THEN 'running' ELSE 'queued' END
			WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('failed','cancelled','indeterminate','expired')) THEN 'completed_with_errors'
			ELSE 'completed' END WHERE id=?`, jobID, jobID, jobID, jobID); err != nil {
			return fmt.Errorf("refresh job status after delivery expiry: %w", err)
		}
	}
	return nil
}

func parseStoredDeliveryExpiry(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, errors.New("delivery expiry is empty")
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || expiresAt.UTC().Format(time.RFC3339Nano) != raw {
		return time.Time{}, errors.New("stored delivery expiry is not canonical UTC RFC3339Nano")
	}
	return expiresAt.UTC(), nil
}
