//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestDecodeRequestRejectsUnknownAndTrailingJSON(t *testing.T) {
	valid := []byte(`{"identity":{"purpose":"browser_https","service":"master","dns_names":["console.example.test"]}}`)
	if _, err := decodeRequest(bytes.NewReader(valid)); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	unknown := []byte(`{"identity":{"purpose":"browser_https","service":"master","dns_names":["console.example.test"]},"path":"/tmp/key"}`)
	if _, err := decodeRequest(bytes.NewReader(unknown)); err == nil {
		t.Fatal("unknown path field was accepted")
	}
	trailing := append(append([]byte(nil), valid...), []byte(`{"identity":{}}`)...)
	if _, err := decodeRequest(bytes.NewReader(trailing)); err == nil {
		t.Fatal("trailing JSON object was accepted")
	}
}

func TestOfflineRootExportWritesEncryptedKeyOnly(t *testing.T) {
	root, err := pki.GenerateRootCA(testTime())
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, "test-only-long-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	defer zero(encrypted)
	output := filepath.Join(t.TempDir(), "root-material")
	if err := writeOfflineRootFiles(output, root.CertificatePEM, encrypted); err != nil {
		t.Fatal(err)
	}
	keyExport, err := os.ReadFile(filepath.Join(output, "root-ca.key.age"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(keyExport, []byte("PRIVATE KEY")) {
		t.Fatal("offline root key export is not encrypted")
	}
	cert, err := os.ReadFile(filepath.Join(output, "root-ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cert, root.CertificatePEM) {
		t.Fatal("public root certificate changed during export")
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("offline root directory mode = %04o, want 0700", info.Mode().Perm())
	}
}

func TestReadBoundedFileRejectsSymlinks(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readBoundedFile(link, 1024); err == nil {
		t.Fatal("symlinked input file was accepted")
	}
}

func TestOfflineRootExportRefusesExistingDirectory(t *testing.T) {
	output := filepath.Join(t.TempDir(), "already-exists")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeOfflineRootFiles(output, []byte("certificate"), []byte("encrypted")); err == nil {
		t.Fatal("existing offline root output directory was accepted")
	}
}

func TestEnsureNoSymlinkPathRejectsSymlink(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := ensureNoSymlinkPath(link); err == nil {
		t.Fatal("symlinked output path was accepted")
	}
}

func TestRunRejectsUnknownCommand(t *testing.T) {
	if err := run([]string{"run-arbitrary-shell"}); err == nil {
		t.Fatal("unknown helper command was accepted")
	}
}

func testTime() time.Time {
	return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
}

func TestIdentityJSONRequestDoesNotAcceptArbitraryPath(t *testing.T) {
	request := helperRequest{Identity: pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeRequest(bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
}
