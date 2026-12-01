//go:build !linux

package main

import (
	"crypto/tls"
	"errors"
	"time"
)

func loadMasterBrowserTLSConfig(serverName string, now time.Time) (*tls.Config, error) {
	return nil, errors.New("protected Master browser certificate loading is currently supported only on Linux server hosts")
}

func wipeTLSMaterial(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
