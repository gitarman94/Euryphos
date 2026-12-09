package main

import (
	"bytes"
	"encoding/hex"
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

	"github.com/gitarman94/euryphos/internal/pki"
)

const (
	setupPKIRenewalJournalVersion = 1
	setupPKIRenewalJournalMaxBytes = 512 << 10
	setupPKIRenewalJournalMaxRecords = 40
)

type setupPKIRenewalRecord struct {
	OperationID       string                  `json:"operation_id"`
	Identity          pki.Identity            `json:"identity"`
	Target            setupOperationTarget    `json:"target"`
	State             string                  `json:"state"`
	PreviousCertificate pki.CertificateMetadata `json:"previous_certificate"`
	PreviousFingerprintSHA256 string `json:"previous_fingerprint_sha256,omitempty"`
	CandidateCertificate *pki.CertificateMetadata `json:"candidate_certificate,omitempty"`
	ApprovalIntentAt  *time.Time              `json:"approval_intent_at,omitempty"`
	ApprovedAt        *time.Time              `json:"approved_at,omitempty"`
	ApprovalDigestSHA256 string               `json:"approval_digest_sha256,omitempty"`
	Activation         *pki.PendingLeafActivation `json:"activation,omitempty"`
	LastInspectedAt   *time.Time              `json:"last_inspected_at,omitempty"`
	Detail            string                  `json:"detail,omitempty"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
}

type setupPKIRenewalJournalDocument struct {
	Version int                      `json:"version"`
	Records  []setupPKIRenewalRecord `json:"records"`
}

type setupPKIRenewalJournalStore struct {
	mu      sync.Mutex
	dir     string
	path    string
	records []setupPKIRenewalRecord
}

// openSetupPKIRenewalJournalStore opens the persistent Setup certificate renewal journal.
func openSetupPKIRenewalJournalStore() (*setupPKIRenewalJournalStore, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate workstation configuration directory for PKI renewal journal: %w", err)
	}
	return openSetupPKIRenewalJournalStoreAt(configDir)
}

// openSetupPKIRenewalJournalStoreAt opens the renewal journal at the specified database path.
func openSetupPKIRenewalJournalStoreAt(configDir string) (*setupPKIRenewalJournalStore, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, errors.New("workstation configuration directory is empty")
	}
	root := filepath.Join(configDir, "Euryphos")
	dir := filepath.Join(root, "Setup")
	for _, path := range []string{root, dir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, fmt.Errorf("create private PKI renewal journal directory: %w", err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, errors.New("PKI renewal journal path must be a real directory")
		}
		if err := os.Chmod(path, 0700); err != nil {
			return nil, fmt.Errorf("protect PKI renewal journal directory: %w", err)
		}
	}
	store := &setupPKIRenewalJournalStore{
		dir: dir, path: filepath.Join(dir, "pki-renewals.json"),
		records: []setupPKIRenewalRecord{},
	}
	info, err := os.Lstat(store.path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > setupPKIRenewalJournalMaxBytes {
			return nil, errors.New("PKI renewal journal must be a bounded regular file, not a symlink or special file")
		}
		if err := os.Chmod(store.path, 0600); err != nil {
			return nil, fmt.Errorf("protect PKI renewal journal file: %w", err)
		}
		data, err := os.ReadFile(store.path)
		if err != nil {
			return nil, fmt.Errorf("read PKI renewal journal: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var document setupPKIRenewalJournalDocument
		if err := decoder.Decode(&document); err != nil {
			return nil, fmt.Errorf("decode PKI renewal journal: %w", err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, errors.New("PKI renewal journal contains trailing data")
		}
		if document.Version != setupPKIRenewalJournalVersion || len(document.Records) > setupPKIRenewalJournalMaxRecords {
			return nil, errors.New("PKI renewal journal version or record count is unsupported")
		}
		seen := make(map[string]bool, len(document.Records))
		for _, record := range document.Records {
			if err := validateSetupPKIRenewalRecord(record); err != nil {
				return nil, fmt.Errorf("invalid PKI renewal journal record: %w", err)
			}
			if seen[record.OperationID] {
				return nil, errors.New("PKI renewal journal contains duplicate operation IDs")
			}
			seen[record.OperationID] = true
		}
		store.records = document.Records
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect PKI renewal journal: %w", err)
	}
	return store, nil
}

// validateSetupPKIRenewalRecord validates a persisted certificate renewal record.
func validateSetupPKIRenewalRecord(record setupPKIRenewalRecord) error {
	if !pki.ValidPendingLeafOperationID(record.OperationID) {
		return errors.New("invalid pending renewal operation ID")
	}
	if err := setupRenewalIdentity(record.Identity); err != nil {
		return fmt.Errorf("invalid pending renewal identity: %w", err)
	}
	if strings.TrimSpace(record.Target.Host) == "" || len(record.Target.Host) > 253 ||
		record.Target.Port < 1 || record.Target.Port > 65535 ||
		strings.TrimSpace(record.Target.Username) == "" || len(record.Target.Username) > 128 ||
		len(record.Target.Fingerprint) > 256 {
		return errors.New("invalid pending renewal target")
	}
	switch record.State {
	case "preparing", "prepared", "staged", "approval_pending", "approved", "activation_pending",
		"activated", "activation_rolled_back", "activation_needs_inspection", "stale", "needs_inspection":
	default:
		return errors.New("invalid pending renewal state")
	}
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() {
		return errors.New("pending renewal timestamps are required")
	}
	if record.State != "preparing" && !validSetupFingerprint(record.PreviousFingerprintSHA256) {
		return errors.New("pending renewal previous certificate fingerprint is missing")
	}
	if record.PreviousCertificate.FingerprintSHA256 != "" {
		if !validSetupCertificateMetadata(record.PreviousCertificate) ||
			record.PreviousCertificate.FingerprintSHA256 != record.PreviousFingerprintSHA256 {
			return errors.New("pending renewal previous certificate metadata is inconsistent")
		}
	} else if record.State == "prepared" || record.State == "staged" ||
		record.State == "approval_pending" || record.State == "approved" ||
		record.State == "activation_pending" || record.State == "activated" ||
		record.State == "activation_rolled_back" || record.State == "activation_needs_inspection" {
		return errors.New("prepared or staged renewal requires complete previous certificate metadata")
	}
	if record.CandidateCertificate != nil && !validSetupCertificateMetadata(*record.CandidateCertificate) {
		return errors.New("pending renewal candidate certificate metadata is invalid")
	}
	if record.State == "staged" || record.State == "approval_pending" || record.State == "approved" ||
		record.State == "activation_pending" || record.State == "activated" ||
		record.State == "activation_rolled_back" || record.State == "activation_needs_inspection" {
		if record.CandidateCertificate == nil {
			return errors.New("staged renewal state requires candidate metadata")
		}
	}
	if record.State == "approval_pending" || record.State == "approved" ||
		record.State == "activation_pending" || record.State == "activated" ||
		record.State == "activation_rolled_back" || record.State == "activation_needs_inspection" {
		if record.ApprovalIntentAt == nil {
			return errors.New("approved renewal state requires a durable local approval intent")
		}
	}
	if record.State == "approved" || record.State == "activation_pending" ||
		record.State == "activated" || record.State == "activation_rolled_back" ||
		record.State == "activation_needs_inspection" {
		if record.ApprovedAt == nil || !validSetupFingerprint(record.ApprovalDigestSHA256) {
			return errors.New("approved or activating renewal state requires a verified target receipt and approval digest")
		}
	}
	if record.ApprovedAt != nil && record.ApprovalIntentAt == nil {
		return errors.New("approval completion cannot exist without a local approval intent")
	}
	if record.State == "activated" && (record.Activation == nil || record.Activation.State != "active") {
		return errors.New("activated renewal requires a verified target activation receipt")
	}
	if record.State == "activation_rolled_back" && (record.Activation == nil || record.Activation.State != "rolled_back") {
		return errors.New("rolled-back renewal requires a target rollback receipt")
	}
	if record.State == "activation_needs_inspection" && (record.Activation == nil || record.Activation.State != "rollback_failed") {
		return errors.New("activation recovery state requires an unresolved target rollback receipt")
	}
	if record.Activation != nil {
		activation := record.Activation
		if activation.Version != 1 || activation.OperationID != record.OperationID {
			return errors.New("local activation receipt version or operation ID does not match the renewal")
		}
		if !pkiIdentityEqualSetup(activation.Identity, record.Identity) {
			return errors.New("local activation receipt identity does not match the renewal identity")
		}
		if activation.PreviousFingerprintSHA256 != record.PreviousFingerprintSHA256 ||
			!validSetupFingerprint(activation.PreviousFingerprintSHA256) {
			return errors.New("local activation receipt previous fingerprint does not match the approved renewal")
		}
		if record.CandidateCertificate == nil ||
			activation.CandidateFingerprintSHA256 != record.CandidateCertificate.FingerprintSHA256 ||
			!validSetupFingerprint(activation.CandidateFingerprintSHA256) {
			return errors.New("local activation receipt candidate fingerprint does not match the reviewed candidate")
		}
		if activation.ApprovalDigestSHA256 != record.ApprovalDigestSHA256 ||
			!validSetupFingerprint(activation.ApprovalDigestSHA256) {
			return errors.New("local activation receipt approval digest does not match the target approval receipt")
		}
		if activation.CreatedAt.IsZero() || activation.UpdatedAt.IsZero() ||
			activation.UpdatedAt.Before(activation.CreatedAt) {
			return errors.New("local activation receipt timestamps are invalid")
		}
		switch activation.State {
		case "prepared", "switched", "restart_authorized", "start_attempted",
			"active", "rollback_restart_authorized", "rolled_back", "rollback_failed":
		default:
			return errors.New("local activation receipt has an unsupported state")
		}
	}
	if len(record.Detail) > 1024 {
		return errors.New("pending renewal detail exceeds its size limit")
	}
	return nil
}

// validSetupCertificateMetadata validates certificate metadata recorded by Setup.
func validSetupCertificateMetadata(metadata pki.CertificateMetadata) bool {
	return validSetupFingerprint(metadata.FingerprintSHA256) &&
		strings.TrimSpace(metadata.SerialNumber) != "" && len(metadata.SerialNumber) <= 128 &&
		!metadata.NotBefore.IsZero() && !metadata.NotAfter.IsZero() &&
		metadata.NotAfter.After(metadata.NotBefore)
}

// validSetupFingerprint validates a SHA-256 certificate fingerprint.
func validSetupFingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

// cloneSetupPKIRenewalRecords returns independent copies of the renewal records.
func cloneSetupPKIRenewalRecords(records []setupPKIRenewalRecord) ([]setupPKIRenewalRecord, error) {
	encoded, err := json.Marshal(records)
	if err != nil {
		return nil, err
	}
	var cloned []setupPKIRenewalRecord
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, err
	}
	if cloned == nil {
		cloned = []setupPKIRenewalRecord{}
	}
	return cloned, nil
}

// upsert creates or replaces a certificate renewal journal record.
func (s *setupPKIRenewalJournalStore) upsert(record setupPKIRenewalRecord) error {
	if s == nil {
		return errors.New("durable PKI renewal journal is unavailable")
	}
	if err := validateSetupPKIRenewalRecord(record); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := cloneSetupPKIRenewalRecords(s.records)
	if err != nil {
		return err
	}
	found := false
	for i := range candidate {
		if candidate[i].OperationID == record.OperationID {
			candidate[i] = record
			found = true
			break
		}
	}
	if !found {
		if len(candidate) >= setupPKIRenewalJournalMaxRecords {
			return errors.New("PKI renewal journal is full; archive or inspect existing operations before creating another")
		}
		candidate = append(candidate, record)
	}
	if err := s.persistLocked(candidate); err != nil {
		return err
	}
	s.records = candidate
	return nil
}

// get returns one certificate renewal record by identifier.
func (s *setupPKIRenewalJournalStore) get(operationID string) (setupPKIRenewalRecord, bool) {
	if s == nil {
		return setupPKIRenewalRecord{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.OperationID == operationID {
			return record, true
		}
	}
	return setupPKIRenewalRecord{}, false
}

// list returns certificate renewal records matching the requested filters.
func (s *setupPKIRenewalJournalStore) list() []setupPKIRenewalRecord {
	if s == nil {
		return []setupPKIRenewalRecord{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := cloneSetupPKIRenewalRecords(s.records)
	if err != nil {
		return []setupPKIRenewalRecord{}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt.After(records[j].CreatedAt) })
	return records
}

// update updates a certificate renewal record and persists its state.
func (s *setupPKIRenewalJournalStore) update(operationID string, mutate func(*setupPKIRenewalRecord) error) error {
	if s == nil {
		return errors.New("durable PKI renewal journal is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := cloneSetupPKIRenewalRecords(s.records)
	if err != nil {
		return err
	}
	index := -1
	for i := range candidate {
		if candidate[i].OperationID == operationID {
			index = i
			break
		}
	}
	if index < 0 {
		return errors.New("PKI renewal operation was not found in the workstation journal")
	}
	if err := mutate(&candidate[index]); err != nil {
		return err
	}
	candidate[index].UpdatedAt = time.Now().UTC()
	if err := validateSetupPKIRenewalRecord(candidate[index]); err != nil {
		return err
	}
	if err := s.persistLocked(candidate); err != nil {
		return err
	}
	s.records = candidate
	return nil
}

// persistLocked persists the renewal journal while its state lock is held.
func (s *setupPKIRenewalJournalStore) persistLocked(records []setupPKIRenewalRecord) error {
	document := setupPKIRenewalJournalDocument{Version: setupPKIRenewalJournalVersion, Records: records}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return fmt.Errorf("encode PKI renewal journal: %w", err)
	}
	if len(data) > setupPKIRenewalJournalMaxBytes {
		return errors.New("PKI renewal journal would exceed its size limit")
	}
	if info, err := os.Lstat(s.path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("refuse to replace a non-regular PKI renewal journal")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect PKI renewal journal before write: %w", err)
	}
	temp, err := os.CreateTemp(s.dir, ".pki-renewals-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("publish PKI renewal journal atomically: %w", err)
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync PKI renewal journal directory: %w", err)
	}
	return nil
}

// setupPKIRenewalTarget returns the verified target associated with a renewal record.
func setupPKIRenewalTarget(state targetState) setupOperationTarget {
	return setupOperationTarget{
		Host: state.Host, Port: state.Port, Username: state.Username,
		OS: state.OS, Version: state.Version, Architecture: state.Architecture,
		Fingerprint: state.Fingerprint,
	}
}

// setupPKIRenewalTargetMatches checks whether a renewal target matches its recorded identity.
func setupPKIRenewalTargetMatches(record setupOperationTarget, state targetState) bool {
	return record.Host == state.Host && record.Port == state.Port &&
		record.Username == state.Username && record.Fingerprint != "" &&
		record.Fingerprint == state.Fingerprint
}
