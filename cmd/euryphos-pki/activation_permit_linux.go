//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	activationPermitDirectory = "/run/euryphos-activation"
	natsActivationPermitName = "nats-start.permit"
	masterNATSActivationPermitName = "master-nats-start.permit"
	activationPermitLifetime = 2 * time.Minute
	maxActivationPermitBytes = 4096
)

var errActivationPermitContextMismatch = errors.New("activation permit environment does not match the approved transaction")

type activationPermit struct {
	Version int `json:"version"`
	JournalSHA256 string `json:"journal_sha256"`
	ContextSHA256 string `json:"context_sha256"`
	ExpiresAt time.Time `json:"expires_at"`
}

func activationPermitDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func encodeActivationPermit(journal, context []byte, now time.Time) ([]byte, error) {
	if len(journal) == 0 || len(journal) > 2<<20 || now.IsZero() {
		return nil, errors.New("activation permit requires a bounded journal and current timestamp")
	}
	permit := activationPermit{Version: 1, JournalSHA256: activationPermitDigest(journal),
		ContextSHA256: activationPermitDigest(context), ExpiresAt: now.UTC().Add(activationPermitLifetime)}
	return json.Marshal(permit)
}

func validateActivationPermit(data, journal, context []byte, now time.Time) error {
	if len(data) == 0 || len(data) > maxActivationPermitBytes || now.IsZero() {
		return errors.New("activation permit is empty, oversized or has no validation time")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var permit activationPermit
	if err := decoder.Decode(&permit); err != nil { return errors.New("activation permit is malformed") }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return errors.New("activation permit contains trailing JSON data") }
	if permit.Version != 1 || permit.ExpiresAt.IsZero() || len(permit.JournalSHA256) != 64 || len(permit.ContextSHA256) != 64 {
		return errors.New("activation permit fields are invalid")
	}
	if decoded, err := hex.DecodeString(permit.JournalSHA256); err != nil || len(decoded) != 32 {
		return errors.New("activation permit journal digest is invalid")
	}
	if decoded, err := hex.DecodeString(permit.ContextSHA256); err != nil || len(decoded) != 32 {
		return errors.New("activation permit context digest is invalid")
	}
	if permit.JournalSHA256 != activationPermitDigest(journal) {
		return errors.New("activation permit does not match the durable activation journal")
	}
	if permit.ContextSHA256 != activationPermitDigest(context) { return errActivationPermitContextMismatch }
	if !permit.ExpiresAt.After(now.UTC()) || permit.ExpiresAt.After(now.UTC().Add(5*time.Minute)) {
		return errors.New("activation permit has expired or has an invalid lifetime")
	}
	return nil
}

func openActivationPermitDirectory(create bool) (*os.File, error) {
	if err := ensureNoSymlinkPath("/run"); err != nil { return nil, fmt.Errorf("inspect runtime directory for activation permits: %w", err) }
	if create {
		if err := unix.Mkdir(activationPermitDirectory, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("create root-only activation permit directory: %w", err)
		}
	}
	fd, err := unix.Open(activationPermitDirectory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil { return nil, err }
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil { _ = unix.Close(fd); return nil, err }
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != 0 || stat.Gid != 0 || stat.Mode&07777 != 0700 {
		_ = unix.Close(fd)
		return nil, errors.New("activation permit directory must be root:root mode 0700")
	}
	return os.NewFile(uintptr(fd), activationPermitDirectory), nil
}

func writeSystemActivationPermit(name string, journal, context []byte, now time.Time) error {
	if filepath.Base(name) != name || name == "." || name == ".." { return errors.New("activation permit filename is invalid") }
	payload, err := encodeActivationPermit(journal, context, now)
	if err != nil { return err }
	dir, err := openActivationPermitDirectory(true)
	if err != nil { return err }
	defer dir.Close()
	var nonce [8]byte
	if _, err := unix.Getrandom(nonce[:], 0); err != nil { return fmt.Errorf("generate activation permit temporary name: %w", err) }
	tempName := "." + name + "." + hex.EncodeToString(nonce[:])
	fd, err := unix.Openat(int(dir.Fd()), tempName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil { return fmt.Errorf("create activation permit without following symlinks: %w", err) }
	file := os.NewFile(uintptr(fd), tempName)
	if _, err := file.Write(payload); err != nil { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0); return fmt.Errorf("write activation permit: %w", err) }
	if err := file.Chown(0, 0); err != nil { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0); return fmt.Errorf("set activation permit ownership: %w", err) }
	if err := file.Chmod(0600); err != nil { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0); return fmt.Errorf("set activation permit permissions: %w", err) }
	if err := file.Sync(); err != nil { _ = file.Close(); _ = unix.Unlinkat(int(dir.Fd()), tempName, 0); return fmt.Errorf("sync activation permit: %w", err) }
	if err := file.Close(); err != nil { _ = unix.Unlinkat(int(dir.Fd()), tempName, 0); return fmt.Errorf("close activation permit: %w", err) }
	if err := unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), name, unix.RENAME_NOREPLACE); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("publish one-use activation permit without replacement: %w", err)
	}
	return dir.Sync()
}

func systemActivationPermitExists(name string) (bool, error) {
	if filepath.Base(name) != name || name == "." || name == ".." { return false, errors.New("activation permit filename is invalid") }
	dir, err := openActivationPermitDirectory(false)
	if errors.Is(err, unix.ENOENT) { return false, nil }
	if err != nil { return false, err }
	defer dir.Close()
	var stat unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) { return false, nil }
		return false, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Gid != 0 || stat.Mode&07777 != 0600 || stat.Size <= 0 || stat.Size > maxActivationPermitBytes {
		return false, errors.New("activation permit file is not a bounded root-only regular file")
	}
	return true, nil
}

func consumeSystemActivationPermit(name string, journal, context []byte, now time.Time) (bool, error) {
	if filepath.Base(name) != name || name == "." || name == ".." { return false, errors.New("activation permit filename is invalid") }
	dir, err := openActivationPermitDirectory(false)
	if errors.Is(err, unix.ENOENT) { return false, nil }
	if err != nil { return false, err }
	defer dir.Close()
	var before unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) { return false, nil }
		return false, err
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != 0 || before.Gid != 0 || before.Mode&07777 != 0600 || before.Size <= 0 || before.Size > maxActivationPermitBytes {
		return false, errors.New("activation permit file is not a bounded root-only regular file")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil { return false, fmt.Errorf("open activation permit without following symlinks: %w", err) }
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil { return false, err }
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Uid != 0 || after.Gid != 0 ||
		after.Mode&unix.S_IFMT != unix.S_IFREG || after.Mode&07777 != 0600 || after.Size != before.Size {
		return false, errors.New("activation permit changed during secure open")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxActivationPermitBytes+1))
	if err != nil { return false, fmt.Errorf("read activation permit: %w", err) }
	if err := validateActivationPermit(data, journal, context, now); err != nil { return false, err }
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil { return false, fmt.Errorf("consume one-use activation permit: %w", err) }
	if err := dir.Sync(); err != nil { return false, fmt.Errorf("sync consumed activation permit: %w", err) }
	return true, nil
}

func removeSystemActivationPermit(name string) error {
	if filepath.Base(name) != name || name == "." || name == ".." { return errors.New("activation permit filename is invalid") }
	dir, err := openActivationPermitDirectory(false)
	if errors.Is(err, unix.ENOENT) { return nil }
	if err != nil { return err }
	defer dir.Close()
	var stat unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) { return nil }
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Gid != 0 || stat.Mode&07777 != 0600 {
		return errors.New("refusing to remove an unsafe activation permit file")
	}
	if err := unix.Unlinkat(int(dir.Fd()), name, 0); err != nil { return fmt.Errorf("remove activation permit: %w", err) }
	return dir.Sync()
}
