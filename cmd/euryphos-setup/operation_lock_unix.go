//go:build !windows

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

func acquireOperationJournalLock(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func releaseOperationJournalLock(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}
