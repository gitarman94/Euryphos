package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"time"
)

// newSetupTLSConfig creates an ephemeral HTTPS identity for the workstation
// Setup UI. The listener is separately restricted to loopback in run(); this
// certificate is never persisted or reused as the remote Master identity.
func newSetupTLSConfig(listenAddress string) (*tls.Config, error) {
	host, _, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return nil, fmt.Errorf("parse local Setup listener address: %w", err)
	}
	listenerIP := net.ParseIP(host)
	if listenerIP == nil || !listenerIP.IsLoopback() {
		return nil, fmt.Errorf("local Setup TLS identity requires a loopback IP address")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate local Setup TLS key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("generate local Setup TLS serial: %w", err)
	}
	now := time.Now().UTC()
	loopbackIPs := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	if !listenerIP.Equal(loopbackIPs[0]) && !listenerIP.Equal(loopbackIPs[1]) {
		loopbackIPs = append(loopbackIPs, listenerIP)
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{CommonName: "Euryphos Local Setup"},
		NotBefore: now.Add(-5 * time.Minute),
		NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames: []string{"localhost"},
		IPAddresses: loopbackIPs,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("create local Setup TLS certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("parse local Setup TLS certificate: %w", err)
	}
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{der},
			PrivateKey: key,
			Leaf: leaf,
		}},
		NextProtos: []string{"http/1.1"},
	}, nil
}
