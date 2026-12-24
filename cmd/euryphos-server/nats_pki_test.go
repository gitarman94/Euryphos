package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// Shared NATS PKI fixtures survive retirement of the Agent HTTP listener.
type deviceMTLSTestPKI struct {
	root            *x509.Certificate
	issuer          *x509.Certificate
	issuerPEM       []byte
	intermediateKey []byte
	leaf            *x509.Certificate
	leafKeyPEM      []byte
	chainPEM        []byte
	crlPEM          []byte
}

func newDeviceMTLSTestPKI(t *testing.T, deviceID string, now time.Time) deviceMTLSTestPKI {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediatePEM, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := parseSingleCertificate(intermediatePEM)
	if err != nil {
		t.Fatal(err)
	}
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := parseSingleCertificate(leafPEM)
	if err != nil {
		t.Fatal(err)
	}
	chainPEM := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	crlPEM, err := pki.CreateCertificateRevocationList(intermediatePEM, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return deviceMTLSTestPKI{
		root: mustParseTestCertificate(t, root.CertificatePEM), issuer: issuer,
		issuerPEM: intermediatePEM, intermediateKey: intermediateRequest.PrivateKeyPEM,
		leaf: leaf, leafKeyPEM: request.PrivateKeyPEM, chainPEM: chainPEM, crlPEM: crlPEM,
	}
}

func mustParseTestCertificate(t *testing.T, data []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("test certificate PEM is invalid")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func addDeviceMTLSCertificateRecord(t *testing.T, server *Server, deviceID string, cert deviceMTLSTestPKI, now time.Time) {
	t.Helper()
	digest := sha256.Sum256(cert.leaf.Raw)
	fingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	serial := strings.ToUpper(cert.leaf.SerialNumber.Text(16))
	_, err := server.db.Exec(`INSERT INTO device_certificate_identities(
		device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at
	) VALUES(?,?,?,?,?,?,?)`,
		deviceID, "test-csr", string(cert.chainPEM), fingerprint, serial,
		cert.leaf.NotBefore.UTC().Format(time.RFC3339Nano), cert.leaf.NotAfter.UTC().Format(time.RFC3339Nano))
	if err != nil {
		t.Fatal(err)
	}
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
		return cert.issuerPEM, cert.crlPEM, nil
	}
}
