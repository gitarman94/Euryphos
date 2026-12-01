package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
