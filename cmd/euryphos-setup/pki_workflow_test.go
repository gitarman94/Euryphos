package main

import (
	"strings"
	"testing"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestSetupMasterBrowserIdentityRequiresExactMasterSANs(t *testing.T) {
	identity, err := setupMasterBrowserIdentity(
		[]string{" console.example.test ", "admin.example.test"},
		[]string{"192.0.2.10"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Purpose != pki.PurposeBrowserHTTPS || identity.Service != "master" {
		t.Fatalf("identity purpose/service = %q/%q", identity.Purpose, identity.Service)
	}
	if len(identity.DNSNames) != 2 || identity.DNSNames[0] != "console.example.test" {
		t.Fatalf("unexpected DNS SANs: %#v", identity.DNSNames)
	}
	if _, err := setupMasterBrowserIdentity([]string{"*.example.test"}, nil); err == nil {
		t.Fatal("wildcard DNS SAN was accepted")
	}
	if _, err := setupMasterBrowserIdentity(nil, nil); err == nil {
		t.Fatal("empty browser HTTPS identity was accepted")
	}
	if _, err := setupMasterBrowserIdentity([]string{"console.example.test"}, []string{"not-an-ip"}); err == nil {
		t.Fatal("invalid IP SAN was accepted")
	}
}

func TestSetupPKIRequestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	var request setupPKICSRRequest
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"],"extra":true}`), &request); err == nil {
		t.Fatal("unknown field was accepted")
	}
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"]} {}`), &request); err == nil {
		t.Fatal("trailing JSON value was accepted")
	}
	if err := decodeSetupPKIJSON(strings.NewReader(`{"dns_names":["console.example.test"]}`), &request); err != nil {
		t.Fatal(err)
	}
}

func TestSetupPKIPublicMaterialRejectsPrivateKeysAndMalformedBundles(t *testing.T) {
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
		"",
	); err != nil {
		t.Fatalf("expected PEM-shape check to pass before remote cryptographic validation: %v", err)
	}
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
		"",
	); err == nil {
		t.Fatal("certificate import accepted private-key material")
	}
	if _, _, err := validateSetupPKIPublicMaterial("not a certificate", ""); err == nil {
		t.Fatal("certificate import accepted non-PEM text")
	}
	if _, _, err := validateSetupPKIPublicMaterial(
		"-----BEGIN CERTIFICATE-----\nabc\n-----END CERTIFICATE-----",
		"-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
	); err == nil {
		t.Fatal("trust bundle accepted private-key material")
	}
}

func TestSetupPKIHelperCommandIsAllowlisted(t *testing.T) {
	got, err := setupPKIHelperCommand("create-master-csr", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "sudo -n /opt/euryphos/current/euryphos-pki create-master-csr" {
		t.Fatalf("unexpected command: %q", got)
	}
	got, err = setupPKIHelperCommand("install-master-certificate", false)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/opt/euryphos/current/euryphos-pki install-master-certificate" {
		t.Fatalf("unexpected command: %q", got)
	}
	for _, operation := range []string{"init-intermediate", "install-intermediate", "issue-master-certificate"} {
		command, err := setupPKIHelperCommand(operation, true)
		if err != nil {
			t.Fatalf("allowlisted operation %q rejected: %v", operation, err)
		}
		if command != "sudo -n /opt/euryphos/current/euryphos-pki "+operation {
			t.Fatalf("unexpected command for %q: %q", operation, command)
		}
	}
	for _, unsafe := range []string{"root-create", "sign-intermediate", "create-master-csr; id"} {
		if _, err := setupPKIHelperCommand(unsafe, false); err == nil {
			t.Errorf("unsupported helper operation %q was accepted", unsafe)
		}
	}
}

func TestBoundedSetupPKIBufferRejectsOverflow(t *testing.T) {
	var output boundedSetupPKIBuffer
	output.limit = 4
	if n, err := output.Write([]byte("four")); err != nil || n != 4 {
		t.Fatalf("first write = %d, %v", n, err)
	}
	if _, err := output.Write([]byte("!")); err == nil {
		t.Fatal("output over the configured limit was accepted")
	}
	if output.buffer.String() != "four" {
		t.Fatalf("buffer changed after rejected write: %q", output.buffer.String())
	}
	if _, err := new(boundedSetupPKIBuffer).Write([]byte("x")); err == nil {
		t.Fatal("zero-value buffer accepted output without a configured limit")
	}
}
