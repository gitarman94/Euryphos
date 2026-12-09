package main

import (
	"bytes"
	"math/big"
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
	setupPKIRevocationJournalVersion = 1
	setupPKIRevocationJournalMaxBytes = 1 << 20
	setupPKIRevocationJournalMaxRecords = 40
)

type setupPKIRevocationRecord struct {
	OperationID string `json:"operation_id"`
	Target setupOperationTarget `json:"target"`
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	CertificateChainPEM string `json:"certificate_chain_pem,omitempty"`
	ReplacementFingerprint string `json:"replacement_fingerprint_sha256,omitempty"`
	FinalizedAt string `json:"finalized_at,omitempty"`
	RollbackDeadline string `json:"rollback_deadline,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	ExpectedCRLNumber string `json:"expected_crl_number"`
	ExpectedRevokedCount int `json:"expected_revoked_count,omitempty"`
	ReasonCode int `json:"reason_code"`
	ReviewDigestSHA256 string `json:"review_digest_sha256"`
	ApprovalPhraseSHA256 string `json:"approval_phrase_sha256"`
	ExpiresAt time.Time `json:"expires_at"`
	State string `json:"state"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	ResultCRLNumber string `json:"result_crl_number,omitempty"`
	CentralAuditPhase string `json:"central_audit_phase,omitempty"`
	CentralAuditResultAt *time.Time `json:"central_audit_result_at,omitempty"`
	Detail string `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type setupPKIRevocationJournalDocument struct {
	Version int `json:"version"`
	Records []setupPKIRevocationRecord `json:"records"`
}

type setupPKIRevocationJournalStore struct {
	mu sync.Mutex
	dir string
	path string
	records []setupPKIRevocationRecord
}

// openSetupPKIRevocationJournalStore opens the persistent Setup certificate revocation journal.
func openSetupPKIRevocationJournalStore() (*setupPKIRevocationJournalStore,error) {
	configDir,err:=os.UserConfigDir()
	if err!=nil { return nil,fmt.Errorf("locate workstation configuration directory for PKI revocation journal: %w",err) }
	return openSetupPKIRevocationJournalStoreAt(configDir)
}

// openSetupPKIRevocationJournalStoreAt opens the revocation journal at the specified database path.
func openSetupPKIRevocationJournalStoreAt(configDir string) (*setupPKIRevocationJournalStore,error) {
	if strings.TrimSpace(configDir)=="" { return nil,errors.New("workstation configuration directory is empty") }
	root:=filepath.Join(configDir,"Euryphos")
	dir:=filepath.Join(root,"Setup")
	for _,path:=range []string{root,dir} {
		if err:=os.MkdirAll(path,0700); err!=nil { return nil,fmt.Errorf("create private PKI revocation journal directory: %w",err) }
		info,err:=os.Lstat(path)
		if err!=nil || info.Mode()&os.ModeSymlink!=0 || !info.IsDir() { return nil,errors.New("PKI revocation journal path must be a real directory") }
		if err:=os.Chmod(path,0700); err!=nil { return nil,fmt.Errorf("protect PKI revocation journal directory: %w",err) }
	}
	store:=&setupPKIRevocationJournalStore{dir:dir,path:filepath.Join(dir,"pki-revocations.json"),records:[]setupPKIRevocationRecord{}}
	info,err:=os.Lstat(store.path)
	if err==nil {
		if info.Mode()&os.ModeSymlink!=0 || !info.Mode().IsRegular() || info.Size()>setupPKIRevocationJournalMaxBytes {
			return nil,errors.New("PKI revocation journal must be a bounded regular file, not a symlink or special file")
		}
		if err:=os.Chmod(store.path,0600); err!=nil { return nil,fmt.Errorf("protect PKI revocation journal file: %w",err) }
		data,err:=os.ReadFile(store.path); if err!=nil { return nil,fmt.Errorf("read PKI revocation journal: %w",err) }
		decoder:=json.NewDecoder(bytes.NewReader(data)); decoder.DisallowUnknownFields()
		var document setupPKIRevocationJournalDocument
		if err:=decoder.Decode(&document); err!=nil { return nil,fmt.Errorf("decode PKI revocation journal: %w",err) }
		if err:=decoder.Decode(new(any)); err!=io.EOF { return nil,errors.New("PKI revocation journal contains trailing data") }
		if document.Version!=setupPKIRevocationJournalVersion || len(document.Records)>setupPKIRevocationJournalMaxRecords {
			return nil,errors.New("PKI revocation journal version or record count is unsupported")
		}
		seen:=make(map[string]bool,len(document.Records))
		for _,record:=range document.Records {
			if err:=validateSetupPKIRevocationRecord(record); err!=nil { return nil,fmt.Errorf("invalid PKI revocation journal record: %w",err) }
			if seen[record.OperationID] { return nil,errors.New("PKI revocation journal contains duplicate operation IDs") }
			seen[record.OperationID]=true
		}
		store.records=document.Records
	} else if !errors.Is(err,os.ErrNotExist) { return nil,fmt.Errorf("inspect PKI revocation journal: %w",err) }
	interrupted:=false
	now:=time.Now().UTC()
	for i:=range store.records {
		record:=&store.records[i]
		if record.State=="running" {
			record.State="needs_inspection"
			record.Detail="Setup exited before the remote revocation result was confirmed. Inspect the target CRL and fixed certificate slot; this operation will not be replayed automatically."
			record.UpdatedAt=now
			interrupted=true
		}
	}
	if interrupted { if err:=store.persistLocked(store.records); err!=nil { return nil,fmt.Errorf("persist interrupted PKI revocation state: %w",err) } }
	return store,nil
}

// validateSetupPKIRevocationRecord validates a persisted certificate revocation record.
func validateSetupPKIRevocationRecord(record setupPKIRevocationRecord) error {
	if !setupPlanIDPattern.MatchString(record.OperationID) { return errors.New("invalid revocation operation ID") }
	if strings.TrimSpace(record.Target.Host)=="" || len(record.Target.Host)>253 ||
		record.Target.Port<1 || record.Target.Port>65535 || strings.TrimSpace(record.Target.Username)=="" ||
		len(record.Target.Username)>128 || strings.TrimSpace(record.Target.Fingerprint)=="" || len(record.Target.Fingerprint)>256 {
		return errors.New("invalid revocation target binding")
	}
	if !validSetupRevocationSlot(record.Slot) { return errors.New("unsupported revocation certificate slot") }
	if record.Slot == "endpoint-device" {
		if !validSetupUUID(record.DeviceID) || !validSetupUUID(record.RotationID) ||
			len(record.CertificateChainPEM) == 0 || len(record.CertificateChainPEM) > 64<<10 ||
			!validSetupFingerprint(record.ReplacementFingerprint) ||
			strings.EqualFold(record.FingerprintSHA256, record.ReplacementFingerprint) ||
			record.FinalizedAt == "" || record.RollbackDeadline == "" ||
			record.ExpectedRevokedCount < 0 || record.ExpectedRevokedCount > 1000000 {
			return errors.New("endpoint retirement record is missing its finalized public certificate evidence")
		}
		evidence := setupEndpointCertificateRetirementEvidence{
			Status: "eligible", DeviceID: record.DeviceID, RotationID: record.RotationID,
			PreviousCertificatePEM: record.CertificateChainPEM, PreviousSerialNumber: record.SerialNumber,
			PreviousFingerprint: record.FingerprintSHA256, ReplacementFingerprint: record.ReplacementFingerprint,
			FinalizedAt: record.FinalizedAt, RollbackDeadline: record.RollbackDeadline,
		}
		if err := validateEndpointCertificateRetirementEvidence(evidence, record.DeviceID, record.RotationID, time.Now().UTC()); err != nil {
			return fmt.Errorf("invalid endpoint retirement evidence: %w", err)
		}
	} else if record.DeviceID != "" || record.RotationID != "" || record.CertificateChainPEM != "" ||
		record.ReplacementFingerprint != "" || record.FinalizedAt != "" || record.RollbackDeadline != "" ||
		record.ExpectedRevokedCount != 0 {
		return errors.New("non-endpoint revocation record contains endpoint retirement metadata")
	}
	serial,ok:=new(big.Int).SetString(strings.TrimSpace(record.SerialNumber),16)
	if !ok || serial.Sign()<=0 || len(serial.Bytes())>20 { return errors.New("invalid revocation certificate serial") }
	if !validSetupFingerprint(record.FingerprintSHA256) || !validSetupFingerprint(record.ReviewDigestSHA256) ||
		!validSetupFingerprint(record.ApprovalPhraseSHA256) { return errors.New("invalid revocation fingerprint or review digest") }
	crlNumber,ok:=new(big.Int).SetString(record.ExpectedCRLNumber,10)
	if !ok || crlNumber.Sign()<=0 || len(crlNumber.Bytes())>20 { return errors.New("invalid expected CRL number") }
	if record.ReasonCode<0 || record.ReasonCode>10 || record.ReasonCode==7 || record.ReasonCode==8 { return errors.New("invalid revocation reason code") }
	if record.CreatedAt.IsZero() || record.UpdatedAt.IsZero() || record.ExpiresAt.IsZero() ||
		!record.ExpiresAt.After(record.CreatedAt) || record.ExpiresAt.Sub(record.CreatedAt)>30*time.Minute {
		return errors.New("invalid revocation review timestamps")
	}
	switch record.State {
	case "approval_pending","approved","running","completed","cancelled","needs_inspection":
	default: return errors.New("invalid revocation review state")
	}
	switch record.CentralAuditPhase {
	case "", "started", "result", "reconciled":
	default: return errors.New("invalid central PKI audit phase")
	}
	if record.CentralAuditResultAt != nil && (record.StartedAt == nil || record.CentralAuditPhase == "") {
		return errors.New("central PKI audit result timestamp requires a started audit operation")
	}
	if record.State=="approved" || record.State=="running" || record.State=="completed" || record.State=="needs_inspection" {
		if record.ApprovedAt==nil || record.ApprovedAt.Before(record.CreatedAt) { return errors.New("approved revocation state requires a valid approval timestamp") }
	}
	if record.State=="running" || record.State=="completed" || record.State=="needs_inspection" {
		if record.StartedAt==nil { return errors.New("executing revocation state requires a start timestamp") }
	}
	if record.State=="completed" {
		if record.CompletedAt==nil || !validPositiveDecimal(record.ResultCRLNumber) { return errors.New("completed revocation state requires verified result metadata") }
	} else if record.CompletedAt!=nil || record.ResultCRLNumber!="" {
		return errors.New("unfinished revocation state cannot contain completion metadata")
	}
	if len(record.Detail)>1024 { return errors.New("revocation journal detail exceeds its size limit") }
	return nil
}

// validSetupRevocationSlot validates the protected PKI slot used for revocation.
func validSetupRevocationSlot(slot string) bool {
	switch slot {
	case "master-browser","master-nats-client","nats-server","nats-cluster-client","endpoint-device":
		return true
	default:
		return false
	}
}

// validPositiveDecimal validates a positive decimal value used in revocation metadata.
func validPositiveDecimal(value string) bool {
	number,ok:=new(big.Int).SetString(value,10)
	return ok && number.Sign()>0 && len(number.Bytes())<=20
}

// cloneSetupPKIRevocationRecords returns independent copies of the revocation records.
func cloneSetupPKIRevocationRecords(records []setupPKIRevocationRecord) ([]setupPKIRevocationRecord,error) {
	data,err:=json.Marshal(records); if err!=nil { return nil,err }
	var clone []setupPKIRevocationRecord
	if err:=json.Unmarshal(data,&clone); err!=nil { return nil,err }
	if clone==nil { clone=[]setupPKIRevocationRecord{} }
	return clone,nil
}

// upsert creates or replaces a certificate revocation journal record.
func (s *setupPKIRevocationJournalStore) upsert(record setupPKIRevocationRecord) error {
	if s==nil { return errors.New("durable PKI revocation journal is unavailable") }
	if err:=validateSetupPKIRevocationRecord(record); err!=nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	candidate,err:=cloneSetupPKIRevocationRecords(s.records); if err!=nil { return err }
	found:=false
	for i:=range candidate { if candidate[i].OperationID==record.OperationID { candidate[i]=record; found=true; break } }
	if !found {
		if len(candidate)>=setupPKIRevocationJournalMaxRecords { return errors.New("PKI revocation journal is full; inspect or archive existing operations before creating another") }
		candidate=append(candidate,record)
	}
	if err:=s.persistLocked(candidate); err!=nil { return err }
	s.records=candidate
	return nil
}

// get returns one certificate revocation record by identifier.
func (s *setupPKIRevocationJournalStore) get(id string) (setupPKIRevocationRecord,bool) {
	if s==nil { return setupPKIRevocationRecord{},false }
	s.mu.Lock(); defer s.mu.Unlock()
	for _,record:=range s.records { if record.OperationID==id { return record,true } }
	return setupPKIRevocationRecord{},false
}

// list returns certificate revocation records matching the requested filters.
func (s *setupPKIRevocationJournalStore) list() []setupPKIRevocationRecord {
	if s==nil { return []setupPKIRevocationRecord{} }
	s.mu.Lock(); defer s.mu.Unlock()
	records,err:=cloneSetupPKIRevocationRecords(s.records); if err!=nil { return []setupPKIRevocationRecord{} }
	sort.Slice(records,func(i,j int)bool{return records[i].CreatedAt.After(records[j].CreatedAt)})
	return records
}

// update updates a certificate revocation record and persists its state.
func (s *setupPKIRevocationJournalStore) update(id string,mutate func(*setupPKIRevocationRecord)error) error {
	if s==nil { return errors.New("durable PKI revocation journal is unavailable") }
	s.mu.Lock(); defer s.mu.Unlock()
	candidate,err:=cloneSetupPKIRevocationRecords(s.records); if err!=nil { return err }
	index:=-1
	for i:=range candidate { if candidate[i].OperationID==id { index=i; break } }
	if index<0 { return errors.New("PKI revocation operation was not found in the workstation journal") }
	if err:=mutate(&candidate[index]); err!=nil { return err }
	candidate[index].UpdatedAt=time.Now().UTC()
	if err:=validateSetupPKIRevocationRecord(candidate[index]); err!=nil { return err }
	if err:=s.persistLocked(candidate); err!=nil { return err }
	s.records=candidate
	return nil
}

// persistLocked persists the revocation journal while its state lock is held.
func (s *setupPKIRevocationJournalStore) persistLocked(records []setupPKIRevocationRecord) error {
	data,err:=json.MarshalIndent(setupPKIRevocationJournalDocument{Version:setupPKIRevocationJournalVersion,Records:records},"","  ")
	if err!=nil { return fmt.Errorf("encode PKI revocation journal: %w",err) }
	if len(data)>setupPKIRevocationJournalMaxBytes { return errors.New("PKI revocation journal exceeds its size limit") }
	if info,err:=os.Lstat(s.path); err==nil {
		if info.Mode()&os.ModeSymlink!=0 || !info.Mode().IsRegular() { return errors.New("refuse to replace non-regular PKI revocation journal") }
	} else if !errors.Is(err,os.ErrNotExist) { return err }
	temp,err:=os.CreateTemp(s.dir,".pki-revocations-*.tmp"); if err!=nil { return err }
	tempPath:=temp.Name(); defer os.Remove(tempPath)
	if err:=temp.Chmod(0600); err!=nil { _=temp.Close(); return err }
	if _,err:=temp.Write(data); err!=nil { _=temp.Close(); return err }
	if err:=temp.Sync(); err!=nil { _=temp.Close(); return err }
	if err:=temp.Close(); err!=nil { return err }
	if err:=os.Rename(tempPath,s.path); err!=nil { return fmt.Errorf("publish PKI revocation journal atomically: %w",err) }
	dir,err:=os.Open(s.dir); if err!=nil { return err }; defer dir.Close()
	if err:=dir.Sync(); err!=nil { return fmt.Errorf("sync PKI revocation journal directory: %w",err) }
	return nil
}
