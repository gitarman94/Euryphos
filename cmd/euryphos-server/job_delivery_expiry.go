package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// expireUnacceptedDeliveryClaims expires unaccepted deliveries past the Server deadline.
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

// refreshJobAggregatesForExpiredClaims recalculates job status after delivery claims expire.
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

// parseStoredDeliveryExpiry parses and validates a stored UTC delivery deadline.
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
