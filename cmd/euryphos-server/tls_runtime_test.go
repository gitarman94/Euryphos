package main

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

func TestBrowserTLSServerRejectsClassicalOnlyClient(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter(),
	)
	serverTLS, err := browserTLSConfigFromMaterial(
		fixture.certPEM, fixture.keyPEM, fixture.rootPEM,
		"console.example.test", fixture.now,
	)
	if err != nil {
		t.Fatalf("construct browser TLS config: %v", err)
	}

	clientRoots := x509.NewCertPool()
	if !clientRoots.AppendCertsFromPEM(fixture.rootPEM) {
		t.Fatal("test root certificate could not be loaded")
	}
	// This client offers only classical X25519. The browser server is
	// restricted to X25519MLKEM768 and must reject the handshake.
	classicalClientTLS := &tls.Config{
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519},
		RootCAs:          clientRoots,
		ServerName:       "console.example.test",
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	accepted := make(chan error, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			accepted <- acceptErr
			return
		}
		defer connection.Close()
		_ = connection.SetDeadline(time.Now().Add(3 * time.Second))
		accepted <- tls.Server(connection, serverTLS).Handshake()
	}()

	raw, err := net.DialTimeout("tcp", listener.Addr().String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.SetDeadline(time.Now().Add(3 * time.Second))
	client := tls.Client(raw, classicalClientTLS)
	clientErr := client.Handshake()
	_ = client.Close()
	if clientErr == nil {
		t.Fatal("browser HTTPS server accepted a classical-only client; PQC-required TLS must fail closed")
	}
	if serverErr := <-accepted; serverErr == nil {
		t.Fatal("classical-only client unexpectedly completed a TLS handshake")
	}
}

func TestParseOptionalBoolean(t *testing.T) {
	tests := []struct { raw string; want bool; wantErr bool }{
		{raw:"",want:false},{raw:"false",want:false},{raw:"true",want:true},
		{raw:" TRUE ",want:true},{raw:"enabled",wantErr:true},
	}
	for _, tt := range tests {
		got, err := parseOptionalBoolean(tt.raw)
		if (err != nil) != tt.wantErr { t.Fatalf("parseOptionalBoolean(%q) err=%v wantErr=%v",tt.raw,err,tt.wantErr) }
		if err == nil && got != tt.want { t.Fatalf("parseOptionalBoolean(%q)=%v want %v",tt.raw,got,tt.want) }
	}
}

func TestSelfSignedBrowserTLSConfigAcceptsProvisionedLeafAndPinsName(t *testing.T) {
	now := time.Now().UTC()
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS,Service:"master",DNSNames:[]string{"console.example.test"}}
	material, err := pki.GenerateSelfSignedBrowserCertificate(identity,now)
	if err != nil { t.Fatal(err) }
	config, err := selfSignedBrowserTLSConfigFromMaterial(material.CertificatePEM,material.PrivateKeyPEM,"console.example.test",now)
	if err != nil { t.Fatalf("valid self-signed HTTPS leaf rejected: %v",err) }
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 { t.Fatalf("TLS version range=%d-%d, want TLS 1.3 only",config.MinVersion,config.MaxVersion) }
	if len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 { t.Fatalf("TLS key exchanges=%v, want only X25519MLKEM768",config.CurvePreferences) }
	if config.Certificates[0].Leaf == nil { t.Fatal("self-signed leaf was not parsed into TLS configuration") }
	if err := config.Certificates[0].Leaf.VerifyHostname("wrong.example.test"); err == nil {
		t.Fatal("self-signed server certificate unexpectedly verified for another hostname")
	}
	if _, err := selfSignedBrowserTLSConfigFromMaterial(material.CertificatePEM,material.PrivateKeyPEM,"wrong.example.test",now); err == nil {
		t.Fatal("wrong hostname was accepted for the server certificate")
	}
}

func TestSelfSignedBrowserTLSConfigRejectsExpiredOrCAIdentity(t *testing.T) {
	now := time.Now().UTC()
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS,Service:"master",DNSNames:[]string{"console.example.test"}}
	material, err := pki.GenerateSelfSignedBrowserCertificate(identity,now.Add(-400*24*time.Hour))
	if err != nil { t.Fatal(err) }
	if _, err := selfSignedBrowserTLSConfigFromMaterial(material.CertificatePEM,material.PrivateKeyPEM,"console.example.test",now); err == nil {
		t.Fatal("expired self-signed HTTPS certificate was accepted")
	}
	fixture := newCertificateFixture(t,[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},[]string{"console.example.test"},nil,fixtureDefaultNotBefore(),fixtureDefaultNotAfter())
	if _, err := selfSignedBrowserTLSConfigFromMaterial(fixture.certPEM,fixture.keyPEM,"console.example.test",fixture.now); err == nil {
		t.Fatal("CA-signed leaf was accepted as a self-signed server trust anchor")
	}
}


func TestBrowserTLSConfigFromMaterial(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())

	config, err := browserTLSConfigFromMaterial(
		fixture.certPEM, fixture.keyPEM, fixture.rootPEM,
		"console.example.test", fixture.now,
	)
	if err != nil {
		t.Fatalf("browserTLSConfigFromMaterial() error = %v", err)
	}
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 {
		t.Fatalf("TLS version range = %d-%d, want TLS 1.3 only", config.MinVersion, config.MaxVersion)
	}
	if len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("TLS key exchanges = %v, want only X25519MLKEM768", config.CurvePreferences)
	}
	if len(config.Certificates) != 1 || config.Certificates[0].Leaf == nil {
		t.Fatal("validated browser certificate was not installed in TLS config")
	}
	if err := config.Certificates[0].Leaf.VerifyHostname("console.example.test"); err != nil {
		t.Fatalf("configured certificate does not verify for expected hostname: %v", err)
	}
	if len(config.NextProtos) != 1 || config.NextProtos[0] != "http/1.1" {
		t.Fatalf("unexpected ALPN configuration: %#v", config.NextProtos)
	}
}

func TestBrowserTLSConfigRejectsInvalidIdentityAndTrust(t *testing.T) {
	fixture := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	other := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"other.example.test"}, nil,
		fixtureDefaultNotBefore(), fixtureDefaultNotAfter())
	expired := newCertificateFixture(t,
		[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		[]string{"console.example.test"}, nil,
		fixture.now.Add(-48*time.Hour), fixture.now.Add(-time.Hour))

	tests := []struct {
		name string
		cert []byte
		key []byte
		roots []byte
		serverName string
		now time.Time
	}{
		{name: "wrong SAN", cert: fixture.certPEM, key: fixture.keyPEM, roots: fixture.rootPEM, serverName: "wrong.example.test", now: fixture.now},
		{name: "untrusted root", cert: fixture.certPEM, key: fixture.keyPEM, roots: other.rootPEM, serverName: "console.example.test", now: fixture.now},
		{name: "expired certificate", cert: expired.certPEM, key: expired.keyPEM, roots: expired.rootPEM, serverName: "console.example.test", now: expired.now},
		{name: "empty server name", cert: fixture.certPEM, key: fixture.keyPEM, roots: fixture.rootPEM, serverName: " ", now: fixture.now},
		{name: "missing trust bundle", cert: fixture.certPEM, key: fixture.keyPEM, serverName: "console.example.test", now: fixture.now},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := browserTLSConfigFromMaterial(test.cert, test.key, test.roots, test.serverName, test.now); err == nil {
				t.Fatal("invalid browser TLS material was accepted")
			}
		})
	}
}

func TestBrowserHTTPSRoutesServeUIAndSameOriginAPI(t *testing.T) {
	server := &Server{uiPort: "8443"}
	handler := browserHTTPSRoutes(server)

	uiRequest := httptest.NewRequest(http.MethodGet, "https://console.example.test:8443/assets/login.js", nil)
	uiRequest.TLS = &tls.ConnectionState{}
	uiResponse := httptest.NewRecorder()
	handler.ServeHTTP(uiResponse, uiRequest)
	if uiResponse.Code != http.StatusOK {
		t.Fatalf("HTTPS login route status = %d, want %d", uiResponse.Code, http.StatusOK)
	}
	if uiResponse.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("browser HTTPS UI response is missing security headers")
	}
	if uiResponse.Header().Get("Strict-Transport-Security") != "max-age=31536000" {
		t.Fatal("browser HTTPS UI response is missing the HSTS policy")
	}

	apiRequest := httptest.NewRequest(http.MethodOptions, "https://console.example.test:8443/api/v1/auth/session", nil)
	apiRequest.TLS = &tls.ConnectionState{}
	apiRequest.Host = "console.example.test:8443"
	apiRequest.Header.Set("Origin", "https://console.example.test:8443")
	apiRequest.Header.Set("Access-Control-Request-Method", "POST")
	apiResponse := httptest.NewRecorder()
	handler.ServeHTTP(apiResponse, apiRequest)
	if apiResponse.Code != http.StatusNoContent {
		t.Fatalf("same-origin HTTPS API preflight status = %d, want %d", apiResponse.Code, http.StatusNoContent)
	}
	if got := apiResponse.Header().Get("Access-Control-Allow-Origin"); got != "https://console.example.test:8443" {
		t.Fatalf("allowed browser origin = %q, want exact HTTPS origin", got)
	}

	clearRequest := httptest.NewRequest(http.MethodOptions, "http://console.example.test:8443/api/v1/auth/session", nil)
	clearRequest.Host = "console.example.test:8443"
	clearRequest.Header.Set("Origin", "https://console.example.test:8443")
	clearRequest.Header.Set("Access-Control-Request-Method", "POST")
	clearResponse := httptest.NewRecorder()
	handler.ServeHTTP(clearResponse, clearRequest)
	if clearResponse.Code != http.StatusForbidden {
		t.Fatalf("cleartext request with HTTPS origin status = %d, want %d", clearResponse.Code, http.StatusForbidden)
	}
}

func TestBrowserScriptsPreserveCustomHTTPSOrigin(t *testing.T) {
	forbidden := `apiURL.port="80"`
	for name, script := range map[string]string{"login": loginJS, "console": consoleJS} {
		if strings.Contains(script, forbidden) {
			t.Errorf("%s script still rewrites API traffic to plaintext TCP port 80", name)
		}
	}
}

func TestValidateNoPort80Listener(t *testing.T) {
	for _, address := range []string{":80","127.0.0.1:80","0.0.0.0:80"} {
		if err:=validateNoPort80Listener(address,"443");err==nil { t.Errorf("port 80 listener %q was accepted",address) }
	}
	for _, test := range []struct{address,fallback string}{{":443","443"},{"127.0.0.1:8443","443"},{"","443"}} {
		if err:=validateNoPort80Listener(test.address,test.fallback);err!=nil { t.Errorf("non-80 listener %q rejected: %v",test.address,err) }
	}
}

