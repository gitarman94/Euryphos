package main

import (
	"database/sql"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func newConfigTestDB(t *testing.T) (*sql.DB, context.Context) {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "euryphos.db"))
	if err != nil { t.Fatal(err) }
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		_ = db.Close()
		t.Fatalf("migrate test database: %v", err)
	}
	t.Cleanup(func(){ _ = db.Close() })
	return db, ctx
}

func TestConfigManagerDefaultsAndCustomerOverrideSurviveMigrate(t *testing.T) {
	db, ctx := newConfigTestDB(t)
	manager, err := NewConfigManager(ctx, db)
	if err != nil { t.Fatal(err) }
	value, err := manager.Int(ctx, "retention.default_days")
	if err != nil { t.Fatal(err) }
	if value != 90 { t.Fatalf("default retention = %d, want 90", value) }

	lifetime, err := manager.Int(ctx, "pki.endpoint_certificate_lifetime_days")
	if err != nil || lifetime != 365 { t.Fatalf("endpoint certificate lifetime default = %d, err=%v; want 365", lifetime, err) }
	window, err := manager.Int(ctx, "pki.endpoint_certificate_renewal_window_days")
	if err != nil || window != 90 { t.Fatalf("endpoint certificate renewal window default = %d, err=%v; want 90", window, err) }
	if _, err := manager.Set(ctx, "pki.endpoint_certificate_lifetime_days", json.Number("730"), "test-admin"); err != nil { t.Fatal(err) }
	if _, err := manager.Set(ctx, "pki.endpoint_certificate_renewal_window_days", json.Number("120"), "test-admin"); err != nil { t.Fatal(err) }
	lifetime, err = manager.Int(ctx, "pki.endpoint_certificate_lifetime_days")
	if err != nil || lifetime != 730 { t.Fatalf("endpoint certificate lifetime override = %d, err=%v; want 730", lifetime, err) }
	window, err = manager.Int(ctx, "pki.endpoint_certificate_renewal_window_days")
	if err != nil || window != 120 { t.Fatalf("endpoint certificate renewal window override = %d, err=%v; want 120", window, err) }

	if _, err := manager.Set(ctx, "retention.default_days", json.Number("45"), "test-admin"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil { t.Fatalf("second migrate: %v", err) }
	if err := manager.Reload(ctx); err != nil { t.Fatal(err) }
	value, err = manager.Int(ctx, "retention.default_days")
	if err != nil { t.Fatal(err) }
	if value != 45 { t.Fatalf("retention after schema re-run = %d, want preserved value 45", value) }
}

func TestEndpointCertificatePolicyReadsCustomerOverrides(t *testing.T) {
	db, ctx := newConfigTestDB(t)
	manager, err := NewConfigManager(ctx, db)
	if err != nil { t.Fatal(err) }
	server := &Server{config: manager}

	lifetime, err := server.endpointDeviceCertificateLifetime(ctx)
	if err != nil || lifetime != 365*24*time.Hour {
		t.Fatalf("default endpoint certificate lifetime = %s, err=%v", lifetime, err)
	}
	window, err := server.endpointDeviceCertificateRenewalWindow(ctx)
	if err != nil || window != 90*24*time.Hour {
		t.Fatalf("default endpoint renewal window = %s, err=%v", window, err)
	}
	if _, err := manager.Set(ctx, "pki.endpoint_certificate_lifetime_days", json.Number("730"), "test-admin"); err != nil { t.Fatal(err) }
	if _, err := manager.Set(ctx, "pki.endpoint_certificate_renewal_window_days", json.Number("45"), "test-admin"); err != nil { t.Fatal(err) }
	lifetime, err = server.endpointDeviceCertificateLifetime(ctx)
	if err != nil || lifetime != 730*24*time.Hour {
		t.Fatalf("configured endpoint certificate lifetime = %s, err=%v", lifetime, err)
	}
	window, err = server.endpointDeviceCertificateRenewalWindow(ctx)
	if err != nil || window != 45*24*time.Hour {
		t.Fatalf("configured endpoint renewal window = %s, err=%v", window, err)
	}
}

func TestConfigManagerValidatesTypesAndRanges(t *testing.T) {
	db, ctx := newConfigTestDB(t)
	manager, err := NewConfigManager(ctx, db)
	if err != nil { t.Fatal(err) }

	cases := []struct{
		key string
		value any
	}{
		{"retention.default_days", json.Number("0")},
		{"retention.default_days", json.Number("3651")},
		{"retention.default_days", "not-an-integer"},
		{"database.maintenance.enabled", "true"},
		{"pki.endpoint_certificate_lifetime_days", json.Number("0")},
		{"pki.endpoint_certificate_renewal_window_days", json.Number("3651")},
		{"unknown.setting", json.Number("1")},
	}
	for _, tc := range cases {
		if _, err := manager.Set(ctx, tc.key, tc.value, "test-admin"); err == nil {
			t.Errorf("Set(%q, %#v) unexpectedly succeeded", tc.key, tc.value)
		}
	}
}

func TestConfigManagerReadsDirectDatabaseEditsAfterReload(t *testing.T) {
	db, ctx := newConfigTestDB(t)
	manager, err := NewConfigManager(ctx, db)
	if err != nil { t.Fatal(err) }

	if _, err := db.ExecContext(ctx, "UPDATE server_config SET setting_value='60' WHERE setting_key='retention.default_days'"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(ctx); err != nil { t.Fatal(err) }
	value, err := manager.Int(ctx, "retention.default_days")
	if err != nil { t.Fatal(err) }
	if value != 60 { t.Fatalf("direct database override = %d, want 60", value) }
}

func TestDeliveryTTLIsDisabledByDefaultAndRequiresExplicitPositiveSeconds(t *testing.T) {
	db, ctx := newConfigTestDB(t)
	manager, err := NewConfigManager(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := manager.String(ctx, "jobs.delivery_ttl_seconds")
	if err != nil || raw != "" {
		t.Fatalf("default delivery TTL = %q, err=%v; want disabled/empty", raw, err)
	}
	for _, invalid := range []string{"0", "-1", "1.5", " 30", "30 ", "not-seconds", "9223372037"} {
		if _, err := manager.Set(ctx, "jobs.delivery_ttl_seconds", invalid, "test-admin"); err == nil {
			t.Errorf("accepted invalid delivery TTL %q", invalid)
		}
	}
	if _, err := manager.Set(ctx, "jobs.delivery_ttl_seconds", "900", "test-admin"); err != nil {
		t.Fatalf("set explicit delivery TTL: %v", err)
	}
	raw, err = manager.String(ctx, "jobs.delivery_ttl_seconds")
	if err != nil || raw != "900" {
		t.Fatalf("configured delivery TTL = %q, err=%v; want 900", raw, err)
	}
	if _, err := manager.Set(ctx, "jobs.delivery_ttl_seconds", "", "test-admin"); err != nil {
		t.Fatalf("disable delivery TTL: %v", err)
	}
	raw, err = manager.String(ctx, "jobs.delivery_ttl_seconds")
	if err != nil || raw != "" {
		t.Fatalf("disabled delivery TTL = %q, err=%v; want empty", raw, err)
	}
}
