//go:build !linux

package main

import (
	"crypto/tls"
	"errors"
	"net/http"
	"time"
)

// maintenanceCertificateInventory reports that protected PKI inventory is unavailable on this platform.
func (s *Server) maintenanceCertificateInventory(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusNotImplemented, response{"error": "certificate_inventory_unsupported"})
}

// loadAgentAPIMTLSConfig reports that the protected Agent API listener is unsupported on this platform.
func loadAgentAPIMTLSConfig(deploymentID, nodeID, serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Agent API mTLS listener is currently supported only on Linux server hosts")
}

// loadMasterBrowserTLSConfig reports that protected Master browser certificate loading is unsupported on this platform.
func loadMasterBrowserTLSConfig(serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Master browser certificate loading is currently supported only on Linux server hosts")
}

// wipeTLSMaterial clears sensitive TLS material from the supplied byte slice.
func wipeTLSMaterial(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// loadDeviceCertificateRevocationMaterial reports that protected device CRL storage is unsupported on this platform.
func loadDeviceCertificateRevocationMaterial() ([]byte, []byte, error) {
	return nil, nil, errors.New("protected device certificate revocation material is currently supported only on Linux server hosts")
}
