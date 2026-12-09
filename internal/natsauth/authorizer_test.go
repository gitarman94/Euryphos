package natsauth

import (
	"context"
	"crypto/ed25519"
	"errors"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

const testDeviceID = "3d2f1e5a-4b6c-4d8e-9f10-112233445566"
const testInboxPrefix = "_INBOX.EURY.00112233445566778899aabbccddeeff"

func TestBootstrapAuthorizationIsLimitedToEnrollmentAndPrivateInbox(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server, func(_ context.Context, token string) error {
		if token != "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1" {
			t.Fatal("unexpected bootstrap token")
		}
		return nil
	}, func(context.Context, []*x509.Certificate) (string, error) {
		t.Fatal("bootstrap flow must not call device authentication")
		return "", nil
	})

	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.ClientInformation.User = BootstrapUsername
		request.ConnectOptions.Username = BootstrapUsername
		request.ConnectOptions.Password = "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
		request.TLS = &jwt.ClientTLS{Version: "TLSv1.3"}
	})
	response, userClaims := decodeTestResponse(t, responseToken)
	if response.Error != "" {
		t.Fatalf("unexpected authorization denial: %s", response.Error)
	}
	wantPublish := jwt.StringList{BootstrapSubject}
	if got := userClaims.Permissions.Pub.Allow; !equalStrings(got, wantPublish) {
		t.Fatalf("publish permission = %v, want %v", got, wantPublish)
	}
	wantSubscribe := jwt.StringList{testInboxPrefix + ".*.*"}
	if got := userClaims.Permissions.Sub.Allow; !equalStrings(got, wantSubscribe) {
		t.Fatalf("subscribe permission = %v, want %v", got, wantSubscribe)
	}
	if userClaims.Audience != "$G" {
		t.Fatalf("user JWT audience = %q, want $G", userClaims.Audience)
	}
}

func TestBootstrapCredentialCannotBeCombinedWithClientCertificate(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server, func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) {
			t.Fatal("bootstrap flow must not call device authentication")
			return "", nil
		})
	chain := testVerifiedChain(t)
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.ClientInformation.User = BootstrapUsername
		request.ConnectOptions.Username = BootstrapUsername
		request.ConnectOptions.Password = "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
		request.TLS = chain
	})
	response, _ := decodeTestResponse(t, responseToken)
	if response.Error == "" {
		t.Fatal("bootstrap credential with a client certificate was authorized")
	}
}

func TestDeviceAuthorizationIsScopedToCertificateIdentity(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	var called bool
	authorizer := testAuthorizer(t, issuer, server, func(context.Context, string) error {
		t.Fatal("device flow must not call bootstrap authentication")
		return nil
	}, func(_ context.Context, chain []*x509.Certificate) (string, error) {
		called = true
		if len(chain) < 2 || chain[0].Subject.CommonName != "Euryphos agent endpoint_device" {
			t.Fatal("device authenticator did not receive the verified leaf and issuer")
		}
		return testDeviceID, nil
	})
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	})
	response, userClaims := decodeTestResponse(t, responseToken)
	if response.Error != "" || !called {
		t.Fatalf("device authorization failed: error=%q called=%v", response.Error, called)
	}
	publish := jwt.StringList{
		"euryphos.v1.devices." + testDeviceID + ".checkin",
		"euryphos.v1.devices." + testDeviceID + ".inventory",
		"euryphos.v1.devices." + testDeviceID + ".results",
	}
	subscribe := jwt.StringList{
		"euryphos.v1.devices." + testDeviceID + ".work.>",
		"euryphos.v1.devices." + testDeviceID + ".control",
		testInboxPrefix + ".*.*",
	}
	if !equalStrings(userClaims.Permissions.Pub.Allow, publish) {
		t.Fatalf("device publish permissions = %v, want %v", userClaims.Permissions.Pub.Allow, publish)
	}
	if !equalStrings(userClaims.Permissions.Sub.Allow, subscribe) {
		t.Fatalf("device subscribe permissions = %v, want %v", userClaims.Permissions.Sub.Allow, subscribe)
	}
	for _, permission := range append(append(jwt.StringList{}, userClaims.Permissions.Pub.Allow...), userClaims.Permissions.Sub.Allow...) {
		if contains(permission, "another-device") || permission == "euryphos.v1.devices.>" || permission == "_INBOX.>" {
			t.Fatalf("broad or cross-device permission issued: %q", permission)
		}
	}
}

func TestInvalidDeviceIdentityIsDenied(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server, func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) { return "not-a-uuid", nil })
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	})
	response, _ := decodeTestResponse(t, responseToken)
	if response.Error == "" {
		t.Fatal("invalid device identity was authorized")
	}
}



func TestMasterAuthorizationUsesCRLAwareCallbackAndMasterScopedPermissions(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	var masterCalled, deviceCalled bool
	authorizer := testAuthorizerWithMaster(t, issuer, server,
		func(context.Context, string) error {
			t.Fatal("Master certificate flow must not call bootstrap authentication")
			return nil
		},
		func(context.Context, []*x509.Certificate) (string, error) {
			deviceCalled = true
			return testDeviceID, nil
		},
		func(_ context.Context, chain []*x509.Certificate) (bool, error) {
			masterCalled = true
			if len(chain) != 2 || len(chain[0].URIs) != 1 ||
				chain[0].URIs[0].String() != "spiffe://euryphos/deployment-01/master-01/master" {
				return true, errors.New("Master certificate identity mismatch")
			}
			return true, nil
		})

	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedMasterChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil || !masterCalled || deviceCalled {
		t.Fatalf("Master authorization failed: error=%q master=%v device=%v", response.Error, masterCalled, deviceCalled)
	}
	wantPublish := jwt.StringList{
		"euryphos.v1.health.probe",
		"$SYS._INBOX.>",
		"_INBOX.EURY.>",
		"euryphos.v1.devices.*.work.>",
		"euryphos.v1.devices.*.control",
	}
	wantSubscribe := jwt.StringList{
		"euryphos.v1.health.probe",
		BootstrapSubject,
		"euryphos.v1.devices.*.results",
	}
	if !equalStrings(claims.Permissions.Pub.Allow, wantPublish) {
		t.Fatalf("Master publish permissions = %v, want %v", claims.Permissions.Pub.Allow, wantPublish)
	}
	if !equalStrings(claims.Permissions.Sub.Allow, wantSubscribe) {
		t.Fatalf("Master subscribe permissions = %v, want %v", claims.Permissions.Sub.Allow, wantSubscribe)
	}
	if contains(strings.Join(claims.Permissions.Pub.Allow, " "), AuthCalloutSubject) ||
		contains(strings.Join(claims.Permissions.Sub.Allow, " "), AuthCalloutSubject) {
		t.Fatal("Master application JWT retained direct auth-callout subject access")
	}
}

func TestMasterAuthorizationFailsClosedWhenCRLCallbackRejectsCertificate(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	deviceCalled := false
	authorizer := testAuthorizerWithMaster(t, issuer, server,
		func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) {
			deviceCalled = true
			return testDeviceID, nil
		},
		func(context.Context, []*x509.Certificate) (bool, error) {
			return true, errors.New("certificate is revoked")
		})
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedMasterChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error == "" || claims != nil || deviceCalled {
		t.Fatalf("revoked Master identity was not denied before device authorization: error=%q claims=%v device=%v", response.Error, claims, deviceCalled)
	}
}

func testVerifiedMasterChain(t *testing.T) *jwt.ClientTLS {
	t.Helper()
	now := time.Now().UTC()
	rootPublic, rootKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(11),
		Subject:               pkix.Name{CommonName: "Euryphos Test Master Issuer"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	leafPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uri, err := urlParse("spiffe://euryphos/deployment-01/master-01/master")
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(12),
		Subject:      pkix.Name{CommonName: "Euryphos master internal_service_client"},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(30 * time.Minute),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs:                  []*url.URL{uri},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, root, leafPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	rootPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	return &jwt.ClientTLS{VerifiedChains: []jwt.StringList{{string(leafPEM), string(rootPEM)}}}
}

func TestExpectedServerIDRefreshAfterBrokerReconnect(t *testing.T) {
	issuer, originalServer, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, originalServer,
		func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil })

	reconnectedServer, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	defer reconnectedServer.Wipe()
	reconnectedID, err := reconnectedServer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.UpdateExpectedServerID(reconnectedID); err != nil {
		t.Fatalf("refresh expected broker identity: %v", err)
	}

	responseToken := authorizeTestRequest(t, authorizer, reconnectedServer, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	})
	response, _ := decodeTestResponse(t, responseToken)
	if response.Error != "" {
		t.Fatalf("authorization from reconnected broker was denied: %s", response.Error)
	}

	if _, err := authorizeTestRequestRaw(t, authorizer, originalServer, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	}); err == nil {
		t.Fatal("authorization request from the previous broker identity remained trusted")
	}
}

func TestExpectedServerIDRefreshRejectsInvalidIdentity(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil })
	if err := authorizer.UpdateExpectedServerID("not-a-server-nkey"); err == nil {
		t.Fatal("invalid broker identity was accepted")
	}
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	})
	response, _ := decodeTestResponse(t, responseToken)
	if response.Error != "" {
		t.Fatalf("invalid update changed the existing trusted server identity: %s", response.Error)
	}
}

func TestRejectsAuthorizationRequestFromUnpinnedNATSServer(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil })
	untrustedServer, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	defer untrustedServer.Wipe()

	_, err = authorizeTestRequestRaw(t, authorizer, untrustedServer, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.TLS = testVerifiedChain(t)
	})
	if err == nil {
		t.Fatal("authorization request signed by an unpinned NATS server was accepted")
	}
}

func TestMalformedInboxAndUnexpectedCredentialAreRejected(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server, func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil })
	for name, mutate := range map[string]func(*jwt.AuthorizationRequestClaims){
		"invalid inbox": func(request *jwt.AuthorizationRequestClaims) {
			request.ClientInformation.Name = "_INBOX.>"
			request.ConnectOptions.Name = "_INBOX.>"
		},
		"secondary credential": func(request *jwt.AuthorizationRequestClaims) {
			request.ClientInformation.Name = testInboxPrefix
			request.ConnectOptions.Name = testInboxPrefix
			request.ConnectOptions.Token = "unexpected"
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := authorizeTestRequestRaw(t, authorizer, server, user, issuerPublic, mutate)
			if err == nil {
				t.Fatal("malformed authorization request was accepted")
			}
		})
	}
}

func testKeys(t *testing.T) (nkeys.KeyPair, nkeys.KeyPair, nkeys.KeyPair, string) {
	t.Helper()
	issuer, err := nkeys.CreateAccount()
	if err != nil {
		t.Fatal(err)
	}
	server, err := nkeys.CreateServer()
	if err != nil {
		t.Fatal(err)
	}
	user, err := nkeys.CreateUser()
	if err != nil {
		t.Fatal(err)
	}
	issuerPublic, err := issuer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	return issuer, server, user, issuerPublic
}

func testAuthorizer(t *testing.T, issuer, server nkeys.KeyPair, bootstrap BootstrapAuthenticator, device DeviceAuthenticator) *Authorizer {
	return testAuthorizerWithMaster(t, issuer, server, bootstrap, device, nil)
}

func testAuthorizerWithMaster(t *testing.T, issuer, server nkeys.KeyPair, bootstrap BootstrapAuthenticator, device DeviceAuthenticator, master MasterAuthenticator) *Authorizer {
	t.Helper()
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		BootstrapAuthenticator: bootstrap,
		DeviceAuthenticator: device,
		MasterAuthenticator: master,
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	return authorizer
}

func authorizeTestRequest(t *testing.T, authorizer *Authorizer, server, user nkeys.KeyPair, issuerPublic string, mutate func(*jwt.AuthorizationRequestClaims)) string {
	t.Helper()
	token, err := authorizeTestRequestRaw(t, authorizer, server, user, issuerPublic, mutate)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func authorizeTestRequestRaw(t *testing.T, authorizer *Authorizer, server, user nkeys.KeyPair, issuerPublic string, mutate func(*jwt.AuthorizationRequestClaims)) (string, error) {
	t.Helper()
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	userPublic, err := user.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	request := jwt.NewAuthorizationRequestClaims(issuerPublic)
	request.Audience = AuthorizationRequestAudience
	request.UserNkey = userPublic
	request.Server = jwt.ServerID{ID: serverPublic}
	request.Expires = time.Now().Add(30 * time.Second).Unix()
	request.ClientInformation.Name = testInboxPrefix
	request.ConnectOptions.Name = testInboxPrefix
	if mutate != nil {
		mutate(request)
	}
	signedRequest, err := request.Encode(server)
	if err != nil {
		t.Fatal(err)
	}
	return authorizer.AuthorizeRequest(context.Background(), []byte(signedRequest))
}

func decodeTestResponse(t *testing.T, token string) (*jwt.AuthorizationResponseClaims, *jwt.UserClaims) {
	t.Helper()
	response, err := jwt.DecodeAuthorizationResponseClaims(token)
	if err != nil {
		t.Fatal(err)
	}
	if response.Error != "" {
		return response, nil
	}
	claims, err := jwt.DecodeUserClaims(response.Jwt)
	if err != nil {
		t.Fatal(err)
	}
	return response, claims
}

func testVerifiedChain(t *testing.T) *jwt.ClientTLS {
	t.Helper()
	now := time.Now().UTC()
	rootPublic, rootKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{CommonName: "Euryphos Test Issuer"},
		NotBefore: now.Add(-time.Hour),
		NotAfter: now.Add(time.Hour),
		IsCA: true,
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	leafPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	uri, err := urlParse("urn:euryphos:device:" + testDeviceID)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{CommonName: "Euryphos agent endpoint_device"},
		NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(30 * time.Minute),
		BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		URIs: []*url.URL{uri},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, root, leafPublic, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leafPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	rootPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	return &jwt.ClientTLS{
		VerifiedChains: []jwt.StringList{{string(leafPEM), string(rootPEM)}},
	}
}

func urlParse(value string) (*url.URL, error) {
	return url.Parse(value)
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func contains(value, part string) bool {
	return strings.Contains(value, part)
}
