package main

import (
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestValidatePresentedNATSMasterCertificateFailsClosedForInvalidCRL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	ca := newDeviceMTLSTestPKI(t, "master-crl-test", now)
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM, err := pki.IssueServiceCertificate(
		ca.issuerPEM, ca.intermediateKey, request.CSRPEM, identity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := parseSingleCertificate(leafPEM)
	if err != nil {
		t.Fatal(err)
	}
	chain := []*x509.Certificate{leaf, ca.issuer}
	activeChainPEM := append(append([]byte(nil), leafPEM...), ca.issuerPEM...)

	if err := validatePresentedNATSMasterCertificate(
		chain, activeChainPEM, ca.issuerPEM, ca.crlPEM, now,
	); err != nil {
		t.Fatalf("valid active Master identity and CRL were rejected: %v", err)
	}

	futureCRL, err := pki.CreateCertificateRevocationList(
		ca.issuerPEM, ca.intermediateKey, nil, big.NewInt(2),
		now.Add(10*time.Minute), now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	invalidSignatureCRL := tamperNATSTestCRLSignature(t, ca.crlPEM)

	cases := []struct {
		name string
		crl  []byte
	}{
		{name: "missing", crl: nil},
		{name: "future dated", crl: futureCRL},
		{name: "invalid signature", crl: invalidSignatureCRL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePresentedNATSMasterCertificate(
				chain, activeChainPEM, ca.issuerPEM, tc.crl, now,
			); err == nil {
				t.Fatalf("Master NATS authorization accepted %s CRL material", tc.name)
			}
		})
	}
}

func tamperNATSTestCRLSignature(t *testing.T, crlPEM []byte) []byte {
	t.Helper()
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(block.Bytes) == 0 || len(rest) != 0 {
		t.Fatal("test CRL PEM is not a single valid X509 CRL block")
	}
	der := append([]byte(nil), block.Bytes...)
	der[len(der)-1] ^= 0x01
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})
}
