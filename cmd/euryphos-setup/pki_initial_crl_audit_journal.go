package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	setupPKIBootstrapCRLAuditJournalVersion = 1
	setupPKIBootstrapCRLAuditJournalMaxBytes = 128 << 10
	setupPKIBootstrapCRLAuditJournalMaxRecords = 40
)

var setupPKIBootstrapCRLAuditFingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

type setupPKIBootstrapCRLAuditJournalRecord struct {
	OperationID string            `json:"operation_id"`
	DeploymentID string           `json:"deployment_id"`
	MasterNodeID string           `json:"master_node_id"`
	Target setupOperationTarget   `json:"target"`
	StartedEvent setupPKIAuditEvent `json:"started_event"`
	ResultEvent *setupPKIAuditEvent `json:"result_event,omitempty"`
	State string                  `json:"state"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
}

type setupPKIBootstrapCRLAuditJournalDocument struct {
	Version int `json:"version"`
	Records []setupPKIBootstrapCRLAuditJournalRecord `json:"records"`
}

type setupPKIBootstrapCRLAuditJournalStore struct {
	mu sync.Mutex
	dir string
	path string
	records []setupPKIBootstrapCRLAuditJournalRecord
}

func openSetupPKIBootstrapCRLAuditJournalStore() (*setupPKIBootstrapCRLAuditJournalStore, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate workstation configuration directory for initial-CRL audit journal: %w", err)
	}
	return openSetupPKIBootstrapCRLAuditJournalStoreAt(configDir)
}

func openSetupPKIBootstrapCRLAuditJournalStoreAt(configDir string) (*setupPKIBootstrapCRLAuditJournalStore, error) {
	if strings.TrimSpace(configDir) == "" {
		return nil, errors.New("workstation configuration directory is empty")
	}
	root := filepath.Join(configDir, "Euryphos")
	dir := filepath.Join(root, "Setup")
	for _, path := range []string{root, dir} {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, fmt.Errorf("create private initial-CRL audit journal directory: %w", err)
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, errors.New("initial-CRL audit journal path must be a real directory")
		}
		if err := os.Chmod(path, 0700); err != nil {
			return nil, fmt.Errorf("protect initial-CRL audit journal directory: %w", err)
		}
	}

	store := &setupPKIBootstrapCRLAuditJournalStore{
		dir: dir, path: filepath.Join(dir, "pki-initial-crl-audits.json"),
		records: []setupPKIBootstrapCRLAuditJournalRecord{},
	}
	info, err := os.Lstat(store.path)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() ||
			info.Size() > setupPKIBootstrapCRLAuditJournalMaxBytes {
			return nil, errors.New("initial-CRL audit journal must be a bounded regular file, not a symlink or special file")
		}
		if err := os.Chmod(store.path, 0600); err != nil {
			return nil, fmt.Errorf("protect initial-CRL audit journal file: %w", err)
		}
		data, err := os.ReadFile(store.path)
		if err != nil {
			return nil, fmt.Errorf("read initial-CRL audit journal: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var document setupPKIBootstrapCRLAuditJournalDocument
		if err := decoder.Decode(&document); err != nil {
			return nil, fmt.Errorf("decode initial-CRL audit journal: %w", err)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return nil, errors.New("initial-CRL audit journal contains trailing data")
		}
		if document.Version != setupPKIBootstrapCRLAuditJournalVersion ||
			len(document.Records) > setupPKIBootstrapCRLAuditJournalMaxRecords {
			return nil, errors.New("initial-CRL audit journal version or record count is unsupported")
		}
		seen := make(map[string]bool, len(document.Records))
		for _, record := range document.Records {
			if err := validateSetupPKIBootstrapCRLAuditJournalRecord(record); err != nil {
				return nil, fmt.Errorf("invalid initial-CRL audit journal record: %w", err)
			}
			if seen[record.OperationID] {
				return nil, errors.New("initial-CRL audit journal contains duplicate operation IDs")
			}
			seen[record.OperationID] = true
		}
		store.records = document.Records
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect initial-CRL audit journal: %w", err)
	}
	return store, nil
}

func validateSetupPKIBootstrapCRLAuditJournalRecord(record setupPKIBootstrapCRLAuditJournalRecord) error {
	if !setupPlanIDPattern.MatchString(record.OperationID) {
		return errors.New("invalid initial-CRL audit operation ID")
	}
	if strings.TrimSpace(record.DeploymentID) == "" || len(record.DeploymentID) > 128 ||
		strings.TrimSpace(record.MasterNodeID) == "" || len(record.MasterNodeID) > 128 {
		return errors.New("initial-CRL audit deployment binding is missing or oversized")
	}
	if strings.TrimSpace(record.Target.Host) == "" || len(record.Target.Host) > 253 ||
		record.Target.Port < 1 || record.Target.Port > 65535 ||
		strings.TrimSpace(record.Target.Username) == "" || len(record.Target.Username) > 128 ||
		!setupPKIBootstrapCRLAuditFingerprintPattern.MatchString(record.Target.Fingerprint) {
		return errors.New("initial-CRL audit SSH target or approved host-key fingerprint is invalid")
	}
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() || record.UpdatedAt.Before(record.CreatedAt) {
		return errors.New("initial-CRL audit journal timestamps are invalid")
	}
	event := record.StartedEvent
	startedAt, startedAtErr := time.Parse(time.RFC3339Nano, event.OccurredAt)
	if event.OperationID != record.OperationID || event.Phase != "started" ||
		event.Action != "crl.initialization" || event.EventID != setupPKIAuditEventID(record.OperationID, "started") ||
		event.TargetHost != record.Target.Host || event.HostKeyFingerprint != record.Target.Fingerprint ||
		event.PriorCRLNumber != "0" || event.ResultCRLNumber != "" || event.Outcome != "started" ||
		startedAtErr != nil || startedAt.IsZero() {
		return errors.New("initial-CRL started event does not match its durable operation and SSH target")
	}
	switch record.State {
	case "authorizing", "started", "result_pending", "result_unknown", "reconciliation_pending", "completed":
	default:
		return errors.New("invalid initial-CRL audit journal state")
	}
	if record.State == "authorizing" || record.State == "started" {
		if record.ResultEvent != nil {
			return errors.New("initial-CRL audit result cannot precede the started phase")
		}
		return nil
	}
	if record.ResultEvent == nil {
		return errors.New("initial-CRL audit result state requires a durable result event")
	}
	result := *record.ResultEvent
	if result.OperationID != record.OperationID || result.Action != "crl.initialization" ||
		result.EventID != setupPKIAuditEventID(record.OperationID, result.Phase) ||
		result.TargetHost != record.Target.Host || result.HostKeyFingerprint != record.Target.Fingerprint ||
		result.PriorCRLNumber != "0" {
		return errors.New("initial-CRL result event does not match its durable operation and SSH target")
	}
	resultAt, resultAtErr := time.Parse(time.RFC3339Nano, result.OccurredAt)
	if resultAtErr != nil || resultAt.IsZero() {
		return errors.New("initial-CRL result event timestamp is invalid")
	}
	switch {
	case result.Phase == "result" && result.Outcome == "unknown" && result.ResultCRLNumber == "":
	case result.Phase == "result" && result.Outcome == "success" && validPositiveDecimal(result.ResultCRLNumber):
	case result.Phase == "reconciled" && result.Outcome == "success" && validPositiveDecimal(result.ResultCRLNumber):
	default:
		return errors.New("initial-CRL result event phase or outcome is invalid")
	}
	switch record.State {
	case "result_pending":
		if result.Phase != "result" {
			return errors.New("pending initial-CRL result state requires a result event")
		}
	case "result_unknown":
		if result.Phase != "result" || result.Outcome != "unknown" {
			return errors.New("unknown initial-CRL audit state requires an unknown result event")
		}
	case "reconciliation_pending":
		if result.Phase != "reconciled" || result.Outcome != "success" {
			return errors.New("pending initial-CRL reconciliation requires a successful reconciled event")
		}
	case "completed":
		if result.Outcome != "success" {
			return errors.New("completed initial-CRL audit state requires a successful result event")
		}
	}
	if resultAt.Before(startedAt) || record.UpdatedAt.Before(resultAt) {
		return errors.New("initial-CRL result timestamp precedes its start or journal update")
	}
	return nil
}

func cloneSetupPKIBootstrapCRLAuditJournalRecords(records []setupPKIBootstrapCRLAuditJournalRecord) ([]setupPKIBootstrapCRLAuditJournalRecord, error) {
	data, err := json.Marshal(records)
	if err != nil {
		return nil, err
	}
	var cloned []setupPKIBootstrapCRLAuditJournalRecord
	if err := json.Unmarshal(data, &cloned); err != nil {
		return nil, err
	}
	if cloned == nil {
		cloned = []setupPKIBootstrapCRLAuditJournalRecord{}
	}
	return cloned, nil
}

func setupPKIBootstrapCRLAuditStateRank(state string) int {
	switch state {
	case "authorizing":
		return 0
	case "started":
		return 1
	case "result_pending":
		return 2
	case "result_unknown":
		return 3
	case "reconciliation_pending":
		return 4
	case "completed":
		return 5
	default:
		return -1
	}
}

func (s *setupPKIBootstrapCRLAuditJournalStore) upsert(record setupPKIBootstrapCRLAuditJournalRecord) error {
	if s == nil {
		return errors.New("durable initial-CRL audit journal is unavailable")
	}
	if err := validateSetupPKIBootstrapCRLAuditJournalRecord(record); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := cloneSetupPKIBootstrapCRLAuditJournalRecords(s.records)
	if err != nil {
		return err
	}
	found := false
	for i := range candidate {
		if candidate[i].OperationID != record.OperationID {
			continue
		}
		prior := candidate[i]
		if prior.DeploymentID != record.DeploymentID || prior.MasterNodeID != record.MasterNodeID ||
			prior.Target != record.Target || !prior.CreatedAt.Equal(record.CreatedAt) {
			return errors.New("initial-CRL audit operation binding and creation time are immutable")
		}
		if record.UpdatedAt.Before(prior.UpdatedAt) {
			return errors.New("initial-CRL audit journal update timestamp cannot move backwards")
		}
		if prior.StartedEvent != record.StartedEvent {
			// The only permitted start-event mutation is Master-time anchoring
			// before the start receipt is accepted. Once state advances to
			// started, all event fields are immutable for the life of the audit.
			anchored := prior.StartedEvent
			anchored.OccurredAt = record.StartedEvent.OccurredAt
			if prior.State != "authorizing" || prior.ResultEvent != nil || anchored != record.StartedEvent {
				return errors.New("initial-CRL started event is immutable after its authorization boundary")
			}
		}
		switch {
		case prior.ResultEvent == nil && record.ResultEvent != nil:
			ordinaryResult := prior.State == "started" && record.State == "result_pending" &&
				record.ResultEvent.Phase == "result"
			directLostResultReconciliation := prior.State == "started" &&
				record.State == "reconciliation_pending" &&
				record.ResultEvent.Phase == "reconciled" &&
				record.ResultEvent.Outcome == "success" &&
				validPositiveDecimal(record.ResultEvent.ResultCRLNumber)
			if !ordinaryResult && !directLostResultReconciliation {
				return errors.New("initial-CRL result event must follow the accepted start receipt and use a valid result or lost-result reconciliation")
			}
		case prior.ResultEvent != nil && record.ResultEvent == nil:
			return errors.New("durable initial-CRL result event cannot be removed")
		case prior.ResultEvent != nil && record.ResultEvent != nil && *prior.ResultEvent != *record.ResultEvent:
			previous := *prior.ResultEvent
			next := *record.ResultEvent
			previous.OperationID = next.OperationID
			previous.Phase = next.Phase
			previous.EventID = next.EventID
			previous.OccurredAt = next.OccurredAt
			previous.Outcome = next.Outcome
			previous.ResultCRLNumber = next.ResultCRLNumber
			allowedReconciliation := prior.ResultEvent.Phase == "result" &&
				prior.ResultEvent.Outcome == "unknown" && next.Phase == "reconciled" &&
				next.Outcome == "success" && validPositiveDecimal(next.ResultCRLNumber) &&
				record.State == "reconciliation_pending" && previous == next
			if !allowedReconciliation {
				return errors.New("initial-CRL result event is immutable except unknown-result reconciliation")
			}
		}
		if setupPKIBootstrapCRLAuditStateRank(record.State) < setupPKIBootstrapCRLAuditStateRank(prior.State) {
			return errors.New("initial-CRL audit journal state cannot move backwards")
		}
		candidate[i] = record
		found = true
		break
	}
	if !found {
		if len(candidate) >= setupPKIBootstrapCRLAuditJournalMaxRecords {
			removeAt := -1
			for i := range candidate {
				if candidate[i].State == "completed" && (removeAt < 0 || candidate[i].UpdatedAt.Before(candidate[removeAt].UpdatedAt)) {
					removeAt = i
				}
			}
			if removeAt < 0 {
				return errors.New("initial-CRL audit journal is full; resolve a pending audit before creating another")
			}
			candidate = append(candidate[:removeAt], candidate[removeAt+1:]...)
		}
		candidate = append(candidate, record)
	}
	if err := s.persistLocked(candidate); err != nil {
		return err
	}
	s.records = candidate
	return nil
}

func (s *setupPKIBootstrapCRLAuditJournalStore) get(operationID string) (setupPKIBootstrapCRLAuditJournalRecord, bool) {
	if s == nil {
		return setupPKIBootstrapCRLAuditJournalRecord{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.OperationID != operationID {
			continue
		}
		cloned, err := cloneSetupPKIBootstrapCRLAuditJournalRecords([]setupPKIBootstrapCRLAuditJournalRecord{record})
		if err != nil || len(cloned) != 1 {
			return setupPKIBootstrapCRLAuditJournalRecord{}, false
		}
		return cloned[0], true
	}
	return setupPKIBootstrapCRLAuditJournalRecord{}, false
}

func (s *setupPKIBootstrapCRLAuditJournalStore) pendingForTarget(target targetState) (setupPKIBootstrapCRLAuditJournalRecord, bool, error) {
	if s == nil {
		return setupPKIBootstrapCRLAuditJournalRecord{}, false, errors.New("durable initial-CRL audit journal is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var selected *setupPKIBootstrapCRLAuditJournalRecord
	for i := range s.records {
		record := &s.records[i]
		if record.State == "completed" || record.Target.Host != target.Host ||
			record.Target.Port != target.Port || record.Target.Username != target.Username {
			continue
		}
		if record.Target.Fingerprint != target.Fingerprint {
			return setupPKIBootstrapCRLAuditJournalRecord{}, false, errors.New("a pending initial-CRL audit is bound to a different approved SSH host-key fingerprint; inspect the original target before proceeding")
		}
		if selected != nil {
			return setupPKIBootstrapCRLAuditJournalRecord{}, false, errors.New("multiple pending initial-CRL audit operations exist for this SSH target; inspect the journal before proceeding")
		}
		selected = record
	}
	if selected == nil {
		return setupPKIBootstrapCRLAuditJournalRecord{}, false, nil
	}
	cloned, err := cloneSetupPKIBootstrapCRLAuditJournalRecords([]setupPKIBootstrapCRLAuditJournalRecord{*selected})
	if err != nil {
		return setupPKIBootstrapCRLAuditJournalRecord{}, false, err
	}
	return cloned[0], true, nil
}

func (s *setupPKIBootstrapCRLAuditJournalStore) pendingForHost(host string) bool {
	if s == nil || host == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, record := range s.records {
		if record.Target.Host == host && record.State != "completed" {
			return true
		}
	}
	return false
}

func (s *setupPKIBootstrapCRLAuditJournalStore) persistLocked(records []setupPKIBootstrapCRLAuditJournalRecord) error {
	data, err := json.MarshalIndent(setupPKIBootstrapCRLAuditJournalDocument{
		Version: setupPKIBootstrapCRLAuditJournalVersion, Records: records,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode initial-CRL audit journal: %w", err)
	}
	if len(data) > setupPKIBootstrapCRLAuditJournalMaxBytes {
		return errors.New("initial-CRL audit journal exceeds its size limit")
	}
	if info, err := os.Lstat(s.path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("refuse to replace non-regular initial-CRL audit journal")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(s.dir, ".pki-initial-crl-audit-*.tmp")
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
	if err := publishSetupPKIBootstrapCRLAuditJournal(tempPath, s.path, s.dir); err != nil {
		return fmt.Errorf("publish initial-CRL audit journal atomically: %w", err)
	}
	return nil
}

func (s *setupPKIBootstrapCRLAuditJournalStore) list() []setupPKIBootstrapCRLAuditJournalRecord {
	if s == nil {
		return []setupPKIBootstrapCRLAuditJournalRecord{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := cloneSetupPKIBootstrapCRLAuditJournalRecords(s.records)
	if err != nil {
		return []setupPKIBootstrapCRLAuditJournalRecord{}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt.After(records[j].CreatedAt) })
	return records
}
