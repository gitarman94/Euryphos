//go:build linux

package main

import (
	"crypto/tls"
	"fmt"
	"os/user"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

// loadMasterBrowserTLSConfig reads only the fixed, root-owned Master identity
// files. The server process receives read access through the euryphos group;
// it cannot create, replace, or rotate PKI material.
func newProtectedServicePKIStore() (*pki.ProtectedStore, error) {
	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up the euryphos service group: %w", err)
	}
	gid, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("the euryphos service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStore(pki.SystemPKIRoot, 0, 0, uint32(gid))
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI storage: %w", err)
	}
	return store, nil
}

func loadMasterBrowserTLSConfig(serverName string, now time.Time) (*tls.Config, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return nil, err
	}
	return loadBrowserTLSConfigFromStore(store, serverName, now)
}

// loadBrowserTLSConfigFromStore is separate from system path resolution so the
// protected read/validation contract can be exercised with a temporary store.
func loadBrowserTLSConfigFromStore(store *pki.ProtectedStore, serverName string, now time.Time) (*tls.Config, error) {
	if store == nil {
		return nil, fmt.Errorf("protected PKI store is not configured")
	}
	keyPEM, err := store.ReadMasterKey()
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser private key: %w", err)
	}
	defer wipeTLSMaterial(keyPEM)
	certPEM, err := store.ReadMasterCertificate()
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser certificate: %w", err)
	}
	rootsPEM, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read protected Master browser trust roots: %w", err)
	}
	return browserTLSConfigFromMaterial(certPEM, keyPEM, rootsPEM, serverName, now)
}

func wipeTLSMaterial(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
