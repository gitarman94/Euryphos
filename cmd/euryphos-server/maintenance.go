package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

var maintenanceBackupName = regexpMustCompile("^euryphos-(?:backup|pre-restore)-[0-9]{8}T[0-9]{6}Z-[a-f0-9]{8}\\.sqlite$")

func regexpMustCompile(pattern string) *regexp.Regexp { return regexp.MustCompile(pattern) }

func (s *Server) maintenanceBackupDir() string {
	if strings.TrimSpace(s.backupDir) != "" { return s.backupDir }
	return "/var/lib/euryphos/backups"
}

func (s *Server) maintenanceDatabasePath() string {
	if strings.TrimSpace(s.dbPath) != "" { return s.dbPath }
	var path string
	_ = s.db.QueryRow("PRAGMA database_list").Scan(new(int), new(string), &path)
	return path
}

func (s *Server) maintenanceDatabaseStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		write(w, http.StatusServiceUnavailable, response{"error": "database_unavailable"})
		return
	}
	var pageCount, freePages, pageSize, busyTimeout int64
	var journalMode string
	for _, item := range []struct { query string; dest any }{
		{"PRAGMA page_count", &pageCount}, {"PRAGMA freelist_count", &freePages},
		{"PRAGMA page_size", &pageSize}, {"PRAGMA busy_timeout", &busyTimeout},
		{"PRAGMA journal_mode", &journalMode},
	} {
		if err := s.db.QueryRowContext(ctx, item.query).Scan(item.dest); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "database_status_failed"})
			return
		}
	}
	path := s.maintenanceDatabasePath()
	var databaseBytes, walBytes, shmBytes int64
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() { databaseBytes = info.Size() }
	for suffix, target := range map[string]*int64{"-wal": &walBytes, "-shm": &shmBytes} {
		if info, err := os.Stat(path + suffix); err == nil && info.Mode().IsRegular() { *target = info.Size() }
	}
	var deviceCount, activeUsers, queuedJobs, auditEvents int64
	_ = s.db.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&deviceCount)
	_ = s.db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE disabled=0").Scan(&activeUsers)
	_ = s.db.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE status IN ('queued','running')").Scan(&queuedJobs)
	_ = s.db.QueryRowContext(ctx, "SELECT count(*) FROM audit_log").Scan(&auditEvents)
	write(w, http.StatusOK, response{
		"status": "connected", "engine": "SQLite", "journal_mode": journalMode,
		"page_count": pageCount, "free_pages": freePages, "page_size": pageSize,
		"database_bytes": databaseBytes, "wal_bytes": walBytes, "shm_bytes": shmBytes,
		"busy_timeout_ms": busyTimeout, "device_count": deviceCount, "active_accounts": activeUsers,
		"queued_or_running_jobs": queuedJobs, "audit_event_count": auditEvents,
		"backup_count": s.countMaintenanceBackups(),
	})
}

type maintenanceBackup struct {
	Name string `json:"name"`
	SizeBytes int64 `json:"size_bytes"`
	Modified string `json:"modified_at"`
	SHA256 string `json:"sha256,omitempty"`
}

func (s *Server) listMaintenanceBackupFiles() ([]maintenanceBackup, error) {
	dir := s.maintenanceBackupDir()
	if err := os.MkdirAll(dir, 0700); err != nil { return nil, err }
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("backup directory must be a private, non-symlink directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil { return nil, err }
	items := make([]maintenanceBackup, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !maintenanceBackupName.MatchString(name) { continue }
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 { continue }
		items = append(items, maintenanceBackup{Name: name, SizeBytes: info.Size(), Modified: info.ModTime().UTC().Format(time.RFC3339Nano)})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Modified > items[j].Modified })
	return items, nil
}

func (s *Server) countMaintenanceBackups() int {
	items, err := s.listMaintenanceBackupFiles()
	if err != nil { return 0 }
	return len(items)
}

func (s *Server) listMaintenanceBackups(w http.ResponseWriter, r *http.Request) {
	items, err := s.listMaintenanceBackupFiles()
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "backup_list_failed"}); return }
	write(w, http.StatusOK, response{"items": items, "count": len(items)})
}

func (s *Server) downloadMaintenanceBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !maintenanceBackupName.MatchString(name) || filepath.Base(name) != name {
		write(w, http.StatusBadRequest, response{"error": "invalid_backup_name"}); return
	}
	path := filepath.Join(s.maintenanceBackupDir(), name)
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) { write(w, http.StatusNotFound, response{"error": "backup_not_found"}) } else { write(w, http.StatusInternalServerError, response{"error": "backup_unavailable"}) }
		return
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 {
		write(w, http.StatusNotFound, response{"error": "backup_not_found"}); return
	}
	file, err := os.Open(path)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "backup_unavailable"}); return }
	defer file.Close()
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

func privateDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil { return err }
	info, err := os.Lstat(path)
	if err != nil { return err }
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return errors.New("backup location is not a normal directory") }
	if info.Mode().Perm() != 0700 {
		if err := os.Chmod(path, 0700); err != nil { return fmt.Errorf("secure backup directory permissions: %w", err) }
	}
	return nil
}

func sqliteSnapshot(ctx context.Context, db *sql.DB, destination string) error {
	if _, err := os.Lstat(destination); err == nil { return errors.New("backup destination already exists") } else if !errors.Is(err, os.ErrNotExist) { return err }
	quoted := strings.ReplaceAll(destination, "'", "''")
	if _, err := db.ExecContext(ctx, "VACUUM INTO '"+quoted+"'"); err != nil { return fmt.Errorf("create consistent SQLite snapshot: %w", err) }
	if err := os.Chmod(destination, 0600); err != nil { _ = os.Remove(destination); return fmt.Errorf("secure SQLite snapshot permissions: %w", err) }
	return nil
}

func openSQLiteReadOnly(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil { return nil, err }
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String()
	// A completed backup is immutable. This read-only URI prevents SQLite
	// from creating WAL/SHM sidecars alongside the protected backup file.
	db, err := sql.Open("sqlite", uri+"?mode=ro&immutable=1&_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)")
	if err != nil { return nil, err }
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil { _ = db.Close(); return nil, err }
	return db, nil
}

func verifySQLiteBackup(path string) error {
	info, err := os.Lstat(path)
	if err != nil { return err }
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 { return errors.New("backup must be a non-empty regular file") }
	db, err := openSQLiteReadOnly(path)
	if err != nil { return fmt.Errorf("open backup read-only: %w", err) }
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var quick string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&quick); err != nil || quick != "ok" {
		if err != nil { return fmt.Errorf("SQLite backup quick_check failed: %w", err) }
		return fmt.Errorf("SQLite backup quick_check reported: %s", quick)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil { return fmt.Errorf("SQLite backup foreign_key_check failed: %w", err) }
	violations := 0
	for rows.Next() { violations++ }
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil { return fmt.Errorf("read SQLite backup foreign_key_check: %w", rowsErr) }
	if violations != 0 { return fmt.Errorf("SQLite backup has %d foreign-key violation(s)", violations) }
	var requiredTables int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('schema_migrations','users','devices','audit_log')").Scan(&requiredTables); err != nil {
		return fmt.Errorf("inspect SQLite backup schema: %w", err)
	}
	if requiredTables != 4 { return errors.New("backup does not contain the required Euryphos tables") }
	var activeAdmins int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role='admin' AND disabled=0").Scan(&activeAdmins); err != nil {
		return fmt.Errorf("inspect backup administrator accounts: %w", err)
	}
	if activeAdmins < 1 { return errors.New("backup has no active administrator account") }
	return nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil { return "", err }
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func (s *Server) createMaintenanceBackup(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	dir := s.maintenanceBackupDir()
	if err := privateDirectory(dir); err != nil { write(w, http.StatusInternalServerError, response{"error": "backup_directory_unavailable"}); return }
	now := time.Now().UTC()
	name := "euryphos-backup-" + now.Format("20060102T150405Z") + "-" + uuid()[:8] + ".sqlite"
	path := filepath.Join(dir, name)
	if err := sqliteSnapshot(ctx, s.db, path); err != nil { write(w, http.StatusInternalServerError, response{"error": "backup_create_failed", "detail": err.Error()}); return }
	if err := verifySQLiteBackup(path); err != nil { _ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_verification_failed"}); return }
	checksum, err := hashFile(path)
	if err != nil { _ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_checksum_failed"}); return }
	info, err := os.Stat(path)
	if err != nil { _ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_stat_failed"}); return }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { _ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_audit_failed"}); return }
	defer tx.Rollback()
	if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db), "database.backup.created", "success",
		"database_backup", name, map[string]any{"size_bytes": info.Size(), "sha256": checksum}); err != nil {
		_ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_audit_failed"}); return
	}
	if err := tx.Commit(); err != nil { _ = os.Remove(path); write(w, http.StatusInternalServerError, response{"error": "backup_audit_commit_failed"}); return }
	write(w, http.StatusCreated, response{"backup": maintenanceBackup{Name: name, SizeBytes: info.Size(), Modified: info.ModTime().UTC().Format(time.RFC3339Nano), SHA256: checksum}})
}

func (s *Server) maintenanceDatabaseCheck(w http.ResponseWriter, r *http.Request) {
	var input struct { Mode string `json:"mode"` }
	if !decode(w, r, &input) { return }
	input.Mode = strings.ToLower(strings.TrimSpace(input.Mode))
	if input.Mode == "" { input.Mode = "quick" }
	if input.Mode != "quick" && input.Mode != "full" { write(w, http.StatusBadRequest, response{"error": "invalid_check_mode"}); return }
	timeout := 30*time.Second
	pragma := "PRAGMA quick_check"
	if input.Mode == "full" { timeout = 2*time.Minute; pragma = "PRAGMA integrity_check" }
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, pragma)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "database_check_failed"}); return }
	checks := make([]string, 0, 8)
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil { _ = rows.Close(); write(w, http.StatusInternalServerError, response{"error": "database_check_failed"}); return }
		if len(checks) < 100 { checks = append(checks, result) }
	}
	rowsErr := rows.Err()
	_ = rows.Close()
	if rowsErr != nil { write(w, http.StatusInternalServerError, response{"error": "database_check_failed"}); return }
	ok := len(checks) == 1 && checks[0] == "ok"
	fkRows, fkErr := s.db.QueryContext(ctx, "PRAGMA foreign_key_check")
	fkViolations := 0
	if fkErr == nil {
		for fkRows.Next() { fkViolations++ }
		fkErr = fkRows.Err()
		_ = fkRows.Close()
	}
	if fkErr != nil { write(w, http.StatusInternalServerError, response{"error": "database_foreign_key_check_failed"}); return }
	ok = ok && fkViolations == 0
	outcome := "success"
	if !ok { outcome = "failed" }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "database_check_audit_failed"}); return }
	defer tx.Rollback()
	if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db), "database.integrity_check", outcome,
		"database", input.Mode, map[string]any{"results": checks, "foreign_key_violations": fkViolations}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_check_audit_failed"}); return
	}
	if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "database_check_audit_failed"}); return }
	status := http.StatusOK
	if !ok { status = http.StatusServiceUnavailable }
	write(w, status, response{"status": outcome, "mode": input.Mode, "results": checks, "foreign_key_violations": fkViolations})
}

func (s *Server) optimizeMaintenanceDatabase(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, "PRAGMA optimize"); err != nil { write(w, http.StatusInternalServerError, response{"error": "database_optimize_failed"}); return }
	var busy, logPages, checkpointedPages int
	if err := s.db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &logPages, &checkpointedPages); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_checkpoint_failed"}); return
	}
	outcome := "success"
	if busy != 0 { outcome = "partial" }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil { write(w, http.StatusInternalServerError, response{"error": "database_maintenance_audit_failed"}); return }
	defer tx.Rollback()
	if err := auditEvent(ctx, tx, r, "user", sessionUserID(r, s.db), "database.maintenance.executed", outcome,
		"database", "sqlite", map[string]any{"operation": "optimize_and_passive_checkpoint", "busy": busy,
			"log_pages": logPages, "checkpointed_pages": checkpointedPages}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_maintenance_audit_failed"}); return
	}
	if err := tx.Commit(); err != nil { write(w, http.StatusInternalServerError, response{"error": "database_maintenance_audit_failed"}); return }
	write(w, http.StatusOK, response{"status": outcome, "busy": busy, "log_pages": logPages, "checkpointed_pages": checkpointedPages})
}

func runRestoreDatabaseCLI(args []string) error {
	if os.Geteuid() != 0 { return errors.New("restore-database must be run as root through the Euryphos host installer") }
	if len(args) != 1 { return errors.New("usage: euryphos-server restore-database <backup-file-name>") }
	name := args[0]
	if !maintenanceBackupName.MatchString(name) || filepath.Base(name) != name { return errors.New("invalid backup file name") }
	serviceState, err := exec.Command("systemctl", "show", "--property=ActiveState", "--value", "euryphos.service").Output()
	if err != nil { return fmt.Errorf("could not confirm that euryphos.service is stopped: %w", err) }
	state := strings.TrimSpace(string(serviceState))
	if state != "inactive" && state != "failed" { return fmt.Errorf("euryphos.service must be stopped before database restore (current state: %s)", state) }
	dbPath := env("EURYPHOS_DB_PATH", "/var/lib/euryphos/euryphos.db")
	backupDir := env("EURYPHOS_BACKUP_DIR", "/var/lib/euryphos/backups")
	rollbackName, err := restoreSQLiteDatabase(dbPath, backupDir, name)
	if err != nil { return err }
	fmt.Printf("Database restored. A pre-restore snapshot was saved as %s.\n", rollbackName)
	fmt.Println("Start euryphos.service and verify /api/health and administrator sign-in before resuming operations.")
	return nil
}

func validateSQLiteSidecars(dbPath string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := dbPath + suffix
		info, err := os.Lstat(sidecar)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect SQLite sidecar %s: %w", sidecar, err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe SQLite sidecar file: %s", sidecar)
		}
	}
	return nil
}

func restoreSQLiteDatabase(dbPath, backupDir, name string) (string, error) {
	if !maintenanceBackupName.MatchString(name) || filepath.Base(name) != name { return "", errors.New("invalid backup file name") }
	if err := privateDirectory(backupDir); err != nil { return "", fmt.Errorf("secure backup directory: %w", err) }
	source := filepath.Join(backupDir, name)
	if err := verifySQLiteBackup(source); err != nil { return "", fmt.Errorf("selected backup failed validation: %w", err) }
	dbInfo, err := os.Lstat(dbPath)
	if err != nil { return "", fmt.Errorf("locate current SQLite database: %w", err) }
	if !dbInfo.Mode().IsRegular() || dbInfo.Mode()&os.ModeSymlink != 0 { return "", errors.New("current database must be a regular non-symlink file") }
	stat, ok := dbInfo.Sys().(*syscall.Stat_t)
	if !ok { return "", errors.New("could not read current database ownership") }
	// Inspect sidecars before SQLite opens the live database. In particular,
	// never let a WAL/SHM symlink be followed during the checkpoint below.
	if err := validateSQLiteSidecars(dbPath); err != nil {
		return "", fmt.Errorf("validate current SQLite sidecars before restore: %w", err)
	}

	now := time.Now().UTC()
	rollbackName := "euryphos-pre-restore-" + now.Format("20060102T150405Z") + "-" + uuid()[:8] + ".sqlite"
	rollbackPath := filepath.Join(backupDir, rollbackName)
	db, err := openDatabase(dbPath)
	if err != nil { return "", fmt.Errorf("open current database before restore: %w", err) }
	var busy, logPages, checkpointed int
	err = db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed)
	if err == nil && busy != 0 { err = errors.New("SQLite reported active readers or writers during restore preflight") }
	if err == nil { err = sqliteSnapshot(context.Background(), db, rollbackPath) }
	closeErr := db.Close()
	if err != nil { _ = os.Remove(rollbackPath); return "", fmt.Errorf("preserve current database before restore: %w", err) }
	if closeErr != nil { _ = os.Remove(rollbackPath); return "", fmt.Errorf("close current database before restore: %w", closeErr) }
	if err := os.Chown(rollbackPath, int(stat.Uid), int(stat.Gid)); err != nil { _ = os.Remove(rollbackPath); return "", fmt.Errorf("preserve backup ownership: %w", err) }
	if err := verifySQLiteBackup(rollbackPath); err != nil { _ = os.Remove(rollbackPath); return "", fmt.Errorf("pre-restore snapshot verification failed: %w", err) }

	if err := validateSQLiteSidecars(dbPath); err != nil {
		_ = os.Remove(rollbackPath)
		return "", fmt.Errorf("revalidate SQLite sidecars after checkpoint: %w", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := dbPath + suffix
		if _, err := os.Lstat(sidecar); err == nil {
			if err := os.Remove(sidecar); err != nil {
				_ = os.Remove(rollbackPath)
				return "", fmt.Errorf("remove checkpointed SQLite sidecar: %w", err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(rollbackPath)
			return "", err
		}
	}
	staging := dbPath + ".restore-staging-" + uuid()
	input, err := os.Open(source)
	if err != nil { _ = os.Remove(rollbackPath); return "", fmt.Errorf("open selected database backup: %w", err) }
	output, err := os.OpenFile(staging, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil { _ = input.Close(); _ = os.Remove(rollbackPath); return "", fmt.Errorf("create restored database staging file: %w", err) }
	_, copyErr := io.Copy(output, input)
	inputCloseErr := input.Close()
	syncErr := output.Sync()
	outputCloseErr := output.Close()
	if copyErr != nil || inputCloseErr != nil || syncErr != nil || outputCloseErr != nil {
		_ = os.Remove(staging); _ = os.Remove(rollbackPath); return "", errors.New("could not stage the selected database backup")
	}
	if err := os.Chown(staging, int(stat.Uid), int(stat.Gid)); err != nil { _ = os.Remove(staging); _ = os.Remove(rollbackPath); return "", fmt.Errorf("set restored database ownership: %w", err) }
	if err := os.Chmod(staging, 0600); err != nil { _ = os.Remove(staging); _ = os.Remove(rollbackPath); return "", fmt.Errorf("secure restored database permissions: %w", err) }
	if err := verifySQLiteBackup(staging); err != nil { _ = os.Remove(staging); _ = os.Remove(rollbackPath); return "", fmt.Errorf("staged database verification failed: %w", err) }

	oldPath := dbPath + ".before-restore-" + uuid()
	if err := os.Rename(dbPath, oldPath); err != nil { _ = os.Remove(staging); _ = os.Remove(rollbackPath); return "", fmt.Errorf("stage original database for rollback: %w", err) }
	restoreFailed := func(cause error) (string, error) {
		_ = os.Remove(dbPath + "-wal"); _ = os.Remove(dbPath + "-shm"); _ = os.Remove(dbPath)
		if renameErr := os.Rename(oldPath, dbPath); renameErr != nil { return "", fmt.Errorf("%v; automatic rollback failed: %w (original database remains at %s)", cause, renameErr, oldPath) }
		_ = os.Remove(staging); _ = os.Remove(rollbackPath)
		return "", cause
	}
	if err := os.Rename(staging, dbPath); err != nil { return restoreFailed(fmt.Errorf("activate restored database: %w", err)) }
	if err := verifySQLiteBackup(dbPath); err != nil { return restoreFailed(fmt.Errorf("restored database failed post-activation verification: %w", err)) }

	restored, err := openDatabase(dbPath)
	if err != nil { return restoreFailed(fmt.Errorf("open restored database for audit: %w", err)) }
	tx, err := restored.Begin()
	if err == nil {
		details, _ := json.Marshal(map[string]any{"backup": name, "rollback_snapshot": rollbackName})
		_, err = tx.Exec("INSERT INTO audit_log(occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id,source_ip,user_agent,details_json) VALUES(?,?,?,?,?,?,?,?,?,?)",
			time.Now().UTC().Format(time.RFC3339Nano), "installer", "root", "database.restore.completed",
			"success", "database", name, "local-installer", "", string(details))
		if err == nil { err = tx.Commit() } else { _ = tx.Rollback() }
	}
	closeRestoredErr := restored.Close()
	if err != nil { return restoreFailed(fmt.Errorf("record database restore audit event: %w", err)) }
	if closeRestoredErr != nil { return restoreFailed(fmt.Errorf("close restored database after audit: %w", closeRestoredErr)) }
	if err := os.Remove(oldPath); err != nil {
		return "", fmt.Errorf("database restored and audited, but temporary rollback file %s could not be removed: %w; verified rollback snapshot is %s", oldPath, err, rollbackName)
	}
	if dir, err := os.Open(filepath.Dir(dbPath)); err == nil { _ = dir.Sync(); _ = dir.Close() }
	return rollbackName, nil
}
