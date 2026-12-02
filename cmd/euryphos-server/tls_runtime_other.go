//go:build !linux

package main

import (
	"crypto/tls"
	"errors"
	"time"
)

func loadAgentAPIMTLSConfig(deploymentID, nodeID, serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Agent API mTLS listener is currently supported only on Linux server hosts")
}

func loadAgentAPIMTLSConfig(deploymentID, nodeID, serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Agent API mTLS listener is currently supported only on Linux server hosts")
}

func loadMasterBrowserTLSConfig(serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Master browser certificate loading is currently supported only on Linux server hosts")
}

func wipeTLSMaterial(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func loadDeviceCertificateRevocationMaterial() ([]byte, []byte, error) {
	return nil, nil, errors.New("protected device certificate revocation material is currently supported only on Linux server hosts")
}
