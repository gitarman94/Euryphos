package main

import (
	"context"
	"bytes"
	"net/http"
	"log"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type configExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type settingDefinition struct {
	Key         string
	Default     string
	ValueType   string
	Category    string
	Description string
	MinInt      int64
	MaxInt      int64
	RuntimeBound bool
}

var serverSettingDefaults = []settingDefinition{
	{Key: "devices.online_grace_seconds", Default: "90", ValueType: "integer", Category: "devices", Description: "Seconds without a heartbeat before an approved endpoint is marked offline.", MinInt: 15, MaxInt: 3600, RuntimeBound: true},
	{Key: "jobs.stale_after_seconds", Default: "180", ValueType: "integer", Category: "jobs", Description: "Seconds without a valid job heartbeat/result before a running job target is marked overdue for review.", MinInt: 60, MaxInt: 86400, RuntimeBound: true},
	{Key: "jobs.delivery_ttl_seconds", Default: "", ValueType: "string", Category: "jobs", Description: "Optional delivery lifetime in seconds before an Agent durably accepts a claim. Empty disables delivery expiry; set a positive whole number to enable signed claim expiry. This is separate from the job execution timeout.", RuntimeBound: true},
	{Key: "retention.default_days", Default: "90", ValueType: "integer", Category: "retention", Description: "Default age in days for historical operational data before it becomes eligible for cleanup.", MinInt: 1, MaxInt: 3650},
	{Key: "database.maintenance.enabled", Default: "true", ValueType: "boolean", Category: "database", Description: "Enables scheduled SQLite maintenance tasks."},
	{Key: "database.maintenance.optimize_interval_seconds", Default: "86400", ValueType: "integer", Category: "database", Description: "Minimum interval between SQLite query-planner optimization runs.", MinInt: 3600, MaxInt: 604800},
	{Key: "database.maintenance.wal_monitor_interval_seconds", Default: "300", ValueType: "integer", Category: "database", Description: "Interval for collecting SQLite WAL and database health measurements.", MinInt: 30, MaxInt: 3600},
	{Key: "database.maintenance.integrity_check_interval_seconds", Default: "604800", ValueType: "integer", Category: "database", Description: "Interval between routine SQLite integrity checks.", MinInt: 86400, MaxInt: 2592000},
	{Key: "database.maintenance.deep_check_interval_seconds", Default: "2592000", ValueType: "integer", Category: "database", Description: "Interval between full SQLite integrity checks.", MinInt: 604800, MaxInt: 7776000},
	{Key: "database.maintenance.cleanup_batch_size", Default: "1000", ValueType: "integer", Category: "database", Description: "Maximum historical rows removed by one retention-cleanup batch.", MinInt: 100, MaxInt: 10000},
	{Key: "agents.default_checkin_interval_seconds", Default: "30", ValueType: "integer", Category: "agents", Description: "Suggested default agent check-in interval; local agent policy and configuration remain authoritative.", MinInt: 5, MaxInt: 3600},
	{Key: "jobs.default_timeout_seconds", Default: "14400", ValueType: "integer", Category: "jobs", Description: "Default endpoint job execution timeout.", MinInt: 60, MaxInt: 86400},
	{Key: "jobs.default_retry_limit", Default: "3", ValueType: "integer", Category: "jobs", Description: "Default retry limit for actions explicitly marked safe to retry.", MinInt: 0, MaxInt: 20},
	{Key: "pki.endpoint_certificate_lifetime_days", Default: "365", ValueType: "integer", Category: "certificates", Description: "Lifetime in days for newly issued endpoint device certificates.", MinInt: 1, MaxInt: 3650, RuntimeBound: true},
	{Key: "pki.endpoint_certificate_renewal_window_days", Default: "90", ValueType: "integer", Category: "certificates", Description: "Days before endpoint certificate expiry when automatic renewal becomes eligible.", MinInt: 1, MaxInt: 3650, RuntimeBound: true},
}

type ServerSetting struct {
	Key          string `json:"key"`
	Value        any    `json:"value"`
	DefaultValue any    `json:"default_value"`
	ValueType    string `json:"value_type"`
	Category     string `json:"category"`
	Description  string `json:"description"`
	UpdatedAt    string `json:"updated_at"`
	UpdatedBy    string `json:"updated_by"`
	Editable     bool   `json:"editable"`
	RuntimeStatus string `json:"runtime_status"`
}

// ConfigManager is the single read/write path for persisted server settings.
// Its short-lived cache is refreshed periodically so direct, authorized database
// edits are detected without requiring a server restart.
type ConfigManager struct {
	db          *sql.DB
	mu          sync.RWMutex
	values      map[string]string
	updatedAt   map[string]string
	updatedBy   map[string]string
	loadedAt    time.Time
	refreshAge  time.Duration
}

// seedServerConfig inserts default Server settings when they are missing.
func seedServerConfig(ctx context.Context, exec configExecutor) error {
	for _, def := range serverSettingDefaults {
		if _, err := exec.ExecContext(ctx, `INSERT OR IGNORE INTO server_config
			(setting_key, setting_value, default_value, value_type, category, description)
			VALUES (?, ?, ?, ?, ?, ?)`, def.Key, def.Default, def.Default, def.ValueType, def.Category, def.Description); err != nil {
			return fmt.Errorf("seed server setting %s: %w", def.Key, err)
		}
	}
	return nil
}

// NewConfigManager creates a cached manager for persisted Server settings.
func NewConfigManager(ctx context.Context, db *sql.DB) (*ConfigManager, error) {
	manager := &ConfigManager{
		db: db, values: make(map[string]string), updatedAt: make(map[string]string),
		updatedBy: make(map[string]string), refreshAge: 10 * time.Second,
	}
	if err := manager.Reload(ctx); err != nil {
		return nil, err
	}
	return manager, nil
}

// Reload reloads Server settings from the database.
func (m *ConfigManager) Reload(ctx context.Context) error {
	rows, err := m.db.QueryContext(ctx, `SELECT setting_key, setting_value, updated_at, updated_by
		FROM server_config`)
	if err != nil {
		return fmt.Errorf("read server configuration: %w", err)
	}
	defer rows.Close()
	values := make(map[string]string)
	updatedAt := make(map[string]string)
	updatedBy := make(map[string]string)
	for rows.Next() {
		var key, value, at, by string
		if err := rows.Scan(&key, &value, &at, &by); err != nil {
			return fmt.Errorf("scan server configuration: %w", err)
		}
		values[key], updatedAt[key], updatedBy[key] = value, at, by
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate server configuration: %w", err)
	}
	m.mu.Lock()
	m.values, m.updatedAt, m.updatedBy, m.loadedAt = values, updatedAt, updatedBy, time.Now()
	m.mu.Unlock()
	return nil
}

// refreshIfStale reloads settings when the cache has expired.
func (m *ConfigManager) refreshIfStale(ctx context.Context) error {
	m.mu.RLock()
	stale := m.loadedAt.IsZero() || time.Since(m.loadedAt) >= m.refreshAge
	m.mu.RUnlock()
	if stale {
		return m.Reload(ctx)
	}
	return nil
}

// settingDefinitionFor returns the definition for a supported Server setting.
func settingDefinitionFor(key string) (settingDefinition, bool) {
	for _, def := range serverSettingDefaults {
		if def.Key == key {
			return def, true
		}
	}
	return settingDefinition{}, false
}

// normalizeSettingValue validates and normalizes a setting value.
func normalizeSettingValue(def settingDefinition, value any) (string, error) {
	switch def.ValueType {
	case "integer":
		var parsed int64
		switch v := value.(type) {
		case json.Number:
			n, err := v.Int64()
			if err != nil { return "", errors.New("setting value must be an integer") }
			parsed = n
		case int:
			parsed = int64(v)
		case int64:
			parsed = v
		case float64:
			if v != float64(int64(v)) { return "", errors.New("setting value must be an integer") }
			parsed = int64(v)
		case string:
			n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err != nil { return "", errors.New("setting value must be an integer") }
			parsed = n
		default:
			return "", errors.New("setting value must be an integer")
		}
		if parsed < def.MinInt || parsed > def.MaxInt {
			return "", fmt.Errorf("setting must be between %d and %d", def.MinInt, def.MaxInt)
		}
		return strconv.FormatInt(parsed, 10), nil
	case "boolean":
		v, ok := value.(bool)
		if !ok { return "", errors.New("setting value must be a boolean") }
		return strconv.FormatBool(v), nil
	case "string":
		v, ok := value.(string)
		if !ok || len(v) > 4096 { return "", errors.New("setting value must be a string no longer than 4096 bytes") }
		if def.Key == "jobs.delivery_ttl_seconds" {
			seconds, err := parseDeliveryTTLSeconds(v)
			if err != nil {
				return "", err
			}
			if seconds == 0 {
				return "", nil
			}
			return strconv.FormatInt(seconds, 10), nil
		}
		return v, nil
	default:
		return "", errors.New("unsupported server setting type")
	}
}

// settingJSONValue converts a stored setting into its API representation.
func settingJSONValue(valueType, raw string) any {
	switch valueType {
	case "integer":
		value, err := strconv.ParseInt(raw, 10, 64)
		if err == nil { return value }
	case "boolean":
		value, err := strconv.ParseBool(raw)
		if err == nil { return value }
	}
	return raw
}

// Set validates and persists a Server setting update.
func (m *ConfigManager) Set(ctx context.Context, key string, value any, actor string) (ServerSetting, error) {
	def, ok := settingDefinitionFor(key)
	if !ok {
		return ServerSetting{}, errors.New("setting is not customer-configurable")
	}
	raw, err := normalizeSettingValue(def, value)
	if err != nil { return ServerSetting{}, fmt.Errorf("%s: %w", key, err) }
	result, err := m.db.ExecContext(ctx, `UPDATE server_config
		SET setting_value=?, updated_at=CURRENT_TIMESTAMP, updated_by=?
		WHERE setting_key=?`, raw, actor, key)
	if err != nil { return ServerSetting{}, fmt.Errorf("save server setting: %w", err) }
	if count, _ := result.RowsAffected(); count == 0 {
		return ServerSetting{}, errors.New("server setting has not been initialized; run the database schema upgrade")
	}
	if err := m.Reload(ctx); err != nil { return ServerSetting{}, err }
	items, err := m.List(ctx)
	if err != nil { return ServerSetting{}, err }
	for _, item := range items {
		if item.Key == key { return item, nil }
	}
	return ServerSetting{}, errors.New("updated server setting could not be reloaded")
}

// List returns the current Server settings.
func (m *ConfigManager) List(ctx context.Context) ([]ServerSetting, error) {
	if err := m.refreshIfStale(ctx); err != nil { return nil, err }
	m.mu.RLock()
	values := make(map[string]string, len(m.values))
	updatedAt := make(map[string]string, len(m.updatedAt))
	updatedBy := make(map[string]string, len(m.updatedBy))
	for key, value := range m.values { values[key] = value }
	for key, value := range m.updatedAt { updatedAt[key] = value }
	for key, value := range m.updatedBy { updatedBy[key] = value }
	m.mu.RUnlock()
	items := make([]ServerSetting, 0, len(serverSettingDefaults))
	for _, def := range serverSettingDefaults {
		raw, ok := values[def.Key]
		if !ok { raw = def.Default }
		runtimeStatus := "planned"
		if def.RuntimeBound {
			runtimeStatus = "active"
		}
		items = append(items, ServerSetting{
			Key: def.Key, Value: settingJSONValue(def.ValueType, raw),
			DefaultValue: settingJSONValue(def.ValueType, def.Default), ValueType: def.ValueType,
			Category: def.Category, Description: def.Description, Editable: def.RuntimeBound,
			RuntimeStatus: runtimeStatus,
			UpdatedAt: updatedAt[def.Key], UpdatedBy: updatedBy[def.Key],
		})
	}
	return items, nil
}

// Int returns a setting as an integer.
func (m *ConfigManager) Int(ctx context.Context, key string) (int, error) {
	def, ok := settingDefinitionFor(key)
	if !ok || def.ValueType != "integer" { return 0, errors.New("integer setting is not defined") }
	if err := m.refreshIfStale(ctx); err != nil { return 0, err }
	m.mu.RLock()
	raw, found := m.values[key]
	m.mu.RUnlock()
	if !found { raw = def.Default }
	value, err := strconv.Atoi(raw)
	if err != nil { return 0, fmt.Errorf("invalid stored setting %s: %w", key, err) }
	if int64(value) < def.MinInt || int64(value) > def.MaxInt {
		return 0, fmt.Errorf("stored setting %s is outside its supported range", key)
	}
	return value, nil
}

// String returns a setting as a string.
func (m *ConfigManager) String(ctx context.Context, key string) (string, error) {
	def, ok := settingDefinitionFor(key)
	if !ok || def.ValueType != "string" {
		return "", errors.New("string setting is not defined")
	}
	if err := m.refreshIfStale(ctx); err != nil {
		return "", err
	}
	m.mu.RLock()
	raw, found := m.values[key]
	m.mu.RUnlock()
	if !found {
		raw = def.Default
	}
	if key == "jobs.delivery_ttl_seconds" {
		seconds, err := parseDeliveryTTLSeconds(raw)
		if err != nil {
			return "", fmt.Errorf("invalid stored setting %s: %w", key, err)
		}
		if seconds == 0 {
			return "", nil
		}
		return strconv.FormatInt(seconds, 10), nil
	}
	return raw, nil
}

// parseDeliveryTTLSeconds validates a configured delivery TTL value.
func parseDeliveryTTLSeconds(raw string) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	if strings.TrimSpace(raw) != raw {
		return 0, errors.New("delivery TTL must be empty or a positive whole number of seconds without whitespace")
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 {
		return 0, errors.New("delivery TTL must be empty or a positive whole number of seconds")
	}
	const maxDurationSeconds = int64((1<<63 - 1) / int64(time.Second))
	if seconds > maxDurationSeconds {
		return 0, errors.New("delivery TTL exceeds the maximum representable Go duration")
	}
	return seconds, nil
}

// jobDeliveryTTL returns the configured job delivery TTL.
func (s *Server) jobDeliveryTTL(ctx context.Context) (time.Duration, error) {
	if s == nil || s.config == nil {
		// Tests and pre-configuration bootstrap handlers remain in legacy mode.
		// Production startup installs ConfigManager before serving requests.
		return 0, nil
	}
	raw, err := s.config.String(ctx, "jobs.delivery_ttl_seconds")
	if err != nil {
		return 0, fmt.Errorf("read optional job delivery TTL: %w", err)
	}
	seconds, err := parseDeliveryTTLSeconds(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid configured job delivery TTL: %w", err)
	}
	return time.Duration(seconds) * time.Second, nil
}

// Bool returns a setting as a boolean.
func (m *ConfigManager) Bool(ctx context.Context, key string) (bool, error) {
	def, ok := settingDefinitionFor(key)
	if !ok || def.ValueType != "boolean" { return false, errors.New("boolean setting is not defined") }
	if err := m.refreshIfStale(ctx); err != nil { return false, err }
	m.mu.RLock()
	raw, found := m.values[key]
	m.mu.RUnlock()
	if !found { raw = def.Default }
	value, err := strconv.ParseBool(raw)
	if err != nil { return false, fmt.Errorf("invalid stored setting %s: %w", key, err) }
	return value, nil
}

// listServerSettings returns the Server settings available to an administrator.
func (s *Server) listServerSettings(w http.ResponseWriter, r *http.Request) {
	if s.config == nil {
		write(w, http.StatusServiceUnavailable, response{"error": "server_configuration_unavailable"})
		return
	}
	items, err := s.config.List(r.Context())
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "server_configuration_read_failed"})
		return
	}
	for i := range items {
		switch {
		case items[i].Key == "devices.online_grace_seconds" && s.onlineGraceEnvOverride:
			items[i].Editable = false
			items[i].RuntimeStatus = "environment_override"
		case items[i].Key == "jobs.stale_after_seconds" && s.jobStaleEnvOverride:
			items[i].Editable = false
			items[i].RuntimeStatus = "environment_override"
		}
	}
	write(w, http.StatusOK, response{"items": items})
}

// updateServerSetting validates and stores an administrator setting update.
func (s *Server) updateServerSetting(w http.ResponseWriter, r *http.Request) {
	if s.config == nil {
		write(w, http.StatusServiceUnavailable, response{"error": "server_configuration_unavailable"})
		return
	}
	var input struct {
		Value json.RawMessage `json:"value"`
	}
	if !decode(w, r, &input) {
		return
	}
	if len(input.Value) == 0 {
		write(w, http.StatusBadRequest, response{"error": "setting_value_required"})
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(input.Value))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_setting_value"})
		return
	}
	key := r.PathValue("key")
	definition, exists := settingDefinitionFor(key)
	if !exists {
		write(w, http.StatusBadRequest, response{"error": "setting_update_rejected", "detail": "setting is not customer-configurable"})
		return
	}
	if !definition.RuntimeBound {
		write(w, http.StatusBadRequest, response{"error": "setting_not_runtime_connected"})
		return
	}
	if (key == "devices.online_grace_seconds" && s.onlineGraceEnvOverride) ||
		(key == "jobs.stale_after_seconds" && s.jobStaleEnvOverride) {
		write(w, http.StatusConflict, response{"error": "setting_overridden_by_environment"})
		return
	}
	actor := sessionUserID(r, s.db)
	setting, err := s.config.Set(r.Context(), key, value, actor)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "setting_update_rejected", "detail": err.Error()})
		return
	}
	switch key {
	case "devices.online_grace_seconds":
		seconds, ok := setting.Value.(int64)
		if !ok { write(w, http.StatusInternalServerError, response{"error": "setting_runtime_apply_failed"}); return }
		s.setOnlineGraceDuration(time.Duration(seconds) * time.Second)
	case "jobs.stale_after_seconds":
		seconds, ok := setting.Value.(int64)
		if !ok { write(w, http.StatusInternalServerError, response{"error": "setting_runtime_apply_failed"}); return }
		s.setJobStaleDuration(time.Duration(seconds) * time.Second)
	}
	if err := auditEvent(r.Context(), s.db, r, "user", actor, "server.setting.updated", "success", "setting", key, map[string]any{"key": key}); err != nil {
		log.Printf("server setting %s changed but audit event failed: %v", key, err)
		write(w, http.StatusInternalServerError, response{"error": "setting_updated_audit_write_failed"})
		return
	}
	write(w, http.StatusOK, response{"setting": setting})
}
