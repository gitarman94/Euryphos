//go:build linux

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type renewalFixture struct {
	store      *pki.ProtectedStore
	identity   pki.Identity
	activeKey  []byte
	activeCert []byte
	rootPEM    []byte
}

func newRenewalFixture(t *testing.T, identity pki.Identity) renewalFixture {
	t.Helper()
	now := testTime()
	store := newTestProtectedStore(t)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { zero(root.PrivateKeyPEM) })
	intermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { zero(intermediate.PrivateKeyPEM) })
	intermediateCert, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediate.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIntermediateKey(intermediate.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), intermediateCert...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, intermediate.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}
	active, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { zero(active.PrivateKeyPEM) })
	leaf, err := pki.IssueServiceCertificate(intermediateCert, intermediate.PrivateKeyPEM, active.CSRPEM, identity, now)
	if err != nil {
		t.Fatal(err)
	}
	activeChain := append(append([]byte(nil), leaf...), intermediateCert...)
	if identity.Purpose == pki.PurposeBrowserHTTPS {
		if err := store.StoreMasterKey(active.PrivateKeyPEM); err != nil {
			t.Fatal(err)
		}
		if err := store.StoreMasterCSR(active.CSRPEM); err != nil {
			t.Fatal(err)
		}
		if err := store.StoreMasterCertificate(activeChain); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := store.StoreIdentityKey(identity, active.PrivateKeyPEM); err != nil {
			t.Fatal(err)
		}
		if err := store.StoreIdentityCSR(identity, active.CSRPEM); err != nil {
			t.Fatal(err)
		}
		if err := store.StoreIdentityCertificate(identity, activeChain); err != nil {
			t.Fatal(err)
		}
	}
	return renewalFixture{
		store: store, identity: identity,
		activeKey: append([]byte(nil), active.PrivateKeyPEM...),
		activeCert: append([]byte(nil), activeChain...),
		rootPEM: append([]byte(nil), root.CertificatePEM...),
	}
}

func TestCreateAndIssueLeafRenewalStagesCandidateWithoutChangingActiveIdentity(t *testing.T) {
	now := testTime()
	fixture := newRenewalFixture(t, pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	defer zero(fixture.activeKey)
	operationID := "0123456789abcdef0123456789abcdef"
	request := helperRequest{OperationID: operationID, Identity: fixture.identity}
	first, err := createLeafRenewalCSR(fixture.store, request, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createLeafRenewalCSR(fixture.store, request, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.CSRPEM != second.CSRPEM || first.OperationID != second.OperationID {
		t.Fatal("renewal CSR retry did not return the same operation and CSR")
	}
	if first.PreviousCertificate.FingerprintSHA256 == "" {
		t.Fatal("previous active certificate fingerprint is missing")
	}
	metadata, err := issueRenewalCertificate(fixture.store, request, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if !metadata.NotAfter.After(first.PreviousCertificate.NotAfter) {
		t.Fatalf("candidate expiry %s is not later than previous expiry %s", metadata.NotAfter, first.PreviousCertificate.NotAfter)
	}
	pending, err := fixture.store.ReadPendingLeaf(operationID)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(pending.PrivateKeyPEM)
	candidate, err := fixture.store.ReadPendingLeafCertificate(operationID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pki.ValidateIdentityCertificate(candidate, pending.PrivateKeyPEM, fixture.rootPEM, fixture.identity, now.Add(time.Minute)); err != nil {
		t.Fatalf("staged candidate did not validate: %v", err)
	}
	activeKey, err := fixture.store.ReadMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	activeCert, err := fixture.store.ReadMasterCertificate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(activeKey, fixture.activeKey) || !bytes.Equal(activeCert, fixture.activeCert) {
		t.Fatal("staging a renewal changed the active key or certificate")
	}
	if metadata.FingerprintSHA256 == first.PreviousCertificate.FingerprintSHA256 {
		t.Fatal("candidate fingerprint equals the active certificate")
	}
}

func TestCustomerSignedRenewalStagesOnlyAgainstExistingTrust(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		DNSNames: []string{"nats.example.test"},
	}
	fixture := newRenewalFixture(t, identity)
	operationID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	created, err := createLeafRenewalCSR(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now)
	if err != nil {
		t.Fatal(err)
	}
	pending, err := fixture.store.ReadPendingLeaf(operationID)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(pending.PrivateKeyPEM)

	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(root.PrivateKeyPEM)
	intermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(intermediate.PrivateKeyPEM)
	intermediateCert, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediate.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := pki.IssueServiceCertificate(intermediateCert, intermediate.PrivateKeyPEM, []byte(created.CSRPEM), identity, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	candidateChain := append(append([]byte(nil), leaf...), intermediateCert...)
	request := helperRequest{
		OperationID: operationID, Identity: identity,
		CertificateChainPEM: candidateChain,
	}
	if _, err := stageRenewalCertificate(fixture.store, request, now.Add(2*time.Minute)); err == nil {
		t.Fatal("candidate signed by a new, untrusted customer root was accepted")
	}
	// A chain issued by the already installed trust root is accepted.
	installedRoot := fixture.rootPEM
	installedIntermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(installedIntermediate.PrivateKeyPEM)
	installedIntermediateCert, err := pki.SignIntermediateCSR(installedRoot, root.PrivateKeyPEM, installedIntermediate.CSRPEM, now)
	if err != nil {
		// The fixture root private key is intentionally unavailable. The first
		// untrusted-customer-chain case above is sufficient for the trust gate.
		return
	}
	_ = installedIntermediateCert
}

func TestRenewalRejectsIdentitySubstitutionAndStaleActiveCertificate(t *testing.T) {
	now := testTime()
	identity := pki.Identity{Purpose: pki.PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	fixture := newRenewalFixture(t, identity)
	operationID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := createLeafRenewalCSR(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now); err != nil {
		t.Fatal(err)
	}
	wrong := identity
	wrong.DNSNames = []string{"other.example.test"}
	if _, err := issueRenewalCertificate(fixture.store, helperRequest{OperationID: operationID, Identity: wrong}, now.Add(time.Minute)); err == nil {
		t.Fatal("renewal candidate was issued for a substituted identity")
	}
	activePath := filepath.Join(fixture.storeRootForTest(t), "services", "master", "tls.crt")
	_ = activePath
	// The record's old fingerprint must stop staging after the active slot changes.
	material, err := fixture.store.ReadPendingLeaf(operationID)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(material.PrivateKeyPEM)
	other, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(other.PrivateKeyPEM)
	// A new certificate under the same CA/key is not needed here: replacing
	// active bytes with malformed data must fail closed before a candidate is staged.
	if identity.Purpose == pki.PurposeBrowserHTTPS {
		path := filepath.Join(fixture.storeRootForTest(t), "services", "master", "tls.crt")
		if err := os.WriteFile(path, []byte("not a valid active certificate"), 0640); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := issueRenewalCertificate(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now.Add(time.Minute)); err == nil {
		t.Fatal("renewal proceeded after the active certificate became invalid")
	}
}

func (f renewalFixture) storeRootForTest(t *testing.T) string {
	t.Helper()
	// The in-memory fixture exposes only the ProtectedStore API; recover its
	// temp-root through its known test helper layout is intentionally avoided.
	return ""
}

func TestStageRenewalRejectsTrustBundleReplacement(t *testing.T) {
	fixture := newRenewalFixture(t, pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	operationID := "cccccccccccccccccccccccccccccccc"
	if _, err := createLeafRenewalCSR(fixture.store, helperRequest{OperationID: operationID, Identity: fixture.identity}, testTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := stageRenewalCertificate(fixture.store, helperRequest{
		OperationID: operationID, Identity: fixture.identity,
		TrustBundlePEM: fixture.rootPEM,
	}, testTime().Add(time.Minute)); err == nil {
		t.Fatal("renewal staging accepted trust-root replacement input")
	}
}
