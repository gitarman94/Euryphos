package pki

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"
)

const (
	// MaxCRLBytes bounds certificate-revocation-list input before parsing.
	MaxCRLBytes = 1 << 20
	// MaxCRLEntries bounds memory and CPU spent processing one revocation list.
	MaxCRLEntries = 4096
	// MaxCRLValidity prevents an accidentally issued list from remaining current indefinitely.
	MaxCRLValidity = 30 * 24 * time.Hour
	revocationClockSkew = 5 * time.Minute
)

type RevokedCertificate struct {
	SerialNumber   *big.Int
	RevocationTime time.Time
	ReasonCode     int
}

type RevocationListMetadata struct {
	Issuer       string    `json:"issuer"`
	Number       string    `json:"number"`
	ThisUpdate   time.Time `json:"this_update"`
	NextUpdate   time.Time `json:"next_update"`
	RevokedCount int       `json:"revoked_count"`
}

// CreateCertificateRevocationList creates a bounded CRL using the online
// issuing intermediate. The offline root key is never needed or accepted.
func CreateCertificateRevocationList(
	issuerCertificatePEM, issuerPrivateKeyPEM []byte,
	entries []RevokedCertificate, number *big.Int,
	thisUpdate, nextUpdate time.Time,
) ([]byte, error) {
	if len(entries) > MaxCRLEntries {
		return nil, errors.New("revocation list exceeds the entry limit")
	}
	if number == nil || number.Sign() <= 0 || len(number.Bytes()) > 20 {
		return nil, errors.New("revocation list number must be a positive integer of at most 20 bytes")
	}
	if thisUpdate.IsZero() || nextUpdate.IsZero() || !nextUpdate.After(thisUpdate) ||
		nextUpdate.Sub(thisUpdate) > MaxCRLValidity {
		return nil, errors.New("revocation list validity window is invalid or exceeds 30 days")
	}
	issuer, err := parseSingleCertificate(issuerCertificatePEM, "CRL issuer certificate")
	if err != nil {
		return nil, err
	}
	key, err := parsePrivateKey(issuerPrivateKeyPEM)
	if err != nil {
		return nil, err
	}
	if err := validateSigningCA(issuer, key, thisUpdate); err != nil {
		return nil, fmt.Errorf("CRL issuer is not usable: %w", err)
	}
	if issuer.KeyUsage&x509.KeyUsageCRLSign == 0 {
		return nil, errors.New("CRL issuer certificate does not permit CRL signing")
	}

	seen := make(map[string]struct{}, len(entries))
	revoked := make([]x509.RevocationListEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.SerialNumber == nil || entry.SerialNumber.Sign() <= 0 || len(entry.SerialNumber.Bytes()) > 20 {
			return nil, errors.New("revoked certificate serial number is invalid")
		}
		if entry.RevocationTime.IsZero() || entry.RevocationTime.After(thisUpdate.Add(revocationClockSkew)) {
			return nil, errors.New("revocation time is missing or later than the CRL issue time")
		}
		if entry.ReasonCode < 0 || entry.ReasonCode > 10 || entry.ReasonCode == 7 || entry.ReasonCode == 8 {
			return nil, errors.New("revocation reason code is invalid")
		}
		serial := entry.SerialNumber.Text(16)
		if _, exists := seen[serial]; exists {
			return nil, errors.New("revocation list contains a duplicate certificate serial number")
		}
		seen[serial] = struct{}{}
		revoked = append(revoked, x509.RevocationListEntry{
			SerialNumber: new(big.Int).Set(entry.SerialNumber),
			RevocationTime: entry.RevocationTime.UTC(),
			ReasonCode: entry.ReasonCode,
		})
	}
	sort.Slice(revoked, func(i, j int) bool {
		return revoked[i].SerialNumber.Cmp(revoked[j].SerialNumber) < 0
	})
	template := &x509.RevocationList{
		Number: new(big.Int).Set(number),
		ThisUpdate: thisUpdate.UTC(),
		NextUpdate: nextUpdate.UTC(),
		RevokedCertificateEntries: revoked,
	}
	der, err := x509.CreateRevocationList(rand.Reader, template, issuer, key)
	if err != nil {
		return nil, fmt.Errorf("create signed certificate revocation list: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "X509 CRL", Bytes: der}), nil
}

// ValidateCertificateRevocation requires an explicit current CRL from the
// certificate's direct issuing CA. Missing, stale, malformed, mismatched or
// invalidly signed lists fail closed; this function performs no network fetch.
func ValidateCertificateRevocation(
	leafCertificatePEM, issuerCertificatePEM, crlPEM []byte, now time.Time,
) (RevocationListMetadata, error) {
	var metadata RevocationListMetadata
	if now.IsZero() {
		return metadata, errors.New("revocation validation time is required")
	}
	if len(crlPEM) == 0 || len(crlPEM) > MaxCRLBytes {
		return metadata, errors.New("certificate revocation list is empty or exceeds the size limit")
	}
	leaf, err := parseSingleCertificate(leafCertificatePEM, "revoked leaf certificate")
	if err != nil {
		return metadata, err
	}
	issuer, err := parseSingleCertificate(issuerCertificatePEM, "CRL issuer certificate")
	if err != nil {
		return metadata, err
	}
	if leaf.IsCA || leaf.CheckSignatureFrom(issuer) != nil {
		return metadata, errors.New("leaf certificate is not directly issued by the supplied CRL issuer")
	}
	if !issuer.IsCA || !issuer.BasicConstraintsValid || issuer.KeyUsage&x509.KeyUsageCRLSign == 0 {
		return metadata, errors.New("CRL issuer is not a valid CA permitted to sign revocation lists")
	}
	block, rest := pem.Decode(crlPEM)
	if block == nil || block.Type != "X509 CRL" || len(bytes.TrimSpace(rest)) != 0 {
		return metadata, errors.New("certificate revocation list PEM is malformed or contains trailing data")
	}
	crl, err := x509.ParseRevocationList(block.Bytes)
	if err != nil {
		return metadata, errors.New("certificate revocation list is malformed")
	}
	if crl.Issuer.String() != issuer.Subject.String() || crl.CheckSignatureFrom(issuer) != nil {
		return metadata, errors.New("certificate revocation list issuer or signature is invalid")
	}
	if crl.Number == nil || crl.Number.Sign() <= 0 || len(crl.Number.Bytes()) > 20 {
		return metadata, errors.New("certificate revocation list number is invalid")
	}
	if crl.ThisUpdate.IsZero() || crl.NextUpdate.IsZero() || crl.ThisUpdate.After(now.Add(revocationClockSkew)) ||
		!crl.NextUpdate.After(now) || crl.NextUpdate.Sub(crl.ThisUpdate) > MaxCRLValidity {
		return metadata, errors.New("certificate revocation list is not currently valid")
	}
	if len(crl.RevokedCertificateEntries) > MaxCRLEntries {
		return metadata, errors.New("certificate revocation list exceeds the entry limit")
	}
	if len(issuer.SubjectKeyId) > 0 && len(crl.AuthorityKeyId) > 0 &&
		!bytes.Equal(issuer.SubjectKeyId, crl.AuthorityKeyId) {
		return metadata, errors.New("certificate revocation list authority key identifier does not match its issuer")
	}
	metadata = RevocationListMetadata{
		Issuer: issuer.Subject.String(),
		Number: crl.Number.Text(10),
		ThisUpdate: crl.ThisUpdate.UTC(),
		NextUpdate: crl.NextUpdate.UTC(),
		RevokedCount: len(crl.RevokedCertificateEntries),
	}
	for _, entry := range crl.RevokedCertificateEntries {
		if entry.SerialNumber == nil || entry.SerialNumber.Sign() <= 0 || len(entry.SerialNumber.Bytes()) > 20 {
			return RevocationListMetadata{}, errors.New("certificate revocation list contains an invalid serial number")
		}
		if entry.SerialNumber.Cmp(leaf.SerialNumber) == 0 {
			return metadata, errors.New("certificate has been revoked")
		}
	}
	return metadata, nil
}
