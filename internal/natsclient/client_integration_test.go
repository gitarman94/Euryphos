package natsclient

import (
	"errors"
	"context"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/natsauth"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

func testDirectIngressIPv4(t *testing.T) net.IP {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatalf("enumerate test network interfaces: %v", err)
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			var candidate net.IP
			switch value := address.(type) {
			case *net.IPNet:
				candidate = value.IP
			case *net.IPAddr:
				candidate = value.IP
			}
			ip := candidate.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() || !ip.IsGlobalUnicast() {
				continue
			}
			return append(net.IP(nil), ip...)
		}
	}
	t.Fatal("no usable non-loopback IPv4 interface is available for direct NATS WSS integration")
	return nil
}

func TestConnectAndProbeAgainstPinnedNATSServer(t *testing.T) {
	binary := os.Getenv("EURYPHOS_NATS_SERVER_BIN")
	if binary == "" {
		t.Skip("EURYPHOS_NATS_SERVER_BIN is not set; CI runs this test with the pinned NATS server")
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		t.Fatalf("pinned NATS server binary is unavailable or not executable: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(root.PrivateKeyPEM)
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(intermediateRequest.PrivateKeyPEM)
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}

	const deploymentID, nodeID = "integration-deployment", "master-01"
	const agentWSSServerName = "nats.integration.test"
	const testBootstrapToken = "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
	const inboxPrefix = "_INBOX.EURY.00112233445566778899aabbccddeeff"
	ingressIP := testDirectIngressIPv4(t)
	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		DNSNames: []string{agentWSSServerName},
		IPAddresses: []string{"127.0.0.1", ingressIP.String()},
	}
	serverRequest, err := pki.GenerateServiceCSR(serverIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(serverRequest.PrivateKeyPEM)
	serverLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		serverRequest.CSRPEM, serverIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	serverChain := append(append([]byte(nil), serverLeaf...), intermediateCertificate...)

	clientIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	clientRequest, err := pki.GenerateServiceCSR(clientIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(clientRequest.PrivateKeyPEM)
	clientLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		clientRequest.CSRPEM, clientIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	clientChain := append(append([]byte(nil), clientLeaf...), intermediateCertificate...)

	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	authRequest, err := pki.GenerateServiceCSR(authIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(authRequest.PrivateKeyPEM)
	authLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		authRequest.CSRPEM, authIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	authChain := append(append([]byte(nil), authLeaf...), intermediateCertificate...)

	initialCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }

	dir := t.TempDir()
	serverCertPath := filepath.Join(dir, "server.crt")
	serverKeyPath := filepath.Join(dir, "server.key")
	clientCertPath := filepath.Join(dir, "client.crt")
	clientKeyPath := filepath.Join(dir, "client.key")
	rootsPath := filepath.Join(dir, "roots.pem")
	for path, content := range map[string][]byte{
		serverCertPath: serverChain,
		serverKeyPath: serverRequest.PrivateKeyPEM,
		clientCertPath: clientChain,
		clientKeyPath: clientRequest.PrivateKeyPEM,
		rootsPath: root.CertificatePEM,
	} {
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	websocketListener, err := net.Listen("tcp4", net.JoinHostPort(ingressIP.String(), "0"))
	if err != nil {
		t.Fatalf("reserve direct Agent WSS listener on %s: %v", ingressIP, err)
	}
	websocketPort := websocketListener.Addr().(*net.TCPAddr).Port
	if err := websocketListener.Close(); err != nil {
		t.Fatal(err)
	}
	serverURL := fmt.Sprintf("tls://127.0.0.1:%d", port)
	websocketURL := fmt.Sprintf("wss://%s:%d", ingressIP.String(), websocketPort)
	authIssuerKey, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	defer authIssuerKey.Wipe()
	authIssuerPublicKey, err := authIssuerKey.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	authXKey, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer authXKey.Wipe()
	authXKeyPublic, err := authXKey.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	wssListenAddress, err := natsconfig.AgentWSSListenAddress(serverIdentity)
	if err != nil {
		t.Fatalf("derive direct Agent WSS listen address: %v", err)
	}
	rendered, err := natsconfig.RenderValidatedForIngress(
		serverIdentity, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM,
		authChain, authRequest.PrivateKeyPEM,
		root.CertificatePEM, authIssuerPublicKey, authXKeyPublic, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	config := string(rendered)
	config = strings.Replace(config, `listen: "127.0.0.1:4222"`, `listen: "127.0.0.1:`+strconv.Itoa(port)+`"`, 1)
	config = strings.Replace(config, "listen: \""+wssListenAddress+"\"", "listen: \""+net.JoinHostPort(ingressIP.String(), strconv.Itoa(websocketPort))+"\"", 1)
	config = strings.ReplaceAll(config,
		`cert_file: "/etc/euryphos/pki/services/nats-internal_service_server/tls.crt"`,
		"cert_file: "+strconv.Quote(serverCertPath))
	config = strings.ReplaceAll(config,
		`key_file: "/etc/euryphos/pki/services/nats-internal_service_server/tls.key"`,
		"key_file: "+strconv.Quote(serverKeyPath))
	config = strings.ReplaceAll(config,
		`ca_file: "/etc/euryphos/pki/trust/trust-roots.pem"`,
		"ca_file: "+strconv.Quote(rootsPath))
	config = strings.Replace(config,
		`store_dir: "/var/lib/nats/jetstream"`,
		"store_dir: "+strconv.Quote(filepath.Join(dir, "jetstream")), 1)
	configPath := filepath.Join(dir, "nats.conf")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(binary, "-c", configPath)
	var serverOutput bytes.Buffer
	command.Stdout = &serverOutput
	command.Stderr = &serverOutput
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	waited := false
	defer func() {
		if !waited {
			if command.ProcessState == nil || !command.ProcessState.Exited() {
				_ = command.Process.Kill()
			}
			<-wait
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		probe, dialErr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if dialErr == nil {
			_ = probe.Close()
			break
		}
		select {
		case serverErr := <-wait:
			waited = true
			t.Fatalf("NATS server exited before listening: %v\n%s", serverErr, serverOutput.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("NATS server did not start listening: %v\n%s", dialErr, serverOutput.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		probe, dialErr := net.DialTimeout("tcp4", net.JoinHostPort(ingressIP.String(), strconv.Itoa(websocketPort)), 100*time.Millisecond)
		if dialErr == nil {
			_ = probe.Close()
			break
		}
		select {
		case serverErr := <-wait:
			waited = true
			t.Fatalf("NATS server exited before opening its WebSocket listener: %v\n%s", serverErr, serverOutput.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("NATS WebSocket listener did not start: %v\n%s", dialErr, serverOutput.String())
		}
		time.Sleep(50 * time.Millisecond)
	}

	clientConfig := Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ServerURL: serverURL,
		BrokerIdentities: []string{
			"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats",
		},
		ClientCertificatePEM: clientChain,
		ClientPrivateKeyPEM: clientRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, initialCRL, nil
		},
	}
	authTLSConfig, err := NewTLSConfig(Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ClientService: "nats-auth",
		ServerURL: serverURL,
		BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
		ClientCertificatePEM: authChain,
		ClientPrivateKeyPEM: authRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, initialCRL, nil
		},
	})
	if err != nil {
		t.Fatalf("build dedicated NATS auth responder TLS config: %v", err)
	}
	authConnection, err := nats.Connect(
		serverURL,
		nats.Secure(authTLSConfig),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos NATS auth responder integration test"),
	)
	if err != nil {
		t.Fatalf("connect dedicated NATS auth responder: %v\n%s", err, serverOutput.String())
	}
	defer authConnection.Close()

	masterCertificate, err := x509.ParseCertificate(mustCertificateDER(t, clientLeaf))
	if err != nil {
		t.Fatal(err)
	}
	intermediateParsed, err := x509.ParseCertificate(mustCertificateDER(t, intermediateCertificate))
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := natsauth.New(natsauth.Config{
		Issuer: authIssuerKey,
		ExpectedServerID: authConnection.ConnectedServerId(),
		EncryptionKey: authXKey,
		BootstrapAuthenticator: func(_ context.Context, token string) error {
			if token != testBootstrapToken {
				return errors.New("invalid integration bootstrap token")
			}
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			return "", errors.New("device authorization is not configured in this integration fixture")
		},
		MasterAuthenticator: func(ctx context.Context, chain []*x509.Certificate) error {
			if ctx == nil || len(chain) < 2 || !bytes.Equal(chain[0].Raw, masterCertificate.Raw) ||
				!bytes.Equal(chain[1].Raw, intermediateParsed.Raw) {
				return errors.New("presented certificate is not the exact active Master identity")
			}
			leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
			if _, err := pki.ValidateCertificateRevocation(leafPEM, intermediateCertificate, initialCRL, time.Now().UTC()); err != nil {
				return fmt.Errorf("Master certificate failed current CRL validation: %w", err)
			}
			return ctx.Err()
		},
		OnCertificateAuthorized: func(context.Context, natsauth.CertificateSession) error { return nil },
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("construct NATS authorizer: %v", err)
	}
	calloutSubscription, err := authConnection.Subscribe(natsauth.AuthCalloutSubject, func(message *nats.Msg) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		response, authErr := authorizer.AuthorizeRequest(ctx, message.Data, message.Header.Get("Nats-Server-Xkey"))
		if authErr != nil {
			t.Errorf("authorize encrypted NATS callout: %v", authErr)
			return
		}
		if err := message.Respond([]byte(response)); err != nil {
			t.Errorf("respond to encrypted NATS callout: %v", err)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer calloutSubscription.Unsubscribe()
	if err := authConnection.FlushTimeout(2 * time.Second); err != nil {
		t.Fatalf("activate dedicated auth responder subscription: %v", err)
	}

	connection, err := ConnectAndProbe(clientConfig)
	if err != nil {
		t.Fatalf("Master auth callback and mTLS health probe failed: %v\nNATS output:\n%s", err, serverOutput.String())
	}
	negotiated, err := connection.TLSConnectionState()
	if err != nil {
		t.Fatalf("read negotiated NATS TLS state: %v", err)
	}
	if negotiated.Version != tls.VersionTLS13 {
		t.Fatalf("NATS negotiated TLS version 0x%04x, want TLS 1.3", negotiated.Version)
	}
	if negotiated.CurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("NATS negotiated key-exchange group %s, want P-384 + ML-KEM-1024", negotiated.CurveID)
	}

	// A newly issued CRL must be read on the next TLS handshake, not pinned
	// when the Master NATS TLS config was first constructed.
	serverLeafBlock, _ := pem.Decode(serverLeaf)
	serverLeafCertificate, err := x509.ParseCertificate(serverLeafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	revokedBrokerCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		[]pki.RevokedCertificate{{
			SerialNumber: serverLeafCertificate.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		}},
		big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }
	revokedBrokerConfig := clientConfig
	revokedBrokerConfig.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return intermediateCertificate, revokedBrokerCRL, nil
	}
	if rejected, err := ConnectAndProbe(revokedBrokerConfig); err == nil {
		if rejected != nil { rejected.Close() }
		t.Fatal("Master accepted a NATS broker certificate revoked by the current CRL")
	}
	clientLeafBlock, _ := pem.Decode(clientLeaf)
	clientLeafCertificate, err := x509.ParseCertificate(clientLeafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	revokedMasterCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		[]pki.RevokedCertificate{{
			SerialNumber: clientLeafCertificate.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		}},
		big.NewInt(3), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }
	revokedMasterConfig := clientConfig
	revokedMasterConfig.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return intermediateCertificate, revokedMasterCRL, nil
	}
	if rejected, err := ConnectAndProbe(revokedMasterConfig); err == nil {
		if rejected != nil { rejected.Close() }
		t.Fatal("Master used its own client certificate after it was listed as revoked")
	}
	defer connection.Close()

	// Bootstrap enrollment remains an application operation on the authenticated Master connection.
	bootstrapSub, err := connection.Subscribe(natsconfig.BootstrapSubject, func(message *nats.Msg) {
		if respondErr := message.Respond([]byte("bootstrap-accepted")); respondErr != nil {
			t.Errorf("respond to Agent bootstrap request: %v", respondErr)
		}
	})
	if err != nil {
		t.Fatalf("subscribe Master bootstrap request handler: %v", err)
	}
	defer bootstrapSub.Unsubscribe()
	if err := connection.FlushTimeout(2 * time.Second); err != nil {
		t.Fatalf("activate Master auth-callout and bootstrap subscriptions: %v", err)
	}

	tlsConfig, err := NewTLSConfig(clientConfig)
	if err != nil {
		t.Fatal(err)
	}
	// Agent bootstrap deliberately sends no client certificate. Server TLS
	// authentication remains active through the verified CA and URI checks.
	agentTLSConfig := tlsConfig.Clone()
	agentTLSConfig.ServerName = agentWSSServerName
	agentTLSConfig.Certificates = nil
	websocketConnection, err := nats.Connect(
		websocketURL,
		nats.Secure(agentTLSConfig),
		nats.UserInfo("euryphos-bootstrap", testBootstrapToken),
		nats.Name(inboxPrefix),
		nats.CustomInboxPrefix(inboxPrefix),
		nats.Timeout(3*time.Second),
		nats.NoReconnect(),
	)
	if err != nil {
		t.Fatalf("connect certificate-less Agent to pinned NATS WSS listener through auth callout: %v\nNATS output:\n%s", err, serverOutput.String())
	}
	defer websocketConnection.Close()

	websocketTLSState, err := websocketConnection.TLSConnectionState()
	if err != nil {
		t.Fatalf("read negotiated Agent WSS TLS state: %v", err)
	}
	if websocketTLSState.Version != tls.VersionTLS13 || websocketTLSState.CurveID != tls.SecP384r1MLKEM1024 {
		t.Fatalf("WSS negotiated TLS 0x%04x/%s; want TLS 1.3/P-384+ML-KEM-1024", websocketTLSState.Version, websocketTLSState.CurveID)
	}

	// The live broker must reject a classical-only TLS 1.3 peer on its direct
	// WSS listener rather than negotiating a silent classical fallback.
	classicalOnly := &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.CurveP384, tls.CurveP521, tls.X25519, tls.CurveP256},
		RootCAs: agentTLSConfig.RootCAs,
		ServerName: agentWSSServerName,
	}
	classicalConnection, classicalErr := tls.Dial("tcp4", net.JoinHostPort(ingressIP.String(), strconv.Itoa(websocketPort)), classicalOnly)
	if classicalErr == nil {
		_ = classicalConnection.Close()
		t.Fatal("direct NATS WSS listener accepted a classical-only TLS 1.3 client")
	}
	reply, err := websocketConnection.Request(natsconfig.BootstrapSubject, []byte("enroll"), 2*time.Second)
	if err != nil {
		t.Fatalf("Agent bootstrap request/reply over WSS failed: %v", err)
	}
	if !strings.HasPrefix(reply.Subject, inboxPrefix+".") || string(reply.Data) != "bootstrap-accepted" {
		t.Fatalf("Agent bootstrap reply escaped its private inbox or had unexpected payload: subject=%q payload=%q", reply.Subject, reply.Data)
	}
	assertPermissionDenied := func(subject, action string) {
		t.Helper()
		asyncErrors := make(chan error, 4)
		conn, connectErr := nats.Connect(
			serverURL,
			nats.Secure(tlsConfig),
			nats.Timeout(3*time.Second),
			nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, callbackErr error) {
				select {
				case asyncErrors <- callbackErr:
				default:
				}
			}),
		)
		if connectErr != nil {
			t.Fatalf("connect for denied %s test: %v", action, connectErr)
		}
		defer conn.Close()
		switch action {
		case "publish":
			if err := conn.Publish(subject, []byte("must-be-denied")); err != nil {
				t.Fatalf("publish call returned before server authorization: %v", err)
			}
		case "subscribe":
			if _, err := conn.SubscribeSync(subject); err != nil {
				t.Fatalf("subscribe call returned before server authorization: %v", err)
			}
		}
		_ = conn.FlushTimeout(2 * time.Second)
		select {
		case callbackErr := <-asyncErrors:
			if !strings.Contains(strings.ToLower(callbackErr.Error()), "permission") {
				t.Fatalf("unexpected NATS authorization error: %v", callbackErr)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("NATS server did not reject unauthorized %s on %q", action, subject)
		}
	}
	assertPermissionDenied("euryphos.v1.admin.secret", "publish")
	assertPermissionDenied("euryphos.v1.admin.secret", "subscribe")

	// A TLS client without a client certificate must not pass the broker's
	// verify_and_map gate, even when it trusts the server's issuing CA.
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(root.CertificatePEM) {
		t.Fatal("could not load integration test root certificate")
	}
	noClientCertificate := &tls.Config{
		MinVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
		RootCAs: roots,
		ServerName: DefaultServerName,
	}
	_, err = nats.Connect(serverURL, nats.Secure(noClientCertificate), nats.Timeout(2*time.Second), nats.NoReconnect())
	if err == nil {
		t.Fatal("NATS server accepted a TLS connection without a client certificate")
	}
}

func mustCertificateDER(t *testing.T, pemBytes []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("test certificate PEM is malformed")
	}
	return block.Bytes
}

func zeroTestBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
