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
	maxNATSBootstrapResponseBytes = 2 << 20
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
	if len(response) == 0 || len(response) > maxNATSBootstrapResponseBytes {
		log.Printf("reject oversized NATS bootstrap response (%d bytes)", len(response))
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

// loadNATSAuthStore opens the protected store with the service-group ownership rules.
func loadNATSAuthStore() (*pki.ProtectedStore, error) {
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
	return store, nil
}

// loadNATSAuthCalloutIssuer loads the protected account key used to sign
// callout authorization responses.
func loadNATSAuthCalloutIssuer() (nkeys.KeyPair, error) {
	store, err := loadNATSAuthStore()
	if err != nil {
		return nil, err
	}
	seed, err := store.ReadNATSAuthAccountSeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout account seed: %w", err)
	}
	defer zeroNATSSecret(seed)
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

// loadNATSAuthCalloutEncryptionKey loads the protected Curve25519 key used
// to decrypt NATS authorization requests and encrypt the responses.
func loadNATSAuthCalloutEncryptionKey() (nkeys.KeyPair, error) {
	store, err := loadNATSAuthStore()
	if err != nil {
		return nil, err
	}
	seed, err := store.ReadNATSAuthCurveSeed()
	if err != nil {
		return nil, fmt.Errorf("read protected NATS auth-callout XKey seed: %w", err)
	}
	defer zeroNATSSecret(seed)
	keyPair, err := nkeys.FromSeed(seed)
	if err != nil {
		return nil, fmt.Errorf("load NATS auth-callout XKey: %w", err)
	}
	publicKey, err := keyPair.PublicKey()
	if err != nil || !strings.HasPrefix(publicKey, "X") {
		keyPair.Wipe()
		return nil, errors.New("protected NATS auth-callout XKey is invalid")
	}
	return keyPair, nil
}

// loadNATSAuthResponderConnection connects the dedicated auth responder before
// the operational Master client. It deliberately does not use the Master health
// probe because the responder has only callback and private-inbox permissions.
func loadNATSAuthResponderConnection(manifestPath string) (*nats.Conn, nkeys.KeyPair, error) {
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect deployment manifest for NATS auth responder: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, nil, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read deployment manifest for NATS auth responder: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, nil, fmt.Errorf("decode deployment manifest for NATS auth responder: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return nil, nil, fmt.Errorf("validate deployment manifest for NATS auth responder: %w", err)
	}
	store, err := loadNATSAuthStore()
	if err != nil {
		return nil, nil, err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, nil, fmt.Errorf("read protected NATS auth responder private key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, nil, fmt.Errorf("read protected NATS auth responder certificate: %w", err)
	}
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, nil, fmt.Errorf("read trusted roots for NATS auth responder: %w", err)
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
	tlsConfig, err := natsclient.NewTLSConfig(natsclient.Config{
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
		return nil, nil, fmt.Errorf("validate NATS auth responder TLS identity: %w", err)
	}
	connection, err := nats.Connect(
		serverURL,
		nats.Secure(tlsConfig),
		nats.Timeout(3*time.Second),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(250*time.Millisecond, 250*time.Millisecond),
		nats.Name("Euryphos NATS auth responder"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("connect isolated NATS auth responder using mandatory mTLS: %w", err)
	}
	if !nkeys.IsValidPublicServerKey(connection.ConnectedServerId()) {
		connection.Close()
		return nil, nil, errors.New("NATS auth responder did not observe a valid broker identity")
	}
	encryptionKey, err := loadNATSAuthCalloutEncryptionKey()
	if err != nil {
		connection.Close()
		return nil, nil, err
	}
	return connection, encryptionKey, nil
}

// startNATSAuthCallout starts the isolated NATS authorization responder.
func (s *Server) startNATSAuthCallout() error {
	if s == nil || s.natsAuthConn == nil {
		return errors.New("dedicated NATS auth responder connection is required")
	}
	issuer, err := loadNATSAuthCalloutIssuer()
	if err != nil {
		return err
	}
	encryptionKey := s.natsAuthEncryptionKey
	if encryptionKey == nil {
		encryptionKey, err = loadNATSAuthCalloutEncryptionKey()
		if err != nil {
			issuer.Wipe()
			return err
		}
	}
	return s.startNATSAuthCalloutWithIssuer(issuer, encryptionKey)
}

// startNATSAuthCalloutWithIssuer starts the auth responder using supplied,
// already-loaded protected keys. The live-broker test injects disposable keys.
func (s *Server) startNATSAuthCalloutWithIssuer(issuer, encryptionKey nkeys.KeyPair) error {
	if s == nil || s.natsAuthConn == nil || issuer == nil || encryptionKey == nil {
		if issuer != nil {
			issuer.Wipe()
		}
		if encryptionKey != nil {
			encryptionKey.Wipe()
		}
		return errors.New("dedicated auth responder connection, account issuer and XKey are required")
	}
	expectedServerID := s.natsAuthConn.ConnectedServerId()
	if !nkeys.IsValidPublicServerKey(expectedServerID) {
		issuer.Wipe()
		encryptionKey.Wipe()
		return errors.New("NATS auth responder did not observe a valid broker identity")
	}
	authorizer, err := natsauth.New(natsauth.Config{
		Issuer: issuer,
		ExpectedServerID: expectedServerID,
		EncryptionKey: encryptionKey,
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
		ControlAuthenticator: s.authenticateNATSControl,
		OnCertificateAuthorized: s.registerNATSAuthenticatedSession,
	})
	if err != nil {
		issuer.Wipe()
		encryptionKey.Wipe()
		return fmt.Errorf("initialize isolated NATS authorization responder: %w", err)
	}
	s.natsAuthIssuerKey = issuer
	s.natsAuthEncryptionKey = encryptionKey

	subscription, err := s.natsAuthConn.Subscribe(natsauth.AuthCalloutSubject, func(message *nats.Msg) {
		if !s.beginNATSCallback() {
			return
		}
		defer s.natsAuthCalloutWG.Done()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		if s.natsAuthConn == nil {
			log.Printf("NATS authorization request rejected: isolated responder connection is unavailable")
			return
		}
		if err := authorizer.UpdateExpectedServerID(s.natsAuthConn.ConnectedServerId()); err != nil {
			log.Printf("NATS authorization request rejected: current broker identity is unavailable: %v", err)
			return
		}
		serverXKey := message.Header.Get("Nats-Server-Xkey")
		response, authErr := authorizer.AuthorizeRequest(ctx, message.Data, serverXKey)
		if authErr != nil {
			log.Printf("NATS authorization request rejected: %v", authErr)
			return
		}
		request, requestErr := s.decodeNATSAuthRequest(message.Data, serverXKey)
		if requestErr == nil && request.ConnectOptions.Username == natsauth.BootstrapUsername {
			responseClaims, responseErr := s.decodeNATSAuthResponse(response, request.Server.XKey)
			if responseErr == nil && responseClaims.Error != "" {
				s.auditNATSBootstrapFailure(ctx, request.ClientInformation.Host, "invalid_bootstrap_credential")
			} else if responseErr == nil {
				if rememberErr := s.rememberNATSBootstrapSession(request); rememberErr != nil {
					log.Printf("NATS bootstrap session could not be registered: %v", rememberErr)
					return
				}
			}
		}
		if err := message.Respond([]byte(response)); err != nil {
			log.Printf("NATS authorization response could not be delivered: %v", err)
		}
	})
	if err != nil {
		issuer.Wipe()
		encryptionKey.Wipe()
		s.natsAuthIssuerKey = nil
		s.natsAuthEncryptionKey = nil
		return fmt.Errorf("subscribe isolated responder to NATS authorization callouts: %w", err)
	}
	s.natsAuthSubscription = subscription
	if err := s.natsAuthConn.FlushTimeout(2 * time.Second); err != nil {
		s.stopNATSAuthCallout()
		return fmt.Errorf("activate isolated NATS authorization responder: %w", err)
	}
	return nil
}

// startNATSBootstrap subscribes the enrollment handler on the application
// Master connection, not in the isolated auth-callout account.
func (s *Server) startNATSBootstrap() error {
	if s == nil || s.natsConn == nil {
		return errors.New("operational Master NATS connection is required for bootstrap enrollment")
	}
	subscription, err := s.natsConn.Subscribe(natsauth.BootstrapSubject, func(message *nats.Msg) {
		if !s.beginNATSCallback() {
			return
		}
		defer s.natsAuthCalloutWG.Done()
		s.handleNATSBootstrapMessage(message)
	})
	if err != nil {
		return fmt.Errorf("subscribe Master NATS connection to bootstrap enrollment: %w", err)
	}
	s.natsBootstrapSubscription = subscription
	if err := s.natsConn.FlushTimeout(2 * time.Second); err != nil {
		_ = subscription.Unsubscribe()
		s.natsBootstrapSubscription = nil
		return fmt.Errorf("activate Master bootstrap enrollment subscription: %w", err)
	}
	return nil
}

// decodeNATSAuthRequest decrypts a callback request using the server XKey and
// verifies that the signed claim advertises that same key.
func (s *Server) decodeNATSAuthRequest(payload []byte, serverXKey string) (*jwt.AuthorizationRequestClaims, error) {
	if s == nil || s.natsAuthEncryptionKey == nil || !strings.HasPrefix(serverXKey, "X") {
		return nil, errors.New("NATS auth-callout encryption context is unavailable")
	}
	decoded, err := s.natsAuthEncryptionKey.Open(payload, serverXKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt NATS auth-callout request: %w", err)
	}
	defer zeroNATSSecret(decoded)
	request, err := jwt.DecodeAuthorizationRequestClaims(string(decoded))
	if err != nil {
		return nil, fmt.Errorf("decode decrypted NATS auth-callout request: %w", err)
	}
	if request.Server.XKey != serverXKey {
		return nil, errors.New("auth-callout request server XKey does not match the NATS header")
	}
	return request, nil
}

// decodeNATSAuthResponse decrypts the signed auth response for bootstrap audit
// inspection. The broker independently decrypts the same response for the client.
func (s *Server) decodeNATSAuthResponse(payload string, serverXKey string) (*jwt.AuthorizationResponseClaims, error) {
	if s == nil || s.natsAuthEncryptionKey == nil {
		return nil, errors.New("NATS auth-callout encryption context is unavailable")
	}
	decoded, err := s.natsAuthEncryptionKey.Open([]byte(payload), serverXKey)
	if err != nil {
		return nil, fmt.Errorf("decrypt NATS auth-callout response: %w", err)
	}
	defer zeroNATSSecret(decoded)
	response, err := jwt.DecodeAuthorizationResponseClaims(string(decoded))
	if err != nil {
		return nil, fmt.Errorf("decode decrypted NATS auth-callout response: %w", err)
	}
	return response, nil
}

// stopNATSAuthCallout drains both NATS callback surfaces and wipes responder keys.
func (s *Server) stopNATSAuthCallout() {
	if s == nil {
		return
	}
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
	if s.natsAuthIssuerKey != nil {
		s.natsAuthIssuerKey.Wipe()
		s.natsAuthIssuerKey = nil
	}
	if s.natsAuthEncryptionKey != nil {
		s.natsAuthEncryptionKey.Wipe()
		s.natsAuthEncryptionKey = nil
	}
}

func (s *Server) masterNATSAuthStore() (*pki.ProtectedStore, error) {
	if s != nil && s.natsAuthStoreLoader != nil {
		return s.natsAuthStoreLoader()
	}
	return loadNATSAuthStore()
}

// authenticateNATSMaster validates the presented Master certificate against
// the exact currently installed Master identity and the protected current CRL.
func (s *Server) authenticateNATSMaster(ctx context.Context, chain []*x509.Certificate) error {
	if s != nil && s.masterNATSAuthenticator != nil {
		return s.masterNATSAuthenticator(ctx, chain)
	}
	if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil {
		return errors.New("verified Master certificate chain is incomplete")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	manifestPath := defaultDeploymentManifestPath
	if s != nil && s.deploymentManifestPath != "" {
		manifestPath = s.deploymentManifestPath
	}
	info, err := os.Lstat(manifestPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return errors.New("protected deployment manifest is unavailable for Master NATS authorization")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read protected deployment manifest for Master NATS authorization: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("decode deployment manifest for Master NATS authorization: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return fmt.Errorf("validate deployment manifest for Master NATS authorization: %w", err)
	}
	store, err := s.masterNATSAuthStore()
	if err != nil {
		return err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return fmt.Errorf("read current protected Master NATS certificate: %w", err)
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return fmt.Errorf("read current protected Master NATS key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return fmt.Errorf("read current protected Master NATS trust roots: %w", err)
	}
	issuerPEM, crlPEM, err := store.ReadCurrentRevocationMaterial()
	if err != nil {
		return fmt.Errorf("read current protected Master NATS revocation material: %w", err)
	}
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(
		certificate, privateKey, trustRoots, crlPEM, identity, time.Now().UTC(),
	); err != nil {
		return fmt.Errorf("active Master certificate failed current CRL validation: %w", err)
	}
	if err := validatePresentedNATSMasterCertificate(chain, certificate, issuerPEM, crlPEM, time.Now().UTC()); err != nil {
		return err
	}
	return ctx.Err()
}

 // authenticateNATSControl validates the exact currently installed broker-control
// certificate against its direct issuer and the protected current CRL.
func (s *Server) authenticateNATSControl(ctx context.Context, chain []*x509.Certificate) error {
	if s != nil && s.natsControlAuthenticator != nil {
		return s.natsControlAuthenticator(ctx, chain)
	}
	if ctx == nil || len(chain) < 2 || chain[0] == nil || chain[1] == nil ||
		!natsauth.HasNATSControlServiceIdentity(chain[0]) {
		return errors.New("verified NATS broker-control certificate chain is incomplete or has the wrong service identity")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	manifestPath := defaultDeploymentManifestPath
	if s != nil && s.deploymentManifestPath != "" {
		manifestPath = s.deploymentManifestPath
	}
	info, err := os.Lstat(manifestPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return errors.New("protected deployment manifest is unavailable for NATS broker-control authorization")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("read protected deployment manifest for NATS broker-control authorization: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("decode protected deployment manifest for NATS broker-control authorization: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return fmt.Errorf("validate protected deployment manifest for NATS broker-control authorization: %w", err)
	}
	store, err := s.masterNATSAuthStore()
	if err != nil {
		return err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return fmt.Errorf("read current protected NATS broker-control certificate: %w", err)
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return fmt.Errorf("read current protected NATS broker-control key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return fmt.Errorf("read current protected NATS broker-control trust roots: %w", err)
	}
	issuerPEM, crlPEM, err := store.ReadCurrentRevocationMaterial()
	if err != nil {
		return fmt.Errorf("read current protected NATS broker-control revocation material: %w", err)
	}
	now := time.Now().UTC()
	if _, _, err := pki.ValidateIdentityCertificateWithCRL(certificate, privateKey, trustRoots, crlPEM, identity, now); err != nil {
		return fmt.Errorf("active NATS broker-control certificate failed current CRL validation: %w", err)
	}
	if err := validatePresentedNATSInternalServiceCertificate(chain, certificate, issuerPEM, crlPEM, now, "NATS broker-control"); err != nil {
		return err
	}
	return ctx.Err()
}

// validatePresentedNATSMasterCertificate enforces the exact active Master
// identity and its direct-issuer CRL at the broker authorization boundary.
func validatePresentedNATSMasterCertificate(
	chain []*x509.Certificate,
	activeCertificatePEM, issuerPEM, crlPEM []byte,
	now time.Time,
) error {
	return validatePresentedNATSInternalServiceCertificate(chain, activeCertificatePEM, issuerPEM, crlPEM, now, "Master")
}

func validatePresentedNATSInternalServiceCertificate(
	chain []*x509.Certificate,
	activeCertificatePEM, issuerPEM, crlPEM []byte,
	now time.Time,
	service string,
) error {
	if len(chain) < 2 || chain[0] == nil || chain[1] == nil {
		return fmt.Errorf("verified %s certificate chain is incomplete", service)
	}
	block, _ := pem.Decode(activeCertificatePEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return fmt.Errorf("protected %s certificate chain is malformed", service)
	}
	activeLeaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Errorf("parse active %s leaf: %w", service, err)
	}
	issuerBlock, _ := pem.Decode(issuerPEM)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" {
		return fmt.Errorf("current %s issuing intermediate is malformed", service)
	}
	if !bytes.Equal(chain[0].Raw, activeLeaf.Raw) {
		return fmt.Errorf("presented %s certificate is not the exact active protected identity", service)
	}
	if !bytes.Equal(chain[1].Raw, issuerBlock.Bytes) {
		return fmt.Errorf("presented %s chain does not use the current direct issuer", service)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: chain[0].Raw})
	if _, err := pki.ValidateCertificateRevocation(leafPEM, issuerPEM, crlPEM, now); err != nil {
		return fmt.Errorf("presented %s certificate failed current CRL validation: %w", service, err)
	}
	return nil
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


func loadNATSControlConnection(manifestPath string) (*nats.Conn, error) {
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("inspect deployment manifest for NATS broker-control client: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read deployment manifest for NATS broker-control client: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode deployment manifest for NATS broker-control client: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return nil, fmt.Errorf("validate deployment manifest for NATS broker-control client: %w", err)
	}
	store, err := loadNATSAuthStore()
	if err != nil {
		return nil, err
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected NATS broker-control private key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected NATS broker-control certificate: %w", err)
	}
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read trusted roots for NATS broker-control TLS: %w", err)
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
	tlsConfig, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
		ClientService: "nats-control",
		ServerURL: serverURL,
		ServerName: serverName,
		BrokerIdentities: brokerIdentities,
		ClientCertificatePEM: certificate,
		ClientPrivateKeyPEM: privateKey,
		TrustedRootsPEM: trustRoots,
		ReadRevocationMaterial: readRevocationMaterial,
	})
	if err != nil {
		return nil, fmt.Errorf("validate NATS broker-control TLS identity: %w", err)
	}
	connection, err := nats.Connect(
		serverURL,
		nats.Secure(tlsConfig),
		nats.Timeout(3*time.Second),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.ReconnectJitter(250*time.Millisecond, 250*time.Millisecond),
		nats.Name("Euryphos NATS broker-control client"),
	)
	if err != nil {
		return nil, fmt.Errorf("connect dedicated NATS broker-control client using mandatory mTLS: %w", err)
	}
	if !nkeys.IsValidPublicServerKey(connection.ConnectedServerId()) {
		connection.Close()
		return nil, errors.New("NATS broker-control client did not observe a valid broker process identity")
	}
	return connection, nil
}

// zeroNATSSecret clears a NATS secret from memory.
func zeroNATSSecret(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
