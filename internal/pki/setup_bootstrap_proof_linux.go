//go:build linux

package pki

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"golang.org/x/sys/unix"
)

const (
	SetupBootstrapProofDirectory = "/run/euryphos-setup-bootstrap"
	setupBootstrapProofLifetime = 2 * time.Minute
	maxSetupBootstrapProofBytes = 4096
)

var (
	setupBootstrapOperationPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
	setupBootstrapHostPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,252}$`)
	setupBootstrapFingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)
	setupBootstrapTokenPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// SetupBootstrapProof is returned only to the privileged Setup process over
// the verified SSH session. The corresponding runtime file stores only the
// token digest, never the bearer token.
type SetupBootstrapProof struct {
	Status string `json:"status"`
	OperationID string `json:"operation_id"`
	TargetHost string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	Token string `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type setupBootstrapProofRecord struct {
	Version int `json:"version"`
	OperationID string `json:"operation_id"`
	TargetHost string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	TokenSHA256 string `json:"token_sha256"`
	ExpiresAt time.Time `json:"expires_at"`
}

func setupBootstrapProofName(operationID string) string {
	digest := sha256.Sum256([]byte(operationID))
	return hex.EncodeToString(digest[:]) + ".json"
}

// CreateSetupBootstrapProofAt writes a short-lived, one-operation proof into
// a root-owned directory. An unexpired proof cannot be overwritten. A strictly
// validated expired proof for the same operation/target may be removed so a
// lost SSH command response cannot permanently block a later retry. The owner
// and service group parameters let tests exercise the same filesystem contract.
func CreateSetupBootstrapProofAt(directory string, ownerUID, serviceGID uint32, operationID, targetHost, hostKeyFingerprint string, now time.Time) (SetupBootstrapProof, error) {
	var proof SetupBootstrapProof
	if uint32(os.Geteuid()) != ownerUID {
		return proof, errors.New("initial Setup CRL bootstrap proof must be created by its configured privileged owner")
	}
	if now.IsZero() || !setupBootstrapOperationPattern.MatchString(operationID) ||
		!setupBootstrapHostPattern.MatchString(targetHost) ||
		!setupBootstrapFingerprintPattern.MatchString(hostKeyFingerprint) {
		return proof, errors.New("initial Setup CRL bootstrap proof binding is invalid")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return proof, fmt.Errorf("generate one-time initial Setup CRL bootstrap proof: %w", err)
	}
	token := hex.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	expires := now.UTC().Add(setupBootstrapProofLifetime)
	record := setupBootstrapProofRecord{
		Version: 1, OperationID: operationID, TargetHost: targetHost,
		HostKeyFingerprint: hostKeyFingerprint, TokenSHA256: hex.EncodeToString(digest[:]),
		ExpiresAt: expires,
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return proof, err
	}
	dir, err := openSetupBootstrapProofDirectory(directory, ownerUID, serviceGID, true)
	if err != nil {
		return proof, fmt.Errorf("open protected initial Setup CRL proof directory: %w", err)
	}
	defer dir.Close()
	unlock, err := lockSetupBootstrapProofDirectory(dir)
	if err != nil {
		return proof, fmt.Errorf("lock protected initial Setup CRL proof directory: %w", err)
	}
	defer unlock()

	name := setupBootstrapProofName(operationID)
	if err := removeExpiredSetupBootstrapProofAt(dir, ownerUID, serviceGID,
		operationID, targetHost, hostKeyFingerprint, now.UTC()); err != nil {
		return proof, fmt.Errorf("inspect prior initial Setup CRL proof before retry: %w", err)
	}
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return proof, fmt.Errorf("generate initial Setup CRL proof temporary name: %w", err)
	}
	tempName := ".proof-" + hex.EncodeToString(random[:])
	fd, err := unix.Openat(int(dir.Fd()), tempName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return proof, fmt.Errorf("create initial Setup CRL proof without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), tempName)
	cleanup := func() { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0) }
	if _, err := file.Write(payload); err != nil {
		cleanup()
		return proof, fmt.Errorf("write initial Setup CRL proof: %w", err)
	}
	if err := file.Chown(int(ownerUID), int(serviceGID)); err != nil {
		cleanup()
		return proof, fmt.Errorf("set initial Setup CRL proof ownership: %w", err)
	}
	if err := file.Chmod(0640); err != nil {
		cleanup()
		return proof, fmt.Errorf("set initial Setup CRL proof permissions: %w", err)
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return proof, fmt.Errorf("sync initial Setup CRL proof: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return proof, fmt.Errorf("close initial Setup CRL proof: %w", err)
	}
	if err := unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), name, unix.RENAME_NOREPLACE); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return proof, fmt.Errorf("publish initial Setup CRL proof without replacement: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return proof, fmt.Errorf("sync initial Setup CRL proof directory: %w", err)
	}
	return SetupBootstrapProof{
		Status: "authorized", OperationID: operationID, TargetHost: targetHost,
		HostKeyFingerprint: hostKeyFingerprint, Token: token, ExpiresAt: expires,
	}, nil
}



// lockSetupBootstrapProofDirectory serializes every create, expiry-replacement
// and consume operation against the same protected directory. Rechecking an
// inode before unlink is not sufficient by itself if a second helper can
// replace the pathname between that check and unlinkat.
func lockSetupBootstrapProofDirectory(dir *os.File) (func(), error) {
	if dir == nil {
		return nil, errors.New("initial Setup CRL proof directory is unavailable")
	}
	fd := int(dir.Fd())
	if err := unix.Flock(fd, unix.LOCK_EX); err != nil {
		return nil, fmt.Errorf("acquire exclusive initial Setup CRL proof directory lock: %w", err)
	}
	return func() {
		_ = unix.Flock(fd, unix.LOCK_UN)
	}, nil
}

// removeExpiredSetupBootstrapProofAt removes only an expired, intact proof
// with the exact same operation, target and SSH host-key binding. A current
// proof is deliberately not overwritten: Setup must not invalidate a token
// that may already have reached the caller. The inode is rechecked immediately
// before unlink so a concurrent replacement cannot be deleted by name.
func removeExpiredSetupBootstrapProofAt(
	dir *os.File,
	ownerUID, serviceGID uint32,
	operationID, targetHost, hostKeyFingerprint string,
	now time.Time,
) error {
	name := setupBootstrapProofName(operationID)
	var before unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("inspect existing proof without following symlinks: %w", err)
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != ownerUID ||
		before.Gid != serviceGID || before.Mode&07777 != 0640 || before.Nlink != 1 ||
		before.Size < 1 || before.Size > maxSetupBootstrapProofBytes {
		return errors.New("existing initial Setup CRL proof is not a bounded protected regular file")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open existing proof without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return err
	}
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Uid != ownerUID ||
		after.Gid != serviceGID || after.Mode&unix.S_IFMT != unix.S_IFREG ||
		after.Mode&07777 != 0640 || after.Nlink != 1 || after.Size != before.Size {
		return errors.New("existing initial Setup CRL proof changed during secure open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSetupBootstrapProofBytes+1))
	if err != nil {
		return fmt.Errorf("read existing initial Setup CRL proof: %w", err)
	}
	if len(data) == 0 || len(data) > maxSetupBootstrapProofBytes {
		return errors.New("existing initial Setup CRL proof is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var record setupBootstrapProofRecord
	if err := decoder.Decode(&record); err != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("existing initial Setup CRL proof record is malformed or contains trailing data")
	}
	digest, digestErr := hex.DecodeString(record.TokenSHA256)
	if record.Version != 1 || len(digest) != sha256.Size || digestErr != nil ||
		record.OperationID != operationID || record.TargetHost != targetHost ||
		record.HostKeyFingerprint != hostKeyFingerprint || record.ExpiresAt.IsZero() ||
		record.ExpiresAt.After(now.Add(setupBootstrapProofLifetime+time.Minute)) {
		return errors.New("existing initial Setup CRL proof has an invalid digest, expiry or operation binding")
	}
	if record.ExpiresAt.After(now) {
		return errors.New("an unexpired initial Setup CRL proof already exists; it cannot be overwritten")
	}
	var current unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("recheck expired proof before removal: %w", err)
	}
	if current.Dev != after.Dev || current.Ino != after.Ino {
		return errors.New("expired initial Setup CRL proof was replaced during inspection")
	}
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil {
		return fmt.Errorf("remove expired initial Setup CRL proof: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync expired initial Setup CRL proof removal: %w", err)
	}
	return nil
}

// ConsumeSetupBootstrapProofAt validates and atomically removes the privileged
// one-time proof. An invalid token never consumes the legitimate proof.
// VerifySetupBootstrapProofAt validates a root-helper proof without modifying
// its root-owned directory. The Master redeems the proof transactionally by
// storing its digest in the deployment-scoped SQLite capability row. Keeping
// the runtime directory at root:service-group 0710 prevents the unprivileged
// Master service from minting or deleting proofs; O_PATH permits traversal
// without granting directory listing access.
func VerifySetupBootstrapProofAt(directory string, ownerUID, serviceGID uint32, token, operationID, targetHost, hostKeyFingerprint string, now time.Time) error {
	if now.IsZero() || !setupBootstrapTokenPattern.MatchString(token) ||
		!setupBootstrapOperationPattern.MatchString(operationID) ||
		!setupBootstrapHostPattern.MatchString(targetHost) ||
		!setupBootstrapFingerprintPattern.MatchString(hostKeyFingerprint) {
		return errors.New("initial Setup CRL bootstrap proof request is invalid")
	}
	dir, err := openSetupBootstrapProofDirectoryForLookup(directory, ownerUID, serviceGID)
	if err != nil {
		return fmt.Errorf("open protected initial Setup CRL proof directory for lookup: %w", err)
	}
	defer dir.Close()

	name := setupBootstrapProofName(operationID)
	var before unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("find privileged initial Setup CRL proof: %w", err)
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != ownerUID ||
		before.Gid != serviceGID || before.Mode&07777 != 0640 || before.Nlink != 1 ||
		before.Size < 1 || before.Size > maxSetupBootstrapProofBytes {
		return errors.New("initial Setup CRL proof is not a bounded protected regular file")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open initial Setup CRL proof without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()

	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return err
	}
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Uid != ownerUID ||
		after.Gid != serviceGID || after.Mode&unix.S_IFMT != unix.S_IFREG ||
		after.Mode&07777 != 0640 || after.Nlink != 1 || after.Size != before.Size {
		return errors.New("initial Setup CRL proof changed during secure open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSetupBootstrapProofBytes+1))
	if err != nil {
		return fmt.Errorf("read initial Setup CRL proof: %w", err)
	}
	if len(data) == 0 || len(data) > maxSetupBootstrapProofBytes {
		return errors.New("initial Setup CRL proof is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var record setupBootstrapProofRecord
	if err := decoder.Decode(&record); err != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("initial Setup CRL proof record is malformed or contains trailing data")
	}
	digest := sha256.Sum256([]byte(token))
	expected, decodeErr := hex.DecodeString(record.TokenSHA256)
	if record.Version != 1 || decodeErr != nil || len(expected) != sha256.Size ||
		subtle.ConstantTimeCompare(expected, digest[:]) != 1 ||
		record.OperationID != operationID || record.TargetHost != targetHost ||
		record.HostKeyFingerprint != hostKeyFingerprint || record.ExpiresAt.IsZero() ||
		!record.ExpiresAt.After(now.UTC()) ||
		record.ExpiresAt.After(now.UTC().Add(setupBootstrapProofLifetime+time.Minute)) {
		return errors.New("initial Setup CRL proof is expired or does not match the verified SSH operation")
	}

	// Do not unlink or rewrite this file as the euryphos service. Redemption is
	// committed by the caller's SQLite transaction; retaining the root-owned
	// proof lets an exact same-token request retry idempotently after a lost
	// HTTPS response. The privileged helper alone performs expiry cleanup.
	var current unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("recheck initial Setup CRL proof after validation: %w", err)
	}
	if current.Dev != after.Dev || current.Ino != after.Ino {
		return errors.New("initial Setup CRL proof was replaced during validation")
	}
	return nil
}

// openSetupBootstrapProofDirectoryForLookup opens a protected proof directory
// with O_PATH. The service group has execute-only access (0710), so it can
// traverse to a known operation filename without listing or mutating the tree.
func openSetupBootstrapProofDirectoryForLookup(directory string, ownerUID, serviceGID uint32) (*os.File, error) {
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory ||
		filepath.Base(directory) == "." || filepath.Base(directory) == string(filepath.Separator) {
		return nil, errors.New("initial Setup CRL proof directory path is invalid")
	}
	parentPath, name := filepath.Dir(directory), filepath.Base(directory)
	parentFD, err := unix.Open(parentPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open proof directory parent without following symlinks: %w", err)
	}
	defer unix.Close(parentFD)
	var parent unix.Stat_t
	if err := unix.Fstat(parentFD, &parent); err != nil {
		return nil, err
	}
	if parent.Mode&unix.S_IFMT != unix.S_IFDIR || parent.Uid != ownerUID || parent.Mode&0022 != 0 {
		return nil, errors.New("initial Setup CRL proof parent must be a protected directory owned by the privileged helper")
	}
	fd, err := unix.Openat(parentFD, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open initial Setup CRL proof directory without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != ownerUID ||
		stat.Gid != serviceGID || stat.Mode&07777 != 0710 {
		_ = unix.Close(fd)
		return nil, errors.New("initial Setup CRL proof directory must be privileged-owner:service-group mode 0710")
	}
	return os.NewFile(uintptr(fd), directory), nil
}

func ConsumeSetupBootstrapProofAt(directory string, ownerUID, serviceGID uint32, token, operationID, targetHost, hostKeyFingerprint string, now time.Time) error {
	if now.IsZero() || !setupBootstrapTokenPattern.MatchString(token) ||
		!setupBootstrapOperationPattern.MatchString(operationID) ||
		!setupBootstrapHostPattern.MatchString(targetHost) ||
		!setupBootstrapFingerprintPattern.MatchString(hostKeyFingerprint) {
		return errors.New("initial Setup CRL bootstrap proof request is invalid")
	}
	dir, err := openSetupBootstrapProofDirectory(directory, ownerUID, serviceGID, false)
	if err != nil {
		return fmt.Errorf("open protected initial Setup CRL proof directory: %w", err)
	}
	defer dir.Close()
	unlock, err := lockSetupBootstrapProofDirectory(dir)
	if err != nil {
		return fmt.Errorf("lock protected initial Setup CRL proof directory: %w", err)
	}
	defer unlock()
	name := setupBootstrapProofName(operationID)
	var before unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("find privileged initial Setup CRL proof: %w", err)
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != ownerUID ||
		before.Gid != serviceGID || before.Mode&07777 != 0640 || before.Nlink != 1 ||
		before.Size < 1 || before.Size > maxSetupBootstrapProofBytes {
		return errors.New("initial Setup CRL proof is not a bounded protected regular file")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open initial Setup CRL proof without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return err
	}
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Uid != ownerUID ||
		after.Gid != serviceGID || after.Mode&unix.S_IFMT != unix.S_IFREG ||
		after.Mode&07777 != 0640 || after.Nlink != 1 || after.Size != before.Size {
		return errors.New("initial Setup CRL proof changed during secure open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSetupBootstrapProofBytes+1))
	if err != nil {
		return fmt.Errorf("read initial Setup CRL proof: %w", err)
	}
	if len(data) == 0 || len(data) > maxSetupBootstrapProofBytes {
		return errors.New("initial Setup CRL proof is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var record setupBootstrapProofRecord
	if err := decoder.Decode(&record); err != nil {
		return errors.New("initial Setup CRL proof record is malformed")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("initial Setup CRL proof record contains trailing data")
	}
	digest := sha256.Sum256([]byte(token))
	expected, decodeErr := hex.DecodeString(record.TokenSHA256)
	if record.Version != 1 || decodeErr != nil || len(expected) != sha256.Size ||
		subtle.ConstantTimeCompare(expected, digest[:]) != 1 ||
		record.OperationID != operationID || record.TargetHost != targetHost ||
		record.HostKeyFingerprint != hostKeyFingerprint || record.ExpiresAt.IsZero() ||
		!record.ExpiresAt.After(now.UTC()) ||
		record.ExpiresAt.After(now.UTC().Add(setupBootstrapProofLifetime+time.Minute)) {
		return errors.New("initial Setup CRL proof is expired or does not match the verified SSH operation")
	}
	// Recheck the pathname identity before unlink: an expired-proof retry may
	// have replaced this inode after it was opened. Never remove a newer proof.
	var current unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("recheck initial Setup CRL proof before consumption: %w", err)
	}
	if current.Dev != after.Dev || current.Ino != after.Ino {
		return errors.New("initial Setup CRL proof was replaced before consumption")
	}
	// Only the caller holding the random token can reach this unlink. Concurrent
	// replay is serialized by unlinkat: exactly one consumer succeeds.
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil {
		return fmt.Errorf("consume one-time initial Setup CRL proof: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync consumed initial Setup CRL proof: %w", err)
	}
	return nil
}

func openSetupBootstrapProofDirectory(directory string, ownerUID, serviceGID uint32, create bool) (*os.File, error) {
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory ||
		filepath.Base(directory) == "." || filepath.Base(directory) == string(filepath.Separator) {
		return nil, errors.New("initial Setup CRL proof directory path is invalid")
	}
	parentPath, name := filepath.Dir(directory), filepath.Base(directory)
	parentFD, err := unix.Open(parentPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open proof directory parent without following symlinks: %w", err)
	}
	defer unix.Close(parentFD)
	var parent unix.Stat_t
	if err := unix.Fstat(parentFD, &parent); err != nil {
		return nil, err
	}
	if parent.Mode&unix.S_IFMT != unix.S_IFDIR || parent.Uid != ownerUID || parent.Mode&0022 != 0 {
		return nil, errors.New("initial Setup CRL proof parent must be a protected directory owned by the privileged helper")
	}
	if create {
		if err := unix.Mkdirat(parentFD, name, 0710); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("create protected initial Setup CRL proof directory: %w", err)
		} else if err == nil {
			if err := unix.Fchownat(parentFD, name, int(ownerUID), int(serviceGID), unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return nil, fmt.Errorf("set initial Setup CRL proof directory ownership: %w", err)
			}
			if err := unix.Fchmodat(parentFD, name, 0710, 0); err != nil {
				return nil, fmt.Errorf("set initial Setup CRL proof directory permissions: %w", err)
			}
			if err := unix.Fsync(parentFD); err != nil {
				return nil, fmt.Errorf("sync initial Setup CRL proof parent: %w", err)
			}
		}
	}
	fd, err := unix.Openat(parentFD, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open initial Setup CRL proof directory without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != ownerUID ||
		stat.Gid != serviceGID || stat.Mode&07777 != 0710 {
		_ = unix.Close(fd)
		return nil, errors.New("initial Setup CRL proof directory must be privileged-owner:service-group mode 0710")
	}
	return os.NewFile(uintptr(fd), directory), nil
}


// ReissueSetupBootstrapProofAt replaces an existing short-lived proof only
// when its stored operation, target and SSH host-key fingerprint exactly match.
// This is reserved for recovery after the Setup process has lost its in-memory
// bearer token. The directory lock and atomic exchange ensure readers never
// observe a partially written proof, and the old digest is invalidated.
func ReissueSetupBootstrapProofAt(directory string, ownerUID, serviceGID uint32, operationID, targetHost, hostKeyFingerprint string, now time.Time) (SetupBootstrapProof, error) {
	var proof SetupBootstrapProof
	if uint32(os.Geteuid()) != ownerUID {
		return proof, errors.New("initial Setup CRL bootstrap proof must be reissued by its configured privileged owner")
	}
	if now.IsZero() || !setupBootstrapOperationPattern.MatchString(operationID) ||
		!setupBootstrapHostPattern.MatchString(targetHost) ||
		!setupBootstrapFingerprintPattern.MatchString(hostKeyFingerprint) {
		return proof, errors.New("initial Setup CRL bootstrap proof binding is invalid")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return proof, fmt.Errorf("generate fresh initial Setup CRL bootstrap proof: %w", err)
	}
	token := hex.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	expires := now.UTC().Add(setupBootstrapProofLifetime)
	record := setupBootstrapProofRecord{
		Version: 1, OperationID: operationID, TargetHost: targetHost,
		HostKeyFingerprint: hostKeyFingerprint, TokenSHA256: hex.EncodeToString(digest[:]),
		ExpiresAt: expires,
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return proof, err
	}
	dir, err := openSetupBootstrapProofDirectory(directory, ownerUID, serviceGID, true)
	if err != nil {
		return proof, fmt.Errorf("open protected initial Setup CRL proof directory: %w", err)
	}
	defer dir.Close()
	unlock, err := lockSetupBootstrapProofDirectory(dir)
	if err != nil {
		return proof, fmt.Errorf("lock protected initial Setup CRL proof directory: %w", err)
	}
	defer unlock()

	name := setupBootstrapProofName(operationID)
	var prior unix.Stat_t
	havePrior := true
	if err := unix.Fstatat(int(dir.Fd()), name, &prior, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			havePrior = false
		} else {
			return proof, fmt.Errorf("inspect existing initial Setup CRL proof: %w", err)
		}
	}
	if havePrior {
		if prior.Mode&unix.S_IFMT != unix.S_IFREG || prior.Uid != ownerUID ||
			prior.Gid != serviceGID || prior.Mode&07777 != 0640 || prior.Nlink != 1 ||
			prior.Size < 1 || prior.Size > maxSetupBootstrapProofBytes {
			return proof, errors.New("existing initial Setup CRL proof is not a bounded protected regular file")
		}
		fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			return proof, fmt.Errorf("open existing initial Setup CRL proof without following symlinks: %w", err)
		}
		file := os.NewFile(uintptr(fd), name)
		defer file.Close()
		var opened unix.Stat_t
		if err := unix.Fstat(fd, &opened); err != nil {
			return proof, err
		}
		if opened.Dev != prior.Dev || opened.Ino != prior.Ino || opened.Uid != ownerUID ||
			opened.Gid != serviceGID || opened.Mode&unix.S_IFMT != unix.S_IFREG ||
			opened.Mode&07777 != 0640 || opened.Nlink != 1 || opened.Size != prior.Size {
			return proof, errors.New("existing initial Setup CRL proof changed during secure open")
		}
		data, err := io.ReadAll(io.LimitReader(file, maxSetupBootstrapProofBytes+1))
		if err != nil {
			return proof, fmt.Errorf("read existing initial Setup CRL proof: %w", err)
		}
		if len(data) == 0 || len(data) > maxSetupBootstrapProofBytes {
			return proof, errors.New("existing initial Setup CRL proof is empty or oversized")
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var priorRecord setupBootstrapProofRecord
		if err := decoder.Decode(&priorRecord); err != nil || decoder.Decode(new(any)) != io.EOF {
			return proof, errors.New("existing initial Setup CRL proof is malformed or contains trailing data")
		}
		priorDigest, digestErr := hex.DecodeString(priorRecord.TokenSHA256)
		if priorRecord.Version != 1 || digestErr != nil || len(priorDigest) != sha256.Size ||
			priorRecord.OperationID != operationID || priorRecord.TargetHost != targetHost ||
			priorRecord.HostKeyFingerprint != hostKeyFingerprint || priorRecord.ExpiresAt.IsZero() ||
			priorRecord.ExpiresAt.After(now.UTC().Add(setupBootstrapProofLifetime+time.Minute)) {
			return proof, errors.New("existing initial Setup CRL proof has an invalid digest, expiry or operation binding")
		}
		var current unix.Stat_t
		if err := unix.Fstatat(int(dir.Fd()), name, &current, unix.AT_SYMLINK_NOFOLLOW); err != nil ||
			current.Dev != opened.Dev || current.Ino != opened.Ino {
			return proof, errors.New("existing initial Setup CRL proof was replaced during inspection")
		}
	}

	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		return proof, fmt.Errorf("generate initial Setup CRL proof temporary name: %w", err)
	}
	tempName := ".proof-" + hex.EncodeToString(random[:])
	fd, err := unix.Openat(int(dir.Fd()), tempName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return proof, fmt.Errorf("create fresh initial Setup CRL proof without following symlinks: %w", err)
	}
	temp := os.NewFile(uintptr(fd), tempName)
	cleanup := func() { _ = temp.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0) }
	if _, err := temp.Write(payload); err != nil {
		cleanup()
		return proof, fmt.Errorf("write fresh initial Setup CRL proof: %w", err)
	}
	if err := temp.Chown(int(ownerUID), int(serviceGID)); err != nil {
		cleanup()
		return proof, fmt.Errorf("set fresh initial Setup CRL proof ownership: %w", err)
	}
	if err := temp.Chmod(0640); err != nil {
		cleanup()
		return proof, fmt.Errorf("set fresh initial Setup CRL proof permissions: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return proof, fmt.Errorf("sync fresh initial Setup CRL proof: %w", err)
	}
	if err := temp.Close(); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return proof, fmt.Errorf("close fresh initial Setup CRL proof: %w", err)
	}
	if havePrior {
		if err := unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), name, unix.RENAME_EXCHANGE); err != nil {
			_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
			return proof, fmt.Errorf("atomically replace same-operation initial Setup CRL proof: %w", err)
		}
		var exchanged unix.Stat_t
		if err := unix.Fstatat(int(dir.Fd()), tempName, &exchanged, unix.AT_SYMLINK_NOFOLLOW); err != nil ||
			exchanged.Dev != prior.Dev || exchanged.Ino != prior.Ino {
			_ = unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), name, unix.RENAME_EXCHANGE)
			_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
			return proof, errors.New("initial Setup CRL proof changed during atomic reauthorization")
		}
		if err := unix.Unlinkat(int(dir.Fd()), tempName, 0); err != nil {
			return proof, fmt.Errorf("remove superseded initial Setup CRL proof: %w", err)
		}
	} else if err := unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), name, unix.RENAME_NOREPLACE); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return proof, fmt.Errorf("publish fresh initial Setup CRL proof without replacement: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return proof, fmt.Errorf("sync reauthorized initial Setup CRL proof directory: %w", err)
	}
	return SetupBootstrapProof{
		Status: "authorized", OperationID: operationID, TargetHost: targetHost,
		HostKeyFingerprint: hostKeyFingerprint, Token: token, ExpiresAt: expires,
	}, nil
}
