//go:build linux

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRemoveLegacyAgentMTLSEnvironmentPreservesOtherSettings(t *testing.T) {
	original := []byte("# operator comment\r\nEURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\r\n" +
		"EURYPHOS_AGENT_MTLS_ENABLED=true\r\nEURYPHOS_NATS_ENABLED=true\r\n" +
		"EURYPHOS_AGENT_MTLS_LISTEN=:8443\r\nEURYPHOS_AGENT_MTLS_NODE_ID=api-01\r\n" +
		"EURYPHOS_AGENT_MTLS_ENABLED=false\r\n")
	cleaned, removed, err := removeLegacyAgentMTLSEnvironment(original)
	if err != nil {
		t.Fatalf("remove retired Agent settings: %v", err)
	}
	if removed != 4 {
		t.Fatalf("removed settings=%d, want 4", removed)
	}
	for _, retired := range []string{
		"EURYPHOS_AGENT_MTLS_ENABLED=", "EURYPHOS_AGENT_MTLS_LISTEN=",
		"EURYPHOS_AGENT_MTLS_NODE_ID=",
	} {
		if bytes.Contains(cleaned, []byte(retired)) {
			t.Fatalf("retired setting %q remains in cleaned environment", retired)
		}
	}
	for _, preserved := range [][]byte{
		[]byte("# operator comment\r\n"),
		[]byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\r\n"),
		[]byte("EURYPHOS_NATS_ENABLED=true\r\n"),
	} {
		if !bytes.Contains(cleaned, preserved) {
			t.Fatalf("unrelated environment entry was not preserved: %q", preserved)
		}
	}
	if !bytes.HasSuffix(cleaned, []byte("\r\n")) {
		t.Fatal("cleanup did not preserve the original CRLF line endings")
	}
}

func TestRemoveLegacyAgentMTLSEnvironmentIsIdempotent(t *testing.T) {
	original := []byte("EURYPHOS_DB_PATH=/var/lib/euryphos/euryphos.db\nEURYPHOS_NATS_ENABLED=false\n")
	cleaned, removed, err := removeLegacyAgentMTLSEnvironment(original)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 || !bytes.Equal(cleaned, original) {
		t.Fatalf("clean environment changed: removed=%d value=%q", removed, cleaned)
	}
}

func TestRemoveLegacyAgentMTLSEnvironmentRejectsEmptyResult(t *testing.T) {
	if _, _, err := removeLegacyAgentMTLSEnvironment([]byte("EURYPHOS_AGENT_MTLS_ENABLED=true\n")); err == nil ||
		!strings.Contains(err.Error(), "empty Euryphos environment") {
		t.Fatalf("removing the only environment entry did not fail safely: %v", err)
	}
}

func TestRetireLegacyAgentMTLSJournalPathIsDedicated(t *testing.T) {
	if legacyAgentMTLSActivationJournalPath != "/etc/euryphos/agent-mtls-activation.pending" {
		t.Fatalf("unexpected legacy journal path: %q", legacyAgentMTLSActivationJournalPath)
	}
}
