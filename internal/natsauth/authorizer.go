package natsauth

import (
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

// MasterAuthenticator reports whether a verified certificate is a Master
// application identity. A matching Master identity is accepted only when the
// callback returns true with no error; false delegates to device authentication.
// Implementations must validate the exact deployment/node identity and current CRL.
type MasterAuthenticator func(context.Context, []*x509.Certificate) (bool, error)

type Config struct {
	// Issuer is a dedicated NATS account key used only to sign callout responses.
	Issuer nkeys.KeyPair
	// ExpectedServerID pins authorization requests to the local NATS broker.
	ExpectedServerID string

	BootstrapAuthenticator BootstrapAuthenticator
	DeviceAuthenticator    DeviceAuthenticator
	MasterAuthenticator    MasterAuthenticator

	// JWTLifetime controls the maximum age of an issued NATS user JWT.
	// Keep this bounded; the auth callout is evaluated again on reconnect.
	JWTLifetime time.Duration
	Now         func() time.Time
}

type Authorizer struct {
	issuer              nkeys.KeyPair
	expectedServerIDMu  sync.RWMutex
	expectedServerID    string
	issuerPublicKey     string
	bootstrapAuthenticator BootstrapAuthenticator
	deviceAuthenticator    DeviceAuthenticator
	masterAuthenticator    MasterAuthenticator
	jwtLifetime         time.Duration
	now                 func() time.Time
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
	if config.BootstrapAuthenticator == nil || config.DeviceAuthenticator == nil {
		return nil, errors.New("both bootstrap and device authenticators are required")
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
		masterAuthenticator: config.MasterAuthenticator,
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
// signed authorization response. Credential failures produce a signed denial;
// malformed or untrusted callout requests return an error and are not answered.
func (a *Authorizer) AuthorizeRequest(ctx context.Context, payload []byte) (string, error) {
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

	request, err := jwt.DecodeAuthorizationRequestClaims(string(payload))
	if err != nil {
		return "", fmt.Errorf("decode NATS-signed authorization request: %w", err)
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
	inboxPermission, err := inboxPermission(request.ClientInformation.Name)
	if err != nil || request.ConnectOptions.Name != request.ClientInformation.Name {
		return "", errors.New("NATS authorization request does not contain a valid per-session reply inbox")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	var permissions jwt.Permissions
	switch {
	case request.ConnectOptions.Username == BootstrapUsername:
		// The extractable installer credential is never accepted alongside a
		// client certificate, and it cannot authorize a device identity.
		if request.ConnectOptions.Password == "" || request.ClientInformation.User != BootstrapUsername ||
			hasPeerCertificate(request.TLS) {
			return a.signedDenial(request, now)
		}
		if validateBootstrapToken(request.ConnectOptions.Password) != nil ||
			a.bootstrapAuthenticator(ctx, request.ConnectOptions.Password) != nil {
			return a.signedDenial(request, now)
		}
		permissions.Pub.Allow.Add(BootstrapSubject)
		permissions.Sub.Allow.Add(inboxPermission)

	case request.ConnectOptions.Username == "" && request.ConnectOptions.Password == "":
		chain, chainErr := verifiedCertificateChain(request.TLS)
		if chainErr != nil {
			return a.signedDenial(request, now)
		}
		isMaster := false
		if a.masterAuthenticator != nil {
			var masterErr error
			isMaster, masterErr = a.masterAuthenticator(ctx, chain)
			if masterErr != nil {
				return a.signedDenial(request, now)
			}
		}
		if isMaster {
			// The Master application principal is deliberately authorized through
			// this callout instead of the static auth_users bypass. It does not
			// receive the auth-service subject or another device's identity.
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
		} else {
			deviceID, authErr := a.deviceAuthenticator(ctx, chain)
			if authErr != nil || !deviceIDPattern.MatchString(deviceID) {
				return a.signedDenial(request, now)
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
				inboxPermission,
			)
		}

	default:
		return a.signedDenial(request, now)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}
	userClaims := jwt.NewUserClaims(request.UserNkey)
	userClaims.Audience = "$G"
	userClaims.Expires = now.Add(a.jwtLifetime).Unix()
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
	return encoded, nil
}

// signedDenial creates a signed authorization denial response.
func (a *Authorizer) signedDenial(request *jwt.AuthorizationRequestClaims, now time.Time) (string, error) {
	response := jwt.NewAuthorizationResponseClaims(request.UserNkey)
	response.Audience = request.Server.ID
	response.Expires = now.Add(30 * time.Second).Unix()
	response.Error = "authorization denied"
	encoded, err := response.Encode(a.issuer)
	if err != nil {
		return "", fmt.Errorf("sign NATS authorization denial: %w", err)
	}
	return encoded, nil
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
