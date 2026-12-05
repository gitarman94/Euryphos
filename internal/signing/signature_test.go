package signing

import (
	"crypto/mldsa"
	"strings"
	"testing"
)

func TestMLDSA87ManifestSignatureRoundTrip(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"schema":1,"policy_id":"baseline-1","revision":7}`)
	detached, err := Sign(privateKey, "release-key-2026", PurposePolicy, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if detached.Algorithm != Algorithm || detached.Version != SignatureVersion {
		t.Fatalf("unexpected signature metadata: %+v", detached)
	}
	if err := Verify(privateKey.PublicKey(), "release-key-2026", PurposePolicy, manifest, detached); err != nil {
		t.Fatalf("verify valid signature: %v", err)
	}
}

func TestVerifyRejectsModifiedManifest(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("signed manifest")
	detached, err := Sign(privateKey, "policy-key", PurposePolicy, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(privateKey.PublicKey(), "policy-key", PurposePolicy, []byte("modified manifest"), detached); err == nil {
		t.Fatal("modified manifest was accepted")
	}
}

func TestVerifyBindsExpectedKeyAndPurpose(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("signed manifest")
	detached, err := Sign(privateKey, "policy-key", PurposePolicy, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(privateKey.PublicKey(), "rotated-key", PurposePolicy, manifest, detached); err == nil {
		t.Fatal("signature with unexpected key identifier was accepted")
	}
	if err := Verify(privateKey.PublicKey(), "policy-key", PurposeInstruction, manifest, detached); err == nil {
		t.Fatal("signature reused for a different purpose was accepted")
	}
}

func TestVerifyRejectsMalformedEnvelope(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte("signed manifest")
	valid, err := Sign(privateKey, "policy-key", PurposePolicy, manifest)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		edit func(*DetachedSignature)
	}{
		{name: "version", edit: func(s *DetachedSignature) { s.Version++ }},
		{name: "algorithm", edit: func(s *DetachedSignature) { s.Algorithm = "Ed25519" }},
		{name: "key id", edit: func(s *DetachedSignature) { s.KeyID = "other-key" }},
		{name: "purpose", edit: func(s *DetachedSignature) { s.Purpose = PurposeReleaseManifest }},
		{name: "base64", edit: func(s *DetachedSignature) { s.Signature = "not base64!" }},
		{name: "non-canonical base64", edit: func(s *DetachedSignature) { s.Signature = s.Signature[:8] + "\n" + s.Signature[8:] }},
		{name: "length", edit: func(s *DetachedSignature) { s.Signature = "AQ==" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := valid
			test.edit(&candidate)
			if err := Verify(privateKey.PublicKey(), "policy-key", PurposePolicy, manifest, candidate); err == nil {
				t.Fatal("malformed signature envelope was accepted")
			}
		})
	}
}

func TestSignRejectsUnsupportedInputs(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		keyID    string
		purpose  Purpose
		manifest []byte
	}{
		{name: "empty key id", keyID: "", purpose: PurposePolicy, manifest: []byte("manifest")},
		{name: "unsafe key id", keyID: "../root", purpose: PurposePolicy, manifest: []byte("manifest")},
		{name: "unknown purpose", keyID: "policy-key", purpose: Purpose("admin"), manifest: []byte("manifest")},
		{name: "empty manifest", keyID: "policy-key", purpose: PurposePolicy, manifest: nil},
		{name: "oversized manifest", keyID: "policy-key", purpose: PurposePolicy, manifest: make([]byte, MaxManifestBytes+1)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Sign(privateKey, test.keyID, test.purpose, test.manifest); err == nil {
				t.Fatal("unsupported input was accepted")
			}
		})
	}
}

func TestSignRejectsNonMLDSA87Key(t *testing.T) {
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	_, err = Sign(privateKey, "policy-key", PurposePolicy, []byte("manifest"))
	if err == nil || !strings.Contains(err.Error(), Algorithm) {
		t.Fatalf("Sign error = %v, want an explicit %s key error", err, Algorithm)
	}
}
