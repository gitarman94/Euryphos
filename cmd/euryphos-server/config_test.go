package main

import (
	"database/sql"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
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

	if _, err := manager.Set(ctx, "retention.default_days", json.Number("45"), "test-admin"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db); err != nil { t.Fatalf("second migrate: %v", err) }
	if err := manager.Reload(ctx); err != nil { t.Fatal(err) }
	value, err = manager.Int(ctx, "retention.default_days")
	if err != nil { t.Fatal(err) }
	if value != 45 { t.Fatalf("retention after schema re-run = %d, want preserved value 45", value) }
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
