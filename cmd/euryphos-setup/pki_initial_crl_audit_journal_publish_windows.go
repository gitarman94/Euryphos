//go:build windows

package main

import "golang.org/x/sys/windows"

func publishSetupPKIBootstrapCRLAuditJournal(tempPath, journalPath, _ string) error {
	from, err := windows.UTF16PtrFromString(tempPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(journalPath)
	if err != nil {
		return err
	}
	// os.Rename on Windows uses MOVEFILE_REPLACE_EXISTING without
	// MOVEFILE_WRITE_THROUGH. The journal requires a durable process-restart
	// boundary, so request write-through explicitly after the temp file is
	// flushed and closed.
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
