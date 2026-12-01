package natsclient

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func makeClientMaterial(t *testing.T, deploymentID, nodeID string) ([]byte, []byte, []byte) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediateCertificate, err := pki.SignIntermediateCSR(
		root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := pki.IssueServiceCertificate(
		intermediateCertificate, intermediateRequest.PrivateKeyPEM,
		request.CSRPEM, identity, now,
	)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	return chain, request.PrivateKeyPEM, root.CertificatePEM
}

func TestNewTLSConfigValidatesMasterIdentityAndRequiresServerVerification(t *testing.T) {
	certificate, key, roots := makeClientMaterial(t, "deployment-01", "master-01")
	config, err := NewTLSConfig(Config{
		DeploymentID: "deployment-01",
		NodeID: "master-01",
		ClientCertificatePEM: certificate,
		ClientPrivateKeyPEM: key,
		TrustedRootsPEM: roots,
	})
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLS minimum = %d, want TLS 1.2", config.MinVersion)
	}
	if config.ServerName != "127.0.0.1" {
		t.Fatalf("TLS server name = %q, want 127.0.0.1", config.ServerName)
	}
	if config.RootCAs == nil || len(config.Certificates) != 1 {
		t.Fatal("TLS config is missing trusted roots or the Master client certificate")
	}
	if config.InsecureSkipVerify {
		t.Fatal("TLS config disabled server certificate verification")
	}
}

func TestNewTLSConfigRejectsMismatchedIdentityKeyAndTrust(t *testing.T) {
	certificate, key, roots := makeClientMaterial(t, "deployment-01", "master-01")
	cases := []struct {
		name string
		config Config
	}{
		{
			name: "wrong deployment",
			config: Config{DeploymentID: "deployment-02", NodeID: "master-01", ClientCertificatePEM: certificate, ClientPrivateKeyPEM: key, TrustedRootsPEM: roots},
		},
		{
			name: "wrong key",
			config: Config{DeploymentID: "deployment-01", NodeID: "master-01", ClientCertificatePEM: certificate, ClientPrivateKeyPEM: []byte("not a key"), TrustedRootsPEM: roots},
		},
		{
			name: "wrong trust",
			config: Config{DeploymentID: "deployment-01", NodeID: "master-01", ClientCertificatePEM: certificate, ClientPrivateKeyPEM: key, TrustedRootsPEM: []byte("not a CA")},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewTLSConfig(tc.config); err == nil {
				t.Fatal("invalid NATS client TLS material was accepted")
			}
		})
	}
}

func TestValidateEndpointIsLoopbackTLSOnly(t *testing.T) {
	for _, raw := range []string{
		"nats://127.0.0.1:4222",
		"tcp://127.0.0.1:4222",
		"tls://0.0.0.0:4222",
		"tls://192.0.2.10:4222",
		"tls://127.0.0.1",
		"tls://127.0.0.1:0",
		"tls://127.0.0.1:65536",
		"tls://user@127.0.0.1:4222",
		"tls://127.0.0.1:4222/path",
	} {
		if _, _, err := validateEndpoint(raw, DefaultServerName); err == nil {
			t.Errorf("unsafe NATS endpoint %q was accepted", raw)
		}
	}
	if _, _, err := validateEndpoint(DefaultServerURL, "localhost"); err == nil {
		t.Fatal("unexpected TLS server name was accepted")
	}
	if _, _, err := validateEndpoint(DefaultServerURL, DefaultServerName); err != nil {
		t.Fatalf("default loopback TLS endpoint rejected: %v", err)
	}
}
