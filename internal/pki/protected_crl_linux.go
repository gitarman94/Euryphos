//go:build linux

package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const (
	intermediateCRLFile     = "intermediate.crl.pem"
	intermediateCRLLockFile = ".intermediate.crl.lock"
)

var errCRLNumberNotIncreasing = errors.New("candidate CRL number must be strictly greater than the stored CRL number")

// ReadCertificateRevocationList reads only the fixed root-owned CRL path. The
// caller must validate its signature and freshness before relying on it.
func (s *ProtectedStore) ReadCertificateRevocationList() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil { return nil, err }
	return readProtectedFile(filepath.Join(s.rootPath, trustDirectory, intermediateCRLFile),
		s.rootUID, s.rootGID, 0644, MaxCRLBytes)
}

 
// ReadCurrentRevocationMaterial reads the installed direct issuing
// intermediate and its protected CRL as one runtime snapshot. Callers must
// still validate the CRL signature, freshness and target certificate before
// accepting a TLS identity.
func (s *ProtectedStore) ReadCurrentRevocationMaterial() ([]byte, []byte, error) {
	if s == nil {
		return nil, nil, errors.New("PKI store is not configured")
	}
	chain, err := s.ReadCAChain()
	if err != nil {
		return nil, nil, fmt.Errorf("read installed CA chain for CRL validation: %w", err)
	}
	certificates, err := parseCertificates(chain, 2, "installed CA chain")
	if err != nil {
		return nil, nil, err
	}
	if len(certificates) != 2 {
		return nil, nil, errors.New("installed CA chain must contain the direct issuing intermediate and root")
	}
	crlPEM, err := s.ReadCertificateRevocationList()
	if err != nil {
		return nil, nil, fmt.Errorf("read current protected CRL: %w", err)
	}
	return pemCertificate(certificates[0]), crlPEM, nil
}

// StoreCertificateRevocationList validates issuer/signature/freshness and
// enforces strictly increasing CRL numbers before atomically replacing the
// public CRL. The containing trust directory is root-owned and non-writable
// by the service account.
func (s *ProtectedStore) StoreCertificateRevocationList(crlPEM []byte, now time.Time) error {
	if s == nil { return errors.New("PKI store is not configured") }
	if now.IsZero() { return errors.New("CRL storage validation time is required") }
	chain, err := s.ReadCAChain()
	if err != nil { return fmt.Errorf("read installed CA chain: %w", err) }
	certs, err := parseCertificates(chain, 2, "installed CA chain")
	if err != nil { return err }
	if len(certs) != 2 { return errors.New("installed CA chain must contain intermediate and root") }
	issuerPEM := pemCertificate(certs[0])
	metadata, err := InspectCertificateRevocationList(issuerPEM, crlPEM, now)
	if err != nil { return fmt.Errorf("validate candidate CRL: %w", err) }
	path := filepath.Join(s.rootPath, trustDirectory, intermediateCRLFile)

	// Use a separate root-only lock inode. Locking the CRL itself would not
	// serialize writers after atomic replacement changes the CRL inode.
	lockFD, err := lockProtectedCRLWrite(path, s.rootUID, s.rootGID)
	if err != nil { return fmt.Errorf("lock protected CRL update: %w", err) }
	defer unix.Close(lockFD)

	// The lock spans the read/compare/publish sequence so a stale concurrent
	// writer cannot replace a CRL with a lower sequence number.
	existing, readErr := readProtectedFile(path, s.rootUID, s.rootGID, 0644, MaxCRLBytes)
	if readErr == nil {
		old, inspectErr := InspectCertificateRevocationListForUpdate(issuerPEM, existing, now)
		if inspectErr != nil { return fmt.Errorf("existing stored CRL is invalid; refusing replacement: %w", inspectErr) }
		if bytes.Equal(existing, crlPEM) { return nil }
		oldNumber, okOld := new(big.Int).SetString(old.Number, 10)
		newNumber, okNew := new(big.Int).SetString(metadata.Number, 10)
		if !okOld || !okNew || newNumber.Cmp(oldNumber) <= 0 {
			return errCRLNumberNotIncreasing
		}
		return atomicReplaceProtectedFile(path, crlPEM, s.rootUID, s.rootGID, 0644)
	}
	if !errors.Is(readErr, unix.ENOENT) { return fmt.Errorf("inspect stored CRL: %w", readErr) }
	return writeNewFile(path, crlPEM, s.rootUID, s.rootGID, 0644)
}

// lockProtectedCRLWrite acquires an exclusive lock on a root-only sidecar file.
// The protected trust directory is service-readable, so locking its directory
// would let an unprivileged local process deny CRL updates.
func lockProtectedCRLWrite(crlPath string, uid, gid uint32) (int, error) {
	parentFD, _, err := openParentDirectory(crlPath)
	if err != nil { return -1, err }
	defer unix.Close(parentFD)

	lockFD, err := unix.Openat(parentFD, intermediateCRLLockFile,
		unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	created := err == nil
	if err == unix.EEXIST {
		lockFD, err = unix.Openat(parentFD, intermediateCRLLockFile,
			unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	}
	if err != nil { return -1, fmt.Errorf("open protected CRL lock file: %w", err) }
	closeOnError := func(err error) (int, error) {
		_ = unix.Close(lockFD)
		return -1, err
	}
	if err := unix.Flock(lockFD, unix.LOCK_EX); err != nil {
		return closeOnError(fmt.Errorf("acquire protected CRL lock: %w", err))
	}
	var stat unix.Stat_t
	if err := unix.Fstat(lockFD, &stat); err != nil {
		return closeOnError(fmt.Errorf("inspect protected CRL lock: %w", err))
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uid || stat.Nlink != 1 || stat.Size != 0 {
		return closeOnError(errors.New("protected CRL lock file type, owner, link count or size is unsafe"))
	}
	if stat.Gid != gid {
		if err := unix.Fchown(lockFD, int(uid), int(gid)); err != nil {
			return closeOnError(fmt.Errorf("set protected CRL lock ownership: %w", err))
		}
	}
	if created || stat.Mode&07777 != 0600 {
		if err := unix.Fchmod(lockFD, 0600); err != nil {
			return closeOnError(fmt.Errorf("set protected CRL lock permissions: %w", err))
		}
	}
	if created || stat.Gid != gid || stat.Mode&07777 != 0600 {
		if err := unix.Fsync(lockFD); err != nil {
			return closeOnError(fmt.Errorf("sync protected CRL lock file: %w", err))
		}
		if err := unix.Fsync(parentFD); err != nil {
			return closeOnError(fmt.Errorf("sync protected CRL lock directory: %w", err))
		}
	}
	return lockFD, nil
}

// pemCertificate encodes a parsed certificate as PEM.
func pemCertificate(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE", Bytes:cert.Raw})
}

// atomicReplaceProtectedFile publishes a new inode in the same protected
// directory. Existing files must already have the exact expected owner/mode;
// symlinks and non-regular files are never followed or replaced.
func atomicReplaceProtectedFile(path string, data []byte, uid, gid, mode uint32) error {
	if len(data) == 0 || len(data) > MaxCRLBytes { return errors.New("CRL content is empty or exceeds the size limit") }
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil { return err }
	defer unix.Close(parentFD)
	var existing unix.Stat_t
	if err := unix.Fstatat(parentFD, leaf, &existing, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("inspect CRL destination: %w", err)
	}
	if existing.Mode&unix.S_IFMT != unix.S_IFREG || existing.Uid != uid ||
		existing.Gid != gid || existing.Mode&07777 != mode {
		return errors.New("existing CRL file type, owner or permissions are unsafe")
	}
	randomName, err := randomTemporaryName()
	if err != nil { return err }
	fd, err := unix.Openat(parentFD, randomName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil { return fmt.Errorf("create temporary CRL file: %w", err) }
	committed := false
	defer func(){ if fd >= 0 { _ = unix.Close(fd) }; if !committed { _ = unix.Unlinkat(parentFD, randomName, 0) } }()
	for len(data)>0 {
		n, writeErr := unix.Write(fd, data)
		if writeErr != nil { return fmt.Errorf("write temporary CRL: %w", writeErr) }
		if n==0 { return errors.New("short write while storing CRL") }
		data=data[n:]
	}
	if err:=unix.Fsync(fd); err!=nil { return fmt.Errorf("sync temporary CRL: %w",err) }
	if err:=unix.Fchown(fd,int(uid),int(gid)); err!=nil { return fmt.Errorf("set CRL ownership: %w",err) }
	if err:=unix.Fchmod(fd,mode); err!=nil { return fmt.Errorf("set CRL permissions: %w",err) }
	if err:=unix.Close(fd); err!=nil { fd=-1; return fmt.Errorf("close temporary CRL: %w",err) }; fd=-1
	if err:=unix.Renameat2(parentFD,randomName,parentFD,leaf,0); err!=nil { return fmt.Errorf("atomically replace stored CRL: %w",err) }
	committed=true
	if err:=unix.Fsync(parentFD); err!=nil { return fmt.Errorf("sync CRL directory: %w",err) }
	return nil
}

