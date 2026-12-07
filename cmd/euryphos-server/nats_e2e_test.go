package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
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
	authIssuerPublicKey, err := authIssuer.PublicKey()
	if err != nil {
		authIssuer.Wipe()
		t.Fatal(err)
	}
	rendered, err := natsconfig.RenderValidated(
		deploymentID, nodeID,
		serverChain, serverRequest.PrivateKeyPEM,
		masterChain, masterRequest.PrivateKeyPEM,
		root.CertificatePEM, authIssuerPublicKey, now,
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

	masterTLS, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: deploymentID,
		NodeID: nodeID,
		ServerURL: serverURL,
		ServerName: "127.0.0.1",
		BrokerIdentities: []string{
			"spiffe://euryphos/" + deploymentID + "/" + nodeID + "/nats",
		},
		ClientCertificatePEM: masterChain,
		ClientPrivateKeyPEM: masterRequest.PrivateKeyPEM,
		TrustedRootsPEM: root.CertificatePEM,
	})
	if err != nil {
		authIssuer.Wipe()
		t.Fatalf("construct Master TLS identity: %v", err)
	}
	masterConnection, err := nats.Connect(
		serverURL,
		nats.Secure(masterTLS),
		nats.Timeout(3*time.Second),
		nats.Name("Euryphos Master"),
	)
	if err != nil {
		authIssuer.Wipe()
		t.Fatalf("connect Master mTLS client to pinned NATS: %v\n%s", err, brokerOutput.String())
	}

	db, err := openDatabase(filepath.Join(dir, "euryphos.db"))
	if err != nil {
		masterConnection.Close()
		authIssuer.Wipe()
		t.Fatal(err)
	}
	dbCtx, cancelDB := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancelDB()
	if err := migrate(dbCtx, db); err != nil {
		masterConnection.Close()
		_ = db.Close()
		authIssuer.Wipe()
		t.Fatal(err)
	}

	bootstrapToken := randomToken()
	deviceIssuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		leafPEM, err := pki.IssueServiceCertificate(
			intermediateCertificate, intermediateRequest.PrivateKeyPEM, csrPEM, identity, issuedAt,
		)
		if err != nil {
			return nil, err
		}
		return append(append([]byte(nil), leafPEM...), intermediateCertificate...), nil
	}
	crlNow := time.Now().UTC()
	initialDeviceCRL, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), crlNow.Add(-time.Minute), crlNow.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{
		db: db,
		natsConn: masterConnection,
		agentBootstrapTokenHash: hash(bootstrapToken),
		deviceCertificateIssuer: deviceIssuer,
		deviceMTLSRevocationMaterial: func() ([]byte, []byte, error) {
			return intermediateCertificate, initialDeviceCRL, nil
		},
	}
	if err := server.startNATSAuthCalloutWithIssuer(authIssuer); err != nil {
		masterConnection.Close()
		_ = db.Close()
		t.Fatalf("start production NATS auth callout and bootstrap handler: %v", err)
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
	waitForNATSOutboxAcknowledgement(t, db, outboxJobID, outboxMessageID, 1, 12*time.Second)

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

	// Requeue the same message ID after the broker restart. The Agent should
	// recognize the encrypted inbox duplicate and re-acknowledge it.
	if _, err := db.ExecContext(dbCtx,
		"UPDATE nats_message_outbox SET status='pending',last_published_at=NULL,acknowledged_at=NULL WHERE message_id=?",
		outboxMessageID,
	); err != nil {
		t.Fatal(err)
	}
	waitForNATSOutboxAcknowledgement(t, db, outboxJobID, outboxMessageID, 2, 12*time.Second)

	// Simulate a lost application receipt after the Agent has committed the
	// encrypted inbox entry. Core NATS does not retain the receipt for a
	// disconnected/unsubscribed Master subscriber; the outbox therefore must
	// retry the same message ID after the Agent process restarts.
	if server.natsReceiptSubscription == nil {
		t.Fatal("Master receipt subscription handle was not retained")
	}
	if err := server.natsReceiptSubscription.Unsubscribe(); err != nil {
		t.Fatalf("temporarily stop Master receipt consumption: %v", err)
	}
	if err := masterConnection.FlushTimeout(2 * time.Second); err != nil {
		t.Fatalf("confirm Master receipt subscription is stopped: %v", err)
	}
	lostReceiptJobID := "12121212-1212-4212-8212-121212121212"
	lostReceiptTx, err := db.BeginTx(dbCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lostReceiptTx.ExecContext(dbCtx,
		"INSERT INTO jobs(id,action,payload) VALUES(?,?,?)", lostReceiptJobID, "inventory.refresh", "{}"); err != nil {
		_ = lostReceiptTx.Rollback()
		t.Fatal(err)
	}
	if _, err := lostReceiptTx.ExecContext(dbCtx,
		"INSERT INTO job_targets(job_id,device_id) VALUES(?,?)", lostReceiptJobID, saved.DeviceID); err != nil {
		_ = lostReceiptTx.Rollback()
		t.Fatal(err)
	}
	if count, err := enqueueNATSWorkAvailableMessages(dbCtx, lostReceiptTx, lostReceiptJobID, time.Now().UTC()); err != nil || count != 1 {
		_ = lostReceiptTx.Rollback()
		t.Fatalf("enqueue lost-receipt work notification: count=%d err=%v", count, err)
	}
	if err := lostReceiptTx.Commit(); err != nil {
		t.Fatal(err)
	}
	var lostReceiptMessageID string
	if err := db.QueryRowContext(dbCtx,
		"SELECT message_id FROM nats_message_outbox WHERE job_id=? AND device_id=?",
		lostReceiptJobID, saved.DeviceID).Scan(&lostReceiptMessageID); err != nil {
		t.Fatal(err)
	}
	agentStateDBPath := filepath.Join(agentDir, "agent-state.db")
	waitForAgentNATSInboxEntry(t, agentStateDBPath, "nats_inbox:"+lostReceiptMessageID, 12*time.Second)
	waitForNATSOutboxPublished(t, db, lostReceiptJobID, lostReceiptMessageID, 1, 12*time.Second)

	// The inbox row is durable even though the application receipt was lost.
	// Gracefully stop the process to force the encrypted journal to close,
	// then reopen the same state database under the same endpoint identity.
	if err := agentRuntimeCommand.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("stop Agent after inbox commit and lost receipt: %v", err)
	}
	select {
	case err := <-agentRuntimeWait:
		if err != nil {
			t.Fatalf("Agent did not shut down after lost receipt: %v\\n%s", err, agentRuntimeOutput.String())
		}
	case <-time.After(10 * time.Second):
		_ = agentRuntimeCommand.Process.Kill()
		t.Fatal("Agent did not stop after lost receipt")
	}
	waitForAgentNATSInboxEntry(t, agentStateDBPath, "nats_inbox:"+lostReceiptMessageID, 2*time.Second)

	agentRuntimeOutput = lockedTestBuffer{}
	agentRuntimeCommand = exec.Command(agentBinary, "--config", agentConfigPath)
	agentRuntimeCommand.Env = environmentWithOverrides(natsEnvironment)
	agentRuntimeCommand.Stdout = &agentRuntimeOutput
	agentRuntimeCommand.Stderr = &agentRuntimeOutput
	if err := agentRuntimeCommand.Start(); err != nil {
		t.Fatalf("restart Agent with persisted inbox entry: %v", err)
	}
	agentRuntimeWait = make(chan error, 1)
	go func() { agentRuntimeWait <- agentRuntimeCommand.Wait() }()
	waitForAgentOutput(t, &agentRuntimeOutput, "device certificate session connected", agentRuntimeWait, 15*time.Second)

	// Restore the Master receipt handler, then retry the exact same outbox
	// record. The restarted Agent must find the existing inbox key, avoid
	// creating another durable entry, and publish a second receipt.
	var receiptSubscription *nats.Subscription
	receiptSubscription, err = masterConnection.Subscribe(natsDeviceSubjectRoot+"*.results", server.handleNATSWorkReceipt)
	if err != nil {
		t.Fatalf("restore Master NATS receipt subscription: %v", err)
	}
	if err := masterConnection.FlushTimeout(2 * time.Second); err != nil {
		_ = receiptSubscription.Unsubscribe()
		t.Fatalf("confirm Master receipt subscription is restored: %v", err)
	}
	server.natsReceiptSubscription = receiptSubscription
	if _, err := db.ExecContext(dbCtx,
		"UPDATE nats_message_outbox SET status='pending',last_published_at=NULL,acknowledged_at=NULL WHERE message_id=?",
		lostReceiptMessageID); err != nil {
		t.Fatal(err)
	}
	waitForNATSOutboxAcknowledgement(t, db, lostReceiptJobID, lostReceiptMessageID, 2, 12*time.Second)
	assertAgentNATSInboxEntry(t, agentStateDBPath, "nats_inbox:"+lostReceiptMessageID)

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
	var resultClient *nats.Conn
	resultClient, err = nats.Connect(websocketURL,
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
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return intermediateCertificate, revokedCRL, nil
	}
	crlRevokedCommand := exec.Command(agentBinary, "--config", agentConfigPath, "--nats-auth-check")
	crlRevokedCommand.Env = environmentWithOverrides(natsEnvironment)
	if output, err := crlRevokedCommand.CombinedOutput(); err == nil {
		t.Fatalf("CRL-revoked device certificate was accepted by NATS: %s", output)
	}
}



func waitForAgentNATSInboxEntry(t *testing.T, databasePath, stateKey string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if _, statErr := os.Stat(databasePath); statErr != nil {
			lastErr = statErr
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
				t.Fatalf("Agent inbox state %q has %d encrypted rows; want exactly one", stateKey, count)
			}
			lastErr = err
		} else {
			lastErr = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("Agent did not persist encrypted inbox entry %q in %s before timeout: %v",
		stateKey, databasePath, lastErr)
}

func assertAgentNATSInboxEntry(t *testing.T, databasePath, stateKey string) {
	t.Helper()
	stateDB, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatalf("open Agent encrypted journal after replay: %v", err)
	}
	defer stateDB.Close()
	var count int
	if err := stateDB.QueryRow(
		"SELECT count(*) FROM encrypted_state WHERE state_key=? AND length(nonce)>0 AND length(ciphertext)>16",
		stateKey,
	).Scan(&count); err != nil {
		t.Fatalf("read Agent encrypted inbox entry after replay: %v", err)
	}
	if count != 1 {
		t.Fatalf("Agent inbox replay left %d durable rows for %q; want exactly one", count, stateKey)
	}
}

func waitForNATSOutboxPublished(
	t *testing.T,
	db *sql.DB,
	jobID, messageID string,
	minimumAttempts int,
	timeout time.Duration,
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
		if err == nil && status == "published" && attempts >= minimumAttempts {
			return
		}
		if err == nil && status == "acknowledged" {
			t.Fatalf("outbox row %s was acknowledged while the receipt handler was disabled", messageID)
		}
		time.Sleep(50 * time.Millisecond)
	}
	var status string
	var attempts int
	err := db.QueryRow(
		"SELECT status,publish_attempts FROM nats_message_outbox WHERE message_id=? AND job_id=?",
		messageID, jobID,
	).Scan(&status, &attempts)
	t.Fatalf("outbox notification was not published without an application receipt: status=%q attempts=%d err=%v", status, attempts, err)
}

func waitForNATSOutboxAcknowledgement(
	t *testing.T,
	db *sql.DB,
	jobID, messageID string,
	minimumAttempts int,
	timeout time.Duration,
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
		if err == nil && status == "acknowledged" && attempts >= minimumAttempts {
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
