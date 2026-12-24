//go:build linux

package main

import (
	"testing"
)

func TestMasterHTTPSListenAddressRequiresExplicitUnicastIPPort(t *testing.T) {
	for _, tc := range []struct {
		name string
		environment string
		want string
		wantErr bool
	}{
		{name: "IPv4 management listener", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:443\n", want: "192.0.2.10:443"},
		{name: "normalize leading-zero port", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:0443\n", want: "192.0.2.10:443"},
		{name: "normalize explicitly signed port", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:+443\n", want: "192.0.2.10:443"},
		{name: "IPv6 management listener rejected for TCP4", environment: "EURYPHOS_HTTPS_LISTEN=[2001:db8::10]:8443\n", wantErr: true},
		{name: "wildcard IPv4", environment: "EURYPHOS_HTTPS_LISTEN=0.0.0.0:443\n", wantErr: true},
		{name: "wildcard IPv6", environment: "EURYPHOS_HTTPS_LISTEN=[::]:443\n", wantErr: true},
		{name: "broadcast", environment: "EURYPHOS_HTTPS_LISTEN=255.255.255.255:443\n", wantErr: true},
		{name: "DNS bind", environment: "EURYPHOS_HTTPS_LISTEN=master.example.test:443\n", wantErr: true},
		{name: "missing value", environment: "EURYPHOS_NATS_ENABLED=false\n", wantErr: true},
		{name: "duplicate value", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:443\nEURYPHOS_HTTPS_LISTEN=192.0.2.11:443\n", wantErr: true},
		{name: "port 80", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:80\n", wantErr: true},
		{name: "invalid port", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:abc\n", wantErr: true},
		{name: "out of range port", environment: "EURYPHOS_HTTPS_LISTEN=192.0.2.10:65536\n", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := masterHTTPSListenAddress([]byte(tc.environment))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("unsafe Master HTTPS bind accepted: %q", tc.environment)
				}
				return
			}
			if err != nil {
				t.Fatalf("valid Master HTTPS bind rejected: %v", err)
			}
			if got != tc.want {
				t.Fatalf("bind=%q want=%q", got, tc.want)
			}
		})
	}
}

func TestValidateNATSListenerSeparation(t *testing.T) {
	for _, tc := range []struct {
		name string
		ingress string
		management string
		wantErr bool
	}{
		{name: "separate IPv4 addresses on port 443", ingress: "192.0.2.20:443", management: "192.0.2.10:443"},
		{name: "same IP different ports", ingress: "192.0.2.10:443", management: "192.0.2.10:8443"},
		{name: "separate IPv6 addresses", ingress: "[2001:db8::20]:443", management: "[2001:db8::10]:443"},
		{name: "same IPv4 address and port", ingress: "192.0.2.10:443", management: "192.0.2.10:443", wantErr: true},
		{name: "same IPv4 address and numerically equivalent leading-zero port", ingress: "192.0.2.10:443", management: "192.0.2.10:0443", wantErr: true},
		{name: "same IPv4 address and numerically equivalent signed port", ingress: "192.0.2.10:443", management: "192.0.2.10:+443", wantErr: true},
		{name: "invalid listener port", ingress: "192.0.2.10:443", management: "192.0.2.10:invalid", wantErr: true},
		{name: "out-of-range listener port", ingress: "192.0.2.10:443", management: "192.0.2.10:65536", wantErr: true},
		{name: "same IPv6 address and port", ingress: "[2001:db8::10]:443", management: "[2001:db8::10]:443", wantErr: true},
		{name: "DNS listener", ingress: "nats.example.test:443", management: "192.0.2.10:443", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateNATSListenerSeparation(tc.ingress, tc.management)
			if tc.wantErr && err == nil {
				t.Fatal("overlapping or non-IP listeners were accepted")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("non-overlapping listener layout rejected: %v", err)
			}
		})
	}
}
