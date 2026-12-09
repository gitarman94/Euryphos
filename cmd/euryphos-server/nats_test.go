package main

import (
	"context"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/jwt/v2"
)

func TestMasterNATSCertificateCandidateAndIdentityProfile(t *testing.T) {
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
	}
	uri, err := url.Parse("spiffe://euryphos/deployment-01/master-01/master")
	if err != nil {
		t.Fatal(err)
	}
	valid := &x509.Certificate{
		Subject: pkix.Name{CommonName: "Euryphos master internal_service_client"},
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs: []*url.URL{uri},
	}
	if !masterNATSCertificateCandidate(valid) {
		t.Fatal("valid Master SPIFFE identity was not classified as a Master candidate")
	}
	if err := validateMasterNATSCertificateIdentity(valid, identity); err != nil {
		t.Fatalf("valid Master NATS certificate profile rejected: %v", err)
	}

	mutations := []struct {
		name string
		mutate func(*x509.Certificate)
	}{
		{"wrong deployment", func(c *x509.Certificate) { c.URIs[0], _ = url.Parse("spiffe://euryphos/other/master-01/master") }},
		{"wrong node", func(c *x509.Certificate) { c.URIs[0], _ = url.Parse("spiffe://euryphos/deployment-01/other/master") }},
		{"wrong service", func(c *x509.Certificate) { c.URIs[0], _ = url.Parse("spiffe://euryphos/deployment-01/master-01/agent") }},
		{"wrong common name", func(c *x509.Certificate) { c.Subject.CommonName = "Euryphos agent endpoint_device" }},
		{"CA certificate", func(c *x509.Certificate) { c.IsCA = true }},
		{"server EKU", func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth} }},
		{"extra URI", func(c *x509.Certificate) { extra, _ := url.Parse("urn:euryphos:unexpected"); c.URIs = append(c.URIs, extra) }},
		{"DNS SAN", func(c *x509.Certificate) { c.DNSNames = []string{"master.example.test"} }},
		{"IP SAN", func(c *x509.Certificate) { c.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")} }},
		{"wrong key usage", func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageKeyEncipherment }},
	}
	for _, test := range mutations {
		t.Run(test.name, func(t *testing.T) {
			candidate := *valid
			candidate.URIs = append([]*url.URL(nil), valid.URIs...)
			candidate.ExtKeyUsage = append([]x509.ExtKeyUsage(nil), valid.ExtKeyUsage...)
			candidate.DNSNames = append([]string(nil), valid.DNSNames...)
			candidate.IPAddresses = append([]net.IP(nil), valid.IPAddresses...)
			test.mutate(&candidate)
			if err := validateMasterNATSCertificateIdentity(&candidate, identity); err == nil {
				t.Fatal("invalid Master certificate profile was accepted")
			}
		})
	}
}

func TestMasterNATSCertificateCandidateDoesNotClaimDeviceCertificates(t *testing.T) {
	deviceURI, err := url.Parse("urn:euryphos:device:3d2f1e5a-4b6c-4d8e-9f10-112233445566")
	if err != nil {
		t.Fatal(err)
	}
	if masterNATSCertificateCandidate(&x509.Certificate{URIs: []*url.URL{deviceURI}}) {
		t.Fatal("endpoint device certificate was classified as a Master identity")
	}
	otherSPIFFE, err := url.Parse("spiffe://other.example/deployment-01/master-01/master")
	if err != nil {
		t.Fatal(err)
	}
	if masterNATSCertificateCandidate(&x509.Certificate{URIs: []*url.URL{otherSPIFFE}}) {
		t.Fatal("foreign SPIFFE authority was classified as a Master identity")
	}
}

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


func TestNATSBootstrapCertificateRequestIsDeviceBoundAndIdempotent(t *testing.T) {
	now := time.Now().UTC()
	deviceID := "2d5a4f80-8d9e-4dc1-9b22-41b20e9a34c2"
	deviceToken := strings.Repeat("a", 64)
	issuer, newCSR := newDeviceCSRTestIssuer(t, now)
	issuerCalls := 0
	countingIssuer := func(id string, csr []byte, issuedAt time.Time) ([]byte, error) {
		issuerCalls++
		return issuer(id, csr, issuedAt)
	}
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", deviceToken, countingIssuer)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	csr := newCSR(deviceID)

	request := natsBootstrapRequest{
		ProtocolVersion: natsBootstrapProtocolVersion,
		Operation: "certificate",
		DeviceID: deviceID,
		DeviceToken: deviceToken,
		CSRPEM: string(csr),
	}
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	registerSession := func(prefix, sourceIP string) string {
		t.Helper()
		authorization := &jwt.AuthorizationRequestClaims{}
		authorization.ConnectOptions.Username = "euryphos-bootstrap"
		authorization.ConnectOptions.Name = prefix
		authorization.ClientInformation.Name = prefix
		authorization.ClientInformation.Host = sourceIP + ":43122"
		if err := server.rememberNATSBootstrapSession(authorization); err != nil {
			t.Fatal(err)
		}
		return prefix + ".ABCDEF0123456789012345.1234567890123"
	}

	firstReply := registerSession("_INBOX.EURY.10112233445566778899aabbccddeeff", "192.0.2.61")
	firstRaw, err := server.processNATSBootstrapRequest(ctx, firstReply, payload)
	if err != nil {
		t.Fatalf("process first NATS CSR request: %v", err)
	}
	var first natsBootstrapCertificateResponse
	if err := json.Unmarshal(firstRaw, &first); err != nil {
		t.Fatal(err)
	}
	if first.Error != "" || first.Status != "issued" || first.DeviceID != deviceID ||
		first.CertificateChain == "" || first.FingerprintSHA256 == "" ||
		first.SerialNumber == "" || first.Idempotent {
		t.Fatalf("unexpected first NATS certificate response: %+v", first)
	}
	if issuerCalls != 1 {
		t.Fatalf("certificate issuer called %d times, want one", issuerCalls)
	}

	secondReply := registerSession("_INBOX.EURY.20112233445566778899aabbccddeeff", "192.0.2.61")
	secondRaw, err := server.processNATSBootstrapRequest(ctx, secondReply, payload)
	if err != nil {
		t.Fatalf("process idempotent NATS CSR retry: %v", err)
	}
	var second natsBootstrapCertificateResponse
	if err := json.Unmarshal(secondRaw, &second); err != nil {
		t.Fatal(err)
	}
	if second.Error != "" || !second.Idempotent || second.CertificateChain != first.CertificateChain {
		t.Fatalf("idempotent NATS CSR retry did not return the original certificate: %+v", second)
	}
	if issuerCalls != 1 {
		t.Fatalf("idempotent retry called certificate issuer again: %d", issuerCalls)
	}

	wrongToken := request
	wrongToken.DeviceToken = strings.Repeat("b", 64)
	wrongPayload, err := json.Marshal(wrongToken)
	if err != nil {
		t.Fatal(err)
	}
	wrongReply := registerSession("_INBOX.EURY.30112233445566778899aabbccddeeff", "192.0.2.62")
	wrongRaw, err := server.processNATSBootstrapRequest(ctx, wrongReply, wrongPayload)
	if err != nil {
		t.Fatalf("process wrong-device-token denial: %v", err)
	}
	var denied natsBootstrapCertificateResponse
	if err := json.Unmarshal(wrongRaw, &denied); err != nil {
		t.Fatal(err)
	}
	if denied.Error != "device_credential_invalid" || denied.CertificateChain != "" {
		t.Fatalf("wrong per-device credential was not denied: %+v", denied)
	}

	changedCSR := newCSR(deviceID)
	changed := request
	changed.CSRPEM = string(changedCSR)
	changedPayload, err := json.Marshal(changed)
	if err != nil {
		t.Fatal(err)
	}
	changedReply := registerSession("_INBOX.EURY.40112233445566778899aabbccddeeff", "192.0.2.61")
	changedRaw, err := server.processNATSBootstrapRequest(ctx, changedReply, changedPayload)
	if err != nil {
		t.Fatalf("process replacement CSR denial: %v", err)
	}
	var changedResponse natsBootstrapCertificateResponse
	if err := json.Unmarshal(changedRaw, &changedResponse); err != nil {
		t.Fatal(err)
	}
	if changedResponse.Error != "device_certificate_already_issued" {
		t.Fatalf("replacement CSR response = %+v", changedResponse)
	}
	if issuerCalls != 1 {
		t.Fatalf("rejected token or replacement CSR reached issuer: calls=%d", issuerCalls)
	}

	var auditCount int
	var sourceIP, details string
	if err := server.db.QueryRowContext(ctx,
		"SELECT count(*),max(source_ip),max(details_json) FROM audit_log WHERE event_type='device.certificate.issued' AND target_id=?",
		deviceID,
	).Scan(&auditCount, &sourceIP, &details); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 || sourceIP != "192.0.2.61" || !strings.Contains(details, `"transport":"nats"`) {
		t.Fatalf("NATS certificate audit missing or incorrect: count=%d source_ip=%q details=%s", auditCount, sourceIP, details)
	}
}
