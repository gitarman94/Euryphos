package natsauth

import (
	"context"
	"errors"
	"crypto/ed25519"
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
		if len(chain) < 2 || chain[0].Subject.CommonName != "Euryphos agent endpoint_device" ||
			hasMasterServiceIdentity(chain[0]) {
			t.Fatal("device authenticator did not receive the verified endpoint-device certificate chain")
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

func TestMasterAuthorizationUsesDedicatedMasterAuthenticator(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	var masterCalled, deviceCalled bool
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: func() string { value, _ := server.PublicKey(); return value }(),
		BootstrapAuthenticator: func(context.Context, string) error {
			t.Fatal("Master authorization must not invoke bootstrap authentication")
			return nil
		},
		MasterAuthenticator: func(_ context.Context, chain []*x509.Certificate) error {
			masterCalled = true
			if len(chain) < 2 || !hasMasterServiceIdentity(chain[0]) {
				t.Fatal("Master authenticator did not receive the TLS-verified Master identity")
			}
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			deviceCalled = true
			return testDeviceID, nil
		},
		OnCertificateAuthorized: func(context.Context, CertificateSession) error { return nil },
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ConnectOptions.Username = ""
		request.ConnectOptions.Password = ""
		request.ClientInformation.User = ""
		request.ClientInformation.Name = "Euryphos Master"
		request.ConnectOptions.Name = "Euryphos Master"
		request.TLS = testVerifiedMasterChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil || !masterCalled || deviceCalled {
		t.Fatalf("Master authorization path failed: error=%q claims=%v master=%t device=%t",
			response.Error, claims != nil, masterCalled, deviceCalled)
	}
	expectedPublish := jwt.StringList{
		"euryphos.v1.health.probe",
		"$SYS._INBOX.>",
		"_INBOX.EURY.>",
		"euryphos.v1.devices.*.work.>",
		"euryphos.v1.devices.*.control",
	}
	expectedSubscribe := jwt.StringList{
		"euryphos.v1.health.probe",
		BootstrapSubject,
		"euryphos.v1.devices.*.results",
	}
	if !equalStrings(claims.Permissions.Pub.Allow, expectedPublish) ||
		!equalStrings(claims.Permissions.Sub.Allow, expectedSubscribe) {
		t.Fatalf("Master permissions = pub %v sub %v", claims.Permissions.Pub.Allow, claims.Permissions.Sub.Allow)
	}
}

func TestControlAuthorizationUsesDedicatedSystemAccountAndLeastPrivilege(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	var controlCalled, masterCalled, deviceCalled bool
	var registered CertificateSession
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		BootstrapAuthenticator: func(context.Context, string) error {
			t.Fatal("broker-control authorization must not invoke bootstrap authentication")
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			deviceCalled = true
			return "", errors.New("broker-control certificate is not a device identity")
		},
		MasterAuthenticator: func(context.Context, []*x509.Certificate) error {
			masterCalled = true
			return errors.New("broker-control certificate is not the Master identity")
		},
		ControlAuthenticator: func(_ context.Context, chain []*x509.Certificate) error {
			controlCalled = true
			if len(chain) < 2 || !HasNATSControlServiceIdentity(chain[0]) {
				t.Fatal("control authenticator did not receive the TLS-verified nats-control certificate")
			}
			return nil
		},
		OnCertificateAuthorized: func(_ context.Context, session CertificateSession) error {
			registered = session
			return nil
		},
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ConnectOptions.Username = ""
		request.ConnectOptions.Password = ""
		request.ClientInformation.User = ""
		request.ClientInformation.Name = "Euryphos NATS broker-control client"
		request.ConnectOptions.Name = "Euryphos NATS broker-control client"
		request.TLS = testVerifiedControlChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil || !controlCalled || masterCalled || deviceCalled {
		t.Fatalf("broker-control authorization failed: error=%q claims=%v control=%t master=%t device=%t",
			response.Error, claims != nil, controlCalled, masterCalled, deviceCalled)
	}
	if claims.Audience != BrokerControlAccount {
		t.Fatalf("broker-control JWT audience=%q, want %q", claims.Audience, BrokerControlAccount)
	}
	if !equalStrings(claims.Permissions.Pub.Allow, jwt.StringList{"$SYS.REQ.SERVER." + serverPublic + ".KICK"}) ||
		!equalStrings(claims.Permissions.Sub.Allow, jwt.StringList{"_INBOX.>"}) {
		t.Fatalf("broker-control permissions exceed the KICK request/reply scope: pub=%v sub=%v",
			claims.Permissions.Pub.Allow, claims.Permissions.Sub.Allow)
	}
	if registered.IdentityType != CertificateIdentityControl ||
		registered.IdentityID != "spiffe://euryphos/deployment-01/master-01/nats-control" {
		t.Fatalf("registered session did not retain the exact broker-control identity: %+v", registered)
	}
}

func TestRevokedNATSControlCertificateIsDeniedWithoutFallback(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	var masterCalled, deviceCalled bool
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		BootstrapAuthenticator: func(context.Context, string) error { return errors.New("not bootstrap") },
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			deviceCalled = true
			return testDeviceID, nil
		},
		MasterAuthenticator: func(context.Context, []*x509.Certificate) error {
			masterCalled = true
			return nil
		},
		ControlAuthenticator: func(context.Context, []*x509.Certificate) error {
			return errors.New("broker-control certificate revoked by current CRL")
		},
		OnCertificateAuthorized: func(context.Context, CertificateSession) error { return nil },
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ConnectOptions.Username = ""
		request.ConnectOptions.Password = ""
		request.ClientInformation.User = ""
		request.ClientInformation.Name = "Euryphos NATS broker-control client"
		request.ConnectOptions.Name = "Euryphos NATS broker-control client"
		request.TLS = testVerifiedControlChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error == "" || claims != nil {
		t.Fatal("revoked broker-control certificate received a NATS user JWT")
	}
	if masterCalled || deviceCalled {
		t.Fatalf("revoked broker-control certificate fell through to another identity path: master=%t device=%t", masterCalled, deviceCalled)
	}
}

func TestMasterHealthProbeOnlyCannotAuthorizeOperationalSubjects(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	var masterCalled bool
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: func() string { value, _ := server.PublicKey(); return value }(),
		BootstrapAuthenticator: func(context.Context, string) error {
			t.Fatal("probe-only Master authorization must not invoke bootstrap authentication")
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			t.Fatal("probe-only Master authorization must not invoke device authentication")
			return "", nil
		},
		MasterAuthenticator: func(_ context.Context, chain []*x509.Certificate) error {
			masterCalled = true
			if len(chain) < 2 || !hasMasterServiceIdentity(chain[0]) {
				t.Fatal("probe-only responder did not receive the TLS-verified Master identity")
			}
			return nil
		},
		MasterHealthProbeOnly: true,
		JWTLifetime: 2 * time.Minute,
	})
	if err != nil { t.Fatal(err) }
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ConnectOptions.Username = ""
		request.ConnectOptions.Password = ""
		request.ClientInformation.User = ""
		request.ClientInformation.Name = "Euryphos Setup activation probe"
		request.ConnectOptions.Name = "Euryphos Setup activation probe"
		request.TLS = testVerifiedMasterChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil || !masterCalled {
		t.Fatalf("probe-only Master authorization failed: error=%q claims=%v master=%t", response.Error, claims != nil, masterCalled)
	}
	if !equalStrings(claims.Permissions.Pub.Allow, jwt.StringList{"euryphos.v1.health.probe"}) ||
		!equalStrings(claims.Permissions.Sub.Allow, jwt.StringList{"euryphos.v1.health.probe"}) {
		t.Fatalf("temporary Setup responder granted permissions beyond health probe: pub=%v sub=%v", claims.Permissions.Pub.Allow, claims.Permissions.Sub.Allow)
	}
}

func TestRevokedMasterCertificateIsDenied(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error { return errors.New("not bootstrap") },
		func(context.Context, []*x509.Certificate) (string, error) {
			return "", errors.New("Master certificate is not a device identity")
		},
	)
	deviceCalled := false
	authorizer.deviceAuthenticator = func(context.Context, []*x509.Certificate) (string, error) {
		deviceCalled = true
		return testDeviceID, nil
	}
	authorizer.masterAuthenticator = func(context.Context, []*x509.Certificate) error {
		return errors.New("Master certificate revoked by current CRL")
	}
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ConnectOptions.Username = ""
		request.ConnectOptions.Password = ""
		request.ClientInformation.User = ""
		request.TLS = testVerifiedMasterChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error == "" || claims != nil {
		t.Fatal("revoked Master certificate received a NATS user JWT")
	}
	if deviceCalled {
		t.Fatal("revoked Master certificate fell through to device authorization")
	}
}

func TestAuthCalloutXKeyEncryptsRequestsAndResponses(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	responderKey, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer responderKey.Wipe()
	serverXKey, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer serverXKey.Wipe()
	serverPublic, _ := server.PublicKey()
	responderPublic, _ := responderKey.PublicKey()
	serverXPublic, _ := serverXKey.PublicKey()
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		EncryptionKey: responderKey,
		BootstrapAuthenticator: func(_ context.Context, token string) error {
			if token != strings.Repeat("B", 64) {
				return errors.New("invalid test credential")
			}
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			return "", errors.New("device authorization is not expected")
		},
		MasterAuthenticator: func(context.Context, []*x509.Certificate) error {
			return errors.New("Master authorization is not expected")
		},
		OnCertificateAuthorized: func(context.Context, CertificateSession) error { return nil },
		JWTLifetime: 10 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	request := jwt.NewAuthorizationRequestClaims(issuerPublic)
	request.Audience = AuthorizationRequestAudience
	request.UserNkey, err = user.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	request.Server = jwt.ServerID{ID: serverPublic, XKey: serverXPublic}
	request.Expires = time.Now().Add(30 * time.Second).Unix()
	request.ConnectOptions.Username = BootstrapUsername
	request.ConnectOptions.Password = strings.Repeat("B", 64)
	request.ConnectOptions.Name = testInboxPrefix
	request.ClientInformation.User = BootstrapUsername
	request.ClientInformation.Name = testInboxPrefix
	plain, err := request.Encode(server)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := serverXKey.Seal([]byte(plain), responderPublic)
	if err != nil {
		t.Fatal(err)
	}
	responseBytes, err := authorizer.AuthorizeRequest(context.Background(), encrypted, serverXPublic)
	if err != nil {
		t.Fatalf("authorize encrypted callout request: %v", err)
	}
	plainResponse, err := serverXKey.Open([]byte(responseBytes), responderPublic)
	if err != nil {
		t.Fatalf("decrypt encrypted callout response: %v", err)
	}
	response, err := jwt.DecodeAuthorizationResponseClaims(string(plainResponse))
	if err != nil {
		t.Fatalf("decode signed callout response: %v", err)
	}
	if response.Error != "" || response.Jwt == "" {
		t.Fatalf("encrypted bootstrap authorization was denied: %+v", response)
	}
	userClaims, err := jwt.DecodeUserClaims(response.Jwt)
	if err != nil {
		t.Fatal(err)
	}
	if !equalStrings(userClaims.Permissions.Pub.Allow, jwt.StringList{BootstrapSubject}) ||
		!equalStrings(userClaims.Permissions.Sub.Allow, jwt.StringList{testInboxPrefix + ".*.*"}) {
		t.Fatalf("encrypted bootstrap permissions are too broad: pub=%v sub=%v",
			userClaims.Permissions.Pub.Allow, userClaims.Permissions.Sub.Allow)
	}

	if _, err := authorizer.AuthorizeRequest(context.Background(), encrypted); err == nil {
		t.Fatal("encrypted request without its server XKey header was accepted")
	}
	otherServerKey, err := nkeys.CreateCurveKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer otherServerKey.Wipe()
	otherServerXPublic, _ := otherServerKey.PublicKey()
	if _, err := authorizer.AuthorizeRequest(context.Background(), encrypted, otherServerXPublic); err == nil {
		t.Fatal("encrypted request with a mismatched server XKey was accepted")
	}
	if _, err := authorizer.AuthorizeRequest(context.Background(), []byte(plain), serverXPublic); err == nil {
		t.Fatal("plaintext authorization request bypassed configured XKey encryption")
	}
	tampered := append([]byte(nil), encrypted...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := authorizer.AuthorizeRequest(context.Background(), tampered, serverXPublic); err == nil {
		t.Fatal("tampered encrypted authorization request was accepted")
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

func testAuthorizer(t *testing.T, issuer, server nkeys.KeyPair, bootstrap BootstrapAuthenticator, device DeviceAuthenticator, handlers ...CertificateSessionHandler) *Authorizer {
	t.Helper()
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	handler := CertificateSessionHandler(func(context.Context, CertificateSession) error { return nil })
	if len(handlers) > 1 {
		t.Fatal("test authorizer accepts at most one certificate-session handler")
	}
	if len(handlers) == 1 {
		handler = handlers[0]
	}
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		BootstrapAuthenticator: bootstrap,
		DeviceAuthenticator: device,
		MasterAuthenticator: func(context.Context, []*x509.Certificate) error {
			return context.DeadlineExceeded
		},
		OnCertificateAuthorized: handler,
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
	request.ClientInformation.ID = 12345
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
	return testVerifiedChainWithLeafExpiry(t, time.Now().UTC().Add(30*time.Minute))
}

func testVerifiedChainWithLeafExpiry(t *testing.T, leafNotAfter time.Time) *jwt.ClientTLS {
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
		NotAfter: leafNotAfter,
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

func testVerifiedMasterChain(t *testing.T) *jwt.ClientTLS {
	return testVerifiedServiceChain(t, "master")
}

func testVerifiedControlChain(t *testing.T) *jwt.ClientTLS {
	return testVerifiedServiceChain(t, "nats-control")
}

func testVerifiedServiceChain(t *testing.T, service string) *jwt.ClientTLS {
	t.Helper()
	now := time.Now().UTC()
	rootPublic, rootKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(11),
		Subject: pkix.Name{CommonName: "Euryphos Master Test Issuer"},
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
	uri, err := urlParse("spiffe://euryphos/deployment-01/master-01/" + service)
	if err != nil {
		t.Fatal(err)
	}
	leafTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(12),
		Subject: pkix.Name{CommonName: "Euryphos " + service + " internal_service_client"},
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


func TestDeviceAuthorizationRegistersExactCertificateSessionBeforeGrant(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	var registered CertificateSession
	calls := 0
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error {
			t.Fatal("device flow must not use bootstrap authentication")
			return nil
		},
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil },
		func(ctx context.Context, session CertificateSession) error {
			calls++
			if err := ctx.Err(); err != nil {
				return err
			}
			registered = session
			return session.Validate()
		},
	)
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.TLS = testVerifiedChain(t)
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil {
		t.Fatalf("certificate-authenticated device request was denied: %s", response.Error)
	}
	if calls != 1 {
		t.Fatalf("certificate-session registration calls = %d, want 1", calls)
	}
	if registered.BrokerServerID == "" || registered.ConnectionID != 12345 ||
		registered.ClientName != testInboxPrefix || registered.IdentityType != CertificateIdentityDevice ||
		registered.IdentityID != testDeviceID {
		t.Fatalf("registered session lost broker/client/device binding: %#v", registered)
	}
	if registered.UserJWTExpiresAt.After(registered.CertificateNotAfter.Add(-time.Second)) {
		t.Fatal("registered JWT expiry exceeds the NATS timer-adjusted certificate boundary")
	}
	if !claims.Tags.Contains(registered.SessionTag) {
		t.Fatalf("signed user JWT does not carry the registered session tag %q", registered.SessionTag)
	}
}

func TestCertificateSessionRegistrationFailureDeniesBrokerAuthorization(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	wantErr := errors.New("durable registry unavailable")
	calls := 0
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error {
			t.Fatal("device flow must not use bootstrap authentication")
			return nil
		},
		func(context.Context, []*x509.Certificate) (string, error) { return testDeviceID, nil },
		func(context.Context, CertificateSession) error {
			calls++
			return wantErr
		},
	)
	_, err := authorizeTestRequestRaw(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.TLS = testVerifiedChain(t)
	})
	if err == nil || !strings.Contains(err.Error(), wantErr.Error()) {
		t.Fatalf("authorization error = %v, want durable registry failure", err)
	}
	if calls != 1 {
		t.Fatalf("certificate-session registration calls = %d, want 1", calls)
	}
}

func TestBootstrapAuthorizationDoesNotCreateCertificateSession(t *testing.T) {
	issuer, server, user, issuerPublic := testKeys(t)
	calls := 0
	authorizer := testAuthorizer(t, issuer, server,
		func(context.Context, string) error { return nil },
		func(context.Context, []*x509.Certificate) (string, error) {
			t.Fatal("bootstrap flow must not call device authentication")
			return "", nil
		},
		func(context.Context, CertificateSession) error {
			calls++
			return nil
		},
	)
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.ClientInformation.User = BootstrapUsername
		request.ConnectOptions.Username = BootstrapUsername
		request.ConnectOptions.Password = "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
		request.TLS = &jwt.ClientTLS{Version: "TLSv1.3"}
	})
	response, _ := decodeTestResponse(t, responseToken)
	if response.Error != "" {
		t.Fatalf("valid bootstrap request was denied: %s", response.Error)
	}
	if calls != 0 {
		t.Fatalf("bootstrap invoked certificate-session registration %d times", calls)
	}
}
