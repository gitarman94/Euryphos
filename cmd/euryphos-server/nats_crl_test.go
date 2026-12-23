package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func tamperNATSTestCRLSignature(t *testing.T, crlPEM []byte, issuer *x509.Certificate) []byte {
	t.Helper()
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(block.Bytes) == 0 || len(rest) != 0 {
		t.Fatal("test CRL must be a single X509 CRL block")
	}
	der := append([]byte(nil), block.Bytes...)
	der[len(der)-1] ^= 1
	list, err := x509.ParseRevocationList(der)
	if err != nil {
		t.Fatalf("signature fixture must remain parseable: %v", err)
	}
	if err := list.CheckSignatureFrom(issuer); err == nil {
		t.Fatal("signature fixture retained a valid signature")
	}
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})
}

func TestValidatePresentedNATSMasterCertificateFailsClosedForInvalidCRL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ca := newDeviceMTLSTestPKI(t, "master-crl-test", now)
	identity := pki.Identity{Purpose: pki.PurposeInternalServiceClient, Service: "master",
		DeploymentID: "deployment-01", NodeID: "master-01"}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM, err := pki.IssueServiceCertificate(ca.issuerPEM, ca.intermediateKey, request.CSRPEM, identity, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf := mustParseTestCertificate(t, leafPEM)
	chain := []*x509.Certificate{leaf, ca.issuer}
	active := append(append([]byte(nil), leafPEM...), ca.issuerPEM...)
	if err := validatePresentedNATSMasterCertificate(chain, active, ca.issuerPEM, ca.crlPEM, now); err != nil {
		t.Fatalf("valid active Master rejected: %v", err)
	}
	future, err := pki.CreateCertificateRevocationList(ca.issuerPEM, ca.intermediateKey, nil,
		big.NewInt(2), now.Add(10*time.Minute), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := pki.CreateCertificateRevocationList(ca.issuerPEM, ca.intermediateKey,
		[]pki.RevokedCertificate{{SerialNumber: leaf.SerialNumber, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}},
		big.NewInt(3), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	other := newDeviceMTLSTestPKI(t, "other-master-crl-test", now)
	for _, tc := range []struct {
		name string
		crl  []byte
	}{
		{"missing", nil}, {"future dated", future},
		{"invalid signature", tamperNATSTestCRLSignature(t, ca.crlPEM, ca.issuer)},
		{"revoked", revoked}, {"wrong issuer", other.crlPEM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePresentedNATSMasterCertificate(chain, active, ca.issuerPEM, tc.crl, now); err == nil {
				t.Fatalf("Master authorization accepted %s CRL", tc.name)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		chain []*x509.Certificate
	}{
		{"missing chain", nil}, {"missing leaf", []*x509.Certificate{nil, ca.issuer}},
		{"missing issuer", []*x509.Certificate{leaf, nil}},
		{"different active identity", []*x509.Certificate{ca.leaf, ca.issuer}},
		{"different direct issuer", []*x509.Certificate{leaf, other.issuer}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePresentedNATSMasterCertificate(tc.chain, active, ca.issuerPEM, ca.crlPEM, now); err == nil {
				t.Fatalf("Master authorization accepted %s", tc.name)
			}
		})
	}
}
func TestAuthenticateNATSDeviceFailsClosedForInvalidCRLMaterial(t *testing.T) {
	now := time.Now().UTC()
	const deviceID = "device_nats_crl"
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

	chain := []*x509.Certificate{cert.leaf, cert.issuer}
	server.deviceMTLSRevocationMaterial = func() ([]byte, []byte, error) {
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
			SerialNumber:   cert.leaf.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode:     1,
		}},
		big.NewInt(3), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	futureCRL, err := pki.CreateCertificateRevocationList(
		cert.issuerPEM, cert.intermediateKey, nil, big.NewInt(4),
		now.Add(10*time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	invalidSignatureCRL := tamperNATSTestCRLSignature(t, cert.crlPEM, cert.issuer)
	otherIssuer := newDeviceMTLSTestPKI(t, "device_nats_crl_other", now)

	cases := []struct {
		name     string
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
			name:     "future dated",
			material: func() ([]byte, []byte, error) { return cert.issuerPEM, futureCRL, nil },
		},
		{
			name:     "invalid signature",
			material: func() ([]byte, []byte, error) { return cert.issuerPEM, invalidSignatureCRL, nil },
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
			server.deviceMTLSRevocationMaterial = tc.material
			if device, err := server.authenticateNATSDevice(context.Background(), chain); err == nil {
				t.Fatalf("NATS authentication accepted invalid revocation state for device %q", device)
			}
		})
	}
}
