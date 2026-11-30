package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestKnownHostCallbackCapturesOnlyVerifiedFingerprint(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create host signer: %v", err)
	}
	host := "[server.example.test]:2222"
	path := filepath.Join(t.TempDir(), "known_hosts")
	line := knownhosts.Line([]string{host}, signer.PublicKey()) + "\n"
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}

	app := &setupApp{knownHostsPath: path}
	callback, verifiedFingerprint := app.knownHostCallback()
	if err := callback(host, &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 2222}, signer.PublicKey()); err != nil {
		t.Fatalf("verify recorded host key: %v", err)
	}
	if got, want := *verifiedFingerprint, ssh.FingerprintSHA256(signer.PublicKey()); got != want {
		t.Fatalf("verified fingerprint = %q, want %q", got, want)
	}

	_, changedPrivateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate changed host key: %v", err)
	}
	changedSigner, err := ssh.NewSignerFromKey(changedPrivateKey)
	if err != nil {
		t.Fatalf("create changed host signer: %v", err)
	}
	changedCallback, changedFingerprint := app.knownHostCallback()
	if err := changedCallback(host, &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 2222}, changedSigner.PublicKey()); err == nil {
		t.Fatal("changed host key must be rejected")
	}
	if *changedFingerprint != "" {
		t.Fatal("untrusted host key must not be captured as a verified fingerprint")
	}
}
