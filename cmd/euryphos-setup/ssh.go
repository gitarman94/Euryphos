package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var (
	errHostKeyApprovalRequired = errors.New("remote SSH host key requires explicit approval")
	errRemoteCommandTimeout = errors.New("remote command timed out")
	hostPattern                = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,252}$")
	
)

type targetState struct {
	Host                 string `json:"host"`
	Port                 int    `json:"port"`
	Username             string `json:"username"`
	OS                   string `json:"os"`
	Distribution         string `json:"distribution"`
	Version              string `json:"version"`
	PackageManager       string `json:"package_manager"`
	SELinuxMode          string `json:"selinux_mode,omitempty"`
	Architecture         string `json:"architecture"`
	CanRoot              bool   `json:"can_root"`
	Connected            bool   `json:"connected"`
	Fingerprint          string `json:"fingerprint,omitempty"`
	SSHKeyExchange           string `json:"ssh_key_exchange,omitempty"`
	SSHHostKeyAlgorithm      string `json:"ssh_host_key_algorithm,omitempty"`
	SSHUserAuthAlgorithm     string `json:"ssh_user_auth_algorithm,omitempty"`
	SSHUserAuthMethod        string `json:"ssh_user_auth_method,omitempty"`
	SSHClientToServerCipher  string `json:"ssh_client_to_server_cipher,omitempty"`
	SSHServerToClientCipher  string `json:"ssh_server_to_client_cipher,omitempty"`
	SSHClientToServerMAC     string `json:"ssh_client_to_server_mac,omitempty"`
	SSHServerToClientMAC     string `json:"ssh_server_to_client_mac,omitempty"`
	NeedsTrust           bool   `json:"needs_trust"`
	ExistingInstallation bool   `json:"existing_installation"`
	CPUCount             int    `json:"cpu_count"`
	MemoryBytes          uint64 `json:"memory_bytes"`
	MemorySource         string `json:"memory_source"`
	DiskTotalBytes       uint64 `json:"disk_total_bytes"`
	DiskFreeBytes        uint64 `json:"disk_free_bytes"`
	HTTPSPort            int    `json:"https_port"`
	HTTPSPortAvailable   bool   `json:"https_port_available"`
	GitHubAccess         string `json:"github_access"`
	PackageMirrors       string `json:"package_mirrors"`
	PackageMirrorDetail  string `json:"package_mirror_detail,omitempty"`
}

type targetConnection struct {
	client     *ssh.Client
	state      targetState
	useSudo    bool
	authCloser io.Closer
}

type pendingTarget struct {
	host        string
	port        int
	username    string
	authMethod  string
	auth        []ssh.AuthMethod
	authCloser  io.Closer
	publicKey   ssh.PublicKey
	fingerprint string
}

type connectRequest struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	Username        string `json:"username"`
	AuthMethod      string `json:"auth_method"`
	Password        string `json:"password"`
	UserCertificate string `json:"user_certificate"`
	UserCAKey       string `json:"user_ca_key"`
}

// validSSHUsername validates the SSH username for a Setup target.
func validSSHUsername(username string) bool {
	if len(username) < 1 || len(username) > 128 || strings.HasPrefix(username, "-") {
		return false
	}
	for _, r := range username {
		if strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.@\\-$", r) {
			continue
		}
		return false
	}
	return true
}

// connectTarget connects to a remote Setup target using verified SSH.
func (a *setupApp) connectTarget(req connectRequest) (targetState, error) {
	a.mu.Lock()
	if a.installing {
		a.mu.Unlock()
		return targetState{}, errors.New("cannot change the SSH target while an installation is running")
	}
	a.plan = nil
	a.handoff = nil
	if a.pending != nil && a.pending.authCloser != nil {
		_ = a.pending.authCloser.Close()
	}
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	a.mu.Unlock()
	req.Host = strings.TrimSpace(req.Host)
	req.Username = strings.TrimSpace(req.Username)
	if !hostPattern.MatchString(req.Host) || strings.Contains(req.Host, "..") {
		return targetState{}, errors.New("enter a valid hostname or IP address")
	}
	if req.Port == 0 {
		req.Port = 22
	}
	if req.Port < 1 || req.Port > 65535 {
		return targetState{}, errors.New("SSH port must be between 1 and 65535")
	}
	if !validSSHUsername(req.Username) {
		return targetState{}, errors.New("enter a valid SSH username")
	}

	var controllerSigner ssh.Signer
	if req.AuthMethod == "ssh_certificate" {
		var signerErr error
		controllerSigner, signerErr = a.controllerSSHSigner()
		if signerErr != nil {
			return targetState{}, fmt.Errorf("initialize Setup controller SSH identity: %w", signerErr)
		}
	}
	auth, authCloser, err := buildAuthMethods(req, controllerSigner)
	if err != nil {
		return targetState{}, err
	}
	address := net.JoinHostPort(req.Host, fmt.Sprint(req.Port))
	hostKeyCallback, verifiedFingerprint := a.knownHostCallback()
	client, negotiated, err := dialSSH(address, &ssh.ClientConfig{
		User: req.Username, Auth: auth, HostKeyCallback: hostKeyCallback,
		Timeout: 15 * time.Second,
	})
	if err != nil {
		a.mu.Lock()
		pendingKey := a.pendingKey
		pendingHost := a.pendingKeyHost
		a.mu.Unlock()
		if pendingKey != nil && pendingHost != "" {
			a.mu.Lock()
			a.pending = &pendingTarget{
				host: req.Host, port: req.Port, username: req.Username,
				authMethod: req.AuthMethod, auth: auth, authCloser: authCloser, publicKey: pendingKey,
				fingerprint: ssh.FingerprintSHA256(pendingKey),
			}
			a.mu.Unlock()
			return targetState{
				Host: req.Host, Port: req.Port, Username: req.Username,
				Fingerprint: ssh.FingerprintSHA256(pendingKey), NeedsTrust: true,
			}, errHostKeyApprovalRequired
		}
		if authCloser != nil { _ = authCloser.Close() }
		return targetState{}, fmt.Errorf("SSH connection failed: %w", err)
	}

	state, useSudo, err := inspectTarget(client, req.Host, req.Port, req.Username)
	if err != nil {
		_ = client.Close()
		if authCloser != nil { _ = authCloser.Close() }
		return targetState{}, err
	}
	state.Fingerprint = *verifiedFingerprint
	applySSHNegotiatedAlgorithms(&state, negotiated)
	applySSHUserAuthentication(&state, req.AuthMethod)
	a.mu.Lock()
	a.closeTargetLocked()
	a.target = &targetConnection{client: client, state: state, useSudo: useSudo, authCloser: authCloser}
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	a.mu.Unlock()
	return state, nil
}

// controllerSSHSigner creates one ephemeral composite SSH identity for this Setup process.
func (a *setupApp) controllerSSHSigner() (ssh.Signer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sshUserSigner != nil {
		return a.sshUserSigner, nil
	}
	privateKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral composite SSH identity: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("initialize ephemeral composite SSH signer: %w", err)
	}
	if signer.PublicKey().Type() != ssh.KeyAlgoMLDSA44Ed25519 {
		return nil, fmt.Errorf("generated Setup controller identity is not %s", ssh.KeyAlgoMLDSA44Ed25519)
	}
	a.sshUserSigner = signer
	return signer, nil
}

// buildAuthMethods validates the controller's short-lived SSH user certificate
// before creating its authentication method. The private key never enters the
// browser request; it is generated and retained by the Setup controller.
func buildAuthMethods(req connectRequest, controllerSigner ssh.Signer) ([]ssh.AuthMethod, io.Closer, error) {
	switch req.AuthMethod {
	case "password":
		if req.Password == "" || len(req.Password) > 4096 {
			return nil, nil, errors.New("enter the SSH account password")
		}
		return []ssh.AuthMethod{ssh.Password(req.Password)}, nil, nil
	case "ssh_certificate":
		if controllerSigner == nil || controllerSigner.PublicKey().Type() != ssh.KeyAlgoMLDSA44Ed25519 {
			return nil, nil, fmt.Errorf("Setup controller identity must use %s", ssh.KeyAlgoMLDSA44Ed25519)
		}
		if req.UserCertificate == "" || len(req.UserCertificate) > 16<<10 {
			return nil, nil, errors.New("paste the signed SSH user certificate for this Setup controller")
		}
		if req.UserCAKey == "" || len(req.UserCAKey) > 4<<10 {
			return nil, nil, errors.New("paste the trusted SSH user CA public key")
		}
		certificateKey, _, _, certificateRest, err := ssh.ParseAuthorizedKey([]byte(req.UserCertificate))
		if err != nil || len(bytes.TrimSpace(certificateRest)) != 0 {
			return nil, nil, errors.New("the SSH user certificate must be one valid OpenSSH certificate line")
		}
		certificate, ok := certificateKey.(*ssh.Certificate)
		if !ok || certificate.CertType != ssh.UserCert {
			return nil, nil, errors.New("the supplied SSH certificate is not a user certificate")
		}
		if certificate.Key.Type() != ssh.KeyAlgoMLDSA44Ed25519 ||
			certificate.SignatureKey == nil ||
			certificate.SignatureKey.Type() != ssh.KeyAlgoMLDSA44Ed25519 {
			return nil, nil, fmt.Errorf("SSH user certificates require %s subject and CA signatures", ssh.KeyAlgoMLDSA44Ed25519)
		}
		if certificate.ValidBefore == ssh.CertTimeInfinity {
			return nil, nil, errors.New("SSH user certificate must have a finite expiration time")
		}
		if certificate.ValidBefore < certificate.ValidAfter ||
			certificate.ValidBefore-certificate.ValidAfter > uint64((15*time.Minute)/time.Second) {
			return nil, nil, errors.New("SSH user certificate validity must not exceed 15 minutes")
		}
		if len(certificate.Permissions.Extensions) != 0 {
			return nil, nil, errors.New("SSH user certificate must not grant forwarding, PTY or other extension permissions")
		}
		if len(certificate.Permissions.CriticalOptions) != 0 {
			return nil, nil, errors.New("SSH user certificate must not contain critical-option overrides")
		}
		caKey, _, _, caRest, err := ssh.ParseAuthorizedKey([]byte(req.UserCAKey))
		if err != nil || len(bytes.TrimSpace(caRest)) != 0 || caKey.Type() != ssh.KeyAlgoMLDSA44Ed25519 {
			return nil, nil, fmt.Errorf("the trusted SSH user CA must be one %s public key", ssh.KeyAlgoMLDSA44Ed25519)
		}
		if !bytes.Equal(certificate.SignatureKey.Marshal(), caKey.Marshal()) {
			return nil, nil, errors.New("the SSH user certificate was not issued by the supplied trusted user CA")
		}
		checker := ssh.CertChecker{
			IsUserAuthority: func(candidate ssh.PublicKey) bool {
				return bytes.Equal(candidate.Marshal(), caKey.Marshal())
			},
		}
		if err := checker.CheckCert(req.Username, certificate); err != nil {
			return nil, nil, fmt.Errorf("SSH user certificate validation failed: %w", err)
		}
		certificateSigner, err := ssh.NewCertSigner(certificate, controllerSigner)
		if err != nil {
			return nil, nil, fmt.Errorf("the SSH user certificate does not match the Setup controller's ephemeral private key: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(certificateSigner)}, nil, nil
	default:
		return nil, nil, errors.New("select SSH user-certificate or temporary password authentication")
	}
}

// hybridSSHClientConfig returns a copy that permits only hybrid key exchange
// and the interoperable ML-DSA-44 + Ed25519 composite host signature.
func hybridSSHClientConfig(config *ssh.ClientConfig) (*ssh.ClientConfig, error) {
	if config == nil {
		return nil, errors.New("SSH client configuration is required")
	}
	supported := ssh.SupportedAlgorithms()
	if !containsSSHAlgorithm(supported.KeyExchanges, ssh.KeyExchangeMLKEM768X25519) {
		return nil, errors.New("this SSH implementation does not support the required ML-KEM-768/X25519 hybrid key exchange")
	}
	if !containsSSHAlgorithm(supported.HostKeys, ssh.KeyAlgoMLDSA44Ed25519) ||
		!containsSSHAlgorithm(supported.PublicKeyAuths, ssh.KeyAlgoMLDSA44Ed25519) {
		return nil, errors.New("this SSH implementation does not support the required ML-DSA-44/Ed25519 composite host and user signatures")
	}
	strict := *config
	strict.Config.KeyExchanges = []string{ssh.KeyExchangeMLKEM768X25519}
	strict.HostKeyAlgorithms = []string{ssh.KeyAlgoMLDSA44Ed25519}
	return &strict, nil
}

func containsSSHAlgorithm(algorithms []string, required string) bool {
	for _, algorithm := range algorithms {
		if algorithm == required {
			return true
		}
	}
	return false
}

// dialSSH opens an SSH connection and verifies the negotiated hybrid key exchange.
func dialSSH(address string, config *ssh.ClientConfig) (*ssh.Client, ssh.NegotiatedAlgorithms, error) {
	strictConfig, err := hybridSSHClientConfig(config)
	if err != nil {
		return nil, ssh.NegotiatedAlgorithms{}, err
	}
	conn, err := net.DialTimeout("tcp", address, 10*time.Second)
	if err != nil {
		return nil, ssh.NegotiatedAlgorithms{}, err
	}
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	clientConn, chans, reqs, err := ssh.NewClientConn(conn, address, strictConfig)
	if err != nil {
		_ = conn.Close()
		return nil, ssh.NegotiatedAlgorithms{}, sshCompatibilityError(err)
	}
	metadata, ok := clientConn.(ssh.AlgorithmsConnMetadata)
	if !ok {
		_ = clientConn.Close()
		return nil, ssh.NegotiatedAlgorithms{}, errors.New("SSH implementation did not expose negotiated algorithm metadata")
	}
	negotiated := metadata.Algorithms()
	if negotiated.KeyExchange != ssh.KeyExchangeMLKEM768X25519 {
		_ = clientConn.Close()
		return nil, ssh.NegotiatedAlgorithms{}, fmt.Errorf("SSH peer negotiated unexpected key exchange %q; required %q", negotiated.KeyExchange, ssh.KeyExchangeMLKEM768X25519)
	}
	if negotiated.HostKey != ssh.KeyAlgoMLDSA44Ed25519 {
		_ = clientConn.Close()
		return nil, ssh.NegotiatedAlgorithms{}, fmt.Errorf("SSH peer negotiated unexpected host signature %q; required %q", negotiated.HostKey, ssh.KeyAlgoMLDSA44Ed25519)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(clientConn, chans, reqs), negotiated, nil
}

// sshCompatibilityError turns a strict-algorithm negotiation failure into
// an actionable deployment diagnostic. It never retries with weaker algorithms.
func sshCompatibilityError(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(strings.ToLower(err.Error()), "no common algorithm") {
		return fmt.Errorf("SSH target does not support the required hybrid ML-KEM-768/X25519 key exchange and ML-DSA-44/Ed25519 composite host signature; OpenSSH 10.6+ or a compatible implementation is required. Classical fallback is disabled: %w", err)
	}
	return err
}

// applySSHNegotiatedAlgorithms records only public algorithm identifiers from
// the authenticated SSH session; no credentials or key material are retained.
func applySSHNegotiatedAlgorithms(state *targetState, negotiated ssh.NegotiatedAlgorithms) {
	state.SSHKeyExchange = negotiated.KeyExchange
	state.SSHHostKeyAlgorithm = negotiated.HostKey
	state.SSHClientToServerCipher = negotiated.Write.Cipher
	state.SSHServerToClientCipher = negotiated.Read.Cipher
	state.SSHClientToServerMAC = negotiated.Write.MAC
	state.SSHServerToClientMAC = negotiated.Read.MAC
}

// applySSHUserAuthentication records the authentication mode used by a
// successful SSH connection. Public-key auth is composite ML-DSA/Ed25519;
// password auth is protected by the already-established hybrid KEX.
func applySSHUserAuthentication(state *targetState, method string) {
	switch method {
	case "ssh_certificate":
		state.SSHUserAuthMethod = "publickey"
		state.SSHUserAuthAlgorithm = ssh.KeyAlgoMLDSA44Ed25519
	case "password":
		state.SSHUserAuthMethod = "password"
		state.SSHUserAuthAlgorithm = ""
	}
}

// knownHostCallback verifies the target host key against the known-hosts store.
func (a *setupApp) knownHostCallback() (ssh.HostKeyCallback, *string) {
	var verifiedFingerprint string
	callback, err := knownhosts.New(a.knownHostsPath)
	if err != nil {
		return func(string, net.Addr, ssh.PublicKey) error {
			return fmt.Errorf("load Setup controller known-hosts file: %w", err)
		}, &verifiedFingerprint
	}
	return func(host string, remote net.Addr, key ssh.PublicKey) error {
		err := callback(host, remote, key)
		if err == nil {
			verifiedFingerprint = ssh.FingerprintSHA256(key)
			return nil
		}
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) && len(keyErr.Want) == 0 {
			a.mu.Lock()
			a.pendingKey = key
			a.pendingKeyHost = host
			a.mu.Unlock()
			return errHostKeyApprovalRequired
		}
		return fmt.Errorf("SSH host-key verification failed (a changed or invalid host key is not accepted): %w", err)
	}, &verifiedFingerprint
}

// approvePendingHostKey records an explicitly approved target host key.
func (a *setupApp) approvePendingHostKey(fingerprint string) error {
	a.mu.Lock()
	pending := a.pending
	pendingHost := a.pendingKeyHost
	knownHostsPath := a.knownHostsPath
	if pending == nil || pending.publicKey == nil || pendingHost == "" {
		a.mu.Unlock()
		return errors.New("there is no pending SSH host key to approve")
	}
	expected := ssh.FingerprintSHA256(pending.publicKey)
	if fingerprint == "" || fingerprint != expected || fingerprint != pending.fingerprint {
		a.mu.Unlock()
		return errors.New("host-key fingerprint did not match the pending remote server")
	}
	pendingCopy := *pending
	a.mu.Unlock()

	line := knownhosts.Line([]string{pendingHost}, pendingCopy.publicKey) + string([]byte{10})
	file, err := os.OpenFile(knownHostsPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("save trusted SSH host key: %w", err)
	}
	if _, err := io.WriteString(file, line); err != nil {
		_ = file.Close()
		return fmt.Errorf("save trusted SSH host key: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close trusted SSH host key file: %w", err)
	}

	address := net.JoinHostPort(pendingCopy.host, fmt.Sprint(pendingCopy.port))
	hostKeyCallback, verifiedFingerprint := a.knownHostCallback()
	cfg := &ssh.ClientConfig{
		User: pendingCopy.username, Auth: pendingCopy.auth,
		HostKeyCallback: hostKeyCallback, Timeout: 15 * time.Second,
	}
	client, negotiated, err := dialSSH(address, cfg)
	if err != nil {
		return fmt.Errorf("SSH connection failed after host-key approval: %w", err)
	}
	state, useSudo, err := inspectTarget(client, pendingCopy.host, pendingCopy.port, pendingCopy.username)
	if err != nil {
		_ = client.Close()
		return err
	}
	if *verifiedFingerprint == "" || *verifiedFingerprint != fingerprint {
		_ = client.Close()
		return errors.New("the established SSH host key did not match the explicitly approved fingerprint")
	}
	state.Fingerprint = *verifiedFingerprint
	applySSHNegotiatedAlgorithms(&state, negotiated)
	applySSHUserAuthentication(&state, pendingCopy.authMethod)

	a.mu.Lock()
	if a.pending != pending || a.pendingKeyHost != pendingHost {
		a.mu.Unlock()
		_ = client.Close()
		return errors.New("the pending SSH target changed during host-key approval; reconnect and verify it again")
	}
	a.closeTargetLocked()
	a.target = &targetConnection{client: client, state: state, useSudo: useSudo, authCloser: pendingCopy.authCloser}
	a.pending = nil
	a.pendingKey = nil
	a.pendingKeyHost = ""
	a.mu.Unlock()
	return nil
}
// classifySetupTarget classifies the remote host for supported Setup operations.
func classifySetupTarget(id, version string, hasSystemd, hasAPT, hasDNF bool, selinuxMode string) (osName, packageManager string, err error) {
	id = strings.ToLower(strings.TrimSpace(id))
	version = strings.TrimSpace(version)
	switch id {
	case "debian":
		if version != "13" {
			return "", "", fmt.Errorf("unsupported target: found %s %s; Debian 13 is the supported Debian server release", id, version)
		}
		if !hasSystemd || !hasAPT {
			return "", "", errors.New("Debian 13 target must have systemd and apt-get available")
		}
		return "Debian", "apt", nil
	case "rhel", "rocky", "almalinux":
		validVersion, _ := regexp.MatchString("^(9|10)(\\.[0-9]+)?$", version)
		if !validVersion {
			return "", "", fmt.Errorf("unsupported target: found %s %s; RHEL, Rocky Linux and AlmaLinux major versions 9 and 10 are the supported Red Hat-family targets", id, version)
		}
		if !hasSystemd || !hasDNF {
			return "", "", errors.New("RHEL-family target must have systemd and dnf available")
		}
		switch selinuxMode {
		case "Enforcing", "Permissive":
		case "Disabled":
			return "", "", errors.New("SELinux is disabled on the target; Euryphos requires SELinux Enforcing or Permissive and will not change the host SELinux mode")
		default:
			return "", "", fmt.Errorf("could not establish SELinux mode on RHEL-family target (reported %q)", selinuxMode)
		}
		switch id {
		case "rhel":
			osName = "Red Hat Enterprise Linux"
		case "rocky":
			osName = "Rocky Linux"
		case "almalinux":
			osName = "AlmaLinux"
		}
		return osName, "dnf", nil
	default:
		return "", "", fmt.Errorf("unsupported target: distribution %q version %q is not supported by the Euryphos server installer", id, version)
	}
}

const (
	targetUIDMarker          = "__EURYPHOS_UID__="
	targetSudoUIDMarker      = "__EURYPHOS_SUDO_UID__="
	targetPlatformIDMarker   = "__EURYPHOS_PLATFORM_ID__="
	targetPlatformVersionMarker = "__EURYPHOS_PLATFORM_VERSION__="
	targetSystemdMarker      = "__EURYPHOS_SYSTEMD__="
	targetAPTMarker          = "__EURYPHOS_APT__="
	targetDNFMarker          = "__EURYPHOS_DNF__="
	targetSELinuxModeMarker  = "__EURYPHOS_SELINUX_MODE__="
	targetExistingMarker     = "__EURYPHOS_EXISTING__="
)

// targetInspectionFacts contains the exact values emitted by inspectTarget's
// marker-prefixed remote shell command. Markers include the trailing "=" so
// captureValue returns the value, not a leading delimiter.
type targetInspectionFacts struct {
	UID                  string
	SudoUID              string
	Distribution         string
	Version              string
	SystemdPath          string
	APTPath              string
	DNFPath              string
	SELinuxMode          string
	ExistingInstallation string
}

func parseTargetInspectionFacts(output string) targetInspectionFacts {
	return targetInspectionFacts{
		UID:                  captureValue(output, targetUIDMarker),
		SudoUID:              captureValue(output, targetSudoUIDMarker),
		Distribution:         captureValue(output, targetPlatformIDMarker),
		Version:              captureValue(output, targetPlatformVersionMarker),
		SystemdPath:          captureValue(output, targetSystemdMarker),
		APTPath:              captureValue(output, targetAPTMarker),
		DNFPath:              captureValue(output, targetDNFMarker),
		SELinuxMode:          captureValue(output, targetSELinuxModeMarker),
		ExistingInstallation: captureValue(output, targetExistingMarker),
	}
}

// inspectTarget collects the remote host facts required by Setup.
func inspectTarget(client *ssh.Client, host string, port int, username string) (targetState, bool, error) {
	command := "set -eu; " +
		"printf '__EURYPHOS_UID__='; id -u; " +
		"printf '__EURYPHOS_SUDO_UID__='; sudo -n id -u 2>/dev/null || true; " +
		". /etc/os-release; " +
		"printf '__EURYPHOS_PLATFORM_ID__=%s\\n' \"${ID:-}\"; " +
		"printf '__EURYPHOS_PLATFORM_VERSION__=%s\\n' \"${VERSION_ID:-}\"; " +
		"printf '__EURYPHOS_SYSTEMD__='; command -v systemctl || true; " +
		"printf '__EURYPHOS_APT__='; command -v apt-get || true; " +
		"printf '__EURYPHOS_DNF__='; command -v dnf || true; " +
		"printf '__EURYPHOS_SELINUX_MODE__='; if command -v getenforce >/dev/null 2>&1; then getenforce; else echo unavailable; fi; " +
		"printf '__EURYPHOS_EXISTING__='; if [ -x /opt/euryphos/current/euryphos-server ] || [ -f /etc/systemd/system/euryphos.service ] || [ -s /var/lib/euryphos/deployment/manifest.json ]; then echo yes; else echo no; fi"
	output, err := remoteOutput(client, command)
	if err != nil {
		return targetState{}, false, fmt.Errorf("could not inspect the remote server: %w", err)
	}
	facts := parseTargetInspectionFacts(output)
	uid := facts.UID
	sudoUID := facts.SudoUID
	canRoot := uid == "0" || sudoUID == "0"
	id := facts.Distribution
	version := facts.Version
	hasSystemd := strings.HasPrefix(facts.SystemdPath, "/")
	hasAPT := strings.HasPrefix(facts.APTPath, "/")
	hasDNF := strings.HasPrefix(facts.DNFPath, "/")
	selinuxMode := facts.SELinuxMode
	osName, packageManager, platformErr := classifySetupTarget(id, version, hasSystemd, hasAPT, hasDNF, selinuxMode)
	if platformErr != nil {
		return targetState{}, false, platformErr
	}
	if packageManager == "apt" {
		selinuxMode = "not-applicable"
	}
	archOut, err := remoteOutput(client, "uname -m")
	if err != nil {
		return targetState{}, false, fmt.Errorf("could not read remote architecture: %w", err)
	}
	arch := strings.TrimSpace(archOut)
	if !canRoot {
		return targetState{}, false, errors.New("the SSH account must be root or have non-interactive sudo access to root")
	}
	existing := facts.ExistingInstallation == "yes"
	state := targetState{
		Host: host, Port: port, Username: username, OS: osName,
		Distribution: id, Version: version, PackageManager: packageManager,
		SELinuxMode: selinuxMode, Architecture: arch, CanRoot: true,
		Connected: true, ExistingInstallation: existing,
	}
	if err := inspectTargetPreflight(client, &state, uid != "0", false, ""); err != nil {
		return targetState{}, false, err
	}
	return state, uid != "0", nil
}

const targetPreflightScript = `set -euo pipefail
verify_mirrors="${1:-0}"
package_manager="${2:-}"
source_sha="${3:-}"

detect_cpu_count() {
  local count quota period limited quota_file period_file
  count="$(nproc 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || printf '1')"
  [[ "$count" =~ ^[0-9]+$ ]] || count=1
  if [[ -r /sys/fs/cgroup/cpu.max ]]; then
    read -r quota period < /sys/fs/cgroup/cpu.max || true
    if [[ "$quota" != "max" && "$quota" =~ ^[0-9]+$ && "$period" =~ ^[0-9]+$ && "$period" -gt 0 ]]; then
      limited=$(( (quota + period - 1) / period ))
      (( limited < 1 )) && limited=1
      (( limited < count )) && count="$limited"
    fi
  else
    for quota_file in /sys/fs/cgroup/cpu/cpu.cfs_quota_us /sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us; do
      [[ -r "$quota_file" ]] || continue
      quota="$(cat "$quota_file" 2>/dev/null || true)"
      period_file="$(dirname "$quota_file")/cpu.cfs_period_us"
      period="$(cat "$period_file" 2>/dev/null || true)"
      if [[ "$quota" =~ ^[0-9]+$ && "$period" =~ ^[0-9]+$ && "$period" -gt 0 ]]; then
        limited=$(( (quota + period - 1) / period ))
        (( limited < 1 )) && limited=1
        (( limited < count )) && count="$limited"
      fi
      break
    done
  fi
  printf '%s' "$count"
}
detect_memory_bytes() {
  local value memory_file
  for memory_file in /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory/memory.limit_in_bytes /sys/fs/cgroup/memory.limit_in_bytes; do
    [[ -r "$memory_file" ]] || continue
    value="$(cat "$memory_file" 2>/dev/null || true)"
    if [[ "$value" =~ ^[0-9]+$ ]] && (( value > 0 && value < 1152921504606846976 )); then
      printf '%s|cgroup memory limit' "$value"
      return 0
    fi
  done
  value="$(awk '/^MemTotal:/ { printf "%.0f", $2 * 1024; exit }' /proc/meminfo 2>/dev/null || true)"
  if [[ "$value" =~ ^[0-9]+$ && "$value" -gt 0 ]]; then
    printf '%s|visible system memory (container limit not exposed)' "$value"
    return 0
  fi
  return 1
}
port_state() {
  local port_hex
  port_hex="$(printf '%04X' "$1")"
  awk -v port="$port_hex" 'NR > 1 { split($2, endpoint, ":"); if (toupper(endpoint[2]) == port && $4 == "0A") occupied=1 } END { print occupied ? "busy" : "free" }' /proc/net/tcp /proc/net/tcp6
}

cpu_count="$(detect_cpu_count)"
memory_info="$(detect_memory_bytes || true)"
memory_bytes="$(printf '%s' "$memory_info" | cut -d'|' -f1)"
memory_source="$(printf '%s' "$memory_info" | cut -d'|' -f2-)"
disk_stats="$(df -Pk /var/lib 2>/dev/null | awk 'END { if (NF >= 4) printf "%.0f %.0f", $2 * 1024, $4 * 1024 }')"
read -r disk_total_bytes disk_free_bytes <<< "$disk_stats"
https_listen_addr=''
if [[ -r /etc/euryphos/euryphos.env ]]; then
  https_listen_addr="$(awk -F= '$1 == "EURYPHOS_HTTPS_LISTEN" {v=substr($0,index($0,"=")+1)} END {print v}' /etc/euryphos/euryphos.env)"
fi
https_port="${https_listen_addr##*:}"
[[ -n "$https_listen_addr" ]] || https_port=443
[[ "$https_port" =~ ^[0-9]{1,5}$ && "$https_port" -gt 0 && "$https_port" -le 65535 && "$https_port" != "80" ]] || {
  echo "Configured Euryphos HTTPS listener port is invalid or prohibited" >&2
  exit 51
}
https_port_state="$(port_state "$https_port")"

github_access="unreachable"
source_url="https://codeload.github.com/gitarman94/Euryphos/tar.gz/refs/heads/main"
if [[ "$source_sha" =~ ^[a-fA-F0-9]{40}$ ]]; then
  source_url="https://api.github.com/repos/gitarman94/Euryphos/tarball/$source_sha"
fi
if command -v curl >/dev/null 2>&1; then
  if curl -fsSL --connect-timeout 4 --max-time 12 https://api.github.com/zen >/dev/null 2>&1 &&
     curl -fsSL --connect-timeout 4 --max-time 30 "$source_url" -o /dev/null 2>&1; then
    github_access="https_verified"
  elif timeout 5 bash -c 'exec 3<>/dev/tcp/api.github.com/443 && exec 4<>/dev/tcp/codeload.github.com/443' >/dev/null 2>&1; then
    github_access="tcp_only"
  fi
elif timeout 5 bash -c 'exec 3<>/dev/tcp/api.github.com/443 && exec 4<>/dev/tcp/codeload.github.com/443' >/dev/null 2>&1; then
  github_access="tcp_only"
fi

printf '__EURYPHOS_CPU_COUNT__=%s\n' "$cpu_count"
printf '__EURYPHOS_MEMORY_BYTES__=%s\n' "$memory_bytes"
printf '__EURYPHOS_MEMORY_SOURCE__=%s\n' "$memory_source"
printf '__EURYPHOS_DISK_TOTAL_BYTES__=%s\n' "$disk_total_bytes"
printf '__EURYPHOS_DISK_FREE_BYTES__=%s\n' "$disk_free_bytes"
printf '__EURYPHOS_HTTPS_PORT__=%s\n' "$https_port"
printf '__EURYPHOS_HTTPS_PORT_STATE__=%s\n' "$https_port_state"
printf '__EURYPHOS_GITHUB_ACCESS__=%s\n' "$github_access"

# Package repositories are checked only when a plan is generated or approved.
# APT state/cache and DNF cache/persist/log state remain in private temporary
# directories. No package is installed, upgraded or removed by this preflight.
package_mirrors="not_checked"
package_detail="Package repositories are checked when the deployment plan is generated"
if [[ "$verify_mirrors" == "1" ]]; then
  case "$package_manager" in
    apt)
      apt_tmp="$(mktemp -d /tmp/euryphos-apt-preflight.XXXXXX)"
      trap 'rm -rf "$apt_tmp"' EXIT
      mkdir -p "$apt_tmp/lists/partial" "$apt_tmp/cache/archives/partial"
      if apt-get \
        -o "Dir::State::lists=$apt_tmp/lists" \
        -o "Dir::Cache=$apt_tmp/cache" \
        -o "Dir::Cache::archives=$apt_tmp/cache/archives" \
        -o "Dir::State::status=/var/lib/dpkg/status" \
        -o "Acquire::Retries=0" \
        -o "Acquire::http::Timeout=12" \
        -o "Acquire::https::Timeout=12" \
        -o "APT::Update::Error-Mode=any" \
        -o "APT::Get::List-Cleanup=0" \
        -o "APT::Update::Pre-Invoke::=" \
        -o "APT::Update::Post-Invoke::=" \
        -o "APT::Update::Post-Invoke-Success::=" \
        update >"$apt_tmp/update.log" 2>&1; then
        package_mirrors="verified"
        package_detail="Configured APT indexes refreshed in isolated state/cache directories"
      else
        package_mirrors="failed"
        package_detail="APT repository index download or signature verification failed; review the target's APT sources, repository credentials, outbound access and CA trust."
      fi
      ;;
    dnf)
      dnf_tmp="$(mktemp -d /tmp/euryphos-dnf-preflight.XXXXXX)"
      trap 'rm -rf "$dnf_tmp"' EXIT
      mkdir -p "$dnf_tmp/cache" "$dnf_tmp/persist" "$dnf_tmp/log"
      if dnf \
        --setopt="cachedir=$dnf_tmp/cache" \
        --setopt="persistdir=$dnf_tmp/persist" \
        --setopt="logdir=$dnf_tmp/log" \
        --setopt="gpgcheck=1" \
        makecache --refresh >"$dnf_tmp/makecache.log" 2>&1; then
        package_mirrors="verified"
        package_detail="Configured DNF repositories refreshed in isolated cache/state directories with package GPG checking enabled; no package transaction was run"
      else
        package_mirrors="failed"
        package_detail="DNF repository metadata refresh failed; review enabled repositories, repository credentials, outbound access and CA trust."
      fi
      ;;
    *)
      package_mirrors="failed"
      package_detail="Unsupported package manager reported by the inspected target."
      ;;
  esac
fi
printf '__EURYPHOS_PACKAGE_MANAGER__=%s\n' "$package_manager"
printf '__EURYPHOS_PACKAGE_MIRRORS__=%s\n' "$package_mirrors"
printf '__EURYPHOS_PACKAGE_DETAIL__=%s\n' "$package_detail"`
// inspectTargetPreflight runs the read-only preflight checks for a Setup target.
func inspectTargetPreflight(client *ssh.Client, state *targetState, useSudo, verifyMirrors bool, sourceSHA string) error {
	prefix := ""
	if useSudo {
		prefix = "sudo -n "
	}
	verifyArg := "0"
	if verifyMirrors {
		verifyArg = "1"
	}
	if sourceSHA != "" && !setupCommitPattern.MatchString(sourceSHA) {
		return errors.New("invalid source commit provided to target preflight")
	}
	command := prefix + "bash -s -- " + verifyArg + " " + state.PackageManager + " " + sourceSHA + " <<'EURYPHOS_SETUP_PREFLIGHT'\n" + targetPreflightScript + "\nEURYPHOS_SETUP_PREFLIGHT"
	output, err := remoteOutput(client, command)
	if err != nil {
		return fmt.Errorf("could not complete the target resource, package-mirror and network preflight: %w", err)
	}
	return parseTargetPreflight(output, state)
}

// parseTargetPreflight parses and validates the remote preflight response.
func parseTargetPreflight(output string, state *targetState) error {
	parseInt := func(marker string) (int, error) {
		value := captureValue(output, marker)
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("target preflight returned an invalid %s value", strings.TrimSuffix(marker, "="))
		}
		return parsed, nil
	}
	parseUint := func(marker string) (uint64, error) {
		value := captureValue(output, marker)
		parsed, err := strconv.ParseUint(value, 10, 64)
		if err != nil || parsed == 0 {
			return 0, fmt.Errorf("target preflight returned an invalid %s value", strings.TrimSuffix(marker, "="))
		}
		return parsed, nil
	}
	var err error
	if state.CPUCount, err = parseInt("__EURYPHOS_CPU_COUNT__="); err != nil { return err }
	if state.MemoryBytes, err = parseUint("__EURYPHOS_MEMORY_BYTES__="); err != nil { return err }
	if state.DiskTotalBytes, err = parseUint("__EURYPHOS_DISK_TOTAL_BYTES__="); err != nil { return err }
	if state.DiskFreeBytes, err = parseUint("__EURYPHOS_DISK_FREE_BYTES__="); err != nil { return err }
	state.MemorySource = captureValue(output, "__EURYPHOS_MEMORY_SOURCE__=")
	if state.MemorySource == "" { return errors.New("target preflight did not identify the memory measurement source") }
	httpsPort, err := strconv.Atoi(captureValue(output, "__EURYPHOS_HTTPS_PORT__="))
	if err != nil || httpsPort < 1 || httpsPort > 65535 || httpsPort == 80 {
		return errors.New("target preflight returned an invalid or prohibited HTTPS listener port")
	}
	httpsPortState := captureValue(output, "__EURYPHOS_HTTPS_PORT_STATE__=")
	if httpsPortState != "free" && httpsPortState != "busy" {
		return errors.New("target preflight could not determine whether the configured HTTPS listener port is available")
	}
	state.HTTPSPort = httpsPort
	state.HTTPSPortAvailable = httpsPortState == "free"
	state.GitHubAccess = captureValue(output, "__EURYPHOS_GITHUB_ACCESS__=")
	if state.GitHubAccess != "https_verified" && state.GitHubAccess != "tcp_only" && state.GitHubAccess != "unreachable" {
		return errors.New("target preflight did not return a valid GitHub connectivity result")
	}
	packageManager := captureValue(output, "__EURYPHOS_PACKAGE_MANAGER__=")
	if packageManager != state.PackageManager {
		return errors.New("target preflight package-manager identity changed after initial inspection")
	}
	state.PackageMirrors = captureValue(output, "__EURYPHOS_PACKAGE_MIRRORS__=")
	state.PackageMirrorDetail = captureValue(output, "__EURYPHOS_PACKAGE_DETAIL__=")
	if state.PackageMirrors != "not_checked" && state.PackageMirrors != "verified" && state.PackageMirrors != "failed" {
		return errors.New("target preflight did not return a valid package-mirror result")
	}
	return nil
}

// validateBasicInstallTarget checks whether a target meets the basic installation requirements.
func validateBasicInstallTarget(state targetState) error {
	if !state.HTTPSPortAvailable {
		return fmt.Errorf("configured Euryphos HTTPS port %d is already in use on the target; stop the conflicting listener or configure a different HTTPS port", state.HTTPSPort)
	}
	if state.GitHubAccess == "unreachable" {
		return errors.New("the target cannot reach GitHub over TCP 443; allow outbound access to api.github.com and codeload.github.com before installation")
	}
	if state.PackageMirrors != "verified" {
		detail := strings.TrimSpace(state.PackageMirrorDetail)
		if detail == "" {
			detail = "no package mirror details were returned"
		}
		return fmt.Errorf("the target could not refresh its configured %s repositories: %s", state.PackageManager, detail)
	}
	return nil
}

// captureValue extracts one named value from captured command output.
func captureValue(output, marker string) string {
	for _, line := range strings.Split(output, string([]byte{10})) {
		if strings.HasPrefix(line, marker) {
			return strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, marker)), string([]byte{34}))
		}
	}
	return ""
}

// remoteOutput returns normalized output from a remote command.
func remoteOutput(client *ssh.Client, command string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Run(command); err != nil {
		if stderr.Len() > 0 {
			return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}

// remoteOutputWithDeadline bounds read-only remote inspections whose commands
// can block on unavailable NSS, filesystem or system services. Closing the SSH
// connection interrupts channel setup or command execution; callers treat timeout as an unverified
// inspection result and must not continue with a mutation.
func remoteOutputWithDeadline(client *ssh.Client, command string, timeout time.Duration, outputLimit int) (string, error) {
	if client == nil {
		return "", errors.New("remote SSH session is not connected")
	}
	if timeout <= 0 || outputLimit < 1 {
		return "", errors.New("remote command timeout and output limit must be positive")
	}

	type commandResult struct {
		output string
		err    error
	}
	done := make(chan commandResult, 1)
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	go func() {
		session, err := client.NewSession()
		if err != nil {
			done <- commandResult{err: err}
			return
		}
		defer session.Close()

		stdout := &boundedOutputBuffer{limit: outputLimit}
		stderr := &boundedOutputBuffer{limit: outputLimit}
		session.Stdout = stdout
		session.Stderr = stderr
		if err := session.Run(command); err != nil {
			if stdout.exceeded || stderr.exceeded {
				err = errors.New("remote command response exceeded its output limit")
			} else if stderr.buffer.Len() > 0 {
				err = fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.buffer.String()))
			}
			done <- commandResult{output: stdout.buffer.String(), err: err}
			return
		}
		if stdout.exceeded || stderr.exceeded {
			done <- commandResult{err: errors.New("remote command response exceeded its output limit")}
			return
		}
		done <- commandResult{output: stdout.buffer.String()}
	}()

	select {
	case result := <-done:
		return result.output, result.err
	case <-timer.C:
		// Prefer a just-completed command over reporting a timeout when both
		// events became ready at the deadline.
		select {
		case result := <-done:
			return result.output, result.err
		default:
		}
		// The deadline also bounds SSH channel creation and the initial exec
		// acknowledgement, not only command execution. Close the connection to
		// unblock any of those stages; reconnect and reverify the host key before
		// attempting another inspection or mutation.
		_ = client.Close()
		return "", fmt.Errorf("%w after %s; SSH connection was closed", errRemoteCommandTimeout, timeout)
	}
}

 
// remoteOutputWithTimeout preserves the existing session-scoped timeout used
// by upgrade and backup operations. First-install recovery uses the stricter
// remoteOutputWithDeadline helper, which also bounds channel creation/exec.
func remoteOutputWithTimeout(client *ssh.Client, command string, timeout time.Duration, outputLimit int) (string, error) {
	if client == nil {
		return "", errors.New("remote SSH session is not connected")
	}
	if timeout <= 0 || outputLimit < 1 {
		return "", errors.New("invalid remote inspection limits")
	}
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	stdout := &boundedOutputBuffer{limit: outputLimit}
	stderr := &boundedOutputBuffer{limit: outputLimit}
	session.Stdout = stdout
	session.Stderr = stderr
	if err := session.Start(command); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case waitErr := <-done:
		if stdout.exceeded || stderr.exceeded {
			return "", errors.New("remote inspection response exceeded its output limit")
		}
		if waitErr != nil {
			return "", errors.New("remote inspection command failed")
		}
		return stdout.buffer.String(), nil
	case <-timer.C:
		_ = session.Close()
		return "", errors.New("remote inspection timed out")
	}
}

// closeTargetLocked closes the target SSH connection while holding its state lock.
func (a *setupApp) closeTargetLocked() {
	a.plan = nil
	a.handoff = nil
	if a.target != nil {
		_ = a.target.client.Close()
		if a.target.authCloser != nil { _ = a.target.authCloser.Close() }
		a.target = nil
	}
}

// wipe clears sensitive bytes from memory.
func wipe(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
