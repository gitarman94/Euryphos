//go:build linux

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"crypto/x509"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type maintenanceCRLStatus struct {
	Status string `json:"status"`
	Issuer string `json:"issuer,omitempty"`
	Number string `json:"number,omitempty"`
	ThisUpdate time.Time `json:"this_update,omitempty"`
	NextUpdate time.Time `json:"next_update,omitempty"`
	RevokedCount int `json:"revoked_count,omitempty"`
	ValidationError string `json:"validation_error,omitempty"`
}

type maintenanceCertificateSlot struct {
	ID        string
	Label     string
	Purpose   pki.Purpose
	Service   string
	Browser   bool
	AgentAPI  bool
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

type maintenanceCACertificateItem struct {
	Slot             string                  `json:"slot"`
	Label            string                  `json:"label"`
	ValidationStatus string                  `json:"validation_status"`
	ValidationError  string                  `json:"validation_error,omitempty"`
	ChainLength      int                     `json:"chain_length,omitempty"`
	DaysUntilExpiry  *int                    `json:"days_until_expiry,omitempty"`
	Metadata         pki.CertificateMetadata `json:"metadata"`
}

type maintenanceCertificateExpirySummary struct {
	InstalledCount            int `json:"installed_count"`
	ExpiredCount              int `json:"expired_count"`
	ExpiresWithin30DaysCount  int `json:"expires_within_30_days_count"`
	ExpiresWithin90DaysCount  int `json:"expires_within_90_days_count"`
	InvalidCount              int `json:"invalid_count"`
	MissingCACount            int `json:"missing_ca_count"`
}

// maintenanceCertificateSlots returns the protected certificate slots exposed by maintenance.
func maintenanceCertificateSlots() []maintenanceCertificateSlot {
	return []maintenanceCertificateSlot{
		{ID: "master-browser", Label: "Master browser HTTPS", Purpose: pki.PurposeBrowserHTTPS, Service: "master", Browser: true},
		{ID: "master-nats-client", Label: "Master-to-NATS client", Purpose: pki.PurposeInternalServiceClient, Service: "master"},
		{ID: "agent-api-server", Label: "Agent API mTLS server", Purpose: pki.PurposeInternalServiceServer, Service: "agent", AgentAPI: true},
		{ID: "nats-server", Label: "NATS server", Purpose: pki.PurposeInternalServiceServer, Service: "nats"},
		{ID: "nats-cluster-client", Label: "NATS cluster client", Purpose: pki.PurposeInternalServiceClient, Service: "nats"},
	}
}

// maintenanceCertificateInventory returns metadata for the installed protected certificates.
func (s *Server) maintenanceCertificateInventory(w http.ResponseWriter, r *http.Request) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		write(w, 503, response{"error": "certificate_store_unavailable"})
		return
	}
	// HTTPS is mandatory for every server launch; there is no enable/disable switch.
	httpsEnabled := true
	serverName := strings.TrimSpace(os.Getenv("EURYPHOS_HTTPS_SERVER_NAME"))
	agentMTLSEnabled, err := parseOptionalBoolean(os.Getenv("EURYPHOS_AGENT_MTLS_ENABLED"))
	if err != nil {
		write(w, 503, response{"error": "agent_mtls_configuration_invalid"})
		return
	}
	agentMTLSServerName := strings.TrimSpace(os.Getenv("EURYPHOS_AGENT_MTLS_SERVER_NAME"))
	now := time.Now().UTC()
	trustPEM, trustErr := store.ReadTrustedRoots()

	items := make([]maintenanceCertificateItem, 0, len(maintenanceCertificateSlots()))
	for _, slot := range maintenanceCertificateSlots() {
		item := inspectMaintenanceCertificate(store, slot, trustPEM, trustErr, httpsEnabled, serverName, agentMTLSEnabled, agentMTLSServerName, now)
		items = append(items, item)
	}
	caCertificates := inspectMaintenanceCACertificates(store, now)
	crlStatus := inspectMaintenanceCRL(store, now)
	caCertificateCount := countInstalledMaintenanceCACertificates(caCertificates)
	expirySummary := summarizeMaintenanceCertificateExpiry(items, caCertificates)
	write(w, 200, response{
		"generated_at": now.Format(time.RFC3339),
		"https_enabled": httpsEnabled,
		"https_server_name": serverName,
		"agent_mtls_enabled": agentMTLSEnabled,
		"agent_mtls_server_name": agentMTLSServerName,
		"items": items,
		"count": len(items),
		"ca_certificates": caCertificates,
		"crl_status": crlStatus,
		"ca_certificate_count": caCertificateCount,
		"expiry_summary": expirySummary,
		"private_keys_exposed": false,
	})
}

// inspectMaintenanceCertificate validates and describes an installed certificate.
func inspectMaintenanceCertificate(store *pki.ProtectedStore, slot maintenanceCertificateSlot, trustPEM []byte, trustErr error, httpsEnabled bool, serverName string, agentMTLSEnabled bool, agentMTLSServerName string, now time.Time) maintenanceCertificateItem {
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
	} else if slot.AgentAPI {
		if agentMTLSEnabled {
			item.ActivationStatus = "active"
		} else {
			item.ActivationStatus = "configured_inactive"
		}
		item.ConfiguredServerName = agentMTLSServerName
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
		if slot.Service == "nats" && errors.Is(err, os.ErrPermission) {
			item.ValidationStatus = "key_isolated"
			item.ValidationError = "the NATS private key is restricted to the dedicated NATS service account"
		} else {
			item.ValidationStatus = "key_unavailable"
			item.ValidationError = "the matching protected private-key slot could not be read"
		}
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

// maintenanceIdentityForCertificate returns the expected service identity for a certificate slot.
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

// internalServiceIdentityFromURI parses an internal service identity from its URI SAN.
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
	expectedURI := "spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/" + identity.Service
	if expectedURI != uri.String() {
		return pki.Identity{}, errors.New("service URI SAN is not canonical")
	}
	return identity, nil
}

// maintenancePublicCertificateMetadata returns safe public metadata for a certificate.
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

// intPointer returns a pointer to an integer value.
func intPointer(value int) *int {
	return &value
}

// inspectMaintenanceCRL validates and describes an installed certificate revocation list.
func inspectMaintenanceCRL(store *pki.ProtectedStore, now time.Time) maintenanceCRLStatus {
	status := maintenanceCRLStatus{Status: "unavailable"}
	if store == nil || now.IsZero() {
		status.ValidationError = "protected PKI store or validation time is unavailable"
		return status
	}
	chain, err := store.ReadCAChain()
	if err != nil {
		status.ValidationError = "installed issuing CA chain is unavailable"
		return status
	}
	block, _ := pem.Decode(chain)
	if block == nil || block.Type != "CERTIFICATE" {
		status.Status = "invalid"
		status.ValidationError = "installed issuing CA chain is malformed"
		return status
	}
	issuer, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		status.Status = "invalid"
		status.ValidationError = "installed issuing CA certificate is malformed"
		return status
	}
	crl, err := store.ReadCertificateRevocationList()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			status.Status = "not_initialized"
			status.ValidationError = "no internal CA revocation list is installed"
			return status
		}
		status.Status = "invalid"
		status.ValidationError = "protected internal CA revocation list could not be read safely"
		return status
	}
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuer.Raw})
	metadata, err := pki.InspectCertificateRevocationListForUpdate(issuerPEM, crl, now)
	if err != nil {
		status.Status = "invalid"
		status.ValidationError = "internal CA revocation list failed signature, issuer or structural validation"
		return status
	}
	status.Status = "current"
	if !metadata.NextUpdate.After(now) {
		status.Status = "stale"
		status.ValidationError = "internal CA revocation list has passed its nextUpdate time"
	}
	status.Issuer = metadata.Issuer
	status.Number = metadata.Number
	status.ThisUpdate = metadata.ThisUpdate
	status.NextUpdate = metadata.NextUpdate
	status.RevokedCount = metadata.RevokedCount
	return status
}

// inspectMaintenanceCACertificates returns metadata for installed CA certificates.
func inspectMaintenanceCACertificates(store *pki.ProtectedStore, now time.Time) []maintenanceCACertificateItem {
	items := make([]maintenanceCACertificateItem, 0, 2)
	if store == nil {
		return append(items, maintenanceCACertificateItem{
			Slot: "trusted-roots", Label: "Trusted root CA bundle",
			ValidationStatus: "unavailable",
			ValidationError: "protected PKI store is not configured",
		})
	}
	rootsPEM, rootsErr := store.ReadTrustedRoots()
	if rootsErr != nil {
		status := "unavailable"
		if errors.Is(rootsErr, os.ErrNotExist) {
			status = "not_installed"
		}
		items = append(items, maintenanceCACertificateItem{
			Slot: "trusted-roots", Label: "Trusted root CA bundle",
			ValidationStatus: status,
			ValidationError: "protected trusted-root bundle could not be read",
		})
	} else {
		roots, parseErr := parseCertificatePEM(rootsPEM, maxTrustedRoots, "trusted root bundle")
		if parseErr != nil || len(roots) == 0 {
			items = append(items, maintenanceCACertificateItem{
				Slot: "trusted-roots", Label: "Trusted root CA bundle",
				ValidationStatus: "malformed",
				ValidationError: "stored trusted-root bundle is not valid bounded CA PEM",
			})
		} else {
			for index, root := range roots {
				item := inspectMaintenanceCACertificate(
					fmt.Sprintf("trusted-root-%d", index+1),
					fmt.Sprintf("Trusted root CA %d", index+1),
					root, 1, now,
				)
				if !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 {
					item.ValidationStatus = "invalid_ca"
					item.ValidationError = "trusted root entry is not a certificate-signing CA"
				}
				items = append(items, item)
			}
		}
	}

	chainPEM, chainErr := store.ReadCAChain()
	if chainErr != nil {
		status := "unavailable"
		if errors.Is(chainErr, os.ErrNotExist) {
			status = "not_installed"
		}
		items = append(items, maintenanceCACertificateItem{
			Slot: "online-intermediate", Label: "Online issuing intermediate",
			ValidationStatus: status,
			ValidationError: "protected online issuing certificate chain could not be read",
		})
		return items
	}
	chain, parseErr := parseCertificatePEM(chainPEM, maxCertificateChain, "online CA chain")
	if parseErr != nil || len(chain) == 0 {
		items = append(items, maintenanceCACertificateItem{
			Slot: "online-intermediate", Label: "Online issuing intermediate",
			ValidationStatus: "malformed",
			ValidationError: "stored online issuing chain is not valid bounded CA PEM",
		})
		return items
	}
	intermediate := chain[0]
	item := inspectMaintenanceCACertificate(
		"online-intermediate", "Online issuing intermediate",
		intermediate, len(chain), now,
	)
	if !intermediate.IsCA || !intermediate.BasicConstraintsValid || intermediate.KeyUsage&x509.KeyUsageCertSign == 0 {
		item.ValidationStatus = "invalid_ca"
		item.ValidationError = "online issuing certificate is not a certificate-signing CA"
		items = append(items, item)
		return items
	}
	if rootsErr != nil {
		item.ValidationStatus = "trust_unavailable"
		item.ValidationError = "trusted-root bundle is unavailable; intermediate chain cannot be verified"
		items = append(items, item)
		return items
	}
	roots, rootParseErr := parseCertificatePEM(rootsPEM, maxTrustedRoots, "trusted root bundle")
	if rootParseErr != nil || len(roots) == 0 {
		item.ValidationStatus = "trust_unavailable"
		item.ValidationError = "trusted-root bundle is malformed or empty; intermediate chain cannot be verified"
		items = append(items, item)
		return items
	}
	rootPool := x509.NewCertPool()
	for _, root := range roots {
		if root.IsCA && root.BasicConstraintsValid && root.KeyUsage&x509.KeyUsageCertSign != 0 {
			rootPool.AddCert(root)
		}
	}
	intermediatePool := x509.NewCertPool()
	for _, certificate := range chain[1:] {
		if certificate.IsCA && certificate.BasicConstraintsValid && certificate.KeyUsage&x509.KeyUsageCertSign != 0 {
			intermediatePool.AddCert(certificate)
		}
	}
	if _, verifyErr := intermediate.Verify(x509.VerifyOptions{
		Roots: rootPool, Intermediates: intermediatePool,
		CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); verifyErr != nil {
		if now.Before(intermediate.NotBefore) {
			item.ValidationStatus = "not_yet_valid"
			item.ValidationError = "online intermediate validity has not started"
		} else if !now.Before(intermediate.NotAfter) {
			item.ValidationStatus = "expired"
			item.ValidationError = "online intermediate validity has ended"
		} else {
			item.ValidationStatus = "invalid_or_untrusted"
			item.ValidationError = "online intermediate chain does not validate to the protected trusted-root bundle"
		}
	} else {
		item.ValidationStatus = maintenanceCAExpiryStatus(intermediate.NotAfter.Sub(now))
	}
	items = append(items, item)
	return items
}

// inspectMaintenanceCACertificate validates and describes one CA certificate.
func inspectMaintenanceCACertificate(slot, label string, certificate *x509.Certificate, chainLength int, now time.Time) maintenanceCACertificateItem {
	item := maintenanceCACertificateItem{
		Slot: slot, Label: label, ChainLength: chainLength,
		ValidationStatus: "invalid_ca",
	}
	if certificate == nil {
		item.ValidationStatus = "malformed"
		item.ValidationError = "certificate is unavailable"
		return item
	}
	item.Metadata = maintenancePublicCertificateMetadata(certificate)
	remaining := certificate.NotAfter.Sub(now)
	item.DaysUntilExpiry = intPointer(int(math.Ceil(remaining.Hours() / 24)))
	switch {
	case !certificate.IsCA || !certificate.BasicConstraintsValid || certificate.KeyUsage&x509.KeyUsageCertSign == 0:
		item.ValidationStatus = "invalid_ca"
		item.ValidationError = "certificate is not a certificate-signing CA"
	case now.Before(certificate.NotBefore):
		item.ValidationStatus = "not_yet_valid"
		item.ValidationError = "CA certificate validity has not started"
	case remaining <= 0:
		item.ValidationStatus = "expired"
		item.ValidationError = "CA certificate validity has ended"
	default:
		item.ValidationStatus = maintenanceCAExpiryStatus(remaining)
	}
	return item
}

// maintenanceCAExpiryStatus classifies a CA certificate by its expiry window.
func maintenanceCAExpiryStatus(remaining time.Duration) string {
	switch {
	case remaining <= 0:
		return "expired"
	case remaining <= 30*24*time.Hour:
		return "expires_within_30_days"
	case remaining <= 90*24*time.Hour:
		return "expires_within_90_days"
	default:
		return "valid"
	}
}

// countInstalledMaintenanceCACertificates counts installed CA certificates in the protected store.
func countInstalledMaintenanceCACertificates(items []maintenanceCACertificateItem) int {
	count := 0
	for _, item := range items {
		if item.Metadata.FingerprintSHA256 != "" {
			count++
		}
	}
	return count
}

// summarizeMaintenanceCertificateExpiry summarizes certificate expiry status for maintenance.
func summarizeMaintenanceCertificateExpiry(leaves []maintenanceCertificateItem, caCertificates []maintenanceCACertificateItem) maintenanceCertificateExpirySummary {
	summary := maintenanceCertificateExpirySummary{}
	record := func(status string, installed bool, ca bool) {
		if installed {
			summary.InstalledCount++
		}
		switch status {
		case "expired":
			summary.ExpiredCount++
		case "expires_within_30_days":
			summary.ExpiresWithin30DaysCount++
		case "expires_within_90_days":
			summary.ExpiresWithin90DaysCount++
		case "invalid_ca", "invalid_identity", "invalid_or_untrusted",
			"invalid_for_configured_name", "trust_unavailable", "key_unavailable",
			"malformed", "not_yet_valid", "unavailable":
			summary.InvalidCount++
		case "not_installed":
			if ca {
				summary.MissingCACount++
			}
		}
	}
	for _, item := range leaves {
		record(item.ValidationStatus, item.Metadata.FingerprintSHA256 != "", false)
	}
	for _, item := range caCertificates {
		record(item.ValidationStatus, item.Metadata.FingerprintSHA256 != "", true)
	}
	return summary
}
