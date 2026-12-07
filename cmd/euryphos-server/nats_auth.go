package main

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"os/user"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/natsauth"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
)

func loadNATSAuthCalloutIssuer() (nkeys.KeyPair, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for NATS authorization: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(
		pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID),
	)
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for NATS authorization: %w", err)
	}
	seed, err := store.ReadNATSAuthAccountSeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout account seed: %w", err)
	}
	defer func() {
		for i := range seed {
			seed[i] = 0
		}
	}()
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("load NATS auth-callout account signing key: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout key is not a valid account key")
	}
	return keyPair, nil
}

func (s *Server) startNATSAuthCallout() error {
	if s == nil || s.natsConn == nil {
		return errors.New("Master NATS connection is required for the authorization callout")
	}
	issuer, err := loadNATSAuthCalloutIssuer()
	if err != nil {
		return err
	}

	expectedServerID := s.natsConn.ConnectedServerId()
	if !nkeys.IsValidPublicServerKey(expectedServerID) {
		issuer.Wipe()
		return errors.New("connected NATS broker did not expose a valid server identity")
	}
	authorizer, err := natsauth.New(natsauth.Config{
		Issuer: issuer,
		ExpectedServerID: expectedServerID,
		JWTLifetime: 10 * time.Minute,
		BootstrapAuthenticator: func(ctx context.Context, token string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.agentBootstrapTokenHash == "" ||
				!constantHashMatch(s.agentBootstrapTokenHash, token) {
				return errors.New("bootstrap credential is not valid")
			}
			return nil
		},
		DeviceAuthenticator: s.authenticateNATSDevice,
	})
	if err != nil {
		issuer.Wipe()
		return fmt.Errorf("initialize NATS device authorization: %w", err)
	}
	s.natsAuthIssuerKey = issuer

	subscription, err := s.natsConn.Subscribe(natsauth.AuthCalloutSubject, func(message *nats.Msg) {
		s.natsAuthCalloutMu.Lock()
		if s.natsAuthCalloutClosed {
			s.natsAuthCalloutMu.Unlock()
			return
		}
		s.natsAuthCalloutWG.Add(1)
		s.natsAuthCalloutMu.Unlock()
		defer s.natsAuthCalloutWG.Done()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		response, authErr := authorizer.AuthorizeRequest(ctx, message.Data)
		if authErr != nil {
			// Do not log credentials, JWT contents, or certificate material.
			log.Printf("NATS authorization request rejected: %v", authErr)
			return
		}
		if err := message.Respond([]byte(response)); err != nil {
			log.Printf("NATS authorization response could not be delivered: %v", err)
		}
	})
	if err != nil {
		issuer.Wipe()
		s.natsAuthIssuerKey = nil
		return fmt.Errorf("subscribe to NATS authorization callouts: %w", err)
	}
	if err := s.natsConn.FlushTimeout(2 * time.Second); err != nil {
		_ = subscription.Unsubscribe()
		issuer.Wipe()
		s.natsAuthIssuerKey = nil
		return fmt.Errorf("activate NATS authorization callout subscription: %w", err)
	}
	s.natsAuthSubscription = subscription
	return nil
}

func (s *Server) stopNATSAuthCallout() {
	if s == nil {
		return
	}
	// Stop new callback work before waiting. A callback already in flight has
	// incremented the WaitGroup while holding this same mutex.
	s.natsAuthCalloutMu.Lock()
	s.natsAuthCalloutClosed = true
	subscription := s.natsAuthSubscription
	s.natsAuthSubscription = nil
	s.natsAuthCalloutMu.Unlock()

	if subscription != nil {
		if err := subscription.Drain(); err != nil {
			log.Printf("NATS authorization subscription drain failed: %v", err)
			_ = subscription.Unsubscribe()
		}
	}
	s.natsAuthCalloutWG.Wait()
	if s.natsConn != nil {
		s.natsConn.Close()
	}
	if s.natsAuthIssuerKey != nil {
		_ = s.natsAuthIssuerKey.Wipe()
		s.natsAuthIssuerKey = nil
	}
}

func (s *Server) authenticateNATSDevice(ctx context.Context, chain []*x509.Certificate) (string, error) {
	if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
		return "", errors.New("verified endpoint-device certificate chain is incomplete")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
	if err != nil {
		return "", fmt.Errorf("load current endpoint-device issuer and CRL: %w", err)
	}
	installedIssuer, err := parseSingleCertificate(issuerPEM)
	if err != nil {
		return "", fmt.Errorf("parse installed endpoint-device issuer: %w", err)
	}
	if !bytes.Equal(installedIssuer.Raw, chain[1].Raw) {
		return "", errors.New("endpoint-device certificate chain does not use the currently installed issuer")
	}

	leaf := chain[0]
	deviceID, err := endpointDeviceIDFromCertificate(leaf)
	if err != nil {
		return "", err
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
		return "", fmt.Errorf("endpoint-device certificate failed current CRL validation: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.validateDeviceMTLSRecordContext(ctx, deviceID, leaf); err != nil {
		return "", fmt.Errorf("endpoint-device certificate is not an active canonical device identity: %w", err)
	}
	return deviceID, nil
}
