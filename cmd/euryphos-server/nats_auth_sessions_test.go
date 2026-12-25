//go:build linux

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/natsauth"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

func newTestNATSAuthCertificateSession(t *testing.T, connectionID uint64) (natsauth.CertificateSession, time.Time) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)

	rootPublic, rootKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(101),
		Subject: pkix.Name{CommonName: "Euryphos session registry test issuer"},
		NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(time.Hour),
		IsCA: true,
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	leafPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const deviceID = "11111111-2222-4333-8444-555555555555"
	deviceURI, err := url.Parse("urn:euryphos:device:" + deviceID)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(202),
		Subject: pkix.Name{CommonName: "Euryphos test endpoint device"},
		NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(30 * time.Minute),
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs: []*url.URL{deviceURI},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, root, leafPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}

	serverKey, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	defer serverKey.Wipe()
	serverID, err := serverKey.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	request := jwt.NewAuthorizationRequestClaims(serverID)
	request.Server.ID = serverID
	request.ClientInformation.ID = connectionID
	request.ClientInformation.Name = "Euryphos certificate session test"

	session, err := natsauth.NewCertificateSession(
		request,
		[]*x509.Certificate{leaf, root},
		natsauth.CertificateIdentityDevice,
		deviceID,
		now.Add(10*time.Minute).Unix(),
		now,
	)
	if err != nil {
		t.Fatalf("construct certificate-authenticated test session: %v", err)
	}
	return session, now
}

func TestPersistNATSAuthenticatedSessionUsesUint64ConnectionIDAndUpserts(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-session-registry.sqlite"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	session, now := newTestNATSAuthCertificateSession(t, ^uint64(0))
	if err := persistNATSAuthenticatedSession(ctx, db, session, now); err != nil {
		t.Fatalf("persist authenticated session: %v", err)
	}
	if err := persistNATSAuthenticatedSession(ctx, db, session, now); err != nil {
		t.Fatalf("idempotently update authenticated session: %v", err)
	}

	var connectionID, certificateSerial, sessionTag string
	var expiresAt, certificateNotAfter int64
	if err := db.QueryRowContext(ctx, `SELECT connection_id, certificate_serial_hex,
		session_tag, user_jwt_expires_unix, certificate_not_after_unix
		FROM nats_authenticated_sessions WHERE broker_server_id=?`, session.BrokerServerID,
	).Scan(&connectionID, &certificateSerial, &sessionTag, &expiresAt, &certificateNotAfter); err != nil {
		t.Fatalf("read persisted session: %v", err)
	}
	if connectionID != "18446744073709551615" {
		t.Fatalf("uint64 connection ID was not preserved as decimal text: %q", connectionID)
	}
	if certificateSerial != session.CertificateSerialHex || sessionTag != session.SessionTag {
		t.Fatal("persisted certificate identity or session tag differs from the authorized record")
	}
	if expiresAt >= certificateNotAfter {
		t.Fatal("persisted JWT expiry is not strictly earlier than certificate expiry")
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nats_authenticated_sessions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("registry row count after idempotent update = %d, want 1", count)
	}

	columns := map[string]bool{}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(nats_authenticated_sessions)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var index, notNull, primaryKey int
		var name, dataType string
		var defaultValue any
		if err := rows.Scan(&index, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if columns["jwt"] || columns["private_key"] || columns["certificate_pem"] {
		t.Fatal("session registry schema must not retain live JWTs, private keys, or certificate PEM")
	}
}

func TestPersistNATSAuthenticatedSessionPrunesExpiredRecords(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-session-pruning.sqlite"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	oldSession, now := newTestNATSAuthCertificateSession(t, 10)
	if err := persistNATSAuthenticatedSession(ctx, db, oldSession, now); err != nil {
		t.Fatalf("persist initial session: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE nats_authenticated_sessions SET user_jwt_expires_unix=? WHERE broker_server_id=? AND connection_id=?",
		now.Unix()-1, oldSession.BrokerServerID, "10",
	); err != nil {
		t.Fatalf("mark initial record expired: %v", err)
	}

	newSession, _ := newTestNATSAuthCertificateSession(t, 11)
	if err := persistNATSAuthenticatedSession(ctx, db, newSession, now); err != nil {
		t.Fatalf("persist replacement session: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nats_authenticated_sessions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("registry row count after expired-record pruning = %d, want 1", count)
	}
	var connectionID string
	if err := db.QueryRowContext(ctx, "SELECT connection_id FROM nats_authenticated_sessions").Scan(&connectionID); err != nil {
		t.Fatal(err)
	}
	if connectionID != "11" {
		t.Fatalf("registry retained unexpected connection ID %q", connectionID)
	}
}

func TestPersistNATSAuthenticatedSessionRejectsExpiredJWT(t *testing.T) {
	session, _ := newTestNATSAuthCertificateSession(t, 12)
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-session-expired.sqlite"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	if err := persistNATSAuthenticatedSession(context.Background(), db, session, session.UserJWTExpiresAt.Add(time.Second)); err == nil {
		t.Fatal("expired certificate-backed NATS session was persisted")
	}
}

func TestBrokerRestartWithReusedConnectionIDCannotTargetPriorGeneration(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-session-reused-cid.sqlite"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}

	const reusedConnectionID = uint64(4242)
	previousProcess, previousNow := newTestNATSAuthCertificateSession(t, reusedConnectionID)
	currentProcess, currentNow := newTestNATSAuthCertificateSession(t, reusedConnectionID)
	if previousProcess.BrokerServerID == currentProcess.BrokerServerID {
		t.Fatal("test fixture did not produce distinct NATS process identities")
	}
	if previousProcess.ConnectionID != currentProcess.ConnectionID {
		t.Fatalf("test fixture CIDs differ: previous=%d current=%d", previousProcess.ConnectionID, currentProcess.ConnectionID)
	}
	if err := persistNATSAuthenticatedSession(ctx, db, previousProcess, previousNow); err != nil {
		t.Fatalf("persist previous broker generation session: %v", err)
	}
	if err := persistNATSAuthenticatedSession(ctx, db, currentProcess, currentNow); err != nil {
		t.Fatalf("persist reused CID for new broker generation: %v", err)
	}

	var rowsBefore int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM nats_authenticated_sessions WHERE connection_id=?", "4242").Scan(&rowsBefore); err != nil {
		t.Fatal(err)
	}
	if rowsBefore != 2 {
		t.Fatalf("registry rows with reused CID before reconciliation=%d, want 2 process generations", rowsBefore)
	}
	if shouldKickNATSAuthenticatedSession(currentProcess.BrokerServerID, previousProcess.BrokerServerID) {
		t.Fatal("reused CID from the previous NATS process was eligible for KICK against the new process")
	}
	if !shouldKickNATSAuthenticatedSession(currentProcess.BrokerServerID, currentProcess.BrokerServerID) {
		t.Fatal("current process session was not eligible for exact-generation KICK")
	}

	if err := deleteNATSAuthenticatedSessionsFromOtherBrokerGenerations(ctx, db, currentProcess.BrokerServerID); err != nil {
		t.Fatalf("prune prior broker generation after restart: %v", err)
	}
	var retainedRows int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM nats_authenticated_sessions WHERE connection_id=? AND broker_server_id=?",
		"4242", currentProcess.BrokerServerID,
	).Scan(&retainedRows); err != nil {
		t.Fatal(err)
	}
	if retainedRows != 1 {
		t.Fatalf("current broker generation retained rows=%d, want exactly one", retainedRows)
	}
	var remainingRows int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM nats_authenticated_sessions WHERE connection_id=? AND broker_server_id<>?",
		"4242", currentProcess.BrokerServerID,
	).Scan(&remainingRows); err != nil {
		t.Fatal(err)
	}
	if remainingRows != 0 {
		t.Fatalf("stale previous-generation rows retained after broker restart: %d", remainingRows)
	}
}

func TestDeleteNATSAuthenticatedSessionsFromOtherBrokerGenerations(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-session-generations.sqlite"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	oldGeneration, now := newTestNATSAuthCertificateSession(t, 100)
	currentGeneration, _ := newTestNATSAuthCertificateSession(t, 200)
	if oldGeneration.BrokerServerID == currentGeneration.BrokerServerID {
		t.Fatal("test fixture unexpectedly reused a NATS broker server ID")
	}
	if err := persistNATSAuthenticatedSession(ctx, db, oldGeneration, now); err != nil {
		t.Fatal(err)
	}
	if err := persistNATSAuthenticatedSession(ctx, db, currentGeneration, now); err != nil {
		t.Fatal(err)
	}
	if err := deleteNATSAuthenticatedSessionsFromOtherBrokerGenerations(ctx, db, currentGeneration.BrokerServerID); err != nil {
		t.Fatalf("prune prior broker generation: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM nats_authenticated_sessions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("registry rows after broker generation cleanup = %d, want one current-generation row", count)
	}
	var retainedServerID string
	if err := db.QueryRowContext(ctx, "SELECT broker_server_id FROM nats_authenticated_sessions").Scan(&retainedServerID); err != nil {
		t.Fatal(err)
	}
	if retainedServerID != currentGeneration.BrokerServerID {
		t.Fatalf("retained server ID %q does not match current broker %q", retainedServerID, currentGeneration.BrokerServerID)
	}
}
