package main

import (
	"encoding/json"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDisableUserProtectsLastActiveAdministratorInsideTransaction(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "last-admin-disable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "last-admin-test-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"only-admin","password":"only-admin-password"}`, http.StatusOK)

	var adminID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='only-admin'").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	// The primary-account prohibition is tested separately. Clear the marker
	// here to exercise the active-administrator-count invariant itself.
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id=?", adminID); err != nil {
		t.Fatal(err)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+adminID+"/disable",
		"last-admin-test-token", "{}", http.StatusConflict)

	var disabled int
	if err := db.QueryRowContext(ctx, "SELECT disabled FROM users WHERE id=?", adminID).Scan(&disabled); err != nil {
		t.Fatal(err)
	}
	if disabled != 0 {
		t.Fatal("last active administrator was disabled")
	}

	var successfulDisableAudits int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='user.disabled' AND target_id=? AND outcome='success'",
		adminID).Scan(&successfulDisableAudits); err != nil {
		t.Fatal(err)
	}
	if successfulDisableAudits != 0 {
		t.Fatalf("rejected disable wrote a success audit event: %d", successfulDisableAudits)
	}
}


func TestConcurrentAdministratorDisableLeavesOneActiveAdministrator(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "concurrent-admin-disable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "concurrent-admin-test-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-admin","password":"primary-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "concurrent-admin-test-token",
		`{"username":"secondary-admin","display_name":"Secondary Admin","role":"admin","password":"secondary-admin-password"}`,
		http.StatusCreated)
	var secondary struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &secondary); err != nil || secondary.ID == "" {
		t.Fatalf("could not decode secondary administrator ID: %s (%v)", created, err)
	}

	var primaryID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='primary-admin'").Scan(&primaryID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id IN (?,?)", primaryID, secondary.ID); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	statuses := make(chan int, 2)
	for _, id := range []string{primaryID, secondary.ID} {
		id := id
		go func() {
			<-start
			req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+id+"/disable", strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer concurrent-admin-test-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			statuses <- rec.Code
		}()
	}
	close(start)
	first, second := <-statuses, <-statuses
	if !((first == http.StatusOK && second == http.StatusConflict) ||
		(first == http.StatusConflict && second == http.StatusOK)) {
		t.Fatalf("concurrent disable responses were %d and %d; expected one success and one last-admin conflict", first, second)
	}

	var activeAdmins, disabledAdmins int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role='admin' AND disabled=0").Scan(&activeAdmins); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role='admin' AND disabled=1").Scan(&disabledAdmins); err != nil {
		t.Fatal(err)
	}
	if activeAdmins != 1 || disabledAdmins != 1 {
		t.Fatalf("last-admin invariant violated: active=%d disabled=%d", activeAdmins, disabledAdmins)
	}
}


func TestUpdateUserRoleProtectsLastActiveAdministrator(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "last-admin-demotion.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "last-admin-demotion-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"only-admin","password":"only-admin-password"}`, http.StatusOK)

	var adminID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='only-admin'").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	// Clear the primary marker to exercise the separate last-active-admin guard.
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id=?", adminID); err != nil {
		t.Fatal(err)
	}

	performRequest(t, handler, http.MethodPut, "/api/v1/users/"+adminID,
		"last-admin-demotion-token", `{"role":"enroller"}`, http.StatusConflict)

	var role string
	if err := db.QueryRowContext(ctx, "SELECT role FROM users WHERE id=?", adminID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "admin" {
		t.Fatalf("last active administrator was demoted to %q", role)
	}

	var successfulRoleAudits int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='user.role_changed' AND target_id=? AND outcome='success'",
		adminID).Scan(&successfulRoleAudits); err != nil {
		t.Fatal(err)
	}
	if successfulRoleAudits != 0 {
		t.Fatalf("rejected demotion wrote a success audit event: %d", successfulRoleAudits)
	}
}


func TestConcurrentDisableAndDemotionCannotRemoveLastAdministrator(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "concurrent-admin-state-change.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "concurrent-admin-state-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-admin","password":"primary-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "concurrent-admin-state-token",
		`{"username":"secondary-admin","display_name":"Secondary Admin","role":"admin","password":"secondary-admin-password"}`,
		http.StatusCreated)
	var secondary struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &secondary); err != nil || secondary.ID == "" {
		t.Fatalf("could not decode secondary administrator ID: %s (%v)", created, err)
	}
	var primaryID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='primary-admin'").Scan(&primaryID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id IN (?,?)", primaryID, secondary.ID); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	statuses := make(chan int, 2)
	requests := []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/api/v1/users/" + primaryID + "/disable", body: "{}"},
		{method: http.MethodPut, path: "/api/v1/users/" + secondary.ID, body: `{"role":"enroller"}`},
	}
	for _, request := range requests {
		request := request
		go func() {
			<-start
			req := httptest.NewRequest(request.method, request.path, strings.NewReader(request.body))
			req.Header.Set("Authorization", "Bearer concurrent-admin-state-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			statuses <- rec.Code
		}()
	}
	close(start)
	first, second := <-statuses, <-statuses
	if !((first == http.StatusOK && second == http.StatusConflict) ||
		(first == http.StatusConflict && second == http.StatusOK)) {
		t.Fatalf("concurrent disable/demotion responses were %d and %d; expected one success and one last-admin conflict", first, second)
	}

	var activeAdmins int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role='admin' AND disabled=0").Scan(&activeAdmins); err != nil {
		t.Fatal(err)
	}
	if activeAdmins != 1 {
		t.Fatalf("last-admin invariant violated after concurrent disable/demotion: active=%d", activeAdmins)
	}
}

func TestPasswordResetRejectsDisabledAccountWithoutChangingCredential(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "disabled-password-reset.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "disabled-reset-test-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-admin","password":"primary-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "disabled-reset-test-token",
		`{"username":"disabled-user","display_name":"Disabled User","role":"enroller","password":"initial-user-password"}`,
		http.StatusCreated)
	var createdUser struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &createdUser); err != nil || createdUser.ID == "" {
		t.Fatalf("could not decode created user ID: %s (%v)", created, err)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+createdUser.ID+"/disable",
		"disabled-reset-test-token", "{}", http.StatusOK)
	var originalHash string
	if err := db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=?", createdUser.ID).Scan(&originalHash); err != nil {
		t.Fatal(err)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+createdUser.ID+"/password",
		"disabled-reset-test-token", `{"password":"replacement-password-123"}`, http.StatusConflict)

	var currentHash string
	if err := db.QueryRowContext(ctx, "SELECT password_hash FROM users WHERE id=?", createdUser.ID).Scan(&currentHash); err != nil {
		t.Fatal(err)
	}
	if currentHash != originalHash {
		t.Fatal("password reset changed credentials for a disabled account")
	}

	var successfulResetAudits int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='user.password_reset' AND target_id=? AND outcome='success'",
		createdUser.ID).Scan(&successfulResetAudits); err != nil {
		t.Fatal(err)
	}
	if successfulResetAudits != 0 {
		t.Fatalf("rejected password reset wrote a success audit event: %d", successfulResetAudits)
	}
}


func TestDisableUserPreservesActorWhenAdministratorDisablesOwnAccount(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "self-disable-audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	const adminToken = "self-disable-admin-token"
	server := &Server{db: db, testAdminToken: adminToken}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-admin","password":"primary-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", adminToken,
		`{"username":"secondary-admin","display_name":"Secondary Admin","role":"admin","password":"secondary-admin-password"}`,
		http.StatusCreated)
	var secondary struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &secondary); err != nil || secondary.ID == "" {
		t.Fatalf("could not decode secondary administrator ID: %s (%v)", created, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id=?", secondary.ID); err != nil {
		t.Fatal(err)
	}

	sessionToken := "secondary-admin-session-token"
	if _, err := db.ExecContext(ctx, `INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at)
		VALUES(?,?,?,?)`, hash(sessionToken), hash("csrf-token"), secondary.ID,
		time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+secondary.ID+"/disable", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.AddCookie(&http.Cookie{Name: "euryphos_admin_session", Value: sessionToken})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("self-disable returned %d: %s", rec.Code, rec.Body.String())
	}

	var actorID string
	if err := db.QueryRowContext(ctx,
		"SELECT actor_id FROM audit_log WHERE event_type='user.disabled' AND target_id=? AND outcome='success'",
		secondary.ID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if actorID != secondary.ID {
		t.Fatalf("self-disable audit actor = %q, want %q", actorID, secondary.ID)
	}
}

func TestEnableUserAuditsOnlyConditionalStateTransition(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "conditional-user-enable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	const adminToken = "conditional-enable-admin-token"
	server := &Server{db: db, testAdminToken: adminToken}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"primary-admin","password":"primary-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", adminToken,
		`{"username":"managed-user","display_name":"Managed User","role":"enroller","password":"managed-user-password"}`,
		http.StatusCreated)
	var managed struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &managed); err != nil || managed.ID == "" {
		t.Fatalf("could not decode managed user ID: %s (%v)", created, err)
	}

	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+managed.ID+"/disable",
		adminToken, "{}", http.StatusOK)
	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+managed.ID+"/enable",
		adminToken, "{}", http.StatusOK)
	performRequest(t, handler, http.MethodPost, "/api/v1/users/"+managed.ID+"/enable",
		adminToken, "{}", http.StatusOK)

	var enableAudits int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='user.enabled' AND target_id=? AND outcome='success'",
		managed.ID).Scan(&enableAudits); err != nil {
		t.Fatal(err)
	}
	if enableAudits != 1 {
		t.Fatalf("enable success audit count = %d, want exactly one", enableAudits)
	}
}


func TestConfirmAuthenticatedUserRejectsChangedCredentialsAndRole(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "auth-state-race.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := &Server{db: db, testAdminToken: "auth-state-race-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"race-admin","password":"race-admin-password"}`, http.StatusOK)

	var userID, originalHash string
	if err := db.QueryRowContext(ctx, "SELECT id,password_hash FROM users WHERE username='race-admin'").Scan(&userID, &originalHash); err != nil {
		t.Fatal(err)
	}
	updatedHash, err := hashPassword("replacement-password-for-race")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET password_hash=? WHERE id=?", updatedHash, userID); err != nil {
		t.Fatal(err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := confirmAuthenticatedUser(ctx, tx, userID, originalHash, false); err == nil {
		t.Fatal("stale password verifier was accepted after reset")
	}
	_ = tx.Rollback()

	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := confirmAuthenticatedUser(ctx, tx, userID, updatedHash, false); err != nil {
		t.Fatalf("current administrator verifier was rejected: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE users SET role='enroller' WHERE id=?", userID); err != nil {
		t.Fatal(err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := confirmAuthenticatedUser(ctx, tx, userID, updatedHash, false); err == nil {
		t.Fatal("administrator login accepted after role was changed")
	}
	_ = tx.Rollback()

	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := confirmAuthenticatedUser(ctx, tx, userID, updatedHash, true); err != nil {
		t.Fatalf("enrollment credential rejected for active enroller: %v", err)
	}
	_ = tx.Rollback()
}


func TestSelfDisableAuditRetainsActorIdentityAfterSessionRevocation(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "self-disable-audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db, testAdminToken: "self-disable-setup-token"}
	server.initialSetupNATSReadinessOverride = func() bool { return true }
	handler := securityHeaders(routes(server))
	performRequest(t, handler, http.MethodPost, "/api/v1/auth/setup", "",
		`{"username":"first-admin","password":"first-admin-password"}`, http.StatusOK)
	created := performRequest(t, handler, http.MethodPost, "/api/v1/users", "self-disable-setup-token",
		`{"username":"second-admin","display_name":"Second Admin","role":"admin","password":"second-admin-password"}`,
		http.StatusCreated)
	var second struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created, &second); err != nil || second.ID == "" {
		t.Fatalf("could not decode second administrator ID: %s (%v)", created, err)
	}

	var firstID string
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='first-admin'").Scan(&firstID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=0 WHERE id=?", firstID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET is_primary=1 WHERE id=?", second.ID); err != nil {
		t.Fatal(err)
	}

	sessionToken := "self-disable-session-token"
	csrfToken := "self-disable-csrf-token"
	expires := time.Now().UTC().Add(time.Hour).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO admin_sessions(token_hash,csrf_hash,user_id,expires_at) VALUES(?,?,?,?)",
		hash(sessionToken), hash(csrfToken), firstID, expires); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+firstID+"/disable", strings.NewReader("{}"))
	req.AddCookie(&http.Cookie{Name: "euryphos_admin_session", Value: sessionToken})
	req.AddCookie(&http.Cookie{Name: "euryphos_csrf", Value: csrfToken})
	req.Header.Set("X-Euryphos-CSRF", csrfToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("self-disable returned %d: %s", rec.Code, rec.Body.String())
	}

	var actorID string
	if err := db.QueryRowContext(ctx,
		"SELECT actor_id FROM audit_log WHERE event_type='user.disabled' AND target_id=? AND outcome='success' ORDER BY occurred_at DESC LIMIT 1",
		firstID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if actorID != firstID {
		t.Fatalf("self-disable audit actor = %q, want %q", actorID, firstID)
	}
}
