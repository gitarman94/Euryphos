package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMaintenanceSetupRetiredDeviceInventoryRequiresScopedReadOnlyCapability(t *testing.T) {
	capability := newSetupPKIAuditTestCapability(t)
	defer capability.DB.Close()
	for _, statement := range []string{
		"CREATE TABLE devices (id TEXT PRIMARY KEY, hostname TEXT NOT NULL DEFAULT '')",
		"CREATE TABLE device_certificate_rotations (id TEXT, device_id TEXT, status TEXT, finalized_at TEXT, rolled_back_at TEXT, previous_certificate_chain_pem TEXT, previous_serial_number TEXT, previous_fingerprint_sha256 TEXT, previous_issued_at TEXT, previous_expires_at TEXT)",
	} {
		if _, err := capability.DB.Exec(statement); err != nil { t.Fatal(err) }
	}
	request := func(remote, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/setup/pki-inventory/retired-device-certificates?page=1&page_size=10", nil)
		r.RemoteAddr = remote
		if token != "" { r.Header.Set("Authorization", "Bearer "+token) }
		w := httptest.NewRecorder()
		capability.Handler.ServeHTTP(w, r)
		return w
	}
	if got := request("192.0.2.4:5000", capability.InventoryToken); got.Code != http.StatusForbidden { t.Fatalf("public inventory status=%d want=403", got.Code) }
	if got := request("127.0.0.1:5000", ""); got.Code != http.StatusUnauthorized { t.Fatalf("missing token status=%d want=401", got.Code) }
	if got := request("127.0.0.1:5000", capability.Token); got.Code != http.StatusUnauthorized { t.Fatalf("audit-write token must not grant inventory access: status=%d", got.Code) }
	valid := request("127.0.0.1:5000", capability.InventoryToken)
	if valid.Code != http.StatusOK { t.Fatalf("valid inventory capability status=%d body=%s", valid.Code, valid.Body.String()) }
	if strings.Contains(strings.ToLower(valid.Body.String()), "private key") { t.Fatal("inventory response exposed private key material") }
}
