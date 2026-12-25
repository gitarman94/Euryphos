package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

const (
	natsActivationJournalPath = "/etc/euryphos/nats/activation.pending"
	natsActivationService     = "euryphos-nats.service"
	natsActivationTimeout     = 20 * time.Second
)

type natsActivationRequest struct {
	Identity           pki.Identity
	ConfirmFingerprint string
}

type natsActivationJournal struct {
	Version           int
	DeploymentID      string
	NodeID            string
	ServerFingerprint string
	PreviousEnabled   string
	PreviousActive    string
	CreatedAt         time.Time
}

type natsActivationReceipt struct {
	Activated         bool
	AlreadyActive     bool
	Service           string
	Enabled           bool
	Active            bool
	ServerFingerprint string
	Probe             string
}

type natsRecoveryReceipt struct {
	Recovered bool
	Service   string
	State     string
}

// runActivateNATS activates the local NATS service with the protected identity.
func runActivateNATS(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki activate-nats < helper-request.json")
	}
	var request natsActivationRequest
	if err := decodeNATSActivationRequest(os.Stdin, &request); err != nil {
		return err
	}
	identity := request.Identity
	if err := identity.Validate(); err != nil {
		return fmt.Errorf("validate NATS server identity: %w", err)
	}
	_, err := validateNATSIngressPlacement(identity)
	if err != nil {
		return fmt.Errorf("validate direct NATS Agent ingress placement: %w", err)
	}

	store, err := systemStore()
	if err != nil {
		return err
	}
	readRevocationMaterial := func() ([]byte, []byte, error) {
		return store.ReadCurrentRevocationMaterial()
	}
	serverKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return fmt.Errorf("read protected NATS server key: %w", err)
	}
	defer zero(serverKey)
	serverCertificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return fmt.Errorf("read protected NATS server certificate: %w", err)
	}
	trustBundle, err := store.ReadTrustedRoots()
	if err != nil {
		return fmt.Errorf("read trusted CA roots: %w", err)
	}
	serverMetadata, err := pki.ValidateIdentityCertificate(
		serverCertificate, serverKey, trustBundle, identity, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("validate NATS server identity before activation: %w", err)
	}
	if request.ConfirmFingerprint == "" ||
		!strings.EqualFold(request.ConfirmFingerprint, serverMetadata.FingerprintSHA256) {
		return fmt.Errorf("activation confirmation fingerprint does not match the installed NATS leaf; expected %s", serverMetadata.FingerprintSHA256)
	}

	clientIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: identity.DeploymentID,
		NodeID: identity.NodeID,
	}
	clientKey, err := store.ReadIdentityKey(clientIdentity)
	if err != nil {
		return fmt.Errorf("read protected Master-to-NATS client key: %w", err)
	}
	defer zero(clientKey)
	clientCertificate, err := store.ReadIdentityCertificate(clientIdentity)
	if err != nil {
		return fmt.Errorf("read protected Master-to-NATS client certificate: %w", err)
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: identity.DeploymentID,
		NodeID: identity.NodeID,
	}
	authKey, err := store.ReadIdentityKey(authIdentity)
	if err != nil {
		return fmt.Errorf("read protected NATS auth-callout responder key: %w", err)
	}
	defer zero(authKey)
	authCertificate, err := store.ReadIdentityCertificate(authIdentity)
	if err != nil {
		return fmt.Errorf("read protected NATS auth-callout responder certificate: %w", err)
	}
	controlIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: identity.DeploymentID,
		NodeID: identity.NodeID,
	}
	controlKey, err := store.ReadIdentityKey(controlIdentity)
	if err != nil {
		return fmt.Errorf("read protected NATS broker-control private key: %w", err)
	}
	defer zero(controlKey)
	controlCertificate, err := store.ReadIdentityCertificate(controlIdentity)
	if err != nil {
		return fmt.Errorf("read protected NATS broker-control certificate: %w", err)
	}
	crl, err := store.ReadCertificateRevocationList()
	if err != nil {
		return fmt.Errorf("read required internal CA revocation list: %w", err)
	}
	now := time.Now().UTC()
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(serverCertificate, serverKey, trustBundle, crl, identity, now); err != nil {
		return fmt.Errorf("NATS server identity failed current CRL validation: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(authCertificate, authKey, trustBundle, crl, authIdentity, now); err != nil {
		return fmt.Errorf("NATS auth-callout responder identity failed current CRL validation: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(controlCertificate, controlKey, trustBundle, crl, controlIdentity, now); err != nil {
		return fmt.Errorf("NATS broker-control identity failed current CRL validation: %w", err)
	}
	if _, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: identity.DeploymentID,
		NodeID: identity.NodeID,
		BrokerIdentities: []string{"spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/nats"},
		ClientCertificatePEM: clientCertificate,
		ClientPrivateKeyPEM: clientKey,
		TrustedRootsPEM: trustBundle,
		ReadRevocationMaterial: readRevocationMaterial,
	}); err != nil {
		return fmt.Errorf("validate Master-to-NATS client identity: %w", err)
	}
	authIssuerPublicKey, err := loadNATSAuthIssuerPublicKey(store)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout issuer: %w", err) }
	authXKeyPublicKey, err := loadNATSAuthEncryptionPublicKey(store)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout encryption key: %w", err) }
	expectedConfig, err := natsconfig.RenderValidatedForIngressWithControl(
		identity,
		serverCertificate, serverKey,
		clientCertificate, clientKey,
		authCertificate, authKey,
		controlCertificate, controlKey,
		trustBundle, authIssuerPublicKey, authXKeyPublicKey, now,
	)
	if err != nil {
		return fmt.Errorf("revalidate NATS identities and expected configuration: %w", err)
	}
	installedConfig, err := os.ReadFile(natsConfigPath)
	if err != nil {
		return fmt.Errorf("read installed NATS configuration: %w", err)
	}
	if !bytes.Equal(installedConfig, expectedConfig) {
		return errors.New("installed NATS configuration does not match the currently approved service identities and trust roots; configure it again before activation")
	}
	if err := validateNATSActivationPrerequisites(); err != nil {
		return err
	}
	enabled, active, err := natsSystemdState()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(natsActivationJournalPath); err == nil {
		return errors.New("an interrupted NATS activation journal exists; run recover-nats-activation before retrying")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect NATS activation journal: %w", err)
	}
	if enabled == "enabled" && active == "active" {
		// A lost Setup/SSH receipt can replay activation before Master NATS is
		// enabled. In that state the normal Master auth responder does not run,
		// so temporarily use the strictly probe-only responder for verification.
		// Once Master messaging is enabled, the permanent Server responder owns
		// the callout and no duplicate responder is started.
		masterEnvironment, envErr := readProtectedMasterEnvironment()
		if envErr != nil { return fmt.Errorf("inspect Master state before idempotent NATS probe: %w",envErr) }
		masterEnabled, settingErr := masterNATSSetting(masterEnvironment)
		if settingErr != nil { return settingErr }
		if masterEnabled == "true" {
			if err := probeNATSUntilReady(identity, clientCertificate, clientKey, trustBundle, readRevocationMaterial, 2*time.Second); err != nil {
				return fmt.Errorf("NATS is already enabled and active but its authenticated probe failed: %w", err)
			}
		} else {
			activationResponder, responderErr := startNATSActivationAuthResponder(identity, store)
			if responderErr != nil { return fmt.Errorf("start temporary probe-only auth responder for idempotent NATS activation: %w",responderErr) }
			probeErr := probeNATSUntilReady(identity, clientCertificate, clientKey, trustBundle, readRevocationMaterial, 2*time.Second)
			activationResponder.Close()
			if probeErr != nil { return fmt.Errorf("NATS is already enabled and active but its authenticated probe failed: %w",probeErr) }
		}
		return json.NewEncoder(os.Stdout).Encode(natsActivationReceipt{
			AlreadyActive: true, Service: natsActivationService, Enabled: true, Active: true,
			ServerFingerprint: serverMetadata.FingerprintSHA256, Probe: "mTLS_authorized_publish_subscribe",
		})
	}
	if enabled != "disabled" || active != "inactive" {
		return fmt.Errorf("NATS service has a mixed or externally managed state (enabled=%q active=%q); inspect and recover it before activation", enabled, active)
	}

	journal := natsActivationJournal{
		Version: 1, DeploymentID: identity.DeploymentID, NodeID: identity.NodeID,
		ServerFingerprint: serverMetadata.FingerprintSHA256,
		PreviousEnabled: enabled, PreviousActive: active, CreatedAt: time.Now().UTC(),
	}
	if err := writeNATSActivationJournal(journal); err != nil {
		return err
	}
	rollback := func(cause error) error {
		stopErr := runNATSSystemctl("stop", natsActivationService)
		disableErr := runNATSSystemctl("disable", natsActivationService)
		if stopErr == nil && disableErr == nil {
			if removeErr := removeNATSActivationJournal(); removeErr == nil {
				return cause
			} else {
				return fmt.Errorf("%w; rollback completed but activation journal cleanup failed: %v", cause, removeErr)
			}
		}
		return fmt.Errorf("%w; rollback incomplete (stop: %v; disable: %v); activation journal retained to block unattended service start", cause, stopErr, disableErr)
	}

	if err := runNATSSystemctl("daemon-reload"); err != nil {
		return rollback(fmt.Errorf("reload systemd before NATS activation: %w", err))
	}
	if err := runNATSSystemctl("start", natsActivationService); err != nil {
		return rollback(fmt.Errorf("start NATS service: %w", err))
	}
	activationResponder, err := startNATSActivationAuthResponder(identity, store)
	if err != nil {
		return rollback(fmt.Errorf("start short-lived probe-only NATS auth responder: %w", err))
	}
	defer activationResponder.Close()
	if err := probeNATSUntilReady(identity, clientCertificate, clientKey, trustBundle, readRevocationMaterial, natsActivationTimeout); err != nil {
		return rollback(fmt.Errorf("NATS did not pass its authenticated mTLS/authorization probe: %w", err))
	}
	if err := runNATSSystemctl("enable", natsActivationService); err != nil {
		return rollback(fmt.Errorf("enable NATS service after successful health probe: %w", err))
	}
	finalEnabled, finalActive, err := natsSystemdState()
	if err != nil || finalEnabled != "enabled" || finalActive != "active" {
		return rollback(fmt.Errorf("NATS service did not remain enabled and active after activation (enabled=%q active=%q err=%v)", finalEnabled, finalActive, err))
	}
	if err := removeNATSActivationJournal(); err != nil {
		return rollback(fmt.Errorf("finalize NATS activation journal: %w", err))
	}
	return json.NewEncoder(os.Stdout).Encode(natsActivationReceipt{
		Activated: true, Service: natsActivationService, Enabled: true, Active: true,
		ServerFingerprint: serverMetadata.FingerprintSHA256, Probe: "mTLS_authorized_publish_subscribe",
	})
}

// decodeNATSActivationRequest decodes and validates a NATS activation request.
func decodeNATSActivationRequest(reader io.Reader, target *natsActivationRequest) error {
	data, err := io.ReadAll(io.LimitReader(reader, (16<<10)+1))
	if err != nil {
		return fmt.Errorf("read NATS activation request: %w", err)
	}
	if len(data) == 0 || len(data) > 16<<10 {
		return errors.New("NATS activation request is empty or exceeds the size limit")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return errors.New("NATS activation request must be a JSON object")
	}
	for key := range fields {
		if key != "identity" && key != "Identity" && key != "confirm_fingerprint" && key != "ConfirmFingerprint" {
			return fmt.Errorf("NATS activation request contains unsupported field %q", key)
		}
	}
	identityJSON := fields["identity"]
	if len(identityJSON) == 0 {
		identityJSON = fields["Identity"]
	}
	fingerprintJSON := fields["confirm_fingerprint"]
	if len(fingerprintJSON) == 0 {
		fingerprintJSON = fields["ConfirmFingerprint"]
	}
	if len(identityJSON) == 0 || len(fingerprintJSON) == 0 {
		return errors.New("NATS activation request requires identity and confirm_fingerprint")
	}
	identityDecoder := json.NewDecoder(bytes.NewReader(identityJSON))
	identityDecoder.DisallowUnknownFields()
	if err := identityDecoder.Decode(&target.Identity); err != nil {
		return fmt.Errorf("decode NATS activation identity: %w", err)
	}
	var identityExtra any
	if err := identityDecoder.Decode(&identityExtra); err != io.EOF {
		return errors.New("NATS activation identity contains trailing data")
	}
	if err := json.Unmarshal(fingerprintJSON, &target.ConfirmFingerprint); err != nil {
		return fmt.Errorf("decode NATS activation fingerprint: %w", err)
	}
	return nil
}

// validateNATSActivationPrerequisites checks the host and certificate prerequisites for NATS activation.
func validateNATSActivationPrerequisites() error {
	info, err := os.Lstat(natsConfigPath)
	if err != nil {
		return fmt.Errorf("inspect protected NATS configuration: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0640 {
		return errors.New("NATS configuration must be a regular non-symlink file with mode 0640")
	}
	group, err := user.LookupGroup("nats")
	if err != nil {
		return fmt.Errorf("look up NATS service group: %w", err)
	}
	gid, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return errors.New("NATS service group has an invalid numeric ID")
	}
	var stat unix.Stat_t
	if err := unix.Lstat(natsConfigPath, &stat); err != nil {
		return fmt.Errorf("inspect NATS configuration ownership without following symlinks: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Gid != uint32(gid) {
		return errors.New("NATS configuration must be a regular root:nats file")
	}
	dir, _, err := openNATSActivationDirectory()
	if err != nil {
		return err
	}
	_ = dir.Close()
	if err := validateNATSUnitFile(); err != nil {
		return err
	}
	if err := validatePinnedNATSServer(); err != nil {
		return err
	}
	if err := validateNATSConfigWithPinnedServer(natsConfigPath); err != nil {
		return fmt.Errorf("validate installed NATS configuration: %w", err)
	}
	loadState, err := natsSystemctlOutput("show", natsActivationService, "--property=LoadState", "--value")
	if err != nil {
		return fmt.Errorf("inspect NATS systemd unit: %w", err)
	}
	if strings.TrimSpace(loadState) != "loaded" {
		return errors.New("NATS systemd unit is not installed and loaded")
	}
	return nil
}

// validateNATSUnitFile validates the installed NATS systemd unit file.
func validateNATSUnitFile() error {
	const unitPath = "/etc/systemd/system/euryphos-nats.service"
	info, err := os.Lstat(unitPath)
	if err != nil {
		return fmt.Errorf("inspect installed NATS systemd unit: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0644 {
		return errors.New("NATS systemd unit must be a regular non-symlink file with mode 0644")
	}
	var stat unix.Stat_t
	if err := unix.Lstat(unitPath, &stat); err != nil {
		return fmt.Errorf("inspect installed NATS systemd unit ownership without following symlinks: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Gid != 0 || stat.Size <= 0 || stat.Size > 64<<10 {
		return errors.New("NATS systemd unit must be a bounded root:root regular file")
	}
	content, err := os.ReadFile(unitPath)
	if err != nil {
		return fmt.Errorf("read installed NATS systemd unit: %w", err)
	}
	required := []string{
		"User=nats",
		"Group=nats",
		"ExecStart=/opt/euryphos/components/nats/v2.15.3/nats-server --config /etc/euryphos/nats/nats.conf",
		"ExecStartPre=+/opt/euryphos/current/euryphos-pki authorize-nats-start",
		"ExecStartPre=/usr/bin/test -r /etc/euryphos/pki/services/nats-internal_service_server/tls.key",
		"ExecStartPre=/usr/bin/test -r /etc/euryphos/pki/trust/trust-roots.pem",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
	}
	for _, value := range required {
		if !bytes.Contains(content, []byte(value)) {
			return fmt.Errorf("installed NATS systemd unit is missing required fail-closed setting %q", value)
		}
	}
	return nil
}

// natsSystemdState returns the current systemd state of the NATS service.
func natsSystemdState() (string, string, error) {
	enabled, err := natsSystemctlOutput("show", natsActivationService, "--property=UnitFileState", "--value")
	if err != nil {
		return "", "", fmt.Errorf("read NATS systemd enablement state: %w", err)
	}
	active, err := natsSystemctlOutput("show", natsActivationService, "--property=ActiveState", "--value")
	if err != nil {
		return "", "", fmt.Errorf("read NATS systemd active state: %w", err)
	}
	return strings.TrimSpace(enabled), strings.TrimSpace(active), nil
}

// natsSystemctlOutput returns normalized output from a systemctl query.
func natsSystemctlOutput(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "/usr/bin/systemctl", args...)
	var output bytes.Buffer
	command.Stdout, command.Stderr = &output, &output
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("systemctl %s: %s: %w", strings.Join(args, " "), strings.TrimSpace(output.String()), err)
	}
	return output.String(), nil
}

// runNATSSystemctl runs a bounded systemctl operation for NATS.
func runNATSSystemctl(args ...string) error {
	_, err := natsSystemctlOutput(args...)
	return err
}

// probeNATSUntilReady waits until the NATS listener accepts the expected TLS identity.
func probeNATSUntilReady(identity pki.Identity, clientCertificate, clientKey, trustBundle []byte, readRevocationMaterial func() ([]byte, []byte, error), timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		connection, err := natsclient.ConnectAndProbe(natsclient.Config{
			DeploymentID: identity.DeploymentID,
			NodeID: identity.NodeID,
			BrokerIdentities: []string{"spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/nats"},
			ClientCertificatePEM: clientCertificate,
			ClientPrivateKeyPEM: clientKey,
			TrustedRootsPEM: trustBundle,
			ReadRevocationMaterial: readRevocationMaterial,
		})
		if err == nil {
			connection.Close()
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for the authorized NATS probe: %w", lastErr)
}

// writeNATSActivationJournal writes the durable NATS activation journal.
func writeNATSActivationJournal(journal natsActivationJournal) error {
	dir, gid, err := openNATSActivationDirectory()
	if err != nil {
		return err
	}
	defer dir.Close()
	payload, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	var nonce [8]byte
	if _, err := unix.Getrandom(nonce[:], 0); err != nil {
		return fmt.Errorf("generate NATS activation journal name: %w", err)
	}
	tempName := ".activation.pending." + hex.EncodeToString(nonce[:])
	fd, err := unix.Openat(int(dir.Fd()), tempName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return fmt.Errorf("create NATS activation journal: %w", err)
	}
	file := os.NewFile(uintptr(fd), tempName)
	defer file.Close()
	if _, err := file.Write(payload); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("write NATS activation journal: %w", err)
	}
	if err := file.Chown(0, int(gid)); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("set NATS activation journal ownership: %w", err)
	}
	if err := file.Chmod(0640); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("set NATS activation journal permissions: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("sync NATS activation journal: %w", err)
	}
	if err := unix.Renameat2(int(dir.Fd()), tempName, int(dir.Fd()), filepath.Base(natsActivationJournalPath), unix.RENAME_NOREPLACE); err != nil {
		_ = unix.Unlinkat(int(dir.Fd()), tempName, 0)
		return fmt.Errorf("install NATS activation journal without replacement: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return fmt.Errorf("sync NATS activation journal directory: %w", err)
	}
	if err := writeSystemActivationPermit(natsActivationPermitName, payload, nil, time.Now().UTC()); err != nil {
		return fmt.Errorf("issue one-use permit for the journaled NATS systemd start: %w", err)
	}
	return nil
}

// openNATSActivationDirectory opens and validates the protected NATS activation directory.
func openNATSActivationDirectory() (*os.File, uint32, error) {
	if err := ensureNoSymlinkPath(natsConfigDirectory); err != nil {
		return nil, 0, fmt.Errorf("inspect NATS activation directory path: %w", err)
	}
	group, err := user.LookupGroup("nats")
	if err != nil {
		return nil, 0, fmt.Errorf("look up NATS group for activation journal: %w", err)
	}
	gidValue, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return nil, 0, errors.New("NATS group has an invalid numeric ID")
	}
	gid := uint32(gidValue)
	fd, err := unix.Open(natsConfigDirectory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("open NATS activation directory without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, 0, fmt.Errorf("inspect NATS activation directory: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != 0 || stat.Gid != gid || stat.Mode&07777 != 0750 {
		_ = unix.Close(fd)
		return nil, 0, errors.New("NATS activation directory must be root:nats mode 0750")
	}
	return os.NewFile(uintptr(fd), natsConfigDirectory), gid, nil
}

// readNATSActivationJournal reads the protected NATS activation journal.
func readNATSActivationJournal() ([]byte, error) {
	dir, gid, err := openNATSActivationDirectory()
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name := filepath.Base(natsActivationJournalPath)
	var before unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != 0 || before.Gid != gid || before.Mode&07777 != 0640 || before.Size <= 0 || before.Size > 16<<10 {
		return nil, errors.New("NATS activation journal is not a bounded root:nats regular file")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open NATS activation journal without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	var after unix.Stat_t
	if err := unix.Fstat(fd, &after); err != nil {
		return nil, err
	}
	if after.Dev != before.Dev || after.Ino != before.Ino || after.Uid != 0 || after.Gid != gid ||
		after.Mode&unix.S_IFMT != unix.S_IFREG || after.Mode&07777 != 0640 || after.Size != before.Size {
		return nil, errors.New("NATS activation journal changed during secure open")
	}
	return io.ReadAll(io.LimitReader(file, (16<<10)+1))
}

// removeNATSActivationJournal removes the completed NATS activation journal.
func removeNATSActivationJournal() error {
	dir, gid, err := openNATSActivationDirectory()
	if err != nil {
		return err
	}
	defer dir.Close()
	var stat unix.Stat_t
	err = unix.Fstatat(int(dir.Fd()), filepath.Base(natsActivationJournalPath), &stat, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return removeSystemActivationPermit(natsActivationPermitName)
	}
	if err != nil {
		return fmt.Errorf("inspect NATS activation journal without following symlinks: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 || stat.Gid != gid || stat.Mode&07777 != 0640 {
		return errors.New("NATS activation journal is not a protected root:nats regular file")
	}
	if err := unix.Unlinkat(int(dir.Fd()), filepath.Base(natsActivationJournalPath), 0); err != nil {
		return fmt.Errorf("remove NATS activation journal: %w", err)
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	return removeSystemActivationPermit(natsActivationPermitName)
}

// validateNATSActivationJournal validates the state and fields of a NATS activation journal.
func validateNATSActivationJournal(journal natsActivationJournal) error {
	if journal.Version != 1 || journal.PreviousEnabled != "disabled" || journal.PreviousActive != "inactive" {
		return errors.New("unsupported version or unexpected pre-activation systemd state")
	}
	if strings.TrimSpace(journal.DeploymentID) == "" || strings.TrimSpace(journal.NodeID) == "" ||
		journal.CreatedAt.IsZero() || len(journal.ServerFingerprint) != 64 {
		return errors.New("required deployment, node, timestamp or fingerprint field is missing")
	}
	if _, err := hex.DecodeString(journal.ServerFingerprint); err != nil {
		return errors.New("server fingerprint is not hexadecimal")
	}
	return nil
}

// runAuthorizeNATSStart permits only the one systemd start explicitly journaled by Setup.
func runAuthorizeNATSStart(args []string) error {
	if os.Geteuid() != 0 { return errors.New("NATS start authorization requires root privileges") }
	if len(args) != 0 { return errors.New("usage: euryphos-pki authorize-nats-start") }
	journal, err := readNATSActivationJournal()
	if errors.Is(err, os.ErrNotExist) {
		present, permitErr := systemActivationPermitExists(natsActivationPermitName)
		if permitErr != nil { return permitErr }
		if present { return errors.New("orphaned NATS activation permit exists without its durable journal") }
		return json.NewEncoder(os.Stdout).Encode(map[string]string{"state":"normal_start"})
	}
	if err != nil { return fmt.Errorf("read pending NATS activation journal before systemd start: %w", err) }
	var activation natsActivationJournal
	decoder := json.NewDecoder(bytes.NewReader(journal))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&activation); err != nil { return errors.New("pending NATS activation journal is malformed") }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return errors.New("pending NATS activation journal contains trailing data") }
	if err := validateNATSActivationJournal(activation); err != nil { return fmt.Errorf("pending NATS activation journal is invalid: %w",err) }
	consumed, err := consumeSystemActivationPermit(natsActivationPermitName, journal, nil, time.Now().UTC())
	if err != nil { return fmt.Errorf("NATS systemd start permit was rejected: %w",err) }
	if !consumed { return errors.New("NATS activation journal is pending without a live one-use systemd start permit; recover activation before starting the broker") }
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"state":"authorized_activation_start"})
}

// runRecoverNATSActivation recovers an interrupted NATS activation.
func runRecoverNATSActivation(args []string) error {
	if os.Geteuid() != 0 {
		return errors.New("NATS activation recovery requires root privileges")
	}
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki recover-nats-activation")
	}
	payload, err := readNATSActivationJournal()
	if errors.Is(err, os.ErrNotExist) {
		if err := removeSystemActivationPermit(natsActivationPermitName); err != nil { return fmt.Errorf("remove orphaned NATS activation permit: %w",err) }
		return json.NewEncoder(os.Stdout).Encode(natsRecoveryReceipt{Recovered: false, Service: natsActivationService, State: "no_pending_activation"})
	}
	if err != nil {
		return fmt.Errorf("read protected NATS activation journal: %w", err)
	}
	var journal natsActivationJournal
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&journal); err != nil {
		return errors.New("NATS activation journal is invalid; refusing automatic recovery")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("NATS activation journal contains trailing data; refusing automatic recovery")
	}
	if err := validateNATSActivationJournal(journal); err != nil {
		return fmt.Errorf("NATS activation journal is invalid; refusing automatic recovery: %w", err)
	}
	stopErr := runNATSSystemctl("stop", natsActivationService)
	disableErr := runNATSSystemctl("disable", natsActivationService)
	if stopErr != nil || disableErr != nil {
		return fmt.Errorf("NATS recovery could not restore disabled/stopped state (stop: %v; disable: %v); journal retained", stopErr, disableErr)
	}
	if err := removeNATSActivationJournal(); err != nil {
		return fmt.Errorf("NATS service was restored to disabled/stopped but journal cleanup failed: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(natsRecoveryReceipt{Recovered: true, Service: natsActivationService, State: "disabled_stopped"})
}
