package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	argon2MemoryKiB  uint32 = 19 * 1024
	argon2TimeCost   uint32 = 2
	argon2Threads    uint8  = 1
	argon2KeyLength  uint32 = 32
	passwordSaltSize        = 16

	adminSessionLifetime = 8 * time.Hour
	maxLoginFailures     = 12
)

type authUser struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Role         string
	Disabled     bool
}

// runResetPasswordCLI runs the local primary administrator password reset command.
func runResetPasswordCLI() error {
	passwordBytes, err := io.ReadAll(io.LimitReader(os.Stdin, 1026))
	if err != nil {
		return fmt.Errorf("read new administrator password: %w", err)
	}
	password := strings.TrimSuffix(string(passwordBytes), "\n")
	password = strings.TrimSuffix(password, "\r")
	if err := validatePassword(password); err != nil {
		return err
	}

	db, err := openDatabase(env("EURYPHOS_DB_PATH", "./data/euryphos.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The running application owns schema lifecycle. Password reset touches
	// existing authentication tables only and must not run migrations alongside it.
	return resetPrimaryAdminPassword(ctx, db, password)
}

// resetPrimaryAdminPassword resets the primary administrator password and revokes active sessions.
func resetPrimaryAdminPassword(ctx context.Context, db *sql.DB, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	passwordHash, err := hashPassword(password)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin administrator password reset: %w", err)
	}
	defer tx.Rollback()

	var primaryID string
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE is_primary=1 AND role='admin' AND disabled=0").Scan(&primaryID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("no active primary administrator account exists; complete initial setup first")
	}
	if err != nil {
		return fmt.Errorf("locate primary administrator account: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, "UPDATE users SET password_hash=?,updated_at=? WHERE id=?", passwordHash, now, primaryID); err != nil {
		return fmt.Errorf("update primary administrator password: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM admin_sessions WHERE user_id=?", primaryID); err != nil {
		return fmt.Errorf("revoke primary administrator sessions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO audit_log (occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id,source_ip,user_agent,details_json) VALUES(?,?,?,?,?,?,?,?,?,?)",
		now, "installer", "root", "auth.admin.password_reset", "success", "user", primaryID, "local-installer", "", "{\"method\":\"installer_cli\"}"); err != nil {
		return fmt.Errorf("record administrator password reset audit event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit administrator password reset: %w", err)
	}
	fmt.Println("Primary administrator password updated. Existing administrator sessions were revoked.")
	return nil
}

// validUsername validates an administrator username.
func validUsername(username string) bool {
	if len(username) < 3 || len(username) > 64 {
		return false
	}
	for _, r := range username {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == '@' {
			continue
		}
		return false
	}
	return true
}

// validatePassword validates a password against the current password policy.
func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 15 {
		return errors.New("password must contain at least 15 characters")
	}
	if len(password) > 1024 {
		return errors.New("password must be 1024 bytes or fewer")
	}
	return nil
}

// hashPassword stores a PHC-formatted Argon2id verifier. The random salt and
// work parameters are stored beside the derived key; the password is never
// encrypted or stored in a recoverable form.
func hashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	derived := argon2.IDKey([]byte(password), salt, argon2TimeCost, argon2MemoryKiB, argon2Threads, argon2KeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2MemoryKiB,
		argon2TimeCost,
		argon2Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(derived)), nil
}

// parseArgon2idHash parses a stored Argon2id password hash.
func parseArgon2idHash(encoded string) (salt, expected []byte, memoryKiB, timeCost uint32, threads uint8, ok bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" ||
		parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return nil, nil, 0, 0, 0, false
	}
	parameters := strings.Split(parts[3], ",")
	if len(parameters) != 3 {
		return nil, nil, 0, 0, 0, false
	}
	parseParameter := func(value, prefix string) (uint64, bool) {
		if !strings.HasPrefix(value, prefix) {
			return 0, false
		}
		parsed, err := strconv.ParseUint(strings.TrimPrefix(value, prefix), 10, 32)
		return parsed, err == nil
	}
	memory, memoryOK := parseParameter(parameters[0], "m=")
	iterations, timeOK := parseParameter(parameters[1], "t=")
	parallelism, threadsOK := parseParameter(parameters[2], "p=")
	if !memoryOK || !timeOK || !threadsOK ||
		memory < 8*parallelism || memory > 256*1024 ||
		iterations == 0 || iterations > 10 ||
		parallelism == 0 || parallelism > 8 {
		return nil, nil, 0, 0, 0, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < passwordSaltSize || len(salt) > 64 {
		return nil, nil, 0, 0, 0, false
	}
	expected, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) != int(argon2KeyLength) {
		return nil, nil, 0, 0, 0, false
	}
	return salt, expected, uint32(memory), uint32(iterations), uint8(parallelism), true
}

// verifyPassword verifies a password against its stored hash.
func verifyPassword(encoded, password string) bool {
	if strings.HasPrefix(encoded, "$argon2id$") {
		salt, expected, memoryKiB, timeCost, threads, ok := parseArgon2idHash(encoded)
		if !ok {
			return false
		}
		actual := argon2.IDKey([]byte(password), salt, timeCost, memoryKiB, threads, uint32(len(expected)))
		return subtle.ConstantTimeCompare(actual, expected) == 1
	}

	// Compatibility path for existing PBKDF2-HMAC-SHA256 hashes. New hashes
	// are always Argon2id; successful legacy authentication upgrades the row.
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 100000 || iterations > 2000000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != 32 {
		return false
	}
	actual := pbkdf2SHA256([]byte(password), salt, iterations, len(expected))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// passwordHashNeedsUpgrade reports whether a password hash needs the current parameters.
func passwordHashNeedsUpgrade(encoded string) bool {
	if !strings.HasPrefix(encoded, "$argon2id$") {
		return true
	}
	_, _, memoryKiB, timeCost, _, ok := parseArgon2idHash(encoded)
	return !ok || memoryKiB < argon2MemoryKiB || timeCost < argon2TimeCost
}

// verifyAndUpgradePassword verifies one stored verifier and upgrades older
// PBKDF2 hashes (or weaker Argon2id settings) using a compare-and-swap update.
// A concurrent password reset cannot be overwritten by this upgrade.
func verifyAndUpgradePassword(ctx context.Context, db *sql.DB, userID, encoded, password string) (bool, error) {
	if !verifyPassword(encoded, password) {
		return false, nil
	}
	if !passwordHashNeedsUpgrade(encoded) {
		return true, nil
	}
	upgraded, err := hashPassword(password)
	if err != nil {
		return true, fmt.Errorf("create upgraded password verifier: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		"UPDATE users SET password_hash=?,updated_at=? WHERE id=? AND password_hash=?",
		upgraded, now, userID, encoded); err != nil {
		return true, fmt.Errorf("save upgraded password verifier: %w", err)
	}
	return true, nil
}

// pbkdf2SHA256 derives a legacy PBKDF2 password hash for migration.
func pbkdf2SHA256(password, salt []byte, iterations, keyLength int) []byte {
	const hashLength = sha256.Size
	blocks := (keyLength + hashLength - 1) / hashLength
	out := make([]byte, 0, blocks*hashLength)
	for block := 1; block <= blocks; block++ {
		mac := hmac.New(sha256.New, password)
		_, _ = mac.Write(salt)
		var counter [4]byte
		binary.BigEndian.PutUint32(counter[:], uint32(block))
		_, _ = mac.Write(counter[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha256.New, password)
			_, _ = mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLength]
}

// loginFailures returns recent failed login attempts for a username and address.
func loginFailures(ctx context.Context, db *sql.DB, r *http.Request, event string) (int, error) {
	sourceIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		sourceIP = host
	}
	since := time.Now().UTC().Add(-15 * time.Minute).Format(time.RFC3339Nano)
	var count int
	err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type=? AND source_ip=? AND occurred_at>=?",
		event, sourceIP, since).Scan(&count)
	return count, err
}

// loadUserByUsername loads an administrator account by username.
func loadUserByUsername(ctx context.Context, db *sql.DB, username string) (authUser, error) {
	var user authUser
	var disabled int
	err := db.QueryRowContext(ctx, `SELECT id,username,display_name,password_hash,role,disabled
		FROM users WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)).
		Scan(&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash, &user.Role, &disabled)
	user.Disabled = disabled != 0
	return user, err
}

// confirmAuthenticatedUser is the first write in a credential-backed operation.
// It closes the gap between password verification and session/enrollment creation:
// a concurrent password reset, disable, or role change makes this compare-and-swap
// fail before any credential-derived capability is persisted.
func confirmAuthenticatedUser(ctx context.Context, tx *sql.Tx, userID, passwordHash string, enrollment bool) error {
	rolePredicate := "role='admin'"
	if enrollment {
		rolePredicate = "role IN ('admin','enroller')"
	}
	result, err := tx.ExecContext(ctx,
		"UPDATE users SET updated_at=updated_at WHERE id=? AND password_hash=? AND disabled=0 AND "+rolePredicate,
		userID, passwordHash)
	if err != nil {
		return fmt.Errorf("confirm authenticated account state: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("confirm authenticated account state: %w", err)
	}
	if changed != 1 {
		return errors.New("authenticated account state changed")
	}
	return nil
}

// setupRequired reports whether the initial administrator setup is still required.
func setupRequired(ctx context.Context, db *sql.DB) (bool, error) {
	var users int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		return false, err
	}
	return users == 0, nil
}
// isLocalHostAddress accepts a loopback peer or a peer address that belongs to
// one of the target host's own interfaces. Setup reaches the Master over SSH and
// connects to the configured management IP; the kernel uses that local IP as
// the peer source, so a loopback-only check would reject the genuine same-host
// request. An external peer cannot complete a TCP connection using the target's
// assigned source address.
func isLocalHostAddress(remoteAddr string, localIPs []net.IP) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	remoteIP := net.ParseIP(host)
	if remoteIP == nil {
		return false
	}
	if remoteIP.IsLoopback() {
		return true
	}
	for _, localIP := range localIPs {
		if localIP != nil && localIP.Equal(remoteIP) {
			return true
		}
	}
	return false
}

// isLocalHostRequest fails closed unless the request is loopback-originated or
// its source IP is assigned to a local interface on this Master.
func isLocalHostRequest(remoteAddr string) bool {
	if isLocalHostAddress(remoteAddr, nil) {
		return true
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	localIPs := make([]net.IP, 0, len(addresses))
	for _, address := range addresses {
		switch value := address.(type) {
		case *net.IPNet:
			localIPs = append(localIPs, value.IP)
		case *net.IPAddr:
			localIPs = append(localIPs, value.IP)
		}
	}
	return isLocalHostAddress(remoteAddr, localIPs)
}

// completeSetup creates the first administrator and closes initial setup.
func (s *Server) completeSetup(w http.ResponseWriter, r *http.Request) {
	if !isLocalHostRequest(r.RemoteAddr) {
		_ = auditEvent(r.Context(), s.db, r, "bootstrap", "", "auth.setup.failure", "denied", "account", "", map[string]any{"reason": "setup_requires_local_host_access"})
		write(w, http.StatusForbidden, response{"error": "initial administrator bootstrap is only available through the local host Setup workflow"})
		return
	}
	// Enforce the readiness prerequisite at the Server boundary as well as in
	// workstation Setup. A local loopback request must not bypass the required
	// NATS broker and both Master mTLS connections.
	if !s.initialSetupNATSReady() {
		_ = auditEvent(r.Context(), s.db, r, "bootstrap", "", "auth.setup.failure", "denied", "account", "", map[string]any{"reason": "required_nats_mtls_not_ready"})
		write(w, http.StatusServiceUnavailable, response{"error": "required_nats_mtls_not_ready"})
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if !validUsername(in.Username) {
		write(w, http.StatusBadRequest, response{"error": "invalid_username"})
		return
	}
	if err := validatePassword(in.Password); err != nil {
		write(w, http.StatusBadRequest, response{"error": err.Error()})
		return
	}

	failures, err := loginFailures(r.Context(), s.db, r, "auth.setup.failure")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_check_failed"})
		return
	}
	if failures >= maxLoginFailures {
		write(w, http.StatusTooManyRequests, response{"error": "setup_rate_limited"})
		return
	}

	passwordHash, err := hashPassword(in.Password)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_hash_failed"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_failed"})
		return
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_failed"})
		return
	}
	if count != 0 {
		_ = auditEvent(r.Context(), tx, r, "bootstrap", "", "auth.setup.failure", "denied",
			"account", in.Username, map[string]any{"reason": "initial_setup_already_completed"})
		_ = tx.Commit()
		write(w, http.StatusConflict, response{"error": "initial_setup_already_completed"})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(r.Context(),
		"INSERT INTO users(id,username,display_name,password_hash,role,is_primary,created_at,updated_at) VALUES(?,?,?,?,'admin',1,?,?)",
		uuid(), in.Username, in.Username, passwordHash, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			write(w, http.StatusConflict, response{"error": "username_already_exists"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "account_setup_failed"})
		}
		return
	}
	if err := auditEvent(r.Context(), tx, r, "bootstrap", "", "auth.initial_admin.created", "success",
		"user", in.Username, map[string]any{"username": in.Username}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "account_created", "next": "sign_in"})
}

// authSession authenticates a browser session cookie.
func (s *Server) authSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	failures, err := loginFailures(r.Context(), s.db, r, "auth.login.failure")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "login_check_failed"})
		return
	}
	if failures >= maxLoginFailures {
		write(w, http.StatusTooManyRequests, response{"error": "login_rate_limited"})
		return
	}

	user, err := loadUserByUsername(r.Context(), s.db, in.Username)
	authenticated := err == nil && !user.Disabled && user.Role == "admin"
	if authenticated {
		var upgradeErr error
		authenticated, upgradeErr = verifyAndUpgradePassword(r.Context(), s.db, user.ID, user.PasswordHash, in.Password)
		if upgradeErr != nil {
			log.Printf("password verifier upgrade failed for user %q: %v", user.ID, upgradeErr)
		}
	}
	if !authenticated {
		_ = auditEvent(r.Context(), s.db, r, "user", strings.TrimSpace(in.Username),
			"auth.login.failure", "denied", "session", "", map[string]any{"reason": "invalid_credentials"})
		write(w, http.StatusUnauthorized, response{"error": "invalid_credentials"})
		return
	}

	sessionToken := randomToken()
	csrfToken := randomToken()
	now := time.Now().UTC()
	expires := now.Add(adminSessionLifetime)
	expiresText := expires.Format(time.RFC3339Nano)
	sourceIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		sourceIP = host
	}
	// Reload the possibly upgraded verifier, then make account-state confirmation
	// the transaction's first write. A password reset or role/disable change that
	// wins the race prevents this login from creating a fresh session afterward.
	var verifiedHash string
	if err := s.db.QueryRowContext(r.Context(), "SELECT password_hash FROM users WHERE id=?", user.ID).Scan(&verifiedHash); err != nil {
		write(w, http.StatusUnauthorized, response{"error": "authenticated_account_unavailable"})
		return
	}
	if !verifyPassword(verifiedHash, in.Password) {
		write(w, http.StatusUnauthorized, response{"error": "authenticated_account_changed"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_create_failed"})
		return
	}
	defer tx.Rollback()
	if err := confirmAuthenticatedUser(r.Context(), tx, user.ID, verifiedHash, false); err != nil {
		write(w, http.StatusUnauthorized, response{"error": "authenticated_account_changed"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE expires_at<=?", now.Format(time.RFC3339Nano)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_cleanup_failed"})
		return
	}
	if _, err := tx.ExecContext(r.Context(),
		"INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at,source_ip) VALUES(?,?,?,?,?)",
		hash(sessionToken), hash(csrfToken), user.ID, expiresText, sourceIP); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_create_failed"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "UPDATE users SET last_login_at=?,updated_at=? WHERE id=?",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), user.ID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_user_update_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", user.ID, "auth.login.success", "success",
		"session", "", map[string]any{"username": user.Username}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_commit_failed"})
		return
	}
	s.setSessionCookies(w, sessionToken, csrfToken, expires)
	write(w, http.StatusOK, response{
		"status": "authenticated",
		"expires_at": expiresText,
		"user": map[string]any{"id": user.ID, "username": user.Username, "display_name": user.DisplayName, "role": user.Role},
	})
}


// changeOwnPassword changes the signed-in administrator password and revokes old sessions.
func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}

	userID := sessionUserID(r, s.db)
	sessionCookie, cookieErr := r.Cookie("euryphos_admin_session")
	if userID == "" || cookieErr != nil || sessionCookie.Value == "" {
		write(w, http.StatusUnauthorized, response{"error": "authenticated_session_required"})
		return
	}

	var username, currentHash string
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT username,password_hash FROM users WHERE id=? AND role='admin' AND disabled=0",
		userID).Scan(&username, &currentHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusUnauthorized, response{"error": "authenticated_account_unavailable"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "account_lookup_failed"})
		}
		return
	}

	if !verifyPassword(currentHash, in.CurrentPassword) {
		_ = auditEvent(r.Context(), s.db, r, "user", userID,
			"auth.password_change.failure", "denied", "user", userID, map[string]any{"reason": "current_password_rejected"})
		write(w, http.StatusForbidden, response{"error": "current_password_incorrect"})
		return
	}
	if err := validatePassword(in.NewPassword); err != nil {
		write(w, http.StatusBadRequest, response{"error": err.Error()})
		return
	}
	if verifyPassword(currentHash, in.NewPassword) {
		write(w, http.StatusBadRequest, response{"error": "new_password_must_differ"})
		return
	}

	newHash, err := hashPassword(in.NewPassword)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_hash_failed"})
		return
	}

	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_change_failed"})
		return
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(r.Context(),
		"UPDATE users SET password_hash=?,updated_at=? WHERE id=? AND role='admin' AND disabled=0 AND password_hash=? AND EXISTS (SELECT 1 FROM admin_sessions WHERE user_id=? AND token_hash=? AND expires_at>?)",
		newHash, nowText, userID, currentHash, userID, hash(sessionCookie.Value), nowText)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_change_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_change_failed"})
		return
	}
	if changed != 1 {
		write(w, http.StatusConflict, response{"error": "account_or_session_changed"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", userID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_revoke_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", userID, "user.password_changed", "success",
		"user", userID, map[string]any{"username": username, "sessions_revoked": true}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_change_commit_failed"})
		return
	}

	s.clearSessionCookies(w)
	write(w, http.StatusOK, response{"status": "password_changed", "sessions_revoked": true})
}

// setSessionCookies sets the authenticated browser session cookies.
func (s *Server) setSessionCookies(w http.ResponseWriter, sessionToken, csrfToken string, expires time.Time) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	for _, cookie := range []*http.Cookie{
		{Name: "euryphos_admin_session", Value: sessionToken, Path: "/", HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: maxAge},
		{Name: "euryphos_csrf", Value: csrfToken, Path: "/", HttpOnly: false, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, Expires: expires, MaxAge: maxAge},
	} {
		http.SetCookie(w, cookie)
	}
}

// clearSessionCookies clears the browser session cookies.
func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, cookie := range []*http.Cookie{
		{Name: "euryphos_admin_session", Value: "", Path: "/", HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1},
		{Name: "euryphos_csrf", Value: "", Path: "/", HttpOnly: false, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1},
	} {
		http.SetCookie(w, cookie)
	}
}

// adminAuthorization checks whether the session has the required administrator role.
func (s *Server) adminAuthorization(r *http.Request) (bool, bool) {
	if s.testAdminToken != "" && bearer(r, s.testAdminToken) {
		return true, false
	}
	sessionCookie, err := r.Cookie("euryphos_admin_session")
	if err != nil || sessionCookie.Value == "" {
		return false, false
	}
	var csrfHash, expiresText string
	if err := s.db.QueryRowContext(r.Context(), `SELECT s.csrf_hash,s.expires_at
		FROM admin_sessions s JOIN users u ON u.id=s.user_id
		WHERE s.token_hash=? AND u.disabled=0 AND u.role='admin'`,
		hash(sessionCookie.Value)).Scan(&csrfHash, &expiresText); err != nil {
		return false, false
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !time.Now().Before(expires) {
		_, _ = s.db.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE token_hash=?", hash(sessionCookie.Value))
		return false, false
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true, false
	}
	csrfCookie, cookieErr := r.Cookie("euryphos_csrf")
	headerToken := r.Header.Get("X-Euryphos-CSRF")
	if cookieErr != nil || headerToken == "" || !constantString(csrfCookie.Value, headerToken) ||
		!constantHashMatch(csrfHash, headerToken) {
		return true, true
	}
	return true, false
}

// logoutSession revokes the current administrator session.
func (s *Server) logoutSession(w http.ResponseWriter, r *http.Request) {
	if sessionCookie, err := r.Cookie("euryphos_admin_session"); err == nil && sessionCookie.Value != "" {
		userID := sessionUserID(r, s.db)
		tx, err := s.db.BeginTx(r.Context(), nil)
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error": "logout_failed"})
			return
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE token_hash=?", hash(sessionCookie.Value)); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "logout_failed"})
			return
		}
		if err := auditEvent(r.Context(), tx, r, "user", userID, "auth.logout.success", "success", "session", "", nil); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "logout_commit_failed"})
			return
		}
	}
	s.clearSessionCookies(w)
	write(w, http.StatusOK, response{"status": "logged_out"})
}

// admin wraps a handler with administrator authentication.
func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authorized, csrfFailure := s.adminAuthorization(r)
		if !authorized {
			_ = auditEvent(r.Context(), s.db, r, "user", "", "auth.admin.failure", "denied", "api", r.URL.Path, map[string]any{"method": r.Method})
			write(w, http.StatusUnauthorized, response{"error": "unauthorized"})
			return
		}
		if csrfFailure {
			_ = auditEvent(r.Context(), s.db, r, "user", "", "auth.csrf.failure", "denied", "api", r.URL.Path, map[string]any{"method": r.Method})
			write(w, http.StatusForbidden, response{"error": "csrf_validation_failed"})
			return
		}
		next(w, r)
	}
}

// requireAdmin requires a valid administrator session for the request.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	authorized, csrfFailure := s.adminAuthorization(r)
	if !authorized {
		_ = auditEvent(r.Context(), s.db, r, "user", "", "auth.admin.failure", "denied", "api", r.URL.Path, map[string]any{"method": r.Method})
		write(w, http.StatusUnauthorized, response{"error": "unauthorized"})
		return false
	}
	if csrfFailure {
		_ = auditEvent(r.Context(), s.db, r, "user", "", "auth.csrf.failure", "denied", "api", r.URL.Path, map[string]any{"method": r.Method})
		write(w, http.StatusForbidden, response{"error": "csrf_validation_failed"})
		return false
	}
	return true
}

// listUsers returns administrator accounts with their current status and roles.
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,username,display_name,role,disabled,created_at,last_login_at,is_primary
		FROM users ORDER BY is_primary DESC, username COLLATE NOCASE`)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_list_failed"})
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id, username, displayName, role, createdAt string
		var disabled, isPrimary int
		var lastLogin sql.NullString
		if err := rows.Scan(&id, &username, &displayName, &role, &disabled, &createdAt, &lastLogin, &isPrimary); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "user_list_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": id, "username": username, "display_name": displayName, "role": role,
			"disabled": disabled != 0, "created_at": createdAt, "last_login_at": lastLogin.String,
			"is_primary": isPrimary != 0,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_list_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items)})
}

// createUser creates an administrator account.
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Role        string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.Role = strings.ToLower(strings.TrimSpace(in.Role))
	if !validUsername(in.Username) {
		write(w, http.StatusBadRequest, response{"error": "invalid_username"})
		return
	}
	if in.DisplayName == "" {
		in.DisplayName = in.Username
	}
	if len(in.DisplayName) > 120 || (in.Role != "admin" && in.Role != "enroller") {
		write(w, http.StatusBadRequest, response{"error": "invalid_user_details"})
		return
	}
	if err := validatePassword(in.Password); err != nil {
		write(w, http.StatusBadRequest, response{"error": err.Error()})
		return
	}
	passwordHash, err := hashPassword(in.Password)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_hash_failed"})
		return
	}
	id := uuid()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_create_failed"})
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(),
		"INSERT INTO users(id,username,display_name,password_hash,role) VALUES(?,?,?,?,?)",
		id, in.Username, in.DisplayName, passwordHash, in.Role); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			write(w, http.StatusConflict, response{"error": "username_already_exists"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "user_create_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "user.created", "success", "user", id,
		map[string]any{"username": in.Username, "role": in.Role}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_create_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"id": id, "username": in.Username, "display_name": in.DisplayName, "role": in.Role})
}

// resetUserPassword resets an administrator password and revokes its sessions.
func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := validatePassword(in.Password); err != nil {
		write(w, http.StatusBadRequest, response{"error": err.Error()})
		return
	}
	passwordHash, err := hashPassword(in.Password)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_hash_failed"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_failed"})
		return
	}
	defer tx.Rollback()

	// The disabled-state check is part of the first write, not a preflight
	// read. This prevents a concurrent disable from being overwritten by a
	// password reset that began with stale account state.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(r.Context(),
		"UPDATE users SET password_hash=?,updated_at=? WHERE id=? AND disabled=0",
		passwordHash, now, targetID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_failed"})
		return
	}
	if changed == 0 {
		var disabled int
		if err := tx.QueryRowContext(r.Context(),
			"SELECT disabled FROM users WHERE id=?", targetID).Scan(&disabled); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "user_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
			}
			return
		}
		if disabled != 0 {
			write(w, http.StatusConflict, response{"error": "user_is_disabled"})
			return
		}
		write(w, http.StatusConflict, response{"error": "account_state_changed"})
		return
	}

	var targetUsername, role string
	if err := tx.QueryRowContext(r.Context(),
		"SELECT username,role FROM users WHERE id=?", targetID).
		Scan(&targetUsername, &role); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
		return
	}
	// Capture the actor before revoking sessions; an administrator may reset
	// their own password, but the audit must retain the acting user ID.
	actorID := sessionUserID(r, s.db)
	// Force the target account to authenticate again everywhere, including other browsers.
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_revoke_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "user.password_reset", "success",
		"user", targetID, map[string]any{"username": targetUsername, "role": role}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "password_reset", "sessions_revoked": true})
}

// disableUser disables an administrator account and revokes its sessions.
func (s *Server) disableUser(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_failed"})
		return
	}
	defer tx.Rollback()

	// Make the last-admin test part of the first write statement. SQLite
	// serializes writers, so concurrent requests cannot both act on a stale
	// administrator count.
	result, err := tx.ExecContext(r.Context(), `UPDATE users
		SET disabled=1,updated_at=?
		WHERE id=? AND disabled=0 AND is_primary=0
		  AND (role<>'admin' OR
		       (SELECT count(*) FROM users WHERE role='admin' AND disabled=0)>1)`,
		time.Now().UTC().Format(time.RFC3339Nano), targetID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_failed"})
		return
	}
	if changed == 0 {
		var role string
		var disabled, isPrimary int
		if err := tx.QueryRowContext(r.Context(),
			"SELECT role,disabled,is_primary FROM users WHERE id=?", targetID).
			Scan(&role, &disabled, &isPrimary); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "user_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
			}
			return
		}
		if disabled != 0 {
			write(w, http.StatusOK, response{"status": "already_disabled"})
			return
		}
		if isPrimary != 0 {
			write(w, http.StatusConflict, response{"error": "cannot_disable_primary_administrator"})
			return
		}
		if role == "admin" {
			write(w, http.StatusConflict, response{"error": "cannot_disable_last_administrator"})
			return
		}
		write(w, http.StatusConflict, response{"error": "account_state_changed"})
		return
	}

	// Capture the actor before revoking the target's sessions. Self-disable is
	// permitted for non-primary administrators, and the audit must retain the
	// acting administrator's identity after those sessions are removed.
	actorID := sessionUserID(r, s.db)
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_session_revoke_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "user.disabled", "success", "user", targetID, nil); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "disabled"})
}

// updateUserRole updates an administrator role.
func (s *Server) updateUserRole(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	var in struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Role = strings.ToLower(strings.TrimSpace(in.Role))
	if in.Role != "admin" && in.Role != "enroller" {
		write(w, http.StatusBadRequest, response{"error": "invalid_role"})
		return
	}

	// Read the expected account state before opening the write transaction.
	// The first write below repeats this state in its predicate, so a stale
	// read cannot overwrite a concurrent account change.
	var username, currentRole string
	var disabled, isPrimary int
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT username,role,disabled,is_primary FROM users WHERE id=?", targetID).
		Scan(&username, &currentRole, &disabled, &isPrimary); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "user_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
		}
		return
	}
	if isPrimary != 0 && in.Role != "admin" {
		write(w, http.StatusConflict, response{"error": "cannot_change_primary_administrator_role"})
		return
	}
	if currentRole == in.Role {
		write(w, http.StatusOK, response{"status": "unchanged", "role": currentRole})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_role_update_failed"})
		return
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(r.Context(), `UPDATE users SET role=?,updated_at=?
		WHERE id=? AND role=? AND disabled=? AND is_primary=?
		  AND (is_primary=0 OR ?='admin')
		  AND (role<>'admin' OR disabled<>0 OR ?='admin' OR
		       (SELECT count(*) FROM users WHERE role='admin' AND disabled=0)>1)`,
		in.Role, now, targetID, currentRole, disabled, isPrimary, in.Role, in.Role)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_role_update_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_role_update_failed"})
		return
	}
	if changed == 0 {
		var actualRole string
		var actualDisabled, actualPrimary int
		if err := s.db.QueryRowContext(r.Context(),
			"SELECT role,disabled,is_primary FROM users WHERE id=?", targetID).
			Scan(&actualRole, &actualDisabled, &actualPrimary); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "user_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
			}
			return
		}
		if actualRole == in.Role {
			write(w, http.StatusOK, response{"status": "unchanged", "role": actualRole})
			return
		}
		if actualPrimary != 0 && in.Role != "admin" {
			write(w, http.StatusConflict, response{"error": "cannot_change_primary_administrator_role"})
			return
		}
		if actualDisabled == 0 && actualRole == "admin" && in.Role != "admin" {
			write(w, http.StatusConflict, response{"error": "cannot_demote_last_active_administrator"})
			return
		}
		write(w, http.StatusConflict, response{"error": "account_state_changed"})
		return
	}

	// Capture the actor before revoking the target's sessions; the actor may
	// be changing their own role, and the audit must retain that identity.
	actorID := sessionUserID(r, s.db)
	// A role change invalidates every existing browser session for the target.
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_session_revoke_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "user.role_changed", "success",
		"user", targetID, map[string]any{"username": username, "previous_role": currentRole, "new_role": in.Role}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_role_update_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "role_updated", "role": in.Role, "sessions_revoked": true})
}

// enableUser enables a disabled administrator account.
func (s *Server) enableUser(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_enable_failed"})
		return
	}
	defer tx.Rollback()

	// Make the state transition conditional in the first write. A stale
	// preflight read must never turn an already-enabled account into a
	// successful enable operation or produce a duplicate success audit.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(r.Context(),
		"UPDATE users SET disabled=0,updated_at=? WHERE id=? AND disabled=1", now, targetID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_enable_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_enable_failed"})
		return
	}
	if changed == 0 {
		var disabled int
		if err := tx.QueryRowContext(r.Context(),
			"SELECT disabled FROM users WHERE id=?", targetID).Scan(&disabled); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				write(w, http.StatusNotFound, response{"error": "user_not_found"})
			} else {
				write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
			}
			return
		}
		if disabled == 0 {
			write(w, http.StatusOK, response{"status": "already_enabled"})
			return
		}
		write(w, http.StatusConflict, response{"error": "account_state_changed"})
		return
	}

	var username string
	if err := tx.QueryRowContext(r.Context(),
		"SELECT username FROM users WHERE id=?", targetID).Scan(&username); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_lookup_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	if err := auditEvent(r.Context(), tx, r, "user", actorID, "user.enabled", "success",
		"user", targetID, map[string]any{"username": username}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_enable_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "enabled"})
}

// sessionUserID returns the user identifier associated with an authenticated session.
func sessionUserID(r *http.Request, db *sql.DB) string {
	cookie, err := r.Cookie("euryphos_admin_session")
	if err != nil || cookie.Value == "" {
		return ""
	}
	var id string
	_ = db.QueryRowContext(r.Context(), "SELECT user_id FROM admin_sessions WHERE token_hash=?", hash(cookie.Value)).Scan(&id)
	return id
}

type enrollmentFacts struct {
	Hostname  string `json:"hostname"`
	OSFamily  string `json:"os_family"`
	OSVersion string `json:"os_version"`
}

// normalizeEnrollmentFacts normalizes Agent enrollment facts before storing them.
func normalizeEnrollmentFacts(in *enrollmentFacts) error {
	if in == nil {
		return errors.New("enrollment facts are required")
	}
	in.Hostname = strings.TrimSpace(in.Hostname)
	in.OSFamily = strings.ToLower(strings.TrimSpace(in.OSFamily))
	in.OSVersion = strings.TrimSpace(in.OSVersion)
	if in.Hostname == "" || len(in.Hostname) > 255 || len(in.OSFamily) > 32 ||
		(in.OSFamily != "windows" && in.OSFamily != "linux" && in.OSFamily != "macos") ||
		len(in.OSVersion) > 256 {
		return errors.New("invalid device facts")
	}
	return nil
}

// createEnrolledDevice is the single transactional device-creation path used
// by NATS bootstrap. The device row and its audit event commit together.
func (s *Server) createEnrolledDevice(
	ctx context.Context,
	r *http.Request,
	in enrollmentFacts,
	transport string,
) (deviceID, deviceToken, errorCode string, err error) {
	if s == nil || s.db == nil || r == nil || ctx == nil {
		return "", "", "database_error", errors.New("enrollment database context is unavailable")
	}
	deviceID = uuid()
	deviceToken = randomToken()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", "database_error", err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO devices(id,hostname,os_family,os_version,token_hash,status) VALUES(?,?,?,?,?,'approved')",
		deviceID, in.Hostname, in.OSFamily, in.OSVersion, hash(deviceToken)); err != nil {
		return "", "", "enrollment_failed", err
	}
	if err := auditEvent(ctx, tx, r, "bootstrap", "shared-bootstrap", "device.enrolled", "success",
		"device", deviceID, map[string]any{
			"hostname": in.Hostname, "os_family": in.OSFamily,
			"enrollment": "restricted_bootstrap", "transport": transport,
		}); err != nil {
		return "", "", "audit_write_failed", err
	}
	if err := tx.Commit(); err != nil {
		return "", "", "enrollment_commit_failed", err
	}
	return deviceID, deviceToken, "", nil
}

// enroll enrolls a new device and issues its device identity.
