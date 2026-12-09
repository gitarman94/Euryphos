package natsclient

import (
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
	"github.com/nats-io/jwt/v2"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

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
	serverIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		IPAddresses: []string{"127.0.0.1"},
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
	websocketListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	websocketPort := websocketListener.Addr().(*net.TCPAddr).Port
	if err := websocketListener.Close(); err != nil {
		t.Fatal(err)
	}
	serverURL := fmt.Sprintf("tls://127.0.0.1:%d", port)
	websocketURL := fmt.Sprintf("wss://127.0.0.1:%d", websocketPort)
	authIssuerKey, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	defer authIssuerKey.Wipe()
	authIssuerPublicKey, err := authIssuerKey.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := natsconfig.RenderValidated(
		deploymentID, nodeID, serverChain, serverRequest.PrivateKeyPEM,
		clientChain, clientRequest.PrivateKeyPEM, root.CertificatePEM,
		authIssuerPublicKey, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	config := string(rendered)
	config = strings.Replace(config, `listen: "127.0.0.1:4222"`, `listen: "127.0.0.1:`+strconv.Itoa(port)+`"`, 1)
	config = strings.Replace(config, `listen: "127.0.0.1:4223"`, `listen: "127.0.0.1:`+strconv.Itoa(websocketPort)+`"`, 1)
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
		probe, dialErr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", websocketPort), 100*time.Millisecond)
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
	connection, err := ConnectAndProbe(clientConfig)
	if err != nil {
		t.Fatalf("mTLS health probe failed: %v\nNATS output:\n%s", err, serverOutput.String())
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

	// The Master native-mTLS connection acts as the auth-callout responder
	// for this integration test. It issues only a one-shot enrollment
	// permission to the certificate-less Agent WSS client below.
	testBootstrapToken := "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
	inboxPrefix := "_INBOX.EURY.00112233445566778899aabbccddeeff"
	calloutSub, err := connection.Subscribe("$SYS.REQ.USER.AUTH", func(message *nats.Msg) {
		request, decodeErr := jwt.DecodeAuthorizationRequestClaims(string(message.Data))
		if decodeErr != nil {
			t.Errorf("decode NATS-signed authorization request: %v", decodeErr)
			return
		}
		if request.Subject != authIssuerPublicKey ||
			request.Audience != "nats-authorization-request" ||
			request.Issuer != request.Server.ID ||
			!nkeys.IsValidPublicServerKey(request.Server.ID) {
			t.Errorf("NATS authorization request mismatch: subject=%q want=%q audience=%q issuer=%q server_id=%q valid_server_id=%t",
				request.Subject, authIssuerPublicKey, request.Audience, request.Issuer, request.Server.ID,
				nkeys.IsValidPublicServerKey(request.Server.ID))
			return
		}
		if request.ConnectOptions.Username != "euryphos-bootstrap" ||
			request.ConnectOptions.Password != testBootstrapToken ||
			request.ConnectOptions.Name != inboxPrefix ||
			request.ClientInformation.Name != inboxPrefix ||
			request.TLS == nil ||
			len(request.TLS.Certs) != 0 ||
			len(request.TLS.VerifiedChains) != 0 {
			t.Errorf("WSS bootstrap request did not contain the expected credential, inbox, and certificate-free TLS state")
			return
		}

		userClaims := jwt.NewUserClaims(request.UserNkey)
		userClaims.Audience = "$G"
		userClaims.Expires = time.Now().Add(time.Minute).Unix()
		userClaims.Permissions.Pub.Allow.Add(natsconfig.BootstrapSubject)
		userClaims.Permissions.Sub.Allow.Add(inboxPrefix + ".*.*")
		userJWT, encodeErr := userClaims.Encode(authIssuerKey)
		if encodeErr != nil {
			t.Errorf("sign scoped bootstrap user JWT: %v", encodeErr)
			return
		}

		response := jwt.NewAuthorizationResponseClaims(request.UserNkey)
		response.Audience = request.Server.ID
		response.Expires = time.Now().Add(30 * time.Second).Unix()
		response.Jwt = userJWT
		responseJWT, encodeErr := response.Encode(authIssuerKey)
		if encodeErr != nil {
			t.Errorf("sign NATS authorization response: %v", encodeErr)
			return
		}
		if respondErr := message.Respond([]byte(responseJWT)); respondErr != nil {
			t.Errorf("respond to NATS authorization request: %v", respondErr)
		}
	})
	if err != nil {
		t.Fatalf("subscribe Master auth-callout responder: %v", err)
	}
	defer calloutSub.Unsubscribe()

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

func zeroTestBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
