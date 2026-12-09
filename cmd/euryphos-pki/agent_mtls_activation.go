//go:build linux

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

const (
	agentMTLSActivationJournalPath = "/etc/euryphos/agent-mtls-activation.pending"
	agentMTLSDefaultListenAddress = ":8443"
	agentMTLSHealthTimeout = 20 * time.Second
	maxAgentMTLSJournalBytes = 2 << 20
)

type agentMTLSActivationRequest struct {
	Identity pki.Identity `json:"identity"`
	ListenAddress string `json:"listen_address"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
}

type agentMTLSActivationJournal struct {
	Version int `json:"version"`
	DeploymentID string `json:"deployment_id"`
	NodeID string `json:"node_id"`
	ServerName string `json:"server_name"`
	ListenAddress string `json:"listen_address"`
	ServerFingerprint string `json:"server_fingerprint"`
	PreviousEnvironment []byte `json:"previous_environment"`
	PreviousUnitFileState string `json:"previous_unit_file_state"`
	PreviousActiveState string `json:"previous_active_state"`
	CreatedAt time.Time `json:"created_at"`
}

type agentMTLSActivationReceipt struct {
	Activated bool `json:"activated"`
	Service string `json:"service"`
	Enabled bool `json:"enabled"`
	Active bool `json:"active"`
	ListenAddress string `json:"listen_address"`
	ServerName string `json:"server_name"`
	ServerFingerprint string `json:"server_fingerprint"`
	TLSProfile string `json:"tls_profile"`
	Probe string `json:"probe"`
}

type agentMTLSRecoveryReceipt struct {
	Recovered bool `json:"recovered"`
	Service string `json:"service"`
	State string `json:"state"`
}

// runActivateAgentMTLS activates the protected Agent API mTLS listener.
func runActivateAgentMTLS(args []string) error {
	if os.Geteuid() != 0 { return errors.New("Agent mTLS activation requires root privileges") }
	if len(args) != 0 { return errors.New("usage: euryphos-pki activate-agent-mtls < helper-request.json") }
	var request agentMTLSActivationRequest
	if err := decodeAgentMTLSActivationRequest(os.Stdin, &request); err != nil { return err }
	identity := request.Identity
	if err := validateAgentMTLSServerIdentity(identity); err != nil { return err }

	store, err := systemStore()
	if err != nil { return err }
	serverKey, err := store.ReadIdentityKey(identity)
	if err != nil { return fmt.Errorf("read protected Agent API server key: %w", err) }
	defer zero(serverKey)
	serverCertificate, err := store.ReadIdentityCertificate(identity)
	if err != nil { return fmt.Errorf("read protected Agent API server certificate: %w", err) }
	trust, err := store.ReadTrustedRoots()
	if err != nil { return fmt.Errorf("read protected CA trust roots: %w", err) }
	crl, err := store.ReadCertificateRevocationList()
	if err != nil { return fmt.Errorf("read required internal CA revocation list: %w", err) }
	now := time.Now().UTC()
	serverMetadata, _, err := pki.ValidateIdentityCertificateWithCRL(serverCertificate, serverKey, trust, crl, identity, now)
	if err != nil { return fmt.Errorf("validate Agent API server identity and current revocation list: %w", err) }
	if !validAgentMTLSFingerprint(request.ConfirmFingerprint, serverMetadata.FingerprintSHA256) {
		return fmt.Errorf("confirmation fingerprint does not match the installed Agent API leaf; expected %s", serverMetadata.FingerprintSHA256)
	}

	environment, err := readProtectedMasterEnvironment()
	if err != nil { return err }
	httpsAddress, httpsCount := environmentValueCount(environment, "EURYPHOS_HTTPS_LISTEN")
	if httpsCount > 1 {
		return errors.New("Euryphos environment contains duplicate EURYPHOS_HTTPS_LISTEN entries")
	}
	if httpsAddress == "" {
		httpsAddress = "0.0.0.0:443"
	}
	listenAddress, err := validateAgentMTLSListenAddress(request.ListenAddress, httpsAddress)
	if err != nil { return err }
	serverName := identity.DNSNames[0]
	if err := validateAgentMTLSEnvironmentBeforeEnable(environment, identity, listenAddress, serverName); err != nil { return err }
	natsSetting, err := masterNATSSetting(environment)
	if err != nil { return fmt.Errorf("validate existing Euryphos service environment: %w", err) }
	expectedMessaging := "disabled"
	if natsSetting == "true" { expectedMessaging = "nats-mtls" }
	if err := waitForMasterHealth(expectedMessaging, 3*time.Second); err != nil {
		return fmt.Errorf("existing Euryphos service is not healthy before Agent mTLS activation: %w", err)
	}
	unitState, activeState, err := masterNATSSystemdState()
	if err != nil { return err }
	if unitState != "enabled" || activeState != "active" {
		return fmt.Errorf("Euryphos service must be enabled and active before Agent mTLS activation (enabled=%q active=%q)", unitState, activeState)
	}
	if _, err := os.Lstat(agentMTLSActivationJournalPath); err == nil {
		return errors.New("an interrupted Agent mTLS activation journal exists; run recover-agent-mtls-activation before retrying")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect Agent mTLS activation journal: %w", err)
	}

	journal := agentMTLSActivationJournal{
		Version: 1, DeploymentID: identity.DeploymentID, NodeID: identity.NodeID,
		ServerName: serverName, ListenAddress: listenAddress,
		ServerFingerprint: serverMetadata.FingerprintSHA256,
		PreviousEnvironment: environment, PreviousUnitFileState: unitState,
		PreviousActiveState: activeState, CreatedAt: time.Now().UTC(),
	}
	if err := writeAgentMTLSActivationJournal(journal); err != nil { return err }
	enabledEnvironment, err := setAgentMTLSEnvironment(environment, identity, listenAddress, true)
	if err != nil { _ = removeAgentMTLSActivationJournal(); return err }
	if err := writeProtectedMasterEnvironment(enabledEnvironment); err != nil {
		return fmt.Errorf("write protected Agent mTLS environment; recovery journal retained: %w", err)
	}
	writtenEnvironment, readErr := readProtectedMasterEnvironment()
	if readErr != nil || !bytes.Equal(writtenEnvironment, enabledEnvironment) {
		return fmt.Errorf("verify protected Agent mTLS environment; recovery journal retained (read=%v exact_match=%t)", readErr, bytes.Equal(writtenEnvironment, enabledEnvironment))
	}

	// Commit the fully written, fingerprint-confirmed listener settings before
	// restarting. A pending journal at service start always means interrupted
	// preparation and is recovered to the previous environment.
	if err := removeAgentMTLSActivationJournal(); err != nil {
		return fmt.Errorf("Agent mTLS settings were written but the activation journal could not be finalized; recover before restarting: %w", err)
	}
	rollback := func(cause error) error {
		if _, statErr := os.Lstat(agentMTLSActivationJournalPath); errors.Is(statErr, os.ErrNotExist) {
			if writeErr := writeAgentMTLSActivationJournal(journal); writeErr != nil {
				return fmt.Errorf("%w; rollback journal could not be written: %v", cause, writeErr)
			}
		}
		restoreErr := writeProtectedMasterEnvironment(environment)
		var restartErr, healthErr, stateErr error
		if restoreErr == nil {
			restartErr = runNATSSystemctl("restart", masterNATSActivationService)
			if restartErr == nil { healthErr = waitForMasterHealth(expectedMessaging, masterNATSHealthTimeout) }
			if restartErr == nil && healthErr == nil {
				restoredUnit, restoredActive, checkErr := masterNATSSystemdState()
				if checkErr != nil || restoredUnit != unitState || restoredActive != activeState {
					stateErr = fmt.Errorf("restored service state differs (enabled=%q active=%q err=%v)", restoredUnit, restoredActive, checkErr)
				}
			}
		}
		if restoreErr == nil && restartErr == nil && healthErr == nil && stateErr == nil {
			if removeErr := removeAgentMTLSActivationJournal(); removeErr != nil {
				return fmt.Errorf("%w; rollback verified but recovery journal cleanup failed: %v", cause, removeErr)
			}
			return cause
		}
		return fmt.Errorf("%w; rollback incomplete (restore environment: %v; restart: %v; health: %v; service state: %v); recovery journal retained", cause, restoreErr, restartErr, healthErr, stateErr)
	}

	if err := runNATSSystemctl("restart", masterNATSActivationService); err != nil {
		return rollback(fmt.Errorf("restart Euryphos after enabling Agent mTLS: %w", err))
	}
	if err := waitForMasterHealth(expectedMessaging, masterNATSHealthTimeout); err != nil {
		return rollback(fmt.Errorf("Euryphos API did not become healthy after enabling Agent mTLS: %w", err))
	}
	if err := probeAgentMTLSListener(store, listenAddress, serverName, trust, crl, agentMTLSHealthTimeout); err != nil {
		return rollback(fmt.Errorf("dedicated Agent API listener failed its TLS 1.3/P-384+ML-KEM-1024 mTLS handshake: %w", err))
	}
	finalUnit, finalActive, err := masterNATSSystemdState()
	if err != nil || finalUnit != unitState || finalActive != "active" {
		return rollback(fmt.Errorf("Euryphos service state changed unexpectedly after Agent mTLS activation (enabled=%q active=%q err=%v)", finalUnit, finalActive, err))
	}
	return json.NewEncoder(os.Stdout).Encode(agentMTLSActivationReceipt{
		Activated: true, Service: masterNATSActivationService, Enabled: true, Active: true,
		ListenAddress: listenAddress, ServerName: serverName, ServerFingerprint: serverMetadata.FingerprintSHA256,
		TLSProfile: "TLS1.3_P384_ML-KEM-1024", Probe: "hybrid_mTLS_handshake",
	})
}

// runRecoverAgentMTLSActivation recovers an interrupted Agent API mTLS activation.
func runRecoverAgentMTLSActivation(args []string) error {
	if os.Geteuid() != 0 { return errors.New("Agent mTLS recovery requires root privileges") }
	preStart := len(args) == 1 && args[0] == "--pre-start"
	if len(args) > 0 && !preStart { return errors.New("usage: euryphos-pki recover-agent-mtls-activation [--pre-start]") }
	journal, err := readAgentMTLSActivationJournal()
	if errors.Is(err, os.ErrNotExist) {
		return json.NewEncoder(os.Stdout).Encode(agentMTLSRecoveryReceipt{Service: masterNATSActivationService, State: "no_pending_activation"})
	}
	if err != nil { return fmt.Errorf("read Agent mTLS activation journal: %w", err) }
	if err := writeProtectedMasterEnvironment(journal.PreviousEnvironment); err != nil {
		return fmt.Errorf("restore previous Euryphos environment: %w", err)
	}
	restored, err := readProtectedMasterEnvironment()
	if err != nil || !bytes.Equal(restored, journal.PreviousEnvironment) {
		return fmt.Errorf("restored environment did not match the journaled bytes (read=%v exact_match=%t)", err, bytes.Equal(restored, journal.PreviousEnvironment))
	}
	state := "restored_before_service_start"
	if !preStart {
		natsSetting, settingErr := masterNATSSetting(journal.PreviousEnvironment)
		if settingErr != nil { return settingErr }
		expectedMessaging := "disabled"
		if natsSetting == "true" { expectedMessaging = "nats-mtls" }
		if err := runNATSSystemctl("restart", masterNATSActivationService); err != nil {
			return fmt.Errorf("previous Euryphos environment restored but service restart failed; recovery journal retained: %w", err)
		}
		if err := waitForMasterHealth(expectedMessaging, masterNATSHealthTimeout); err != nil {
			return fmt.Errorf("previous Euryphos environment restored but service health failed; recovery journal retained: %w", err)
		}
		unit, active, stateErr := masterNATSSystemdState()
		if stateErr != nil || unit != journal.PreviousUnitFileState || active != journal.PreviousActiveState {
			return fmt.Errorf("restored Euryphos service state differs from journal (enabled=%q active=%q err=%v); recovery journal retained", unit, active, stateErr)
		}
		state = "restored_previous_environment"
	}
	if err := removeAgentMTLSActivationJournal(); err != nil {
		return fmt.Errorf("previous Euryphos environment restored but recovery journal cleanup failed: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(agentMTLSRecoveryReceipt{Recovered: true, Service: masterNATSActivationService, State: state})
}

// decodeAgentMTLSActivationRequest decodes and validates an Agent mTLS activation request.
func decodeAgentMTLSActivationRequest(reader io.Reader, target *agentMTLSActivationRequest) error {
	data, err := io.ReadAll(io.LimitReader(reader, (16<<10)+1))
	if err != nil { return fmt.Errorf("read Agent mTLS activation request: %w", err) }
	if len(data) == 0 || len(data) > 16<<10 { return errors.New("Agent mTLS activation request is empty or oversized") }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil { return fmt.Errorf("decode Agent mTLS activation request: %w", err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return errors.New("Agent mTLS activation request contains trailing data") }
	if err := validateAgentMTLSServerIdentity(target.Identity); err != nil {
		return fmt.Errorf("Agent mTLS activation request identity: %w", err)
	}
	fingerprint := strings.ToLower(strings.TrimSpace(target.ConfirmFingerprint))
	decodedFingerprint, fingerprintErr := hex.DecodeString(fingerprint)
	if fingerprintErr != nil || len(fingerprint) != 64 || len(decodedFingerprint) != 32 {
		return errors.New("Agent mTLS activation request requires a 64-character hexadecimal confirm_fingerprint")
	}
	target.ConfirmFingerprint = fingerprint
	if strings.TrimSpace(target.ListenAddress) == "" { target.ListenAddress = agentMTLSDefaultListenAddress }
	return nil
}

// validateAgentMTLSServerIdentity validates the Server identity used by the Agent API listener.
func validateAgentMTLSServerIdentity(identity pki.Identity) error {
	if err := identity.Validate(); err != nil { return fmt.Errorf("validate Agent API server identity: %w", err) }
	if identity.Purpose != pki.PurposeInternalServiceServer || identity.Service != "agent" ||
		len(identity.DNSNames) != 1 || len(identity.IPAddresses) != 0 {
		return errors.New("Agent mTLS activation requires the agent internal-service server identity with exactly one DNS SAN and no IP SANs")
	}
	return nil
}

// validateAgentMTLSListenAddress validates the local address used by the Agent API listener.
func validateAgentMTLSListenAddress(raw, httpsAddress string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" { raw = agentMTLSDefaultListenAddress }
	host, portText, err := net.SplitHostPort(raw)
	if err != nil { return "", errors.New("Agent mTLS listen address must be an IP-literal host and TCP port, for example :8443") }
	if strings.ContainsAny(host, " \t\r\n/?#@") { return "", errors.New("Agent mTLS listen host contains invalid characters") }
	if host != "" && net.ParseIP(host) == nil { return "", errors.New("Agent mTLS listen host must be an IP address or empty wildcard host") }
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || port == 80 { return "", errors.New("Agent mTLS listen port must be between 1 and 65535 and cannot be port 80") }
	_, httpsPortText, err := net.SplitHostPort(httpsAddress)
	if err != nil { return "", errors.New("configured HTTPS listener address is invalid") }
	httpsPort, err := strconv.Atoi(httpsPortText)
	if err != nil || httpsPort < 1 || httpsPort > 65535 { return "", errors.New("configured HTTPS listener port is invalid") }
	if port == httpsPort { return "", errors.New("Agent mTLS and browser HTTPS listeners must use different TCP ports") }
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// validateAgentMTLSEnvironmentBeforeEnable checks the Agent environment before enabling mTLS.
func validateAgentMTLSEnvironmentBeforeEnable(data []byte, identity pki.Identity, listenAddress, serverName string) error {
	values := map[string]string{
		"EURYPHOS_AGENT_MTLS_ENABLED": "false",
		"EURYPHOS_AGENT_MTLS_LISTEN": listenAddress,
		"EURYPHOS_AGENT_MTLS_SERVER_NAME": serverName,
		"EURYPHOS_AGENT_MTLS_DEPLOYMENT_ID": identity.DeploymentID,
		"EURYPHOS_AGENT_MTLS_NODE_ID": identity.NodeID,
	}
	for key, desired := range values {
		current, count := environmentValueCount(data, key)
		if count > 1 { return fmt.Errorf("Euryphos environment contains duplicate %s entries", key) }
		if key == "EURYPHOS_AGENT_MTLS_ENABLED" {
			switch strings.ToLower(strings.TrimSpace(current)) {
			case "", "false", "0", "no":
			case "true", "1", "yes":
				return errors.New("Agent mTLS is already enabled; inspect the listener instead of replaying activation")
			default:
				return errors.New("EURYPHOS_AGENT_MTLS_ENABLED has an invalid value")
			}
			continue
		}
		if current != "" && current != desired {
			return fmt.Errorf("%s already contains a different value; changing an existing Agent mTLS identity or listener is a separate approved operation", key)
		}
	}
	return nil
}

// setAgentMTLSEnvironment updates the protected Agent environment settings.
func setAgentMTLSEnvironment(data []byte, identity pki.Identity, listenAddress string, enabled bool) ([]byte, error) {
	state := "false"
	if enabled { state = "true" }
	values := []struct{ key, value string }{
		{"EURYPHOS_AGENT_MTLS_ENABLED", state},
		{"EURYPHOS_AGENT_MTLS_LISTEN", listenAddress},
		{"EURYPHOS_AGENT_MTLS_SERVER_NAME", identity.DNSNames[0]},
		{"EURYPHOS_AGENT_MTLS_DEPLOYMENT_ID", identity.DeploymentID},
		{"EURYPHOS_AGENT_MTLS_NODE_ID", identity.NodeID},
	}
	for _, item := range values {
		_, count := environmentValueCount(data, item.key)
		if count > 1 { return nil, fmt.Errorf("Euryphos environment contains duplicate %s entries", item.key) }
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	out := make([]byte, 0, len(data)+256)
	for _, line := range lines {
		trimmed := bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))
		replaced := false
		for _, item := range values {
			if bytes.HasPrefix(trimmed, []byte(item.key+"=")) {
				out = append(out, []byte(item.key+"="+item.value)...)
				if bytes.HasSuffix(line, []byte("\n")) { out = append(out, '\n') }
				replaced = true
				break
			}
		}
		if !replaced { out = append(out, line...) }
	}
	for _, item := range values {
		_, count := environmentValueCount(data, item.key)
		if count == 0 {
			if len(out) > 0 && out[len(out)-1] != '\n' { out = append(out, '\n') }
			out = append(out, []byte(item.key+"="+item.value+"\n")...)
		}
	}
	if len(out) == 0 || len(out) > maxMasterNATSEnvBytes { return nil, errors.New("resulting Agent mTLS environment is empty or oversized") }
	return out, nil
}

// environmentValueCount counts occurrences of a setting in an environment file.
func environmentValueCount(data []byte, key string) (string, int) {
	value, count := "", 0
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		if bytes.HasPrefix(line, []byte(key+"=")) {
			count++
			value = strings.TrimSpace(string(bytes.TrimPrefix(line, []byte(key+"="))))
		}
	}
	return value, count
}

// envValue returns the value assigned to an environment variable.
func envValue(data []byte, key, fallback string) string {
	if value, count := environmentValueCount(data, key); count == 1 && value != "" { return value }
	return fallback
}

// validAgentMTLSFingerprint validates an Agent mTLS certificate fingerprint.
func validAgentMTLSFingerprint(got, expected string) bool {
	got, expected = strings.ToLower(strings.TrimSpace(got)), strings.ToLower(strings.TrimSpace(expected))
	if len(got) != 64 || got != expected { return false }
	decoded, err := hex.DecodeString(got)
	return err == nil && len(decoded) == 32
}

// writeAgentMTLSActivationJournal writes the durable Agent mTLS activation journal.
func writeAgentMTLSActivationJournal(journal agentMTLSActivationJournal) error {
	if err := validateAgentMTLSActivationJournal(journal); err != nil { return err }
	if err := ensureNoSymlinkPath("/etc/euryphos"); err != nil { return fmt.Errorf("inspect protected Euryphos directory: %w", err) }
	payload, err := json.Marshal(journal)
	if err != nil { return err }
	if len(payload) == 0 || len(payload) > maxAgentMTLSJournalBytes { return errors.New("Agent mTLS activation journal exceeds its size limit") }
	temp, err := os.CreateTemp("/etc/euryphos", ".agent-mtls-activation-*")
	if err != nil { return fmt.Errorf("create Agent mTLS activation journal: %w", err) }
	name := temp.Name()
	defer os.Remove(name)
	if err := temp.Chmod(0600); err != nil { temp.Close(); return err }
	if err := temp.Chown(0, 0); err != nil { temp.Close(); return err }
	if _, err := temp.Write(payload); err != nil { temp.Close(); return err }
	if err := temp.Sync(); err != nil { temp.Close(); return err }
	if err := temp.Close(); err != nil { return err }
	if err := unix.Renameat2(unix.AT_FDCWD, name, unix.AT_FDCWD, agentMTLSActivationJournalPath, unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("publish Agent mTLS activation journal without replacement: %w", err)
	}
	dir, err := os.Open("/etc/euryphos")
	if err != nil { return err }
	defer dir.Close()
	return dir.Sync()
}

// readAgentMTLSActivationJournal reads the protected Agent mTLS activation journal.
func readAgentMTLSActivationJournal() (agentMTLSActivationJournal, error) {
	var journal agentMTLSActivationJournal
	if err := ensureNoSymlinkPath("/etc/euryphos"); err != nil { return journal, err }
	info, err := os.Lstat(agentMTLSActivationJournalPath)
	if err != nil { return journal, err }
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 { return journal, errors.New("Agent mTLS activation journal must be a root-only mode-0600 regular file") }
	if stat, ok := info.Sys().(*unix.Stat_t); !ok || stat.Uid != 0 || stat.Gid != 0 || info.Size() <= 0 || info.Size() > maxAgentMTLSJournalBytes {
		return journal, errors.New("Agent mTLS activation journal ownership, permissions or size is invalid")
	}
	data, err := os.ReadFile(agentMTLSActivationJournalPath)
	if err != nil { return journal, err }
	return decodeAgentMTLSActivationJournal(data)
}

// decodeAgentMTLSActivationJournal decodes and validates an Agent mTLS activation journal.
func decodeAgentMTLSActivationJournal(data []byte) (agentMTLSActivationJournal, error) {
	var journal agentMTLSActivationJournal
	if len(data) == 0 || len(data) > maxAgentMTLSJournalBytes { return journal, errors.New("Agent mTLS activation journal is empty or oversized") }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil { return journal, errors.New("Agent mTLS activation journal is malformed") }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return journal, errors.New("Agent mTLS activation journal contains trailing data") }
	if err := validateAgentMTLSActivationJournal(journal); err != nil { return journal, err }
	return journal, nil
}

// validateAgentMTLSActivationJournal validates the state and fields of an Agent mTLS activation journal.
func validateAgentMTLSActivationJournal(journal agentMTLSActivationJournal) error {
	identity := pki.Identity{Purpose:pki.PurposeInternalServiceServer, Service:"agent", DeploymentID:journal.DeploymentID, NodeID:journal.NodeID, DNSNames:[]string{journal.ServerName}}
	if journal.Version != 1 || identity.Validate() != nil || journal.ListenAddress == "" ||
		journal.CreatedAt.IsZero() || len(journal.ServerFingerprint) != 64 || len(journal.PreviousEnvironment) == 0 ||
		(journal.PreviousUnitFileState != "enabled" && journal.PreviousUnitFileState != "disabled") ||
		journal.PreviousActiveState != "active" {
		return errors.New("Agent mTLS activation journal fields are invalid")
	}
	if decoded, err := hex.DecodeString(journal.ServerFingerprint); err != nil || len(decoded) != 32 {
		return errors.New("Agent mTLS activation journal fingerprint is invalid")
	}
	if _, err := masterNATSSetting(journal.PreviousEnvironment); err != nil {
		return errors.New("Agent mTLS activation journal prior environment is invalid")
	}
	enabled, count := environmentValueCount(journal.PreviousEnvironment, "EURYPHOS_AGENT_MTLS_ENABLED")
	if count > 1 {
		return errors.New("Agent mTLS activation journal contains duplicate prior listener settings")
	}
	switch strings.ToLower(strings.TrimSpace(enabled)) {
	case "", "false", "0", "no":
	default:
		return errors.New("Agent mTLS activation journal does not contain a disabled prior listener")
	}
	return nil
}

// removeAgentMTLSActivationJournal removes the completed Agent mTLS activation journal.
func removeAgentMTLSActivationJournal() error {
	if err := ensureNoSymlinkPath("/etc/euryphos"); err != nil { return err }
	info, err := os.Lstat(agentMTLSActivationJournalPath)
	if errors.Is(err, os.ErrNotExist) { return nil }
	if err != nil { return err }
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 { return errors.New("refusing to remove an unprotected Agent mTLS activation journal") }
	if stat, ok := info.Sys().(*unix.Stat_t); !ok || stat.Uid != 0 || stat.Gid != 0 { return errors.New("refusing to remove a non-root-owned Agent mTLS activation journal") }
	if err := os.Remove(agentMTLSActivationJournalPath); err != nil { return err }
	dir, err := os.Open("/etc/euryphos")
	if err != nil { return err }
	defer dir.Close()
	return dir.Sync()
}

// probeAgentMTLSListener checks the configured Agent API listener over local HTTPS.
func probeAgentMTLSListener(store *pki.ProtectedStore, listenAddress, serverName string, trust, crl []byte, timeout time.Duration) error {
	if store == nil || timeout <= 0 || strings.TrimSpace(serverName) == "" {
		return errors.New("Agent mTLS probe inputs are invalid")
	}
	now := time.Now().UTC()
	testIdentity := pki.Identity{Purpose:pki.PurposeEndpointDevice, Service:"agent", NodeID:"agent-mtls-healthcheck"}
	request, err := pki.GenerateServiceCSR(testIdentity)
	if err != nil { return fmt.Errorf("generate ephemeral Agent mTLS probe identity: %w", err) }
	defer zero(request.PrivateKeyPEM)
	caChain, err := store.ReadCAChain()
	if err != nil { return fmt.Errorf("read protected issuing chain for Agent mTLS probe: %w", err) }
	intermediateKey, err := store.ReadIntermediateKey()
	if err != nil { return fmt.Errorf("read protected issuing key for Agent mTLS probe: %w", err) }
	defer zero(intermediateKey)
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(caChain, intermediateKey, now)
	if err != nil { return fmt.Errorf("validate issuing chain for Agent mTLS probe: %w", err) }
	leaf, err := pki.IssueServiceCertificate(intermediatePEM, intermediateKey, request.CSRPEM, testIdentity, now)
	if err != nil { return fmt.Errorf("issue ephemeral Agent mTLS probe certificate: %w", err) }
	chain := append(append([]byte(nil), leaf...), intermediatePEM...)
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(chain, request.PrivateKeyPEM, trust, crl, testIdentity, now); err != nil {
		return fmt.Errorf("validate ephemeral Agent mTLS probe certificate: %w", err)
	}
	pair, err := tls.X509KeyPair(chain, request.PrivateKeyPEM)
	if err != nil { return fmt.Errorf("load ephemeral Agent mTLS probe keypair: %w", err) }
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(trust) { return errors.New("installed trust roots could not be loaded for Agent mTLS probe") }
	dialAddress, err := agentMTLSDialAddress(listenAddress)
	if err != nil { return err }
	clientTLS := &tls.Config{
		MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
		RootCAs: roots, Certificates: []tls.Certificate{pair}, ServerName: serverName,
		InsecureSkipVerify: false,
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		dialer := &net.Dialer{Timeout: 2 * time.Second}
		connection, dialErr := tls.DialWithDialer(dialer, "tcp", dialAddress, clientTLS.Clone())
		if dialErr == nil {
			state := connection.ConnectionState()
			_ = connection.Close()
			if state.Version != tls.VersionTLS13 || state.CurveID != tls.SecP384r1MLKEM1024 {
				return fmt.Errorf("Agent mTLS probe negotiated TLS version 0x%04x and group %v", state.Version, state.CurveID)
			}
			return nil
		}
		lastErr = dialErr
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for the hybrid mTLS listener handshake: %w", lastErr)
}

// agentMTLSDialAddress returns the network address for the Agent mTLS listener.
func agentMTLSDialAddress(listenAddress string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddress)
	if err != nil { return "", errors.New("Agent mTLS listen address is invalid") }
	if host == "" { host = "127.0.0.1" } else if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil { host = "127.0.0.1" } else { host = "::1" }
	}
	return net.JoinHostPort(host, port), nil
}
