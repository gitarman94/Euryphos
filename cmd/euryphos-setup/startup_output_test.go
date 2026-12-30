package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRemoteSetupStartupInstructionsPrintCopyableRootPEM(t *testing.T) {
	rootPEM := "-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n"
	setupURL := "https://192.0.2.10:443/#access=" + strings.Repeat("a", 64)
	fingerprint := strings.Repeat("b", 64)
	var output bytes.Buffer

	printSetupStartupInstructions(
		&output,
		setupURL,
		fingerprint,
		"/tmp/euryphos-setup-root.pem",
		"192.0.2.10",
		443,
		true,
		[]byte(rootPEM),
	)

	text := output.String()
	for _, expected := range []string{
		"EURYPHOS SETUP — REMOTE BROWSER SESSION",
		"1. COPY THE SETUP URL",
		setupURL,
		"2. SAVE THE ROOT CERTIFICATE ON YOUR BROWSER WORKSTATION",
		"euryphos-setup-root.pem",
		"3. VERIFY THE FINGERPRINT BEFORE IMPORTING",
		"Expected SHA-256 fingerprint (DER): " + fingerprint,
		"openssl x509 -in ~/Desktop/euryphos-setup-root.pem -outform DER | sha256sum",
		"4. TRUST THE ROOT, THEN OPEN THE URL",
		"A certificate warning before this root is trusted is expected.",
		"Never bypass a browser certificate warning.",
		"Setup listens only on 192.0.2.10:443.",
		"remove the temporary root CA from the",
		"Keep this terminal open while using Setup.",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("remote Setup output is missing %q: %s", expected, text)
		}
	}
	if strings.Contains(text, "Temporary public Setup root CA certificate file:") {
		t.Fatalf("remote Setup output exposes a VM-local certificate path as an operator instruction: %s", text)
	}
	if strings.Count(text, "-----BEGIN CERTIFICATE-----") != 1 ||
		strings.Count(text, "-----END CERTIFICATE-----") != 1 ||
		!strings.Contains(text, rootPEM) ||
		strings.Index(text, "BEGIN PUBLIC ROOT CA CERTIFICATE") > strings.Index(text, rootPEM) {
		t.Fatalf("remote Setup output did not include the exact public PEM block under its copy heading: %s", text)
	}
	if strings.Index(text, setupURL) > strings.Index(text, "2. SAVE THE ROOT CERTIFICATE") ||
		strings.Index(text, "4. TRUST THE ROOT, THEN OPEN THE URL") > strings.Index(text, rootPEM) {
		t.Fatalf("remote Setup instructions are not in operator order: %s", text)
	}
}

func TestLoopbackSetupStartupInstructionsDoNotPrintRemotePEM(t *testing.T) {
	rootPEM := "-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n"
	var output bytes.Buffer

	printSetupStartupInstructions(
		&output,
		"https://127.0.0.1:443/#access="+strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		"/tmp/euryphos-setup-root.pem",
		"127.0.0.1",
		443,
		false,
		[]byte(rootPEM),
	)

	text := output.String()
	if strings.Contains(text, rootPEM) || strings.Contains(text, "SSH/file transfer is not required") {
		t.Fatalf("loopback Setup unexpectedly printed the remote trust bootstrap: %s", text)
	}
	for _, expected := range []string{
		"The Setup UI is bound to IPv4 loopback only.",
		"Import only the temporary root CA from the path above",
		"Keep this terminal open while using Setup.",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("loopback Setup output is missing %q: %s", expected, text)
		}
	}
}
