package main

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// main starts the Euryphos Setup utility.
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run dispatches a Setup command or starts the local Setup interface.
func run() error {
	listenAddr := flag.String("listen", "127.0.0.1:0", "local browser UI listen address (loopback only)")
	noBrowser := flag.Bool("no-browser", false, "do not open the local Setup UI in the default browser")
	flag.Parse()

	if err := validateSetupListenAddress(*listenAddr); err != nil { return err }
	host, _, _ := net.SplitHostPort(*listenAddr)

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return fmt.Errorf("generate local setup token: %w", err)
	}
	app := newSetupApp(hex.EncodeToString(tokenBytes))

	knownHostsPath, err := localKnownHostsPath()
	if err != nil {
		return err
	}
	app.knownHostsPath = knownHostsPath

	listener, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		return fmt.Errorf("listen for local Setup UI: %w", err)
	}
	defer listener.Close()
	setupTLSConfig, setupRootCertificatePEM, setupFingerprint, err := generateSetupHTTPSIdentity(host, time.Now().UTC())
	if err != nil { return fmt.Errorf("create local Setup HTTPS identity: %w", err) }
	certificateFile, err := writeTemporarySetupRootCertificate(setupRootCertificatePEM)
	if err != nil { return fmt.Errorf("prepare local Setup trust certificate: %w", err) }
	defer func() {
		if err := removeTemporarySetupRootCertificate(certificateFile); err != nil {
			log.Printf("WARNING: could not remove the temporary public Setup root CA file %q; remove it manually after verifying the path: %v", filepath.Clean(certificateFile), err)
		}
	}()

	mux := newSetupMux(app)
	server := &http.Server{
		Handler:           app.localOnly(requireHTTPS(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Println("Euryphos Setup is running on this workstation.")
	fmt.Printf("Open this HTTPS address in your browser: https://%s/\n", listener.Addr().String())
	fmt.Printf("Temporary Setup root CA SHA-256 fingerprint: %s\n", setupFingerprint)
	fmt.Printf("Temporary public Setup root CA certificate file: %s\n", certificateFile)
	fmt.Println("Import only the temporary public Setup root CA into the browser's local trust store after comparing its SHA-256 fingerprint with this value. Remove that trust entry when Setup exits. Never bypass a certificate warning.")
	setupURL := "https://" + listener.Addr().String() + "/"
	if !*noBrowser {
		if err := openSetupBrowser(setupURL); err != nil {
			fmt.Printf("Could not open a browser automatically; open this URL manually: %s\n", setupURL)
		}
	}
	fmt.Println("The UI is bound to loopback only. The remote Debian server is managed through SSH; no remote desktop or pre-existing Master URL is required.")
	fmt.Printf("Local SSH known-hosts file: %s\n", filepath.Clean(knownHostsPath))
	if runtime.GOOS == "windows" {
		fmt.Println("Keep this terminal open while using Setup.")
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := serveSetupUI(server, tls.NewListener(listener, setupTLSConfig), app, signals); err != nil {
		return err
	}
	fmt.Println("Euryphos Setup closed. Temporary credentials and SSH sessions have been cleared.")
	return nil
}


 
// newSetupMux constructs all local Setup UI routes. Keeping registration in one
// testable constructor prevents duplicate Go 1.22+ ServeMux patterns from
// panicking only when the workstation process starts.
func newSetupMux(app *setupApp) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", app.page)
	mux.HandleFunc("POST /api/connect", app.requireLocalToken(app.connect))
	mux.HandleFunc("POST /api/pki/create-master-csr", app.requireLocalToken(app.createMasterPKICSR))
	mux.HandleFunc("POST /api/pki/import-master-certificate", app.requireLocalToken(app.importMasterPKICertificate))
	mux.HandleFunc("POST /api/pki/issue-master-certificate", app.requireLocalToken(app.issueMasterPKICertificate))
	mux.HandleFunc("POST /api/pki/create-offline-root", app.requireLocalToken(app.createOfflineRoot))
	mux.HandleFunc("POST /api/pki/sign-intermediate", app.requireLocalToken(app.signOfflineIntermediate))
	mux.HandleFunc("POST /api/pki/create-intermediate-csr", app.requireLocalToken(app.createIntermediatePKICSR))
	mux.HandleFunc("POST /api/pki/install-intermediate", app.requireLocalToken(app.installIntermediatePKI))
	mux.HandleFunc("POST /api/pki/create-service-csr", app.requireLocalToken(app.createInternalServicePKICSR))
	mux.HandleFunc("POST /api/pki/issue-service-certificate", app.requireLocalToken(app.issueInternalServicePKICertificate))
	mux.HandleFunc("POST /api/pki/import-service-certificate", app.requireLocalToken(app.importInternalServicePKICertificate))
	mux.HandleFunc("POST /api/pki/configure-nats", app.requireLocalToken(app.configureNATS))
	mux.HandleFunc("POST /api/pki/activate-nats", app.requireLocalToken(app.activateNATS))
	mux.HandleFunc("POST /api/pki/recover-nats-activation", app.requireLocalToken(app.recoverNATSActivation))
	mux.HandleFunc("POST /api/pki/activate-master-nats", app.requireLocalToken(app.activateMasterNATS))
	mux.HandleFunc("POST /api/pki/inspect-master-nats", app.requireLocalToken(app.inspectMasterNATS))
	mux.HandleFunc("POST /api/pki/recover-master-nats", app.requireLocalToken(app.recoverMasterNATS))
	mux.HandleFunc("POST /api/pki/activate-agent-mtls", app.requireLocalToken(app.activateAgentMTLS))
	mux.HandleFunc("POST /api/pki/recover-agent-mtls-activation", app.requireLocalToken(app.recoverAgentMTLSActivation))
	mux.HandleFunc("POST /api/pki/create-renewal-csr", app.requireLocalToken(app.createLeafRenewalCSR))
	mux.HandleFunc("POST /api/pki/issue-renewal-certificate", app.requireLocalToken(app.issueLeafRenewalCertificate))
	mux.HandleFunc("POST /api/pki/stage-renewal-certificate", app.requireLocalToken(app.stageLeafRenewalCertificate))
	mux.HandleFunc("GET /api/pki/renewals", app.requireLocalToken(app.listLeafRenewals))
	mux.HandleFunc("POST /api/pki/inspect-renewal", app.requireLocalToken(app.inspectLeafRenewal))
	mux.HandleFunc("POST /api/pki/approve-renewal", app.requireLocalToken(app.approveLeafRenewal))
	mux.HandleFunc("POST /api/pki/activate-renewal", app.requireLocalToken(app.activateLeafRenewal))
	mux.HandleFunc("GET /api/pki/retired-device-certificates", app.requireLocalToken(app.listRetiredDeviceCertificates))
	mux.HandleFunc("POST /api/pki/review-revocation", app.requireLocalToken(app.createPKIRevocationReview))
	mux.HandleFunc("GET /api/pki/revocations", app.requireLocalToken(app.listPKIRevocationOperations))
	mux.HandleFunc("POST /api/pki/approve-revocation", app.requireLocalToken(app.approvePKIRevocation))
	mux.HandleFunc("POST /api/pki/execute-revocation", app.requireLocalToken(app.executePKIRevocation))
	mux.HandleFunc("POST /api/pki/inspect-revocation", app.requireLocalToken(app.inspectPKIRevocation))
	mux.HandleFunc("POST /api/pki/cancel-revocation", app.requireLocalToken(app.cancelPKIRevocation))
	mux.HandleFunc("GET /api/pki/crl", app.requireLocalToken(app.inspectPKICRL))
	mux.HandleFunc("POST /api/pki/ensure-crl", app.requireLocalToken(app.ensurePKICRL))
	mux.HandleFunc("POST /api/redeem-maintenance-setup-handoff", app.requireLocalToken(app.redeemMaintenanceSetupHandoff))
	mux.HandleFunc("POST /api/trust-host-key", app.requireLocalToken(app.trustHostKey))
	mux.HandleFunc("POST /api/inspect-deployment", app.requireLocalToken(app.inspectDeployment))
	mux.HandleFunc("POST /api/plan-existing-deployment", app.requireLocalToken(app.createExistingDeploymentPlan))
	mux.HandleFunc("POST /api/create-existing-deployment-backup", app.requireLocalToken(app.createExistingDeploymentBackup))
	mux.HandleFunc("POST /api/confirm-existing-backup-copy", app.requireLocalToken(app.confirmExistingBackupOffHostCopy))
	mux.HandleFunc("POST /api/create-existing-deployment-operation", app.requireLocalToken(app.createExistingDeploymentOperation))
	mux.HandleFunc("POST /api/approve-existing-deployment-operation", app.requireLocalToken(app.approveExistingDeploymentOperation))
	mux.HandleFunc("POST /api/preflight-existing-deployment-operation", app.requireLocalToken(app.preflightExistingDeploymentOperation))
	mux.HandleFunc("POST /api/stage-existing-deployment-operation", app.requireLocalToken(app.stageExistingDeploymentOperation))
	mux.HandleFunc("POST /api/inspect-existing-deployment-stage", app.requireLocalToken(app.inspectExistingDeploymentStage))
	mux.HandleFunc("POST /api/prepare-existing-deployment-payload", app.requireLocalToken(app.prepareExistingDeploymentPayload))
	mux.HandleFunc("POST /api/inspect-existing-deployment-payload", app.requireLocalToken(app.inspectExistingDeploymentPayload))
	mux.HandleFunc("POST /api/publish-existing-deployment-release", app.requireLocalToken(app.publishExistingDeploymentRelease))
	mux.HandleFunc("POST /api/inspect-existing-deployment-published-release", app.requireLocalToken(app.inspectExistingDeploymentPublishedRelease))
	mux.HandleFunc("POST /api/preflight-existing-deployment-activation", app.requireLocalToken(app.preflightExistingDeploymentActivation))
	mux.HandleFunc("POST /api/execute-existing-deployment-activation", app.requireLocalToken(app.executeExistingDeploymentActivation))
	mux.HandleFunc("POST /api/inspect-existing-deployment-activation-transaction", app.requireLocalToken(app.inspectExistingDeploymentActivationTransaction))
	mux.HandleFunc("POST /api/reconcile-existing-deployment-activation", app.requireLocalToken(app.reconcileExistingDeploymentActivation))
	mux.HandleFunc("POST /api/quiesce-existing-deployment-service", app.requireLocalToken(app.quiesceExistingDeploymentService))
	mux.HandleFunc("POST /api/inspect-existing-deployment-service-quiescence", app.requireLocalToken(app.inspectExistingDeploymentServiceQuiescence))
	mux.HandleFunc("POST /api/capture-existing-deployment-rollback-inputs", app.requireLocalToken(app.captureExistingDeploymentRollbackInputs))
	mux.HandleFunc("POST /api/inspect-existing-deployment-rollback-inputs", app.requireLocalToken(app.inspectExistingDeploymentRollbackInputs))
	mux.HandleFunc("POST /api/create-final-existing-deployment-rollback-snapshot", app.requireLocalToken(app.createFinalRollbackSnapshot))
	mux.HandleFunc("POST /api/verify-final-existing-deployment-rollback-offhost", app.requireLocalToken(app.verifyFinalRollbackSnapshotOffHost))
	mux.HandleFunc("POST /api/inspect-final-existing-deployment-rollback-snapshot", app.requireLocalToken(app.inspectFinalRollbackSnapshot))
	mux.HandleFunc("POST /api/inspect-initial-install", app.requireLocalToken(app.inspectInitialInstall))
	mux.HandleFunc("POST /api/plan", app.requireLocalToken(app.createPlan))
	mux.HandleFunc("POST /api/install", app.requireLocalToken(app.install))
	mux.HandleFunc("POST /api/bootstrap-admin", app.requireLocalToken(app.bootstrapAdmin))
	mux.HandleFunc("GET /api/status", app.requireLocalToken(app.status))
	mux.HandleFunc("POST /api/disconnect", app.requireLocalToken(app.disconnect))

	return mux
}

// serveSetupUI owns the workstation HTTP server lifecycle and always clears
 // pending authentication material and SSH sessions before returning.
func serveSetupUI(server *http.Server, listener net.Listener, app *setupApp, signals <-chan os.Signal) error {
	defer app.close()

	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.Serve(listener) }()

	select {
	case sig := <-signals:
		log.Printf("Received %s; stopping local Setup UI.", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			_ = server.Close()
			return fmt.Errorf("stop local Setup UI: %w", err)
		}
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = server.Close()
			return fmt.Errorf("local Setup UI stopped unexpectedly: %w", err)
		}
	}
	return nil
}

// removeTemporarySetupRootCertificate removes only the exact public PEM file
// created for this Setup process. A missing file is already clean; every other
// removal failure is surfaced to the caller so it cannot be silently ignored.
func removeTemporarySetupRootCertificate(path string) error {
	if path == "" {
		return errors.New("temporary Setup root CA certificate path is empty")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove temporary Setup root CA certificate: %w", err)
	}
	return nil
}

// validateSetupListenAddress validates the address used by the local Setup listener.
func validateSetupListenAddress(listenAddr string) error {
	host, portText, err := net.SplitHostPort(listenAddr)
	if err != nil { return fmt.Errorf("invalid listen address: %w", err) }
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return errors.New("Setup HTTPS listener port must be between 0 and 65535")
	}
	if port == 80 {
		return errors.New("TCP port 80 is prohibited; Setup requires HTTPS on a non-80 loopback port")
	}
	ip := net.ParseIP(strings.Trim(host,"[]"))
	if ip == nil || !ip.IsLoopback() {
		return errors.New("Euryphos Setup only listens on a loopback address; remote administration is performed through SSH")
	}
	return nil
}

// requireHTTPS ensures Setup requests use HTTPS.
func requireHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			http.Error(w, "HTTPS is required for Euryphos Setup", http.StatusUpgradeRequired)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// generateSetupHTTPSIdentity creates the temporary HTTPS identity used by Setup.
func generateSetupHTTPSIdentity(loopbackHost string, now time.Time) (*tls.Config, []byte, string, error) {
	if now.IsZero() {
		return nil, nil, "", errors.New("certificate generation time is required")
	}
	host := strings.Trim(strings.TrimSpace(loopbackHost), "[]")
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, nil, "", errors.New("Setup HTTPS identity must be bound to a loopback IP address")
	}

	// Use a private, short-lived ML-DSA-44 root CA and a separate ML-DSA-44
	// localhost server leaf. The operator imports only the public root into
	// the browser's local trust store; the CA private key never leaves memory.
	rootKey, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		return nil, nil, "", fmt.Errorf("generate temporary Setup root CA key: %w", err)
	}
	leafKey, err := mldsa.GenerateKey(mldsa.MLDSA44())
	if err != nil {
		return nil, nil, "", fmt.Errorf("generate temporary Setup server key: %w", err)
	}
	newSerial := func() (*big.Int, error) {
		serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
		if err != nil {
			return nil, err
		}
		if serial.Sign() == 0 {
			serial.SetInt64(1)
		}
		return serial, nil
	}
	rootSerial, err := newSerial()
	if err != nil {
		return nil, nil, "", fmt.Errorf("generate temporary Setup root CA serial: %w", err)
	}
	leafSerial, err := newSerial()
	if err != nil {
		return nil, nil, "", fmt.Errorf("generate temporary Setup server serial: %w", err)
	}

	rootTemplate := &x509.Certificate{
		SignatureAlgorithm:  x509.MLDSA44,
		SerialNumber:        rootSerial,
		Subject:             pkix.Name{CommonName: "Euryphos Temporary Setup Root " + rootSerial.Text(16)},
		NotBefore:           now.Add(-5 * time.Minute),
		NotAfter:            now.Add(24 * time.Hour),
		KeyUsage:            x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                true,
		MaxPathLen:          0,
		MaxPathLenZero:      true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootKey.Public(), rootKey)
	if err != nil {
		return nil, nil, "", fmt.Errorf("create temporary Setup root CA certificate: %w", err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return nil, nil, "", fmt.Errorf("parse temporary Setup root CA certificate: %w", err)
	}

	leafTemplate := &x509.Certificate{
		SignatureAlgorithm:  x509.MLDSA44,
		SerialNumber:        leafSerial,
		Subject:             pkix.Name{CommonName: "localhost"},
		NotBefore:           now.Add(-5 * time.Minute),
		NotAfter:            now.Add(24 * time.Hour),
		KeyUsage:            x509.KeyUsageDigitalSignature,
		ExtKeyUsage:         []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:             []string{"localhost"},
		IPAddresses:          []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1"), ip},
		BasicConstraintsValid: true,
		IsCA:                false,
		AuthorityKeyId:      rootCert.SubjectKeyId,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, rootCert, leafKey.Public(), rootKey)
	if err != nil {
		return nil, nil, "", fmt.Errorf("create temporary Setup server certificate: %w", err)
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		return nil, nil, "", fmt.Errorf("parse temporary Setup server certificate: %w", err)
	}

	rootCertificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	leafCertificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyDER, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		return nil, nil, "", fmt.Errorf("encode temporary Setup server private key: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	pairPEM := append(append([]byte(nil), leafCertificatePEM...), rootCertificatePEM...)
	pair, err := tls.X509KeyPair(pairPEM, keyPEM)
	for i := range keyDER {
		keyDER[i] = 0
	}
	for i := range keyPEM {
		keyPEM[i] = 0
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("validate temporary Setup certificate chain: %w", err)
	}
	pair.Leaf = leafCert

	fingerprint := sha256.Sum256(rootDER)
	config := &tls.Config{
		MinVersion:     tls.VersionTLS13,
		MaxVersion:     tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		Certificates:   []tls.Certificate{pair},
		NextProtos:     []string{"http/1.1"},
	}
	return config, rootCertificatePEM, hex.EncodeToString(fingerprint[:]), nil
}
// writeTemporarySetupRootCertificate writes the temporary public Setup root CA securely.
func writeTemporarySetupRootCertificate(certificatePEM []byte) (string, error) {
	if len(certificatePEM)==0 { return "",errors.New("temporary Setup root CA certificate is empty") }
	file,err:=os.CreateTemp("", "euryphos-setup-https-*.pem")
	if err!=nil { return "",err }
	path:=file.Name()
	if err:=file.Chmod(0600);err!=nil { _=file.Close();_ = os.Remove(path);return "",err }
	if _,err:=file.Write(certificatePEM);err!=nil { _=file.Close();_ = os.Remove(path);return "",err }
	if err:=file.Close();err!=nil { _=os.Remove(path);return "",err }
	return path,nil
}

// openSetupBrowser opens the local Setup interface in the default browser.
func openSetupBrowser(url string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		command = exec.Command("open", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	if err := command.Start(); err != nil {
		return err
	}
	go func() { _ = command.Wait() }()
	return nil
}

// localKnownHostsPath returns the local SSH known-hosts file path.
func localKnownHostsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate workstation home directory: %w", err)
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return "", fmt.Errorf("create workstation SSH directory: %w", err)
	}
	path := filepath.Join(sshDir, "known_hosts")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("open workstation known-hosts file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close workstation known-hosts file: %w", err)
	}
	return path, nil
}
