package pki

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	MaxPEMBytes = 1 << 20
	MaxCSRBytes = 256 << 10

	maxCertificateChain = 9
	rootLifetime = 10 * 365 * 24 * time.Hour
	intermediateLifetime = 3 * 365 * 24 * time.Hour
	leafLifetime = 90 * 24 * time.Hour
)

type Purpose string

const (
	PurposeBrowserHTTPS          Purpose = "browser_https"
	PurposeInternalServiceServer Purpose = "internal_service_server"
	PurposeInternalServiceClient Purpose = "internal_service_client"
	PurposeEndpointDevice        Purpose = "endpoint_device"
)

type Identity struct {
	Purpose      Purpose  "json:\"purpose\""
	Service      string   "json:\"service\""
	DeploymentID string   "json:\"deployment_id,omitempty\""
	NodeID       string   "json:\"node_id,omitempty\""
	DNSNames     []string "json:\"dns_names,omitempty\""
	IPAddresses  []string "json:\"ip_addresses,omitempty\""
}

type CertificateMaterial struct {
	CertificatePEM []byte
	PrivateKeyPEM  []byte
}

type KeyRequest struct {
	CSRPEM        []byte
	PrivateKeyPEM []byte
}

type CertificateMetadata struct {
	FingerprintSHA256 string    "json:\"fingerprint_sha256\""
	SerialNumber      string    "json:\"serial_number\""
	Subject           string    "json:\"subject\""
	Issuer            string    "json:\"issuer\""
	NotBefore         time.Time "json:\"not_before\""
	NotAfter          time.Time "json:\"not_after\""
	DNSNames          []string  "json:\"dns_names,omitempty\""
	IPAddresses       []string  "json:\"ip_addresses,omitempty\""
	URISANs            []string  "json:\"uri_sans,omitempty\""
}

// GenerateRootCA creates a self-signed P-256 offline root. The caller is
// responsible for keeping PrivateKeyPEM off the Euryphos Master host.
func GenerateRootCA(now time.Time) (CertificateMaterial, error) {
	if now.IsZero() {
		return CertificateMaterial{}, errors.New("generation time is required")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("generate offline root key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return CertificateMaterial{}, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Euryphos Offline Root CA"},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(rootLifetime),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("create offline root certificate: %w", err)
	}
	keyPEM, err := marshalPrivateKey(key)
	if err != nil {
		return CertificateMaterial{}, err
	}
	return CertificateMaterial{
		CertificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		PrivateKeyPEM:  keyPEM,
	}, nil
}

// GenerateSelfSignedBrowserCertificate creates a standalone, self-signed HTTPS leaf.
 // It does not create a CA and is used only when Setup has no customer-issued
 // server certificate available. Trust must be provisioned explicitly by clients.
func GenerateSelfSignedBrowserCertificate(identity Identity, now time.Time) (CertificateMaterial, error) {
	if identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" {
		return CertificateMaterial{}, errors.New("self-signed server certificate requires the Master browser HTTPS identity")
	}
	if err := identity.Validate(); err != nil {
		return CertificateMaterial{}, err
	}
	if now.IsZero() {
		return CertificateMaterial{}, errors.New("certificate generation time is required")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("generate self-signed HTTPS key: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return CertificateMaterial{}, err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{CommonName: identity.commonName()},
		NotBefore: now.Add(-5 * time.Minute),
		NotAfter: now.Add(365 * 24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: sorted(identity.DNSNames),
		IPAddresses: identity.parsedIPs(),
		BasicConstraintsValid: true,
		IsCA: false,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return CertificateMaterial{}, fmt.Errorf("create self-signed HTTPS certificate: %w", err)
	}
	keyPEM, err := marshalPrivateKey(key)
	if err != nil {
		return CertificateMaterial{}, err
	}
	return CertificateMaterial{
		CertificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		PrivateKeyPEM: keyPEM,
	}, nil
}

// GenerateIntermediateCSR creates the online intermediate key on the Master.
// Only the CSR leaves that host; PrivateKeyPEM is for the root-only host helper.
func GenerateIntermediateCSR() (KeyRequest, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return KeyRequest{}, fmt.Errorf("generate online intermediate key: %w", err)
	}
	template := &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "Euryphos Online Issuing Intermediate"},
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		return KeyRequest{}, fmt.Errorf("create online intermediate CSR: %w", err)
	}
	keyPEM, err := marshalPrivateKey(key)
	if err != nil {
		return KeyRequest{}, err
	}
	return KeyRequest{
		CSRPEM:        pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}),
		PrivateKeyPEM: keyPEM,
	}, nil
}

// SignIntermediateCSR uses the offline root only on the administrator-controlled
// signing workstation. The returned bytes contain a public certificate only.
// ValidateIntermediateCSR checks the fixed online-intermediate subject, CSR signature
// and correspondence between its public key and the private key held on the Master.
func ValidateIntermediateCSR(csrPEM, privateKeyPEM []byte) error {
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return err
	}
	if err := csr.CheckSignature(); err != nil {
		return fmt.Errorf("intermediate CSR signature is invalid: %w", err)
	}
	if csr.Subject.CommonName != "Euryphos Online Issuing Intermediate" ||
		!subjectOnlyCommonName(csr.Subject) || len(csr.Extensions) != 0 || len(csr.Attributes) != 0 {
		return errors.New("intermediate CSR does not match the required Euryphos intermediate identity")
	}
	if err := validatePublicKeyStrength(csr.PublicKey); err != nil {
		return fmt.Errorf("intermediate CSR key is not acceptable: %w", err)
	}
	key, err := parsePrivateKey(privateKeyPEM)
	if err != nil {
		return err
	}
	if !publicKeysEqual(csr.PublicKey, key.Public()) {
		return errors.New("intermediate CSR public key does not match the stored private key")
	}
	return nil
}

// SignIntermediateCSR signs a validated intermediate certificate request with the offline root CA.
func SignIntermediateCSR(rootCertPEM, rootKeyPEM, csrPEM []byte, now time.Time) ([]byte, error) {
	if now.IsZero() {
		return nil, errors.New("signing time is required")
	}
	root, err := parseSingleCertificate(rootCertPEM, "offline root certificate")
	if err != nil {
		return nil, err
	}
	rootKey, err := parsePrivateKey(rootKeyPEM)
	if err != nil {
		return nil, err
	}
	if err := validateSigningCA(root, rootKey, now); err != nil {
		return nil, fmt.Errorf("offline root CA is not usable: %w", err)
	}
	if !rootCheckSelfSigned(root) {
		return nil, errors.New("offline root certificate is not self-signed")
	}
	if root.MaxPathLenZero || (root.MaxPathLen >= 0 && root.MaxPathLen < 1) {
		return nil, errors.New("offline root CA is not permitted to issue an intermediate CA")
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return nil, err
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, fmt.Errorf("intermediate CSR signature is invalid: %w", err)
	}
	if csr.Subject.CommonName != "Euryphos Online Issuing Intermediate" ||
		!subjectOnlyCommonName(csr.Subject) || len(csr.Extensions) != 0 || len(csr.Attributes) != 0 {
		return nil, errors.New("intermediate CSR does not match the required Euryphos intermediate identity")
	}
	if err := validatePublicKeyStrength(csr.PublicKey); err != nil {
		return nil, fmt.Errorf("intermediate CSR key is not acceptable: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	notBefore := now.Add(-5 * time.Minute)
	if notBefore.Before(root.NotBefore) {
		notBefore = root.NotBefore
	}
	notAfter := now.Add(intermediateLifetime)
	if notAfter.After(root.NotAfter) {
		notAfter = root.NotAfter
	}
	if !notAfter.After(now) {
		return nil, errors.New("offline root CA expires before an intermediate can be issued")
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               csr.Subject,
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		AuthorityKeyId:        root.SubjectKeyId,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, root, csr.PublicKey, rootKey)
	if err != nil {
		return nil, fmt.Errorf("sign online intermediate certificate: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

// GenerateServiceCSR creates a P-256 key and purpose-bound CSR on the host
// that will own the service identity. The private key must remain on that host.
func GenerateServiceCSR(identity Identity) (KeyRequest, error) {
	if err := identity.Validate(); err != nil {
		return KeyRequest{}, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return KeyRequest{}, fmt.Errorf("generate service private key: %w", err)
	}
	template := &x509.CertificateRequest{
		Subject:     pkix.Name{CommonName: identity.commonName()},
		DNSNames:    append([]string(nil), identity.DNSNames...),
		IPAddresses: identity.parsedIPs(),
	}
	if uri := identity.uriSAN(); uri != "" {
		parsed, parseErr := url.Parse(uri)
		if parseErr != nil {
			return KeyRequest{}, fmt.Errorf("build service URI SAN: %w", parseErr)
		}
		template.URIs = []*url.URL{parsed}
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, template, key)
	if err != nil {
		return KeyRequest{}, fmt.Errorf("create service CSR: %w", err)
	}
	keyPEM, err := marshalPrivateKey(key)
	if err != nil {
		return KeyRequest{}, err
	}
	return KeyRequest{
		CSRPEM:        pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}),
		PrivateKeyPEM: keyPEM,
	}, nil
}

// ValidateEndpointDeviceCSR checks a submitted endpoint CSR against the
// server-assigned device ID. It validates possession of the CSR private key
// through the CSR signature and does not accept identity fields from the CSR
// as authoritative.
func ValidateEndpointDeviceCSR(csrPEM []byte, deviceID string) error {
	identity := Identity{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: deviceID}
	if err := identity.Validate(); err != nil {
		return err
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return err
	}
	return validateCSRIdentity(csr, identity)
}

// ValidateServiceCSR verifies a previously generated service CSR against its typed identity
// and confirms that it was created by the supplied private key. The private key
// is never returned or modified.
func ValidateServiceCSR(csrPEM, privateKeyPEM []byte, identity Identity) error {
	if err := identity.Validate(); err != nil {
		return err
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return err
	}
	if err := validateCSRIdentity(csr, identity); err != nil {
		return err
	}
	key, err := parsePrivateKey(privateKeyPEM)
	if err != nil {
		return err
	}
	if !publicKeysEqual(csr.PublicKey, key.Public()) {
		return errors.New("CSR public key does not match the stored service private key")
	}
	return nil
}

// IssueServiceCertificate preserves the 90-day default for internal service
// leaves. Endpoint device certificates use IssueServiceCertificateWithLifetime
// with their separately configured policy.
func IssueServiceCertificate(intermediateCertPEM, intermediateKeyPEM, csrPEM []byte, identity Identity, now time.Time) ([]byte, error) {
	return IssueServiceCertificateWithLifetime(intermediateCertPEM, intermediateKeyPEM, csrPEM, identity, now, leafLifetime)
}

// IssueServiceCertificateWithLifetime signs a purpose-bound leaf using the
// requested lifetime, capped by the online intermediate's expiry. The caller
// selects a profile-specific lifetime; the CSR cannot change it.
func IssueServiceCertificateWithLifetime(intermediateCertPEM, intermediateKeyPEM, csrPEM []byte, identity Identity, now time.Time, lifetime time.Duration) ([]byte, error) {
	if err := identity.Validate(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		return nil, errors.New("signing time is required")
	}
	if lifetime <= 0 {
		return nil, errors.New("certificate lifetime must be positive")
	}
	issuer, err := parseSingleCertificate(intermediateCertPEM, "online intermediate certificate")
	if err != nil {
		return nil, err
	}
	issuerKey, err := parsePrivateKey(intermediateKeyPEM)
	if err != nil {
		return nil, err
	}
	if err := validateSigningCA(issuer, issuerKey, now); err != nil {
		return nil, fmt.Errorf("online intermediate CA is not usable: %w", err)
	}
	if !issuer.MaxPathLenZero || issuer.MaxPathLen != 0 {
		return nil, errors.New("online intermediate must be constrained to issue leaf certificates only")
	}
	csr, err := parseCSR(csrPEM)
	if err != nil {
		return nil, err
	}
	if err := validateCSRIdentity(csr, identity); err != nil {
		return nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	notBefore := now.Add(-5 * time.Minute)
	if notBefore.Before(issuer.NotBefore) {
		notBefore = issuer.NotBefore
	}
	notAfter := now.Add(lifetime)
	if notAfter.After(issuer.NotAfter) {
		notAfter = issuer.NotAfter
	}
	if !notAfter.After(now) {
		return nil, errors.New("online intermediate expires before a service certificate can be issued")
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               csr.Subject,
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{identity.extKeyUsage()},
		BasicConstraintsValid: true,
		DNSNames:              append([]string(nil), csr.DNSNames...),
		IPAddresses:           append([]net.IP(nil), csr.IPAddresses...),
		URIs:                  append([]*url.URL(nil), csr.URIs...),
		AuthorityKeyId:        issuer.SubjectKeyId,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, csr.PublicKey, issuerKey)
	if err != nil {
		return nil, fmt.Errorf("sign service certificate: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

// ValidateSelfSignedBrowserCertificate validates a standalone self-signed
// server leaf used only as an explicit HTTPS trust anchor. It is not a CA and
// must never be used to issue other certificates.
func ValidateSelfSignedBrowserCertificate(certPEM, privateKeyPEM []byte, identity Identity, now time.Time) (CertificateMetadata, error) {
	if identity.Purpose != PurposeBrowserHTTPS || identity.Service != "master" {
		return CertificateMetadata{}, errors.New("self-signed certificate is restricted to the Master browser HTTPS identity")
	}
	if err := identity.Validate(); err != nil { return CertificateMetadata{}, err }
	if now.IsZero() || len(certPEM) == 0 || len(privateKeyPEM) == 0 ||
		len(certPEM) > MaxPEMBytes || len(privateKeyPEM) > MaxPEMBytes {
		return CertificateMetadata{}, errors.New("self-signed certificate validation input is empty, oversized or missing validation time")
	}
	pair, err := tls.X509KeyPair(certPEM, privateKeyPEM)
	if err != nil { return CertificateMetadata{}, fmt.Errorf("certificate and private key do not match: %w", err) }
	key, ok := pair.PrivateKey.(crypto.Signer)
	if !ok { return CertificateMetadata{}, errors.New("browser private key does not implement crypto.Signer") }
	if err := validatePrivateKeyStrength(key); err != nil { return CertificateMetadata{}, err }
	certs, err := parseCertificates(certPEM, 1, "self-signed browser certificate")
	if err != nil { return CertificateMetadata{}, err }
	if len(certs) != 1 { return CertificateMetadata{}, errors.New("self-signed browser certificate must contain exactly one certificate") }
	leaf := certs[0]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign != 0 ||
		leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return CertificateMetadata{}, errors.New("self-signed browser identity must be a non-CA digital-signature leaf")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || len(leaf.UnknownExtKeyUsage) != 0 {
		return CertificateMetadata{}, errors.New("self-signed browser identity must have ServerAuth-only extended key usage")
	}
	if !now.Before(leaf.NotAfter) || now.Before(leaf.NotBefore) {
		return CertificateMetadata{}, errors.New("self-signed browser certificate is not currently valid")
	}
	if !bytes.Equal(leaf.RawSubject, leaf.RawIssuer) || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return CertificateMetadata{}, errors.New("browser fallback certificate is not self-signed")
	}
	if !exactSANMatch(leaf, identity) {
		return CertificateMetadata{}, errors.New("self-signed browser certificate SANs do not exactly match the configured server identity")
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return CertificateMetadata{}, fmt.Errorf("verify self-signed browser trust anchor: %w", err)
	}
	fingerprint := sha256.Sum256(leaf.Raw)
	metadata := CertificateMetadata{
		FingerprintSHA256: hex.EncodeToString(fingerprint[:]),
		SerialNumber: leaf.SerialNumber.String(), Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(),
		NotBefore: leaf.NotBefore.UTC(), NotAfter: leaf.NotAfter.UTC(),
		DNSNames: append([]string(nil), leaf.DNSNames...),
	}
	for _, ip := range leaf.IPAddresses { metadata.IPAddresses = append(metadata.IPAddresses, ip.String()) }
	for _, uri := range leaf.URIs { metadata.URISANs = append(metadata.URISANs, uri.String()) }
	return metadata, nil
}

// ValidateIntermediateBundle expects PEM certificates ordered intermediate,
// root. It verifies path length, validity, issuer linkage and key matching.
func ValidateIntermediateBundle(chainPEM, intermediateKeyPEM []byte, now time.Time) (rootPEM, intermediatePEM []byte, err error) {
	if now.IsZero() {
		return nil, nil, errors.New("validation time is required")
	}
	certs, err := parseCertificates(chainPEM, 2, "CA chain")
	if err != nil {
		return nil, nil, err
	}
	if len(certs) != 2 {
		return nil, nil, errors.New("CA chain must contain the intermediate followed by the offline root")
	}
	intermediate, root := certs[0], certs[1]
	key, err := parsePrivateKey(intermediateKeyPEM)
	if err != nil {
		return nil, nil, err
	}
	if err := validateSigningCA(root, nil, now); err != nil {
		return nil, nil, fmt.Errorf("offline root certificate is invalid: %w", err)
	}
	if !rootCheckSelfSigned(root) {
		return nil, nil, errors.New("offline root certificate is not self-signed")
	}
	if root.MaxPathLenZero || (root.MaxPathLen >= 0 && root.MaxPathLen < 1) {
		return nil, nil, errors.New("offline root is not permitted to issue an intermediate CA")
	}
	if err := validateSigningCA(intermediate, key, now); err != nil {
		return nil, nil, fmt.Errorf("online intermediate certificate is invalid: %w", err)
	}
	if !intermediate.MaxPathLenZero || intermediate.MaxPathLen != 0 {
		return nil, nil, errors.New("online intermediate is not constrained to leaf issuance")
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, err := intermediate.Verify(x509.VerifyOptions{
		Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, nil, fmt.Errorf("online intermediate is not signed by the supplied offline root: %w", err)
	}
	rootOut := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: root.Raw})
	intermediateOut := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: intermediate.Raw})
	return rootOut, intermediateOut, nil
}

// ValidateIdentityCertificate validates customer-PKI or Euryphos-issued leaf
// material and returns public metadata only. It never returns private-key bytes.
func ValidateIdentityCertificate(certChainPEM, privateKeyPEM, trustBundlePEM []byte, identity Identity, now time.Time) (CertificateMetadata, error) {
	if err := identity.Validate(); err != nil {
		return CertificateMetadata{}, err
	}
	if now.IsZero() {
		return CertificateMetadata{}, errors.New("validation time is required")
	}
	if len(certChainPEM) == 0 || len(privateKeyPEM) == 0 || len(trustBundlePEM) == 0 ||
		len(certChainPEM) > MaxPEMBytes || len(privateKeyPEM) > MaxPEMBytes || len(trustBundlePEM) > MaxPEMBytes {
		return CertificateMetadata{}, errors.New("certificate validation input is empty or exceeds the size limit")
	}
	pair, err := tls.X509KeyPair(certChainPEM, privateKeyPEM)
	if err != nil {
		return CertificateMetadata{}, fmt.Errorf("certificate and private key do not match: %w", err)
	}
	privateSigner, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return CertificateMetadata{}, errors.New("certificate private key does not implement crypto.Signer")
	}
	if err := validatePrivateKeyStrength(privateSigner); err != nil {
		return CertificateMetadata{}, err
	}
	certs, err := parseCertificates(certChainPEM, maxCertificateChain, "certificate chain")
	if err != nil {
		return CertificateMetadata{}, err
	}
	roots, err := parseCertificates(trustBundlePEM, 16, "trusted CA bundle")
	if err != nil {
		return CertificateMetadata{}, err
	}
	if len(roots) == 0 {
		return CertificateMetadata{}, errors.New("trusted CA bundle is empty")
	}
	leaf := certs[0]
	if leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign != 0 {
		return CertificateMetadata{}, errors.New("service leaf must be a non-CA identity certificate")
	}
	if leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return CertificateMetadata{}, errors.New("service leaf must permit digital signatures")
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != identity.extKeyUsage() || len(leaf.UnknownExtKeyUsage) != 0 {
		return CertificateMetadata{}, errors.New("certificate EKU does not match the requested identity purpose")
	}
	if !exactSANMatch(leaf, identity) {
		return CertificateMetadata{}, errors.New("certificate SANs do not exactly match the requested identity")
	}
	rootPool := x509.NewCertPool()
	for _, root := range roots {
		if !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 {
			return CertificateMetadata{}, errors.New("trusted bundle contains a non-signing CA certificate")
		}
		rootPool.AddCert(root)
	}
	intermediates := x509.NewCertPool()
	for _, intermediate := range certs[1:] {
		if !intermediate.IsCA || !intermediate.BasicConstraintsValid || intermediate.KeyUsage&x509.KeyUsageCertSign == 0 {
			return CertificateMetadata{}, errors.New("certificate chain contains a non-signing intermediate")
		}
		intermediates.AddCert(intermediate)
	}
	options := x509.VerifyOptions{
		Roots: rootPool, Intermediates: intermediates, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{identity.extKeyUsage()},
	}
	if len(identity.DNSNames) > 0 {
		options.DNSName = identity.DNSNames[0]
	} else if len(identity.IPAddresses) > 0 {
		options.DNSName = identity.IPAddresses[0]
	}
	if _, err := leaf.Verify(options); err != nil {
		return CertificateMetadata{}, fmt.Errorf("certificate chain or validity check failed: %w", err)
	}
	digest := sha256.Sum256(leaf.Raw)
	meta := CertificateMetadata{
		FingerprintSHA256: strings.ToUpper(hex.EncodeToString(digest[:])),
		SerialNumber:      strings.ToUpper(leaf.SerialNumber.Text(16)),
		Subject:           leaf.Subject.String(),
		Issuer:            leaf.Issuer.String(),
		NotBefore:         leaf.NotBefore.UTC(),
		NotAfter:          leaf.NotAfter.UTC(),
		DNSNames:          append([]string(nil), leaf.DNSNames...),
	}
	for _, ip := range leaf.IPAddresses {
		meta.IPAddresses = append(meta.IPAddresses, ip.String())
	}
	for _, uri := range leaf.URIs {
		if uri != nil {
			meta.URISANs = append(meta.URISANs, uri.String())
		}
	}
	sort.Strings(meta.DNSNames)
	sort.Strings(meta.IPAddresses)
	sort.Strings(meta.URISANs)
	return meta, nil
}

// Validate validates an identity against its certificate purpose and naming rules.
func (i Identity) Validate() error {
	switch i.Purpose {
	case PurposeBrowserHTTPS:
		if i.Service != "master" || len(i.DNSNames)+len(i.IPAddresses) == 0 ||
			i.DeploymentID != "" || i.NodeID != "" {
			return errors.New("browser HTTPS identity must identify Master DNS or IP names only")
		}
	case PurposeInternalServiceServer:
		if i.Service == "agent" {
			return errors.New("Agent endpoints must use endpoint-device certificates, not internal-service server certificates")
		}
		if !validService(i.Service) || i.Service == "nats-auth" || !validIdentifier(i.DeploymentID) || !validIdentifier(i.NodeID) ||
			len(i.DNSNames)+len(i.IPAddresses) == 0 {
			return errors.New("internal service server identity is incomplete or invalid")
		}
	case PurposeInternalServiceClient:
		if i.Service == "agent" {
			return errors.New("Agent endpoints must use endpoint-device certificates, not internal-service client certificates")
		}
		if !validService(i.Service) || !validIdentifier(i.DeploymentID) || !validIdentifier(i.NodeID) ||
			len(i.DNSNames) != 0 || len(i.IPAddresses) != 0 {
			return errors.New("internal service client identity is incomplete or contains server SANs")
		}
	case PurposeEndpointDevice:
		if i.Service != "agent" || !validIdentifier(i.NodeID) || i.DeploymentID != "" ||
			len(i.DNSNames) != 0 || len(i.IPAddresses) != 0 {
			return errors.New("endpoint device identity is incomplete or contains service SANs")
		}
	default:
		return fmt.Errorf("unsupported certificate purpose %q", i.Purpose)
	}
	if len(i.DNSNames) > 32 || len(i.IPAddresses) > 32 {
		return errors.New("certificate identity contains too many SAN entries")
	}
	for _, name := range i.DNSNames {
		if !validDNSName(name) {
			return fmt.Errorf("invalid DNS SAN %q", name)
		}
	}
	for _, value := range i.IPAddresses {
		if net.ParseIP(value) == nil {
			return fmt.Errorf("invalid IP SAN %q", value)
		}
	}
	if hasDuplicates(i.DNSNames) || hasDuplicates(i.IPAddresses) {
		return errors.New("certificate identity contains duplicate SAN entries")
	}
	return nil
}

// uriSAN returns the SPIFFE URI SAN for the identity.
func (i Identity) uriSAN() string {
	switch i.Purpose {
	case PurposeInternalServiceServer, PurposeInternalServiceClient:
		return "spiffe://euryphos/" + i.DeploymentID + "/" + i.NodeID + "/" + i.Service
	case PurposeEndpointDevice:
		return "urn:euryphos:device:" + i.NodeID
	default:
		return ""
	}
}

// commonName returns the required certificate common name for the identity.
func (i Identity) commonName() string {
	return "Euryphos " + i.Service + " " + string(i.Purpose)
}

// extKeyUsage returns the permitted extended key usages for the identity purpose.
func (i Identity) extKeyUsage() x509.ExtKeyUsage {
	switch i.Purpose {
	case PurposeInternalServiceClient, PurposeEndpointDevice:
		return x509.ExtKeyUsageClientAuth
	default:
		return x509.ExtKeyUsageServerAuth
	}
}

// parsedIPs parses and normalizes the configured IP address SANs.
func (i Identity) parsedIPs() []net.IP {
	out := make([]net.IP, 0, len(i.IPAddresses))
	for _, value := range i.IPAddresses {
		if ip := net.ParseIP(value); ip != nil {
			out = append(out, ip)
		}
	}
	return out
}

// validateCSRIdentity checks that a certificate request matches the requested identity.
func validateCSRIdentity(csr *x509.CertificateRequest, identity Identity) error {
	if err := csr.CheckSignature(); err != nil {
		return fmt.Errorf("CSR signature is invalid: %w", err)
	}
	if err := validatePublicKeyStrength(csr.PublicKey); err != nil {
		return fmt.Errorf("CSR public key is not acceptable: %w", err)
	}
	if csr.Subject.CommonName != identity.commonName() || !subjectOnlyCommonName(csr.Subject) || !validCSRAttributes(csr.Attributes) {
		return errors.New("CSR subject or attributes do not match the requested Euryphos service identity")
	}
	for _, extension := range csr.Extensions {
		if !extension.Id.Equal([]int{2, 5, 29, 17}) {
			return errors.New("CSR contains an unsupported requested certificate extension")
		}
	}
	if !exactCSRSANMatch(csr, identity) {
		return errors.New("CSR SANs do not exactly match the requested service identity")
	}
	return nil
}

// validCSRAttributes checks that a certificate request contains only approved attributes.
func validCSRAttributes(attributes []pkix.AttributeTypeAndValueSET) bool {
	if len(attributes) > 1 {
		return false
	}
	for _, attribute := range attributes {
		// The only acceptable CSR attribute is PKCS#9 extensionRequest. The
		// actual requested extensions are separately restricted to subjectAltName.
		if !attribute.Type.Equal([]int{1, 2, 840, 113549, 1, 9, 14}) {
			return false
		}
	}
	return true
}

// exactCSRSANMatch checks that CSR subject alternative names exactly match the requested identity.
func exactCSRSANMatch(csr *x509.CertificateRequest, identity Identity) bool {
	if len(csr.EmailAddresses) != 0 {
		return false
	}
	if !equalStrings(sorted(csr.DNSNames), sorted(identity.DNSNames)) ||
		!equalStrings(sortedIPs(csr.IPAddresses), sortedIPs(identity.parsedIPs())) {
		return false
	}
	expectedURI := identity.uriSAN()
	if expectedURI == "" {
		return len(csr.URIs) == 0
	}
	return len(csr.URIs) == 1 && csr.URIs[0] != nil && csr.URIs[0].String() == expectedURI
}

// exactSANMatch checks that certificate subject alternative names exactly match the requested identity.
func exactSANMatch(cert *x509.Certificate, identity Identity) bool {
	if len(cert.EmailAddresses) != 0 {
		return false
	}
	if !equalStrings(sorted(cert.DNSNames), sorted(identity.DNSNames)) ||
		!equalStrings(sortedIPs(cert.IPAddresses), sortedIPs(identity.parsedIPs())) {
		return false
	}
	expectedURI := identity.uriSAN()
	if expectedURI == "" {
		return len(cert.URIs) == 0
	}
	return len(cert.URIs) == 1 && cert.URIs[0] != nil && cert.URIs[0].String() == expectedURI
}

// validService checks whether a service name is approved for the requested certificate purpose.
func validService(value string) bool {
	return value == "master" || value == "nats" || value == "agent" || value == "nats-auth"
}

// validIdentifier validates an identifier used in a certificate identity.
func validIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for index, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || index > 0 && (r == '-' || r == '_' || r == '.')) {
			return false
		}
	}
	return !strings.Contains(value, "..")
}

// validDNSName validates a DNS name used in a certificate identity.
func validDNSName(value string) bool {
	if len(value) == 0 || len(value) > 253 || strings.ToLower(value) != value ||
		strings.HasSuffix(value, ".") || net.ParseIP(value) != nil {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// subjectOnlyCommonName checks whether the certificate subject contains only the expected common name.
func subjectOnlyCommonName(subject pkix.Name) bool {
	if subject.CommonName == "" || len(subject.Country) != 0 || len(subject.Organization) != 0 ||
		len(subject.OrganizationalUnit) != 0 || len(subject.Locality) != 0 ||
		len(subject.Province) != 0 || len(subject.StreetAddress) != 0 ||
		len(subject.PostalCode) != 0 || len(subject.ExtraNames) != 0 {
		return false
	}
	// x509 parsing retains the encoded RDNs in Names. Permit exactly the
	// commonName attribute and reject every additional or substituted RDN.
	if len(subject.Names) == 0 {
		return true
	}
	return len(subject.Names) == 1 &&
		subject.Names[0].Type.Equal([]int{2, 5, 4, 3}) &&
		subject.Names[0].Value == subject.CommonName
}

// parseSingleCertificate parses a PEM value containing exactly one certificate.
func parseSingleCertificate(data []byte, label string) (*x509.Certificate, error) {
	certs, err := parseCertificates(data, 1, label)
	if err != nil {
		return nil, err
	}
	if len(certs) != 1 {
		return nil, fmt.Errorf("%s must contain exactly one certificate", label)
	}
	return certs[0], nil
}

// parseCertificates parses a PEM certificate chain.
func parseCertificates(data []byte, limit int, label string) ([]*x509.Certificate, error) {
	if len(data) == 0 || len(data) > MaxPEMBytes {
		return nil, fmt.Errorf("%s is empty or exceeds the size limit", label)
	}
	remaining := data
	certs := make([]*x509.Certificate, 0, 2)
	for {
		remaining = bytes.TrimSpace(remaining)
		if len(remaining) == 0 {
			break
		}
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return nil, fmt.Errorf("%s contains non-certificate data", label)
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return nil, fmt.Errorf("%s contains an invalid PEM block", label)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s contains an invalid X.509 certificate: %w", label, err)
		}
		certs = append(certs, cert)
		if len(certs) > limit {
			return nil, fmt.Errorf("%s contains too many certificates", label)
		}
		remaining = rest
	}
	return certs, nil
}

// parseCSR parses and verifies a certificate signing request.
func parseCSR(data []byte) (*x509.CertificateRequest, error) {
	if len(data) == 0 || len(data) > MaxCSRBytes {
		return nil, errors.New("CSR is empty or exceeds the size limit")
	}
	remaining := bytes.TrimSpace(data)
	if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE REQUEST-----")) {
		return nil, errors.New("input does not begin with a certificate request")
	}
	block, rest := pem.Decode(remaining)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(block.Headers) != 0 ||
		len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("CSR contains an invalid PEM block or trailing data")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse CSR: %w", err)
	}
	return csr, nil
}

// parsePrivateKey parses a supported private key from PEM.
func parsePrivateKey(data []byte) (crypto.Signer, error) {
	if len(data) == 0 || len(data) > MaxPEMBytes {
		return nil, errors.New("private key is empty or exceeds the size limit")
	}
	remaining := bytes.TrimSpace(data)
	if !bytes.HasPrefix(remaining, []byte("-----BEGIN PRIVATE KEY-----")) {
		return nil, errors.New("private key must be an unencrypted PKCS#8 PEM block")
	}
	block, rest := pem.Decode(remaining)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 ||
		len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("private key PEM is malformed or contains trailing data")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse PKCS#8 private key: %w", err)
	}
	signer, ok := parsed.(crypto.Signer)
	if !ok {
		return nil, errors.New("private key does not implement crypto.Signer")
	}
	if err := validatePrivateKeyStrength(signer); err != nil {
		return nil, err
	}
	return signer, nil
}

// marshalPrivateKey encodes a private key as PKCS#8 PEM.
func marshalPrivateKey(key crypto.Signer) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode private key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// validateSigningCA validates that a CA certificate and key can sign the requested certificates.
func validateSigningCA(cert *x509.Certificate, key crypto.Signer, now time.Time) error {
	if cert == nil || !cert.IsCA || !cert.BasicConstraintsValid ||
		cert.KeyUsage&x509.KeyUsageCertSign == 0 ||
		now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return errors.New("certificate is not a currently valid CA allowed to sign certificates")
	}
	if key != nil && !publicKeysEqual(cert.PublicKey, key.Public()) {
		return errors.New("CA private key does not match its certificate")
	}
	if err := validatePublicKeyStrength(cert.PublicKey); err != nil {
		return fmt.Errorf("CA public key is not acceptable: %w", err)
	}
	return nil
}

// validatePrivateKeyStrength validates the private key algorithm and minimum key strength.
func validatePrivateKeyStrength(key crypto.Signer) error {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		if k == nil || k.N == nil || k.N.BitLen() < 3072 {
			return errors.New("RSA private keys must be at least 3072 bits")
		}
	case *ecdsa.PrivateKey:
		if k == nil || k.Curve == nil || k.Curve.Params() == nil || k.Curve.Params().BitSize < 256 {
			return errors.New("ECDSA private keys must use a curve of at least 256 bits")
		}
	case ed25519.PrivateKey:
		if len(k) != ed25519.PrivateKeySize {
			return errors.New("Ed25519 private key has an invalid length")
		}
	default:
		return fmt.Errorf("unsupported private key type %T", key)
	}
	return nil
}

// validatePublicKeyStrength validates the public key algorithm and minimum key strength.
func validatePublicKeyStrength(key any) error {
	switch k := key.(type) {
	case *rsa.PublicKey:
		if k == nil || k.N == nil || k.N.BitLen() < 3072 {
			return errors.New("RSA keys must be at least 3072 bits")
		}
	case *ecdsa.PublicKey:
		if k == nil || k.Curve == nil || k.Curve.Params() == nil || k.Curve.Params().BitSize < 256 {
			return errors.New("ECDSA keys must use a curve of at least 256 bits")
		}
	case ed25519.PublicKey:
		if len(k) != ed25519.PublicKeySize {
			return errors.New("Ed25519 public key has an invalid length")
		}
	default:
		return fmt.Errorf("unsupported public key type %T", key)
	}
	return nil
}

// publicKeysEqual checks whether two public keys represent the same key.
func publicKeysEqual(a, b any) bool {
	left, err := x509.MarshalPKIXPublicKey(a)
	if err != nil {
		return false
	}
	right, err := x509.MarshalPKIXPublicKey(b)
	return err == nil && bytes.Equal(left, right)
}

// rootCheckSelfSigned verifies that the root certificate is correctly self-signed.
func rootCheckSelfSigned(root *x509.Certificate) bool {
	return root.CheckSignatureFrom(root) == nil
}

// randomSerial generates a cryptographically random certificate serial number.
func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 159)
	serial, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return nil, fmt.Errorf("generate certificate serial number: %w", err)
	}
	if serial.Sign() == 0 {
		return nil, errors.New("generated certificate serial number was zero")
	}
	return serial, nil
}

// sorted returns a copy of strings in stable sorted order.
func sorted(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

// sortedIPs returns IP addresses in stable sorted order.
func sortedIPs(values []net.IP) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, value.String())
	}
	sort.Strings(out)
	return out
}

// equalStrings compares two string slices for exact equality.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// hasDuplicates reports whether a string slice contains duplicate values.
func hasDuplicates(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}
