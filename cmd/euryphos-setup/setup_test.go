package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNormalizeManagementHTTPSListenAddress(t *testing.T) {
	tests := []struct {
		name string
		address string
		want string
		wantPort int
		wantErr bool
	}{
		{name: "private IPv4", address: "192.168.10.20:443", want: "192.168.10.20:443", wantPort: 443},
		{name: "loopback IPv4", address: "127.0.0.1:18443", want: "127.0.0.1:18443", wantPort: 18443},
		{name: "IPv6 rejected for TCP4", address: "[2001:db8::20]:443", wantErr: true},
		{name: "hostname rejected", address: "master.example.test:443", wantErr: true},
		{name: "wildcard rejected", address: "0.0.0.0:443", wantErr: true},
		{name: "multicast rejected", address: "224.0.0.1:443", wantErr: true},
		{name: "broadcast rejected", address: "255.255.255.255:443", wantErr: true},
		{name: "port 80 rejected", address: "192.168.10.20:80", wantErr: true},
		{name: "port out of range", address: "192.168.10.20:65536", wantErr: true},
		{name: "missing port", address: "192.168.10.20", wantErr: true},
		{name: "surrounding whitespace", address: " 192.168.10.20:443", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, port, err := normalizeManagementHTTPSListenAddress(tc.address)
			if tc.wantErr {
				if err == nil { t.Fatalf("invalid bind %q was accepted", tc.address) }
				return
			}
			if err != nil { t.Fatalf("valid bind rejected: %v", err) }
			if got != tc.want || port != tc.wantPort {
				t.Fatalf("normalized bind = %q port=%d, want %q port=%d", got, port, tc.want, tc.wantPort)
			}
		})
	}
}

func TestRemoteMasterHTTPSCommandUsesExplicitBindAddress(t *testing.T) {
	command := remoteMasterHTTPSCommand("printf probe")
	if !strings.Contains(command, `bind_host="${listen_addr%:*}"`) ||
		!strings.Contains(command, `connect_to="$url_host:$https_port:$bind_host:$https_port"`) {
		t.Fatalf("health command does not target the configured management bind: %s", command)
	}
	if strings.Contains(command, `listen_addr="${listen_addr:-0.0.0.0:443}"`) ||
		strings.Contains(command, "127.0.0.1:$https_port") {
		t.Fatalf("health command retains wildcard/loopback bind assumptions: %s", command)
	}
}

func TestSetupPlanDigestIncludesManagementHTTPSBind(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	plan := &setupPlan{ID: strings.Repeat("a", 32), CreatedAt: now, ExpiresAt: now.Add(15*time.Minute), Profile: "basic", SourceCommit: strings.Repeat("b", 40), InstallerSHA256: strings.Repeat("c", 64), ManagementHTTPSListen: "192.0.2.10:443"}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	plan.ManagementHTTPSListen = "192.0.2.11:443"
	second, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if first == second { t.Fatal("changing the management HTTPS bind must change the approved plan digest") }
}

func TestChooseSetupIPv4InterfaceDefaultsWhenOnlyOneCandidateExists(t *testing.T) {
	candidates := []setupIPv4Interface{{Name: "ens18", Address: "192.168.10.20"}}
	var output bytes.Buffer
	got, err := chooseSetupIPv4Interface(candidates, strings.NewReader(""), &output)
	if err != nil {
		t.Fatal(err)
	}
	if got != "192.168.10.20" {
		t.Fatalf("selected address = %q, want %q", got, "192.168.10.20")
	}
	if !strings.Contains(output.String(), "ens18") || strings.Contains(output.String(), "Select the interface") {
		t.Fatalf("single-interface selection should announce the default without prompting: %q", output.String())
	}
}

func TestChooseSetupIPv4InterfacePromptsAndUsesNumberedSelection(t *testing.T) {
	candidates := []setupIPv4Interface{
		{Name: "enp1s0", Address: "172.16.0.5"},
		{Name: "ens18", Address: "192.168.10.20"},
		{Name: "ens19", Address: "10.20.30.40"},
	}
	var output bytes.Buffer
	got, err := chooseSetupIPv4Interface(candidates, strings.NewReader("bad\n4\n3\n"), &output)
	if err != nil {
		t.Fatal(err)
	}
	if got != "10.20.30.40" {
		t.Fatalf("selected address = %q, want %q", got, "10.20.30.40")
	}
	text := output.String()
	for _, required := range []string{"1) enp1s0 — 172.16.0.5", "2) ens18 — 192.168.10.20", "3) ens19 — 10.20.30.40", "Enter a number from 1 to 3.", "Selected ens19 (10.20.30.40)"} {
		if !strings.Contains(text, required) {
			t.Fatalf("interface selection output is missing %q: %s", required, text)
		}
	}
	if strings.Count(text, "Select the interface") != 3 {
		t.Fatalf("invalid selections should reprompt before startup: %s", text)
	}
}

func TestChooseSetupIPv4InterfaceFailsClosedOnEOF(t *testing.T) {
	candidates := []setupIPv4Interface{
		{Name: "ens18", Address: "192.168.10.20"},
		{Name: "ens19", Address: "10.20.30.40"},
	}
	var output bytes.Buffer
	if _, err := chooseSetupIPv4Interface(candidates, strings.NewReader(""), &output); err == nil {
		t.Fatal("missing interface selection must prevent Setup startup")
	}
}

func TestResolveSetupListenAddressWithExplicitIPv4(t *testing.T) {
	interfaces, err := listSetupIPv4Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(interfaces) == 0 {
		t.Skip("no active non-loopback IPv4 interface is available")
	}
	address := interfaces[0].Address
	got, remote, err := resolveSetupListenAddress("127.0.0.1:0", address, false, strings.NewReader(""), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if !remote || got != net.JoinHostPort(address, "0") {
		t.Fatalf("resolved listener = %q remote=%v, want %s remote=true", got, remote, net.JoinHostPort(address, "0"))
	}
}

func TestResolveSetupListenAddressRejectsInvalidIPv4AndConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, listen, ipv4 string
	}{
		{name: "hostname", listen: "127.0.0.1:0", ipv4: "vm.example.test"},
		{name: "IPv6", listen: "127.0.0.1:0", ipv4: "2001:db8::10"},
		{name: "wildcard", listen: "127.0.0.1:0", ipv4: "0.0.0.0"},
		{name: "listen conflict", listen: "192.168.10.20:37205", ipv4: "192.168.10.20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := resolveSetupListenAddress(tc.listen, tc.ipv4, false, strings.NewReader(""), &bytes.Buffer{}); err == nil {
				t.Fatal("invalid or conflicting address selection was accepted")
			}
		})
	}
}

func TestSetupListenAddressRequiresExplicitRemoteMode(t *testing.T) {
	for _, address := range []string{"127.0.0.1:80","0.0.0.0:443","192.0.2.1:443","localhost:443","[::1]:8443"} {
		if err := validateSetupListenAddress(address, false); err == nil {
			t.Errorf("unsafe local Setup listen address %q was accepted", address)
		}
	}
	for _, address := range []string{"127.0.0.1:0","127.0.0.2:8443"} {
		if err := validateSetupListenAddress(address, false); err != nil {
			t.Errorf("valid loopback HTTPS address %q was rejected: %v", address, err)
		}
	}
}

func TestResolveSetupListenAddressRejectsIPv4NotAssignedToAnActiveInterface(t *testing.T) {
	if _, _, err := resolveSetupListenAddress("127.0.0.1:0", "192.0.2.254", false, strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("remote Setup accepted an IPv4 address not assigned to an active interface")
	}
}

func TestSetupRemoteListenAddressRequiresSpecificIPv4(t *testing.T) {
	for _, address := range []string{"0.0.0.0:37205","127.0.0.1:37205","224.0.0.1:37205","169.254.1.2:37205","192.0.2.1:80","server.example:37205","[2001:db8::1]:37205","[::ffff:192.0.2.1]:37205"} {
		if err := validateSetupListenAddress(address, true); err == nil {
			t.Errorf("unsafe remote Setup listen address %q was accepted", address)
		}
	}
	for _, address := range []string{"192.168.10.20:0","10.2.3.4:37205"} {
		if err := validateSetupListenAddress(address, true); err != nil {
			t.Errorf("valid remote IPv4 Setup listen address %q was rejected: %v", address, err)
		}
	}
}

func TestSetupLocalUIRequiresHTTPS(t *testing.T) {
	handler:=requireHTTPS(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){ w.WriteHeader(http.StatusNoContent) }))
	clear:=httptest.NewRequest(http.MethodGet,"http://127.0.0.1/",nil)
	clearRecorder:=httptest.NewRecorder()
	handler.ServeHTTP(clearRecorder,clear)
	if clearRecorder.Code!=http.StatusUpgradeRequired { t.Fatalf("cleartext Setup request status=%d want=%d",clearRecorder.Code,http.StatusUpgradeRequired) }
	secure:=httptest.NewRequest(http.MethodGet,"https://127.0.0.1/",nil)
	if secure.TLS==nil { secure.TLS=&tls.ConnectionState{} }
	secureRecorder:=httptest.NewRecorder()
	handler.ServeHTTP(secureRecorder,secure)
	if secureRecorder.Code!=http.StatusNoContent { t.Fatalf("HTTPS Setup request status=%d want=%d",secureRecorder.Code,http.StatusNoContent) }
}

func TestGenerateSetupHTTPSIdentityIsLoopbackBoundAndMLDSA44SignedEphemeralCA(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	config, rootCertificatePEM, fingerprint, err := generateSetupHTTPSIdentity("127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 ||
		len(config.CurvePreferences) != 1 || config.CurvePreferences[0] != tls.X25519MLKEM768 ||
		len(config.Certificates) != 1 || config.Certificates[0].Leaf == nil {
		t.Fatalf("unexpected local Setup TLS configuration: %+v", config)
	}
	pair := config.Certificates[0]
	if len(pair.Certificate) != 2 {
		t.Fatalf("Setup TLS chain contains %d certificates, want leaf plus temporary root", len(pair.Certificate))
	}
	rootDER := pair.Certificate[1]
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatalf("parse temporary Setup root CA: %v", err)
	}
	leaf := pair.Leaf

	if !root.IsCA || !root.BasicConstraintsValid || !root.MaxPathLenZero || root.MaxPathLen != 0 ||
		root.KeyUsage&x509.KeyUsageCertSign == 0 || root.KeyUsage&x509.KeyUsageCRLSign == 0 {
		t.Fatalf("temporary Setup root has invalid CA constraints or key usage: %+v", root)
	}
	if root.PublicKeyAlgorithm != x509.MLDSA || root.SignatureAlgorithm != x509.MLDSA44 {
		t.Fatalf("temporary Setup root must use ML-DSA-44 key and signature; got public-key=%s signature=%s", root.PublicKeyAlgorithm, root.SignatureAlgorithm)
	}
	rootPublicKey, ok := root.PublicKey.(*mldsa.PublicKey)
	if !ok || rootPublicKey.Parameters() != mldsa.MLDSA44() {
		t.Fatalf("temporary Setup root has unexpected ML-DSA public key: %T", root.PublicKey)
	}
	if err := root.CheckSignature(root.SignatureAlgorithm, root.RawTBSCertificate, root.Signature); err != nil {
		t.Fatalf("temporary Setup root is not self-signed: %v", err)
	}

	if leaf.IsCA || !leaf.BasicConstraintsValid || len(leaf.ExtKeyUsage) != 1 ||
		leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		t.Fatalf("local Setup server leaf has invalid constraints or EKU: %+v", leaf)
	}
	if leaf.PublicKeyAlgorithm != x509.MLDSA || leaf.SignatureAlgorithm != x509.MLDSA44 {
		t.Fatalf("local Setup leaf must use ML-DSA-44 key and signature; got public-key=%s signature=%s", leaf.PublicKeyAlgorithm, leaf.SignatureAlgorithm)
	}
	leafPublicKey, ok := leaf.PublicKey.(*mldsa.PublicKey)
	if !ok || leafPublicKey.Parameters() != mldsa.MLDSA44() {
		t.Fatalf("local Setup leaf has unexpected ML-DSA public key: %T", leaf.PublicKey)
	}
	if _, ok := pair.PrivateKey.(*mldsa.PrivateKey); !ok {
		t.Fatalf("local Setup TLS identity must retain an ML-DSA private key, got %T", pair.PrivateKey)
	}
	if err := leaf.CheckSignatureFrom(root); err != nil {
		t.Fatalf("temporary Setup leaf is not signed by the ML-DSA root: %v", err)
	}
	if err := leaf.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatalf("certificate does not cover IPv4 loopback: %v", err)
	}
	if err := leaf.VerifyHostname("localhost"); err != nil {
		t.Fatalf("certificate does not cover localhost: %v", err)
	}

	roots := x509.NewCertPool()
	roots.AddCert(root)
	verifiedChains, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, DNSName: "localhost", CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		t.Fatalf("local Setup ML-DSA leaf did not verify under its temporary root: %v", err)
	}
	if len(verifiedChains) != 1 || len(verifiedChains[0]) != 2 {
		t.Fatalf("Setup certificate verification returned unexpected chain: %+v", verifiedChains)
	}

	block, rest := pem.Decode(rootCertificatePEM)
	if block == nil || block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
		t.Fatal("temporary Setup trust file must contain exactly one PEM root certificate")
	}
	if !bytes.Equal(block.Bytes, rootDER) {
		t.Fatal("temporary Setup trust file does not contain the active TLS root certificate")
	}
	rootFingerprint := sha256.Sum256(rootDER)
	if fingerprint != hex.EncodeToString(rootFingerprint[:]) {
		t.Fatalf("Setup fingerprint=%s does not match temporary root CA SHA-256", fingerprint)
	}
	if net.ParseIP("::1") == nil {
		t.Fatal("IPv6 loopback parser unavailable")
	}

	// Exercise the actual TLS 1.3 server-certificate proof and hybrid key
	// exchange using only the temporary root as a trust anchor.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for Setup TLS handshake: %v", err)
	}
	defer listener.Close()
	serverListener := tls.NewListener(listener, config.Clone())
	serverResult := make(chan error, 1)
	go func() {
		conn, acceptErr := serverListener.Accept()
		if acceptErr != nil {
			serverResult <- acceptErr
			return
		}
		defer conn.Close()
		tlsConn, ok := conn.(*tls.Conn)
		if !ok {
			serverResult <- errors.New("accepted connection is not *tls.Conn")
			return
		}
		serverResult <- tlsConn.Handshake()
	}()
	clientConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		RootCAs: roots,
		ServerName: "localhost",
		Time: func() time.Time { return now },
	}
	clientConn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", listener.Addr().String(), clientConfig)
	if err != nil {
		t.Fatalf("ML-DSA-44 TLS 1.3 handshake with hybrid key exchange failed: %v", err)
	}
	state := clientConn.ConnectionState()
	if state.Version != tls.VersionTLS13 || state.CurveID != tls.X25519MLKEM768 {
		_ = clientConn.Close()
		t.Fatalf("Setup TLS negotiated version=%x group=%s, want TLS 1.3 and X25519MLKEM768", state.Version, state.CurveID)
	}
	if len(state.PeerCertificates) != 2 ||
		state.PeerCertificates[0].SignatureAlgorithm != x509.MLDSA44 ||
		state.PeerCertificates[1].SignatureAlgorithm != x509.MLDSA44 {
		_ = clientConn.Close()
		t.Fatalf("TLS peer did not present the ML-DSA-44 leaf/root chain: %+v", state.PeerCertificates)
	}
	if len(state.VerifiedChains) != 1 || len(state.VerifiedChains[0]) != 2 {
		_ = clientConn.Close()
		t.Fatalf("TLS peer did not validate through the temporary root CA: %+v", state.VerifiedChains)
	}
	_ = clientConn.Close()
	if err := <-serverResult; err != nil {
		t.Fatalf("Setup TLS server handshake failed: %v", err)
	}
}

func TestGenerateSetupHTTPSIdentityCoversOnlyTheSelectedRemoteIPv4(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	config, _, _, err := generateSetupHTTPSIdentity("192.168.44.17", now)
	if err != nil {
		t.Fatal(err)
	}
	leaf := config.Certificates[0].Leaf
	if err := leaf.VerifyHostname("192.168.44.17"); err != nil {
		t.Fatalf("remote Setup certificate does not cover the bound IPv4 address: %v", err)
	}
	if err := leaf.VerifyHostname("192.168.44.18"); err == nil {
		t.Fatal("remote Setup certificate unexpectedly covers a different IPv4 address")
	}
	if len(leaf.DNSNames) != 0 || len(leaf.IPAddresses) != 1 || !leaf.IPAddresses[0].Equal(net.ParseIP("192.168.44.17")) {
		t.Fatalf("remote Setup certificate SANs are not restricted to the selected IPv4 address: DNS=%v IP=%v", leaf.DNSNames, leaf.IPAddresses)
	}
}

func TestSetupSSHIdentityEndpointReturnsEphemeralPublicKeyOnly(t *testing.T) {
	app := newSetupApp("controller-token")
	defer app.close()
	mux := newSetupMux(app)

	request := httptest.NewRequest(http.MethodGet, "/api/ssh-identity", nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated SSH identity status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/ssh-identity", nil)
	request.Header.Set("X-Euryphos-Setup-Token", "controller-token")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized SSH identity status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"algorithm":"ssh-mldsa44-ed25519"`) ||
		!strings.Contains(body, `"public_key":"ssh-mldsa44-ed25519 `) ||
		!strings.Contains(body, `"fingerprint":"SHA256:`) {
		t.Fatalf("SSH identity response lacks algorithm, public key or fingerprint: %s", body)
	}
	if strings.Contains(body, "BEGIN OPENSSH PRIVATE KEY") {
		t.Fatal("SSH identity endpoint exposed private key material")
	}
}

func TestLocalSetupTokenRequired(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.requireLocalToken(app.status)
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("authorized status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestLocalOnlyRejectsNonLoopbackPeer(t *testing.T) {
	app := newSetupApp("local-token")
	handler := app.localOnly(app.requireLocalToken(app.status))
	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	request.RemoteAddr = "192.0.2.10:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("non-loopback status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestRemoteSetupAccessChecksListenerHostAndOrigin(t *testing.T) {
	app := newSetupApp("local-token")
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := app.accessControl("192.168.10.20:37205", true, next)

	request := httptest.NewRequest(http.MethodPost, "https://192.168.10.20:37205/api/connect", strings.NewReader("{}"))
	request.RemoteAddr = "192.168.10.50:50000"
	request.Header.Set("Origin", "https://192.168.10.20:37205")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("valid remote same-origin request status=%d, want %d", recorder.Code, http.StatusNoContent)
	}

	request = httptest.NewRequest(http.MethodGet, "https://192.168.10.20:37205/", nil)
	request.RemoteAddr = "192.168.10.50:50000"
	request.Host = "attacker.example"
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("unexpected Host header status=%d, want %d", recorder.Code, http.StatusForbidden)
	}

	request = httptest.NewRequest(http.MethodPost, "https://192.168.10.20:37205/api/connect", strings.NewReader("{}"))
	request.RemoteAddr = "192.168.10.50:50000"
	request.Header.Set("Origin", "https://attacker.example")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("cross-origin request status=%d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestSetupPageDoesNotEmbedSessionAccessToken(t *testing.T) {
	app := newSetupApp(strings.Repeat("a", 64))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "https://127.0.0.1:37205/", nil)
	app.page(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("Setup page status=%d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()
	if strings.Contains(body, app.token) || strings.Contains(body, "__EURYPHOS_SETUP_TOKEN__") {
		t.Fatal("Setup page exposes a server-side access token")
	}
	if !strings.Contains(body, "location.hash") || !strings.Contains(body, "sessionStorage") {
		t.Fatal("Setup page does not bootstrap the session token from the URL fragment")
	}
}

func TestTargetInputValidation(t *testing.T) {
	tests := []struct {
		name  string
		host  string
		port  int
		user  string
		valid bool
	}{
		{name: "hostname", host: "debian01.example.test", port: 22, user: "root", valid: true},
		{name: "IPv4", host: "192.0.2.10", port: 22, user: "root", valid: true},
		{name: "AD UPN", host: "server.example", port: 22, user: "admin@example.test", valid: true},
		{name: "AD down-level username", host: "server.example", port: 22, user: "EXAMPLE\\admin", valid: true},
		{name: "invalid host", host: "bad host", port: 22, user: "root"},
		{name: "invalid port", host: "server.example", port: 70000, user: "root"},
		{name: "invalid user", host: "server.example", port: 22, user: "bad user"},
	}
	for _, test := range tests {
		valid := hostPattern.MatchString(test.host) && test.port >= 1 && test.port <= 65535 && validSSHUsername(test.user)
		if valid != test.valid {
			t.Errorf("%s validation = %v, want %v", test.name, valid, test.valid)
		}
	}
}

func TestParseTargetPreflight(t *testing.T) {
	output := "__EURYPHOS_CPU_COUNT__=4\n" +
		"__EURYPHOS_MEMORY_BYTES__=4294967296\n" +
		"__EURYPHOS_MEMORY_SOURCE__=cgroup memory limit\n" +
		"__EURYPHOS_DISK_TOTAL_BYTES__=21474836480\n" +
		"__EURYPHOS_DISK_FREE_BYTES__=10737418240\n" +
		"__EURYPHOS_HTTPS_PORT__=443\n" +
		"__EURYPHOS_HTTPS_PORT_STATE__=free\n" +
		"__EURYPHOS_GITHUB_ACCESS__=https_verified\n" +
		"__EURYPHOS_PACKAGE_MANAGER__=apt\n" +
		"__EURYPHOS_PACKAGE_MIRRORS__=verified\n" +
		"__EURYPHOS_PACKAGE_DETAIL__=Configured APT indexes refreshed in isolated state/cache directories\n"
	state := targetState{PackageManager: "apt"}
	if err := parseTargetPreflight(output, &state); err != nil {
		t.Fatalf("parseTargetPreflight returned error: %v", err)
	}
	if state.CPUCount != 4 || state.MemoryBytes != 4294967296 || state.DiskTotalBytes != 21474836480 || state.DiskFreeBytes != 10737418240 {
		t.Fatalf("resource values were not parsed correctly: %+v", state)
	}
	if state.HTTPSPort != 443 || !state.HTTPSPortAvailable || state.GitHubAccess != "https_verified" || state.PackageMirrors != "verified" {
		t.Fatalf("connectivity values were not parsed correctly: %+v", state)
	}
}

func TestParseTargetPreflightRejectsMissingOrInvalidValues(t *testing.T) {
	var state targetState
	if err := parseTargetPreflight("__EURYPHOS_CPU_COUNT__=0\n", &state); err == nil {
		t.Fatal("expected invalid/incomplete preflight output to be rejected")
	}
}

func TestValidateBasicInstallTarget(t *testing.T) {
	base := targetState{HTTPSPort:443, HTTPSPortAvailable:true, GitHubAccess:"https_verified", PackageMirrors:"verified"}
	if err := validateBasicInstallTarget(base); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
	tests := []struct{name string; state targetState}{
		{name:"HTTPS port conflict", state:targetState{HTTPSPort:443,HTTPSPortAvailable:false,GitHubAccess:"https_verified",PackageMirrors:"verified"}},
		{name:"GitHub unreachable", state:targetState{HTTPSPort:443,HTTPSPortAvailable:true,GitHubAccess:"unreachable",PackageMirrors:"verified"}},
		{name:"APT mirrors failed", state:targetState{HTTPSPort:443,HTTPSPortAvailable:true,GitHubAccess:"https_verified",PackageMirrors:"failed",PackageMirrorDetail:"APT signature check failed"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateBasicInstallTarget(tc.state); err == nil { t.Fatal("expected target to be rejected") }
		})
	}
}

func TestSetupPlanDigestBindsReviewedPlan(t *testing.T) {
	plan := &setupPlan{
		ID: "0123456789abcdef0123456789abcdef",
		CreatedAt: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2026, 11, 29, 12, 15, 0, 0, time.UTC),
		Profile: "basic",
		SourceCommit: "0123456789abcdef0123456789abcdef01234567",
		InstallerSHA256: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Target: targetState{Host:"debian01.example.test",Port:22,Username:"root",PackageMirrors:"verified"},
		Actions: []string{"install Master", "verify health"},
	}
	first, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	second, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatal("the same plan must have a stable digest") }
	plan.Actions[0] = "install a different component"
	changed, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if changed == first { t.Fatal("changing an approved action must change the plan digest") }
	plan.Actions[0] = "install Master"
	plan.Target.Host = "other.example.test"
	changedTarget, err := calculateSetupPlanDigest(plan)
	if err != nil { t.Fatal(err) }
	if changedTarget == first { t.Fatal("changing the target must change the plan digest") }
}

func TestInstallRequiresReviewedPlan(t *testing.T) {
	app := newSetupApp("local-token")
	request := httptest.NewRequest(http.MethodPost, "/api/install", strings.NewReader(`{"profile":"basic"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder := httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.install)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("direct install request status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/install", strings.NewReader(`{"plan_id":"0123456789abcdef0123456789abcdef","digest":"abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"}`))
	request.RemoteAddr = "127.0.0.1:5000"
	request.Header.Set("X-Euryphos-Setup-Token", "local-token")
	recorder = httptest.NewRecorder()
	app.localOnly(app.requireLocalToken(app.install)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("approval without a connected target/plan status = %d, want %d", recorder.Code, http.StatusConflict)
	}
}


type setupCloseTrackingCloser struct {
	closed bool
}

func (c *setupCloseTrackingCloser) Close() error {
	c.closed = true
	return nil
}

func TestSetupMuxRegistersAllRoutesWithoutPatternConflict(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := newSetupApp("setup-mux-test-token")
	defer app.close()

	mux := newSetupMux(app)
	if mux == nil {
		t.Fatal("Setup route constructor returned a nil ServeMux")
	}
}

func TestServeSetupUICleansAppWhenListenerFails(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("create Setup listener: %v", err)
	}
	if err := listener.Close(); err != nil {
		t.Fatalf("close Setup listener before Serve: %v", err)
	}

	closer := &setupCloseTrackingCloser{}
	app := newSetupApp("local-token")
	app.pending = &pendingTarget{authCloser: closer}
	server := &http.Server{Handler: http.NotFoundHandler()}

	err = serveSetupUI(server, listener, app, make(chan os.Signal))
	if err == nil {
		t.Fatal("unexpected listener failure was not returned")
	}
	if !closer.closed {
		t.Fatal("pending SSH authentication material was not closed after unexpected server exit")
	}
	if app.pending != nil {
		t.Fatal("pending SSH authentication state remained attached after server exit")
	}
}

func TestServeSetupUICleansAppAfterGracefulShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("create Setup listener: %v", err)
	}

	closer := &setupCloseTrackingCloser{}
	app := newSetupApp("local-token")
	app.pending = &pendingTarget{authCloser: closer}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	go func() {
		done <- serveSetupUI(server, listener, app, signals)
	}()

	response, err := http.Get("http://" + listener.Addr().String() + "/")
	if err != nil {
		_ = server.Close()
		t.Fatalf("reach local Setup server before shutdown: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("unexpected Setup test status %d", response.StatusCode)
	}

	signals <- os.Interrupt
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful Setup shutdown failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = server.Close()
		t.Fatal("Setup server did not shut down after the interrupt signal")
	}
	if !closer.closed {
		t.Fatal("pending SSH authentication material was not closed after graceful shutdown")
	}
	if app.pending != nil {
		t.Fatal("pending SSH authentication state remained attached after graceful shutdown")
	}
}

func TestTemporarySetupRootCertificateFileIsPrivateAndRemoved(t *testing.T) {
	_, rootPEM, _, err := generateSetupHTTPSIdentity("127.0.0.1", time.Now().UTC())
	if err != nil {
		t.Fatalf("generate temporary Setup HTTPS identity: %v", err)
	}
	path, err := writeTemporarySetupRootCertificate(rootPEM)
	if err != nil {
		t.Fatalf("write temporary Setup root certificate: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("inspect temporary Setup root certificate: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("temporary Setup root certificate is not a regular file: %s", info.Mode())
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("temporary Setup root certificate mode = %04o, want 0600", info.Mode().Perm())
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read temporary Setup root certificate: %v", err)
	}
	if !bytes.Equal(content, rootPEM) {
		t.Fatal("temporary Setup root certificate content differs from the generated public root")
	}
	if err := removeTemporarySetupRootCertificate(path); err != nil {
		t.Fatalf("remove temporary Setup root certificate: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary Setup root certificate still exists after cleanup (Lstat error: %v)", err)
	}
	if err := removeTemporarySetupRootCertificate(path); err != nil {
		t.Fatalf("repeat cleanup of an already-removed root certificate: %v", err)
	}
}

func TestRemoveTemporarySetupRootCertificateReportsUnexpectedFailure(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "not-a-file")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatalf("create directory used to exercise removal failure: %v", err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("preserve"), 0600); err != nil {
		t.Fatalf("create sentinel inside non-empty directory: %v", err)
	}
	if err := removeTemporarySetupRootCertificate(path); err == nil {
		t.Fatal("unexpected removal failure was silently accepted")
	}
	if _, err := os.Stat(filepath.Join(path, "keep")); err != nil {
		t.Fatalf("failed cleanup changed the non-empty directory: %v", err)
	}
}

func TestPackageManagerPreflightUsesTemporaryStateAndRunsOnlyOnDemand(t *testing.T) {
	if !strings.Contains(targetPreflightScript, `verify_mirrors="${1:-0}"`) {
		t.Fatal("package repository preflight must remain opt-in until plan generation")
	}
	for _, required := range []string{
		"Dir::State::lists=$apt_tmp/lists",
		"Dir::Cache=$apt_tmp/cache",
		"APT::Update::Post-Invoke::=",
		"APT::Update::Error-Mode=any",
		"mktemp -d /tmp/euryphos-apt-preflight",
		"mktemp -d /tmp/euryphos-dnf-preflight",
		`--setopt="cachedir=$dnf_tmp/cache"`,
		`--setopt="persistdir=$dnf_tmp/persist"`,
		`--setopt="gpgcheck=1"`,
		"makecache --refresh",
	} {
		if !strings.Contains(targetPreflightScript, required) {
			t.Fatalf("APT preflight missing isolated or fail-closed setting %q", required)
		}
	}
	if strings.Contains(targetPreflightScript, `tail -n 4 "$apt_tmp/update.log"`) {
		t.Fatal("APT error output must not expose private mirror URLs or embedded credentials")
	}
}

func TestKnownHostsFileUsesPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("known_hosts permissions = %o, want private permissions", info.Mode().Perm())
	}
}

func TestSetupUIExplainsLocalControllerAndSSH(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	for _, required := range []string{"loopback", "--remote", "SSH"} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI must explain local/remote browser access and SSH management; missing %q", required)
		}
	}
	if !strings.Contains(content, "value=\"custom\" disabled") {
		t.Fatal("unsupported Custom topology must be disabled in the Setup UI")
	}
	if !strings.Contains(content, "layout-preflight") || !strings.Contains(content, "review-preflight") {
		t.Fatal("Setup UI must display target preflight results in layout and review")
	}
	for _, required := range []string{"Check package mirrors and generate plan", "/api/plan", "source_commit", "installer_sha256", "plan_id", "15 minutes", "required co-located NATS broker", "Required NATS activation", "initial_install_inspection", "initial-install target inspection", "Inspect first-install outcome", "inspection_required===true", "await refreshStatus()"} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI missing reviewed-plan element %q", required)
		}
	}
}

func TestInitialInstallPlanRequiresNATSBeforeFirstAdministrator(t *testing.T) {
	actions := initialInstallPlanActions("verify APT mirrors", "install prerequisites", strings.Repeat("a", 40), "amd64", "192.0.2.10:443")
	joined := strings.Join(actions, "\n")
	steps := []string{
		"Install the required pinned NATS Server v2.15.3 runtime and systemd unit",
		"configure and fingerprint-activate NATS",
		"fingerprint-activate the Master mTLS client",
		"Create the first primary administrator only after the required NATS/Master mTLS readiness gate succeeds",
	}
	last := -1
	for _, step := range steps {
		position := strings.Index(joined, step)
		if position < 0 { t.Fatalf("initial install plan is missing mandatory step %q", step) }
		if position <= last { t.Fatalf("initial install plan step %q is out of order", step) }
		last = position
	}
}

func TestSetupStatusPublishesGeneratedDeploymentIdentity(t *testing.T) {
	app := newSetupApp("local-token")
	manifest := &setupDeploymentManifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test-uuid",
		Profile: "single-node-sqlite",
		MasterNodeID: "master-test-uuid",
		Nodes: []setupDeploymentNode{{
			ID: "master-test-uuid",
			Roles: []string{"master", "database"},
			Components: []setupDeploymentComponent{
				{Name: "master", State: "installed"},
				{Name: "database", State: "active", Engine: "sqlite", Placement: "embedded"},
			},
		}},
	}
	app.deploymentIdentity = &setupDeploymentIdentity{DeploymentID: manifest.DeploymentID, MasterNodeID: manifest.MasterNodeID, Profile: manifest.Profile}
	status := app.statusSnapshot()
	if status.DeploymentIdentity == nil {
		t.Fatal("status snapshot omitted the verified deployment manifest")
	}
	if status.DeploymentIdentity.DeploymentID != manifest.DeploymentID || status.DeploymentIdentity.MasterNodeID != manifest.MasterNodeID {
		t.Fatalf("status deployment identity = %q/%q, want %q/%q",
			status.DeploymentIdentity.DeploymentID, status.DeploymentIdentity.MasterNodeID,
			manifest.DeploymentID, manifest.MasterNodeID)
	}
}

func TestSetupUIDisplaysAndLocksGeneratedDeploymentIdentity(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	for _, required := range []string{
		"initial-deployment-identity",
		"initial-deployment-identity-detail",
		"s.deployment_identity",
		"deploymentInput.readOnly=true",
		"nodeInput.readOnly=true",
		"pki-service-deployment-id",
		"pki-service-node-id",
	} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI does not expose and lock the installer-generated identity: missing %q", required)
		}
	}
}

func TestSetupUIProvidesReadOnlyExistingDeploymentInspection(t *testing.T) {
	page, err := os.ReadFile("ui.html")
	if err != nil {
		t.Fatal(err)
	}
	content := string(page)
	for _, required := range []string{
		"existing-deployment-panel",
		"Inspect deployment manifest over SSH",
		"/api/inspect-deployment",
		"read-only",
		"Manifest schema and deployment/node identities validated",
	} {
		if !strings.Contains(content, required) {
			t.Fatalf("Setup UI missing existing-deployment inspection element %q", required)
		}
	}
	if strings.Contains(content, "Upgrade existing deployment") || strings.Contains(content, "Repair existing deployment") {
		t.Fatal("existing-deployment inspection must not expose unsupported mutation actions")
	}
}
