package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestResolveSetupInstallerSourceCommit(t *testing.T) {
	ctx := context.Background()
	mainSHA := strings.Repeat("b", 40)
	pinnedSHA := strings.Repeat("A", 40)
	resolverCalls := 0
	resolver := func(got context.Context) (string, error) {
		resolverCalls++
		if got != ctx {
			t.Fatal("default source resolver received a different context")
		}
		return mainSHA, nil
	}

	got, err := resolveSetupInstallerSourceCommit(ctx, pinnedSHA, resolver)
	if err != nil {
		t.Fatalf("valid qualification source pin rejected: %v", err)
	}
	if got != strings.ToLower(pinnedSHA) {
		t.Fatalf("pinned installer source = %q, want %q", got, strings.ToLower(pinnedSHA))
	}
	if resolverCalls != 0 {
		t.Fatal("a pinned qualification build consulted moving main")
	}

	if _, err := resolveSetupInstallerSourceCommit(ctx, "not-a-full-commit", resolver); err == nil {
		t.Fatal("invalid qualification pin was accepted")
	}
	if resolverCalls != 0 {
		t.Fatal("an invalid qualification pin silently fell back to moving main")
	}

	got, err = resolveSetupInstallerSourceCommit(ctx, "", resolver)
	if err != nil {
		t.Fatalf("normal build did not resolve main: %v", err)
	}
	if got != mainSHA || resolverCalls != 1 {
		t.Fatalf("normal-build source = %q, resolver calls = %d; want %q and one call", got, resolverCalls, mainSHA)
	}

	failedResolver := func(context.Context) (string, error) {
		return "", errors.New("simulated GitHub outage")
	}
	if _, err := resolveSetupInstallerSourceCommit(ctx, "", failedResolver); err == nil {
		t.Fatal("normal build hid a main-source resolution error")
	}
}
