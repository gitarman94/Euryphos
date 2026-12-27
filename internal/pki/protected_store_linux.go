//go:build linux

package pki

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nkeys"
	"golang.org/x/sys/unix"
)

const (
	SystemPKIRoot       = "/etc/euryphos/pki"
	privateDirectory    = "private"
	trustDirectory      = "trust"
	servicesDirectory   = "services"
	masterDirectory     = "master"
	intermediateKeyFile = "intermediate.key"
	intermediateCSRFile = "intermediate.csr"
	caChainFile         = "ca-chain.pem"
	trustedRootsFile    = "trust-roots.pem"
	masterKeyFile       = "tls.key"
	masterCSRFile       = "tls.csr"
	masterCertFile      = "tls.crt"
	natsAuthAccountSeedFile = "nats-auth-account.seed"
	natsAuthCurveSeedFile = "nats-auth-xkey.seed"
	instructionSigningDirectory = "master-instruction-signing"
)

type ProtectedStore struct {
	rootPath   string
	rootUID    uint32
	rootGID    uint32
	serviceGID uint32
	natsGID    uint32
}

// NewProtectedStore creates a fixed-root store. Production uses
// /etc/euryphos/pki, root-owned public paths, and separate euryphos/nats
// groups for Master and NATS private-key files. Tests may inject a private
// temporary root owned by the current user.
func NewProtectedStore(rootPath string, rootUID, rootGID, serviceGID uint32) (*ProtectedStore, error) {
	if !filepath.IsAbs(rootPath) || filepath.Clean(rootPath) != rootPath ||
		strings.Contains(rootPath, "..") || rootPath == "/" {
		return nil, errors.New("PKI storage root must be a clean absolute path")
	}
	natsGID := serviceGID
	if rootPath == SystemPKIRoot {
		if natsGroup, err := user.LookupGroup("nats"); err == nil {
			parsed, parseErr := strconv.ParseUint(natsGroup.Gid, 10, 32)
			if parseErr != nil {
				return nil, errors.New("the nats service group has an invalid numeric ID")
			}
			natsGID = uint32(parsed)
		}
	}
	return NewProtectedStoreWithServiceGroups(rootPath, rootUID, rootGID, serviceGID, natsGID)
}

// NewProtectedStoreWithServiceGroups assigns NATS identity files to a
// distinct OS group. The legacy constructor uses one group for temporary
// test stores and resolves the nats group automatically for the system path.
func NewProtectedStoreWithServiceGroups(rootPath string, rootUID, rootGID, serviceGID, natsGID uint32) (*ProtectedStore, error) {
	if !filepath.IsAbs(rootPath) || filepath.Clean(rootPath) != rootPath ||
		strings.Contains(rootPath, "..") || rootPath == "/" {
		return nil, errors.New("PKI storage root must be a clean absolute path")
	}
	return &ProtectedStore{
		rootPath: rootPath, rootUID: rootUID, rootGID: rootGID, serviceGID: serviceGID, natsGID: natsGID,
	}, nil
}

// NewSystemProtectedStore opens the system protected PKI store using platform ownership rules.
func NewSystemProtectedStore(serviceGID uint32) (*ProtectedStore, error) {
	return NewSystemProtectedStoreWithServiceGroups(serviceGID, serviceGID)
}

// NewSystemProtectedStoreWithServiceGroups configures root-only PKI management
// with separate Master and NATS service groups.
func NewSystemProtectedStoreWithServiceGroups(serviceGID, natsGID uint32) (*ProtectedStore, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("PKI file operations require root privileges")
	}
	return NewProtectedStoreWithServiceGroups(SystemPKIRoot, 0, 0, serviceGID, natsGID)
}

// EnsureLayout creates and validates the protected PKI directory layout.
func (s *ProtectedStore) EnsureLayout() error {
	if s == nil {
		return errors.New("PKI store is not configured")
	}
	if s.rootPath == SystemPKIRoot {
		// Parent directories are root-owned and traversable by both services.
		// Private keys remain protected by their role-specific file groups.
		if err := ensureDirectory(filepath.Dir(s.rootPath), s.rootUID, s.rootGID, 0755); err != nil {
			return fmt.Errorf("prepare Euryphos configuration parent for PKI access: %w", err)
		}
	}
	if err := ensureDirectoryWithLegacy(s.rootPath, s.rootUID, s.rootGID, 0755, s.serviceGID, 0750); err != nil {
		return fmt.Errorf("prepare PKI root: %w", err)
	}
	for _, directory := range []struct {
		name string
		uid  uint32
		gid  uint32
		mode uint32
	}{
		{privateDirectory, s.rootUID, s.rootGID, 0700},
		{trustDirectory, s.rootUID, s.rootGID, 0755},
		{servicesDirectory, s.rootUID, s.rootGID, 0755},
		{filepath.Join(servicesDirectory, masterDirectory), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, instructionSigningDirectory), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "master-internal_service_server"), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "master-internal_service_client"), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "agent-internal_service_server"), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "agent-internal_service_client"), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "nats-internal_service_server"), s.rootUID, s.rootGID, 0755},
		{filepath.Join(servicesDirectory, "nats-internal_service_client"), s.rootUID, s.rootGID, 0755},
		{filepath.Join(servicesDirectory, "nats-auth-internal_service_client"), s.rootUID, s.serviceGID, 0750},
		{filepath.Join(servicesDirectory, "nats-control-internal_service_client"), s.rootUID, s.serviceGID, 0750},
	} {
		path := filepath.Join(s.rootPath, directory.name)
		var err error
		switch directory.name {
		case trustDirectory:
			err = ensureDirectoryWithLegacy(path, directory.uid, directory.gid, directory.mode, s.serviceGID, 0750)
		case servicesDirectory:
			err = ensureDirectoryWithLegacy(path, directory.uid, directory.gid, directory.mode, s.serviceGID, 0750)
		case "services/nats-internal_service_server", "services/nats-internal_service_client":
			err = ensureDirectoryWithLegacy(path, directory.uid, directory.gid, directory.mode, s.serviceGID, 0750)
		default:
			err = ensureDirectory(path, directory.uid, directory.gid, directory.mode)
		}
		if err != nil {
			return fmt.Errorf("prepare PKI directory %s: %w", directory.name, err)
		}
	}
	for _, identity := range []Identity{
		{Purpose: PurposeInternalServiceServer, Service: "nats", DeploymentID: "layout", NodeID: "layout", DNSNames: []string{"layout.invalid"}},
		{Purpose: PurposeInternalServiceClient, Service: "nats", DeploymentID: "layout", NodeID: "layout"},
	} {
		directory, err := s.identityDirectory(identity)
		if err != nil {
			return err
		}
		for _, file := range []struct {
			name string
			mode uint32
			max  int
		}{
			{masterKeyFile, 0640, MaxPEMBytes},
			{masterCSRFile, 0644, MaxCSRBytes},
			{masterCertFile, 0644, MaxPEMBytes},
		} {
			if err := migrateProtectedFileGroup(filepath.Join(directory, file.name), s.rootUID, s.serviceGID, s.natsGID, file.mode, file.max); err != nil {
				return fmt.Errorf("migrate NATS identity file %s: %w", file.name, err)
			}
		}
	}
	return nil
}

// verifyServiceLayout checks only directories the euryphos service account
// is expected to traverse. It deliberately does not open the root-only private
// key directory, and fails closed on ownership or mode drift.
func (s *ProtectedStore) verifyServiceLayout() error {
	if s == nil {
		return errors.New("PKI store is not configured")
	}
	parentMode := uint32(0700)
	if s.rootPath == SystemPKIRoot {
		parentMode = 0755
	}
	if err := ensureDirectory(filepath.Dir(s.rootPath), s.rootUID, s.rootGID, parentMode); err != nil {
		return fmt.Errorf("verify Euryphos configuration parent: %w", err)
	}
	if err := ensureDirectory(s.rootPath, s.rootUID, s.rootGID, 0755); err != nil {
		return fmt.Errorf("verify PKI root directory: %w", err)
	}
	for _, directory := range []struct {
		path string
		gid  uint32
		mode uint32
	}{
		{filepath.Join(s.rootPath, trustDirectory), s.rootGID, 0755},
		{filepath.Join(s.rootPath, servicesDirectory), s.rootGID, 0755},
		{filepath.Join(s.rootPath, servicesDirectory, masterDirectory), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, instructionSigningDirectory), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "master-internal_service_server"), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "master-internal_service_client"), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "agent-internal_service_server"), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "agent-internal_service_client"), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "nats-internal_service_server"), s.rootGID, 0755},
		{filepath.Join(s.rootPath, servicesDirectory, "nats-internal_service_client"), s.rootGID, 0755},
		{filepath.Join(s.rootPath, servicesDirectory, "nats-auth-internal_service_client"), s.serviceGID, 0750},
		{filepath.Join(s.rootPath, servicesDirectory, "nats-control-internal_service_client"), s.serviceGID, 0750},
	} {
		if err := ensureDirectory(directory.path, s.rootUID, directory.gid, directory.mode); err != nil {
			return fmt.Errorf("verify PKI service-readable directory %s: %w", directory.path, err)
		}
	}
	return nil
}

// StoreIntermediateKey stores the intermediate CA private key without replacement.
func (s *ProtectedStore) StoreIntermediateKey(keyPEM []byte) error {
	if _, err := parsePrivateKey(keyPEM); err != nil {
		return fmt.Errorf("refuse invalid intermediate key: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, privateDirectory, intermediateKeyFile),
		keyPEM, s.rootUID, s.rootGID, 0600)
}

// StoreIntermediateCSR stores the intermediate CA certificate request.
func (s *ProtectedStore) StoreIntermediateCSR(csrPEM []byte) error {
	if len(csrPEM) == 0 || len(csrPEM) > MaxCSRBytes {
		return errors.New("intermediate CSR is empty or exceeds the size limit")
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return fmt.Errorf("refuse invalid intermediate CSR: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return fmt.Errorf("refuse intermediate CSR with invalid signature: %w", err)
	}
	if csr.Subject.CommonName != "Euryphos Online Issuing Intermediate" ||
		!subjectOnlyCommonName(csr.Subject) || len(csr.Extensions) != 0 || len(csr.Attributes) != 0 {
		return errors.New("intermediate CSR does not match the required Euryphos intermediate identity")
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, trustDirectory, intermediateCSRFile),
		csrPEM, s.rootUID, s.rootGID, 0644)
}

// ReadIntermediateCSR reads the protected intermediate CA certificate request.
func (s *ProtectedStore) ReadIntermediateCSR() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, trustDirectory, intermediateCSRFile),
		s.rootUID, s.rootGID, 0644, MaxCSRBytes)
}

// ReadIntermediateKey reads the protected intermediate CA private key.
func (s *ProtectedStore) ReadIntermediateKey() ([]byte, error) {
	if s == nil || (s.rootPath == SystemPKIRoot && os.Geteuid() != 0) {
		return nil, errors.New("reading the online intermediate key requires root privileges")
	}
	if err := s.EnsureLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, privateDirectory, intermediateKeyFile),
		s.rootUID, s.rootGID, 0600, MaxPEMBytes)
}

// StoreCAChain stores a validated CA certificate chain.
func (s *ProtectedStore) StoreCAChain(chainPEM, intermediateKeyPEM []byte, now time.Time) error {
	if now.IsZero() {
		return errors.New("CA chain validation time is required")
	}
	if _, _, err := ValidateIntermediateBundle(chainPEM, intermediateKeyPEM, now); err != nil {
		return fmt.Errorf("refuse invalid issuing CA chain: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, trustDirectory, caChainFile),
		chainPEM, s.rootUID, s.rootGID, 0644)
}

// StoreTrustedRoots stores the trusted root certificate bundle.
func (s *ProtectedStore) StoreTrustedRoots(bundlePEM []byte, now time.Time) error {
	if now.IsZero() {
		return errors.New("trusted-root validation time is required")
	}
	certificates, err := parseCertificates(bundlePEM, 16, "trusted root bundle")
	if err != nil {
		return err
	}
	if len(certificates) == 0 {
		return errors.New("trusted root bundle is empty")
	}
	for _, certificate := range certificates {
		if !certificate.IsCA || !certificate.BasicConstraintsValid ||
			certificate.KeyUsage&x509.KeyUsageCertSign == 0 ||
			now.Before(certificate.NotBefore) || !now.Before(certificate.NotAfter) {
			return errors.New("trusted root bundle contains a non-signing or invalid CA certificate")
		}
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, trustDirectory, trustedRootsFile),
		bundlePEM, s.rootUID, s.rootGID, 0644)
}

// ReadTrustedRoots reads the protected trusted root certificate bundle.
func (s *ProtectedStore) ReadTrustedRoots() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, trustDirectory, trustedRootsFile),
		s.rootUID, s.rootGID, 0644, MaxPEMBytes)
}

// ReadCAChain reads the protected CA certificate chain.
func (s *ProtectedStore) ReadCAChain() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, trustDirectory, caChainFile),
		s.rootUID, s.rootGID, 0644, MaxPEMBytes)
}

// StoreMasterKey stores the Master private key without replacement.
func (s *ProtectedStore) StoreMasterKey(keyPEM []byte) error {
	if _, err := parsePrivateKey(keyPEM); err != nil {
		return fmt.Errorf("refuse invalid Master service key: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterKeyFile),
		keyPEM, s.rootUID, s.serviceGID, 0640)
}

// ReadMasterKey reads the protected Master private key.
func (s *ProtectedStore) ReadMasterKey() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterKeyFile),
		s.rootUID, s.serviceGID, 0640, MaxPEMBytes)
}

// StoreNATSAuthAccountSeed stores the protected NATS authorization account seed.
func (s *ProtectedStore) StoreNATSAuthAccountSeed(seed []byte) error {
	if len(seed) == 0 || len(seed) > 512 {
		return errors.New("NATS auth-callout account seed is empty or oversized")
	}
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return fmt.Errorf("refuse invalid NATS auth-callout account seed: %w", err)
	}
	defer keyPair.Wipe()
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		return errors.New("NATS auth-callout seed must be an account NKey")
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, natsAuthAccountSeedFile),
		seed, s.rootUID, s.serviceGID, 0640)
}

// ReadNATSAuthAccountSeed reads the protected NATS authorization account seed.
func (s *ProtectedStore) ReadNATSAuthAccountSeed() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	seed, err := readProtectedFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, natsAuthAccountSeedFile),
		s.rootUID, s.serviceGID, 0640, 512)
	if err != nil {
		return nil, err
	}
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		for i := range seed { seed[i] = 0 }
		return nil, fmt.Errorf("stored NATS auth-callout account seed is invalid: %w", err)
	}
	defer keyPair.Wipe()
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		for i := range seed { seed[i] = 0 }
		return nil, errors.New("stored NATS auth-callout seed is not an account NKey")
	}
	return seed, nil
}

// StoreNATSAuthCurveSeed stores the protected XKey seed used to encrypt NATS auth-callout traffic.
func (s *ProtectedStore) StoreNATSAuthCurveSeed(seed []byte) error {
	if len(seed) == 0 || len(seed) > 512 {
		return errors.New("NATS auth-callout XKey seed is empty or oversized")
	}
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return fmt.Errorf("refuse invalid NATS auth-callout XKey seed: %w", err)
	}
	defer keyPair.Wipe()
	if !bytes.HasPrefix(seed, []byte("SX")) {
		return errors.New("NATS auth-callout XKey seed must use the curve seed prefix")
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		return errors.New("NATS auth-callout XKey seed must produce a public curve key")
	}
	if _, err := nkeys.FromPublicKey(publicKey); err != nil {
		return fmt.Errorf("NATS auth-callout XKey public value is invalid: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, natsAuthCurveSeedFile),
		seed, s.rootUID, s.serviceGID, 0640)
}

// ReadNATSAuthCurveSeed reads and validates the protected auth-callout XKey seed.
func (s *ProtectedStore) ReadNATSAuthCurveSeed() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	seed, err := readProtectedFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, natsAuthCurveSeedFile),
		s.rootUID, s.serviceGID, 0640, 512)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(seed, []byte("SX")) {
		zeroProtectedBytes(seed)
		return nil, errors.New("stored NATS auth-callout XKey seed has an invalid curve prefix")
	}
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		zeroProtectedBytes(seed)
		return nil, fmt.Errorf("stored NATS auth-callout XKey seed is invalid: %w", err)
	}
	defer keyPair.Wipe()
	publicKey, err := keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		zeroProtectedBytes(seed)
		return nil, errors.New("stored NATS auth-callout XKey seed does not produce a public curve key")
	}
	if _, err := nkeys.FromPublicKey(publicKey); err != nil {
		zeroProtectedBytes(seed)
		return nil, fmt.Errorf("stored NATS auth-callout XKey public value is invalid: %w", err)
	}
	return seed, nil
}

// zeroProtectedBytes clears protected private material held in a byte slice.
func zeroProtectedBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// StoreMasterCSR stores the Master certificate request.
func (s *ProtectedStore) StoreMasterCSR(csrPEM []byte) error {
	if len(csrPEM) == 0 || len(csrPEM) > MaxCSRBytes {
		return errors.New("Master CSR is empty or exceeds the size limit")
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return fmt.Errorf("refuse invalid Master CSR: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return fmt.Errorf("refuse Master CSR with invalid signature: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterCSRFile),
		csrPEM, s.rootUID, s.serviceGID, 0640)
}

// ReadMasterCSR reads the protected Master certificate request.
func (s *ProtectedStore) ReadMasterCSR() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterCSRFile),
		s.rootUID, s.serviceGID, 0640, MaxCSRBytes)
}

// StoreMasterCertificate stores the issued Master certificate chain.
func (s *ProtectedStore) StoreMasterCertificate(certChainPEM []byte) error {
	if len(certChainPEM) == 0 || len(certChainPEM) > MaxPEMBytes {
		return errors.New("Master certificate chain is empty or exceeds the size limit")
	}
	if _, err := parseCertificates(certChainPEM, maxCertificateChain, "Master certificate chain"); err != nil {
		return err
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterCertFile),
		certChainPEM, s.rootUID, s.serviceGID, 0640)
}

// ReadMasterCertificate reads the protected Master certificate chain.
func (s *ProtectedStore) ReadMasterCertificate() ([]byte, error) {
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	return readProtectedFile(filepath.Join(s.rootPath, servicesDirectory, masterDirectory, masterCertFile),
		s.rootUID, s.serviceGID, 0640, MaxPEMBytes)
}


// identityDirectoryName maps the deliberately small internal service identity
// allowlist to a fixed protected directory. It does not accept filesystem paths
// from callers and keeps Master/browser and each internal client/server key apart.
func identityDirectoryName(identity Identity) (string, error) {
	if err := identity.Validate(); err != nil {
		return "", err
	}
	if identity.Purpose != PurposeInternalServiceServer && identity.Purpose != PurposeInternalServiceClient {
		return "", errors.New("protected service identity storage accepts only internal service identities")
	}
	return identity.Service + "-" + string(identity.Purpose), nil
}

// identityPublicFileMode returns the public certificate file mode for the protected identity.
func (s *ProtectedStore) identityPublicFileMode(identity Identity) (uint32, error) {
	if err := identity.Validate(); err != nil {
		return 0, err
	}
	if identity.Service == "nats" {
		return 0644, nil
	}
	if identity.Service == "master" || identity.Service == "agent" || identity.Service == "nats-auth" || identity.Service == "nats-control" {
		return 0640, nil
	}
	return 0, errors.New("unknown internal service identity")
}

// identityGroup returns the required group for protected identity files.
func (s *ProtectedStore) identityGroup(identity Identity) (uint32, error) {
	if err := identity.Validate(); err != nil {
		return 0, err
	}
	if identity.Service == "nats" {
		return s.natsGID, nil
	}
	if identity.Service == "master" || identity.Service == "agent" || identity.Service == "nats-auth" || identity.Service == "nats-control" {
		return s.serviceGID, nil
	}
	return 0, errors.New("unknown internal service identity")
}

// identityDirectory returns the protected directory for an identity purpose.
func (s *ProtectedStore) identityDirectory(identity Identity) (string, error) {
	name, err := identityDirectoryName(identity)
	if err != nil {
		return "", err
	}
	if s == nil {
		return "", errors.New("PKI store is not configured")
	}
	return filepath.Join(s.rootPath, servicesDirectory, name), nil
}

// StoreIdentityKey stores a service-specific key in its own root-owned,
// service-readable slot. The key is never shared with another service or purpose.
func (s *ProtectedStore) StoreIdentityKey(identity Identity, keyPEM []byte) error {
	if _, err := identityDirectoryName(identity); err != nil {
		return err
	}
	if _, err := parsePrivateKey(keyPEM); err != nil {
		return fmt.Errorf("refuse invalid service identity key: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	directory, _ := s.identityDirectory(identity)
	gid, _ := s.identityGroup(identity)
	return writeNewFile(filepath.Join(directory, masterKeyFile), keyPEM, s.rootUID, gid, 0640)
}

// ReadIdentityKey reads a protected identity private key.
func (s *ProtectedStore) ReadIdentityKey(identity Identity) ([]byte, error) {
	if _, err := identityDirectoryName(identity); err != nil {
		return nil, err
	}
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	directory, _ := s.identityDirectory(identity)
	gid, _ := s.identityGroup(identity)
	return readProtectedFile(filepath.Join(directory, masterKeyFile), s.rootUID, gid, 0640, MaxPEMBytes)
}

// StoreIdentityCSR stores an identity certificate request.
func (s *ProtectedStore) StoreIdentityCSR(identity Identity, csrPEM []byte) error {
	if len(csrPEM) == 0 || len(csrPEM) > MaxCSRBytes {
		return errors.New("service identity CSR is empty or exceeds the size limit")
	}
	key, err := s.ReadIdentityKey(identity)
	if err != nil {
		return fmt.Errorf("read stored service identity key before storing CSR: %w", err)
	}
	defer zeroBytes(key)
	if err := ValidateServiceCSR(csrPEM, key, identity); err != nil {
		return fmt.Errorf("refuse CSR that does not match the stored service identity key: %w", err)
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	directory, _ := s.identityDirectory(identity)
	gid, _ := s.identityGroup(identity)
	mode, _ := s.identityPublicFileMode(identity)
	return writeNewFile(filepath.Join(directory, masterCSRFile), csrPEM, s.rootUID, gid, mode)
}

// ReadIdentityCSR reads a protected identity certificate request.
func (s *ProtectedStore) ReadIdentityCSR(identity Identity) ([]byte, error) {
	if _, err := identityDirectoryName(identity); err != nil {
		return nil, err
	}
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	directory, _ := s.identityDirectory(identity)
	gid, _ := s.identityGroup(identity)
	mode, _ := s.identityPublicFileMode(identity)
	return readProtectedFile(filepath.Join(directory, masterCSRFile), s.rootUID, gid, mode, MaxCSRBytes)
}

// StoreIdentityCertificate stores an issued identity certificate chain.
func (s *ProtectedStore) StoreIdentityCertificate(identity Identity, chainPEM []byte) error {
	if len(chainPEM) == 0 || len(chainPEM) > MaxPEMBytes {
		return errors.New("service identity certificate chain is empty or exceeds the size limit")
	}
	if _, err := parseCertificates(chainPEM, maxCertificateChain, "service identity certificate chain"); err != nil {
		return err
	}
	if err := s.EnsureLayout(); err != nil {
		return err
	}
	directory, err := s.identityDirectory(identity)
	if err != nil {
		return err
	}
	gid, _ := s.identityGroup(identity)
	mode, _ := s.identityPublicFileMode(identity)
	return writeNewFile(filepath.Join(directory, masterCertFile), chainPEM, s.rootUID, gid, mode)
}

// ReadIdentityCertificate reads a protected identity certificate chain.
func (s *ProtectedStore) ReadIdentityCertificate(identity Identity) ([]byte, error) {
	if _, err := identityDirectoryName(identity); err != nil {
		return nil, err
	}
	if err := s.verifyServiceLayout(); err != nil {
		return nil, err
	}
	directory, _ := s.identityDirectory(identity)
	gid, _ := s.identityGroup(identity)
	mode, _ := s.identityPublicFileMode(identity)
	return readProtectedFile(filepath.Join(directory, masterCertFile), s.rootUID, gid, mode, MaxPEMBytes)
}

// ensureDirectoryWithLegacy permits exactly one known P1.6.3-to-P1.6.4.4
// ownership transition. Unknown ownership or permission drift remains fatal.
func ensureDirectoryWithLegacy(path string, uid, gid, mode, legacyGID, legacyMode uint32) error {
	if err := ensureDirectory(path, uid, gid, mode); err == nil {
		return nil
	}
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return fmt.Errorf("open legacy PKI directory without following symlinks: %w", err)
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != uid ||
		(stat.Gid != legacyGID && stat.Gid != gid) || stat.Mode&07777 != legacyMode {
		return errors.New("existing PKI directory does not match the one permitted legacy ownership state")
	}
	if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
		return fmt.Errorf("migrate PKI directory group ownership: %w", err)
	}
	if err := unix.Fchmod(fd, mode); err != nil {
		return fmt.Errorf("migrate PKI directory permissions: %w", err)
	}
	if err := unix.Fsync(fd); err != nil {
		return err
	}
	if err := unix.Fsync(parentFD); err != nil {
		return err
	}
	return nil
}

// migrateProtectedFileGroup updates ownership of an existing protected file to the required group.
func migrateProtectedFileGroup(path string, uid, oldGID, newGID, mode uint32, maxBytes int) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err == unix.ENOENT {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open NATS PKI file without following symlinks: %w", err)
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uid || stat.Size < 1 || stat.Size > int64(maxBytes) {
		return errors.New("NATS PKI file type, owner, or size is unsafe")
	}
	if stat.Gid == newGID && stat.Mode&07777 == mode {
		return nil
	}
	if (stat.Gid != oldGID && stat.Gid != newGID) || stat.Mode&07777 != 0640 {
		return errors.New("NATS PKI file does not match the one permitted legacy ownership state")
	}
	if err := unix.Fchown(fd, int(uid), int(newGID)); err != nil {
		return fmt.Errorf("migrate NATS PKI file group: %w", err)
	}
	if err := unix.Fchmod(fd, mode); err != nil {
		return fmt.Errorf("migrate NATS PKI file permissions: %w", err)
	}
	if err := unix.Fsync(fd); err != nil {
		return err
	}
	return unix.Fsync(parentFD)
}

// ensureDirectory creates or validates a protected directory.
func ensureDirectory(path string, uid, gid, mode uint32) error {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)

	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	created := false
	if err == unix.ENOENT {
		mkdirErr := unix.Mkdirat(parentFD, leaf, 0700)
		if mkdirErr != nil && mkdirErr != unix.EEXIST {
			return mkdirErr
		}
		created = mkdirErr == nil
		fd, err = unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != nil {
			return fmt.Errorf("open PKI directory without following symlinks: %w", err)
		}
	}
	if err != nil {
		return fmt.Errorf("open directory without following symlinks: %w", err)
	}
	defer unix.Close(fd)

	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return errors.New("PKI path component is not a directory")
	}
	if created {
		if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
			return fmt.Errorf("set PKI directory owner: %w", err)
		}
		if err := unix.Fchmod(fd, mode); err != nil {
			return fmt.Errorf("set PKI directory permissions: %w", err)
		}
		if err := unix.Fsync(parentFD); err != nil {
			return err
		}
		return nil
	}
	if stat.Uid != uid || stat.Gid != gid || stat.Mode&07777 != mode {
		return fmt.Errorf("unsafe directory owner or permissions (uid=%d gid=%d mode=%04o; expected uid=%d gid=%d mode=%04o)",
			stat.Uid, stat.Gid, stat.Mode&07777, uid, gid, mode)
	}
	return nil
}

// writeNewFile creates a protected file without replacing an existing file.
func writeNewFile(path string, data []byte, uid, gid, mode uint32) error {
	if len(data) == 0 || len(data) > MaxPEMBytes {
		return errors.New("PKI file content is empty or exceeds the size limit")
	}
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return err
	}
	defer unix.Close(parentFD)

	var existing unix.Stat_t
	if err := unix.Fstatat(parentFD, leaf, &existing, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		if existing.Mode&unix.S_IFMT == unix.S_IFLNK {
			return errors.New("refuse to write through a PKI file symlink")
		}
		if existing.Mode&unix.S_IFMT != unix.S_IFREG {
			return errors.New("existing PKI path is not a regular file")
		}
		return errors.New("refuse to replace existing PKI material")
	} else if err != unix.ENOENT {
		return fmt.Errorf("inspect destination PKI file: %w", err)
	}

	randomName, err := randomTemporaryName()
	if err != nil {
		return err
	}
	fd, err := unix.Openat(parentFD, randomName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return fmt.Errorf("create temporary PKI file: %w", err)
	}
	committed := false
	defer func() {
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		if !committed {
			_ = unix.Unlinkat(parentFD, randomName, 0)
		}
	}()

	for len(data) > 0 {
		n, writeErr := unix.Write(fd, data)
		if writeErr != nil {
			return fmt.Errorf("write PKI file: %w", writeErr)
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	if err := unix.Fsync(fd); err != nil {
		return fmt.Errorf("sync PKI file: %w", err)
	}
	if err := unix.Fchown(fd, int(uid), int(gid)); err != nil {
		return fmt.Errorf("set PKI file owner: %w", err)
	}
	if err := unix.Fchmod(fd, mode); err != nil {
		return fmt.Errorf("set PKI file permissions: %w", err)
	}
	if err := unix.Close(fd); err != nil {
		fd = -1
		return fmt.Errorf("close PKI file: %w", err)
	}
	fd = -1

	if err := unix.Renameat2(parentFD, randomName, parentFD, leaf, unix.RENAME_NOREPLACE); err != nil {
		return fmt.Errorf("publish PKI file without replacing existing material: %w", err)
	}
	committed = true
	if err := unix.Fsync(parentFD); err != nil {
		return fmt.Errorf("sync PKI directory after publishing file: %w", err)
	}
	return nil
}

// readProtectedFile reads a protected file after validating its ownership and permissions.
func readProtectedFile(path string, uid, gid, mode uint32, maxBytes int) ([]byte, error) {
	parentFD, leaf, err := openParentDirectory(path)
	if err != nil {
		return nil, err
	}
	defer unix.Close(parentFD)
	fd, err := unix.Openat(parentFD, leaf, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open PKI file without following symlinks: %w", err)
	}

	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uid || stat.Gid != gid ||
		stat.Mode&07777 != mode || stat.Size < 1 || stat.Size > int64(maxBytes) {
		_ = unix.Close(fd)
		return nil, errors.New("PKI file type, owner, permissions, or size is unsafe")
	}
	file := os.NewFile(uintptr(fd), path)
	if file == nil {
		_ = unix.Close(fd)
		return nil, errors.New("could not wrap PKI file descriptor")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > maxBytes {
		return nil, errors.New("PKI file content is empty or exceeds the size limit")
	}
	return data, nil
}

// openParentDirectory opens and validates the parent directory for a protected file operation.
func openParentDirectory(path string) (int, string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return -1, "", errors.New("PKI file path must be clean and absolute")
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) < 2 {
		return -1, "", errors.New("PKI file path has no parent directory")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return -1, "", errors.New("PKI file path contains an unsafe component")
		}
	}
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, "", err
	}
	for _, part := range parts[:len(parts)-1] {
		next, openErr := unix.Openat(fd, part,
			unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if openErr != nil {
			_ = unix.Close(fd)
			return -1, "", fmt.Errorf("open PKI parent directory %s without following symlinks: %w", part, openErr)
		}
		_ = unix.Close(fd)
		fd = next
	}
	return fd, parts[len(parts)-1], nil
}

// randomTemporaryName generates a unique temporary filename for protected writes.
func randomTemporaryName() (string, error) {
	var random [16]byte
	if _, err := unix.Getrandom(random[:], 0); err != nil {
		return "", fmt.Errorf("generate temporary PKI file name: %w", err)
	}
	return ".euryphos-pki-" + fmt.Sprintf("%x", random[:]), nil
}
