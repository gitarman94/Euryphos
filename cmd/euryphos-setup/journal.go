package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	setupJournalVersion         = 4
	setupJournalPreviousVersion = 3
	setupJournalVersionTwo      = 2
	setupJournalLegacyVersion   = 1
	setupJournalMaxBytes        = 512 << 10
	setupJournalMaxOperations   = 40
	setupJournalMaxEvents       = 80
)

const (
	setupOperationPlanned          = "planned"
	setupOperationReviewed         = "reviewed"
	setupOperationApprovalPending  = "approval_pending"
	setupOperationApproved         = "approved"
	setupOperationRunning          = "running"
	setupOperationInstalled        = "installed"
	setupOperationCompleted        = "completed"
	setupOperationNeedsInspection  = "needs_inspection"
	setupOperationInterrupted      = "interrupted"
	setupOperationInspectedClean    = "inspected_clean"
)

type setupOperationTarget struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	OS           string `json:"os"`
	Version      string `json:"version"`
	Architecture string `json:"architecture"`
	Fingerprint  string `json:"fingerprint,omitempty"`
}

type setupOperationStep struct {
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Detail      string     `json:"detail,omitempty"`
}

type setupOperationEvent struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

type setupOperation struct {
	ID                 string                         `json:"id"`
	Kind               string                         `json:"kind,omitempty"`
	ExistingOperation  *setupExistingOperationRecord  `json:"existing_operation,omitempty"`
	Impact             []string                       `json:"impact,omitempty"`
	ManifestSHA256     string                         `json:"manifest_sha256,omitempty"`
	LiveIdentitySHA256 string                `json:"live_identity_sha256,omitempty"`
	BackupName         string                `json:"backup_name,omitempty"`
	BackupSHA256       string                `json:"backup_sha256,omitempty"`
	BackupSizeBytes    uint64                `json:"backup_size_bytes,omitempty"`
	OffHostVerifiedAt  *time.Time            `json:"off_host_verified_at,omitempty"`
	OffHostSHA256      string                `json:"off_host_sha256,omitempty"`
	OffHostSizeBytes   uint64                `json:"off_host_size_bytes,omitempty"`
	OffHostDestination string                `json:"off_host_destination,omitempty"`
	Readiness          string                `json:"readiness,omitempty"`
	Status             string                `json:"status"`
	CreatedAt          time.Time             `json:"created_at"`
	UpdatedAt          time.Time             `json:"updated_at"`
	ApprovedAt         *time.Time            `json:"approved_at,omitempty"`
	StartedAt          *time.Time            `json:"started_at,omitempty"`
	InstalledAt        *time.Time            `json:"installed_at,omitempty"`
	CompletedAt        *time.Time            `json:"completed_at,omitempty"`
	Target             setupOperationTarget  `json:"target"`
	Profile            string                `json:"profile"`
	ManagementHTTPSListen string             `json:"management_https_listen,omitempty"`
	PlanDigest         string                `json:"plan_digest"`
	SourceCommit       string                `json:"source_commit"`
	InstallerSHA256    string                `json:"installer_sha256"`
	Actions            []string              `json:"actions"`
	Steps              []setupOperationStep  `json:"steps"`
	Events             []setupOperationEvent `json:"events"`
	RequiresInspection bool                  `json:"requires_inspection"`
	LastError          string                `json:"last_error,omitempty"`
}

type setupJournalDocument struct {
	Version    int               `json:"version"`
	Operations []setupOperation `json:"operations"`
}

type setupJournalStore struct {
	mu         sync.Mutex
	dir        string
	path       string
	operations []setupOperation
}

// openSetupJournalStore opens the persistent Setup operation journal.
func openSetupJournalStore() (*setupJournalStore, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate the workstation configuration directory: %w", err)
	}
	return openSetupJournalStoreAt(configDir)
}

// openSetupJournalStoreAt opens a Setup journal at the specified database path.
func openSetupJournalStoreAt(configDir string) (*setupJournalStore, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, errors.New("workstation configuration directory is empty")
	}
	root := filepath.Join(configDir, "Euryphos")
	dir := filepath.Join(root, "Setup")
	for _, path := range []string{root, dir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, fmt.Errorf("create private Setup journal directory: %w", err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect Setup journal directory: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, errors.New("Setup journal path must be a real directory, not a symlink or other file")
		}
		if err := os.Chmod(path, 0700); err != nil {
			return nil, fmt.Errorf("protect Setup journal directory: %w", err)
		}
	}

	store := &setupJournalStore{dir: dir, path: filepath.Join(dir, "operations.json"), operations: []setupOperation{}}
	migrated := false
	info, err := os.Lstat(store.path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, errors.New("Setup journal must be a regular file, not a symlink or special file")
		}
		if info.Size() > setupJournalMaxBytes {
			return nil, errors.New("Setup journal exceeds the supported size limit")
		}
		if err := os.Chmod(store.path, 0600); err != nil {
			return nil, fmt.Errorf("protect Setup journal file: %w", err)
		}
		data, err := os.ReadFile(store.path)
		if err != nil {
			return nil, fmt.Errorf("read Setup journal: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var document setupJournalDocument
		if err := decoder.Decode(&document); err != nil {
			return nil, fmt.Errorf("decode Setup journal: %w", err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, errors.New("Setup journal contains trailing data")
		}
		switch document.Version {
		case setupJournalLegacyVersion, setupJournalVersionTwo, setupJournalPreviousVersion:
			migrated = true
		case setupJournalVersion:
		default:
			return nil, fmt.Errorf("unsupported Setup journal version %d", document.Version)
		}
		if len(document.Operations) > setupJournalMaxOperations {
			return nil, errors.New("Setup journal contains too many operations")
		}
		seen := make(map[string]bool, len(document.Operations))
		for _, operation := range document.Operations {
			if err := validateSetupOperation(operation); err != nil {
				return nil, fmt.Errorf("invalid Setup journal entry: %w", err)
			}
			if seen[operation.ID] {
				return nil, errors.New("Setup journal contains duplicate operation IDs")
			}
			seen[operation.ID] = true
		}
		store.operations = document.Operations
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect Setup journal file: %w", err)
	}

	interrupted := false
	if len(store.operations) > 0 {
		// A version-1 journal is upgraded in memory when older entries have no kind.
		for i := range store.operations {
			if store.operations[i].Kind == "" {
				store.operations[i].Kind = "initial_install"
				migrated = true
			}
		}
	}
	now := time.Now().UTC()
	for i := range store.operations {
		op := &store.operations[i]
		switch op.Status {
		case setupOperationPlanned, setupOperationApproved, setupOperationRunning, setupOperationInstalled:
			op.Status = setupOperationInterrupted
			op.RequiresInspection = true
			op.LastError = "Setup exited before this operation was confirmed complete. Reconnect and inspect the target; the saved record cannot be replayed automatically."
			op.UpdatedAt = now
			for j := range op.Steps {
				if op.Steps[j].Status == "running" {
					op.Steps[j].Status = "unknown"
					finished := now
					op.Steps[j].FinishedAt = &finished
					op.Steps[j].Detail = "The workstation Setup process exited before this step could be confirmed."
				}
			}
			op.Events = appendSetupOperationEvent(op.Events, now, "Setup restarted; this operation requires remote inspection and will not be replayed.")
			interrupted = true
		case setupOperationReviewed:
			for j := range op.Steps {
				if op.Steps[j].Name == "recovery_backup" && op.Steps[j].Status == "running" {
					op.Steps[j].Status = "unknown"
					finished := now
					op.Steps[j].FinishedAt = &finished
					backupName, _ := existingDatabaseBackupName(*op)
					op.Steps[j].Detail = "Setup exited while creating or verifying " + backupName + "; reconnect and re-inspect that deterministic file before retrying."
					op.RequiresInspection = true
					op.LastError = "The recovery-backup outcome was not confirmed before Setup exited."
					op.UpdatedAt = now
					op.Events = appendSetupOperationEvent(op.Events, now, "Recovery-backup outcome is uncertain; verify the deterministic remote backup before retrying.")
					interrupted = true
				}
			}
		}
	}
	if interrupted || migrated {
		if err := store.persistLocked(store.operations); err != nil {
			return nil, fmt.Errorf("persist interrupted Setup operation state: %w", err)
		}
	}
	return store, nil
}

// newSetupOperationFromPlan creates a journaled Setup operation from an approved plan.
func newSetupOperationFromPlan(plan *setupPlan) setupOperation {
	now := time.Now().UTC()
	target := setupOperationTarget{}
	if plan != nil {
		target = setupOperationTarget{
			Host: plan.Target.Host, Port: plan.Target.Port, Username: plan.Target.Username,
			OS: plan.Target.OS, Version: plan.Target.Version, Architecture: plan.Target.Architecture,
			Fingerprint: plan.Target.Fingerprint,
		}
	}
	op := setupOperation{
		ID: plan.ID,
		Kind: "initial_install",
		Status: setupOperationPlanned,
		CreatedAt: now,
		UpdatedAt: now,
		Target: target,
		Profile: "basic",
		Steps: []setupOperationStep{
			{Name: "target_preflight", Status: "succeeded", Detail: "Target resources, package repositories and the explicit Master HTTPS bind passed the reviewed preflight."},
			{Name: "plan_approval", Status: "pending"},
			{Name: "installer_transfer", Status: "pending"},
			{Name: "installer_execution", Status: "pending"},
			{Name: "master_health_check", Status: "pending"},
			{Name: "primary_admin_bootstrap", Status: "pending"},
		},
		Events: []setupOperationEvent{{At: now, Message: "Reviewed deployment plan created."}},
	}
	if plan != nil {
		op.ID = plan.ID
		op.Profile = plan.Profile
		op.ManagementHTTPSListen = plan.ManagementHTTPSListen
		op.PlanDigest = plan.Digest
		op.SourceCommit = plan.SourceCommit
		op.InstallerSHA256 = plan.InstallerSHA256
		op.Actions = append([]string(nil), plan.Actions...)
	}
	return op
}

// newExistingReviewOperation creates a review operation for an existing deployment.
func newExistingReviewOperation(plan existingDeploymentPlan) setupOperation {
	now := plan.GeneratedAt.UTC()
	preflightState := "captured"
	preflightDetail := "Read-only live facts were collected; individual passed, failed and unknown checks are shown in the review."
	if len(plan.PreflightBlockers) > 0 || len(plan.UnsupportedReasons) > 0 {
		preflightState = "captured_with_blockers"
		preflightDetail = "Read-only live facts were collected; this review contains blockers and does not permit approval or execution."
	}
	target := plan.Target
	return setupOperation{
		ID: plan.ID,
		Kind: "existing_review",
		Status: setupOperationReviewed,
		CreatedAt: now,
		UpdatedAt: now,
		Target: target,
		Profile: plan.DeploymentProfile,
		PlanDigest: plan.Digest,
		ManifestSHA256: plan.ManifestSHA256,
		Readiness: plan.Readiness,
		Actions: []string{
			plan.OperationLabel,
			"Read-only existing-deployment review; no approval or remote mutation was performed.",
		},
		LiveIdentitySHA256: plan.LiveIdentitySHA256,
		Impact:             append([]string(nil), plan.Impact...),
		Steps: []setupOperationStep{
			{Name: "manifest_inspection", Status: "succeeded", Detail: "Validated Master manifest fingerprint: " + plan.ManifestSHA256},
			{Name: "live_preflight_capture", Status: preflightState, Detail: preflightDetail},
			{Name: "readiness_assessment", Status: "succeeded", Detail: "Review digest: " + plan.Digest + "; readiness: " + plan.Readiness},
			{Name: "recovery_backup", Status: "pending", Detail: "No recovery backup has been created for this review."},
			{Name: "offhost_copy_verification", Status: "pending", Detail: "Download the current verified snapshot through Main Server Maintenance, then select the downloaded file here to compare its size and SHA-256."},
		},
		Events: []setupOperationEvent{{At: now, Message: "Read-only existing-deployment review persisted locally; this record is not approval and cannot be replayed."}},
	}
}

// clearExistingReviewOffHostVerification clears stale off-host backup verification from a review operation.
func clearExistingReviewOffHostVerification(op *setupOperation) {
	if op == nil {
		return
	}
	op.OffHostVerifiedAt = nil
	op.OffHostSHA256 = ""
	op.OffHostSizeBytes = 0
	op.OffHostDestination = ""
	found := false
	for i := range op.Steps {
		if op.Steps[i].Name == "offhost_copy_verification" {
			found = true
			op.Steps[i].Status = "pending"
			op.Steps[i].StartedAt = nil
			op.Steps[i].FinishedAt = nil
			op.Steps[i].Detail = "Download the current verified snapshot through Main Server Maintenance, move it to separate storage, then select that copy here to compare its size and SHA-256."
		}
	}
	// Journal schema v2 review records predate the off-host verification step.
	if !found && len(op.Steps) < 20 {
		op.Steps = append(op.Steps, setupOperationStep{
			Name: "offhost_copy_verification", Status: "pending",
			Detail: "Download the current verified snapshot through Main Server Maintenance, move it to separate storage, then select that copy here to compare its size and SHA-256.",
		})
	}
}

// validateSetupOperation validates the stored Setup operation and its lifecycle state.
func validateSetupOperation(op setupOperation) error {
	if !setupPlanIDPattern.MatchString(op.ID) {
		return errors.New("invalid operation ID")
	}
	if op.Status != setupOperationPlanned && op.Status != setupOperationReviewed &&
		op.Status != setupOperationApprovalPending && op.Status != setupOperationApproved &&
		op.Status != setupOperationRunning && op.Status != setupOperationInstalled &&
		op.Status != setupOperationCompleted && op.Status != setupOperationNeedsInspection &&
		op.Status != setupOperationInterrupted && op.Status != setupOperationInspectedClean {
		return errors.New("invalid operation status")
	}
	if strings.TrimSpace(op.Target.Host) == "" || len(op.Target.Host) > 253 || op.Target.Port < 1 || op.Target.Port > 65535 {
		return errors.New("invalid operation target")
	}
	if len(op.Actions) > 32 || len(op.Impact) > 16 || len(op.Steps) > 20 ||
		len(op.Events) > setupJournalMaxEvents || len(op.Profile) > 128 || len(op.Readiness) > 64 {
		return errors.New("operation exceeds journal collection limits")
	}
	for _, value := range op.Actions {
		if len(value) > 512 {
			return errors.New("journal action detail exceeds its size limit")
		}
	}
	for _, value := range op.Impact {
		if len(value) == 0 || len(value) > 512 {
			return errors.New("journal impact detail exceeds its size limit")
		}
	}
	for _, step := range op.Steps {
		if len(step.Name) > 64 || len(step.Status) > 32 || len(step.Detail) > 1024 {
			return errors.New("journal step detail exceeds its size limit")
		}
	}
	kind := op.Kind
	if kind == "" {
		kind = "initial_install"
	}
	switch kind {
	case "initial_install":
		if op.ExistingOperation != nil || op.Status == setupOperationReviewed ||
			op.Status == setupOperationApprovalPending {
			return errors.New("initial-install operation cannot use the read-only review status")
		}
		if !setupPlanDigestPattern.MatchString(op.PlanDigest) || !setupCommitPattern.MatchString(op.SourceCommit) ||
			len(op.InstallerSHA256) != 64 {
			return errors.New("invalid initial-install plan integrity metadata")
		}
	case "initial_install_inspection":
		if op.ExistingOperation != nil || op.PlanDigest != "" || op.SourceCommit != "" ||
			op.InstallerSHA256 != "" || op.Profile != "basic" ||
			op.ApprovedAt != nil || op.StartedAt != nil || op.CompletedAt != nil {
			return errors.New("invalid inspection-only first-install operation metadata")
		}
		switch op.Status {
		case setupOperationNeedsInspection, setupOperationInterrupted:
			if !op.RequiresInspection {
				return errors.New("inspection-only first-install operation must remain inspection-gated")
			}
		case setupOperationInspectedClean:
			if op.RequiresInspection || op.LastError != "" || op.InstalledAt != nil {
				return errors.New("clean inspection-only operation contains unresolved state")
			}
		case setupOperationInstalled:
			if op.RequiresInspection || op.LastError != "" || op.InstalledAt == nil {
				return errors.New("recovered inspection-only installation is missing its verified install state")
			}
		default:
			return errors.New("invalid inspection-only first-install lifecycle status")
		}
	case "existing_review":
		if op.ExistingOperation != nil || op.Status != setupOperationReviewed || !setupPlanDigestPattern.MatchString(op.PlanDigest) ||
			!existingLiveHashPattern.MatchString(op.ManifestSHA256) || op.SourceCommit != "" || op.InstallerSHA256 != "" ||
			op.ApprovedAt != nil || op.StartedAt != nil || op.InstalledAt != nil || op.CompletedAt != nil {
			return errors.New("invalid existing-deployment review metadata")
		}
		if op.LiveIdentitySHA256 != "" && !existingLiveHashPattern.MatchString(op.LiveIdentitySHA256) {
			return errors.New("invalid existing-deployment live identity fingerprint")
		}
		if op.Readiness != "reviewable_profile" && op.Readiness != "blocked_live_preflight" &&
			op.Readiness != "blocked_unsupported_topology" {
			return errors.New("invalid existing-deployment review readiness")
		}
		if op.BackupName == "" {
			if op.BackupSHA256 != "" || op.BackupSizeBytes != 0 {
				return errors.New("incomplete existing-deployment backup metadata")
			}
		} else if !existingBackupNamePattern.MatchString(op.BackupName) ||
			!existingLiveHashPattern.MatchString(op.BackupSHA256) || op.BackupSizeBytes == 0 {
			return errors.New("invalid existing-deployment backup metadata")
		}
		backupStepState := ""
		offHostStepState := ""
		for _, step := range op.Steps {
			switch step.Name {
			case "recovery_backup":
				backupStepState = step.Status
			case "offhost_copy_verification":
				offHostStepState = step.Status
			}
		}
		if op.RequiresInspection {
			if backupStepState != "running" && backupStepState != "unknown" {
				return errors.New("existing-review inspection flag is not tied to an uncertain backup step")
			}
		} else {
			if op.LastError != "" {
				return errors.New("existing-review error requires manual inspection")
			}
			if backupStepState == "running" || backupStepState == "unknown" {
				return errors.New("an uncertain recovery-backup step must require inspection")
			}
			if op.BackupName != "" && backupStepState != "succeeded" {
				return errors.New("verified backup metadata requires a successful recovery-backup step")
			}
		}
		if op.OffHostVerifiedAt == nil {
			if op.OffHostSHA256 != "" || op.OffHostSizeBytes != 0 || op.OffHostDestination != "" ||
				offHostStepState == "succeeded" {
				return errors.New("off-host copy verification metadata is incomplete")
			}
		} else {
			if op.BackupName == "" || op.RequiresInspection ||
				!existingLiveHashPattern.MatchString(op.OffHostSHA256) ||
				op.OffHostSHA256 != op.BackupSHA256 || op.OffHostSizeBytes == 0 ||
				op.OffHostSizeBytes != op.BackupSizeBytes || offHostStepState != "succeeded" {
				return errors.New("off-host copy verification does not match the verified same-host backup")
			}
			if !validOffHostDestinationLabel(op.OffHostDestination) {
				return errors.New("invalid off-host destination label")
			}
		}
	case "existing_operation":
		if err := validateExistingOperationRecord(op); err != nil {
			return err
		}
	default:
		return errors.New("unsupported Setup journal operation kind")
	}
	return nil
}

// appendSetupOperationEvent appends an immutable event to the Setup operation history.
func appendSetupOperationEvent(events []setupOperationEvent, at time.Time, message string) []setupOperationEvent {
	events = append(events, setupOperationEvent{At: at, Message: message})
	if len(events) > setupJournalMaxEvents {
		events = append([]setupOperationEvent(nil), events[len(events)-setupJournalMaxEvents:]...)
	}
	return events
}

// cloneSetupOperations returns independent copies of the stored Setup operations.
func cloneSetupOperations(operations []setupOperation) ([]setupOperation, error) {
	data, err := json.Marshal(operations)
	if err != nil {
		return nil, err
	}
	var clone []setupOperation
	if err := json.Unmarshal(data, &clone); err != nil {
		return nil, err
	}
	if clone == nil {
		clone = []setupOperation{}
	}
	return clone, nil
}

// upsert creates or replaces a Setup operation record.
func (s *setupJournalStore) upsert(operation setupOperation) error {
	if s == nil {
		return errors.New("Setup journal is unavailable")
	}
	if err := validateSetupOperation(operation); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	candidate, err := cloneSetupOperations(s.operations)
	if err != nil {
		return fmt.Errorf("copy Setup journal: %w", err)
	}
	found := false
	for i := range candidate {
		if candidate[i].ID == operation.ID {
			candidate[i] = operation
			found = true
			break
		}
	}
	if !found {
		candidate = append(candidate, operation)
	}
	for len(candidate) > setupJournalMaxOperations {
		removeAt := -1
		for i := range candidate {
			if candidate[i].Status == setupOperationReviewed || candidate[i].Status == setupOperationCompleted {
				removeAt = i
				break
			}
		}
		if removeAt < 0 {
			return errors.New("Setup journal is full; complete or export an existing operation before starting another")
		}
		candidate = append(candidate[:removeAt], candidate[removeAt+1:]...)
	}
	if err := s.persistLocked(candidate); err != nil {
		return err
	}
	s.operations = candidate
	return nil
}

// update updates a Setup operation using the current journal state.
func (s *setupJournalStore) update(id string, mutate func(*setupOperation) error) error {
	if s == nil {
		return errors.New("Setup journal is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := cloneSetupOperations(s.operations)
	if err != nil {
		return fmt.Errorf("copy Setup journal: %w", err)
	}
	index := -1
	for i := range candidate {
		if candidate[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return errors.New("Setup operation was not found in the local journal")
	}
	if err := mutate(&candidate[index]); err != nil {
		return err
	}
	candidate[index].UpdatedAt = time.Now().UTC()
	candidate[index].Events = appendSetupOperationEvent(candidate[index].Events, candidate[index].UpdatedAt, "Operation state updated.")
	if err := validateSetupOperation(candidate[index]); err != nil {
		return err
	}
	if err := s.persistLocked(candidate); err != nil {
		return err
	}
	s.operations = candidate
	return nil
}

// list returns Setup operations matching the requested filters.
func (s *setupJournalStore) list() []setupOperation {
	if s == nil {
		return []setupOperation{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	operations, err := cloneSetupOperations(s.operations)
	if err != nil {
		return []setupOperation{}
	}
	sort.Slice(operations, func(i, j int) bool {
		return operations[i].CreatedAt.After(operations[j].CreatedAt)
	})
	return operations
}

// persistLocked persists the journal while its state lock is held.
func (s *setupJournalStore) persistLocked(operations []setupOperation) error {
	document := setupJournalDocument{Version: setupJournalVersion, Operations: operations}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Setup journal: %w", err)
	}
	if len(data) > setupJournalMaxBytes {
		return errors.New("Setup journal would exceed the supported size limit")
	}
	if info, err := os.Lstat(s.path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("refusing to replace a non-regular Setup journal file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect Setup journal before write: %w", err)
	}

	temp, err := os.CreateTemp(s.dir, ".operations-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary Setup journal: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("protect temporary Setup journal: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write Setup journal: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync Setup journal: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close Setup journal: %w", err)
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("publish Setup journal atomically: %w", err)
	}
	if dir, err := os.Open(s.dir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// updateOperation updates one Setup operation and records its state change.
func (a *setupApp) updateOperation(id string, mutate func(*setupOperation) error) error {
	if a == nil || a.journal == nil {
		return errors.New("durable Setup journal is unavailable")
	}
	return a.journal.update(id, mutate)
}

// setOperationStep updates one step in a Setup operation.
func (a *setupApp) setOperationStep(id, name, status, detail string) error {
	return a.updateOperation(id, func(op *setupOperation) error {
		now := time.Now().UTC()
		var selected *setupOperationStep
		for i := range op.Steps {
			if op.Steps[i].Name == name {
				selected = &op.Steps[i]
				break
			}
		}
		if selected == nil {
			return fmt.Errorf("Setup journal step %q was not found", name)
		}
		selected.Status = status
		selected.Detail = detail
		if status == "running" && selected.StartedAt == nil {
			selected.StartedAt = &now
		}
		if status == "succeeded" || status == "failed" || status == "unknown" {
			selected.FinishedAt = &now
		}
		if name == "primary_admin_bootstrap" && status == "succeeded" {
			op.Status = setupOperationCompleted
			op.RequiresInspection = false
			op.LastError = ""
			op.CompletedAt = &now
		}
		return nil
	})
}
