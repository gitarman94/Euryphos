package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func newDeviceCertificateTestServer(t *testing.T, deviceID, status, deviceToken string, issuer deviceCertificateIssuer) (*Server, func()) {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "device-certificates.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := migrate(ctx, db); err != nil {
		cancel()
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO devices(id,hostname,status,token_hash) VALUES(?,?,?,?)", deviceID, "test-endpoint", status, hash(deviceToken)); err != nil {
		cancel()
		db.Close()
		t.Fatal(err)
	}
	cancel()
	return &Server{db: db, testAdminToken: "test-admin", deviceCertificateIssuer: issuer}, func() { _ = db.Close() }
}

func newDeviceCSRTestIssuer(t *testing.T, now time.Time) (deviceCertificateIssuer, func(deviceID string) []byte) {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(append(append([]byte(nil), intermediate...), root.CertificatePEM...), intermediateRequest.PrivateKeyPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	issuer := func(deviceID string, csrPEM []byte, issuedAt time.Time) ([]byte, error) {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, csrPEM, identity, issuedAt)
		if err != nil {
			return nil, err
		}
		chain := append(append([]byte(nil), leafPEM...), intermediatePEM...)
		return chain, nil
	}
	newCSR := func(deviceID string) []byte {
		identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
		request, err := pki.GenerateServiceCSR(identity)
		if err != nil {
			t.Fatal(err)
		}
		return request.CSRPEM
	}
	return issuer, newCSR
}

