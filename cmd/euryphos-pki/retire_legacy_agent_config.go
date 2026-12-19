//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

const (
	legacyAgentMTLSActivationJournalPath = "/etc/euryphos/agent-mtls-activation.pending"
	legacyAgentMTLSJournalMaxBytes        = 2 << 20
	legacyAgentMTLSEnvironmentPrefix      = "EURYPHOS_AGENT_MTLS_"
)

type legacyAgentConfigRetirementReceipt struct {
	Retired         bool   `json:"retired"`
	Service         string `json:"service"`
	RemovedSettings int    `json:"removed_settings"`
	RemovedJournal  bool   `json:"removed_journal"`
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
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 ||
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
	state := "already_clean"
	if removedSettings > 0 || removedJournal {
		state = "retired"
	}
	return json.NewEncoder(os.Stdout).Encode(legacyAgentConfigRetirementReceipt{
		Retired: true, Service: masterNATSActivationService,
		RemovedSettings: removedSettings, RemovedJournal: removedJournal, State: state,
	})
}
