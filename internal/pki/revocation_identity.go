package pki

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"sort"
	"time"
)

// InspectCertificateRevocationList validates the issuer, signature, CRL
// number, bounded entry count and current validity window without requiring a
// particular leaf certificate.
func InspectCertificateRevocationList(issuerCertificatePEM, crlPEM []byte, now time.Time) (RevocationListMetadata, error) {
	return inspectCertificateRevocationList(issuerCertificatePEM, crlPEM, now, true)
}

// ListRevokedCertificateSerials returns normalized lowercase hexadecimal
// serials from a current, issuer/signature-verified CRL. Callers use this only
// to match durable certificate metadata; raw certificates and JWTs are not
// required or retained.
func ListRevokedCertificateSerials(issuerCertificatePEM, crlPEM []byte, now time.Time) ([]string, RevocationListMetadata, error) {
	metadata, err := InspectCertificateRevocationList(issuerCertificatePEM, crlPEM, now)
	if err != nil {
		return nil, RevocationListMetadata{}, err
	}
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, RevocationListMetadata{}, errors.New("certificate revocation list PEM is malformed or contains trailing data")
	}
	crl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		return nil, RevocationListMetadata{}, errors.New("certificate revocation list is malformed")
	}
	serials := make([]string, 0, len(crl.RevokedCertificateEntries))
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber == nil || entry.SerialNumber.Sign() <= 0 {
			return nil, RevocationListMetadata{}, errors.New("certificate revocation list contains an invalid serial number")
		}
		serials = append(serials, entry.SerialNumber.Text(16))
	}
	sort.Strings(serials)
	return serials, metadata, nil
}

// InspectCertificateRevocationListForUpdate validates the CRL issuer,
// signature, number and entries but permits an expired nextUpdate. It is only
// for controlled recovery/update flows that preserve every existing entry;
// it must never be used to accept an identity for runtime use.
func InspectCertificateRevocationListForUpdate(issuerCertificatePEM, crlPEM []byte, now time.Time) (RevocationListMetadata, error) {
	return inspectCertificateRevocationList(issuerCertificatePEM, crlPEM, now, false)
}

// inspectCertificateRevocationList validates a CRL signature, issuer, number and validity interval.
func inspectCertificateRevocationList(issuerCertificatePEM, crlPEM []byte, now time.Time, requireCurrent bool) (RevocationListMetadata, error) {
	var metadata RevocationListMetadata
	if now.IsZero() || len(crlPEM) == 0 || len(crlPEM) > MaxCRLBytes {
		return metadata, errors.New("revocation list validation time or input size is invalid")
	}
	issuer, err := parseSingleCertificate(issuerCertificatePEM, "CRL issuer certificate")
	if err != nil { return metadata, err }
	if !issuer.IsCA || !issuer.BasicConstraintsValid || issuer.KeyUsage&x509.KeyUsageCRLSign == 0 ||
		now.Before(issuer.NotBefore) || !now.Before(issuer.NotAfter) {
		return metadata, errors.New("CRL issuer is not a currently valid CA permitted to sign revocation lists")
	}
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(bytes.TrimSpace(rest)) != 0 {
		return metadata, errors.New("certificate revocation list PEM is malformed or contains trailing data")
	}
	crl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil { return metadata, errors.New("certificate revocation list is malformed") }
	if crl.Issuer.String() != issuer.Subject.String() || crl.CheckSignatureFrom(issuer) != nil {
		return metadata, errors.New("certificate revocation list issuer or signature is invalid")
	}
	if crl.Number == nil || crl.Number.Sign() <= 0 || len(crl.Number.Bytes()) > 20 {
		return metadata, errors.New("certificate revocation list number is invalid")
	}
	if crl.ThisUpdate.IsZero() || crl.NextUpdate.IsZero() ||
		crl.ThisUpdate.After(now.Add(revocationClockSkew)) ||
		!crl.NextUpdate.After(crl.ThisUpdate) || crl.NextUpdate.Sub(crl.ThisUpdate) > MaxCRLValidity {
		return metadata, errors.New("certificate revocation list validity window is invalid")
	}
	if requireCurrent && !crl.NextUpdate.After(now) {
		return metadata, errors.New("certificate revocation list is stale")
	}
	if len(crl.RevokedCertificateEntries) > MaxCRLEntries {
		return metadata, errors.New("certificate revocation list exceeds the entry limit")
	}
	if len(issuer.SubjectKeyId) > 0 && len(crl.AuthorityKeyId) > 0 &&
		!bytes.Equal(issuer.SubjectKeyId, crl.AuthorityKeyId) {
		return metadata, errors.New("certificate revocation list authority key identifier does not match its issuer")
	}
	seen := make(map[string]struct{}, len(crl.RevokedCertificateEntries))
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber == nil || entry.SerialNumber.Sign() <= 0 || len(entry.SerialNumber.Bytes()) > 20 {
			return metadata, errors.New("certificate revocation list contains an invalid serial number")
		}
		serial := entry.SerialNumber.Text(16)
		if _, ok := seen[serial]; ok { return metadata, errors.New("certificate revocation list contains duplicate serial numbers") }
		seen[serial] = struct{}{}
	}
	metadata = RevocationListMetadata{
		Issuer: issuer.Subject.String(), Number: crl.Number.Text(10),
		ThisUpdate: crl.ThisUpdate.UTC(), NextUpdate: crl.NextUpdate.UTC(),
		RevokedCount: len(crl.RevokedCertificateEntries),
	}
	return metadata, nil
}

// ValidateIdentityCertificateWithCRL applies ordinary chain, identity and
// key validation, then requires a current CRL from the direct issuing CA.
// Customer-PKI callers must continue to opt into their own policy explicitly.
func ValidateIdentityCertificateWithCRL(certChainPEM, privateKeyPEM, trustBundlePEM, crlPEM []byte, identity Identity, now time.Time) (CertificateMetadata, RevocationListMetadata, error) {
	meta, err := ValidateIdentityCertificate(certChainPEM, privateKeyPEM, trustBundlePEM, identity, now)
	if err != nil { return CertificateMetadata{}, RevocationListMetadata{}, err }
	certs, err := parseCertificates(certChainPEM, maxCertificateChain, "certificate chain")
	if err != nil { return CertificateMetadata{}, RevocationListMetadata{}, err }
	if len(certs) < 2 {
		return CertificateMetadata{}, RevocationListMetadata{}, errors.New("Euryphos-issued identity chain does not include its direct issuing intermediate")
	}
	issuerPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certs[1].Raw})
	revocation, err := ValidateCertificateRevocation(pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE", Bytes:certs[0].Raw}), issuerPEM, crlPEM, now)
	if err != nil { return CertificateMetadata{}, revocation, fmt.Errorf("identity certificate revocation check failed: %w", err) }
	return meta, revocation, nil
}
