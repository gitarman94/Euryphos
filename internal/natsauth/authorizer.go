package natsauth

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

const (
	// AuthCalloutSubject is the request subject used by NATS 2.x auth callouts.
	AuthCalloutSubject = "$SYS.REQ.USER.AUTH"
	// BrokerControlAccount is the system account used only by the revocation KICK client.
	BrokerControlAccount = "EURYPHOS_SYSTEM"
	// AuthorizationRequestAudience is the audience on NATS-signed callout requests.
	AuthorizationRequestAudience = "nats-authorization-request"

	BootstrapUsername = "euryphos-bootstrap"
	BootstrapSubject  = "euryphos.v1.bootstrap.enroll"

	maxAuthorizationRequestBytes = 64 << 10
	maxCertificateChainLength    = 8
)

var deviceIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// BootstrapAuthenticator verifies the shared package credential. Implementations
// should compare a one-way digest in constant time and must not retain token text.
type BootstrapAuthenticator func(context.Context, string) error

// DeviceAuthenticator binds a TLS-verified certificate chain to a current,
// approved, canonical device record and returns that record's immutable UUID.
type DeviceAuthenticator func(context.Context, []*x509.Certificate) (string, error)

// MasterAuthenticator validates that a TLS-verified certificate is the exact
// active Master service identity and is not revoked by the current protected CRL.
type MasterAuthenticator func(context.Context, []*x509.Certificate) error

// ControlAuthenticator validates the exact protected broker-control service certificate and current CRL.
type ControlAuthenticator func(context.Context, []*x509.Certificate) error

type Config struct {
	// MasterHealthProbeOnly restricts a verified Master to the health probe subject.
	// Setup uses this for the brief responder needed during first broker activation.
	MasterHealthProbeOnly bool

	// Issuer is a dedicated NATS account key used only to sign callout responses.
	Issuer nkeys.KeyPair
	// ExpectedServerID pins authorization requests to the local NATS broker.
	ExpectedServerID string

	BootstrapAuthenticator BootstrapAuthenticator
	DeviceAuthenticator    DeviceAuthenticator
	MasterAuthenticator    MasterAuthenticator
	ControlAuthenticator   ControlAuthenticator
	// OnCertificateAuthorized must durably bind an authenticated certificate
	// connection before the broker receives the authorization response. It is
	// optional only for the temporary Master-health-only Setup responder.
	OnCertificateAuthorized CertificateSessionHandler
	// EncryptionKey is the protected Curve25519 key used to decrypt requests
	// and encrypt responses when NATS auth-callout XKey is enabled.
	EncryptionKey nkeys.KeyPair

	// JWTLifetime controls the maximum age of an issued NATS user JWT.
	// Keep this bounded; the auth callout is evaluated again on reconnect.
	JWTLifetime time.Duration
	Now         func() time.Time
}

type Authorizer struct {
	issuer                   nkeys.KeyPair
	expectedServerIDMu       sync.RWMutex
	expectedServerID         string
	issuerPublicKey          string
	bootstrapAuthenticator  BootstrapAuthenticator
	deviceAuthenticator     DeviceAuthenticator
	masterAuthenticator     MasterAuthenticator
	controlAuthenticator    ControlAuthenticator
	certificateSessionHandler CertificateSessionHandler
	masterHealthProbeOnly   bool
	encryptionKey           nkeys.KeyPair
	jwtLifetime              time.Duration
	now                      func() time.Time
}

// New creates a NATS authorization callout from the configured trust and access rules.
func New(config Config) (*Authorizer, error) {
	if config.Issuer == nil {
		return nil, errors.New("NATS auth-callout account issuer key is required")
	}
	publicKey, err := config.Issuer.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		return nil, errors.New("NATS auth-callout issuer must be an account NKey")
	}
	if !nkeys.IsValidPublicServerKey(config.ExpectedServerID) {
		return nil, errors.New("expected local NATS server public NKey is required")
	}
	if config.BootstrapAuthenticator == nil || config.DeviceAuthenticator == nil || config.MasterAuthenticator == nil {
		return nil, errors.New("bootstrap, device, and Master authenticators are required")
	}
	if config.OnCertificateAuthorized == nil && !config.MasterHealthProbeOnly {
		return nil, errors.New("durable certificate-session registration is required for operational NATS authorization")
	}
	if config.EncryptionKey != nil {
		seed, err := config.EncryptionKey.Seed()
		if err != nil || !bytes.HasPrefix(seed, []byte("SX")) {
			return nil, errors.New("NATS auth-callout encryption key must be a Curve25519 key pair")
		}
		for i := range seed {
			seed[i] = 0
		}
	}
	if config.JWTLifetime <= 0 || config.JWTLifetime > 24*time.Hour {
		return nil, errors.New("NATS authorization JWT lifetime must be greater than zero and no more than 24 hours")
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	return &Authorizer{
		issuer: config.Issuer,
		issuerPublicKey: publicKey,
		expectedServerID: config.ExpectedServerID,
		bootstrapAuthenticator: config.BootstrapAuthenticator,
		deviceAuthenticator: config.DeviceAuthenticator,
		masterAuthenticator:       config.MasterAuthenticator,
		controlAuthenticator:      config.ControlAuthenticator,
		certificateSessionHandler: config.OnCertificateAuthorized,
		masterHealthProbeOnly: config.MasterHealthProbeOnly,
		encryptionKey: config.EncryptionKey,
		jwtLifetime: config.JWTLifetime,
		now: now,
	}, nil
}


// UpdateExpectedServerID refreshes the trusted NATS server identity after the
// Master client reconnects to its configured, TLS-verified broker. The server
// ID remains pinned for each individual authorization request; only the
// currently connected broker identity may replace the previous pin.
func (a *Authorizer) UpdateExpectedServerID(serverID string) error {
	if a == nil {
		return errors.New("NATS authorization service is unavailable")
	}
	if !nkeys.IsValidPublicServerKey(serverID) {
		return errors.New("connected NATS broker did not expose a valid server identity")
	}
	a.expectedServerIDMu.Lock()
	a.expectedServerID = serverID
	a.expectedServerIDMu.Unlock()
	return nil
}

 // AuthorizeRequest verifies a NATS-signed authorization request and returns a
// signed authorization response. When the broker requires XKey encryption, the
// matching Nats-Server-Xkey message header is mandatory and must match the
// signed Server.XKey claim.
func (a *Authorizer) AuthorizeRequest(ctx context.Context, payload []byte, serverXKeyHeader ...string) (string, error) {
	if a == nil || a.issuer == nil {
		return "", errors.New("NATS authorization service is unavailable")
	}
	if ctx == nil {
		return "", errors.New("NATS authorization context is required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(payload) == 0 || len(payload) > maxAuthorizationRequestBytes {
		return "", errors.New("NATS authorization request is empty or oversized")
	}

	encrypted := a.encryptionKey != nil
	var requestPayload = payload
	var senderXKey string
	if encrypted {
		if len(serverXKeyHeader) != 1 || !strings.HasPrefix(serverXKeyHeader[0], "X") {
			return "", errors.New("encrypted NATS authorization request is missing its server XKey header")
		}
		senderXKey = serverXKeyHeader[0]
		decrypted, err := a.encryptionKey.Open(payload, senderXKey)
		if err != nil {
			return "", fmt.Errorf("decrypt NATS authorization request: %w", err)
		}
		defer zeroAuthorizationPayload(decrypted)
		requestPayload = decrypted
	} else if !bytes.HasPrefix(payload, []byte("eyJ")) {
		return "", errors.New("encrypted NATS authorization request received without a configured XKey")
	}
	request, err := jwt.DecodeAuthorizationRequestClaims(string(requestPayload))
	if err != nil {
		return "", fmt.Errorf("decode NATS-signed authorization request: %w", err)
	}
	if encrypted && request.Server.XKey != senderXKey {
		return "", errors.New("NATS authorization request XKey header does not match its signed Server.XKey claim")
	}
	if !encrypted && request.Server.XKey != "" {
		return "", errors.New("NATS authorization request advertises XKey without an encrypted transport")
	}
	validation := jwt.CreateValidationResults()
	request.Validate(validation)
	if validation.IsBlocking(false) {
		return "", fmt.Errorf("NATS authorization request failed claim validation: %v", validation.Errors()[0])
	}

	now := a.now().UTC()
	a.expectedServerIDMu.RLock()
	expectedServerID := a.expectedServerID
	a.expectedServerIDMu.RUnlock()
	if request.Subject != a.issuerPublicKey || request.Issuer != expectedServerID ||
		request.Server.ID != expectedServerID ||
		request.Audience != AuthorizationRequestAudience {
		return "", errors.New("NATS authorization request issuer, audience, or server identity is invalid")
	}
	if request.Expires == 0 || request.Expires <= request.IssuedAt || now.Unix() >= request.Expires ||
		(request.NotBefore > 0 && now.Unix() < request.NotBefore) ||
		request.IssuedAt == 0 || request.IssuedAt > now.Unix()+5 ||
		now.Unix()-request.IssuedAt > 60 || request.Expires-request.IssuedAt > 60 {
		return "", errors.New("NATS authorization request is outside its short validity window")
	}
	if request.ConnectOptions.JWT != "" || request.ConnectOptions.Nkey != "" ||
		request.ConnectOptions.SignedNonce != "" || request.ConnectOptions.Token != "" {
		return "", errors.New("NATS authorization request contains an unsupported secondary credential")
	}
	var verifiedChain []*x509.Certificate
	isMaster := false
	isControl := false
	if request.ConnectOptions.Username == "" && request.ConnectOptions.Password == "" {
		if chain, chainErr := verifiedCertificateChain(request.TLS); chainErr == nil {
			verifiedChain = chain
			isMaster = hasMasterServiceIdentity(chain[0])
			isControl = HasNATSControlServiceIdentity(chain[0])
		}
	}
	if !isMaster && !isControl {
		// Bootstrap and endpoint sessions require a client-name-bound reply
		// inbox. The operational Master has no per-session inbox permission;
		// its fixed ACL is granted only after exact certificate/CRL validation.
		if request.ConnectOptions.Name == "" || request.ConnectOptions.Name != request.ClientInformation.Name {
			return "", errors.New("NATS authorization request does not preserve the client name")
		}
		if _, err := inboxPermission(request.ClientInformation.Name); err != nil {
			return "", err
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	var permissions jwt.Permissions
	var certificateIdentityType, certificateIdentityID string
	switch {
	case request.ConnectOptions.Username == BootstrapUsername:
		// The extractable installer credential is never accepted alongside a
		// client certificate, and it cannot authorize a device identity.
		if request.ConnectOptions.Password == "" || request.ClientInformation.User != BootstrapUsername ||
			hasPeerCertificate(request.TLS) {
			return a.signedDenial(request, now, encrypted, senderXKey)
		}
		if validateBootstrapToken(request.ConnectOptions.Password) != nil ||
			a.bootstrapAuthenticator(ctx, request.ConnectOptions.Password) != nil {
			return a.signedDenial(request, now, encrypted, senderXKey)
		}
		replyPermission, err := inboxPermission(request.ClientInformation.Name)
		if err != nil {
			return a.signedDenial(request, now, encrypted, senderXKey)
		}
		permissions.Pub.Allow.Add(BootstrapSubject)
		permissions.Sub.Allow.Add(replyPermission)

	case request.ConnectOptions.Username == "" && request.ConnectOptions.Password == "":
		chain := verifiedChain
		if len(chain) == 0 {
			return a.signedDenial(request, now, encrypted, senderXKey)
		}
		if isControl {
			if a.controlAuthenticator == nil {
				return a.signedDenial(request, now, encrypted, senderXKey)
			}
			if err := a.controlAuthenticator(ctx, chain); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return "", ctxErr
				}
				return a.signedDenial(request, now, encrypted, senderXKey)
			}
			certificateIdentityType = CertificateIdentityControl
			if len(chain[0].URIs) != 1 || chain[0].URIs[0] == nil {
				return "", errors.New("NATS broker-control certificate does not contain one exact SPIFFE identity")
			}
			certificateIdentityID = chain[0].URIs[0].String()
			permissions.Pub.Allow.Add("$SYS.REQ.SERVER." + request.Server.ID + ".KICK")
			permissions.Sub.Allow.Add("_INBOX.>")
		} else if isMaster {
			if err := a.masterAuthenticator(ctx, chain); err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return "", ctxErr
				}
				return a.signedDenial(request, now, encrypted, senderXKey)
			}
			certificateIdentityType = CertificateIdentityMaster
			if len(chain[0].URIs) != 1 || chain[0].URIs[0] == nil {
				return "", errors.New("Master certificate does not contain one exact SPIFFE identity")
			}
			certificateIdentityID = chain[0].URIs[0].String()
			if a.masterHealthProbeOnly {
				// Setup's temporary first-activation responder grants no operational
				// subjects: it exists only to complete the authenticated health probe.
				permissions.Pub.Allow.Add("euryphos.v1.health.probe")
				permissions.Sub.Allow.Add("euryphos.v1.health.probe")
			} else {
				// The active Master receives the fixed operational ACL. It does
				// not get the responder bypass or cross-device credentials.
				permissions.Pub.Allow.Add(
					"euryphos.v1.health.probe",
					"$SYS._INBOX.>",
					"_INBOX.EURY.>",
					"euryphos.v1.devices.*.work.>",
					"euryphos.v1.devices.*.control",
				)
				permissions.Sub.Allow.Add(
					"euryphos.v1.health.probe",
					BootstrapSubject,
					"euryphos.v1.devices.*.results",
				)
			}
		} else {
			deviceID, authErr := a.deviceAuthenticator(ctx, chain)
			if authErr != nil || !deviceIDPattern.MatchString(deviceID) {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return "", ctxErr
				}
				return a.signedDenial(request, now, encrypted, senderXKey)
			}
			certificateIdentityType = CertificateIdentityDevice
			certificateIdentityID = deviceID
			replyPermission, err := inboxPermission(request.ClientInformation.Name)
			if err != nil {
				return a.signedDenial(request, now, encrypted, senderXKey)
			}
			// These are intentionally explicit device-owned subjects. No wildcard
			// grants cross-device access, Agent-to-Agent traffic, or fleet commands.
			devicePrefix := "euryphos.v1.devices." + deviceID
			permissions.Pub.Allow.Add(
				devicePrefix+".checkin",
				devicePrefix+".inventory",
				devicePrefix+".results",
			)
			permissions.Sub.Allow.Add(
				devicePrefix+".work.>",
				devicePrefix+".control",
				replyPermission,
			)
		}

	default:
		return a.signedDenial(request, now, encrypted, senderXKey)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}
	userClaims := jwt.NewUserClaims(request.UserNkey)
	userClaims.Audience = "$G"
	if certificateIdentityType == CertificateIdentityControl {
		userClaims.Audience = BrokerControlAccount
	}
	var certificateSession *CertificateSession
	userJWTExpiry := now.Add(a.jwtLifetime).Unix()
	if len(verifiedChain) > 0 {
		// NATS v2.15.3 schedules JWT expiry from whole Unix seconds relative
		// to authentication time. Leave a one-second margin before NotAfter.
		for _, certificate := range verifiedChain {
			if certificate == nil {
				return "", errors.New("verified client certificate chain contains a nil certificate")
			}
			certificateExpiry := certificate.NotAfter.UTC().Add(-time.Second).Unix()
			if certificateExpiry < userJWTExpiry {
				userJWTExpiry = certificateExpiry
			}
		}
		if userJWTExpiry <= now.Unix() {
			return a.signedDenial(request, now, encrypted, senderXKey)
		}
		if a.certificateSessionHandler != nil {
			session, sessionErr := NewCertificateSession(
				request, verifiedChain, certificateIdentityType, certificateIdentityID, userJWTExpiry, now,
			)
			if sessionErr != nil {
				return "", fmt.Errorf("build durable NATS certificate-session record: %w", sessionErr)
			}
			userClaims.Tags.Add(session.SessionTag)
			certificateSession = &session
		}
	}
	userClaims.Expires = userJWTExpiry
	userClaims.Permissions = permissions
	userValidation := jwt.CreateValidationResults()
	userClaims.Validate(userValidation)
	if userValidation.IsBlocking(false) {
		return "", fmt.Errorf("refuse invalid scoped NATS user claims: %v", userValidation.Errors()[0])
	}
	userJWT, err := userClaims.Encode(a.issuer)
	if err != nil {
		return "", fmt.Errorf("sign scoped NATS user claims: %w", err)
	}

	response := jwt.NewAuthorizationResponseClaims(request.UserNkey)
	response.Audience = request.Server.ID
	response.Expires = now.Add(30 * time.Second).Unix()
	response.Jwt = userJWT
	encoded, err := response.Encode(a.issuer)
	if err != nil {
		return "", fmt.Errorf("sign NATS authorization response: %w", err)
	}
	encodedResponse, err := a.encodeResponse(encoded, encrypted, senderXKey)
	if err != nil {
		return "", err
	}
	if certificateSession != nil {
		if err := a.certificateSessionHandler(ctx, *certificateSession); err != nil {
			return "", fmt.Errorf("persist authenticated NATS certificate session before granting broker access: %w", err)
		}
	}
	return encodedResponse, nil
}

// encodeResponse encrypts an encoded response for the NATS server when XKey is enabled.
func (a *Authorizer) encodeResponse(encoded string, encrypted bool, serverXKey string) (string, error) {
	if !encrypted {
		return encoded, nil
	}
	if a.encryptionKey == nil || !strings.HasPrefix(serverXKey, "X") {
		return "", errors.New("NATS auth-callout response encryption is unavailable")
	}
	sealed, err := a.encryptionKey.Seal([]byte(encoded), serverXKey)
	if err != nil {
		return "", fmt.Errorf("encrypt NATS authorization response: %w", err)
	}
	return string(sealed), nil
}

// hasMasterServiceIdentity identifies the operational Master certificate
// before invoking its comparatively expensive protected-PKI validation path.
func hasMasterServiceIdentity(certificate *x509.Certificate) bool {
	if certificate == nil || len(certificate.URIs) == 0 {
		return false
	}
	for _, uri := range certificate.URIs {
		if uri == nil || uri.Scheme != "spiffe" || uri.Host != "euryphos" || uri.RawQuery != "" || uri.Fragment != "" {
			continue
		}
		parts := strings.Split(strings.Trim(uri.Path, "/"), "/")
		if len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] == "master" {
			return true
		}
	}
	return false
}

// HasNATSControlServiceIdentity identifies the dedicated KICK client certificate.
// It must contain exactly one SPIFFE URI for the nats-control role.
func HasNATSControlServiceIdentity(certificate *x509.Certificate) bool {
	if certificate == nil || len(certificate.URIs) != 1 || certificate.URIs[0] == nil {
		return false
	}
	uri := certificate.URIs[0]
	if uri.Scheme != "spiffe" || uri.Host != "euryphos" || uri.RawQuery != "" || uri.Fragment != "" {
		return false
	}
	parts := strings.Split(strings.Trim(uri.Path, "/"), "/")
	return len(parts) == 3 && parts[0] != "" && parts[1] != "" && parts[2] == "nats-control"
}

// zeroAuthorizationPayload clears decrypted callout bytes after validation.
func zeroAuthorizationPayload(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// signedDenial creates a signed authorization denial response.
func (a *Authorizer) signedDenial(request *jwt.AuthorizationRequestClaims, now time.Time, encrypted bool, serverXKey string) (string, error) {
	response := jwt.NewAuthorizationResponseClaims(request.UserNkey)
	response.Audience = request.Server.ID
	response.Expires = now.Add(30 * time.Second).Unix()
	response.Error = "authorization denied"
	encoded, err := response.Encode(a.issuer)
	if err != nil {
		return "", fmt.Errorf("sign NATS authorization denial: %w", err)
	}
	return a.encodeResponse(encoded, encrypted, serverXKey)
}

// validateBootstrapToken validates a one-time NATS bootstrap token.
func validateBootstrapToken(token string) error {
	if len(token) < 32 || len(token) > 256 {
		return errors.New("invalid bootstrap credential length")
	}
	for _, character := range token {
		if character < 0x21 || character > 0x7e {
			return errors.New("bootstrap credential must be printable non-whitespace ASCII")
		}
	}
	return nil
}

// hasPeerCertificate checks whether the NATS request has a verified peer certificate.
func hasPeerCertificate(tlsInfo *jwt.ClientTLS) bool {
	return tlsInfo != nil && (len(tlsInfo.Certs) != 0 || len(tlsInfo.VerifiedChains) != 0)
}

// inboxPermission returns the per-device permission for a NATS inbox subject.
func inboxPermission(name string) (string, error) {
	const prefix = "_INBOX.EURY."
	if !strings.HasPrefix(name, prefix) {
		return "", errors.New("reply inbox prefix is missing")
	}
	token := strings.TrimPrefix(name, prefix)
	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 16 || len(token) != 32 || token != strings.ToLower(token) {
		return "", errors.New("reply inbox prefix must contain a 128-bit lowercase hexadecimal token")
	}
	return name + ".*.*", nil
}

// verifiedCertificateChain returns the verified certificate chain from the authorization request.
func verifiedCertificateChain(tlsInfo *jwt.ClientTLS) ([]*x509.Certificate, error) {
	if tlsInfo == nil || len(tlsInfo.Certs) != 0 || len(tlsInfo.VerifiedChains) != 1 {
		return nil, errors.New("exactly one TLS-verified client certificate chain is required")
	}
	chainPEM := tlsInfo.VerifiedChains[0]
	if len(chainPEM) < 2 || len(chainPEM) > maxCertificateChainLength {
		return nil, errors.New("verified client certificate chain has an invalid length")
	}
	chain := make([]*x509.Certificate, 0, len(chainPEM))
	for _, value := range chainPEM {
		if len(value) == 0 || len(value) > 1<<20 {
			return nil, errors.New("verified client certificate is empty or oversized")
		}
		block, rest := pem.Decode([]byte(value))
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 ||
			len(strings.TrimSpace(string(rest))) != 0 {
			return nil, errors.New("verified client certificate is not a single PEM certificate")
		}
		certificate, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse TLS-verified client certificate: %w", err)
		}
		chain = append(chain, certificate)
	}
	return chain, nil
}
