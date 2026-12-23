package natsauth

import (
	"context"
	"crypto/x509"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"
)

func newCertificateExpiryTestAuthorizer(t *testing.T, now time.Time, issuer, server nkeys.KeyPair) *Authorizer {
	t.Helper()
	serverPublic, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := New(Config{
		Issuer: issuer,
		ExpectedServerID: serverPublic,
		BootstrapAuthenticator: func(context.Context, string) error {
			return nil
		},
		DeviceAuthenticator: func(context.Context, []*x509.Certificate) (string, error) {
			return testDeviceID, nil
		},
		MasterAuthenticator: func(context.Context, []*x509.Certificate) error {
			return nil
		},
		JWTLifetime: time.Hour,
		Now: func() time.Time {
			return now
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return authorizer
}

func TestCertificateBackedUserJWTExpiresNoLaterThanVerifiedChain(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	for _, tc := range []struct {
		name string
		tls  func(*testing.T) *jwt.ClientTLS
		master bool
	}{
		{name: "device", tls: testVerifiedChain},
		{name: "Master", tls: testVerifiedMasterChain, master: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issuer, server, user, issuerPublic := testKeys(t)
			authorizer := newCertificateExpiryTestAuthorizer(t, now, issuer, server)
			tlsInfo := tc.tls(t)
			verifiedChain, err := verifiedCertificateChain(tlsInfo)
			if err != nil {
				t.Fatal(err)
			}
			wantExpiry := now.Add(time.Hour).Unix()
			for _, certificate := range verifiedChain {
				if expiry := certificate.NotAfter.UTC().Add(-time.Second).Unix(); expiry < wantExpiry {
					wantExpiry = expiry
				}
			}

			responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
				request.TLS = tlsInfo
				if tc.master {
					request.ClientInformation.Name = "Euryphos Master"
					request.ConnectOptions.Name = "Euryphos Master"
				}
			})
			response, claims := decodeTestResponse(t, responseToken)
			if response.Error != "" || claims == nil {
				t.Fatalf("certificate-backed authorization failed: %q", response.Error)
			}
			if claims.Expires != wantExpiry {
				t.Fatalf("user JWT expires at %d, want earliest verified-chain expiry %d", claims.Expires, wantExpiry)
			}
			if claims.Expires > now.Add(time.Hour).Unix() {
				t.Fatalf("user JWT expiry %d exceeds configured maximum lifetime", claims.Expires)
			}
		})
	}
}

func TestCertificateBackedAuthorizationDeniesInsideBrokerExpiryResolutionWindow(t *testing.T) {
	// NATS Server v2.15.3 may run the JWT-expiry timer almost one second
	// after the integer exp timestamp. A certificate expiring at the next
	// Unix-second boundary must therefore be denied rather than creating a
	// session whose broker timer can outlive the certificate.
	now := time.Now().UTC()
	leafNotAfter := time.Unix(now.Unix()+1, 0)
	tlsInfo := testVerifiedChainWithLeafExpiry(t, leafNotAfter)

	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := newCertificateExpiryTestAuthorizer(t, now, issuer, server)
	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.TLS = tlsInfo
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error == "" || claims != nil {
		t.Fatal("authorization was accepted inside the broker JWT-expiry resolution window")
	}
}

func TestBootstrapUserJWTDoesNotRequireClientCertificateExpiry(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	issuer, server, user, issuerPublic := testKeys(t)
	authorizer := newCertificateExpiryTestAuthorizer(t, now, issuer, server)

	responseToken := authorizeTestRequest(t, authorizer, server, user, issuerPublic, func(request *jwt.AuthorizationRequestClaims) {
		request.ClientInformation.Name = testInboxPrefix
		request.ConnectOptions.Name = testInboxPrefix
		request.ClientInformation.User = BootstrapUsername
		request.ConnectOptions.Username = BootstrapUsername
		request.ConnectOptions.Password = "Bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb1"
		request.TLS = &jwt.ClientTLS{Version: "TLSv1.3"}
	})
	response, claims := decodeTestResponse(t, responseToken)
	if response.Error != "" || claims == nil {
		t.Fatalf("bootstrap authorization failed: %q", response.Error)
	}
	wantExpiry := now.Add(time.Hour).Unix()
	if claims.Expires != wantExpiry {
		t.Fatalf("bootstrap user JWT expires at %d, want configured maximum %d", claims.Expires, wantExpiry)
	}
}
