package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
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


// startTestSSHServer starts a local SSH server with an explicit KEX allowlist.
func startTestSSHServer(t *testing.T, keyExchanges []string) (string, ssh.HostKeyCallback) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for SSH test server: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate SSH test host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create SSH test host signer: %v", err)
	}
	serverConfig := &ssh.ServerConfig{
		NoClientAuth: true,
		Config:       ssh.Config{KeyExchanges: append([]string(nil), keyExchanges...)},
	}
	serverConfig.AddHostKey(signer)

	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		serverConn, channels, requests, handshakeErr := ssh.NewServerConn(conn, serverConfig)
		if handshakeErr != nil {
			_ = conn.Close()
			return
		}
		go ssh.DiscardRequests(requests)
		go func() {
			for channel := range channels {
				_ = channel.Reject(ssh.UnknownChannelType, "test server does not provide session channels")
			}
		}()
		_ = serverConn.Wait()
	}()

	return listener.Addr().String(), ssh.FixedHostKey(signer.PublicKey())
}

func TestDialSSHRequiresAndRecordsHybridKeyExchange(t *testing.T) {
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeMLKEM768X25519})
	client, negotiated, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		HostKeyCallback: hostKeyCallback,
	})
	if err != nil {
		t.Fatalf("connect to hybrid-only SSH peer: %v", err)
	}
	defer client.Close()

	if negotiated.KeyExchange != ssh.KeyExchangeMLKEM768X25519 {
		t.Fatalf("negotiated SSH KEX = %q, want %q", negotiated.KeyExchange, ssh.KeyExchangeMLKEM768X25519)
	}
	if negotiated.HostKey != ssh.KeyAlgoED25519 {
		t.Fatalf("negotiated SSH host key = %q, want %q", negotiated.HostKey, ssh.KeyAlgoED25519)
	}
	if negotiated.Read.Cipher == "" || negotiated.Write.Cipher == "" {
		t.Fatalf("negotiated SSH ciphers were not reported: %+v", negotiated)
	}

	state := targetState{}
	applySSHNegotiatedAlgorithms(&state, negotiated)
	if state.SSHKeyExchange != ssh.KeyExchangeMLKEM768X25519 ||
		state.SSHHostKeyAlgorithm != ssh.KeyAlgoED25519 ||
		state.SSHClientToServerCipher != negotiated.Write.Cipher ||
		state.SSHServerToClientCipher != negotiated.Read.Cipher {
		t.Fatalf("SSH algorithm evidence was not copied into target state: %+v", state)
	}
}

func TestDialSSHRejectsClassicalOnlyPeer(t *testing.T) {
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeCurve25519})
	client, _, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		HostKeyCallback: hostKeyCallback,
	})
	if err == nil {
		if client != nil {
			_ = client.Close()
		}
		t.Fatal("classical-only SSH peer must be rejected; no KEX downgrade is permitted")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "key exchange") {
		t.Fatalf("classical-only peer failed for an unexpected reason: %v", err)
	}
}

func TestHybridSSHClientConfigOverridesClassicalFallbackWithoutMutatingCaller(t *testing.T) {
	original := &ssh.ClientConfig{Config: ssh.Config{
		KeyExchanges: []string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeMLKEM768X25519},
	}}
	strict, err := hybridSSHClientConfig(original)
	if err != nil {
		t.Fatalf("build strict hybrid SSH configuration: %v", err)
	}
	if len(strict.Config.KeyExchanges) != 1 || strict.Config.KeyExchanges[0] != ssh.KeyExchangeMLKEM768X25519 {
		t.Fatalf("strict SSH KEX allowlist = %v", strict.Config.KeyExchanges)
	}
	if len(original.Config.KeyExchanges) != 2 || original.Config.KeyExchanges[0] != ssh.KeyExchangeCurve25519 {
		t.Fatalf("helper mutated caller's SSH configuration: %v", original.Config.KeyExchanges)
	}
}
