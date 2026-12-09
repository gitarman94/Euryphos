//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
	_ "modernc.org/sqlite"
)

const (
	euryphosEnvironmentFile  = "/etc/euryphos/euryphos.env"
	euryphosDefaultDatabase  = "/var/lib/euryphos/data/euryphos.db"
	endpointDeviceCommonName = "Euryphos agent endpoint_device"
)

var euryphosUUIDPattern = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

// revokeRetiredEndpointIdentityFromSystem verifies the retired rotation in the
// Master SQLite database before allowing the root-only helper to sign a CRL.
func revokeRetiredEndpointIdentityFromSystem(store *pki.ProtectedStore, issuer, issuerKey []byte, request revokeIdentityRequest, now time.Time) (revokeIdentityResult, error) {
	var result revokeIdentityResult
	databasePath, err := configuredEuryphosDatabasePath()
	if err != nil {
		return result, err
	}
	db, err := openEuryphosDatabaseReadOnly(databasePath)
	if err != nil {
		return result, err
	}
	defer db.Close()
	return revokeRetiredEndpointIdentityFromStore(db, store, issuer, issuerKey, request, now)
}

// configuredEuryphosDatabasePath reads the database path from the protected
// service environment file without evaluating it as shell code.
func configuredEuryphosDatabasePath() (string, error) {
	info, err := os.Lstat(euryphosEnvironmentFile)
	if err != nil {
		return "", fmt.Errorf("inspect protected Euryphos environment file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 64<<10 {
		return "", errors.New("Euryphos environment file must be a bounded root-only regular file")
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != 0 {
		return "", errors.New("Euryphos environment file must be owned by root")
	}
	payload, err := os.ReadFile(euryphosEnvironmentFile)
	if err != nil {
		return "", fmt.Errorf("read protected Euryphos environment file: %w", err)
	}
	path := ""
	for _, line := range strings.Split(string(payload), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "EURYPHOS_DB_PATH=") {
			continue
		}
		if path != "" {
			return "", errors.New("Euryphos environment file contains duplicate database path settings")
		}
		path = strings.TrimSpace(strings.TrimPrefix(line, "EURYPHOS_DB_PATH="))
	}
	if path == "" {
		path = euryphosDefaultDatabase
	}
	if len(path) > 4096 || !filepath.IsAbs(path) || filepath.Clean(path) != path ||
		!strings.HasPrefix(path, "/var/lib/euryphos/") ||
		strings.ContainsAny(path, "\x00\r\n'\"$") {
		return "", errors.New("configured Euryphos SQLite database path is invalid or outside the protected data directory")
	}
	for directory := filepath.Dir(path); directory != "/"; directory = filepath.Dir(directory) {
		directoryInfo, statErr := os.Lstat(directory)
		if statErr != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("configured Euryphos SQLite database directory is missing or unsafe")
		}
	}
	databaseInfo, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("inspect configured Euryphos SQLite database: %w", err)
	}
	if !databaseInfo.Mode().IsRegular() || databaseInfo.Mode()&os.ModeSymlink != 0 ||
		databaseInfo.Mode().Perm()&0o077 != 0 || databaseInfo.Size() <= 0 {
		return "", errors.New("configured Euryphos SQLite database must be a private regular file")
	}
	return path, nil
}

// openEuryphosDatabaseReadOnly opens the Master database without write access.
func openEuryphosDatabaseReadOnly(path string) (*sql.DB, error) {
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "query_only(1)")
	db, err := sql.Open("sqlite", uri+"?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("open Euryphos SQLite database read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect to Euryphos SQLite database read-only: %w", err)
	}
	return db, nil
}

// revokeRetiredEndpointIdentityFromStore revokes only an exact prior identity
// stored on an activated, finalized, non-rolled-back device certificate rotation.
func revokeRetiredEndpointIdentityFromStore(db *sql.DB, store *pki.ProtectedStore, issuer, issuerKey []byte, request revokeIdentityRequest, now time.Time) (revokeIdentityResult, error) {
	var result revokeIdentityResult
	if db == nil || store == nil || now.IsZero() {
		return result, errors.New("read-only Master database, protected PKI store and validation time are required")
	}
	if request.Slot != "endpoint-device" || !euryphosUUIDPattern.MatchString(request.DeviceID) ||
		!euryphosUUIDPattern.MatchString(request.RotationID) {
		return result, errors.New("retired endpoint revocation requires canonical device and rotation UUIDs")
	}
	if len(request.CertificateChainPEM) == 0 || len(request.CertificateChainPEM) > 32<<10 {
		return result, errors.New("retired endpoint certificate chain is empty or exceeds the size limit")
	}
	serial, ok := new(big.Int).SetString(strings.TrimSpace(request.SerialNumber), 16)
	if !ok || serial.Sign() <= 0 || len(serial.Bytes()) > 20 {
		return result, errors.New("certificate serial number must be positive hexadecimal")
	}
	fingerprint := strings.ToUpper(strings.TrimSpace(request.FingerprintSHA256))
	if len(fingerprint) != 64 {
		return result, errors.New("certificate fingerprint must be a 64-character SHA-256 hex value")
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return result, errors.New("certificate fingerprint must be hexadecimal")
	}
	if strings.TrimSpace(request.ExpectedCRLNumber) == "" {
		return result, errors.New("expected current CRL number is required")
	}
	if request.ReasonCode < 0 || request.ReasonCode > 10 || request.ReasonCode == 7 || request.ReasonCode == 8 {
		return result, errors.New("revocation reason code is invalid")
	}

	certificates, err := parsePEMCertificateChain(request.CertificateChainPEM)
	if err != nil || len(certificates) != 2 {
		return result, errors.New("retired endpoint certificate chain must contain exactly a leaf and its issuing intermediate")
	}
	leaf := certificates[0]
	issuerBlock, rest := pem.Decode(issuer)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		return result, errors.New("installed endpoint issuing intermediate is malformed")
	}
	installedIssuer, err := x509.ParseCertificate(issuerBlock.Bytes)
	if err != nil || !bytes.Equal(certificates[1].Raw, installedIssuer.Raw) {
		return result, errors.New("retired endpoint certificate is not issued by the installed Euryphos intermediate")
	}
	if err := leaf.CheckSignatureFrom(installedIssuer); err != nil {
		return result, errors.New("retired endpoint certificate signature does not verify against the installed intermediate")
	}
	deviceID, err := endpointDeviceIDFromRetiredCertificate(leaf)
	if err != nil || deviceID != request.DeviceID {
		return result, errors.New("retired endpoint certificate does not contain the reviewed device identity")
	}
	digest := sha256.Sum256(leaf.Raw)
	actualFingerprint := strings.ToUpper(hex.EncodeToString(digest[:]))
	if actualFingerprint != fingerprint || leaf.SerialNumber.Cmp(serial) != 0 {
		return result, errors.New("retired endpoint certificate serial or fingerprint does not match the approved review")
	}

	var storedChain, storedSerial, storedFingerprint, issuedAtText, expiresAtText, finalizedAtText, rotationStatus, rolledBackAt string
	err = db.QueryRow(
		"SELECT previous_certificate_chain_pem,previous_serial_number," +
			"previous_fingerprint_sha256,previous_issued_at,previous_expires_at,finalized_at," +
			"status,COALESCE(rolled_back_at,'') " +
			"FROM device_certificate_rotations WHERE id=? AND device_id=?",
		request.RotationID, request.DeviceID,
	).Scan(&storedChain, &storedSerial, &storedFingerprint, &issuedAtText, &expiresAtText,
		&finalizedAtText, &rotationStatus, &rolledBackAt)
	if err != nil {
		return result, errors.New("certificate is not present in the Master retired-device rotation inventory")
	}
	if rotationStatus != "activated" || finalizedAtText == "" || rolledBackAt != "" ||
		!bytes.Equal([]byte(storedChain), request.CertificateChainPEM) ||
		!strings.EqualFold(storedSerial, request.SerialNumber) ||
		!strings.EqualFold(storedFingerprint, fingerprint) {
		return result, errors.New("Master database does not confirm this exact certificate as a finalized retired identity")
	}
	issuedAt, issuedErr := time.Parse(time.RFC3339Nano, issuedAtText)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, expiresAtText)
	finalizedAt, finalizedErr := time.Parse(time.RFC3339Nano, finalizedAtText)
	if issuedErr != nil || expiresErr != nil || finalizedErr != nil ||
		!issuedAt.Equal(leaf.NotBefore.UTC()) || !expiresAt.Equal(leaf.NotAfter.UTC()) ||
		!finalizedAt.After(issuedAt) {
		return result, errors.New("Master retired-device rotation timestamps do not match the certificate")
	}
	var activeCount int
	if err := db.QueryRow(
		"SELECT count(*) FROM device_certificate_identities " +
			"WHERE device_id=? AND serial_number=? AND fingerprint_sha256=? AND COALESCE(revoked_at,'')=''",
		request.DeviceID, strings.ToUpper(serial.Text(16)), actualFingerprint,
	).Scan(&activeCount); err != nil {
		return result, errors.New("could not verify that the reviewed endpoint identity is no longer current")
	}
	if activeCount != 0 {
		return result, errors.New("refusing to revoke an endpoint certificate that remains the device's current identity")
	}

	current, err := store.ReadCertificateRevocationList()
	if err != nil {
		return result, fmt.Errorf("read current internal CRL: %w", err)
	}
	meta, err := pki.InspectCertificateRevocationList(issuer, current, now)
	if err != nil {
		return result, fmt.Errorf("current CRL is not usable for revocation: %w", err)
	}
	if meta.Number != request.ExpectedCRLNumber {
		return result, errors.New("CRL number changed after the revocation review; create a new review")
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuer, current, now); err != nil {
		return result, fmt.Errorf("retired endpoint identity is not eligible for revocation: %w", err)
	}
	candidate, err := appendRevocationsToCRL(issuer, issuerKey, current, []string{serial.Text(16)}, request.ReasonCode, now)
	if err != nil {
		return result, err
	}
	if err := store.StoreCertificateRevocationList(candidate, now); err != nil {
		return result, err
	}
	updated, err := pki.InspectCertificateRevocationList(issuer, candidate, now)
	if err != nil {
		return result, err
	}
	if !crlContainsSerial(candidate, serial) {
		return result, errors.New("updated CRL did not retain the requested revoked serial")
	}
	return revokeIdentityResult{
		Status: "revoked", Slot: "endpoint-device", DeviceID: request.DeviceID,
		RotationID: request.RotationID, SerialNumber: strings.ToUpper(serial.Text(16)),
		FingerprintSHA256: actualFingerprint, CRLNumber: updated.Number,
		RevokedCount: updated.RevokedCount, NextUpdate: updated.NextUpdate,
	}, nil
}

// endpointDeviceIDFromRetiredCertificate checks the exact endpoint-device
// certificate profile used by the Agent mTLS listener.
func endpointDeviceIDFromRetiredCertificate(leaf *x509.Certificate) (string, error) {
	if leaf == nil || leaf.IsCA || !leaf.BasicConstraintsValid ||
		leaf.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(leaf.UnknownExtKeyUsage) != 0 ||
		leaf.Subject.CommonName != endpointDeviceCommonName ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil ||
		len(leaf.DNSNames)+len(leaf.IPAddresses)+len(leaf.EmailAddresses) != 0 {
		return "", errors.New("certificate is not an exact Euryphos endpoint-device client identity")
	}
	const prefix = "urn:euryphos:device:"
	uri := leaf.URIs[0].String()
	if !strings.HasPrefix(uri, prefix) {
		return "", errors.New("endpoint certificate URI SAN is not a device identity")
	}
	deviceID := strings.TrimPrefix(uri, prefix)
	if !euryphosUUIDPattern.MatchString(deviceID) || uri != prefix+deviceID {
		return "", errors.New("endpoint certificate URI SAN contains an invalid device ID")
	}
	return deviceID, nil
}
