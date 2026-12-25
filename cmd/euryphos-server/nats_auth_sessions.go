//go:build linux

package main

import (
	"context"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/natsauth"
)

const maxNATSAuthenticatedSessionRecords = 250000

// registerNATSAuthenticatedSession revalidates a certificate against the current
// protected issuer/CRL and device/Master identity before the session is stored.
// The auth-callout response is not returned to NATS unless this operation succeeds.
func (s *Server) registerNATSAuthenticatedSession(ctx context.Context, session natsauth.CertificateSession) error {
	if s == nil || s.db == nil || ctx == nil {
		return errors.New("NATS certificate-session registry is unavailable")
	}
	if err := session.Validate(); err != nil {
		return fmt.Errorf("validate NATS certificate-session binding: %w", err)
	}
	if err := s.validateNATSAuthenticatedSession(ctx, session); err != nil {
		return fmt.Errorf("current identity/CRL revalidation before NATS session registration: %w", err)
	}
	if err := persistNATSAuthenticatedSession(ctx, s.db, session, s.serverNowUTC()); err != nil {
		return err
	}
	// Re-read the protected CRL and canonical identity after committing the
	// record. If revocation won a race with registration, delete the record and
	// deny this authorization response before NATS is allowed to connect.
	if err := s.validateNATSAuthenticatedSession(ctx, session); err != nil {
		deleteErr := deleteNATSAuthenticatedSession(ctx, s.db, session.BrokerServerID, session.ConnectionID)
		if deleteErr != nil {
			return fmt.Errorf("session was no longer authorized after durable registration (%v); remove raced registry row: %w", err, deleteErr)
		}
		return fmt.Errorf("session was revoked or identity changed during registration: %w", err)
	}
	return nil
}

func (s *Server) validateNATSAuthenticatedSession(ctx context.Context, session natsauth.CertificateSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	chain := session.VerifiedChain
	switch session.IdentityType {
	case natsauth.CertificateIdentityMaster:
		if len(chain) == 0 || len(chain[0].URIs) != 1 || chain[0].URIs[0] == nil ||
			chain[0].URIs[0].String() != session.IdentityID {
			return errors.New("registered Master session identity does not match the verified certificate")
		}
		return s.authenticateNATSMaster(ctx, chain)
	case natsauth.CertificateIdentityControl:
		if len(chain) == 0 || len(chain[0].URIs) != 1 || chain[0].URIs[0] == nil ||
			chain[0].URIs[0].String() != session.IdentityID || !natsauth.HasNATSControlServiceIdentity(chain[0]) {
			return errors.New("registered broker-control session identity does not match the verified certificate")
		}
		return s.authenticateNATSControl(ctx, chain)
	case natsauth.CertificateIdentityDevice:
		deviceID, err := endpointDeviceIDFromCertificate(chain[0])
		if err != nil || deviceID != session.IdentityID {
			return errors.New("registered device session identity does not match the verified certificate")
		}
		authenticatedID, err := s.authenticateNATSDevice(ctx, chain)
		if err != nil {
			return err
		}
		if authenticatedID != session.IdentityID {
			return errors.New("device identity changed during NATS session registration")
		}
		return nil
	default:
		return errors.New("unsupported certificate identity in NATS session registry")
	}
}

// pemCertificateForSession converts a verified leaf certificate to the exact PEM
// representation expected by the protected CRL validator.
func pemCertificateForSession(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// persistNATSAuthenticatedSession stores only non-secret connection and
// certificate metadata. Raw certificates, private keys and live JWTs are not
// retained. The uint64 broker connection ID is decimal text so SQLite's signed
// INTEGER representation cannot truncate it.
func persistNATSAuthenticatedSession(
	ctx context.Context,
	db *sql.DB,
	session natsauth.CertificateSession,
	now time.Time,
) error {
	if ctx == nil || db == nil {
		return errors.New("NATS certificate-session database and context are required")
	}
	if err := session.Validate(); err != nil {
		return fmt.Errorf("validate NATS certificate-session record: %w", err)
	}
	if now.IsZero() || !now.UTC().Before(session.UserJWTExpiresAt) {
		return errors.New("NATS certificate-session record is already expired")
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin NATS certificate-session transaction: %w", err)
	}
	defer tx.Rollback()

	// Expired JWT records can no longer represent authorized broker sessions.
	// Prune them transactionally before enforcing the hard storage ceiling.
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM nats_authenticated_sessions WHERE user_jwt_expires_unix <= ?",
		now.UTC().Unix(),
	); err != nil {
		return fmt.Errorf("prune expired NATS certificate-session records: %w", err)
	}

	connectionID := strconv.FormatUint(session.ConnectionID, 10)
	var existing int
	err = tx.QueryRowContext(ctx,
		"SELECT 1 FROM nats_authenticated_sessions WHERE broker_server_id=? AND connection_id=?",
		session.BrokerServerID, connectionID,
	).Scan(&existing)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("inspect existing NATS certificate-session record: %w", err)
	}
	if errors.Is(err, sql.ErrNoRows) {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM nats_authenticated_sessions").Scan(&count); err != nil {
			return fmt.Errorf("count NATS certificate-session records: %w", err)
		}
		if count >= maxNATSAuthenticatedSessionRecords {
			return errors.New("NATS certificate-session registry reached its configured storage ceiling")
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO nats_authenticated_sessions (
		broker_server_id, connection_id, client_name, identity_type, identity_id,
		certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
		certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(broker_server_id, connection_id) DO UPDATE SET
		client_name=excluded.client_name,
		identity_type=excluded.identity_type,
		identity_id=excluded.identity_id,
		certificate_fingerprint_sha256=excluded.certificate_fingerprint_sha256,
		issuer_fingerprint_sha256=excluded.issuer_fingerprint_sha256,
		certificate_serial_hex=excluded.certificate_serial_hex,
		certificate_not_after_unix=excluded.certificate_not_after_unix,
		user_jwt_expires_unix=excluded.user_jwt_expires_unix,
		authenticated_at_unix=excluded.authenticated_at_unix,
		session_tag=excluded.session_tag,
		created_at=CURRENT_TIMESTAMP`,
		session.BrokerServerID,
		connectionID,
		session.ClientName,
		session.IdentityType,
		session.IdentityID,
		session.CertificateFingerprintSHA256,
		session.IssuerFingerprintSHA256,
		session.CertificateSerialHex,
		session.CertificateNotAfter.UTC().Unix(),
		session.UserJWTExpiresAt.UTC().Unix(),
		session.AuthenticatedAt.UTC().Unix(),
		session.SessionTag,
	)
	if err != nil {
		return fmt.Errorf("persist NATS certificate-session record: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit NATS certificate-session record: %w", err)
	}
	return nil
}


func deleteNATSAuthenticatedSession(ctx context.Context, db *sql.DB, brokerServerID string, connectionID uint64) error {
	if ctx == nil || db == nil || brokerServerID == "" || connectionID == 0 {
		return errors.New("NATS certificate-session deletion requires database, context and exact connection identity")
	}
	result, err := db.ExecContext(ctx,
		"DELETE FROM nats_authenticated_sessions WHERE broker_server_id=? AND connection_id=?",
		brokerServerID, strconv.FormatUint(connectionID, 10),
	)
	if err != nil {
		return fmt.Errorf("delete NATS certificate-session row: %w", err)
	}
	if _, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("verify NATS certificate-session deletion: %w", err)
	}
	return nil
}


func deleteNATSAuthenticatedSessionsFromOtherBrokerGenerations(ctx context.Context, db *sql.DB, currentBrokerServerID string) error {
	if ctx == nil || db == nil || currentBrokerServerID == "" {
		return errors.New("NATS broker-generation cleanup requires context, database, and current broker ID")
	}
	result, err := db.ExecContext(ctx,
		"DELETE FROM nats_authenticated_sessions WHERE broker_server_id<>?",
		currentBrokerServerID,
	)
	if err != nil {
		return fmt.Errorf("delete NATS sessions from previous broker process generations: %w", err)
	}
	if _, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("verify previous broker-generation session cleanup: %w", err)
	}
	return nil
}
