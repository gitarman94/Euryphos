//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyAgentRetirementRejectsSpecialPermissionBits(t *testing.T) {
	for _, bit := range []os.FileMode{os.ModeSetuid, os.ModeSetgid, os.ModeSticky} {
		if !hasLegacyAgentSpecialModeBits(0600 | bit) {
			t.Fatalf("special permission bit %#v was accepted", bit)
		}
	}
	for _, mode := range []os.FileMode{0600, 0640, 0750, 0755} {
		if hasLegacyAgentSpecialModeBits(mode) {
			t.Fatalf("ordinary permission mode %#o was rejected", mode)
		}
	}
}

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


func createLegacyAgentPKISlotFixture(t *testing.T) (string, uint32, uint32, uint32) {
	t.Helper()
	base := t.TempDir()
	pkiRoot := filepath.Join(base, "pki")
	services := filepath.Join(pkiRoot, "services")
	for _, directory := range []string{pkiRoot, services} {
		if err := os.Mkdir(directory, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, slot := range []string{"agent-internal_service_server", "agent-internal_service_client"} {
		directory := filepath.Join(services, slot)
		if err := os.Mkdir(directory, 0750); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"tls.key", "tls.csr", "tls.crt"} {
			if err := os.WriteFile(filepath.Join(directory, name), []byte("legacy-"+name), 0640); err != nil {
				t.Fatal(err)
			}
		}
	}
	return pkiRoot, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid())
}

func TestRemoveLegacyAgentMTLSIdentitySlotsRemovesOnlyKnownProtectedFiles(t *testing.T) {
	pkiRoot, rootUID, rootGID, serviceGID := createLegacyAgentPKISlotFixture(t)
	removed, err := removeLegacyAgentMTLSIdentitySlots(pkiRoot, rootUID, rootGID, serviceGID)
	if err != nil {
		t.Fatalf("remove known Agent PKI slots: %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed identity directories=%d, want 2", removed)
	}
	for _, slot := range []string{"agent-internal_service_server", "agent-internal_service_client"} {
		path := filepath.Join(pkiRoot, "services", slot)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("legacy slot %s still exists or could not be inspected: %v", slot, err)
		}
	}
	removed, err = removeLegacyAgentMTLSIdentitySlots(pkiRoot, rootUID, rootGID, serviceGID)
	if err != nil || removed != 0 {
		t.Fatalf("second retirement should be idempotent: removed=%d err=%v", removed, err)
	}
}

func TestRemoveLegacyAgentMTLSIdentitySlotsPrevalidatesBeforeDeleting(t *testing.T) {
	for _, test := range []struct {
		name string
		mutate func(t *testing.T, slot string)
	}{
		{
			name: "unexpected entry",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(slot, "unexpected.key"), []byte("must remain"), 0640); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "symlink",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Remove(filepath.Join(slot, "tls.csr")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("tls.key", filepath.Join(slot, "tls.csr")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "wrong file mode",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Chmod(filepath.Join(slot, "tls.key"), 0600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "wrong directory mode",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Chmod(slot, 0700); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "setuid file bit",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Chmod(filepath.Join(slot, "tls.key"), os.ModeSetuid|0640); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "setgid directory bit",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Chmod(slot, os.ModeSetgid|0750); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "sticky directory bit",
			mutate: func(t *testing.T, slot string) {
				t.Helper()
				if err := os.Chmod(slot, os.ModeSticky|0750); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			pkiRoot, rootUID, rootGID, serviceGID := createLegacyAgentPKISlotFixture(t)
			first := filepath.Join(pkiRoot, "services", "agent-internal_service_server")
			second := filepath.Join(pkiRoot, "services", "agent-internal_service_client")
			test.mutate(t, second)
			if removed, err := removeLegacyAgentMTLSIdentitySlots(pkiRoot, rootUID, rootGID, serviceGID); err == nil || removed != 0 {
				t.Fatalf("unsafe legacy slot layout was removed: removed=%d err=%v", removed, err)
			}
			if _, err := os.Lstat(first); err != nil {
				t.Fatalf("valid first slot was deleted before second-slot validation: %v", err)
			}
			if _, err := os.Stat(filepath.Join(first, "tls.key")); err != nil {
				t.Fatalf("first slot key was deleted before full prevalidation: %v", err)
			}
		})
	}
}

func TestRemoveLegacyAgentMTLSIdentitySlotsRejectsUnsafeParents(t *testing.T) {
	base := t.TempDir()
	actual := filepath.Join(base, "actual")
	if err := os.Mkdir(actual, 0755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "pki-link")
	if err := os.Symlink(actual, link); err != nil {
		t.Fatal(err)
	}
	if removed, err := removeLegacyAgentMTLSIdentitySlots(link, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid())); err == nil || removed != 0 {
		t.Fatalf("symlinked PKI root was accepted: removed=%d err=%v", removed, err)
	}
}

func TestRetireLegacyAgentMTLSJournalPathIsDedicated(t *testing.T) {
	if legacyAgentMTLSActivationJournalPath != "/etc/euryphos/agent-mtls-activation.pending" {
		t.Fatalf("unexpected legacy journal path: %q", legacyAgentMTLSActivationJournalPath)
	}
}
