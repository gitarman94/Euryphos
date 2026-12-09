//go:build linux

package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// loadMasterBrowserTLSConfig reads only the fixed, root-owned Master identity
// files. The server process receives read access through the euryphos group;
// it cannot create, replace, or rotate PKI material.
func newProtectedServicePKIStore() (*pki.ProtectedStore, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up the euryphos service group: %w", err)
	}
	gid, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("the euryphos service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStore(pki.SystemPKIRoot, 0, 0, uint32(gid))
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI storage: %w", err)
	}
	return store, nil
}

// loadAgentAPIMTLSConfig loads the server identity dedicated to device
// traffic. It is intentionally separate from the browser HTTPS certificate
// and requires an independently provisioned internal-service identity.
func loadAgentAPIMTLSConfig(deploymentID, nodeID, serverName string, now time.Time) (*tls.Config, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return nil, err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer, Service: "agent",
		DeploymentID: deploymentID, NodeID: nodeID, DNSNames: []string{serverName},
	}
	return loadAgentAPIMTLSConfigFromStore(store, identity, now)
}

// loadAgentAPIMTLSConfigFromStore keeps the protected-store contract testable
// without reading system PKI paths. It deliberately requires verified client
// certificates and never shares the browser HTTPS configuration.
func loadAgentAPIMTLSConfigFromStore(store *pki.ProtectedStore, identity pki.Identity, now time.Time) (*tls.Config, error) {
	return loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh(store, identity, now, true)
}

// loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh validates the current
// serving identity and CRL at startup and, for the outer runtime config, again
// for every new TLS handshake. The inner config deliberately has no callback
// to avoid recursion when GetConfigForClient returns the refreshed config.
func loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh(store *pki.ProtectedStore, identity pki.Identity, now time.Time, refreshPerHandshake bool) (*tls.Config, error) {
	if store == nil {
		return nil, errors.New("protected PKI store is not configured")
	}
	if identity.Purpose != pki.PurposeInternalServiceServer || identity.Service != "agent" {
		return nil, errors.New("Agent API listener requires the dedicated agent internal-service server identity")
	}
	keyPEM, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Agent API server private key: %w", err)
	}
	defer wipeTLSMaterial(keyPEM)
	certPEM, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Agent API server certificate: %w", err)
	}
	rootsPEM, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read protected endpoint device trust roots: %w", err)
	}
	crlPEM, err := store.ReadCertificateRevocationList()
	if err != nil {
		return nil, fmt.Errorf("read protected internal certificate revocation list: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(certPEM, keyPEM, rootsPEM, crlPEM, identity, now); err != nil {
		return nil, fmt.Errorf("validate protected Agent API server identity and revocation: %w", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("load Agent API server certificate/key pair: %w", err)
	}
	clientRoots := x509.NewCertPool()
	if !clientRoots.AppendCertsFromPEM(rootsPEM) {
		return nil, errors.New("protected endpoint device trust bundle contains no trusted certificates")
	}
	config := &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.SecP384r1MLKEM1024},
		Certificates: []tls.Certificate{pair},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs: clientRoots,
	}
	if refreshPerHandshake {
		config.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return loadAgentAPIMTLSConfigFromStoreWithHandshakeRefresh(store, identity, time.Now().UTC(), false)
		}
	}
	return config, nil
}

// loadMasterBrowserTLSConfig loads the protected Master HTTPS certificate and key.
func loadMasterBrowserTLSConfig(serverName string, now time.Time) (*tls.Config, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return nil, err
	}
	return loadBrowserTLSConfigFromStore(store, serverName, now)
}

// loadBrowserTLSConfigFromStore is separate from system path resolution so the
// protected read/validation contract can be exercised with a temporary store.
func loadBrowserTLSConfigFromStore(store *pki.ProtectedStore, serverName string, now time.Time) (*tls.Config, error) {
	return loadBrowserTLSConfigFromStoreWithHandshakeRefresh(store, serverName, now, true)
}

// loadBrowserTLSConfigFromStoreWithHandshakeRefresh reloads protected serving
// identity and CRL for every new TLS handshake. This makes a CRL publication
// effective for new connections without requiring the Server process to restart.
func loadBrowserTLSConfigFromStoreWithHandshakeRefresh(store *pki.ProtectedStore, serverName string, now time.Time, refreshPerHandshake bool) (*tls.Config, error) {
	if store == nil {
		return nil, fmt.Errorf("protected PKI store is not configured")
	}
	keyPEM, err := store.ReadMasterKey()
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser private key: %w", err)
	}
	defer wipeTLSMaterial(keyPEM)
	certPEM, err := store.ReadMasterCertificate()
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser certificate: %w", err)
	}
	rootsPEM, err := store.ReadTrustedRoots()
	if errors.Is(err, os.ErrNotExist) {
		// Initial Setup may install a standalone self-signed HTTPS leaf when
		// the customer has not supplied a CA-issued certificate. Its public
		// certificate is the trust pin distributed to browsers and Agents.
		config, selfSignedErr := selfSignedBrowserTLSConfigFromMaterial(certPEM, keyPEM, serverName, now)
		if selfSignedErr != nil { return nil, fmt.Errorf("no trusted CA bundle is installed and the stored certificate is not a valid self-signed HTTPS identity: %w", selfSignedErr) }
		return config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser trust roots: %w", err)
	}
	config, err := browserTLSConfigFromMaterial(certPEM, keyPEM, rootsPEM, serverName, now)
	if err != nil {
		identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS, Service:"master"}
		if ip := net.ParseIP(serverName); ip != nil {
			identity.IPAddresses = []string{ip.String()}
		} else {
			identity.DNSNames = []string{serverName}
		}
		if _, selfSignedErr := pki.ValidateSelfSignedBrowserCertificate(certPEM, keyPEM, identity, now); selfSignedErr != nil {
			return nil, err
		}
		selfSignedConfig, selfSignedErr := selfSignedBrowserTLSConfigFromMaterial(certPEM, keyPEM, serverName, now)
		if selfSignedErr != nil { return nil, selfSignedErr }
		return selfSignedConfig, nil
	}
	if err := validateBrowserRevocationIfInternal(store, certPEM, keyPEM, rootsPEM, now); err != nil {
		return nil, fmt.Errorf("validate Master browser certificate revocation status: %w", err)
	}
	if refreshPerHandshake {
		config.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return loadBrowserTLSConfigFromStoreWithHandshakeRefresh(store, serverName, time.Now().UTC(), false)
		}
	}
	return config, nil
}

// validateBrowserRevocationIfInternal applies CRL enforcement only when the
// browser leaf is directly issued by the installed Euryphos intermediate.
// Customer-PKI chains remain on their existing explicit trust/identity path.
// A leaf claiming the reserved Euryphos issuer identity fails closed if its
// issuing chain or CRL is missing or invalid.
func validateBrowserRevocationIfInternal(store *pki.ProtectedStore, certPEM, keyPEM, rootsPEM []byte, now time.Time) error {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil { return fmt.Errorf("parse validated browser certificate pair: %w", err) }
	if len(pair.Certificate) == 0 { return errors.New("browser certificate chain is empty") }
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil { return fmt.Errorf("parse browser leaf certificate: %w", err) }
	const internalIssuerName = "Euryphos Online Issuing Intermediate"
	if leaf.Issuer.CommonName != internalIssuerName { return nil }
	if len(pair.Certificate) < 2 {
		return errors.New("Euryphos-issued browser identity is missing its direct issuing intermediate")
	}
	leafIssuer, err := x509.ParseCertificate(pair.Certificate[1])
	if err != nil { return fmt.Errorf("parse browser leaf issuer: %w", err) }
	if leafIssuer.Subject.CommonName != internalIssuerName {
		return errors.New("browser leaf claims the Euryphos issuer name but its chain does not contain that intermediate")
	}
	installedChain, err := store.ReadCAChain()
	if err != nil { return fmt.Errorf("read required installed Euryphos issuing chain: %w", err) }
	issuerBlock, _ := pem.Decode(installedChain)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" {
		return errors.New("installed Euryphos issuing chain is malformed")
	}
	installedIssuer, err := x509.ParseCertificate(issuerBlock.Bytes)
	if err != nil { return fmt.Errorf("parse installed Euryphos issuing intermediate: %w", err) }
	// Same subject text is not sufficient: bind the decision to the exact
	// installed issuer certificate and its public key.
	if !bytes.Equal(installedIssuer.Raw, leafIssuer.Raw) {
		return nil
	}
	crl, err := store.ReadCertificateRevocationList()
	if err != nil { return fmt.Errorf("read required internal CA revocation list: %w", err) }
	identity := pki.Identity{
		Purpose: pki.PurposeBrowserHTTPS, Service: "master",
		DNSNames: append([]string(nil), leaf.DNSNames...),
	}
	for _, ip := range leaf.IPAddresses { identity.IPAddresses = append(identity.IPAddresses, ip.String()) }
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(certPEM, keyPEM, rootsPEM, crl, identity, now); err != nil {
		return err
	}
	return nil
}

// wipeTLSMaterial clears sensitive TLS material from the supplied byte slice.
func wipeTLSMaterial(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// loadDeviceCertificateRevocationMaterial loads the protected device certificate issuer and CRL.
func loadDeviceCertificateRevocationMaterial() ([]byte, []byte, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return nil, nil, err
	}
	caChain, err := store.ReadCAChain()
	if err != nil {
		return nil, nil, fmt.Errorf("read installed Euryphos issuing CA chain: %w", err)
	}
	issuer, err := parseFirstCertificate(caChain)
	if err != nil {
		return nil, nil, fmt.Errorf("parse installed Euryphos issuing intermediate: %w", err)
	}
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	crlPEM, err := store.ReadCertificateRevocationList()
	if err != nil {
		return nil, nil, fmt.Errorf("read current Euryphos certificate revocation list: %w", err)
	}
	return issuerPEM, crlPEM, nil
}
