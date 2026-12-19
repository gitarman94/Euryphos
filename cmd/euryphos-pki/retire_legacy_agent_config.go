//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	legacyAgentMTLSActivationJournalPath = "/etc/euryphos/agent-mtls-activation.pending"
	legacyAgentMTLSJournalMaxBytes        = 2 << 20
	legacyAgentMTLSEnvironmentPrefix      = "EURYPHOS_AGENT_MTLS_"
)

// hasLegacyAgentSpecialModeBits rejects setuid, setgid and sticky bits. FileMode.Perm()
// deliberately excludes these bits, so checking Perm() alone is not an exact mode check.
func hasLegacyAgentSpecialModeBits(mode os.FileMode) bool {
	return mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0
}

type legacyAgentConfigRetirementReceipt struct {
	Retired         bool   `json:"retired"`
	Service         string `json:"service"`
	RemovedSettings int    `json:"removed_settings"`
	RemovedJournal  bool   `json:"removed_journal"`
	RemovedIdentityDirectories int `json:"removed_identity_directories"`
	State           string `json:"state"`
}

// removeLegacyAgentMTLSEnvironment removes only the retired Agent listener
// settings. It preserves all unrelated environment entries, comments and
// original line endings, and removes duplicate legacy keys as well.
func removeLegacyAgentMTLSEnvironment(data []byte) ([]byte, int, error) {
	if len(data) == 0 || len(data) > maxMasterNATSEnvBytes {
		return nil, 0, errors.New("Euryphos environment is empty or oversized")
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	cleaned := make([]byte, 0, len(data))
	removed := 0
	for _, line := range lines {
		entry := bytes.TrimSuffix(line, []byte("\n"))
		entry = bytes.TrimSuffix(entry, []byte("\r"))
		key, _, hasValue := bytes.Cut(entry, []byte("="))
		if hasValue {
			name := strings.TrimSpace(string(key))
			name = strings.TrimPrefix(name, "export ")
			if strings.HasPrefix(name, legacyAgentMTLSEnvironmentPrefix) {
				removed++
				continue
			}
		}
		cleaned = append(cleaned, line...)
	}
	if len(cleaned) == 0 {
		return nil, 0, errors.New("retiring legacy Agent settings would leave an empty Euryphos environment")
	}
	return cleaned, removed, nil
}

// removeLegacyAgentMTLSJournal removes a root-owned activation journal from an
// older release. Its settings are now inert and must not be replayed.
func removeLegacyAgentMTLSJournal() (bool, error) {
	if err := ensureNoSymlinkPath("/etc/euryphos"); err != nil {
		return false, fmt.Errorf("inspect protected Euryphos directory: %w", err)
	}
	info, err := os.Lstat(legacyAgentMTLSActivationJournalPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect retired Agent activation journal: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || hasLegacyAgentSpecialModeBits(info.Mode()) ||
		!masterNATSPathOwnedByRoot(legacyAgentMTLSActivationJournalPath) ||
		info.Size() <= 0 || info.Size() > legacyAgentMTLSJournalMaxBytes {
		return false, errors.New("retired Agent activation journal is not a protected root-owned mode-0600 file")
	}
	if err := os.Remove(legacyAgentMTLSActivationJournalPath); err != nil {
		return false, fmt.Errorf("remove retired Agent activation journal: %w", err)
	}
	directory, err := os.Open("/etc/euryphos")
	if err != nil {
		return false, fmt.Errorf("open protected Euryphos directory after journal retirement: %w", err)
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return false, fmt.Errorf("sync protected Euryphos directory after journal retirement: %w", err)
	}
	return true, nil
}

type legacyAgentIdentitySlot struct {
	path string
	files []string
}

// legacyAgentPathOwner verifies both numeric owner IDs without following links.
func legacyAgentPathOwner(path string, uid, gid uint32) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && uint32(stat.Uid) == uid && uint32(stat.Gid) == gid
}

func validateLegacyAgentDirectory(path string, uid, gid uint32, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm() != mode ||
		hasLegacyAgentSpecialModeBits(info.Mode()) || !legacyAgentPathOwner(path, uid, gid) {
		return fmt.Errorf("legacy Agent PKI directory %s has unexpected type, owner or mode", path)
	}
	return nil
}

func validateLegacyAgentIdentitySlot(path string, rootUID, serviceGID uint32) (legacyAgentIdentitySlot, error) {
	slot := legacyAgentIdentitySlot{path: path}
	if err := validateLegacyAgentDirectory(path, rootUID, serviceGID, 0750); err != nil {
		return slot, err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return slot, fmt.Errorf("read retired Agent identity directory: %w", err)
	}
	allowed := map[string]os.FileMode{
		"tls.key": 0640,
		"tls.csr": 0640,
		"tls.crt": 0640,
	}
	for _, entry := range entries {
		mode, ok := allowed[entry.Name()]
		if !ok {
			return slot, fmt.Errorf("refusing to remove retired Agent PKI slot containing unexpected entry %q", entry.Name())
		}
		filePath := filepath.Join(path, entry.Name())
		info, err := os.Lstat(filePath)
		if err != nil {
			return slot, fmt.Errorf("inspect retired Agent PKI file %s: %w", entry.Name(), err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
			info.Mode().Perm() != mode || hasLegacyAgentSpecialModeBits(info.Mode()) ||
			!legacyAgentPathOwner(filePath, rootUID, serviceGID) {
			return slot, fmt.Errorf("refusing to remove retired Agent PKI file %s with unexpected type, owner or mode", entry.Name())
		}
		slot.files = append(slot.files, entry.Name())
	}
	return slot, nil
}

// removeLegacyAgentMTLSIdentitySlots deletes only the two known Agent internal-
// service identity directories. It validates every slot and every file before
// deleting anything, rejecting unexpected entries, symlinks, owners or modes.
func removeLegacyAgentMTLSIdentitySlots(pkiRoot string, rootUID, rootGID, serviceGID uint32) (int, error) {
	_, err := os.Lstat(pkiRoot)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect protected PKI root: %w", err)
	}
	if err := ensureNoSymlinkPath(pkiRoot); err != nil {
		return 0, fmt.Errorf("inspect protected PKI root path: %w", err)
	}
	if err := validateLegacyAgentDirectory(pkiRoot, rootUID, rootGID, 0755); err != nil {
		return 0, err
	}
	servicesPath := filepath.Join(pkiRoot, "services")
	if _, err := os.Lstat(servicesPath); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, fmt.Errorf("inspect protected PKI services directory: %w", err)
	}
	if err := ensureNoSymlinkPath(servicesPath); err != nil {
		return 0, fmt.Errorf("inspect protected PKI services path: %w", err)
	}
	if err := validateLegacyAgentDirectory(servicesPath, rootUID, rootGID, 0755); err != nil {
		return 0, err
	}

	paths := []string{
		filepath.Join(servicesPath, "agent-internal_service_server"),
		filepath.Join(servicesPath, "agent-internal_service_client"),
	}
	slots := make([]legacyAgentIdentitySlot, 0, len(paths))
	for _, path := range paths {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return 0, fmt.Errorf("inspect retired Agent PKI slot: %w", err)
		}
		slot, err := validateLegacyAgentIdentitySlot(path, rootUID, serviceGID)
		if err != nil {
			return 0, err
		}
		slots = append(slots, slot)
	}

	removed := 0
	for _, slot := range slots {
		for _, name := range slot.files {
			if err := os.Remove(filepath.Join(slot.path, name)); err != nil {
				return removed, fmt.Errorf("remove retired Agent PKI file %s: %w", name, err)
			}
		}
		directory, err := os.Open(slot.path)
		if err != nil {
			return removed, fmt.Errorf("open retired Agent PKI directory for sync: %w", err)
		}
		syncErr := directory.Sync()
		closeErr := directory.Close()
		if syncErr != nil {
			return removed, fmt.Errorf("sync retired Agent PKI directory: %w", syncErr)
		}
		if closeErr != nil {
			return removed, fmt.Errorf("close retired Agent PKI directory: %w", closeErr)
		}
		if err := os.Remove(slot.path); err != nil {
			return removed, fmt.Errorf("remove retired Agent PKI directory: %w", err)
		}
		parent, err := os.Open(servicesPath)
		if err != nil {
			return removed, fmt.Errorf("open protected services directory for sync: %w", err)
		}
		syncErr = parent.Sync()
		closeErr = parent.Close()
		if syncErr != nil {
			return removed, fmt.Errorf("sync protected services directory: %w", syncErr)
		}
		if closeErr != nil {
			return removed, fmt.Errorf("close protected services directory: %w", closeErr)
		}
		removed++
	}
	return removed, nil
}

// runRetireLegacyAgentConfig removes configuration and recovery state belonging
// to the retired Agent mTLS listener. It is idempotent and safe as ExecStartPre.
func runRetireLegacyAgentConfig(args []string) error {
	if os.Geteuid() != 0 {
		return errors.New("legacy Agent configuration retirement requires root privileges")
	}
	if len(args) > 1 || (len(args) == 1 && args[0] != "--pre-start") {
		return errors.New("usage: euryphos-pki retire-legacy-agent-config [--pre-start]")
	}
	environment, err := readProtectedMasterEnvironment()
	if err != nil {
		return err
	}
	cleaned, removedSettings, err := removeLegacyAgentMTLSEnvironment(environment)
	if err != nil {
		return err
	}
	if removedSettings > 0 {
		if err := writeProtectedMasterEnvironment(cleaned); err != nil {
			return fmt.Errorf("persist retired Agent environment cleanup: %w", err)
		}
	}
	removedJournal, err := removeLegacyAgentMTLSJournal()
	if err != nil {
		return err
	}
	removedDirectories := 0
	pkiRoot := "/etc/euryphos/pki"
	if _, err := os.Lstat(pkiRoot); err == nil {
		serviceGroup, err := user.LookupGroup("euryphos")
		if err != nil {
			return fmt.Errorf("look up Euryphos service group for legacy PKI cleanup: %w", err)
		}
		serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
		if err != nil {
			return errors.New("Euryphos service group has an invalid numeric ID")
		}
		removedDirectories, err = removeLegacyAgentMTLSIdentitySlots(pkiRoot, 0, 0, uint32(serviceGID))
		if err != nil {
			return fmt.Errorf("retire old Agent PKI identity slots: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect protected PKI root before Agent identity cleanup: %w", err)
	}
	state := "already_clean"
	if removedSettings > 0 || removedJournal || removedDirectories > 0 {
		state = "retired"
	}
	return json.NewEncoder(os.Stdout).Encode(legacyAgentConfigRetirementReceipt{
		Retired: true, Service: masterNATSActivationService,
		RemovedSettings: removedSettings, RemovedJournal: removedJournal,
		RemovedIdentityDirectories: removedDirectories, State: state,
	})
}
