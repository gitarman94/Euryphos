//go:build linux

package main

import (
	"bytes"
	"errors"
	"encoding/json"
	"encoding/pem"
	"os"
	"strings"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

func TestDecodeRequestRejectsUnknownAndTrailingJSON(t *testing.T) {
	valid := []byte(`{"identity":{"purpose":"browser_https","service":"master","dns_names":["console.example.test"]}}`)
	if _, err := decodeRequest(bytes.NewReader(valid)); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	unknown := []byte(`{"identity":{"purpose":"browser_https","service":"master","dns_names":["console.example.test"]},"path":"/tmp/key"}`)
	if _, err := decodeRequest(bytes.NewReader(unknown)); err == nil {
		t.Fatal("unknown path field was accepted")
	}
	trailing := append(append([]byte(nil), valid...), []byte(`{"identity":{}}`)...)
	if _, err := decodeRequest(bytes.NewReader(trailing)); err == nil {
		t.Fatal("trailing JSON object was accepted")
	}
}

func TestOfflineRootExportWritesEncryptedKeyOnly(t *testing.T) {
	root, err := pki.GenerateRootCA(testTime())
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, "test-only-long-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	defer zero(encrypted)
	output := filepath.Join(t.TempDir(), "root-material")
	if err := writeOfflineRootFiles(output, root.CertificatePEM, encrypted); err != nil {
		t.Fatal(err)
	}
	keyExport, err := os.ReadFile(filepath.Join(output, "root-ca.key.age"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(keyExport, []byte("PRIVATE KEY")) {
		t.Fatal("offline root key export is not encrypted")
	}
	cert, err := os.ReadFile(filepath.Join(output, "root-ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cert, root.CertificatePEM) {
		t.Fatal("public root certificate changed during export")
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("offline root directory mode = %04o, want 0700", info.Mode().Perm())
	}
}

func TestReadBoundedFileRejectsSymlinks(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readBoundedFile(link, 1024); err == nil {
		t.Fatal("symlinked input file was accepted")
	}
}

func TestOfflineRootExportRefusesExistingDirectory(t *testing.T) {
	output := filepath.Join(t.TempDir(), "already-exists")
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeOfflineRootFiles(output, []byte("certificate"), []byte("encrypted")); err == nil {
		t.Fatal("existing offline root output directory was accepted")
	}
}

func TestEnsureNoSymlinkPathRejectsSymlink(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := ensureNoSymlinkPath(link); err == nil {
		t.Fatal("symlinked output path was accepted")
	}
}

func TestRunRejectsUnknownCommand(t *testing.T) {
	if err := run([]string{"run-arbitrary-shell"}); err == nil {
		t.Fatal("unknown helper command was accepted")
	}
}

func testTime() time.Time {
	return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
}


func TestIssueAndStoreMasterCertificateIsIdempotentAndIdentityBound(t *testing.T) {
	now := testTime()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)

	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(intermediateRequest.PrivateKeyPEM)
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	caChain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)

	rootParent := t.TempDir()
	if err := os.Chmod(rootParent, 0700); err != nil {
		t.Fatal(err)
	}
	rootDir := filepath.Join(rootParent, "pki")
	store, err := pki.NewProtectedStore(
		rootDir, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIntermediateKey(intermediateRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCAChain(caChain, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}

	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"}, IPAddresses: []string{"192.0.2.25"},
	}
	masterRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(masterRequest.PrivateKeyPEM)
	if err := store.StoreMasterKey(masterRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterCSR(masterRequest.CSRPEM); err != nil {
		t.Fatal(err)
	}
	request := helperRequest{Identity: identity, CSRPEM: masterRequest.CSRPEM}

	first, err := issueAndStoreMasterCertificate(store, request, now)
	if err != nil {
		t.Fatalf("issue and store Master leaf: %v", err)
	}
	stored, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("PRIVATE KEY")) {
		t.Fatal("stored Master certificate chain contains private-key material")
	}
	if _, err := pki.ValidateIdentityCertificate(
		stored, masterRequest.PrivateKeyPEM, root.CertificatePEM, identity, now,
	); err != nil {
		t.Fatalf("stored Master certificate does not validate: %v", err)
	}

	second, err := issueAndStoreMasterCertificate(store, request, now)
	if err != nil {
		t.Fatalf("idempotent issuance retry failed: %v", err)
	}
	if first.FingerprintSHA256 != second.FingerprintSHA256 {
		t.Fatalf("retry changed certificate fingerprint: %s != %s", first.FingerprintSHA256, second.FingerprintSHA256)
	}
	afterRetry, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, afterRetry) {
		t.Fatal("idempotent retry replaced the stored Master certificate")
	}

	wrongIdentity := identity
	wrongIdentity.DNSNames = []string{"other.example.test"}
	if _, err := issueAndStoreMasterCertificate(store, helperRequest{
		Identity: wrongIdentity, CSRPEM: masterRequest.CSRPEM,
	}, now); err == nil {
		t.Fatal("stored Master CSR was accepted for a different DNS identity")
	}
	afterRejected, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, afterRejected) {
		t.Fatal("rejected identity change modified the stored Master certificate")
	}
}


func TestIdentityJSONRequestDoesNotAcceptArbitraryPath(t *testing.T) {
	request := helperRequest{Identity: pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeRequest(bytes.NewReader(payload)); err != nil {
		t.Fatal(err)
	}
}

func TestInternalServiceCSRAndCertificateProvisioningIsIdempotentAndIdentityBound(t *testing.T) {
	now := testTime()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(intermediateRequest.PrivateKeyPEM)
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	caChain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := pki.NewProtectedStore(filepath.Join(parent, "pki"), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIntermediateKey(intermediateRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCAChain(caChain, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"192.0.2.20"},
	}
	csr, err := createOrRetrieveServiceCSR(store, identity)
	if err != nil {
		t.Fatalf("create internal service CSR: %v", err)
	}
	retriedCSR, err := createOrRetrieveServiceCSR(store, identity)
	if err != nil {
		t.Fatalf("retrieve internal service CSR on retry: %v", err)
	}
	if !bytes.Equal(csr, retriedCSR) {
		t.Fatal("CSR retry generated or returned different key-bound CSR bytes")
	}
	key, err := store.ReadIdentityKey(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(key)
	if err := pki.ValidateServiceCSR(csr, key, identity); err != nil {
		t.Fatalf("stored service CSR does not match the target-held key: %v", err)
	}
	request := helperRequest{Identity: identity, CSRPEM: csr}
	first, err := issueAndStoreServiceCertificate(store, request, now)
	if err != nil {
		t.Fatalf("issue internal service certificate: %v", err)
	}
	stored, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("PRIVATE KEY")) {
		t.Fatal("stored certificate chain contains private-key material")
	}
	if _, err := pki.ValidateIdentityCertificate(stored, key, root.CertificatePEM, identity, now); err != nil {
		t.Fatalf("stored internal service certificate does not validate: %v", err)
	}
	second, err := issueAndStoreServiceCertificate(store, request, now)
	if err != nil {
		t.Fatalf("idempotent internal service issuance retry failed: %v", err)
	}
	if first.FingerprintSHA256 != second.FingerprintSHA256 {
		t.Fatal("internal service issuance retry changed the certificate fingerprint")
	}
	afterRetry, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, afterRetry) {
		t.Fatal("idempotent retry replaced the stored service certificate")
	}
	wrongIdentity := identity
	wrongIdentity.NodeID = "other-node"
	if _, err := issueAndStoreServiceCertificate(store, helperRequest{Identity: wrongIdentity, CSRPEM: csr}, now); err == nil {
		t.Fatal("stored service CSR was accepted for a different node identity")
	}
	afterRejected, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stored, afterRejected) {
		t.Fatal("rejected identity substitution changed the stored certificate")
	}
}

func TestInstallServiceCertificateImportsCustomerTrustWithoutReplacement(t *testing.T) {
	now := testTime()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(intermediateRequest.PrivateKeyPEM)
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient, Service: "master",
		DeploymentID: "deployment-01", NodeID: "master-01",
	}
	serviceRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(serviceRequest.PrivateKeyPEM)
	leaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, serviceRequest.CSRPEM, identity, now)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := pki.NewProtectedStore(filepath.Join(parent, "pki"), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityKey(identity, serviceRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCSR(identity, serviceRequest.CSRPEM); err != nil {
		t.Fatal(err)
	}
	request := helperRequest{Identity: identity, CertificateChainPEM: chain, TrustBundlePEM: root.CertificatePEM}
	first, err := installServiceCertificate(store, request, now)
	if err != nil {
		t.Fatalf("import customer-signed service certificate: %v", err)
	}
	second, err := installServiceCertificate(store, request, now)
	if err != nil {
		t.Fatalf("idempotent customer certificate import retry failed: %v", err)
	}
	if first.FingerprintSHA256 != second.FingerprintSHA256 {
		t.Fatal("customer certificate import retry changed fingerprint")
	}
	otherRoot, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(otherRoot.PrivateKeyPEM)
	request.TrustBundlePEM = otherRoot.CertificatePEM
	if _, err := installServiceCertificate(store, request, now); err == nil {
		t.Fatal("customer import replaced an existing trust bundle")
	}
}

func testCustomerCertificateForIdentity(t *testing.T, now time.Time, identity pki.Identity, csrPEM []byte) (chain, rootCertificate []byte) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(intermediateRequest.PrivateKeyPEM)
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, csrPEM, identity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	return append(append([]byte(nil), leaf...), intermediateCertificate...), append([]byte(nil), root.CertificatePEM...)
}

func newTestProtectedStore(t *testing.T) *pki.ProtectedStore {
	t.Helper()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := pki.NewProtectedStore(
		filepath.Join(parent, "pki"), uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestInstallServiceCertificateRejectsReplacementWithoutTrustSideEffect(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"}, IPAddresses: []string{"192.0.2.20"},
	}
	serviceRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(serviceRequest.PrivateKeyPEM)
	firstChain, _ := testCustomerCertificateForIdentity(t, now, identity, serviceRequest.CSRPEM)
	secondChain, secondRoot := testCustomerCertificateForIdentity(t, now, identity, serviceRequest.CSRPEM)
	store := newTestProtectedStore(t)
	if err := store.StoreIdentityKey(identity, serviceRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCSR(identity, serviceRequest.CSRPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCertificate(identity, firstChain); err != nil {
		t.Fatal(err)
	}
	if _, err := installServiceCertificate(store, helperRequest{
		Identity: identity, CertificateChainPEM: secondChain, TrustBundlePEM: secondRoot,
	}, now); err == nil {
		t.Fatal("different pre-existing service certificate was accepted")
	}
	if _, err := store.ReadTrustedRoots(); !isPKIPathMissing(err) {
		t.Fatalf("rejected service certificate import left trust material behind: %v", err)
	}
	persisted, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(persisted, firstChain) {
		t.Fatal("rejected service certificate import changed the existing certificate")
	}
}

func TestInstallMasterCertificateIsIdempotentAndRejectsReplacementWithoutTrustSideEffect(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"}, IPAddresses: []string{"192.0.2.25"},
	}
	masterRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(masterRequest.PrivateKeyPEM)
	firstChain, firstRoot := testCustomerCertificateForIdentity(t, now, identity, masterRequest.CSRPEM)
	secondChain, secondRoot := testCustomerCertificateForIdentity(t, now, identity, masterRequest.CSRPEM)
	store := newTestProtectedStore(t)
	if err := store.StoreMasterKey(masterRequest.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterCertificate(firstChain); err != nil {
		t.Fatal(err)
	}
	request := helperRequest{Identity: identity, CertificateChainPEM: secondChain, TrustBundlePEM: secondRoot}
	if _, err := installMasterCertificate(store, request, now); err == nil {
		t.Fatal("different pre-existing Master certificate was accepted")
	}
	if _, err := store.ReadTrustedRoots(); !isPKIPathMissing(err) {
		t.Fatalf("rejected Master certificate import left trust material behind: %v", err)
	}
	request.CertificateChainPEM = firstChain
	request.TrustBundlePEM = firstRoot
	first, err := installMasterCertificate(store, request, now)
	if err != nil {
		t.Fatalf("import matching existing Master certificate: %v", err)
	}
	second, err := installMasterCertificate(store, request, now)
	if err != nil {
		t.Fatalf("idempotent Master certificate import retry failed: %v", err)
	}
	if first.FingerprintSHA256 != second.FingerprintSHA256 {
		t.Fatal("idempotent Master import changed the certificate fingerprint")
	}
	persisted, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(persisted, firstChain) {
		t.Fatal("Master certificate import changed the pre-existing matching certificate")
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(trust, firstRoot) {
		t.Fatal("Master import stored a trust bundle other than the matching customer root")
	}
}


func TestWriteNATSConfigAtIsAtomicIdempotentAndNoReplace(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0750); err != nil {
		t.Fatal(err)
	}
	dirFD, err := unix.Open(directory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dirFD)
	config := []byte("listen: 127.0.0.1:4222\n")
	validatorCalls := 0
	validate := func(path string) error {
		validatorCalls++
		got, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, config) {
			t.Fatal("validator received different NATS config content")
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Mode().Perm() != 0640 {
			t.Fatalf("temporary NATS config mode = %04o, want 0640", info.Mode().Perm())
		}
		return nil
	}
	uid, gid := uint32(os.Getuid()), uint32(os.Getgid())
	if err := writeNATSConfigAt(dirFD, directory, uid, gid, config, validate); err != nil {
		t.Fatalf("install first NATS config: %v", err)
	}
	path := filepath.Join(directory, "nats.conf")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("installed NATS config mode = %04o, want 0640", info.Mode().Perm())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, config) {
		t.Fatal("installed NATS config differs from validated content")
	}
	if err := writeNATSConfigAt(dirFD, directory, uid, gid, config, validate); err != nil {
		t.Fatalf("identical NATS config was not idempotent: %v", err)
	}
	if validatorCalls != 2 {
		t.Fatalf("NATS config validator called %d times, want 2", validatorCalls)
	}
	changed := []byte("listen: 0.0.0.0:4222\n")
	if err := writeNATSConfigAt(dirFD, directory, uid, gid, changed, func(string) error { return nil }); err == nil {
		t.Fatal("different existing NATS config was silently replaced")
	}
	got, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, config) {
		t.Fatal("failed replacement changed the existing NATS config")
	}
}

func TestWriteNATSConfigAtRejectsSymlinkDestinationAndValidatorFailure(t *testing.T) {
	directory := t.TempDir()
	dirFD, err := unix.Open(directory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(dirFD)
	target := filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(target, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(directory, "nats.conf")); err != nil {
		t.Fatal(err)
	}
	uid, gid := uint32(os.Getuid()), uint32(os.Getgid())
	if err := writeNATSConfigAt(dirFD, directory, uid, gid, []byte("listen: 127.0.0.1:4222\n"), func(string) error { return nil }); err == nil {
		t.Fatal("symlinked NATS config destination was accepted")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "outside" {
		t.Fatal("symlink destination target was modified")
	}

	secondDirectory := t.TempDir()
	secondFD, err := unix.Open(secondDirectory, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(secondFD)
	wantErr := errors.New("NATS config parser rejected config")
	if err := writeNATSConfigAt(secondFD, secondDirectory, uid, gid, []byte("invalid"), func(string) error { return wantErr }); !errors.Is(err, wantErr) {
		t.Fatalf("validator failure was not returned: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(secondDirectory, "nats.conf")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid NATS config was installed: %v", err)
	}
}

func TestDecodeCRLMutationRequestRejectsUnknownAndTrailingData(t *testing.T) {
	var request crlMutationRequest
	if err := decodeCRLMutationRequest(strings.NewReader(`{"serial_numbers":["01"],"reason_code":1}`), &request); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if err := decodeCRLMutationRequest(strings.NewReader(`{"serial_numbers":["01"],"reason_code":1,"path":"/tmp"}`), &request); err == nil {
		t.Fatal("unknown field accepted")
	}
	if err := decodeCRLMutationRequest(strings.NewReader(`{"serial_numbers":["01"],"reason_code":1} {}`), &request); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}

func TestEnsureMasterSelfSignedIsCreateOnceAndIdempotent(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
		IPAddresses: []string{"192.0.2.25"},
	}
	store := newTestProtectedStore(t)

	created, err := ensureMasterSelfSigned(store, identity, now)
	if err != nil {
		t.Fatalf("ensure first-run self-signed Master identity: %v", err)
	}
	if !created {
		t.Fatal("first invocation did not report creating the identity")
	}
	certificate, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatalf("read generated Master certificate: %v", err)
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		t.Fatalf("read generated browser trust root: %v", err)
	}
	leafBlock, remaining := pem.Decode(certificate)
	if leafBlock == nil || leafBlock.Type != "CERTIFICATE" {
		t.Fatal("first-run browser certificate chain has no leaf certificate")
	}
	rootBlock, remaining := pem.Decode(remaining)
	if rootBlock == nil || rootBlock.Type != "CERTIFICATE" || len(remaining) != 0 {
		t.Fatal("first-run browser certificate chain must contain exactly one root after the leaf")
	}
	trustBlock, trustRemaining := pem.Decode(trust)
	if trustBlock == nil || trustBlock.Type != "CERTIFICATE" || len(trustRemaining) != 0 {
		t.Fatal("first-run trust bundle must contain exactly one root certificate")
	}
	if !bytes.Equal(rootBlock.Bytes, trustBlock.Bytes) {
		t.Fatal("the only certificate in the trust bundle does not match the chain root")
	}
	if bytes.Equal(leafBlock.Bytes, trustBlock.Bytes) {
		t.Fatal("the Master HTTPS leaf must not itself be the trust anchor")
	}

	created, err = ensureMasterSelfSigned(store, identity, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("repeat first-run provisioning: %v", err)
	}
	if created {
		t.Fatal("idempotent retry reported creating a second identity")
	}
	persisted, err := store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(certificate, persisted) {
		t.Fatal("idempotent retry replaced the existing Master certificate")
	}
}

func TestEnsureMasterSelfSignedRejectsPartialPKIState(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(request.PrivateKeyPEM)

	store := newTestProtectedStore(t)
	if err := store.StoreMasterKey(request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureMasterSelfSigned(store, identity, now); err == nil {
		t.Fatal("partial Master browser PKI state was silently completed")
	}
	if _, err := store.ReadMasterCertificate(); !isPKIPathMissing(err) {
		t.Fatalf("partial-state rejection unexpectedly created a certificate: %v", err)
	}
	if _, err := store.ReadTrustedRoots(); !isPKIPathMissing(err) {
		t.Fatalf("partial-state rejection unexpectedly created a trust bundle: %v", err)
	}
}
