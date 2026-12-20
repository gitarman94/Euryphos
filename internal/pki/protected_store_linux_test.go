//go:build linux

package pki

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nats-io/nkeys"
)

func newTestStore(t *testing.T) (*ProtectedStore, string) {
	t.Helper()
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	store, err := NewProtectedStore(root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	return store, root
}

func TestProtectedStoreCreatesRestrictedLayout(t *testing.T) {
	store, root := newTestStore(t)
	if err := store.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	directories := []struct {
		path string
		mode os.FileMode
	}{
		{root, 0755},
		{filepath.Join(root, privateDirectory), 0700},
		{filepath.Join(root, trustDirectory), 0755},
		{filepath.Join(root, servicesDirectory), 0755},
		{filepath.Join(root, servicesDirectory, masterDirectory), 0750},
		{filepath.Join(root, servicesDirectory, "master-internal_service_server"), 0750},
		{filepath.Join(root, servicesDirectory, "master-internal_service_client"), 0750},
		{filepath.Join(root, servicesDirectory, "nats-internal_service_server"), 0755},
		{filepath.Join(root, servicesDirectory, "nats-internal_service_client"), 0755},
	}
	for _, directory := range directories {
		info, err := os.Stat(directory.path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.IsDir() || info.Mode().Perm() != directory.mode {
			t.Errorf("%s mode = %v, want %v", directory.path, info.Mode().Perm(), directory.mode)
		}
	}
}

func TestProtectedStoreWritesMasterKeyReadOnlyForService(t *testing.T) {
	store, root := newTestStore(t)
	request, err := GenerateServiceCSR(Identity{
		Purpose: PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterKey(request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(root, servicesDirectory, masterDirectory, masterKeyFile)
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("Master key mode = %04o, want 0640", info.Mode().Perm())
	}
	got, err := store.ReadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, request.PrivateKeyPEM) {
		t.Fatal("stored Master key differs from generated key")
	}
	if err := store.StoreMasterKey(request.PrivateKeyPEM); err == nil {
		t.Fatal("store replaced an existing Master key")
	}
}

func TestProtectedStoreStoresMasterCSRWithoutOverwriting(t *testing.T) {
	store, root := newTestStore(t)
	identity := Identity{
		Purpose: PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterKey(request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterCSR(request.CSRPEM); err != nil {
		t.Fatal(err)
	}
	restored, err := store.ReadMasterCSR()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, request.CSRPEM) {
		t.Fatal("stored Master CSR differs from generated CSR")
	}
	if err := ValidateServiceCSR(restored, request.PrivateKeyPEM, identity); err != nil {
		t.Fatalf("stored CSR/key pair failed validation: %v", err)
	}
	if err := store.StoreMasterCSR(request.CSRPEM); err == nil {
		t.Fatal("store replaced an existing Master CSR")
	}
	path := filepath.Join(root, servicesDirectory, masterDirectory, masterCSRFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("Master CSR mode = %04o, want 0640", info.Mode().Perm())
	}
}


func TestProtectedStoreStoresIntermediateCSRWithoutOverwriting(t *testing.T) {
	store, root := newTestStore(t)
	request, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIntermediateCSR(request.CSRPEM); err != nil {
		t.Fatal(err)
	}
	restored, err := store.ReadIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, request.CSRPEM) {
		t.Fatal("stored intermediate CSR differs from generated CSR")
	}
	if err := ValidateIntermediateCSR(restored, request.PrivateKeyPEM); err != nil {
		t.Fatalf("stored CSR/key pair failed validation: %v", err)
	}
	if err := store.StoreIntermediateCSR(request.CSRPEM); err == nil {
		t.Fatal("store replaced an existing intermediate CSR")
	}
	path := filepath.Join(root, trustDirectory, intermediateCSRFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("intermediate CSR mode = %04o, want 0644", info.Mode().Perm())
	}
}


func TestProtectedStoreReadRejectsDirectoryModeDrift(t *testing.T) {
	store, rootPath := newTestStore(t)
	root, err := GenerateRootCA(testNow())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err != nil {
		t.Fatal(err)
	}
	trustPath := filepath.Join(rootPath, trustDirectory)
	if err := os.Chmod(trustPath, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReadTrustedRoots(); err == nil {
		t.Fatal("service read succeeded after trust-directory permissions became unsafe")
	}
}

func TestProtectedStoreRejectsSymlinkedRootAndFiles(t *testing.T) {
	store, root := newTestStore(t)
	if err := store.EnsureLayout(); err != nil {
		t.Fatal(err)
	}

	linkRoot := filepath.Join(t.TempDir(), "pki-link")
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Fatal(err)
	}
	linked, err := NewProtectedStore(linkRoot, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := linked.EnsureLayout(); err == nil {
		t.Fatal("symlinked PKI root was accepted")
	}

	caPath := filepath.Join(root, trustDirectory, caChainFile)
	if err := os.Symlink("/etc/passwd", caPath); err != nil {
		t.Fatal(err)
	}
	if err := writeNewFile(caPath, []byte("test"), uint32(os.Getuid()), uint32(os.Getgid()), 0640); err == nil {
		t.Fatal("symlinked PKI file was accepted")
	}
}

func TestProtectedStoreRejectsUnsafeExistingDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "pki")
	if err := os.Mkdir(root, 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0777); err != nil {
		t.Fatal(err)
	}
	store, err := NewProtectedStore(root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureLayout(); err == nil {
		t.Fatal("world-writable PKI root directory was accepted")
	}
}

func TestProtectedStoreRejectsInvalidPrivateKey(t *testing.T) {
	store, _ := newTestStore(t)
	if err := store.StoreIntermediateKey([]byte("not a private key")); err == nil {
		t.Fatal("invalid intermediate private key was stored")
	}
}

func TestProtectedStoreStoresOnlyValidatedPublicTrustRoots(t *testing.T) {
	store, rootPath := newTestStore(t)
	root, err := GenerateRootCA(testNow())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err != nil {
		t.Fatal(err)
	}
	restored, err := store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, root.CertificatePEM) {
		t.Fatal("trusted root bundle differs from the generated public root")
	}
	path := filepath.Join(rootPath, trustDirectory, trustedRootsFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("trust bundle mode = %04o, want 0644", info.Mode().Perm())
	}
	if bytes.Contains(restored, []byte("PRIVATE KEY")) {
		t.Fatal("trusted root bundle contains private-key data")
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err == nil {
		t.Fatal("store replaced existing trust roots")
	}
}

func TestProtectedStoreRejectsExpiredOrNonCATrustRoots(t *testing.T) {
	store, _ := newTestStore(t)
	root, err := GenerateRootCA(testNow().Add(-rootLifetime - 48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, testNow()); err == nil {
		t.Fatal("expired trust root was accepted")
	}
	if err := store.StoreTrustedRoots([]byte("not a certificate"), testNow()); err == nil {
		t.Fatal("malformed trust root bundle was accepted")
	}
}

func TestProtectedStoreKeepsInternalServiceIdentitiesInSeparateSlots(t *testing.T) {
	store, root := newTestStore(t)
	masterClient := Identity{
		Purpose: PurposeInternalServiceClient, Service: "master",
		DeploymentID: "deployment-01", NodeID: "master-01",
	}
	natsServer := Identity{
		Purpose: PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"192.0.2.20"},
	}
	natsClient := Identity{
		Purpose: PurposeInternalServiceClient, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
	}
	natsAuthClient := Identity{
		Purpose: PurposeInternalServiceClient, Service: "nats-auth",
		DeploymentID: "deployment-01", NodeID: "master-01",
	}
	for _, identity := range []Identity{masterClient, natsServer, natsClient, natsAuthClient} {
		request, err := GenerateServiceCSR(identity)
		if err != nil {
			t.Fatalf("generate %s/%s CSR: %v", identity.Service, identity.Purpose, err)
		}
		if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err != nil {
			t.Fatalf("store %s/%s key: %v", identity.Service, identity.Purpose, err)
		}
		if err := store.StoreIdentityCSR(identity, request.CSRPEM); err != nil {
			t.Fatalf("store %s/%s CSR: %v", identity.Service, identity.Purpose, err)
		}
		key, err := store.ReadIdentityKey(identity)
		if err != nil {
			t.Fatalf("read %s/%s key: %v", identity.Service, identity.Purpose, err)
		}
		if !bytes.Equal(key, request.PrivateKeyPEM) {
			t.Fatalf("%s/%s key changed after storage", identity.Service, identity.Purpose)
		}
		csr, err := store.ReadIdentityCSR(identity)
		if err != nil {
			t.Fatalf("read %s/%s CSR: %v", identity.Service, identity.Purpose, err)
		}
		if !bytes.Equal(csr, request.CSRPEM) {
			t.Fatalf("%s/%s CSR changed after storage", identity.Service, identity.Purpose)
		}
		directory, err := identityDirectoryName(identity)
		if err != nil {
			t.Fatal(err)
		}
		keyPath := filepath.Join(root, servicesDirectory, directory, masterKeyFile)
		csrPath := filepath.Join(root, servicesDirectory, directory, masterCSRFile)
		csrInfo, err := os.Stat(csrPath)
		if err != nil {
			t.Fatal(err)
		}
		wantCSRMode := os.FileMode(0640)
		if identity.Service == "nats" {
			wantCSRMode = 0644
		}
		if csrInfo.Mode().Perm() != wantCSRMode {
			t.Errorf("%s CSR mode = %04o, want %04o", csrPath, csrInfo.Mode().Perm(), wantCSRMode)
		}
		info, err := os.Stat(keyPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0640 {
			t.Errorf("%s key mode = %04o, want 0640", keyPath, info.Mode().Perm())
		}
		if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err == nil {
			t.Errorf("%s/%s key slot allowed replacement", identity.Service, identity.Purpose)
		}
	}
	if _, err := identityDirectoryName(Identity{
		Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device-01",
	}); err == nil {
		t.Fatal("endpoint identity was accepted into server service-key storage")
	}
	for _, purpose := range []Purpose{PurposeInternalServiceServer, PurposeInternalServiceClient} {
		identity := Identity{Purpose: purpose, Service: "agent", DeploymentID: "deployment-01", NodeID: "agent-api"}
		if purpose == PurposeInternalServiceServer {
			identity.DNSNames = []string{"agent.example.test"}
		}
		if _, err := identityDirectoryName(identity); err == nil {
			t.Fatalf("retired Agent internal-service identity %q was accepted into protected storage", purpose)
		}
	}
	if _, err := identityDirectoryName(Identity{
		Purpose: PurposeInternalServiceClient, Service: "arbitrary", DeploymentID: "deployment-01", NodeID: "node-01",
	}); err == nil {
		t.Fatal("unknown service identity was accepted into protected storage")
	}
}

func TestProtectedStoreRejectsNATSAuthIdentityDirectoryPermissionDrift(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil { t.Fatal(err) }
	store, err := NewProtectedStore(filepath.Join(parent,"pki"),uint32(os.Getuid()),uint32(os.Getgid()),uint32(os.Getgid()))
	if err != nil { t.Fatal(err) }
	identity := Identity{Purpose:PurposeInternalServiceClient,Service:"nats-auth",DeploymentID:"deployment-01",NodeID:"master-01"}
	request, err := GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	defer zeroBytes(request.PrivateKeyPEM)
	if err := store.StoreIdentityKey(identity,request.PrivateKeyPEM); err != nil { t.Fatal(err) }
	if err := store.StoreIdentityCSR(identity,request.CSRPEM); err != nil { t.Fatal(err) }
	directory, err := store.identityDirectory(identity)
	if err != nil { t.Fatal(err) }
	if err := os.Chmod(directory,0700); err != nil { t.Fatal(err) }
	if _, err := store.ReadIdentityKey(identity); err == nil {
		t.Fatal("NATS auth responder key remained readable after its identity directory permissions drifted")
	}
}

func TestProtectedStoreSelectsDedicatedIdentityGroups(t *testing.T) {
	base := t.TempDir()
	masterGID := uint32(os.Getgid())
	natsGID := masterGID + 1
	store, err := NewProtectedStoreWithServiceGroups(
		filepath.Join(base, "pki"), uint32(os.Getuid()), uint32(os.Getgid()), masterGID, natsGID,
	)
	if err != nil {
		t.Fatal(err)
	}
	master := Identity{Purpose: PurposeInternalServiceClient, Service: "master", DeploymentID: "d1", NodeID: "m1"}
	natsServer := Identity{Purpose: PurposeInternalServiceServer, Service: "nats", DeploymentID: "d1", NodeID: "m1", DNSNames: []string{"nats.example.test"}}
	natsClient := Identity{Purpose: PurposeInternalServiceClient, Service: "nats", DeploymentID: "d1", NodeID: "m1"}
	natsAuthClient := Identity{Purpose: PurposeInternalServiceClient, Service: "nats-auth", DeploymentID: "d1", NodeID: "m1"}
	for _, test := range []struct {
		identity Identity
		want     uint32
	}{
		{master, masterGID},
		{natsServer, natsGID},
		{natsClient, natsGID},
		{natsAuthClient, masterGID},
	} {
		got, err := store.identityGroup(test.identity)
		if err != nil {
			t.Fatalf("resolve %s group: %v", test.identity.Service, err)
		}
		if got != test.want {
			t.Errorf("%s/%s group = %d, want %d", test.identity.Service, test.identity.Purpose, got, test.want)
		}
	}
	for _, purpose := range []Purpose{PurposeInternalServiceServer, PurposeInternalServiceClient} {
		identity := Identity{Purpose: purpose, Service: "agent", DeploymentID: "d1", NodeID: "api"}
		if purpose == PurposeInternalServiceServer {
			identity.DNSNames = []string{"agent.example.test"}
		}
		if _, err := store.identityGroup(identity); err == nil {
			t.Fatalf("retired Agent identity purpose %q received an internal-service group", purpose)
		}
	}
}

func TestProtectedStoreMigratesOnlyKnownLegacyDirectoryModes(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	legacyDirs := []string{
		root,
		filepath.Join(root, privateDirectory),
		filepath.Join(root, trustDirectory),
		filepath.Join(root, servicesDirectory),
		filepath.Join(root, servicesDirectory, masterDirectory),
		filepath.Join(root, servicesDirectory, "master-internal_service_server"),
		filepath.Join(root, servicesDirectory, "master-internal_service_client"),
		filepath.Join(root, servicesDirectory, "nats-internal_service_server"),
		filepath.Join(root, servicesDirectory, "nats-internal_service_client"),
	}
	for _, path := range legacyDirs {
		if err := os.MkdirAll(path, 0750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(root, privateDirectory), 0700); err != nil {
		t.Fatal(err)
	}
	store, err := NewProtectedStore(root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureLayout(); err != nil {
		t.Fatalf("known legacy layout was not migrated: %v", err)
	}
	for _, retiredSlot := range []string{"agent-internal_service_server", "agent-internal_service_client"} {
		path := filepath.Join(root, servicesDirectory, retiredSlot)
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("ProtectedStore recreated retired Agent identity directory %s: %v", path, err)
		}
	}
	natsIdentity := Identity{Purpose: PurposeInternalServiceServer, Service: "nats", DeploymentID: "d1", NodeID: "n1", DNSNames: []string{"nats.example.test"}}
	request, err := GenerateServiceCSR(natsIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityKey(natsIdentity, request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCSR(natsIdentity, request.CSRPEM); err != nil {
		t.Fatal(err)
	}
	natsCSRPath := filepath.Join(root, servicesDirectory, "nats-internal_service_server", masterCSRFile)
	if err := os.Chmod(natsCSRPath, 0640); err != nil {
		t.Fatal(err)
	}
	if err := store.EnsureLayout(); err != nil {
		t.Fatalf("legacy NATS CSR permissions were not migrated: %v", err)
	}
	csrInfo, err := os.Stat(natsCSRPath)
	if err != nil {
		t.Fatal(err)
	}
	if csrInfo.Mode().Perm() != 0644 {
		t.Fatalf("migrated NATS CSR mode = %04o, want 0644", csrInfo.Mode().Perm())
	}
	for path, want := range map[string]os.FileMode{
		root: 0755,
		filepath.Join(root, trustDirectory): 0755,
		filepath.Join(root, servicesDirectory): 0755,
		filepath.Join(root, privateDirectory): 0700,
		filepath.Join(root, servicesDirectory, masterDirectory): 0750,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s mode = %04o, want %04o", path, info.Mode().Perm(), want)
		}
	}
}

func TestProtectedStoreStoresNATSAuthCurveSeedWithoutReplacement(t *testing.T) {
	store, root := newTestStore(t)
	curve, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer curve.Wipe()
	seed, err := curve.Seed()
	if err != nil {
		t.Fatal(err)
	}
	defer zeroProtectedBytes(seed)
	if err := store.StoreNATSAuthCurveSeed(seed); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, servicesDirectory, masterDirectory, natsAuthCurveSeedFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("NATS auth XKey seed mode = %04o, want 0640", info.Mode().Perm())
	}
	got, err := store.ReadNATSAuthCurveSeed()
	if err != nil {
		t.Fatal(err)
	}
	defer zeroProtectedBytes(got)
	if !bytes.Equal(got, seed) {
		t.Fatal("stored NATS auth XKey seed differs from generated seed")
	}
	if err := store.StoreNATSAuthCurveSeed(seed); err == nil {
		t.Fatal("store replaced an existing NATS auth-callout XKey")
	}
}

func TestProtectedStoreRejectsNonCurveNATSAuthSeed(t *testing.T) {
	store, _ := newTestStore(t)
	for name, create := range map[string]func() (nkeys.KeyPair, error){
		"account": nkeys.CreateAccount,
		"user": nkeys.CreateUser,
	} {
		t.Run(name, func(t *testing.T) {
			key, err := create()
			if err != nil {
				t.Fatal(err)
			}
			defer key.Wipe()
			seed, err := key.Seed()
			if err != nil {
				t.Fatal(err)
			}
			defer zeroProtectedBytes(seed)
			if err := store.StoreNATSAuthCurveSeed(seed); err == nil {
				t.Fatal("NATS auth-callout XKey store accepted a non-curve seed")
			}
		})
	}
}

func TestProtectedStoreStoresNATSAuthAccountSeedWithoutReplacement(t *testing.T) {
	store, root := newTestStore(t)
	issuer, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Wipe()
	seed, err := issuer.Seed()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { for i := range seed { seed[i] = 0 } }()
	if err := store.StoreNATSAuthAccountSeed(seed); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, servicesDirectory, masterDirectory, natsAuthAccountSeedFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("NATS auth issuer seed mode = %04o, want 0640", info.Mode().Perm())
	}
	got, err := store.ReadNATSAuthAccountSeed()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { for i := range got { got[i] = 0 } }()
	if !bytes.Equal(got, seed) {
		t.Fatal("stored NATS auth issuer seed differs from generated seed")
	}
	if err := store.StoreNATSAuthAccountSeed(seed); err == nil {
		t.Fatal("store replaced an existing NATS auth-callout issuer key")
	}
}

func TestProtectedStoreRejectsNonAccountNATSAuthSeed(t *testing.T) {
	store, _ := newTestStore(t)
	userKey, err := nkeys.CreateUser()
	if err != nil {
		t.Fatal(err)
	}
	defer userKey.Wipe()
	seed, err := userKey.Seed()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { for i := range seed { seed[i] = 0 } }()
	if err := store.StoreNATSAuthAccountSeed(seed); err == nil {
		t.Fatal("NATS auth-callout store accepted a user seed instead of an account seed")
	}
}
