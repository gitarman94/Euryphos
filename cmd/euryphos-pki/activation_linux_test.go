//go:build linux

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type fakeMasterLeafActivationRuntime struct {
	store             *pki.ProtectedStore
	now               time.Time
	serverName        string
	failFingerprint   string
	restartCalls      int
	healthFingerprints []string
}

func (r *fakeMasterLeafActivationRuntime) Settings(identity pki.Identity) (masterHTTPSSettings, error) {
	if r == nil || r.serverName == "" || !identityContainsServerName(identity, r.serverName) {
		return masterHTTPSSettings{}, errors.New("fake HTTPS server name does not match the identity")
	}
	return masterHTTPSSettings{
		ServerName: r.serverName,
		Listen: ":443",
		ProbeAddress: "https://127.0.0.1:443/api/health",
	}, nil
}

func (r *fakeMasterLeafActivationRuntime) RestartService(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.restartCalls++
	return recoverMasterLeafActivation(r.store, r.now.Add(time.Duration(r.restartCalls)*time.Minute))
}

func (r *fakeMasterLeafActivationRuntime) HealthCheck(_ context.Context, _ masterHTTPSSettings, _ []byte, expectedFingerprint string) error {
	r.healthFingerprints = append(r.healthFingerprints, expectedFingerprint)
	if expectedFingerprint == r.failFingerprint {
		return errors.New("simulated HTTPS certificate fingerprint mismatch")
	}
	return nil
}

func prepareApprovedMasterRenewal(t *testing.T, fixture renewalFixture, operationID string, now time.Time) (helperRequest, pki.CertificateMetadata, pki.PendingLeafApproval) {
	t.Helper()
	request := helperRequest{OperationID: operationID, Identity: fixture.identity}
	if _, err := createLeafRenewalCSR(fixture.store, request, now); err != nil {
		t.Fatalf("create renewal CSR: %v", err)
	}
	if _, err := issueRenewalCertificate(fixture.store, request, now.Add(time.Minute)); err != nil {
		t.Fatalf("issue renewal candidate: %v", err)
	}
	inspection, err := inspectLeafRenewal(fixture.store, operationID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("inspect staged renewal: %v", err)
	}
	if inspection.State != "staged" || inspection.CandidateCertificate == nil {
		t.Fatalf("candidate was not staged: %#v", inspection)
	}
	approval, err := approveLeafRenewal(fixture.store, helperRequest{
		OperationID: operationID,
		ExpectedPreviousFingerprint: inspection.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: inspection.CandidateCertificate.FingerprintSHA256,
	}, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("approve candidate: %v", err)
	}
	return helperRequest{
		OperationID: operationID,
		Identity: fixture.identity,
		ExpectedPreviousFingerprint: approval.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: approval.CandidateFingerprintSHA256,
		ExpectedApprovalDigestSHA256: approval.ApprovalDigestSHA256,
	}, *inspection.CandidateCertificate, approval
}

func TestApprovedMasterLeafActivationAtomicallySwitchesAndRetainsPreviousIdentity(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS,
		Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	fixture := newRenewalFixture(t, identity)
	defer zero(fixture.activeKey)
	defer zero(fixture.intermediateKey)

	request, candidate, approval := prepareApprovedMasterRenewal(
		t, fixture, "10101010101010101010101010101010", now,
	)
	runtime := &fakeMasterLeafActivationRuntime{
		store: fixture.store,
		now: now.Add(4*time.Minute),
		serverName: "console.example.test",
	}
	result, err := activateLeafRenewal(fixture.store, request, now.Add(5*time.Minute), runtime)
	if err != nil {
		t.Fatalf("activate approved Master certificate: %v", err)
	}
	if result.State != "active" || result.ApprovalDigestSHA256 != approval.ApprovalDigestSHA256 {
		t.Fatalf("unexpected activation receipt: %#v", result)
	}
	if runtime.restartCalls != 1 {
		t.Fatalf("service restarts=%d, want exactly 1", runtime.restartCalls)
	}
	if len(runtime.healthFingerprints) != 1 || runtime.healthFingerprints[0] != candidate.FingerprintSHA256 {
		t.Fatalf("candidate fingerprint was not health-checked exactly: %#v", runtime.healthFingerprints)
	}

	active, err := fixture.store.MasterLeafFingerprint(identity, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if active.FingerprintSHA256 != candidate.FingerprintSHA256 {
		t.Fatalf("active fingerprint=%s, want candidate %s", active.FingerprintSHA256, candidate.FingerprintSHA256)
	}
	retained, err := fixture.store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retained.FingerprintSHA256 != request.ExpectedPreviousFingerprint {
		t.Fatalf("retained fingerprint=%s, want previous %s", retained.FingerprintSHA256, request.ExpectedPreviousFingerprint)
	}

	inspection, err := inspectLeafRenewal(fixture.store, request.OperationID, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.State != "activated" || inspection.Activation == nil ||
		inspection.ActiveCertificate == nil || inspection.PreviousCertificate == nil {
		t.Fatalf("activated target state did not reconcile: %#v", inspection)
	}
}

func TestApprovedMasterLeafActivationRollsBackWhenCandidateHealthFails(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS,
		Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	fixture := newRenewalFixture(t, identity)
	defer zero(fixture.activeKey)
	defer zero(fixture.intermediateKey)

	request, candidate, _ := prepareApprovedMasterRenewal(
		t, fixture, "20202020202020202020202020202020", now,
	)
	runtime := &fakeMasterLeafActivationRuntime{
		store: fixture.store,
		now: now.Add(4*time.Minute),
		serverName: "console.example.test",
		failFingerprint: candidate.FingerprintSHA256,
	}
	result, err := activateLeafRenewal(fixture.store, request, now.Add(5*time.Minute), runtime)
	if err != nil {
		t.Fatalf("activation should return a durable rollback receipt: %v", err)
	}
	if result.State != "rolled_back" {
		t.Fatalf("activation state=%q, want rolled_back: %#v", result.State, result)
	}
	if runtime.restartCalls != 2 {
		t.Fatalf("service restarts=%d, want candidate start and previous-identity restart", runtime.restartCalls)
	}
	if len(runtime.healthFingerprints) != 2 ||
		runtime.healthFingerprints[0] != candidate.FingerprintSHA256 ||
		runtime.healthFingerprints[1] != request.ExpectedPreviousFingerprint {
		t.Fatalf("candidate and previous identities were not probed in order: %#v", runtime.healthFingerprints)
	}
	active, err := fixture.store.MasterLeafFingerprint(identity, now.Add(7*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if active.FingerprintSHA256 != request.ExpectedPreviousFingerprint {
		t.Fatalf("active fingerprint=%s, want restored previous %s", active.FingerprintSHA256, request.ExpectedPreviousFingerprint)
	}
	retained, err := fixture.store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now.Add(7*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retained.FingerprintSHA256 != candidate.FingerprintSHA256 {
		t.Fatalf("candidate fingerprint=%s, want retained candidate %s", retained.FingerprintSHA256, candidate.FingerprintSHA256)
	}
	inspection, err := inspectLeafRenewal(fixture.store, request.OperationID, now.Add(7*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.State != "activation_rolled_back" {
		t.Fatalf("rollback was not reflected in inspection: %#v", inspection)
	}
}

func TestMasterActivationRecoveryRollsBackInterruptedDirectoryExchange(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS,
		Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	fixture := newRenewalFixture(t, identity)
	defer zero(fixture.activeKey)
	defer zero(fixture.intermediateKey)
	request, candidate, approval := prepareApprovedMasterRenewal(
		t, fixture, "30303030303030303030303030303030", now,
	)

	previous, preparedCandidate, err := fixture.store.PrepareMasterLeafActivation(request.OperationID, now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if previous.FingerprintSHA256 != request.ExpectedPreviousFingerprint ||
		preparedCandidate.FingerprintSHA256 != candidate.FingerprintSHA256 {
		t.Fatal("prepared identities did not match the approved fingerprints")
	}
	activation := pki.PendingLeafActivation{
		Version: 1,
		OperationID: request.OperationID,
		Identity: identity,
		PreviousFingerprintSHA256: previous.FingerprintSHA256,
		CandidateFingerprintSHA256: preparedCandidate.FingerprintSHA256,
		ApprovalDigestSHA256: approval.ApprovalDigestSHA256,
		State: "prepared",
		CreatedAt: now.Add(4*time.Minute),
		UpdatedAt: now.Add(4*time.Minute),
		Detail: "Test interrupted after directory exchange.",
	}
	if err := fixture.store.StorePendingLeafActivation(request.OperationID, activation); err != nil {
		t.Fatal(err)
	}
	if err := fixture.store.ExchangeMasterLeafActivationDirectories(request.OperationID); err != nil {
		t.Fatal(err)
	}
	if err := recoverMasterLeafActivation(fixture.store, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("recover interrupted activation: %v", err)
	}
	recovered, err := fixture.store.ReadPendingLeafActivation(request.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.State != "rolled_back" {
		t.Fatalf("recovery state=%q, want rolled_back", recovered.State)
	}
	active, err := fixture.store.MasterLeafFingerprint(identity, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if active.FingerprintSHA256 != request.ExpectedPreviousFingerprint {
		t.Fatalf("recovered active fingerprint=%s, want previous %s", active.FingerprintSHA256, request.ExpectedPreviousFingerprint)
	}
	retained, err := fixture.store.PendingMasterActivationDirectoryFingerprint(request.OperationID, identity, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retained.FingerprintSHA256 != candidate.FingerprintSHA256 {
		t.Fatalf("recovered retained fingerprint=%s, want candidate %s", retained.FingerprintSHA256, candidate.FingerprintSHA256)
	}
}

func TestLeafActivationRejectsInternalServiceIdentity(t *testing.T) {
	now := testTime()
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: "deployment-01",
		NodeID: "nats-01",
		DNSNames: []string{"nats.example.test"},
	}
	fixture := newRenewalFixture(t, identity)
	defer zero(fixture.activeKey)
	defer zero(fixture.intermediateKey)
	request := helperRequest{OperationID: "40404040404040404040404040404040", Identity: identity}
	if _, err := createLeafRenewalCSR(fixture.store, request, now); err != nil {
		t.Fatal(err)
	}
	if _, err := issueRenewalCertificate(fixture.store, request, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	inspection, err := inspectLeafRenewal(fixture.store, request.OperationID, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	approval, err := approveLeafRenewal(fixture.store, helperRequest{
		OperationID: request.OperationID,
		ExpectedPreviousFingerprint: inspection.PreviousFingerprintSHA256,
		ExpectedCandidateFingerprint: inspection.CandidateCertificate.FingerprintSHA256,
	}, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	request.ExpectedPreviousFingerprint = approval.PreviousFingerprintSHA256
	request.ExpectedCandidateFingerprint = approval.CandidateFingerprintSHA256
	request.ExpectedApprovalDigestSHA256 = approval.ApprovalDigestSHA256
	runtime := &fakeMasterLeafActivationRuntime{
		store: fixture.store,
		now: now.Add(4*time.Minute),
		serverName: "nats.example.test",
	}
	if _, err := activateLeafRenewal(fixture.store, request, now.Add(5*time.Minute), runtime); err == nil ||
		!strings.Contains(err.Error(), "activation is disabled for internal service identities") {
		t.Fatalf("internal NATS activation was not explicitly blocked: %v", err)
	}
	if runtime.restartCalls != 0 {
		t.Fatalf("internal service identity unexpectedly restarted %d times", runtime.restartCalls)
	}
	active, err := pki.ValidateIdentityCertificate(fixture.activeCert, fixture.activeKey, fixture.rootPEM, identity, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if active.FingerprintSHA256 != request.ExpectedPreviousFingerprint {
		t.Fatal("rejecting internal activation changed its active identity")
	}
}

func TestMasterActivationEnvironmentAndProbeAddressAreStrict(t *testing.T) {
	values, err := parseMasterEnvironment([]byte(
		"EURYPHOS_HTTPS_ENABLED=true\n" +
			"EURYPHOS_HTTPS_SERVER_NAME=console.example.test\n" +
			"EURYPHOS_HTTPS_LISTEN=:443\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	if values["EURYPHOS_HTTPS_ENABLED"] != "true" ||
		values["EURYPHOS_HTTPS_SERVER_NAME"] != "console.example.test" {
		t.Fatalf("unexpected parsed environment: %#v", values)
	}
	if _, err := parseMasterEnvironment([]byte(
		"EURYPHOS_HTTPS_ENABLED=true\nEURYPHOS_HTTPS_ENABLED=false\n",
	)); err == nil {
		t.Fatal("duplicate HTTPS enable setting accepted")
	}
	if _, err := parseMasterEnvironment([]byte("EURYPHOS_HTTPS_SERVER_NAME='broken\n")); err == nil {
		t.Fatal("unterminated quoted server name accepted")
	}
	probe, err := localHTTPSProbeAddress(":443")
	if err != nil {
		t.Fatal(err)
	}
	if probe != "https://127.0.0.1:443/api/health" {
		t.Fatalf("wildcard probe=%q", probe)
	}
	if _, err := localHTTPSProbeAddress("192.0.2.10:443"); err == nil {
		t.Fatal("non-loopback activation health probe accepted")
	}
	if _, err := localHTTPSProbeAddress("127.0.0.1:not-a-port"); err == nil {
		t.Fatal("invalid activation probe port accepted")
	}
}
