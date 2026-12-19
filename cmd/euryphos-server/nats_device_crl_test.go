package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type deviceCRLTestPKI struct {
	root *x509.Certificate
	issuer *x509.Certificate
	issuerPEM []byte
	intermediateKey []byte
	leaf *x509.Certificate
	leafKeyPEM []byte
	chainPEM []byte
	crlPEM []byte
}

func newDeviceCRLTestPKI(t *testing.T, deviceID string, now time.Time) deviceCRLTestPKI {
	t.Helper()
	root, err := pki.GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediatePEM, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	issuer, err := parseSingleCertificate(intermediatePEM)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	leaf, err := parseSingleCertificate(leafPEM)
	if err != nil { t.Fatal(err) }
	chainPEM := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	crlPEM, err := pki.CreateCertificateRevocationList(intermediatePEM, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	return deviceCRLTestPKI{
		root: mustParseTestCertificate(t, root.CertificatePEM), issuer: issuer,
		issuerPEM: intermediatePEM, intermediateKey: intermediateRequest.PrivateKeyPEM,
		leaf: leaf, leafKeyPEM: request.PrivateKeyPEM, chainPEM: chainPEM, crlPEM: crlPEM,
	}
}

func mustParseTestCertificate(t *testing.T, data []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil { t.Fatal("test certificate PEM is invalid") }
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil { t.Fatal(err) }
	return cert
}

func addNATSDeviceCertificateRecord(t *testing.T, server *Server, deviceID string, cert deviceCRLTestPKI, now time.Time) {
	t.Helper()
	digest := sha256.Sum256(cert.leaf.Raw)
	fingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	serial := strings.ToUpper(cert.leaf.SerialNumber.Text(16))
	_, err := server.db.Exec(`INSERT INTO device_certificate_identities(
		device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at
	) VALUES(?,?,?,?,?,?,?)`,
		deviceID, "test-csr", string(cert.chainPEM), fingerprint, serial,
		cert.leaf.NotBefore.UTC().Format(time.RFC3339Nano), cert.leaf.NotAfter.UTC().Format(time.RFC3339Nano))
	if err != nil { t.Fatal(err) }
	server.deviceCRLMaterialOverride = func() ([]byte, []byte, error) {
		return cert.issuerPEM, cert.crlPEM, nil
	}
}



func newDeviceCRLRequest(deviceID string, cert deviceCRLTestPKI, withCertificate bool) *http.Request {
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/devices/"+deviceID+"/identity/certificate", strings.NewReader(`{}`))
	request.SetPathValue("id", deviceID)
	if withCertificate {
		request.TLS = &tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
			VerifiedChains:   [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
		}
	}
	return request
}

func TestParseSingleCertificateRequiresExactPEMBlock(t *testing.T) {
	now := time.Now().UTC()
	cert := newDeviceCRLTestPKI(t, "device_exact_pem", now)
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.leaf.Raw})
	additionalCertificatePEM := append(append([]byte(nil), cert.issuerPEM...), leafPEM...)
	oversized := make([]byte, pki.MaxPEMBytes+1)
	for index := range oversized {
		oversized[index] = 'x'
	}

	for _, test := range []struct {
		name    string
		payload []byte
		wantErr bool
	}{
		{name: "valid certificate", payload: cert.issuerPEM},
		{name: "surrounding whitespace", payload: append([]byte(" \n"), append(cert.issuerPEM, []byte("\n \t")...)...)},
		{name: "leading content", payload: append([]byte("untrusted preamble\n"), cert.issuerPEM...), wantErr: true},
		{name: "trailing content", payload: append(append([]byte(nil), cert.issuerPEM...), []byte("untrusted trailer\n")...), wantErr: true},
		{name: "additional certificate", payload: additionalCertificatePEM, wantErr: true},
		{name: "wrong PEM block type", payload: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("private")}), wantErr: true},
		{name: "oversized input", payload: oversized, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := parseSingleCertificate(test.payload)
			if test.wantErr {
				if err == nil {
					t.Fatalf("parseSingleCertificate accepted invalid PEM")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseSingleCertificate rejected valid PEM: %v", err)
			}
			if parsed == nil || parsed.SerialNumber.Cmp(cert.issuer.SerialNumber) != 0 {
				t.Fatal("parsed certificate does not match the exact input certificate")
			}
		})
	}
}

func TestAuthenticateNATSDeviceFailsClosedForInvalidCRLMaterial(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_nats_crl"
	cert := newDeviceCRLTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addNATSDeviceCertificateRecord(t, server, deviceID, cert, now)

	chain := []*x509.Certificate{cert.leaf, cert.issuer}
	server.deviceCRLMaterialOverride = func() ([]byte, []byte, error) {
		return cert.issuerPEM, cert.crlPEM, nil
	}
	if got, err := server.authenticateNATSDevice(context.Background(), chain); err != nil || got != deviceID {
		t.Fatalf("current non-revoking CRL did not authorize the active device: device=%q err=%v", got, err)
	}

	staleCRL, err := pki.CreateCertificateRevocationList(
		cert.issuerPEM, cert.intermediateKey, nil, big.NewInt(2),
		now.Add(-2*time.Minute), now.Add(-time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}
	revokedCRL, err := pki.CreateCertificateRevocationList(
		cert.issuerPEM, cert.intermediateKey,
		[]pki.RevokedCertificate{{
			SerialNumber: cert.leaf.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode: 1,
		}},
		big.NewInt(3), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	otherIssuer := newDeviceCRLTestPKI(t, "device_nats_crl_other", now)

	cases := []struct {
		name string
		material func() ([]byte, []byte, error)
	}{
		{
			name: "unavailable",
			material: func() ([]byte, []byte, error) {
				return nil, nil, errors.New("protected CRL store unavailable")
			},
		},
		{
			name: "missing",
			material: func() ([]byte, []byte, error) {
				return cert.issuerPEM, nil, nil
			},
		},
		{
			name: "malformed",
			material: func() ([]byte, []byte, error) {
				return cert.issuerPEM, []byte("not a CRL"), nil
			},
		},
		{
			name: "stale",
			material: func() ([]byte, []byte, error) {
				return cert.issuerPEM, staleCRL, nil
			},
		},
		{
			name: "wrong issuer",
			material: func() ([]byte, []byte, error) {
				return otherIssuer.issuerPEM, otherIssuer.crlPEM, nil
			},
		},
		{
			name: "revoked certificate",
			material: func() ([]byte, []byte, error) {
				return cert.issuerPEM, revokedCRL, nil
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server.deviceCRLMaterialOverride = tc.material
			if device, err := server.authenticateNATSDevice(context.Background(), chain); err == nil {
				t.Fatalf("NATS authentication accepted invalid revocation state for device %q", device)
			}
		})
	}
}

