//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nkeys"
)

func TestShouldKickNATSAuthenticatedSessionRequiresExactBrokerGeneration(t *testing.T) {
	first, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Wipe()
	firstID, err := first.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	defer second.Wipe()
	secondID, err := second.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if !shouldKickNATSAuthenticatedSession(firstID, firstID) {
		t.Fatal("matching broker process ID and connection record were rejected")
	}
	if shouldKickNATSAuthenticatedSession(secondID, firstID) {
		t.Fatal("stale connection ID from a previous broker process was eligible for KICK")
	}
	if shouldKickNATSAuthenticatedSession("invalid", firstID) ||
		shouldKickNATSAuthenticatedSession(firstID, "invalid") {
		t.Fatal("invalid broker identity was eligible for KICK")
	}
}

func TestWatchProtectedNATSCRLDirectoryDetectsAtomicReplacement(t *testing.T) {
	directory := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var reconciliations atomic.Int32
	if err := watchProtectedNATSCRLDirectory(ctx, directory, func(context.Context) error {
		reconciliations.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("start protected CRL directory watcher: %v", err)
	}
	if got := reconciliations.Load(); got != 1 {
		t.Fatalf("initial reconciliation count = %d, want 1", got)
	}

	temporary := filepath.Join(directory, ".intermediate.crl.pem.new")
	target := filepath.Join(directory, "intermediate.crl.pem")
	if err := os.WriteFile(temporary, []byte("verified-test-payload"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temporary, target); err != nil {
		t.Fatal(err)
	}

	deadline := time.NewTimer(1500 * time.Millisecond)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for reconciliations.Load() < 2 {
		select {
		case <-deadline.C:
			t.Fatal("atomic CRL replacement did not trigger a reconciliation")
		case <-ticker.C:
		}
	}
}

func TestWatchProtectedNATSCRLDirectoryRejectsSymlink(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := watchProtectedNATSCRLDirectory(context.Background(), link, func(context.Context) error {
		return nil
	}); err == nil {
		t.Fatal("CRL watcher accepted a symbolic-link directory")
	}
}
