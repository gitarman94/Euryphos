package pki

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

func newRevocationFixture(t *testing.T) (time.Time, []byte, []byte, []byte, *big.Int) {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	root, err := GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediate, err := SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	identity := Identity{
		Purpose: PurposeInternalServiceServer, Service: "nats",
		DeploymentID: "deployment-01", NodeID: "master-01",
		IPAddresses: []string{"127.0.0.1"},
	}
	leafRequest, err := GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leaf, err := IssueServiceCertificate(intermediate, intermediateRequest.PrivateKeyPEM, leafRequest.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	cert, err := parseSingleCertificate(leaf, "test leaf")
	if err != nil { t.Fatal(err) }
	return now, intermediate, intermediateRequest.PrivateKeyPEM, leaf, cert.SerialNumber
}

func TestRevocationListMetadataUsesStableJSONFieldNames(t *testing.T) {
	metadata := RevocationListMetadata{
		Issuer: "CN=Euryphos Online Issuing Intermediate",
		Number: "1",
		ThisUpdate: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		NextUpdate: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		RevokedCount: 0,
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("marshal CRL metadata: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("decode CRL metadata JSON: %v", err)
	}
	for _, name := range []string{"issuer", "number", "this_update", "next_update", "revoked_count"} {
		if _, ok := fields[name]; !ok {
			t.Errorf("CRL metadata JSON is missing stable field %q: %s", name, encoded)
		}
	}
	if len(fields) != 5 {
		t.Fatalf("CRL metadata JSON has unexpected fields: %s", encoded)
	}
	if _, ok := fields["Number"]; ok {
		t.Fatalf("CRL metadata leaked Go field-name JSON instead of the stable schema: %s", encoded)
	}
}

func TestCreateAndValidateCertificateRevocationList(t *testing.T) {
	now, issuer, key, leaf, serial := newRevocationFixture(t)
	crl, err := CreateCertificateRevocationList(issuer, key, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	metadata, err := ValidateCertificateRevocation(leaf, issuer, crl, now)
	if err != nil { t.Fatalf("valid non-revoking CRL rejected: %v", err) }
	if metadata.Number != "1" || metadata.RevokedCount != 0 {
		t.Fatalf("unexpected CRL metadata: %#v", metadata)
	}

	entry := RevokedCertificate{SerialNumber: serial, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}
	revokedCRL, err := CreateCertificateRevocationList(issuer, key, []RevokedCertificate{entry}, big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if _, err := ValidateCertificateRevocation(leaf, issuer, revokedCRL, now); err == nil {
		t.Fatal("revoked leaf certificate was accepted")
	}
}

func TestValidateCertificateRevocationFailsClosed(t *testing.T) {
	now, issuer, key, leaf, serial := newRevocationFixture(t)
	valid, err := CreateCertificateRevocationList(issuer, key, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }

	wrongRoot, err := GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	wrongIntermediateRequest, err := GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	wrongIssuer, err := SignIntermediateCSR(wrongRoot.CertificatePEM, wrongRoot.PrivateKeyPEM, wrongIntermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }

	stale, err := CreateCertificateRevocationList(issuer, key, nil, big.NewInt(2), now.Add(-4*time.Minute), now.Add(-time.Minute))
	if err != nil { t.Fatal(err) }
	future, err := CreateCertificateRevocationList(issuer, key, nil, big.NewInt(3), now.Add(10*time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }

	cases := map[string]struct { issuer, crl []byte }{
		"missing CRL": {issuer: issuer},
		"wrong issuer": {issuer: wrongIssuer, crl: valid},
		"malformed PEM": {issuer: issuer, crl: []byte("not a CRL")},
		"expired CRL": {issuer: issuer, crl: stale},
		"future CRL": {issuer: issuer, crl: future},
		"oversized CRL": {issuer: issuer, crl: bytes.Repeat([]byte("x"), MaxCRLBytes+1)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateCertificateRevocation(leaf, tc.issuer, tc.crl, now); err == nil {
				t.Fatal("invalid revocation state was accepted")
			}
		})
	}

	duplicate := []RevokedCertificate{
		{SerialNumber: serial, RevocationTime: now.Add(-time.Minute)},
		{SerialNumber: new(big.Int).Set(serial), RevocationTime: now.Add(-time.Minute)},
	}
	if _, err := CreateCertificateRevocationList(issuer, key, duplicate, big.NewInt(4), now.Add(-time.Minute), now.Add(24*time.Hour)); err == nil {
		t.Fatal("duplicate revoked serial numbers were accepted")
	}
}

func TestCreateCertificateRevocationListRejectsWrongIssuerKeyAndInvalidEntries(t *testing.T) {
	now, issuer, _, _, serial := newRevocationFixture(t)
	wrongKeyRequest, err := GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	validEntry := RevokedCertificate{SerialNumber: serial, RevocationTime: now.Add(-time.Minute)}

	if _, err := CreateCertificateRevocationList(issuer, wrongKeyRequest.PrivateKeyPEM, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(time.Hour)); err == nil {
		t.Fatal("mismatched CRL issuer key was accepted")
	}
	if _, err := CreateCertificateRevocationList(issuer, nil, nil, big.NewInt(0), now.Add(-time.Minute), now.Add(time.Hour)); err == nil {
		t.Fatal("zero CRL number was accepted")
	}
	if _, err := CreateCertificateRevocationList(issuer, wrongKeyRequest.PrivateKeyPEM, []RevokedCertificate{validEntry}, big.NewInt(2), now.Add(-time.Minute), now.Add(time.Hour)); err == nil {
		t.Fatal("invalid issuer key was accepted with revoked entries")
	}
	if _, err := CreateCertificateRevocationList(issuer, wrongKeyRequest.PrivateKeyPEM, nil, big.NewInt(3), now.Add(-time.Minute), now.Add(time.Hour)); err == nil {
		t.Fatal("invalid issuer key was accepted")
	}
}

func TestValidateCertificateRevocationRejectsTrailingPEMData(t *testing.T) {
	now, issuer, key, leaf, _ := newRevocationFixture(t)
	crl, err := CreateCertificateRevocationList(issuer, key, nil, big.NewInt(1), now.Add(-time.Minute), now.Add(time.Hour))
	if err != nil { t.Fatal(err) }
	block, _ := pem.Decode(crl)
	if block == nil { t.Fatal("generated CRL PEM did not decode") }
	withTrailing := append(append([]byte(nil), crl...), []byte("unexpected trailing content")...)
	if _, err := ValidateCertificateRevocation(leaf, issuer, withTrailing, now); err == nil {
		t.Fatal("CRL with trailing data was accepted")
	}
}
