//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"golang.org/x/sys/unix"
)

const (
	natsCRLReconcileInterval = 2 * time.Second
	natsCRLSessionKickBatch  = 256
	natsCRLKickTimeout       = 2 * time.Second
	// Keep an auth-callout record briefly while NATS completes client registration.
	natsCRLClientRegistrationGrace = 10 * time.Second
)

var errNATSClientNotYetRegistered = errors.New("NATS client connection is not active yet")

type registeredNATSRevocationSession struct {
	BrokerServerID          string
	ConnectionID            uint64
	IssuerFingerprintSHA256 string
	CertificateSerialHex    string
	AuthenticatedAtUnix      int64
}

type natsKickClientRequest struct {
	CID uint64 `json:"cid"`
}

type natsServerAPIError struct {
	Code        int    `json:"code"`
	Description string `json:"description"`
}

type natsServerAPIResponse struct {
	Error *natsServerAPIError `json:"error"`
}

// shouldKickNATSAuthenticatedSession binds a KICK to the exact NATS process
// that issued the recorded CID. NATS v2.15.3 generates a new server NKey at
// process start and allocates CIDs within that process, so a restart changes
// the server ID and makes every old (server ID, CID) pair ineligible.
func shouldKickNATSAuthenticatedSession(currentBrokerServerID, recordedBrokerServerID string) bool {
	return nkeys.IsValidPublicServerKey(currentBrokerServerID) &&
		nkeys.IsValidPublicServerKey(recordedBrokerServerID) &&
		currentBrokerServerID == recordedBrokerServerID
}

// startNATSCRLSessionWatcher installs the directory watch before its initial
// scan. Events are generated for atomic rename into the fixed CRL filename.
func (s *Server) startNATSCRLSessionWatcher(ctx context.Context) error {
	if s == nil || ctx == nil {
		return errors.New("NATS CRL session watcher requires a Server and context")
	}
	directory := filepath.Join(pki.SystemPKIRoot, "trust")
	return watchProtectedNATSCRLDirectory(ctx, directory, func(callbackCtx context.Context) error {
		if err := s.reconcileNATSRevokedSessions(callbackCtx); err != nil {
			log.Printf("NATS revoked-session reconciliation is pending: %v", err)
			return err
		}
		return nil
	})
}

// watchProtectedNATSCRLDirectory watches a root-managed directory for atomic
// CRL publication and also rescans periodically to recover after control-link
// outages. An invalid CRL is never translated into a revocation decision.
func watchProtectedNATSCRLDirectory(ctx context.Context, directory string, reconcile func(context.Context) error) error {
	if ctx == nil || reconcile == nil {
		return errors.New("CRL watch context and reconciliation callback are required")
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("inspect protected CRL watch directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("protected CRL watch path is not a real directory")
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return fmt.Errorf("initialize protected CRL filesystem watch: %w", err)
	}
	_, err = unix.InotifyAddWatch(fd, directory,
		unix.IN_MOVED_TO|unix.IN_CLOSE_WRITE|unix.IN_CREATE|unix.IN_ATTRIB|unix.IN_DELETE)
	if err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("watch protected CRL directory: %w", err)
	}

	// Install the watch before the first scan, so a concurrent atomic replace
	// is either visible in the scan or queued as an inotify event.
	if err := reconcile(ctx); err != nil {
		_ = unix.Close(fd)
		return fmt.Errorf("initial protected CRL session reconciliation failed: %w", err)
	}

	go func() {
		defer unix.Close(fd)
		buffer := make([]byte, 64*1024)
		ticker := time.NewTicker(natsCRLReconcileInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
					log.Printf("Periodic NATS CRL session reconciliation failed: %v", err)
				}
			default:
			}

			read, readErr := unix.Read(fd, buffer)
			if readErr != nil {
				if readErr == unix.EAGAIN || readErr == unix.EINTR {
					select {
					case <-ctx.Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
					continue
				}
				if errors.Is(readErr, unix.EBADF) {
					return
				}
				log.Printf("Protected CRL inotify read failed: %v", readErr)
				select {
				case <-ctx.Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
				continue
			}

			offset := 0
			changed := false
			for offset+16 <= read {
				eventLength := int(binary.LittleEndian.Uint32(buffer[offset+12 : offset+16]))
				recordLength := 16 + eventLength
				if recordLength < 16 || offset+recordLength > read {
					changed = true // malformed/truncated event: reconcile defensively
					break
				}
				mask := binary.LittleEndian.Uint32(buffer[offset+4 : offset+8])
				name := ""
				if eventLength > 0 {
					nameBytes := buffer[offset+16 : offset+recordLength]
					for len(nameBytes) > 0 && nameBytes[len(nameBytes)-1] == 0 {
						nameBytes = nameBytes[:len(nameBytes)-1]
					}
					name = string(nameBytes)
				}
				if mask&unix.IN_Q_OVERFLOW != 0 || name == "intermediate.crl.pem" {
					changed = true
				}
				offset += recordLength
			}
			if changed {
				if err := reconcile(ctx); err != nil && !errors.Is(err, context.Canceled) {
					log.Printf("NATS CRL event reconciliation failed: %v", err)
				}
			}
		}
	}()
	return nil
}

// reconcileNATSRevokedSessions uses only the current protected CRL. It never
// interprets retrieval, signature or freshness errors as confirmed revocation.
func (s *Server) reconcileNATSRevokedSessions(ctx context.Context) error {
	if s == nil || s.db == nil || s.natsControlConn == nil {
		return errors.New("NATS control connection and session database are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	store, err := s.masterNATSAuthStore()
	if err != nil {
		return fmt.Errorf("open protected PKI store for CRL reconciliation: %w", err)
	}
	issuerPEM, crlPEM, err := store.ReadCurrentRevocationMaterial()
	if err != nil {
		return fmt.Errorf("read current protected CRL for session reconciliation: %w", err)
	}
	serials, _, err := pki.ListRevokedCertificateSerials(issuerPEM, crlPEM, s.serverNowUTC())
	if err != nil {
		return fmt.Errorf("validate current protected CRL before session reconciliation: %w", err)
	}
	currentBrokerServerID := s.natsControlConn.ConnectedServerId()
	if !nkeys.IsValidPublicServerKey(currentBrokerServerID) {
		return errors.New("NATS broker-control connection has no valid current process ID")
	}
	// This product profile currently has one NATS broker process. A different
	// Server NKey proves the recorded CID belongs to a process that has exited;
	// all of that process's sessions ended with it, so those rows are stale.
	if err := deleteNATSAuthenticatedSessionsFromOtherBrokerGenerations(ctx, s.db, currentBrokerServerID); err != nil {
		return err
	}
	if len(serials) == 0 {
		_, err := s.db.ExecContext(ctx,
			"DELETE FROM nats_authenticated_sessions WHERE user_jwt_expires_unix <= ?",
			s.serverNowUTC().Unix(),
		)
		if err != nil {
			return fmt.Errorf("prune expired NATS session records: %w", err)
		}
		return nil
	}

	issuerBlock, rest := pem.Decode(issuerPEM)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return errors.New("current protected CRL issuer certificate is malformed")
	}
	issuerCertificate, err := x509.ParseCertificate(issuerBlock.Bytes)
	if err != nil {
		return fmt.Errorf("parse current protected CRL issuer certificate: %w", err)
	}
	issuerHash := sha256.Sum256(issuerCertificate.Raw)
	issuerFingerprint := hex.EncodeToString(issuerHash[:])
	revoked := make(map[string]struct{}, len(serials))
	for _, serial := range serials {
		revoked[serial] = struct{}{}
	}

	if _, err := s.db.ExecContext(ctx,
		"DELETE FROM nats_authenticated_sessions WHERE user_jwt_expires_unix <= ?",
		s.serverNowUTC().Unix(),
	); err != nil {
		return fmt.Errorf("prune expired NATS session records: %w", err)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(serials)), ",")
	query := `SELECT broker_server_id, connection_id,
		issuer_fingerprint_sha256, certificate_serial_hex, authenticated_at_unix
		FROM nats_authenticated_sessions
		WHERE issuer_fingerprint_sha256=? AND user_jwt_expires_unix > ?
		AND certificate_serial_hex IN (` + placeholders + `)
		ORDER BY authenticated_at_unix LIMIT ?`
	queryArgs := make([]any, 0, len(serials)+3)
	queryArgs = append(queryArgs, issuerFingerprint, s.serverNowUTC().Unix())
	for _, serial := range serials {
		queryArgs = append(queryArgs, serial)
	}
	queryArgs = append(queryArgs, natsCRLSessionKickBatch)
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return fmt.Errorf("query sessions for confirmed CRL revocation: %w", err)
	}
	var candidates []registeredNATSRevocationSession
	for rows.Next() {
		var session registeredNATSRevocationSession
		var connectionID string
		if err := rows.Scan(&session.BrokerServerID, &connectionID, &session.IssuerFingerprintSHA256, &session.CertificateSerialHex, &session.AuthenticatedAtUnix); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read registered NATS revocation session: %w", err)
		}
		session.ConnectionID, err = strconv.ParseUint(connectionID, 10, 64)
		if err != nil || session.ConnectionID == 0 {
			_ = rows.Close()
			return errors.New("registered NATS session has an invalid decimal connection ID")
		}
		if _, ok := revoked[session.CertificateSerialHex]; ok {
			candidates = append(candidates, session)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate registered NATS revocation sessions: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close registered NATS session query: %w", err)
	}

	var reconciliationErrors []error
	for _, session := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := kickNATSAuthenticatedSession(ctx, s.natsControlConn, session); err != nil {
			if errors.Is(err, errNATSClientNotYetRegistered) {
				// A new auth-callout can precede the broker's client-map insertion.
				// After the bounded grace, 404 means the client is gone; delete the
				// stale row so it cannot starve later KICK candidates.
				if shouldRetryNATSClientNotYetRegistered(session.AuthenticatedAtUnix, s.serverNowUTC()) {
					continue
				}
				if deleteErr := deleteNATSAuthenticatedSession(ctx, s.db, session.BrokerServerID, session.ConnectionID); deleteErr != nil {
					reconciliationErrors = append(reconciliationErrors, fmt.Errorf("delete stale NATS session after broker confirmed it is absent: %w", deleteErr))
				}
				continue
			}
			reconciliationErrors = append(reconciliationErrors, err)
			continue
		}
		if err := deleteNATSAuthenticatedSession(ctx, s.db, session.BrokerServerID, session.ConnectionID); err != nil {
			reconciliationErrors = append(reconciliationErrors, err)
		}
	}
	return errors.Join(reconciliationErrors...)
}

func isNATSClientNotYetRegistered(response natsServerAPIResponse) bool {
	return response.Error != nil &&
		response.Error.Code == 500 &&
		response.Error.Description == "no such client or leafnode id"
}

func shouldRetryNATSClientNotYetRegistered(authenticatedAtUnix int64, now time.Time) bool {
	if authenticatedAtUnix <= 0 || now.IsZero() {
		return true
	}
	return now.UTC().Unix()-authenticatedAtUnix < int64(natsCRLClientRegistrationGrace/time.Second)
}

func kickNATSAuthenticatedSession(ctx context.Context, connection *nats.Conn, session registeredNATSRevocationSession) error {
	if ctx == nil || connection == nil {
		return errors.New("NATS KICK requires a control connection and context")
	}
	if !connection.IsConnected() {
		return errors.New("NATS broker-control connection is not connected")
	}
	currentServerID := connection.ConnectedServerId()
	if !shouldKickNATSAuthenticatedSession(currentServerID, session.BrokerServerID) {
		return fmt.Errorf("refusing KICK for stale or different broker generation %q (connected broker %q)",
			session.BrokerServerID, currentServerID)
	}
	if session.ConnectionID == 0 || session.CertificateSerialHex == "" {
		return errors.New("NATS KICK session identity is incomplete")
	}
	payload, err := json.Marshal(natsKickClientRequest{CID: session.ConnectionID})
	if err != nil {
		return fmt.Errorf("encode NATS KICK request: %w", err)
	}
	subject := "$SYS.REQ.SERVER." + session.BrokerServerID + ".KICK"
	if err := ctx.Err(); err != nil {
		return err
	}
	response, err := connection.Request(subject, payload, natsCRLKickTimeout)
	if err != nil {
		return fmt.Errorf("request targeted NATS broker KICK for connection %d on %s: %w", session.ConnectionID, session.BrokerServerID, err)
	}
	var result natsServerAPIResponse
	if len(response.Data) > 0 {
		if err := json.Unmarshal(response.Data, &result); err != nil {
			return fmt.Errorf("decode targeted NATS broker KICK response: %w", err)
		}
	}
	if result.Error != nil {
		if isNATSClientNotYetRegistered(result) {
			return errNATSClientNotYetRegistered
		}
		return fmt.Errorf("NATS broker refused KICK for connection %d: %s", session.ConnectionID, result.Error.Description)
	}
	return nil
}
