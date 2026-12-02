package main

import (
	"crypto/tls"
	"testing"
	"time"
)

func TestNewSetupTLSConfig(t *testing.T) {
	config, err := newSetupTLSConfig("127.0.0.1:43621")
	if err != nil {
		t.Fatalf("newSetupTLSConfig() error = %v", err)
	}
	if config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLS minimum = %d, want TLS 1.2", config.MinVersion)
	}
	if len(config.Certificates) != 1 || config.Certificates[0].Leaf == nil {
		t.Fatal("Setup HTTPS identity is missing")
	}
	leaf := config.Certificates[0].Leaf
	if err := leaf.VerifyHostname("localhost"); err != nil {
		t.Fatalf("Setup certificate does not match localhost: %v", err)
	}
	if err := leaf.VerifyHostname("127.0.0.1"); err != nil {
		t.Fatalf("Setup certificate does not match IPv4 loopback: %v", err)
	}
	if err := leaf.VerifyHostname("::1"); err != nil {
		t.Fatalf("Setup certificate does not match IPv6 loopback: %v", err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		t.Fatal("Setup certificate is not currently valid")
	}
	if leaf.NotAfter.Sub(leaf.NotBefore) > 24*time.Hour+5*time.Minute {
		t.Fatal("Setup certificate lifetime exceeds the short-lived local UI window")
	}
}

func TestNewSetupTLSConfigMatchesSelectedLoopbackAddress(t *testing.T) {
	config, err := newSetupTLSConfig("127.0.0.2:43621")
	if err != nil {
		t.Fatalf("newSetupTLSConfig() error = %v", err)
	}
	if err := config.Certificates[0].Leaf.VerifyHostname("127.0.0.2"); err != nil {
		t.Fatalf("Setup certificate does not match selected loopback IP: %v", err)
	}
	if _, err := newSetupTLSConfig("192.0.2.1:43621"); err == nil {
		t.Fatal("non-loopback address was accepted for the Setup TLS identity")
	}
}
