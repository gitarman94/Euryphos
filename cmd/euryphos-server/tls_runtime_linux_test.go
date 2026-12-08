//go:build linux

package main

import (
	"crypto/x509"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestLoadBrowserTLSConfigFromProtectedStore(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())

	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	store, err := pki.NewProtectedStore(
		root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StoreMasterKey(fixture.keyPEM); err != nil {
		t.Fatalf("store Master browser key: %v", err)
	}
	if err := store.StoreMasterCertificate(fixture.certPEM); err != nil {
		t.Fatalf("store Master browser certificate: %v", err)
	}
	if err := store.StoreTrustedRoots(fixture.rootPEM, fixture.now); err != nil {
		t.Fatalf("store trusted roots: %v", err)
	}

	config, err := loadBrowserTLSConfigFromStore(store, "console.example.test", fixture.now)
	if err != nil {
		t.Fatalf("load browser TLS config from protected store: %v", err)
	}
	if len(config.Certificates) != 1 || config.Certificates[0].Leaf == nil {
		t.Fatal("protected-store certificate was not loaded into TLS config")
	}
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 {
		t.Fatalf("browser TLS version range=%d-%d, want TLS 1.3 only", config.MinVersion, config.MaxVersion)
	}
	if len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("browser TLS key exchanges=%v, want only X25519MLKEM768", config.CurvePreferences)
	}
}

func TestLoadBrowserTLSConfigFromProtectedStoreAcceptsSelfSignedLeafWithoutCA(t *testing.T) {
	now := time.Now().UTC()
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS,Service:"master",DNSNames:[]string{"console.example.test"}}
	material, err := pki.GenerateSelfSignedBrowserCertificate(identity,now)
	if err != nil { t.Fatal(err) }
	base := t.TempDir()
	if err := os.Chmod(base,0700); err != nil { t.Fatal(err) }
	store, err := pki.NewProtectedStore(filepath.Join(base,"pki"),uint32(os.Getuid()),uint32(os.Getgid()),uint32(os.Getgid()))
	if err != nil { t.Fatal(err) }
	if err := store.StoreMasterKey(material.PrivateKeyPEM); err != nil { t.Fatal(err) }
	if err := store.StoreMasterCertificate(material.CertificatePEM); err != nil { t.Fatal(err) }
	config, err := loadBrowserTLSConfigFromStore(store,"console.example.test",now)
	if err != nil { t.Fatalf("standalone self-signed HTTPS leaf was not accepted: %v",err) }
	if config.ClientAuth != tls.NoClientCert { t.Fatalf("browser HTTPS ClientAuth=%v, want NoClientCert",config.ClientAuth) }
}

func TestLoadBrowserTLSConfigFromProtectedStoreAcceptsSelfSignedLeafWithInternalRoots(t *testing.T) {
	now := time.Now().UTC()
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS,Service:"master",DNSNames:[]string{"console.example.test"}}
	material, err := pki.GenerateSelfSignedBrowserCertificate(identity,now)
	if err != nil { t.Fatal(err) }
	root, err := pki.GenerateRootCA(now)
	if err != nil { t.Fatal(err) }
	defer wipeTLSMaterial(root.PrivateKeyPEM)
	base := t.TempDir()
	if err := os.Chmod(base,0700); err != nil { t.Fatal(err) }
	store, err := pki.NewProtectedStore(filepath.Join(base,"pki"),uint32(os.Getuid()),uint32(os.Getgid()),uint32(os.Getgid()))
	if err != nil { t.Fatal(err) }
	if err := store.StoreMasterKey(material.PrivateKeyPEM); err != nil { t.Fatal(err) }
	if err := store.StoreMasterCertificate(material.CertificatePEM); err != nil { t.Fatal(err) }
	if err := store.StoreTrustedRoots(root.CertificatePEM,now); err != nil { t.Fatal(err) }
	config, err := loadBrowserTLSConfigFromStore(store,"console.example.test",now)
	if err != nil { t.Fatalf("self-signed HTTPS leaf rejected when unrelated internal CA roots exist: %v",err) }
	if len(config.Certificates)!=1 || config.Certificates[0].Leaf==nil { t.Fatal("self-signed browser leaf missing from TLS config") }
}

func TestLoadBrowserTLSConfigFromProtectedStoreRejectsMissingCertificate(t *testing.T) {
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "pki")
	store, err := pki.NewProtectedStore(
		root, uint32(os.Getuid()), uint32(os.Getgid()), uint32(os.Getgid()),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadBrowserTLSConfigFromStore(store, "console.example.test", fixtureDefaultNotBefore()); err == nil {
		t.Fatal("missing Master browser certificate material was accepted")
	}
}

func TestLoadBrowserTLSConfigRequiresCRLForEuryphosIssuedIdentity(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	if _, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", fixture.now); err == nil {
		t.Fatal("Euryphos-issued browser certificate was accepted without a CRL")
	}
	chain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	block, _ := pem.Decode(chain)
	if block == nil { t.Fatal("installed CA chain has no intermediate certificate") }
	issuer := pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:block.Bytes})
	current, err := pki.CreateCertificateRevocationList(issuer, fixture.intermediateKey, nil,
		big.NewInt(1), fixture.now.Add(-time.Minute), fixture.now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(current, fixture.now); err != nil { t.Fatal(err) }
	if _, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", fixture.now); err != nil {
		t.Fatalf("browser TLS rejected with a current non-revoking CRL: %v", err)
	}
	browserChain, err := fixture.store.ReadMasterCertificate()
	if err != nil { t.Fatal(err) }
	leafBlock, _ := pem.Decode(browserChain)
	if leafBlock == nil { t.Fatal("browser chain has no leaf certificate") }
	leaf, err := x509.ParseCertificate(leafBlock.Bytes)
	if err != nil { t.Fatal(err) }
	revoked, err := pki.CreateCertificateRevocationList(issuer, fixture.intermediateKey,
		[]pki.RevokedCertificate{{SerialNumber:leaf.SerialNumber,RevocationTime:fixture.now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(3), fixture.now.Add(-time.Minute), fixture.now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(revoked, fixture.now); err != nil { t.Fatal(err) }
	if _, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", fixture.now); err == nil {
		t.Fatal("revoked Euryphos-issued browser certificate was accepted")
	}
	stale, err := pki.CreateCertificateRevocationList(issuer, fixture.intermediateKey, nil,
		big.NewInt(4), fixture.now.Add(-time.Minute), fixture.now.Add(time.Minute))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(stale, fixture.now); err != nil { t.Fatal(err) }
	if _, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", fixture.now.Add(2*time.Minute)); err == nil {
		t.Fatal("Euryphos-issued browser certificate was accepted with a stale CRL")
	}
}

func TestBrowserTLSHandshakeRechecksProtectedCRL(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	now := time.Now().UTC()
	caChain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	issuer, err := parseFirstCertificate(caChain)
	if err != nil { t.Fatal(err) }
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:issuer.Raw})
	currentCRL, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey, nil,
		big.NewInt(20), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(currentCRL, now); err != nil { t.Fatal(err) }

	serverTLS, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", now)
	if err != nil { t.Fatalf("load initial browser TLS config: %v", err) }
	if serverTLS.GetConfigForClient == nil {
		t.Fatal("browser TLS config does not refresh the protected CRL on new handshakes")
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = serverTLS
	server.StartTLS()
	defer server.Close()

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(fixture.rootPEM) { t.Fatal("test root could not be loaded") }
	transport := &http.Transport{TLSClientConfig:&tls.Config{
		RootCAs:roots, ServerName:"console.example.test", MinVersion:tls.VersionTLS13,
	}, DisableKeepAlives:true}
	client := &http.Client{Transport:transport, Timeout:5*time.Second}
	defer transport.CloseIdleConnections()
	response, err := client.Get(server.URL)
	if err != nil { t.Fatalf("initial browser TLS handshake failed: %v",err) }
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent { t.Fatalf("initial status=%d, want 204",response.StatusCode) }

	browserChain, err := fixture.store.ReadMasterCertificate()
	if err != nil { t.Fatal(err) }
	browserLeaf, err := parseFirstCertificate(browserChain)
	if err != nil { t.Fatal(err) }
	revokedCRL, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey,
		[]pki.RevokedCertificate{{SerialNumber:browserLeaf.SerialNumber,RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(21), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(revokedCRL, now); err != nil { t.Fatal(err) }

	if response, err := client.Get(server.URL); err == nil {
		if response != nil { _ = response.Body.Close() }
		t.Fatal("new browser TLS handshake continued presenting a certificate revoked by the current CRL")
	}
}

func TestLoadBrowserTLSConfigKeepsCustomerPKIIndependentOfInternalCRL(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	base := t.TempDir()
	if err := os.Chmod(base,0700); err != nil { t.Fatal(err) }
	store,err:=pki.NewProtectedStore(filepath.Join(base,"pki"),uint32(os.Getuid()),uint32(os.Getgid()),uint32(os.Getgid()))
	if err!=nil { t.Fatal(err) }
	if err:=store.StoreMasterKey(fixture.keyPEM); err!=nil { t.Fatal(err) }
	if err:=store.StoreMasterCertificate(fixture.certPEM); err!=nil { t.Fatal(err) }
	if err:=store.StoreTrustedRoots(fixture.rootPEM,fixture.now); err!=nil { t.Fatal(err) }
	if _,err:=loadBrowserTLSConfigFromStore(store,"console.example.test",fixture.now); err!=nil {
		t.Fatalf("customer-PKI browser identity was incorrectly made dependent on the internal CRL: %v",err)
	}
}

func TestLoadAgentAPIMTLSConfigRequiresDedicatedIdentityAndCurrentCRL(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "agent",
		DeploymentID: "dep-test", NodeID: "api",
		DNSNames: []string{"agent.example.test"},
	}
	if _, err := loadAgentAPIMTLSConfigFromStore(fixture.store, identity, fixture.now); err == nil {
		t.Fatal("Agent API TLS identity was accepted without a current CRL")
	}
	caChain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	issuer, err := parseFirstCertificate(caChain)
	if err != nil { t.Fatal(err) }
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	crl, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey, nil,
		big.NewInt(1), fixture.now.Add(-time.Minute), fixture.now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(crl, fixture.now); err != nil { t.Fatal(err) }

	config, err := loadAgentAPIMTLSConfigFromStore(fixture.store, identity, fixture.now)
	if err != nil { t.Fatalf("valid Agent API mTLS identity was rejected: %v", err) }
	if config.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("Agent API ClientAuth=%v, want RequireAndVerifyClientCert", config.ClientAuth)
	}
	if config.ClientCAs == nil {
		t.Fatal("Agent API TLS config has no client CA pool")
	}
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 {
		t.Fatalf("Agent API TLS version range=%d-%d, want TLS 1.3 only", config.MinVersion, config.MaxVersion)
	}
	if len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.SecP384r1MLKEM1024 {
		t.Fatalf("Agent API key exchanges=%v, want only SecP384r1MLKEM1024", config.CurvePreferences)
	}
	if len(config.Certificates) != 1 {
		t.Fatalf("Agent API server certificate count=%d, want 1", len(config.Certificates))
	}
	if _, err := loadAgentAPIMTLSConfigFromStore(fixture.store, pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "master",
		DeploymentID: "dep-test", NodeID: "api", DNSNames: []string{"agent.example.test"},
	}, fixture.now); err == nil {
		t.Fatal("browser/master identity was accepted for the Agent API listener")
	}
}

func TestLoadBrowserTLSConfigDoesNotRequireEndpointClientCertificate(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	caChain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	issuer, err := parseFirstCertificate(caChain)
	if err != nil { t.Fatal(err) }
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	crl, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey, nil,
		big.NewInt(1), fixture.now.Add(-time.Minute), fixture.now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(crl, fixture.now); err != nil { t.Fatal(err) }
	config, err := loadBrowserTLSConfigFromStore(fixture.store, "console.example.test", fixture.now)
	if err != nil { t.Fatal(err) }
	if config.ClientAuth != tls.NoClientCert {
		t.Fatalf("browser listener ClientAuth=%v, want NoClientCert", config.ClientAuth)
	}
}
func TestAgentAPIMTLSHandshakeRequiresDeviceCertificate(t *testing.T) {
	fixture := newMaintenancePKIFixture(t)
	now := time.Now().UTC()
	caChain, err := fixture.store.ReadCAChain()
	if err != nil { t.Fatal(err) }
	issuer, err := parseFirstCertificate(caChain)
	if err != nil { t.Fatal(err) }
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	crl, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey, nil,
		big.NewInt(10), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(crl, now); err != nil { t.Fatal(err) }

	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "agent",
		DeploymentID: "dep-test", NodeID: "api", DNSNames: []string{"agent.example.test"},
	}
	serverTLS, err := loadAgentAPIMTLSConfigFromStore(fixture.store, identity, now)
	if err != nil { t.Fatalf("load Agent API mTLS config: %v", err) }
	httpsServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	httpsServer.TLS = serverTLS
	httpsServer.StartTLS()
	defer httpsServer.Close()

	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(fixture.rootPEM) { t.Fatal("test root certificate could not be added") }
	withoutCertificate := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: roots, ServerName: "agent.example.test", MinVersion: tls.VersionTLS12,
	}}}
	if response, err := withoutCertificate.Get(httpsServer.URL); err == nil {
		if response != nil { _ = response.Body.Close() }
		t.Fatal("Agent API mTLS listener accepted a TLS connection without a client certificate")
	}

	deviceIdentity := pki.Identity{Purpose: pki.PurposeEndpointDevice, Service: "agent", NodeID: "device_tls_test"}
	deviceRequest, err := pki.GenerateServiceCSR(deviceIdentity)
	if err != nil { t.Fatal(err) }
	leafPEM, err := pki.IssueServiceCertificate(issuerPEM, fixture.intermediateKey, deviceRequest.CSRPEM, deviceIdentity, time.Now().UTC())
	if err != nil { t.Fatal(err) }
	clientChain := append(append([]byte(nil), leafPEM...), issuerPEM...)
	clientPair, err := tls.X509KeyPair(clientChain, deviceRequest.PrivateKeyPEM)
	if err != nil { t.Fatal(err) }
	withCertificate := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: roots, ServerName: "agent.example.test", MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{clientPair},
	}}}
	response, err := withCertificate.Get(httpsServer.URL)
	if err != nil { t.Fatalf("Agent API mTLS listener rejected a valid endpoint client certificate: %v", err) }
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("mTLS request status=%d, want %d", response.StatusCode, http.StatusNoContent)
	}

	serverChain, err := fixture.store.ReadIdentityCertificate(identity)
	if err != nil { t.Fatal(err) }
	serverLeaf, err := parseFirstCertificate(serverChain)
	if err != nil { t.Fatal(err) }
	revokedCRL, err := pki.CreateCertificateRevocationList(issuerPEM, fixture.intermediateKey,
		[]pki.RevokedCertificate{{SerialNumber:serverLeaf.SerialNumber,RevocationTime:now.Add(-time.Minute),ReasonCode:1}},
		big.NewInt(11), now.Add(-time.Minute), now.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := fixture.store.StoreCertificateRevocationList(revokedCRL,now); err != nil { t.Fatal(err) }
	// CRLs apply to new TLS handshakes. Close the prior keep-alive session
	// so this assertion exercises a distinct connection after revocation.
	withCertificate.CloseIdleConnections()
	// A distinct TCP/TLS connection must reload and enforce the new CRL.
	if response, err := withCertificate.Get(httpsServer.URL); err == nil {
		if response != nil { _ = response.Body.Close() }
		t.Fatal("new Agent API TLS handshake continued presenting a certificate revoked by the current CRL")
	}
}

