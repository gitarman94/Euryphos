package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	operationJournalVersion = 1
	maxOperationJournalSize = 8 << 20
	maxOperationRecords     = 100
	maxOperationEvents      = 200
)

type operationState string

const (
	operationPlanned     operationState = "planned"
	operationApproved    operationState = "approved"
	operationRunning     operationState = "running"
	operationInterrupted operationState = "interrupted"
	operationFailed      operationState = "failed"
	operationCompleted   operationState = "completed"
	operationExpired     operationState = "expired"
)

type operationStepState string

const (
	operationStepPending     operationStepState = "pending"
	operationStepRunning     operationStepState = "running"
	operationStepInterrupted operationStepState = "interrupted"
	operationStepFailed      operationStepState = "failed"
	operationStepCompleted   operationStepState = "completed"
)

type operationRecoveryState string

const (
	operationRecoveryNotRequired operationRecoveryState = "not_required"
	operationRecoveryManualReview operationRecoveryState = "manual_review_required"
)

type operationRollbackEligibility string

const (
	operationRollbackNotAssessed operationRollbackEligibility = "not_assessed"
	operationRollbackNotAvailable operationRollbackEligibility = "not_available"
	operationRollbackEligible operationRollbackEligibility = "eligible"
)

type operationJournal struct {
	mu       sync.Mutex
	path     string
	lockFile *os.File
	records  []operationRecord
}

type operationJournalFile struct {
	Version   int               `json:"version"`
	UpdatedAt time.Time         `json:"updated_at"`
	Records   []operationRecord `json:"records"`
}

type operationRecord struct {
	ID              string                 `json:"id"`
	Type            string                 `json:"type"`
	State           operationState         `json:"state"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
	ExpiresAt       time.Time              `json:"expires_at"`
	ApprovedAt      *time.Time             `json:"approved_at,omitempty"`
	StartedAt       *time.Time             `json:"started_at,omitempty"`
	CompletedAt     *time.Time             `json:"completed_at,omitempty"`
	PlanDigest      string                 `json:"plan_digest"`
	Profile         string                 `json:"profile"`
	SourceCommit    string                 `json:"source_commit"`
	InstallerSHA256 string                 `json:"installer_sha256"`
	SourceArchiveSHA256 string             `json:"source_archive_sha256,omitempty"`
	UpgradeBaseline *upgradeBaseline       `json:"upgrade_baseline,omitempty"`
	UpgradeBackupPath string                `json:"upgrade_backup_path,omitempty"`
	UpgradeBackupSHA256 string              `json:"upgrade_backup_sha256,omitempty"`
	UpgradeReleasePath string               `json:"upgrade_release_path,omitempty"`
	UpgradeVersion string                   `json:"upgrade_version,omitempty"`
	UpgradeRollbackOutcome string           `json:"upgrade_rollback_outcome,omitempty"`
	Actions         []string               `json:"actions"`
	Targets         []operationTarget      `json:"targets"`
	Steps           []operationStep        `json:"steps"`
	RecoveryState        operationRecoveryState        `json:"recovery_state"`
	RecoveryNotes        string                        `json:"recovery_notes,omitempty"`
	RollbackEligibility  operationRollbackEligibility  `json:"rollback_eligibility"`
	RollbackNotes        string                        `json:"rollback_notes,omitempty"`
	Result               string                        `json:"result,omitempty"`
	Failure         string                 `json:"failure,omitempty"`
	Events          []operationEvent       `json:"events"`
}

type operationTarget struct {
	ID           string `json:"id"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	OS           string `json:"os,omitempty"`
	Version      string `json:"version,omitempty"`
	Architecture string `json:"architecture,omitempty"`
}

type operationStep struct {
	ID             string             `json:"id"`
	TargetID       string             `json:"target_id"`
	Name           string             `json:"name"`
	State          operationStepState `json:"state"`
	Attempts       int                `json:"attempts"`
	ResumePolicy   string             `json:"resume_policy"`
	RollbackPolicy string             `json:"rollback_policy"`
	StartedAt      *time.Time         `json:"started_at,omitempty"`
	CompletedAt    *time.Time         `json:"completed_at,omitempty"`
	Error          string             `json:"error,omitempty"`
}

type operationEvent struct {
	At      time.Time `json:"at"`
	State   string    `json:"state"`
	StepID  string    `json:"step_id,omitempty"`
	Message string    `json:"message"`
}

func defaultOperationJournalPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate the workstation's user configuration directory: %w", err)
	}
	if strings.TrimSpace(configDir) == "" {
		return "", errors.New("the workstation did not provide a user configuration directory")
	}
	return filepath.Join(configDir, "Euryphos", "setup", "operations.json"), nil
}

func openOperationJournal(path string) (*operationJournal, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("operation journal path must be absolute")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create private Setup journal directory: %w", err)
	}
	if err := ensurePrivateJournalDirectory(dir); err != nil {
		return nil, err
	}
	lockPath := path + ".lock"
	if info, err := os.Lstat(lockPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, errors.New("Setup operation journal lock must be a regular file, not a symlink")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect Setup operation journal lock: %w", err)
	}
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open Setup operation journal lock: %w", err)
	}
	if runtime.GOOS != "windows" {
		if err := lockFile.Chmod(0600); err != nil {
			_ = lockFile.Close()
			return nil, fmt.Errorf("restrict Setup operation journal lock permissions: %w", err)
		}
	}
	if err := acquireOperationJournalLock(lockFile); err != nil {
		_ = lockFile.Close()
		return nil, fmt.Errorf("another Euryphos Setup process is using this workstation operation journal: %w", err)
	}
	journal := &operationJournal{path: path, lockFile: lockFile, records: []operationRecord{}}
	journal.mu.Lock()
	defer journal.mu.Unlock()
	if err := journal.loadLocked(); err != nil {
		_ = releaseOperationJournalLock(lockFile)
		_ = lockFile.Close()
		return nil, err
	}
	if err := journal.recoverInterruptedLocked(time.Now().UTC()); err != nil {
		_ = releaseOperationJournalLock(lockFile)
		_ = lockFile.Close()
		return nil, err
	}
	return journal, nil
}

func ensurePrivateJournalDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect Setup journal directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("Setup journal directory must be a real directory, not a symlink")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0700); err != nil {
			return fmt.Errorf("restrict Setup journal directory permissions: %w", err)
		}
	}
	return nil
}

func (j *operationJournal) close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.lockFile == nil {
		return nil
	}
	unlockErr := releaseOperationJournalLock(j.lockFile)
	closeErr := j.lockFile.Close()
	j.lockFile = nil
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}

func (j *operationJournal) loadLocked() error {
	info, err := os.Lstat(j.path)
	if errors.Is(err, os.ErrNotExist) {
		j.records = []operationRecord{}
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect Setup operation journal: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return errors.New("Setup operation journal must be a regular file, not a symlink")
	}
	if info.Size() > maxOperationJournalSize {
		return errors.New("Setup operation journal exceeds the supported size limit")
	}
	data, err := os.ReadFile(j.path)
	if err != nil {
		return fmt.Errorf("read Setup operation journal: %w", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		if err := os.Chmod(j.path, 0600); err != nil {
			return fmt.Errorf("restrict Setup operation journal permissions: %w", err)
		}
	}
	var file operationJournalFile
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return fmt.Errorf("decode Setup operation journal: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("Setup operation journal contains trailing data")
	}
	if file.Version != operationJournalVersion {
		return fmt.Errorf("unsupported Setup operation journal version %d", file.Version)
	}
	if len(file.Records) > maxOperationRecords {
		return errors.New("Setup operation journal contains too many records")
	}
	for i := range file.Records {
		if err := validateOperationRecord(file.Records[i]); err != nil {
			return fmt.Errorf("validate Setup operation journal record %q: %w", file.Records[i].ID, err)
		}
	}
	j.records = file.Records
	if j.records == nil {
		j.records = []operationRecord{}
	}
	return nil
}

func validateOperationRecord(record operationRecord) error {
	if !setupPlanIDPattern.MatchString(record.ID) || record.Type == "" || !setupPlanDigestPattern.MatchString(record.PlanDigest) {
		return errors.New("record identity, type or plan digest is missing")
	}
	if record.Type == upgradeOperationType {
		if !setupCommitPattern.MatchString(record.SourceCommit) ||
			!setupPlanDigestPattern.MatchString(record.SourceArchiveSHA256) ||
			record.UpgradeBaseline == nil {
			return errors.New("upgrade journal record is missing its pinned source archive or inspected baseline")
		}
		if err := validateUpgradeBaseline(*record.UpgradeBaseline); err != nil {
			return fmt.Errorf("upgrade journal baseline is invalid: %w", err)
		}
	}
	if record.UpgradeBackupPath != "" {
		if !strings.HasPrefix(record.UpgradeBackupPath, "/var/lib/euryphos/backups/upgrades/") ||
			!strings.HasSuffix(record.UpgradeBackupPath, "/database.sqlite") ||
			filepath.Clean(record.UpgradeBackupPath) != record.UpgradeBackupPath {
			return errors.New("upgrade journal contains an unsafe database backup path")
		}
		if !setupPlanDigestPattern.MatchString(record.UpgradeBackupSHA256) {
			return errors.New("upgrade journal contains an invalid database backup SHA-256")
		}
	}
	if record.UpgradeReleasePath != "" || record.UpgradeVersion != "" {
		if !strings.HasPrefix(record.UpgradeReleasePath, "/opt/euryphos/releases/") ||
			filepath.Clean(record.UpgradeReleasePath) != record.UpgradeReleasePath ||
			record.UpgradeVersion == "" {
			return errors.New("upgrade journal contains an invalid release outcome")
		}
	}
	if record.Type == upgradeOperationType && record.State == operationCompleted &&
		(record.UpgradeBackupPath == "" || record.UpgradeBackupSHA256 == "" ||
			record.UpgradeReleasePath == "" || record.UpgradeVersion == "") {
		return errors.New("completed upgrade journal record is missing its verified backup or release outcome")
	}
	switch record.UpgradeRollbackOutcome {
	case "", "not_needed", "application_restored_database_preserved", "incomplete":
	default:
		return fmt.Errorf("unknown upgrade rollback outcome %q", record.UpgradeRollbackOutcome)
	}

	switch record.State {
	case operationPlanned, operationApproved, operationRunning, operationInterrupted, operationFailed, operationCompleted, operationExpired:
	default:
		return fmt.Errorf("unknown operation state %q", record.State)
	}
	switch record.RollbackEligibility {
	case operationRollbackNotAssessed, operationRollbackNotAvailable, operationRollbackEligible:
	default:
		return fmt.Errorf("unknown rollback eligibility %q", record.RollbackEligibility)
	}
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() {
		return errors.New("record timestamps are missing")
	}
	if len(record.Targets) == 0 || len(record.Targets) > 25 {
		return errors.New("record must contain between 1 and 25 targets")
	}
	for _, target := range record.Targets {
		if target.ID == "" || target.Host == "" || target.Port < 1 || target.Port > 65535 || target.Username == "" {
			return errors.New("record contains an invalid target identity")
		}
	}
	if len(record.Steps) == 0 || len(record.Steps) > 500 {
		return errors.New("record must contain between 1 and 500 steps")
	}
	for _, step := range record.Steps {
		if step.ID == "" || step.TargetID == "" || step.Name == "" || step.Attempts < 0 {
			return errors.New("record contains an invalid step")
		}
		switch step.State {
		case operationStepPending, operationStepRunning, operationStepInterrupted, operationStepFailed, operationStepCompleted:
		default:
			return fmt.Errorf("unknown step state %q", step.State)
		}
	}
	return nil
}

func (j *operationJournal) persistLocked() error {
	file := operationJournalFile{
		Version: operationJournalVersion,
		UpdatedAt: time.Now().UTC(),
		Records: j.records,
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode Setup operation journal: %w", err)
	}
	if len(data) > maxOperationJournalSize {
		return errors.New("Setup operation journal would exceed the supported size limit")
	}
	if err := ensurePrivateJournalDirectory(filepath.Dir(j.path)); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(j.path), ".operations-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary Setup journal: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if runtime.GOOS != "windows" {
		if err := temp.Chmod(0600); err != nil {
			_ = temp.Close()
			return fmt.Errorf("restrict temporary Setup journal permissions: %w", err)
		}
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write temporary Setup journal: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("flush temporary Setup journal: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary Setup journal: %w", err)
	}
	if err := os.Rename(tempName, j.path); err != nil {
		return fmt.Errorf("atomically replace Setup operation journal: %w", err)
	}
	if runtime.GOOS != "windows" {
		dir, err := os.Open(filepath.Dir(j.path))
		if err == nil {
			_ = dir.Sync()
			_ = dir.Close()
		}
	}
	return nil
}

func (j *operationJournal) createPlan(plan *setupPlan) error {
	if plan == nil || plan.ID == "" || plan.Digest == "" || plan.Target.Host == "" || plan.Target.Port < 1 || plan.Target.Username == "" {
		return errors.New("cannot journal an incomplete deployment plan")
	}
	operationType := plan.OperationType
	if operationType == "" {
		operationType = "initial_install"
	}
	var steps []operationStep
	switch operationType {
	case "initial_install":
		steps = []operationStep{
			{ID: "transfer_installer", TargetID: "target-1", Name: "Transfer pinned installer over verified SSH", State: operationStepPending, ResumePolicy: "inspect_before_retry", RollbackPolicy: "not_applicable"},
			{ID: "run_installer", TargetID: "target-1", Name: "Run approved installer and capture its outcome", State: operationStepPending, ResumePolicy: "manual_review", RollbackPolicy: "manual_review"},
			{ID: "verify_master", TargetID: "target-1", Name: "Verify the Master health endpoint", State: operationStepPending, ResumePolicy: "safe_after_reconnect", RollbackPolicy: "not_applicable"},
		}
	case repairOperationType:
		steps = []operationStep{
			{ID: "transfer_installer", TargetID: "target-1", Name: "Transfer pinned repair installer over verified SSH", State: operationStepPending, ResumePolicy: "inspect_before_retry", RollbackPolicy: "not_applicable"},
			{ID: "run_repair", TargetID: "target-1", Name: "Run the approved bounded repair mode", State: operationStepPending, ResumePolicy: "manual_review", RollbackPolicy: "manual_review"},
			{ID: "verify_repair", TargetID: "target-1", Name: "Re-verify deployment identity, release and service state", State: operationStepPending, ResumePolicy: "safe_after_reconnect", RollbackPolicy: "not_applicable"},
		}
	case upgradeOperationType:
		steps = []operationStep{
			{ID: "transfer_installer", TargetID: "target-1", Name: "Transfer the exact pinned installer", State: operationStepPending, ResumePolicy: "inspect_before_retry", RollbackPolicy: "not_applicable"},
			{ID: "transfer_source_archive", TargetID: "target-1", Name: "Transfer and verify the exact pinned source archive", State: operationStepPending, ResumePolicy: "inspect_before_retry", RollbackPolicy: "not_applicable"},
			{ID: "run_upgrade", TargetID: "target-1", Name: "Run the approved single-node upgrade transaction", State: operationStepPending, ResumePolicy: "manual_review", RollbackPolicy: "manual_review"},
			{ID: "verify_upgrade", TargetID: "target-1", Name: "Re-inspect the upgraded release, database and service", State: operationStepPending, ResumePolicy: "safe_after_reconnect", RollbackPolicy: "not_applicable"},
		}
	default:
		return fmt.Errorf("unsupported Setup operation type %q", operationType)
	}
	now := time.Now().UTC()
	target := operationTarget{
		ID: "target-1", Host: plan.Target.Host, Port: plan.Target.Port,
		Username: plan.Target.Username, OS: plan.Target.OS,
		Version: plan.Target.Version, Architecture: plan.Target.Architecture,
	}
	record := operationRecord{
		ID: plan.ID, Type: operationType, State: operationPlanned,
		CreatedAt: plan.CreatedAt.UTC(), UpdatedAt: now, ExpiresAt: plan.ExpiresAt.UTC(),
		PlanDigest: plan.Digest, Profile: plan.Profile, SourceCommit: plan.SourceCommit,
		InstallerSHA256: plan.InstallerSHA256, SourceArchiveSHA256: plan.SourceArchiveSHA256,
		UpgradeBaseline: plan.UpgradeBaseline, Actions: append([]string(nil), plan.Actions...),
		Targets: []operationTarget{target},
		RecoveryState: operationRecoveryNotRequired,
		RecoveryNotes: "No remote changes have been approved or started.",
		RollbackEligibility: operationRollbackNotAvailable,
		RollbackNotes: "No automatic rollback is claimed. Initial install has no previous release; repair retains a pre-operation configuration/systemd snapshot; upgrade rollback remains unavailable until a verified release/configuration/database transaction and schema-compatibility contract are implemented.",
		Steps: steps,
		Events: []operationEvent{{At: now, State: string(operationPlanned), Message: "Reviewed deployment plan recorded on this workstation."}},
	}
	if err := validateOperationRecord(record); err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if findOperationRecord(j.records, record.ID) >= 0 {
		return fmt.Errorf("operation %s already exists in the journal", record.ID)
	}
	for _, existing := range j.records {
		if existing.State == operationApproved || existing.State == operationRunning {
			return fmt.Errorf("operation %s is already %s; inspect it before creating another approved operation", existing.ID, existing.State)
		}
		if existing.State == operationInterrupted || existing.State == operationFailed {
			for _, priorTarget := range existing.Targets {
				if strings.EqualFold(priorTarget.Host, target.Host) && priorTarget.Port == target.Port {
					return fmt.Errorf("target %s:%d has an unresolved %s operation %s; inspect the remote host before starting another deployment", target.Host, target.Port, existing.State, existing.ID)
				}
			}
		}
	}
	previous := append([]operationRecord(nil), j.records...)
	j.records = append(j.records, record)
	j.pruneLocked()
	if len(j.records) > maxOperationRecords {
		j.records = previous
		return errors.New("operation journal is full; archive or remove completed records before creating another plan")
	}
	if err := j.persistLocked(); err != nil {
		j.records = previous
		return err
	}
	return nil
}

func (j *operationJournal) approve(id, digest string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State == operationApproved && record.PlanDigest == digest {
			return nil
		}
		if record.State != operationPlanned {
			return fmt.Errorf("operation cannot be approved from state %q", record.State)
		}
		if record.PlanDigest != digest {
			return errors.New("approval digest does not match the journaled plan")
		}
		if !now.Before(record.ExpiresAt) {
			record.State = operationExpired
			record.UpdatedAt = now
			addOperationEvent(record, now, string(record.State), "", "Plan expired before operator approval.")
			return errors.New("deployment plan expired; generate and review a new plan")
		}
		record.State = operationApproved
		record.ApprovedAt = timePointer(now)
		record.UpdatedAt = now
		record.RecoveryNotes = "Operator approval is recorded; remote execution has not yet been marked started."
		addOperationEvent(record, now, string(record.State), "", "Operator approved the exact reviewed plan digest.")
		return nil
	})
}

func (j *operationJournal) start(id string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationApproved {
			return fmt.Errorf("operation cannot start from state %q", record.State)
		}
		record.State = operationRunning
		record.StartedAt = timePointer(now)
		record.UpdatedAt = now
		record.RecoveryNotes = "If Setup exits before completion, reconnect to the same verified target. Use read-only postcondition recovery only if the expected release, valid manifest, active service and healthy Master can all be proven; otherwise inspect the target manually. Remote side effects are not replayed automatically."
		addOperationEvent(record, now, string(record.State), "", "Execution started after the approved plan was revalidated.")
		return nil
	})
}

func (j *operationJournal) startStep(id, stepID string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationRunning {
			return fmt.Errorf("cannot start a step while operation is %q", record.State)
		}
		step := findOperationStep(record, stepID)
		if step == nil {
			return fmt.Errorf("unknown operation step %q", stepID)
		}
		if step.State != operationStepPending {
			return fmt.Errorf("step %q is %q and cannot be replayed automatically", stepID, step.State)
		}
		step.State = operationStepRunning
		step.Attempts++
		step.StartedAt = timePointer(now)
		step.Error = ""
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), stepID, "Step execution started.")
		return nil
	})
}

func (j *operationJournal) completeStep(id, stepID string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationRunning {
			return fmt.Errorf("cannot complete a step while operation is %q", record.State)
		}
		step := findOperationStep(record, stepID)
		if step == nil || step.State != operationStepRunning {
			return fmt.Errorf("step %q is not running", stepID)
		}
		step.State = operationStepCompleted
		step.CompletedAt = timePointer(now)
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), stepID, "Step completed successfully.")
		return nil
	})
}

func (j *operationJournal) failStep(id, stepID, failure string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationRunning {
			return fmt.Errorf("cannot fail a step while operation is %q", record.State)
		}
		step := findOperationStep(record, stepID)
		if step == nil || step.State != operationStepRunning {
			return fmt.Errorf("step %q is not running", stepID)
		}
		step.State = operationStepFailed
		step.Error = boundedJournalText(failure, 2000)
		record.State = operationFailed
		record.Failure = step.Error
		record.RecoveryState = operationRecoveryManualReview
		record.RecoveryNotes = "Remote execution may have partially changed the target. Reconnect over verified SSH and use the read-only postcondition check where the target contains an Euryphos installation; otherwise inspect the host manually. Never rerun the installer automatically."
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), stepID, "Step failed; manual target inspection is required.")
		return nil
	})
}

func (j *operationJournal) fail(id, failure string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationRunning && record.State != operationApproved {
			return fmt.Errorf("cannot fail an operation while it is %q", record.State)
		}
		record.State = operationFailed
		record.Failure = boundedJournalText(failure, 2000)
		for stepIndex := range record.Steps {
			if record.Steps[stepIndex].State == operationStepRunning {
				record.Steps[stepIndex].State = operationStepInterrupted
				record.Steps[stepIndex].Error = "Step outcome could not be recorded reliably; inspect the target before retrying."
			}
		}
		record.RecoveryState = operationRecoveryManualReview
		record.RecoveryNotes = "The operation did not finish normally. Reconnect over verified SSH and use read-only postcondition verification if an Euryphos installation is present; otherwise inspect the host manually. No installer retry or rollback is automatic."
		record.UpdatedAt = now
		addOperationEvent(record, now, string(record.State), "", "Operation failed; manual target inspection is required.")
		return nil
	})
}

func (j *operationJournal) complete(id string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.State != operationRunning {
			return fmt.Errorf("cannot complete an operation while it is %q", record.State)
		}
		for _, step := range record.Steps {
			if step.State != operationStepCompleted {
				return fmt.Errorf("cannot complete operation while step %q is %q", step.ID, step.State)
			}
		}
		if record.Type == upgradeOperationType &&
			(record.UpgradeBackupPath == "" || record.UpgradeBackupSHA256 == "" ||
				record.UpgradeReleasePath == "" || record.UpgradeVersion == "") {
			return errors.New("cannot complete upgrade without a verified backup reference and release identity")
		}
		record.State = operationCompleted
		record.CompletedAt = timePointer(now)
		record.UpdatedAt = now
		record.RecoveryState = operationRecoveryNotRequired
		record.RecoveryNotes = "All journaled steps completed and the Master health endpoint passed."
		switch record.Type {
		case repairOperationType:
			record.Result = "Single-node repair and listener reconfiguration completed; deployment identity, active release, service state and approved listener values were reverified."
		case upgradeOperationType:
			record.Result = "Single-node upgrade completed and postconditions were reverified. Prior application release retained; verified SQLite backup preserved; live database was not replaced."
		default:
			record.Result = "Initial Master installation and local health verification completed."
		}
		addOperationEvent(record, now, string(record.State), "", "All operation steps completed.")
		return nil
	})
}

func (j *operationJournal) update(id string, mutate func(*operationRecord, time.Time) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	index := findOperationRecord(j.records, id)
	if index < 0 {
		return fmt.Errorf("operation %q was not found in the journal", id)
	}
	before, err := cloneOperationRecord(j.records[index])
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := mutate(&j.records[index], now); err != nil {
		// Expiration is itself a durable state transition. Persist that specific
		// transition before returning its user-facing rejection.
		if j.records[index].State != before.State {
			if persistErr := j.persistLocked(); persistErr != nil {
				j.records[index] = before
				return persistErr
			}
		} else {
			j.records[index] = before
		}
		return err
	}
	if err := validateOperationRecord(j.records[index]); err != nil {
		j.records[index] = before
		return err
	}
	if err := j.persistLocked(); err != nil {
		j.records[index] = before
		return err
	}
	return nil
}

func (j *operationJournal) get(id string) (operationRecord, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	index := findOperationRecord(j.records, id)
	if index < 0 {
		return operationRecord{}, fmt.Errorf("operation %q was not found in the journal", id)
	}
	return cloneOperationRecord(j.records[index])
}

// recoverByVerifiedPostconditions completes an interrupted initial install only
// after the caller has independently verified the expected release and health.
// It never launches, retries or rolls back a remote command.
func (j *operationJournal) recoverByVerifiedPostconditions(id string) error {
	return j.update(id, func(record *operationRecord, now time.Time) error {
		if record.Type != "initial_install" || (record.State != operationInterrupted && record.State != operationFailed) {
			return fmt.Errorf("operation cannot be recovered from state %q", record.State)
		}
		if !setupCommitPattern.MatchString(record.SourceCommit) {
			return errors.New("operation has no valid pinned source commit for postcondition verification")
		}
		for stepIndex := range record.Steps {
			step := &record.Steps[stepIndex]
			if step.State != operationStepCompleted {
				step.State = operationStepCompleted
				step.CompletedAt = timePointer(now)
				step.Error = ""
				addOperationEvent(record, now, string(operationCompleted), step.ID, "Step completion inferred from verified remote release and health postconditions; no step was replayed.")
			}
		}
		record.State = operationCompleted
		record.CompletedAt = timePointer(now)
		record.UpdatedAt = now
		record.RecoveryState = operationRecoveryNotRequired
		record.RecoveryNotes = "Recovered after reconnect by verifying the exact pinned Euryphos release, valid deployment manifest, completed installer process, active systemd service and Master health endpoint. No installer action was repeated."
		record.Result = "Initial installation completion recovered through read-only remote postcondition verification."
		record.Failure = ""
		addOperationEvent(record, now, string(record.State), "", "Operator-confirmed recovery completed using read-only remote postconditions.")
		return nil
	})
}

func (j *operationJournal) list() ([]operationRecord, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	result := make([]operationRecord, 0, len(j.records))
	for _, record := range j.records {
		copy, err := cloneOperationRecord(record)
		if err != nil {
			return nil, err
		}
		result = append(result, copy)
	}
	sort.Slice(result, func(i, k int) bool { return result[i].CreatedAt.After(result[k].CreatedAt) })
	return result, nil
}

func (j *operationJournal) recoverInterruptedLocked(now time.Time) error {
	changed := false
	for i := range j.records {
		record := &j.records[i]
		switch record.State {
		case operationApproved, operationRunning:
			record.State = operationInterrupted
			record.UpdatedAt = now
			record.RecoveryState = operationRecoveryManualReview
			record.RecoveryNotes = "Setup exited while this operation was approved or running. Its remote outcome is unknown. Reconnect using the same verified SSH host identity and inspect the service, manifest and installer logs before deciding what to do. This operation will not be replayed automatically."
			for stepIndex := range record.Steps {
				step := &record.Steps[stepIndex]
				if step.State == operationStepRunning {
					step.State = operationStepInterrupted
					step.Error = "Setup exited before this step recorded completion; inspect the target before retrying."
				}
			}
			addOperationEvent(record, now, string(record.State), "", "Setup restart detected an unfinished operation; manual inspection is required.")
			changed = true
		case operationPlanned:
			if !now.Before(record.ExpiresAt) {
				record.State = operationExpired
				record.UpdatedAt = now
				addOperationEvent(record, now, string(record.State), "", "Unapproved deployment plan expired.")
				changed = true
			}
		}
	}
	if changed {
		return j.persistLocked()
	}
	return nil
}

func (j *operationJournal) pruneLocked() {
	if len(j.records) <= maxOperationRecords {
		return
	}
	sort.Slice(j.records, func(i, k int) bool { return j.records[i].CreatedAt.Before(j.records[k].CreatedAt) })
	for len(j.records) > maxOperationRecords {
		remove := -1
		for i, record := range j.records {
			if record.State == operationCompleted || record.State == operationFailed || record.State == operationExpired {
				remove = i
				break
			}
		}
		if remove < 0 {
			return
		}
		j.records = append(j.records[:remove], j.records[remove+1:]...)
	}
}

func findOperationRecord(records []operationRecord, id string) int {
	for i := range records {
		if records[i].ID == id {
			return i
		}
	}
	return -1
}

func findOperationStep(record *operationRecord, id string) *operationStep {
	for i := range record.Steps {
		if record.Steps[i].ID == id {
			return &record.Steps[i]
		}
	}
	return nil
}

func addOperationEvent(record *operationRecord, at time.Time, state, stepID, message string) {
	record.Events = append(record.Events, operationEvent{At: at, State: state, StepID: stepID, Message: message})
	if len(record.Events) > maxOperationEvents {
		record.Events = append([]operationEvent(nil), record.Events[len(record.Events)-maxOperationEvents:]...)
	}
}

func timePointer(value time.Time) *time.Time {
	copy := value
	return &copy
}

func boundedJournalText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) > limit {
		value = value[:limit]
	}
	return value
}

func cloneOperationRecord(record operationRecord) (operationRecord, error) {
	encoded, err := json.Marshal(record)
	if err != nil {
		return operationRecord{}, err
	}
	var clone operationRecord
	if err := json.Unmarshal(encoded, &clone); err != nil {
		return operationRecord{}, err
	}
	return clone, nil
}
