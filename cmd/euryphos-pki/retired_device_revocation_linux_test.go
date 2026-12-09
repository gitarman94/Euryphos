//go:build linux

package main

import (
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const (
	testRetiredEndpointDeviceID = "12345678-1234-4234-8234-123456789abc"
	testRetiredEndpointRotationID = "abcdef01-2345-4678-9abc-def012345678"
)

type retiredEndpointRevocationFixture struct {
	store *pki.ProtectedStore
	db *sql.DB
	issuerPEM []byte
	issuerKey []byte
	request revokeIdentityRequest
	now time.Time
}

func newRetiredEndpointRevocationFixture(t *testing.T, priorStillActive bool) retiredEndpointRevocationFixture {
	t.Helper()
	issuedAt := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	finalizedAt := issuedAt.Add(time.Minute)
	now := finalizedAt.Add(time.Minute)

	store := newTestProtectedStore(t)
	root, err := pki.GenerateRootCA(issuedAt)
	if err != nil { t.Fatal(err) }
	intermediateRequest, err := pki.GenerateIntermediateCSR()
	if err != nil { t.Fatal(err) }
	intermediatePEM, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediateRequest.CSRPEM, issuedAt)
	if err != nil { t.Fatal(err) }
	chain := append(append([]byte(nil), intermediatePEM...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, intermediateRequest.PrivateKeyPEM, issuedAt); err != nil { t.Fatal(err) }
	if err := store.StoreTrustedRoots(root.CertificatePEM, issuedAt); err != nil { t.Fatal(err) }

	identity := pki.Identity{Purpose:pki.PurposeEndpointDevice, Service:"agent", NodeID:testRetiredEndpointDeviceID}
	oldRequest, err := pki.GenerateServiceCSR(identity)
	if err != nil { t.Fatal(err) }
	oldLeafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, oldRequest.CSRPEM, identity, issuedAt)
	if err != nil { t.Fatal(err) }
	oldChain := append(append([]byte(nil), oldLeafPEM...), intermediatePEM...)
	oldBlock, _ := pem.Decode(oldLeafPEM)
	if oldBlock == nil { t.Fatal("old endpoint leaf certificate is missing") }
	oldLeaf, err := x509.ParseCertificate(oldBlock.Bytes)
	if err != nil { t.Fatal(err) }
	oldDigest := sha256.Sum256(oldLeaf.Raw)
	oldFingerprint := strings.ToUpper(hex.EncodeToString(oldDigest[:]))
	oldSerial := strings.ToUpper(oldLeaf.SerialNumber.Text(16))

	currentLeaf := oldLeaf
	if !priorStillActive {
		currentRequest, err := pki.GenerateServiceCSR(identity)
		if err != nil { t.Fatal(err) }
		currentLeafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateRequest.PrivateKeyPEM, currentRequest.CSRPEM, identity, issuedAt)
		if err != nil { t.Fatal(err) }
		currentBlock, _ := pem.Decode(currentLeafPEM)
		if currentBlock == nil { t.Fatal("current endpoint leaf certificate is missing") }
		currentLeaf, err = x509.ParseCertificate(currentBlock.Bytes)
		if err != nil { t.Fatal(err) }
	}
	currentDigest := sha256.Sum256(currentLeaf.Raw)
	currentFingerprint := strings.ToUpper(hex.EncodeToString(currentDigest[:]))
	currentSerial := strings.ToUpper(currentLeaf.SerialNumber.Text(16))

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil { t.Fatal(err) }
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("CREATE TABLE device_certificate_rotations ("+
		"id TEXT PRIMARY KEY, device_id TEXT NOT NULL, previous_certificate_chain_pem TEXT NOT NULL, "+
		"previous_serial_number TEXT NOT NULL, previous_fingerprint_sha256 TEXT NOT NULL, "+
		"previous_issued_at TEXT NOT NULL, previous_expires_at TEXT NOT NULL, finalized_at TEXT, "+
		"status TEXT NOT NULL, rolled_back_at TEXT)"); err != nil { t.Fatal(err) }
	if _, err := db.Exec("CREATE TABLE device_certificate_identities ("+
		"device_id TEXT NOT NULL, serial_number TEXT NOT NULL, fingerprint_sha256 TEXT NOT NULL, revoked_at TEXT)"); err != nil { t.Fatal(err) }

	if _, err := db.Exec("INSERT INTO device_certificate_rotations "+
		"(id,device_id,previous_certificate_chain_pem,previous_serial_number,previous_fingerprint_sha256,"+
		"previous_issued_at,previous_expires_at,finalized_at,status,rolled_back_at) VALUES(?,?,?,?,?,?,?,?,?,NULL)",
		testRetiredEndpointRotationID, testRetiredEndpointDeviceID, string(oldChain), oldSerial, oldFingerprint,
		oldLeaf.NotBefore.UTC().Format(time.RFC3339Nano), oldLeaf.NotAfter.UTC().Format(time.RFC3339Nano),
		finalizedAt.Format(time.RFC3339Nano), "activated"); err != nil { t.Fatal(err) }
	if _, err := db.Exec("INSERT INTO device_certificate_identities "+
		"(device_id,serial_number,fingerprint_sha256,revoked_at) VALUES(?,?,?,'')",
		testRetiredEndpointDeviceID, currentSerial, currentFingerprint); err != nil { t.Fatal(err) }

	crl, err := pki.CreateCertificateRevocationList(intermediatePEM, intermediateRequest.PrivateKeyPEM,
		nil, big.NewInt(1), issuedAt.Add(-time.Minute), issuedAt.Add(24*time.Hour))
	if err != nil { t.Fatal(err) }
	if err := store.StoreCertificateRevocationList(crl, issuedAt); err != nil { t.Fatal(err) }

	return retiredEndpointRevocationFixture{
		store:store, db:db, issuerPEM:intermediatePEM, issuerKey:intermediateRequest.PrivateKeyPEM,
		request:revokeIdentityRequest{
			Slot:"endpoint-device", DeviceID:testRetiredEndpointDeviceID, RotationID:testRetiredEndpointRotationID,
			CertificateChainPEM:oldChain, SerialNumber:oldSerial, FingerprintSHA256:oldFingerprint,
			ExpectedCRLNumber:"1", ReasonCode:1,
		},
		now:now,
	}
}

func TestRevokeRetiredEndpointIdentityRequiresFinalizedDatabaseRecordAndNotCurrentIdentity(t *testing.T) {
	fixture := newRetiredEndpointRevocationFixture(t, false)
	defer fixture.db.Close()

	result, err := revokeRetiredEndpointIdentityFromStore(
		fixture.db, fixture.store, fixture.issuerPEM, fixture.issuerKey, fixture.request, fixture.now,
	)
	if err != nil { t.Fatalf("revoke exact finalized retired endpoint identity: %v", err) }
	if result.Status != "revoked" || result.Slot != "endpoint-device" ||
		result.DeviceID != fixture.request.DeviceID || result.RotationID != fixture.request.RotationID ||
		result.SerialNumber != fixture.request.SerialNumber || result.FingerprintSHA256 != fixture.request.FingerprintSHA256 ||
		result.CRLNumber != "2" || result.RevokedCount != 1 {
		t.Fatalf("unexpected retired endpoint revocation receipt: %#v", result)
	}
	crl, err := fixture.store.ReadCertificateRevocationList()
	if err != nil { t.Fatal(err) }
	meta, err := pki.InspectCertificateRevocationList(fixture.issuerPEM, crl, fixture.now)
	if err != nil { t.Fatal(err) }
	if meta.Number != "2" || meta.RevokedCount != 1 { t.Fatalf("stored CRL metadata = %#v", meta) }

	if _, err := revokeRetiredEndpointIdentityFromStore(
		fixture.db, fixture.store, fixture.issuerPEM, fixture.issuerKey, fixture.request, fixture.now,
	); err == nil {
		t.Fatal("replayed retired endpoint revocation was accepted")
	}
}

func TestRevokeRetiredEndpointIdentityRejectsActiveIdentityAndChangedRotation(t *testing.T) {
	t.Run("still current", func(t *testing.T) {
		fixture := newRetiredEndpointRevocationFixture(t, true)
		defer fixture.db.Close()
		if _, err := revokeRetiredEndpointIdentityFromStore(
			fixture.db, fixture.store, fixture.issuerPEM, fixture.issuerKey, fixture.request, fixture.now,
		); err == nil { t.Fatal("currently active endpoint certificate was revoked") }
		crl, err := fixture.store.ReadCertificateRevocationList()
		if err != nil { t.Fatal(err) }
		meta, err := pki.InspectCertificateRevocationList(fixture.issuerPEM, crl, fixture.now)
		if err != nil { t.Fatal(err) }
		if meta.Number != "1" || meta.RevokedCount != 0 { t.Fatalf("CRL changed after active-identity rejection: %#v", meta) }
	})
	t.Run("rolled back", func(t *testing.T) {
		fixture := newRetiredEndpointRevocationFixture(t, false)
		defer fixture.db.Close()
		if _, err := fixture.db.Exec("UPDATE device_certificate_rotations SET rolled_back_at=? WHERE id=?",
			fixture.now.Format(time.RFC3339Nano), fixture.request.RotationID); err != nil { t.Fatal(err) }
		if _, err := revokeRetiredEndpointIdentityFromStore(
			fixture.db, fixture.store, fixture.issuerPEM, fixture.issuerKey, fixture.request, fixture.now,
		); err == nil { t.Fatal("rolled-back rotation certificate was revoked") }
	})
	t.Run("certificate chain changed", func(t *testing.T) {
		fixture := newRetiredEndpointRevocationFixture(t, false)
		defer fixture.db.Close()
		fixture.request.CertificateChainPEM = append([]byte(nil), fixture.request.CertificateChainPEM...)
		fixture.request.CertificateChainPEM[0] ^= 1
		if _, err := revokeRetiredEndpointIdentityFromStore(
			fixture.db, fixture.store, fixture.issuerPEM, fixture.issuerKey, fixture.request, fixture.now,
		); err == nil { t.Fatal("modified retired certificate chain was accepted") }
	})
}

func TestEndpointDeviceCertificateIdentityRequiresCanonicalDeviceURI(t *testing.T) {
	fixture := newRetiredEndpointRevocationFixture(t, false)
	defer fixture.db.Close()
	certificates, err := parsePEMCertificateChain(fixture.request.CertificateChainPEM)
	if err != nil { t.Fatal(err) }
	deviceID, err := endpointDeviceIDFromRetiredCertificate(certificates[0])
	if err != nil || deviceID != fixture.request.DeviceID {
		t.Fatalf("valid endpoint identity rejected: id=%q err=%v", deviceID, err)
	}
	if _, err := endpointDeviceIDFromRetiredCertificate(nil); err == nil {
		t.Fatal("nil certificate was accepted")
	}
}
