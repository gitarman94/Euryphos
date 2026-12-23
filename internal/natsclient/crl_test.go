package natsclient

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// Both clients must validate current material at construction and reread it
// on later handshakes. This tests new sessions, not established-session policy.
func TestNewTLSConfigFailsClosedForInvalidCRLAtEveryNATSCaller(t *testing.T) {
	for _, service := range []string{"master", "nats-auth"} {
		t.Run(service, func(t *testing.T) {
			material := makeClientMaterialForService(t, "deployment-01", "master-01", service)
			now := time.Now().UTC().Truncate(time.Second)
			broker := makeBrokerChainFromIssuer(t, "deployment-01", "nats-01", material.issuer, material.issuerKey, now)
			currentCRL := material.crl
			base := Config{
				DeploymentID: "deployment-01", NodeID: "master-01",
				ServerURL: "tls://192.0.2.10:4222", ServerName: "nats.example.test",
				BrokerIdentities:     []string{"spiffe://euryphos/deployment-01/nats-01/nats"},
				ClientCertificatePEM: material.certificate, ClientPrivateKeyPEM: material.privateKey,
				TrustedRootsPEM:        material.roots,
				ReadRevocationMaterial: func() ([]byte, []byte, error) { return material.issuer, currentCRL, nil },
			}
			// Exercise the default Master role as well as explicit nats-auth.
			if service != "master" {
				base.ClientService = service
			}
			config, err := NewTLSConfig(base)
			if err != nil {
				t.Fatal(err)
			}
			state := tls.ConnectionState{PeerCertificates: broker}
			if err := config.VerifyConnection(state); err != nil {
				t.Fatalf("valid %s identity and broker rejected: %v", service, err)
			}
			future, err := pki.CreateCertificateRevocationList(material.issuer, material.issuerKey, nil,
				big.NewInt(2), now.Add(10*time.Minute), now.Add(24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			block, _ := pem.Decode(material.crl)
			der := append([]byte(nil), block.Bytes...)
			der[len(der)-1] ^= 1
			invalid, err := x509.ParseRevocationList(der)
			if err != nil {
				t.Fatalf("signature fixture must remain parseable: %v", err)
			}
			issuerBlock, _ := pem.Decode(material.issuer)
			issuer, err := x509.ParseCertificate(issuerBlock.Bytes)
			if err != nil {
				t.Fatal(err)
			}
			if err := invalid.CheckSignatureFrom(issuer); err == nil {
				t.Fatal("signature fixture retained a valid signature")
			}
			for _, tc := range []struct {
				name string
				crl  []byte
			}{
				{"missing", nil}, {"future dated", future},
				{"invalid signature", pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der})},
			} {
				t.Run(tc.name, func(t *testing.T) {
					currentCRL = tc.crl
					if _, err := NewTLSConfig(base); err == nil {
						t.Fatalf("%s constructor accepted %s CRL", service, tc.name)
					}
					if err := config.VerifyConnection(state); err == nil {
						t.Fatalf("%s later handshake accepted %s CRL", service, tc.name)
					}
					currentCRL = material.crl
					if err := config.VerifyConnection(state); err != nil {
						t.Fatalf("valid CRL restoration rejected: %v", err)
					}
				})
			}
		})
	}
}
