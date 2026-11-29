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
	"os"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	passwordHashIterations = 600000
	adminSessionLifetime   = 8 * time.Hour
	setupTokenLifetime     = 60 * time.Minute
	maxLoginFailures       = 12
)

type authUser struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Role         string
	Disabled     bool
}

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
	if _, err := tx.ExecContext(ctx, "DELETE FROM setup_tokens WHERE id=1"); err != nil {
		return fmt.Errorf("invalidate outstanding setup/recovery tokens: %w", err)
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

func runSetupCLI(command string) error {
	db, err := openDatabase(env("EURYPHOS_DB_PATH", "./data/euryphos.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		return fmt.Errorf("initialize SQLite schema: %w", err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&count); err != nil {
		return err
	}
	switch command {
	case "setup-status":
		if count == 0 {
			fmt.Println("required")
		} else {
			fmt.Println("configured")
		}
		return nil
	case "issue-setup-token":
		token, purpose, err := issueSetupToken(ctx, db, count)
		if err != nil {
			return err
		}
		_ = purpose // The installer prints the one-time code but never stores its plaintext.
		fmt.Println(token)
		return nil
	default:
		return fmt.Errorf("unknown setup command %q", command)
	}
}

func issueSetupToken(ctx context.Context, db *sql.DB, userCount int) (string, string, error) {
	purpose := "initial_setup"
	if userCount > 0 {
		purpose = "account_recovery"
	}
	token := randomToken()
	now := time.Now().UTC()
	expires := now.Add(setupTokenLifetime).Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `INSERT INTO setup_tokens(id,token_hash,purpose,expires_at,created_at)
		VALUES(1,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET token_hash=excluded.token_hash,
			purpose=excluded.purpose,expires_at=excluded.expires_at,created_at=excluded.created_at`,
		hash(token), purpose, expires, now.Format(time.RFC3339Nano))
	if err != nil {
		return "", "", fmt.Errorf("store one-time setup/recovery token hash: %w", err)
	}
	return token, purpose, nil
}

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

func validatePassword(password string) error {
	if len(password) < 12 {
		return errors.New("password must contain at least 12 characters")
	}
	if len(password) > 1024 {
		return errors.New("password must be 1024 bytes or fewer")
	}
	return nil
}

// hashPassword uses PBKDF2-HMAC-SHA256 with a fresh random salt. Passwords are
// deliberately one-way hashed; they are never encrypted or stored reversibly.
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	derived := pbkdf2SHA256([]byte(password), salt, passwordHashIterations, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		passwordHashIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(derived)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	var iterations int
	if _, err := fmt.Sscanf(parts[1], "%d", &iterations); err != nil ||
		iterations < 100000 || iterations > 2000000 {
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

func loadUserByUsername(ctx context.Context, db *sql.DB, username string) (authUser, error) {
	var user authUser
	var disabled int
	err := db.QueryRowContext(ctx, `SELECT id,username,display_name,password_hash,role,disabled
		FROM users WHERE username=? COLLATE NOCASE`, strings.TrimSpace(username)).
		Scan(&user.ID, &user.Username, &user.DisplayName, &user.PasswordHash, &user.Role, &disabled)
	user.Disabled = disabled != 0
	return user, err
}

func setupRequired(ctx context.Context, db *sql.DB) (bool, error) {
	var users int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil {
		return false, err
	}
	return users == 0, nil
}
func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	required, err := setupRequired(r.Context(), s.db)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_status_failed"})
		return
	}
	var recoveryAvailable int
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT count(*) FROM setup_tokens WHERE id=1 AND expires_at>?",
		time.Now().UTC().Format(time.RFC3339Nano)).Scan(&recoveryAvailable); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_status_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"setup_required": required,
		"recovery_available": recoveryAvailable == 1,
	})
}

func (s *Server) completeSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"token"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if in.Username != "" && !validUsername(in.Username) {
		write(w, http.StatusBadRequest, response{"error": "invalid_username"})
		return
	}
	if len(in.DisplayName) > 120 {
		write(w, http.StatusBadRequest, response{"error": "display_name_too_long"})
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
	var preflightHash, preflightPurpose, preflightExpiry string
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT token_hash,purpose,expires_at FROM setup_tokens WHERE id=1").
		Scan(&preflightHash, &preflightPurpose, &preflightExpiry); err != nil || !constantHashMatch(preflightHash, in.Token) {
		_ = auditEvent(r.Context(), s.db, r, "setup-token", "", "auth.setup.failure", "denied",
			"account", in.Username, map[string]any{"reason": "invalid_or_used_token"})
		write(w, http.StatusUnauthorized, response{"error": "invalid_or_used_setup_code"})
		return
	}
	preflightExpires, err := time.Parse(time.RFC3339Nano, preflightExpiry)
	if err != nil || !time.Now().Before(preflightExpires) {
		_, _ = s.db.ExecContext(r.Context(), "DELETE FROM setup_tokens WHERE id=1")
		_ = auditEvent(r.Context(), s.db, r, "setup-token", "", "auth.setup.failure", "denied",
			"account", in.Username, map[string]any{"reason": "expired_token"})
		write(w, http.StatusUnauthorized, response{"error": "setup_code_expired"})
		return
	}
	_ = preflightPurpose // Re-read and validate the purpose inside the transaction below.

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

	var storedHash, purpose, expiresText string
	err = tx.QueryRowContext(r.Context(),
		"SELECT token_hash,purpose,expires_at FROM setup_tokens WHERE id=1").Scan(&storedHash, &purpose, &expiresText)
	if err != nil || !constantHashMatch(storedHash, in.Token) {
		_ = auditEvent(r.Context(), tx, r, "setup-token", "", "auth.setup.failure", "denied",
			"account", in.Username, map[string]any{"reason": "invalid_or_used_token"})
		_ = tx.Commit()
		write(w, http.StatusUnauthorized, response{"error": "invalid_or_used_setup_code"})
		return
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !time.Now().Before(expires) {
		_, _ = tx.ExecContext(r.Context(), "DELETE FROM setup_tokens WHERE id=1")
		_ = auditEvent(r.Context(), tx, r, "setup-token", "", "auth.setup.failure", "denied",
			"account", in.Username, map[string]any{"reason": "expired_token"})
		_ = tx.Commit()
		write(w, http.StatusUnauthorized, response{"error": "setup_code_expired"})
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	switch purpose {
	case "initial_setup":
		if !validUsername(in.Username) {
			write(w, http.StatusBadRequest, response{"error": "invalid_username"})
			return
		}
		if in.DisplayName == "" {
			in.DisplayName = in.Username
		}
		var count int
		if err := tx.QueryRowContext(r.Context(), "SELECT count(*) FROM users").Scan(&count); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "setup_failed"})
			return
		}
		if count != 0 {
			write(w, http.StatusConflict, response{"error": "initial_setup_already_completed"})
			return
		}
		_, err = tx.ExecContext(r.Context(),
			"INSERT INTO users(id,username,display_name,password_hash,role,is_primary) VALUES(?,?,?,?, 'admin',1)",
			uuid(), in.Username, in.DisplayName, passwordHash)
	case "account_recovery":
		var primaryID string
		var primaryUsername string
		err = tx.QueryRowContext(r.Context(),
			"SELECT id,username FROM users WHERE is_primary=1 AND role='admin' AND disabled=0").
			Scan(&primaryID, &primaryUsername)
		if err == nil {
			_, err = tx.ExecContext(r.Context(),
				"UPDATE users SET password_hash=?,updated_at=? WHERE id=?",
				passwordHash, now, primaryID)
			if err == nil {
				_, err = tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", primaryID)
				in.Username = primaryUsername
			}
		}
	default:
		write(w, http.StatusInternalServerError, response{"error": "invalid_setup_token_state"})
		return
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			write(w, http.StatusConflict, response{"error": "username_already_exists"})
		} else if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "administrator_account_not_found"})
		} else {
			write(w, http.StatusInternalServerError, response{"error": "account_setup_failed"})
		}
		return
	}
	// Successful use is one-shot: remove the only stored hash in the same transaction
	// as account creation/password reset, so concurrent requests cannot replay it.
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM setup_tokens WHERE id=1 AND token_hash=?", storedHash); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_token_consume_failed"})
		return
	}
	event := "auth.initial_admin.created"
	if purpose == "account_recovery" {
		event = "auth.admin.password_recovered"
	}
	if err := auditEvent(r.Context(), tx, r, "setup-token", "", event, "success",
		"user", in.Username, map[string]any{"purpose": purpose}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "password_set", "next": "sign_in"})
}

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
	if err != nil || user.Disabled || user.Role != "admin" || !verifyPassword(user.PasswordHash, in.Password) {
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
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_create_failed"})
		return
	}
	defer tx.Rollback()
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

func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, cookie := range []*http.Cookie{
		{Name: "euryphos_admin_session", Value: "", Path: "/", HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1},
		{Name: "euryphos_csrf", Value: "", Path: "/", HttpOnly: false, Secure: s.cookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1},
	} {
		http.SetCookie(w, cookie)
	}
}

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
	_, err = s.db.ExecContext(r.Context(),
		"INSERT INTO users(id,username,display_name,password_hash,role) VALUES(?,?,?,?,?)",
		id, in.Username, in.DisplayName, passwordHash, in.Role)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			write(w, http.StatusConflict, response{"error": "username_already_exists"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "user_create_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
	_ = auditEvent(r.Context(), s.db, r, "user", actorID, "user.created", "success", "user", id,
		map[string]any{"username": in.Username, "role": in.Role})
	write(w, http.StatusCreated, response{"id": id, "username": in.Username, "display_name": in.DisplayName, "role": in.Role})
}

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
	var targetUsername, role string
	var disabled int
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT username,role,disabled FROM users WHERE id=?", targetID).
		Scan(&targetUsername, &role, &disabled); err != nil {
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
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_failed"})
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(),
		"UPDATE users SET password_hash=?,updated_at=? WHERE id=?",
		passwordHash, now, targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "password_reset_failed"})
		return
	}
	// Force the target account to authenticate again everywhere, including other browsers.
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "session_revoke_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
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

func (s *Server) disableUser(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	var role string
	var disabled, isPrimary int
	if err := s.db.QueryRowContext(r.Context(), "SELECT role,disabled,is_primary FROM users WHERE id=?", targetID).Scan(&role, &disabled, &isPrimary); err != nil {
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
		var activeAdmins int
		if err := s.db.QueryRowContext(r.Context(), "SELECT count(*) FROM users WHERE role='admin' AND disabled=0").Scan(&activeAdmins); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "admin_count_failed"})
			return
		}
		if activeAdmins <= 1 {
			write(w, http.StatusConflict, response{"error": "cannot_disable_last_administrator"})
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_failed"})
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "UPDATE users SET disabled=1,updated_at=? WHERE id=?",
		time.Now().UTC().Format(time.RFC3339Nano), targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_disable_failed"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM admin_sessions WHERE user_id=?", targetID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "user_session_revoke_failed"})
		return
	}
	actorID := sessionUserID(r, s.db)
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

func sessionUserID(r *http.Request, db *sql.DB) string {
	cookie, err := r.Cookie("euryphos_admin_session")
	if err != nil || cookie.Value == "" {
		return ""
	}
	var id string
	_ = db.QueryRowContext(r.Context(), "SELECT user_id FROM admin_sessions WHERE token_hash=?", hash(cookie.Value)).Scan(&id)
	return id
}

func (s *Server) enroll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		Hostname  string `json:"hostname"`
		OSFamily  string `json:"os_family"`
		OSVersion string `json:"os_version"`
	}
	if !decode(w, r, &in) {
		return
	}
	failures, err := loginFailures(r.Context(), s.db, r, "auth.enrollment.failure")
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "enrollment_check_failed"})
		return
	}
	if failures >= maxLoginFailures {
		write(w, http.StatusTooManyRequests, response{"error": "enrollment_rate_limited"})
		return
	}
	user, err := loadUserByUsername(r.Context(), s.db, in.Username)
	if err != nil || user.Disabled || (user.Role != "admin" && user.Role != "enroller") ||
		!verifyPassword(user.PasswordHash, in.Password) {
		_ = auditEvent(r.Context(), s.db, r, "user", strings.TrimSpace(in.Username),
			"auth.enrollment.failure", "denied", "enrollment", "", map[string]any{"reason": "invalid_credentials"})
		write(w, http.StatusUnauthorized, response{"error": "invalid_enrollment_credentials"})
		return
	}

	id := uuid()
	secret := randomToken()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(),
		"INSERT INTO devices(id,hostname,os_family,os_version,token_hash) VALUES(?,?,?,?,?)",
		id, in.Hostname, in.OSFamily, in.OSVersion, hash(secret)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "enrollment_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", user.ID, "device.enrolled", "pending_approval",
		"device", id, map[string]any{"hostname": in.Hostname, "os_family": in.OSFamily}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "enrollment_commit_failed"})
		return
	}
	write(w, http.StatusCreated, response{"device_id": id, "device_token": secret, "status": "pending_approval"})
}
