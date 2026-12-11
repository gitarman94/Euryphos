package natsclient

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type natsClientTestMaterial struct {
	certificate []byte
	privateKey  []byte
	roots       []byte
	issuer      []byte
	issuerKey   []byte
	crl         []byte
}

func makeClientMaterial(t *testing.T, deploymentID, nodeID string) natsClientTestMaterial {
	return makeClientMaterialForService(t, deploymentID, nodeID, "master")
}

func makeClientMaterialForService(t *testing.T, deploymentID, nodeID, service string) natsClientTestMaterial {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now)
	if err != nil { t.Fatal(err) }
	identity := pki.Identity{Purpose:pki.PurposeInternalServiceClient, Service:service, DeploymentID:deploymentID, NodeID:nodeID}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateRequest.PrivateKeyPEM, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	crl, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM, nil,
		big.NewInt(1), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }
	return natsClientTestMaterial{
		certificate: chain, privateKey: request.PrivateKeyPEM,
		roots: root.CertificatePEM, issuer: intermediateCertificate,
		issuerKey: intermediateRequest.PrivateKeyPEM, crl: crl,
	}
}

func makeBrokerChainFromIssuer(t *testing.T, deploymentID, nodeID string, issuerPEM, issuerKey []byte, now time.Time) []*x509.Certificate {
	t.Helper()
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "nats",
		DeploymentID: deploymentID, NodeID: nodeID,
		DNSNames: []string{"nats.example.test"},
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(issuerPEM, issuerKey, request.CSRPEM, identity, now)
	if err != nil { t.Fatal(err) }
	leafBlock, _ := pem.Decode(leafPEM)
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	issuerBlock, _ := pem.Decode(issuerPEM)
	issuer, err := x509.ParseCertificate(issuerBlock.Bytes)
	if err != nil { t.Fatal(err) }
	return []*x509.Certificate{leaf, issuer}
}

func TestNewTLSConfigUsesRoutingSNIAndMandatoryIdentityVerifier(t *testing.T) {
	material := makeClientMaterial(t, "deployment-01", "master-01")
	brokerURI := "spiffe://euryphos/deployment-01/nats-01/nats"
	config, err := NewTLSConfig(Config{
		DeploymentID:"deployment-01", NodeID:"master-01",
		ServerURL:"tls://192.0.2.10:4222", ServerName:"nats.example.test",
		BrokerIdentities:[]string{brokerURI},
		ClientCertificatePEM:material.certificate, ClientPrivateKeyPEM:material.privateKey, TrustedRootsPEM:material.roots,
		ReadRevocationMaterial: func() ([]byte, []byte, error) { return material.issuer, material.crl, nil },
	})
	if err != nil { t.Fatal(err) }
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 {
		t.Fatalf("TLS range = %d..%d, want TLS 1.3 only", config.MinVersion, config.MaxVersion)
	}
	if len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.SecP384r1MLKEM1024 {
		t.Fatalf("TLS key-exchange groups = %v, want only P-384 + ML-KEM-1024", config.CurvePreferences)
	}
	if config.ServerName != "nats.example.test" { t.Fatalf("TLS SNI = %q", config.ServerName) }
	if config.InsecureSkipVerify { t.Fatal("private Master-to-NATS TLS must retain standard certificate verification") }
	if config.VerifyConnection == nil { t.Fatal("mandatory broker identity and CRL verifier is missing") }
	if config.RootCAs == nil || len(config.Certificates) != 1 { t.Fatal("TLS config is missing trusted roots or Master client certificate") }
}

func TestNewTLSConfigSupportsDedicatedNATSAuthResponderIdentity(t *testing.T) {
	material := makeClientMaterialForService(t, "deployment-01", "master-01", "nats-auth")
	brokerURI := "spiffe://euryphos/deployment-01/nats-01/nats"
	clientConfig := Config{
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		ClientService: "nats-auth",
		ServerURL: "tls://192.0.2.10:4222",
		ServerName: "nats.example.test",
		BrokerIdentities: []string{brokerURI},
		ClientCertificatePEM: material.certificate,
		ClientPrivateKeyPEM: material.privateKey,
		TrustedRootsPEM: material.roots,
		ReadRevocationMaterial: func() ([]byte, []byte, error) { return material.issuer, material.crl, nil },
	}
	tlsConfig, err := NewTLSConfig(clientConfig)
	if err != nil {
		t.Fatalf("valid dedicated NATS auth responder identity rejected: %v", err)
	}
	if len(tlsConfig.Certificates) != 1 {
		t.Fatal("NATS auth responder TLS configuration omitted its client certificate")
	}

	masterMaterial := makeClientMaterial(t, "deployment-01", "master-01")
	clientConfig.ClientCertificatePEM = masterMaterial.certificate
	clientConfig.ClientPrivateKeyPEM = masterMaterial.privateKey
	clientConfig.TrustedRootsPEM = masterMaterial.roots
	clientConfig.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return masterMaterial.issuer, masterMaterial.crl, nil
	}
	if _, err := NewTLSConfig(clientConfig); err == nil {
		t.Fatal("Master application certificate was accepted as the separate auth responder identity")
	}
	clientConfig.ClientService = "unexpected"
	if _, err := NewTLSConfig(clientConfig); err == nil {
		t.Fatal("unsupported NATS client service identity was accepted")
	}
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
	// The callback additionally enforces SPIFFE identity after standard TLS
	// verification has validated the chain, EKU and configured DNS/IP name.
	if err := verifyBrokerCertificate(chain, roots, allowed, time.Now().UTC().Add(366*24*time.Hour)); err == nil {
		t.Fatal("expired broker certificate was accepted")
	}
	wrongEKU := append([]*x509.Certificate(nil), chain...)
	leafCopy := *wrongEKU[0]
	leafCopy.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	wrongEKU[0] = &leafCopy
	if err := verifyBrokerCertificate(wrongEKU, roots, allowed, time.Now().UTC()); err == nil {
		t.Fatal("broker certificate with client-only EKU was accepted")
	}
	extraURI := append([]*x509.Certificate(nil), chain...)
	uriCopy := *extraURI[0]
	extra, _ := url.Parse("spiffe://euryphos/deployment-01/nats-02/nats")
	uriCopy.URIs = append(append([]*url.URL(nil), uriCopy.URIs...), extra)
	extraURI[0] = &uriCopy
	if err := verifyBrokerCertificate(extraURI, roots, allowed, time.Now().UTC()); err == nil {
		t.Fatal("broker certificate with multiple URI SANs was accepted")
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
	material := makeClientMaterial(t, "deployment-01", "master-01")
	if _, err := parseTrustBundle(append(append([]byte(nil), material.roots...), []byte("garbage")...)); err == nil { t.Fatal("garbage appended to trust bundle was accepted") }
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

func TestNewTLSConfigRequiresCurrentCRLAndRejectsRevokedMasterIdentity(t *testing.T) {
	material := makeClientMaterial(t, "deployment-01", "master-01")
	base := Config{
		DeploymentID: "deployment-01", NodeID: "master-01",
		ServerURL: "tls://192.0.2.10:4222", ServerName: "nats.example.test",
		BrokerIdentities: []string{"spiffe://euryphos/deployment-01/nats-01/nats"},
		ClientCertificatePEM: material.certificate,
		ClientPrivateKeyPEM: material.privateKey,
		TrustedRootsPEM: material.roots,
	}
	if _, err := NewTLSConfig(base); err == nil {
		t.Fatal("Master NATS TLS config accepted a missing CRL reader")
	}

	base.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return material.issuer, []byte("not a CRL"), nil
	}
	if _, err := NewTLSConfig(base); err == nil {
		t.Fatal("Master NATS TLS config accepted a malformed CRL")
	}

	now := time.Now().UTC()
	staleCRL, err := pki.CreateCertificateRevocationList(
		material.issuer, material.issuerKey, nil, big.NewInt(2),
		now.Add(-2*time.Minute), now.Add(-time.Minute),
	)
	if err != nil { t.Fatal(err) }
	base.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return material.issuer, staleCRL, nil
	}
	if _, err := NewTLSConfig(base); err == nil {
		t.Fatal("Master NATS TLS config accepted a stale CRL")
	}

	leafBlock, _ := pem.Decode(material.certificate)
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	revokedCRL, err := pki.CreateCertificateRevocationList(
		material.issuer, material.issuerKey,
		[]pki.RevokedCertificate{{SerialNumber: leaf.SerialNumber, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}},
		big.NewInt(3), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }
	base.ReadRevocationMaterial = func() ([]byte, []byte, error) {
		return material.issuer, revokedCRL, nil
	}
	if _, err := NewTLSConfig(base); err == nil {
		t.Fatal("revoked Master NATS client certificate was accepted")
	}
}

func TestNewTLSConfigRechecksBrokerCRLOnEveryHandshake(t *testing.T) {
	material := makeClientMaterial(t, "deployment-01", "master-01")
	now := time.Now().UTC().Truncate(time.Second)
	chain := makeBrokerChainFromIssuer(t, "deployment-01", "nats-01", material.issuer, material.issuerKey, now)
	currentCRL := append([]byte(nil), material.crl...)
	config, err := NewTLSConfig(Config{
		DeploymentID: "deployment-01", NodeID: "master-01",
		ServerURL: "tls://192.0.2.10:4222", ServerName: "nats.example.test",
		BrokerIdentities: []string{"spiffe://euryphos/deployment-01/nats-01/nats"},
		ClientCertificatePEM: material.certificate,
		ClientPrivateKeyPEM: material.privateKey,
		TrustedRootsPEM: material.roots,
		ReadRevocationMaterial: func() ([]byte, []byte, error) {
			return material.issuer, currentCRL, nil
		},
	})
	if err != nil { t.Fatal(err) }
	state := tls.ConnectionState{PeerCertificates: chain}
	if err := config.VerifyConnection(state); err != nil {
		t.Fatalf("valid broker certificate and CRL rejected: %v", err)
	}

	revokedCRL, err := pki.CreateCertificateRevocationList(
		material.issuer, material.issuerKey,
		[]pki.RevokedCertificate{{SerialNumber: chain[0].SerialNumber, RevocationTime: now.Add(-time.Minute), ReasonCode: 1}},
		big.NewInt(2), now.Add(-time.Minute), now.Add(24*time.Hour),
	)
	if err != nil { t.Fatal(err) }
	currentCRL = revokedCRL
	if err := config.VerifyConnection(state); err == nil {
		t.Fatal("broker certificate revoked after TLS config creation was accepted on a later handshake")
	}

	other := makeClientMaterial(t, "deployment-02", "master-02")
	currentCRL = other.crl
	if err := config.VerifyConnection(state); err == nil {
		t.Fatal("CRL issued by a different intermediate was accepted")
	}
}



// TestNewTLSConfigFailsClosedForInvalidCRLAtEveryNATSCaller proves that both
// the operational Master and the dedicated auth responder re-read protected
// revocation material on each TLS handshake and reject missing, future-dated
// and signature-invalid lists.
func TestNewTLSConfigFailsClosedForInvalidCRLAtEveryNATSCaller(t *testing.T) {
	for _, service := range []string{"master", "nats-auth"} {
		t.Run(service, func(t *testing.T) {
			material := makeClientMaterialForService(t, "deployment-01", "master-01", service)
			now := time.Now().UTC().Truncate(time.Second)
			brokerChain := makeBrokerChainFromIssuer(
				t, "deployment-01", "nats-01", material.issuer, material.issuerKey, now,
			)
			currentCRL := append([]byte(nil), material.crl...)
			clientService := ""
			if service != "master" {
				clientService = service
			}
			tlsConfig, err := NewTLSConfig(Config{
				DeploymentID: "deployment-01",
				NodeID: "master-01",
				ClientService: clientService,
				ServerURL: "tls://192.0.2.10:4222",
				ServerName: "nats.example.test",
				BrokerIdentities: []string{"spiffe://euryphos/deployment-01/nats-01/nats"},
				ClientCertificatePEM: material.certificate,
				ClientPrivateKeyPEM: material.privateKey,
				TrustedRootsPEM: material.roots,
				ReadRevocationMaterial: func() ([]byte, []byte, error) {
					return material.issuer, currentCRL, nil
				},
			})
			if err != nil {
				t.Fatalf("construct %s NATS TLS config with valid CRL: %v", service, err)
			}
			state := tls.ConnectionState{PeerCertificates: brokerChain}
			if err := tlsConfig.VerifyConnection(state); err != nil {
				t.Fatalf("valid %s NATS TLS identity and CRL were rejected: %v", service, err)
			}

			futureCRL, err := pki.CreateCertificateRevocationList(
				material.issuer, material.issuerKey, nil, big.NewInt(2),
				now.Add(10*time.Minute), now.Add(24*time.Hour),
			)
			if err != nil {
				t.Fatal(err)
			}
			invalidSignatureCRL := tamperNATSClientCRLSignature(t, material.crl)
			cases := []struct {
				name string
				crl []byte
			}{
				{name: "missing", crl: nil},
				{name: "future dated", crl: futureCRL},
				{name: "invalid signature", crl: invalidSignatureCRL},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					currentCRL = tc.crl
					if err := tlsConfig.VerifyConnection(state); err == nil {
						t.Fatalf("%s NATS TLS accepted %s CRL material", service, tc.name)
					}
				})
			}
		})
	}
}

func tamperNATSClientCRLSignature(t *testing.T, crlPEM []byte) []byte {
	t.Helper()
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(block.Bytes) == 0 || len(rest) != 0 {
		t.Fatal("test CRL PEM is not a single X509 CRL block")
	}
	der := append([]byte(nil), block.Bytes...)
	der[len(der)-1] ^= 0x01
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})
}
