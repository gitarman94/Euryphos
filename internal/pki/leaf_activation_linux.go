//go:build linux

package pki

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
	"time"

	"golang.org/x/sys/unix"
)

const (
	pendingLeafActivationFile      = "activation.json"
	pendingLeafActivationDirectory = "candidate-active"
	pendingLeafActivationVersion   = 1
)

var activationDirectoryFiles = []string{"tls.crt", "tls.csr", "tls.key"}

// PrepareMasterLeafActivation validates both the live identity and the
// approved candidate, then builds a complete service-readable directory under
// the root-only pending operation. It never changes the active directory.
func (s *ProtectedStore) PrepareMasterLeafActivation(operationID string, now time.Time) (CertificateMetadata, CertificateMetadata, error) {
	var previous, candidate CertificateMetadata
	if s == nil || !ValidPendingLeafOperationID(operationID) || now.IsZero() {
		return previous, candidate, errors.New("PKI store, valid operation ID and preparation time are required")
	}
	material, err := s.ReadPendingLeaf(operationID)
	if err != nil {
		return previous, candidate, fmt.Errorf("read protected renewal material: %w", err)
	}
	defer zeroBytes(material.PrivateKeyPEM)
	if material.Record.Identity.Purpose != PurposeBrowserHTTPS || material.Record.Identity.Service != "master" {
		return previous, candidate, errors.New("atomic activation currently supports only the Master browser HTTPS identity")
	}
	activeKey, err := s.ReadMasterKey()
	if err != nil {
		return previous, candidate, fmt.Errorf("read current Master key: %w", err)
	}
	defer zeroBytes(activeKey)
	activeChain, err := s.ReadMasterCertificate()
	if err != nil {
		return previous, candidate, fmt.Errorf("read current Master certificate: %w", err)
	}
	if err := verifyDirectoryContents(filepath.Join(s.rootPath, servicesDirectory, masterDirectory)); err != nil {
		return previous, candidate, fmt.Errorf("current Master identity directory is not an exact activation set: %w", err)
	}
	trust, err := s.ReadTrustedRoots()
	if err != nil {
		return previous, candidate, fmt.Errorf("read explicit certificate trust roots: %w", err)
	}
	previous, err = ValidateIdentityCertificate(activeChain, activeKey, trust, material.Record.Identity, now)
	if err != nil {
		return previous, candidate, fmt.Errorf("validate active Master identity before activation: %w", err)
	}
	if previous.FingerprintSHA256 != material.Record.PreviousFingerprintSHA256 {
		return previous, candidate, errors.New("active Master certificate changed after renewal preparation")
	}
	candidateChain, err := s.ReadPendingLeafCertificate(operationID)
	if err != nil {
		return previous, candidate, fmt.Errorf("read staged candidate certificate: %w", err)
	}
	candidate, err = ValidateIdentityCertificate(candidateChain, material.PrivateKeyPEM, trust, material.Record.Identity, now)
	if err != nil {
		return previous, candidate, fmt.Errorf("validate staged candidate certificate: %w", err)
	}
	if candidate.FingerprintSHA256 == previous.FingerprintSHA256 || !candidate.NotAfter.After(previous.NotAfter) {
		return previous, candidate, errors.New("candidate must differ from and outlive the active certificate")
	}
	approval, err := s.ReadPendingLeafApproval(operationID)
	if err != nil {
		return previous, candidate, fmt.Errorf("read target-side certificate approval: %w", err)
	}
	if approval.PreviousFingerprintSHA256 != previous.FingerprintSHA256 ||
		approval.CandidateFingerprintSHA256 != candidate.FingerprintSHA256 ||
		approval.CandidateSerialNumber != candidate.SerialNumber ||
		!approval.CandidateNotAfter.Equal(candidate.NotAfter) ||
		!sameIdentity(approval.Identity, material.Record.Identity) {
		return previous, candidate, errors.New("approval receipt does not match the active identity and staged candidate")
	}

	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return previous, candidate, err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return previous, candidate, err
	}
	destination := filepath.Join(operationDirectory, pendingLeafActivationDirectory)
	if err := verifyActivationDirectory(destination, s.rootUID, s.serviceGID); err == nil {
		if err := verifyDirectoryContents(destination); err != nil {
			return previous, candidate, err
		}
		for _, item := range []struct {
			name string
			want []byte
		}{
			{"tls.key", material.PrivateKeyPEM},
			{"tls.crt", candidateChain},
			{"tls.csr", material.CSRPEM},
		} {
			got, readErr := readProtectedFile(filepath.Join(destination, item.name), s.rootUID, s.serviceGID, 0640, MaxPEMBytes)
			if readErr != nil || !bytes.Equal(got, item.want) {
				return previous, candidate, fmt.Errorf("prepared activation directory has a missing or different %s", item.name)
			}
		}
		return previous, candidate, nil
	} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, unix.ENOENT) {
		return previous, candidate, fmt.Errorf("inspect prepared activation directory: %w", err)
	}

	temporaryName, err := randomTemporaryName()
	if err != nil {
		return previous, candidate, err
	}
	temporaryDirectory := filepath.Join(operationDirectory, temporaryName)
	if err := createActivationDirectory(temporaryDirectory, s.rootUID, s.serviceGID); err != nil {
		return previous, candidate, fmt.Errorf("create temporary Master activation directory: %w", err)
	}
	published := false
	defer func() {
		if !published {
			_ = removePendingLeafDirectory(temporaryDirectory)
		}
	}()
	for _, item := range []struct {
		name string
		data []byte
	}{
		{"tls.key", material.PrivateKeyPEM},
		{"tls.crt", candidateChain},
		{"tls.csr", material.CSRPEM},
	} {
		if err := writeNewFile(filepath.Join(temporaryDirectory, item.name), item.data, s.rootUID, s.serviceGID, 0640); err != nil {
			return previous, candidate, fmt.Errorf("write prepared Master %s: %w", item.name, err)
		}
	}
	if err := syncActivationDirectory(temporaryDirectory); err != nil {
		return previous, candidate, err
	}
	parentFD, leaf, err := openParentDirectory(destination)
	if err != nil {
		return previous, candidate, err
	}
	defer unix.Close(parentFD)
	if err := unix.Renameat2(parentFD, temporaryName, parentFD, leaf, unix.RENAME_NOREPLACE); err != nil {
		return previous, candidate, fmt.Errorf("publish prepared Master activation directory without replacement: %w", err)
	}
	published = true
	if err := unix.Fsync(parentFD); err != nil {
		return previous, candidate, fmt.Errorf("sync pending activation parent directory: %w", err)
	}
	if err := verifyDirectoryContents(destination); err != nil {
		return previous, candidate, err
	}
	return previous, candidate, nil
}

// MasterLeafFingerprint returns metadata for the currently installed Master
// browser identity after validating its private key and explicit trust chain.
func (s *ProtectedStore) MasterLeafFingerprint(identity Identity, now time.Time) (CertificateMetadata, error) {
	if s == nil || identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" || now.IsZero() {
		return CertificateMetadata{}, errors.New("Master browser identity and validation time are required")
	}
	key, err := s.ReadMasterKey()
	if err != nil {
		return CertificateMetadata{}, err
	}
	defer zeroBytes(key)
	chain, err := s.ReadMasterCertificate()
	if err != nil {
		return CertificateMetadata{}, err
	}
	trust, err := s.ReadTrustedRoots()
	if err != nil {
		return CertificateMetadata{}, err
	}
	return ValidateIdentityCertificate(chain, key, trust, identity, now)
}

// PendingMasterActivationDirectoryFingerprint reads either the prepared
// candidate directory or the retained previous directory. The caller compares
// the returned fingerprint with the transaction's immutable values.
func (s *ProtectedStore) PendingMasterActivationDirectoryFingerprint(operationID string, identity Identity, now time.Time) (CertificateMetadata, error) {
	if s == nil || !ValidPendingLeafOperationID(operationID) ||
		identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" || now.IsZero() {
		return CertificateMetadata{}, errors.New("valid Master browser activation operation and time are required")
	}
	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return CertificateMetadata{}, err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return CertificateMetadata{}, err
	}
	directory := filepath.Join(operationDirectory, pendingLeafActivationDirectory)
	if err := verifyActivationDirectory(directory, s.rootUID, s.serviceGID); err != nil {
		return CertificateMetadata{}, err
	}
	if err := verifyDirectoryContents(directory); err != nil {
		return CertificateMetadata{}, err
	}
	key, err := readProtectedFile(filepath.Join(directory, "tls.key"), s.rootUID, s.serviceGID, 0640, MaxPEMBytes)
	if err != nil {
		return CertificateMetadata{}, err
	}
	defer zeroBytes(key)
	chain, err := readProtectedFile(filepath.Join(directory, "tls.crt"), s.rootUID, s.serviceGID, 0640, MaxPEMBytes)
	if err != nil {
		return CertificateMetadata{}, err
	}
	trust, err := s.ReadTrustedRoots()
	if err != nil {
		return CertificateMetadata{}, err
	}
	return ValidateIdentityCertificate(chain, key, trust, identity, now)
}

// ExchangeMasterLeafActivationDirectories atomically exchanges the active
// Master directory with the prepared/retained directory. Both directories are
// on the same protected filesystem; one renameat2 exchange switches key and
// certificate together.
func (s *ProtectedStore) ExchangeMasterLeafActivationDirectories(operationID string) error {
	if s == nil || !ValidPendingLeafOperationID(operationID) {
		return errors.New("PKI store and valid activation operation ID are required")
	}
	if err := s.verifyServiceLayout(); err != nil {
		return err
	}
	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return err
	}
	pendingDirectory := filepath.Join(operationDirectory, pendingLeafActivationDirectory)
	if err := verifyActivationDirectory(pendingDirectory, s.rootUID, s.serviceGID); err != nil {
		return err
	}
	if err := verifyDirectoryContents(pendingDirectory); err != nil {
		return err
	}
	servicesFD, masterLeaf, err := openParentDirectory(filepath.Join(s.rootPath, servicesDirectory, masterDirectory))
	if err != nil {
		return err
	}
	defer unix.Close(servicesFD)
	operationFD, activationLeaf, err := openParentDirectory(filepath.Join(operationDirectory, pendingLeafActivationDirectory))
	if err != nil {
		return err
	}
	defer unix.Close(operationFD)
	if masterLeaf != masterDirectory || activationLeaf != pendingLeafActivationDirectory {
		return errors.New("unexpected fixed activation directory names")
	}
	if err := unix.Renameat2(servicesFD, masterDirectory, operationFD, pendingLeafActivationDirectory, unix.RENAME_EXCHANGE); err != nil {
		return fmt.Errorf("atomically exchange Master certificate directory: %w", err)
	}
	if err := unix.Fsync(servicesFD); err != nil {
		return fmt.Errorf("sync active service directory after certificate exchange: %w", err)
	}
	if err := unix.Fsync(operationFD); err != nil {
		return fmt.Errorf("sync pending operation directory after certificate exchange: %w", err)
	}
	return nil
}

// ReadPendingLeafActivation returns the strict root-only activation journal.
func (s *ProtectedStore) ReadPendingLeafActivation(operationID string) (PendingLeafActivation, error) {
	var activation PendingLeafActivation
	if s == nil || !ValidPendingLeafOperationID(operationID) {
		return activation, errors.New("valid activation operation ID and PKI store are required")
	}
	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return activation, err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return activation, err
	}
	encoded, err := readProtectedFile(filepath.Join(operationDirectory, pendingLeafActivationFile), s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if err != nil {
		return activation, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&activation); err != nil {
		return PendingLeafActivation{}, fmt.Errorf("decode pending leaf activation journal: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return PendingLeafActivation{}, errors.New("pending leaf activation journal contains trailing data")
	}
	if err := validatePendingLeafActivation(operationID, activation); err != nil {
		return PendingLeafActivation{}, err
	}
	return activation, nil
}

// StorePendingLeafActivation atomically updates the root-only activation
// journal while enforcing immutable identity/fingerprint bindings and a
// one-way transaction state machine.
func (s *ProtectedStore) StorePendingLeafActivation(operationID string, activation PendingLeafActivation) error {
	if s == nil {
		return errors.New("PKI store is not configured")
	}
	if err := validatePendingLeafActivation(operationID, activation); err != nil {
		return err
	}
	operationDirectory := filepath.Join(s.rootPath, pendingLeafDirectory, operationID)
	if err := ensurePrivateDirectory(filepath.Join(s.rootPath, pendingLeafDirectory), s.rootUID, s.rootGID, false); err != nil {
		return err
	}
	if err := ensurePrivateDirectory(operationDirectory, s.rootUID, s.rootGID, false); err != nil {
		return err
	}
	encoded, err := json.Marshal(activation)
	if err != nil {
		return err
	}
	path := filepath.Join(operationDirectory, pendingLeafActivationFile)
	existingBytes, readErr := readProtectedFile(path, s.rootUID, s.rootGID, 0600, MaxPEMBytes)
	if readErr == nil {
		current, err := s.ReadPendingLeafActivation(operationID)
		if err != nil {
			return err
		}
		if !samePendingLeafActivationBinding(current, activation) {
			return errors.New("activation journal identity, fingerprints or approval digest cannot be changed")
		}
		if current.State == activation.State && current.Detail == activation.Detail && current.UpdatedAt.Equal(activation.UpdatedAt) {
			return nil
		}
		if !allowedPendingLeafActivationTransition(current.State, activation.State) {
			return fmt.Errorf("invalid certificate activation state transition %q -> %q", current.State, activation.State)
		}
		if !activation.UpdatedAt.After(current.UpdatedAt) {
			return errors.New("activation journal update time must increase")
		}
		if bytes.Equal(existingBytes, encoded) {
			return nil
		}
		return replaceProtectedFile(path, encoded, s.rootUID, s.rootGID, 0600)
	}
	if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, unix.ENOENT) {
		return fmt.Errorf("inspect existing activation journal: %w", readErr)
	}
	if activation.State != "prepared" {
		return errors.New("a new activation journal must begin in the prepared state")
	}
	return writeNewFile(path, encoded, s.rootUID, s.rootGID, 0600)
}

// PendingLeafActivationIDs returns the identifiers of staged leaf certificate activations.
func (s *ProtectedStore) PendingLeafActivationIDs() ([]string, error) {
	if s == nil {
		return nil, errors.New("PKI store is not configured")
	}
	pendingRoot := filepath.Join(s.rootPath, pendingLeafDirectory)
	fd, err := unix.Open(pendingRoot, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err == unix.ENOENT {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open protected pending directory: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != s.rootUID || stat.Gid != s.rootGID || stat.Mode&07777 != 0700 {
		_ = unix.Close(fd)
		return nil, errors.New("pending directory has an unexpected type, owner or permissions")
	}
	directory := os.NewFile(uintptr(fd), pendingRoot)
	if directory == nil {
		_ = unix.Close(fd)
		return nil, errors.New("open protected pending directory for enumeration")
	}
	names, err := directory.Readdirnames(-1)
	closeErr := directory.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	ids := make([]string, 0, len(names))
	for _, name := range names {
		if !ValidPendingLeafOperationID(name) {
			continue
		}
		_, readErr := s.ReadPendingLeafActivation(name)
		if readErr == nil {
			ids = append(ids, name)
			continue
		}
		if errors.Is(readErr, os.ErrNotExist) || errors.Is(readErr, unix.ENOENT) {
			continue
		}
		return nil, fmt.Errorf("inspect pending activation %s: %w", name, readErr)
	}
	sort.Strings(ids)
	return ids, nil
}

// validatePendingLeafActivation validates the metadata and files for a staged leaf activation.
func validatePendingLeafActivation(operationID string, activation PendingLeafActivation) error {
	if activation.Version != pendingLeafActivationVersion || activation.OperationID != operationID ||
		!ValidPendingLeafOperationID(activation.OperationID) ||
		activation.Identity.Purpose != PurposeBrowserHTTPS || activation.Identity.Service != "master" ||
		activation.Identity.Validate() != nil ||
		!validSHA256Fingerprint(activation.PreviousFingerprintSHA256) ||
		!validSHA256Fingerprint(activation.CandidateFingerprintSHA256) ||
		activation.PreviousFingerprintSHA256 == activation.CandidateFingerprintSHA256 ||
		!validSHA256Fingerprint(activation.ApprovalDigestSHA256) ||
		activation.CreatedAt.IsZero() || activation.UpdatedAt.IsZero() ||
		activation.UpdatedAt.Before(activation.CreatedAt) || len(activation.Detail) > 1024 {
		return errors.New("pending leaf activation journal has invalid identity, fingerprints, digest or timestamps")
	}
	switch activation.State {
	case "prepared", "switched", "restart_authorized", "start_attempted",
		"active", "rollback_restart_authorized", "rolled_back", "rollback_failed":
		return nil
	default:
		return errors.New("pending leaf activation journal has an unsupported state")
	}
}

// samePendingLeafActivationBinding checks whether two activation records refer to the same identity and key.
func samePendingLeafActivationBinding(left, right PendingLeafActivation) bool {
	return left.Version == right.Version && left.OperationID == right.OperationID &&
		sameIdentity(left.Identity, right.Identity) &&
		left.PreviousFingerprintSHA256 == right.PreviousFingerprintSHA256 &&
		left.CandidateFingerprintSHA256 == right.CandidateFingerprintSHA256 &&
		left.ApprovalDigestSHA256 == right.ApprovalDigestSHA256 &&
		left.CreatedAt.Equal(right.CreatedAt)
}

// allowedPendingLeafActivationTransition checks whether a certificate activation state transition is permitted.
func allowedPendingLeafActivationTransition(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case "prepared":
		return to == "switched" || to == "rolled_back"
	case "switched":
		return to == "restart_authorized" || to == "rollback_restart_authorized" || to == "rolled_back"
	case "restart_authorized":
		return to == "start_attempted" || to == "rollback_restart_authorized" || to == "rollback_failed"
	case "start_attempted":
		return to == "active" || to == "rollback_restart_authorized" || to == "rolled_back" || to == "rollback_failed"
	case "rollback_restart_authorized":
		return to == "rolled_back" || to == "rollback_failed"
	case "rolled_back":
		return to == "rollback_failed"
	default:
		return false
	}
}

// createActivationDirectory creates a private directory for a staged certificate activation.
func createActivationDirectory(path string, uid, gid uint32) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	if err := unix.Mkdirat(parentFD, leaf, 0700); err != nil {
		return err
	}
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		_ = unix.Unlinkat(parentFD, leaf, unix.AT_REMOVEDIR)
		return err
	}
	fail := func(cause error) error {
		_ = unix.Close(fd)
		_ = unix.Unlinkat(parentFD, leaf, unix.AT_REMOVEDIR)
		return cause
	}
	if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
		return fail(err)
	}
	if err := unix.Fchmod(fd, 0750); err != nil {
		return fail(err)
	}
	if err := unix.Fsync(fd); err != nil {
		return fail(err)
	}
	if err := unix.Fsync(parentFD); err != nil {
		return fail(err)
	}
	return unix.Close(fd)
}

// verifyActivationDirectory validates the ownership and permissions of an activation directory.
func verifyActivationDirectory(path string, uid, gid uint32) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open activation directory without following symlinks: %w", err)
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uid || stat.Gid != gid || stat.Mode&07777 != 0750 {
		return errors.New("activation directory has an unexpected owner, type or mode")
	}
	return nil
}

// verifyDirectoryContents checks that an activation directory contains only expected files.
func verifyDirectoryContents(path string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	directory := os.NewFile(uintptr(fd), path)
	if directory == nil {
		_ = unix.Close(fd)
		return errors.New("open activation directory for listing")
	}
	names, err := directory.Readdirnames(-1)
	closeErr := directory.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	sort.Strings(names)
	expected := append([]string(nil), activationDirectoryFiles...)
	sort.Strings(expected)
	if len(names) != len(expected) {
		return errors.New("activation directory contains missing or unexpected entries")
	}
	for i := range names {
		if names[i] != expected[i] {
			return errors.New("activation directory contains missing or unexpected entries")
		}
	}
	return nil
}

// syncActivationDirectory flushes staged activation files and directory metadata to storage.
func syncActivationDirectory(path string) error {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	return unix.Fsync(fd)
}

// replaceProtectedFile atomically replaces a protected file after validating its destination.
func replaceProtectedFile(path string, data []byte, uid, gid, mode uint32) error {
	if len(data) == 0 || len(data) > MaxPEMBytes {
		return errors.New("activation journal content is empty or oversized")
	}
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	var existing unix.Stat_t
	if err := unix.Fstatat(parentFD, leaf, &existing, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if existing.Mode&unix.S_IFMT != unix.S_IFREG || existing.Uid != uid || existing.Gid != gid ||
		existing.Mode&07777 != mode || existing.Size < 1 || existing.Size > MaxPEMBytes {
		return errors.New("existing activation journal has unsafe type, ownership, mode or size")
	}
	temporaryName, err := randomTemporaryName()
	if err != nil {
		return err
	}
	fd, err := unix.Openat(parentFD, temporaryName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		_ = unix.Close(fd)
		if !committed {
			_ = unix.Unlinkat(parentFD, temporaryName, 0)
		}
	}()
	for len(data) > 0 {
		n, writeErr := unix.Write(fd, data)
		if writeErr != nil {
			return writeErr
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	if err := unix.Fsync(fd); err != nil {
		return err
	}
	if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
		return err
	}
	if err := unix.Fchmod(fd, mode); err != nil {
		return err
	}
	if err := unix.Close(fd); err != nil {
		return err
	}
	if err := unix.Renameat(parentFD, temporaryName, parentFD, leaf); err != nil {
		return err
	}
	committed = true
	if err := unix.Fsync(parentFD); err != nil {
		return err
	}
	return nil
}

// activationOperationIDs is intentionally strict: only fixed-length lowercase
// hexadecimal operation directories are considered during boot recovery.
func (s *ProtectedStore) activationOperationIDs() ([]string, error) {
	ids, err := s.PendingLeafActivationIDs()
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		activation, err := s.ReadPendingLeafActivation(id)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(activation.OperationID) != id {
			return nil, errors.New("pending activation operation ID changed during enumeration")
		}
	}
	return ids, nil
}
