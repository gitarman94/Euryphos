package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	_ "modernc.org/sqlite"
)

const serverListenNetwork = "tcp4"

type Server struct {
	db                      *sql.DB
	natsConn                *nats.Conn
	natsAuthConn            *nats.Conn
	natsControlConn         *nats.Conn
	natsReceiptSubscription *nats.Subscription
	natsWorkReceiptReplyOverride func(*nats.Msg, []byte) error // Test-only response seam; production leaves nil.
	natsAuthIssuerKey       nkeys.KeyPair
	natsAuthEncryptionKey   nkeys.KeyPair
	masterNATSAuthenticator func(context.Context, []*x509.Certificate) error
	natsControlAuthenticator func(context.Context, []*x509.Certificate) error
	natsAuthStoreLoader func() (*pki.ProtectedStore, error) // Test-only protected-store seam; production uses the system store.
	natsAuthSubscription       *nats.Subscription
	natsBootstrapSubscription  *nats.Subscription
	natsAuthCalloutWG          sync.WaitGroup
	natsDeliveryWG             sync.WaitGroup
	natsAuthCalloutMu          sync.Mutex
	natsAuthCalloutClosed      bool
	natsBootstrapSessionsMu    sync.Mutex
	natsBootstrapSessions      map[string]natsBootstrapSession
	testAdminToken          string // Set only by tests; production startup never configures a bearer administrator.
	initialSetupNATSReadinessOverride func() bool // Test-only readiness seam; production leaves nil.
	agentBootstrapTokenHash string
	onlineGrace             time.Duration
	jobStaleAfter           time.Duration
	onlineGraceEnvOverride  bool
	jobStaleEnvOverride     bool
	runtimeSettingsMu       sync.RWMutex
	cookieSecure            bool
	uiPort                  string
	config                  *ConfigManager
	deploymentManifestPath  string
	dbPath                  string
	backupDir               string
	startedAt               time.Time
	deviceCertificateIssuer      func(deviceID string, csrPEM []byte, now time.Time) ([]byte, error)
	testNow                      func() time.Time // Test-only clock for deterministic expiry boundary coverage.
	deviceMTLSRevocationMaterial  func() (issuerPEM, crlPEM []byte, err error) // Test override; production uses the short-lived protected-file cache.
	deviceMTLSCacheMu             sync.Mutex
	deviceMTLSCacheUntil          time.Time
	deviceMTLSCachedIssuerPEM     []byte
	deviceMTLSCachedCRLPEM        []byte
	// Test-only protected proof-store override; production uses the fixed root-owned /run path.
	initialSetupBootstrapProofDirectory string
	initialSetupBootstrapProofOwnerUID uint32
	initialSetupBootstrapProofServiceGID uint32
}

type response map[string]any

// onlineGraceDuration returns the grace period used to classify device presence.
func (s *Server) onlineGraceDuration() time.Duration {
	s.runtimeSettingsMu.RLock()
	defer s.runtimeSettingsMu.RUnlock()
	return s.onlineGrace
}

// setOnlineGraceDuration sets the grace period used to classify device presence.
func (s *Server) setOnlineGraceDuration(value time.Duration) {
	s.runtimeSettingsMu.Lock()
	s.onlineGrace = value
	s.runtimeSettingsMu.Unlock()
}

// jobStaleDuration returns the timeout used to identify stale jobs.
func (s *Server) jobStaleDuration() time.Duration {
	s.runtimeSettingsMu.RLock()
	defer s.runtimeSettingsMu.RUnlock()
	return s.jobStaleAfter
}

// setJobStaleDuration sets the timeout used to identify stale jobs.
func (s *Server) setJobStaleDuration(value time.Duration) {
	s.runtimeSettingsMu.Lock()
	s.jobStaleAfter = value
	s.runtimeSettingsMu.Unlock()
}

// serverNowUTC returns the current Server time in UTC.
func (s *Server) serverNowUTC() time.Time {
	if s != nil && s.testNow != nil {
		return s.testNow().UTC()
	}
	return time.Now().UTC()
}


// main starts the Euryphos Server process.
func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "reset-primary-password":
			if err := runResetPasswordCLI(); err != nil { log.Fatal(err) }
			return
		case "restore-database":
			if err := runRestoreDatabaseCLI(os.Args[2:]); err != nil { log.Fatal(err) }
			return
		}
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run loads configuration and starts the Server services.
func run() error {
	dbPath := env("EURYPHOS_DB_PATH", "./data/euryphos.db")
	db, err := openDatabase(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return err
	}
	if env("EURYPHOS_AUTO_MIGRATE", "true") == "true" {
		if err := migrate(ctx, db); err != nil {
			return fmt.Errorf("SQLite schema initialization/upgrade failed: %w", err)
		}
	}
	bootstrapToken := strings.TrimSpace(os.Getenv("EURYPHOS_AGENT_BOOTSTRAP_TOKEN"))
	_ = os.Unsetenv("EURYPHOS_AGENT_BOOTSTRAP_TOKEN")
	if bootstrapToken != "" && (len(bootstrapToken) < 32 || len(bootstrapToken) > 256) {
		return errors.New("EURYPHOS_AGENT_BOOTSTRAP_TOKEN must contain 32 to 256 characters")
	}
	config, err := NewConfigManager(ctx, db)
	if err != nil {
		return fmt.Errorf("load server configuration: %w", err)
	}

	natsEnabled, err := natsEnabledFromEnvironment()
	if err != nil {
		return err
	}
	var natsConnection *nats.Conn
	var natsAuthConnection *nats.Conn
	var natsControlConnection *nats.Conn
	var natsAuthEncryptionKey nkeys.KeyPair

	graceSeconds, err := config.Int(ctx, "devices.online_grace_seconds")
	if err != nil {
		return fmt.Errorf("load device online grace setting: %w", err)
	}
	onlineGraceEnvOverride := false
	if raw := os.Getenv("EURYPHOS_ONLINE_GRACE_SECONDS"); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 15 || parsed > 3600 {
			return errors.New("EURYPHOS_ONLINE_GRACE_SECONDS must be between 15 and 3600")
		}
		graceSeconds = parsed
		onlineGraceEnvOverride = true
	}
	jobStaleSeconds, err := config.Int(ctx, "jobs.stale_after_seconds")
	if err != nil {
		return fmt.Errorf("load job stale-after setting: %w", err)
	}
	jobStaleEnvOverride := false
	if raw := os.Getenv("EURYPHOS_JOB_STALE_SECONDS"); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 60 || parsed > 86400 {
			return errors.New("EURYPHOS_JOB_STALE_SECONDS must be between 60 and 86400")
		}
		jobStaleSeconds = parsed
		jobStaleEnvOverride = true
	}
	httpsAddr := strings.TrimSpace(os.Getenv("EURYPHOS_HTTPS_LISTEN"))
	if err := validateExplicitHTTPSListenAddress(httpsAddr); err != nil {
		return err
	}
	httpsServerName := strings.TrimSpace(os.Getenv("EURYPHOS_HTTPS_SERVER_NAME"))
	if httpsServerName == "" {
		return errors.New("EURYPHOS_HTTPS_SERVER_NAME is required; configure the DNS name or IP address that clients will use")
	}
	httpsPort := listenPort(httpsAddr, "443")
	if err := validateNoPort80Listener(httpsAddr, "443"); err != nil { return err }
	browserTLSConfig, err := loadMasterBrowserTLSConfig(httpsServerName, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("load and validate the mandatory Master HTTPS identity: %w", err)
	}
	agentMTLSEnabled, err := parseOptionalBoolean(os.Getenv("EURYPHOS_AGENT_MTLS_ENABLED"))
	if err != nil {
		return fmt.Errorf("invalid EURYPHOS_AGENT_MTLS_ENABLED setting: %w", err)
	}
	agentMTLSAddr := env("EURYPHOS_AGENT_MTLS_LISTEN", ":8443")
	if err := validateNoPort80Listener(agentMTLSAddr, "8443"); err != nil { return err }
	var agentMTLSTLSConfig *tls.Config
	if agentMTLSEnabled {
		serverName := strings.TrimSpace(os.Getenv("EURYPHOS_AGENT_MTLS_SERVER_NAME"))
		deploymentID := strings.TrimSpace(os.Getenv("EURYPHOS_AGENT_MTLS_DEPLOYMENT_ID"))
		nodeID := env("EURYPHOS_AGENT_MTLS_NODE_ID", "api")
		if serverName == "" || deploymentID == "" {
			return errors.New("EURYPHOS_AGENT_MTLS_SERVER_NAME and EURYPHOS_AGENT_MTLS_DEPLOYMENT_ID are required when Agent mTLS is enabled")
		}
		agentMTLSTLSConfig, err = loadAgentAPIMTLSConfig(deploymentID, nodeID, serverName, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("load and validate dedicated Agent API mTLS identity: %w", err)
		}
	}
	if agentMTLSEnabled && agentMTLSAddr == httpsAddr {
		return errors.New("EURYPHOS_AGENT_MTLS_LISTEN must use an address separate from the mandatory HTTPS application listener")
	}
	if natsEnabled {
		// Establish the responder transport first. The operational broker-control
		// certificate must pass through the callback, so its connection cannot
		// be opened until the responder subscription is active.
		natsAuthConnection, natsAuthEncryptionKey, err = loadNATSAuthResponderConnection(defaultDeploymentManifestPath)
		if err != nil {
			return fmt.Errorf("EURYPHOS_NATS_ENABLED is true but the isolated auth responder mTLS connection failed: %w", err)
		}
		log.Printf("Dedicated NATS auth responder connected with its own mTLS identity")
	}
	s := &Server{db: db, natsConn: nil, natsAuthConn: natsAuthConnection, natsControlConn: nil,
		natsAuthEncryptionKey: natsAuthEncryptionKey, dbPath: dbPath,
		agentBootstrapTokenHash: func() string { if bootstrapToken == "" { return "" }; return hash(bootstrapToken) }(),
		backupDir: env("EURYPHOS_BACKUP_DIR", "/var/lib/euryphos/backups"),
		config: config, onlineGrace: time.Duration(graceSeconds) * time.Second,
		jobStaleAfter: time.Duration(jobStaleSeconds) * time.Second,
		onlineGraceEnvOverride: onlineGraceEnvOverride, jobStaleEnvOverride: jobStaleEnvOverride,
		deploymentManifestPath: defaultDeploymentManifestPath,
		cookieSecure: true,
		uiPort: httpsPort,
		startedAt: time.Now().UTC()}
	if natsAuthConnection != nil {
		defer natsAuthConnection.Close()
	}
	if natsEnabled {
		// Start and flush the isolated auth responder before opening any client
		// identity that is delegated to it, including the broker-control client.
		if err := s.startNATSAuthCallout(); err != nil {
			return fmt.Errorf("start isolated NATS authorization responder: %w", err)
		}
		// Stop the responder after dependent client connections are closed,
		// but before closing the underlying responder transport.
		defer s.stopNATSAuthCallout()
		natsControlConnection, err = loadNATSControlConnection(defaultDeploymentManifestPath)
		if err != nil {
			return fmt.Errorf("EURYPHOS_NATS_ENABLED is true but the separate broker-control mTLS authorization failed: %w", err)
		}
		s.natsControlConn = natsControlConnection
		defer natsControlConnection.Close()
		log.Printf("Dedicated NATS broker-control connection established through CRL-aware callback authorization")

		crlWatchContext, cancelCRLWatch := context.WithCancel(context.Background())
		defer cancelCRLWatch()
		if err := s.startNATSCRLSessionWatcher(crlWatchContext); err != nil {
			return fmt.Errorf("start protected CRL session enforcement watcher: %w", err)
		}

		// The protected revocation watcher is active before the operational
		// Master session starts, and no identity bypasses auth-callout validation.
		natsConnection, err = loadMasterNATSConnection(defaultDeploymentManifestPath)
		if err != nil {
			return fmt.Errorf("EURYPHOS_NATS_ENABLED is true but the Master mTLS authorization/probe failed: %w", err)
		}
		s.natsConn = natsConnection
		defer natsConnection.Close()
		log.Printf("Operational Master NATS connection established with mTLS and callback authorization")
		if err := s.startNATSBootstrap(); err != nil {
			return fmt.Errorf("start Master NATS bootstrap enrollment handler: %w", err)
		}
		natsDeliveryCtx, cancelNATSDelivery := context.WithCancel(context.Background())
		defer func() {
			cancelNATSDelivery()
			s.natsDeliveryWG.Wait()
		}()
		if err := s.startNATSOutboxDelivery(natsDeliveryCtx); err != nil {
			return fmt.Errorf("start NATS outbox delivery: %w", err)
		}
		log.Printf("Core NATS outbox dispatcher and Agent receipt subscriber started")
	}

	httpsListener, err := net.Listen(serverListenNetwork, httpsAddr)
	if err != nil {
		return fmt.Errorf("listen for mandatory Euryphos HTTPS on %s: %w", httpsAddr, err)
	}
	var agentMTLSListener net.Listener
	if agentMTLSEnabled {
		agentMTLSListener, err = net.Listen(serverListenNetwork, agentMTLSAddr)
		if err != nil {
			_ = httpsListener.Close()
			return fmt.Errorf("listen for Agent API mTLS on %s: %w", agentMTLSAddr, err)
		}
	}

	serverTimeouts := func(addr string, handler http.Handler) *http.Server {
		return &http.Server{
			Addr:              addr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
	}
	type servingServer struct {
		name   string
		server *http.Server
		serve  func() error
	}
	serving := make([]servingServer, 0, 2)
	browserServer := serverTimeouts(httpsAddr, browserHTTPSRoutes(s))
	httpsListener = tls.NewListener(httpsListener, browserTLSConfig)
	serving = append(serving, servingServer{
		name: "mandatory HTTPS application listener", server: browserServer,
		serve: func() error { return browserServer.Serve(httpsListener) },
	})
	log.Printf("Euryphos console, browser API, Agent machine API, enrollment and Setup endpoints listening with HTTPS on %s (SQLite: %s)",
		httpsAddr, env("EURYPHOS_DB_PATH", "./data/euryphos.db"))
	if agentMTLSEnabled {
		agentMTLSServer := serverTimeouts(agentMTLSAddr, deviceMTLSRoutes(s))
		mtlsListener := tls.NewListener(agentMTLSListener, agentMTLSTLSConfig)
		serving = append(serving, servingServer{
			name: "Agent API mTLS listener", server: agentMTLSServer,
			serve: func() error { return agentMTLSServer.Serve(mtlsListener) },
		})
		log.Printf("Euryphos Agent API mTLS listener enabled on %s; device bearer credentials are not accepted on this listener", agentMTLSAddr)
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	serverErrors := make(chan error, len(serving))
	for _, entry := range serving {
		entry := entry
		go func() { serverErrors <- entry.serve() }()
	}

	shutdown := func() error {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer shutdownCancel()
		var shutdownErrors []error
		for _, entry := range serving {
			if err := entry.server.Shutdown(shutdownCtx); err != nil {
				_ = entry.server.Close()
				shutdownErrors = append(shutdownErrors, fmt.Errorf("%s: %w", entry.name, err))
			}
		}
		return errors.Join(shutdownErrors...)
	}

	select {
	case serveErr := <-serverErrors:
		shutdownErr := shutdown()
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf("Euryphos listener failed: %w", serveErr)
		}
		if shutdownErr != nil {
			return fmt.Errorf("shut down Euryphos listeners: %w", shutdownErr)
		}
	case sig := <-signals:
		log.Printf("Received %s; gracefully shutting down Euryphos listeners", sig)
		if err := shutdown(); err != nil {
			return fmt.Errorf("graceful Euryphos shutdown: %w", err)
		}
		for i := 0; i < len(serving); i++ {
			if serveErr := <-serverErrors; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				return serveErr
			}
		}
	}

	log.Printf("Euryphos server stopped; SQLite connection pool will close cleanly")
	return nil
}

// routes builds the top-level HTTP route handler.
func routes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", apiHandler(s))
	mux.Handle("/", uiRoutes(s))
	return mux
}

// uiRoutes registers the browser interface routes.
func uiRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("GET /console", s.admin(s.consolePage))
	mux.HandleFunc("GET /console/", s.admin(s.consolePage))
	mux.HandleFunc("GET /assets/login.js", s.loginJS)
	mux.HandleFunc("GET /assets/app.js", s.consoleJS)
	mux.HandleFunc("GET /assets/app.css", s.consoleCSS)
	return mux
}

// apiRoutes registers the Server API routes.
func apiRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/ready", s.ready)
	mux.HandleFunc("POST /api/v1/auth/session", s.authSession)
	mux.HandleFunc("POST /api/v1/auth/setup", s.completeSetup)
	mux.HandleFunc("POST /api/v1/auth/logout", s.admin(s.logoutSession))
	mux.HandleFunc("POST /api/v1/auth/password", s.admin(s.changeOwnPassword))
	mux.HandleFunc("GET /api/v1/maintenance/database", s.admin(s.maintenanceDatabaseStatus))
	mux.HandleFunc("GET /api/v1/maintenance/certificates", s.admin(s.maintenanceCertificateInventory))
	mux.HandleFunc("GET /api/v1/maintenance/retired-device-certificates", s.admin(s.retiredDeviceCertificateInventory))
	mux.HandleFunc("POST /api/v1/maintenance/database/check", s.admin(s.maintenanceDatabaseCheck))
	mux.HandleFunc("POST /api/v1/maintenance/database/optimize", s.admin(s.optimizeMaintenanceDatabase))
	mux.HandleFunc("GET /api/v1/maintenance/database/backups", s.admin(s.listMaintenanceBackups))
	mux.HandleFunc("POST /api/v1/maintenance/database/backups", s.admin(s.createMaintenanceBackup))
	mux.HandleFunc("DELETE /api/v1/maintenance/database/backups/{name}", s.admin(s.deleteMaintenanceBackup))
	mux.HandleFunc("GET /api/v1/maintenance/database/backups/{name}", s.admin(s.downloadMaintenanceBackup))
	mux.HandleFunc("GET /api/v1/audit", s.admin(s.auditList))
	mux.HandleFunc("GET /api/v1/settings", s.admin(s.listServerSettings))
	mux.HandleFunc("GET /api/v1/deployment/manifest", s.admin(s.deploymentManifest))
	mux.HandleFunc("POST /api/v1/maintenance/setup-handoff", s.admin(s.createMaintenanceSetupHandoff))
	mux.HandleFunc("POST /api/v1/setup/handoff/redeem", s.redeemMaintenanceSetupHandoff)
	mux.HandleFunc("POST /api/v1/setup/pki-audit/receipt", s.submitMaintenancePKIAudit)
	mux.HandleFunc("POST /api/v1/setup/pki-bootstrap-crl/capability", s.createInitialSetupPKICRLBootstrapCapability)
	mux.HandleFunc("POST /api/v1/setup/pki-bootstrap-crl/receipt", s.submitInitialSetupPKICRLAudit)
	mux.HandleFunc("GET /api/v1/setup/pki-inventory/retired-device-certificates", s.listMaintenanceSetupRetiredDeviceCertificates)
	mux.HandleFunc("PUT /api/v1/settings/{key}", s.admin(s.updateServerSetting))
	mux.HandleFunc("GET /api/v1/users", s.admin(s.listUsers))
	mux.HandleFunc("POST /api/v1/users", s.admin(s.createUser))
	mux.HandleFunc("PUT /api/v1/users/{id}", s.admin(s.updateUserRole))
	mux.HandleFunc("POST /api/v1/users/{id}/password", s.admin(s.resetUserPassword))
	mux.HandleFunc("POST /api/v1/users/{id}/disable", s.admin(s.disableUser))
	mux.HandleFunc("POST /api/v1/users/{id}/enable", s.admin(s.enableUser))
	mux.HandleFunc("POST /api/v1/devices/{id}/approve", s.approve)
	mux.HandleFunc("POST /api/v1/devices/{id}/revoke", s.revoke)
	mux.HandleFunc("POST /api/v1/devices/{id}/identity/certificate", s.deviceCertificate(s.deviceAuth))
	mux.HandleFunc("GET /api/v1/devices/{id}/identity/certificate", s.admin(s.deviceCertificateStatus))
	mux.HandleFunc("POST /api/v1/devices/{id}/merge", s.admin(s.mergeDevice))
	mux.HandleFunc("GET /api/v1/devices/{id}/duplicates", s.admin(s.deviceDuplicates))
	mux.HandleFunc("POST /api/v1/devices/{id}/heartbeat", s.deviceAuth(s.heartbeat))
	mux.HandleFunc("POST /api/v1/devices/{id}/inventory", s.deviceAuth(s.inventory))
	mux.HandleFunc("GET /api/v1/devices", s.admin(s.devices))
	mux.HandleFunc("GET /api/v1/devices/{id}", s.admin(s.deviceDetail))
	mux.HandleFunc("GET /api/v1/devices/{id}/inventory/history", s.admin(s.inventoryHistory))
	mux.HandleFunc("GET /api/v1/actions", s.admin(s.listActions))
	mux.HandleFunc("GET /api/v1/actions/{id}", s.admin(s.getAction))
	mux.HandleFunc("POST /api/v1/actions/{id}/deployments", s.admin(s.createActionDeployment))
	mux.HandleFunc("POST /api/v1/questions/{id}/deployments", s.admin(s.createQuestionDeployment))
	mux.HandleFunc("POST /api/v1/tasks/{id}/deployments", s.admin(s.createTaskDeployment))
	mux.HandleFunc("POST /api/v1/deployments/{id}/activate", s.admin(s.activateDeployment))
	mux.HandleFunc("POST /api/v1/deployments/{id}/cancel", s.admin(s.cancelDeployment))
	mux.HandleFunc("GET /api/v1/task-runs", s.admin(s.listTaskRuns))
	mux.HandleFunc("GET /api/v1/task-runs/{id}", s.admin(s.getTaskRun))
	mux.HandleFunc("GET /api/v1/deployments", s.admin(s.listDeployments))
	mux.HandleFunc("GET /api/v1/deployments/{id}", s.admin(s.getDeployment))
	mux.HandleFunc("GET /api/v1/deployments/{id}/recovery", s.admin(s.deploymentRecovery))
	mux.HandleFunc("GET /api/v1/questions", s.admin(s.listQuestions))
	mux.HandleFunc("POST /api/v1/questions", s.admin(s.createQuestion))
	mux.HandleFunc("GET /api/v1/questions/{id}", s.admin(s.getQuestion))
	mux.HandleFunc("POST /api/v1/questions/{id}/revisions", s.admin(s.createQuestionRevision))
	mux.HandleFunc("POST /api/v1/questions/{id}/dispatch", s.admin(s.createQuestionDispatch))
	mux.HandleFunc("GET /api/v1/questions/{id}/dispatches", s.admin(s.listQuestionDispatches))
	mux.HandleFunc("GET /api/v1/question-dispatches/{id}", s.admin(s.getQuestionDispatch))
	mux.HandleFunc("GET /api/v1/question-dispatches/{id}/results", s.admin(s.getQuestionDispatchResults))
	mux.HandleFunc("GET /api/v1/tasks", s.admin(s.listTasks))
	mux.HandleFunc("POST /api/v1/tasks", s.admin(s.createTask))
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.admin(s.getTask))
	mux.HandleFunc("GET /api/v1/policies", s.admin(s.listPolicies))
	mux.HandleFunc("POST /api/v1/policies", s.admin(s.createPolicy))
	mux.HandleFunc("GET /api/v1/policies/{id}", s.admin(s.getPolicy))
	mux.HandleFunc("POST /api/v1/policies/{id}/revisions", s.admin(s.createPolicyRevision))
	mux.HandleFunc("POST /api/v1/policies/{id}/assignment-plans", s.admin(s.createPolicyAssignmentPlan))
	mux.HandleFunc("GET /api/v1/policy-assignment-plans", s.admin(s.listPolicyAssignmentPlans))
	mux.HandleFunc("GET /api/v1/policy-assignment-plans/{id}", s.admin(s.getPolicyAssignmentPlan))
	mux.HandleFunc("POST /api/v1/policy-assignment-plans/{id}/assign", s.admin(s.assignPolicyAssignmentPlan))
	mux.HandleFunc("GET /api/v1/policy-assignments", s.admin(s.listPolicyAssignments))
	mux.HandleFunc("GET /api/v1/policy-assignments/{id}", s.admin(s.getPolicyAssignment))
	mux.HandleFunc("POST /api/v1/policy-assignments/{id}/withdraw", s.admin(s.withdrawPolicyAssignment))
	mux.HandleFunc("POST /api/v1/tasks/{id}/revisions", s.admin(s.createTaskRevision))
	mux.HandleFunc("GET /api/v1/instructions", s.admin(s.listInstructions))
	mux.HandleFunc("POST /api/v1/instructions", s.admin(s.createInstruction))
	mux.HandleFunc("GET /api/v1/instructions/{id}", s.admin(s.getInstruction))
	mux.HandleFunc("POST /api/v1/instructions/{id}/revisions", s.admin(s.createInstructionRevision))
	mux.HandleFunc("POST /api/v1/instructions/{id}/dispatch", s.admin(s.dispatchInstruction))
	mux.HandleFunc("GET /api/v1/instruction-executions", s.admin(s.listInstructionExecutions))
	mux.HandleFunc("GET /api/v1/instruction-executions/{id}", s.admin(s.getInstructionExecution))
	mux.HandleFunc("GET /api/v1/jobs", s.admin(s.listJobs))
	mux.HandleFunc("GET /api/v1/job-alerts", s.admin(s.listJobAlerts))
	mux.HandleFunc("POST /api/v1/job-alerts/{id}/acknowledge", s.admin(s.acknowledgeJobAlert))
	mux.HandleFunc("POST /api/v1/job-alerts/{id}/resolve", s.admin(s.resolveJobAlert))
	mux.HandleFunc("POST /api/v1/jobs", s.admin(s.createJob))
	mux.HandleFunc("POST /api/v1/jobs/{id}/force-cancel", s.admin(s.forceCancelJob))
	mux.HandleFunc("POST /api/v1/jobs/{job}/targets/{device}/retry", s.admin(s.retryIndeterminateJobTarget))
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.admin(s.getJob))
	mux.HandleFunc("GET /api/v1/jobs/{id}/results", s.admin(s.jobResults))
	mux.HandleFunc("GET /api/v1/groups", s.admin(s.listGroups))
	mux.HandleFunc("POST /api/v1/groups", s.admin(s.createGroup))
	mux.HandleFunc("PUT /api/v1/groups/{id}", s.admin(s.updateGroup))
	mux.HandleFunc("DELETE /api/v1/groups/{id}", s.admin(s.deleteGroup))
	mux.HandleFunc("GET /api/v1/groups/{id}/members", s.admin(s.groupMembers))
	mux.HandleFunc("POST /api/v1/groups/{id}/members", s.admin(s.addGroupMembers))
	mux.HandleFunc("DELETE /api/v1/groups/{id}/members/{deviceID}", s.admin(s.removeGroupMember))
	return mux
}

// apiHandler applies browser security controls to the API handler.
func apiHandler(s *Server) http.Handler {
	port := s.uiPort
	if port == "" {
		port = "8080"
	}
	return securityHeaders(apiCORS(apiRoutes(s), port))
}

// validateExplicitHTTPSListenAddress rejects wildcard, hostname and incomplete
// management binds so NATS can own a separate direct Agent-ingress address.
func validateExplicitHTTPSListenAddress(address string) error {
	if strings.TrimSpace(address) == "" || address != strings.TrimSpace(address) {
		return errors.New("EURYPHOS_HTTPS_LISTEN must be an explicit management IP:port address")
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" {
		return errors.New("EURYPHOS_HTTPS_LISTEN must be an explicit management IP:port address")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
		return errors.New("EURYPHOS_HTTPS_LISTEN must use a specific unicast IPv4 address; wildcard, IPv6 and DNS binds are not permitted")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return errors.New("EURYPHOS_HTTPS_LISTEN must contain a valid TCP port from 1 to 65535")
	}
	return nil
}

// listenPort returns the configured port or the supplied fallback.
func listenPort(address, fallback string) string {
	_, port, err := net.SplitHostPort(address)
	if err != nil || port == "" || port == "0" {
		return fallback
	}
	return port
}

// requestHostname extracts a hostname from a host and port value.
func requestHostname(hostport string) string {
	if hostname, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(hostname, "[]")
	}
	return strings.Trim(hostport, "[]")
}

// originIsUI checks whether a request origin matches the HTTPS interface.
func originIsUI(originValue, requestHost string, requestTLS bool, uiPort string) bool {
	origin, err := url.Parse(originValue)
	if err != nil || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" {
		return false
	}
	if origin.Scheme != "https" || !requestTLS {
		return false
	}
	if !strings.EqualFold(origin.Hostname(), requestHostname(requestHost)) {
		return false
	}
	port := origin.Port()
	if port == "" {
		port = "443"
	}
	return port == uiPort
}

// apiCORS enforces the interface same-origin CORS policy.
func apiCORS(next http.Handler, uiPort string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		allowed := origin != "" && originIsUI(origin, r.Host, r.TLS != nil, uiPort)
		if origin != "" {
			w.Header().Add("Vary", "Origin")
		}
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Add("Vary", "Access-Control-Request-Method")
			w.Header().Add("Vary", "Access-Control-Request-Headers")
			if !allowed {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-Euryphos-CSRF")
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// openDatabase opens a secured SQLite database with bounded WAL connections.
func openDatabase(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve SQLite database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
		return nil, fmt.Errorf("create SQLite data directory: %w", err)
	}
	file, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("create SQLite database file: %w", err)
	}
	_ = file.Close()
	if runtime.GOOS != "windows" {
		if err := os.Chmod(abs, 0600); err != nil {
			return nil, fmt.Errorf("secure SQLite database permissions: %w", err)
		}
	}

	uriPath := filepath.ToSlash(abs)
	// Windows drive-letter paths need a leading slash in a file: URI (file:///C:/...).
	if runtime.GOOS == "windows" && len(uriPath) >= 2 && uriPath[1] == ':' {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	query := url.Values{}
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "busy_timeout(10000)")
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", uri+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	// Bound the connection pool. WAL allows concurrent readers, while writes remain
	// serialized by SQLite; a bounded pool prevents unbounded connection creation.
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	db.SetConnMaxLifetime(0)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to SQLite database: %w", err)
	}
	return db, nil
}

// migrate creates and upgrades the Server SQLite schema in one transaction.
func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS server_config (
			setting_key TEXT PRIMARY KEY,
			setting_value TEXT NOT NULL,
			default_value TEXT NOT NULL,
			value_type TEXT NOT NULL CHECK(value_type IN ('integer','boolean','string','json')),
			category TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_by TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_server_config_category ON server_config(category, setting_key)`,
		`CREATE TABLE IF NOT EXISTS devices (
			id TEXT PRIMARY KEY,
			database_id INTEGER,
			hostname TEXT NOT NULL DEFAULT '',
			fqdn TEXT NOT NULL DEFAULT '',
			os_family TEXT NOT NULL DEFAULT '',
			os_version TEXT NOT NULL DEFAULT '',
			os_architecture TEXT NOT NULL DEFAULT '',
			os_build TEXT NOT NULL DEFAULT '',
			os_install_date TEXT NOT NULL DEFAULT '',
			directory_type TEXT NOT NULL DEFAULT '',
			directory_domain TEXT NOT NULL DEFAULT '',
			organizational_unit TEXT NOT NULL DEFAULT '',
			directory_site TEXT NOT NULL DEFAULT '',
			manufacturer TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			serial_number TEXT NOT NULL DEFAULT '',
			smbios_uuid TEXT NOT NULL DEFAULT '',
			chassis_type TEXT NOT NULL DEFAULT '',
			cpu_model TEXT NOT NULL DEFAULT '',
			cpu_vendor TEXT NOT NULL DEFAULT '',
			cpu_architecture TEXT NOT NULL DEFAULT '',
			cpu_physical_cores INTEGER,
			cpu_logical_processors INTEGER,
			memory_total_bytes INTEGER,
			bios_version TEXT NOT NULL DEFAULT '',
			bios_release_date TEXT NOT NULL DEFAULT '',
			root_total_bytes INTEGER,
			root_free_bytes INTEGER,
			root_available_bytes INTEGER,
			last_boot TEXT NOT NULL DEFAULT '',
			uptime_seconds REAL,
			timezone TEXT NOT NULL DEFAULT '',
			agent_version TEXT NOT NULL DEFAULT '',
			local_ip TEXT NOT NULL DEFAULT '',
			mac_address TEXT NOT NULL DEFAULT '',
			default_gateway TEXT NOT NULL DEFAULT '',
			dns_servers_json TEXT NOT NULL DEFAULT '[]',
			connection_type TEXT NOT NULL DEFAULT '',
			duplicate_of TEXT,
			merged_into TEXT,
			status TEXT NOT NULL DEFAULT 'pending',
			token_hash TEXT,
			last_seen TEXT,
			first_connected_at TEXT,
			last_connected_at TEXT,
			last_inventory_at TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS device_certificate_identities (
			device_id TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
			csr_sha256 TEXT NOT NULL,
			certificate_chain_pem TEXT NOT NULL,
			fingerprint_sha256 TEXT NOT NULL UNIQUE,
			serial_number TEXT NOT NULL UNIQUE,
			issued_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			revoked_at TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_device_certificates_expiry ON device_certificate_identities(expires_at, revoked_at)`,
		`CREATE TABLE IF NOT EXISTS device_certificate_rotations (
			id TEXT PRIMARY KEY,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			csr_sha256 TEXT NOT NULL,
			certificate_chain_pem TEXT NOT NULL,
			fingerprint_sha256 TEXT NOT NULL UNIQUE,
			serial_number TEXT NOT NULL UNIQUE,
			previous_fingerprint_sha256 TEXT NOT NULL,
			issued_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'staged' CHECK(status IN ('staged','activated','cancelled','expired')),
			staged_at TEXT NOT NULL,
			activated_at TEXT,
			cancelled_at TEXT,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_device_certificate_rotations_one_staged
			ON device_certificate_rotations(device_id) WHERE status = 'staged'`,
		`CREATE INDEX IF NOT EXISTS idx_device_certificate_rotations_history
			ON device_certificate_rotations(device_id, created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS device_duplicate_candidates (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id),
			candidate_device_id TEXT NOT NULL REFERENCES devices(id),
			matched_on TEXT NOT NULL,
			confidence TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(device_id, candidate_device_id)
		)`,
		`CREATE TABLE IF NOT EXISTS audit_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			occurred_at TEXT NOT NULL,
			actor_type TEXT NOT NULL,
			actor_id TEXT NOT NULL DEFAULT '',
			event_type TEXT NOT NULL,
			outcome TEXT NOT NULL,
			target_type TEXT NOT NULL DEFAULT '',
			target_id TEXT NOT NULL DEFAULT '',
			source_ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			details_json TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_time ON audit_log(occurred_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_target ON audit_log(target_type, target_id, occurred_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_log_event ON audit_log(event_type, occurred_at DESC)`,
		`CREATE TABLE IF NOT EXISTS setup_handoffs (
			id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			created_by TEXT NOT NULL,
			deployment_id TEXT NOT NULL,
			master_node_id TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			redeemed_at TEXT,
			redeemed_from TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_handoffs_expiry ON setup_handoffs(expires_at, redeemed_at)`,
		`CREATE TABLE IF NOT EXISTS setup_pki_audit_capabilities (
			id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			handoff_id TEXT NOT NULL UNIQUE REFERENCES setup_handoffs(id) ON DELETE CASCADE,
			created_by TEXT NOT NULL,
			deployment_id TEXT NOT NULL,
			master_node_id TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			revoked_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_pki_audit_capabilities_expiry ON setup_pki_audit_capabilities(expires_at)`,
		`CREATE TABLE IF NOT EXISTS setup_pki_bootstrap_crl_capabilities (
			deployment_id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			operation_id TEXT NOT NULL UNIQUE,
			master_node_id TEXT NOT NULL,
			target_host TEXT NOT NULL,
			host_key_fingerprint TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			completed_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_pki_bootstrap_crl_expiry ON setup_pki_bootstrap_crl_capabilities(expires_at)`,
		`CREATE TABLE IF NOT EXISTS setup_pki_inventory_capabilities (
			id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			handoff_id TEXT NOT NULL UNIQUE REFERENCES setup_handoffs(id) ON DELETE CASCADE,
			created_by TEXT NOT NULL,
			deployment_id TEXT NOT NULL,
			master_node_id TEXT NOT NULL,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			revoked_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_pki_inventory_capabilities_expiry ON setup_pki_inventory_capabilities(expires_at)`,
		`CREATE TABLE IF NOT EXISTS setup_pki_audit_receipts (
			event_id TEXT PRIMARY KEY,
			operation_id TEXT NOT NULL,
			phase TEXT NOT NULL CHECK(phase IN ('started','result','reconciled')),
			action TEXT NOT NULL CHECK(action IN ('certificate.revocation','crl.initialization','crl.refresh')),
			actor_id TEXT NOT NULL,
			deployment_id TEXT NOT NULL,
			master_node_id TEXT NOT NULL,
			target_host TEXT NOT NULL,
			host_key_fingerprint TEXT NOT NULL,
			slot TEXT NOT NULL DEFAULT '',
			serial_number TEXT NOT NULL DEFAULT '',
			fingerprint_sha256 TEXT NOT NULL DEFAULT '',
			reason_code INTEGER NOT NULL DEFAULT 0,
			prior_crl_number TEXT NOT NULL,
			result_crl_number TEXT NOT NULL DEFAULT '',
			occurred_at TEXT NOT NULL,
			recorded_at TEXT NOT NULL,
			outcome TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			UNIQUE(operation_id, phase)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_pki_audit_deployment_time ON setup_pki_audit_receipts(deployment_id, recorded_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_setup_pki_audit_action_time ON setup_pki_audit_receipts(action, recorded_at DESC)`,
		`CREATE TABLE IF NOT EXISTS machine_groups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL COLLATE NOCASE UNIQUE,
			description TEXT NOT NULL DEFAULT '',
			group_type TEXT NOT NULL CHECK(group_type IN ('static','dynamic')),
			match_operator TEXT NOT NULL DEFAULT 'all' CHECK(match_operator IN ('all','any')),
			rules_json TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS device_group_memberships (
			group_id INTEGER NOT NULL REFERENCES machine_groups(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			added_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			added_by TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(group_id, device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_group_memberships_device ON device_group_memberships(device_id)`,
		`CREATE TABLE IF NOT EXISTS device_network_interfaces (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			interface_key TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			mac_address TEXT NOT NULL DEFAULT '',
			connection_type TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT '',
			addresses_json TEXT NOT NULL DEFAULT '[]',
			dhcp_enabled INTEGER NOT NULL DEFAULT 0,
			dhcp_server TEXT NOT NULL DEFAULT '',
			dhcp_lease_expires TEXT NOT NULL DEFAULT '',
			dhcp_lease_expiry_estimated INTEGER NOT NULL DEFAULT 0,
			mtu INTEGER,
			observed_at TEXT NOT NULL,
			UNIQUE(device_id, interface_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_network_interfaces_device ON device_network_interfaces(device_id)`,
		`CREATE TABLE IF NOT EXISTS device_storage_disks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			disk_key TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			manufacturer TEXT NOT NULL DEFAULT '',
			serial_number TEXT NOT NULL DEFAULT '',
			interface_type TEXT NOT NULL DEFAULT '',
			capacity_bytes INTEGER,
			logical_block_size INTEGER,
			is_removable INTEGER,
			is_rotational INTEGER,
			status TEXT NOT NULL DEFAULT '',
			observed_at TEXT NOT NULL,
			UNIQUE(device_id,disk_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_disks_device ON device_storage_disks(device_id)`,
		`CREATE TABLE IF NOT EXISTS device_storage_volumes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			volume_key TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			parent_key TEXT NOT NULL DEFAULT '',
			device TEXT NOT NULL DEFAULT '',
			filesystem TEXT NOT NULL DEFAULT '',
			mount_point TEXT NOT NULL DEFAULT '',
			volume_label TEXT NOT NULL DEFAULT '',
			capacity_bytes INTEGER,
			free_bytes INTEGER,
			available_bytes INTEGER,
			used_bytes INTEGER,
			block_size INTEGER,
			is_read_only INTEGER,
			status TEXT NOT NULL DEFAULT '',
			observed_at TEXT NOT NULL,
			UNIQUE(device_id,volume_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_volumes_device ON device_storage_volumes(device_id)`,
		`CREATE INDEX IF NOT EXISTS idx_storage_volumes_mount ON device_storage_volumes(mount_point)`,
		`CREATE TABLE IF NOT EXISTS device_services (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			service_key TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			display_name TEXT NOT NULL DEFAULT '',
			manager TEXT NOT NULL DEFAULT '',
			load_state TEXT NOT NULL DEFAULT '',
			active_state TEXT NOT NULL DEFAULT '',
			sub_state TEXT NOT NULL DEFAULT '',
			start_type TEXT NOT NULL DEFAULT '',
			account_name TEXT NOT NULL DEFAULT '',
			executable_path TEXT NOT NULL DEFAULT '',
			process_id INTEGER,
			description TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			observed_at TEXT NOT NULL,
			UNIQUE(device_id,service_key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_services_device ON device_services(device_id)`,
		`CREATE INDEX IF NOT EXISTS idx_services_state ON device_services(manager,active_state,start_type)`,
		`CREATE TABLE IF NOT EXISTS installed_software (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			name_normalized TEXT NOT NULL,
			version TEXT NOT NULL DEFAULT '',
			publisher TEXT NOT NULL DEFAULT '',
			package_manager TEXT NOT NULL DEFAULT '',
			first_seen_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			UNIQUE(device_id, name_normalized, version, package_manager)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_installed_software_name_version ON installed_software(name_normalized, version)`,
		`CREATE INDEX IF NOT EXISTS idx_installed_software_device ON installed_software(device_id)`,
		`CREATE TABLE IF NOT EXISTS device_inventory (
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			category TEXT NOT NULL,
			payload TEXT NOT NULL,
			observed_at TEXT NOT NULL,
			received_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(device_id, category)
		)`,
		`CREATE TABLE IF NOT EXISTS device_inventory_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			category TEXT NOT NULL,
			payload TEXT NOT NULL,
			observed_at TEXT NOT NULL,
			received_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS nats_inventory_receipts (
			message_id TEXT PRIMARY KEY,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			category TEXT NOT NULL,
			payload_sha256 TEXT NOT NULL,
			observed_at TEXT NOT NULL,
			received_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_inventory_receipts_device_category
			ON nats_inventory_receipts(device_id,category,received_at)`,
		`CREATE INDEX IF NOT EXISTS idx_inventory_history_device_category_id
			ON device_inventory_history(device_id, category, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_inventory_history_device_received
			ON device_inventory_history(device_id, received_at DESC)`,
		`DROP TABLE IF EXISTS setup_tokens`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			display_name TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL CHECK(role IN ('admin','enroller')),
			disabled INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			last_login_at TEXT,
			is_primary INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_users_role_disabled ON users(role, disabled)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_single_primary_admin ON users(is_primary) WHERE is_primary=1`,
		`CREATE TABLE IF NOT EXISTS admin_sessions (
			token_hash TEXT PRIMARY KEY,
			csrf_hash TEXT NOT NULL,
			user_id TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			source_ip TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_admin_sessions_expiry ON admin_sessions(expires_at)`,
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			action TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL DEFAULT 'queued',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS actions (
			id TEXT PRIMARY KEY,
			created_by TEXT NOT NULL DEFAULT 'system',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS action_revisions (
			id TEXT PRIMARY KEY,
			action_id TEXT NOT NULL REFERENCES actions(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			implementation_status TEXT NOT NULL CHECK(implementation_status IN ('implemented','platform_limited','not_implemented')),
			supported_platforms_json TEXT NOT NULL DEFAULT '[]',
			approval_required INTEGER CHECK(approval_required IN (0,1)),
			created_by TEXT NOT NULL DEFAULT 'system',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(action_id,revision_number),
			UNIQUE(action_id,id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_action_revisions_history ON action_revisions(action_id,revision_number DESC)`,
		`CREATE TABLE IF NOT EXISTS instructions (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','dispatched','archived')),
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_instructions_status_updated ON instructions(status,updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS instruction_revisions (
			id TEXT PRIMARY KEY,
			instruction_id TEXT NOT NULL REFERENCES instructions(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			action_revision_id TEXT REFERENCES action_revisions(id) ON DELETE RESTRICT,
			action TEXT NOT NULL,
			payload_json TEXT NOT NULL DEFAULT '{}',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(instruction_id,revision_number),
			UNIQUE(instruction_id,id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_revisions_history ON instruction_revisions(instruction_id,revision_number DESC)`,
		`CREATE TABLE IF NOT EXISTS questions (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS question_revisions (
			id TEXT PRIMARY KEY,
			question_id TEXT NOT NULL REFERENCES questions(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			definition_json TEXT NOT NULL DEFAULT '{}',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(question_id,revision_number),
			UNIQUE(question_id,id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_question_revisions_history ON question_revisions(question_id,revision_number DESC)`,
		`CREATE TABLE IF NOT EXISTS question_dispatches (
			id TEXT PRIMARY KEY,
			question_id TEXT NOT NULL,
			question_revision_id TEXT NOT NULL,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			refresh_action_revision_id TEXT NOT NULL REFERENCES action_revisions(id) ON DELETE RESTRICT,
			job_id TEXT NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE RESTRICT,
			fields_json TEXT NOT NULL,
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(question_id,question_revision_id)
				REFERENCES question_revisions(question_id,id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_question_dispatches_history
			ON question_dispatches(question_id,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS question_dispatch_answers (
			dispatch_id TEXT NOT NULL REFERENCES question_dispatches(id) ON DELETE RESTRICT,
			device_id TEXT NOT NULL,
			result_json TEXT NOT NULL,
			observed_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(dispatch_id,device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_question_dispatch_answers_device
			ON question_dispatch_answers(device_id,dispatch_id)`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_dispatches_immutable_update
			BEFORE UPDATE ON question_dispatches
			BEGIN SELECT RAISE(ABORT, 'question dispatches are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_dispatches_immutable_delete
			BEFORE DELETE ON question_dispatches
			BEGIN SELECT RAISE(ABORT, 'question dispatches are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_dispatch_answers_immutable_update
			BEFORE UPDATE ON question_dispatch_answers
			BEGIN SELECT RAISE(ABORT, 'question dispatch answers are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_question_dispatch_answers_immutable_delete
			BEFORE DELETE ON question_dispatch_answers
			BEGIN SELECT RAISE(ABORT, 'question dispatch answers are immutable'); END`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS task_revisions (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			failure_mode TEXT NOT NULL CHECK(failure_mode IN ('stop_on_error','continue_on_failure')),
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(task_id,revision_number),
			UNIQUE(task_id,id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_revisions_history ON task_revisions(task_id,revision_number DESC)`,
		`CREATE TABLE IF NOT EXISTS task_revision_steps (
			task_revision_id TEXT NOT NULL REFERENCES task_revisions(id) ON DELETE RESTRICT,
			step_number INTEGER NOT NULL CHECK(step_number>0),
			step_type TEXT NOT NULL CHECK(step_type IN ('question','action')),
			question_revision_id TEXT REFERENCES question_revisions(id) ON DELETE RESTRICT,
			action_revision_id TEXT REFERENCES action_revisions(id) ON DELETE RESTRICT,
			action_payload_json TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(action_payload_json)),
			PRIMARY KEY(task_revision_id,step_number),
			CHECK((step_type='question' AND question_revision_id IS NOT NULL AND action_revision_id IS NULL) OR
				(step_type='action' AND action_revision_id IS NOT NULL AND question_revision_id IS NULL))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_revision_steps_question ON task_revision_steps(question_revision_id)`,
		`CREATE INDEX IF NOT EXISTS idx_task_revision_steps_action ON task_revision_steps(action_revision_id)`,
		`CREATE TABLE IF NOT EXISTS policies (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS policy_revisions (
			id TEXT PRIMARY KEY,
			policy_id TEXT NOT NULL REFERENCES policies(id) ON DELETE RESTRICT,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			definition_json TEXT NOT NULL DEFAULT '{}',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(policy_id,revision_number),
			UNIQUE(policy_id,id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_revisions_history ON policy_revisions(policy_id,revision_number DESC)`,
		`CREATE TABLE IF NOT EXISTS policy_assignment_plans (
			id TEXT PRIMARY KEY,
			policy_id TEXT NOT NULL,
			policy_revision_id TEXT NOT NULL,
			policy_name TEXT NOT NULL,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			status TEXT NOT NULL DEFAULT 'planned' CHECK(status='planned'),
			created_by TEXT NOT NULL DEFAULT '',
			target_resolved_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(policy_id,policy_revision_id)
				REFERENCES policy_revisions(policy_id,id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignment_plans_history
			ON policy_assignment_plans(policy_id,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS policy_assignment_plan_targets (
			plan_id TEXT NOT NULL REFERENCES policy_assignment_plans(id) ON DELETE RESTRICT,
			device_id TEXT NOT NULL,
			PRIMARY KEY(plan_id,device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignment_plan_targets_device
			ON policy_assignment_plan_targets(device_id,plan_id)`,
		`CREATE TABLE IF NOT EXISTS policy_assignment_plan_groups (
			plan_id TEXT NOT NULL REFERENCES policy_assignment_plans(id) ON DELETE RESTRICT,
			group_id INTEGER NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY(plan_id,group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS policy_assignment_plan_target_sources (
			plan_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			source_type TEXT NOT NULL CHECK(source_type IN ('direct','group')),
			source_id TEXT NOT NULL,
			source_name TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(plan_id,device_id,source_type,source_id),
			FOREIGN KEY(plan_id,device_id)
				REFERENCES policy_assignment_plan_targets(plan_id,device_id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_policy_assignment_plan_sources_plan_device
			ON policy_assignment_plan_target_sources(plan_id,device_id)`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plans_immutable_update
			BEFORE UPDATE ON policy_assignment_plans
			BEGIN SELECT RAISE(ABORT, 'policy assignment plans are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plans_immutable_delete
			BEFORE DELETE ON policy_assignment_plans
			BEGIN SELECT RAISE(ABORT, 'policy assignment plans are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_targets_immutable_update
			BEFORE UPDATE ON policy_assignment_plan_targets
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan targets are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_targets_immutable_delete
			BEFORE DELETE ON policy_assignment_plan_targets
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan targets are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_groups_immutable_update
			BEFORE UPDATE ON policy_assignment_plan_groups
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan groups are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_groups_immutable_delete
			BEFORE DELETE ON policy_assignment_plan_groups
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan groups are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_sources_immutable_update
			BEFORE UPDATE ON policy_assignment_plan_target_sources
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan provenance is immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_policy_assignment_plan_sources_immutable_delete
			BEFORE DELETE ON policy_assignment_plan_target_sources
			BEGIN SELECT RAISE(ABORT, 'policy assignment plan provenance is immutable'); END`,
		`CREATE TABLE IF NOT EXISTS deployments (
			id TEXT PRIMARY KEY,
			object_type TEXT NOT NULL CHECK(object_type IN ('question','task','action')),
			object_id TEXT NOT NULL,
			object_name TEXT NOT NULL,
			object_revision_id TEXT NOT NULL,
			revision_number INTEGER NOT NULL CHECK(revision_number>0),
			status TEXT NOT NULL DEFAULT 'planned' CHECK(status='planned'),
			created_by TEXT NOT NULL DEFAULT '',
			target_resolved_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			question_id TEXT,
			question_revision_id TEXT,
			task_id TEXT,
			task_revision_id TEXT,
			action_id TEXT,
			action_revision_id TEXT,
			CHECK((object_type='question' AND question_id=object_id AND question_revision_id=object_revision_id AND task_id IS NULL AND task_revision_id IS NULL AND action_id IS NULL AND action_revision_id IS NULL) OR
				(object_type='task' AND task_id=object_id AND task_revision_id=object_revision_id AND question_id IS NULL AND question_revision_id IS NULL AND action_id IS NULL AND action_revision_id IS NULL) OR
				(object_type='action' AND action_id=object_id AND action_revision_id=object_revision_id AND question_id IS NULL AND question_revision_id IS NULL AND task_id IS NULL AND task_revision_id IS NULL)),
			FOREIGN KEY(question_id,question_revision_id) REFERENCES question_revisions(question_id,id) ON DELETE RESTRICT,
			FOREIGN KEY(task_id,task_revision_id) REFERENCES task_revisions(task_id,id) ON DELETE RESTRICT,
			FOREIGN KEY(action_id,action_revision_id) REFERENCES action_revisions(action_id,id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_deployments_object_history ON deployments(object_type,object_id,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS deployment_targets (
			deployment_id TEXT NOT NULL REFERENCES deployments(id) ON DELETE RESTRICT,
			device_id TEXT NOT NULL,
			PRIMARY KEY(deployment_id,device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_deployment_targets_device ON deployment_targets(device_id, deployment_id)`,
		`CREATE TABLE IF NOT EXISTS deployment_group_targets (
			deployment_id TEXT NOT NULL REFERENCES deployments(id) ON DELETE RESTRICT,
			group_id INTEGER NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY(deployment_id,group_id)
		)`,
		`CREATE TABLE IF NOT EXISTS deployment_target_sources (
			deployment_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			source_type TEXT NOT NULL CHECK(source_type IN ('direct','group')),
			source_id TEXT NOT NULL,
			source_name TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(deployment_id,device_id,source_type,source_id),
			FOREIGN KEY(deployment_id,device_id) REFERENCES deployment_targets(deployment_id,device_id) ON DELETE RESTRICT
		)`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_targets_immutable_update BEFORE UPDATE ON deployment_targets BEGIN SELECT RAISE(ABORT, 'deployment target snapshots are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_targets_immutable_delete BEFORE DELETE ON deployment_targets BEGIN SELECT RAISE(ABORT, 'deployment target snapshots are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_groups_immutable_update BEFORE UPDATE ON deployment_group_targets BEGIN SELECT RAISE(ABORT, 'deployment group snapshots are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_groups_immutable_delete BEFORE DELETE ON deployment_group_targets BEGIN SELECT RAISE(ABORT, 'deployment group snapshots are immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_sources_immutable_update BEFORE UPDATE ON deployment_target_sources BEGIN SELECT RAISE(ABORT, 'deployment target provenance is immutable'); END`,
		`CREATE TRIGGER IF NOT EXISTS trg_deployment_sources_immutable_delete BEFORE DELETE ON deployment_target_sources BEGIN SELECT RAISE(ABORT, 'deployment target provenance is immutable'); END`,
		`CREATE TABLE IF NOT EXISTS job_targets (
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			status TEXT NOT NULL DEFAULT 'queued',
			result TEXT,
			error TEXT,
			claim_id TEXT,
			attempt_count INTEGER NOT NULL DEFAULT 0,
			last_heartbeat_sequence INTEGER NOT NULL DEFAULT 0,
			last_progress_sequence INTEGER NOT NULL DEFAULT 0,
			accepted_at TEXT,
			acceptance_id TEXT,
			acceptance_recorded_at TEXT,
			delivery_expires_at TEXT,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(job_id, device_id)
		)`,
		`CREATE TABLE IF NOT EXISTS job_claim_requests (
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			request_id TEXT NOT NULL,
			job_id TEXT NOT NULL,
			claim_id TEXT NOT NULL,
			attempt INTEGER NOT NULL CHECK(attempt > 0),
			status TEXT NOT NULL DEFAULT 'issued' CHECK(status IN ('issued','expired')),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(device_id,request_id)
			-- Keep request IDs after a Job/target is deleted so a delayed retry
			-- is rejected rather than being mistaken for a new claim request.
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_claim_requests_job_device ON job_claim_requests(job_id,device_id,status)`,
		`CREATE TABLE IF NOT EXISTS instruction_dispatches (
			id TEXT PRIMARY KEY,
			instruction_id TEXT NOT NULL REFERENCES instructions(id) ON DELETE RESTRICT,
			revision_id TEXT NOT NULL,
			job_id TEXT NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE RESTRICT,
			created_by TEXT NOT NULL DEFAULT '',
			dispatched_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(instruction_id,revision_id)
				REFERENCES instruction_revisions(instruction_id,id) ON DELETE RESTRICT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_instruction_dispatches_history
			ON instruction_dispatches(instruction_id,dispatched_at DESC)`,
		`CREATE TABLE IF NOT EXISTS job_force_cancel_requests (
			id TEXT PRIMARY KEY,
			job_id TEXT NOT NULL UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
			requested_by TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL CHECK(status IN ('requested','completed','completed_with_errors')),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS job_force_cancel_targets (
			request_id TEXT NOT NULL REFERENCES job_force_cancel_requests(id) ON DELETE CASCADE,
			message_id TEXT NOT NULL UNIQUE,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			claim_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL CHECK(status IN ('requested','pending_reconnect','stopped','already_completed','failed')),
			detail TEXT NOT NULL DEFAULT '',
			result_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			reconciled_at TEXT,
			PRIMARY KEY(request_id, device_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_force_cancel_device_status
			ON job_force_cancel_targets(device_id,status,created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_job_force_cancel_job_status
			ON job_force_cancel_targets(job_id,status)`,
		`CREATE TABLE IF NOT EXISTS job_progress_events (
			message_id TEXT NOT NULL UNIQUE,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			claim_id TEXT NOT NULL,
			sequence INTEGER NOT NULL,
			stage TEXT NOT NULL,
			message TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(job_id, device_id, claim_id, sequence)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_progress_job_created
			ON job_progress_events(job_id, created_at DESC, device_id, sequence DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_job_progress_claim
			ON job_progress_events(job_id, device_id, claim_id, sequence)`,
		`CREATE TABLE IF NOT EXISTS nats_message_outbox (
			message_id TEXT PRIMARY KEY,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			message_type TEXT NOT NULL,
			subject TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','published','acknowledged','retired')),
			publish_attempts INTEGER NOT NULL DEFAULT 0,
			last_published_at TEXT,
			acknowledged_at TEXT,
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_outbox_dispatch ON nats_message_outbox(status, updated_at, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_outbox_device_status ON nats_message_outbox(device_id, status, created_at)`,
		`CREATE TABLE IF NOT EXISTS job_alerts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			claim_id TEXT NOT NULL,
			status TEXT NOT NULL CHECK(status IN ('open','acknowledged','resolved','recovered')),
			first_seen_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			acknowledged_at TEXT,
			acknowledged_by TEXT NOT NULL DEFAULT '',
			resolved_at TEXT,
			resolved_by TEXT NOT NULL DEFAULT '',
			resolution TEXT NOT NULL DEFAULT '',
			reason TEXT NOT NULL DEFAULT '',
			UNIQUE(job_id, device_id, claim_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_alerts_status_seen ON job_alerts(status, first_seen_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_job_targets_status_updated ON job_targets(status, updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_job_targets_job_updated_device ON job_targets(job_id, updated_at DESC, device_id)`,
		`CREATE TABLE IF NOT EXISTS job_group_targets (
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY(job_id, group_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_group_targets_group ON job_group_targets(group_id)`,
		`CREATE TABLE IF NOT EXISTS job_target_sources (
			job_id TEXT NOT NULL,
			device_id TEXT NOT NULL,
			source_type TEXT NOT NULL CHECK(source_type IN ('direct','group')),
			source_id TEXT NOT NULL,
			source_name TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(job_id,device_id,source_type,source_id),
			FOREIGN KEY(job_id,device_id) REFERENCES job_targets(job_id,device_id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_target_sources_job_device ON job_target_sources(job_id,device_id)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_status ON devices(status)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_hostname ON devices(hostname)`,
		`CREATE INDEX IF NOT EXISTS idx_inventory_category ON device_inventory(category)`,
		`CREATE INDEX IF NOT EXISTS idx_job_targets_device_status ON job_targets(device_id, status)`,
		`CREATE INDEX IF NOT EXISTS idx_job_targets_device_lease ON job_targets(device_id, status, updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_status_created ON jobs(status, created_at)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (1)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (2)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (3)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (4)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (5)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (6)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (7)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (8)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (9)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (10)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (11)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (12)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (13)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (14)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (15)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (16)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (17)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (18)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (19)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (20)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (21)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (22)`,
		`DROP TABLE IF EXISTS setup_instruction_signing_capabilities`,
		`DROP TABLE IF EXISTS instruction_signing_keys`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (23)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (24)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (25)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (26)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (27)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (28)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (29)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (30)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (31)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (32)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (33)`,
		`CREATE TABLE IF NOT EXISTS nats_authenticated_sessions (
			broker_server_id TEXT NOT NULL,
			connection_id TEXT NOT NULL CHECK(length(connection_id) BETWEEN 1 AND 20 AND connection_id NOT GLOB '*[^0-9]*'),
			client_name TEXT NOT NULL,
			identity_type TEXT NOT NULL CHECK(identity_type IN ('device','master','control')),
			identity_id TEXT NOT NULL,
			certificate_fingerprint_sha256 TEXT NOT NULL CHECK(length(certificate_fingerprint_sha256)=64 AND certificate_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			issuer_fingerprint_sha256 TEXT NOT NULL CHECK(length(issuer_fingerprint_sha256)=64 AND issuer_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			certificate_serial_hex TEXT NOT NULL CHECK(length(certificate_serial_hex) BETWEEN 1 AND 512 AND certificate_serial_hex NOT GLOB '*[^0-9a-f]*'),
			certificate_not_after_unix INTEGER NOT NULL,
			user_jwt_expires_unix INTEGER NOT NULL,
			authenticated_at_unix INTEGER NOT NULL,
			session_tag TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(broker_server_id, connection_id),
			CHECK(user_jwt_expires_unix < certificate_not_after_unix)
		) WITHOUT ROWID`,
		`CREATE INDEX IF NOT EXISTS idx_nats_authenticated_sessions_certificate
			ON nats_authenticated_sessions(issuer_fingerprint_sha256, certificate_serial_hex, user_jwt_expires_unix)`,
		`CREATE INDEX IF NOT EXISTS idx_nats_authenticated_sessions_expiry
			ON nats_authenticated_sessions(user_jwt_expires_unix)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES (34)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := migrateTaskExecution(ctx, tx); err != nil {
		return err
	}
	if err := migrateTaskActionPayload(ctx, tx); err != nil {
		return err
	}
	if err := migrateActionDeploymentExecution(ctx, tx); err != nil {
		return err
	}
	if err := migrateQuestionDeploymentExecution(ctx, tx); err != nil {
		return err
	}
	if err := migratePolicyAssignmentLifecycle(ctx, tx); err != nil {
		return err
	}
 	if err := seedActionCatalog(ctx, tx); err != nil {
		return err
	}
	if err := seedServerConfig(ctx, tx); err != nil {
		return err
	}
 	if err := ensureTableColumn(ctx, tx, "instruction_revisions", "action_revision_id", "TEXT REFERENCES action_revisions(id) ON DELETE RESTRICT"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE instruction_revisions
		SET action_revision_id=(
			SELECT ar.id FROM action_revisions ar
			WHERE ar.action_id=instruction_revisions.action
			ORDER BY ar.revision_number DESC LIMIT 1
		)
		WHERE action_revision_id IS NULL
		AND EXISTS (SELECT 1 FROM action_revisions ar WHERE ar.action_id=instruction_revisions.action)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_instruction_revisions_action_revision ON instruction_revisions(action_revision_id)"); err != nil {
		return err
	}
	if err := migrateInstructionExecutions(ctx, tx); err != nil {
		return err
	}
	for _, column := range []struct {
		name string
		definition string
	}{
		{name: "first_connected_at", definition: "TEXT"},
		{name: "last_connected_at", definition: "TEXT"},
		{name: "database_id", definition: "INTEGER"},
		{name: "fqdn", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "os_distribution", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "os_distribution_version", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "kernel_version", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "os_architecture", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "os_build", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "os_install_date", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "directory_type", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "directory_domain", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "organizational_unit", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "directory_site", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "manufacturer", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "model", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "serial_number", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "smbios_uuid", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "chassis_type", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "cpu_model", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "cpu_vendor", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "cpu_architecture", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "cpu_physical_cores", definition: "INTEGER"},
		{name: "cpu_logical_processors", definition: "INTEGER"},
		{name: "memory_total_bytes", definition: "INTEGER"},
		{name: "bios_version", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "bios_release_date", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "root_total_bytes", definition: "INTEGER"},
		{name: "root_free_bytes", definition: "INTEGER"},
		{name: "root_available_bytes", definition: "INTEGER"},
		{name: "last_boot", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "uptime_seconds", definition: "REAL"},
		{name: "timezone", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "agent_version", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "local_ip", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "mac_address", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "default_gateway", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "dns_servers_json", definition: "TEXT NOT NULL DEFAULT '[]'"},
		{name: "connection_type", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "duplicate_of", definition: "TEXT"},
		{name: "merged_into", definition: "TEXT"},
		{name: "last_inventory_at", definition: "TEXT"},
	} {
		if err := ensureDeviceColumn(ctx, tx, column.name, column.definition); err != nil {
			return err
		}
	}
	for _, column := range []struct {
		name string
		definition string
	}{
		{name: "dhcp_enabled", definition: "INTEGER NOT NULL DEFAULT 0"},
		{name: "dhcp_server", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "dhcp_lease_expires", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "dhcp_lease_expiry_estimated", definition: "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := ensureTableColumn(ctx, tx, "device_network_interfaces", column.name, column.definition); err != nil {
			return err
		}
	}
	for _, column := range []struct {
		name string
		definition string
	}{
		{name: "user_id", definition: "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := ensureTableColumn(ctx, tx, "admin_sessions", column.name, column.definition); err != nil {
			return err
		}
	}
	if err := ensureTableColumn(ctx, tx, "users", "is_primary", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	for _, column := range []struct {
		name       string
		definition string
	}{
		{name: "previous_csr_sha256", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "previous_certificate_chain_pem", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "previous_serial_number", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "previous_issued_at", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "previous_expires_at", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "rollback_deadline", definition: "TEXT"},
		{name: "finalized_at", definition: "TEXT"},
		{name: "rolled_back_at", definition: "TEXT"},
	} {
		if err := ensureTableColumn(ctx, tx, "device_certificate_rotations", column.name, column.definition); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_device_certificate_rotations_overlap
		ON device_certificate_rotations(device_id,status,rollback_deadline)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET is_primary=1
		WHERE id=(SELECT id FROM users WHERE role='admin' ORDER BY created_at ASC, rowid ASC LIMIT 1)
		AND NOT EXISTS (SELECT 1 FROM users WHERE is_primary=1)`); err != nil {
		return err
	}
	for _, column := range []struct {
		name string
		definition string
	}{
		{name: "claim_id", definition: "TEXT"},
		{name: "attempt_count", definition: "INTEGER NOT NULL DEFAULT 0"},
		{name: "last_heartbeat_sequence", definition: "INTEGER NOT NULL DEFAULT 0"},
		{name: "last_progress_sequence", definition: "INTEGER NOT NULL DEFAULT 0"},
		{name: "accepted_at", definition: "TEXT"},
		{name: "acceptance_id", definition: "TEXT"},
		{name: "acceptance_recorded_at", definition: "TEXT"},
		{name: "delivery_expires_at", definition: "TEXT"},
	} {
		if err := ensureTableColumn(ctx, tx, "job_targets", column.name, column.definition); err != nil {
			return err
		}
	}
	if err := dropDeliverySignerColumn(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_job_targets_delivery_expiry
		ON job_targets(device_id, status, delivery_expires_at) WHERE delivery_expires_at IS NOT NULL`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE devices SET database_id = rowid WHERE database_id IS NULL"); err != nil {
		return err
	}
	for _, statement := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_devices_database_id ON devices(database_id)`,
		`CREATE TRIGGER IF NOT EXISTS trg_devices_database_id_insert
			AFTER INSERT ON devices WHEN NEW.database_id IS NULL
			BEGIN UPDATE devices SET database_id = NEW.rowid WHERE rowid = NEW.rowid; END`,
		`CREATE INDEX IF NOT EXISTS idx_devices_serial_number ON devices(serial_number)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_smbios_uuid ON devices(smbios_uuid)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_smbios_uuid_normalized
			ON devices(lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ','')))`,
		`CREATE INDEX IF NOT EXISTS idx_devices_hardware_identity
			ON devices(lower(trim(serial_number)),lower(trim(manufacturer)),lower(trim(model)))`,
		`CREATE INDEX IF NOT EXISTS idx_devices_directory_domain_ou ON devices(directory_domain, organizational_unit)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_smbios_uuid_normalized ON devices(lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ','')))`,
		`CREATE INDEX IF NOT EXISTS idx_devices_hardware_identity ON devices(serial_number COLLATE NOCASE, manufacturer COLLATE NOCASE, model COLLATE NOCASE)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_os_family_distribution ON devices(os_family, os_distribution, os_distribution_version)`,
		`CREATE INDEX IF NOT EXISTS idx_devices_last_seen ON devices(last_seen)`,
		`CREATE INDEX IF NOT EXISTS idx_network_interfaces_mac ON device_network_interfaces(mac_address)`,
		`CREATE INDEX IF NOT EXISTS idx_machine_groups_type ON machine_groups(group_type)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := migrateNATSControlSessionIdentity(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations(version) VALUES (35)`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateNATSControlSessionIdentity expands the protected session registry's
// identity CHECK constraint without discarding existing Agent or Master rows.
func migrateNATSControlSessionIdentity(ctx context.Context, tx *sql.Tx) error {
	if ctx == nil || tx == nil {
		return errors.New("NATS session identity migration requires a transaction and context")
	}
	var createSQL string
	if err := tx.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type='table' AND name='nats_authenticated_sessions'`,
	).Scan(&createSQL); err != nil {
		return fmt.Errorf("read NATS session registry schema for control identity migration: %w", err)
	}
	normalized := strings.Join(strings.Fields(strings.ToLower(createSQL)), " ")
	if strings.Contains(normalized, "'control'") {
		return nil
	}
	if !strings.Contains(normalized, "check(identity_type in ('device','master'))") {
		return errors.New("NATS session registry has an unrecognized identity_type constraint; refusing an unsafe schema rebuild")
	}
	statements := []string{
		`DROP TABLE IF EXISTS nats_authenticated_sessions_new`,
		`CREATE TABLE nats_authenticated_sessions_new (
			broker_server_id TEXT NOT NULL,
			connection_id TEXT NOT NULL CHECK(length(connection_id) BETWEEN 1 AND 20 AND connection_id NOT GLOB '*[^0-9]*'),
			client_name TEXT NOT NULL,
			identity_type TEXT NOT NULL CHECK(identity_type IN ('device','master','control')),
			identity_id TEXT NOT NULL,
			certificate_fingerprint_sha256 TEXT NOT NULL CHECK(length(certificate_fingerprint_sha256)=64 AND certificate_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			issuer_fingerprint_sha256 TEXT NOT NULL CHECK(length(issuer_fingerprint_sha256)=64 AND issuer_fingerprint_sha256 NOT GLOB '*[^0-9a-f]*'),
			certificate_serial_hex TEXT NOT NULL CHECK(length(certificate_serial_hex) BETWEEN 1 AND 512 AND certificate_serial_hex NOT GLOB '*[^0-9a-f]*'),
			certificate_not_after_unix INTEGER NOT NULL,
			user_jwt_expires_unix INTEGER NOT NULL,
			authenticated_at_unix INTEGER NOT NULL,
			session_tag TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(broker_server_id, connection_id),
			CHECK(user_jwt_expires_unix < certificate_not_after_unix)
		) WITHOUT ROWID`,
		`INSERT INTO nats_authenticated_sessions_new (
			broker_server_id, connection_id, client_name, identity_type, identity_id,
			certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
			certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag, created_at
		)
		SELECT broker_server_id, connection_id, client_name, identity_type, identity_id,
			certificate_fingerprint_sha256, issuer_fingerprint_sha256, certificate_serial_hex,
			certificate_not_after_unix, user_jwt_expires_unix, authenticated_at_unix, session_tag, created_at
		FROM nats_authenticated_sessions`,
		`DROP TABLE nats_authenticated_sessions`,
		`ALTER TABLE nats_authenticated_sessions_new RENAME TO nats_authenticated_sessions`,
		`CREATE INDEX idx_nats_authenticated_sessions_certificate
			ON nats_authenticated_sessions(issuer_fingerprint_sha256, certificate_serial_hex, user_jwt_expires_unix)`,
		`CREATE INDEX idx_nats_authenticated_sessions_expiry
			ON nats_authenticated_sessions(user_jwt_expires_unix)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("upgrade NATS session registry for broker-control identities: %w", err)
		}
	}
	return nil
}

// ensureDeviceColumn ensures a device table column exists.
func ensureDeviceColumn(ctx context.Context, tx *sql.Tx, columnName, definition string) error {
	return ensureTableColumn(ctx, tx, "devices", columnName, definition)
}

// dropDeliverySignerColumn removes obsolete delivery signer columns from older databases.
func dropDeliverySignerColumn(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(job_targets)")
	if err != nil { return err }
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { rows.Close(); return err }
		if name == "delivery_signer_key_id" { found = true }
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if !found { return nil }
	_, err = tx.ExecContext(ctx, "ALTER TABLE job_targets DROP COLUMN delivery_signer_key_id")
	return err
}

// ensureTableColumn adds a missing column to an existing database table.
func ensureTableColumn(ctx context.Context, tx *sql.Tx, tableName, columnName, definition string) error {
	if tableName != "devices" && tableName != "device_network_interfaces" && tableName != "job_targets" && tableName != "admin_sessions" && tableName != "users" && tableName != "device_certificate_rotations" && tableName != "instruction_revisions" && tableName != "task_revision_steps" {
		return errors.New("unsupported migration table")
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+tableName+")")
	if err != nil { return err }
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil { rows.Close(); return err }
		if name == columnName { found = true }
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	if err := rows.Close(); err != nil { return err }
	if found { return nil }
	_, err = tx.ExecContext(ctx, "ALTER TABLE "+tableName+" ADD COLUMN "+columnName+" "+definition)
	return err
}

// connectionState derives device presence from its last-seen timestamp.
func (s *Server) connectionState(lastSeen sql.NullString) string {
	if !lastSeen.Valid || lastSeen.String == "" { return "never_connected" }
	observed, err := time.Parse(time.RFC3339Nano, lastSeen.String)
	if err != nil { return "unknown" }
	grace := s.onlineGraceDuration()
	if grace <= 0 { grace = 90 * time.Second }
	age := time.Since(observed)
	if age < -30*time.Second { return "unknown" }
	if age <= grace { return "online" }
	return "offline"
}

// health reports Server liveness and required dependency status.
// messagingReady reports whether both the operational Master connection and
// its isolated auth-callout responder are available for safe messaging.
func (s *Server) messagingReady() bool {
	if s == nil || s.natsConn == nil || s.natsAuthConn == nil {
		return false
	}
	return natsMessagingComponentsReady(
		s.natsConn.IsConnected(),
		s.natsAuthConn.IsConnected(),
		s.natsAuthSubscription != nil,
		s.natsBootstrapSubscription != nil,
		s.natsAuthIssuerKey != nil,
		s.natsAuthEncryptionKey != nil,
		s.natsAuthCalloutClosed,
	)
}

// initialSetupNATSReady permits first-administrator creation only after the
// operational Master and isolated NATS auth-responder mTLS connections are ready.
// Tests may supply a readiness seam; production always uses the live predicate.
func (s *Server) initialSetupNATSReady() bool {
	if s == nil {
		return false
	}
	if s.initialSetupNATSReadinessOverride != nil {
		return s.initialSetupNATSReadinessOverride()
	}
	return s.messagingReady()
}

// natsMessagingComponentsReady keeps the dual-connection readiness predicate
// pure so each missing trust-boundary component has a regression case.
func natsMessagingComponentsReady(masterConnected, responderConnected, callbackSubscribed,
	bootstrapSubscribed, issuerKeyLoaded, encryptionKeyLoaded, callbackClosed bool) bool {
	return masterConnected && responderConnected && callbackSubscribed && bootstrapSubscribed &&
		issuerKeyLoaded && encryptionKeyLoaded && !callbackClosed
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		write(w, http.StatusServiceUnavailable, response{"status": "degraded", "ready": false, "database": "unavailable", "messaging": "unknown"})
		return
	}
	messaging := "disabled"
	if s.natsConn != nil {
		if !s.messagingReady() {
			write(w, http.StatusServiceUnavailable, response{"status": "degraded", "ready": false, "service": "Euryphos", "runtime": "go", "database": "sqlite", "messaging": "disconnected"})
			return
		}
		messaging = "nats-mtls"
	}
	write(w, http.StatusOK, response{"status": "ok", "ready": messaging == "nats-mtls", "service": "Euryphos", "runtime": "go", "database": "sqlite", "messaging": messaging})
}

// ready reports readiness only when the required database and messaging services are healthy.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		write(w, http.StatusServiceUnavailable, response{
			"status": "not_ready", "ready": false, "service": "Euryphos",
			"database": "unavailable", "messaging": "unknown",
		})
		return
	}
	if s.natsConn == nil {
		write(w, http.StatusServiceUnavailable, response{
			"status": "not_ready", "ready": false, "service": "Euryphos",
			"database": "sqlite", "messaging": "disabled",
		})
		return
	}
	if !s.messagingReady() {
		write(w, http.StatusServiceUnavailable, response{
			"status": "not_ready", "ready": false, "service": "Euryphos",
			"database": "sqlite", "messaging": "disconnected",
		})
		return
	}
	write(w, http.StatusOK, response{
		"status": "ready", "ready": true, "service": "Euryphos",
		"database": "sqlite", "messaging": "nats-mtls",
	})
}

type auditExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// auditEvent records an auditable event in the current database transaction.
func auditEvent(ctx context.Context, exec auditExecutor, r *http.Request, actorType, actorID, eventType, outcome, targetType, targetID string, details any) error {
	payload := "{}"
	if details != nil {
		raw, err := json.Marshal(details)
		if err != nil {
			return err
		}
		if len(raw) > 16384 {
			return errors.New("audit details exceed 16 KiB")
		}
		payload = string(raw)
	}
	sourceIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		sourceIP = host
	}
	userAgent := r.UserAgent()
	if len(userAgent) > 512 {
		userAgent = userAgent[:512]
	}
	_, err := exec.ExecContext(ctx, `INSERT INTO audit_log(
		occurred_at, actor_type, actor_id, event_type, outcome, target_type, target_id,
		source_ip, user_agent, details_json
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339Nano), actorType, actorID, eventType,
		outcome, targetType, targetID, sourceIP, userAgent, payload)
	return err
}

// deviceAuth authenticates an Agent request using its device credential.
func (s *Server) deviceAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var storedHash, status, mergedInto string
		err := s.db.QueryRowContext(r.Context(), "SELECT COALESCE(token_hash, ''), status, COALESCE(merged_into, '') FROM devices WHERE id = ?", r.PathValue("id")).Scan(&storedHash, &status, &mergedInto)
		validStatus := status == "approved" || (status == "merged" && mergedInto != "")
		if err != nil || !validStatus || !constantHashMatch(storedHash, token(r)) {
			_ = auditEvent(r.Context(), s.db, r, "device", r.PathValue("id"), "auth.device.failure", "denied", "device", r.PathValue("id"), nil)
			write(w, http.StatusUnauthorized, response{"error": "unauthorized"})
			return
		}
		if mergedInto != "" {
			var canonicalStatus string
			if err := s.db.QueryRowContext(r.Context(), "SELECT status FROM devices WHERE id = ?", mergedInto).Scan(&canonicalStatus); err != nil || canonicalStatus != "approved" {
				write(w, http.StatusUnauthorized, response{"error": "device_merged_target_unavailable"})
				return
			}
			r.SetPathValue("id", mergedInto)
		}
		next(w, r)
	}
}

// approve approves an enrolled device and records the change.
func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil { write(w, http.StatusInternalServerError, response{"error":"database_error"}); return }
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), "UPDATE devices SET status = 'approved' WHERE id = ? AND status = 'pending'", r.PathValue("id"))
	if err != nil { write(w, http.StatusInternalServerError, response{"error":"database_error"}); return }
	count, _ := result.RowsAffected()
	if count == 0 { write(w,http.StatusNotFound,response{"error":"pending_device_not_found"});return }
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"device.approved","success","device",r.PathValue("id"),nil);err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"device_approval_commit_failed"});return }
	write(w,http.StatusOK, response{"status": "approved"})
}

// revoke revokes an enrolled device and records the change.
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), "UPDATE devices SET status = 'revoked', token_hash = NULL WHERE id = ? AND merged_into IS NULL", r.PathValue("id"))
	if err != nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	count, _ := result.RowsAffected()
	if count == 0 { write(w,http.StatusNotFound,response{"error":"device_not_found"});return }
	revokedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), "UPDATE device_certificate_identities SET revoked_at=COALESCE(revoked_at, ?) WHERE device_id=?", revokedAt, r.PathValue("id")); err != nil {
		write(w,http.StatusInternalServerError,response{"error":"device_certificate_revocation_update_failed"});return
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"device.revoked","success","device",r.PathValue("id"),nil);err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"device_revocation_commit_failed"});return }
	write(w, http.StatusOK, response{"status": "revoked"})
}

// heartbeat updates device presence from an authenticated heartbeat.
func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if !decode(w, r, &in) {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.db.ExecContext(r.Context(), `UPDATE devices
		SET last_seen = ?,
		    first_connected_at = COALESCE(first_connected_at, ?),
		    last_connected_at = ?,
		    hostname = COALESCE(NULLIF(?, ''), hostname),
		    os_family = COALESCE(NULLIF(?, ''), os_family),
		    os_version = COALESCE(NULLIF(?, ''), os_version)
		WHERE id = ?`,
		now, now, now, str(in["hostname"]), str(in["os_family"]), str(in["os_version"]), r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	write(w, http.StatusOK, response{"status": "ok", "server_time": time.Now().UTC()})
}

// inventory validates and stores an Agent inventory report.
func (s *Server) inventory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Category   string          `json:"category"`
		Payload    json.RawMessage `json:"payload"`
		ObservedAt time.Time       `json:"observed_at"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Category == "" || len(in.Category) > 80 || len(in.Payload) == 0 || !json.Valid(in.Payload) {
		write(w, http.StatusBadRequest, response{"error": "invalid_inventory"})
		return
	}
	if in.ObservedAt.IsZero() {
		in.ObservedAt = time.Now().UTC()
	}
	messageID, _ := r.Context().Value(natsInventoryMessageIDContextKey{}).(string)
	payloadSHA256 := ""
	if messageID != "" {
		if !natsMessageUUIDPattern.MatchString(messageID) {
			write(w, http.StatusBadRequest, response{"error": "invalid_inventory_message_id"})
			return
		}
		payloadSHA256 = natsInventoryPayloadSHA256(in.Payload)
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	observedAt := in.ObservedAt.UTC().Format(time.RFC3339Nano)
	if messageID != "" {
		var previousDevice, previousCategory, previousDigest, previousAt string
		receiptErr := tx.QueryRowContext(r.Context(), `SELECT device_id,category,payload_sha256,observed_at
			FROM nats_inventory_receipts WHERE message_id=?`, messageID).
			Scan(&previousDevice, &previousCategory, &previousDigest, &previousAt)
		if receiptErr == nil {
			if previousDevice == r.PathValue("id") && previousCategory == in.Category &&
				previousDigest == payloadSHA256 && previousAt == observedAt {
				if err := tx.Commit(); err != nil {
					write(w, http.StatusInternalServerError, response{"error": "inventory_commit_failed"})
					return
				}
				write(w, http.StatusOK, response{"status": "duplicate_ignored"})
				return
			}
			write(w, http.StatusConflict, response{"error": "inventory_message_id_reused"})
			return
		}
		if !errors.Is(receiptErr, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "inventory_receipt_lookup_failed"})
			return
		}
	}
	var previousPayload, previousObservedAt string
	previousErr := tx.QueryRowContext(r.Context(), "SELECT payload,observed_at FROM device_inventory WHERE device_id=? AND category=?",
		r.PathValue("id"), in.Category).Scan(&previousPayload, &previousObservedAt)
	unchangedPayload := previousErr == nil && previousPayload == string(in.Payload)
	if previousErr != nil && !errors.Is(previousErr, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error":"inventory_current_read_failed"})
		return
	}
	if previousErr == nil {
		previousTime, parseErr := time.Parse(time.RFC3339Nano, previousObservedAt)
		if parseErr != nil {
			write(w, http.StatusInternalServerError, response{"error":"stored_inventory_timestamp_invalid"})
			return
		}
		if in.ObservedAt.Before(previousTime) {
			write(w, http.StatusConflict, response{"error":"stale_inventory_snapshot","current_observed_at":previousObservedAt})
			return
		}
	}
	historyChanged := previousErr != nil ||
		!bytes.Equal(inventoryHistoryFingerprint(in.Category, []byte(previousPayload)),
			inventoryHistoryFingerprint(in.Category, in.Payload))
	if historyChanged {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO device_inventory_history(device_id, category, payload, observed_at)
			VALUES (?, ?, ?, ?)`, r.PathValue("id"), in.Category, string(in.Payload), observedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "inventory_history_write_failed"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM device_inventory_history
			WHERE device_id=? AND category=? AND id NOT IN (
				SELECT id FROM device_inventory_history
				WHERE device_id=? AND category=? ORDER BY id DESC LIMIT ?
			)`, r.PathValue("id"), in.Category, r.PathValue("id"), in.Category, inventoryHistoryRetentionPerCategory); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "inventory_history_retention_failed"})
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO device_inventory(device_id, category, payload, observed_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(device_id, category) DO UPDATE SET
			payload = excluded.payload,
			observed_at = excluded.observed_at,
			received_at = CURRENT_TIMESTAMP`,
		r.PathValue("id"), in.Category, string(in.Payload), observedAt); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_current_write_failed"})
		return
	}
	deviceID := r.PathValue("id")
	var normalizeErr error
	if unchangedPayload && (in.Category=="network" || in.Category=="software" || in.Category=="storage" || in.Category=="services") {
		if in.Category=="software" {
			_,normalizeErr=tx.ExecContext(r.Context(),"UPDATE installed_software SET last_seen_at=? WHERE device_id=?",observedAt,deviceID)
		} else if in.Category=="storage" {
			if _,normalizeErr=tx.ExecContext(r.Context(),"UPDATE device_storage_disks SET observed_at=? WHERE device_id=?",observedAt,deviceID); normalizeErr==nil {
				_,normalizeErr=tx.ExecContext(r.Context(),"UPDATE device_storage_volumes SET observed_at=? WHERE device_id=?",observedAt,deviceID)
			}
		} else if in.Category=="services" {
			_,normalizeErr=tx.ExecContext(r.Context(),"UPDATE device_services SET observed_at=? WHERE device_id=?",observedAt,deviceID)
		}
	} else {
		switch in.Category {
		case "system":
			normalizeErr = s.applySystemInventory(r.Context(), tx, deviceID, in.Payload, observedAt)
		case "network":
			normalizeErr = s.applyNetworkInventory(r.Context(), tx, deviceID, in.Payload, observedAt)
		case "software":
			normalizeErr = s.applySoftwareInventory(r.Context(), tx, deviceID, in.Payload, observedAt)
		case "storage":
			normalizeErr = s.applyStorageInventory(r.Context(), tx, deviceID, in.Payload, observedAt)
		case "services":
			normalizeErr = s.applyServicesInventory(r.Context(), tx, deviceID, in.Payload, observedAt)
		}
	}
	if normalizeErr != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_normalization_failed"})
		return
	}
	if in.Category == "system" && historyChanged {
		if err := s.refreshDynamicMemberships(r.Context(), tx, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "group_membership_refresh_failed"})
			return
		}
	}
	receivedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `UPDATE devices
		SET last_seen = ?,
		    first_connected_at = COALESCE(first_connected_at, ?),
		    last_connected_at = ?,
		    last_inventory_at = ?
		WHERE id = ?`, receivedAt, receivedAt, receivedAt, receivedAt, r.PathValue("id")); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "device_last_seen_update_failed"})
		return
	}
	if messageID != "" {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO nats_inventory_receipts
			(message_id,device_id,category,payload_sha256,observed_at)
			VALUES(?,?,?,?,?)`, messageID, r.PathValue("id"), in.Category, payloadSHA256, observedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "inventory_receipt_write_failed"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM nats_inventory_receipts
			WHERE device_id=? AND rowid NOT IN (
				SELECT rowid FROM nats_inventory_receipts
				WHERE device_id=? ORDER BY rowid DESC LIMIT ?
			)`, r.PathValue("id"), r.PathValue("id"), natsInventoryReceiptRetentionPerDevice); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "inventory_receipt_retention_failed"})
			return
		}
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_commit_failed"})
		return
	}
	write(w, http.StatusAccepted, response{"status": "accepted"})
}

// devices returns the fleet device list and summary fields.
func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	page := 1
	pageSize := 50
	if raw := r.URL.Query().Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1000000 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page"})
			return
		}
		page = value
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "max": 200})
			return
		}
		pageSize = value
	}

	// This explicit allowlist is shared by per-column filtering and sorting.
	// Values are bound as SQL parameters; only these column expressions enter SQL.
	deviceColumns := map[string]string{
		"database_id": "database_id", "id": "id", "hostname": "hostname", "fqdn": "fqdn",
		"os_family": "os_family", "os_version": "os_version", "os_architecture": "os_architecture",
		"os_build": "os_build", "os_distribution": "os_distribution", "os_install_date": "os_install_date",
		"directory_type": "directory_type", "directory_domain": "directory_domain",
		"organizational_unit": "organizational_unit", "directory_site": "directory_site",
		"manufacturer": "manufacturer", "model": "model", "serial_number": "serial_number",
		"smbios_uuid": "smbios_uuid", "chassis_type": "chassis_type", "cpu_model": "cpu_model",
		"cpu_vendor": "cpu_vendor", "cpu_architecture": "cpu_architecture",
		"cpu_physical_cores": "cpu_physical_cores", "cpu_logical_processors": "cpu_logical_processors",
		"memory_total_bytes": "memory_total_bytes", "bios_version": "bios_version",
		"bios_release_date": "bios_release_date", "root_total_bytes": "root_total_bytes",
		"root_free_bytes": "root_free_bytes", "root_available_bytes": "root_available_bytes",
		"last_boot": "last_boot", "uptime_seconds": "uptime_seconds", "timezone": "timezone",
		"agent_version": "agent_version", "local_ip": "local_ip", "mac_address": "mac_address",
		"default_gateway": "default_gateway", "dns_servers_json": "dns_servers_json",
		"connection_type": "connection_type", "duplicate_of": "duplicate_of", "status": "status",
		"last_seen": "last_seen", "first_connected_at": "first_connected_at",
		"last_connected_at": "last_connected_at", "last_inventory_at": "last_inventory_at",
		"created_at": "created_at",
	}

	sortField := strings.TrimSpace(r.URL.Query().Get("sort"))
	if sortField == "" {
		sortField = "hostname"
	}
	sortColumn, ok := deviceColumns[sortField]
	sortExpression := sortColumn
	if sortField == "connection_state" {
		sortExpression = ""
		ok = true
	}
	if !ok {
		write(w, http.StatusBadRequest, response{"error": "invalid_sort_field"})
		return
	}
	sortDirection := strings.ToUpper(r.URL.Query().Get("direction"))
	if sortDirection == "" {
		sortDirection = "ASC"
	}
	if sortDirection != "ASC" && sortDirection != "DESC" {
		write(w, http.StatusBadRequest, response{"error": "invalid_sort_direction"})
		return
	}
	if sortField == "connection_state" {
		grace := int64(s.onlineGraceDuration().Seconds())
		if grace <= 0 { grace = 90 }
		sortExpression = fmt.Sprintf("CASE WHEN last_seen IS NULL OR last_seen='' THEN 0 WHEN julianday(last_seen)>=julianday('now','-%d seconds') AND julianday(last_seen)<=julianday('now','+30 seconds') THEN 1 ELSE 2 END", grace)
	}

	where := []string{"merged_into IS NULL"}
	args := []any{}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(search) > 200 {
		write(w, http.StatusBadRequest, response{"error": "search_too_long", "max": 200})
		return
	}
	if search != "" {
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(search)
		pattern := "%" + escaped + "%"
		where = append(where, "(hostname LIKE ? ESCAPE '\\' OR fqdn LIKE ? ESCAPE '\\' OR local_ip LIKE ? ESCAPE '\\' OR serial_number LIKE ? ESCAPE '\\' OR manufacturer LIKE ? ESCAPE '\\' OR model LIKE ? ESCAPE '\\' OR agent_version LIKE ? ESCAPE '\\' OR os_family LIKE ? ESCAPE '\\' OR os_version LIKE ? ESCAPE '\\' OR os_distribution LIKE ? ESCAPE '\\' OR directory_domain LIKE ? ESCAPE '\\' OR organizational_unit LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
	}

	for field, column := range deviceColumns {
		value := strings.TrimSpace(r.URL.Query().Get("filter_" + field))
		if value == "" { continue }
		maxLength := 512
		if field == "id" || field == "smbios_uuid" || field == "duplicate_of" { maxLength = 64 }
		if len(value) > maxLength {
			write(w, http.StatusBadRequest, response{"error": "invalid_" + field + "_filter"})
			return
		}
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(value)
		where = append(where, "COALESCE(CAST("+column+" AS TEXT),'') LIKE ? ESCAPE '\\'")
		args = append(args, "%"+escaped+"%")
	}
	connectionFilter := strings.TrimSpace(r.URL.Query().Get("filter_connection_state"))
	if connectionFilter == "" {
		connectionFilter = strings.TrimSpace(r.URL.Query().Get("connection_state"))
	}
	grace := s.onlineGraceDuration()
	if grace <= 0 { grace = 90 * time.Second }
	switch connectionFilter {
	case "online":
		where = append(where, "last_seen IS NOT NULL AND julianday(last_seen)>=julianday(?) AND julianday(last_seen)<=julianday(?)")
		args = append(args, time.Now().UTC().Add(-grace).Format(time.RFC3339Nano), time.Now().UTC().Add(30*time.Second).Format(time.RFC3339Nano))
	case "offline":
		where = append(where, "last_seen IS NOT NULL AND julianday(last_seen)<julianday(?)")
		args = append(args, time.Now().UTC().Add(-grace).Format(time.RFC3339Nano))
	case "never_connected":
		where = append(where, "(last_seen IS NULL OR last_seen='')")
	case "":
	default:
		write(w, http.StatusBadRequest, response{"error": "invalid_connection_state_filter"})
		return
	}

	whereSQL := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT count(*) FROM devices WHERE "+whereSQL, args...).Scan(&total); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	columnNames := []string{
		"database_id", "id", "hostname", "fqdn", "os_family", "os_version", "os_architecture", "os_build",
		"os_distribution", "os_install_date", "directory_type", "directory_domain", "organizational_unit",
		"directory_site", "manufacturer", "model", "serial_number", "smbios_uuid", "chassis_type",
		"cpu_model", "cpu_vendor", "cpu_architecture", "cpu_physical_cores", "cpu_logical_processors",
		"memory_total_bytes", "bios_version", "bios_release_date", "root_total_bytes", "root_free_bytes",
		"root_available_bytes", "last_boot", "uptime_seconds", "timezone", "agent_version", "local_ip",
		"mac_address", "default_gateway", "dns_servers_json", "connection_type", "duplicate_of", "status",
		"last_seen", "first_connected_at", "last_connected_at", "last_inventory_at", "created_at",
	}
	query := "SELECT " + strings.Join(columnNames, ",") + " FROM devices WHERE " + whereSQL +
		" ORDER BY " + sortExpression + " " + sortDirection + ", database_id ASC LIMIT ? OFFSET ?"
	queryArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		raw := make([]any, len(columnNames))
		scan := make([]any, len(columnNames))
		for i := range raw { scan[i] = &raw[i] }
		if err := rows.Scan(scan...); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "database_error"})
			return
		}
		item := make(map[string]any, len(columnNames)+1)
		for i, name := range columnNames {
			value := raw[i]
			if bytes, ok := value.([]byte); ok { value = string(bytes) }
			item[name] = value
		}
		lastSeen := sql.NullString{}
		if value, ok := item["last_seen"]; ok && value != nil {
			lastSeen = sql.NullString{String: fmt.Sprint(value), Valid: true}
		}
		item["connection_state"] = s.connectionState(lastSeen)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	write(w, http.StatusOK, response{
		"items": items, "count": len(items), "total": total, "page": page, "page_size": pageSize,
		"has_more": (page-1)*pageSize+len(items) < total,
	})
}

// deviceDetail returns the inventory and connection details for one device.
func (s *Server) deviceDetail(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT * FROM devices WHERE id = ?", r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	columns, err := rows.Columns()
	if err != nil { rows.Close(); write(w,http.StatusInternalServerError,response{"error":"database_error"}); return }
	if !rows.Next() {
		rows.Close()
		write(w, http.StatusNotFound, response{"error": "device_not_found"})
		return
	}
	raw := make([]any,len(columns))
	scan := make([]any,len(columns))
	for i := range raw { scan[i]=&raw[i] }
	if err := rows.Scan(scan...); err != nil {
		rows.Close()
		write(w,http.StatusInternalServerError,response{"error":"database_error"})
		return
	}
	if err := rows.Close(); err != nil { write(w,http.StatusInternalServerError,response{"error":"database_error"}); return }
	device := map[string]any{}
	lastSeen := sql.NullString{}
	for i,name := range columns {
		if name=="token_hash" { continue }
		value := raw[i]
		switch typed := value.(type) {
		case []byte:
			value = string(typed)
		}
		if name=="last_seen" {
			if value!=nil { lastSeen=sql.NullString{String:fmt.Sprint(value),Valid:true} }
		}
		device[name]=value
	}
	device["connection_state"]=s.connectionState(lastSeen)
	inventoryRows, err := s.db.QueryContext(r.Context(), `SELECT category,payload,observed_at,received_at
		FROM device_inventory WHERE device_id=? ORDER BY category`,r.PathValue("id"))
	if err != nil { write(w,http.StatusInternalServerError,response{"error":"inventory_read_failed"}); return }
	defer inventoryRows.Close()
	inventory := []map[string]any{}
	for inventoryRows.Next() {
		var category,observedAt,receivedAt string
		var payload []byte
		if err:=inventoryRows.Scan(&category,&payload,&observedAt,&receivedAt);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"inventory_read_failed"});return
		}
		inventory=append(inventory,map[string]any{
			"category":category,"payload":json.RawMessage(payload),
			"observed_at":observedAt,"received_at":receivedAt,
		})
	}
	if err:=inventoryRows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"inventory_read_failed"});return }
	interfaceRows, err := s.db.QueryContext(r.Context(), `SELECT interface_key,name,mac_address,connection_type,state,addresses_json,
		dhcp_enabled,dhcp_server,dhcp_lease_expires,dhcp_lease_expiry_estimated,mtu,observed_at
		FROM device_network_interfaces WHERE device_id=? ORDER BY name COLLATE NOCASE`, r.PathValue("id"))
	if err != nil {
		write(w,http.StatusInternalServerError,response{"error":"network_interfaces_read_failed"})
		return
	}
	defer interfaceRows.Close()
	networkInterfaces := []map[string]any{}
	for interfaceRows.Next() {
		var key,name,mac,connectionType,state,addresses,dhcpServer,leaseExpires,observedAt string
		var dhcpEnabled, dhcpExpiryEstimated int
		var mtu sql.NullInt64
		if err := interfaceRows.Scan(&key,&name,&mac,&connectionType,&state,&addresses,&dhcpEnabled,&dhcpServer,&leaseExpires,&dhcpExpiryEstimated,&mtu,&observedAt); err != nil {
			write(w,http.StatusInternalServerError,response{"error":"network_interfaces_read_failed"})
			return
		}
		var mtuValue any
		if mtu.Valid { mtuValue = mtu.Int64 }
		networkInterfaces = append(networkInterfaces,map[string]any{
			"interface_key":key,"name":name,"mac_address":mac,"connection_type":connectionType,
			"state":state,"addresses":json.RawMessage(addresses),"dhcp_enabled":dhcpEnabled!=0,
			"dhcp_server":dhcpServer,"dhcp_lease_expires":leaseExpires,
			"dhcp_lease_expiry_estimated":dhcpExpiryEstimated!=0,"mtu":mtuValue,
			"observed_at":observedAt,
		})
	}
	if err := interfaceRows.Err(); err != nil {
		write(w,http.StatusInternalServerError,response{"error":"network_interfaces_read_failed"})
		return
	}
	diskRows, err := s.db.QueryContext(r.Context(), `SELECT disk_key,name,model,manufacturer,serial_number,interface_type,
		capacity_bytes,logical_block_size,is_removable,is_rotational,status,observed_at
		FROM device_storage_disks WHERE device_id=? ORDER BY name COLLATE NOCASE,disk_key`, r.PathValue("id"))
	if err != nil {
		write(w,http.StatusInternalServerError,response{"error":"storage_disks_read_failed"})
		return
	}
	defer diskRows.Close()
	disks := []map[string]any{}
	for diskRows.Next() {
		var key,name,model,manufacturer,serial,interfaceType,status,observedAt string
		var capacity,blockSize,removable,rotational sql.NullInt64
		if err := diskRows.Scan(&key,&name,&model,&manufacturer,&serial,&interfaceType,&capacity,&blockSize,&removable,&rotational,&status,&observedAt); err != nil {
			write(w,http.StatusInternalServerError,response{"error":"storage_disks_read_failed"})
			return
		}
		disks=append(disks,map[string]any{
			"key":key,"name":name,"model":model,"manufacturer":manufacturer,"serial_number":serial,
			"interface_type":interfaceType,"capacity_bytes":nullableInt(capacity),"logical_block_size":nullableInt(blockSize),
			"is_removable":nullableBool(removable),"is_rotational":nullableBool(rotational),
			"status":status,"observed_at":observedAt,
		})
	}
	if err:=diskRows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"storage_disks_read_failed"});return }

	volumeRows, err := s.db.QueryContext(r.Context(), `SELECT volume_key,name,parent_key,device,filesystem,mount_point,volume_label,
		capacity_bytes,free_bytes,available_bytes,used_bytes,block_size,is_read_only,status,observed_at
		FROM device_storage_volumes WHERE device_id=? ORDER BY mount_point COLLATE NOCASE,volume_key`, r.PathValue("id"))
	if err != nil {
		write(w,http.StatusInternalServerError,response{"error":"storage_volumes_read_failed"})
		return
	}
	defer volumeRows.Close()
	volumes := []map[string]any{}
	for volumeRows.Next() {
		var key,name,parentKey,device,filesystem,mountPoint,label,status,observedAt string
		var capacity,free,available,used,blockSize,readOnly sql.NullInt64
		if err:=volumeRows.Scan(&key,&name,&parentKey,&device,&filesystem,&mountPoint,&label,
			&capacity,&free,&available,&used,&blockSize,&readOnly,&status,&observedAt);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"storage_volumes_read_failed"})
			return
		}
		volumes=append(volumes,map[string]any{
			"key":key,"name":name,"parent_key":parentKey,"device":device,"filesystem":filesystem,
			"mount_point":mountPoint,"volume_label":label,"capacity_bytes":nullableInt(capacity),
			"free_bytes":nullableInt(free),"available_bytes":nullableInt(available),"used_bytes":nullableInt(used),
			"block_size":nullableInt(blockSize),"is_read_only":nullableBool(readOnly),"status":status,"observed_at":observedAt,
		})
	}
	if err:=volumeRows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"storage_volumes_read_failed"});return }
	serviceRows,err:=s.db.QueryContext(r.Context(),`SELECT service_key,name,display_name,manager,load_state,active_state,sub_state,
		start_type,account_name,executable_path,process_id,description,status,observed_at
		FROM device_services WHERE device_id=? ORDER BY name COLLATE NOCASE,service_key`,r.PathValue("id"))
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"service_inventory_read_failed"});return }
	defer serviceRows.Close()
	services:=[]map[string]any{}
	for serviceRows.Next(){
		var key,name,displayName,manager,loadState,activeState,subState,startType,account,path,description,status,observedAt string
		var processID sql.NullInt64
		if err:=serviceRows.Scan(&key,&name,&displayName,&manager,&loadState,&activeState,&subState,&startType,
			&account,&path,&processID,&description,&status,&observedAt);err!=nil{
			write(w,http.StatusInternalServerError,response{"error":"service_inventory_read_failed"});return
		}
		services=append(services,map[string]any{
			"key":key,"name":name,"display_name":displayName,"manager":manager,
			"load_state":loadState,"active_state":activeState,"sub_state":subState,"start_type":startType,
			"account_name":account,"executable_path":path,"process_id":nullableInt(processID),
			"description":description,"status":status,"observed_at":observedAt,
		})
	}
	if err:=serviceRows.Err();err!=nil{write(w,http.StatusInternalServerError,response{"error":"service_inventory_read_failed"});return}
	write(w, http.StatusOK, response{"device":device,"inventory":inventory,"network_interfaces":networkInterfaces,
		"storage_disks":disks,"storage_volumes":volumes,"services":services})
}

// inventoryHistory returns historical inventory records for one device.
func (s *Server) inventoryHistory(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 500 {
			write(w, http.StatusBadRequest, response{"error": "invalid_limit", "max": 500})
			return
		}
		limit = parsed
	}
	beforeID := int64(0)
	if raw := r.URL.Query().Get("before_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 {
			write(w, http.StatusBadRequest, response{"error": "invalid_before_id"})
			return
		}
		beforeID = parsed
	}
	query := `SELECT id, category, payload, observed_at, received_at
		FROM device_inventory_history WHERE device_id = ?`
	args := []any{r.PathValue("id")}
	if category := strings.TrimSpace(r.URL.Query().Get("category")); category != "" {
		if len(category) > 80 {
			write(w, http.StatusBadRequest, response{"error": "invalid_category"})
			return
		}
		query += ` AND category = ?`
		args = append(args, category)
	}
	if beforeID > 0 {
		query += ` AND id < ?`
		args = append(args, beforeID)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_history_read_failed"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var snapshotID int64
		var category, observedAt, receivedAt string
		var payload []byte
		if err := rows.Scan(&snapshotID, &category, &payload, &observedAt, &receivedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "inventory_history_read_failed"})
			return
		}
		items = append(items, map[string]any{
			"id": snapshotID, "category": category, "payload": json.RawMessage(payload),
			"observed_at": observedAt, "received_at": receivedAt,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_history_read_failed"})
		return
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	var nextBeforeID int64
	if hasMore && len(items) > 0 {
		nextBeforeID = items[len(items)-1]["id"].(int64)
	}
	write(w, http.StatusOK, response{
		"items": items, "count": len(items), "has_more": hasMore, "next_before_id": nextBeforeID,
	})
}

// auditList returns filtered audit events with cursor pagination.
func (s *Server) auditList(w http.ResponseWriter, r *http.Request) {
	queryValues := r.URL.Query()
	page := 1
	pageSize := 50
	paginated := queryValues.Has("page") || queryValues.Has("page_size")
	cursorMode := queryValues.Has("before_id")
	if cursorMode && paginated {
		write(w, http.StatusBadRequest, response{"error": "cursor_pagination_cannot_be_combined_with_page"})
		return
	}
	if paginated {
		if raw := queryValues.Get("page"); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 1 || value > 1000000 {
				write(w, http.StatusBadRequest, response{"error": "invalid_page"})
				return
			}
			page = value
		}
		if raw := queryValues.Get("page_size"); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || (value != 50 && value != 100 && value != 250) {
				write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "allowed": []int{50, 100, 250}})
				return
			}
			pageSize = value
		}
	} else if raw := queryValues.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			write(w, http.StatusBadRequest, response{"error": "invalid_limit", "max": 500})
			return
		}
		pageSize = value
	}

	var beforeID int64
	if cursorMode {
		value, err := strconv.ParseInt(queryValues.Get("before_id"), 10, 64)
		if err != nil || value < 1 {
			write(w, http.StatusBadRequest, response{"error": "invalid_before_id"})
			return
		}
		beforeID = value
	}

	where := []string{"1=1"}
	args := []any{}
	scope := strings.ToLower(strings.TrimSpace(queryValues.Get("scope")))
	switch scope {
	case "":
	case "maintenance":
		where = append(where, "(event_type LIKE 'auth.%' OR event_type LIKE 'user.%' OR event_type LIKE 'server.%' OR event_type LIKE 'database.%' OR event_type LIKE 'deployment.%' OR event_type LIKE 'maintenance.%')")
	case "fleet":
		where = append(where, "(event_type LIKE 'device.%' OR event_type LIKE 'job.%' OR event_type LIKE 'group.%' OR event_type LIKE 'inventory.%')")
	default:
		write(w, http.StatusBadRequest, response{"error": "invalid_audit_scope"})
		return
	}
	for _, filter := range []struct{ key, column string; max int }{
		{"event_type", "event_type", 100}, {"actor_type", "actor_type", 40},
		{"actor_id", "actor_id", 200}, {"target_type", "target_type", 40},
		{"target_id", "target_id", 200}, {"outcome", "outcome", 40},
	} {
		value := strings.TrimSpace(queryValues.Get(filter.key))
		if len(value) > filter.max {
			write(w, http.StatusBadRequest, response{"error": "invalid_" + filter.key + "_filter"})
			return
		}
		if value != "" {
			where = append(where, filter.column+"=?")
			args = append(args, value)
		}
	}
	for _, bound := range []struct{ key, operator string }{{"from", ">="}, {"to", "<"}} {
		raw := strings.TrimSpace(queryValues.Get(bound.key))
		if raw == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			write(w, http.StatusBadRequest, response{"error": "invalid_" + bound.key + "_timestamp"})
			return
		}
		where = append(where, "occurred_at"+bound.operator+"?")
		args = append(args, parsed.UTC().Format(time.RFC3339Nano))
	}
	if cursorMode {
		where = append(where, "id<?")
		args = append(args, beforeID)
	}
	whereSQL := strings.Join(where, " AND ")
	var total int
	if paginated {
		if err := s.db.QueryRowContext(r.Context(), "SELECT count(*) FROM audit_log WHERE "+whereSQL, args...).Scan(&total); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_read_failed"})
			return
		}
	}

	query := `SELECT id,occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id,
		source_ip,user_agent,details_json FROM audit_log WHERE ` + whereSQL + " ORDER BY id DESC LIMIT ?"
	queryArgs := append(append([]any{}, args...), pageSize)
	if paginated {
		query += " OFFSET ?"
		queryArgs = append(queryArgs, (page-1)*pageSize)
	} else if cursorMode {
		queryArgs[len(queryArgs)-1] = pageSize + 1
	}
	rows, err := s.db.QueryContext(r.Context(), query, queryArgs...)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_read_failed"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var occurredAt, actorType, actorID, eventType, outcome, targetType, targetID, sourceIP, userAgent, details string
		if err := rows.Scan(&id, &occurredAt, &actorType, &actorID, &eventType, &outcome, &targetType, &targetID, &sourceIP, &userAgent, &details); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_read_failed"})
			return
		}
		items = append(items, map[string]any{"id": id, "occurred_at": occurredAt, "actor_type": actorType,
			"actor_id": actorID, "event_type": eventType, "outcome": outcome, "target_type": targetType,
			"target_id": targetID, "source_ip": sourceIP, "user_agent": userAgent, "details": json.RawMessage(details)})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_read_failed"})
		return
	}
	result := response{"items": items, "count": len(items)}
	if paginated {
		result["total"] = total
		result["page"] = page
		result["page_size"] = pageSize
		result["has_more"] = (page-1)*pageSize+len(items) < total
	} else if cursorMode {
		hasMore := len(items) > pageSize
		if hasMore {
			items = items[:pageSize]
			result["items"] = items
			result["count"] = len(items)
			result["has_more"] = true
			result["next_before_id"] = items[len(items)-1]["id"]
		} else {
			result["has_more"] = false
			result["next_before_id"] = nil
		}
	}
	write(w, http.StatusOK, result)
}

// deviceDuplicates finds device records with matching hardware identity.
func (s *Server) deviceDuplicates(w http.ResponseWriter, r *http.Request) {
	currentID := r.PathValue("id")
	rows, err := s.db.QueryContext(r.Context(), `SELECT c.id,c.matched_on,c.confidence,c.status,
		c.device_id,c.candidate_device_id,
		source.database_id,source.hostname,source.serial_number,source.smbios_uuid,source.status,
		candidate.database_id,candidate.hostname,candidate.serial_number,candidate.smbios_uuid,candidate.status
		FROM device_duplicate_candidates c
		JOIN devices source ON source.id=c.device_id
		JOIN devices candidate ON candidate.id=c.candidate_device_id
		WHERE c.device_id=? OR c.candidate_device_id=?
		ORDER BY c.id DESC`, currentID, currentID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "duplicate_read_failed"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var candidateID, sourceID, matchedOn, confidence, pairStatus string
		var sourceHostname, sourceSerial, sourceUUID, sourceStatus string
		var targetHostname, targetSerial, targetUUID, targetStatus string
		var id, sourceDatabaseID, targetDatabaseID int64
		if err := rows.Scan(&id,&matchedOn,&confidence,&pairStatus,&sourceID,&candidateID,
			&sourceDatabaseID,&sourceHostname,&sourceSerial,&sourceUUID,&sourceStatus,
			&targetDatabaseID,&targetHostname,&targetSerial,&targetUUID,&targetStatus); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "duplicate_read_failed"})
			return
		}
		otherID, otherDatabaseID := sourceID, sourceDatabaseID
		otherHostname, otherSerial, otherUUID := sourceHostname, sourceSerial, sourceUUID
		mergeSource, mergeCanonical, canonicalStatus := sourceID, currentID, targetStatus
		if currentID == sourceID {
			otherID, otherDatabaseID = candidateID, targetDatabaseID
			otherHostname, otherSerial, otherUUID = targetHostname, targetSerial, targetUUID
			mergeSource, mergeCanonical, canonicalStatus = currentID, candidateID, targetStatus
		}
		mergeAllowed := canonicalStatus == "approved" && sourceStatus != "merged" && targetStatus != "merged"
		items = append(items, map[string]any{
			"id":id,"device_id":otherID,"database_id":otherDatabaseID,
			"hostname":otherHostname,"serial_number":otherSerial,"smbios_uuid":otherUUID,
			"matched_on":matchedOn,"confidence":confidence,"status":pairStatus,
			"source_device_id":sourceID,"candidate_device_id":candidateID,
			"merge_source_id":mergeSource,"merge_canonical_id":mergeCanonical,"merge_allowed":mergeAllowed,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "duplicate_read_failed"})
		return
	}
	write(w, http.StatusOK, response{"items": items, "count": len(items)})
}

// mergeTypedDeviceFields fills missing device fields from a duplicate record.
func mergeTypedDeviceFields(ctx context.Context, tx *sql.Tx, sourceID, canonicalID string) error {
	textColumns := []string{
		"hostname","fqdn","os_family","os_version","os_distribution","os_distribution_version",
		"os_architecture","os_build","os_install_date","kernel_version",
		"directory_type","directory_domain","organizational_unit","directory_site",
		"manufacturer","model","serial_number","smbios_uuid","chassis_type",
		"cpu_model","cpu_vendor","cpu_architecture","bios_version","bios_release_date",
		"last_boot","timezone","agent_version","local_ip","mac_address","default_gateway",
		"dns_servers_json","connection_type",
	}
	numericColumns := []string{
		"cpu_physical_cores","cpu_logical_processors","memory_total_bytes",
		"root_total_bytes","root_free_bytes","root_available_bytes","uptime_seconds",
	}
	sets := make([]string,0,len(textColumns)+len(numericColumns)+4)
	args := make([]any,0,len(textColumns)+len(numericColumns)+4)
	for _,column:=range textColumns {
		sets=append(sets,column+"=COALESCE(NULLIF("+column+",''),(SELECT "+column+" FROM devices WHERE id=?))")
		args=append(args,sourceID)
	}
	for _,column:=range numericColumns {
		sets=append(sets,column+"=COALESCE("+column+",(SELECT "+column+" FROM devices WHERE id=?))")
		args=append(args,sourceID)
	}
	sets=append(sets,
		"first_connected_at=COALESCE(first_connected_at,(SELECT first_connected_at FROM devices WHERE id=?))",
		"last_seen=MAX(COALESCE(last_seen,''),(SELECT COALESCE(last_seen,'') FROM devices WHERE id=?))",
		"last_connected_at=MAX(COALESCE(last_connected_at,''),(SELECT COALESCE(last_connected_at,'') FROM devices WHERE id=?))",
		"last_inventory_at=MAX(COALESCE(last_inventory_at,''),(SELECT COALESCE(last_inventory_at,'') FROM devices WHERE id=?))",
	)
	args=append(args,sourceID,sourceID,sourceID,sourceID,canonicalID)
	_,err:=tx.ExecContext(ctx,"UPDATE devices SET "+strings.Join(sets,",")+" WHERE id=?",args...)
	return err
}

// mergeDevice merges a duplicate device into its canonical record.
func (s *Server) mergeDevice(w http.ResponseWriter, r *http.Request) {
	sourceID:=r.PathValue("id")
	var in struct { CanonicalDeviceID string `json:"canonical_device_id"` }
	if !decode(w,r,&in) { return }
	in.CanonicalDeviceID=strings.TrimSpace(in.CanonicalDeviceID)
	if in.CanonicalDeviceID=="" || in.CanonicalDeviceID==sourceID {
		write(w,http.StatusBadRequest,response{"error":"invalid_canonical_device_id"});return
	}
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	var sourceStatus,sourceMerged,canonicalStatus,canonicalMerged string
	if err:=tx.QueryRowContext(r.Context(),"SELECT status,COALESCE(merged_into,'') FROM devices WHERE id=?",sourceID).Scan(&sourceStatus,&sourceMerged);err!=nil {
		write(w,http.StatusNotFound,response{"error":"source_device_not_found"});return
	}
	if err:=tx.QueryRowContext(r.Context(),"SELECT status,COALESCE(merged_into,'') FROM devices WHERE id=?",in.CanonicalDeviceID).Scan(&canonicalStatus,&canonicalMerged);err!=nil {
		write(w,http.StatusNotFound,response{"error":"canonical_device_not_found"});return
	}
	if sourceMerged!="" || canonicalMerged!="" || sourceStatus=="merged" || canonicalStatus!="approved" {
		write(w,http.StatusConflict,response{"error":"invalid_merge_state"});return
	}
	var outstandingJobs, outstandingTaskTargets int
	if err := tx.QueryRowContext(r.Context(), `SELECT count(*) FROM job_targets
		WHERE device_id=? AND status IN ('queued','received','running','indeterminate')`, sourceID).Scan(&outstandingJobs); err != nil {
		write(w,http.StatusInternalServerError,response{"error":"device_merge_execution_state_read_failed"});return
	}
	if err := tx.QueryRowContext(r.Context(), `SELECT count(*) FROM task_run_targets
		WHERE device_id=? AND status IN ('queued','running','indeterminate')`, sourceID).Scan(&outstandingTaskTargets); err != nil {
		write(w,http.StatusInternalServerError,response{"error":"device_merge_execution_state_read_failed"});return
	}
	if outstandingJobs > 0 || outstandingTaskTargets > 0 {
		write(w,http.StatusConflict,response{
			"error":"device_merge_active_execution_conflict",
			"outstanding_job_targets":outstandingJobs,
			"outstanding_task_targets":outstandingTaskTargets,
			"detail":"Resolve queued, active or indeterminate work before merging this device. Device merge does not retarget live execution or outbox messages.",
		})
		return
	}
	mergeStatements:=[]string{
		`INSERT INTO device_inventory(device_id,category,payload,observed_at,received_at)
			SELECT ?,category,payload,observed_at,received_at FROM device_inventory WHERE device_id=?
			ON CONFLICT(device_id,category) DO UPDATE SET payload=excluded.payload,observed_at=excluded.observed_at,received_at=excluded.received_at
			WHERE julianday(excluded.observed_at)>julianday(device_inventory.observed_at)`,
		`INSERT INTO device_inventory_history(device_id,category,payload,observed_at,received_at)
			SELECT ?,category,payload,observed_at,received_at FROM device_inventory_history WHERE device_id=?`,
		`INSERT OR IGNORE INTO device_network_interfaces(device_id,interface_key,name,mac_address,connection_type,state,addresses_json,mtu,observed_at)
			SELECT ?,interface_key,name,mac_address,connection_type,state,addresses_json,mtu,observed_at FROM device_network_interfaces WHERE device_id=?`,
		`INSERT OR IGNORE INTO installed_software(device_id,name,name_normalized,version,publisher,package_manager,first_seen_at,last_seen_at)
			SELECT ?,name,name_normalized,version,publisher,package_manager,first_seen_at,last_seen_at FROM installed_software WHERE device_id=?`,
		`INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by)
			SELECT group_id,?,added_by FROM device_group_memberships WHERE device_id=?`,
		`INSERT OR IGNORE INTO job_targets(job_id,device_id,status,result,error,updated_at)
			SELECT job_id,?,status,result,error,updated_at FROM job_targets WHERE device_id=?`,
		`INSERT OR IGNORE INTO job_target_sources(job_id,device_id,source_type,source_id,source_name)
			SELECT job_id,?,source_type,source_id,source_name FROM job_target_sources WHERE device_id=?`,
		"__MERGE_TYPED_DEVICE_FIELDS__",
		"DELETE FROM device_inventory WHERE device_id=?",
		"DELETE FROM device_inventory_history WHERE device_id=?",
		"DELETE FROM device_network_interfaces WHERE device_id=?",
		"DELETE FROM installed_software WHERE device_id=?",
		"DELETE FROM device_group_memberships WHERE device_id=?",
		"DELETE FROM job_targets WHERE device_id=?",
		"UPDATE devices SET status='merged',merged_into=?,duplicate_of=? WHERE id=?",
		"UPDATE device_duplicate_candidates SET status='merged' WHERE device_id=? AND candidate_device_id=?",
	}
	for index,statement:=range mergeStatements {
		if statement=="__MERGE_TYPED_DEVICE_FIELDS__" {
			if err:=mergeTypedDeviceFields(r.Context(),tx,sourceID,in.CanonicalDeviceID);err!=nil {
				write(w,http.StatusInternalServerError,response{"error":"device_merge_fields_failed"});return
			}
			continue
		}
		var args []any
		switch index {
		case 0,1,2,3: args=[]any{in.CanonicalDeviceID,sourceID}
		case 4,5,6: args=[]any{in.CanonicalDeviceID,sourceID}
		case 7: args=[]any{sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,in.CanonicalDeviceID}
		case 8,9,10,11,12,13: args=[]any{sourceID}
		case 14: args=[]any{in.CanonicalDeviceID,in.CanonicalDeviceID,sourceID}
		case 15: args=[]any{sourceID,in.CanonicalDeviceID}
		}
		if _,err:=tx.ExecContext(r.Context(),statement,args...);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"device_merge_failed","step":index});return
		}
	}
	if _,err:=tx.ExecContext(r.Context(),`INSERT OR IGNORE INTO device_storage_disks(
		device_id,disk_key,name,model,manufacturer,serial_number,interface_type,capacity_bytes,
		logical_block_size,is_removable,is_rotational,status,observed_at)
		SELECT ?,disk_key,name,model,manufacturer,serial_number,interface_type,capacity_bytes,
		logical_block_size,is_removable,is_rotational,status,observed_at
		FROM device_storage_disks WHERE device_id=?`,in.CanonicalDeviceID,sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_storage_disks_failed"});return
	}
	if _,err:=tx.ExecContext(r.Context(),`INSERT OR IGNORE INTO device_storage_volumes(
		device_id,volume_key,name,parent_key,device,filesystem,mount_point,volume_label,
		capacity_bytes,free_bytes,available_bytes,used_bytes,block_size,is_read_only,status,observed_at)
		SELECT ?,volume_key,name,parent_key,device,filesystem,mount_point,volume_label,
		capacity_bytes,free_bytes,available_bytes,used_bytes,block_size,is_read_only,status,observed_at
		FROM device_storage_volumes WHERE device_id=?`,in.CanonicalDeviceID,sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_storage_volumes_failed"});return
	}
	if _,err:=tx.ExecContext(r.Context(),"DELETE FROM device_storage_disks WHERE device_id=?",sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_storage_disks_delete_failed"});return
	}
	if _,err:=tx.ExecContext(r.Context(),"DELETE FROM device_storage_volumes WHERE device_id=?",sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_storage_volumes_delete_failed"});return
	}
	if _,err:=tx.ExecContext(r.Context(),`INSERT OR IGNORE INTO device_services(
		device_id,service_key,name,display_name,manager,load_state,active_state,sub_state,start_type,
		account_name,executable_path,process_id,description,status,observed_at)
		SELECT ?,service_key,name,display_name,manager,load_state,active_state,sub_state,start_type,
		account_name,executable_path,process_id,description,status,observed_at
		FROM device_services WHERE device_id=?`,in.CanonicalDeviceID,sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_services_failed"});return
	}
	if _,err:=tx.ExecContext(r.Context(),"DELETE FROM device_services WHERE device_id=?",sourceID);err!=nil{
		write(w,http.StatusInternalServerError,response{"error":"device_merge_services_delete_failed"});return
	}
	if err:=s.refreshDynamicMemberships(r.Context(),tx,in.CanonicalDeviceID);err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"device_merge_group_refresh_failed"});return
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"device.merged","success","device",sourceID,map[string]any{"canonical_device_id":in.CanonicalDeviceID});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"device_merge_commit_failed"});return }
	write(w,http.StatusOK,response{"status":"merged","device_id":sourceID,"canonical_device_id":in.CanonicalDeviceID})
}

// validServiceControlPayload validates a typed service-control job payload.
func validServiceControlPayload(payload []byte) bool {
	var request struct {
		ServiceName string `json:"service_name"`
		Operation string `json:"operation"`
	}
	if err:=json.Unmarshal(payload,&request);err!=nil{return false}
	name:=strings.TrimSpace(request.ServiceName)
	if len(name)<1 || len(name)>256{return false}
	if strings.EqualFold(name, "systemctl") { return false }
	first:=name[0]
	if !(first>='a'&&first<='z'||first>='A'&&first<='Z'||first>='0'&&first<='9'){return false}
	for _,char:=range name{
		if !(char>='a'&&char<='z'||char>='A'&&char<='Z'||char>='0'&&char<='9'||strings.ContainsRune("._@:-",char)){
			return false
		}
	}
	switch strings.ToLower(strings.TrimSpace(request.Operation)){
	case "start","stop","restart","enable","disable":
		return true
	default:
		return false
	}
}

// createJob creates a job and its per-device execution targets.
func (s *Server) createJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action    string          `json:"action"`
		DeviceIDs []string        `json:"device_ids"`
		GroupIDs  []int64         `json:"group_ids"`
		Payload   json.RawMessage `json:"payload"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !supportedInstructionAction(in.Action) || len(in.DeviceIDs) > 10000 || len(in.GroupIDs) > 500 ||
		(len(in.DeviceIDs) == 0 && len(in.GroupIDs) == 0) {
		write(w, http.StatusBadRequest, response{"error": "invalid_action_or_targets"})
		return
	}
	payload := in.Payload
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	if !json.Valid(payload) {
		write(w, http.StatusBadRequest, response{"error": "invalid_payload"})
		return
	}
	if in.Action=="service.control" && !validServiceControlPayload(payload) {
		write(w,http.StatusBadRequest,response{"error":"invalid_service_control_payload",
			"allowed_operations":[]string{"start","stop","restart","enable","disable"}})
		return
	}
	id := uuid()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	resolution, err := resolveDeviceTargets(r.Context(), tx, in.DeviceIDs, in.GroupIDs)
	if err != nil {
		if selectionErr, ok := err.(*deviceTargetSelectionError); ok {
			switch selectionErr.code {
			case "invalid_group_ids":
				write(w, http.StatusBadRequest, response{"error": "invalid_group_ids"})
			case "group_not_found":
				write(w, http.StatusBadRequest, response{"error": "group_not_found", "group_id": selectionErr.groupID})
			default:
				write(w, http.StatusBadRequest, response{"error": "invalid_action_or_targets"})
			}
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "job_target_resolution_failed"})
		return
	}
	count := len(resolution.DeviceIDs)
	if count == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
		return
	}
	actionRevisionID, err := latestActionRevisionID(r.Context(), tx, in.Action)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_lookup_failed"})
		return
	}
	var actionRevisionNumber int64
	if err := tx.QueryRowContext(r.Context(), "SELECT revision_number FROM action_revisions WHERE id=?", actionRevisionID).Scan(&actionRevisionNumber); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "action_revision_lookup_failed"})
		return
	}
	if err := validateActionDispatchTargets(r.Context(), tx, actionRevisionID, in.Action, resolution.DeviceIDs); err != nil {
		if eligibilityErr, ok := err.(*actionDispatchEligibilityError); ok {
			write(w, http.StatusConflict, response{
				"error": eligibilityErr.Code,
				"action": eligibilityErr.Action,
				"unsupported_targets": eligibilityErr.Targets,
			})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "action_dispatch_validation_failed"})
		return
	}
	if _, err := materializeInstructionJob(r.Context(), tx, instructionJobMaterialization{
		JobID: id, ActionID: in.Action, Payload: string(payload), Resolution: &resolution,
		Execution: instructionExecutionRecord{
			SourceType: "action", SourceID: in.Action, SourceRevisionID: actionRevisionID,
			SourceRevisionNumber: actionRevisionNumber, ActionRevisionID: actionRevisionID,
			CreatedBy: sessionUserID(r, s.db),
		},
	}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_materialization_failed"})
		return
	}
	if _, err := enqueueNATSWorkAvailableMessages(r.Context(), tx, id, time.Now().UTC()); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_outbox_create_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "job.created", "success", "job", id,
		map[string]any{"action": in.Action, "target_count": count, "device_target_count": len(in.DeviceIDs), "group_ids": in.GroupIDs}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err = tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_commit_failed"})
		return
	}
	write(w, http.StatusAccepted, response{"job_id": id, "status": "queued", "target_count": count, "group_count": len(resolution.Groups)})
}


type forceCancelHTTPError struct { status int }
// Error returns the service-control validation error message.
func (e *forceCancelHTTPError) Error() string { return "Force cancel target conflict" }

// refreshJobForceCancelRequestStatus recalculates the Force Cancel request status from device outcomes.
func refreshJobForceCancelRequestStatus(ctx context.Context, tx *sql.Tx, requestID string) (string, error) {
	var total, active, failed int
	err := tx.QueryRowContext(ctx,
		"SELECT count(*),sum(CASE WHEN status IN ('requested','pending_reconnect') THEN 1 ELSE 0 END),sum(CASE WHEN status='failed' THEN 1 ELSE 0 END) FROM job_force_cancel_targets WHERE request_id=?",
		requestID).Scan(&total,&active,&failed)
	if err != nil { return "", fmt.Errorf("count Force cancel targets: %w",err) }
	if total==0 { return "",errors.New("Force cancel request has no target devices") }
	status:="completed"
	if active>0 { status="requested" } else if failed>0 { status="completed_with_errors" }
	_,err=tx.ExecContext(ctx,"UPDATE job_force_cancel_requests SET status=?,updated_at=CURRENT_TIMESTAMP WHERE id=?",status,requestID)
	if err!=nil{return "",fmt.Errorf("update Force cancel request status: %w",err)}
	return status,nil
}

// forceCancelJob records a Force Cancel request for a job.
func (s *Server) forceCancelJob(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Reason) > maxNATSJobForceCancelReason ||
		strings.TrimSpace(in.Reason) != in.Reason ||
		strings.ContainsAny(in.Reason, "\r\n") {
		write(w, http.StatusBadRequest, response{"error": "invalid_force_cancel_reason"})
		return
	}
	jobID := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "force_cancel_begin_failed"})
		return
	}
	defer tx.Rollback()

	requestedBy := sessionUserID(r, s.db)
	summary, err := s.createJobForceCancelRequestInTx(r.Context(), tx, r, jobID, requestedBy, in.Reason, time.Now().UTC())
	if err != nil {
		var httpErr *forceCancelHTTPError
		if errors.As(err, &httpErr) {
			if httpErr.status == http.StatusConflict {
				write(w, httpErr.status, response{"error": "instruction_not_active"})
			} else {
				write(w, httpErr.status, response{"error": "job_not_found"})
			}
		} else {
			write(w, http.StatusInternalServerError, response{"error": "force_cancel_request_failed"})
		}
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "force_cancel_commit_failed"})
		return
	}
	status := http.StatusAccepted
	if summary.Idempotent {
		status = http.StatusOK
	}
	write(w, status, response{
		"request_id": summary.RequestID, "job_id": jobID, "status": summary.Status,
		"target_count": summary.TargetCount, "idempotent": summary.Idempotent,
		"message": "Offline devices may continue until reconnect; stopped requires Agent confirmation.",
	})
}

// deviceForceCancellations returns pending Force Cancel requests for an authenticated device.
// jobForceCancelResult receives a device's Force Cancel outcome.
func (s *Server) jobForceCancelResult(w http.ResponseWriter,r *http.Request){
	var result natsJobForceCancelResultMessage
	if !decode(w,r,&result){return}
	if err:=validateNATSJobForceCancelResult(result);err!=nil{write(w,http.StatusBadRequest,response{"error":"invalid_force_cancel_result"});return}
	if result.DeviceID!=r.PathValue("id")||result.JobID!=r.PathValue("job"){write(w,http.StatusBadRequest,response{"error":"force_cancel_result_path_identity_mismatch"});return}
	status,err:=s.recordJobForceCancelResult(r.Context(),r,result)
	if err!=nil{
		var httpErr *forceCancelHTTPError
		if errors.As(err,&httpErr){write(w,httpErr.status,response{"error":"force_cancel_result_rejected"});return}
		write(w,http.StatusInternalServerError,response{"error":"force_cancel_result_record_failed"});return
	}
	write(w,http.StatusOK,response{"status":status,"request_id":result.RequestID,"message_id":result.MessageID})
}

// recordJobForceCancelResult stores a Force Cancel outcome and updates its job state.
func (s *Server) recordJobForceCancelResult(ctx context.Context,request *http.Request,result natsJobForceCancelResultMessage)(string,error){
	tx,err:=s.db.BeginTx(ctx,nil);if err!=nil{return "",err};defer tx.Rollback()
	var expectedMessage,expectedClaim,targetStatus,currentStatus,currentClaim string
	err=tx.QueryRowContext(ctx,"SELECT t.message_id,t.claim_id,t.status,jt.status,COALESCE(jt.claim_id,'') FROM job_force_cancel_targets t JOIN job_targets jt ON jt.job_id=t.job_id AND jt.device_id=t.device_id WHERE t.request_id=? AND t.job_id=? AND t.device_id=?",result.RequestID,result.JobID,result.DeviceID).Scan(&expectedMessage,&expectedClaim,&targetStatus,&currentStatus,&currentClaim)
	if errors.Is(err,sql.ErrNoRows){return "",&forceCancelHTTPError{status:http.StatusNotFound}};if err!=nil{return "",err}
	if expectedMessage!=result.MessageID||expectedClaim!=result.ClaimID||currentClaim!=result.ClaimID{return "",&forceCancelHTTPError{status:http.StatusConflict}}
	if targetStatus=="stopped"||targetStatus=="already_completed"||targetStatus=="failed"{
		// The stable message ID and claim have already been checked above.
		// Any replay of this same control message receives an acknowledgement,
		// even if a delayed Agent retry recomputes a different local outcome.
		if err:=tx.Commit();err!=nil{return "",err}
		return "already_recorded",nil
	}
	if result.Outcome=="already_completed" && currentStatus=="cancelled" {
		var priorError string
		_ = tx.QueryRowContext(ctx,"SELECT COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",result.JobID,result.DeviceID).Scan(&priorError)
		if priorError=="force_cancelled" {
			result.Outcome="stopped"
			result.Detail="The Agent had already recorded the Force cancel terminal result before its outcome acknowledgement was lost."
		}
	}
	if result.Outcome=="already_completed" && currentStatus=="indeterminate" {
		// Indeterminate means the Server has no confirmed terminal result. An
		// Agent without its matching journal cannot turn that uncertainty into
		// success merely by reporting that no local work remains.
		result.Outcome="failed"
		result.Detail="The execution outcome remains indeterminate; the Agent could not verify a completed result or confirm process termination."
	}
	if result.Outcome=="stopped"{
		if currentStatus=="succeeded"||currentStatus=="failed"{
			result.Outcome="already_completed"
			result.Detail="The instruction completed before it could be stopped; the original result was preserved."
		}else if currentStatus=="cancelled"{
			var priorError string
			_ = tx.QueryRowContext(ctx,"SELECT COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",result.JobID,result.DeviceID).Scan(&priorError)
			if priorError!="force_cancelled"{result.Outcome="already_completed";result.Detail="A different cancellation outcome was already recorded."}
		}else{
			resultJSON:=[]byte(`{"message":"Agent confirmed the instruction stopped after Force cancel."}`)
			update,err:=tx.ExecContext(ctx,"UPDATE job_targets SET status='cancelled',error='force_cancelled',result=?,updated_at=CURRENT_TIMESTAMP WHERE job_id=? AND device_id=? AND COALESCE(claim_id,'')=? AND status IN ('queued','received','running','indeterminate')",string(resultJSON),result.JobID,result.DeviceID,result.ClaimID)
			if err!=nil{return "",err};changed,_:=update.RowsAffected();if changed==0{return "",&forceCancelHTTPError{status:http.StatusConflict}}
			_,err=tx.ExecContext(ctx,"UPDATE jobs SET status=CASE WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('queued','received','running')) THEN CASE WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status='running') THEN 'running' ELSE 'queued' END WHEN EXISTS(SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('failed','cancelled','indeterminate','expired')) THEN 'completed_with_errors' ELSE 'completed' END WHERE id=?",result.JobID,result.JobID,result.JobID,result.JobID)
			if err!=nil{return "",err}
		}
	}
	if result.Outcome=="stopped" {
		if err:=s.advanceTaskRunForJob(ctx,tx,request,result.JobID,result.DeviceID,"cancelled","force_cancelled");err!=nil{return "",err}
	}
	resultJSON,err:=json.Marshal(result);if err!=nil{return "",err}
	_,err=tx.ExecContext(ctx,"UPDATE job_force_cancel_targets SET status=?,detail=?,result_json=?,updated_at=CURRENT_TIMESTAMP,reconciled_at=CURRENT_TIMESTAMP WHERE request_id=? AND device_id=? AND message_id=?",result.Outcome,result.Detail,string(resultJSON),result.RequestID,result.DeviceID,result.MessageID)
	if err!=nil{return "",err}
	outbox,err:=tx.ExecContext(ctx,"UPDATE nats_message_outbox SET status='acknowledged',acknowledged_at=CURRENT_TIMESTAMP,updated_at=CURRENT_TIMESTAMP,last_error='' WHERE message_id=? AND message_type=? AND job_id=? AND device_id=? AND status IN ('pending','published')",result.MessageID,natsJobForceCancelType,result.JobID,result.DeviceID)
	if err!=nil{return "",err}
	if changed,_:=outbox.RowsAffected();changed==0{
		var outboxStatus string
		if err:=tx.QueryRowContext(ctx,"SELECT status FROM nats_message_outbox WHERE message_id=? AND message_type=?",result.MessageID,natsJobForceCancelType).Scan(&outboxStatus);err!=nil{return "",err}
		if outboxStatus!="acknowledged"{return "",errors.New("Force cancel result has no pending control outbox")}
	}
	if err:=auditEvent(ctx,tx,request,"device",result.DeviceID,"job.force_cancel.outcome",result.Outcome,"job",result.JobID,map[string]any{"request_id":result.RequestID,"claim_id":result.ClaimID,"detail":result.Detail});err!=nil{return "",err}
	requestStatus,err:=refreshJobForceCancelRequestStatus(ctx,tx,result.RequestID);if err!=nil{return "",err}
	if err:=tx.Commit();err!=nil{return "",err}
	return requestStatus,nil
}

// nextJob claims the next available job for an authenticated device.
func (s *Server) nextJob(w http.ResponseWriter, r *http.Request) {
	const receiveLeaseMinutes = 10
	deviceID := r.PathValue("id")
	deliveryTTL, err := s.jobDeliveryTTL(r.Context())
	if err != nil {
		write(w, http.StatusServiceUnavailable, response{"error": "job_delivery_ttl_unavailable"})
		return
	}
	now := s.serverNowUTC()
	var deliveryExpiryText any
	if deliveryTTL > 0 {
		expiresAt := now.Add(deliveryTTL)
		deliveryExpiryText = expiresAt.Format(time.RFC3339Nano)
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_failed"})
		return
	}
	defer tx.Rollback()

	expiredJobs, err := expireUnacceptedDeliveryClaims(r.Context(), tx, r, deviceID, now)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_recovery_failed"})
		return
	}
	if err := refreshJobAggregatesForExpiredClaims(r.Context(), tx, expiredJobs); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_delivery_expiry_aggregation_failed"})
		return
	}
	for _, jobID := range expiredJobs {
		if err := s.advanceTaskRunForJob(r.Context(), tx, r, jobID, deviceID, "expired", "delivery_expired"); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "task_run_expiry_transition_failed"})
			return
		}
	}
	// Only unaccepted and not-yet-expired receives may return to the queue.
	// A deadline that elapsed before durable acceptance is terminal; it must
	// not be silently reissued with a new claim after the receive lease.
	recovered, err := tx.ExecContext(r.Context(), `UPDATE job_targets
		SET status = 'queued', claim_id = NULL, delivery_expires_at = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE device_id = ? AND status = 'received' AND accepted_at IS NULL
			AND updated_at < datetime('now', ?)
			AND job_id IN (SELECT id FROM jobs WHERE status IN ('queued', 'running'))`,
		deviceID, fmt.Sprintf("-%d minutes", receiveLeaseMinutes))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_lease_recovery_failed"})
		return
	}
	if count, countErr := recovered.RowsAffected(); countErr == nil && count > 0 {
		if err := auditEvent(r.Context(), tx, r, "system", "job-lease-recovery", "job.target.requeued", "success",
			"device", deviceID, map[string]any{"requeued_targets": count, "lease_minutes": receiveLeaseMinutes}); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
			return
		}
	}

	requestID, _ := r.Context().Value(natsJobClaimRequestIDContextKey{}).(string)
	if requestID != "" {
		if !natsMessageUUIDPattern.MatchString(requestID) {
			write(w, http.StatusBadRequest, response{"error": "invalid_claim_request_id"})
			return
		}
		var previousJobID, previousClaimID, previousStatus string
		var previousAttempt int
		lookupErr := tx.QueryRowContext(r.Context(), `SELECT job_id,claim_id,attempt,status
			FROM job_claim_requests WHERE device_id=? AND request_id=?`, deviceID, requestID).
			Scan(&previousJobID, &previousClaimID, &previousAttempt, &previousStatus)
		if lookupErr == nil {
			var action, payloadText, targetStatus, currentClaim, acceptedAt string
			var targetAttempt int
			targetErr := tx.QueryRowContext(r.Context(), `SELECT j.action,j.payload,t.status,
				COALESCE(t.claim_id,''),COALESCE(t.accepted_at,''),t.attempt_count
				FROM job_targets t JOIN jobs j ON j.id=t.job_id
				WHERE t.job_id=? AND t.device_id=? AND t.claim_id=?`, previousJobID, deviceID, previousClaimID).
				Scan(&action, &payloadText, &targetStatus, &currentClaim, &acceptedAt, &targetAttempt)
			live := targetErr == nil && previousStatus == "issued" &&
				targetStatus == "received" && currentClaim == previousClaimID &&
				acceptedAt == "" && targetAttempt == previousAttempt
			if live {
				var expiresText sql.NullString
				var updatedAt sql.NullString
				if err := tx.QueryRowContext(r.Context(), `SELECT delivery_expires_at,updated_at
					FROM job_targets WHERE job_id=? AND device_id=?`, previousJobID, deviceID).
					Scan(&expiresText, &updatedAt); err != nil {
					write(w, http.StatusInternalServerError, response{"error": "job_claim_retry_lookup_failed"})
					return
				}
				receiveLeaseLive := false
				if updatedAt.Valid {
					var fresh int
					if err := tx.QueryRowContext(r.Context(), `SELECT CASE WHEN ? >= datetime('now','-10 minutes') THEN 1 ELSE 0 END`,
						updatedAt.String).Scan(&fresh); err == nil {
						receiveLeaseLive = fresh == 1
					}
				}
				deliveryLive := true
				if expiresText.Valid && expiresText.String != "" {
					expiresAt, parseErr := parseStoredDeliveryExpiry(expiresText.String)
					deliveryLive = parseErr == nil && now.Before(expiresAt)
				}
				live = receiveLeaseLive && deliveryLive
			}
			if live {
				if _, err := tx.ExecContext(r.Context(), `UPDATE job_targets SET updated_at=CURRENT_TIMESTAMP
					WHERE job_id=? AND device_id=? AND claim_id=? AND status='received' AND accepted_at IS NULL`,
					previousJobID, deviceID, previousClaimID); err != nil {
					write(w, http.StatusInternalServerError, response{"error": "job_claim_retry_refresh_failed"})
					return
				}
				jobResponse := response{
					"id": previousJobID, "action": action, "payload": json.RawMessage(payloadText),
					"claim_id": previousClaimID, "attempt": previousAttempt,
				}
				if err := tx.Commit(); err != nil {
					write(w, http.StatusInternalServerError, response{"error": "job_claim_commit_failed"})
					return
				}
				write(w, http.StatusOK, response{"job": jobResponse})
				return
			}
			if _, err := tx.ExecContext(r.Context(), `UPDATE job_claim_requests SET status='expired',updated_at=CURRENT_TIMESTAMP
				WHERE device_id=? AND request_id=? AND status='issued'`, deviceID, requestID); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_claim_request_expire_failed"})
				return
			}
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error": "job_claim_commit_failed"})
				return
			}
			write(w, http.StatusConflict, response{"error": "claim_request_expired"})
			return
		}
		if !errors.Is(lookupErr, sql.ErrNoRows) {
			write(w, http.StatusInternalServerError, response{"error": "job_claim_request_lookup_failed"})
			return
		}
	}
		var jobID string
	var attempt int
	claimID := uuid()
	// Each delivery attempt receives a unique claim ID. A response from a timed-out
	// attempt cannot overwrite the outcome of a later reclaimed attempt.
	err = tx.QueryRowContext(r.Context(), `UPDATE job_targets
		SET status = 'received', claim_id = ?, delivery_expires_at = ?,
			attempt_count = attempt_count + 1,
			last_heartbeat_sequence = 0, last_progress_sequence = 0,
			accepted_at = NULL, acceptance_id = NULL, acceptance_recorded_at = NULL,
			updated_at = CURRENT_TIMESTAMP
		WHERE rowid = (
			SELECT t.rowid FROM job_targets t
			JOIN jobs j ON j.id = t.job_id
			WHERE t.device_id = ? AND t.status = 'queued' AND j.status IN ('queued', 'running')
				AND NOT EXISTS (
					SELECT 1 FROM job_force_cancel_targets fc
					WHERE fc.job_id=t.job_id AND fc.device_id=t.device_id
						AND fc.status IN ('requested','pending_reconnect')
				)
			ORDER BY j.created_at LIMIT 1
		)
		AND status = 'queued'
		RETURNING job_id, attempt_count`, claimID, deliveryExpiryText, deviceID).Scan(&jobID, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_claim_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{"job": nil})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_failed"})
		return
	}
	if requestID != "" {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO job_claim_requests
			(device_id,request_id,job_id,claim_id,attempt,status)
			VALUES(?,?,?,?,?,'issued')`, deviceID, requestID, jobID, claimID, attempt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_claim_request_record_failed"})
			return
		}
	}
	var action string
	var payload []byte
	if err := tx.QueryRowContext(r.Context(), "SELECT action, payload FROM jobs WHERE id = ?", jobID).Scan(&action, &payload); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_load_failed"})
		return
	}

	jobResponse := response{
		"id": jobID, "action": action, "payload": json.RawMessage(payload),
		"claim_id": claimID, "attempt": attempt,
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"job": jobResponse})
}

// jobClaimResolution returns the current state of a device's job claim.
func (s *Server) jobClaimResolution(w http.ResponseWriter, r *http.Request) {
	deviceID, jobID, claimID := r.PathValue("id"), r.PathValue("job"), r.PathValue("claim")
	if len(claimID) != 36 || strings.TrimSpace(claimID) != claimID {
		write(w, http.StatusBadRequest, response{"error": "invalid_claim_id"})
		return
	}
	var targetStatus, currentClaim, acceptedAt string
	if err := s.db.QueryRowContext(r.Context(), `SELECT status,COALESCE(claim_id,''),COALESCE(accepted_at,'')
		FROM job_targets WHERE job_id=? AND device_id=?`, jobID, deviceID).
		Scan(&targetStatus, &currentClaim, &acceptedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "job_target_not_found"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
		return
	}
	alertStatus, resolution, reason := "", "", ""
	err := s.db.QueryRowContext(r.Context(), `SELECT status,resolution,reason FROM job_alerts
		WHERE job_id=? AND device_id=? AND claim_id=?`, jobID, deviceID, claimID).
		Scan(&alertStatus, &resolution, &reason)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
		return
	}

	// A targeted retry of an indeterminate claim records an explicit
	// administrator authorization in the audit log. That durable evidence is
	// needed when an Agent asks whether it may retire the previous local
	// journal; clearing the active claim alone is intentionally insufficient.
	rows, err := s.db.QueryContext(r.Context(), `SELECT details_json FROM audit_log
		WHERE event_type='job.target.retry_authorized' AND target_id=?`, jobID+"/"+deviceID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
		return
	}
	retirementAuthorized := false
	for rows.Next() {
		var detailsJSON string
		if err := rows.Scan(&detailsJSON); err != nil {
			_ = rows.Close()
			write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
			return
		}
		var details map[string]any
		if json.Unmarshal([]byte(detailsJSON), &details) == nil &&
			details["previous_claim_id"] == claimID &&
			details["previous_execution_confirmed_stopped"] == true {
			retirementAuthorized = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
		return
	}
	if err := rows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_resolution_read_failed"})
		return
	}

	journalAction := "retain"
	switch {
	case retirementAuthorized:
		journalAction = "retire"
	case alertStatus == "resolved" && (resolution == "retry" || resolution == "mark_indeterminate"):
		// A stale-job alert explicitly resolved this exact claim. The Agent
		// may retire its old journal, but must never replay that claim.
		journalAction = "retire"
	case currentClaim != claimID && acceptedAt == "" && (targetStatus == "queued" || targetStatus == "received"):
		// An unstarted received delivery can be reclaimed after its receive
		// lease expires. The Agent's received/starting phase is the only phase
		// allowed to use this response to retire a journal without an alert.
		journalAction = "retire_if_not_started"
	}
	write(w, http.StatusOK, response{
		"job_id": jobID, "device_id": deviceID, "claim_id": claimID,
		"target_status": targetStatus, "current_claim_id": currentClaim,
		"alert_status": alertStatus, "resolution": resolution,
		"journal_action": journalAction, "reason": reason,
	})
}

// jobProgress records a job progress update from an Agent.
func (s *Server) jobProgress(w http.ResponseWriter, r *http.Request) {
	var progress natsJobProgressMessage
	if !decode(w, r, &progress) {
		return
	}
	if progress.DeviceID != r.PathValue("id") || progress.JobID != r.PathValue("job") {
		write(w, http.StatusBadRequest, response{"error": "progress_path_identity_mismatch"})
		return
	}
	status, result, failure := recordNATSJobProgress(r.Context(), s.db, progress)
	if status < 200 || status >= 300 {
		write(w, status, response{"error": failure})
		return
	}
	write(w, status, response{"status": result, "sequence": progress.Sequence})
}

// jobResult records the final result reported by an Agent.
func (s *Server) jobResult(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClaimID string          `json:"claim_id"`
		Status  string          `json:"status"`
		Result  json.RawMessage `json:"result"`
		Error   string          `json:"error"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.ClaimID) != 36 || strings.TrimSpace(in.ClaimID) != in.ClaimID {
		write(w, http.StatusBadRequest, response{"error": "invalid_claim_id"})
		return
	}
	allowed := map[string]bool{"started": true, "succeeded": true, "failed": true, "cancelled": true, "indeterminate": true}
	if !allowed[in.Status] {
		write(w, http.StatusBadRequest, response{"error": "invalid_status"})
		return
	}
	if len(in.Result) == 0 {
		in.Result = json.RawMessage(`{}`)
	}
	if !json.Valid(in.Result) {
		write(w, http.StatusBadRequest, response{"error": "invalid_result"})
		return
	}
	state := in.Status
	if state == "started" {
		state = "running"
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()

	var currentStatus, currentClaim string
	err = tx.QueryRowContext(r.Context(), `SELECT status, COALESCE(claim_id, '')
		FROM job_targets WHERE job_id = ? AND device_id = ?`,
		r.PathValue("job"), r.PathValue("id")).Scan(&currentStatus, &currentClaim)
	if errors.Is(err, sql.ErrNoRows) {
		write(w, http.StatusNotFound, response{"error": "job_target_not_found"})
		return
	}
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_lookup_failed"})
		return
	}
	if currentClaim != in.ClaimID {
		write(w, http.StatusConflict, response{"error": "stale_job_claim"})
		return
	}
	// A started acknowledgement may be retried when the agent loses the
	// response. Treat the same active claim as idempotent and avoid a second
	// audit event.
	if state == "running" && currentStatus == "running" {
		// The started status is also the running-lease heartbeat. Refresh only
		// the target timestamp; do not create a new audit event for each ping.
		if _, err := tx.ExecContext(r.Context(), `UPDATE job_targets
			SET updated_at = CURRENT_TIMESTAMP
			WHERE job_id = ? AND device_id = ? AND claim_id = ? AND status = 'running'`,
			r.PathValue("job"), r.PathValue("id"), in.ClaimID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_heartbeat_update_failed"})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_result_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{"status": "heartbeat_recorded"})
		return
	}

	terminal := map[string]bool{"succeeded": true, "failed": true, "cancelled": true, "indeterminate": true}
	if terminal[currentStatus] {
		if currentStatus != state {
			write(w, http.StatusConflict, response{"error": "job_already_terminal", "status": currentStatus})
			return
		}
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_result_commit_failed"})
			return
		}
		write(w, http.StatusOK, response{"status": "already_recorded"})
		return
	}
	if currentStatus != "received" && currentStatus != "running" {
		write(w, http.StatusConflict, response{"error": "job_target_not_active", "status": currentStatus})
		return
	}

	result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
		SET status = ?, result = ?, error = ?, updated_at = CURRENT_TIMESTAMP
		WHERE job_id = ? AND device_id = ? AND claim_id = ? AND status IN ('received', 'running')`,
		state, string(in.Result), in.Error, r.PathValue("job"), r.PathValue("id"), in.ClaimID)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "result_update_failed"})
		return
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		write(w, http.StatusConflict, response{"error": "job_target_changed"})
		return
	}
	if state == "succeeded" {
		if err := captureQuestionDispatchAnswer(r.Context(), tx, r.PathValue("job"), r.PathValue("id")); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "question_answer_capture_failed"})
			return
		}
	}
	_, err = tx.ExecContext(r.Context(), `UPDATE jobs SET status = CASE
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status IN ('queued', 'received', 'running')) THEN
			CASE WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status = 'running') THEN 'running' ELSE 'queued' END
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status IN ('failed', 'cancelled', 'indeterminate', 'expired')) THEN 'completed_with_errors'
		ELSE 'completed' END WHERE id = ?`,
		r.PathValue("job"), r.PathValue("job"), r.PathValue("job"), r.PathValue("job"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_aggregation_failed"})
		return
	}
	if err := s.advanceTaskRunForJob(r.Context(), tx, r, r.PathValue("job"), r.PathValue("id"), state, in.Error); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "task_run_result_transition_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "device", r.PathValue("id"), "job.execution.result", in.Status, "job", r.PathValue("job"),
		map[string]any{"error": in.Error, "claim_id": in.ClaimID}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_result_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"status": "recorded"})
}

// jobStaleCutoffModifier returns the cutoff adjustment used for stale-job checks.
func (s *Server) jobStaleCutoffModifier() string {
	grace := s.jobStaleDuration()
	if grace < time.Minute {
		grace = 180 * time.Second
	}
	return fmt.Sprintf("-%d seconds", int(grace.Seconds()))
}


// safeJobRetry classifies whether a job can be safely retried.
func safeJobRetry(action string, payload []byte) (bool, string) {
	switch action {
	case "inventory.refresh", "patch.scan":
		return true, "Read-only inventory collection and patch availability scans can be repeated after the previous execution is confirmed stopped."
	case "service.control":
		var request struct {
			Operation string `json:"operation"`
		}
		if err := json.Unmarshal(payload, &request); err != nil {
			return false, "The service operation could not be classified."
		}
		switch strings.ToLower(strings.TrimSpace(request.Operation)) {
		case "start", "stop", "enable", "disable":
			return true, "This is a repeatable desired-state service operation; retry still requires confirmation that the previous execution has stopped."
		case "restart":
			return false, "Service restart is not retryable because repeating it can interrupt the service again."
		default:
			return false, "This service operation is not approved for retry."
		}
	default:
		return false, "This action has no approved retry classification. It must not be replayed automatically."
	}
}

// syncJobAlerts creates alerts for overdue device job outcomes.
func (s *Server) syncJobAlerts(ctx context.Context, tx *sql.Tx, r *http.Request) error {
	type candidate struct {
		jobID, deviceID, claimID, updatedAt string
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.job_id,t.device_id,t.claim_id,t.updated_at
		FROM job_targets t
		JOIN jobs j ON j.id=t.job_id
		WHERE t.status='running' AND COALESCE(t.claim_id,'')<>''
			AND t.updated_at < datetime('now', ?)
			AND NOT EXISTS (
				SELECT 1 FROM job_alerts a
				WHERE a.job_id=t.job_id AND a.device_id=t.device_id AND a.claim_id=t.claim_id
			)
		ORDER BY t.updated_at ASC LIMIT 500`, s.jobStaleCutoffModifier())
	if err != nil {
		return err
	}
	candidates := []candidate{}
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.jobID, &item.deviceID, &item.claimID, &item.updatedAt); err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range candidates {
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO job_alerts(
			job_id,device_id,claim_id,status,first_seen_at,last_seen_at
		) VALUES(?,?,?,'open',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
			item.jobID, item.deviceID, item.claimID)
		if err != nil {
			return err
		}
		added, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if added == 1 {
			if err := auditEvent(ctx, tx, r, "system", "job-heartbeat-monitor",
				"job.alert.overdue", "warning", "job_target", item.jobID+"/"+item.deviceID,
				map[string]any{"job_id": item.jobID, "device_id": item.deviceID, "claim_id": item.claimID,
					"last_activity_at": item.updatedAt, "stale_after_seconds": int(s.jobStaleDuration().Seconds())}); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE job_alerts
		SET last_seen_at=CURRENT_TIMESTAMP
		WHERE status IN ('open','acknowledged') AND last_seen_at < datetime('now','-60 seconds')
			AND EXISTS (
				SELECT 1 FROM job_targets t
				WHERE t.job_id=job_alerts.job_id AND t.device_id=job_alerts.device_id
					AND t.claim_id=job_alerts.claim_id AND t.status='running'
					AND t.updated_at < datetime('now', ?)
			)`, s.jobStaleCutoffModifier()); err != nil {
		return err
	}

	type activeAlert struct {
		id int64
		jobID, deviceID, claimID, targetStatus, currentClaim string
	}
	lastAlertID := int64(0)
	for {
		activeRows, err := tx.QueryContext(ctx, `SELECT a.id,a.job_id,a.device_id,a.claim_id,
			COALESCE(t.status,''),COALESCE(t.claim_id,''),
			CASE WHEN t.status='running' AND t.claim_id=a.claim_id
				AND t.updated_at < datetime('now', ?) THEN 1 ELSE 0 END
			FROM job_alerts a
			LEFT JOIN job_targets t ON t.job_id=a.job_id AND t.device_id=a.device_id
			WHERE a.status IN ('open','acknowledged') AND a.id>?
			ORDER BY a.id LIMIT 500`, s.jobStaleCutoffModifier(), lastAlertID)
		if err != nil {
			return err
		}
		updates := []activeAlert{}
		pageLastID, scanned := lastAlertID, 0
		for activeRows.Next() {
			var item activeAlert
			var overdue int
			if err := activeRows.Scan(&item.id, &item.jobID, &item.deviceID, &item.claimID,
				&item.targetStatus, &item.currentClaim, &overdue); err != nil {
				activeRows.Close()
				return err
			}
			scanned++
			pageLastID = item.id
			if overdue == 0 {
				updates = append(updates, item)
			}
		}
		if err := activeRows.Err(); err != nil {
			activeRows.Close()
			return err
		}
		activeRows.Close()
		for _, item := range updates {
			state, resolution, event := "resolved", "target_state_changed", "job.alert.closed"
			if item.targetStatus == "running" && item.currentClaim == item.claimID {
				state, resolution, event = "recovered", "heartbeat_resumed", "job.alert.recovered"
			}
			if _, err := tx.ExecContext(ctx, `UPDATE job_alerts
				SET status=?,resolved_at=CURRENT_TIMESTAMP,resolved_by='system',resolution=?
				WHERE id=? AND status IN ('open','acknowledged')`, state, resolution, item.id); err != nil {
				return err
			}
			if err := auditEvent(ctx, tx, r, "system", "job-heartbeat-monitor", event, "success",
				"job_target", item.jobID+"/"+item.deviceID,
				map[string]any{"alert_id": item.id, "claim_id": item.claimID,
					"resolution": resolution, "target_status": item.targetStatus}); err != nil {
				return err
			}
		}
		if scanned == 0 || scanned < 500 {
			break
		}
		lastAlertID = pageLastID
	}
	return nil
}

// listJobAlerts returns job alerts matching the supplied filters.
func (s *Server) listJobAlerts(w http.ResponseWriter, r *http.Request) {
	page, pageSize := 1, 50
	if raw := r.URL.Query().Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1000000 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page"})
			return
		}
		page = value
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "max": 200})
			return
		}
		pageSize = value
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_sync_failed"})
		return
	}
	defer tx.Rollback()
	if err := s.syncJobAlerts(r.Context(), tx, r); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_sync_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_sync_failed"})
		return
	}
	var total, openCount, acknowledgedCount int
	if err := s.db.QueryRowContext(r.Context(), `SELECT
		COALESCE(sum(CASE WHEN status='open' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN status='acknowledged' THEN 1 ELSE 0 END),0),
		count(*)
		FROM job_alerts WHERE status IN ('open','acknowledged')`).Scan(&openCount, &acknowledgedCount, &total); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_count_failed"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.job_id,a.device_id,d.hostname,j.action,j.status,
		t.status,COALESCE(t.claim_id,''),t.attempt_count,t.updated_at,a.first_seen_at,a.last_seen_at,a.status,j.payload
		FROM job_alerts a
		JOIN jobs j ON j.id=a.job_id
		JOIN job_targets t ON t.job_id=a.job_id AND t.device_id=a.device_id
		JOIN devices d ON d.id=a.device_id
		WHERE a.status IN ('open','acknowledged')
		ORDER BY CASE a.status WHEN 'open' THEN 0 ELSE 1 END,a.first_seen_at ASC,a.id ASC
		LIMIT ? OFFSET ?`, pageSize, (page-1)*pageSize)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_read_failed"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id int64
		var jobID, deviceID, hostname, action, jobStatus, targetStatus, claimID, updatedAt, firstSeenAt, lastSeenAt, alertStatus string
		var attempts int
		var payload []byte
		if err := rows.Scan(&id,&jobID,&deviceID,&hostname,&action,&jobStatus,&targetStatus,&claimID,
			&attempts,&updatedAt,&firstSeenAt,&lastSeenAt,&alertStatus,&payload); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_alert_read_failed"})
			return
		}
		retryAllowed, retryReason := safeJobRetry(action, payload)
		items = append(items, map[string]any{
			"id":id,"job_id":jobID,"device_id":deviceID,"hostname":hostname,"action":action,
			"job_status":jobStatus,"target_status":targetStatus,"claim_id":claimID,"attempt":attempts,
			"last_activity_at":updatedAt,"first_seen_at":firstSeenAt,"last_seen_at":lastSeenAt,
			"status":alertStatus,"retry_allowed":retryAllowed,"retry_reason":retryReason,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_read_failed"})
		return
	}
	offset := (page-1)*pageSize
	write(w, http.StatusOK, response{
		"items":items,"count":len(items),"total":total,"open_count":openCount,
		"acknowledged_count":acknowledgedCount,"page":page,"page_size":pageSize,"has_more":offset+len(items)<total,
		"stale_after_seconds":int(s.jobStaleDuration().Seconds()),
	})
}

// acknowledgeJobAlert records an operator acknowledgement of a job alert.
func (s *Server) acknowledgeJobAlert(w http.ResponseWriter, r *http.Request) {
	alertID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || alertID < 1 {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_alert_id"})
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len(in.Reason) < 5 || len(in.Reason) > 1000 {
		write(w, http.StatusBadRequest, response{"error": "reason_required", "minimum_length": 5, "maximum_length": 1000})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_acknowledge_failed"})
		return
	}
	defer tx.Rollback()
	if err := s.syncJobAlerts(r.Context(), tx, r); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_sync_failed"})
		return
	}
	var alertStatus, jobID, deviceID, claimID string
	if err := tx.QueryRowContext(r.Context(), `SELECT status,job_id,device_id,claim_id
		FROM job_alerts WHERE id=?`, alertID).Scan(&alertStatus,&jobID,&deviceID,&claimID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "job_alert_not_found"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "job_alert_read_failed"})
		return
	}
	if alertStatus == "acknowledged" {
		if err := tx.Commit(); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_alert_acknowledge_failed"})
			return
		}
		write(w, http.StatusOK, response{"status": "already_acknowledged", "alert_id": alertID})
		return
	}
	if alertStatus != "open" {
		write(w, http.StatusConflict, response{"error": "job_alert_not_active", "status": alertStatus})
		return
	}
	var overdue int
	if err := tx.QueryRowContext(r.Context(), `SELECT CASE WHEN status='running' AND claim_id=?
		AND updated_at < datetime('now', ?) THEN 1 ELSE 0 END
		FROM job_targets WHERE job_id=? AND device_id=?`,
		claimID,s.jobStaleCutoffModifier(),jobID,deviceID).Scan(&overdue); err != nil || overdue != 1 {
		write(w, http.StatusConflict, response{"error": "job_alert_no_longer_overdue"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE job_alerts SET status='acknowledged',
		acknowledged_at=CURRENT_TIMESTAMP,acknowledged_by='configured-admin',reason=?
		WHERE id=? AND status='open'`, in.Reason, alertID); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_acknowledge_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "job.alert.acknowledged",
		"success", "job_target", jobID+"/"+deviceID,
		map[string]any{"alert_id":alertID,"claim_id":claimID,"reason":in.Reason}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_acknowledge_failed"})
		return
	}
	write(w, http.StatusOK, response{"status":"acknowledged","alert_id":alertID})
}

// resolveJobAlert records an operator resolution of a job alert.
func (s *Server) resolveJobAlert(w http.ResponseWriter, r *http.Request) {
	alertID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || alertID < 1 {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_alert_id"})
		return
	}
	var in struct {
		Decision string `json:"decision"`
		ExpectedClaimID string `json:"expected_claim_id"`
		Reason string `json:"reason"`
		Confirm bool `json:"confirm"`
		ConfirmPreviousExecutionStopped bool `json:"confirm_previous_execution_stopped"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Decision = strings.TrimSpace(in.Decision)
	in.ExpectedClaimID = strings.TrimSpace(in.ExpectedClaimID)
	in.Reason = strings.TrimSpace(in.Reason)
	if !in.Confirm || len(in.ExpectedClaimID) != 36 || len(in.Reason) < 10 || len(in.Reason) > 1000 ||
		(in.Decision != "mark_indeterminate" && in.Decision != "retry") {
		write(w, http.StatusBadRequest, response{"error": "invalid_job_alert_resolution",
			"required": "confirm=true, expected_claim_id, a 10-1000 character reason, and decision mark_indeterminate or retry"})
		return
	}
	if in.Decision == "retry" && !in.ConfirmPreviousExecutionStopped {
		write(w, http.StatusBadRequest, response{"error": "retry_requires_stopped_confirmation"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_resolution_failed"})
		return
	}
	defer tx.Rollback()
	if err := s.syncJobAlerts(r.Context(), tx, r); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_alert_sync_failed"})
		return
	}
	var alertStatus, jobID, deviceID, claimID, targetStatus, currentClaim, action string
	var payload []byte
	var overdue int
	if err := tx.QueryRowContext(r.Context(), `SELECT a.status,a.job_id,a.device_id,a.claim_id,
		t.status,COALESCE(t.claim_id,''),j.action,j.payload,
		CASE WHEN t.status='running' AND t.claim_id=a.claim_id AND
			t.updated_at < datetime('now', ?) THEN 1 ELSE 0 END
		FROM job_alerts a
		JOIN job_targets t ON t.job_id=a.job_id AND t.device_id=a.device_id
		JOIN jobs j ON j.id=a.job_id
		WHERE a.id=?`, s.jobStaleCutoffModifier(), alertID).
		Scan(&alertStatus,&jobID,&deviceID,&claimID,&targetStatus,&currentClaim,&action,&payload,&overdue); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			write(w, http.StatusNotFound, response{"error": "job_alert_not_found"})
			return
		}
		write(w, http.StatusInternalServerError, response{"error": "job_alert_read_failed"})
		return
	}
	if alertStatus != "open" && alertStatus != "acknowledged" {
		write(w, http.StatusConflict, response{"error": "job_alert_not_active", "status":alertStatus})
		return
	}
	if claimID != in.ExpectedClaimID || currentClaim != claimID || targetStatus != "running" || overdue != 1 {
		write(w, http.StatusConflict, response{"error": "job_alert_no_longer_overdue_or_claim_changed"})
		return
	}
	if in.Decision == "retry" {
		retryAllowed, retryReason := safeJobRetry(action,payload)
		if !retryAllowed {
			if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db),
				"job.target.retry_rejected", "denied", "job_target", jobID+"/"+deviceID,
				map[string]any{"alert_id":alertID,"claim_id":claimID,"action":action,
					"reason":retryReason,"administrator_reason":in.Reason}); err != nil {
				write(w, http.StatusInternalServerError, response{"error":"audit_write_failed"})
				return
			}
			if err := tx.Commit(); err != nil {
				write(w, http.StatusInternalServerError, response{"error":"job_alert_resolution_failed"})
				return
			}
			write(w, http.StatusConflict, response{"error":"retry_not_safe","reason":retryReason})
			return
		}
		result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
			SET status='queued',claim_id=NULL,result=NULL,error=NULL,updated_at=CURRENT_TIMESTAMP
			WHERE job_id=? AND device_id=? AND status='running' AND claim_id=?
				AND updated_at < datetime('now', ?)`,
			jobID,deviceID,claimID,s.jobStaleCutoffModifier())
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error":"job_target_retry_failed"})
			return
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			write(w, http.StatusConflict, response{"error":"job_alert_no_longer_overdue_or_claim_changed"})
			return
		}
	} else {
		result, err := tx.ExecContext(r.Context(), `UPDATE job_targets
			SET status='indeterminate',error=?,updated_at=CURRENT_TIMESTAMP
			WHERE job_id=? AND device_id=? AND status='running' AND claim_id=?
				AND updated_at < datetime('now', ?)`,
			"Administrator marked execution outcome indeterminate: "+in.Reason,
			jobID,deviceID,claimID,s.jobStaleCutoffModifier())
		if err != nil {
			write(w, http.StatusInternalServerError, response{"error":"job_target_resolution_failed"})
			return
		}
		changed, _ := result.RowsAffected()
		if changed != 1 {
			write(w, http.StatusConflict, response{"error":"job_alert_no_longer_overdue_or_claim_changed"})
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE jobs SET status=CASE
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('queued','received','running')) THEN
			CASE WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id=? AND status='running') THEN 'running' ELSE 'queued' END
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('failed','cancelled','indeterminate','expired')) THEN 'completed_with_errors'
		ELSE 'completed' END WHERE id=?`, jobID,jobID,jobID,jobID); err != nil {
		write(w, http.StatusInternalServerError, response{"error":"job_aggregation_failed"})
		return
	}
	if in.Decision == "mark_indeterminate" {
		if err := s.advanceTaskRunForJob(r.Context(), tx, r, jobID, deviceID, "indeterminate", "Administrator marked execution outcome indeterminate: "+in.Reason); err != nil {
			write(w, http.StatusInternalServerError, response{"error":"task_run_resolution_transition_failed"})
			return
		}
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE job_alerts
		SET status='resolved',resolved_at=CURRENT_TIMESTAMP,resolved_by='configured-admin',
			resolution=?,reason=? WHERE id=? AND status IN ('open','acknowledged')`,
		in.Decision,in.Reason,alertID); err != nil {
		write(w, http.StatusInternalServerError, response{"error":"job_alert_resolution_failed"})
		return
	}
	event := "job.target.marked_indeterminate"
	details := map[string]any{"alert_id":alertID,"claim_id":claimID,"reason":in.Reason,
		"previous_status":"running","resolution":"indeterminate"}
	if in.Decision == "retry" {
		event = "job.target.retry_authorized"
		details["resolution"] = "retry_queued"
		details["previous_execution_confirmed_stopped"] = true
		details["retry_class"] = "idempotent_or_read_only"
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), event, "success",
		"job_target", jobID+"/"+deviceID, details); err != nil {
		write(w, http.StatusInternalServerError, response{"error":"audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error":"job_alert_resolution_failed"})
		return
	}
	write(w, http.StatusOK, response{"status":"resolved","decision":in.Decision,"alert_id":alertID,
		"job_id":jobID,"device_id":deviceID})
}

// listJobs returns jobs matching the supplied filters.
func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	page, pageSize := 1, 50
	if raw := r.URL.Query().Get("page"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1000000 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page"})
			return
		}
		page = value
	}
	if raw := r.URL.Query().Get("page_size"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "max": 200})
			return
		}
		pageSize = value
	}
	var total int
	if err := s.db.QueryRowContext(r.Context(), "SELECT count(*) FROM jobs").Scan(&total); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_list_count_failed"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT j.id,j.action,j.status,j.created_at,
		count(t.device_id),
		COALESCE(sum(CASE WHEN t.status='succeeded' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN t.status='failed' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN t.status='indeterminate' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN t.status='running' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN t.status='queued' OR t.status='received' THEN 1 ELSE 0 END),0),
		COALESCE(sum(CASE WHEN t.status='running' AND t.updated_at < datetime('now', ?) THEN 1 ELSE 0 END),0),
		COALESCE(MAX(t.updated_at), j.created_at)
		FROM jobs j LEFT JOIN job_targets t ON t.job_id=j.id
		GROUP BY j.id ORDER BY j.created_at DESC,j.id DESC LIMIT ? OFFSET ?`,
		s.jobStaleCutoffModifier(), pageSize, (page-1)*pageSize)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_list_read_failed"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, action, status, createdAt, lastUpdatedAt string
		var targetCount, succeeded, failed, indeterminate, running, pending, staleRunning int
		if err := rows.Scan(&id,&action,&status,&createdAt,&targetCount,&succeeded,&failed,&indeterminate,&running,&pending,&staleRunning,&lastUpdatedAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_list_read_failed"})
			return
		}
		items = append(items, map[string]any{
			"id":id,"action":action,"status":status,"created_at":createdAt,"last_updated_at":lastUpdatedAt,
			"target_count":targetCount,"succeeded":succeeded,"failed":failed,"indeterminate":indeterminate,
			"running":running,"pending":pending,"stale_running":staleRunning,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_list_read_failed"})
		return
	}
	offset := (page-1)*pageSize
	write(w, http.StatusOK, response{
		"items":items,"count":len(items),"total":total,"page":page,"page_size":pageSize,
		"has_more":offset+len(items)<total,
	})
}

// getJob returns one job with its device execution outcomes.
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	var action, status string
	if err := s.db.QueryRowContext(r.Context(), "SELECT action, status FROM jobs WHERE id = ?", r.PathValue("id")).Scan(&action, &status); err != nil {
		write(w, http.StatusNotFound, response{"error": "job_not_found"})
		return
	}
	sourceRows, err := s.db.QueryContext(r.Context(), `SELECT device_id,source_type,source_id,source_name
		FROM job_target_sources WHERE job_id=? ORDER BY device_id,source_type,source_id`, r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_source_read_failed"})
		return
	}
	sourcesByDevice := make(map[string][]deviceTargetSource)
	for sourceRows.Next() {
		var deviceID string
		var source deviceTargetSource
		if err := sourceRows.Scan(&deviceID,&source.Type,&source.ID,&source.Name); err != nil {
			_ = sourceRows.Close()
			write(w, http.StatusInternalServerError, response{"error": "job_target_source_read_failed"})
			return
		}
		sourcesByDevice[deviceID] = append(sourcesByDevice[deviceID], source)
	}
	if err := sourceRows.Err(); err != nil {
		_ = sourceRows.Close()
		write(w, http.StatusInternalServerError, response{"error": "job_target_source_read_failed"})
		return
	}
	if err := sourceRows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_source_read_failed"})
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT device_id, status, error, updated_at,
		CASE WHEN status='running' AND updated_at < datetime('now', ?) THEN 'overdue'
			WHEN status='running' THEN 'current' ELSE 'not_applicable' END
		FROM job_targets WHERE job_id = ?`, s.jobStaleCutoffModifier(), r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var deviceID, state, updatedAt, heartbeatState string
		var message sql.NullString
		if err := rows.Scan(&deviceID, &state, &message, &updatedAt, &heartbeatState); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "database_error"})
			return
		}
		targetSources := sourcesByDevice[deviceID]
		if targetSources == nil {
			targetSources = []deviceTargetSource{}
		}
		items = append(items, map[string]any{
			"device_id": deviceID, "status": state, "updated_at": updatedAt,
			"heartbeat_state": heartbeatState, "error": message.String,
			"target_sources": targetSources,
		})
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	groupRows, err := s.db.QueryContext(r.Context(), "SELECT group_id,group_name FROM job_group_targets WHERE job_id=? ORDER BY group_name COLLATE NOCASE", r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_group_read_failed"})
		return
	}
	defer groupRows.Close()
	groups := []map[string]any{}
	for groupRows.Next() {
		var groupID int64
		var groupName string
		if err := groupRows.Scan(&groupID, &groupName); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_group_read_failed"})
			return
		}
		groups = append(groups, map[string]any{"id": groupID, "name": groupName})
	}
	if err := groupRows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_group_read_failed"})
		return
	}
	progressRows, err := s.db.QueryContext(r.Context(), `SELECT message_id,device_id,claim_id,sequence,stage,message,created_at
		FROM job_progress_events WHERE job_id=?
		ORDER BY created_at DESC, rowid DESC LIMIT 200`, r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_progress_read_failed"})
		return
	}
	defer progressRows.Close()
	progressEvents := []map[string]any{}
	for progressRows.Next() {
		var messageID, deviceID, claimID, stage, message, createdAt string
		var sequence int64
		if err := progressRows.Scan(&messageID,&deviceID,&claimID,&sequence,&stage,&message,&createdAt); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_progress_read_failed"})
			return
		}
		progressEvents = append(progressEvents, map[string]any{
			"message_id":messageID,"device_id":deviceID,"claim_id":claimID,
			"sequence":sequence,"stage":stage,"message":message,"created_at":createdAt,
		})
	}
	if err := progressRows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_progress_read_failed"})
		return
	}
	forceCancel := map[string]any(nil)
	forceCancelAvailable := false
	var activeTargets int
	for _,item := range items {
		state, _ := item["status"].(string)
		if state=="queued"||state=="received"||state=="running"||state=="indeterminate" { activeTargets++ }
	}
	var cancelRequestID,cancelStatus,cancelReason,cancelCreated string
	cancelErr := s.db.QueryRowContext(r.Context(), `SELECT id,status,reason,created_at
		FROM job_force_cancel_requests WHERE job_id=?`,r.PathValue("id")).Scan(&cancelRequestID,&cancelStatus,&cancelReason,&cancelCreated)
	if cancelErr==nil {
		cancelRows,err:=s.db.QueryContext(r.Context(), `SELECT device_id,status,detail,reconciled_at
			FROM job_force_cancel_targets WHERE request_id=? ORDER BY device_id`,cancelRequestID)
		if err!=nil { write(w,http.StatusInternalServerError,response{"error":"force_cancel_detail_read_failed"}); return }
		cancelTargets:=[]map[string]any{}
		for cancelRows.Next() {
			var deviceID,state,detail string
			var reconciled sql.NullString
			if err:=cancelRows.Scan(&deviceID,&state,&detail,&reconciled);err!=nil {
				_ = cancelRows.Close()
				write(w,http.StatusInternalServerError,response{"error":"force_cancel_detail_read_failed"}); return
			}
			cancelTargets=append(cancelTargets,map[string]any{"device_id":deviceID,"status":state,"detail":detail,"reconciled_at":reconciled.String})
		}
		if err:=cancelRows.Err();err!=nil {
			_ = cancelRows.Close()
			write(w,http.StatusInternalServerError,response{"error":"force_cancel_detail_read_failed"}); return
		}
		if err:=cancelRows.Close();err!=nil { write(w,http.StatusInternalServerError,response{"error":"force_cancel_detail_read_failed"}); return }
		forceCancel=map[string]any{"request_id":cancelRequestID,"status":cancelStatus,"reason":cancelReason,"requested_at":cancelCreated,"targets":cancelTargets}
	} else if !errors.Is(cancelErr,sql.ErrNoRows) {
		write(w,http.StatusInternalServerError,response{"error":"force_cancel_detail_read_failed"}); return
	} else {
		forceCancelAvailable=activeTargets>0
	}
	instructionSummary, err := loadInstructionDispatchSummary(r.Context(), s.db, r.PathValue("id"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_instruction_read_failed"})
		return
	}
	write(w, http.StatusOK, response{
		"job_id": r.PathValue("id"), "action": action, "status": status,
		"instruction": instructionSummary,
		"groups": groups, "executions": items, "progress_events": progressEvents,
		"force_cancel":forceCancel,"force_cancel_available":forceCancelAvailable,
	})
}

// decode decodes a bounded JSON request body.
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_json"})
		return false
	}
	return true
}

// write writes a JSON API response.
func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// bearer extracts a bearer credential from an Authorization header.
func bearer(r *http.Request, expected string) bool {
	header := r.Header.Get("Authorization")
	return strings.HasPrefix(header, "Bearer ") && constantString(strings.TrimPrefix(header, "Bearer "), expected)
}

// token returns the credential token associated with a request.
func token(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

// constantString compares strings without data-dependent timing.
func constantString(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var mismatch byte
	for i := range a {
		mismatch |= a[i] ^ b[i]
	}
	return mismatch == 0
}

// hash returns the SHA-256 digest of a string.
func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// constantHashMatch compares credential hashes without data-dependent timing.
func constantHashMatch(expected, provided string) bool {
	return constantString(expected, hash(provided))
}

// randomToken generates a cryptographically random token.
func randomToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buffer)
}

// uuid generates a unique UUID.
func uuid() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80
	hexValue := hex.EncodeToString(buffer)
	return fmt.Sprintf("%s-%s-%s-%s-%s", hexValue[:8], hexValue[8:12], hexValue[12:16], hexValue[16:20], hexValue[20:])
}

// str returns a string value from a decoded map.
func str(value any) string {
	text, _ := value.(string)
	return text
}

// env returns an environment value or its fallback.
func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// securityHeaders adds the required browser security headers.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		if r.TLS != nil {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		host := requestHostname(r.Host)
		if net.ParseIP(host) != nil && strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		connectSources := "'self'"
		if host != "" {
			connectSources += " https://" + host
		}
		policy := "default-src 'self'; script-src 'self'; style-src 'self'; connect-src " + connectSources + "; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
		w.Header().Set("Content-Security-Policy", policy)
		next.ServeHTTP(w, r)
	})
}
