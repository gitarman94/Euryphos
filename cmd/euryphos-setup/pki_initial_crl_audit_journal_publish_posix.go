//go:build !windows

package main

import (
	"fmt"
	"os"
)

func publishSetupPKIBootstrapCRLAuditJournal(tempPath, journalPath, directory string) error {
	if err := os.Rename(tempPath, journalPath); err != nil {
		return err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync initial-CRL audit journal directory: %w", err)
	}
	return nil
}
