package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"github.com/gitarman94/euryphos/internal/natsauth"
	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nkeys"
	"net/http"
	"os/user"
)

const (
	maxNATSBootstrapPayloadBytes = 64 << 10
	maxNATSBootstrapSessions     = 4096
	natsBootstrapSessionLifetime = 2 * time.Minute
	natsBootstrapProtocolVersion = 1
)

type natsBootstrapSession struct {
	sourceIP  string
	expiresAt time.Time
}

type natsBootstrapRequest struct {
	ProtocolVersion int    `json:"protocol_version"`
	Operation       string `json:"operation,omitempty"`
	Hostname        string `json:"hostname,omitempty"`
	OSFamily        string `json:"os_family,omitempty"`
	OSVersion       string `json:"os_version,omitempty"`
	DeviceID        string `json:"device_id,omitempty"`
	DeviceToken     string `json:"device_token,omitempty"`
	CSRPEM          string `json:"csr_pem,omitempty"`
}

type natsBootstrapResponse struct {
	ProtocolVersion int    `json:"protocol_version"`
	Status          string `json:"status,omitempty"`
	DeviceID        string `json:"device_id,omitempty"`
	DeviceToken     string `json:"device_token,omitempty"`
	Error           string `json:"error,omitempty"`
}

// natsClientIP extracts the client IP from the authenticated NATS connection.
func natsClientIP(value string) string {
	host := strings.TrimSpace(value)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// validNATSBootstrapInboxPrefix validates a NATS bootstrap inbox subject prefix.
func validNATSBootstrapInboxPrefix(value string) bool {
	const prefix = "_INBOX.EURY."
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	token := strings.TrimPrefix(value, prefix)
	decoded, err := hex.DecodeString(token)
	return err == nil && len(decoded) == 16 && len(token) == 32 && token == strings.ToLower(token)
}

// validNATSBootstrapReplySubject validates a NATS bootstrap reply subject.
func validNATSBootstrapReplySubject(reply, prefix string) bool {
	suffix, ok := strings.CutPrefix(reply, prefix+".")
	if !ok {
		return false
	}
	parts := strings.Split(suffix, ".")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || len(part) > 64 {
			return false
		}
		for _, character := range part {
			if !(character >= 'a' && character <= 'z' ||
				character >= 'A' && character <= 'Z' ||
				character >= '0' && character <= '9' || character == '_' || character == '-') {
				return false
			}
		}
	}
	return true
}

// rememberNATSBootstrapSession stores a short-lived one-time NATS bootstrap session.
func (s *Server) rememberNATSBootstrapSession(request *jwt.AuthorizationRequestClaims) error {
	if s == nil || request == nil || request.ConnectOptions.Username != natsauth.BootstrapUsername {
		return errors.New("NATS bootstrap authorization request is invalid")
	}
	prefix := request.ClientInformation.Name
	if !validNATSBootstrapInboxPrefix(prefix) || request.ConnectOptions.Name != prefix {
		return errors.New("NATS bootstrap authorization did not supply a valid private inbox prefix")
	}
	sourceIP := natsClientIP(request.ClientInformation.Host)
	if sourceIP == "" {
		return errors.New("NATS bootstrap authorization did not contain a valid client IP address")
	}

	s.natsBootstrapSessionsMu.Lock()
	defer s.natsBootstrapSessionsMu.Unlock()
	now := time.Now().UTC()
	if s.natsBootstrapSessions == nil {
		s.natsBootstrapSessions = make(map[string]natsBootstrapSession)
	}
	for key, session := range s.natsBootstrapSessions {
		if !now.Before(session.expiresAt) {
			delete(s.natsBootstrapSessions, key)
		}
	}
	if _, exists := s.natsBootstrapSessions[prefix]; exists {
		return errors.New("NATS bootstrap inbox prefix was already registered")
	}
	if len(s.natsBootstrapSessions) >= maxNATSBootstrapSessions {
		return errors.New("NATS bootstrap session capacity is full")
	}
	s.natsBootstrapSessions[prefix] = natsBootstrapSession{
		sourceIP: sourceIP, expiresAt: now.Add(natsBootstrapSessionLifetime),
	}
	return nil
}

// consumeNATSBootstrapSession consumes a one-time NATS bootstrap session.
func (s *Server) consumeNATSBootstrapSession(reply string) (natsBootstrapSession, error) {
	if s == nil || reply == "" {
		return natsBootstrapSession{}, errors.New("NATS bootstrap reply subject is missing")
	}
	s.natsBootstrapSessionsMu.Lock()
	defer s.natsBootstrapSessionsMu.Unlock()
	now := time.Now().UTC()
	for prefix, session := range s.natsBootstrapSessions {
		if !now.Before(session.expiresAt) {
			delete(s.natsBootstrapSessions, prefix)
			continue
		}
		if validNATSBootstrapReplySubject(reply, prefix) {
			delete(s.natsBootstrapSessions, prefix)
			return session, nil
		}
	}
	return natsBootstrapSession{}, errors.New("NATS bootstrap reply subject is not bound to an authorized one-time session")
}

// natsBootstrapAuditRequest builds the audit context for a NATS bootstrap request.
func natsBootstrapAuditRequest(sourceIP string) *http.Request {
	request := &http.Request{RemoteAddr: net.JoinHostPort(sourceIP, "0"), Header: make(http.Header)}
	request.Header.Set("User-Agent", "Euryphos NATS bootstrap")
	return request
}

// auditNATSBootstrapFailure records a failed NATS bootstrap attempt.
func (s *Server) auditNATSBootstrapFailure(ctx context.Context, sourceIP, reason string) {
	if s == nil || s.db == nil || natsClientIP(sourceIP) == "" {
		return
	}
	request := natsBootstrapAuditRequest(natsClientIP(sourceIP))
	if err := auditEvent(ctx, s.db, request, "bootstrap", "shared-bootstrap",
		"auth.enrollment.failure", "denied", "enrollment", "",
		map[string]any{"reason": reason, "transport": "nats"}); err != nil {
		log.Printf("NATS bootstrap failure audit could not be recorded: %v", err)
	}
}

// processNATSBootstrapRequest validates and processes an Agent bootstrap request.
func (s *Server) processNATSBootstrapRequest(ctx context.Context, reply string, payload []byte) ([]byte, error) {
	if ctx == nil || s == nil || s.db == nil {
		return nil, errors.New("NATS bootstrap service is unavailable")
	}
	session, err := s.consumeNATSBootstrapSession(reply)
	if err != nil {
		return nil, err
	}
	request := natsBootstrapAuditRequest(session.sourceIP)
	deny := func(code string) ([]byte, error) {
		s.auditNATSBootstrapFailure(ctx, session.sourceIP, code)
		encoded, marshalErr := json.Marshal(natsBootstrapResponse{
			ProtocolVersion: natsBootstrapProtocolVersion, Error: code,
		})
		return encoded, marshalErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	failures, err := loginFailures(ctx, s.db, request, "auth.enrollment.failure")
	if err != nil {
		return nil, fmt.Errorf("check NATS enrollment rate limit: %w", err)
	}
	if failures >= maxLoginFailures {
		return deny("enrollment_rate_limited")
	}
	if len(payload) == 0 || len(payload) > maxNATSBootstrapPayloadBytes {
		return deny("invalid_enrollment_request_size")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var input natsBootstrapRequest
	if err := decoder.Decode(&input); err != nil {
		return deny("invalid_enrollment_request")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return deny("invalid_enrollment_request")
	}
	if input.ProtocolVersion != natsBootstrapProtocolVersion {
		return deny("unsupported_enrollment_protocol")
	}
	if input.Operation == "certificate" {
		return s.processNATSBootstrapCertificateRequest(ctx, request, input)
	}
	if input.Operation != "" && input.Operation != "enroll" {
		return deny("unsupported_enrollment_operation")
	}
	facts := enrollmentFacts{Hostname: input.Hostname, OSFamily: input.OSFamily, OSVersion: input.OSVersion}
	if err := normalizeEnrollmentFacts(&facts); err != nil {
		return deny("invalid_device_facts")
	}
	deviceID, deviceToken, errorCode, err := s.createEnrolledDevice(ctx, request, facts, "nats")
	if err != nil {
		return nil, fmt.Errorf("create NATS-enrolled device (%s): %w", errorCode, err)
	}
	return json.Marshal(natsBootstrapResponse{
		ProtocolVersion: natsBootstrapProtocolVersion,
		Status: "approved", DeviceID: deviceID, DeviceToken: deviceToken,
	})
}

// handleNATSBootstrapMessage handles an incoming NATS bootstrap message.
func (s *Server) handleNATSBootstrapMessage(message *nats.Msg) {
	if message == nil || message.Reply == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := s.processNATSBootstrapRequest(ctx, message.Reply, message.Data)
	if err != nil {
		log.Printf("NATS bootstrap request failed: %v", err)
		return
	}
	if err := message.Respond(response); err != nil {
		log.Printf("NATS bootstrap response could not be delivered: %v", err)
	}
}

// beginNATSCallback starts tracking an active NATS authorization callback.
func (s *Server) beginNATSCallback() bool {
	if s == nil {
		return false
	}
	s.natsAuthCalloutMu.Lock()
	defer s.natsAuthCalloutMu.Unlock()
	if s.natsAuthCalloutClosed {
		return false
	}
	s.natsAuthCalloutWG.Add(1)
	return true
}

// loadNATSAuthCalloutIssuer loads the protected issuer used by NATS authentication.
func loadNATSAuthCalloutIssuer() (nkeys.KeyPair, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for NATS authorization: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(
		pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID),
	)
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for NATS authorization: %w", err)
	}
	seed, err := store.ReadNATSAuthAccountSeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout account seed: %w", err)
	}
	defer func() {
		for i := range seed {
			seed[i] = 0
		}
	}()
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("load NATS auth-callout account signing key: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicAccountKey(publicKey) {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout key is not a valid account key")
	}
	return keyPair, nil
}

// startNATSAuthCallout starts the NATS authorization callout service.
func (s *Server) startNATSAuthCallout() error {
	if s == nil || s.natsAuthConn == nil {
		return errors.New("dedicated NATS auth-callout responder connection is required")
	}
	issuer, err := loadNATSAuthCalloutIssuer()
	if err != nil {
		return err
	}
	xkey, err := loadNATSAuthCalloutXKey()
	if err != nil {
		issuer.Wipe()
		return err
	}
	return s.startNATSAuthCalloutWithKeys(issuer, xkey)
}

// startNATSBootstrapSubscription starts the application-side one-time
// enrollment listener only after the Master has authenticated through the
// already-running dedicated callout responder.
func (s *Server) startNATSBootstrapSubscription() error {
	if s == nil || s.natsConn == nil {
		return errors.New("Master NATS application connection is required for bootstrap enrollment")
	}
	if s.natsBootstrapSubscription != nil {
		return errors.New("NATS bootstrap subscription is already active")
	}
	subscription, err := s.natsConn.Subscribe(natsauth.BootstrapSubject, func(message *nats.Msg) {
		if !s.beginNATSCallback() {
			return
		}
		defer s.natsAuthCalloutWG.Done()
		s.handleNATSBootstrapMessage(message)
	})
	if err != nil {
		return fmt.Errorf("subscribe to NATS bootstrap enrollment subject: %w", err)
	}
	s.natsBootstrapSubscription = subscription
	if err := s.natsConn.FlushTimeout(2 * time.Second); err != nil {
		_ = subscription.Unsubscribe()
		s.natsBootstrapSubscription = nil
		return fmt.Errorf("activate NATS bootstrap enrollment subscription: %w", err)
	}
	return nil
}

// newProtectedNATSServicePKIStore opens only the service-readable PKI
// portion required for TLS identities and the auth-callout Curve key.
func newProtectedNATSServicePKIStore() (*pki.ProtectedStore, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for protected PKI access: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID))
	if err != nil {
		return nil, fmt.Errorf("configure protected service PKI store: %w", err)
	}
	return store, nil
}

// loadNATSAuthCalloutXKey loads the protected Curve NKey used only for
// decrypting authorization requests and encrypting responses.
func loadNATSAuthCalloutXKey() (nkeys.KeyPair, error) {
	store, err := newProtectedNATSServicePKIStore()
	if err != nil {
		return nil, fmt.Errorf("open protected PKI store for NATS auth-callout XKey: %w", err)
	}
	seed, err := store.ReadNATSAuthXKeySeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout XKey seed: %w", err)
	}
	defer zeroNATSSecret(seed)
	keyPair, err := nkeys.FromCurveSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("parse protected NATS auth-callout XKey seed: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !nkeys.IsValidPublicCurveKey(publicKey) {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout XKey is invalid")
	}
	return keyPair, nil
}

// startNATSAuthCalloutWithKeys starts the production authorization responder
// with explicit testable key material on its own least-privileged connection.
func (s *Server) startNATSAuthCalloutWithKeys(issuer, xkey nkeys.KeyPair) error {
	if s == nil || s.natsAuthConn == nil || issuer == nil || xkey == nil {
		if issuer != nil {
			issuer.Wipe()
		}
		if xkey != nil {
			xkey.Wipe()
		}
		return errors.New("dedicated NATS auth responder connection and both auth keys are required")
	}
	xkeyPublicKey, err := xkey.PublicKey()
	if err != nil || !nkeys.IsValidPublicCurveKey(xkeyPublicKey) {
		issuer.Wipe()
		xkey.Wipe()
		return errors.New("NATS auth-callout responder XKey is invalid")
	}
	expectedServerID := s.natsAuthConn.ConnectedServerId()
	if !nkeys.IsValidPublicServerKey(expectedServerID) {
		issuer.Wipe()
		xkey.Wipe()
		return errors.New("connected NATS broker did not expose a valid server identity")
	}
	authorizer, err := natsauth.New(natsauth.Config{
		Issuer: issuer,
		ExpectedServerID: expectedServerID,
		JWTLifetime: 10 * time.Minute,
		BootstrapAuthenticator: func(ctx context.Context, token string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.agentBootstrapTokenHash == "" ||
				!constantHashMatch(s.agentBootstrapTokenHash, token) {
				return errors.New("bootstrap credential is not valid")
			}
			return nil
		},
		DeviceAuthenticator: s.authenticateNATSDevice,
		MasterAuthenticator: s.authenticateNATSMaster,
	})
	if err != nil {
		issuer.Wipe()
		xkey.Wipe()
		return fmt.Errorf("initialize NATS authorization service: %w", err)
	}
	s.natsAuthIssuerKey = issuer

	s.natsAuthXKey = xkey
	subscription, err := s.natsAuthConn.Subscribe(natsauth.AuthCalloutSubject, func(message *nats.Msg) {
		if !s.beginNATSCallback() {
			return
		}
		defer s.natsAuthCalloutWG.Done()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		// The broker encrypts every callout request to this responder XKey.
		// Its plaintext sender XKey is authenticated again against the signed
		// request's ServerID before any authorization decision is made.
		if s.natsAuthConn == nil {
			log.Printf("NATS authorization request rejected: dedicated responder connection is unavailable")
			return
		}
		if err := authorizer.UpdateExpectedServerID(s.natsAuthConn.ConnectedServerId()); err != nil {
			log.Printf("NATS authorization request rejected: current broker identity is unavailable: %v", err)
			return
		}
		senderXKey := strings.TrimSpace(message.Header.Get("Nats-Server-Xkey"))
		if !nkeys.IsValidPublicCurveKey(senderXKey) {
			log.Printf("NATS authorization request rejected: broker request omitted a valid XKey sender")
			return
		}
		plaintext, openErr := xkey.Open(message.Data, senderXKey)
		if openErr != nil {
			log.Printf("NATS authorization request rejected: XKey request decryption failed")
			return
		}
		requestClaims, decodeErr := jwt.DecodeAuthorizationRequestClaims(string(plaintext))
		if decodeErr != nil || requestClaims.Server.XKey != senderXKey {
			zeroNATSSecret(plaintext)
			log.Printf("NATS authorization request rejected: signed broker XKey does not match the encrypted request sender")
			return
		}
		response, authErr := authorizer.AuthorizeRequest(ctx, plaintext)
		zeroNATSSecret(plaintext)
		if authErr != nil {
			// Do not log credentials, JWT contents, or certificate material.
			log.Printf("NATS authorization request rejected: %v", authErr)
			return
		}
		request := requestClaims
		if request.ConnectOptions.Username == natsauth.BootstrapUsername {
			responseClaims, responseErr := jwt.DecodeAuthorizationResponseClaims(response)
			if responseErr == nil && responseClaims.Error != "" {
				s.auditNATSBootstrapFailure(ctx, request.ClientInformation.Host, "invalid_bootstrap_credential")
			} else if responseErr == nil {
				if rememberErr := s.rememberNATSBootstrapSession(request); rememberErr != nil {
					log.Printf("NATS bootstrap session could not be registered: %v", rememberErr)
					return
				}
			}
		}
		sealedResponse, sealErr := xkey.Seal([]byte(response), senderXKey)
		if sealErr != nil {
			log.Printf("NATS authorization response encryption failed")
			return
		}
		if err := message.Respond(sealedResponse); err != nil {
			log.Printf("NATS authorization response could not be delivered: %v", err)
		}
	})
	if err != nil {
		issuer.Wipe()
		xkey.Wipe()
		s.natsAuthIssuerKey = nil
		s.natsAuthXKey = nil
		return fmt.Errorf("subscribe to NATS authorization callouts: %w", err)
	}
	s.natsAuthSubscription = subscription
	if err := s.natsAuthConn.FlushTimeout(2 * time.Second); err != nil {
		s.stopNATSAuthCallout()
		return fmt.Errorf("activate NATS auth-callout subscription: %w", err)
	}
	return nil
}

// stopNATSAuthCallout stops the NATS authorization callout service.
func (s *Server) stopNATSAuthCallout() {
	if s == nil {
		return
	}
	// Stop new callback work before waiting. A callback already in flight has
	// incremented the WaitGroup while holding this same mutex.
	s.natsAuthCalloutMu.Lock()
	s.natsAuthCalloutClosed = true
	authSubscription := s.natsAuthSubscription
	bootstrapSubscription := s.natsBootstrapSubscription
	s.natsAuthSubscription = nil
	s.natsBootstrapSubscription = nil
	s.natsAuthCalloutMu.Unlock()

	for _, subscription := range []*nats.Subscription{bootstrapSubscription, authSubscription} {
		if subscription == nil {
			continue
		}
		if err := subscription.Drain(); err != nil {
			log.Printf("NATS authorization/bootstrap subscription drain failed: %v", err)
			_ = subscription.Unsubscribe()
		}
	}
	s.natsAuthCalloutWG.Wait()
	s.natsBootstrapSessionsMu.Lock()
	clear(s.natsBootstrapSessions)
	s.natsBootstrapSessionsMu.Unlock()
	if s.natsAuthConn != nil {
		s.natsAuthConn.Close()
		s.natsAuthConn = nil
	}
	if s.natsAuthXKey != nil {
		s.natsAuthXKey.Wipe()
		s.natsAuthXKey = nil
	}
	if s.natsAuthIssuerKey != nil {
		s.natsAuthIssuerKey.Wipe()
		s.natsAuthIssuerKey = nil
	}
}

// authenticateNATSMaster identifies and authorizes the Master application
// certificate through the callout. Non-Master device certificates return
// (false, nil) so they continue through the separately scoped device path.
func (s *Server) authenticateNATSMaster(ctx context.Context, chain []*x509.Certificate) (bool, error) {
	if len(chain) == 0 || chain[0] == nil || !masterNATSCertificateCandidate(chain[0]) {
		return false, nil
	}
	if ctx == nil {
		return true, errors.New("Master NATS authorization context is required")
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if len(chain) != 2 || chain[1] == nil {
		return true, errors.New("Master NATS certificate chain must contain exactly one leaf and its direct issuer")
	}

	identity, err := s.masterNATSIdentityFromManifest()
	if err != nil {
		return true, fmt.Errorf("load expected Master NATS identity: %w", err)
	}
	if err := validateMasterNATSCertificateIdentity(chain[0], identity); err != nil {
		return true, err
	}
	// Master authorization is a security-sensitive login boundary. Read the
	// protected issuer/CRL directly here rather than using the fleet API's
	// two-second cache so a completed revocation applies to the next login.
	issuerPEM, crlPEM, err := loadDeviceCertificateRevocationMaterial()
	if err != nil {
		return true, fmt.Errorf("load current protected Master NATS issuer and CRL: %w", err)
	}
	installedIssuer, err := parseSingleCertificate(issuerPEM)
	if err != nil {
		return true, fmt.Errorf("parse installed Master NATS CRL issuer: %w", err)
	}
	if !bytes.Equal(installedIssuer.Raw, chain[1].Raw) {
		return true, errors.New("Master NATS certificate chain does not use the currently installed direct issuer")
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
		return true, fmt.Errorf("Master NATS application certificate failed current CRL validation: %w", err)
	}
	installedChainPEM, err := s.readInstalledMasterNATSCertificate(identity)
	if err != nil {
		return true, fmt.Errorf("read current protected Master NATS application certificate: %w", err)
	}
	installedLeafBlock, installedRemainder := pem.Decode(installedChainPEM)
	if installedLeafBlock == nil || installedLeafBlock.Type != "CERTIFICATE" || len(installedLeafBlock.Headers) != 0 {
		return true, errors.New("current protected Master NATS certificate chain is malformed")
	}
	installedIssuerBlock, trailing := pem.Decode(installedRemainder)
	if installedIssuerBlock == nil || installedIssuerBlock.Type != "CERTIFICATE" || len(installedIssuerBlock.Headers) != 0 ||
		len(bytes.TrimSpace(trailing)) != 0 {
		return true, errors.New("current protected Master NATS certificate chain must contain one leaf and one direct issuer")
	}
	installedLeaf, err := x509.ParseCertificate(installedLeafBlock.Bytes)
	if err != nil {
		return true, fmt.Errorf("parse current protected Master NATS leaf: %w", err)
	}
	storedIssuer, err := x509.ParseCertificate(installedIssuerBlock.Bytes)
	if err != nil {
		return true, fmt.Errorf("parse current protected Master NATS issuer: %w", err)
	}
	if !bytes.Equal(installedLeaf.Raw, chain[0].Raw) || !bytes.Equal(storedIssuer.Raw, chain[1].Raw) {
		return true, errors.New("Master NATS certificate chain does not match the currently installed application identity")
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	return true, nil
}

// masterNATSCertificateCandidate reserves the Master SPIFFE URI namespace for
// the Master callback. A mismatched deployment/node value remains a Master
// candidate and is denied instead of being reinterpreted as a device.
func masterNATSCertificateCandidate(leaf *x509.Certificate) bool {
	if leaf == nil || len(leaf.URIs) != 1 || leaf.URIs[0] == nil {
		return false
	}
	uri := leaf.URIs[0]
	return uri.Scheme == "spiffe" && uri.Host == "euryphos" && strings.HasSuffix(uri.Path, "/master")
}

// validateMasterNATSCertificateIdentity enforces the exact internal-service
// certificate profile and the deployment/node-bound Master SPIFFE identity.
func validateMasterNATSCertificateIdentity(leaf *x509.Certificate, identity pki.Identity) error {
	if leaf == nil {
		return errors.New("Master NATS certificate leaf is required")
	}
	if err := identity.Validate(); err != nil {
		return fmt.Errorf("expected Master NATS identity is invalid: %w", err)
	}
	if identity.Purpose != pki.PurposeInternalServiceClient || identity.Service != "master" {
		return errors.New("expected identity is not the Master internal-service client profile")
	}
	expectedURI := "spiffe://euryphos/" + identity.DeploymentID + "/" + identity.NodeID + "/master"
	if leaf.Subject.CommonName != "Euryphos master internal_service_client" ||
		leaf.IsCA || !leaf.BasicConstraintsValid ||
		leaf.KeyUsage != x509.KeyUsageDigitalSignature ||
		len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(leaf.DNSNames) != 0 || len(leaf.IPAddresses) != 0 ||
		len(leaf.URIs) != 1 || leaf.URIs[0] == nil || leaf.URIs[0].String() != expectedURI {
		return errors.New("Master NATS certificate does not match the required client identity profile")
	}
	return nil
}

// masterNATSIdentityFromManifest reads and validates the protected deployment
// manifest before deriving the expected Master service identity.
func (s *Server) masterNATSIdentityFromManifest() (pki.Identity, error) {
	path := defaultDeploymentManifestPath
	if s != nil && strings.TrimSpace(s.deploymentManifestPath) != "" {
		path = strings.TrimSpace(s.deploymentManifestPath)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return pki.Identity{}, fmt.Errorf("inspect deployment manifest: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return pki.Identity{}, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return pki.Identity{}, fmt.Errorf("read deployment manifest: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return pki.Identity{}, fmt.Errorf("decode deployment manifest: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return pki.Identity{}, fmt.Errorf("validate deployment manifest: %w", err)
	}
	return pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}, nil
}

// readInstalledMasterNATSCertificate reads only the public certificate chain
// from the protected Master service slot. The server process never reads its
// private key as part of auth-callout authorization.
func (s *Server) readInstalledMasterNATSCertificate(identity pki.Identity) ([]byte, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for Master NATS identity: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(
		pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID),
	)
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for Master NATS authorization: %w", err)
	}
	return store.ReadIdentityCertificate(identity)
}

// authenticateNATSDevice authenticates a device certificate for NATS access.
func (s *Server) authenticateNATSDevice(ctx context.Context, chain []*x509.Certificate) (string, error) {
	if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
		return "", errors.New("verified endpoint-device certificate chain is incomplete")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	issuerPEM, crlPEM, err := s.currentDeviceMTLSRevocationMaterial()
	if err != nil {
		return "", fmt.Errorf("load current endpoint-device issuer and CRL: %w", err)
	}
	installedIssuer, err := parseSingleCertificate(issuerPEM)
	if err != nil {
		return "", fmt.Errorf("parse installed endpoint-device issuer: %w", err)
	}
	if !bytes.Equal(installedIssuer.Raw, chain[1].Raw) {
		return "", errors.New("endpoint-device certificate chain does not use the currently installed issuer")
	}

	leaf := chain[0]
	deviceID, err := endpointDeviceIDFromCertificate(leaf)
	if err != nil {
		return "", err
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
		return "", fmt.Errorf("endpoint-device certificate failed current CRL validation: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.validateDeviceMTLSRecordContext(ctx, deviceID, leaf); err != nil {
		return "", fmt.Errorf("endpoint-device certificate is not an active canonical device identity: %w", err)
	}
	return deviceID, nil
}

// natsEnabledFromEnvironment reports whether NATS is enabled by runtime configuration.
func natsEnabledFromEnvironment() (bool, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("EURYPHOS_NATS_ENABLED"))) {
	case "", "false", "0", "no":
		return false, nil
	case "true", "1", "yes":
		return true, nil
	default:
		return false, errors.New("EURYPHOS_NATS_ENABLED must be true or false")
	}
}

// loadMasterNATSConnection opens the configured Master NATS connection.
// loadNATSAuthResponderConnection opens the distinct, protected responder
// identity. This connection is deliberately separate from the Master
// application client and has only the account-scoped auth-callout permissions.
func loadNATSAuthResponderConnection(manifestPath string) (*nats.Conn, error) {
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("inspect deployment manifest for NATS auth responder: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read deployment manifest for NATS auth responder: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode deployment manifest for NATS auth responder: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return nil, fmt.Errorf("validate deployment manifest for NATS auth responder: %w", err)
	}
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for auth responder PKI: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID))
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for NATS auth responder: %w", err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth responder key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth responder certificate: %w", err)
	}
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read trusted roots for NATS auth responder TLS: %w", err)
	}
	readRevocationMaterial := func() ([]byte, []byte, error) {
		return store.ReadCurrentRevocationMaterial()
	}
	serverURL := natsclient.DefaultServerURL
	serverName := ""
	brokerIdentities := []string{"spiffe://euryphos/" + manifest.DeploymentID + "/" + manifest.MasterNodeID + "/nats"}
	if manifest.NATS != nil {
		serverURL = manifest.NATS.Endpoint
		serverName = manifest.NATS.ServerName
		brokerIdentities = append([]string(nil), manifest.NATS.BrokerIdentities...)
	}
	connection, err := natsclient.Connect(natsclient.Config{
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
		ClientService: "nats-auth",
		ServerURL: serverURL,
		ServerName: serverName,
		BrokerIdentities: brokerIdentities,
		ClientCertificatePEM: certificate,
		ClientPrivateKeyPEM: privateKey,
		TrustedRootsPEM: trustRoots,
		ReadRevocationMaterial: readRevocationMaterial,
	})
	if err != nil {
		return nil, fmt.Errorf("establish dedicated NATS auth responder mTLS connection: %w", err)
	}
	return connection, nil
}

func loadMasterNATSConnection(manifestPath string) (*nats.Conn, error) {
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("inspect deployment manifest for Master NATS identity: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read deployment manifest for Master NATS identity: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode deployment manifest for Master NATS identity: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return nil, fmt.Errorf("validate deployment manifest for Master NATS identity: %w", err)
	}

	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for protected PKI access: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(
		pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID),
	)
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for Master NATS client: %w", err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	readRevocationMaterial := func() ([]byte, []byte, error) {
		return store.ReadCurrentRevocationMaterial()
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Master-to-NATS client key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Master-to-NATS client certificate: %w", err)
	}
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read trusted roots for Master-to-NATS TLS: %w", err)
	}
	serverURL := natsclient.DefaultServerURL
	serverName := ""
	brokerIdentities := []string{"spiffe://euryphos/" + manifest.DeploymentID + "/" + manifest.MasterNodeID + "/nats"}
	if manifest.NATS != nil {
		serverURL = manifest.NATS.Endpoint
		serverName = manifest.NATS.ServerName
		brokerIdentities = append([]string(nil), manifest.NATS.BrokerIdentities...)
	}
	connection, err := natsclient.ConnectAndProbe(natsclient.Config{
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
		ServerURL: serverURL,
		ServerName: serverName,
		BrokerIdentities: brokerIdentities,
		ClientCertificatePEM: certificate,
		ClientPrivateKeyPEM: privateKey,
		TrustedRootsPEM: trustRoots,
		ReadRevocationMaterial: readRevocationMaterial,
	})
	if err != nil {
		return nil, fmt.Errorf("establish and verify Master-to-NATS mTLS connection: %w", err)
	}
	return connection, nil
}

// zeroNATSSecret clears a NATS secret from memory.
func zeroNATSSecret(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
