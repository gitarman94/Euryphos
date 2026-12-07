package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
)

func TestNATSEnabledFromEnvironment(t *testing.T) {
	cases := []struct {
		value string
		want bool
		wantErr bool
	}{
		{value: "", want: false},
		{value: "false", want: false},
		{value: "0", want: false},
		{value: "no", want: false},
		{value: "true", want: true},
		{value: "1", want: true},
		{value: "yes", want: true},
		{value: "maybe", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("EURYPHOS_NATS_ENABLED", tc.value)
			got, err := natsEnabledFromEnvironment()
			if tc.wantErr {
				if err == nil {
					t.Fatal("invalid NATS enablement value was accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("NATS enabled = %t, want %t", got, tc.want)
			}
		})
	}
}


func TestNATSBootstrapRequestCreatesDeviceAndConsumesPrivateSession(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-bootstrap.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	server := &Server{db: db}
	const prefix = "_INBOX.EURY.00112233445566778899aabbccddeeff"
	request := &jwt.AuthorizationRequestClaims{}
	request.ConnectOptions.Username = "euryphos-bootstrap"
	request.ConnectOptions.Name = prefix
	request.ClientInformation.Name = prefix
	request.ClientInformation.Host = "127.0.0.1:43122"
	if err := server.rememberNATSBootstrapSession(request); err != nil {
		t.Fatal(err)
	}

	replySubject := prefix + ".ABCDEF0123456789012345.1234567890123"
	payload := []byte(`{"protocol_version":1,"hostname":"agent-01","os_family":"linux","os_version":"Debian 13"}`)
	raw, err := server.processNATSBootstrapRequest(ctx, replySubject, payload)
	if err != nil {
		t.Fatalf("process valid NATS bootstrap request: %v", err)
	}
	var result natsBootstrapResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode NATS bootstrap response: %v", err)
	}
	if result.ProtocolVersion != natsBootstrapProtocolVersion || result.Status != "approved" ||
		result.DeviceID == "" || result.DeviceToken == "" || result.Error != "" {
		t.Fatalf("unexpected NATS bootstrap response: %+v", result)
	}

	var hostname, osFamily, osVersion, tokenHash, status string
	if err := db.QueryRowContext(ctx,
		"SELECT hostname,os_family,os_version,token_hash,status FROM devices WHERE id=?",
		result.DeviceID).Scan(&hostname, &osFamily, &osVersion, &tokenHash, &status); err != nil {
		t.Fatal(err)
	}
	if hostname != "agent-01" || osFamily != "linux" || osVersion != "Debian 13" ||
		tokenHash != hash(result.DeviceToken) || status != "approved" {
		t.Fatalf("device enrollment row does not match response: hostname=%q family=%q version=%q status=%q", hostname, osFamily, osVersion, status)
	}
	var auditCount int
	var sourceIP, details string
	if err := db.QueryRowContext(ctx,
		"SELECT count(*),max(source_ip),max(details_json) FROM audit_log WHERE event_type='device.enrolled' AND target_id=?",
		result.DeviceID).Scan(&auditCount, &sourceIP, &details); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 || sourceIP != "127.0.0.1" || !strings.Contains(details, `"transport":"nats"`) {
		t.Fatalf("NATS enrollment audit missing or incomplete: count=%d source_ip=%q details=%s", auditCount, sourceIP, details)
	}
	if _, err := server.processNATSBootstrapRequest(ctx, replySubject, payload); err == nil {
		t.Fatal("a consumed NATS bootstrap session was reused")
	}
	var devices int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&devices); err != nil {
		t.Fatal(err)
	}
	if devices != 1 {
		t.Fatalf("replayed bootstrap request created another device: count=%d", devices)
	}
}

func TestNATSBootstrapRejectsWrongReplySessionAndUnsupportedPayload(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "nats-bootstrap-deny.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := &Server{db: db}
	const prefix = "_INBOX.EURY.ffeeddccbbaa99887766554433221100"
	request := &jwt.AuthorizationRequestClaims{}
	request.ConnectOptions.Username = "euryphos-bootstrap"
	request.ConnectOptions.Name = prefix
	request.ClientInformation.Name = prefix
	request.ClientInformation.Host = "192.0.2.40"
	if err := server.rememberNATSBootstrapSession(request); err != nil {
		t.Fatal(err)
	}

	payload := []byte(`{"protocol_version":2,"hostname":"agent-02","os_family":"linux","os_version":"Debian"}`)
	wrongReply := "_INBOX.EURY.ffffffffffffffffffffffffffffffff.ABCDEF0123456789012345.1234567890123"
	if _, err := server.processNATSBootstrapRequest(ctx, wrongReply, payload); err == nil {
		t.Fatal("another Agent's reply inbox consumed this session")
	}
	raw, err := server.processNATSBootstrapRequest(ctx, prefix+".ABCDEF0123456789012345.1234567890123", payload)
	if err != nil {
		t.Fatalf("process unsupported protocol denial: %v", err)
	}
	var denied natsBootstrapResponse
	if err := json.Unmarshal(raw, &denied); err != nil {
		t.Fatal(err)
	}
	if denied.Error != "unsupported_enrollment_protocol" {
		t.Fatalf("unsupported protocol response = %+v", denied)
	}
	if _, err := server.processNATSBootstrapRequest(ctx, prefix+".ABCDEF0123456789012345.1234567890123", payload); err == nil {
		t.Fatal("one-time session was retained after a rejected enrollment request")
	}
	var devices int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM devices").Scan(&devices); err != nil {
		t.Fatal(err)
	}
	if devices != 0 {
		t.Fatalf("invalid protocol request created %d devices", devices)
	}
	var failures int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM audit_log WHERE event_type='auth.enrollment.failure' AND source_ip='192.0.2.40'").
		Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if failures != 1 {
		t.Fatalf("expected one denial audit for the consumed session, got %d", failures)
	}
}

func TestNATSBootstrapSessionRequiresExactReplySubject(t *testing.T) {
	const prefix = "_INBOX.EURY.00112233445566778899aabbccddeeff"
	for _, subject := range []string{
		"_INBOX.EURY.ffffffffffffffffffffffffffffffff.ABCDEF0123456789012345.1234567890123",
		prefix + ".ABCDEF0123456789012345",
		prefix + ".ABCDEF0123456789012345.1234567890123.extra",
		prefix + ".>.1234567890123",
	} {
		if validNATSBootstrapReplySubject(subject, prefix) {
			t.Fatalf("invalid reply subject was accepted: %q", subject)
		}
	}
	if !validNATSBootstrapReplySubject(prefix+".ABCDEF0123456789012345.1234567890123", prefix) {
		t.Fatal("valid NATS request-mux reply subject was rejected")
	}
}
