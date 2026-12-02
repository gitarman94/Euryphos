package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	_ "modernc.org/sqlite"
)

const serverListenNetwork = "tcp4"

type Server struct {
	db                      *sql.DB
	natsConn                *nats.Conn
	testAdminToken          string // Set only by tests; production startup never configures a bearer administrator.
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
	deviceMTLSRevocationMaterial  func() (issuerPEM, crlPEM []byte, err error) // Test override; production uses the short-lived protected-file cache.
	deviceMTLSCacheMu             sync.Mutex
	deviceMTLSCacheUntil          time.Time
	deviceMTLSCachedIssuerPEM     []byte
	deviceMTLSCachedCRLPEM        []byte
}

type response map[string]any

func (s *Server) onlineGraceDuration() time.Duration {
	s.runtimeSettingsMu.RLock()
	defer s.runtimeSettingsMu.RUnlock()
	return s.onlineGrace
}

func (s *Server) setOnlineGraceDuration(value time.Duration) {
	s.runtimeSettingsMu.Lock()
	s.onlineGrace = value
	s.runtimeSettingsMu.Unlock()
}

func (s *Server) jobStaleDuration() time.Duration {
	s.runtimeSettingsMu.RLock()
	defer s.runtimeSettingsMu.RUnlock()
	return s.jobStaleAfter
}

func (s *Server) setJobStaleDuration(value time.Duration) {
	s.runtimeSettingsMu.Lock()
	s.jobStaleAfter = value
	s.runtimeSettingsMu.Unlock()
}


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
	config, err := NewConfigManager(ctx, db)
	if err != nil {
		return fmt.Errorf("load server configuration: %w", err)
	}

	natsEnabled, err := natsEnabledFromEnvironment()
	if err != nil {
		return err
	}
	var natsConnection *nats.Conn
	if natsEnabled {
		natsConnection, err = loadMasterNATSConnection(defaultDeploymentManifestPath)
		if err != nil {
			return fmt.Errorf("EURYPHOS_NATS_ENABLED is true but the Master mTLS connection/probe failed: %w", err)
		}
		defer natsConnection.Close()
		log.Printf("Master NATS connection established with mTLS and authorized health-probe round trip")
	}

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
	uiAddr := env("EURYPHOS_LISTEN", ":8080")
	apiAddr := env("EURYPHOS_API_LISTEN", ":80")
	httpsEnabled, err := parseHTTPSEnabled(os.Getenv("EURYPHOS_HTTPS_ENABLED"))
	if err != nil {
		return err
	}
	agentMTLSEnabled, err := parseHTTPSEnabled(os.Getenv("EURYPHOS_AGENT_MTLS_ENABLED"))
	if err != nil {
		return fmt.Errorf("invalid EURYPHOS_AGENT_MTLS_ENABLED setting: %w", err)
	}
	agentMTLSAddr := env("EURYPHOS_AGENT_MTLS_LISTEN", ":8443")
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
	browserAddr := uiAddr
	var browserTLSConfig *tls.Config
	if httpsEnabled {
		browserAddr = env("EURYPHOS_HTTPS_LISTEN", ":443")
		serverName := strings.TrimSpace(os.Getenv("EURYPHOS_HTTPS_SERVER_NAME"))
		if serverName == "" {
			return errors.New("EURYPHOS_HTTPS_SERVER_NAME is required when EURYPHOS_HTTPS_ENABLED is true")
		}
		browserTLSConfig, err = loadMasterBrowserTLSConfig(serverName, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("load and validate the stored Master browser HTTPS identity: %w", err)
		}
	}
	if !httpsEnabled && uiAddr == apiAddr {
		return errors.New("EURYPHOS_LISTEN and EURYPHOS_API_LISTEN must use different addresses")
	}
	if httpsEnabled && browserAddr == apiAddr {
		return errors.New("EURYPHOS_HTTPS_LISTEN and EURYPHOS_API_LISTEN must use different addresses")
	}
	if agentMTLSEnabled && (agentMTLSAddr == apiAddr || agentMTLSAddr == browserAddr) {
		return errors.New("EURYPHOS_AGENT_MTLS_LISTEN must use an address separate from the browser and compatibility API listeners")
	}
	s := &Server{db: db, natsConn: natsConnection, dbPath: dbPath,
		backupDir: env("EURYPHOS_BACKUP_DIR", "/var/lib/euryphos/backups"),
		config: config, onlineGrace: time.Duration(graceSeconds) * time.Second,
		jobStaleAfter: time.Duration(jobStaleSeconds) * time.Second,
		onlineGraceEnvOverride: onlineGraceEnvOverride, jobStaleEnvOverride: jobStaleEnvOverride,
		deploymentManifestPath: defaultDeploymentManifestPath,
		cookieSecure: httpsEnabled || !strings.EqualFold(env("EURYPHOS_COOKIE_SECURE", "true"), "false"),
		uiPort: listenPort(browserAddr, map[bool]string{true: "443", false: "8080"}[httpsEnabled]),
		startedAt: time.Now().UTC()}

	var uiListener, httpsListener net.Listener
	if httpsEnabled {
		httpsListener, err = net.Listen(serverListenNetwork, browserAddr)
		if err != nil {
			return fmt.Errorf("listen for Euryphos browser HTTPS on %s: %w", browserAddr, err)
		}
	} else {
		uiListener, err = net.Listen(serverListenNetwork, uiAddr)
		if err != nil {
			return fmt.Errorf("listen for Euryphos web UI on %s: %w", uiAddr, err)
		}
	}
	apiListener, err := net.Listen(serverListenNetwork, apiAddr)
	if err != nil {
		if uiListener != nil {
			_ = uiListener.Close()
		}
		if httpsListener != nil {
			_ = httpsListener.Close()
		}
		return fmt.Errorf("listen for Euryphos API on %s: %w", apiAddr, err)
	}
	var agentMTLSListener net.Listener
	if agentMTLSEnabled {
		agentMTLSListener, err = net.Listen(serverListenNetwork, agentMTLSAddr)
		if err != nil {
			_ = apiListener.Close()
			if uiListener != nil { _ = uiListener.Close() }
			if httpsListener != nil { _ = httpsListener.Close() }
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
	serving := make([]servingServer, 0, 3)
	if httpsEnabled {
		browserServer := serverTimeouts(browserAddr, browserHTTPSRoutes(s))
		tlsListener := tls.NewListener(httpsListener, browserTLSConfig)
		serving = append(serving, servingServer{
			name: "browser HTTPS listener", server: browserServer,
			serve: func() error { return browserServer.Serve(tlsListener) },
		})
		log.Printf("Euryphos browser console and browser API listening with HTTPS on %s; compatibility HTTP API listening on %s (SQLite: %s)",
			browserAddr, apiAddr, env("EURYPHOS_DB_PATH", "./data/euryphos.db"))
	} else {
		browserServer := serverTimeouts(uiAddr, securityHeaders(uiRoutes(s)))
		serving = append(serving, servingServer{
			name: "web UI listener", server: browserServer,
			serve: func() error { return browserServer.Serve(uiListener) },
		})
		log.Printf("Euryphos web UI listening on %s; API listening on %s (SQLite: %s)",
			uiAddr, apiAddr, env("EURYPHOS_DB_PATH", "./data/euryphos.db"))
	}
	apiServer := serverTimeouts(apiAddr, securityHeaders(apiCORS(apiRoutes(s), s.uiPort)))
	serving = append(serving, servingServer{
		name: "API listener", server: apiServer,
		serve: func() error { return apiServer.Serve(apiListener) },
	})
	if agentMTLSEnabled {
		agentMTLSServer := serverTimeouts(agentMTLSAddr, deviceMTLSRoutes(s))
		tlsListener := tls.NewListener(agentMTLSListener, agentMTLSTLSConfig)
		serving = append(serving, servingServer{
			name: "Agent API mTLS listener", server: agentMTLSServer,
			serve: func() error { return agentMTLSServer.Serve(tlsListener) },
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

func routes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", apiHandler(s))
	mux.Handle("/", uiRoutes(s))
	return mux
}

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

func apiRoutes(s *Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("POST /api/v1/auth/session", s.authSession)
	mux.HandleFunc("POST /api/v1/auth/setup", s.completeSetup)
	mux.HandleFunc("POST /api/v1/auth/logout", s.admin(s.logoutSession))
	mux.HandleFunc("POST /api/v1/auth/password", s.admin(s.changeOwnPassword))
	mux.HandleFunc("GET /api/v1/maintenance/database", s.admin(s.maintenanceDatabaseStatus))
	mux.HandleFunc("GET /api/v1/maintenance/certificates", s.admin(s.maintenanceCertificateInventory))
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
	mux.HandleFunc("PUT /api/v1/settings/{key}", s.admin(s.updateServerSetting))
	mux.HandleFunc("GET /api/v1/users", s.admin(s.listUsers))
	mux.HandleFunc("POST /api/v1/users", s.admin(s.createUser))
	mux.HandleFunc("PUT /api/v1/users/{id}", s.admin(s.updateUserRole))
	mux.HandleFunc("POST /api/v1/users/{id}/password", s.admin(s.resetUserPassword))
	mux.HandleFunc("POST /api/v1/users/{id}/disable", s.admin(s.disableUser))
	mux.HandleFunc("POST /api/v1/users/{id}/enable", s.admin(s.enableUser))
	mux.HandleFunc("POST /api/v1/enrollment", s.enroll)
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
	mux.HandleFunc("GET /api/v1/jobs", s.admin(s.listJobs))
	mux.HandleFunc("GET /api/v1/job-alerts", s.admin(s.listJobAlerts))
	mux.HandleFunc("POST /api/v1/job-alerts/{id}/acknowledge", s.admin(s.acknowledgeJobAlert))
	mux.HandleFunc("POST /api/v1/job-alerts/{id}/resolve", s.admin(s.resolveJobAlert))
	mux.HandleFunc("POST /api/v1/jobs", s.admin(s.createJob))
	mux.HandleFunc("GET /api/v1/devices/{id}/jobs/next", s.deviceAuth(s.nextJob))
	mux.HandleFunc("GET /api/v1/devices/{id}/jobs/{job}/claims/{claim}", s.deviceAuth(s.jobClaimResolution))
	mux.HandleFunc("POST /api/v1/devices/{id}/jobs/{job}/result", s.deviceAuth(s.jobResult))
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.admin(s.getJob))
	mux.HandleFunc("GET /api/v1/groups", s.admin(s.listGroups))
	mux.HandleFunc("POST /api/v1/groups", s.admin(s.createGroup))
	mux.HandleFunc("PUT /api/v1/groups/{id}", s.admin(s.updateGroup))
	mux.HandleFunc("DELETE /api/v1/groups/{id}", s.admin(s.deleteGroup))
	mux.HandleFunc("GET /api/v1/groups/{id}/members", s.admin(s.groupMembers))
	mux.HandleFunc("POST /api/v1/groups/{id}/members", s.admin(s.addGroupMembers))
	mux.HandleFunc("DELETE /api/v1/groups/{id}/members/{deviceID}", s.admin(s.removeGroupMember))
	return mux
}

func apiHandler(s *Server) http.Handler {
	port := s.uiPort
	if port == "" {
		port = "8080"
	}
	return securityHeaders(apiCORS(apiRoutes(s), port))
}

func listenPort(address, fallback string) string {
	_, port, err := net.SplitHostPort(address)
	if err != nil || port == "" || port == "0" {
		return fallback
	}
	return port
}

func requestHostname(hostport string) string {
	if hostname, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.Trim(hostname, "[]")
	}
	return strings.Trim(hostport, "[]")
}

func originIsUI(originValue, requestHost string, requestTLS bool, uiPort string) bool {
	origin, err := url.Parse(originValue)
	if err != nil || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || origin.Path != "" {
		return false
	}
	if origin.Scheme != "http" && origin.Scheme != "https" {
		return false
	}
	if (origin.Scheme == "https") != requestTLS {
		return false
	}
	if !strings.EqualFold(origin.Hostname(), requestHostname(requestHost)) {
		return false
	}
	port := origin.Port()
	if port == "" {
		if origin.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return port == uiPort
}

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

// openDatabase uses the pure-Go modernc SQLite driver. SQLite WAL permits concurrent
// readers while SQLite itself serializes writers. The busy timeout smooths short write
// bursts; it does not turn SQLite into a multi-writer database server.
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
		`CREATE TABLE IF NOT EXISTS job_targets (
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			status TEXT NOT NULL DEFAULT 'queued',
			result TEXT,
			error TEXT,
			claim_id TEXT,
			attempt_count INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY(job_id, device_id)
		)`,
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
		`CREATE TABLE IF NOT EXISTS job_group_targets (
			job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY(job_id, group_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_group_targets_group ON job_group_targets(group_id)`,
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
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := seedServerConfig(ctx, tx); err != nil {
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
	} {
		if err := ensureTableColumn(ctx, tx, "job_targets", column.name, column.definition); err != nil {
			return err
		}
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
	return tx.Commit()
}

func ensureDeviceColumn(ctx context.Context, tx *sql.Tx, columnName, definition string) error {
	return ensureTableColumn(ctx, tx, "devices", columnName, definition)
}

func ensureTableColumn(ctx context.Context, tx *sql.Tx, tableName, columnName, definition string) error {
	if tableName != "devices" && tableName != "device_network_interfaces" && tableName != "job_targets" && tableName != "admin_sessions" && tableName != "users" {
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

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		write(w, http.StatusServiceUnavailable, response{"status": "degraded", "database": "unavailable"})
		return
	}
	messaging := "disabled"
	if s.natsConn != nil {
		if !s.natsConn.IsConnected() {
			write(w, http.StatusServiceUnavailable, response{"status": "degraded", "service": "Euryphos", "runtime": "go", "database": "sqlite", "messaging": "disconnected"})
			return
		}
		messaging = "nats-mtls"
	}
	write(w, http.StatusOK, response{"status": "ok", "service": "Euryphos", "runtime": "go", "database": "sqlite", "messaging": messaging})
}

type auditExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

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
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	observedAt := in.ObservedAt.UTC().Format(time.RFC3339Nano)
	var previousPayload string
	previousErr := tx.QueryRowContext(r.Context(), "SELECT payload FROM device_inventory WHERE device_id=? AND category=?",
		r.PathValue("id"), in.Category).Scan(&previousPayload)
	unchangedPayload := previousErr == nil && previousPayload == string(in.Payload)
	if previousErr != nil && !errors.Is(previousErr, sql.ErrNoRows) {
		write(w, http.StatusInternalServerError, response{"error":"inventory_current_read_failed"})
		return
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
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "inventory_commit_failed"})
		return
	}
	write(w, http.StatusAccepted, response{"status": "accepted"})
}

func inventoryHistoryFingerprint(category string, payload []byte) []byte {
	if category != "system" {
		return payload
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return payload
	}
	delete(data, "observed_at")
	delete(data, "uptime_seconds")
	delete(data, "last_boot")
	if memory, ok := data["memory"].(map[string]any); ok {
		delete(memory, "available_bytes")
		delete(memory, "used_bytes")
	}
	if root, ok := data["root_filesystem"].(map[string]any); ok {
		delete(root, "free_bytes")
		delete(root, "available_bytes")
		delete(root, "used_bytes")
	}
	if batteries, ok := data["batteries"].([]any); ok {
		for _, raw := range batteries {
			if battery, ok := raw.(map[string]any); ok {
				delete(battery, "status")
				delete(battery, "capacity_percent")
			}
		}
	}
	canonical, err := json.Marshal(data)
	if err != nil {
		return payload
	}
	return canonical
}

type groupRule struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}

func mapValue(value any) map[string]any {
	result, _ := value.(map[string]any)
	if result == nil { return map[string]any{} }
	return result
}

func textValue(value any) string {
	if value == nil { return "" }
	return strings.TrimSpace(fmt.Sprint(value))
}

func integerValue(value any) any {
	switch number := value.(type) {
	case float64:
		if number < 0 || number > 9.22e18 { return nil }
		return int64(number)
	case int:
		return int64(number)
	case int64:
		return number
	case json.Number:
		result, err := number.Int64()
		if err == nil { return result }
	}
	return nil
}

func floatValue(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return float64(number)
	case int64:
		return float64(number)
	case json.Number:
		result, err := strconv.ParseFloat(number.String(), 64)
		if err == nil { return result }
	}
	return nil
}

func (s *Server) applySystemInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil { return err }
	hardware := mapValue(data["hardware"])
	memory := mapValue(data["memory"])
	root := mapValue(data["root_filesystem"])
	var oldSerial, oldUUID, oldManufacturer, oldModel string
	if err := tx.QueryRowContext(ctx, "SELECT serial_number,smbios_uuid,manufacturer,model FROM devices WHERE id=?", deviceID).
		Scan(&oldSerial,&oldUUID,&oldManufacturer,&oldModel); err != nil { return err }
	newSerial := usableIdentity(textValue(hardware["serial_number"]))
	newUUID := normalizeIdentity(usableIdentity(textValue(hardware["smbios_uuid"])))
	if strings.Trim(newUUID,"0")=="" || strings.Trim(newUUID,"f")=="" { newUUID="" }
	newManufacturer := usableIdentity(textValue(hardware["manufacturer"]))
	newModel := usableIdentity(textValue(hardware["model"]))
	oldNormalizedUUID := normalizeIdentity(oldUUID)
	if strings.Trim(oldNormalizedUUID,"0")=="" || strings.Trim(oldNormalizedUUID,"f")=="" { oldNormalizedUUID="" }
	identityChanged :=
		(newSerial!="" && newSerial!=usableIdentity(oldSerial)) ||
		(newUUID!="" && newUUID!=oldNormalizedUUID) ||
		(newManufacturer!="" && newManufacturer!=usableIdentity(oldManufacturer)) ||
		(newModel!="" && newModel!=usableIdentity(oldModel))
	fields := []any{
		textValue(data["hostname"]), textValue(data["fqdn"]),
		textValue(data["os_family"]), textValue(data["os_version"]),
		textValue(data["architecture"]), textValue(data["os_build"]),
		textValue(data["os_install_date"]), textValue(data["os_distribution"]),
		textValue(data["os_distribution_version"]), textValue(data["kernel_version"]),
		textValue(data["directory_type"]), textValue(data["directory_domain"]),
		textValue(data["organizational_unit"]), textValue(data["directory_site"]),
		textValue(hardware["manufacturer"]), textValue(hardware["model"]),
		textValue(hardware["serial_number"]), strings.ToLower(textValue(hardware["smbios_uuid"])),
		textValue(hardware["chassis_type"]), textValue(hardware["cpu_model"]),
		textValue(hardware["cpu_vendor"]), textValue(data["architecture"]),
		integerValue(hardware["physical_cores"]), integerValue(hardware["logical_processors"]),
		integerValue(memory["total_bytes"]), textValue(hardware["bios_version"]),
		textValue(hardware["bios_release_date"]), integerValue(root["total_bytes"]),
		integerValue(root["free_bytes"]), integerValue(root["available_bytes"]),
		textValue(data["last_boot"]), floatValue(data["uptime_seconds"]), textValue(data["timezone"]),
		textValue(data["agent_version"]), observedAt,
	}
	_, err := tx.ExecContext(ctx, `UPDATE devices SET
		hostname=COALESCE(NULLIF(?,''),hostname), fqdn=COALESCE(NULLIF(?,''),fqdn),
		os_family=COALESCE(NULLIF(?,''),os_family), os_version=COALESCE(NULLIF(?,''),os_version),
		os_architecture=COALESCE(NULLIF(?,''),os_architecture), os_build=COALESCE(NULLIF(?,''),os_build),
		os_install_date=COALESCE(NULLIF(?,''),os_install_date),
		os_distribution=COALESCE(NULLIF(?,''),os_distribution),
		os_distribution_version=COALESCE(NULLIF(?,''),os_distribution_version),
		kernel_version=COALESCE(NULLIF(?,''),kernel_version),
		directory_type=COALESCE(NULLIF(?,''),directory_type),
		directory_domain=COALESCE(NULLIF(?,''),directory_domain),
		organizational_unit=COALESCE(NULLIF(?,''),organizational_unit),
		directory_site=COALESCE(NULLIF(?,''),directory_site),
		manufacturer=COALESCE(NULLIF(?,''),manufacturer), model=COALESCE(NULLIF(?,''),model),
		serial_number=COALESCE(NULLIF(?,''),serial_number),
		smbios_uuid=COALESCE(NULLIF(?,''),smbios_uuid),
		chassis_type=COALESCE(NULLIF(?,''),chassis_type),
		cpu_model=COALESCE(NULLIF(?,''),cpu_model), cpu_vendor=COALESCE(NULLIF(?,''),cpu_vendor),
		cpu_architecture=COALESCE(NULLIF(?,''),cpu_architecture),
		cpu_physical_cores=COALESCE(?,cpu_physical_cores),
		cpu_logical_processors=COALESCE(?,cpu_logical_processors),
		memory_total_bytes=COALESCE(?,memory_total_bytes),
		bios_version=COALESCE(NULLIF(?,''),bios_version),
		bios_release_date=COALESCE(NULLIF(?,''),bios_release_date),
		root_total_bytes=COALESCE(?,root_total_bytes), root_free_bytes=COALESCE(?,root_free_bytes),
		root_available_bytes=COALESCE(?,root_available_bytes),
		last_boot=COALESCE(NULLIF(?,''),last_boot), uptime_seconds=COALESCE(?,uptime_seconds),
		timezone=COALESCE(NULLIF(?,''),timezone), agent_version=COALESCE(NULLIF(?,''),agent_version),
		last_inventory_at=? WHERE id=?`, append(fields, deviceID)...)
	if err != nil { return err }
	if identityChanged {
		return s.recordDuplicateCandidates(ctx, tx, deviceID)
	}
	return nil
}

func (s *Server) applyServicesInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder:=json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err:=decoder.Decode(&data);err!=nil{return err}
	if strings.ToLower(textValue(data["collection_status"]))!="collected"{
		// Unavailable providers must not erase known service inventory.
		return nil
	}
	items,ok:=data["services"].([]any)
	if !ok{return errors.New("services must be an array")}
	if len(items)>20000{return errors.New("service inventory exceeds 20000 records")}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_services WHERE device_id=?",deviceID);err!=nil{return err}
	stmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_services(
		device_id,service_key,name,display_name,manager,load_state,active_state,sub_state,start_type,
		account_name,executable_path,process_id,description,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer stmt.Close()
	manager:=textValue(data["manager"])
	seen:=make(map[string]bool,len(items))
	for _,raw:=range items{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{key=textValue(item["name"])}
		if key==""{return errors.New("service key is required")}
		if seen[key]{return errors.New("duplicate service key")}
		seen[key]=true
		rowManager:=textValue(item["manager"])
		if rowManager==""{rowManager=manager}
		name:=textValue(item["name"])
		if name==""{name=key}
		activeState:=textValue(item["active_state"])
		status:=textValue(item["status"])
		if status==""{status=activeState}
		if _,err:=stmt.ExecContext(ctx,deviceID,key,name,textValue(item["display_name"]),rowManager,
			textValue(item["load_state"]),activeState,textValue(item["sub_state"]),textValue(item["start_type"]),
			textValue(item["account_name"]),textValue(item["executable_path"]),integerValue(item["process_id"]),
			textValue(item["description"]),status,observedAt);err!=nil{return err}
	}
	_,err=tx.ExecContext(ctx,"UPDATE devices SET last_inventory_at=? WHERE id=?",observedAt,deviceID)
	return err
}

func nullableInt(value sql.NullInt64) any {
	if !value.Valid { return nil }
	return value.Int64
}

func nullableBool(value sql.NullInt64) any {
	if !value.Valid { return nil }
	return value.Int64 != 0
}

func (s *Server) applyStorageInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil { return err }
	status := strings.ToLower(textValue(data["collection_status"]))
	if status != "collected" {
		// Unavailable/unsupported collection must not erase the last known inventory.
		return nil
	}
	disks, ok := data["disks"].([]any)
	if !ok { return errors.New("storage disks must be an array") }
	volumes, ok := data["volumes"].([]any)
	if !ok { return errors.New("storage volumes must be an array") }
	if len(disks) > 256 || len(volumes) > 10000 {
		return errors.New("storage inventory exceeds configured record limits")
	}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_storage_disks WHERE device_id=?",deviceID);err!=nil{return err}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM device_storage_volumes WHERE device_id=?",deviceID);err!=nil{return err}
	diskStmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_storage_disks(
		device_id,disk_key,name,model,manufacturer,serial_number,interface_type,capacity_bytes,
		logical_block_size,is_removable,is_rotational,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer diskStmt.Close()
	seenDisks:=make(map[string]bool,len(disks))
	for _,raw:=range disks{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{return errors.New("storage disk key is required")}
		if seenDisks[key]{return errors.New("duplicate storage disk key")}
		seenDisks[key]=true
		if _,err:=diskStmt.ExecContext(ctx,deviceID,key,textValue(item["name"]),textValue(item["model"]),
			textValue(item["manufacturer"]),textValue(item["serial_number"]),textValue(item["interface_type"]),
			integerValue(item["capacity_bytes"]),integerValue(item["logical_block_size"]),
			nullableBoolArgument(item["is_removable"]),nullableBoolArgument(item["is_rotational"]),
			textValue(item["status"]),observedAt);err!=nil{return err}
	}
	volumeStmt,err:=tx.PrepareContext(ctx,`INSERT INTO device_storage_volumes(
		device_id,volume_key,name,parent_key,device,filesystem,mount_point,volume_label,
		capacity_bytes,free_bytes,available_bytes,used_bytes,block_size,is_read_only,status,observed_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err!=nil{return err}
	defer volumeStmt.Close()
	seenVolumes:=make(map[string]bool,len(volumes))
	for _,raw:=range volumes{
		item:=mapValue(raw)
		key:=textValue(item["key"])
		if key==""{return errors.New("storage volume key is required")}
		if seenVolumes[key]{return errors.New("duplicate storage volume key")}
		seenVolumes[key]=true
		if _,err:=volumeStmt.ExecContext(ctx,deviceID,key,textValue(item["name"]),textValue(item["parent_key"]),
			textValue(item["device"]),textValue(item["filesystem"]),textValue(item["mount_point"]),
			textValue(item["volume_label"]),integerValue(item["capacity_bytes"]),integerValue(item["free_bytes"]),
			integerValue(item["available_bytes"]),integerValue(item["used_bytes"]),integerValue(item["block_size"]),
			nullableBoolArgument(item["is_read_only"]),textValue(item["status"]),observedAt);err!=nil{return err}
	}
	_,err=tx.ExecContext(ctx,"UPDATE devices SET last_inventory_at=? WHERE id=?",observedAt,deviceID)
	return err
}

func nullableBoolArgument(value any) any {
	if value==nil{return nil}
	return boolInt(value)
}

func boolInt(value any) int {
	switch v := value.(type) {
	case bool:
		if v { return 1 }
	case string:
		if strings.EqualFold(strings.TrimSpace(v), "true") || strings.EqualFold(strings.TrimSpace(v), "enabled") { return 1 }
	case float64:
		if v != 0 { return 1 }
	case int:
		if v != 0 { return 1 }
	}
	return 0
}

func (s *Server) applyNetworkInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var data map[string]any
	if err := json.Unmarshal(payload, &data); err != nil { return err }
	dnsRaw, _ := json.Marshal(data["dns_servers"])
	dns := string(dnsRaw)
	if data["dns_servers"] == nil { dns = "[]" }
	if _, err := tx.ExecContext(ctx, "DELETE FROM device_network_interfaces WHERE device_id=?", deviceID); err != nil { return err }
	dhcpByName := map[string]map[string]any{}
	dhcpByIndex := map[string]map[string]any{}
	if dhcpRows, ok := data["dhcp_interfaces"].([]any); ok {
		for _, raw := range dhcpRows {
			item := mapValue(raw)
			if name := textValue(item["name"]); name != "" { dhcpByName[name] = item }
			if index := textValue(item["interface_index"]); index != "" { dhcpByIndex[index] = item }
		}
	}
	interfaces, _ := data["interfaces"].([]any)
	localIP, macAddress, connectionType := "", "", ""
	for index, raw := range interfaces {
		item := mapValue(raw)
		name := textValue(item["name"])
		key := textValue(item["index"])
		if key == "" { key = name }
		if key == "" { key = strconv.Itoa(index) }
		dhcp := dhcpByName[name]
		if dhcp == nil { dhcp = dhcpByIndex[key] }
		dhcpEnabled, dhcpServer, dhcpLease, dhcpExpiryEstimated := 0, "", "", 0
		if dhcp != nil {
			dhcpEnabled = boolInt(dhcp["dhcp_enabled"])
			dhcpServer = textValue(dhcp["dhcp_server"])
			dhcpLease = textValue(dhcp["dhcp_lease_expires"])
			dhcpExpiryEstimated = boolInt(dhcp["dhcp_lease_expiry_estimated"])
		}
		addresses := item["addresses"]
		addressJSON, _ := json.Marshal(addresses)
		mtu := integerValue(item["mtu"])
		if _, err := tx.ExecContext(ctx, `INSERT INTO device_network_interfaces(
			device_id,interface_key,name,mac_address,connection_type,state,addresses_json,
			dhcp_enabled,dhcp_server,dhcp_lease_expires,dhcp_lease_expiry_estimated,mtu,observed_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, deviceID,key,name,textValue(item["mac_address"]),
			textValue(item["connection_type"]),textValue(item["status"]),string(addressJSON),
			dhcpEnabled,dhcpServer,dhcpLease,dhcpExpiryEstimated,mtu,observedAt); err != nil { return err }
		if macAddress == "" && textValue(item["mac_address"]) != "" { macAddress = textValue(item["mac_address"]) }
		if connectionType == "" && textValue(item["status"]) == "up" { connectionType = textValue(item["connection_type"]) }
		if localIP == "" {
			if addrList, ok := addresses.([]any); ok {
				for _, candidate := range addrList {
					value := strings.Split(textValue(candidate), "/")[0]
					ip := net.ParseIP(value)
					if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
						localIP = value
						break
					}
				}
			}
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE devices SET local_ip=COALESCE(NULLIF(?,''),local_ip),
		mac_address=COALESCE(NULLIF(?,''),mac_address),
		default_gateway=COALESCE(NULLIF(?,''),default_gateway),
		dns_servers_json=?, connection_type=COALESCE(NULLIF(?,''),connection_type),
		last_inventory_at=? WHERE id=?`,
		localIP, macAddress, textValue(data["default_gateway"]), dns, connectionType, observedAt, deviceID)
	return err
}

func (s *Server) applySoftwareInventory(ctx context.Context, tx *sql.Tx, deviceID string, payload []byte, observedAt string) error {
	var items []map[string]any
	if err := json.Unmarshal(payload, &items); err != nil { return err }
	if len(items) > 100000 { return errors.New("software inventory exceeds 100000 records") }
	statement, err := tx.PrepareContext(ctx, `INSERT INTO installed_software(
		device_id,name,name_normalized,version,publisher,package_manager,first_seen_at,last_seen_at
	) VALUES (?,?,?,?,?,?,?,?)
	ON CONFLICT(device_id,name_normalized,version,package_manager) DO UPDATE SET
		publisher=excluded.publisher,last_seen_at=excluded.last_seen_at`)
	if err != nil { return err }
	defer statement.Close()
	for _, item := range items {
		name := textValue(item["name"])
		if name == "" { continue }
		version := textValue(item["version"])
		if _, err := statement.ExecContext(ctx, deviceID, name, strings.ToLower(name), version,
			textValue(item["publisher"]), textValue(item["package_manager"]), observedAt, observedAt); err != nil { return err }
	}
	if _,err:=tx.ExecContext(ctx,"DELETE FROM installed_software WHERE device_id=? AND last_seen_at<?",deviceID,observedAt);err!=nil { return err }
	_, err = tx.ExecContext(ctx, "UPDATE devices SET last_inventory_at=? WHERE id=?", observedAt, deviceID)
	return err
}

func normalizeIdentity(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.NewReplacer("-", "", "{", "", "}", "", " ", "").Replace(value)
}

func usableIdentity(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "unknown", "none", "not specified", "default string",
		"to be filled by o.e.m.", "to be filled by oem", "system serial number",
		"serial number", "n/a", "na", "0":
		return ""
	default:
		return value
	}
}

func (s *Server) recordDuplicateCandidates(ctx context.Context, tx *sql.Tx, deviceID string) error {
	var serial, uuidValue, manufacturer, model string
	if err := tx.QueryRowContext(ctx, "SELECT serial_number,smbios_uuid,manufacturer,model FROM devices WHERE id=?", deviceID).
		Scan(&serial,&uuidValue,&manufacturer,&model); err != nil { return err }
	serial = usableIdentity(serial)
	uuidValue = normalizeIdentity(usableIdentity(uuidValue))
	if strings.Trim(uuidValue,"0") == "" || strings.Trim(uuidValue,"f") == "" { uuidValue = "" }
	manufacturer, model = usableIdentity(manufacturer), usableIdentity(model)
	if uuidValue == "" && (serial == "" || manufacturer == "" || model == "") { return nil }
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO device_duplicate_candidates(device_id,candidate_device_id,matched_on,confidence)
		SELECT ?,id,
		CASE WHEN ?<>'' AND lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ',''))=? THEN 'smbios_uuid'
		ELSE 'serial_manufacturer_model' END,
		'high'
		FROM devices
		WHERE id<>? AND merged_into IS NULL AND status<>'merged'
		AND ((?<>'' AND lower(replace(replace(replace(replace(smbios_uuid,'-',''),'{',''),'}',''),' ',''))=?)
		OR (?<>'' AND ?<>'' AND ?<>'' AND serial_number=? COLLATE NOCASE AND manufacturer=? COLLATE NOCASE AND model=? COLLATE NOCASE))`,
		deviceID,uuidValue,uuidValue,deviceID,uuidValue,uuidValue,serial,manufacturer,model,serial,manufacturer,model)
	return err
}

var groupFields = map[string]bool{
	"hostname":true,"fqdn":true,"os_family":true,"os_version":true,"os_distribution":true,
	"os_distribution_version":true,"os_architecture":true,"directory_type":true,
	"directory_domain":true,"organizational_unit":true,"directory_site":true,
	"manufacturer":true,"model":true,"serial_number":true,"chassis_type":true,
	"agent_version":true,"timezone":true,"cpu_model":true,"cpu_vendor":true,
}

func validGroupRules(rules []groupRule) bool {
	if len(rules)==0 || len(rules)>20 { return false }
	for _, rule := range rules {
		if !groupFields[rule.Field] || rule.Value=="" || len(rule.Value)>512 { return false }
		switch rule.Operator { case "eq","ne","contains","starts_with","ends_with": default: return false }
	}
	return true
}

func compileGroupRules(operator string, rules []groupRule) (string, []any, error) {
	if (operator!="all" && operator!="any") || !validGroupRules(rules) {
		return "",nil,errors.New("invalid dynamic group rules")
	}
	joiner:=" AND "
	if operator=="any" { joiner=" OR " }
	parts:=make([]string,0,len(rules))
	args:=[]any{}
	for _,rule:=range rules {
		column:=rule.Field
		switch rule.Operator {
		case "eq": parts=append(parts,"lower("+column+")=lower(?)");args=append(args,rule.Value)
		case "ne": parts=append(parts,"lower("+column+")<>lower(?)");args=append(args,rule.Value)
		case "contains": parts=append(parts,"instr(lower("+column+"),lower(?))>0");args=append(args,rule.Value)
		case "starts_with": parts=append(parts,"substr(lower("+column+"),1,length(?))=lower(?)");args=append(args,rule.Value,rule.Value)
		case "ends_with": parts=append(parts,"substr(lower("+column+"),-length(?))=lower(?)");args=append(args,rule.Value,rule.Value)
		default: return "",nil,errors.New("unsupported group rule operator")
		}
	}
	return "("+strings.Join(parts,joiner)+")",args,nil
}

func (s *Server) refreshOneDynamicMembership(ctx context.Context, tx *sql.Tx, groupID int64, operator string, rules []groupRule, deviceID string) error {
	where,args,err:=compileGroupRules(operator,rules)
	if err!=nil { return err }
	insertArgs:=append([]any{groupID,deviceID},args...)
	_,err=tx.ExecContext(ctx,"INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by) "+
		"SELECT ?,id,'dynamic' FROM devices WHERE merged_into IS NULL AND id=? AND "+where,insertArgs...)
	if err!=nil { return err }
	deleteArgs:=append([]any{groupID,deviceID},args...)
	_,err=tx.ExecContext(ctx,"DELETE FROM device_group_memberships WHERE group_id=? AND device_id=? AND NOT ("+where+")",deleteArgs...)
	return err
}

func (s *Server) refreshAllDynamicMemberships(ctx context.Context, tx *sql.Tx, groupID int64, operator string, rules []groupRule) error {
	where,args,err:=compileGroupRules(operator,rules)
	if err!=nil { return err }
	insertArgs:=append([]any{groupID},args...)
	_,err=tx.ExecContext(ctx,"INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by) "+
		"SELECT ?,id,'dynamic' FROM devices WHERE merged_into IS NULL AND "+where,insertArgs...)
	return err
}

func (s *Server) refreshDynamicMemberships(ctx context.Context, tx *sql.Tx, deviceID string) error {
	rows,err:=tx.QueryContext(ctx,"SELECT id,match_operator,rules_json FROM machine_groups WHERE group_type='dynamic'")
	if err!=nil { return err }
	type group struct { id int64; operator string; rules []groupRule }
	groups:=[]group{}
	for rows.Next() {
		var item group
		var raw string
		if err:=rows.Scan(&item.id,&item.operator,&raw);err!=nil { rows.Close();return err }
		if err:=json.Unmarshal([]byte(raw),&item.rules);err!=nil { rows.Close();return err }
		groups=append(groups,item)
	}
	if err:=rows.Err();err!=nil { rows.Close();return err }
	if err:=rows.Close();err!=nil { return err }
	for _,item:=range groups {
		if err:=s.refreshOneDynamicMembership(ctx,tx,item.id,item.operator,item.rules,deviceID);err!=nil { return err }
	}
	return nil
}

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
		where = append(where, "(hostname LIKE ? ESCAPE '\\' OR fqdn LIKE ? ESCAPE '\\' OR os_family LIKE ? ESCAPE '\\' OR os_version LIKE ? ESCAPE '\\' OR os_distribution LIKE ? ESCAPE '\\' OR directory_domain LIKE ? ESCAPE '\\' OR organizational_unit LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern, pattern, pattern, pattern, pattern, pattern)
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

// deviceDetail returns typed device columns and the current categorized inventory.
// The internal API key hashes are never exposed.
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

// inventoryHistory returns append-only inventory observations. The cursor is the
// previous page's oldest snapshot ID; callers can filter the timeline by category.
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

func (s *Server) auditList(w http.ResponseWriter, r *http.Request) {
	page := 1
	pageSize := 50
	paginated := r.URL.Query().Has("page") || r.URL.Query().Has("page_size")
	if paginated {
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
			if err != nil || (value != 50 && value != 100 && value != 250) {
				write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "allowed": []int{50, 100, 250}})
				return
			}
			pageSize = value
		}
	} else if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			write(w, http.StatusBadRequest, response{"error": "invalid_limit", "max": 500})
			return
		}
		pageSize = value
	}

	where := []string{"1=1"}
	args := []any{}
	scope := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("scope")))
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
		{"target_type", "target_type", 40}, {"target_id", "target_id", 200},
		{"outcome", "outcome", 40},
	} {
		value := strings.TrimSpace(r.URL.Query().Get(filter.key))
		if len(value) > filter.max {
			write(w, http.StatusBadRequest, response{"error": "invalid_" + filter.key + "_filter"})
			return
		}
		if value != "" {
			where = append(where, filter.column+"=?")
			args = append(args, value)
		}
	}
	whereSQL := strings.Join(where, " AND ")
	var total int
	if paginated {
		if err := s.db.QueryRowContext(r.Context(), "SELECT count(*) FROM audit_log WHERE "+whereSQL, args...).Scan(&total); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "audit_read_failed"})
			return
		}
	} else {
		total = pageSize
	}

	query := `SELECT id,occurred_at,actor_type,actor_id,event_type,outcome,target_type,target_id,
		source_ip,user_agent,details_json FROM audit_log WHERE ` + whereSQL + " ORDER BY id DESC LIMIT ?"
	queryArgs := append(append([]any{}, args...), pageSize)
	if paginated {
		query += " OFFSET ?"
		queryArgs = append(queryArgs, (page-1)*pageSize)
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
	}
	write(w, http.StatusOK, result)
}

func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	rows,err:=s.db.QueryContext(r.Context(),`SELECT g.id,g.name,g.description,g.group_type,g.match_operator,g.rules_json,
		g.created_at,g.updated_at,count(m.device_id)
		FROM machine_groups g LEFT JOIN device_group_memberships m ON m.group_id=g.id
		GROUP BY g.id ORDER BY g.name COLLATE NOCASE`)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return }
	defer rows.Close()
	items:=[]map[string]any{}
	for rows.Next() {
		var id,count int64
		var name,description,kind,operator,rules,createdAt,updatedAt string
		if err:=rows.Scan(&id,&name,&description,&kind,&operator,&rules,&createdAt,&updatedAt,&count);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return
		}
		items=append(items,map[string]any{"id":id,"name":name,"description":description,"group_type":kind,
			"match_operator":operator,"rules":json.RawMessage(rules),"member_count":count,
			"created_at":createdAt,"updated_at":updatedAt})
	}
	if err:=rows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_read_failed"});return }
	write(w,http.StatusOK,response{"items":items,"count":len(items)})
}

func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Description string `json:"description"`
		Type string `json:"group_type"`
		Operator string `json:"match_operator"`
		Rules []groupRule `json:"rules"`
	}
	if !decode(w,r,&in) { return }
	in.Name=strings.TrimSpace(in.Name)
	in.Description=strings.TrimSpace(in.Description)
	if in.Name=="" || len(in.Name)>100 || len(in.Description)>500 ||
		(in.Type!="static" && in.Type!="dynamic") {
		write(w,http.StatusBadRequest,response{"error":"invalid_group"})
		return
	}
	if in.Operator=="" { in.Operator="all" }
	if in.Operator!="all" && in.Operator!="any" {
		write(w,http.StatusBadRequest,response{"error":"invalid_match_operator"})
		return
	}
	if in.Type=="dynamic" && !validGroupRules(in.Rules) {
		write(w,http.StatusBadRequest,response{"error":"invalid_group_rules","allowed_fields":sortedGroupFields()})
		return
	}
	if in.Type=="static" && len(in.Rules)>0 {
		write(w,http.StatusBadRequest,response{"error":"static_group_cannot_have_rules"})
		return
	}
	rules,_:=json.Marshal(in.Rules)
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	result,err:=tx.ExecContext(r.Context(),`INSERT INTO machine_groups(name,description,group_type,match_operator,rules_json)
		VALUES (?,?,?,?,?)`,in.Name,in.Description,in.Type,in.Operator,string(rules))
	if err!=nil { write(w,http.StatusConflict,response{"error":"group_name_conflict_or_create_failed"});return }
	id,err:=result.LastInsertId()
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_create_failed"});return }
	if in.Type=="dynamic" {
		if err:=s.refreshAllDynamicMemberships(r.Context(),tx,id,in.Operator,in.Rules);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_member_refresh_failed"});return
		}
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.created","success","group",strconv.FormatInt(id,10),map[string]any{"name":in.Name,"group_type":in.Type,"rules":in.Rules});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_commit_failed"});return }
	write(w,http.StatusCreated,response{"id":id,"name":in.Name,"group_type":in.Type})
}

func (s *Server) updateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := groupID(r)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_id"})
		return
	}
	var in struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		Type        string      `json:"group_type"`
		Operator    string      `json:"match_operator"`
		Rules       []groupRule `json:"rules"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || len(in.Name) > 100 || len(in.Description) > 500 ||
		(in.Type != "static" && in.Type != "dynamic") {
		write(w, http.StatusBadRequest, response{"error": "invalid_group"})
		return
	}
	if in.Operator == "" {
		in.Operator = "all"
	}
	if in.Operator != "all" && in.Operator != "any" {
		write(w, http.StatusBadRequest, response{"error": "invalid_match_operator"})
		return
	}
	if in.Type == "dynamic" && !validGroupRules(in.Rules) {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_rules", "allowed_fields": sortedGroupFields()})
		return
	}
	if in.Type == "static" && len(in.Rules) > 0 {
		write(w, http.StatusBadRequest, response{"error": "static_group_cannot_have_rules"})
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var currentType string
	if err := tx.QueryRowContext(r.Context(), "SELECT group_type FROM machine_groups WHERE id=?", id).Scan(&currentType); err != nil {
		write(w, http.StatusNotFound, response{"error": "group_not_found"})
		return
	}
	if currentType != in.Type {
		write(w, http.StatusConflict, response{"error": "group_type_is_immutable"})
		return
	}
	rules, _ := json.Marshal(in.Rules)
	if _, err := tx.ExecContext(r.Context(), `UPDATE machine_groups
		SET name=?, description=?, match_operator=?, rules_json=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=?`, in.Name, in.Description, in.Operator, string(rules), id); err != nil {
		write(w, http.StatusConflict, response{"error": "group_name_conflict_or_update_failed"})
		return
	}
	if in.Type == "dynamic" {
		if _, err := tx.ExecContext(r.Context(), "DELETE FROM device_group_memberships WHERE group_id=?", id); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "group_membership_reset_failed"})
			return
		}
		if err := s.refreshAllDynamicMemberships(r.Context(), tx, id, in.Operator, in.Rules); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "group_member_refresh_failed"})
			return
		}
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "group.updated", "success", "group", strconv.FormatInt(id, 10),
		map[string]any{"name": in.Name, "group_type": in.Type, "rules": in.Rules}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_update_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"id": id, "name": in.Name, "group_type": in.Type, "status": "updated"})
}

func (s *Server) deleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := groupID(r)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_group_id"})
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "database_error"})
		return
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRowContext(r.Context(), "SELECT name FROM machine_groups WHERE id=?", id).Scan(&name); err != nil {
		write(w, http.StatusNotFound, response{"error": "group_not_found"})
		return
	}
	if _, err := tx.ExecContext(r.Context(), "DELETE FROM machine_groups WHERE id=?", id); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_delete_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", sessionUserID(r, s.db), "group.deleted", "success", "group", strconv.FormatInt(id, 10),
		map[string]any{"name": name}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "audit_write_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "group_delete_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"id": id, "status": "deleted"})
}

func sortedGroupFields() []string {
	fields:=make([]string,0,len(groupFields))
	for field:=range groupFields { fields=append(fields,field) }
	sort.Strings(fields)
	return fields
}

func groupID(r *http.Request) (int64,error) {
	id,err:=strconv.ParseInt(r.PathValue("id"),10,64)
	if err!=nil || id<1 { return 0,errors.New("invalid group id") }
	return id,nil
}

func (s *Server) groupMembers(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	rows,err:=s.db.QueryContext(r.Context(),`SELECT d.database_id,d.id,d.hostname,d.os_family,d.os_version,d.os_distribution,
		d.directory_domain,d.organizational_unit,d.status
		FROM device_group_memberships m JOIN devices d ON d.id=m.device_id
		WHERE m.group_id=? AND d.merged_into IS NULL ORDER BY d.hostname COLLATE NOCASE`,id)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return }
	defer rows.Close()
	items:=[]map[string]any{}
	for rows.Next() {
		var databaseID sql.NullInt64
		var deviceID,hostname,osFamily,osVersion,distribution,domain,ou,status string
		if err:=rows.Scan(&databaseID,&deviceID,&hostname,&osFamily,&osVersion,&distribution,&domain,&ou,&status);err!=nil {
			write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return
		}
		items=append(items,map[string]any{"database_id":databaseID.Int64,"id":deviceID,"hostname":hostname,
			"os_family":osFamily,"os_version":osVersion,"os_distribution":distribution,
			"directory_domain":domain,"organizational_unit":ou,"status":status})
	}
	if err:=rows.Err();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_members_read_failed"});return }
	write(w,http.StatusOK,response{"items":items,"count":len(items)})
}

func (s *Server) addGroupMembers(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	var kind string
	if err:=s.db.QueryRowContext(r.Context(),"SELECT group_type FROM machine_groups WHERE id=?",id).Scan(&kind);err!=nil {
		write(w,http.StatusNotFound,response{"error":"group_not_found"});return
	}
	if kind!="static" { write(w,http.StatusBadRequest,response{"error":"dynamic_group_members_are_rule_managed"});return }
	var in struct { DeviceIDs []string `json:"device_ids"` }
	if !decode(w,r,&in) { return }
	if len(in.DeviceIDs)==0 || len(in.DeviceIDs)>1000 {
		write(w,http.StatusBadRequest,response{"error":"invalid_device_ids","max":1000});return
	}
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	added:=0
	for _,deviceID:=range in.DeviceIDs {
		result,err:=tx.ExecContext(r.Context(),`INSERT OR IGNORE INTO device_group_memberships(group_id,device_id,added_by)
			SELECT ?,id,'configured-admin' FROM devices WHERE id=? AND merged_into IS NULL`,id,deviceID)
		if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_write_failed"});return }
		count,_:=result.RowsAffected();added+=int(count)
	}
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.members.added","success","group",strconv.FormatInt(id,10),map[string]any{"requested":len(in.DeviceIDs),"added":added});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_commit_failed"});return }
	write(w,http.StatusOK,response{"added":added})
}

func (s *Server) removeGroupMember(w http.ResponseWriter, r *http.Request) {
	id,err:=groupID(r)
	if err!=nil { write(w,http.StatusBadRequest,response{"error":"invalid_group_id"});return }
	deviceID:=r.PathValue("deviceID")
	var kind string
	if err:=s.db.QueryRowContext(r.Context(),"SELECT group_type FROM machine_groups WHERE id=?",id).Scan(&kind);err!=nil {
		write(w,http.StatusNotFound,response{"error":"group_not_found"});return
	}
	if kind!="static" { write(w,http.StatusBadRequest,response{"error":"dynamic_group_members_are_rule_managed"});return }
	tx,err:=s.db.BeginTx(r.Context(),nil)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"database_error"});return }
	defer tx.Rollback()
	result,err:=tx.ExecContext(r.Context(),"DELETE FROM device_group_memberships WHERE group_id=? AND device_id=?",id,deviceID)
	if err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_write_failed"});return }
	count,_:=result.RowsAffected()
	if err:=auditEvent(r.Context(),tx,r,"user",sessionUserID(r,s.db),"group.member.removed","success","device",deviceID,map[string]any{"group_id":id});err!=nil {
		write(w,http.StatusInternalServerError,response{"error":"audit_write_failed"});return
	}
	if err:=tx.Commit();err!=nil { write(w,http.StatusInternalServerError,response{"error":"group_membership_commit_failed"});return }
	write(w,http.StatusOK,response{"removed":count>0})
}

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
		case 4,5: args=[]any{in.CanonicalDeviceID,sourceID}
		case 6: args=[]any{sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,sourceID,in.CanonicalDeviceID}
		case 7,8,9,10,11,12: args=[]any{sourceID}
		case 13: args=[]any{in.CanonicalDeviceID,in.CanonicalDeviceID,sourceID}
		case 14: args=[]any{sourceID,in.CanonicalDeviceID}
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
	allowed := map[string]bool{
		"inventory.refresh": true, "patch.scan": true, "patch.install": true,
		"software.install": true, "software.uninstall": true, "configuration.apply": true,
		"service.control": true, "device.reboot": true, "device.shutdown": true, "agent.update": true,
	}
	if !allowed[in.Action] || len(in.DeviceIDs) > 10000 || len(in.GroupIDs) > 500 ||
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
	if _, err = tx.ExecContext(r.Context(), "INSERT INTO jobs(id, action, payload) VALUES (?, ?, ?)", id, in.Action, string(payload)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_create_failed"})
		return
	}
	for _, deviceID := range in.DeviceIDs {
		if _, err = tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO job_targets(job_id, device_id)
			SELECT ?, id FROM devices WHERE id = ? AND status = 'approved' AND merged_into IS NULL`, id, deviceID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_target_failed"})
			return
		}
	}
	seenGroups := make(map[int64]bool, len(in.GroupIDs))
	for _, groupID := range in.GroupIDs {
		if groupID < 1 || seenGroups[groupID] {
			write(w, http.StatusBadRequest, response{"error": "invalid_group_ids"})
			return
		}
		seenGroups[groupID] = true
		var groupName string
		if err := tx.QueryRowContext(r.Context(), "SELECT name FROM machine_groups WHERE id=?", groupID).Scan(&groupName); err != nil {
			write(w, http.StatusBadRequest, response{"error": "group_not_found", "group_id": groupID})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO job_group_targets(job_id,group_id,group_name) VALUES(?,?,?)`, id, groupID, groupName); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_group_target_failed"})
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO job_targets(job_id,device_id)
			SELECT ?, d.id FROM device_group_memberships m
			JOIN devices d ON d.id=m.device_id
			WHERE m.group_id=? AND d.status='approved' AND d.merged_into IS NULL`, id, groupID); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "job_group_expansion_failed"})
			return
		}
	}
	var count int
	if err = tx.QueryRowContext(r.Context(), "SELECT count(*) FROM job_targets WHERE job_id = ?", id).Scan(&count); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_target_count_failed"})
		return
	}
	if count == 0 {
		write(w, http.StatusBadRequest, response{"error": "no_approved_targets"})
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
	write(w, http.StatusAccepted, response{"job_id": id, "status": "queued", "target_count": count, "group_count": len(seenGroups)})
}

func (s *Server) nextJob(w http.ResponseWriter, r *http.Request) {
	const receiveLeaseMinutes = 10
	deviceID := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_failed"})
		return
	}
	defer tx.Rollback()

	// A delivery that was claimed but never completed is returned to the queue
	// when this endpoint checks in again after the receive lease expires. Scope
	// recovery to this device so an ordinary poll does not scan the whole fleet.
	recovered, err := tx.ExecContext(r.Context(), `UPDATE job_targets
		SET status = 'queued', claim_id = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE device_id = ? AND status = 'received'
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

	var jobID string
	var attempt int
	claimID := uuid()
	// Each delivery attempt receives a unique claim ID. A response from a timed-out
	// attempt cannot overwrite the outcome of a later reclaimed attempt.
	err = tx.QueryRowContext(r.Context(), `UPDATE job_targets
		SET status = 'received', claim_id = ?, attempt_count = attempt_count + 1,
			updated_at = CURRENT_TIMESTAMP
		WHERE rowid = (
			SELECT t.rowid FROM job_targets t
			JOIN jobs j ON j.id = t.job_id
			WHERE t.device_id = ? AND t.status = 'queued' AND j.status IN ('queued', 'running')
			ORDER BY j.created_at LIMIT 1
		)
		AND status = 'queued'
		RETURNING job_id, attempt_count`, claimID, deviceID).Scan(&jobID, &attempt)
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
	var action string
	var payload []byte
	if err := tx.QueryRowContext(r.Context(), "SELECT action, payload FROM jobs WHERE id = ?", jobID).Scan(&action, &payload); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_load_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_claim_commit_failed"})
		return
	}
	write(w, http.StatusOK, response{"job": map[string]any{"id": jobID, "action": action, "payload": json.RawMessage(payload), "claim_id": claimID, "attempt": attempt}})
}


func (s *Server) jobClaimResolution(w http.ResponseWriter, r *http.Request) {
	deviceID, jobID, claimID := r.PathValue("id"), r.PathValue("job"), r.PathValue("claim")
	if len(claimID) != 36 || strings.TrimSpace(claimID) != claimID {
		write(w, http.StatusBadRequest, response{"error": "invalid_claim_id"})
		return
	}
	var targetStatus, currentClaim string
	if err := s.db.QueryRowContext(r.Context(), `SELECT status,COALESCE(claim_id,'')
		FROM job_targets WHERE job_id=? AND device_id=?`, jobID, deviceID).
		Scan(&targetStatus, &currentClaim); err != nil {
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

	journalAction := "retain"
	switch {
	case alertStatus == "resolved" && (resolution == "retry" || resolution == "mark_indeterminate"):
		// An administrator explicitly resolved this exact claim. The audit row
		// for that decision is the authorization for the agent to retire only
		// this stale local journal; it is never authorization to replay it.
		journalAction = "retire"
	case currentClaim != claimID && (targetStatus == "queued" || targetStatus == "received"):
		// An unstarted received delivery can be reclaimed after its receive
		// lease expires. The agent's received/starting phase is the only phase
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
	allowed := map[string]bool{"started": true, "succeeded": true, "failed": true, "cancelled": true}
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
	_, err = tx.ExecContext(r.Context(), `UPDATE jobs SET status = CASE
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status IN ('queued', 'received', 'running')) THEN
			CASE WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status = 'running') THEN 'running' ELSE 'queued' END
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id = ? AND status IN ('failed', 'cancelled', 'indeterminate')) THEN 'completed_with_errors'
		ELSE 'completed' END WHERE id = ?`,
		r.PathValue("job"), r.PathValue("job"), r.PathValue("job"), r.PathValue("job"))
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "job_aggregation_failed"})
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

func (s *Server) jobStaleCutoffModifier() string {
	grace := s.jobStaleDuration()
	if grace < time.Minute {
		grace = 180 * time.Second
	}
	return fmt.Sprintf("-%d seconds", int(grace.Seconds()))
}


func safeJobRetry(action string, payload []byte) (bool, string) {
	switch action {
	case "inventory.refresh":
		return true, "Read-only inventory collection can be repeated after the previous execution is confirmed stopped."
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
		WHEN EXISTS (SELECT 1 FROM job_targets WHERE job_id=? AND status IN ('failed','cancelled','indeterminate')) THEN 'completed_with_errors'
		ELSE 'completed' END WHERE id=?`, jobID,jobID,jobID,jobID); err != nil {
		write(w, http.StatusInternalServerError, response{"error":"job_aggregation_failed"})
		return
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

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	var action, status string
	if err := s.db.QueryRowContext(r.Context(), "SELECT action, status FROM jobs WHERE id = ?", r.PathValue("id")).Scan(&action, &status); err != nil {
		write(w, http.StatusNotFound, response{"error": "job_not_found"})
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
		items = append(items, map[string]any{"device_id": deviceID, "status": state, "updated_at": updatedAt, "heartbeat_state": heartbeatState, "error": message.String})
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
	write(w, http.StatusOK, response{"job_id": r.PathValue("id"), "action": action, "status": status, "groups": groups, "executions": items})
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_json"})
		return false
	}
	return true
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func bearer(r *http.Request, expected string) bool {
	header := r.Header.Get("Authorization")
	return strings.HasPrefix(header, "Bearer ") && constantString(strings.TrimPrefix(header, "Bearer "), expected)
}

func token(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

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

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func constantHashMatch(expected, provided string) bool {
	return constantString(expected, hash(provided))
}

func randomToken() string {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buffer)
}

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

func str(value any) string {
	text, _ := value.(string)
	return text
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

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
			connectSources += " http://" + host + " https://" + host
		}
		policy := "default-src 'self'; script-src 'self'; style-src 'self'; connect-src " + connectSources + "; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
		w.Header().Set("Content-Security-Policy", policy)
		next.ServeHTTP(w, r)
	})
}
