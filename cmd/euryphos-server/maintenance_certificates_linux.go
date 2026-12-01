//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"crypto/x509"
	"errors"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type maintenanceCertificateSlot struct {
	ID        string
	Label     string
	Purpose   pki.Purpose
	Service   string
	Browser   bool
}

type maintenanceCertificateItem struct {
	Slot                 string                `json:"slot"`
	Label                string                `json:"label"`
	Purpose              pki.Purpose           `json:"purpose"`
	ActivationStatus     string                `json:"activation_status"`
	ValidationStatus     string                `json:"validation_status"`
	ValidationError      string                `json:"validation_error,omitempty"`
	ConfiguredServerName string                `json:"configured_server_name,omitempty"`
	ChainLength          int                   `json:"chain_length,omitempty"`
	DaysUntilExpiry      *int                  `json:"days_until_expiry,omitempty"`
	Metadata             pki.CertificateMetadata `json:"metadata"`
}

func maintenanceCertificateSlots() []maintenanceCertificateSlot {
	return []maintenanceCertificateSlot{
		{ID: "master-browser", Label: "Master browser HTTPS", Purpose: pki.PurposeBrowserHTTPS, Service: "master", Browser: true},
		{ID: "master-nats-client", Label: "Master-to-NATS client", Purpose: pki.PurposeInternalServiceClient, Service: "master"},
		{ID: "nats-server", Label: "NATS server", Purpose: pki.PurposeInternalServiceServer, Service: "nats"},
		{ID: "nats-cluster-client", Label: "NATS cluster client", Purpose: pki.PurposeInternalServiceClient, Service: "nats"},
	}
}

func (s *Server) maintenanceCertificateInventory(w http.ResponseWriter, r *http.Request) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		write(w, 503, response{"error": "certificate_store_unavailable"})
		return
	}
	httpsEnabled, err := parseHTTPSEnabled(os.Getenv("EURYPHOS_HTTPS_ENABLED"))
	if err != nil {
		write(w, 503, response{"error": "https_configuration_invalid"})
		return
	}
	serverName := strings.TrimSpace(os.Getenv("EURYPHOS_HTTPS_SERVER_NAME"))
	now := time.Now().UTC()
	trustPEM, trustErr := store.ReadTrustedRoots()

	items := make([]maintenanceCertificateItem, 0, len(maintenanceCertificateSlots()))
	for _, slot := range maintenanceCertificateSlots() {
		item := inspectMaintenanceCertificate(store, slot, trustPEM, trustErr, httpsEnabled, serverName, now)
		items = append(items, item)
	}
	write(w, 200, response{
		"generated_at": now.Format(time.RFC3339),
		"https_enabled": httpsEnabled,
		"https_server_name": serverName,
		"items": items,
		"count": len(items),
		"private_keys_exposed": false,
	})
}

func inspectMaintenanceCertificate(store *pki.ProtectedStore, slot maintenanceCertificateSlot, trustPEM []byte, trustErr error, httpsEnabled bool, serverName string, now time.Time) maintenanceCertificateItem {
	item := maintenanceCertificateItem{
		Slot: slot.ID, Label: slot.Label, Purpose: slot.Purpose,
		ActivationStatus: "inactive",
		ValidationStatus: "not_installed",
	}
	if slot.Browser {
		if httpsEnabled {
			item.ActivationStatus = "active"
		} else {
			item.ActivationStatus = "configured_inactive"
		}
		item.ConfiguredServerName = serverName
	} else {
		item.ActivationStatus = "inactive_runtime_not_implemented"
	}

	var certPEM, keyPEM []byte
	var identity pki.Identity
	var err error
	if slot.Browser {
		certPEM, err = store.ReadMasterCertificate()
	} else {
		// Identity directory names are fixed by service and purpose. The
		// placeholder identifiers satisfy the typed API but do not affect the
		// fixed directory mapping used by ProtectedStore.
		identity = pki.Identity{
			Purpose: slot.Purpose, Service: slot.Service,
			DeploymentID: "inventory", NodeID: "inventory",
		}
		if slot.Purpose == pki.PurposeInternalServiceServer {
			identity.DNSNames = []string{"inventory.invalid"}
		}
		certPEM, err = store.ReadIdentityCertificate(identity)
	}
	if errors.Is(err, os.ErrNotExist) {
		return item
	}
	if err != nil {
		item.ValidationStatus = "unavailable"
		item.ValidationError = "protected certificate file could not be read or its storage permissions failed validation"
		return item
	}

	chain, parseErr := parseCertificatePEM(certPEM, maxCertificateChain, "certificate chain")
	if parseErr != nil || len(chain) == 0 {
		item.ValidationStatus = "malformed"
		item.ValidationError = "stored certificate chain is not valid bounded PEM"
		return item
	}
	leaf := chain[0]
	item.ChainLength = len(chain)
	item.Metadata = maintenancePublicCertificateMetadata(leaf)

	identity, err = maintenanceIdentityForCertificate(slot, leaf)
	if err != nil {
		item.ValidationStatus = "invalid_identity"
		item.ValidationError = "certificate SAN identity does not match the expected Euryphos role"
		return item
	}
	if slot.Browser {
		keyPEM, err = store.ReadMasterKey()
	} else {
		keyPEM, err = store.ReadIdentityKey(identity)
	}
	if err != nil {
		item.ValidationStatus = "key_unavailable"
		item.ValidationError = "the matching protected private-key slot could not be read"
		return item
	}
	defer wipeTLSMaterial(keyPEM)

	remaining := leaf.NotAfter.Sub(now)
	daysRemaining := int(math.Ceil(remaining.Hours() / 24))
	item.DaysUntilExpiry = intPointer(daysRemaining)
	switch {
	case now.Before(leaf.NotBefore):
		item.ValidationStatus = "not_yet_valid"
		item.ValidationError = "certificate validity has not started"
		return item
	case remaining <= 0:
		item.ValidationStatus = "expired"
		item.ValidationError = "certificate validity has ended"
		return item
	case trustErr != nil:
		item.ValidationStatus = "trust_unavailable"
		item.ValidationError = "the protected trusted-root bundle could not be read"
		return item
	}

	_, validationErr := pki.ValidateIdentityCertificate(certPEM, keyPEM, trustPEM, identity, now)
	if validationErr != nil {
		item.ValidationStatus = "invalid_or_untrusted"
		item.ValidationError = validationErr.Error()
		return item
	}
	if slot.Browser && httpsEnabled {
		if serverName == "" {
			item.ValidationStatus = "invalid_for_configured_name"
			item.ValidationError = "HTTPS is enabled but its configured server name is empty"
			return item
		}
		if _, tlsErr := browserTLSConfigFromMaterial(certPEM, keyPEM, trustPEM, serverName, now); tlsErr != nil {
			item.ValidationStatus = "invalid_for_configured_name"
			item.ValidationError = tlsErr.Error()
			return item
		}
	}
	switch {
	case remaining <= 30*24*time.Hour:
		item.ValidationStatus = "expires_within_30_days"
	case remaining <= 90*24*time.Hour:
		item.ValidationStatus = "expires_within_90_days"
	default:
		item.ValidationStatus = "valid"
	}
	return item
}

func maintenanceIdentityForCertificate(slot maintenanceCertificateSlot, certificate *x509.Certificate) (pki.Identity, error) {
	if certificate == nil {
		return pki.Identity{}, errors.New("certificate is unavailable")
	}
	ips := make([]string, 0, len(certificate.IPAddresses))
	for _, ip := range certificate.IPAddresses {
		ips = append(ips, ip.String())
	}
	if slot.Browser {
		if len(certificate.URIs) != 0 {
			return pki.Identity{}, errors.New("browser certificate must not contain URI SANs")
		}
		identity := pki.Identity{
			Purpose: pki.PurposeBrowserHTTPS, Service: "master",
			DNSNames: append([]string(nil), certificate.DNSNames...), IPAddresses: ips,
		}
		return identity, identity.Validate()
	}
	if len(certificate.URIs) != 1 || certificate.URIs[0] == nil {
		return pki.Identity{}, errors.New("internal service certificate must contain one URI SAN")
	}
	identity, err := internalServiceIdentityFromURI(certificate.URIs[0], slot)
	if err != nil {
		return pki.Identity{}, err
	}
	identity.DNSNames = append([]string(nil), certificate.DNSNames...)
	identity.IPAddresses = ips
	return identity, identity.Validate()
}

func internalServiceIdentityFromURI(uri *url.URL, slot maintenanceCertificateSlot) (pki.Identity, error) {
	if uri == nil || uri.Scheme != "spiffe" || uri.Host != "euryphos" ||
		uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" || uri.ForceQuery {
		return pki.Identity{}, errors.New("invalid Euryphos service URI SAN")
	}
	parts := strings.Split(strings.TrimPrefix(uri.Path, "/"), "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] != slot.Service {
		return pki.Identity{}, errors.New("service URI SAN does not identify the expected role")
	}
	identity := pki.Identity{
		Purpose: slot.Purpose, Service: slot.Service,
		DeploymentID: parts[0], NodeID: parts[1],
	}
	if err := identity.Validate(); err != nil {
		return pki.Identity{}, err
	}
	expectedURI := "spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/" + identity.Service
	if expectedURI != uri.String() {
		return pki.Identity{}, errors.New("service URI SAN is not canonical")
	}
	return identity, nil
}

func maintenancePublicCertificateMetadata(leaf *x509.Certificate) pki.CertificateMetadata {
	digest := sha256.Sum256(leaf.Raw)
	metadata := pki.CertificateMetadata{
		FingerprintSHA256: strings.ToUpper(hex.EncodeToString(digest[:])),
		SerialNumber: strings.ToUpper(leaf.SerialNumber.Text(16)),
		Subject: leaf.Subject.String(),
		Issuer: leaf.Issuer.String(),
		NotBefore: leaf.NotBefore.UTC(),
		NotAfter: leaf.NotAfter.UTC(),
		DNSNames: append([]string(nil), leaf.DNSNames...),
	}
	for _, ip := range leaf.IPAddresses {
		metadata.IPAddresses = append(metadata.IPAddresses, ip.String())
	}
	for _, uri := range leaf.URIs {
		if uri != nil {
			metadata.URISANs = append(metadata.URISANs, uri.String())
		}
	}
	sort.Strings(metadata.DNSNames)
	sort.Strings(metadata.IPAddresses)
	sort.Strings(metadata.URISANs)
	return metadata
}

func intPointer(value int) *int {
	return &value
}

