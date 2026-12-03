package natsclient

import (
	"crypto/tls"
	"crypto/x509"
	"net/url"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func makeClientMaterial(t *testing.T, deploymentID, nodeID string) ([]byte, []byte, []byte) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose:pki.PurposeInternalServiceClient, Service:"master", DeploymentID:deploymentID, NodeID:nodeID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	return chain, request.PrivateKeyPEM, root.CertificatePEM
}

func makeBrokerMaterial(t *testing.T, deploymentID, nodeID string, notAfter time.Time, eku []x509.ExtKeyUsage) ([]*x509.Certificate, []byte) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now.Add(-time.Hour))
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose:pki.PurposeInternalServiceServer, Service:"nats", DeploymentID:deploymentID, NodeID:nodeID, DNSNames:[]string{"broker-node.internal.test"}}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	leafBlock, _ := pemDecodeCertificate(leafPEM)
	leaf, err := x509.ParseCertificate(leafBlock)
	if err != nil { t.Fatal(err) }
	leaf.NotAfter = notAfter
	if eku != nil { leaf.ExtKeyUsage = eku }
	// Re-signing the edited leaf is unnecessary for rejection tests; valid
	// certificate tests use the untouched, normally issued certificate.
	chain, err := pki.ParseCertificateChainForTest(append(append([]byte(nil), leafPEM...), intermediateCertificate...))
	_ = chain
	_ = err
	return []*x509.Certificate{leaf}, root.CertificatePEM
}

func pemDecodeCertificate(data []byte) ([]byte, error) {
	block, _ := pem.Decode(data)
	if block == nil { return nil, errors.New("missing certificate PEM") }
	return block.Bytes, nil
}

func TestNewTLSConfigUsesRoutingSNIAndMandatoryIdentityVerifier(t *testing.T) {
	certificate, key, roots := makeClientMaterial(t, "deployment-01", "master-01")
	brokerURI := "spiffe://euryphos/deployment-01/nats-01/nats"
	config, err := NewTLSConfig(Config{
		DeploymentID:"deployment-01", NodeID:"master-01",
		ServerURL:"tls://192.0.2.10:4222", ServerName:"nats.example.test",
		BrokerIdentities:[]string{brokerURI},
		ClientCertificatePEM:certificate, ClientPrivateKeyPEM:key, TrustedRootsPEM:roots,
	})
	if err != nil { t.Fatal(err) }
	if config.MinVersion != tls.VersionTLS12 { t.Fatalf("TLS minimum = %d, want TLS 1.2", config.MinVersion) }
	if config.ServerName != "nats.example.test" { t.Fatalf("TLS SNI = %q", config.ServerName) }
	if !config.InsecureSkipVerify { t.Fatal("custom SPIFFE verifier must suppress built-in DNS-name matching") }
	if config.VerifyConnection == nil { t.Fatal("mandatory broker identity verifier is missing") }
	if config.RootCAs == nil || len(config.Certificates) != 1 { t.Fatal("TLS config is missing trusted roots or Master client certificate") }
}

func TestVerifyBrokerCertificateRequiresExactProvisionedSPIFFEIdentity(t *testing.T) {
	chain, rootsPEM := makeValidBrokerChain(t, "deployment-01", "nats-01")
	roots, err := parseTrustBundle(rootsPEM)
	if err != nil { t.Fatal(err) }
	allowed := map[string]struct{}{"spiffe://euryphos/deployment-01/nats-01/nats":{}}
	if err := verifyBrokerCertificate(chain, roots, allowed, time.Now().UTC()); err != nil { t.Fatalf("valid broker certificate rejected: %v", err) }
	if err := verifyBrokerCertificate(chain, roots, map[string]struct{}{"spiffe://euryphos/deployment-01/nats-02/nats":{}}, time.Now().UTC()); err == nil {
		t.Fatal("broker outside explicit identity allowlist was accepted")
	}
}

func TestValidateBrokerIdentitiesRejectsWildcardDuplicateAndCrossDeployment(t *testing.T) {
	cases := [][]string{
		{"spiffe://euryphos/deployment-01/*/nats"},
		{"spiffe://euryphos/deployment-01/nats-01/nats", "spiffe://euryphos/deployment-01/nats-01/nats"},
		{"spiffe://euryphos/deployment-02/nats-01/nats"},
		{"spiffe://euryphos/deployment-01/nats-01/nats?x=1"},
	}
	for _, values := range cases {
		if err := validateBrokerIdentities("deployment-01", values); err == nil { t.Errorf("invalid allowlist accepted: %#v", values) }
	}
	if err := validateBrokerIdentities("deployment-01", []string{"spiffe://euryphos/deployment-01/nats-01/nats","spiffe://euryphos/deployment-01/nats-02/nats"}); err != nil {
		t.Fatalf("valid multi-node allowlist rejected: %v", err)
	}
}

func TestValidateEndpointSupportsPrivateRemoteNATSEndpoints(t *testing.T) {
	got, sni, err := validateEndpoint("tls://10.20.30.40:4222", "nats.internal.example")
	if err != nil { t.Fatal(err) }
	if got != "tls://10.20.30.40:4222" || sni != "nats.internal.example" { t.Fatalf("unexpected endpoint result %q %q", got, sni) }
	if _, _, err := validateEndpoint("nats://nats.internal.example:4222", "nats.internal.example"); err == nil { t.Fatal("plaintext NATS scheme accepted") }
	for _, raw := range []string{"tls://nats.example.test", "tls://user@nats.example.test:4222", "tls://nats.example.test:4222/path", "tls://nats.example.test:0", "tls://NATS.example.test:4222"} {
		if _, _, err := validateEndpoint(raw, ""); err == nil { t.Errorf("invalid endpoint %q accepted", raw) }
	}
}

func TestParseTrustBundleRejectsGarbage(t *testing.T) {
	_, _, roots := makeClientMaterial(t, "deployment-01", "master-01")
	if _, err := parseTrustBundle(append(append([]byte(nil), roots...), []byte("garbage")...)); err == nil { t.Fatal("garbage appended to trust bundle was accepted") }
	if _, err := parseTrustBundle([]byte("not a certificate")); err == nil { t.Fatal("invalid trust bundle accepted") }
}

func makeValidBrokerChain(t *testing.T, deploymentID, nodeID string) ([]*x509.Certificate, []byte) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now.Add(-time.Hour))
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose:pki.PurposeInternalServiceServer, Service:"nats", DeploymentID:deploymentID, NodeID:nodeID, DNSNames:[]string{"broker-node.internal.test"}}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	leafBlock, _ := pem.Decode(leafPEM)
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	intermediateBlock, _ := pem.Decode(intermediateCertificate)
	intermediate, err := x509.ParseCertificate(intermediateBlock.Bytes)
	if err != nil { t.Fatal(err) }
	return []*x509.Certificate{leaf, intermediate}, root.CertificatePEM
}

func TestEndpointURLRoundTrips(t *testing.T) {
	raw, _, err := validateEndpoint("tls://nats.example.test:4222", "")
	if err != nil { t.Fatal(err) }
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() != "nats.example.test" { t.Fatalf("endpoint did not round-trip: %q %v", raw, err) }
}
