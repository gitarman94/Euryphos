package main

import (
	"bufio"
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
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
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

// run dispatches a Setup command or starts the Setup interface.
func run() error {
	listenAddr := flag.String("listen", "127.0.0.1:0", "local or remote IPv4 address and TCP port for the Setup HTTPS listener")
	ipv4 := flag.String("ipv4", "", "bind remote Setup to this specific local IPv4 address (implies --remote)")
	remote := flag.Bool("remote", false, "enable authenticated browser access from a remote workstation")
	noBrowser := flag.Bool("no-browser", false, "do not open the Setup UI in the default browser")
	flag.Parse()

	resolvedListenAddr, remoteMode, err := resolveSetupListenAddress(*listenAddr, *ipv4, *remote, os.Stdin, os.Stdout)
	if err != nil {
		return err
	}
	*listenAddr = resolvedListenAddr
	*remote = remoteMode
	host, _, _ := net.SplitHostPort(*listenAddr)

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		return fmt.Errorf("generate Setup access token: %w", err)
	}
	app := newSetupApp(hex.EncodeToString(tokenBytes))

	knownHostsPath, err := localKnownHostsPath()
	if err != nil {
		return err
	}
	app.knownHostsPath = knownHostsPath

	listener, err := net.Listen("tcp4", *listenAddr)
	if err != nil {
		return fmt.Errorf("listen for Setup UI: %w", err)
	}
	defer listener.Close()
	setupTLSConfig, setupRootCertificatePEM, setupFingerprint, err := generateSetupHTTPSIdentity(host, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("create Setup HTTPS identity: %w", err)
	}
	certificateFile, err := writeTemporarySetupRootCertificate(setupRootCertificatePEM)
	if err != nil {
		return fmt.Errorf("prepare temporary Setup trust certificate: %w", err)
	}
	defer func() {
		if err := removeTemporarySetupRootCertificate(certificateFile); err != nil {
			log.Printf("WARNING: could not remove the temporary public Setup root CA file %q; remove it manually after verifying the path: %v", filepath.Clean(certificateFile), err)
		}
	}()

	mux := newSetupMux(app)
	server := &http.Server{
		Handler:           app.accessControl(listener.Addr().String(), *remote, requireHTTPS(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Minute,
		WriteTimeout:      30 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}

	setupURL := "https://" + listener.Addr().String() + "/#access=" + app.token
	printSetupStartupInstructions(os.Stdout, setupURL, setupFingerprint, certificateFile, host, listener.Addr().(*net.TCPAddr).Port, *remote, setupRootCertificatePEM)
	if !*remote && !*noBrowser {
		if err := openSetupBrowser(setupURL); err != nil {
			fmt.Printf("Could not open a browser automatically; open this URL manually: %s\n", setupURL)
		}
	}
	fmt.Printf("Setup controller SSH known-hosts file: %s\n", filepath.Clean(knownHostsPath))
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

func printSetupStartupInstructions(output io.Writer, setupURL, fingerprint, certificateFile, host string, port int, remote bool, rootPEM []byte) {
	if remote {
		fmt.Fprintln(output, "============================================================")
		fmt.Fprintln(output, "EURYPHOS SETUP — REMOTE BROWSER SESSION")
		fmt.Fprintln(output, "============================================================")
		fmt.Fprintln(output)
		fmt.Fprintln(output, "1. COPY THE SETUP URL")
		fmt.Fprintln(output, "   Paste the entire URL into your browser after step 4. Keep it private;")
		fmt.Fprintln(output, "   the access token in it grants control of this Setup session:")
		fmt.Fprintf(output, "   %s\n", setupURL)
		fmt.Fprintln(output)
		fmt.Fprintln(output, "2. SAVE THE ROOT CERTIFICATE ON YOUR BROWSER WORKSTATION")
		fmt.Fprintln(output, "   Create a plain-text file on the workstation Desktop named:")
		fmt.Fprintln(output, "   euryphos-setup-root.pem")
		fmt.Fprintln(output, "   Copy only the complete certificate block shown at the end")
		fmt.Fprintln(output, "   of these instructions, including BEGIN and END CERTIFICATE.")
		fmt.Fprintln(output, "   Do not copy the heading lines or add any other text.")
		fmt.Fprintln(output, "   SSH/file transfer is not required.")
		fmt.Fprintln(output)
		fmt.Fprintln(output, "3. VERIFY THE FINGERPRINT BEFORE IMPORTING")
		fmt.Fprintf(output, "   Expected SHA-256 fingerprint (DER): %s\n", fingerprint)
		fmt.Fprintln(output, "   On a Linux browser workstation, run:")
		fmt.Fprintln(output, "   openssl x509 -in ~/Desktop/euryphos-setup-root.pem -outform DER | sha256sum")
		fmt.Fprintln(output, "   The 64-character hash must match the expected fingerprint exactly.")
		fmt.Fprintln(output, "   If it differs, stop. Do not import the certificate.")
		fmt.Fprintln(output)
		fmt.Fprintln(output, "4. TRUST THE ROOT, THEN OPEN THE URL")
		fmt.Fprintln(output, "   Import this certificate as a root CA for website identification")
		fmt.Fprintln(output, "   in the browser, restart the browser, then open the URL from step 1.")
		fmt.Fprintln(output, "   A certificate warning before this root is trusted is expected.")
		fmt.Fprintln(output, "   Never bypass a browser certificate warning.")
		fmt.Fprintln(output)
		fmt.Fprintln(output, "NETWORK: restrict this TCP port to the browser workstation's source IP.")
		fmt.Fprintf(output, "          Setup listens only on %s:%d.\n", host, port)
		fmt.Fprintln(output, "CLEANUP: when Setup exits, remove the temporary root CA from the")
		fmt.Fprintln(output, "         browser trust store and delete the Desktop PEM file.")
		fmt.Fprintln(output, "Keep this terminal open while using Setup.")
		fmt.Fprintln(output)
		fmt.Fprintln(output, "---------------- BEGIN PUBLIC ROOT CA CERTIFICATE ----------------")
		fmt.Fprint(output, string(rootPEM))
		if len(rootPEM) > 0 && rootPEM[len(rootPEM)-1] != '\n' {
			fmt.Fprintln(output)
		}
		fmt.Fprintln(output, "----------------- END PUBLIC ROOT CA CERTIFICATE -----------------")
		return
	}

	fmt.Fprintln(output, "Euryphos Setup is running.")
	fmt.Fprintf(output, "Open this address in the browser on this computer: %s\n", setupURL)
	fmt.Fprintf(output, "Temporary Setup root CA SHA-256 fingerprint: %s\n", fingerprint)
	fmt.Fprintf(output, "Temporary public Setup root CA certificate file: %s\n", certificateFile)
	fmt.Fprintln(output, "The Setup UI is bound to IPv4 loopback only. The remote target is managed separately through SSH.")
	fmt.Fprintln(output, "Import only the temporary root CA from the path above after verifying its DER SHA-256 fingerprint. Never bypass a browser certificate warning.")
	fmt.Fprintln(output, "Keep this terminal open while using Setup.")
}
// newSetupMux constructs all local Setup UI routes. Keeping registration in one
// testable constructor prevents duplicate Go 1.22+ ServeMux patterns from
// panicking only when the Setup controller process starts.
func newSetupMux(app *setupApp) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", app.page)
	mux.HandleFunc("GET /api/ssh-identity", app.requireLocalToken(app.sshIdentity))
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

// serveSetupUI owns the Setup controller HTTPS server lifecycle and always clears
 // pending authentication material and SSH sessions before returning.
func serveSetupUI(server *http.Server, listener net.Listener, app *setupApp, signals <-chan os.Signal) error {
	defer app.close()

	serverErrors := make(chan error, 1)
	go func() { serverErrors <- server.Serve(listener) }()

	select {
	case sig := <-signals:
		log.Printf("Received %s; stopping Setup UI.", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			_ = server.Close()
			return fmt.Errorf("stop Setup UI: %w", err)
		}
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = server.Close()
			return fmt.Errorf("Setup UI stopped unexpectedly: %w", err)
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

type setupIPv4Interface struct {
	Name    string
	Address string
}

// selectSetupIPv4Address chooses the only active IPv4 address or prompts before Setup starts.
func selectSetupIPv4Address(input io.Reader, output io.Writer) (string, error) {
	interfaces, err := listSetupIPv4Interfaces()
	if err != nil {
		return "", err
	}
	return chooseSetupIPv4Interface(interfaces, input, output)
}

func listSetupIPv4Interfaces() ([]setupIPv4Interface, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("list network interfaces: %w", err)
	}
	candidates := make([]setupIPv4Interface, 0)
	seen := make(map[string]struct{})
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			var ip net.IP
			switch value := address.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			ip = ip.To4()
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			key := iface.Name + "\x00" + ip.String()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			candidates = append(candidates, setupIPv4Interface{Name: iface.Name, Address: ip.String()})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Name == candidates[j].Name {
			return candidates[i].Address < candidates[j].Address
		}
		return candidates[i].Name < candidates[j].Name
	})
	if len(candidates) == 0 {
		return nil, errors.New("remote Setup needs an active non-loopback IPv4 address; assign one or specify --ipv4 <VM_IP>")
	}
	return candidates, nil
}

// validateActiveSetupIPv4Address requires a selected remote address to belong to an active interface.
func validateActiveSetupIPv4Address(address string) error {
	interfaces, err := listSetupIPv4Interfaces()
	if err != nil {
		return err
	}
	for _, iface := range interfaces {
		if iface.Address == address {
			return nil
		}
	}
	return fmt.Errorf("remote Setup IPv4 address %s is not assigned to an active non-loopback interface", address)
}
// chooseSetupIPv4Interface never guesses when multiple active interfaces are available.
func chooseSetupIPv4Interface(candidates []setupIPv4Interface, input io.Reader, output io.Writer) (string, error) {
	if len(candidates) == 0 {
		return "", errors.New("no active non-loopback IPv4 interfaces are available for remote Setup")
	}
	if len(candidates) == 1 {
		fmt.Fprintf(output, "Using the only active IPv4 interface: %s (%s).\n", candidates[0].Name, candidates[0].Address)
		return candidates[0].Address, nil
	}

	fmt.Fprintln(output, "Multiple active IPv4 interfaces are available:")
	for i, candidate := range candidates {
		fmt.Fprintf(output, "  %d) %s — %s\n", i+1, candidate.Name, candidate.Address)
	}
	reader := bufio.NewReader(input)
	for {
		fmt.Fprintf(output, "Select the interface for remote Setup access [1-%d]: ", len(candidates))
		line, readErr := reader.ReadString('\n')
		selection, parseErr := strconv.Atoi(strings.TrimSpace(line))
		if parseErr == nil && selection >= 1 && selection <= len(candidates) {
			chosen := candidates[selection-1]
			fmt.Fprintf(output, "Selected %s (%s). Setup will bind only this IPv4 address.\n", chosen.Name, chosen.Address)
			return chosen.Address, nil
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return "", errors.New("no valid interface selection was received; Setup was not started")
			}
			return "", fmt.Errorf("read Setup interface selection: %w", readErr)
		}
		fmt.Fprintf(output, "Enter a number from 1 to %d.\n", len(candidates))
	}
}

// resolveSetupListenAddress applies explicit address overrides before network discovery.
func resolveSetupListenAddress(listenAddr, ipv4 string, remote bool, input io.Reader, output io.Writer) (string, bool, error) {
	const defaultListenAddr = "127.0.0.1:0"
	if ipv4 != "" {
		if listenAddr != defaultListenAddr {
			return "", false, errors.New("--ipv4 cannot be combined with --listen; use one address selector")
		}
		ip := net.ParseIP(ipv4)
		if ip == nil || ip.To4() == nil || strings.Contains(ipv4, ":") {
			return "", false, errors.New("--ipv4 requires a numeric IPv4 address assigned to an active local interface")
		}
		remote = true
		listenAddr = net.JoinHostPort(ip.To4().String(), "0")
	} else if remote && listenAddr == defaultListenAddr {
		address, err := selectSetupIPv4Address(input, output)
		if err != nil {
			return "", false, err
		}
		listenAddr = net.JoinHostPort(address, "0")
	}
	if err := validateSetupListenAddress(listenAddr, remote); err != nil {
		return "", false, err
	}
	if remote {
		host, _, _ := net.SplitHostPort(listenAddr)
		if err := validateActiveSetupIPv4Address(host); err != nil {
			return "", false, err
		}
	}
	return listenAddr, remote, nil
}

// validateSetupListenAddress validates the IPv4 address used by the Setup listener.
func validateSetupListenAddress(listenAddr string, remote bool) error {
	host, portText, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return errors.New("Setup HTTPS listener port must be between 0 and 65535")
	}
	if port == 80 {
		return errors.New("TCP port 80 is prohibited; Setup requires HTTPS on a non-80 port")
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil || ip.To4() == nil || strings.Contains(host, ":") {
		return errors.New("Setup must bind to a numeric IPv4 address")
	}
	if remote {
		if ip.IsLoopback() || !ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast() {
			return errors.New("remote Setup must bind to a specific, active, non-loopback unicast IPv4 address; wildcard addresses are prohibited")
		}
		return nil
	}
	if !ip.IsLoopback() {
		return errors.New("non-loopback Setup access requires the explicit --remote option")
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
func generateSetupHTTPSIdentity(bindHost string, now time.Time) (*tls.Config, []byte, string, error) {
	if now.IsZero() {
		return nil, nil, "", errors.New("certificate generation time is required")
	}
	host := strings.Trim(strings.TrimSpace(bindHost), "[]")
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsLoopback() && (!ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast())) {
		return nil, nil, "", errors.New("Setup HTTPS identity requires a specific IPv4 unicast address")
	}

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
		SignatureAlgorithm: x509.MLDSA44,
		SerialNumber: rootSerial,
		Subject: pkix.Name{CommonName: "Euryphos Temporary Setup Root " + rootSerial.Text(16)},
		NotBefore: now.Add(-5 * time.Minute),
		NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA: true,
		MaxPathLen: 0,
		MaxPathLenZero: true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootKey.Public(), rootKey)
	if err != nil {
		return nil, nil, "", fmt.Errorf("create temporary Setup root CA certificate: %w", err)
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return nil, nil, "", fmt.Errorf("parse temporary Setup root CA certificate: %w", err)
	}

	commonName := "Euryphos Temporary Setup " + ip.String()
	dnsNames := []string(nil)
	ipAddresses := []net.IP{ip.To4()}
	if ip.IsLoopback() {
		commonName = "localhost"
		dnsNames = []string{"localhost"}
		if !ip.Equal(net.ParseIP("127.0.0.1")) {
			ipAddresses = append(ipAddresses, net.ParseIP("127.0.0.1"))
		}
	}
	leafTemplate := &x509.Certificate{
		SignatureAlgorithm: x509.MLDSA44,
		SerialNumber: leafSerial,
		Subject: pkix.Name{CommonName: commonName},
		NotBefore: now.Add(-5 * time.Minute),
		NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: dnsNames,
		IPAddresses: ipAddresses,
		BasicConstraintsValid: true,
		IsCA: false,
		AuthorityKeyId: rootCert.SubjectKeyId,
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
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		Certificates: []tls.Certificate{pair},
		NextProtos: []string{"http/1.1"},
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
		return "", fmt.Errorf("locate Setup controller home directory: %w", err)
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return "", fmt.Errorf("create Setup controller SSH directory: %w", err)
	}
	path := filepath.Join(sshDir, "known_hosts")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("open Setup controller known-hosts file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close Setup controller known-hosts file: %w", err)
	}
	return path, nil
}
