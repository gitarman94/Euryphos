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
