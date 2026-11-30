package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	setupOperationJournalVersion = 1
	setupOperationJournalMaxBytes = 1 << 20
)

var setupOperationIDPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var setupOperationFilenamePattern = regexp.MustCompile("^[a-f0-9]{32}\\.json$")

// setupOperationStore keeps workstation-side lifecycle evidence. It never
// stores SSH credentials, private keys, access tokens, or installer bytes.
type setupOperationStore struct {
	mu        sync.Mutex
	directory string
}

type setupOperationRecord struct {
	Version      int                    `json:"version"`
	ID           string                 `json:"id"`
	Kind         string                 `json:"kind"`
	State        string                 `json:"state"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
	ApprovedAt   *time.Time             `json:"approved_at,omitempty"`
	ExecutionStartedAt *time.Time        `json:"execution_started_at,omitempty"`
	FinishedAt   *time.Time             `json:"finished_at,omitempty"`
	RemoteConfigBackupPath string       `json:"remote_config_backup_path,omitempty"`
	RemoteConfigBackupSHA256 string     `json:"remote_config_backup_sha256,omitempty"`
	RemoteConfigBackupSizeBytes int64   `json:"remote_config_backup_size_bytes,omitempty"`
	RemoteConfigBackupMode string       `json:"remote_config_backup_mode,omitempty"`
	Target       setupOperationTarget   `json:"target"`
	Plan         setupOperationPlan    `json:"plan"`
	Steps        []setupOperationStep   `json:"steps"`
	LastError    string                 `json:"last_error,omitempty"`
	Reconcile    bool                   `json:"reconcile_required,omitempty"`
}

type setupOperationTarget struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	Fingerprint  string `json:"host_key_fingerprint,omitempty"`
	OS           string `json:"os,omitempty"`
	Version      string `json:"os_version,omitempty"`
	Architecture string `json:"architecture,omitempty"`
}

type setupOperationPlan struct {
	Digest          string    `json:"digest"`
	TargetSnapshot  targetState `json:"target_snapshot"`
	Existing        *setupExistingDeploymentFacts `json:"existing,omitempty"`
	Profile         string    `json:"profile"`
	SourceCommit    string    `json:"source_commit"`
	InstallerSHA256 string    `json:"installer_sha256"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	Actions         []string  `json:"actions"`
	Operation       string    `json:"operation,omitempty"`
	ManifestSHA256  string    `json:"manifest_sha256,omitempty"`
	DeploymentID    string    `json:"deployment_id,omitempty"`
	MasterNodeID    string    `json:"master_node_id,omitempty"`
	BeforeMasterVersion string `json:"before_master_version,omitempty"`
	AfterMasterVersion  string `json:"after_master_version,omitempty"`
	ServiceState       string `json:"service_state,omitempty"`
	DatabasePath       string `json:"database_path,omitempty"`
	DatabaseSizeBytes  int64  `json:"database_size_bytes,omitempty"`
	ConfigSHA256       string `json:"config_sha256,omitempty"`
	ConfigSizeBytes    int64  `json:"config_size_bytes,omitempty"`
	ConfigMode         string `json:"config_mode,omitempty"`
	APIListenPort      int    `json:"api_listen_port,omitempty"`
	UIListenPort       int    `json:"ui_listen_port,omitempty"`
}

type setupOperationStep struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	State      string     `json:"state"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Detail     string     `json:"detail,omitempty"`
}

func openDefaultSetupOperationStore() (*setupOperationStore, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate workstation configuration directory: %w", err)
	}
	store, err := openSetupOperationStore(filepath.Join(configDir, "Euryphos", "Setup", "operations"))
	if err != nil {
		return nil, err
	}
	if err := store.RecoverActive(); err != nil {
		return nil, fmt.Errorf("reconcile interrupted workstation Setup operations: %w", err)
	}
	return store, nil
}

func openSetupOperationStore(directory string) (*setupOperationStore, error) {
	if strings.TrimSpace(directory) == "" {
		return nil, errors.New("operation journal directory is required")
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return nil, fmt.Errorf("resolve operation journal directory: %w", err)
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return nil, fmt.Errorf("create operation journal directory: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, fmt.Errorf("inspect operation journal directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("operation journal path must be a real directory, not a symlink or special file")
	}
	if err := os.Chmod(absolute, 0700); err != nil {
		return nil, fmt.Errorf("restrict operation journal directory permissions: %w", err)
	}
	return &setupOperationStore{directory: absolute}, nil
}

func newSetupOperationRecord(plan *setupPlan, kind string) (setupOperationRecord, error) {
	if plan == nil || plan.targetRef == nil {
		return setupOperationRecord{}, errors.New("cannot journal an incomplete Setup plan")
	}
	target := plan.Target
	record := setupOperationRecord{
		Version: setupOperationJournalVersion,
		ID:      plan.ID,
		Kind:    kind,
		State:   "planned",
		CreatedAt: plan.CreatedAt.UTC(),
		UpdatedAt: time.Now().UTC(),
		Target: setupOperationTarget{
			Host: target.Host, Port: target.Port, Username: target.Username,
			Fingerprint: target.Fingerprint, OS: target.OS, Version: target.Version,
			Architecture: target.Architecture,
		},
		Plan: setupOperationPlan{
			Digest: plan.Digest, Profile: plan.Profile, SourceCommit: plan.SourceCommit,
			InstallerSHA256: plan.InstallerSHA256, CreatedAt: plan.CreatedAt.UTC(),
			ExpiresAt: plan.ExpiresAt.UTC(), Actions: append([]string(nil), plan.Actions...),
			Operation: plan.Operation, TargetSnapshot: plan.Target, Existing: plan.Existing,
		},
		Steps: []setupOperationStep{
			{ID: "preflight", Label: "Inspect target and validate package sources", State: "succeeded", Detail: "The target passed the reviewed Basic-profile preflight."},
			{ID: "transfer_installer", Label: "Transfer pinned installer over SSH", State: "pending"},
			{ID: "run_installer", Label: "Install the Master and embedded SQLite", State: "pending"},
			{ID: "verify_master_health", Label: "Verify the installed Master", State: "pending"},
			{ID: "create_primary_admin", Label: "Create the first primary administrator", State: "pending"},
		},
	}
	if plan.Existing != nil {
		record.Plan.ManifestSHA256 = plan.Existing.ManifestSHA256
		record.Plan.DeploymentID = plan.Existing.DeploymentID
		record.Plan.MasterNodeID = plan.Existing.MasterNodeID
		record.Plan.BeforeMasterVersion = plan.Existing.MasterVersion
		record.Plan.AfterMasterVersion = plan.Existing.AfterMasterVersion
		record.Plan.ServiceState = plan.Existing.ServiceState
		record.Plan.DatabasePath = plan.Existing.DatabasePath
		record.Plan.DatabaseSizeBytes = plan.Existing.DatabaseSizeBytes
		record.Plan.ConfigSHA256 = plan.Existing.ConfigSHA256
		record.Plan.ConfigSizeBytes = plan.Existing.ConfigSizeBytes
		record.Plan.ConfigMode = plan.Existing.ConfigMode
		record.Plan.APIListenPort = plan.Existing.APIListenPort
		record.Plan.UIListenPort = plan.Existing.UIListenPort
	}
	if kind == "upgrade" {
		record.Steps = []setupOperationStep{
			{ID: "verify_plan", Label: "Revalidate the approved plan and target identity", State: "pending"},
			{ID: "backup_config", Label: "Create and verify protected configuration backup", State: "pending"},
			{ID: "stage_installer", Label: "Transfer the pinned upgrade installer", State: "pending"},
			{ID: "execute_installer", Label: "Run the approved Euryphos upgrade", State: "pending"},
			{ID: "verify_result", Label: "Verify release, manifest, service and web health", State: "pending"},
			{ID: "restore_config", Label: "Restore protected configuration if installer rolled back", State: "pending"},
		}
	}
	if err := validateSetupOperationRecord(record); err != nil {
		return setupOperationRecord{}, err
	}
	return record, nil
}

func (s *setupOperationStore) operationPath(id string) (string, error) {
	if s == nil || !setupOperationIDPattern.MatchString(id) {
		return "", errors.New("invalid Setup operation identity")
	}
	return filepath.Join(s.directory, id+".json"), nil
}

func (s *setupOperationStore) Create(record setupOperationRecord) error {
	if err := validateSetupOperationRecord(record); err != nil {
		return err
	}
	path, err := s.operationPath(record.ID)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Setup operation journal: %w", err)
	}
	if len(encoded) > setupOperationJournalMaxBytes {
		return errors.New("Setup operation journal record exceeds the size limit")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New("Setup operation journal identity already exists")
		}
		return fmt.Errorf("create Setup operation journal record: %w", err)
	}
	_, writeErr := file.Write(encoded)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write Setup operation journal record: %w", writeErr)
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("close Setup operation journal record: %w", closeErr)
	}
	return nil
}

func (s *setupOperationStore) Update(record setupOperationRecord) error {
	if err := validateSetupOperationRecord(record); err != nil {
		return err
	}
	path, err := s.operationPath(record.ID)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Setup operation journal: %w", err)
	}
	if len(encoded) > setupOperationJournalMaxBytes {
		return errors.New("Setup operation journal record exceeds the size limit")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect existing Setup operation journal record: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("Setup operation journal record is not a regular file")
	}
	return s.writeAtomic(path, encoded)
}

func (s *setupOperationStore) writeAtomic(path string, encoded []byte) error {
	file, err := os.CreateTemp(s.directory, ".operation-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary Setup journal file: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		return fmt.Errorf("restrict temporary Setup journal permissions: %w", err)
	}
	if _, err := file.Write(encoded); err != nil {
		_ = file.Close()
		return fmt.Errorf("write temporary Setup journal: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync temporary Setup journal: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary Setup journal: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("atomically replace Setup journal record: %w", err)
	}
	return nil
}

func (s *setupOperationStore) Get(id string) (setupOperationRecord, error) {
	path, err := s.operationPath(id)
	if err != nil {
		return setupOperationRecord{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return setupOperationRecord{}, fmt.Errorf("read Setup operation journal record: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return setupOperationRecord{}, errors.New("Setup operation journal record is not a regular file")
	}
	if info.Size() <= 0 || info.Size() > setupOperationJournalMaxBytes {
		return setupOperationRecord{}, errors.New("Setup operation journal record has an invalid size")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return setupOperationRecord{}, errors.New("Setup operation journal record permissions are too broad")
	}
	file, err := os.Open(path)
	if err != nil {
		return setupOperationRecord{}, fmt.Errorf("open Setup operation journal record: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, setupOperationJournalMaxBytes+1))
	decoder.DisallowUnknownFields()
	var record setupOperationRecord
	if err := decoder.Decode(&record); err != nil {
		return setupOperationRecord{}, fmt.Errorf("decode Setup operation journal record: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return setupOperationRecord{}, errors.New("Setup operation journal record contains trailing data")
	}
	if record.ID != id {
		return setupOperationRecord{}, errors.New("Setup operation journal filename does not match its identity")
	}
	if record.Kind == "upgrade" && record.Plan.Operation == "upgrade" &&
		record.ExecutionStartedAt == nil &&
		(record.Plan.TargetSnapshot.Host == "" || record.Plan.Existing == nil ||
			record.Plan.APIListenPort == 0 || record.Plan.UIListenPort == 0) &&
		(record.State == "planned" || record.State == "approved_pending_execution") {
		// P1.5.3 approvals predate the P1.5.4 executor's listener binding,
		// full target snapshot and digest reconstruction. They never executed
		// remote work; invalidate them safely and require a fresh review.
		now := time.Now().UTC()
		record.State = "cancelled"
		record.Reconcile = false
		record.FinishedAt = &now
		record.UpdatedAt = now
		record.LastError = "This upgrade approval predates the current lifecycle plan format and cannot be executed. Re-inspect the deployment, prepare a new plan and approve it again."
		if err := s.Update(record); err != nil {
			return setupOperationRecord{}, fmt.Errorf("invalidate obsolete pre-executor upgrade approval: %w", err)
		}
	}
	if err := validateSetupOperationRecord(record); err != nil {
		return setupOperationRecord{}, fmt.Errorf("validate Setup operation journal record: %w", err)
	}
	return record, nil
}

func (s *setupOperationStore) List(limit int) ([]setupOperationRecord, error) {
	if s == nil {
		return []setupOperationRecord{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return nil, fmt.Errorf("list Setup operation journal: %w", err)
	}
	records := make([]setupOperationRecord, 0, len(entries))
	for _, entry := range entries {
		if !setupOperationFilenamePattern.MatchString(entry.Name()) {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
			return nil, fmt.Errorf("unsafe entry in Setup operation journal: %s", entry.Name())
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		record, err := s.Get(id)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	if len(records) > limit {
		records = records[:limit]
	}
	return records, nil
}


// RecoverActive treats operations that were approved, running or reconciling
// when the previous Setup process disappeared as uncertain. It never retries
// or repeats a remote action; it only records that remote inspection is needed.
func (s *setupOperationStore) RecoverActive() error {
	if s == nil {
		return nil
	}
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return fmt.Errorf("read Setup operation journal directory: %w", err)
	}
	for _, entry := range entries {
		if !setupOperationFilenamePattern.MatchString(entry.Name()) {
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
			return fmt.Errorf("unsafe entry in Setup operation journal: %s", entry.Name())
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		record, err := s.Get(id)
		if err != nil {
			return err
		}
		if record.State != "approved" && record.State != "running" && record.State != "reconciling" {
			continue
		}
		now := time.Now().UTC()
		if record.ExecutionStartedAt != nil && now.Before(*record.ExecutionStartedAt) {
			now = *record.ExecutionStartedAt
		}
		record.State = "needs_reconciliation"
		record.Reconcile = true
		record.FinishedAt = &now
		record.UpdatedAt = now
		record.LastError = "The previous Setup process ended before the operation outcome was confirmed. Inspect the remote host before retrying."
		for i := range record.Steps {
			if record.Steps[i].State == "running" {
				record.Steps[i].State = "interrupted"
				record.Steps[i].FinishedAt = &now
				record.Steps[i].Detail = "The previous Setup process ended before this step could be confirmed."
			}
		}
		if err := s.Update(record); err != nil {
			return fmt.Errorf("save interrupted Setup operation %s: %w", id, err)
		}
	}
	return nil
}

func validateSetupOperationRecord(record setupOperationRecord) error {
	if record.Version != setupOperationJournalVersion {
		return fmt.Errorf("unsupported Setup operation journal version %d", record.Version)
	}
	if !setupOperationIDPattern.MatchString(record.ID) {
		return errors.New("invalid Setup operation identity")
	}
	switch record.Kind {
	case "initial_install", "repair", "upgrade", "reconfigure", "add_node", "remove_node", "component_upgrade":
	default:
		return errors.New("invalid Setup operation kind")
	}
	switch record.State {
	case "planned", "approved", "approved_pending_execution", "running", "reconciling", "awaiting_admin", "succeeded", "failed", "interrupted", "needs_reconciliation", "cancelled", "rollback_required", "rolled_back":
	default:
		return errors.New("invalid Setup operation state")
	}
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() || record.UpdatedAt.Before(record.CreatedAt) {
		return errors.New("invalid Setup operation timestamps")
	}
	if strings.TrimSpace(record.Target.Host) == "" || len(record.Target.Host) > 253 ||
		record.Target.Port < 1 || record.Target.Port > 65535 ||
		strings.TrimSpace(record.Target.Username) == "" || len(record.Target.Username) > 128 {
		return errors.New("invalid Setup operation target")
	}
	if record.Plan.Digest == "" || !setupPlanDigestPattern.MatchString(record.Plan.Digest) ||
		!setupCommitPattern.MatchString(record.Plan.SourceCommit) ||
		!setupPlanDigestPattern.MatchString(record.Plan.InstallerSHA256) ||
		record.Plan.CreatedAt.IsZero() || record.Plan.ExpiresAt.Before(record.Plan.CreatedAt) {
		return errors.New("invalid Setup operation plan metadata")
	}
	if len(record.Plan.Actions) == 0 || len(record.Plan.Actions) > 100 {
		return errors.New("invalid Setup operation action list")
	}
	if record.Kind == "upgrade" {
		legacyCancelled := record.State == "cancelled" && record.ExecutionStartedAt == nil &&
			record.Plan.Operation == "upgrade" && (record.Plan.TargetSnapshot.Host == "" || record.Plan.Existing == nil)
		if legacyCancelled {
			if record.FinishedAt == nil || record.LastError == "" {
				return errors.New("legacy upgrade invalidation record is incomplete")
			}
		} else if record.Plan.Existing == nil ||
			record.Plan.Existing.ManifestSHA256 != record.Plan.ManifestSHA256 ||
			record.Plan.Existing.DeploymentID != record.Plan.DeploymentID ||
			record.Plan.Existing.MasterNodeID != record.Plan.MasterNodeID ||
			record.Plan.Existing.MasterVersion != record.Plan.BeforeMasterVersion ||
			record.Plan.Existing.AfterMasterVersion != record.Plan.AfterMasterVersion ||
			record.Plan.Existing.ServiceState != record.Plan.ServiceState ||
			record.Plan.Existing.DatabasePath != record.Plan.DatabasePath ||
			record.Plan.Existing.DatabaseSizeBytes != record.Plan.DatabaseSizeBytes ||
			record.Plan.Existing.ConfigSHA256 != record.Plan.ConfigSHA256 ||
			record.Plan.Existing.ConfigSizeBytes != record.Plan.ConfigSizeBytes ||
			record.Plan.Existing.ConfigMode != record.Plan.ConfigMode ||
			record.Plan.Existing.APIListenPort != record.Plan.APIListenPort ||
			record.Plan.Existing.UIListenPort != record.Plan.UIListenPort {
			return errors.New("existing-deployment upgrade facts do not match the digest-bound plan")
		}
		if (record.State == "approved_pending_execution" || record.State == "running" || record.State == "reconciling" || record.State == "needs_reconciliation" ||
			record.State == "succeeded" || record.State == "failed" || record.State == "rolled_back") &&
			record.Plan.TargetSnapshot.Host == "" {
			return errors.New("existing-deployment upgrade target snapshot is missing")
		}
		if !legacyCancelled && (record.Plan.Operation != "upgrade" ||
			!setupPlanDigestPattern.MatchString(record.Plan.ManifestSHA256) ||
			!setupManifestUUIDPattern.MatchString(record.Plan.DeploymentID) ||
			!setupManifestUUIDPattern.MatchString(record.Plan.MasterNodeID) ||
			!validOperationVersion(record.Plan.BeforeMasterVersion) ||
			!validOperationVersion(record.Plan.AfterMasterVersion) ||
			strings.TrimSpace(record.Plan.ServiceState) == "" ||
			!strings.HasPrefix(record.Plan.DatabasePath, "/var/lib/euryphos/") ||
			record.Plan.DatabaseSizeBytes <= 0 ||
			!setupPlanDigestPattern.MatchString(record.Plan.ConfigSHA256) ||
			record.Plan.ConfigSizeBytes <= 0 ||
			(record.Plan.ConfigMode != "400" && record.Plan.ConfigMode != "600") ||
			record.Plan.APIListenPort < 1 || record.Plan.APIListenPort > 65535 ||
			record.Plan.UIListenPort < 1 || record.Plan.UIListenPort > 65535 ||
			(record.Plan.TargetSnapshot.Host != "" && (!record.Plan.TargetSnapshot.Connected || !record.Plan.TargetSnapshot.CanRoot ||
				record.Plan.TargetSnapshot.Host != record.Target.Host ||
				record.Plan.TargetSnapshot.Port != record.Target.Port ||
				record.Plan.TargetSnapshot.Username != record.Target.Username ||
				record.Plan.TargetSnapshot.Fingerprint != record.Target.Fingerprint ||
				record.Plan.TargetSnapshot.OS != record.Target.OS ||
				record.Plan.TargetSnapshot.Version != record.Target.Version ||
				record.Plan.TargetSnapshot.Architecture != record.Target.Architecture))) {
			return errors.New("existing-deployment upgrade journal metadata is incomplete")
		}
	}
	if record.Kind == "upgrade" {
		approvalRequired := record.State == "approved_pending_execution" || record.State == "running" ||
			record.State == "reconciling" || record.State == "needs_reconciliation" || record.State == "succeeded" ||
			record.State == "failed" || record.State == "rolled_back"
		if approvalRequired && (record.ApprovedAt == nil || record.ApprovedAt.Before(record.Plan.CreatedAt) || record.ApprovedAt.After(record.Plan.ExpiresAt)) {
			return errors.New("existing-deployment upgrade approval timestamp is invalid")
		}
		if !approvalRequired && record.ApprovedAt != nil && (record.ApprovedAt.Before(record.Plan.CreatedAt) || record.ApprovedAt.After(record.Plan.ExpiresAt)) {
			return errors.New("existing-deployment upgrade approval timestamp is invalid")
		}
		if record.RemoteConfigBackupPath == "" &&
			(record.RemoteConfigBackupSHA256 != "" || record.RemoteConfigBackupSizeBytes != 0 || record.RemoteConfigBackupMode != "") {
			return errors.New("remote protected configuration backup metadata is incomplete")
		}
		if record.RemoteConfigBackupPath != "" {
			expectedPath := "/var/backups/euryphos-setup/euryphos-config-" + record.ID + ".env"
			if record.RemoteConfigBackupPath != expectedPath ||
				record.RemoteConfigBackupSHA256 != record.Plan.ConfigSHA256 ||
				record.RemoteConfigBackupSizeBytes != record.Plan.ConfigSizeBytes ||
				record.RemoteConfigBackupMode != "600" {
				return errors.New("remote protected configuration backup metadata is invalid")
			}
		}
		if record.ExecutionStartedAt != nil && (record.ApprovedAt == nil || record.ExecutionStartedAt.Before(*record.ApprovedAt)) {
			return errors.New("upgrade execution timestamp predates explicit approval")
		}
		if record.State == "approved_pending_execution" && record.ExecutionStartedAt != nil {
			return errors.New("pending upgrade execution already has an execution start timestamp")
		}
		if (record.State == "running" || record.State == "reconciling" || record.State == "needs_reconciliation" || record.State == "succeeded" || record.State == "failed" || record.State == "rolled_back") && record.ExecutionStartedAt == nil {
			return errors.New("upgrade execution state is missing its durable start timestamp")
		}
		if (record.State == "succeeded" || record.State == "failed" || record.State == "rolled_back") &&
			(record.FinishedAt == nil || record.FinishedAt.Before(*record.ExecutionStartedAt)) {
			return errors.New("completed upgrade is missing a valid finish timestamp")
		}
		if record.ExecutionStartedAt != nil && record.ExecutionStartedAt.After(record.UpdatedAt) {
			return errors.New("upgrade execution timestamp is later than the journal update")
		}
	}
	for _, action := range record.Plan.Actions {
		if strings.TrimSpace(action) == "" || len(action) > 2000 {
			return errors.New("invalid Setup operation action")
		}
	}
	if len(record.Steps) == 0 || len(record.Steps) > 100 {
		return errors.New("invalid Setup operation steps")
	}
	seen := make(map[string]bool, len(record.Steps))
	for _, step := range record.Steps {
		if strings.TrimSpace(step.ID) == "" || len(step.ID) > 64 || seen[step.ID] ||
			strings.TrimSpace(step.Label) == "" || len(step.Label) > 256 {
			return errors.New("invalid Setup operation step")
		}
		seen[step.ID] = true
		switch step.State {
		case "pending", "running", "succeeded", "failed", "skipped", "interrupted":
		default:
			return errors.New("invalid Setup operation step state")
		}
		if len(step.Detail) > 1000 {
			return errors.New("Setup operation step detail exceeds the size limit")
		}
	}
	if len(record.LastError) > 2000 {
		return errors.New("Setup operation error exceeds the size limit")
	}
	return nil
}

func safeOperationError(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	lower := strings.ToLower(message)
	for _, marker := range []string{"password", "passphrase", "private key", "authorization:", "bearer ", "token="} {
		if strings.Contains(lower, marker) {
			return "Operation failed. Sensitive diagnostic text was omitted from the durable journal."
		}
	}
	message = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' {
			return -1
		}
		return r
	}, message)
	if len(message) > 2000 {
		message = message[:2000]
	}
	return message
}


func (a *setupApp) updateOperation(id string, update func(*setupOperationRecord)) error {
	if a == nil || a.journal == nil || id == "" {
		return nil
	}
	record, err := a.journal.Get(id)
	if err != nil {
		return err
	}
	update(&record)
	record.UpdatedAt = time.Now().UTC()
	return a.journal.Update(record)
}

func (a *setupApp) setOperationState(id, state, detail string) error {
	return a.updateOperation(id, func(record *setupOperationRecord) {
		record.State = state
		record.LastError = safeOperationError(errors.New(detail))
		switch state {
		case "succeeded", "failed", "interrupted", "needs_reconciliation", "cancelled", "rollback_required", "rolled_back":
			now := time.Now().UTC()
			record.FinishedAt = &now
		}
		if state == "succeeded" || state == "failed" || state == "rolled_back" || state == "cancelled" {
			record.Reconcile = false
		}
		if state == "needs_reconciliation" || state == "interrupted" || state == "rollback_required" {
			record.Reconcile = true
			for i := range record.Steps {
				if record.Steps[i].State == "running" {
					record.Steps[i].State = "interrupted"
					record.Steps[i].FinishedAt = record.FinishedAt
					record.Steps[i].Detail = "The operation stopped before this step could be confirmed."
				}
			}
		}
	})
}

func (a *setupApp) setOperationStep(id, stepID, state, detail string) error {
	return a.updateOperation(id, func(record *setupOperationRecord) {
		now := time.Now().UTC()
		for i := range record.Steps {
			if record.Steps[i].ID != stepID {
				continue
			}
			record.Steps[i].State = state
			record.Steps[i].Detail = safeOperationError(errors.New(detail))
			if state == "running" {
				record.Steps[i].StartedAt = &now
				record.Steps[i].FinishedAt = nil
			} else if state == "succeeded" || state == "failed" || state == "skipped" || state == "interrupted" {
				record.Steps[i].FinishedAt = &now
			}
			return
		}
	})
}
