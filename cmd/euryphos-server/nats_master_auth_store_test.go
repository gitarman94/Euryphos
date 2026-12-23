//go:build linux

package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestAuthenticateNATSMasterUsesProtectedCurrentCRL(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	storeRoot := filepath.Join(base, "pki")
	store, err := pki.NewProtectedStore(
		storeRoot,
		uint32(os.Getuid()),
		uint32(os.Getgid()),
		uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}

	root, err := pki.GenerateRootCA(now)
	if err != nil {
		t.Fatal(err)
	}
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil {
		t.Fatal(err)
	}
	intermediatePEM, err := pki.SignIntermediateCSR(
		root.CertificatePEM,
		root.PrivateKeyPEM,
		intermediateRequest.CSRPEM,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}
	chainPEM := append(append([]byte(nil), intermediatePEM...), root.CertificatePEM...)
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCAChain(chainPEM, intermediateRequest.PrivateKeyPEM, now); err != nil {
		t.Fatal(err)
	}

	identity := pki.Identity{
		Purpose:     pki.PurposeInternalServiceClient,
		Service:     "master",
		DeploymentID: "deployment-01",
		NodeID:      "master-01",
	}
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	masterCertificatePEM, err := pki.IssueServiceCertificate(
		intermediatePEM,
		intermediateRequest.PrivateKeyPEM,
		request.CSRPEM,
		identity,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}
	masterChainPEM := append(append([]byte(nil), masterCertificatePEM...), intermediatePEM...)
	if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCSR(identity, request.CSRPEM); err != nil {
		t.Fatal(err)
	}
	if err := store.StoreIdentityCertificate(identity, masterChainPEM); err != nil {
		t.Fatal(err)
	}

	initialCRL, err := pki.CreateCertificateRevocationList(
		intermediatePEM,
		intermediateRequest.PrivateKeyPEM,
		nil,
		big.NewInt(1),
		now.Add(-time.Minute),
		now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCertificateRevocationList(initialCRL, now); err != nil {
		t.Fatal(err)
	}

	manifest := deploymentManifest{
		SchemaVersion: 1,
		DeploymentID:  identity.DeploymentID,
		Profile:       "single-node",
		CreatedAt:     now.Format(time.RFC3339),
		UpdatedAt:     now.Format(time.RFC3339),
		MasterNodeID:  identity.NodeID,
		Nodes: []deploymentNode{
			{ID: identity.NodeID},
		},
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(base, "manifest.json")
	if err := os.WriteFile(manifestPath, manifestData, 0600); err != nil {
		t.Fatal(err)
	}

	loadCalls := 0
	server := &Server{
		deploymentManifestPath: manifestPath,
		natsAuthStoreLoader: func() (*pki.ProtectedStore, error) {
			loadCalls++
			return store, nil
		},
	}
	leaf := mustParseTestCertificate(t, masterCertificatePEM)
	issuer := mustParseTestCertificate(t, intermediatePEM)
	presentedChain := []*x509.Certificate{leaf, issuer}
	if err := server.authenticateNATSMaster(context.Background(), presentedChain); err != nil {
		t.Fatalf("production Master authenticator rejected the protected active identity: %v", err)
	}

	revokedCRL, err := pki.CreateCertificateRevocationList(
		intermediatePEM,
		intermediateRequest.PrivateKeyPEM,
		[]pki.RevokedCertificate{{
			SerialNumber:   leaf.SerialNumber,
			RevocationTime: now.Add(-time.Minute),
			ReasonCode:     1,
		}},
		big.NewInt(2),
		now.Add(-time.Minute),
		now.Add(24*time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreCertificateRevocationList(revokedCRL, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := server.authenticateNATSMaster(context.Background(), presentedChain); err == nil {
		t.Fatal("production Master authenticator accepted the revoked identity from the protected current CRL")
	}

	if err := os.Remove(filepath.Join(storeRoot, "trust", "intermediate.crl.pem")); err != nil {
		t.Fatal(err)
	}
	if err := server.authenticateNATSMaster(context.Background(), presentedChain); err == nil {
		t.Fatal("production Master authenticator accepted an identity when protected CRL material was missing")
	}
	if loadCalls != 3 {
		t.Fatalf("protected Master store loader called %d times, want 3", loadCalls)
	}
}
