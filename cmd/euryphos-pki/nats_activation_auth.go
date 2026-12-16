//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/gitarman94/euryphos/internal/natsauth"
	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

// natsActivationAuthResponder exists only while Setup verifies the first
// Master-to-NATS health round trip. It uses the dedicated nats-auth mTLS
// identity, and its JWT grants only the health-probe subject. Once the probe
// succeeds it closes before the broker is finalized as enabled.
type natsActivationAuthResponder struct {
	connection *nats.Conn
	subscription *nats.Subscription
	issuer nkeys.KeyPair
	encryptionKey nkeys.KeyPair
	mu sync.Mutex
	closed bool
	callbacks sync.WaitGroup
}

func startNATSActivationAuthResponder(serverIdentity pki.Identity, store *pki.ProtectedStore) (*natsActivationAuthResponder, error) {
	if store == nil { return nil, errors.New("protected PKI store is required for activation auth responder") }
	if serverIdentity.Service != "nats" || serverIdentity.Purpose != pki.PurposeInternalServiceServer {
		return nil, errors.New("activation auth responder requires the approved NATS server identity")
	}
	responderIdentity := pki.Identity{
		Purpose:pki.PurposeInternalServiceClient,
		Service:"nats-auth",
		DeploymentID:serverIdentity.DeploymentID,
		NodeID:serverIdentity.NodeID,
	}
	privateKey, err := store.ReadIdentityKey(responderIdentity)
	if err != nil { return nil, fmt.Errorf("read protected NATS auth responder key: %w",err) }
	defer zero(privateKey)
	certificate, err := store.ReadIdentityCertificate(responderIdentity)
	if err != nil { return nil, fmt.Errorf("read protected NATS auth responder certificate: %w",err) }
	trust, err := store.ReadTrustedRoots()
	if err != nil { return nil, fmt.Errorf("read NATS auth responder trust roots: %w",err) }
	readRevocationMaterial := func() ([]byte,[]byte,error) { return store.ReadCurrentRevocationMaterial() }
	tlsConfig, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID:serverIdentity.DeploymentID,
		NodeID:serverIdentity.NodeID,
		ClientService:"nats-auth",
		ServerURL:natsclient.DefaultServerURL,
		BrokerIdentities:[]string{"spiffe://euryphos/"+serverIdentity.DeploymentID+"/"+serverIdentity.NodeID+"/nats"},
		ClientCertificatePEM:certificate,
		ClientPrivateKeyPEM:privateKey,
		TrustedRootsPEM:trust,
		ReadRevocationMaterial:readRevocationMaterial,
	})
	if err != nil { return nil, fmt.Errorf("validate activation auth responder mTLS configuration: %w",err) }

	var connection *nats.Conn
	deadline := time.Now().Add(natsActivationTimeout)
	var connectErr error
	for {
		connection, connectErr = nats.Connect(
			natsclient.DefaultServerURL,
			nats.Secure(tlsConfig),
			nats.Timeout(2*time.Second),
			nats.MaxReconnects(0),
			nats.Name("Euryphos Setup activation auth responder"),
		)
		if connectErr == nil { break }
		if time.Now().After(deadline) { return nil, fmt.Errorf("connect dedicated nats-auth identity to local broker: %w",connectErr) }
		time.Sleep(250*time.Millisecond)
	}
	if !nkeys.IsValidPublicServerKey(connection.ConnectedServerId()) {
		connection.Close()
		return nil, errors.New("activation auth responder did not observe a valid NATS broker identity")
	}

	issuerSeed, err := store.ReadNATSAuthAccountSeed()
	if err != nil { connection.Close(); return nil, fmt.Errorf("read protected NATS auth-callout issuer seed: %w",err) }
	issuer, err := nkeys.FromSeed(issuerSeed)
	zero(issuerSeed)
	if err != nil { connection.Close(); return nil, fmt.Errorf("load protected NATS auth-callout issuer key: %w",err) }
	curveSeed, err := store.ReadNATSAuthCurveSeed()
	if err != nil { connection.Close(); issuer.Wipe(); return nil, fmt.Errorf("read protected NATS auth-callout XKey seed: %w",err) }
	encryptionKey, err := nkeys.FromSeed(curveSeed)
	zero(curveSeed)
	if err != nil { connection.Close(); issuer.Wipe(); return nil, fmt.Errorf("load protected NATS auth-callout XKey: %w",err) }

	masterIdentity := pki.Identity{
		Purpose:pki.PurposeInternalServiceClient,
		Service:"master",
		DeploymentID:serverIdentity.DeploymentID,
		NodeID:serverIdentity.NodeID,
	}
	masterAuthenticator := func(ctx context.Context, chain []*x509.Certificate) error {
		if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
			return errors.New("activation probe requires a complete TLS-verified Master certificate chain")
		}
		if err := ctx.Err(); err != nil { return err }
		installedChain, err := store.ReadIdentityCertificate(masterIdentity)
		if err != nil { return fmt.Errorf("read current protected Master certificate: %w",err) }
		leafBlock, rest := pem.Decode(installedChain)
		if leafBlock == nil || leafBlock.Type != "CERTIFICATE" {
			return errors.New("installed Master certificate chain is malformed")
		}
		if len(bytes.TrimSpace(rest)) == 0 {
			return errors.New("installed Master certificate chain is missing its direct issuer")
		}
		issuerBlock, trailing := pem.Decode(rest)
		if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" || len(bytes.TrimSpace(trailing)) != 0 {
			return errors.New("installed Master certificate chain has an invalid direct issuer or trailing data")
		}
		if !bytes.Equal(chain[0].Raw,leafBlock.Bytes) || !bytes.Equal(chain[1].Raw,issuerBlock.Bytes) {
			return errors.New("activation probe certificate is not the exact installed Master identity and direct issuer")
		}
		masterKey, err := store.ReadIdentityKey(masterIdentity)
		if err != nil { return fmt.Errorf("read protected Master private key: %w",err) }
		defer zero(masterKey)
		trustRoots, err := store.ReadTrustedRoots()
		if err != nil { return fmt.Errorf("read installed trusted CA roots: %w",err) }
		issuerPEM, crlPEM, err := store.ReadCurrentRevocationMaterial()
		if err != nil { return fmt.Errorf("read current Master CRL material: %w",err) }
		if _, _, err := pki.ValidateIdentityCertificateWithCRL(installedChain,masterKey,trustRoots,crlPEM,masterIdentity,time.Now().UTC()); err != nil {
			return fmt.Errorf("installed Master identity failed current CRL validation: %w",err)
		}
		leafPEM := pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:chain[0].Raw})
		if _, err := pki.ValidateCertificateRevocation(leafPEM,issuerPEM,crlPEM,time.Now().UTC()); err != nil {
			return fmt.Errorf("presented Master certificate failed current CRL validation: %w",err)
		}
		return ctx.Err()
	}
	authorizer, err := natsauth.New(natsauth.Config{
		Issuer:issuer,
		ExpectedServerID:connection.ConnectedServerId(),
		BootstrapAuthenticator:func(context.Context,string) error { return errors.New("bootstrap is not authorized during Setup activation") },
		DeviceAuthenticator:func(context.Context,[]*x509.Certificate)(string,error) { return "",errors.New("device authentication is not authorized during Setup activation") },
		MasterAuthenticator:masterAuthenticator,
		MasterHealthProbeOnly:true,
		EncryptionKey:encryptionKey,
		JWTLifetime:2*time.Minute,
	})
	if err != nil {
		connection.Close()
		issuer.Wipe()
		encryptionKey.Wipe()
		return nil, fmt.Errorf("initialize probe-only NATS authorization responder: %w",err)
	}

	responder := &natsActivationAuthResponder{connection:connection,issuer:issuer,encryptionKey:encryptionKey}
	subscription, err := connection.Subscribe(natsauth.AuthCalloutSubject,func(message *nats.Msg) {
		responder.mu.Lock()
		if responder.closed { responder.mu.Unlock(); return }
		responder.callbacks.Add(1)
		responder.mu.Unlock()
		defer responder.callbacks.Done()
		if message == nil || message.Reply == "" { return }
		ctx,cancel := context.WithTimeout(context.Background(),2*time.Second)
		defer cancel()
		response, err := authorizer.AuthorizeRequest(ctx,message.Data,message.Header.Get("Nats-Server-Xkey"))
		if err != nil {
			fmt.Fprintf(os.Stderr,"euryphos-pki: temporary NATS activation authorization rejected request: %v\n",err)
			return
		}
		if err := message.Respond([]byte(response)); err != nil {
			fmt.Fprintf(os.Stderr,"euryphos-pki: temporary NATS activation authorization response failed: %v\n",err)
		}
	})
	if err != nil {
		connection.Close()
		issuer.Wipe()
		encryptionKey.Wipe()
		return nil, fmt.Errorf("subscribe temporary NATS auth-callout responder: %w",err)
	}
	responder.subscription = subscription
	if err := connection.FlushTimeout(2*time.Second); err != nil {
		responder.Close()
		return nil, fmt.Errorf("confirm temporary NATS auth-callout subscription: %w",err)
	}
	return responder,nil
}

func (r *natsActivationAuthResponder) Close() {
	if r == nil { return }
	r.mu.Lock()
	if r.closed { r.mu.Unlock(); return }
	r.closed = true
	r.mu.Unlock()
	if r.subscription != nil { _ = r.subscription.Unsubscribe() }
	if r.connection != nil { r.connection.Close() }
	r.callbacks.Wait()
	if r.issuer != nil { r.issuer.Wipe() }
	if r.encryptionKey != nil { r.encryptionKey.Wipe() }
}
