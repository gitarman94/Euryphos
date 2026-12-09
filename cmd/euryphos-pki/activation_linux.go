//go:build linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

const (
	euryphosEnvironmentFile = "/etc/euryphos/euryphos.env"
	euryphosSystemctlPath   = "/usr/bin/systemctl"
)

type masterHTTPSSettings struct {
	ServerName   string
	Listen       string
	ProbeAddress string
}

type masterLeafActivationRuntime interface {
	Settings(identity pki.Identity) (masterHTTPSSettings, error)
	RestartService(ctx context.Context) error
	HealthCheck(ctx context.Context, settings masterHTTPSSettings, trustPEM []byte, expectedFingerprint string) error
}

type systemdMasterLeafActivationRuntime struct {
	environmentFile string
	systemctlPath   string
}

// newSystemdMasterLeafActivationRuntime creates the systemd runtime used for Master leaf activation.
func newSystemdMasterLeafActivationRuntime() *systemdMasterLeafActivationRuntime {
	return &systemdMasterLeafActivationRuntime{
		environmentFile: euryphosEnvironmentFile,
		systemctlPath:   euryphosSystemctlPath,
	}
}

// Settings returns the service settings required for leaf activation.
func (r *systemdMasterLeafActivationRuntime) Settings(identity pki.Identity) (masterHTTPSSettings, error) {
	var settings masterHTTPSSettings
	if r == nil || r.environmentFile == "" {
		return settings, errors.New("Master HTTPS runtime configuration is unavailable")
	}
	data, err := readRootEnvironmentFile(r.environmentFile)
	if err != nil {
		return settings, err
	}
	values, err := parseMasterEnvironment(data)
	if err != nil {
		return settings, err
	}
	if values["EURYPHOS_HTTPS_ENABLED"] != "true" {
		return settings, errors.New("certificate activation is blocked because EURYPHOS_HTTPS_ENABLED is not true")
	}
	settings.ServerName = values["EURYPHOS_HTTPS_SERVER_NAME"]
	if settings.ServerName == "" || !identityContainsServerName(identity, settings.ServerName) {
		return masterHTTPSSettings{}, errors.New("configured HTTPS server name does not exactly match a DNS or IP SAN on the approved Master identity")
	}
	settings.Listen = values["EURYPHOS_HTTPS_LISTEN"]
	if settings.Listen == "" {
		settings.Listen = ":443"
	}
	probe, err := localHTTPSProbeAddress(settings.Listen)
	if err != nil {
		return masterHTTPSSettings{}, err
	}
	settings.ProbeAddress = probe
	return settings, nil
}

// readRootEnvironmentFile reads the protected root environment file.
func readRootEnvironmentFile(path string) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open Euryphos environment file without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 ||
		stat.Mode&0022 != 0 || stat.Size < 1 || stat.Size > 64<<10 {
		_ = unix.Close(fd)
		return nil, errors.New("Euryphos environment file must be a bounded root-owned regular file and not group/world writable")
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = unix.Close(fd)
		return nil, errors.New("open Euryphos environment file")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > 64<<10 {
		return nil, errors.New("Euryphos environment file is empty or exceeds 64 KiB")
	}
	return data, nil
}

// parseMasterEnvironment parses the Master service environment settings.
func parseMasterEnvironment(data []byte) (map[string]string, error) {
	const (
		enabledName = "EURYPHOS_HTTPS_ENABLED"
		serverName  = "EURYPHOS_HTTPS_SERVER_NAME"
		listenName  = "EURYPHOS_HTTPS_LISTEN"
	)
	wanted := map[string]bool{enabledName: true, serverName: true, listenName: true}
	values := make(map[string]string, len(wanted))
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 1024), 64<<10)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		if !found {
			return nil, fmt.Errorf("invalid Euryphos environment line %d", lineNumber)
		}
		name = strings.TrimSpace(name)
		if !wanted[name] {
			continue
		}
		if _, duplicate := values[name]; duplicate {
			return nil, fmt.Errorf("duplicate %s entry in Euryphos environment", name)
		}
		value = strings.TrimSpace(value)
		if value == "" {
			values[name] = ""
			continue
		}
		if value[0] == '"' || value[0] == '\'' {
			quote := value[0]
			if len(value) < 2 || value[len(value)-1] != quote {
				return nil, fmt.Errorf("malformed quoted value for %s", name)
			}
			value = value[1 : len(value)-1]
		} else if strings.ContainsAny(value, "\"'") {
			return nil, fmt.Errorf("malformed unquoted value for %s", name)
		}
		values[name] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read Euryphos environment file: %w", err)
	}
	return values, nil
}

// identityContainsServerName checks whether a certificate identity contains the required server name.
func identityContainsServerName(identity pki.Identity, serverName string) bool {
	if strings.TrimSpace(serverName) != serverName || serverName == "" || strings.ContainsAny(serverName, " \t\r\n") {
		return false
	}
	for _, name := range identity.DNSNames {
		if name == serverName {
			return true
		}
	}
	for _, address := range identity.IPAddresses {
		if address == serverName {
			return true
		}
	}
	return false
}

// localHTTPSProbeAddress returns the local HTTPS address used for health verification.
func localHTTPSProbeAddress(listen string) (string, error) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("EURYPHOS_HTTPS_LISTEN must be a TCP host:port value: %w", err)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", errors.New("EURYPHOS_HTTPS_LISTEN has an invalid TCP port")
	}
	switch {
	case host == "", host == "0.0.0.0":
		host = "127.0.0.1"
	case host == "::":
		host = "::1"
	case host == "localhost":
		host = "127.0.0.1"
	default:
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return "", errors.New("activation health checks require EURYPHOS_HTTPS_LISTEN to use a wildcard or loopback address")
		}
	}
	return "https://" + net.JoinHostPort(host, port) + "/api/health", nil
}

// RestartService restarts the specified systemd service.
func (r *systemdMasterLeafActivationRuntime) RestartService(ctx context.Context) error {
	if r == nil || r.systemctlPath == "" {
		return errors.New("systemd restart runtime is unavailable")
	}
	check := exec.CommandContext(ctx, r.systemctlPath, "show", "--property=ExecStartPre", "--value", "euryphos.service")
	output, err := check.Output()
	if err != nil {
		return fmt.Errorf("verify certificate activation recovery hook in euryphos.service: %w", err)
	}
	if !bytes.Contains(output, []byte("euryphos-pki recover-master-activation")) {
		return errors.New("activation is blocked because the installed euryphos.service does not contain the Master activation recovery hook; update the unit before retrying")
	}
	command := exec.CommandContext(ctx, r.systemctlPath, "restart", "euryphos.service")
	output, err = command.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if len(detail) > 4096 {
			detail = detail[:4096]
		}
		return fmt.Errorf("restart euryphos.service: %w: %s", err, detail)
	}
	return nil
}

// HealthCheck checks whether the Master HTTPS service is healthy.
func (r *systemdMasterLeafActivationRuntime) HealthCheck(ctx context.Context, settings masterHTTPSSettings, trustPEM []byte, expectedFingerprint string) error {
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(trustPEM) {
		return errors.New("installed trust bundle could not be loaded for HTTPS health verification")
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    roots,
			ServerName: settings.ServerName,
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   4 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var lastErr error
	for attempt := 0; attempt < 15; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, settings.ProbeAddress, nil)
		if err != nil {
			return err
		}
		response, requestErr := client.Do(request)
		if requestErr == nil {
			if response.Body != nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 16<<10))
				_ = response.Body.Close()
			}
			if response.StatusCode == http.StatusOK && response.TLS != nil && len(response.TLS.PeerCertificates) > 0 {
				sum := sha256.Sum256(response.TLS.PeerCertificates[0].Raw)
				actual := strings.ToUpper(hex.EncodeToString(sum[:]))
				if actual == expectedFingerprint {
					return nil
				}
				lastErr = fmt.Errorf("HTTPS endpoint served certificate fingerprint %s instead of approved candidate %s", actual, expectedFingerprint)
			} else {
				lastErr = fmt.Errorf("HTTPS health endpoint returned status %d or no verified peer certificate", response.StatusCode)
			}
		} else {
			lastErr = requestErr
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("HTTPS health check deadline exceeded: %w", ctx.Err())
		case <-time.After(750 * time.Millisecond):
		}
	}
	return fmt.Errorf("Master HTTPS health check did not verify the approved certificate: %w", lastErr)
}

// runActivateRenewal activates an approved staged Master certificate renewal.
func runActivateRenewal(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki activate-renewal < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	result, err := activateLeafRenewal(store, request, time.Now().UTC(), newSystemdMasterLeafActivationRuntime())
	if err != nil {
		if !pki.ValidPendingLeafOperationID(request.OperationID) {
			return err
		}
		persisted, readErr := store.ReadPendingLeafActivation(request.OperationID)
		if readErr != nil {
			return err
		}
		result = persisted
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

// runRecoverMasterActivation recovers an interrupted Master certificate activation.
func runRecoverMasterActivation(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki recover-master-activation")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	return recoverMasterLeafActivation(store, time.Now().UTC())
}

// activateLeafRenewal activates the staged leaf certificate after verifying readiness.
func activateLeafRenewal(store *pki.ProtectedStore, request helperRequest, now time.Time, runtime masterLeafActivationRuntime) (pki.PendingLeafActivation, error) {
	var empty pki.PendingLeafActivation
	if store == nil || runtime == nil || !pki.ValidPendingLeafOperationID(request.OperationID) ||
		!validFingerprintText(request.ExpectedPreviousFingerprint) ||
		!validFingerprintText(request.ExpectedCandidateFingerprint) ||
		!validFingerprintText(request.ExpectedApprovalDigestSHA256) || now.IsZero() {
		return empty, errors.New("activation requires a valid operation ID, exact certificate fingerprints, approval digest and runtime")
	}
	material, err := store.ReadPendingLeaf(request.OperationID)
	if err != nil {
		return empty, fmt.Errorf("read approved pending renewal: %w", err)
	}
	defer zero(material.PrivateKeyPEM)
	identity := material.Record.Identity
	if identity.Purpose != pki.PurposeBrowserHTTPS || identity.Service != "master" {
		return empty, errors.New("activation is disabled for internal service identities until their service runtimes and health checks are implemented")
	}
	approval, err := store.ReadPendingLeafApproval(request.OperationID)
	if err != nil {
		return empty, fmt.Errorf("read target-side approval receipt: %w", err)
	}
	candidateChain, err := store.ReadPendingLeafCertificate(request.OperationID)
	if err != nil {
		return empty, err
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		return empty, err
	}
	candidate, err := pki.ValidateIdentityCertificate(candidateChain, material.PrivateKeyPEM, trust, identity, now)
	if err != nil {
		return empty, fmt.Errorf("revalidate approved candidate before activation: %w", err)
	}
	expectedDigest, err := renewalApprovalDigest(
		approval.OperationID, approval.Identity, approval.PreviousFingerprintSHA256,
		approval.CandidateFingerprintSHA256, approval.CandidateSerialNumber,
		approval.CandidateNotAfter, approval.ApprovedAt,
	)
	if err != nil || expectedDigest != approval.ApprovalDigestSHA256 {
		return empty, errors.New("target-side approval receipt digest is invalid")
	}
	if approval.OperationID != request.OperationID ||
		approval.PreviousFingerprintSHA256 != request.ExpectedPreviousFingerprint ||
		approval.CandidateFingerprintSHA256 != request.ExpectedCandidateFingerprint ||
		approval.ApprovalDigestSHA256 != request.ExpectedApprovalDigestSHA256 ||
		candidate.FingerprintSHA256 != request.ExpectedCandidateFingerprint ||
		approval.CandidateSerialNumber != candidate.SerialNumber ||
		!approval.CandidateNotAfter.Equal(candidate.NotAfter) ||
		!sameRenewalIdentity(approval.Identity, identity) {
		return empty, errors.New("activation request, approval receipt and candidate fingerprints do not agree")
	}
	activation, readErr := store.ReadPendingLeafActivation(request.OperationID)
	if readErr != nil {
		if !errors.Is(readErr, os.ErrNotExist) && !errors.Is(readErr, unix.ENOENT) {
			return empty, fmt.Errorf("read existing activation state: %w", readErr)
		}
		previous, preparedCandidate, prepareErr := store.PrepareMasterLeafActivation(request.OperationID, now)
		if prepareErr != nil {
			return empty, prepareErr
		}
		if previous.FingerprintSHA256 != request.ExpectedPreviousFingerprint ||
			preparedCandidate.FingerprintSHA256 != request.ExpectedCandidateFingerprint {
			return empty, errors.New("live identity or prepared candidate changed before activation")
		}
		activation = pki.PendingLeafActivation{
			Version: 1, OperationID: request.OperationID, Identity: identity,
			PreviousFingerprintSHA256: previous.FingerprintSHA256,
			CandidateFingerprintSHA256: preparedCandidate.FingerprintSHA256,
			ApprovalDigestSHA256: approval.ApprovalDigestSHA256,
			State: "prepared", CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
			Detail: "Approved candidate and previous Master identity validated; active files are unchanged.",
		}
		if err := store.StorePendingLeafActivation(request.OperationID, activation); err != nil {
			return empty, fmt.Errorf("persist activation intent before switching active files: %w", err)
		}
	} else if activation.OperationID != request.OperationID ||
		activation.PreviousFingerprintSHA256 != request.ExpectedPreviousFingerprint ||
		activation.CandidateFingerprintSHA256 != request.ExpectedCandidateFingerprint ||
		activation.ApprovalDigestSHA256 != request.ExpectedApprovalDigestSHA256 ||
		!sameRenewalIdentity(activation.Identity, identity) {
		return empty, errors.New("existing activation journal is bound to a different identity, candidate or approval receipt")
	}

	active, err := store.MasterLeafFingerprint(identity, now)
	if err != nil {
		return empty, fmt.Errorf("inspect current Master identity before activation: %w", err)
	}
	if activation.State == "active" {
		if active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("activation is recorded as complete but the live certificate no longer matches; manual inspection is required")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("previous Master certificate is no longer retained as recorded; manual inspection is required")
		}
		return activation, nil
	}
	if activation.State == "rolled_back" {
		if active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("rollback is recorded as complete but the previous Master certificate is not active")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("rolled-back candidate is no longer retained as recorded; manual inspection is required")
		}
		return activation, nil
	}
	if activation.State == "rollback_failed" {
		return activation, errors.New("previous certificate rollback could not be verified; manual recovery is required")
	}
	settings, err := runtime.Settings(identity)
	if err != nil {
		return empty, err
	}
	switch activation.State {
	case "rollback_restart_authorized":
		if active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("rollback restart is authorized but the previous Master certificate is not active")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("rollback restart is authorized but the candidate is not retained as expected")
		}
		restartContext, cancelRestart := context.WithTimeout(context.Background(), 90*time.Second)
		restartErr := runtime.RestartService(restartContext)
		cancelRestart()
		if restartErr != nil {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("resume previous-identity restart: %w", restartErr))
		}
		healthContext, cancelHealth := context.WithTimeout(context.Background(), 35*time.Second)
		healthErr := runtime.HealthCheck(healthContext, settings, trust, activation.PreviousFingerprintSHA256)
		cancelHealth()
		if healthErr != nil {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("previous-identity HTTPS health check failed: %w", healthErr))
		}
		current, readErr := store.ReadPendingLeafActivation(request.OperationID)
		if readErr != nil { return markLeafActivationRollbackFailed(store, activation, readErr) }
		if current.State == "rollback_restart_authorized" {
			current, err = updateLeafActivationRecord(store, current, "rolled_back", "Previous Master identity restarted and passed the HTTPS fingerprint health check.", time.Now().UTC())
			if err != nil { return markLeafActivationRollbackFailed(store, activation, err) }
		}
		return current, nil
	case "start_attempted":
		if active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("systemd recovery restored the previous identity before activation could be confirmed")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("the previous Master identity is not retained for rollback; manual inspection is required")
		}
		healthContext, cancelHealth := context.WithTimeout(context.Background(), 35*time.Second)
		healthErr := runtime.HealthCheck(healthContext, settings, trust, activation.CandidateFingerprintSHA256)
		cancelHealth()
		if healthErr == nil {
			updated, updateErr := updateLeafActivationRecord(store, activation, "active", "Candidate fingerprint was verified by the live Master HTTPS health endpoint.", time.Now().UTC())
			if updateErr != nil {
				return updated, updateErr
			}
			return updated, nil
		}
		return rollbackLeafActivation(store, activation, settings, trust, runtime, now, fmt.Errorf("candidate HTTPS health check failed: %w", healthErr))
	case "prepared":
		if active.FingerprintSHA256 == activation.PreviousFingerprintSHA256 {
			pending, pendingErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
			if pendingErr != nil || pending.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
				return empty, errors.New("prepared candidate directory does not match the approved fingerprint")
			}
			if err := store.ExchangeMasterLeafActivationDirectories(request.OperationID); err != nil {
				return empty, fmt.Errorf("atomically switch the approved Master identity: %w", err)
			}
			active, err = store.MasterLeafFingerprint(identity, now)
			if err != nil || active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
				return empty, errors.New("Master identity exchange completed but the active candidate fingerprint could not be verified; boot recovery will restore the previous identity")
			}
		} else if active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("active Master fingerprint matches neither side of the prepared activation")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("prepared activation does not retain the exact previous Master identity")
		}
		activation, err = updateLeafActivationRecord(store, activation, "switched", "The active Master key and certificate directory was atomically exchanged; previous files remain retained.", time.Now().UTC())
		if err != nil { return empty, err }
	case "switched", "restart_authorized":
		if active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return empty, errors.New("candidate is not the active Master identity; activation state requires manual inspection")
		}
		retained, retainedErr := store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now)
		if retainedErr != nil || retained.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return empty, errors.New("the previous Master identity is not retained for rollback; manual inspection is required")
		}
	default:
		return empty, fmt.Errorf("unsupported activation state %q", activation.State)
	}

	activation, err = updateLeafActivationRecord(store, activation, "restart_authorized", "The exact approved candidate is active on disk; the one permitted service start is authorized.", time.Now().UTC())
	if err != nil { return empty, err }
	restartContext, cancelRestart := context.WithTimeout(context.Background(), 90*time.Second)
	restartErr := runtime.RestartService(restartContext)
	cancelRestart()
	if restartErr != nil {
		return rollbackLeafActivation(store, activation, settings, trust, runtime, now, fmt.Errorf("restart Master HTTPS service: %w", restartErr))
	}
	activation, err = store.ReadPendingLeafActivation(request.OperationID)
	if err != nil {
		return empty, fmt.Errorf("read activation state after systemd start: %w", err)
	}
	if activation.State == "restart_authorized" {
		activation, err = updateLeafActivationRecord(store, activation, "start_attempted", "Systemd restart returned; the service-start recovery hook state was not advanced.", time.Now().UTC())
		if err != nil { return empty, err }
	}
	if activation.State == "rolled_back" {
		healthContext, cancelHealth := context.WithTimeout(context.Background(), 35*time.Second)
		healthErr := runtime.HealthCheck(healthContext, settings, trust, activation.PreviousFingerprintSHA256)
		cancelHealth()
		if healthErr != nil {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("previous Master identity was restored before the candidate could be activated, but its HTTPS health check failed: %w", healthErr))
		}
		return activation, nil
	}
	active, err = store.MasterLeafFingerprint(identity, time.Now().UTC())
	if err != nil || active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
		return rollbackLeafActivation(store, activation, settings, trust, runtime, now, errors.New("candidate fingerprint was not active after service restart"))
	}
	healthContext, cancelHealth := context.WithTimeout(context.Background(), 35*time.Second)
	healthErr := runtime.HealthCheck(healthContext, settings, trust, activation.CandidateFingerprintSHA256)
	cancelHealth()
	if healthErr != nil {
		return rollbackLeafActivation(store, activation, settings, trust, runtime, now, fmt.Errorf("candidate HTTPS health check failed: %w", healthErr))
	}
	activation, err = updateLeafActivationRecord(store, activation, "active", "Master HTTPS returned HTTP 200 with the exact approved certificate fingerprint; previous files remain retained for rollback.", time.Now().UTC())
	if err != nil { return activation, err }
	return activation, nil
}

// rollbackLeafActivation restores the previous leaf identity after failed activation.
func rollbackLeafActivation(store *pki.ProtectedStore, activation pki.PendingLeafActivation, settings masterHTTPSSettings, trust []byte, runtime masterLeafActivationRuntime, now time.Time, cause error) (pki.PendingLeafActivation, error) {
	current, readErr := store.ReadPendingLeafActivation(activation.OperationID)
	if readErr != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; read current activation state: %w", cause, readErr))
	}
	activation = current
	if activation.State == "rollback_failed" {
		return activation, fmt.Errorf("%v; previous certificate rollback is already marked unresolved", cause)
	}
	active, err := store.MasterLeafFingerprint(activation.Identity, time.Now().UTC())
	if err != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; cannot validate current identity for rollback: %w", cause, err))
	}
	pending, err := store.PendingMasterActivationDirectoryFingerprint(activation.OperationID, activation.Identity, time.Now().UTC())
	if err != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; cannot validate retained identity for rollback: %w", cause, err))
	}
	if active.FingerprintSHA256 == activation.CandidateFingerprintSHA256 &&
		pending.FingerprintSHA256 == activation.PreviousFingerprintSHA256 {
		if err := store.ExchangeMasterLeafActivationDirectories(activation.OperationID); err != nil {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; atomically restore previous identity: %w", cause, err))
		}
		active, err = store.MasterLeafFingerprint(activation.Identity, time.Now().UTC())
		if err != nil || active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; restored previous identity could not be verified on disk", cause))
		}
		pending, err = store.PendingMasterActivationDirectoryFingerprint(activation.OperationID, activation.Identity, time.Now().UTC())
		if err != nil || pending.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; candidate identity was not retained after rollback exchange", cause))
		}
	} else if active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 ||
		pending.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; active and retained fingerprints are ambiguous, so no further file exchange was attempted", cause))
	}

	if activation.State != "rolled_back" && activation.State != "rollback_restart_authorized" {
		updated, updateErr := updateLeafActivationRecord(store, activation, "rollback_restart_authorized",
			"Previous Master key and certificate restored on disk; one service restart is authorized to reload the previous identity.", time.Now().UTC())
		if updateErr != nil {
			return activation, fmt.Errorf("%v; could not persist rollback restart intent: %w", cause, updateErr)
		}
		activation = updated
	}

	// Even when the pre-start recovery hook already recorded rolled_back, a failed
	// candidate start may have left systemd stopped. Restart the previous identity
	// and verify its live HTTPS endpoint before returning a successful rollback.
	restartContext, cancelRestart := context.WithTimeout(context.Background(), 90*time.Second)
	restartErr := runtime.RestartService(restartContext)
	cancelRestart()
	if restartErr != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; restart with the previous identity failed: %w", cause, restartErr))
	}
	healthContext, cancelHealth := context.WithTimeout(context.Background(), 35*time.Second)
	healthErr := runtime.HealthCheck(healthContext, settings, trust, activation.PreviousFingerprintSHA256)
	cancelHealth()
	if healthErr != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; previous identity was restored but its HTTPS health check failed: %w", cause, healthErr))
	}
	current, readErr = store.ReadPendingLeafActivation(activation.OperationID)
	if readErr != nil {
		return markLeafActivationRollbackFailed(store, activation, fmt.Errorf("%v; read rollback receipt: %w", cause, readErr))
	}
	if current.State == "rollback_restart_authorized" {
		updated, updateErr := updateLeafActivationRecord(store, current, "rolled_back",
			"Previous Master identity was restarted and verified by the HTTPS health endpoint; candidate remains retained but inactive.", time.Now().UTC())
		if updateErr != nil {
			return markLeafActivationRollbackFailed(store, current, fmt.Errorf("%v; persist rollback completion: %w", cause, updateErr))
		}
		current = updated
	}
	if current.State != "rolled_back" {
		return markLeafActivationRollbackFailed(store, current, fmt.Errorf("%v; unexpected activation state after rollback restart: %s", cause, current.State))
	}
	return current, nil
}

// markLeafActivationRollbackFailed records that leaf activation rollback could not be completed.
func markLeafActivationRollbackFailed(store *pki.ProtectedStore, activation pki.PendingLeafActivation, cause error) (pki.PendingLeafActivation, error) {
	current, err := store.ReadPendingLeafActivation(activation.OperationID)
	if err != nil {
		return activation, fmt.Errorf("%v; read rollback journal: %w", cause, err)
	}
	if current.State == "rollback_failed" {
		return current, cause
	}
	activation = current
	if activation.State == "rolled_back" {
		updated, updateErr := updateLeafActivationRecord(store, activation, "rollback_failed", cause.Error(), time.Now().UTC())
		if updateErr != nil {
			return activation, fmt.Errorf("%v; persist rollback failure state: %w", cause, updateErr)
		}
		return updated, cause
	}
	updated, updateErr := updateLeafActivationRecord(store, activation, "rollback_failed", cause.Error(), time.Now().UTC())
	if updateErr != nil {
		return activation, fmt.Errorf("%v; persist rollback failure state: %w", cause, updateErr)
	}
	return updated, cause
}

// updateLeafActivationRecord updates the durable leaf activation journal record.
func updateLeafActivationRecord(store *pki.ProtectedStore, activation pki.PendingLeafActivation, state, detail string, now time.Time) (pki.PendingLeafActivation, error) {
	if !now.After(activation.UpdatedAt) {
		now = activation.UpdatedAt.Add(time.Nanosecond)
	}
	activation.State = state
	activation.UpdatedAt = now.UTC()
	activation.Detail = detail
	if err := store.StorePendingLeafActivation(activation.OperationID, activation); err != nil {
		return activation, fmt.Errorf("persist certificate activation state %q: %w", state, err)
	}
	return activation, nil
}

// recoverMasterLeafActivation reconciles an interrupted Master leaf activation with the active files and service state.
func recoverMasterLeafActivation(store *pki.ProtectedStore, now time.Time) error {
	if store == nil || now.IsZero() {
		return errors.New("PKI store and recovery time are required")
	}
	ids, err := store.PendingLeafActivationIDs()
	if err != nil {
		return err
	}
	var pending []pki.PendingLeafActivation
	for _, id := range ids {
		activation, err := store.ReadPendingLeafActivation(id)
		if err != nil {
			return err
		}
		switch activation.State {
		case "active", "rolled_back":
			continue
		default:
			pending = append(pending, activation)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if len(pending) != 1 {
		return errors.New("multiple unfinished Master certificate activations exist; system startup is blocked for manual inspection")
	}
	activation := pending[0]
	active, err := store.MasterLeafFingerprint(activation.Identity, now)
	if err != nil {
		return fmt.Errorf("boot recovery could not validate the active Master identity: %w", err)
	}
	pendingDirectory, err := store.PendingMasterActivationDirectoryFingerprint(activation.OperationID, activation.Identity, now)
	if err != nil {
		return fmt.Errorf("boot recovery could not validate the retained Master identity: %w", err)
	}
	switch activation.State {
	case "restart_authorized":
		if active.FingerprintSHA256 != activation.CandidateFingerprintSHA256 ||
			pendingDirectory.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			return errors.New("authorized Master start does not have the exact approved candidate active with its previous identity retained")
		}
		_, updateErr := updateLeafActivationRecord(store, activation, "start_attempted", "Systemd admitted the one authorized start attempt; a successful HTTPS probe must still confirm activation.", now)
		return updateErr
	case "rollback_restart_authorized":
		if active.FingerprintSHA256 == activation.CandidateFingerprintSHA256 &&
			pendingDirectory.FingerprintSHA256 == activation.PreviousFingerprintSHA256 {
			if err := store.ExchangeMasterLeafActivationDirectories(activation.OperationID); err != nil {
				return fmt.Errorf("boot recovery could not restore the previous Master identity: %w", err)
			}
			active, err = store.MasterLeafFingerprint(activation.Identity, now)
			if err != nil || active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
				return errors.New("boot recovery could not verify the restored previous Master identity")
			}
			pendingDirectory, err = store.PendingMasterActivationDirectoryFingerprint(activation.OperationID, activation.Identity, now)
			if err != nil || pendingDirectory.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
				return errors.New("boot recovery could not verify the retained candidate after rollback")
			}
		}
		if active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 ||
			pendingDirectory.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return errors.New("rollback start does not have the previous Master identity active with the candidate retained")
		}
		_, updateErr := updateLeafActivationRecord(store, activation, "rolled_back", "Boot recovery confirmed the previous Master identity before service start.", now)
		return updateErr
	case "prepared", "switched", "start_attempted":
		if active.FingerprintSHA256 == activation.CandidateFingerprintSHA256 &&
			pendingDirectory.FingerprintSHA256 == activation.PreviousFingerprintSHA256 {
			if err := store.ExchangeMasterLeafActivationDirectories(activation.OperationID); err != nil {
				return fmt.Errorf("boot recovery could not atomically restore the previous Master identity: %w", err)
			}
			active, err = store.MasterLeafFingerprint(activation.Identity, now)
			if err != nil || active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
				return errors.New("boot recovery could not verify the restored previous Master identity")
			}
		} else if active.FingerprintSHA256 != activation.PreviousFingerprintSHA256 ||
			pendingDirectory.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			return errors.New("boot recovery found neither exact recorded identity pair; startup is blocked")
		}
		_, updateErr := updateLeafActivationRecord(store, activation, "rolled_back", "An interrupted or unconfirmed activation was rolled back before the Master service start.", now)
		return updateErr
	case "rollback_failed":
		return errors.New("a previous Master identity rollback is unresolved; system startup is blocked")
	default:
		return fmt.Errorf("unsupported pending Master activation state %q", activation.State)
	}
}

// sameRenewalIdentity checks whether two renewal records refer to the same certificate identity.
func sameRenewalIdentity(left, right pki.Identity) bool {
	if left.Purpose != right.Purpose || left.Service != right.Service ||
		left.DeploymentID != right.DeploymentID || left.NodeID != right.NodeID ||
		len(left.DNSNames) != len(right.DNSNames) || len(left.IPAddresses) != len(right.IPAddresses) {
		return false
	}
	for i := range left.DNSNames {
		if left.DNSNames[i] != right.DNSNames[i] {
			return false
		}
	}
	for i := range left.IPAddresses {
		if left.IPAddresses[i] != right.IPAddresses[i] {
			return false
		}
	}
	return true
}

