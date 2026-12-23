package natsauth

import (
	"crypto/x509"
	"testing"
	"time"

	"github.com/nats-io/jwt/v2"
)

func newCertificateSessionFixture(t *testing.T, authenticatedAt time.Time) CertificateSession {
	t.Helper()
	_, server, _, _ := testKeys(t)
	serverID, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	tlsInfo := testVerifiedChain(t)
	chain, err := verifiedCertificateChain(tlsInfo)
	if err != nil {
		t.Fatal(err)
	}
	request := &jwt.AuthorizationRequestClaims{}
	request.Server.ID = serverID
	request.ClientInformation.ID = 12345
	request.ClientInformation.Name = testInboxPrefix
	returnedExpiry := authenticatedAt.Add(10 * time.Minute).Unix()
	session, err := NewCertificateSession(
		request,
		chain,
		CertificateIdentityDevice,
		testDeviceID,
		returnedExpiry,
		authenticatedAt,
	)
	if err != nil {
		t.Fatalf("construct certificate session: %v", err)
	}
	return session
}

func TestCertificateSessionTagIsBoundToAuthenticationInstance(t *testing.T) {
	now := time.Now().UTC()
	first := newCertificateSessionFixture(t, now)
	second := first
	second.AuthenticatedAt = first.AuthenticatedAt.Add(time.Nanosecond)
	second.SessionTag = certificateSessionTag(second)

	if first.SessionTag == second.SessionTag {
		t.Fatal("distinct authenticated connection instances received the same session tag")
	}
	if err := first.Validate(); err != nil {
		t.Fatalf("valid first session rejected: %v", err)
	}
	if err := second.Validate(); err != nil {
		t.Fatalf("valid second session rejected: %v", err)
	}
}

func TestCertificateSessionRejectsConnectionOrCertificateBindingChanges(t *testing.T) {
	session := newCertificateSessionFixture(t, time.Now().UTC())
	if err := session.Validate(); err != nil {
		t.Fatalf("valid session rejected: %v", err)
	}

	mutated := session
	mutated.ConnectionID++
	if err := mutated.Validate(); err == nil {
		t.Fatal("session accepted after broker connection ID changed without a new tag")
	}

	mutated = session
	mutated.CertificateSerialHex = "ff"
	if err := mutated.Validate(); err == nil {
		t.Fatal("session accepted after certificate serial changed")
	}

	mutated = session
	mutated.VerifiedChain = append([]*x509.Certificate(nil), session.VerifiedChain...)
	mutated.VerifiedChain[0] = nil
	mutated.SessionTag = certificateSessionTag(mutated)
	if err := mutated.Validate(); err == nil {
		t.Fatal("session accepted with a nil verified leaf certificate")
	}
}

func TestCertificateSessionRequiresNATSBrokerConnectionIdentity(t *testing.T) {
	_, server, _, _ := testKeys(t)
	serverID, err := server.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	request := &jwt.AuthorizationRequestClaims{}
	request.Server.ID = serverID
	request.ClientInformation.Name = testInboxPrefix
	chain, err := verifiedCertificateChain(testVerifiedChain(t))
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewCertificateSession(
		request,
		chain,
		CertificateIdentityDevice,
		testDeviceID,
		time.Now().Add(5*time.Minute).Unix(),
		time.Now(),
	)
	if err == nil {
		t.Fatal("certificate session was created without broker connection ID")
	}

	request.ClientInformation.ID = 77
	request.Server.ID = "invalid-server-id"
	_, err = NewCertificateSession(
		request,
		chain,
		CertificateIdentityDevice,
		testDeviceID,
		time.Now().Add(5*time.Minute).Unix(),
		time.Now(),
	)
	if err == nil {
		t.Fatal("certificate session was created with invalid broker server identity")
	}
}



func TestCertificateSessionAllowsUnnamedNATSClient(t *testing.T) {
	session := newCertificateSessionFixture(t, time.Now().UTC())
	session.ClientName = ""
	session.SessionTag = certificateSessionTag(session)
	if err := session.Validate(); err != nil {
		t.Fatalf("certificate-authenticated NATS session with no optional client name was rejected: %v", err)
	}
}
