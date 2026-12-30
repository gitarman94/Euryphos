package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRemoteSetupStartupInstructionsPrintCopyableRootPEM(t *testing.T) {
	rootPEM := "-----BEGIN CERTIFICATE-----\nYWJj\n-----END CERTIFICATE-----\n"
	var output bytes.Buffer

	printSetupStartupInstructions(
		&output,
		"https://192.0.2.10:443/#access="+strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		"/tmp/euryphos-setup-root.pem",
		"192.0.2.10",
		443,
		true,
		[]byte(rootPEM),
	)

	text := output.String()
	for _, line := range []string{
		"Open this complete HTTPS address from the browser workstation:",
		"Temporary Setup root CA SHA-256 fingerprint:",
		"Temporary public Setup root CA certificate file:",
		"Remote listener: 192.0.2.10:443 only.",
	} {
		if !strings.Contains(text, "\\n"+line) {
			t.Fatalf("remote Setup label is not on its own terminal line (%q): %s", line, text)
		}
	}
	for _, expected := range []string{
		"Open this complete HTTPS address from the browser workstation:",
		"Temporary Setup root CA SHA-256 fingerprint:",
		"Temporary public Setup root CA certificate file:",
		"Remote listener: 192.0.2.10:443 only.",
		"Copy the PEM block below into a local file on the browser workstation.",
		"SSH/file transfer is not required.",
		"Never bypass browser certificate warnings.",
		"its access token remains in the URL fragment",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("remote Setup output is missing %q: %s", expected, text)
		}
	}
	if strings.Count(text, "-----BEGIN CERTIFICATE-----") != 1 ||
		strings.Count(text, "-----END CERTIFICATE-----") != 1 ||
		!strings.Contains(text, rootPEM) {
		t.Fatalf("remote Setup output did not include the exact public PEM block: %s", text)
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
