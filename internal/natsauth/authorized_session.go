package natsauth

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

const (
	CertificateIdentityDevice  = "device"
	CertificateIdentityMaster  = "master"
	CertificateIdentityControl = "control"
)

// CertificateSession is the non-secret identity binding produced by a
// successful certificate-authenticated NATS authorization. VerifiedChain is
// transient input for the Server's final CRL/database revalidation; it must
// never be serialized or persisted.
type CertificateSession struct {
	BrokerServerID                 string
	ConnectionID                   uint64
	ClientName                     string
	IdentityType                   string
	IdentityID                     string
	CertificateFingerprintSHA256   string
	IssuerFingerprintSHA256        string
	CertificateSerialHex           string
	CertificateNotAfter            time.Time
	UserJWTExpiresAt               time.Time
	AuthenticatedAt                time.Time
	SessionTag                     string
	VerifiedChain                  []*x509.Certificate
}

// CertificateSessionHandler durably records an authorized certificate session.
// Returning an error denies the authorization response.
type CertificateSessionHandler func(context.Context, CertificateSession) error

// Validate checks all fields that are safe to persist and ensures the session
// tag is bound to this broker connection and verified certificate identity.
func (s CertificateSession) Validate() error {
	if !nkeys.IsValidPublicServerKey(s.BrokerServerID) {
		return errors.New("certificate session has an invalid broker server ID")
	}
	if s.ConnectionID == 0 {
		return errors.New("certificate session has no broker connection ID")
	}
	if s.ClientName != "" {
		if err := validateSessionText(s.ClientName, 256); err != nil {
			return fmt.Errorf("certificate session client name: %w", err)
		}
	}
	if s.IdentityType != CertificateIdentityDevice && s.IdentityType != CertificateIdentityMaster && s.IdentityType != CertificateIdentityControl {
		return errors.New("certificate session has an unsupported identity type")
	}
	if err := validateSessionText(s.IdentityID, 256); err != nil {
		return fmt.Errorf("certificate session identity ID: %w", err)
	}
	if !validSHA256Hex(s.CertificateFingerprintSHA256) || !validSHA256Hex(s.IssuerFingerprintSHA256) {
		return errors.New("certificate session fingerprints must be lowercase SHA-256 hex")
	}
	if !validSerialHex(s.CertificateSerialHex) {
		return errors.New("certificate session serial must be lowercase hexadecimal")
	}
	if s.CertificateNotAfter.IsZero() || s.UserJWTExpiresAt.IsZero() || s.AuthenticatedAt.IsZero() {
		return errors.New("certificate session timestamps are incomplete")
	}
	if !s.UserJWTExpiresAt.After(s.AuthenticatedAt) ||
		s.UserJWTExpiresAt.After(s.CertificateNotAfter.Add(-time.Second)) {
		return errors.New("certificate session JWT expiry is outside the verified certificate boundary")
	}
	if s.SessionTag != certificateSessionTag(s) {
		return errors.New("certificate session tag does not match the authenticated identity")
	}
	if len(s.VerifiedChain) < 2 || s.VerifiedChain[0] == nil || s.VerifiedChain[1] == nil {
		return errors.New("certificate session does not retain its transient verified chain")
	}
	leaf := s.VerifiedChain[0]
	issuer := s.VerifiedChain[1]
	leafHash := sha256.Sum256(leaf.Raw)
	issuerHash := sha256.Sum256(issuer.Raw)
	if hex.EncodeToString(leafHash[:]) != s.CertificateFingerprintSHA256 ||
		hex.EncodeToString(issuerHash[:]) != s.IssuerFingerprintSHA256 ||
		strings.ToLower(leaf.SerialNumber.Text(16)) != s.CertificateSerialHex {
		return errors.New("certificate session identity does not match its verified chain")
	}
	if s.IdentityType == CertificateIdentityControl {
		if !HasNATSControlServiceIdentity(leaf) || leaf.URIs[0].String() != s.IdentityID {
			return errors.New("broker-control session identity does not match its verified certificate")
		}
	}
	var chainExpiry time.Time
	for _, certificate := range s.VerifiedChain {
		if certificate == nil {
			return errors.New("certificate session verified chain contains a nil certificate")
		}
		if chainExpiry.IsZero() || certificate.NotAfter.Before(chainExpiry) {
			chainExpiry = certificate.NotAfter
		}
	}
	if !chainExpiry.Equal(s.CertificateNotAfter) {
		return errors.New("certificate session expiry does not match its verified chain")
	}
	return nil
}

func NewCertificateSession(
	request *jwt.AuthorizationRequestClaims,
	chain []*x509.Certificate,
	identityType, identityID string,
	userJWTExpiry int64,
	authenticatedAt time.Time,
) (CertificateSession, error) {
	if request == nil {
		return CertificateSession{}, errors.New("NATS authorization request is required for certificate session registration")
	}
	if len(chain) < 2 {
		return CertificateSession{}, errors.New("verified certificate chain is incomplete for session registration")
	}
	if request.ClientInformation.ID == 0 {
		return CertificateSession{}, errors.New("NATS broker authorization request omitted the client connection ID")
	}
	if !nkeys.IsValidPublicServerKey(request.Server.ID) {
		return CertificateSession{}, errors.New("NATS broker authorization request has an invalid server identity")
	}

	leaf := chain[0]
	issuer := chain[1]
	if leaf == nil || issuer == nil || leaf.SerialNumber == nil {
		return CertificateSession{}, errors.New("verified certificate chain has incomplete leaf or issuer data")
	}
	certificateHash := sha256.Sum256(leaf.Raw)
	issuerHash := sha256.Sum256(issuer.Raw)
	expiry := leaf.NotAfter.UTC()
	for _, certificate := range chain[1:] {
		if certificate == nil {
			return CertificateSession{}, errors.New("verified certificate chain contains a nil certificate")
		}
		if certificate.NotAfter.Before(expiry) {
			expiry = certificate.NotAfter.UTC()
		}
	}

	session := CertificateSession{
		BrokerServerID:               request.Server.ID,
		ConnectionID:                 request.ClientInformation.ID,
		ClientName:                   request.ClientInformation.Name,
		IdentityType:                 identityType,
		IdentityID:                   identityID,
		CertificateFingerprintSHA256: hex.EncodeToString(certificateHash[:]),
		IssuerFingerprintSHA256:      hex.EncodeToString(issuerHash[:]),
		CertificateSerialHex:         strings.ToLower(leaf.SerialNumber.Text(16)),
		CertificateNotAfter:          expiry,
		UserJWTExpiresAt:             time.Unix(userJWTExpiry, 0).UTC(),
		AuthenticatedAt:               authenticatedAt.UTC(),
		VerifiedChain:                append([]*x509.Certificate(nil), chain...),
	}
	session.SessionTag = certificateSessionTag(session)
	if err := session.Validate(); err != nil {
		return CertificateSession{}, err
	}
	return session, nil
}

func certificateSessionTag(session CertificateSession) string {
	binding := strings.Join([]string{
		session.BrokerServerID,
		strconv.FormatUint(session.ConnectionID, 10),
		session.ClientName,
		session.IdentityType,
		session.IdentityID,
		session.CertificateFingerprintSHA256,
		session.IssuerFingerprintSHA256,
		session.CertificateSerialHex,
		strconv.FormatInt(session.UserJWTExpiresAt.Unix(), 10),
		strconv.FormatInt(session.AuthenticatedAt.UnixNano(), 10),
	}, "\x00")
	digest := sha256.Sum256([]byte(binding))
	return "euryphos-session-v1-" + hex.EncodeToString(digest[:])
}

func validSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func validSerialHex(value string) bool {
	if len(value) == 0 || len(value) > 512 || value != strings.ToLower(value) {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

func validateSessionText(value string, maximum int) error {
	if len(value) == 0 || len(value) > maximum || strings.TrimSpace(value) != value {
		return errors.New("value is empty, oversized, or not trimmed")
	}
	for _, character := range value {
		if character < 0x20 || character == 0x7f {
			return errors.New("value contains a control character")
		}
	}
	return nil
}
