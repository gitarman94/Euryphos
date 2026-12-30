package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestParseTargetInspectionFactsStripsMarkerDelimiter(t *testing.T) {
	output := strings.Join([]string{
		"__EURYPHOS_UID__=1000",
		"__EURYPHOS_SUDO_UID__=0",
		"__EURYPHOS_PLATFORM_ID__=debian",
		"__EURYPHOS_PLATFORM_VERSION__=13",
		"__EURYPHOS_SYSTEMD__=/usr/bin/systemctl",
		"__EURYPHOS_APT__=/usr/bin/apt-get",
		"__EURYPHOS_DNF__=",
		"__EURYPHOS_SELINUX_MODE__=unavailable",
		"__EURYPHOS_EXISTING__=no",
	}, "\n")

	got := parseTargetInspectionFacts(output)
	if got.UID != "1000" || got.SudoUID != "0" ||
		got.Distribution != "debian" || got.Version != "13" ||
		got.SystemdPath != "/usr/bin/systemctl" || got.APTPath != "/usr/bin/apt-get" ||
		got.DNFPath != "" || got.SELinuxMode != "unavailable" ||
		got.ExistingInstallation != "no" {
		t.Fatalf("target inspection markers were not parsed as exact values: %+v", got)
	}
}

type timeoutTestCloser struct {
	closed bool
}

func (c *timeoutTestCloser) Close() error {
	c.closed = true
	return nil
}

func TestMarkTargetDisconnectedOnTimeoutRetainsVerifiedIdentity(t *testing.T) {
	closer := &timeoutTestCloser{}
	target := &targetConnection{
		authCloser: closer,
		state: targetState{
			Host: "server.example.test", Port: 2222, Username: "euryphos",
			Fingerprint: "SHA256:verified-target", Connected: true,
		},
	}
	app := &setupApp{target: target}
	app.markTargetDisconnectedOnTimeout(target, errRemoteCommandTimeout)

	if target.state.Connected {
		t.Fatal("timed-out SSH target must be marked disconnected")
	}
	if target.state.Host != "server.example.test" || target.state.Port != 2222 ||
		target.state.Username != "euryphos" || target.state.Fingerprint != "SHA256:verified-target" {
		t.Fatalf("timeout must retain the exact verified target identity: %+v", target.state)
	}
	if !closer.closed || target.authCloser != nil {
		t.Fatal("timeout must close and clear Setup controller SSH authentication resources")
	}
}

func TestMarkTargetDisconnectedOnTimeoutDoesNotMutateReplacedTarget(t *testing.T) {
	staleCloser := &timeoutTestCloser{}
	stale := &targetConnection{
		authCloser: staleCloser,
		state: targetState{Host: "old.example.test", Port: 22, Fingerprint: "SHA256:old", Connected: true},
	}
	current := &targetConnection{state: targetState{Host: "new.example.test", Port: 22, Connected: true}}
	app := &setupApp{target: current}
	app.markTargetDisconnectedOnTimeout(stale, errRemoteCommandTimeout)

	if !stale.state.Connected || staleCloser.closed || stale.authCloser == nil {
		t.Fatal("timeout from a replaced target must not mutate or close stale target resources")
	}
	if !current.state.Connected || current.state.Host != "new.example.test" {
		t.Fatal("timeout from a replaced target must not mutate the current target")
	}
}

func TestRemoteOutputWithTimeoutClosesStalledSSHSession(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate test SSH host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create test SSH host signer: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for stalled SSH test server: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(hostSigner)
	serverSessionClosed := make(chan struct{})
	serverErrors := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErrors <- acceptErr
			return
		}
		serverConn, channels, requests, handshakeErr := ssh.NewServerConn(conn, serverConfig)
		if handshakeErr != nil {
			serverErrors <- handshakeErr
			_ = conn.Close()
			return
		}
		go ssh.DiscardRequests(requests)
		for newChannel := range channels {
			if newChannel.ChannelType() != "session" {
				_ = newChannel.Reject(ssh.UnknownChannelType, "session channels only")
				continue
			}
			channel, channelRequests, acceptChannelErr := newChannel.Accept()
			if acceptChannelErr != nil {
				serverErrors <- acceptChannelErr
				continue
			}
			go func() {
				defer channel.Close()
				for request := range channelRequests {
					// Accept exec but deliberately never send exit-status or
					// close the channel. This models a stalled remote NSS call.
					if request.Type == "exec" {
						_ = request.Reply(true, nil)
					} else {
						_ = request.Reply(false, nil)
					}
				}
				close(serverSessionClosed)
			}()
		}
		_ = serverConn.Wait()
	}()

	rawConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("connect to stalled SSH test server: %v", err)
	}
	clientConn, channels, requests, err := ssh.NewClientConn(rawConn, listener.Addr().String(), &ssh.ClientConfig{
		User:            "setup-timeout-test",
		HostKeyCallback: ssh.FixedHostKey(hostSigner.PublicKey()),
	})
	if err != nil {
		t.Fatalf("establish test SSH client: %v", err)
	}
	client := ssh.NewClient(clientConn, channels, requests)
	t.Cleanup(func() { _ = client.Close() })

	authCloser := &timeoutTestCloser{}
	target := &targetConnection{
		client: client,
		authCloser: authCloser,
		state: targetState{
			Host: "server.example.test", Port: 22, Username: "root",
			Fingerprint: "SHA256:verified-target", Connected: true,
		},
	}
	app := &setupApp{target: target}
	started := time.Now()
	_, err = app.inspectInitialInstallArtifactsWithTimeout(target, 50*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out after 50ms") {
		t.Fatalf("stalled first-install artifact inspection error = %v, want timeout", err)
	}
	if target.state.Connected {
		t.Fatal("Setup must not present the timed-out SSH connection as connected")
	}
	if target.state.Fingerprint != "SHA256:verified-target" || app.target != target {
		t.Fatal("timeout must retain the original verified target identity for safe reconnect")
	}
	if !authCloser.closed || target.authCloser != nil {
		t.Fatal("timeout must release and clear Setup controller SSH authentication resources")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("remote command timeout took %s; expected prompt cancellation", elapsed)
	}
	select {
	case <-serverSessionClosed:
	case serverErr := <-serverErrors:
		t.Fatalf("SSH test server failed before session cancellation: %v", serverErr)
	case <-time.After(2 * time.Second):
		t.Fatal("timed-out remote command did not close its SSH session")
	}
}

func TestRemoteOutputWithDeadlineRejectsOversizedInspectionOutput(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate test SSH host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create test SSH host signer: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for oversized-output SSH test server: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(hostSigner)
	serverErrors := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverErrors <- acceptErr
			return
		}
		serverConn, channels, requests, handshakeErr := ssh.NewServerConn(conn, serverConfig)
		if handshakeErr != nil {
			serverErrors <- handshakeErr
			_ = conn.Close()
			return
		}
		go ssh.DiscardRequests(requests)
		for newChannel := range channels {
			channel, channelRequests, acceptErr := newChannel.Accept()
			if acceptErr != nil {
				serverErrors <- acceptErr
				continue
			}
			go func() {
				defer channel.Close()
				for request := range channelRequests {
					if request.Type != "exec" {
						_ = request.Reply(false, nil)
						continue
					}
					if replyErr := request.Reply(true, nil); replyErr != nil {
						serverErrors <- replyErr
						return
					}
					if _, writeErr := channel.Write([]byte(strings.Repeat("X", 4096))); writeErr != nil {
						serverErrors <- writeErr
						return
					}
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
					return
				}
			}()
		}
		_ = serverConn.Wait()
	}()

	rawConn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("connect to oversized-output SSH test server: %v", err)
	}
	clientConn, channels, requests, err := ssh.NewClientConn(rawConn, listener.Addr().String(), &ssh.ClientConfig{
		User:            "setup-output-limit-test",
		HostKeyCallback: ssh.FixedHostKey(hostSigner.PublicKey()),
	})
	if err != nil {
		t.Fatalf("establish test SSH client: %v", err)
	}
	client := ssh.NewClient(clientConn, channels, requests)
	t.Cleanup(func() { _ = client.Close() })

	_, err = remoteOutputWithDeadline(client, "emit oversized inspection output", time.Second, 64)
	if err == nil || !strings.Contains(err.Error(), "exceeded its output limit") {
		t.Fatalf("oversized remote inspection result error = %v, want output-limit error", err)
	}
	select {
	case serverErr := <-serverErrors:
		t.Fatalf("SSH test server failed: %v", serverErr)
	default:
	}
}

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


// generateCompositeSSHSigner creates the hybrid ML-DSA-44 + Ed25519 key
// used by OpenSSH 10.6-compatible host and user authentication tests.
func generateCompositeSSHSigner(t *testing.T) ssh.Signer {
	t.Helper()
	key, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatalf("generate composite SSH key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatalf("create composite SSH signer: %v", err)
	}
	return signer
}

// startTestSSHServer starts a local SSH server with explicit KEX, host-key and
// optional public-key authentication policy.
func startTestSSHServer(t *testing.T, keyExchanges []string, hostSigner ssh.Signer, acceptedUserKey ssh.PublicKey) (string, ssh.HostKeyCallback) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for SSH test server: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	serverConfig := &ssh.ServerConfig{
		Config: ssh.Config{KeyExchanges: append([]string(nil), keyExchanges...)},
	}
	if acceptedUserKey == nil {
		serverConfig.NoClientAuth = true
	} else {
		serverConfig.PublicKeyAuthAlgorithms = []string{ssh.KeyAlgoMLDSA44Ed25519}
		serverConfig.PublicKeyCallback = func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if key.Type() != ssh.KeyAlgoMLDSA44Ed25519 {
				return nil, errors.New("only hybrid composite SSH public keys are accepted")
			}
			if !bytes.Equal(key.Marshal(), acceptedUserKey.Marshal()) {
				return nil, errors.New("SSH public key does not match the allowed test identity")
			}
			return &ssh.Permissions{}, nil
		}
	}
	serverConfig.AddHostKey(hostSigner)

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

	return listener.Addr().String(), ssh.FixedHostKey(hostSigner.PublicKey())
}

func TestDialSSHRequiresHybridKEXAndCompositeSignatures(t *testing.T) {
	hostSigner := generateCompositeSSHSigner(t)
	userSigner := generateCompositeSSHSigner(t)
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeMLKEM768X25519}, hostSigner, userSigner.PublicKey())
	client, negotiated, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		Auth: []ssh.AuthMethod{ssh.PublicKeys(userSigner)},
		HostKeyCallback: hostKeyCallback,
	})
	if err != nil {
		t.Fatalf("connect using hybrid SSH KEX and composite signatures: %v", err)
	}
	defer client.Close()

	if negotiated.KeyExchange != ssh.KeyExchangeMLKEM768X25519 {
		t.Fatalf("negotiated SSH KEX = %q, want %q", negotiated.KeyExchange, ssh.KeyExchangeMLKEM768X25519)
	}
	if negotiated.HostKey != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("negotiated SSH host signature = %q, want %q", negotiated.HostKey, ssh.KeyAlgoMLDSA44Ed25519)
	}
	if negotiated.Read.Cipher == "" || negotiated.Write.Cipher == "" {
		t.Fatalf("negotiated SSH ciphers were not reported: %+v", negotiated)
	}

	state := targetState{}
	applySSHNegotiatedAlgorithms(&state, negotiated)
	applySSHUserAuthentication(&state, "ssh_certificate")
	if state.SSHKeyExchange != ssh.KeyExchangeMLKEM768X25519 ||
		state.SSHHostKeyAlgorithm != ssh.KeyAlgoMLDSA44Ed25519 ||
		state.SSHUserAuthAlgorithm != ssh.KeyAlgoMLDSA44Ed25519 ||
		state.SSHUserAuthMethod != "publickey" ||
		state.SSHClientToServerCipher != negotiated.Write.Cipher ||
		state.SSHServerToClientCipher != negotiated.Read.Cipher {
		t.Fatalf("SSH algorithm evidence was not copied into target state: %+v", state)
	}
}

func TestDialSSHRejectsClassicalOnlyKeyExchange(t *testing.T) {
	hostSigner := generateCompositeSSHSigner(t)
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeCurve25519}, hostSigner, nil)
	client, _, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		HostKeyCallback: hostKeyCallback,
	})
	if err == nil {
		if client != nil {
			_ = client.Close()
		}
		t.Fatal("classical-only SSH KEX peer must be rejected; no downgrade is permitted")
	}
}

func TestDialSSHRejectsClassicalHostSignature(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate classical test host key: %v", err)
	}
	classicalSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create classical test host signer: %v", err)
	}
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeMLKEM768X25519}, classicalSigner, nil)
	client, _, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		HostKeyCallback: hostKeyCallback,
	})
	if err == nil {
		if client != nil {
			_ = client.Close()
		}
		t.Fatal("classical SSH host signature must be rejected")
	}
}

func TestDialSSHRejectsClassicalPublicKeyAuthentication(t *testing.T) {
	hostSigner := generateCompositeSSHSigner(t)
	allowedUserSigner := generateCompositeSSHSigner(t)
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate classical test user key: %v", err)
	}
	classicalUserSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create classical test user signer: %v", err)
	}
	address, hostKeyCallback := startTestSSHServer(t, []string{ssh.KeyExchangeMLKEM768X25519}, hostSigner, allowedUserSigner.PublicKey())
	client, _, err := dialSSH(address, &ssh.ClientConfig{
		User: "euryphos-test",
		Auth: []ssh.AuthMethod{ssh.PublicKeys(classicalUserSigner)},
		HostKeyCallback: hostKeyCallback,
	})
	if err == nil {
		if client != nil {
			_ = client.Close()
		}
		t.Fatal("classical SSH user-auth signature must be rejected")
	}
	}

// TestOpenSSH10PQCInterop exercises the actual Setup SSH client against an
// OpenSSH 10.6+ daemon. CI supplies a pinned, checksum-verified OpenSSH build;
// ordinary local runs skip this test unless the explicit fixture is configured.
func TestOpenSSH10PQCInterop(t *testing.T) {
	address := os.Getenv("EURY_OPENSSH_PQC_ADDR")
	if address == "" {
		t.Skip("OpenSSH 10.6+ interoperability fixture is not configured")
	}
	username := os.Getenv("EURY_OPENSSH_PQC_USER")
	privateKeyPath := os.Getenv("EURY_OPENSSH_PQC_PRIVATE_KEY")
	certificatePath := os.Getenv("EURY_OPENSSH_PQC_USER_CERT")
	userCAPath := os.Getenv("EURY_OPENSSH_PQC_USER_CA")
	knownHostsPath := os.Getenv("EURY_OPENSSH_PQC_KNOWN_HOSTS")
	if username == "" || privateKeyPath == "" || certificatePath == "" || userCAPath == "" || knownHostsPath == "" {
		t.Fatal("OpenSSH certificate interoperability fixture is incomplete")
	}

	keyBytes, err := os.ReadFile(privateKeyPath)
	if err != nil {
		t.Fatalf("read OpenSSH composite user key: %v", err)
	}
	signer, err := ssh.ParsePrivateKey(keyBytes)
	wipe(keyBytes)
	if err != nil {
		t.Fatalf("parse OpenSSH composite user key: %v", err)
	}
	if got := signer.PublicKey().Type(); got != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("OpenSSH user key type = %q, want %q", got, ssh.KeyAlgoMLDSA44Ed25519)
	}
	certificateBytes, err := os.ReadFile(certificatePath)
	if err != nil {
		t.Fatalf("read signed OpenSSH composite user certificate: %v", err)
	}
	userCABytes, err := os.ReadFile(userCAPath)
	if err != nil {
		t.Fatalf("read trusted SSH User CA public key: %v", err)
	}
	auth, authCloser, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: username,
		UserCertificate: string(certificateBytes),
		UserCAKey: string(userCABytes),
	}, signer)
	if authCloser != nil {
		defer authCloser.Close()
	}
	if err != nil {
		t.Fatalf("validate Setup controller's short-lived composite SSH user certificate: %v", err)
	}

	hostKeyCallback, err := knownhosts.New(knownHostsPath)
	if err != nil {
		t.Fatalf("load OpenSSH composite host key: %v", err)
	}
	client, negotiated, err := dialSSH(address, &ssh.ClientConfig{
		User: username,
		Auth: auth,
		HostKeyCallback: hostKeyCallback,
		Timeout: 15 * time.Second,
	})
	if err != nil {
		t.Fatalf("connect to OpenSSH 10.6+ with hybrid KEX and a composite SSH user certificate: %v", err)
	}
	defer client.Close()

	if negotiated.KeyExchange != ssh.KeyExchangeMLKEM768X25519 {
		t.Fatalf("OpenSSH negotiated KEX = %q, want %q", negotiated.KeyExchange, ssh.KeyExchangeMLKEM768X25519)
	}
	if negotiated.HostKey != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("OpenSSH negotiated host signature = %q, want %q", negotiated.HostKey, ssh.KeyAlgoMLDSA44Ed25519)
	}
	if negotiated.Write.Cipher == "" || negotiated.Read.Cipher == "" {
		t.Fatalf("OpenSSH negotiated an empty cipher: client-to-server=%q server-to-client=%q", negotiated.Write.Cipher, negotiated.Read.Cipher)
	}
	t.Logf("negotiated SSH transport: kex=%s host_signature=%s client_to_server_cipher=%s client_to_server_mac=%q server_to_client_cipher=%s server_to_client_mac=%q",
		negotiated.KeyExchange, negotiated.HostKey,
		negotiated.Write.Cipher, negotiated.Write.MAC,
		negotiated.Read.Cipher, negotiated.Read.MAC)

	session, err := client.NewSession()
	if err != nil {
		t.Fatalf("open authenticated OpenSSH session: %v", err)
	}
	defer session.Close()
	if err := session.Run("true"); err != nil {
		t.Fatalf("run authenticated OpenSSH command: %v", err)
	}
	t.Logf("OpenSSH accepted Setup's short-lived composite SSH user certificate: signature_algorithm=%s; authenticated command=true", signer.PublicKey().Type())
}

func writeSSHPrivateKeyFixture(t *testing.T, key any) string {
	t.Helper()
	block, err := ssh.MarshalPrivateKey(key, "euryphos-test")
	if err != nil {
		t.Fatalf("marshal SSH private-key fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "id_test")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatalf("write SSH private-key fixture: %v", err)
	}
	return path
}

func makeSSHUserCertificateFixture(t *testing.T, principal string, validBefore uint64, permissionOverrides ...ssh.Permissions) (ssh.Signer, string, string) {
	t.Helper()
	privateKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatalf("generate composite user key: %v", err)
	}
	userSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create composite user signer: %v", err)
	}
	caKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatalf("generate composite SSH user CA: %v", err)
	}
	caSigner, err := ssh.NewSignerFromKey(caKey)
	if err != nil {
		t.Fatalf("create composite SSH user CA signer: %v", err)
	}
	permissions := ssh.Permissions{}
	if len(permissionOverrides) > 0 {
		permissions = permissionOverrides[0]
	}
	certificate := &ssh.Certificate{
		Key: userSigner.PublicKey(),
		Serial: 1,
		CertType: ssh.UserCert,
		KeyId: "euryphos-setup-controller",
		ValidPrincipals: []string{principal},
		ValidAfter: uint64(time.Now().Add(-time.Minute).Unix()),
		ValidBefore: validBefore,
		Permissions: permissions,
	}
	if err := certificate.SignCert(rand.Reader, caSigner); err != nil {
		t.Fatalf("sign SSH user certificate: %v", err)
	}
	return userSigner,
		string(ssh.MarshalAuthorizedKey(certificate)),
		string(ssh.MarshalAuthorizedKey(caSigner.PublicKey()))
}

func TestControllerSSHSignerIsStableAndProcessScoped(t *testing.T) {
	app := &setupApp{}
	first, err := app.controllerSSHSigner()
	if err != nil {
		t.Fatalf("create controller SSH signer: %v", err)
	}
	second, err := app.controllerSSHSigner()
	if err != nil {
		t.Fatalf("retrieve controller SSH signer: %v", err)
	}
	if first.PublicKey().Type() != ssh.KeyAlgoMLDSA44Ed25519 ||
		!bytes.Equal(first.PublicKey().Marshal(), second.PublicKey().Marshal()) {
		t.Fatal("controller SSH identity is not composite or changed during one Setup process")
	}
	app.close()
	if app.sshUserSigner != nil {
		t.Fatal("Setup close retained the ephemeral controller SSH identity")
	}
}

func TestBuildAuthMethodsAcceptsPQCUserCertificate(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(10*time.Minute).Unix()))
	methods, closer, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if closer != nil {
		defer closer.Close()
	}
	if err != nil {
		t.Fatalf("valid PQC SSH user certificate was rejected: %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("valid SSH user certificate produced %d authentication methods, want 1", len(methods))
	}
}

func TestBuildAuthMethodsRejectsUntrustedUserCA(t *testing.T) {
	controllerSigner, certificate, _ := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(10*time.Minute).Unix()))
	wrongCAKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatalf("generate untrusted CA key: %v", err)
	}
	wrongSigner, err := ssh.NewSignerFromKey(wrongCAKey)
	if err != nil {
		t.Fatalf("create untrusted CA signer: %v", err)
	}
	_, _, err = buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: string(ssh.MarshalAuthorizedKey(wrongSigner.PublicKey())),
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "not issued by the supplied trusted user CA") {
		t.Fatalf("certificate signed by an untrusted CA was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsCertificateForAnotherPrincipal(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "euryphos-installer", uint64(time.Now().Add(10*time.Minute).Unix()))
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "principal") {
		t.Fatalf("certificate for another account was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsExpiredCertificate(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(-time.Minute).Unix()))
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired SSH user certificate was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsNonExpiringCertificate(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root", ssh.CertTimeInfinity)
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "finite expiration") {
		t.Fatalf("non-expiring SSH user certificate was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsCertificateForDifferentControllerKey(t *testing.T) {
	_, certificate, caKey := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(10*time.Minute).Unix()))
	otherKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		t.Fatalf("generate different controller key: %v", err)
	}
	otherSigner, err := ssh.NewSignerFromKey(otherKey)
	if err != nil {
		t.Fatalf("create different controller signer: %v", err)
	}
	_, _, err = buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, otherSigner)
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("certificate for a different controller key was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsCertificateLongerThan15Minutes(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(30*time.Minute).Unix()))
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "must not exceed 15 minutes") {
		t.Fatalf("long-lived SSH user certificate was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsCertificateWithExtensionPermissions(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root",
		uint64(time.Now().Add(10*time.Minute).Unix()), ssh.Permissions{Extensions: map[string]string{"permit-port-forwarding": ""}})
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "must not grant forwarding") {
		t.Fatalf("SSH user certificate with extension permissions was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsCriticalOptionOverrides(t *testing.T) {
	controllerSigner, certificate, caKey := makeSSHUserCertificateFixture(t, "root",
		uint64(time.Now().Add(10*time.Minute).Unix()), ssh.Permissions{CriticalOptions: map[string]string{"force-command": "sh"}})
	_, _, err := buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, controllerSigner)
	if err == nil || !strings.Contains(err.Error(), "critical-option overrides") {
		t.Fatalf("SSH user certificate with critical-option overrides was not rejected: %v", err)
	}
}

func TestBuildAuthMethodsRejectsClassicalControllerKey(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate classical controller key: %v", err)
	}
	classicalSigner, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("create classical controller signer: %v", err)
	}
	_, certificate, caKey := makeSSHUserCertificateFixture(t, "root", uint64(time.Now().Add(10*time.Minute).Unix()))
	_, _, err = buildAuthMethods(connectRequest{
		AuthMethod: "ssh_certificate",
		Username: "root",
		UserCertificate: certificate,
		UserCAKey: caKey,
	}, classicalSigner)
	if err == nil || !strings.Contains(err.Error(), "Setup controller identity must use") {
		t.Fatalf("classical controller key was not rejected: %v", err)
	}
}

func TestSSHCompatibilityErrorExplainsMinimumPeerCapability(t *testing.T) {
	got := sshCompatibilityError(errors.New("ssh: no common algorithm for host key"))
	if got == nil || !strings.Contains(got.Error(), "OpenSSH 10.6+") ||
		!strings.Contains(strings.ToLower(got.Error()), "classical fallback is disabled") {
		t.Fatalf("SSH compatibility error is not actionable: %v", got)
	}
	ordinary := errors.New("connection refused")
	if got := sshCompatibilityError(ordinary); got != ordinary {
		t.Fatalf("ordinary connection error was unexpectedly rewritten: %v", got)
	}
}

func TestBuildAuthMethodsRejectsPasswordAuthenticationInCurrentAlpha(t *testing.T) {
	_, _, err := buildAuthMethods(connectRequest{AuthMethod: "password", Username: "root"}, nil)
	if err == nil || !strings.Contains(err.Error(), "password bootstrap is not enabled in this alpha") {
		t.Fatalf("password SSH authentication was not rejected by the current alpha: %v", err)
	}
}

func TestSSHCertificateAuthIsReportedAsCompositeSignature(t *testing.T) {
	state := targetState{}
	applySSHUserAuthentication(&state, "ssh_certificate")
	if state.SSHUserAuthMethod != "publickey" {
		t.Fatalf("SSH authentication method = %q, want publickey", state.SSHUserAuthMethod)
	}
	if state.SSHUserAuthAlgorithm != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("SSH user authentication algorithm = %q, want %q", state.SSHUserAuthAlgorithm, ssh.KeyAlgoMLDSA44Ed25519)
	}
}

func TestHybridSSHClientConfigOverridesClassicalFallbackWithoutMutatingCaller(t *testing.T) {
	original := &ssh.ClientConfig{
		HostKeyAlgorithms: []string{ssh.KeyAlgoED25519, ssh.KeyAlgoMLDSA44Ed25519},
		Config: ssh.Config{
			KeyExchanges: []string{ssh.KeyExchangeCurve25519, ssh.KeyExchangeMLKEM768X25519},
		},
	}
	strict, err := hybridSSHClientConfig(original)
	if err != nil {
		t.Fatalf("build strict hybrid SSH configuration: %v", err)
	}
	if len(strict.Config.KeyExchanges) != 1 || strict.Config.KeyExchanges[0] != ssh.KeyExchangeMLKEM768X25519 {
		t.Fatalf("strict SSH KEX allowlist = %v", strict.Config.KeyExchanges)
	}
	if len(strict.HostKeyAlgorithms) != 1 || strict.HostKeyAlgorithms[0] != ssh.KeyAlgoMLDSA44Ed25519 {
		t.Fatalf("strict SSH host-key allowlist = %v", strict.HostKeyAlgorithms)
	}
	if len(original.Config.KeyExchanges) != 2 || original.Config.KeyExchanges[0] != ssh.KeyExchangeCurve25519 {
		t.Fatalf("helper mutated caller's SSH KEX configuration: %v", original.Config.KeyExchanges)
	}
	if len(original.HostKeyAlgorithms) != 2 || original.HostKeyAlgorithms[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("helper mutated caller's SSH host-key configuration: %v", original.HostKeyAlgorithms)
	}
}
