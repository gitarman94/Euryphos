package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEndpointRetirementEvidence(t *testing.T, now time.Time) setupEndpointCertificateRetirementEvidence {
	t.Helper()
	deviceID := "11111111-1111-4111-8111-111111111111"
	rotationID := "22222222-2222-4222-8222-222222222222"
	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuerTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(101),
		Subject: pkix.Name{CommonName: "Euryphos Test Issuing CA"},
		NotBefore: now.Add(-96 * time.Hour),
		NotAfter: now.Add(96 * time.Hour),
		IsCA: true,
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId: []byte{1, 2, 3, 4},
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuerTemplate, issuerTemplate, &issuerKey.PublicKey, issuerKey)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := x509.ParseCertificate(issuerDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	deviceURI, err := url.Parse("urn:euryphos:device:" + deviceID)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(0x1234),
		Subject: pkix.Name{CommonName: "Euryphos endpoint device"},
		NotBefore: now.Add(-72 * time.Hour),
		NotAfter: now.Add(-time.Hour), // A retired certificate may already be expired.
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs: []*url.URL{deviceURI},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, issuer, &leafKey.PublicKey, issuerKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuerDER})...,
	)
	fingerprint := sha256.Sum256(leaf.Raw)
	return setupEndpointCertificateRetirementEvidence{
		Status: "eligible",
		DeviceID: deviceID,
		RotationID: rotationID,
		PreviousCertificatePEM: string(chain),
		PreviousSerialNumber: strings.ToUpper(leaf.SerialNumber.Text(16)),
		PreviousFingerprint: strings.ToUpper(hex.EncodeToString(fingerprint[:])),
		ReplacementFingerprint: strings.Repeat("b", 64),
		FinalizedAt: now.Add(-2 * time.Hour).Format(time.RFC3339Nano),
		RollbackDeadline: now.Add(24 * time.Hour).Format(time.RFC3339Nano),
	}
}

func TestValidateEndpointCertificateRetirementEvidenceAllowsExpiredPreviousLeaf(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	evidence := testEndpointRetirementEvidence(t, now)
	if err := validateEndpointCertificateRetirementEvidence(evidence, evidence.DeviceID, evidence.RotationID, now); err != nil {
		t.Fatalf("valid finalized endpoint evidence with an expired previous leaf was rejected: %v", err)
	}

	changed := evidence
	changed.DeviceID = "33333333-3333-4333-8333-333333333333"
	if err := validateEndpointCertificateRetirementEvidence(changed, evidence.DeviceID, evidence.RotationID, now); err == nil {
		t.Fatal("evidence for another device was accepted")
	}
	changed = evidence
	changed.PreviousFingerprint = strings.Repeat("0", 64)
	if err := validateEndpointCertificateRetirementEvidence(changed, evidence.DeviceID, evidence.RotationID, now); err == nil {
		t.Fatal("mismatched certificate fingerprint was accepted")
	}
	changed = evidence
	changed.ReplacementFingerprint = evidence.PreviousFingerprint
	if err := validateEndpointCertificateRetirementEvidence(changed, evidence.DeviceID, evidence.RotationID, now); err == nil {
		t.Fatal("replacement fingerprint identical to the previous certificate was accepted")
	}
	changed = evidence
	changed.FinalizedAt = now.Add(3 * time.Hour).Format(time.RFC3339Nano)
	if err := validateEndpointCertificateRetirementEvidence(changed, evidence.DeviceID, evidence.RotationID, now); err == nil {
		t.Fatal("future rotation finalization evidence was accepted")
	}
}

func TestEndpointCertificateRetirementApprovalBindsAllRotationAndCRLFields(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	evidence := testEndpointRetirementEvidence(t, now)
	record := setupPKIRevocationRecord{
		OperationID: "0123456789abcdef0123456789abcdef",
		Target: setupOperationTarget{Host: "master.example.test", Port: 22, Username: "admin", Fingerprint: "SHA256:verified-host-key"},
		Slot: "endpoint-device",
		DeviceID: evidence.DeviceID,
		RotationID: evidence.RotationID,
		CertificateChainPEM: evidence.PreviousCertificatePEM,
		ReplacementFingerprint: evidence.ReplacementFingerprint,
		FinalizedAt: evidence.FinalizedAt,
		RollbackDeadline: evidence.RollbackDeadline,
		SerialNumber: evidence.PreviousSerialNumber,
		FingerprintSHA256: evidence.PreviousFingerprint,
		ExpectedCRLNumber: "9",
		ExpectedRevokedCount: 4,
		ReasonCode: 4,
		ExpiresAt: now.Add(15 * time.Minute),
	}
	digest, phrase, phraseHash, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
	if err != nil {
		t.Fatal(err)
	}
	if len(digest) != 64 || len(phraseHash) != 64 ||
		!strings.Contains(phrase, record.DeviceID) || !strings.Contains(phrase, record.RotationID) ||
		!strings.Contains(phrase, record.SerialNumber) || !strings.Contains(phrase, record.Target.Host) {
		t.Fatalf("unexpected approval material: digest=%q phrase=%q", digest, phrase)
	}
	mutations := []func(*setupPKIRevocationRecord){
		func(r *setupPKIRevocationRecord) { r.ExpectedCRLNumber = "10" },
		func(r *setupPKIRevocationRecord) { r.ExpectedRevokedCount++ },
		func(r *setupPKIRevocationRecord) { r.ReplacementFingerprint = strings.Repeat("c", 64) },
		func(r *setupPKIRevocationRecord) { r.RollbackDeadline = now.Add(48 * time.Hour).Format(time.RFC3339Nano) },
		func(r *setupPKIRevocationRecord) { r.Target.Fingerprint = "SHA256:different-host-key" },
	}
	for i, mutate := range mutations {
		changed := record
		mutate(&changed)
		changedDigest, _, _, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(changed))
		if err != nil {
			t.Fatalf("mutation %d made an invalid test payload: %v", i, err)
		}
		if changedDigest == digest {
			t.Errorf("approval digest did not bind mutation %d", i)
		}
	}
}

func TestEndpointCertificateRetirementJournalPersistsExactPublicEvidence(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	evidence := testEndpointRetirementEvidence(t, now)
	record := validTestPKIRevocationRecord(now)
	record.Slot = "endpoint-device"
	record.DeviceID = evidence.DeviceID
	record.RotationID = evidence.RotationID
	record.CertificateChainPEM = evidence.PreviousCertificatePEM
	record.ReplacementFingerprint = evidence.ReplacementFingerprint
	record.FinalizedAt = evidence.FinalizedAt
	record.RollbackDeadline = evidence.RollbackDeadline
	record.SerialNumber = evidence.PreviousSerialNumber
	record.FingerprintSHA256 = evidence.PreviousFingerprint
	record.ExpectedRevokedCount = 0
	digest, _, phraseHash, err := endpointCertificateRetirementApprovalMaterial(endpointCertificateRetirementDigestPayload(record))
	if err != nil {
		t.Fatal(err)
	}
	record.ReviewDigestSHA256 = digest
	record.ApprovalPhraseSHA256 = phraseHash

	root := t.TempDir()
	store, err := openSetupPKIRevocationJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.upsert(record); err != nil {
		t.Fatalf("persist endpoint retirement evidence: %v", err)
	}
	path := filepath.Join(root, "Euryphos", "Setup", "pki-revocations.json")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("journal mode=%04o, want 0600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "PRIVATE KEY") || !strings.Contains(string(raw), evidence.DeviceID) {
		t.Fatal("journal did not preserve public rotation evidence safely")
	}
	reloaded, err := openSetupPKIRevocationJournalStoreAt(root)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reloaded.get(record.OperationID)
	if !ok || got.Slot != "endpoint-device" || got.DeviceID != evidence.DeviceID ||
		got.RotationID != evidence.RotationID || got.ExpectedCRLNumber != record.ExpectedCRLNumber ||
		got.CertificateChainPEM != record.CertificateChainPEM {
		t.Fatalf("endpoint retirement journal record did not survive reload: found=%t record=%+v", ok, got)
	}
}

func TestSetupPKIHelperAllowsEndpointRetirementCommands(t *testing.T) {
	for _, operation := range []string{"inspect-endpoint-device-revocation", "revoke-endpoint-device"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("endpoint retirement command %q rejected: %v", operation, err)
		}
		if !strings.HasPrefix(command, "sudo -n /opt/euryphos/current/euryphos-pki ") {
			t.Fatalf("unexpected privileged helper command: %q", command)
		}
	}
}
