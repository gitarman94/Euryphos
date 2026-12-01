//go:build !linux

package main

import "net/http"

// Protected PKI storage is currently a Linux server-host capability. Keep the
// API explicit on other platforms without exposing filesystem or key material.
func (s *Server) maintenanceCertificateInventory(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusNotImplemented, response{"error": "certificate_inventory_unsupported"})
}
