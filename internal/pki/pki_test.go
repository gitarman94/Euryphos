package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

func testNow() time.Time {
	return time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
}

func makeTestHierarchy(t *testing.T) (CertificateMaterial, KeyRequest, []byte) {
	t.Helper()
	now := testNow()
	root, err := GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediateCertificate, err := SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
	if _, _, err := ValidateIntermediateBundle(chain, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatalf("validate intermediate bundle: %v", err)
	}
	return root, intermediateRequest, intermediateCertificate
}

func TestSignIntermediateCSRRejectsInvalidSignature(t *testing.T) {
	now := testNow()
	root, err := GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	request, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(request.CSRPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatal("generated intermediate CSR is malformed")
	}
	block.Bytes[len(block.Bytes)-1] ^= 0x01
	tampered := pem.EncodeToMemory(block)
	if _, err := SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, tampered, now); err == nil {
		t.Fatal("CSR with an invalid signature was accepted")
	}
}

func TestValidateServiceCSRChecksIdentityAndPrivateKey(t *testing.T) {
	identity := Identity{
		Purpose: PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateServiceCSR(request.CSRPEM, request.PrivateKeyPEM, identity); err != nil {
		t.Fatalf("valid stored CSR and key rejected: %v", err)
	}
	wrongIdentity := identity
	wrongIdentity.DNSNames = []string{"other.example.test"}
	if err := ValidateServiceCSR(request.CSRPEM, request.PrivateKeyPEM, wrongIdentity); err == nil {
		t.Fatal("CSR was accepted for a different DNS identity")
	}
	otherRequest, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateServiceCSR(request.CSRPEM, otherRequest.PrivateKeyPEM, identity); err == nil {
		t.Fatal("CSR was accepted with a different private key")
	}
}


func TestValidateIntermediateCSRChecksSubjectSignatureAndKey(t *testing.T) {
	request, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateIntermediateCSR(request.CSRPEM, request.PrivateKeyPEM); err != nil {
		t.Fatalf("valid intermediate CSR/key pair rejected: %v", err)
	}
	other, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateIntermediateCSR(request.CSRPEM, other.PrivateKeyPEM); err == nil {
		t.Fatal("intermediate CSR was accepted with a different private key")
	}
	block, rest := pem.Decode(request.CSRPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatal("generated intermediate CSR is malformed")
	}
	block.Bytes[len(block.Bytes)-1] ^= 0x01
	if err := ValidateIntermediateCSR(pem.EncodeToMemory(block), request.PrivateKeyPEM); err == nil {
		t.Fatal("tampered intermediate CSR signature was accepted")
	}
}


func TestGenerateAndValidateCAHierarchy(t *testing.T) {
	now := testNow()
	root, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	rootCert, err := parseSingleCertificate(root.CertificatePEM, "test root")
	if err != nil {
		t.Fatal(err)
	}
	intermediateCert, err := parseSingleCertificate(intermediateCertificate, "test intermediate")
	if err != nil {
		t.Fatal(err)
	}
	if !rootCert.IsCA || rootCert.MaxPathLen != 1 || rootCert.MaxPathLenZero {
		t.Fatalf("unexpected root constraints: IsCA=%v MaxPathLen=%d MaxPathLenZero=%v",
			rootCert.IsCA, rootCert.MaxPathLen, rootCert.MaxPathLenZero)
	}
	if !intermediateCert.IsCA || !intermediateCert.MaxPathLenZero || intermediateCert.MaxPathLen != 0 {
		t.Fatalf("unexpected intermediate constraints: IsCA=%v MaxPathLen=%d MaxPathLenZero=%v",
			intermediateCert.IsCA, intermediateCert.MaxPathLen, intermediateCert.MaxPathLenZero)
	}
	if intermediateCert.NotAfter.After(rootCert.NotAfter) {
		t.Fatal("intermediate outlives its root")
	}
	if intermediateCert.NotAfter.Sub(now) > intermediateLifetime {
		t.Fatal("intermediate lifetime exceeds the configured default")
	}
	if _, err := parsePrivateKey(intermediateRequest.PrivateKeyPEM); err != nil {
		t.Fatalf("intermediate private key is invalid: %v", err)
	}
}

func TestIssueAndValidatePurposeBoundServiceCertificate(t *testing.T) {
	now := testNow()
	root, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	identity := Identity{
		Purpose: PurposeInternalServiceServer, Service: "master",
		DeploymentID: "deployment-a", NodeID: "master-a",
		DNSNames: []string{"master.example.test"}, IPAddresses: []string{"192.0.2.15"},
	}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	metadata, err := ValidateIdentityCertificate(chain, request.PrivateKeyPEM, root.CertificatePEM, identity, now)
	if err != nil {
		t.Fatalf("validate issued service certificate: %v", err)
	}
	if metadata.FingerprintSHA256 == "" || metadata.SerialNumber == "" {
		t.Fatalf("certificate metadata is incomplete: %+v", metadata)
	}
	if metadata.NotAfter.Sub(now) > leafLifetime || len(metadata.URISANs) != 1 {
		t.Fatalf("unexpected service certificate metadata: %+v", metadata)
	}
	parsed, err := parseSingleCertificate(leaf, "service leaf")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.IsCA || len(parsed.ExtKeyUsage) != 1 || parsed.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("leaf has unexpected CA or EKU constraints: %+v", parsed)
	}
}

func TestIssueServiceCertificateWithLifetimeUsesRequestedProfile(t *testing.T) {
	now := testNow()
	root, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	identity := Identity{
		Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device-365",
	}
	request, err := GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leaf, err := IssueServiceCertificateWithLifetime(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM,
		identity, now, 365*24*time.Hour,
	)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	metadata, err := ValidateIdentityCertificate(chain, request.PrivateKeyPEM, root.CertificatePEM, identity, now)
	if err != nil { t.Fatal(err) }
	if got := metadata.NotAfter.Sub(now); got < 365*24*time.Hour-time.Minute || got > 365*24*time.Hour {
		t.Fatalf("endpoint certificate lifetime = %s, want approximately 365 days", got)
	}
}

func TestIssueServiceCertificateWithLifetimeRejectsNonPositiveValue(t *testing.T) {
	now := testNow()
	_, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	identity := Identity{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device-invalid-lifetime"}
	request, err := GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	if _, err := IssueServiceCertificateWithLifetime(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM,
		identity, now, 0,
	); err == nil {
		t.Fatal("zero certificate lifetime was accepted")
	}
}

func TestIssueRejectsCSRIdentitySubstitution(t *testing.T) {
	now := testNow()
	_, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	approved := Identity{
		Purpose: PurposeBrowserHTTPS, Service: "master",
		DNSNames: []string{"console.example.test"},
	}
	request, err := GenerateServiceCSR(approved)
	if err != nil {
		t.Fatal(err)
	}
	changed := approved
	changed.DNSNames = []string{"attacker.example.test"}
	if _, err := IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, changed, now,
	); err == nil {
		t.Fatal("CSR for an unapproved DNS identity was accepted")
	}
}

func TestValidateIdentityCertificateRejectsWrongPurposeAndExpiry(t *testing.T) {
	now := testNow()
	root, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	identity := Identity{
		Purpose: PurposeInternalServiceClient, Service: "nats",
		DeploymentID: "deployment-a", NodeID: "nats-a",
	}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	wrongPurpose := identity
	wrongPurpose.Purpose = PurposeInternalServiceServer
	if _, err := ValidateIdentityCertificate(chain, request.PrivateKeyPEM, root.CertificatePEM, wrongPurpose, now); err == nil {
		t.Fatal("client certificate was accepted for a server identity")
	}
	if _, err := ValidateIdentityCertificate(chain, request.PrivateKeyPEM, root.CertificatePEM, identity, now.Add(leafLifetime+time.Hour)); err == nil {
		t.Fatal("expired service certificate was accepted")
	}
}

func TestValidateIntermediateBundleRejectsMismatchedKey(t *testing.T) {
	now := testNow()
	_, intermediateRequest, intermediateCertificate := makeTestHierarchy(t)
	other, err := GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	root, _, _ := makeTestHierarchy(t)
	chain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
	if _, _, err := ValidateIntermediateBundle(chain, other.PrivateKeyPEM, now); err == nil {
		t.Fatal("mismatched intermediate key was accepted")
	}
	_ = intermediateRequest
}

func TestIdentityRejectsUnsafeNamesAndUnsupportedRoles(t *testing.T) {
	tests := []Identity{
		{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"*.example.test"}},
		{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"Console.example.test"}},
		{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}, NodeID: "node-a"},
		{Purpose: PurposeInternalServiceServer, Service: "unknown", DeploymentID: "d1", NodeID: "n1", DNSNames: []string{"service.example.test"}},
		{Purpose: PurposeInternalServiceClient, Service: "nats", DeploymentID: "../bad", NodeID: "n1"},
		{Purpose: PurposeInternalServiceServer, Service: "nats-control", DeploymentID: "d1", NodeID: "n1", DNSNames: []string{"control.example.test"}},
		{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device-a", DNSNames: []string{"device.example.test"}},
	}
	for index, identity := range tests {
		if err := identity.Validate(); err == nil {
			t.Errorf("unsafe identity %d was accepted: %+v", index, identity)
		}
	}
}

func TestParseCSRRejectsTrailingData(t *testing.T) {
	identity := Identity{Purpose: PurposeBrowserHTTPS, Service: "master", DNSNames: []string{"console.example.test"}}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	input := append(append([]byte(nil), request.CSRPEM...), []byte("unexpected")...)
	if _, err := parseCSR(input); err == nil {
		t.Fatal("CSR trailing data was accepted")
	}
}

func TestEncryptOfflineRootKeyRoundTrip(t *testing.T) {
	root, err := GenerateRootCA(testNow())
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := EncryptOfflineRootKey(root.PrivateKeyPEM, "a-long-test-passphrase-for-age")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, root.PrivateKeyPEM) || bytes.Contains(encrypted, []byte("PRIVATE KEY")) {
		t.Fatal("encrypted export contains plaintext private-key material")
	}
	decrypted, err := DecryptOfflineRootKey(encrypted, "a-long-test-passphrase-for-age")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decrypted, root.PrivateKeyPEM) {
		t.Fatal("offline root key changed during export and import")
	}
	zeroBytes(decrypted)
	if _, err := DecryptOfflineRootKey(encrypted, "incorrect-passphrase"); err == nil {
		t.Fatal("incorrect passphrase was accepted")
	}
}

func TestEncryptOfflineRootKeyRejectsMalformedAndOversizedInput(t *testing.T) {
	if _, err := EncryptOfflineRootKey([]byte("not a private key"), "passphrase"); err == nil {
		t.Fatal("malformed root key was accepted")
	}
	if _, err := DecryptOfflineRootKey(bytes.Repeat([]byte("x"), OfflineRootExportMaxBytes+1), "passphrase"); err == nil {
		t.Fatal("oversized encrypted export was accepted")
	}
}

func TestRootCertificatePEMContainsOnlyCertificate(t *testing.T) {
	root, err := GenerateRootCA(testNow())
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(root.CertificatePEM)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatal("root public certificate PEM is malformed")
	}
	if bytes.Contains(root.CertificatePEM, []byte("PRIVATE KEY")) {
		t.Fatal("root public certificate contains private-key data")
	}
}

func TestSelfSignedBrowserCertificateValidation(t *testing.T) {
	now := testNow()
	identity := Identity{Purpose:PurposeBrowserHTTPS, Service:"master", DNSNames:[]string{"console.example.test"}}
	material, err := GenerateSelfSignedBrowserCertificate(identity, now)
	if err != nil { t.Fatal(err) }
	metadata, err := ValidateSelfSignedBrowserCertificate(material.CertificatePEM, material.PrivateKeyPEM, identity, now)
	if err != nil { t.Fatalf("valid self-signed HTTPS leaf rejected: %v", err) }
	if metadata.FingerprintSHA256 == "" || !metadata.NotAfter.After(now) {
		t.Fatalf("certificate metadata is incomplete: %+v", metadata)
	}
	wrong := identity
	wrong.DNSNames = []string{"other.example.test"}
	if _, err := ValidateSelfSignedBrowserCertificate(material.CertificatePEM, material.PrivateKeyPEM, wrong, now); err == nil {
		t.Fatal("self-signed HTTPS certificate accepted a mismatched server name")
	}
	if _, err := ValidateSelfSignedBrowserCertificate(material.CertificatePEM, material.PrivateKeyPEM, identity, now.Add(400*24*time.Hour)); err == nil {
		t.Fatal("expired self-signed HTTPS certificate was accepted")
	}
	if _, err := ValidateSelfSignedBrowserCertificate(material.CertificatePEM, material.PrivateKeyPEM, Identity{Purpose:PurposeEndpointDevice, Service:"agent", NodeID:"device-a"}, now); err == nil {
		t.Fatal("self-signed browser certificate was accepted for a non-browser identity")
	}
}

// TestAgentInternalServiceIdentityIsPurposeBound verifies approved Agent service identities are purpose-bound.
func TestAgentInternalServiceIdentityIsPurposeBound(t *testing.T) {
	identity := Identity{
		Purpose: PurposeInternalServiceServer, Service: "agent",
		DeploymentID: "deployment-01", NodeID: "api-01",
		DNSNames: []string{"agent.example.test"},
	}
	if err := identity.Validate(); err != nil {
		t.Fatalf("valid Agent API server identity rejected: %v", err)
	}
	if got := identity.uriSAN(); got != "spiffe://euryphos/deployment-01/api-01/agent" {
		t.Fatalf("Agent API identity URI = %q", got)
	}
	client := Identity{Purpose: PurposeInternalServiceClient, Service: "agent", DeploymentID: "deployment-01", NodeID: "api-01"}
	if err := client.Validate(); err != nil {
		t.Fatalf("valid Agent client identity rejected: %v", err)
	}
	invalid := identity
	invalid.Service = "arbitrary"
	if err := invalid.Validate(); err == nil {
		t.Fatal("unapproved internal service identity accepted")
	}
}

func TestNATSAuthResponderIdentityIsPurposeBound(t *testing.T) {
	identity := Identity{
		Purpose: PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: "deployment-01",
		NodeID: "master-01",
	}
	if err := identity.Validate(); err != nil {
		t.Fatalf("valid NATS auth responder identity rejected: %v", err)
	}
	if got := identity.uriSAN(); got != "spiffe://euryphos/deployment-01/master-01/nats-auth" {
		t.Fatalf("NATS auth responder URI = %q", got)
	}

	serverIdentity := identity
	serverIdentity.Purpose = PurposeInternalServiceServer
	serverIdentity.IPAddresses = []string{"127.0.0.1"}
	if err := serverIdentity.Validate(); err == nil {
		t.Fatal("NATS auth responder was accepted as a server identity")
	}
	invalid := identity
	invalid.Service = "arbitrary"
	if err := invalid.Validate(); err == nil {
		t.Fatal("unapproved NATS service identity accepted")
	}
}

// TestValidateEndpointDeviceCSRUsesServerAssignedDeviceIdentity prevents CSR identity substitution.
func TestValidateEndpointDeviceCSRUsesServerAssignedDeviceIdentity(t *testing.T) {
	identity := Identity{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device_123-abc"}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, identity.NodeID); err != nil {
		t.Fatalf("valid endpoint CSR was rejected: %v", err)
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, "different-device"); err == nil {
		t.Fatal("CSR for another device ID was accepted")
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, "../device"); err == nil {
		t.Fatal("invalid server-side device ID was accepted")
	}
	corrupted := append([]byte(nil), request.CSRPEM...)
	corrupted[len(corrupted)/2] ^= 1
	if err := ValidateEndpointDeviceCSR(corrupted, identity.NodeID); err == nil {
		t.Fatal("CSR with an invalid signature was accepted")
	}
}
