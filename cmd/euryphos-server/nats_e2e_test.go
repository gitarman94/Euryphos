package main

import (
	"errors"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

type lockedTestBuffer struct {
	mu sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedTestBuffer) Write(value []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(value)
}

func (b *lockedTestBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func TestNATSBootstrapEndToEndWithAgentBinary(t *testing.T) {
	natsBinary := os.Getenv("EURYPHOS_NATS_SERVER_BIN")
	agentBinary := os.Getenv("EURYPHOS_AGENT_BIN")
	if natsBinary == "" && agentBinary == "" {
		t.Skip("EURYPHOS_NATS_SERVER_BIN and EURYPHOS_AGENT_BIN are required for the cross-repository live-broker test")
	}
	if natsBinary == "" || agentBinary == "" {
		t.Fatal("both EURYPHOS_NATS_SERVER_BIN and EURYPHOS_AGENT_BIN must be set")
	}
	for label, path := range map[string]string{
		"pinned NATS server": natsBinary,
		"Euryphos Agent": agentBinary,
	} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			t.Fatalf("%s binary is unavailable or not executable: %q (%v)", label, path, err)
		}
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

	masterIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	masterRequest, err := pki.GenerateServiceCSR(masterIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(masterRequest.PrivateKeyPEM)
	masterLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		masterRequest.CSRPEM, masterIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	masterChain := append(append([]byte(nil), masterLeaf...), intermediateCertificate...)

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

	controlIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	controlRequest, err := pki.GenerateServiceCSR(controlIdentity)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroTestBytes(controlRequest.PrivateKeyPEM)
	controlLeaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		controlRequest.CSRPEM, controlIdentity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	controlChain := append(append([]byte(nil), controlLeaf...), intermediateCertificate...)

	dir := t.TempDir()
	serverCertPath := filepath.Join(dir, "nats-server-chain.pem")
	serverKeyPath := filepath.Join(dir, "nats-server-key.pem")
	masterCertPath := filepath.Join(dir, "master-chain.pem")
	masterKeyPath := filepath.Join(dir, "master-key.pem")
	rootsPath := filepath.Join(dir, "trust-roots.pem")
	for path, value := range map[string][]byte{
		serverCertPath: serverChain,
		serverKeyPath: serverRequest.PrivateKeyPEM,
		masterCertPath: masterChain,
		masterKeyPath: masterRequest.PrivateKeyPEM,
		rootsPath: root.CertificatePEM,
	} {
		if err := os.WriteFile(path, value, 0600); err != nil {
			t.Fatal(err)
		}
	}

	nativePort := freeLoopbackTCPPort(t)
	websocketPort := freeLoopbackTCPPort(t)
	for websocketPort == nativePort {
		websocketPort = freeLoopbackTCPPort(t)
	}
	serverURL := fmt.Sprintf("tls://127.0.0.1:%d", nativePort)
	websocketURL := fmt.Sprintf("wss://127.0.0.1:%d", websocketPort)

	authIssuer, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	authIssuerSeed, err := authIssuer.Seed()
	if err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	// Keep an independent copy: stopping the original Server wipes its
	// KeyPair seed, while the restarted runtime must restore the same issuer.
	authIssuerSeed = append([]byte(nil), authIssuerSeed...)
	defer zeroTestBytes(authIssuerSeed)
	authIssuerPublicKey, err := authIssuer.PublicKey()
	if err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	authEncryptionKey, err := nkeys.CreateCurveKeys()
	if err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	defer authEncryptionKey.Wipe()
	authEncryptionKeySeedRaw, err := authEncryptionKey.Seed()
	if err != nil {
		authIssuer.Wipe()
		authEncryptionKey.Wipe()
		t.Fatal(err)
	}
	defer zeroTestBytes(authEncryptionKeySeedRaw)
	authEncryptionKeySeed := append([]byte(nil), authEncryptionKeySeedRaw...)
	defer zeroTestBytes(authEncryptionKeySeed)
	authXKeyPublicKey, err := authEncryptionKey.PublicKey()
	if err != nil {
		authIssuer.Wipe()
		authEncryptionKey.Wipe()
		t.Fatal(err)
	}
	rendered, err := natsconfig.RenderValidatedWithControl(
		deploymentID, nodeID,
		serverChain, serverRequest.PrivateKeyPEM,
		masterChain, masterRequest.PrivateKeyPEM,
		authChain, authRequest.PrivateKeyPEM,
		controlChain, controlRequest.PrivateKeyPEM,
		root.CertificatePEM, authIssuerPublicKey, authXKeyPublicKey, now,
	)
	if err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	brokerConfig := string(rendered)
	replacements := map[string]string{
		"listen: \"127.0.0.1:4222\"": "listen: " + strconv.Quote(fmt.Sprintf("127.0.0.1:%d", nativePort)),
		"listen: \"127.0.0.1:4223\"": "listen: " + strconv.Quote(fmt.Sprintf("127.0.0.1:%d", websocketPort)),
		"cert_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.crt\"": "cert_file: " + strconv.Quote(serverCertPath),
		"key_file: \"/etc/euryphos/pki/services/nats-internal_service_server/tls.key\"": "key_file: " + strconv.Quote(serverKeyPath),
		"ca_file: \"/etc/euryphos/pki/trust/trust-roots.pem\"": "ca_file: " + strconv.Quote(rootsPath),
		"store_dir: \"/var/lib/nats/jetstream\"": "store_dir: " + strconv.Quote(filepath.Join(dir, "jetstream")),
	}
	for oldValue, newValue := range replacements {
		if !strings.Contains(brokerConfig, oldValue) {
			authIssuer.Wipe()
			t.Fatalf("rendered NATS config did not contain expected replacement anchor %q", oldValue)
		}
		brokerConfig = strings.ReplaceAll(brokerConfig, oldValue, newValue)
	}
	configPath := filepath.Join(dir, "nats.conf")
	if err := os.WriteFile(configPath, []byte(brokerConfig), 0600); err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}

	command := exec.Command(natsBinary, "-c", configPath)
	var brokerOutput lockedTestBuffer
	command.Stdout = &brokerOutput
	command.Stderr = &brokerOutput
	if err := command.Start(); err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	brokerWait := make(chan error, 1)
	go func() { brokerWait <- command.Wait() }()
	brokerExited := false
	defer func() {
		if !brokerExited {
			if command.ProcessState == nil || !command.ProcessState.Exited() {
				_ = command.Process.Kill()
			}
			<-brokerWait
		}
	}()

	waitForNATSListener(t, nativePort, brokerWait, &brokerExited, &brokerOutput)
	waitForNATSListener(t, websocketPort, brokerWait, &brokerExited, &brokerOutput)

	crlNow := time.Now().UTC()
	initialDeviceCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), crlNow.Add(-time.Minute), crlNow.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	var currentCRL atomic.Value
	currentCRL.Store(initialDeviceCRL)

	// The live integration test uses the real protected-store reader and CRL
	// validator, backed by a disposable fixture instead of system service users.
	protectedStoreParent := filepath.Join(dir, "protected-store-parent")
	if err := os.Mkdir(protectedStoreParent, 0700); err != nil {
		t.Fatal(err)
	}
	protectedStore, err := pki.NewProtectedStore(
		filepath.Join(protectedStoreParent, "protected-pki"),
		uint32(os.Geteuid()),
		uint32(os.Getegid()),
		uint32(os.Getegid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	protectedCAChain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
	if err := protectedStore.StoreCAChain(protectedCAChain, intermediateRequest.PrivateKeyPEM, time.Now().UTC()); err != nil {
		t.Fatalf("prepare disposable protected CA chain: %v", err)
	}
	if err := protectedStore.StoreCertificateRevocationList(currentCRL.Load().([]byte), time.Now().UTC()); err != nil {
		t.Fatalf("prepare disposable protected CRL: %v", err)
	}
	testNATSAuthStoreLoader := func() (*pki.ProtectedStore, error) {
		return protectedStore, nil
	}

	authTLS, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ClientService: "nats-auth",
		ServerURL: serverURL,
		ServerName: "127.0.0.1",
		BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
		ClientCertificatePEM: authChain,
		ClientPrivateKeyPEM: authRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	})
	if err != nil {
		authIssuer.Wipe()
		t.Fatalf("construct NATS auth responder TLS identity: %v", err)
	}
	authConnection, err := nats.Connect(
		serverURL,
		nats.Secure(authTLS),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos NATS auth responder"),
	)
	if err != nil {
		authIssuer.Wipe()
		t.Fatalf("connect isolated auth responder to pinned NATS: %v\n%s", err, brokerOutput.String())
	}

	controlTLS, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ClientService: "nats-control",
		ServerURL: serverURL,
		ServerName: "127.0.0.1",
		BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
		ClientCertificatePEM: controlChain,
		ClientPrivateKeyPEM: controlRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	})
	if err != nil {
		t.Fatalf("construct NATS broker-control TLS identity: %v", err)
	}
	db, err := openDatabase(filepath.Join(dir, "euryphos.db"))
	if err != nil {
		authConnection.Close()
		authIssuer.Wipe()
		t.Fatal(err)
	}
	dbCtx, cancelDB := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelDB()
	if err := migrate(dbCtx, db); err != nil {
		authConnection.Close()
		_ = db.Close()
		authIssuer.Wipe()
		t.Fatal(err)
	}

	bootstrapToken := randomToken()
	bootstrapTokenHash := hash(bootstrapToken)
	deviceIssuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		leafPEM, err := pki.IssueServiceCertificateWithLifetime(
			intermediateCertificate, intermediateRequest.PrivateKeyPEM, csrPEM, identity,
			issuedAt, defaultEndpointDeviceCertificateLifetime,
		)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), intermediateCertificate...), nil
	}
	masterLeafBlock, _ := pem.Decode(masterChain)
	if masterLeafBlock == nil || masterLeafBlock.Type != "CERTIFICATE" {
		authConnection.Close()
		_ = db.Close()
		authIssuer.Wipe()
		t.Fatal("test Master certificate chain is malformed")
	}
	masterLeafCertificate, err := x509.ParseCertificate(masterLeafBlock.Bytes)
	if err != nil {
		authConnection.Close()
		_ = db.Close()
		authIssuer.Wipe()
		t.Fatalf("parse test Master certificate: %v", err)
	}
	intermediateTestCertificate := mustParseTestCertificate(t, intermediateCertificate)
	controlLeafCertificate := mustParseTestCertificate(t, controlLeaf)
	// Accept the short-lived Master fixture for the broker-expiry subtest.
	var expiryMasterLeafCertificate *x509.Certificate
	testNATSControlAuthenticator := func(ctx context.Context, chain []*x509.Certificate) error {
		if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil ||
			len(chain[0].URIs) != 1 || chain[0].URIs[0] == nil ||
			chain[0].URIs[0].String() != "spiffe://euryphos/"+deploymentID+"/"+nodeID+"/nats-control" {
			return errors.New("broker-control client certificate chain or SPIFFE identity is invalid")
		}
		if !bytes.Equal(chain[0].Raw, controlLeafCertificate.Raw) ||
			!bytes.Equal(chain[1].Raw, intermediateTestCertificate.Raw) {
			return errors.New("presented certificate is not the exact active test broker-control identity")
		}
		leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
		if _, err := pki.ValidateCertificateRevocation(leafPEM, intermediateCertificate, currentCRL.Load().([]byte), time.Now().UTC()); err != nil {
			return fmt.Errorf("broker-control test certificate failed CRL validation: %w", err)
		}
		return ctx.Err()
	}
	server := &Server{
		db: db,
		natsAuthConn: authConnection,
		natsControlConn: nil,
		natsAuthEncryptionKey: authEncryptionKey,
		agentBootstrapTokenHash: bootstrapTokenHash,
		deviceCertificateIssuer: deviceIssuer,
		natsAuthStoreLoader: testNATSAuthStoreLoader,
		natsControlAuthenticator: testNATSControlAuthenticator,
		masterNATSAuthenticator: func(ctx context.Context, chain []*x509.Certificate) error {
			if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
				return errors.New("Master client certificate chain is incomplete")
			}
			knownMasterLeaf := bytes.Equal(chain[0].Raw, masterLeafCertificate.Raw)
			knownExpiryMasterLeaf := expiryMasterLeafCertificate != nil && bytes.Equal(chain[0].Raw, expiryMasterLeafCertificate.Raw)
			if (!knownMasterLeaf && !knownExpiryMasterLeaf) || !bytes.Equal(chain[1].Raw, intermediateTestCertificate.Raw) {
				return errors.New("presented certificate is not an active test Master identity")
			}
			leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
			if _, err := pki.ValidateCertificateRevocation(leafPEM, intermediateCertificate, currentCRL.Load().([]byte), time.Now().UTC()); err != nil {
				return fmt.Errorf("Master test certificate failed CRL validation: %w", err)
			}
			return ctx.Err()
		},
		deviceMTLSRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	}
	if err := server.startNATSAuthCalloutWithIssuer(authIssuer, authEncryptionKey); err != nil {
		authConnection.Close()
		_ = db.Close()
		t.Fatalf("start isolated encrypted NATS auth responder: %v", err)
	}
	// The broker-control identity uses the same CRL-aware auth callout as
	// Agent and Master sessions. Do not connect it until the responder is live.
	controlConnection, err := nats.Connect(
		serverURL,
		nats.Secure(controlTLS),
		nats.Timeout(3*time.Second),
		nats.MaxReconnects(-1),
		nats.Name("Euryphos NATS broker-control"),
	)
	if err != nil {
		server.stopNATSAuthCallout()
		authConnection.Close()
		_ = db.Close()
		t.Fatalf("connect dedicated NATS broker-control identity through auth callout: %v\n%s", err, brokerOutput.String())
	}
	server.natsControlConn = controlConnection
	defer controlConnection.Close()

	expiryMasterRequest, err := pki.GenerateServiceCSR(masterIdentity)
	if err != nil {
		t.Fatalf("generate short-lived Master certificate request: %v", err)
	}
	defer zeroTestBytes(expiryMasterRequest.PrivateKeyPEM)
	expiryMasterLeafPEM, err := pki.IssueServiceCertificateWithLifetime(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		expiryMasterRequest.CSRPEM, masterIdentity, time.Now().UTC(), 25*time.Second,
	)
	if err != nil {
		t.Fatalf("issue short-lived Master certificate: %v", err)
	}
	expiryMasterChain := append(append([]byte(nil), expiryMasterLeafPEM...), intermediateCertificate...)
	expiryMasterBlock, _ := pem.Decode(expiryMasterLeafPEM)
	if expiryMasterBlock == nil || expiryMasterBlock.Type != "CERTIFICATE" {
		t.Fatal("short-lived Master certificate is malformed")
	}
	expiryMasterLeafCertificate, err = x509.ParseCertificate(expiryMasterBlock.Bytes)
	if err != nil {
		t.Fatalf("parse short-lived Master certificate: %v", err)
	}

	masterTLS, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ServerURL: serverURL,
		ServerName: "127.0.0.1",
		BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
		ClientCertificatePEM: masterChain,
		ClientPrivateKeyPEM: masterRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	})
	if err != nil {
		server.stopNATSAuthCallout()
		_ = db.Close()
		t.Fatalf("construct Master TLS identity: %v", err)
	}
	masterConnection, err := nats.Connect(
		serverURL,
		nats.Secure(masterTLS),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos Master"),
	)
	if err != nil {
		server.stopNATSAuthCallout()
		_ = db.Close()
		t.Fatalf("connect Master through the isolated auth callback: %v\n%s", err, brokerOutput.String())
	}

	// Verify that the broker closes an established certificate-authenticated
	// connection by NotAfter. The JWT expires one second early to account for
	// NATS v2.15.3's whole-second timer calculation.
	expiryMasterTLS, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ServerURL: serverURL,
		ServerName: "127.0.0.1",
		BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
		ClientCertificatePEM: expiryMasterChain,
		ClientPrivateKeyPEM: expiryMasterRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	})
	if err != nil {
		t.Fatalf("construct short-lived Master TLS identity: %v", err)
	}
	expiryClosed := make(chan time.Time, 1)
	expiryConnection, err := nats.Connect(
		serverURL,
		nats.Secure(expiryMasterTLS),
		nats.Timeout(3*time.Second),
		nats.MaxReconnects(0),
		nats.Name("Euryphos Master certificate-expiry regression"),
		nats.ClosedHandler(func(*nats.Conn) {
			select {
			case expiryClosed <- time.Now().UTC():
			default:
			}
		}),
	)
	if err != nil {
		t.Fatalf("connect short-lived Master certificate to pinned NATS: %v\n%s", err, brokerOutput.String())
	}
	defer expiryConnection.Close()
	if !expiryConnection.IsConnected() {
		t.Fatal("short-lived Master session was not connected before certificate expiry")
	}
	expiryDeadline := expiryMasterLeafCertificate.NotAfter.UTC()
	if remaining := time.Until(expiryDeadline); remaining <= 2*time.Second {
		t.Fatalf("short-lived Master certificate has insufficient test lifetime remaining: %s", remaining)
	}
	select {
	case closedAt := <-expiryClosed:
		if closedAt.After(expiryDeadline) {
			t.Fatalf("pinned NATS closed certificate-authenticated session at %s, after certificate NotAfter %s",
				closedAt.Format(time.RFC3339Nano), expiryDeadline.Format(time.RFC3339Nano))
		}
	case <-time.After(time.Until(expiryDeadline) + 250*time.Millisecond):
		t.Fatalf("pinned NATS did not close certificate-authenticated session by certificate NotAfter %s",
			expiryDeadline.Format(time.RFC3339Nano))
	}

	server.natsConn = masterConnection
	if err := server.startNATSBootstrap(); err != nil {
		server.stopNATSAuthCallout()
		masterConnection.Close()
		_ = db.Close()
		t.Fatalf("start bootstrap handler on operational Master connection: %v", err)
	}
	deliveryCtx, cancelDelivery := context.WithCancel(context.Background())
	if err := server.startNATSOutboxDelivery(deliveryCtx); err != nil {
		server.stopNATSAuthCallout()
		masterConnection.Close()
		_ = db.Close()
		t.Fatalf("start transactional Core NATS outbox delivery: %v", err)
	}
	defer func() {
		cancelDelivery()
		server.natsDeliveryWG.Wait()
		server.stopNATSAuthCallout()
		masterConnection.Close()
		_ = db.Close()
	}()

	agentDir := filepath.Join(dir, "agent")
	if err := os.Mkdir(agentDir, 0700); err != nil {
		t.Fatal(err)
	}
	agentConfigPath := filepath.Join(agentDir, "agent.json")
	initialConfig, err := json.Marshal(map[string]any{
		"server_url": "https://127.0.0.1",
		"random_stagger_seconds": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentConfigPath, initialConfig, 0600); err != nil {
		t.Fatal(err)
	}

	natsEnvironment := map[string]string{
		"EURYPHOS_AGENT_NATS_URL": websocketURL,
		"EURYPHOS_AGENT_NATS_SERVER_NAME": "127.0.0.1",
		"EURYPHOS_AGENT_NATS_CA_FILE": rootsPath,
		"EURYPHOS_AGENT_NATS_DEPLOYMENT_ID": deploymentID,
		"EURYPHOS_AGENT_NATS_BROKER_IDENTITIES": "spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats",
	}
	enrollmentEnvironment := make(map[string]string, len(natsEnvironment)+1)
	for key, value := range natsEnvironment {
		enrollmentEnvironment[key] = value
	}
	enrollmentEnvironment["EURYPHOS_AGENT_BOOTSTRAP_TOKEN"] = bootstrapToken
	agentCommand := exec.Command(
		agentBinary,
		"--config", agentConfigPath,
		"--enroll-once",
		"--nats-bootstrap",
	)
	agentCommand.Env = environmentWithOverrides(enrollmentEnvironment)
	agentOutput, err := agentCommand.CombinedOutput()
	bootstrapToken = ""
	if err != nil {
		t.Fatalf("actual Agent NATS enrollment failed: %v\nAgent output:\n%s\nNATS output:\n%s", err, agentOutput, brokerOutput.String())
	}

	var saved struct {
		DeviceID string "json:\"device_id\""
		DeviceToken string "json:\"device_token\""
		DevicePrivateKeyFile string "json:\"device_private_key_file\""
		DeviceCSRFile string "json:\"device_csr_file\""
		DeviceCertificateFile string "json:\"device_certificate_file\""
	}
	configBytes, err := os.ReadFile(agentConfigPath)
	if err != nil {
		t.Fatalf("read persisted Agent enrollment config: %v", err)
	}
	if err := json.Unmarshal(configBytes, &saved); err != nil {
		t.Fatalf("decode persisted Agent enrollment config: %v", err)
	}
	if len(saved.DeviceID) != 36 || len(saved.DeviceToken) != 64 ||
		saved.DevicePrivateKeyFile == "" || saved.DeviceCSRFile == "" || saved.DeviceCertificateFile == "" {
		t.Fatalf("Agent persisted incomplete enrollment credentials or identity paths: %+v", saved)
	}
	privateKeyInfo, err := os.Stat(saved.DevicePrivateKeyFile)
	if err != nil {
		t.Fatalf("inspect Agent private identity key: %v", err)
	}
	if privateKeyInfo.Mode().Perm() != 0600 {
		t.Fatalf("Agent private identity key mode = %04o, want 0600", privateKeyInfo.Mode().Perm())
	}
	csrPEM, err := os.ReadFile(saved.DeviceCSRFile)
	if err != nil {
		t.Fatalf("Agent did not persist its locally generated CSR: %v", err)
	}
	if err := pki.ValidateEndpointDeviceCSR(csrPEM, saved.DeviceID); err != nil {
		t.Fatalf("Agent-generated CSR is not bound to its assigned device UUID: %v", err)
	}
	certificateInfo, err := os.Stat(saved.DeviceCertificateFile)
	if err != nil {
		t.Fatalf("Agent did not persist its NATS-issued device certificate: %v", err)
	}
	if certificateInfo.Mode().Perm() != 0600 {
		t.Fatalf("Agent certificate file mode = %04o, want 0600", certificateInfo.Mode().Perm())
	}
	certificateChain, err := os.ReadFile(saved.DeviceCertificateFile)
	if err != nil {
		t.Fatalf("read Agent NATS-issued certificate chain: %v", err)
	}
	certificateMetadata, err := inspectIssuedEndpointCertificate(saved.DeviceID, certificateChain)
	if err != nil {
		t.Fatalf("Agent stored a certificate that does not match its assigned UUID: %v", err)
	}

	var hostname, osFamily, osVersion, storedTokenHash, status string
	if err := db.QueryRowContext(dbCtx,
		"SELECT hostname,os_family,os_version,token_hash,status FROM devices WHERE id=?",
		saved.DeviceID).Scan(&hostname, &osFamily, &osVersion, &storedTokenHash, &status); err != nil {
		t.Fatalf("Server did not persist the Agent device: %v", err)
	}
	if hostname == "" || (osFamily != "linux" && osFamily != "windows" && osFamily != "macos") ||
		storedTokenHash != hash(saved.DeviceToken) || status != "approved" {
		t.Fatalf("Server device row does not match Agent enrollment: hostname=%q os_family=%q token_hash_matches=%t status=%q",
			hostname, osFamily, storedTokenHash == hash(saved.DeviceToken), status)
	}
	var auditCount int
	var sourceIP, details string
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*),max(source_ip),max(details_json) FROM audit_log WHERE event_type='device.enrolled' AND target_id=?",
		saved.DeviceID).Scan(&auditCount, &sourceIP, &details); err != nil {
		t.Fatalf("read Server enrollment audit record: %v", err)
	}
	if auditCount != 1 || sourceIP != "127.0.0.1" || !strings.Contains(details, "\"transport\":\"nats\"") {
		t.Fatalf("Server enrollment audit does not match the NATS exchange: count=%d source_ip=%q details=%s",
			auditCount, sourceIP, details)
	}

	var issuedCSRHash, issuedChain, issuedFingerprint, issuedSerial, issuedSourceIP, issuedDetails string
	if err := db.QueryRowContext(dbCtx,
		"SELECT c.csr_sha256,c.certificate_chain_pem,c.fingerprint_sha256,c.serial_number,a.source_ip,a.details_json FROM device_certificate_identities c JOIN audit_log a ON a.target_id=c.device_id AND a.event_type='device.certificate.issued' WHERE c.device_id=?",
		saved.DeviceID,
	).Scan(&issuedCSRHash, &issuedChain, &issuedFingerprint, &issuedSerial, &issuedSourceIP, &issuedDetails); err != nil {
		t.Fatalf("Server did not persist the NATS-issued device certificate and audit: %v", err)
	}
	csrDigest := sha256.Sum256(csrPEM)
	if issuedCSRHash != hex.EncodeToString(csrDigest[:]) || issuedChain != string(certificateChain) ||
		issuedFingerprint != certificateMetadata.FingerprintSHA256 || issuedSerial != certificateMetadata.SerialNumber ||
		issuedSourceIP != "127.0.0.1" || !strings.Contains(issuedDetails, "\"transport\":\"nats\"") {
		t.Fatalf("Server certificate record/audit does not match Agent's NATS certificate: csr=%t chain=%t fingerprint=%t serial=%t source=%q details=%s",
			issuedCSRHash == hex.EncodeToString(csrDigest[:]), issuedChain == string(certificateChain),
			issuedFingerprint == certificateMetadata.FingerprintSHA256, issuedSerial == certificateMetadata.SerialNumber,
			issuedSourceIP, issuedDetails)
	}
	var deviceCount int
	if err := db.QueryRowContext(dbCtx, "SELECT count(*) FROM devices").Scan(&deviceCount); err != nil || deviceCount != 1 {
		t.Fatalf("expected exactly one enrolled device, count=%d err=%v", deviceCount, err)
	}
	server.natsBootstrapSessionsMu.Lock()
	remainingSessions := len(server.natsBootstrapSessions)
	server.natsBootstrapSessionsMu.Unlock()
	if remainingSessions != 0 {
		t.Fatalf("successful Agent enrollment left %d unconsumed bootstrap sessions", remainingSessions)
	}

	// The authorization diagnostic refreshes the signed device CRL through
	// the existing mTLS endpoint. Keep that endpoint available to this runtime
	// test: NATS CRL distribution remains a tracked #173 migration gap. The
	// test issuer below uses the production 365-day endpoint certificate
	// lifetime so automatic renewal cannot interrupt the NATS receipt exercise.
	crlServer := httptest.NewUnstartedServer(deviceMTLSRoutes(server))
	crlServerCertificate, err := tls.X509KeyPair(serverChain, serverRequest.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("load temporary CRL API certificate: %v", err)
	}
	crlClientRoots := x509.NewCertPool()
	if !crlClientRoots.AppendCertsFromPEM(root.CertificatePEM) {
		t.Fatal("load endpoint device CA for temporary CRL API")
	}
	crlServer.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		Certificates: []tls.Certificate{crlServerCertificate},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs: crlClientRoots,
	}
	crlServer.StartTLS()
	defer crlServer.Close()

	originalAgentConfig, err := os.ReadFile(agentConfigPath)
	if err != nil {
		t.Fatalf("read NATS-only Agent config before CRL diagnostic: %v", err)
	}
	var crlDiagnosticConfig map[string]any
	if err := json.Unmarshal(originalAgentConfig, &crlDiagnosticConfig); err != nil {
		t.Fatalf("decode Agent config before CRL diagnostic: %v", err)
	}
	if agentAPIURL, ok := crlDiagnosticConfig["agent_api_url"].(string); ok && agentAPIURL != "" {
		t.Fatalf("baseline Agent config is not NATS-only: agent_api_url=%q", agentAPIURL)
	}
	crlDiagnosticConfig["agent_api_url"] = crlServer.URL
	crlDiagnosticConfig["server_ca_file"] = rootsPath
	crlDiagnosticConfig["server_url"] = crlServer.URL
	crlDiagnosticBytes, err := json.Marshal(crlDiagnosticConfig)
	if err != nil {
		t.Fatalf("encode temporary CRL diagnostic Agent config: %v", err)
	}
	if err := os.WriteFile(agentConfigPath, crlDiagnosticBytes, 0600); err != nil {
		t.Fatalf("write temporary CRL diagnostic Agent config: %v", err)
	}

	// The newly issued per-device certificate must authenticate through the
	// production NATS auth callout, receive only its own subjects, and be
	// denied access to a different device's publish and subscribe subjects.
	deviceAuthCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-auth-check")
	deviceAuthCommand.Env = environmentWithOverrides(natsEnvironment)
	deviceAuthOutput, err := deviceAuthCommand.CombinedOutput()
	if err != nil {
		t.Fatalf("actual Agent certificate-authenticated NATS session failed: %v\nAgent output:\n%s\nNATS output:\n%s", err, deviceAuthOutput, brokerOutput.String())
	}
	if !strings.Contains(string(deviceAuthOutput), "own-device NATS permissions verified") {
		t.Fatalf("Agent did not confirm device-scoped NATS permissions: %s", deviceAuthOutput)
	}

	// Exercise the Server durable-acceptance handler through the real WSS broker
	// using the device certificate issued during this Agent enrollment.
	devicePrivateKeyPEM, err := os.ReadFile(saved.DevicePrivateKeyFile)
	if err != nil {
		t.Fatalf("read enrolled Agent private key for acceptance test: %v", err)
	}
	deviceTLSIdentity, err := tls.X509KeyPair(certificateChain, devicePrivateKeyPEM)
	if err != nil {
		t.Fatalf("load enrolled Agent certificate for acceptance test: %v", err)
	}
	deviceBrokerRoots := x509.NewCertPool()
	if !deviceBrokerRoots.AppendCertsFromPEM(root.CertificatePEM) {
		t.Fatal("load broker CA for device acceptance test")
	}
	deviceNATSTLS := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		RootCAs:      deviceBrokerRoots,
		ServerName:   "127.0.0.1",
		Certificates: []tls.Certificate{deviceTLSIdentity},
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("NATS broker did not present a certificate")
			}
			leaf := state.PeerCertificates[0]
			if len(leaf.URIs) != 1 ||
				leaf.URIs[0].String() != "spiffe://euryphos/"+deploymentID+"/"+nodeID+"/nats" {
				return errors.New("NATS broker certificate did not match the exact deployment identity")
			}
			return nil
		},
	}
	deviceInboxPrefix := "_INBOX.EURY." + strings.Repeat("c", 32)
	deviceNATSConnection, err := nats.Connect(
		websocketURL,
		nats.Secure(deviceNATSTLS),
		nats.Timeout(3*time.Second),
		nats.Name(deviceInboxPrefix),
		nats.CustomInboxPrefix(deviceInboxPrefix),
		nats.MaxReconnects(0),
	)
	if err != nil {
		t.Fatalf("connect enrolled device to NATS for durable acceptance: %v", err)
	}
	defer deviceNATSConnection.Close()

	// Exercise certificate-renewal staging through the real pinned NATS
	// broker using the Agent certificate and its per-device subject ACL. This
	// covers the authenticated NATS dispatcher and SQL transaction, not only
	// the unit-level envelope/handler contract.
	renewalWindow, err := server.endpointDeviceCertificateRenewalWindow(dbCtx)
	if err != nil {
		t.Fatalf("read Server endpoint certificate renewal window: %v", err)
	}
	var originalCertificateExpiry string
	if err := db.QueryRowContext(dbCtx,
		"SELECT expires_at FROM device_certificate_identities WHERE device_id=?",
		saved.DeviceID,
	).Scan(&originalCertificateExpiry); err != nil {
		t.Fatalf("read enrolled device certificate expiry before renewal test: %v", err)
	}
	testCertificateExpiry := time.Now().UTC().Add(renewalWindow / 2).Format(time.RFC3339Nano)
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		testCertificateExpiry, saved.DeviceID,
	); err != nil {
		t.Fatalf("move test device certificate into the renewal window: %v", err)
	}
	renewalCSR := newEndpointRenewalCSR(t, saved.DeviceID)
	renewalRequest := natsDeviceCertificateRenewalStageRequest{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsDeviceCertificateRenewalStageRequestType,
		MessageID: "77777777-7777-4777-8777-777777777777",
		DeviceID: saved.DeviceID,
		CSRPEM: string(renewalCSR),
		RequestedAt: time.Now().UTC(),
	}
	renewalPayload, err := encodeNATSDeviceCertificateRenewalStageRequest(renewalRequest)
	if err != nil {
		t.Fatalf("encode live NATS endpoint certificate renewal: %v", err)
	}
	renewalSubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	renewalReply, err := deviceNATSConnection.Request(renewalSubject, renewalPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("stage endpoint certificate renewal over authenticated NATS: %v", err)
	}
	renewalAck, err := decodeNATSDeviceCertificateRenewalStageAck(renewalReply.Data)
	if err != nil {
		t.Fatalf("decode live NATS endpoint certificate renewal acknowledgement: %v", err)
	}
	if !renewalAck.Accepted || renewalAck.HTTPStatus != http.StatusCreated ||
		renewalAck.MessageID != renewalRequest.MessageID || renewalAck.DeviceID != saved.DeviceID ||
		renewalAck.Response == nil || renewalAck.Response.Status != "staged" ||
		renewalAck.Response.DeviceID != saved.DeviceID || renewalAck.Response.Idempotent {
		t.Fatalf("unexpected live NATS renewal-stage acknowledgement: %+v", renewalAck)
	}
	renewalRetry := renewalRequest
	renewalRetry.MessageID = "88888888-8888-4888-8888-888888888888"
	renewalRetryPayload, err := encodeNATSDeviceCertificateRenewalStageRequest(renewalRetry)
	if err != nil {
		t.Fatalf("encode idempotent NATS renewal-stage retry: %v", err)
	}
	renewalRetryReply, err := deviceNATSConnection.Request(renewalSubject, renewalRetryPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("retry endpoint certificate renewal over authenticated NATS: %v", err)
	}
	renewalRetryAck, err := decodeNATSDeviceCertificateRenewalStageAck(renewalRetryReply.Data)
	if err != nil {
		t.Fatalf("decode idempotent NATS renewal-stage acknowledgement: %v", err)
	}
	if !renewalRetryAck.Accepted || renewalRetryAck.HTTPStatus != http.StatusOK ||
		renewalRetryAck.MessageID != renewalRetry.MessageID ||
		renewalRetryAck.Response == nil || !renewalRetryAck.Response.Idempotent ||
		renewalRetryAck.Response.RotationID != renewalAck.Response.RotationID ||
		renewalRetryAck.Response.CertificateChainPEM != renewalAck.Response.CertificateChainPEM {
		t.Fatalf("NATS renewal-stage retry did not return the original staged certificate: first=%+v retry=%+v",
			renewalAck, renewalRetryAck)
	}
	var renewalAuditDetails, renewalAuditSourceIP, renewalAuditUserAgent string
	if err := db.QueryRowContext(dbCtx,
		"SELECT details_json,source_ip,user_agent FROM audit_log WHERE event_type='device.certificate.renewal.staged' AND target_type='device_certificate_rotation' AND target_id=? ORDER BY occurred_at DESC LIMIT 1",
		renewalAck.Response.RotationID,
	).Scan(&renewalAuditDetails, &renewalAuditSourceIP, &renewalAuditUserAgent); err != nil {
		t.Fatalf("read NATS renewal-stage audit record: %v", err)
	}
	if !strings.Contains(renewalAuditDetails, `"transport":"nats"`) {
		t.Fatalf("renewal-stage audit did not record the authenticated NATS transport: %s", renewalAuditDetails)
	}
	if renewalAuditSourceIP != "" {
		t.Fatalf("NATS renewal audit falsely attributed Server-side source IP %q to the Agent", renewalAuditSourceIP)
	}
	if renewalAuditUserAgent != "Euryphos Agent NATS certificate renewal" {
		t.Fatalf("NATS renewal audit user agent=%q, want NATS renewal marker", renewalAuditUserAgent)
	}
	// Keep this integration test isolated from the later Agent runtime: the
	// following tests exercise the active certificate, not the staged candidate.
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_rotations SET status='cancelled',cancelled_at=? WHERE id=? AND status='staged'",
		time.Now().UTC().Format(time.RFC3339Nano), renewalAck.Response.RotationID,
	); err != nil {
		t.Fatalf("close the staged test rotation before subsequent runtime tests: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		originalCertificateExpiry, saved.DeviceID,
	); err != nil {
		t.Fatalf("restore enrolled device certificate expiry after renewal test: %v", err)
	}

	// Exercise authoritative Job claim acquisition through the authenticated
	// device connection. The request ID is deliberately reused to simulate a
	// lost reply; the Server must return the original claim and attempt number.
	const claimJobID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		claimJobID, "inventory.refresh", `{"categories":["os"]}`,
	); err != nil {
		t.Fatalf("seed Job for live NATS claim: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')",
		claimJobID, saved.DeviceID,
	); err != nil {
		t.Fatalf("seed target for live NATS claim: %v", err)
	}
	claimRequest := natsJobClaimRequestMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobClaimRequestType,
		MessageID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		DeviceID: saved.DeviceID,
		RequestedAt: time.Now().UTC(),
	}
	claimPayload, err := encodeNATSJobClaimRequest(claimRequest)
	if err != nil {
		t.Fatalf("encode live NATS Job claim request: %v", err)
	}
	claimSubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	claimReply, err := deviceNATSConnection.Request(claimSubject, claimPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request Job claim over authenticated NATS: %v", err)
	}
	claimAck, err := decodeNATSJobClaimAck(claimReply.Data)
	if err != nil {
		t.Fatalf("decode live NATS Job claim acknowledgement: %v", err)
	}
	if !claimAck.Accepted || claimAck.Status != "claimed" || claimAck.Job == nil ||
		claimAck.MessageID != claimRequest.MessageID || claimAck.DeviceID != saved.DeviceID ||
		claimAck.Job.ID != claimJobID || claimAck.Job.Attempt != 1 ||
		claimAck.Job.ClaimID == "" {
		t.Fatalf("unexpected live NATS Job claim acknowledgement: %+v", claimAck)
	}
	retryClaimReply, err := deviceNATSConnection.Request(claimSubject, claimPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("retry NATS Job claim after simulated lost reply: %v", err)
	}
	retryClaimAck, err := decodeNATSJobClaimAck(retryClaimReply.Data)
	if err != nil {
		t.Fatalf("decode idempotent NATS Job claim acknowledgement: %v", err)
	}
	if !retryClaimAck.Accepted || retryClaimAck.Job == nil ||
		retryClaimAck.Job.ID != claimAck.Job.ID ||
		retryClaimAck.Job.ClaimID != claimAck.Job.ClaimID ||
		retryClaimAck.Job.Attempt != claimAck.Job.Attempt ||
		retryClaimAck.MessageID != claimRequest.MessageID {
		t.Fatalf("duplicate NATS claim allocated a different claim: first=%+v retry=%+v", claimAck, retryClaimAck)
	}
	var claimAttemptCount, claimRequestCount int
	if err := db.QueryRowContext(dbCtx,
		"SELECT attempt_count FROM job_targets WHERE job_id=? AND device_id=?",
		claimJobID, saved.DeviceID,
	).Scan(&claimAttemptCount); err != nil {
		t.Fatalf("read live NATS claim attempt count: %v", err)
	}
	if claimAttemptCount != 1 {
		t.Fatalf("duplicate NATS claim incremented attempt count to %d, want 1", claimAttemptCount)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM job_claim_requests WHERE device_id=? AND request_id=? AND status='issued'",
		saved.DeviceID, claimRequest.MessageID,
	).Scan(&claimRequestCount); err != nil {
		t.Fatalf("read live NATS claim request ledger: %v", err)
	}
	if claimRequestCount != 1 {
		t.Fatalf("live NATS claim request ledger has %d rows, want exactly one", claimRequestCount)
	}

	// Exercise compressed inventory upload on the authenticated device
	// session. The reply can be lost and replayed without duplicating history.
	inventoryObservedAt := time.Now().UTC()
	inventoryPayload := []byte(`{"collection_status":"unavailable","services":[],"source":"nats-e2e"}`)
	inventoryRequest := natsInventoryUploadMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsInventoryUploadType,
		MessageID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		DeviceID: saved.DeviceID,
		Category: "services",
		ObservedAt: inventoryObservedAt,
	}
	inventoryWire, err := encodeNATSInventoryUpload(inventoryRequest, inventoryPayload)
	if err != nil {
		t.Fatalf("encode live NATS inventory upload: %v", err)
	}
	inventorySubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	inventoryReply, err := deviceNATSConnection.Request(inventorySubject, inventoryWire, 5*time.Second)
	if err != nil {
		t.Fatalf("upload inventory over authenticated NATS: %v", err)
	}
	inventoryAck, err := decodeNATSInventoryUploadAck(inventoryReply.Data)
	if err != nil {
		t.Fatalf("decode live NATS inventory acknowledgement: %v", err)
	}
	if !inventoryAck.Accepted || inventoryAck.Status != "recorded" ||
		inventoryAck.MessageID != inventoryRequest.MessageID ||
		inventoryAck.DeviceID != saved.DeviceID || inventoryAck.Category != inventoryRequest.Category ||
		inventoryAck.PayloadSHA256 != natsInventoryPayloadSHA256(inventoryPayload) {
		t.Fatalf("unexpected live NATS inventory acknowledgement: %+v", inventoryAck)
	}
	inventoryRetryReply, err := deviceNATSConnection.Request(inventorySubject, inventoryWire, 5*time.Second)
	if err != nil {
		t.Fatalf("retry live NATS inventory after simulated lost reply: %v", err)
	}
	inventoryRetryAck, err := decodeNATSInventoryUploadAck(inventoryRetryReply.Data)
	if err != nil {
		t.Fatalf("decode idempotent live NATS inventory acknowledgement: %v", err)
	}
	if !inventoryRetryAck.Accepted || inventoryRetryAck.Status != "duplicate_ignored" ||
		inventoryRetryAck.MessageID != inventoryRequest.MessageID {
		t.Fatalf("unexpected duplicate NATS inventory acknowledgement: %+v", inventoryRetryAck)
	}
	var inventoryHistoryCount, inventoryReceiptCount int
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM device_inventory_history WHERE device_id=? AND category='services'",
		saved.DeviceID,
	).Scan(&inventoryHistoryCount); err != nil {
		t.Fatalf("read live NATS inventory history: %v", err)
	}
	if inventoryHistoryCount != 1 {
		t.Fatalf("duplicate live NATS inventory created %d history rows, want one", inventoryHistoryCount)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM nats_inventory_receipts WHERE device_id=? AND message_id=?",
		saved.DeviceID, inventoryRequest.MessageID,
	).Scan(&inventoryReceiptCount); err != nil {
		t.Fatalf("read live NATS inventory receipt: %v", err)
	}
	if inventoryReceiptCount != 1 {
		t.Fatalf("live NATS inventory receipt count=%d, want one", inventoryReceiptCount)
	}
	staleRequest := inventoryRequest
	staleRequest.MessageID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	staleRequest.ObservedAt = inventoryObservedAt.Add(-time.Minute)
	inventoryStalePayload := []byte(`{"collection_status":"unavailable","services":[],"source":"stale-nats-e2e"}`)
	staleWire, err := encodeNATSInventoryUpload(staleRequest, inventoryStalePayload)
	if err != nil {
		t.Fatalf("encode stale live NATS inventory upload: %v", err)
	}
	staleReply, err := deviceNATSConnection.Request(inventorySubject, staleWire, 5*time.Second)
	if err != nil {
		t.Fatalf("send stale live NATS inventory upload: %v", err)
	}
	staleAck, err := decodeNATSInventoryUploadAck(staleReply.Data)
	if err != nil {
		t.Fatalf("decode terminal stale inventory acknowledgement: %v", err)
	}
	if !staleAck.Accepted || staleAck.Status != "stale_ignored" {
		t.Fatalf("stale live NATS inventory was not safely retired: %+v", staleAck)
	}
	var storedInventory string
	if err := db.QueryRowContext(dbCtx,
		"SELECT payload FROM device_inventory WHERE device_id=? AND category='services'",
		saved.DeviceID,
	).Scan(&storedInventory); err != nil {
		t.Fatalf("read current live NATS inventory: %v", err)
	}
	if storedInventory != string(inventoryPayload) {
		t.Fatalf("stale inventory replaced current snapshot: %s", storedInventory)
	}

	const acceptanceJobID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	const acceptanceClaimID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	const acceptanceID = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		acceptanceJobID, "inventory.refresh", "{}",
	); err != nil {
		t.Fatalf("seed Job for live NATS durable acceptance: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,updated_at) VALUES(?,?,'received',?,1,CURRENT_TIMESTAMP)",
		acceptanceJobID, saved.DeviceID, acceptanceClaimID,
	); err != nil {
		t.Fatalf("seed received target for live NATS durable acceptance: %v", err)
	}
	acceptedAt := time.Now().UTC().Format(time.RFC3339Nano)
	acceptanceMessage := natsJobAcceptanceMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobAcceptanceType,
		MessageID:       "12345678-1234-4234-8234-123456789abc",
		DeviceID:        saved.DeviceID,
		JobID:           acceptanceJobID,
		ClaimID:         acceptanceClaimID,
		AcceptanceID:    acceptanceID,
		AcceptedAt:      acceptedAt,
	}
	acceptancePayload, err := encodeNATSJobAcceptance(acceptanceMessage)
	if err != nil {
		t.Fatalf("encode live NATS durable acceptance: %v", err)
	}
	acceptanceSubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	acceptanceReply, err := deviceNATSConnection.Request(acceptanceSubject, acceptancePayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request durable Job acceptance over authenticated NATS: %v", err)
	}
	acceptanceAck, err := decodeNATSJobAcceptanceAck(acceptanceReply.Data)
	if err != nil {
		t.Fatalf("decode Server durable NATS acceptance acknowledgement: %v", err)
	}
	if !acceptanceAck.Accepted || acceptanceAck.Status != "accepted" ||
		acceptanceAck.AcceptanceID != acceptanceID || acceptanceAck.AcceptedAt != acceptedAt {
		t.Fatalf("unexpected first durable NATS acceptance acknowledgement: %+v", acceptanceAck)
	}

	// A lost ACK/restart retry uses a fresh message ID but the same durable
	// receipt. The Server must return already_recorded without a second audit.
	acceptanceMessage.MessageID = "87654321-4321-4321-8321-cba987654321"
	retryPayload, err := encodeNATSJobAcceptance(acceptanceMessage)
	if err != nil {
		t.Fatalf("encode idempotent NATS acceptance retry: %v", err)
	}
	retryReply, err := deviceNATSConnection.Request(acceptanceSubject, retryPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request idempotent NATS acceptance retry: %v", err)
	}
	retryAck, err := decodeNATSJobAcceptanceAck(retryReply.Data)
	if err != nil {
		t.Fatalf("decode idempotent NATS acceptance acknowledgement: %v", err)
	}
	if !retryAck.Accepted || retryAck.Status != "already_recorded" ||
		retryAck.MessageID != acceptanceMessage.MessageID {
		t.Fatalf("unexpected idempotent NATS acceptance acknowledgement: %+v", retryAck)
	}
	var storedAcceptedAt, storedAcceptanceID string
	if err := db.QueryRowContext(dbCtx,
		"SELECT accepted_at,acceptance_id FROM job_targets WHERE job_id=? AND device_id=?",
		acceptanceJobID, saved.DeviceID,
	).Scan(&storedAcceptedAt, &storedAcceptanceID); err != nil {
		t.Fatalf("read persisted live NATS durable acceptance: %v", err)
	}
	if storedAcceptedAt != acceptedAt || storedAcceptanceID != acceptanceID {
		t.Fatalf("persisted NATS acceptance changed: accepted_at=%q acceptance_id=%q", storedAcceptedAt, storedAcceptanceID)
	}
	var acceptanceAuditCount int
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM audit_log WHERE event_type='job.execution.accepted' AND target_id=?",
		acceptanceJobID,
	).Scan(&acceptanceAuditCount); err != nil {
		t.Fatalf("read live NATS acceptance audit: %v", err)
	}
	if acceptanceAuditCount != 1 {
		t.Fatalf("live NATS durable acceptance audit rows=%d, want 1", acceptanceAuditCount)
	}

	// The same authenticated device session now reports the execution-start
	// receipt. The Server must apply its claim-bound SQL transition and reply
	// on the private per-session inbox, then treat a lost-reply retry as an
	// idempotent heartbeat without creating a second audit event.
	startedMessage := natsJobStartedMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobStartedType,
		MessageID:       "99999999-9999-4999-8999-999999999999",
		DeviceID:        saved.DeviceID,
		JobID:           acceptanceJobID,
		ClaimID:         acceptanceClaimID,
		StartedAt:       time.Now().UTC(),
	}
	startedPayload, err := encodeNATSJobStarted(startedMessage)
	if err != nil {
		t.Fatalf("encode live NATS Job-start receipt: %v", err)
	}
	startedReply, err := deviceNATSConnection.Request(acceptanceSubject, startedPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request Job-start acknowledgement over authenticated NATS: %v", err)
	}
	startedAck, err := decodeNATSJobStartedAck(startedReply.Data)
	if err != nil {
		t.Fatalf("decode live NATS Job-start acknowledgement: %v", err)
	}
	if !startedAck.Accepted || startedAck.Status != "recorded" ||
		startedAck.MessageID != startedMessage.MessageID ||
		startedAck.JobID != startedMessage.JobID ||
		startedAck.ClaimID != startedMessage.ClaimID ||
		startedAck.DeviceID != startedMessage.DeviceID {
		t.Fatalf("unexpected live NATS Job-start acknowledgement: %+v", startedAck)
	}
	retryStartedReply, err := deviceNATSConnection.Request(acceptanceSubject, startedPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request idempotent NATS Job-start retry: %v", err)
	}
	retryStartedAck, err := decodeNATSJobStartedAck(retryStartedReply.Data)
	if err != nil {
		t.Fatalf("decode idempotent NATS Job-start acknowledgement: %v", err)
	}
	if !retryStartedAck.Accepted || retryStartedAck.Status != "heartbeat_recorded" ||
		retryStartedAck.MessageID != startedMessage.MessageID {
		t.Fatalf("unexpected idempotent NATS Job-start acknowledgement: %+v", retryStartedAck)
	}
	var startedTargetStatus string
	if err := db.QueryRowContext(dbCtx,
		"SELECT status FROM job_targets WHERE job_id=? AND device_id=?",
		acceptanceJobID, saved.DeviceID,
	).Scan(&startedTargetStatus); err != nil {
		t.Fatalf("read live NATS Job-start target state: %v", err)
	}
	if startedTargetStatus != "running" {
		t.Fatalf("live NATS Job-start target state=%q, want running", startedTargetStatus)
	}
	var startedAuditCount int
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM audit_log WHERE event_type='job.execution.result' AND target_id=?",
		acceptanceJobID,
	).Scan(&startedAuditCount); err != nil {
		t.Fatalf("read live NATS Job-start audit: %v", err)
	}
	if startedAuditCount != 1 {
		t.Fatalf("live NATS Job-start retries created %d audit rows, want exactly one", startedAuditCount)
	}

	// The normal Agent service now owns a persistent certificate-authenticated
	// connection. Run its explicit lifecycle check to verify startup readiness
	// and graceful drain/shutdown without changing the HTTP business loop.
	runtimeCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-runtime-check")
	runtimeCommand.Env = environmentWithOverrides(natsEnvironment)
	runtimeOutput, err := runtimeCommand.CombinedOutput()
	if err != nil {
		t.Fatalf("Agent persistent NATS runtime lifecycle failed: %v\\nAgent output:\\n%s\\nNATS output:\\n%s", err, runtimeOutput, brokerOutput.String())
	}
	if !strings.Contains(string(runtimeOutput), "NATS runtime connected and shut down cleanly") {
		t.Fatalf("Agent did not confirm persistent NATS readiness and graceful shutdown: %s", runtimeOutput)
	}

	// Record the initial presence values before the normal Agent cycle starts.
	// The following check-in must update them over NATS while no HTTPS Agent API
	// listener is running.
	var initialLastSeen, initialFirstConnected, initialLastConnected sql.NullString
	if err := db.QueryRowContext(dbCtx,
		"SELECT last_seen,first_connected_at,last_connected_at FROM devices WHERE id=?",
		saved.DeviceID,
	).Scan(&initialLastSeen, &initialFirstConnected, &initialLastConnected); err != nil {
		t.Fatalf("read initial device presence before NATS heartbeat: %v", err)
	}

	// Exercise the normal long-running Agent process, not only the diagnostic.
	// It must retain the certificate-authenticated session, recover after a
	// broker restart, and drain when the service receives SIGINT.
	agentRuntimeCommand := exec.Command(agentBinary, "--config", agentConfigPath)
	agentRuntimeCommand.Env = environmentWithOverrides(natsEnvironment)
	var agentRuntimeOutput lockedTestBuffer
	agentRuntimeCommand.Stdout = &agentRuntimeOutput
	agentRuntimeCommand.Stderr = &agentRuntimeOutput
	if err := agentRuntimeCommand.Start(); err != nil {
		t.Fatalf("start normal Agent service with persistent NATS runtime: %v", err)
	}
	agentRuntimeWait := make(chan error, 1)
	go func() { agentRuntimeWait <- agentRuntimeCommand.Wait() }()
	waitForAgentOutput(t, &agentRuntimeOutput, "device certificate session connected", agentRuntimeWait, 15*time.Second)

	presenceDeadline := time.Now().Add(15 * time.Second)
	var natsLastSeen, natsFirstConnected, natsLastConnected sql.NullString
	for time.Now().Before(presenceDeadline) {
		err := db.QueryRowContext(dbCtx,
			"SELECT last_seen,first_connected_at,last_connected_at FROM devices WHERE id=?",
			saved.DeviceID,
		).Scan(&natsLastSeen, &natsFirstConnected, &natsLastConnected)
		if err != nil {
			t.Fatalf("read device presence after NATS session connection: %v", err)
		}
		if natsLastSeen.Valid &&
			(!initialLastSeen.Valid || natsLastSeen.String != initialLastSeen.String) &&
			natsFirstConnected.Valid && natsLastConnected.Valid {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !natsLastSeen.Valid ||
		(initialLastSeen.Valid && natsLastSeen.String == initialLastSeen.String) ||
		!natsFirstConnected.Valid || !natsLastConnected.Valid {
		t.Fatalf("NATS device heartbeat did not update presence while HTTPS heartbeat was unavailable: initial=(%#v,%#v,%#v) current=(%#v,%#v,%#v) Agent output=%s",
			initialLastSeen, initialFirstConnected, initialLastConnected,
			natsLastSeen, natsFirstConnected, natsLastConnected, agentRuntimeOutput.String())
	}

	// Keep the complete Agent results consumer active. Only suppress the
	// work-receipt reply after its SQL commit, modelling a lost response without
	// disabling device heartbeat, Policy sync, Job claims or other result ACKs.
	if server.natsReceiptSubscription == nil {
		t.Fatal("Master results subscription handle was not retained")
	}
	var dropWorkReceiptReply atomic.Bool
	dropWorkReceiptReply.Store(true)
	server.natsWorkReceiptReplyOverride = func(message *nats.Msg, payload []byte) error {
		if dropWorkReceiptReply.Load() {
			return nil // SQL is committed; deliberately lose this one reply.
		}
		return message.Respond(payload)
	}

	// Persist a per-device notification in the same SQL transaction as its job.
	// The Agent must encrypt it locally and send an application receipt before
	// the outbox row can transition to acknowledged.
	outboxJobID := "77777777-7777-4777-8777-777777777777"
	outboxTx, err := db.BeginTx(dbCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outboxTx.ExecContext(dbCtx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", outboxJobID, "inventory.refresh", "{}"); err != nil {
		_ = outboxTx.Rollback()
		t.Fatal(err)
	}
	if _, err := outboxTx.ExecContext(dbCtx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", outboxJobID, saved.DeviceID); err != nil {
		_ = outboxTx.Rollback()
		t.Fatal(err)
	}
	if count, err := enqueueNATSWorkAvailableMessages(dbCtx, outboxTx, outboxJobID, time.Now().UTC()); err != nil || count != 1 {
		_ = outboxTx.Rollback()
		t.Fatalf("enqueue transactional NATS work notification: count=%d err=%v", count, err)
	}
	if err := outboxTx.Commit(); err != nil {
		t.Fatal(err)
	}
	var outboxMessageID string
	if err := db.QueryRowContext(dbCtx, "SELECT message_id FROM nats_message_outbox WHERE job_id=? AND device_id=?", outboxJobID, saved.DeviceID).Scan(&outboxMessageID); err != nil {
		t.Fatal(err)
	}
	agentStateDBPath := filepath.Join(agentDir, "agent-state.db")
	waitForNATSOutboxPublishedOrAcknowledged(t, db, outboxJobID, outboxMessageID, 1, 12*time.Second)
	waitForAgentNATSInboxEntry(t, agentStateDBPath, "nats_inbox:"+outboxMessageID, natsOutboxRetryDelay+10*time.Second, &agentRuntimeOutput, &brokerOutput)
	waitForNATSOutboxAcknowledgement(t, db, outboxJobID, outboxMessageID, 1, 12*time.Second)
	waitForAgentOutput(t, &agentRuntimeOutput, "work receipt retry deferred", agentRuntimeWait, 8*time.Second)

	// The Server has committed the receipt but its response was deliberately
	// dropped. The Agent must retain the encrypted entry across process restart
	// and recover it with an idempotent already_acknowledged ACK.
	if err := agentRuntimeCommand.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal Agent process before lost-receipt restart: %v", err)
	}
	select {
	case err := <-agentRuntimeWait:
		if err != nil {
			t.Fatalf("Agent did not stop cleanly before restart: %v; output=%s", err, agentRuntimeOutput.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Agent did not exit after SIGINT before lost-receipt restart")
	}

	agentStateDB, err := sql.Open("sqlite", agentStateDBPath)
	if err != nil {
		t.Fatalf("open persisted Agent inbox database after process stop: %v", err)
	}
	var inboxEntries int
	inboxStateKey := "nats_inbox:" + outboxMessageID
	if err := agentStateDB.QueryRowContext(dbCtx,
		"SELECT count(*) FROM encrypted_state WHERE state_key=?", inboxStateKey,
	).Scan(&inboxEntries); err != nil {
		_ = agentStateDB.Close()
		t.Fatalf("inspect durable encrypted Agent inbox entry after restart: %v", err)
	}
	if inboxEntries != 1 {
		_ = agentStateDB.Close()
		t.Fatalf("Agent inbox durable entry count before restart=%d, want exactly 1", inboxEntries)
	}
	if err := agentStateDB.Close(); err != nil {
		t.Fatalf("close Agent state database inspection handle: %v", err)
	}

	dropWorkReceiptReply.Store(false)
	processRestartOutputOffset := len(agentRuntimeOutput.String())
	agentRuntimeCommand = exec.Command(agentBinary, "--config", agentConfigPath)
	agentRuntimeCommand.Env = environmentWithOverrides(natsEnvironment)
	agentRuntimeCommand.Stdout = &agentRuntimeOutput
	agentRuntimeCommand.Stderr = &agentRuntimeOutput
	if err := agentRuntimeCommand.Start(); err != nil {
		t.Fatalf("restart normal Agent process with same encrypted journal: %v", err)
	}
	agentRuntimeWait = make(chan error, 1)
	go func() { agentRuntimeWait <- agentRuntimeCommand.Wait() }()
	waitForAgentOutputAfter(t, &agentRuntimeOutput, processRestartOutputOffset,
		[]string{"device certificate session connected"}, agentRuntimeWait, 15*time.Second)

	// The results subscription never went offline. Once the restarted Agent
	// has its own certificate-authenticated session, it retries the retained
	// receipt; the Server returns already_acknowledged for the committed row.
	waitForNATSOutboxAcknowledgement(t, db, outboxJobID, outboxMessageID, 1, 12*time.Second)
	waitForAgentNATSInboxAbsence(t, agentStateDBPath, inboxStateKey, 12*time.Second)

	// The replay used the existing encrypted inbox row rather than inserting
	// another entry. The Agent retires that row only after the Server's
	// correlated request/reply confirms the SQL outbox receipt commit.
	agentStateDB, err = sql.Open("sqlite", agentStateDBPath)
	if err != nil {
		t.Fatalf("reopen Agent inbox database after replay: %v", err)
	}
	if err := agentStateDB.QueryRowContext(dbCtx,
		"SELECT count(*) FROM encrypted_state WHERE state_key=?", inboxStateKey,
	).Scan(&inboxEntries); err != nil {
		_ = agentStateDB.Close()
		t.Fatalf("verify deduplicated inbox entry after Agent restart: %v", err)
	}
	if inboxEntries != 0 {
		_ = agentStateDB.Close()
		t.Fatalf("Agent inbox entry count after Server receipt ACK=%d, want 0", inboxEntries)
	}
	if err := agentStateDB.Close(); err != nil {
		t.Fatalf("close Agent state database after replay check: %v", err)
	}

	// Exercise the paired Policy assignment-change wake over the real pinned
	// broker and enrolled Agent. A receipt proves the Agent first persisted the
	// wake in its encrypted inbox, then signalled its existing sync cycle.
	policyWake := natsPolicySyncWakeMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncWakeType,
		MessageID:       uuid(),
		AssignmentID:    uuid(),
		DeviceID:        saved.DeviceID,
		Change:          "assigned",
		CreatedAt:       time.Now().UTC(),
	}
	policyWakePayload, err := encodeNATSPolicySyncWakeMessage(policyWake)
	if err != nil {
		t.Fatalf("encode live Policy-sync wake: %v", err)
	}
	policyWakeSubject, err := natsWorkAvailableSubject(saved.DeviceID)
	if err != nil {
		t.Fatalf("build live Policy-sync wake subject: %v", err)
	}
	policyWakeTime := policyWake.CreatedAt.Format(time.RFC3339Nano)
	if _, err := db.ExecContext(dbCtx, `INSERT INTO nats_policy_wake_outbox(
		message_id,assignment_id,device_id,change_type,subject,payload_json,status,created_at,updated_at
	) VALUES(?,?,?,?,?,?,'pending',?,?)`,
		policyWake.MessageID, policyWake.AssignmentID, policyWake.DeviceID, policyWake.Change,
		policyWakeSubject, string(policyWakePayload), policyWakeTime, policyWakeTime,
	); err != nil {
		t.Fatalf("persist live Policy-sync wake outbox event: %v", err)
	}
	// The Agent's ordinary cycle may sync and retire a Policy wake entry
	// before the test can observe it in SQLite. The correlated wake receipt is
	// emitted only after the Agent has persisted the event in its encrypted
	// inbox, so the durable Server outbox acknowledgement is the race-free
	// proof of the persist-before-ack contract.
	policyWakeDeadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(policyWakeDeadline) {
		var wakeStatus string
		if err := db.QueryRowContext(dbCtx,
			"SELECT status FROM nats_policy_wake_outbox WHERE message_id=?",
			policyWake.MessageID,
		).Scan(&wakeStatus); err != nil {
			t.Fatalf("read live Policy-sync wake outbox state: %v", err)
		}
		if wakeStatus == "acknowledged" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var policyWakeStatus string
	if err := db.QueryRowContext(dbCtx,
		"SELECT status FROM nats_policy_wake_outbox WHERE message_id=?",
		policyWake.MessageID,
	).Scan(&policyWakeStatus); err != nil {
		t.Fatalf("read final live Policy-sync wake acknowledgement: %v", err)
	}
	if policyWakeStatus != "acknowledged" {
		t.Fatalf("live Policy-sync wake was not acknowledged after encrypted inbox persistence: status=%q Agent output=%s NATS output=%s",
			policyWakeStatus, agentRuntimeOutput.String(), brokerOutput.String())
	}

	preRestartBrokerServerID := controlConnection.ConnectedServerId()
	if !nkeys.IsValidPublicServerKey(preRestartBrokerServerID) ||
		masterConnection.ConnectedServerId() != preRestartBrokerServerID {
		t.Fatalf("pre-restart broker IDs are invalid or differ: control=%q master=%q",
			preRestartBrokerServerID, masterConnection.ConnectedServerId())
	}
	var preRestartControlConnectionID, preRestartControlCertificateSerial string
	if err := db.QueryRowContext(dbCtx, `SELECT connection_id, certificate_serial_hex
		FROM nats_authenticated_sessions
		WHERE broker_server_id=? AND identity_type='control'
		ORDER BY authenticated_at_unix DESC LIMIT 1`, preRestartBrokerServerID,
	).Scan(&preRestartControlConnectionID, &preRestartControlCertificateSerial); err != nil {
		t.Fatalf("read pre-restart broker-control session: %v", err)
	}
	preRestartControlCID, err := strconv.ParseUint(preRestartControlConnectionID, 10, 64)
	if err != nil || preRestartControlCID == 0 || preRestartControlCertificateSerial == "" {
		t.Fatalf("pre-restart control session identity is invalid: cid=%q serial=%q err=%v",
			preRestartControlConnectionID, preRestartControlCertificateSerial, err)
	}

	if err := command.Process.Kill(); err != nil {
		t.Fatalf("stop NATS broker to exercise Agent reconnect: %v", err)
	}
	select {
	case <-brokerWait:
		brokerExited = true
	case <-time.After(5 * time.Second):
		t.Fatal("NATS broker did not stop for reconnect qualification")
	}
	waitForAgentOutput(t, &agentRuntimeOutput, "connection lost; reconnecting", agentRuntimeWait, 10*time.Second)
	reconnectOutputOffset := len(agentRuntimeOutput.String())
	command = exec.Command(natsBinary, "-c", configPath)
	command.Stdout = &brokerOutput
	command.Stderr = &brokerOutput
	if err := command.Start(); err != nil {
		t.Fatalf("restart NATS broker for Agent reconnect qualification: %v", err)
	}
	brokerWait = make(chan error, 1)
	go func() { brokerWait <- command.Wait() }()
	brokerExited = false
	waitForNATSListener(t, nativePort, brokerWait, &brokerExited, &brokerOutput)
	waitForNATSListener(t, websocketPort, brokerWait, &brokerExited, &brokerOutput)
	waitForAgentOutputAfter(t, &agentRuntimeOutput, reconnectOutputOffset,
		[]string{"device certificate session reconnected", "device certificate session connected"},
		agentRuntimeWait, 20*time.Second)

	brokerGenerationDeadline := time.Now().Add(25 * time.Second)
	var postRestartBrokerServerID string
	var postRestartControlRows, postRestartMasterRows int
	for time.Now().Before(brokerGenerationDeadline) {
		postRestartBrokerServerID = controlConnection.ConnectedServerId()
		if controlConnection.IsConnected() && masterConnection.IsConnected() &&
			nkeys.IsValidPublicServerKey(postRestartBrokerServerID) &&
			postRestartBrokerServerID != preRestartBrokerServerID &&
			masterConnection.ConnectedServerId() == postRestartBrokerServerID {
			controlErr := db.QueryRowContext(dbCtx,
				"SELECT COUNT(*) FROM nats_authenticated_sessions WHERE broker_server_id=? AND identity_type='control'",
				postRestartBrokerServerID,
			).Scan(&postRestartControlRows)
			masterErr := db.QueryRowContext(dbCtx,
				"SELECT COUNT(*) FROM nats_authenticated_sessions WHERE broker_server_id=? AND identity_type='master'",
				postRestartBrokerServerID,
			).Scan(&postRestartMasterRows)
			if controlErr == nil && masterErr == nil && postRestartControlRows > 0 && postRestartMasterRows > 0 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !nkeys.IsValidPublicServerKey(postRestartBrokerServerID) ||
		postRestartBrokerServerID == preRestartBrokerServerID ||
		!controlConnection.IsConnected() || !masterConnection.IsConnected() ||
		masterConnection.ConnectedServerId() != postRestartBrokerServerID ||
		postRestartControlRows == 0 || postRestartMasterRows == 0 {
		t.Fatalf("control/Master sessions did not reauthenticate on a new broker generation: old=%q new=%q control_rows=%d master_rows=%d broker=%s",
			preRestartBrokerServerID, postRestartBrokerServerID, postRestartControlRows, postRestartMasterRows, brokerOutput.String())
	}

	staleGenerationKickErr := kickNATSAuthenticatedSession(dbCtx, controlConnection, registeredNATSRevocationSession{
		BrokerServerID: preRestartBrokerServerID,
		ConnectionID: preRestartControlCID,
		CertificateSerialHex: preRestartControlCertificateSerial,
	})
	if staleGenerationKickErr == nil || !strings.Contains(staleGenerationKickErr.Error(), "refusing KICK for stale or different broker generation") {
		t.Fatalf("old broker-generation CID was not rejected before KICK on the new process: %v", staleGenerationKickErr)
	}
	if err := server.reconcileNATSRevokedSessions(dbCtx); err != nil {
		t.Fatalf("reconcile session registry after live broker process restart: %v", err)
	}
	var staleGenerationRows int
	if err := db.QueryRowContext(dbCtx,
		"SELECT COUNT(*) FROM nats_authenticated_sessions WHERE broker_server_id<>?",
		postRestartBrokerServerID,
	).Scan(&staleGenerationRows); err != nil {
		t.Fatalf("count stale broker-generation session rows after restart: %v", err)
	}
	if staleGenerationRows != 0 {
		t.Fatalf("session registry retained %d prior-generation rows after broker restart", staleGenerationRows)
	}

	// Requeue the same message ID after the broker restart. The Agent should
	// recognize the encrypted inbox duplicate and re-acknowledge it.
	if _, err := db.ExecContext(dbCtx,
		"UPDATE nats_message_outbox SET status='pending',last_published_at=NULL,acknowledged_at=NULL WHERE message_id=?",
		outboxMessageID,
	); err != nil {
		t.Fatal(err)
	}
	waitForNATSOutboxAcknowledgement(t, db, outboxJobID, outboxMessageID, 3, 12*time.Second)

	// The prior Agent-restart test proved a dropped receipt is recovered by
	// the same Master runtime. Now stop the complete Master NATS auth/receipt/
	// outbox runtime after publishing a second event but before its SQL publish
	// status is committed. Recreate the Server runtime with the same SQLite DB,
	// broker identity and auth-callout signing key, then prove the outbox row is
	// replayed with exactly the original identity and acknowledged.
	masterRestartJobID := "34343434-3434-4434-8434-343434343434"
	masterRestartTx, err := db.BeginTx(dbCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := masterRestartTx.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", masterRestartJobID, "inventory.refresh", "{}"); err != nil {
		_ = masterRestartTx.Rollback()
		t.Fatal(err)
	}
	if _, err := masterRestartTx.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", masterRestartJobID, saved.DeviceID); err != nil {
		_ = masterRestartTx.Rollback()
		t.Fatal(err)
	}
	if count, err := enqueueNATSWorkAvailableMessages(dbCtx, masterRestartTx, masterRestartJobID, time.Now().UTC()); err != nil || count != 1 {
		_ = masterRestartTx.Rollback()
		t.Fatalf("enqueue outbox message for Master-runtime restart: count=%d err=%v", count, err)
	}
	if err := masterRestartTx.Commit(); err != nil {
		t.Fatal(err)
	}
	var masterRestartMessageID, masterRestartSubject, masterRestartPayload string
	var masterRestartStatus string
	var masterRestartAttempts int
	if err := db.QueryRowContext(dbCtx, `SELECT message_id,subject,payload_json,status,publish_attempts
		FROM nats_message_outbox WHERE job_id=? AND device_id=?`,
		masterRestartJobID, saved.DeviceID,
	).Scan(&masterRestartMessageID,&masterRestartSubject,&masterRestartPayload,&masterRestartStatus,&masterRestartAttempts); err != nil {
		t.Fatal(err)
	}
	if masterRestartStatus != "pending" || masterRestartAttempts != 0 {
		t.Fatalf("new Master-restart outbox state=%q/%d; want pending/0",masterRestartStatus,masterRestartAttempts)
	}
	if server.natsReceiptSubscription == nil {
		t.Fatal("Master receipt subscription handle was not retained before restart")
	}
	if err := server.natsReceiptSubscription.Unsubscribe(); err != nil {
		t.Fatalf("disable receipt consumption for Master restart window: %v",err)
	}
	if err := masterConnection.FlushTimeout(2*time.Second); err != nil {
		t.Fatalf("confirm receipt subscription is disabled for Master restart window: %v",err)
	}
	// Publish and flush directly, deliberately bypassing the dispatcher's
	// post-flush SQL update to model a Master crash in that exact window.
	if err := masterConnection.Publish(masterRestartSubject, []byte(masterRestartPayload)); err != nil {
		t.Fatalf("publish outbox payload before simulated Master crash: %v",err)
	}
	if err := masterConnection.FlushTimeout(2*time.Second); err != nil {
		t.Fatalf("flush outbox payload before simulated Master crash: %v",err)
	}
	waitForAgentNATSInboxEntry(t, agentStateDBPath, "nats_inbox:"+masterRestartMessageID, 12*time.Second)
	if err := db.QueryRowContext(dbCtx,
		"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=?",
		masterRestartMessageID).Scan(&masterRestartStatus,&masterRestartAttempts); err != nil {
		t.Fatal(err)
	}
	if masterRestartStatus != "pending" || masterRestartAttempts != 0 {
		t.Fatalf("publish-before-outbox-mark crash window became %q/%d; want pending/0",masterRestartStatus,masterRestartAttempts)
	}

	// Stop dispatcher and auth-callout subscriptions, then close the old
	// Master and responder connections. SQLite and the Agent WSS session stay alive.
	cancelDelivery()
	server.natsDeliveryWG.Wait()
	// The responder is restarting, so deliberately close the existing control
	// session and establish a fresh CRL-authorized control session afterwards.
	controlConnection.Close()
	server.natsControlConn = nil
	server.stopNATSAuthCallout()
	masterConnection.Close()
	server.natsReceiptSubscription = nil

	// Restore the isolated responder first. The operational Master must not
	// connect until the callback listener has been re-established.
	restartedAuthConnection, err := nats.Connect(
		serverURL,
		nats.Secure(authTLS),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos NATS auth responder restart"),
	)
	if err != nil {
		t.Fatalf("reconnect isolated auth responder: %v\\n%s", err, brokerOutput.String())
	}
	restartedAuthIssuer, err := nkeys.FromSeed(authIssuerSeed)
	if err != nil {
		restartedAuthConnection.Close()
		t.Fatalf("restore NATS auth-callout signing identity: %v", err)
	}
	restartedIssuerPublicKey, err := restartedAuthIssuer.PublicKey()
	if err != nil || restartedIssuerPublicKey != authIssuerPublicKey {
		restartedAuthIssuer.Wipe()
		restartedAuthConnection.Close()
		t.Fatalf("restored auth-callout issuer differs from broker configuration: public=%q err=%v", restartedIssuerPublicKey, err)
	}
	restartedEncryptionKey, err := nkeys.FromSeed(authEncryptionKeySeed)
	if err != nil {
		restartedAuthIssuer.Wipe()
		restartedAuthConnection.Close()
		t.Fatalf("restore NATS auth-callout encryption identity: %v", err)
	}
	server = &Server{
		db: db,
		natsAuthConn: restartedAuthConnection,
		natsControlConn: nil,
		natsAuthEncryptionKey: restartedEncryptionKey,
		agentBootstrapTokenHash: bootstrapTokenHash,
		deviceCertificateIssuer: deviceIssuer,
		natsAuthStoreLoader: testNATSAuthStoreLoader,
		natsControlAuthenticator: testNATSControlAuthenticator,
		masterNATSAuthenticator: func(ctx context.Context, chain []*x509.Certificate) error {
			if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
				return errors.New("Master client certificate chain is incomplete")
			}
			if !bytes.Equal(chain[0].Raw, masterLeafCertificate.Raw) ||
				!bytes.Equal(chain[1].Raw, intermediateTestCertificate.Raw) {
				return errors.New("presented certificate is not the active test Master identity")
			}
			leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
			if _, err := pki.ValidateCertificateRevocation(leafPEM, intermediateCertificate, currentCRL.Load().([]byte), time.Now().UTC()); err != nil {
				return fmt.Errorf("Master test certificate failed CRL validation: %w", err)
			}
			return ctx.Err()
		},
		deviceMTLSRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, currentCRL.Load().([]byte), nil
		},
	}
	if err := server.startNATSAuthCalloutWithIssuer(restartedAuthIssuer, restartedEncryptionKey); err != nil {
		server.stopNATSAuthCallout()
		t.Fatalf("restart isolated NATS auth responder: %v", err)
	}
	restartedControlConnection, err := nats.Connect(
		serverURL,
		nats.Secure(controlTLS),
		nats.Timeout(3*time.Second),
		nats.MaxReconnects(-1),
		nats.Name("Euryphos NATS broker-control restart"),
	)
	if err != nil {
		server.stopNATSAuthCallout()
		t.Fatalf("reconnect broker-control through restarted auth callback: %v\\n%s", err, brokerOutput.String())
	}
	server.natsControlConn = restartedControlConnection
	defer restartedControlConnection.Close()

	masterConnection, err = nats.Connect(
		serverURL,
		nats.Secure(masterTLS),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos Master Restart"),
	)
	if err != nil {
		server.stopNATSAuthCallout()
		t.Fatalf("reconnect Master through restarted auth callback: %v\\n%s", err, brokerOutput.String())
	}
	server.natsConn = masterConnection
	if err := server.startNATSBootstrap(); err != nil {
		server.stopNATSAuthCallout()
		masterConnection.Close()
		t.Fatalf("restart Master bootstrap handler: %v", err)
	}
	restartedDeliveryCtx, cancelRestartedDelivery := context.WithCancel(context.Background())
	defer cancelRestartedDelivery()
	if err := server.startNATSOutboxDelivery(restartedDeliveryCtx); err != nil {
		server.stopNATSAuthCallout()
		masterConnection.Close()
		t.Fatalf("restart Master NATS receipt/outbox delivery: %v", err)
	}
	waitForNATSOutboxAcknowledgement(t,db,masterRestartJobID,masterRestartMessageID,1,12*time.Second)

	var replayMessageID,replaySubject,replayPayload,replayStatus string
	var replayAttempts int
	if err := db.QueryRowContext(dbCtx,`SELECT message_id,subject,payload_json,status,publish_attempts
		FROM nats_message_outbox WHERE job_id=? AND device_id=?`,
		masterRestartJobID,saved.DeviceID,
	).Scan(&replayMessageID,&replaySubject,&replayPayload,&replayStatus,&replayAttempts); err != nil {
		t.Fatal(err)
	}
	// A fast application receipt can win the race against the dispatcher's
	// post-flush SQL update. In that case the row is already acknowledged and
	// publish_attempts may remain zero; the stable identity and terminal
	// acknowledgement are the authoritative recovery evidence. The Agent
	// retires its encrypted work inbox only after this committed receipt ACK.
	if replayMessageID != masterRestartMessageID || replaySubject != masterRestartSubject ||
		replayPayload != masterRestartPayload || replayStatus != "acknowledged" || replayAttempts > 1 {
		t.Fatalf("Master restart outbox replay changed identity/state: id=%q subject=%q status=%q attempts=%d",
			replayMessageID,replaySubject,replayStatus,replayAttempts)
	}
	waitForAgentNATSInboxAbsence(t,agentStateDBPath,"nats_inbox:"+masterRestartMessageID,5*time.Second)

	// Exercise the terminal-result request/reply with the enrolled endpoint's
	// actual device certificate. The Server routes it through jobResult, so
	// claim validation, auditing and duplicate-terminal handling are identical
	// to the existing HTTPS API.
	deviceCertificate, err := os.ReadFile(saved.DeviceCertificateFile)
	if err != nil {
		t.Fatalf("read Agent certificate for result transport test: %v", err)
	}
	devicePrivateKey, err := os.ReadFile(saved.DevicePrivateKeyFile)
	if err != nil {
		t.Fatalf("read Agent private key for result transport test: %v", err)
	}
	clientCertificate, err := tls.X509KeyPair(deviceCertificate, devicePrivateKey)
	if err != nil {
		t.Fatalf("load Agent result-test client identity: %v", err)
	}
	brokerRoots := x509.NewCertPool()
	if !brokerRoots.AppendCertsFromPEM(root.CertificatePEM) {
		t.Fatal("load NATS server trust root for Agent result-test client")
	}
	agentInboxPrefix := "_INBOX.EURY." + strings.ReplaceAll(uuid(), "-", "")
	resultClient, err := nats.Connect(websocketURL,
		nats.Secure(&tls.Config{
			MinVersion: tls.VersionTLS13,
			CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
			RootCAs: brokerRoots,
			Certificates: []tls.Certificate{clientCertificate},
			ServerName: "127.0.0.1",
			InsecureSkipVerify: false,
		}),
		nats.Timeout(5*time.Second),
		nats.MaxReconnects(0),
		nats.Name(agentInboxPrefix),
		nats.CustomInboxPrefix(agentInboxPrefix),
	)
	if err != nil {
		t.Fatalf("connect result-test client with Agent device certificate: %v", err)
	}
	defer resultClient.Close()

	resultJobID := "88888888-8888-4888-8888-888888888888"
	resultClaimID := "99999999-9999-4999-8999-999999999999"
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",
		resultJobID, "inventory.refresh", "{}",
	); err != nil {
		t.Fatalf("create SQL job for NATS result test: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)",
		resultJobID, saved.DeviceID, resultClaimID,
	); err != nil {
		t.Fatalf("create active SQL claim for NATS result test: %v", err)
	}
	resultMessage := natsJobResultMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobResultType,
		MessageID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		JobID: resultJobID,
		ClaimID: resultClaimID,
		DeviceID: saved.DeviceID,
		Status: "succeeded",
		Result: json.RawMessage(`{"transport":"nats","verified":true}`),
		EmittedAt: time.Now().UTC(),
	}
	resultPayload, err := json.Marshal(resultMessage)
	if err != nil {
		t.Fatal(err)
	}
	resultSubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	resultResponse, err := resultClient.Request(resultSubject, resultPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request terminal job result over authenticated NATS WSS: %v", err)
	}
	resultAck, err := decodeNATSJobResultAck(resultResponse.Data)
	if err != nil {
		t.Fatalf("decode Server NATS job result acknowledgement: %v", err)
	}
	if !resultAck.Accepted || resultAck.HTTPStatus != http.StatusOK ||
		resultAck.MessageID != resultMessage.MessageID || resultAck.JobID != resultJobID ||
		resultAck.ClaimID != resultClaimID || resultAck.DeviceID != saved.DeviceID {
		t.Fatalf("Server NATS job result acknowledgement does not match terminal claim: %+v", resultAck)
	}
	var finalTargetStatus, finalJobStatus, finalResult string
	if err := db.QueryRowContext(dbCtx,
		"SELECT status,result FROM job_targets WHERE job_id=? AND device_id=?",
		resultJobID, saved.DeviceID,
	).Scan(&finalTargetStatus, &finalResult); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(dbCtx, "SELECT status FROM jobs WHERE id=?", resultJobID).Scan(&finalJobStatus); err != nil {
		t.Fatal(err)
	}
	if finalTargetStatus != "succeeded" || finalJobStatus != "completed" ||
		!strings.Contains(finalResult, `"verified":true`) {
		t.Fatalf("NATS result did not commit matching SQL state: target=%q job=%q result=%s", finalTargetStatus, finalJobStatus, finalResult)
	}

	// The same terminal claim/message can be retried if its first reply was
	// lost. The SQL handler must return an idempotent acknowledgement.
	resultResponse, err = resultClient.Request(resultSubject, resultPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("retry committed NATS job result: %v", err)
	}
	resultAck, err = decodeNATSJobResultAck(resultResponse.Data)
	if err != nil || !resultAck.Accepted || resultAck.Status != "already_recorded" {
		t.Fatalf("duplicate terminal NATS result acknowledgement = %+v, err=%v", resultAck, err)
	}

	// Exercise running-job lease heartbeats over the same per-device results
	// subject and live authenticated session. SQL remains authoritative, and
	// the receiver must ignore replayed/lower sequence numbers.
	const heartbeatJobID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	const heartbeatClaimID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",
		heartbeatJobID, "inventory.refresh", "{}",
	); err != nil {
		t.Fatalf("create SQL job for NATS heartbeat test: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)",
		heartbeatJobID, saved.DeviceID, heartbeatClaimID,
	); err != nil {
		t.Fatalf("create active SQL claim for NATS heartbeat test: %v", err)
	}
	heartbeat := natsJobHeartbeatMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobHeartbeatType,
		MessageID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
		JobID: heartbeatJobID,
		ClaimID: heartbeatClaimID,
		DeviceID: saved.DeviceID,
		Sequence: 1,
	}
	heartbeatPayload, err := encodeNATSJobHeartbeat(heartbeat)
	if err != nil {
		t.Fatalf("encode NATS job heartbeat: %v", err)
	}
	heartbeatSubject := natsDeviceSubjectRoot + saved.DeviceID + ".results"
	heartbeatResponse, err := resultClient.Request(heartbeatSubject, heartbeatPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("send claim-bound NATS job heartbeat: %v", err)
	}
	var heartbeatAck natsJobHeartbeatAck
	if err := json.Unmarshal(heartbeatResponse.Data, &heartbeatAck); err != nil {
		t.Fatalf("decode NATS job heartbeat acknowledgement: %v", err)
	}
	if !heartbeatAck.Accepted || heartbeatAck.HTTPStatus != http.StatusOK ||
		heartbeatAck.MessageID != heartbeat.MessageID || heartbeatAck.JobID != heartbeat.JobID ||
		heartbeatAck.ClaimID != heartbeat.ClaimID || heartbeatAck.DeviceID != heartbeat.DeviceID ||
		heartbeatAck.Sequence != heartbeat.Sequence || heartbeatAck.Status != "heartbeat_recorded" {
		t.Fatalf("NATS job heartbeat acknowledgement does not match active claim: %+v", heartbeatAck)
	}
	var heartbeatSequence int64
	if err := db.QueryRowContext(dbCtx,
		"SELECT last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		heartbeatJobID, saved.DeviceID,
	).Scan(&heartbeatSequence); err != nil || heartbeatSequence != 1 {
		t.Fatalf("first NATS heartbeat SQL sequence = %d, err=%v; want 1", heartbeatSequence, err)
	}

	// An identical message/sequence retry returns an ACK but does not move the
	// server's monotonic sequence or create a second lease refresh.
	heartbeatResponse, err = resultClient.Request(heartbeatSubject, heartbeatPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("retry NATS job heartbeat: %v", err)
	}
	if err := json.Unmarshal(heartbeatResponse.Data, &heartbeatAck); err != nil {
		t.Fatal(err)
	}
	if !heartbeatAck.Accepted || heartbeatAck.Status != "duplicate_ignored" ||
		heartbeatAck.Sequence != 1 {
		t.Fatalf("duplicate NATS heartbeat acknowledgement = %+v", heartbeatAck)
	}

	heartbeat.MessageID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	heartbeat.Sequence = 2
	heartbeatPayload, err = encodeNATSJobHeartbeat(heartbeat)
	if err != nil {
		t.Fatal(err)
	}
	heartbeatResponse, err = resultClient.Request(heartbeatSubject, heartbeatPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("send next NATS job heartbeat: %v", err)
	}
	if err := json.Unmarshal(heartbeatResponse.Data, &heartbeatAck); err != nil {
		t.Fatal(err)
	}
	if !heartbeatAck.Accepted || heartbeatAck.Status != "heartbeat_recorded" ||
		heartbeatAck.Sequence != 2 {
		t.Fatalf("second NATS heartbeat acknowledgement = %+v", heartbeatAck)
	}

	// A heartbeat from an old delivery claim must not refresh a newer claim.
	staleHeartbeat := heartbeat
	staleHeartbeat.MessageID = "ffffffff-ffff-4fff-8fff-ffffffffffff"
	staleHeartbeat.ClaimID = "11111111-2222-4333-8444-555555555555"
	staleHeartbeat.Sequence = 3
	stalePayload, err := encodeNATSJobHeartbeat(staleHeartbeat)
	if err != nil {
		t.Fatal(err)
	}
	heartbeatResponse, err = resultClient.Request(heartbeatSubject, stalePayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request stale-claim NATS heartbeat acknowledgement: %v", err)
	}
	if err := json.Unmarshal(heartbeatResponse.Data, &heartbeatAck); err != nil {
		t.Fatal(err)
	}
	if heartbeatAck.Accepted || heartbeatAck.HTTPStatus != http.StatusConflict ||
		heartbeatAck.Error != "stale_job_claim" {
		t.Fatalf("stale-claim NATS heartbeat was not denied: %+v", heartbeatAck)
	}

	// A terminal target cannot be kept alive by a delayed heartbeat.
	if _, err := db.ExecContext(dbCtx,
		"UPDATE job_targets SET status='succeeded' WHERE job_id=? AND device_id=?",
		heartbeatJobID, saved.DeviceID,
	); err != nil {
		t.Fatal(err)
	}
	heartbeat.MessageID = "12121212-1212-4212-8212-121212121212"
	heartbeat.Sequence = 3
	heartbeatPayload, err = encodeNATSJobHeartbeat(heartbeat)
	if err != nil {
		t.Fatal(err)
	}
	heartbeatResponse, err = resultClient.Request(heartbeatSubject, heartbeatPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("request terminal-target NATS heartbeat acknowledgement: %v", err)
	}
	if err := json.Unmarshal(heartbeatResponse.Data, &heartbeatAck); err != nil {
		t.Fatal(err)
	}
	if heartbeatAck.Accepted || heartbeatAck.HTTPStatus != http.StatusConflict ||
		heartbeatAck.Error != "job_target_not_running" {
		t.Fatalf("terminal-target NATS heartbeat was not denied: %+v", heartbeatAck)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT last_heartbeat_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		heartbeatJobID, saved.DeviceID,
	).Scan(&heartbeatSequence); err != nil || heartbeatSequence != 2 {
		t.Fatalf("heartbeat sequence after stale/terminal requests = %d, err=%v; want 2", heartbeatSequence, err)
	}

	// Exercise execution-progress delivery using the same enrolled device
	// certificate, per-device results subject and SQL claim used by the Agent.
	const progressJobID = "abababab-abab-4bab-8bab-abababababab"
	const progressClaimID = "cdcdcdcd-cdcd-4dcd-8dcd-cdcdcdcdcdcd"
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')",
		progressJobID, "inventory.refresh", "{}",
	); err != nil {
		t.Fatalf("create SQL job for NATS progress test: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status,claim_id) VALUES(?,?,'running',?)",
		progressJobID, saved.DeviceID, progressClaimID,
	); err != nil {
		t.Fatalf("create active SQL claim for NATS progress test: %v", err)
	}
	progress := natsJobProgressMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobProgressType,
		MessageID: "efefefef-efef-4fef-8fef-efefefefefef",
		JobID: progressJobID,
		ClaimID: progressClaimID,
		DeviceID: saved.DeviceID,
		Sequence: 1,
		Stage: "preparing",
		Message: "The Agent accepted the job and is preparing execution.",
	}
	progressPayload, err := encodeNATSJobProgress(progress)
	if err != nil {
		t.Fatalf("encode NATS job progress: %v", err)
	}
	progressResponse, err := resultClient.Request(resultSubject, progressPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("send claim-bound NATS job progress: %v", err)
	}
	var progressAck natsJobProgressAck
	if err := json.Unmarshal(progressResponse.Data, &progressAck); err != nil {
		t.Fatalf("decode NATS job progress acknowledgement: %v", err)
	}
	if !progressAck.Accepted || progressAck.HTTPStatus != http.StatusOK ||
		progressAck.MessageID != progress.MessageID || progressAck.JobID != progress.JobID ||
		progressAck.ClaimID != progress.ClaimID || progressAck.DeviceID != progress.DeviceID ||
		progressAck.Sequence != progress.Sequence || progressAck.Status != "progress_recorded" {
		t.Fatalf("NATS job progress acknowledgement does not match active claim: %+v", progressAck)
	}
	var progressCount, progressCursor int64
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM job_progress_events WHERE job_id=? AND device_id=?",
		progressJobID, saved.DeviceID,
	).Scan(&progressCount); err != nil || progressCount != 1 {
		t.Fatalf("first NATS progress event count=%d err=%v; want 1", progressCount, err)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT last_progress_sequence FROM job_targets WHERE job_id=? AND device_id=?",
		progressJobID, saved.DeviceID,
	).Scan(&progressCursor); err != nil || progressCursor != 1 {
		t.Fatalf("first NATS progress cursor=%d err=%v; want 1", progressCursor, err)
	}

	// A lost acknowledgement causes the Agent to replay the same stable event.
	// The Server must ACK it without adding a second timeline entry.
	progressResponse, err = resultClient.Request(resultSubject, progressPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("retry committed NATS progress event: %v", err)
	}
	if err := json.Unmarshal(progressResponse.Data, &progressAck); err != nil {
		t.Fatal(err)
	}
	if !progressAck.Accepted || progressAck.Status != "duplicate_ignored" ||
		progressAck.MessageID != progress.MessageID || progressAck.Sequence != progress.Sequence {
		t.Fatalf("duplicate NATS progress acknowledgement = %+v", progressAck)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM job_progress_events WHERE job_id=? AND device_id=?",
		progressJobID, saved.DeviceID,
	).Scan(&progressCount); err != nil || progressCount != 1 {
		t.Fatalf("duplicate NATS progress created %d timeline rows (err=%v), want 1", progressCount, err)
	}
	progress.MessageID = "abababab-1111-4111-8111-222222222222"
	progress.Sequence = 2
	progress.Stage = "executing"
	progress.Message = "The requested action is executing."
	progressPayload, err = encodeNATSJobProgress(progress)
	if err != nil {
		t.Fatal(err)
	}
	progressResponse, err = resultClient.Request(resultSubject, progressPayload, 5*time.Second)
	if err != nil {
		t.Fatalf("send second NATS progress event: %v", err)
	}
	if err := json.Unmarshal(progressResponse.Data, &progressAck); err != nil {
		t.Fatal(err)
	}
	if !progressAck.Accepted || progressAck.Status != "progress_recorded" ||
		progressAck.Sequence != 2 {
		t.Fatalf("second NATS progress acknowledgement = %+v", progressAck)
	}
	if err := db.QueryRowContext(dbCtx,
		"SELECT count(*) FROM job_progress_events WHERE job_id=? AND device_id=?",
		progressJobID, saved.DeviceID,
	).Scan(&progressCount); err != nil || progressCount != 2 {
		t.Fatalf("progress timeline count=%d err=%v; want 2", progressCount, err)
	}

	// The earlier replay and broker-restart checks deliberately run without a
	// functioning HTTPS API. Now restart the Agent once with the minimal CA-verified
	// test API required by inventory, CRL and the still-transitional ordinary Job
	// result/progress paths. Force Cancel itself is delivered and acknowledged by NATS.
	if err := agentRuntimeCommand.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("stop Agent before enabling the remaining test API: %v", err)
	}
	select {
	case err := <-agentRuntimeWait:
		if err != nil {
			t.Fatalf("Agent did not stop before test API setup: %v\\n%s", err, agentRuntimeOutput.String())
		}
	case <-time.After(10 * time.Second):
		_ = agentRuntimeCommand.Process.Kill()
		t.Fatal("Agent did not stop before test API setup")
	}

	var allowJobClaims atomic.Bool
	configManager, err := NewConfigManager(dbCtx, db)
	if err != nil { t.Fatalf("initialize integration Server settings: %v", err) }
	server.config = configManager
	apiMux := http.NewServeMux()
	// Deliberately do not register the HTTPS device-heartbeat route. The
	// real Agent must use its versioned NATS check-in for ongoing presence.
	apiMux.HandleFunc("POST /api/v1/devices/{id}/inventory", server.deviceMTLSAuth(server.inventory))
	apiMux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/result", server.deviceMTLSAuth(server.jobResult))
	apiMux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/progress", server.deviceMTLSAuth(server.jobProgress))
	apiMux.HandleFunc("GET /api/v1/devices/{id}/jobs/next", server.deviceMTLSAuth(func(w http.ResponseWriter, r *http.Request) {
		if !allowJobClaims.Load() { write(w, http.StatusOK, response{"job": nil}); return }
		server.nextJob(w, r)
	}))
	apiMux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/accept", server.deviceMTLSAuth(server.acceptJob))
	apiCertificate, err := tls.X509KeyPair(serverChain, serverRequest.PrivateKeyPEM)
	if err != nil {
		t.Fatalf("load test HTTPS API certificate: %v", err)
	}
	apiServer := httptest.NewUnstartedServer(apiMux)
	apiClientRoots := x509.NewCertPool()
	if !apiClientRoots.AppendCertsFromPEM(root.CertificatePEM) { t.Fatal("load endpoint device CA for mTLS test API") }
	apiServer.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024, tls.X25519MLKEM768},
		Certificates: []tls.Certificate{apiCertificate}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: apiClientRoots,
	}
	apiServer.StartTLS()
	defer apiServer.Close()

	currentAgentConfigBytes, err := os.ReadFile(agentConfigPath)
	if err != nil {
		t.Fatalf("read enrolled Agent config before API setup: %v", err)
	}
	var forceCancelAgentConfig map[string]any
	if err := json.Unmarshal(currentAgentConfigBytes, &forceCancelAgentConfig); err != nil {
		t.Fatalf("decode enrolled Agent config before API setup: %v", err)
	}
	forceCancelAgentConfig["server_url"] = apiServer.URL
	forceCancelAgentConfig["server_ca_file"] = rootsPath
	forceCancelAgentConfig["agent_api_url"] = apiServer.URL
	forceCancelAgentConfig["interval_seconds"] = 5
	forceCancelAgentConfig["random_stagger_seconds"] = 0
	updatedAgentConfig, err := json.Marshal(forceCancelAgentConfig)
	if err != nil {
		t.Fatalf("encode Agent config with test API URL: %v", err)
	}
	if err := os.WriteFile(agentConfigPath, updatedAgentConfig, 0600); err != nil {
		t.Fatalf("write Agent test API configuration: %v", err)
	}

	// A test-only systemctl shim lets the real Agent execute the supported
	// service.control action without touching the host service manager. It
	// creates one long-lived child so Force Cancel must stop the full process
	// group, not just the command's root process.
	testWorkDir := t.TempDir()
	testBinDir := filepath.Join(testWorkDir, "bin")
	if err := os.MkdirAll(testBinDir, 0700); err != nil {
		t.Fatalf("create test service-manager directory: %v", err)
	}
	childPIDFile := filepath.Join(testWorkDir, "managed-child.pid")
	fakeSystemctl := "#!/bin/sh\n" +
		"set -eu\n" +
		"if [ \"$1\" != \"restart\" ] || [ \"$2\" != \"euryphos-agent\" ]; then\n" +
		"  echo \"unexpected systemctl arguments\" >&2\n" +
		"  exit 91\n" +
		"fi\n" +
		"sleep 90 &\n" +
		"child_pid=$!\n" +
		"printf '%s\\n' \"$child_pid\" > \"$EURYPHOS_TEST_CHILD_PID_FILE\"\n" +
		"wait \"$child_pid\"\n"
	fakeSystemctlPath := filepath.Join(testBinDir, "systemctl")
	if err := os.WriteFile(fakeSystemctlPath, []byte(fakeSystemctl), 0700); err != nil {
		t.Fatalf("write test systemctl shim: %v", err)
	}
	agentEnvironment := make(map[string]string, len(natsEnvironment)+2)
	for key, value := range natsEnvironment {
		agentEnvironment[key] = value
	}
	agentEnvironment["PATH"] = testBinDir + string(os.PathListSeparator) + os.Getenv("PATH")
	agentEnvironment["EURYPHOS_TEST_CHILD_PID_FILE"] = childPIDFile

	forceCancelAgentOutputOffset := len(agentRuntimeOutput.String())
	agentRuntimeCommand = exec.Command(agentBinary, "--config", agentConfigPath)
	agentRuntimeCommand.Env = environmentWithOverrides(agentEnvironment)
	agentRuntimeCommand.Stdout = &agentRuntimeOutput
	agentRuntimeCommand.Stderr = &agentRuntimeOutput
	if err := agentRuntimeCommand.Start(); err != nil {
		t.Fatalf("restart Agent with authenticated test API: %v", err)
	}
	agentRuntimeWait = make(chan error, 1)
	go func() { agentRuntimeWait <- agentRuntimeCommand.Wait() }()
	waitForAgentOutputAfter(t, &agentRuntimeOutput, forceCancelAgentOutputOffset,
		[]string{"device certificate session connected"}, agentRuntimeWait, 15*time.Second)

	allowJobClaims.Store(false)

	// Exercise the paired Force Cancel path against the actual Agent process,
	// authenticated per-device NATS session, durable Server outbox and
	// request/reply result acknowledgement. This target has no active claim,
	// so the test specifically proves that an unclaimed instruction is blocked
	// before it can be started.
	const forceCancelJobID = "a1a1a1a1-a1a1-41a1-81a1-a1a1a1a1a1a1"
	const forceCancelRequestID = "b2b2b2b2-b2b2-42b2-82b2-b2b2b2b2b2b2"
	const forceCancelMessageID = "c3c3c3c3-c3c3-43c3-83c3-c3c3c3c3c3c3"
	forceCancelNow := time.Now().UTC()
	forceCancel := natsJobForceCancelMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobForceCancelType,
		MessageID:       forceCancelMessageID,
		RequestID:       forceCancelRequestID,
		JobID:           forceCancelJobID,
		DeviceID:        saved.DeviceID,
		Reason:          "Integration test: prevent an unclaimed instruction from starting",
		RequestedAt:     forceCancelNow,
	}
	forceCancelPayload, err := encodeNATSJobForceCancelMessage(forceCancel)
	if err != nil {
		t.Fatalf("encode live Force Cancel control message: %v", err)
	}
	forceCancelSubject, err := natsJobForceCancelSubject(saved.DeviceID)
	if err != nil {
		t.Fatalf("construct live Force Cancel control subject: %v", err)
	}
	forceCancelTx, err := db.BeginTx(dbCtx, nil)
	if err != nil {
		t.Fatalf("begin Force Cancel integration transaction: %v", err)
	}
	if _, err := forceCancelTx.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		forceCancelJobID, "inventory.refresh", "{}"); err != nil {
		_ = forceCancelTx.Rollback()
		t.Fatalf("create queued Force Cancel integration job: %v", err)
	}
	if _, err := forceCancelTx.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')",
		forceCancelJobID, saved.DeviceID); err != nil {
		_ = forceCancelTx.Rollback()
		t.Fatalf("create unclaimed Force Cancel job target: %v", err)
	}
	if _, err := forceCancelTx.ExecContext(dbCtx,
		"INSERT INTO job_force_cancel_requests(id,job_id,requested_by,reason,status) VALUES(?,?,?,?,'requested')",
		forceCancelRequestID, forceCancelJobID, "integration-test", forceCancel.Reason); err != nil {
		_ = forceCancelTx.Rollback()
		t.Fatalf("persist Force Cancel request: %v", err)
	}
	if _, err := forceCancelTx.ExecContext(dbCtx,
		"INSERT INTO job_force_cancel_targets(request_id,message_id,job_id,device_id,claim_id,status,detail,result_json) VALUES(?,?,?,?,?,'requested','','{}')",
		forceCancelRequestID, forceCancelMessageID, forceCancelJobID, saved.DeviceID, ""); err != nil {
		_ = forceCancelTx.Rollback()
		t.Fatalf("persist Force Cancel device target: %v", err)
	}
	forceCancelTimestamp := forceCancelNow.Format(time.RFC3339Nano)
	if _, err := forceCancelTx.ExecContext(dbCtx,
		"INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,publish_attempts,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',0,'',?,?)",
		forceCancelMessageID, forceCancelJobID, saved.DeviceID, natsJobForceCancelType,
		forceCancelSubject, string(forceCancelPayload), forceCancelTimestamp, forceCancelTimestamp); err != nil {
		_ = forceCancelTx.Rollback()
		t.Fatalf("persist Force Cancel control outbox row: %v", err)
	}
	if err := forceCancelTx.Commit(); err != nil {
		t.Fatalf("commit Force Cancel integration request and outbox: %v", err)
	}

	forceCancelDeadline := time.Now().Add(20 * time.Second)
	var forceTargetStatus, jobTargetStatus, jobTargetError, requestStatus, forceOutboxStatus string
	for time.Now().Before(forceCancelDeadline) {
		err := db.QueryRowContext(dbCtx, "SELECT "+
			"(SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?),"+
			"(SELECT status FROM job_targets WHERE job_id=? AND device_id=?),"+
			"(SELECT COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?),"+
			"(SELECT status FROM job_force_cancel_requests WHERE id=?),"+
			"(SELECT status FROM nats_message_outbox WHERE message_id=?)",
			forceCancelRequestID, saved.DeviceID,
			forceCancelJobID, saved.DeviceID,
			forceCancelJobID, saved.DeviceID,
			forceCancelRequestID, forceCancelMessageID,
		).Scan(&forceTargetStatus, &jobTargetStatus, &jobTargetError, &requestStatus, &forceOutboxStatus)
		if err == nil && forceTargetStatus == "stopped" && jobTargetStatus == "cancelled" &&
			jobTargetError == "force_cancelled" && requestStatus == "completed" &&
			forceOutboxStatus == "acknowledged" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if forceTargetStatus != "stopped" || jobTargetStatus != "cancelled" ||
		jobTargetError != "force_cancelled" || requestStatus != "completed" ||
		forceOutboxStatus != "acknowledged" {
		t.Fatalf("live Force Cancel did not complete across Server, broker and Agent: target=%q job_target=%q job_error=%q request=%q outbox=%q Agent output=%s NATS output=%s",
			forceTargetStatus, jobTargetStatus, jobTargetError, requestStatus, forceOutboxStatus,
			agentRuntimeOutput.String(), brokerOutput.String())
	}
	forceAgentStateDB, err := sql.Open("sqlite", agentStateDBPath)
	if err != nil {
		t.Fatalf("open Agent journal after Force Cancel acknowledgement: %v", err)
	}
	var forceTombstones int
	// The Server commits its acknowledgement before the Agent receives the
	// response and deletes its local tombstone. Poll the Agent journal rather
	// than racing the two independent SQLite databases with a single read.
	tombstoneDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(tombstoneDeadline) {
		if err := forceAgentStateDB.QueryRowContext(dbCtx,
			"SELECT count(*) FROM encrypted_state WHERE state_key=?",
			"force_cancel:"+forceCancelRequestID,
		).Scan(&forceTombstones); err != nil {
			_ = forceAgentStateDB.Close()
			t.Fatalf("inspect acknowledged Force Cancel tombstone: %v", err)
		}
		if forceTombstones == 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := forceAgentStateDB.Close(); err != nil {
		t.Fatalf("close Agent journal after Force Cancel verification: %v", err)
	}
	if forceTombstones != 0 {
		t.Fatalf("Agent retained %d Force Cancel tombstones after acknowledgement propagation; want 0", forceTombstones)
	}
	// The following active-process cancellation must be driven by its NATS
	// control message, not the HTTPS reconciliation fallback.

	// Earlier outbox/restart fixtures deliberately remain queued so they can
	// exercise broker behavior. Retire only those per-device queued fixtures
	// before enabling real claim processing; otherwise the Agent could claim
	// an unrelated fixture before the active process test job is inserted.
	if _, err := db.ExecContext(dbCtx, `UPDATE job_targets
		SET status='cancelled',error='integration_fixture_retired',result='{}',updated_at=CURRENT_TIMESTAMP
		WHERE device_id=? AND status='queued'`, saved.DeviceID); err != nil {
		t.Fatalf("retire earlier queued integration fixtures: %v", err)
	}
	if _, err := db.ExecContext(dbCtx, `UPDATE jobs SET status='completed_with_errors'
		WHERE id IN (SELECT job_id FROM job_targets
			WHERE device_id=? AND status='cancelled' AND error='integration_fixture_retired')`,
		saved.DeviceID); err != nil {
		t.Fatalf("close earlier queued integration fixture jobs: %v", err)
	}
	allowJobClaims.Store(true)

	// Now exercise Force Cancel after the real Agent has claimed and started a
	// service.control instruction. The test systemctl shim starts a child
	// process; the Agent must terminate and verify the entire managed group.
	const activeJobID = "d4d4d4d4-d4d4-44d4-84d4-d4d4d4d4d4d4"
	const activeRequestID = "e5e5e5e5-e5e5-45e5-85e5-e5e5e5e5e5e5"
	const activeMessageID = "f6f6f6f6-f6f6-46f6-86f6-f6f6f6f6f6f6"
	activePayload, err := json.Marshal(map[string]any{
		"service_name": "euryphos-agent",
		"operation":    "restart",
	})
	if err != nil {
		t.Fatalf("encode active process test job payload: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
		activeJobID, "service.control", string(activePayload)); err != nil {
		t.Fatalf("create active process Force Cancel job: %v", err)
	}
	if _, err := db.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')",
		activeJobID, saved.DeviceID); err != nil {
		t.Fatalf("create active process Force Cancel target: %v", err)
	}

	activeStartDeadline := time.Now().Add(30 * time.Second)
	var activeClaimID string
	var activeTargetStatus string
	var activeChildPID int
	for time.Now().Before(activeStartDeadline) {
		err := db.QueryRowContext(dbCtx,
			"SELECT status,COALESCE(claim_id,'') FROM job_targets WHERE job_id=? AND device_id=?",
			activeJobID, saved.DeviceID,
		).Scan(&activeTargetStatus, &activeClaimID)
		if err == nil {
			if rawPID, readErr := os.ReadFile(childPIDFile); readErr == nil {
				activeChildPID, _ = strconv.Atoi(strings.TrimSpace(string(rawPID)))
			}
			if activeTargetStatus == "running" && activeClaimID != "" && activeChildPID > 0 {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if activeTargetStatus != "running" || activeClaimID == "" || activeChildPID <= 0 {
		t.Fatalf("Agent did not start the controlled process tree: target=%q claim=%q child_pid=%d output=%s",
			activeTargetStatus, activeClaimID, activeChildPID, agentRuntimeOutput.String())
	}
	if err := syscall.Kill(activeChildPID, 0); err != nil {
		t.Fatalf("controlled child process %d was not alive before Force Cancel: %v", activeChildPID, err)
	}

	// Disconnect the broker while the Agent still owns the active process
	// tree. Persist the Force Cancel request while both the Agent and Master
	// are disconnected; its SQL outbox row must remain pending until NATS
	// reconnects. No Agent-facing Force Cancel HTTPS route is registered, so only
	// the replayed device-scoped NATS control message can stop this active process.
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("stop NATS broker with active Agent process: %v", err)
	}
	select {
	case <-brokerWait:
		brokerExited = true
	case <-time.After(5 * time.Second):
		t.Fatal("NATS broker did not stop for Force Cancel replay qualification")
	}
	waitForAgentOutput(t, &agentRuntimeOutput, "connection lost; reconnecting", agentRuntimeWait, 10*time.Second)
	masterDisconnectDeadline := time.Now().Add(10 * time.Second)
	for masterConnection.IsConnected() && time.Now().Before(masterDisconnectDeadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if masterConnection.IsConnected() {
		t.Fatal("Master NATS connection did not disconnect before persisting Force Cancel replay fixture")
	}

	activeCancelNow := time.Now().UTC()
	activeCancel := natsJobForceCancelMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsJobForceCancelType,
		MessageID:       activeMessageID,
		RequestID:       activeRequestID,
		JobID:           activeJobID,
		ClaimID:         activeClaimID,
		DeviceID:        saved.DeviceID,
		Reason:          "Integration test: terminate active service-control process tree",
		RequestedAt:     activeCancelNow,
	}
	activeCancelPayload, err := encodeNATSJobForceCancelMessage(activeCancel)
	if err != nil {
		t.Fatalf("encode active Force Cancel control message: %v", err)
	}
	activeCancelSubject, err := natsJobForceCancelSubject(saved.DeviceID)
	if err != nil {
		t.Fatalf("construct active Force Cancel control subject: %v", err)
	}
	activeForceCancelTx, err := db.BeginTx(dbCtx, nil)
	if err != nil {
		t.Fatalf("begin active Force Cancel transaction: %v", err)
	}
	if _, err := activeForceCancelTx.ExecContext(dbCtx,
		"INSERT INTO job_force_cancel_requests(id,job_id,requested_by,reason,status) VALUES(?,?,?,?,'requested')",
		activeRequestID, activeJobID, "integration-test", activeCancel.Reason); err != nil {
		_ = activeForceCancelTx.Rollback()
		t.Fatalf("persist active Force Cancel request: %v", err)
	}
	if _, err := activeForceCancelTx.ExecContext(dbCtx,
		"INSERT INTO job_force_cancel_targets(request_id,message_id,job_id,device_id,claim_id,status,detail,result_json) VALUES(?,?,?,?,?,'requested','','{}')",
		activeRequestID, activeMessageID, activeJobID, saved.DeviceID, activeClaimID); err != nil {
		_ = activeForceCancelTx.Rollback()
		t.Fatalf("persist active Force Cancel target: %v", err)
	}
	activeTimestamp := activeCancelNow.Format(time.RFC3339Nano)
	if _, err := activeForceCancelTx.ExecContext(dbCtx,
		"INSERT INTO nats_message_outbox(message_id,job_id,device_id,message_type,subject,payload_json,status,publish_attempts,last_error,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',0,'',?,?)",
		activeMessageID, activeJobID, saved.DeviceID, natsJobForceCancelType,
		activeCancelSubject, string(activeCancelPayload), activeTimestamp, activeTimestamp); err != nil {
		_ = activeForceCancelTx.Rollback()
		t.Fatalf("persist active Force Cancel outbox row: %v", err)
	}
	if err := activeForceCancelTx.Commit(); err != nil {
		t.Fatalf("commit active Force Cancel request while NATS is unavailable: %v", err)
	}
	var offlineOutboxStatus string
	var offlinePublishAttempts int
	if err := db.QueryRowContext(dbCtx,
		"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=?",
		activeMessageID,
	).Scan(&offlineOutboxStatus, &offlinePublishAttempts); err != nil {
		t.Fatalf("inspect Force Cancel outbox while broker is offline: %v", err)
	}
	if offlineOutboxStatus != "pending" || offlinePublishAttempts != 0 {
		t.Fatalf("Force Cancel outbox changed while Master was disconnected: status=%q attempts=%d",
			offlineOutboxStatus, offlinePublishAttempts)
	}

	// Recreate the broker. Once the existing Agent session reconnects, the
	// Master dispatcher must publish the same stable control message from the
	// previously pending SQL outbox row.
	forceCancelReconnectOffset := len(agentRuntimeOutput.String())
	command = exec.Command(natsBinary, "-c", configPath)
	command.Stdout = &brokerOutput
	command.Stderr = &brokerOutput
	if err := command.Start(); err != nil {
		t.Fatalf("restart NATS broker for Force Cancel outbox replay: %v", err)
	}
	brokerWait = make(chan error, 1)
	go func() { brokerWait <- command.Wait() }()
	brokerExited = false
	waitForNATSListener(t, nativePort, brokerWait, &brokerExited, &brokerOutput)
	waitForNATSListener(t, websocketPort, brokerWait, &brokerExited, &brokerOutput)
	waitForAgentOutputAfter(t, &agentRuntimeOutput, forceCancelReconnectOffset,
		[]string{"device certificate session reconnected", "device certificate session connected"},
		agentRuntimeWait, 20*time.Second)

	activeCancelDeadline := time.Now().Add(25 * time.Second)
	var activeForceTargetStatus, activeJobTargetStatus, activeJobTargetError, activeRequestStatus, activeOutboxStatus string
	for time.Now().Before(activeCancelDeadline) {
		err := db.QueryRowContext(dbCtx, "SELECT "+
			"(SELECT status FROM job_force_cancel_targets WHERE request_id=? AND device_id=?),"+
			"(SELECT status FROM job_targets WHERE job_id=? AND device_id=?),"+
			"(SELECT COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?),"+
			"(SELECT status FROM job_force_cancel_requests WHERE id=?),"+
			"(SELECT status FROM nats_message_outbox WHERE message_id=?)",
			activeRequestID, saved.DeviceID,
			activeJobID, saved.DeviceID,
			activeJobID, saved.DeviceID,
			activeRequestID, activeMessageID,
		).Scan(&activeForceTargetStatus, &activeJobTargetStatus, &activeJobTargetError, &activeRequestStatus, &activeOutboxStatus)
		if err == nil && activeForceTargetStatus == "stopped" && activeJobTargetStatus == "cancelled" &&
			activeJobTargetError == "force_cancelled" && activeRequestStatus == "completed" &&
			activeOutboxStatus == "acknowledged" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if activeForceTargetStatus != "stopped" || activeJobTargetStatus != "cancelled" ||
		activeJobTargetError != "force_cancelled" || activeRequestStatus != "completed" ||
		activeOutboxStatus != "acknowledged" {
		t.Fatalf("active Force Cancel did not complete across Server, broker and Agent: target=%q job_target=%q job_error=%q request=%q outbox=%q Agent output=%s NATS output=%s",
			activeForceTargetStatus, activeJobTargetStatus, activeJobTargetError, activeRequestStatus, activeOutboxStatus,
			agentRuntimeOutput.String(), brokerOutput.String())
	}

	childStopped := false
	childStopDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(childStopDeadline) {
		killErr := syscall.Kill(activeChildPID, 0)
		if killErr == syscall.ESRCH {
			childStopped = true
			break
		}
		stat, statErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(activeChildPID), "stat"))
		if statErr != nil {
			childStopped = true
			break
		}
		fields := strings.Fields(string(stat))
		if len(fields) > 2 && fields[2] == "Z" {
			childStopped = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !childStopped {
		t.Fatalf("managed child process %d remained active after Agent-confirmed Force Cancel", activeChildPID)
	}

	activeAgentStateDB, err := sql.Open("sqlite", agentStateDBPath)
	if err != nil {
		t.Fatalf("open Agent journal after active Force Cancel: %v", err)
	}
	// The Server commits its completed status before the request/reply reaches
	// the Agent. The Agent retires its durable tombstone only after it receives
	// that acknowledgement, so allow this final round trip to finish.
	var activeForceTombstones int
	forceCancelRetirementDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(forceCancelRetirementDeadline) {
		if err := activeAgentStateDB.QueryRowContext(dbCtx,
			"SELECT count(*) FROM encrypted_state WHERE state_key=?",
			"force_cancel:"+activeRequestID,
			).Scan(&activeForceTombstones); err != nil {
			_ = activeAgentStateDB.Close()
			t.Fatalf("inspect active Force Cancel tombstone: %v", err)
		}
		if activeForceTombstones == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := activeAgentStateDB.Close(); err != nil {
		t.Fatalf("close Agent journal after active Force Cancel: %v", err)
	}
	if activeForceTombstones != 0 {
		t.Fatalf("Agent retained %d active Force Cancel tombstones after acknowledgement round trip; want 0", activeForceTombstones)
	}

	if err := agentRuntimeCommand.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("signal Agent service for graceful shutdown: %v", err)
	}
	select {
	case err := <-agentRuntimeWait:
		if err != nil {
			t.Fatalf("Agent service did not exit cleanly after SIGINT: %v\\n%s", err, agentRuntimeOutput.String())
		}
	case <-time.After(10 * time.Second):
		_ = agentRuntimeCommand.Process.Kill()
		t.Fatalf("Agent service did not stop after SIGINT\\n%s", agentRuntimeOutput.String())
	}
	if !strings.Contains(agentRuntimeOutput.String(), "authenticated session closed cleanly") {
		t.Fatalf("Agent service did not drain its NATS session on shutdown: %s", agentRuntimeOutput.String())
	}

	// The auth callout must check the canonical record and current CRL on
	// every new session rather than trusting a previously issued JWT.
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), saved.DeviceID,
	); err != nil {
		t.Fatal(err)
	}
	expiredCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-auth-check")
	expiredCommand.Env = environmentWithOverrides(natsEnvironment)
	if output, err := expiredCommand.CombinedOutput(); err == nil {
		t.Fatalf("expired device certificate was accepted by NATS: %s", output)
	}
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET expires_at=? WHERE device_id=?",
		certificateMetadata.ExpiresAt.UTC().Format(time.RFC3339Nano), saved.DeviceID,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET revoked_at=? WHERE device_id=?",
		time.Now().UTC().Format(time.RFC3339Nano), saved.DeviceID,
	); err != nil {
		t.Fatal(err)
	}
	revokedCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-auth-check")
	revokedCommand.Env = environmentWithOverrides(natsEnvironment)
	if output, err := revokedCommand.CombinedOutput(); err == nil {
		t.Fatalf("database-revoked device certificate was accepted by NATS: %s", output)
	}
	if _, err := db.ExecContext(dbCtx,
		"UPDATE device_certificate_identities SET revoked_at=NULL WHERE device_id=?",
		saved.DeviceID,
	); err != nil {
		t.Fatal(err)
	}

	certificateSerial, ok := new(big.Int).SetString(certificateMetadata.SerialNumber, 16)
	if !ok || certificateSerial.Sign() <= 0 {
		t.Fatalf("invalid certificate serial in NATS issuance metadata: %q", certificateMetadata.SerialNumber)
	}
	revokedCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		[]pki.RevokedCertificate{{
			SerialNumber: certificateSerial,
			RevocationTime: time.Now().UTC().Add(-time.Minute),
			ReasonCode: 1,
		}},
		big.NewInt(2), time.Now().UTC().Add(-time.Minute), time.Now().UTC().Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	// Establish a fresh Agent certificate-authenticated socket immediately
	// before revocation. The earlier end-to-end lifecycle connection may have
	// naturally reached its broker-enforced JWT expiry during this long test.
	kickTestInbox := "_INBOX.EURY." + strings.Repeat("d", 32)
	kickTestDeviceConnection, err := nats.Connect(
		websocketURL,
		nats.Secure(deviceNATSTLS),
		nats.Timeout(3*time.Second),
		nats.Name(kickTestInbox),
		nats.CustomInboxPrefix(kickTestInbox),
		nats.MaxReconnects(0),
	)
	if err != nil {
		t.Fatalf("connect fresh Agent session for confirmed-revocation KICK regression: %v", err)
	}
	defer kickTestDeviceConnection.Close()
	if !kickTestDeviceConnection.IsConnected() {
		t.Fatal("fresh Agent session did not connect before confirmed-revocation KICK regression")
	}
	var kickTestSessionCount int
	if err := db.QueryRowContext(dbCtx,
		"SELECT COUNT(*) FROM nats_authenticated_sessions WHERE client_name=?",
		kickTestInbox,
	).Scan(&kickTestSessionCount); err != nil {
		t.Fatalf("count fresh Agent certificate-session record: %v", err)
	}
	if kickTestSessionCount != 1 {
		t.Fatalf("fresh Agent session registry rows=%d, want exactly one", kickTestSessionCount)
	}

	currentCRL.Store(revokedCRL)
	if err := protectedStore.StoreCertificateRevocationList(revokedCRL, time.Now().UTC()); err != nil {
		t.Fatalf("publish signed revoked-device CRL to protected store: %v", err)
	}
	if err := server.reconcileNATSRevokedSessions(dbCtx); err != nil {
		t.Fatalf("reconcile active sessions after signed CRL publication: %v", err)
	}
	deviceDisconnectDeadline := time.Now().Add(5 * time.Second)
	for kickTestDeviceConnection.IsConnected() && time.Now().Before(deviceDisconnectDeadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if kickTestDeviceConnection.IsConnected() {
		t.Fatal("pinned NATS did not disconnect freshly authenticated revoked Agent session")
	}
	var remainingKickTestSessions int
	if err := db.QueryRowContext(dbCtx,
		"SELECT COUNT(*) FROM nats_authenticated_sessions WHERE client_name=?",
		kickTestInbox,
	).Scan(&remainingKickTestSessions); err != nil {
		t.Fatalf("count revoked Agent session registry records after KICK: %v", err)
	}
	if remainingKickTestSessions != 0 {
		t.Fatalf("fresh revoked Agent session records remain after successful KICK: %d", remainingKickTestSessions)
	}
	crlRevokedCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-auth-check")
	crlRevokedCommand.Env = environmentWithOverrides(natsEnvironment)
	if output, err := crlRevokedCommand.CombinedOutput(); err == nil {
		t.Fatalf("CRL-revoked device certificate was accepted by NATS: %s", output)
	}

	t.Run("RevokedMasterNewSession", func(t *testing.T) {
		// Keep the client verifier on its prior CRL. Only the broker's
		// independent auth callout sees the newly revoked Master identity.
		// The broker revocation reconciler must terminate any established Master session.
		masterClientTLS, err := natsclient.NewTLSConfig(natsclient.Config{
			DeploymentID: deploymentID,
			NodeID: nodeID,
			ServerURL: serverURL,
			ServerName: "127.0.0.1",
			BrokerIdentities: []string{"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats"},
			ClientCertificatePEM: masterChain,
			ClientPrivateKeyPEM: masterRequest.PrivateKeyPEM,
			TrustedRootsPEM: root.CertificatePEM,
			ReadRevocationMaterial: func() ([]byte, []byte, error) {
				return intermediateCertificate, initialDeviceCRL, nil
			},
		})
		if err != nil {
			t.Fatalf("construct Master client with prior CRL view: %v", err)
		}
		connectMaster := func() (*nats.Conn, error) {
			return nats.Connect(serverURL,
				nats.Secure(masterClientTLS),
				nats.Timeout(3*time.Second),
				nats.MaxReconnects(0),
				nats.Name("Euryphos Master revocation regression"),
			)
		}
		beforeRevocation, err := connectMaster()
		if err != nil {
			t.Fatalf("connect non-revoked Master with prior CRL view: %v\n%s", err, brokerOutput.String())
		}
		beforeRevocation.Close()
		masterRevocationConnection, err := connectMaster()
		if err != nil {
			t.Fatalf("connect fresh Master session for confirmed-revocation KICK regression: %v\n%s", err, brokerOutput.String())
		}
		defer masterRevocationConnection.Close()

		masterRevocationNow := time.Now().UTC()
		masterRevokedCRL, err := pki.CreateCertificateRevocationList(
			intermediateCertificate, intermediateRequest.PrivateKeyPEM,
			[]pki.RevokedCertificate{
				{SerialNumber: certificateSerial, RevocationTime: masterRevocationNow.Add(-time.Minute), ReasonCode: 1},
				{SerialNumber: masterLeafCertificate.SerialNumber, RevocationTime: masterRevocationNow.Add(-time.Minute), ReasonCode: 1},
			},
			big.NewInt(3), masterRevocationNow.Add(-time.Minute), masterRevocationNow.Add(24*time.Hour),
		)
		if err != nil {
			t.Fatalf("create Master-revoking CRL: %v", err)
		}
		currentCRL.Store(masterRevokedCRL)
		if err := protectedStore.StoreCertificateRevocationList(masterRevokedCRL, time.Now().UTC()); err != nil {
			t.Fatalf("publish signed revoked-Master CRL to protected store: %v", err)
		}
		if err := server.reconcileNATSRevokedSessions(dbCtx); err != nil {
			t.Fatalf("reconcile active Master session after signed CRL publication: %v", err)
		}
		masterDisconnectDeadline := time.Now().Add(5 * time.Second)
		for masterRevocationConnection.IsConnected() && time.Now().Before(masterDisconnectDeadline) {
			time.Sleep(25 * time.Millisecond)
		}
		if masterRevocationConnection.IsConnected() {
			t.Fatal("pinned NATS did not disconnect freshly authenticated revoked Master session")
		}
		revokedMaster, err := connectMaster()
		if err == nil {
			revokedMaster.Close()
			t.Fatal("NATS auth-callout accepted a revoked Master certificate on a new session")
		}
		if !errors.Is(err, nats.ErrAuthorization) {
			t.Fatalf("revoked Master connection failed for a reason other than authorization denial: %v\n%s", err, brokerOutput.String())
		}
	})
}



func waitForAgentNATSInboxAbsence(t *testing.T, databasePath, stateKey string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		db, err := sql.Open("sqlite", databasePath)
		if err != nil {
			t.Fatalf("open Agent inbox database while waiting for receipt ACK cleanup: %v", err)
		}
		var count int
		err = db.QueryRow("SELECT count(*) FROM encrypted_state WHERE state_key=?", stateKey).Scan(&count)
		_ = db.Close()
		if err != nil {
			t.Fatalf("inspect Agent inbox while waiting for receipt ACK cleanup: %v", err)
		}
		if count == 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("Agent encrypted inbox entry %q remained after the Server receipt ACK", stateKey)
}

func waitForAgentNATSInboxEntry(t *testing.T, databasePath, stateKey string, timeout time.Duration, diagnostics ...*lockedTestBuffer) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if _, err := os.Stat(databasePath); err != nil {
			lastErr = err
			time.Sleep(50 * time.Millisecond)
			continue
		}
		stateDB, err := sql.Open("sqlite", databasePath)
		if err == nil {
			stateDB.SetMaxOpenConns(1)
			var count int
			err = stateDB.QueryRow(
				"SELECT count(*) FROM encrypted_state WHERE state_key=? AND length(nonce)>0 AND length(ciphertext)>16",
				stateKey,
			).Scan(&count)
			_ = stateDB.Close()
			if err == nil && count == 1 {
				return
			}
			if err == nil && count > 1 {
				t.Fatalf("Agent inbox entry %q has %d encrypted rows; want one", stateKey, count)
			}
			lastErr = err
		} else {
			lastErr = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(diagnostics) > 0 {
		var output strings.Builder
		for index, diagnostic := range diagnostics {
			if diagnostic == nil {
				continue
			}
			if index > 0 {
				output.WriteString("\\n---\\n")
			}
			output.WriteString(diagnostic.String())
		}
		t.Fatalf("Agent did not durably store encrypted inbox entry %q in %s: %v\\nDiagnostics:\\n%s", stateKey, databasePath, lastErr, output.String())
	}
	t.Fatalf("Agent did not durably store encrypted inbox entry %q in %s: %v", stateKey, databasePath, lastErr)
}

func waitForNATSOutboxPublishedOrAcknowledged(t *testing.T, db *sql.DB, jobID, messageID string, minimumAttempts int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var status string
		var attempts int
		err := db.QueryRow(
			"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=? AND job_id=?",
			messageID, jobID,
		).Scan(&status, &attempts)
		// A fast Agent can persist the inbox event and commit its correlated
		// receipt before the dispatcher's post-flush UPDATE marks the outbox
		// row published. In that valid ordering the row goes directly from
		// pending to acknowledged and publish_attempts can remain zero.
		if err == nil && status == "acknowledged" {
			return
		}
		if err == nil && status == "published" && attempts >= minimumAttempts {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	var status string
	var attempts int
	err := db.QueryRow(
		"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=? AND job_id=?",
		messageID, jobID,
	).Scan(&status, &attempts)
	t.Fatalf("NATS outbox message was neither published nor application-acknowledged: status=%q attempts=%d err=%v", status, attempts, err)
}

func waitForNATSOutboxAcknowledgement(
	t *testing.T,
	db *sql.DB,
	jobID, messageID string,
	minimumAttempts int,
	timeout time.Duration,
	diagnostics ...*lockedTestBuffer,
) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var status string
		var attempts int
		err := db.QueryRow(
			"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=? AND job_id=?",
			messageID, jobID,
		).Scan(&status, &attempts)
		// The Agent receipt callback may commit before the publish worker's
		// post-flush update. That callback intentionally prevents the worker from
		// changing an acknowledged row back to published, so the final attempt
		// counter increment can be skipped even though the replay was accepted.
		if err == nil && status == "acknowledged" && attempts >= max(0, minimumAttempts-1) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	var status string
	var attempts int
	err := db.QueryRow(
		"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=? AND job_id=?",
		messageID, jobID,
	).Scan(&status, &attempts)
	if len(diagnostics) > 0 {
		var output strings.Builder
		for index, diagnostic := range diagnostics {
			if diagnostic == nil {
				continue
			}
			if index > 0 {
				output.WriteString("\\n---\\n")
			}
			output.WriteString(diagnostic.String())
		}
		t.Fatalf("NATS outbox message was not application-acknowledged: status=%q attempts=%d err=%v\\nDiagnostics:\\n%s", status, attempts, err, output.String())
	}
	t.Fatalf("NATS outbox message was not application-acknowledged: status=%q attempts=%d err=%v", status, attempts, err)
}

func waitForAgentOutput(t *testing.T, output *lockedTestBuffer, expected string, exited <-chan error, timeout time.Duration) {
	t.Helper()
	waitForAgentOutputAny(t, output, []string{expected}, exited, timeout)
}

func waitForAgentOutputAfter(t *testing.T, output *lockedTestBuffer, offset int, expected []string, exited <-chan error, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		current := output.String()
		if offset < 0 {
			offset = 0
		}
		if offset > len(current) {
			offset = len(current)
		}
		tail := current[offset:]
		for _, marker := range expected {
			if strings.Contains(tail, marker) {
				return
			}
		}
		select {
		case err := <-exited:
			t.Fatalf("Agent process exited before reconnecting: %v\\n%s", err, current)
		default:
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("Agent did not reconnect within %s\\n%s", timeout, output.String())
}

func waitForAgentOutputAny(t *testing.T, output *lockedTestBuffer, expected []string, exited <-chan error, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		current := output.String()
		for _, marker := range expected {
			if strings.Contains(current, marker) {
				return
			}
		}
		select {
		case err := <-exited:
			t.Fatalf("Agent process exited before emitting any of %q: %v\\n%s", expected, err, current)
		default:
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("Agent did not emit any of %q within %s\\n%s", expected, timeout, output.String())
}

func freeLoopbackTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func waitForNATSListener(t *testing.T, port int, exited <-chan error, brokerExited *bool, output *lockedTestBuffer) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		connection, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return
		}
		select {
		case runErr := <-exited:
			*brokerExited = true
			t.Fatalf("NATS server exited before opening port %d: %v\n%s", port, runErr, output.String())
		default:
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("NATS server did not open port %d\n%s", port, output.String())
}

func environmentWithOverrides(overrides map[string]string) []string {
	values := make(map[string]string, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			values[key] = value
		}
	}
	// The NATS integration must not inherit an operator/runner mTLS API URL.
	// The CRL diagnostic opts in explicitly through its temporary config file.
	delete(values, "EURYPHOS_AGENT_API_URL")
	for key, value := range overrides {
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		result = append(result, key+"="+values[key])
	}
	return result
}

func zeroTestBytes(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
