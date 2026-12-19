//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestDecodeAuthorizeInitialSetupCRLRequest(t *testing.T) {
	valid := `{"operation_id":"0123456789abcdef0123456789abcdef","target_host":"master.example.test","host_key_fingerprint":"SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`
	request, err := decodeAuthorizeInitialSetupCRLRequest([]byte(valid))
	if err != nil {
		t.Fatalf("valid helper request rejected: %v", err)
	}
	if request.OperationID != "0123456789abcdef0123456789abcdef" ||
		request.TargetHost != "master.example.test" ||
		request.HostKeyFingerprint != "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("decoded request mismatch: %+v", request)
	}

	cases := []struct {
		name string
		payload []byte
	}{
		{"empty", nil},
		{"malformed", []byte(`{"operation_id":`)},
		{"unknown field", []byte(strings.TrimSuffix(valid, "}") + `, "unexpected":"value"}`)},
		{"trailing json", []byte(valid + `{}`)},
		{"oversized", []byte(strings.Repeat(" ", maxRequestBytes+1))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeAuthorizeInitialSetupCRLRequest(tc.payload); err == nil {
				t.Fatal("invalid helper request was accepted")
			}
		})
	}
}

func TestAuthorizeInitialSetupCRLRejectsUnexpectedArguments(t *testing.T) {
	if err := runAuthorizeInitialSetupCRL([]string{"--unexpected"}); err == nil {
		t.Fatal("helper accepted unexpected command-line arguments")
	}
}
