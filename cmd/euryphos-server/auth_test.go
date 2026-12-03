package main

import (
	"context"
	"net/http"
	"path/filepath"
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
