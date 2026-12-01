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
	store          *pki.ProtectedStore
	rootPath       string
	identity       pki.Identity
	activeKey      []byte
	activeCSR      []byte
	activeCert     []byte
	rootPEM        []byte
	intermediateKey []byte
	intermediateCert []byte
}

func newRenewalFixture(t *testing.T, identity pki.Identity) renewalFixture {
	t.Helper()
	now := testTime()
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(parent, "pki")
	store, err := pki.NewProtectedStore(rootPath, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()))
	if err != nil {
		t.Fatal(err)
	}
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
		store: store, rootPath: rootPath, identity: identity,
		activeKey: append([]byte(nil), active.PrivateKeyPEM...),
		activeCSR: append([]byte(nil), active.CSRPEM...),
		activeCert: append([]byte(nil), activeChain...),
		rootPEM: append([]byte(nil), root.CertificatePEM...),
		intermediateKey: append([]byte(nil), intermediate.PrivateKeyPEM...),
		intermediateCert: append([]byte(nil), intermediateCert...),
	}
}

func TestCreateAndIssueLeafRenewalStagesCandidateWithoutChangingActiveIdentity(t *testing.T) {
	now := testTime()
	fixture := newRenewalFixture(t, pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	defer zero(fixture.activeKey)
	defer zero(fixture.intermediateKey)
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
	defer zero(fixture.intermediateKey)
	operationID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	created, err := createLeafRenewalCSR(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now)
	if err != nil {
		t.Fatal(err)
	}

	untrustedRoot, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer zero(untrustedRoot.PrivateKeyPEM)
	untrustedIntermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer zero(untrustedIntermediate.PrivateKeyPEM)
	untrustedIntermediateCert, err := pki.SignIntermediateCSR(untrustedRoot.CertificatePEM, untrustedRoot.PrivateKeyPEM, untrustedIntermediate.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	untrustedLeaf, err := pki.IssueServiceCertificate(untrustedIntermediateCert, untrustedIntermediate.PrivateKeyPEM, []byte(created.CSRPEM), identity, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	untrustedChain := append(append([]byte(nil), untrustedLeaf...), untrustedIntermediateCert...)
	if _, err := stageRenewalCertificate(fixture.store, helperRequest{
		OperationID: operationID, Identity: identity, CertificateChainPEM: untrustedChain,
	}, now.Add(2*time.Minute)); err == nil {
		t.Fatal("candidate signed by an untrusted root was accepted")
	}

	leaf, err := pki.IssueServiceCertificate(fixture.intermediateCert, fixture.intermediateKey, []byte(created.CSRPEM), identity, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), fixture.intermediateCert...)
	metadata, err := stageRenewalCertificate(fixture.store, helperRequest{
		OperationID: operationID, Identity: identity, CertificateChainPEM: chain,
	}, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("valid customer-signed chain under existing trust rejected: %v", err)
	}
	if metadata.FingerprintSHA256 == "" || !metadata.NotAfter.After(created.PreviousCertificate.NotAfter) {
		t.Fatal("customer-signed renewal metadata is incomplete or not later-expiring")
	}
	staged, err := fixture.store.ReadPendingLeafCertificate(operationID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(staged, chain) {
		t.Fatal("customer-signed chain was not staged exactly")
	}
}

func TestRenewalRejectsIdentitySubstitutionAndStaleActiveCertificate(t *testing.T) {
	now := testTime()
	identity := pki.Identity{Purpose: pki.PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	fixture := newRenewalFixture(t, identity)
	defer zero(fixture.intermediateKey)
	operationID := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := createLeafRenewalCSR(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now); err != nil {
		t.Fatal(err)
	}
	wrong := identity
	wrong.DNSNames = []string{"other.example.test"}
	if _, err := issueRenewalCertificate(fixture.store, helperRequest{OperationID: operationID, Identity: wrong}, now.Add(time.Minute)); err == nil {
		t.Fatal("renewal candidate was issued for a substituted identity")
	}
	replacementLeaf, err := pki.IssueServiceCertificate(fixture.intermediateCert, fixture.intermediateKey, fixture.activeCSR, identity, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	replacementChain := append(append([]byte(nil), replacementLeaf...), fixture.intermediateCert...)
	activePath := filepath.Join(fixture.rootPath, "services", "master", "tls.crt")
	if err := os.WriteFile(activePath, replacementChain, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := issueRenewalCertificate(fixture.store, helperRequest{OperationID: operationID, Identity: identity}, now.Add(3*time.Minute)); err == nil {
		t.Fatal("staging proceeded after the active certificate fingerprint changed")
	}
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


func TestInspectAndApproveRenewalBindsExactCandidateAndIsIdempotent(t *testing.T) {
	now := testTime()
	fixture := newRenewalFixture(t, pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	defer zero(fixture.intermediateKey)
	operationID := "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	request := helperRequest{OperationID: operationID, Identity: fixture.identity}
	if _, err := createLeafRenewalCSR(fixture.store, request, now); err != nil {
		t.Fatal(err)
	}
	if _, err := issueRenewalCertificate(fixture.store, request, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectLeafRenewal(fixture.store, operationID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.State != "staged" || !inspection.ActiveMatches ||
		inspection.CandidateCertificate == nil || !inspection.CandidatePresent ||
		inspection.CSRPEM == "" {
		t.Fatalf("unexpected staged renewal inspection: %#v", inspection)
	}
	approvalRequest := helperRequest{
		OperationID: operationID,
		ExpectedPreviousFingerprint: inspection.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: inspection.CandidateCertificate.FingerprintSHA256,
	}
	approval, err := approveLeafRenewal(fixture.store, approvalRequest, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("approve exact candidate: %v", err)
	}
	if approval.OperationID != operationID ||
		approval.PreviousFingerprintSHA256 != inspection.PreviousFingerprintSHA256 ||
		approval.CandidateFingerprintSHA256 != inspection.CandidateCertificate.FingerprintSHA256 ||
		approval.ApprovalDigestSHA256 == "" || approval.ApprovedAt.IsZero() {
		t.Fatalf("approval receipt is incomplete: %#v", approval)
	}
	retry, err := approveLeafRenewal(fixture.store, approvalRequest, now.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("identical approval retry failed: %v", err)
	}
	if retry.ApprovalDigestSHA256 != approval.ApprovalDigestSHA256 ||
		!retry.ApprovedAt.Equal(approval.ApprovedAt) {
		t.Fatal("idempotent retry changed the durable approval receipt")
	}
	approved, err := inspectLeafRenewal(fixture.store, operationID, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if approved.State != "approved" || approved.Approval == nil {
		t.Fatalf("target receipt not reconciled as approved: %#v", approved)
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
		t.Fatal("approval changed the active certificate or key")
	}
}

func TestApproveRenewalRejectsFingerprintMismatchAndStaleActiveIdentity(t *testing.T) {
	now := testTime()
	fixture := newRenewalFixture(t, pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	defer zero(fixture.intermediateKey)
	operationID := "ffffffffffffffffffffffffffffffff"
	request := helperRequest{OperationID: operationID, Identity: fixture.identity}
	if _, err := createLeafRenewalCSR(fixture.store, request, now); err != nil {
		t.Fatal(err)
	}
	if _, err := issueRenewalCertificate(fixture.store, request, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectLeafRenewal(fixture.store, operationID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := approveLeafRenewal(fixture.store, helperRequest{
		OperationID: operationID,
		ExpectedPreviousFingerprint: inspection.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, now.Add(3*time.Minute)); err == nil {
		t.Fatal("approval accepted a candidate fingerprint different from the staged certificate")
	}
	replacementLeaf, err := pki.IssueServiceCertificate(fixture.intermediateCert, fixture.intermediateKey, fixture.activeCSR, fixture.identity, now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	replacementChain := append(append([]byte(nil), replacementLeaf...), fixture.intermediateCert...)
	if err := os.WriteFile(filepath.Join(fixture.rootPath, "services", "master", "tls.crt"), replacementChain, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := approveLeafRenewal(fixture.store, helperRequest{
		OperationID: operationID,
		ExpectedPreviousFingerprint: inspection.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: inspection.CandidateCertificate.FingerprintSHA256,
	}, now.Add(5*time.Minute)); err == nil {
		t.Fatal("approval proceeded after active certificate fingerprint changed")
	}
}

