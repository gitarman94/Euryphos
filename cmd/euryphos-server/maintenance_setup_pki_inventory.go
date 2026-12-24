package main

import (
	"net/http"
	"strings"
	"time"
)

// listMaintenanceSetupRetiredDeviceCertificates exposes only the retired
// certificate inventory through the short-lived read-only capability issued
// by the one-time Maintenance handoff. It is restricted to the verified SSH
// loopback channel and never grants browser-admin access.
func (s *Server) listMaintenanceSetupRetiredDeviceCertificates(w http.ResponseWriter, r *http.Request) {
	if !localHostRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_pki_inventory_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_inventory_unavailable"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_inventory_unavailable"})
		return
	}

	var deploymentID, masterNodeID, createdAtText, expiresAtText string
	err := s.db.QueryRowContext(r.Context(), `SELECT deployment_id,master_node_id,created_at,expires_at
		FROM setup_pki_inventory_capabilities
		WHERE token_hash=? AND revoked_at IS NULL`, hash(token)).
		Scan(&deploymentID, &masterNodeID, &createdAtText, &expiresAtText)
	if err != nil {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_inventory_unavailable"})
		return
	}
	now := time.Now().UTC()
	createdAt, createdErr := time.Parse(time.RFC3339Nano, createdAtText)
	expiresAt, expiresErr := time.Parse(time.RFC3339Nano, expiresAtText)
	if createdErr != nil || expiresErr != nil || createdAt.After(now) || !now.Before(expiresAt) || !createdAt.Before(expiresAt) || expiresAt.Sub(createdAt) > maintenanceSetupAuditTTL || now.Sub(createdAt) > maintenanceSetupAuditTTL {
		write(w, http.StatusUnauthorized, response{"error": "setup_pki_inventory_unavailable"})
		return
	}
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil || manifest.DeploymentID != deploymentID || manifest.MasterNodeID != masterNodeID {
		write(w, http.StatusConflict, response{"error": "setup_pki_inventory_deployment_mismatch"})
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	s.retiredDeviceCertificateInventory(w, r)
}
