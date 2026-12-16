//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

const maxRequestBytes = 3 << 20

type helperRequest struct {
	Identity            pki.Identity `json:"identity"`
	CSRPEM              []byte       `json:"csr_pem,omitempty"`
	CertificateChainPEM []byte       `json:"certificate_chain_pem,omitempty"`
	TrustBundlePEM      []byte       `json:"trust_bundle_pem,omitempty"`
	OperationID         string       `json:"operation_id,omitempty"`
	ExpectedPreviousFingerprint  string `json:"expected_previous_fingerprint,omitempty"`
	ExpectedCandidateFingerprint string `json:"expected_candidate_fingerprint,omitempty"`
	ExpectedApprovalDigestSHA256 string `json:"expected_approval_digest_sha256,omitempty"`
}

// main starts the Euryphos PKI utility.
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "euryphos-pki:", err)
		os.Exit(1)
	}
}

// run dispatches the requested PKI command.
func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: euryphos-pki ensure-layout|ensure-master-https-identity|export-master-certificate|root-create|sign-intermediate|init-intermediate|install-intermediate|create-master-csr|issue-master-certificate|install-master-certificate|create-service-csr|issue-service-certificate|install-service-certificate|create-renewal-csr|issue-renewal-certificate|stage-renewal-certificate|inspect-renewal|approve-renewal|activate-renewal|recover-master-activation|configure-nats|activate-nats|recover-nats-activation|activate-master-nats|inspect-master-nats|recover-master-nats|activate-agent-mtls|recover-agent-mtls-activation|ensure-crl|inspect-crl|revoke-certificates|inspect-pki-inventory|revoke-identity")
	}
	switch args[0] {
	case "ensure-layout":
		return runEnsureLayout(args[1:])
	case "ensure-master-https-identity":
		return runEnsureMasterHTTPSIdentity(args[1:])
	case "export-master-certificate":
		return runExportMasterCertificate(args[1:])
	case "root-create":
		return runRootCreate(args[1:])
	case "sign-intermediate":
		return runSignIntermediate(args[1:])
	case "init-intermediate":
		return runInitIntermediate(args[1:])
	case "install-intermediate":
		return runInstallIntermediate(args[1:])
	case "create-master-csr":
		return runCreateMasterCSR(args[1:])
	case "issue-master-certificate":
		return runIssueMasterCertificate(args[1:])
	case "install-master-certificate":
		return runInstallMasterCertificate(args[1:])
	case "create-service-csr":
		return runCreateServiceCSR(args[1:])
	case "issue-service-certificate":
		return runIssueServiceCertificate(args[1:])
	case "install-service-certificate":
		return runInstallServiceCertificate(args[1:])
	case "create-renewal-csr":
		return runCreateRenewalCSR(args[1:])
	case "issue-renewal-certificate":
		return runIssueRenewalCertificate(args[1:])
	case "stage-renewal-certificate":
		return runStageRenewalCertificate(args[1:])
	case "inspect-renewal":
		return runInspectRenewal(args[1:])
	case "approve-renewal":
		return runApproveRenewal(args[1:])
	case "activate-renewal":
		return runActivateRenewal(args[1:])
	case "recover-master-activation":
		return runRecoverMasterActivation(args[1:])
	case "configure-nats":
		return runConfigureNATS(args[1:])
	case "activate-nats":
		return runActivateNATS(args[1:])
	case "authorize-nats-start":
		return runAuthorizeNATSStart(args[1:])
	case "recover-nats-activation":
		return runRecoverNATSActivation(args[1:])
	case "activate-master-nats":
		return runActivateMasterNATS(args[1:])
	case "inspect-master-nats":
		return runInspectMasterNATS(args[1:])
	case "recover-master-nats":
		return runRecoverMasterNATS(args[1:])
	case "activate-agent-mtls":
		return runActivateAgentMTLS(args[1:])
	case "recover-agent-mtls-activation":
		return runRecoverAgentMTLSActivation(args[1:])
	case "ensure-crl":
		return runEnsureCRL(args[1:])
	case "inspect-crl":
		return runInspectCRL(args[1:])
	case "revoke-certificates":
		return runRevokeCertificates(args[1:])
	case "inspect-pki-inventory":
		return runInspectPKIInventory(args[1:])
	case "revoke-identity":
		return runRevokeIdentity(args[1:])
	default:
		return fmt.Errorf("unsupported operation %q", args[0])
	}
}

// root-create runs on an administrator-controlled offline workstation. It
// writes only a public root certificate and an age-encrypted private-key export.
func runEnsureLayout(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki ensure-layout")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	if err := store.EnsureLayout(); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]bool{"ready": true})
}

// runEnsureMasterHTTPSIdentity creates or verifies the Master HTTPS identity.
func runEnsureMasterHTTPSIdentity(args []string) error {
	flags := flag.NewFlagSet("ensure-master-https-identity", flag.ContinueOnError)
	serverName := flags.String("server-name", "", "exact DNS name or IP address used by the HTTPS listener")
	if err := flags.Parse(args); err != nil { return err }
	if flags.NArg() != 0 || strings.TrimSpace(*serverName) == "" || strings.TrimSpace(*serverName) != *serverName {
		return errors.New("usage: euryphos-pki ensure-master-https-identity --server-name <DNS-name-or-IP>")
	}
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS, Service:"master"}
	if ip := net.ParseIP(*serverName); ip != nil {
		identity.IPAddresses = []string{ip.String()}
	} else {
		identity.DNSNames = []string{*serverName}
	}
	if err := identity.Validate(); err != nil { return err }
	store, err := systemStore()
	if err != nil { return err }
	key, keyErr := store.ReadMasterKey()
	cert, certErr := store.ReadMasterCertificate()
	keyMissing, certMissing := isPKIPathMissing(keyErr), isPKIPathMissing(certErr)
	if keyErr == nil { defer zero(key) }
	if keyErr == nil && certErr == nil {
		now := time.Now().UTC()
		var metadata pki.CertificateMetadata
		certificateType := ""
		roots, rootsErr := store.ReadTrustedRoots()
		switch {
		case rootsErr == nil:
			metadata, err = pki.ValidateIdentityCertificate(cert, key, roots, identity, now)
			if err == nil {
				certificateType = "ca_issued"
			} else {
				// A standalone self-signed leaf is an approved fallback even when
				// the deployment also has unrelated internal CA trust roots.
				metadata, err = pki.ValidateSelfSignedBrowserCertificate(cert, key, identity, now)
				if err == nil { certificateType = "self_signed" }
			}
		case isPKIPathMissing(rootsErr):
			metadata, err = pki.ValidateSelfSignedBrowserCertificate(cert, key, identity, now)
			if err == nil { certificateType = "self_signed" }
		default:
			err = fmt.Errorf("read Master HTTPS trust roots: %w", rootsErr)
		}
		if err != nil {
			return fmt.Errorf("existing Master HTTPS identity is invalid for %s: %w", *serverName, err)
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{
			"status":"existing","server_name":*serverName,"certificate_type":certificateType,
			"fingerprint_sha256":metadata.FingerprintSHA256,"not_after":metadata.NotAfter,
		})
	}
	if !(keyMissing && certMissing) {
		return errors.New("Master HTTPS identity is incomplete; refusing to overwrite or silently replace existing certificate material. Use the certificate repair workflow.")
	}
	material, err := pki.GenerateSelfSignedBrowserCertificate(identity, time.Now().UTC())
	if err != nil { return err }
	defer zero(material.PrivateKeyPEM)
	if err := store.StoreMasterKey(material.PrivateKeyPEM); err != nil { return err }
	if err := store.StoreMasterCertificate(material.CertificatePEM); err != nil {
		return fmt.Errorf("stored HTTPS key but could not store its certificate; preserve the partial state for explicit recovery: %w", err)
	}
	metadata, err := pki.ValidateSelfSignedBrowserCertificate(
		material.CertificatePEM, material.PrivateKeyPEM, identity, time.Now().UTC(),
	)
	if err != nil { return fmt.Errorf("validate generated Master HTTPS identity: %w", err) }
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"status":"generated",
		"server_name":*serverName,"certificate_type":"self_signed",
		"fingerprint_sha256":metadata.FingerprintSHA256,
		"not_after":metadata.NotAfter,
	})
}

// runExportMasterCertificate exports the public Master certificate.
func runExportMasterCertificate(args []string) error {
	if len(args) != 0 { return errors.New("usage: euryphos-pki export-master-certificate") }
	store, err := systemStore()
	if err != nil { return err }
	cert, err := store.ReadMasterCertificate()
	if err != nil { return fmt.Errorf("read Master HTTPS certificate: %w", err) }
	if len(cert) == 0 || len(cert) > pki.MaxPEMBytes { return errors.New("Master HTTPS certificate is empty or oversized") }
	_, err = os.Stdout.Write(cert)
	return err
}

// runRootCreate creates the offline PKI root certificate and key.
func runRootCreate(args []string) error {
	flags := flag.NewFlagSet("root-create", flag.ContinueOnError)
	outputDir := flags.String("output-dir", "", "new directory for the public root certificate and encrypted private-key export")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *outputDir == "" {
		return errors.New("usage: euryphos-pki root-create --output-dir <new-private-directory>")
	}
	passphrase, err := readPassphrase("Offline root export passphrase: ")
	if err != nil {
		return err
	}
	if len(passphrase) < 16 {
		return errors.New("offline root export passphrase must contain at least 16 characters")
	}
	confirmation, err := readPassphrase("Repeat passphrase: ")
	if err != nil {
		return err
	}
	if passphrase != confirmation {
		return errors.New("passphrases do not match")
	}
	root, err := pki.GenerateRootCA(time.Now().UTC())
	if err != nil {
		return err
	}
	defer zero(root.PrivateKeyPEM)
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, passphrase)
	if err != nil {
		return err
	}
	defer zero(encrypted)
	if err := writeOfflineRootFiles(*outputDir, root.CertificatePEM, encrypted); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Offline root created. Keep root-ca.key.age and its passphrase offline and separately backed up.")
	fmt.Fprintln(os.Stderr, "Only root-ca.crt may be transferred to an Euryphos host.")
	return nil
}

// writeOfflineRootFiles writes offline root files with restrictive permissions.
func writeOfflineRootFiles(directory string, certificatePEM, encryptedKey []byte) error {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return err
	}
	if filepath.Clean(absolute) != absolute || absolute == "/" {
		return errors.New("offline root output directory is unsafe")
	}
	if err := ensureNoSymlinkPath(filepath.Dir(absolute)); err != nil {
		return err
	}
	if err := os.Mkdir(absolute, 0700); err != nil {
		return fmt.Errorf("create offline root directory: %w", err)
	}
	if err := writeExclusive(filepath.Join(absolute, "root-ca.crt"), certificatePEM, 0600); err != nil {
		return err
	}
	if err := writeExclusive(filepath.Join(absolute, "root-ca.key.age"), encryptedKey, 0600); err != nil {
		return err
	}
	dir, err := os.Open(absolute)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// ensureNoSymlinkPath rejects filesystem paths that traverse symbolic links.
func ensureNoSymlinkPath(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	current := string(filepath.Separator)
	for _, component := range strings.Split(strings.TrimPrefix(filepath.Clean(absolute), string(filepath.Separator)), string(filepath.Separator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect output path component: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return errors.New("offline root output path contains a symlink or non-directory component")
		}
	}
	return nil
}

// writeExclusive creates a file without replacing an existing path.
func writeExclusive(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return fmt.Errorf("create protected PKI output: %w", err)
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return closeErr
	}
	return nil
}

// runSignIntermediate signs an intermediate certificate request with the root CA.
func runSignIntermediate(args []string) error {
	flags := flag.NewFlagSet("sign-intermediate", flag.ContinueOnError)
	rootCertPath := flags.String("root-cert", "", "offline root public certificate PEM path")
	encryptedKeyPath := flags.String("root-key-age", "", "age-encrypted offline root private-key export path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *rootCertPath == "" || *encryptedKeyPath == "" {
		return errors.New("usage: euryphos-pki sign-intermediate --root-cert <root-ca.crt> --root-key-age <root-ca.key.age> < intermediate.csr")
	}
	rootCert, err := readBoundedFile(*rootCertPath, pki.MaxPEMBytes)
	if err != nil {
		return err
	}
	encryptedKey, err := readBoundedFile(*encryptedKeyPath, pki.OfflineRootExportMaxBytes)
	if err != nil {
		return err
	}
	passphrase, err := readPassphrase("Offline root export passphrase: ")
	if err != nil {
		return err
	}
	rootKey, err := pki.DecryptOfflineRootKey(encryptedKey, passphrase)
	if err != nil {
		return err
	}
	defer zero(rootKey)
	csr, err := io.ReadAll(io.LimitReader(os.Stdin, pki.MaxCSRBytes+1))
	if err != nil {
		return err
	}
	if len(csr) == 0 || len(csr) > pki.MaxCSRBytes {
		return errors.New("intermediate CSR is empty or exceeds the size limit")
	}
	certificate, err := pki.SignIntermediateCSR(rootCert, rootKey, csr, time.Now().UTC())
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(certificate)
	return err
}

// runInitIntermediate initializes the intermediate CA on the Master host.
func runInitIntermediate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki init-intermediate")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}

	// Return the same CSR if the first SSH response was lost. Never rotate or
	// silently replace an existing intermediate key.
	existingKey, keyErr := store.ReadIntermediateKey()
	if keyErr == nil {
		defer zero(existingKey)
		existingCSR, csrErr := store.ReadIntermediateCSR()
		if csrErr != nil {
			return fmt.Errorf("online intermediate key exists without its CSR record; refusing key replacement: %w", csrErr)
		}
		if err := pki.ValidateIntermediateCSR(existingCSR, existingKey); err != nil {
			return fmt.Errorf("stored online intermediate CSR/key pair is invalid: %w", err)
		}
		_, err := os.Stdout.Write(existingCSR)
		return err
	}
	if !isPKIPathMissing(keyErr) {
		return fmt.Errorf("inspect existing online intermediate key: %w", keyErr)
	}
	if _, csrErr := store.ReadIntermediateCSR(); csrErr == nil {
		return errors.New("online intermediate CSR exists without its private key; refusing to generate a replacement key")
	} else if !isPKIPathMissing(csrErr) {
		return fmt.Errorf("inspect existing online intermediate CSR: %w", csrErr)
	}

	request, err := pki.GenerateIntermediateCSR()
	if err != nil {
		return err
	}
	defer zero(request.PrivateKeyPEM)
	if err := store.StoreIntermediateKey(request.PrivateKeyPEM); err != nil {
		return err
	}
	if err := store.StoreIntermediateCSR(request.CSRPEM); err != nil {
		return fmt.Errorf("online intermediate key was stored but its CSR could not be persisted; inspect PKI state before retrying: %w", err)
	}
	_, err = os.Stdout.Write(request.CSRPEM)
	return err
}
// runInstallIntermediate installs and verifies the intermediate CA certificate.
func runInstallIntermediate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki install-intermediate < intermediate-chain.pem")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	chain, err := io.ReadAll(io.LimitReader(os.Stdin, pki.MaxPEMBytes+1))
	if err != nil {
		return err
	}
	if len(chain) == 0 || len(chain) > pki.MaxPEMBytes {
		return errors.New("intermediate certificate chain is empty or exceeds the size limit")
	}
	key, err := store.ReadIntermediateKey()
	if err != nil {
		return err
	}
	defer zero(key)
	now := time.Now().UTC()
	root, _, err := pki.ValidateIntermediateBundle(chain, key, now)
	if err != nil {
		return err
	}

	// Each public file is individually atomic/no-replace. If a low-disk or
	// filesystem error interrupts the pair, a retry may fill only the missing
	// matching file. A different existing chain or root is never overwritten.
	existingChain, chainErr := store.ReadCAChain()
	if chainErr != nil && !isPKIPathMissing(chainErr) {
		return fmt.Errorf("inspect existing CA chain: %w", chainErr)
	}
	existingRoots, rootsErr := store.ReadTrustedRoots()
	if rootsErr != nil && !isPKIPathMissing(rootsErr) {
		return fmt.Errorf("inspect existing trust roots: %w", rootsErr)
	}
	if chainErr == nil && !bytes.Equal(existingChain, chain) {
		return errors.New("a different CA chain is already installed; CA replacement is a separately approved operation")
	}
	if rootsErr == nil && !bytes.Equal(existingRoots, root) {
		return errors.New("a different trust root is already installed; trust replacement is a separately approved operation")
	}
	if chainErr != nil {
		if err := store.StoreCAChain(chain, key, now); err != nil {
			return err
		}
	}
	if rootsErr != nil {
		if err := store.StoreTrustedRoots(root, now); err != nil {
			return err
		}
	}

	// A new deployment cannot yet possess a Maintenance-issued audit
	// capability: the first administrator is gated on successful NATS mTLS
	// activation, which itself requires a current CRL. Bootstrap only the
	// initial empty CRL here, inside the existing verified Setup install-
	// intermediate operation. The helper never refreshes or replaces an
	// existing CRL; later lifecycle mutations use Setup's centrally audited
	// Maintenance workflow.
	// Only a transaction installing a previously absent issuing CA chain may
	// create a missing CRL. Missing trust-root material alone is not proof of a
	// clean install: an existing deployment may have lost only that file.
	// A later call against an already-installed CA with a missing CRL is an
	// existing-deployment recovery and remains centrally audited.
	allowInitialCRLCreation := chainErr != nil
	crlStore, issuer, crlKey, err := loadCRLIssuer()
	if err != nil {
		return fmt.Errorf("load installed issuing CA for initial CRL bootstrap: %w", err)
	}
	defer zero(crlKey)
	initialCRL, created, fingerprint, err := initializeInitialCRL(
		crlStore, issuer, crlKey, now, allowInitialCRLCreation,
	)
	if err != nil {
		return fmt.Errorf("initialize first-install CRL: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Installed        bool                       `json:"installed"`
		InitialCRL       pki.RevocationListMetadata `json:"initial_crl"`
		InitialCRLCreated bool                     `json:"initial_crl_created"`
		InitialCRLSHA256 string                     `json:"initial_crl_sha256"`
	}{
		Installed: true, InitialCRL: initialCRL,
		InitialCRLCreated: created, InitialCRLSHA256: fingerprint,
	})
}

// runCreateMasterCSR creates a certificate request for the Master identity.
func runCreateMasterCSR(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki create-master-csr < identity.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	if err := validateMasterIdentity(request.Identity); err != nil {
		return err
	}

	// If an earlier invocation completed but the SSH response was lost,
	// return the exact same CSR rather than replacing or regenerating its key.
	existingKey, keyErr := store.ReadMasterKey()
	if keyErr == nil {
		defer zero(existingKey)
		existingCSR, csrErr := store.ReadMasterCSR()
		if csrErr != nil {
			return fmt.Errorf("Master private key exists but its CSR record is unavailable; refusing to replace key material: %w", csrErr)
		}
		if err := pki.ValidateServiceCSR(existingCSR, existingKey, request.Identity); err != nil {
			return fmt.Errorf("existing Master CSR does not match the requested identity and stored key: %w", err)
		}
		_, err := os.Stdout.Write(existingCSR)
		return err
	}
	if !isPKIPathMissing(keyErr) {
		return fmt.Errorf("inspect existing Master key before CSR generation: %w", keyErr)
	}
	// A CSR without its matching private key is also an incomplete identity.
	// Do not generate a replacement key into an already-partial slot.
	if _, csrErr := store.ReadMasterCSR(); csrErr == nil {
		return errors.New("Master CSR exists without its private key; refusing to generate a replacement key")
	} else if !isPKIPathMissing(csrErr) {
		return fmt.Errorf("inspect existing Master CSR before key generation: %w", csrErr)
	}

	keyRequest, err := pki.GenerateServiceCSR(request.Identity)
	if err != nil {
		return err
	}
	defer zero(keyRequest.PrivateKeyPEM)
	if err := store.StoreMasterKey(keyRequest.PrivateKeyPEM); err != nil {
		return err
	}
	if err := store.StoreMasterCSR(keyRequest.CSRPEM); err != nil {
		return fmt.Errorf("store generated Master CSR after saving its key; inspect the protected PKI directory before retrying: %w", err)
	}
	_, err = os.Stdout.Write(keyRequest.CSRPEM)
	return err
}

// runIssueMasterCertificate issues the Master certificate from a validated request.
func runIssueMasterCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki issue-master-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	if err := validateMasterIdentity(request.Identity); err != nil {
		return err
	}
	metadata, err := issueAndStoreMasterCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

// issueAndStoreMasterCertificate signs the exact CSR generated for the
// target-held Master key, validates the resulting leaf through the installed
// trust root, and stores it inactive. Repeated invocations return the existing
// matching certificate rather than minting a new serial or replacing it.
func issueAndStoreMasterCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	if store == nil {
		return pki.CertificateMetadata{}, errors.New("PKI store is not configured")
	}
	if err := validateMasterIdentity(request.Identity); err != nil {
		return pki.CertificateMetadata{}, err
	}
	if now.IsZero() {
		return pki.CertificateMetadata{}, errors.New("certificate issuance time is required")
	}
	if len(request.CSRPEM) == 0 || len(request.CSRPEM) > pki.MaxCSRBytes {
		return pki.CertificateMetadata{}, errors.New("Master CSR is empty or exceeds the size limit")
	}
	masterKey, err := store.ReadMasterKey()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read target-held Master private key: %w", err)
	}
	defer zero(masterKey)
	if err := pki.ValidateServiceCSR(request.CSRPEM, masterKey, request.Identity); err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("Master CSR does not match its stored key and approved identity: %w", err)
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read installed CA trust roots: %w", err)
	}

	existing, readErr := store.ReadMasterCertificate()
	if readErr == nil {
		metadata, validateErr := pki.ValidateIdentityCertificate(existing, masterKey, trust, request.Identity, now)
		if validateErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("an existing Master certificate is present but is not valid for this identity; replacement is a separate approved workflow: %w", validateErr)
		}
		return metadata, nil
	}
	if !isPKIPathMissing(readErr) {
		return pki.CertificateMetadata{}, fmt.Errorf("inspect existing Master certificate before issuance: %w", readErr)
	}

	caChain, err := store.ReadCAChain()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read installed online issuing chain: %w", err)
	}
	intermediateKey, err := store.ReadIntermediateKey()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read online intermediate signing key: %w", err)
	}
	defer zero(intermediateKey)
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(caChain, intermediateKey, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate installed online issuing chain: %w", err)
	}

	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateKey, request.CSRPEM, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("issue Master browser certificate: %w", err)
	}
	certificateChain := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	metadata, err := pki.ValidateIdentityCertificate(certificateChain, masterKey, trust, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate newly issued Master certificate: %w", err)
	}
	if err := store.StoreMasterCertificate(certificateChain); err != nil {
		// A concurrent identical operation may have published first. Accept
		// only that already-persisted certificate if it validates identically.
		existing, readErr := store.ReadMasterCertificate()
		if readErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("store issued Master certificate: %w", err)
		}
		existingMetadata, validateErr := pki.ValidateIdentityCertificate(existing, masterKey, trust, request.Identity, now)
		if validateErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("a different or invalid Master certificate already exists; refusing replacement: %w", err)
		}
		return existingMetadata, nil
	}
	return metadata, nil
}


// validateInternalServiceIdentity validates an internal service certificate identity.
func validateInternalServiceIdentity(identity pki.Identity) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	if identity.Purpose != pki.PurposeInternalServiceServer && identity.Purpose != pki.PurposeInternalServiceClient {
		return errors.New("service helper accepts only internal service server or client identities")
	}
	return nil
}

// runCreateServiceCSR creates a certificate request for an internal service.
func runCreateServiceCSR(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki create-service-csr < identity.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	csr, err := createOrRetrieveServiceCSR(store, request.Identity)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(csr)
	return err
}

// createOrRetrieveServiceCSR is create-once per (service,purpose) slot. A lost
// SSH response returns the same CSR; incomplete or mismatched key/CSR state
// blocks replacement and requires a separately reviewed recovery procedure.
func createOrRetrieveServiceCSR(store *pki.ProtectedStore, identity pki.Identity) ([]byte, error) {
	if store == nil {
		return nil, errors.New("PKI store is not configured")
	}
	if err := validateInternalServiceIdentity(identity); err != nil {
		return nil, err
	}
	existingKey, keyErr := store.ReadIdentityKey(identity)
	if keyErr == nil {
		defer zero(existingKey)
		existingCSR, csrErr := store.ReadIdentityCSR(identity)
		if csrErr != nil {
			return nil, fmt.Errorf("service identity key exists without its CSR record; refusing key replacement: %w", csrErr)
		}
		if err := pki.ValidateServiceCSR(existingCSR, existingKey, identity); err != nil {
			return nil, fmt.Errorf("stored service identity CSR/key pair is invalid: %w", err)
		}
		return existingCSR, nil
	}
	if !isPKIPathMissing(keyErr) {
		return nil, fmt.Errorf("inspect existing service identity key: %w", keyErr)
	}
	if _, csrErr := store.ReadIdentityCSR(identity); csrErr == nil {
		return nil, errors.New("service identity CSR exists without its private key; refusing to generate a replacement key")
	} else if !isPKIPathMissing(csrErr) {
		return nil, fmt.Errorf("inspect existing service identity CSR: %w", csrErr)
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		return nil, err
	}
	defer zero(request.PrivateKeyPEM)
	if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err != nil {
		return nil, err
	}
	if err := store.StoreIdentityCSR(identity, request.CSRPEM); err != nil {
		return nil, fmt.Errorf("service identity key was stored but its CSR could not be persisted; inspect protected PKI state before retrying: %w", err)
	}
	return request.CSRPEM, nil
}

// runIssueServiceCertificate issues an internal service certificate.
func runIssueServiceCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki issue-service-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	metadata, err := issueAndStoreServiceCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

// issueAndStoreServiceCertificate issues and stores the internal service certificate.
func issueAndStoreServiceCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	if store == nil {
		return pki.CertificateMetadata{}, errors.New("PKI store is not configured")
	}
	if err := validateInternalServiceIdentity(request.Identity); err != nil {
		return pki.CertificateMetadata{}, err
	}
	if now.IsZero() {
		return pki.CertificateMetadata{}, errors.New("certificate issuance time is required")
	}
	if len(request.CSRPEM) == 0 || len(request.CSRPEM) > pki.MaxCSRBytes {
		return pki.CertificateMetadata{}, errors.New("service identity CSR is empty or exceeds the size limit")
	}
	serviceKey, err := store.ReadIdentityKey(request.Identity)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read target-held service identity key: %w", err)
	}
	defer zero(serviceKey)
	if err := pki.ValidateServiceCSR(request.CSRPEM, serviceKey, request.Identity); err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("service identity CSR does not match its stored key and approved identity: %w", err)
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read installed CA trust roots: %w", err)
	}
	existing, readErr := store.ReadIdentityCertificate(request.Identity)
	if readErr == nil {
		metadata, validateErr := pki.ValidateIdentityCertificate(existing, serviceKey, trust, request.Identity, now)
		if validateErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("an existing service certificate is present but is not valid for this identity; replacement is a separate approved workflow: %w", validateErr)
		}
		return metadata, nil
	}
	if !isPKIPathMissing(readErr) {
		return pki.CertificateMetadata{}, fmt.Errorf("inspect existing service certificate before issuance: %w", readErr)
	}
	caChain, err := store.ReadCAChain()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read installed online issuing chain: %w", err)
	}
	intermediateKey, err := store.ReadIntermediateKey()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read online intermediate signing key: %w", err)
	}
	defer zero(intermediateKey)
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(caChain, intermediateKey, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate installed online issuing chain: %w", err)
	}
	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateKey, request.CSRPEM, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("issue service certificate: %w", err)
	}
	certificateChain := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	metadata, err := pki.ValidateIdentityCertificate(certificateChain, serviceKey, trust, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate newly issued service certificate: %w", err)
	}
	if err := store.StoreIdentityCertificate(request.Identity, certificateChain); err != nil {
		existing, readErr := store.ReadIdentityCertificate(request.Identity)
		if readErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("store issued service certificate: %w", err)
		}
		existingMetadata, validateErr := pki.ValidateIdentityCertificate(existing, serviceKey, trust, request.Identity, now)
		if validateErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("a different or invalid service certificate already exists; refusing replacement: %w", err)
		}
		return existingMetadata, nil
	}
	return metadata, nil
}

// runInstallServiceCertificate installs an issued internal service certificate.
func runInstallServiceCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki install-service-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	metadata, err := installServiceCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

// installServiceCertificate validates and installs the internal service certificate.
func installServiceCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	if store == nil {
		return pki.CertificateMetadata{}, errors.New("PKI store is not configured")
	}
	if err := validateInternalServiceIdentity(request.Identity); err != nil {
		return pki.CertificateMetadata{}, err
	}
	if now.IsZero() {
		return pki.CertificateMetadata{}, errors.New("certificate validation time is required")
	}
	if len(request.CertificateChainPEM) == 0 || len(request.CertificateChainPEM) > pki.MaxPEMBytes {
		return pki.CertificateMetadata{}, errors.New("service certificate chain is empty or oversized")
	}
	key, err := store.ReadIdentityKey(request.Identity)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read target-held service identity key: %w", err)
	}
	defer zero(key)

	existingTrust, trustErr := store.ReadTrustedRoots()
	trust := request.TrustBundlePEM
	switch {
	case trustErr == nil:
		if len(trust) > 0 && !bytes.Equal(existingTrust, trust) {
			return pki.CertificateMetadata{}, errors.New("a different trust bundle is already installed; trust replacement is a separately approved lifecycle operation")
		}
		if len(trust) == 0 {
			trust = existingTrust
		}
	case isPKIPathMissing(trustErr):
		if len(trust) == 0 {
			return pki.CertificateMetadata{}, errors.New("customer trust bundle is required before first certificate import")
		}
	default:
		return pki.CertificateMetadata{}, trustErr
	}
	metadata, err := pki.ValidateIdentityCertificate(request.CertificateChainPEM, key, trust, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}

	// Inspect the destination certificate before persisting any previously
	// unknown trust bundle. A rejected replacement must have no side effects.
	existing, certErr := store.ReadIdentityCertificate(request.Identity)
	if certErr == nil {
		if !bytes.Equal(existing, request.CertificateChainPEM) {
			return pki.CertificateMetadata{}, errors.New("a different service certificate is already installed; certificate replacement is a separate approved workflow")
		}
		if isPKIPathMissing(trustErr) {
			if err := store.StoreTrustedRoots(trust, now); err != nil {
				return pki.CertificateMetadata{}, err
			}
		}
		return metadata, nil
	}
	if !isPKIPathMissing(certErr) {
		return pki.CertificateMetadata{}, certErr
	}

	if isPKIPathMissing(trustErr) {
		if err := store.StoreTrustedRoots(trust, now); err != nil {
			return pki.CertificateMetadata{}, err
		}
	}
	if err := store.StoreIdentityCertificate(request.Identity, request.CertificateChainPEM); err != nil {
		existing, readErr := store.ReadIdentityCertificate(request.Identity)
		if readErr == nil && bytes.Equal(existing, request.CertificateChainPEM) {
			return metadata, nil
		}
		return pki.CertificateMetadata{}, fmt.Errorf("store internal service certificate without replacement: %w", err)
	}
	return metadata, nil
}

// runInstallMasterCertificate installs the issued Master HTTPS certificate.
func runInstallMasterCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki install-master-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	metadata, err := installMasterCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

// installMasterCertificate validates and installs the Master HTTPS identity.
func installMasterCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	if store == nil {
		return pki.CertificateMetadata{}, errors.New("PKI store is not configured")
	}
	if err := validateMasterIdentity(request.Identity); err != nil {
		return pki.CertificateMetadata{}, err
	}
	if now.IsZero() {
		return pki.CertificateMetadata{}, errors.New("certificate validation time is required")
	}
	if len(request.CertificateChainPEM) == 0 || len(request.CertificateChainPEM) > pki.MaxPEMBytes {
		return pki.CertificateMetadata{}, errors.New("Master certificate chain is empty or oversized")
	}
	key, err := store.ReadMasterKey()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read target-held Master key: %w", err)
	}
	defer zero(key)

	existingTrust, trustErr := store.ReadTrustedRoots()
	trust := request.TrustBundlePEM
	switch {
	case trustErr == nil:
		if len(trust) > 0 && !bytes.Equal(existingTrust, trust) {
			return pki.CertificateMetadata{}, errors.New("a different trust bundle is already installed; trust replacement is a separately approved lifecycle operation")
		}
		if len(trust) == 0 {
			trust = existingTrust
		}
	case isPKIPathMissing(trustErr):
		if len(trust) == 0 {
			return pki.CertificateMetadata{}, errors.New("customer trust bundle is required before first certificate import")
		}
	default:
		return pki.CertificateMetadata{}, trustErr
	}
	metadata, err := pki.ValidateIdentityCertificate(request.CertificateChainPEM, key, trust, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}

	existing, certErr := store.ReadMasterCertificate()
	if certErr == nil {
		if !bytes.Equal(existing, request.CertificateChainPEM) {
			return pki.CertificateMetadata{}, errors.New("a different Master certificate is already installed; certificate replacement is a separate approved workflow")
		}
		if isPKIPathMissing(trustErr) {
			if err := store.StoreTrustedRoots(trust, now); err != nil {
				return pki.CertificateMetadata{}, err
			}
		}
		return metadata, nil
	}
	if !isPKIPathMissing(certErr) {
		return pki.CertificateMetadata{}, certErr
	}
	if isPKIPathMissing(trustErr) {
		if err := store.StoreTrustedRoots(trust, now); err != nil {
			return pki.CertificateMetadata{}, err
		}
	}
	if err := store.StoreMasterCertificate(request.CertificateChainPEM); err != nil {
		existing, readErr := store.ReadMasterCertificate()
		if readErr == nil && bytes.Equal(existing, request.CertificateChainPEM) {
			return metadata, nil
		}
		return pki.CertificateMetadata{}, fmt.Errorf("store Master certificate without replacement: %w", err)
	}
	return metadata, nil
}

const (
	natsConfigDirectory = "/etc/euryphos/nats"
	natsConfigPath = "/etc/euryphos/nats/nats.conf"
	natsServerBinaryPath = "/opt/euryphos/components/nats/v2.15.3/nats-server"
	maxNATSConfigBytes = 32 << 10
)

// runConfigureNATS configures the local NATS server identity and settings.
func runConfigureNATS(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki configure-nats < helper-request.json")
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	identity := request.Identity
	if err := identity.Validate(); err != nil {
		return fmt.Errorf("validate NATS server identity: %w", err)
	}
	websocketListenAddress, err := validateNATSIngressPlacement(identity)
	if err != nil {
		return fmt.Errorf("validate direct NATS Agent ingress placement: %w", err)
	}

	store, err := systemStore()
	if err != nil {
		return err
	}
	serverKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return fmt.Errorf("read protected NATS server private key: %w", err)
	}
	defer zero(serverKey)
	serverCertificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return fmt.Errorf("read protected NATS server certificate: %w", err)
	}
	clientIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: identity.DeploymentID,
		NodeID: identity.NodeID,
	}
	clientKey, err := store.ReadIdentityKey(clientIdentity)
	if err != nil {
		return fmt.Errorf("read protected Master-to-NATS client private key: %w", err)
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
		return fmt.Errorf("read protected NATS auth-callout responder private key: %w", err)
	}
	defer zero(authKey)
	authCertificate, err := store.ReadIdentityCertificate(authIdentity)
	if err != nil {
		return fmt.Errorf("read protected NATS auth-callout responder certificate: %w", err)
	}
	trustBundle, err := store.ReadTrustedRoots()
	if err != nil {
		return fmt.Errorf("read installed trusted CA roots: %w", err)
	}
	crl, err := store.ReadCertificateRevocationList()
	if err != nil { return fmt.Errorf("read required internal CA revocation list: %w", err) }
	authIssuerPublicKey, err := loadOrCreateNATSAuthIssuerPublicKey(store)
	if err != nil { return fmt.Errorf("prepare protected NATS auth-callout issuer: %w", err) }
	authXKeyPublicKey, err := loadOrCreateNATSAuthEncryptionPublicKey(store)
	if err != nil { return fmt.Errorf("prepare protected NATS auth-callout encryption key: %w", err) }
	now := time.Now().UTC()
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(serverCertificate, serverKey, trustBundle, crl, identity, now); err != nil {
		return fmt.Errorf("NATS server identity failed revocation-aware validation: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(clientCertificate, clientKey, trustBundle, crl, clientIdentity, now); err != nil {
		return fmt.Errorf("Master NATS client identity failed revocation-aware validation: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(authCertificate, authKey, trustBundle, crl, authIdentity, now); err != nil {
		return fmt.Errorf("NATS auth-callout responder identity failed revocation-aware validation: %w", err)
	}
	config, err := natsconfig.RenderValidatedForIngress(
		identity,
		serverCertificate, serverKey,
		clientCertificate, clientKey,
		authCertificate, authKey,
		trustBundle, authIssuerPublicKey, authXKeyPublicKey, now,
	)
	if err != nil {
		return fmt.Errorf("validate NATS identities and render protected configuration: %w", err)
	}
	if err := writeValidatedNATSConfig(config); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"ready": true,
		"config_path": natsConfigPath,
		"listen": natsconfig.ListenAddress,
		"websocket_listen": websocketListenAddress,
		"websocket_url": "wss://" + identity.DNSNames[0],
		"websocket_exposure": "direct_nats_tls",
		"websocket_authentication": "mutual_tls_uri_san_mapping",
		"authentication": "mutual_tls_uri_san_mapping",
		"allowed_subjects": []string{natsconfig.HealthProbeSubject},
		"service_started": false,
	})
}

// writeValidatedNATSConfig writes NATS configuration after validating its inputs.
func writeValidatedNATSConfig(config []byte) error {
	if len(config) == 0 || len(config) > maxNATSConfigBytes {
		return errors.New("rendered NATS configuration is empty or exceeds the size limit")
	}
	group, err := user.LookupGroup("nats")
	if err != nil {
		return fmt.Errorf("look up dedicated nats service group: %w", err)
	}
	gidValue, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return errors.New("the nats service group has an invalid numeric ID")
	}
	natsGID := uint32(gidValue)

	if err := ensureNoSymlinkPath(natsConfigDirectory); err != nil {
		return fmt.Errorf("inspect NATS configuration directory path: %w", err)
	}
	dirFD, err := unix.Open(natsConfigDirectory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open protected NATS configuration directory without following symlinks: %w", err)
	}
	defer unix.Close(dirFD)
	var dirStat unix.Stat_t
	if err := unix.Fstat(dirFD, &dirStat); err != nil {
		return fmt.Errorf("inspect protected NATS configuration directory: %w", err)
	}
	if dirStat.Mode&unix.S_IFMT != unix.S_IFDIR || dirStat.Uid != 0 ||
		dirStat.Gid != natsGID || dirStat.Mode&07777 != 0750 {
		return errors.New("NATS configuration directory must be root:nats mode 0750")
	}
	if err := validatePinnedNATSServer(); err != nil {
		return err
	}

	return writeNATSConfigAt(dirFD, natsConfigDirectory, 0, natsGID, config, validateNATSConfigWithPinnedServer)
}

// writeNATSConfigAt writes the NATS configuration to the requested path.
func writeNATSConfigAt(dirFD int, directoryPath string, ownerUID, natsGID uint32, config []byte, validate func(string) error) error {
	if len(config) == 0 || len(config) > maxNATSConfigBytes || validate == nil {
		return errors.New("NATS configuration is empty, oversized, or missing its validator")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate temporary NATS config name: %w", err)
	}
	tempName := ".nats.conf." + hex.EncodeToString(nonce[:])
	fd, err := unix.Openat(dirFD, tempName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return fmt.Errorf("create temporary protected NATS configuration: %w", err)
	}
	tempPath := filepath.Join(directoryPath, tempName)
	tempFile := os.NewFile(uintptr(fd), tempPath)
	removeTemp := true
	defer func() {
		_ = tempFile.Close()
		if removeTemp {
			_ = unix.Unlinkat(dirFD, tempName, 0)
		}
	}()
	if _, err := tempFile.Write(config); err != nil {
		return fmt.Errorf("write temporary NATS configuration: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("sync temporary NATS configuration: %w", err)
	}
	if err := tempFile.Chown(int(ownerUID), int(natsGID)); err != nil {
		return fmt.Errorf("set NATS configuration ownership: %w", err)
	}
	if err := tempFile.Chmod(0640); err != nil {
		return fmt.Errorf("set NATS configuration permissions: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("sync protected NATS configuration metadata: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temporary NATS configuration: %w", err)
	}

	if err := validate(tempPath); err != nil {
		return err
	}
	if matches, err := existingNATSConfigMatches(dirFD, ownerUID, natsGID, config); err != nil {
		return err
	} else if matches {
		return nil
	}
	if err := unix.Renameat2(dirFD, tempName, dirFD, "nats.conf", unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			if matches, compareErr := existingNATSConfigMatches(dirFD, ownerUID, natsGID, config); compareErr == nil && matches {
				return nil
			}
			return errors.New("a different NATS configuration already exists; replacement requires a separate approved operation")
		}
		return fmt.Errorf("atomically install protected NATS configuration without replacement: %w", err)
	}
	removeTemp = false
	if err := unix.Fsync(dirFD); err != nil {
		return fmt.Errorf("sync NATS configuration directory after installation: %w", err)
	}
	return nil
}

// existingNATSConfigMatches checks whether an existing NATS configuration matches the requested settings.
func existingNATSConfigMatches(dirFD int, ownerUID, natsGID uint32, expected []byte) (bool, error) {
	fd, err := unix.Openat(dirFD, "nats.conf", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open existing NATS config without following symlinks: %w", err)
	}
	file := os.NewFile(uintptr(fd), natsConfigPath)
	defer file.Close()
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return false, fmt.Errorf("inspect existing NATS config: %w", err)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != ownerUID ||
		stat.Gid != natsGID || stat.Mode&07777 != 0640 {
		return false, errors.New("existing NATS config must be a regular root:nats mode 0640 file")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxNATSConfigBytes+1))
	if err != nil {
		return false, fmt.Errorf("read existing NATS config: %w", err)
	}
	if len(content) > maxNATSConfigBytes {
		return false, errors.New("existing NATS config exceeds the size limit")
	}
	return bytes.Equal(content, expected), nil
}

// validatePinnedNATSServer validates the pinned NATS server binary.
func validatePinnedNATSServer() error {
	if err := ensureNoSymlinkPath(filepath.Dir(natsServerBinaryPath)); err != nil {
		return fmt.Errorf("inspect pinned NATS binary directory path: %w", err)
	}
	fd, err := unix.Open(natsServerBinaryPath, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open pinned NATS server binary without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	statErr := unix.Fstat(fd, &stat)
	closeErr := unix.Close(fd)
	if statErr != nil {
		return fmt.Errorf("inspect pinned NATS server binary: %w", statErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close pinned NATS server binary: %w", closeErr)
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != 0 ||
		stat.Gid != 0 || stat.Mode&07777 != 0755 {
		return errors.New("pinned NATS server binary must be a root-owned regular 0755 file")
	}
	output, err := exec.Command(natsServerBinaryPath, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(output), "v2.15.3") {
		return fmt.Errorf("pinned NATS server binary version check failed: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

// validateNATSConfigWithPinnedServer checks the configuration using the pinned NATS server binary.
func validateNATSConfigWithPinnedServer(configPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, natsServerBinaryPath, "-t", "-c", configPath)
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		return errors.New("pinned NATS server config validation timed out")
	}
	if err != nil {
		return fmt.Errorf("pinned NATS server rejected the rendered TLS/auth configuration: %s", strings.TrimSpace(string(output)))
	}
	return nil
}

// systemStore opens the protected system PKI store.
func systemStore() (*pki.ProtectedStore, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("this operation must be invoked by the verified-SSH Setup workflow through the root-only helper")
	}
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up the euryphos service group: %w", err)
	}
	gid, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("the euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up the dedicated nats service group: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("the nats service group has an invalid numeric ID")
	}
	return pki.NewSystemProtectedStoreWithServiceGroups(uint32(gid), uint32(natsGID))
}

// validateMasterIdentity validates the installed Master certificate identity.
func validateMasterIdentity(identity pki.Identity) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	if identity.Service != "master" || identity.Purpose == pki.PurposeEndpointDevice {
		return errors.New("the initial PKI helper supports only Master service identities")
	}
	return nil
}

// decodeRequest decodes a bounded JSON request without unknown fields.
func decodeRequest(reader io.Reader) (helperRequest, error) {
	var request helperRequest
	payload, err := io.ReadAll(io.LimitReader(reader, maxRequestBytes+1))
	if err != nil {
		return request, err
	}
	if len(payload) == 0 || len(payload) > maxRequestBytes {
		return request, errors.New("PKI request is empty or exceeds the size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, fmt.Errorf("decode PKI request: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return request, errors.New("PKI request contains trailing JSON data")
	}
	return request, nil
}

// readPassphrase reads a passphrase from the configured secure input.
func readPassphrase(prompt string) (string, error) {
	if !term.IsTerminal(int(syscall.Stdin)) {
		return "", errors.New("offline root operations require an interactive terminal for passphrase entry")
	}
	fmt.Fprint(os.Stderr, prompt)
	value, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read passphrase: %w", err)
	}
	if len(value) == 0 || len(value) > 4096 {
		zero(value)
		return "", errors.New("passphrase is empty or too long")
	}
	passphrase := string(value)
	zero(value)
	return passphrase, nil
}

// readBoundedFile reads a file while enforcing the configured size limit.
func readBoundedFile(path string, maximum int64) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open input file without following symlinks: %w", err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Size < 1 || stat.Size > maximum {
		_ = unix.Close(fd)
		return nil, errors.New("input file type or size is unsafe")
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = unix.Close(fd)
		return nil, errors.New("could not wrap input file descriptor")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > maximum {
		return nil, errors.New("input file exceeds the size limit")
	}
	return data, nil
}

// isPKIPathMissing recognizes both os.PathError and wrapped x/sys/unix
// ENOENT errors returned by the no-follow protected-store implementation.
func isPKIPathMissing(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ENOENT)
}

// zero clears sensitive bytes from memory.
func zero(value []byte) {
	for index := range value {
		value[index] = 0
	}
}
