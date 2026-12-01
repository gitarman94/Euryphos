//go:build linux

package pki

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	pendingLeafDirectory       = "pending"
	pendingLeafKeyFile         = "private.key"
	pendingLeafCSRFile         = "request.csr"
	pendingLeafRecordFile      = "record.json"
	pendingLeafCertificateFile = "certificate-chain.pem"
	pendingLeafApprovalFile    = "approval.json"
	pendingLeafRecordVersion   = 1
	pendingLeafApprovalVersion = 1
)

// PendingLeafRecord describes the active identity this staged renewal was
// prepared against. It contains public identity/fingerprint metadata only.
type PendingLeafRecord struct {
	Version                       int       `json:"version"`
	OperationID                   string    `json:"operation_id"`
	Identity                      Identity  `json:"identity"`
	PreviousFingerprintSHA256      string    `json:"previous_fingerprint_sha256"`
	CreatedAt                     time.Time `json:"created_at"`
}


 
// PendingLeafApproval is the root-only, durable receipt for an operator
// approval of one exact staged candidate against one exact active certificate.
// It contains public metadata only and does not authorize activation by itself.
type PendingLeafApproval struct {
	Version                     int       `json:"version"`
	OperationID                 string    `json:"operation_id"`
	Identity                    Identity  `json:"identity"`
	PreviousFingerprintSHA256   string    `json:"previous_fingerprint_sha256"`
	CandidateFingerprintSHA256  string    `json:"candidate_fingerprint_sha256"`
	CandidateSerialNumber       string    `json:"candidate_serial_number"`
	CandidateNotAfter            time.Time `json:"candidate_not_after"`
	ApprovedAt                  time.Time `json:"approved_at"`
	ApprovalDigestSHA256        string    `json:"approval_digest_sha256"`
}

// PendingLeafMaterial is returned only to the root-only PKI helper. PrivateKeyPEM
// is never serialized by the Setup API and must be cleared by the caller.
type PendingLeafMaterial struct {
	Record       PendingLeafRecord
	PrivateKeyPEM []byte
	CSRPEM        []byte
}

// ValidPendingLeafOperationID accepts only 128-bit lowercase hexadecimal IDs.
func ValidPendingLeafOperationID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

// CreatePendingLeaf writes a new private, root-only renewal slot. Existing
// operation directories are never reused or overwritten.
func (s *ProtectedStore) CreatePendingLeaf(operationID string, identity Identity, previousFingerprint string, keyPEM, csrPEM []byte, now time.Time) error {
	if s == nil {
		return errors.New("PKI store is not configured")
	}
	if !ValidPendingLeafOperationID(operationID) {
		return errors.New("pending leaf operation ID must be 32 lowercase hexadecimal characters")
	}
	if err := identity.Validate(); err != nil {
		return err
	}
	fingerprint, err := hex.DecodeString(strings.ToLower(previousFingerprint))
	if err != nil || len(fingerprint) != 32 {
		return errors.New("previous certificate fingerprint must be a SHA-256 hex value")
	}
	if now.IsZero() {
		return errors.New("pending leaf creation time is required")
	}
	if len(keyPEM) == 0 || len(keyPEM) > MaxPEMBytes || len(csrPEM) == 0 || len(csrPEM) > MaxCSRBytes {
		return errors.New("pending leaf key or CSR is empty or exceeds the size limit")
	}
	if err := ValidateServiceCSR(csrPEM, keyPEM, identity); err != nil {
		return fmt.Errorf("pending leaf CSR does not match its target-held key and identity: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}

	pendingRoot := filepath.Join(s.rootPath, pendingLeafDirectory)
	if err := ensurePrivateDirectory(pendingRoot, s.rootUID, s.rootGID, true); err != nil {
		return fmt.Errorf("prepare root-only pending leaf directory: %w", err)
	}
	operationDirectory := filepath.Join(pendingRoot, operationID)
	if err := createPrivateDirectoryExclusive(operationDirectory, s.rootUID, s.rootGID); err != nil {
		return fmt.Errorf("create unique pending leaf operation directory: %w", err)
	}

	record := PendingLeafRecord{
		Version: pendingLeafRecordVersion,
		OperationID: operationID,
		Identity: identity,
		PreviousFingerprintSHA256: strings.ToUpper(hex.EncodeToString(fingerprint)),
		CreatedAt: now.UTC(),
	}
	recordJSON, err := json.Marshal(record)
	if err != nil {
		_ = removePendingLeafDirectory(operationDirectory)
		return fmt.Errorf("encode pending leaf record: %w", err)
	}
	files := []struct {
		name string
		data []byte
		max  int
	}{
		{pendingLeafKeyFile, keyPEM, MaxPEMBytes},
		{pendingLeafCSRFile, csrPEM, MaxCSRBytes},
		{pendingLeafRecordFile, recordJSON, MaxPEMBytes},
	}
	for _, item := range files {
		if len(item.data) == 0 || len(item.data) > item.max {
			_ = removePendingLeafDirectory(operationDirectory)
			return fmt.Errorf("pending leaf %s is empty or oversized", item.name)
		}
		if err := writeNewFile(filepath.Join(operationDirectory, item.name), item.data, s.rootUID, s.rootGID, 0600); err != nil {
			_ = removePendingLeafDirectory(operationDirectory)
			return fmt.Errorf("store pending leaf %s: %w", item.name, err)
		}
	}
	return nil
}

// ReadPendingLeaf validates the complete root-only pending identity before
// returning its key and CSR to the privileged helper.
func (s *ProtectedStore) ReadPendingLeaf(operationID string) (PendingLeafMaterial, error) {
	var material PendingLeafMaterial
	if s == nil {
		return material, errors.New("PKI store is not configured")
	}
	if !ValidPendingLeafOperationID(operationID) {
		return material, errors.New("pending leaf operation ID must be 32 lowercase hexadecimal characters")
	}
	if err := s.EnsureLayout(); err != nil {
		return material, err
	}
	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return material, err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return material, err
	}
	recordBytes, err := readProtectedFile(filepath.Join(operationDirectory, pendingLeafRecordFile), s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if err != nil {
		return material, fmt.Errorf("read pending leaf record: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(recordBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&material.Record); err != nil {
		return PendingLeafMaterial{}, fmt.Errorf("decode pending leaf record: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return PendingLeafMaterial{}, errors.New("pending leaf record contains trailing JSON data")
	}
	if material.Record.Version != pendingLeafRecordVersion ||
		material.Record.OperationID != operationID ||
		!ValidPendingLeafOperationID(material.Record.OperationID) ||
		material.Record.CreatedAt.IsZero() ||
		material.Record.Identity.Validate() != nil {
		return PendingLeafMaterial{}, errors.New("pending leaf record has an invalid version, identity, operation ID or creation time")
	}
	fingerprint, err := hex.DecodeString(material.Record.PreviousFingerprintSHA256)
	if err != nil || len(fingerprint) != 32 || material.Record.PreviousFingerprintSHA256 != strings.ToUpper(material.Record.PreviousFingerprintSHA256) {
		return PendingLeafMaterial{}, errors.New("pending leaf record has an invalid previous certificate fingerprint")
	}
	material.PrivateKeyPEM, err = readProtectedFile(filepath.Join(operationDirectory, pendingLeafKeyFile), s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if err != nil {
		return PendingLeafMaterial{}, fmt.Errorf("read pending leaf private key: %w", err)
	}
	material.CSRPEM, err = readProtectedFile(filepath.Join(operationDirectory, pendingLeafCSRFile), s.rootUID, s.rootGID, 0600, MaxCSRBytes)
	if err != nil {
		zeroBytes(material.PrivateKeyPEM)
		return PendingLeafMaterial{}, fmt.Errorf("read pending leaf CSR: %w", err)
	}
	if err := ValidateServiceCSR(material.CSRPEM, material.PrivateKeyPEM, material.Record.Identity); err != nil {
		zeroBytes(material.PrivateKeyPEM)
		return PendingLeafMaterial{}, fmt.Errorf("pending leaf key/CSR/identity validation failed: %w", err)
	}
	return material, nil
}

// StorePendingLeafCertificate stores only the validated public candidate chain.
// The helper performs cryptographic validation before calling this method.
func (s *ProtectedStore) StorePendingLeafCertificate(operationID string, chainPEM []byte) error {
	material, err := s.ReadPendingLeaf(operationID)
	if err != nil {
		return err
	}
	zeroBytes(material.PrivateKeyPEM)
	if len(chainPEM) == 0 || len(chainPEM) > MaxPEMBytes {
		return errors.New("pending leaf certificate chain is empty or exceeds the size limit")
	}
	if _, err := parseCertificates(chainPEM, maxCertificateChain, "pending leaf certificate chain"); err != nil {
		return err
	}
	path := filepath.Join(s.rootPath, pendingLeafDirectory, operationID, pendingLeafCertificateFile)
	existing, readErr := readProtectedFile(path, s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if readErr == nil {
		if bytes.Equal(existing, chainPEM) {
			return nil
		}
		return errors.New("a different candidate certificate is already staged for this operation")
	}
	if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, unix.ENOENT) {
		return fmt.Errorf("inspect existing pending leaf certificate: %w", readErr)
	}
	return writeNewFile(path, chainPEM, s.rootUID, s.rootGID, 0600)
}

// ReadPendingLeafCertificate returns a public candidate chain from a validated
// root-only operation slot.
func (s *ProtectedStore) ReadPendingLeafCertificate(operationID string) ([]byte, error) {
	if s == nil || !ValidPendingLeafOperationID(operationID) {
		return nil, errors.New("valid pending leaf operation ID and PKI store are required")
	}
	material, err := s.ReadPendingLeaf(operationID)
	if err != nil {
		return nil, err
	}
	zeroBytes(material.PrivateKeyPEM)
	path := filepath.Join(s.rootPath, pendingLeafDirectory, operationID, pendingLeafCertificateFile)
	return readProtectedFile(path, s.rootUID, s.rootGID, 0600, MaxPEMBytes)
}


 
// StorePendingLeafApproval persists a write-once receipt bound to the
// protected pending record. The root-only helper must validate the candidate
// certificate and active identity before calling this method.
func (s *ProtectedStore) StorePendingLeafApproval(operationID string, approval PendingLeafApproval) error {
	material, err := s.ReadPendingLeaf(operationID)
	if err != nil {
		return err
	}
	zeroBytes(material.PrivateKeyPEM)
	if approval.Version != pendingLeafApprovalVersion ||
		approval.OperationID != operationID ||
		approval.OperationID != material.Record.OperationID ||
		!sameIdentity(approval.Identity, material.Record.Identity) ||
		approval.PreviousFingerprintSHA256 != material.Record.PreviousFingerprintSHA256 ||
		!validSHA256Fingerprint(approval.CandidateFingerprintSHA256) ||
		approval.CandidateSerialNumber == "" || len(approval.CandidateSerialNumber) > 128 ||
		approval.CandidateNotAfter.IsZero() || approval.ApprovedAt.IsZero() ||
		!validSHA256Fingerprint(approval.ApprovalDigestSHA256) {
		return errors.New("pending leaf approval receipt does not match the protected operation record")
	}
	candidatePath := filepath.Join(s.rootPath, pendingLeafDirectory, operationID, pendingLeafCertificateFile)
	if _, err := readProtectedFile(candidatePath, s.rootUID, s.rootGID, 0600, MaxPEMBytes); err != nil {
		return fmt.Errorf("pending leaf candidate certificate is unavailable: %w", err)
	}
	encoded, err := json.Marshal(approval)
	if err != nil {
		return fmt.Errorf("encode pending leaf approval: %w", err)
	}
	path := filepath.Join(s.rootPath, pendingLeafDirectory, operationID, pendingLeafApprovalFile)
	existing, readErr := readProtectedFile(path, s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if readErr == nil {
		if bytes.Equal(existing, encoded) {
			return nil
		}
		return errors.New("a different approval receipt already exists for this pending operation")
	}
	if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, unix.ENOENT) {
		return fmt.Errorf("inspect existing pending leaf approval: %w", readErr)
	}
	return writeNewFile(path, encoded, s.rootUID, s.rootGID, 0600)
}

// ReadPendingLeafApproval returns only the public approval receipt and verifies
// that it remains bound to the protected pending identity.
func (s *ProtectedStore) ReadPendingLeafApproval(operationID string) (PendingLeafApproval, error) {
	var approval PendingLeafApproval
	material, err := s.ReadPendingLeaf(operationID)
	if err != nil {
		return approval, err
	}
	zeroBytes(material.PrivateKeyPEM)
	path := filepath.Join(s.rootPath, pendingLeafDirectory, operationID, pendingLeafApprovalFile)
	encoded, err := readProtectedFile(path, s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if err != nil {
		return approval, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&approval); err != nil {
		return PendingLeafApproval{}, fmt.Errorf("decode pending leaf approval: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return PendingLeafApproval{}, errors.New("pending leaf approval contains trailing JSON data")
	}
	if approval.Version != pendingLeafApprovalVersion ||
		approval.OperationID != operationID ||
		!sameIdentity(approval.Identity, material.Record.Identity) ||
		approval.PreviousFingerprintSHA256 != material.Record.PreviousFingerprintSHA256 ||
		!validSHA256Fingerprint(approval.CandidateFingerprintSHA256) ||
		approval.CandidateSerialNumber == "" || len(approval.CandidateSerialNumber) > 128 ||
		approval.CandidateNotAfter.IsZero() || approval.ApprovedAt.IsZero() ||
		!validSHA256Fingerprint(approval.ApprovalDigestSHA256) {
		return PendingLeafApproval{}, errors.New("pending leaf approval receipt is malformed or no longer matches its operation")
	}
	return approval, nil
}

func sameIdentity(left, right Identity) bool {
	if left.Purpose != right.Purpose || left.Service != right.Service ||
		left.DeploymentID != right.DeploymentID || left.NodeID != right.NodeID ||
		len(left.DNSNames) != len(right.DNSNames) || len(left.IPAddresses) != len(right.IPAddresses) {
		return false
	}
	for i := range left.DNSNames {
		if left.DNSNames[i] != right.DNSNames[i] {
			return false
		}
	}
	for i := range left.IPAddresses {
		if left.IPAddresses[i] != right.IPAddresses[i] {
			return false
		}
	}
	return true
}

func validSHA256Fingerprint(value string) bool {
	if len(value) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && value == strings.ToUpper(value)
}

func createPrivateDirectoryExclusive(path string, uid, gid uint32) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	if err := unix.Mkdirat(parentFD, leaf, 0700); err != nil {
		return fmt.Errorf("create unique pending operation directory: %w", err)
	}
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		_ = unix.Unlinkat(parentFD, leaf, unix.AT_REMOVEDIR)
		return fmt.Errorf("open newly created pending operation directory: %w", err)
	}
	fail := func(cause error) error {
		_ = unix.Close(fd)
		_ = unix.Unlinkat(parentFD, leaf, unix.AT_REMOVEDIR)
		return cause
	}
	if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
		return fail(fmt.Errorf("set pending operation directory owner: %w", err))
	}
	if err := unix.Fchmod(fd, 0700); err != nil {
		return fail(fmt.Errorf("set pending operation directory permissions: %w", err))
	}
	if err := unix.Fsync(fd); err != nil {
		return fail(fmt.Errorf("sync pending operation directory: %w", err))
	}
	if err := unix.Fsync(parentFD); err != nil {
		return fail(fmt.Errorf("sync pending directory parent: %w", err))
	}
	return unix.Close(fd)
}

func ensurePrivateDirectory(path string, uid, gid uint32, create bool) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err == unix.ENOENT && create {
		if mkdirErr := unix.Mkdirat(parentFD, leaf, 0700); mkdirErr != nil {
			return mkdirErr
		}
		fd, err = unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err == nil {
			if chownErr := unix.Fchown(fd, int(uid), int(gid)); chownErr != nil {
				_ = unix.Close(fd)
				return chownErr
			}
			if chmodErr := unix.Fchmod(fd, 0700); chmodErr != nil {
				_ = unix.Close(fd)
				return chmodErr
			}
			if syncErr := unix.Fsync(parentFD); syncErr != nil {
				_ = unix.Close(fd)
				return syncErr
			}
		}
	}
	if err != nil {
		return fmt.Errorf("open protected pending directory without following symlinks: %w", err)
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uid || stat.Gid != gid || stat.Mode&07777 != 0700 {
		return errors.New("pending leaf directory has an unexpected type, owner or permission mode")
	}
	return nil
}

// removePendingLeafDirectory is used only while unwinding a just-created slot.
func removePendingLeafDirectory(path string) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), path)
	if dir == nil {
		_ = unix.Close(fd)
		return errors.New("open pending operation directory for cleanup")
	}
	names, err := dir.Readdirnames(-1)
	if err != nil {
		_ = dir.Close()
		return err
	}
	for _, name := range names {
		if name == "." || name == ".." || strings.Contains(name, "/") {
			continue
		}
		if err := unix.Unlinkat(fd, name, 0); err != nil {
			_ = dir.Close()
			return err
		}
	}
	if err := dir.Close(); err != nil {
		return err
	}
	if err := unix.Unlinkat(parentFD, leaf, unix.AT_REMOVEDIR); err != nil {
		return err
	}
	return unix.Fsync(parentFD)
}
