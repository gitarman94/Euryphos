package main

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestCreateOfflineRootReturnsOnlyPublicAndEncryptedMaterial(t *testing.T) {
	const passphrase = "test-only-long-offline-root-passphrase"
	body, err := json.Marshal(createOfflineRootRequest{
		Passphrase: passphrase, ConfirmPassphrase: passphrase,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/pki/create-offline-root", bytes.NewReader(body))
	recorder := httptest.NewRecorder()
	(&setupApp{}).createOfflineRoot(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var result offlineRootMaterialOutput
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.RootCertificatePEM == "" || result.EncryptedRootKeyBase64 == "" {
		t.Fatal("offline root result is incomplete")
	}
	encrypted, err := base64.StdEncoding.DecodeString(result.EncryptedRootKeyBase64)
	if err != nil {
		t.Fatalf("offline root export is not valid base64: %v", err)
	}
	if bytes.Contains(encrypted, []byte("PRIVATE KEY")) {
		t.Fatal("offline root export contains an unencrypted private key")
	}
	rootKey, err := pki.DecryptOfflineRootKey(encrypted, passphrase)
	if err != nil {
		t.Fatalf("decrypt exported root key: %v", err)
	}
	defer wipe(rootKey)
	if _, err := pki.DecryptOfflineRootKey(encrypted, "incorrect-passphrase"); err == nil {
		t.Fatal("offline root export decrypted with the wrong passphrase")
	}
}

func TestCreateOfflineRootRejectsWeakAndMismatchedPassphrases(t *testing.T) {
	for _, test := range []struct {
		name string
		body createOfflineRootRequest
	}{
		{name: "short", body: createOfflineRootRequest{Passphrase: "too-short", ConfirmPassphrase: "too-short"}},
		{name: "mismatch", body: createOfflineRootRequest{Passphrase: "test-only-long-passphrase-one", ConfirmPassphrase: "test-only-long-passphrase-two"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(test.body)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/pki/create-offline-root", bytes.NewReader(body))
			recorder := httptest.NewRecorder()
			(&setupApp{}).createOfflineRoot(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
		})
	}
}

func TestSignOfflineIntermediateReturnsOnlyPublicChain(t *testing.T) {
	now := time.Now().UTC()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(root.PrivateKeyPEM)
	const passphrase = "test-only-long-offline-root-passphrase"
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(encrypted)
	intermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(intermediate.PrivateKeyPEM)

	body, err := json.Marshal(signIntermediateRequest{
		RootCertificatePEM: string(root.CertificatePEM),
		EncryptedRootKeyBase64: base64.StdEncoding.EncodeToString(encrypted),
		CSRPEM:             string(intermediate.CSRPEM),
		Passphrase:         passphrase,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/pki/sign-intermediate", bytes.NewReader(body))
	recorder := httptest.NewRecorder()
	(&setupApp{}).signOfflineIntermediate(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var result signIntermediateOutput
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.IntermediateCertificatePEM == "" || result.CAChainPEM == "" {
		t.Fatal("signed intermediate result is incomplete")
	}
	if bytes.Contains([]byte(result.CAChainPEM), []byte("PRIVATE KEY")) {
		t.Fatal("public CA chain contains private-key data")
	}
	rootPEM, intermediatePEM, err := pki.ValidateIntermediateBundle(
		[]byte(result.CAChainPEM), intermediate.PrivateKeyPEM, time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("signed CA chain did not validate against the target-held key: %v", err)
	}
	if !bytes.Equal(bytes.TrimSpace(rootPEM), bytes.TrimSpace(root.CertificatePEM)) {
		t.Fatal("returned CA chain does not contain the generated public root")
	}
	if !bytes.Equal(bytes.TrimSpace(intermediatePEM), bytes.TrimSpace([]byte(result.IntermediateCertificatePEM))) {
		t.Fatal("returned intermediate certificate differs from the CA chain")
	}
}

func TestSignOfflineIntermediateRejectsWrongPassphraseAndWrongCSR(t *testing.T) {
	now := time.Now().UTC()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(root.PrivateKeyPEM)
	const passphrase = "test-only-long-offline-root-passphrase"
	encrypted, err := pki.EncryptOfflineRootKey(root.PrivateKeyPEM, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(encrypted)
	intermediate, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	defer wipe(intermediate.PrivateKeyPEM)
	wrongIdentity, err := pki.GenerateServiceCSR(pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		body signIntermediateRequest
	}{
		{name: "wrong passphrase", body: signIntermediateRequest{
			RootCertificatePEM: string(root.CertificatePEM), EncryptedRootKeyBase64: base64.StdEncoding.EncodeToString(encrypted),
			CSRPEM: string(intermediate.CSRPEM), Passphrase: "incorrect-passphrase",
		}},
		{name: "wrong CSR purpose", body: signIntermediateRequest{
			RootCertificatePEM: string(root.CertificatePEM), EncryptedRootKeyBase64: base64.StdEncoding.EncodeToString(encrypted),
			CSRPEM: string(wrongIdentity.CSRPEM), Passphrase: passphrase,
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(test.body)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/api/pki/sign-intermediate", bytes.NewReader(body))
			recorder := httptest.NewRecorder()
			(&setupApp{}).signOfflineIntermediate(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
			}
		})
	}
}

func TestValidateSetupInitialCRLReceiptBindsCurrentIssuerAndDigest(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	request, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, request.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := x509.ParseCertificate(pemFirstCertificate(t, intermediate))
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), intermediate...), root.CertificatePEM...)
	digest := hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32))
	next := now.Add(7 * 24 * time.Hour)
	metadata := setupPKICRLMetadata{
		Issuer: issuer.Subject.String(),
		Number: "1",
		ThisUpdate: now.Add(-time.Minute),
		NextUpdate: next,
		RevokedCount: 0,
	}
	if err := validateSetupInitialCRLReceipt(chain, metadata, true, digest, now); err != nil {
		t.Fatalf("valid initial CRL receipt rejected: %v", err)
	}
	// An already-current CRL may be retained unchanged during an idempotent
	// intermediate-install retry; it is not rewritten to number one.
	existing := metadata
	existing.Number = "9"
	existing.RevokedCount = 2
	if err := validateSetupInitialCRLReceipt(chain, existing, false, digest, now); err != nil {
		t.Fatalf("valid existing CRL receipt rejected: %v", err)
	}
}

func TestValidateSetupInitialCRLReceiptRejectsInvalidAndUnboundResults(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	request, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, request.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := x509.ParseCertificate(pemFirstCertificate(t, intermediate))
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), intermediate...), root.CertificatePEM...)
	digest := hex.EncodeToString(bytes.Repeat([]byte{0xcd}, 32))
	valid := setupPKICRLMetadata{
		Issuer: issuer.Subject.String(),
		Number: "1",
		ThisUpdate: now.Add(-time.Minute),
		NextUpdate: now.Add(7 * 24 * time.Hour),
		RevokedCount: 0,
	}
	tests := []struct {
		name string
		metadata setupPKICRLMetadata
		created bool
		digest string
	}{
		{name: "wrong issuer", metadata: func() setupPKICRLMetadata { v:=valid; v.Issuer="CN=other"; return v }(), created: true, digest: digest},
		{name: "nonpositive number", metadata: func() setupPKICRLMetadata { v:=valid; v.Number="0"; return v }(), created: true, digest: digest},
		{name: "new CRL has wrong number", metadata: func() setupPKICRLMetadata { v:=valid; v.Number="2"; return v }(), created: true, digest: digest},
		{name: "new CRL contains revoked entries", metadata: func() setupPKICRLMetadata { v:=valid; v.RevokedCount=1; return v }(), created: true, digest: digest},
		{name: "negative revoked count", metadata: func() setupPKICRLMetadata { v:=valid; v.RevokedCount=-1; return v }(), created: false, digest: digest},
		{name: "expired", metadata: func() setupPKICRLMetadata { v:=valid; v.NextUpdate=now; return v }(), created: true, digest: digest},
		{name: "future issue time", metadata: func() setupPKICRLMetadata { v:=valid; v.ThisUpdate=now.Add(6*time.Minute); return v }(), created: true, digest: digest},
		{name: "excessive validity", metadata: func() setupPKICRLMetadata { v:=valid; v.NextUpdate=v.ThisUpdate.Add(pki.MaxCRLValidity+time.Second); return v }(), created: true, digest: digest},
		{name: "malformed digest", metadata: valid, created: true, digest: "not-a-sha256"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateSetupInitialCRLReceipt(chain, test.metadata, test.created, test.digest, now); err == nil {
				t.Fatal("invalid initial CRL receipt was accepted")
			}
		})
	}
}

func pemFirstCertificate(t *testing.T, data []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		t.Fatal("certificate PEM is malformed")
	}
	return block.Bytes
}

func TestValidateSetupInitialCRLInventoryRequiresExactMetadataAndFileDigest(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	metadata := setupPKICRLMetadata{
		Issuer: "CN=Euryphos Online Issuing Intermediate",
		Number: "1",
		ThisUpdate: now.Add(-time.Minute),
		NextUpdate: now.Add(7 * 24 * time.Hour),
		RevokedCount: 0,
	}
	fingerprint := hex.EncodeToString(bytes.Repeat([]byte{0x5a}, 32))
	inventory := setupPKIInventory{
		GeneratedAt: now,
		CRLStatus: "current",
		CRLIssuer: metadata.Issuer,
		CRLNumber: metadata.Number,
		CRLNextUpdate: metadata.NextUpdate,
		CRLRevokedCount: metadata.RevokedCount,
		CRLSHA256: fingerprint,
		PrivateKeysExposed: false,
	}
	if err := validateSetupInitialCRLInventory(metadata, fingerprint, inventory, now); err != nil {
		t.Fatalf("matching protected CRL readback rejected: %v", err)
	}
	tests := []struct {
		name string
		mutate func(*setupPKIInventory)
	}{
		{name: "not current", mutate: func(v *setupPKIInventory) { v.CRLStatus = "stale" }},
		{name: "wrong issuer", mutate: func(v *setupPKIInventory) { v.CRLIssuer = "CN=other" }},
		{name: "wrong number", mutate: func(v *setupPKIInventory) { v.CRLNumber = "2" }},
		{name: "wrong next update", mutate: func(v *setupPKIInventory) { v.CRLNextUpdate = v.CRLNextUpdate.Add(time.Second) }},
		{name: "wrong revoked count", mutate: func(v *setupPKIInventory) { v.CRLRevokedCount = 1 }},
		{name: "wrong file digest", mutate: func(v *setupPKIInventory) { v.CRLSHA256 = strings.Repeat("0", 64) }},
		{name: "malformed file digest", mutate: func(v *setupPKIInventory) { v.CRLSHA256 = "bad" }},
		{name: "missing inventory timestamp", mutate: func(v *setupPKIInventory) { v.GeneratedAt = time.Time{} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := inventory
			test.mutate(&candidate)
			if err := validateSetupInitialCRLInventory(metadata, fingerprint, candidate, now); err == nil {
				t.Fatal("mismatched protected CRL inventory was accepted")
			}
		})
	}
}

func TestMarkInitialCRLBootstrapUncertainUsesRecoverableInspectionState(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	operation := &setupOperation{
		ID: "0123456789abcdef0123456789abcdef",
		Kind: "initial_install",
		Status: setupOperationInstalled,
	}
	const reason = "helper response was lost after remote mutation"
	if err := markInitialCRLBootstrapUncertain(operation, reason, now); err != nil {
		t.Fatalf("mark uncertain initial CRL state: %v", err)
	}
	if operation.Status != setupOperationNeedsInspection || !operation.RequiresInspection || operation.LastError != reason {
		t.Fatalf("uncertain operation does not enter durable inspection state: %#v", operation)
	}
	if !isInitialInstallInspectionPending(*operation) {
		t.Fatal("uncertain CRL operation is not discoverable by the existing initial-install recovery endpoint")
	}
	if len(operation.Events) != 1 || !strings.Contains(operation.Events[0].Message, reason) {
		t.Fatalf("uncertain state did not record its journal event: %#v", operation.Events)
	}
}

func TestMarkInitialCRLBootstrapUncertainRejectsInvalidOperation(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		operation *setupOperation
		reason string
		at time.Time
	}{
		{name: "nil operation", operation: nil, reason: "lost response", at: now},
		{name: "wrong operation kind", operation: &setupOperation{Kind: "maintenance", Status: setupOperationInstalled}, reason: "lost response", at: now},
		{name: "wrong operation status", operation: &setupOperation{Kind: "initial_install", Status: setupOperationPlanned}, reason: "lost response", at: now},
		{name: "empty reason", operation: &setupOperation{Kind: "initial_install", Status: setupOperationInstalled}, reason: " ", at: now},
		{name: "missing timestamp", operation: &setupOperation{Kind: "initial_install", Status: setupOperationInstalled}, reason: "lost response", at: time.Time{}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if err := markInitialCRLBootstrapUncertain(test.operation, test.reason, test.at); err == nil {
				t.Fatal("invalid uncertainty journal transition was accepted")
			}
		})
	}
}
