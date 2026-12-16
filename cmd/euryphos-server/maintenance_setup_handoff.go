package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const maintenanceSetupHandoffTTL = 5 * time.Minute
const maintenanceSetupAuditTTL = 8 * time.Hour

var maintenanceSetupHandoffCodePattern = regexp.MustCompile("^[a-f0-9]{64}$")

// readManifestForSetupHandoff reads and validates the manifest required for a Setup handoff.
func readManifestForSetupHandoff(path string) (deploymentManifest, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		path = defaultDeploymentManifestPath
	}
	info, err := os.Lstat(path)
	if err != nil {
		return deploymentManifest{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 ||
		info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return deploymentManifest{}, errors.New("deployment manifest is not a private regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return deploymentManifest{}, err
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return deploymentManifest{}, err
	}
	if err := manifest.validate(); err != nil {
		return deploymentManifest{}, err
	}
	return manifest, nil
}

// newMaintenanceSetupHandoffCode generates a short-lived one-time Setup handoff code.
func newMaintenanceSetupHandoffCode() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// createMaintenanceSetupHandoff creates a one-time handoff for local Setup access.
func (s *Server) createMaintenanceSetupHandoff(w http.ResponseWriter, r *http.Request) {
	manifest, err := readManifestForSetupHandoff(s.deploymentManifestPath)
	if err != nil {
		write(w, http.StatusConflict, response{"error": "deployment_manifest_unavailable_or_invalid"})
		return
	}
	code, err := newMaintenanceSetupHandoffCode()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_generation_failed"})
		return
	}
	now := time.Now().UTC()
	expires := now.Add(maintenanceSetupHandoffTTL)
	actorID := sessionUserID(r, s.db)
	if actorID == "" {
		actorID = "administrator"
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_create_failed"})
		return
	}
	defer tx.Rollback()

	// Remove expired/old redeemed records and replace any unused code issued
	// by this administrator. The raw code is never persisted.
	_, _ = tx.ExecContext(r.Context(), "DELETE FROM setup_handoffs WHERE expires_at < ? OR (redeemed_at IS NOT NULL AND redeemed_at < ?)",
		now.Format(time.RFC3339Nano), now.Add(-24*time.Hour).Format(time.RFC3339Nano))
	_, _ = tx.ExecContext(r.Context(), "DELETE FROM setup_handoffs WHERE created_by=? AND redeemed_at IS NULL", actorID)
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO setup_handoffs "+
		"(id,token_hash,created_by,deployment_id,master_node_id,created_at,expires_at) VALUES(?,?,?,?,?,?,?)",
		uuid(), hash(code), actorID, manifest.DeploymentID, manifest.MasterNodeID,
		now.Format(time.RFC3339Nano), expires.Format(time.RFC3339Nano)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_create_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID,
		"maintenance.setup_handoff.issued", "success", "deployment", manifest.DeploymentID,
		map[string]any{"master_node_id": manifest.MasterNodeID, "expires_at": expires.Format(time.RFC3339Nano), "ttl_seconds": int(maintenanceSetupHandoffTTL.Seconds())}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_create_failed"})
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusCreated, response{
		"status": "issued", "code": code, "deployment_id": manifest.DeploymentID,
		"master_node_id": manifest.MasterNodeID, "expires_at": expires.Format(time.RFC3339Nano),
		"expires_in_seconds": int(maintenanceSetupHandoffTTL.Seconds()),
	})
}

// localHostRequest accepts only loopback or an address assigned to a local
// interface. Setup reaches the explicit Master management listener from an
// SSH-authenticated local process, so its source address can be the NIC IP
// rather than 127.0.0.1. Forwarding headers are deliberately ignored.
func localHostRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, address := range addresses {
		var localIP net.IP
		switch value := address.(type) {
		case *net.IPNet:
			localIP = value.IP
		case *net.IPAddr:
			localIP = value.IP
		}
		if localIP != nil && localIP.Equal(ip) {
			return true
		}
	}
	return false
}

// redeemMaintenanceSetupHandoff validates and consumes a one-time Setup handoff code.
func (s *Server) redeemMaintenanceSetupHandoff(w http.ResponseWriter, r *http.Request) {
	// Setup reaches this endpoint through an authenticated HTTPS request over
	// the verified SSH channel, connected to the local 127.0.0.1 HTTPS listener.
	// The API intentionally refuses every source address not assigned to this host.
	if !localHostRequest(r) {
		write(w, http.StatusForbidden, response{"error": "setup_handoff_requires_verified_ssh_loopback"})
		return
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(header, "Bearer ") {
		write(w, http.StatusUnauthorized, response{"error": "setup_handoff_unavailable"})
		return
	}
	code := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if !maintenanceSetupHandoffCodePattern.MatchString(code) {
		write(w, http.StatusUnauthorized, response{"error": "setup_handoff_unavailable"})
		return
	}

	now := time.Now().UTC()
	nowText := now.Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_redeem_failed"})
		return
	}
	defer tx.Rollback()

	var handoffID, actorID, deploymentID, masterNodeID, expiresAt string
	var redeemedAt sql.NullString
	err = tx.QueryRowContext(r.Context(), "SELECT id,created_by,deployment_id,master_node_id,expires_at,redeemed_at "+
		"FROM setup_handoffs WHERE token_hash=?", hash(code)).
		Scan(&handoffID, &actorID, &deploymentID, &masterNodeID, &expiresAt, &redeemedAt)
	if err != nil || redeemedAt.Valid {
		write(w, http.StatusUnauthorized, response{"error": "setup_handoff_unavailable"})
		return
	}
	expires, err := time.Parse(time.RFC3339Nano, expiresAt)
	if err != nil || !now.Before(expires) {
		write(w, http.StatusUnauthorized, response{"error": "setup_handoff_unavailable"})
		return
	}
	result, err := tx.ExecContext(r.Context(), "UPDATE setup_handoffs "+
		"SET redeemed_at=?,redeemed_from='ssh_loopback' "+
		"WHERE id=? AND token_hash=? AND redeemed_at IS NULL AND expires_at>?",
		nowText, handoffID, hash(code), nowText)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_redeem_failed"})
		return
	}
	changed, err := result.RowsAffected()
	if err != nil || changed != 1 {
		write(w, http.StatusUnauthorized, response{"error": "setup_handoff_unavailable"})
		return
	}
	auditToken, err := newMaintenanceSetupHandoffCode()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_audit_capability_generation_failed"})
		return
	}
	auditExpires := now.Add(maintenanceSetupAuditTTL)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO setup_pki_audit_capabilities
		(id,token_hash,handoff_id,created_by,deployment_id,master_node_id,created_at,expires_at)
		VALUES(?,?,?,?,?,?,?,?)`,
		uuid(), hash(auditToken), handoffID, actorID, deploymentID, masterNodeID,
		nowText, auditExpires.Format(time.RFC3339Nano)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_audit_capability_create_failed"})
		return
	}
	inventoryToken, err := newMaintenanceSetupHandoffCode()
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_inventory_capability_generation_failed"})
		return
	}
	inventoryExpires := now.Add(maintenanceSetupAuditTTL)
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO setup_pki_inventory_capabilities
		(id,token_hash,handoff_id,created_by,deployment_id,master_node_id,created_at,expires_at)
		VALUES(?,?,?,?,?,?,?,?)`,
		uuid(), hash(inventoryToken), handoffID, actorID, deploymentID, masterNodeID,
		nowText, inventoryExpires.Format(time.RFC3339Nano)); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_inventory_capability_create_failed"})
		return
	}
	if err := auditEvent(r.Context(), tx, r, "user", actorID,
		"maintenance.setup_handoff.redeemed", "success", "deployment", deploymentID,
		map[string]any{"master_node_id": masterNodeID, "handoff_id": handoffID, "transport": "verified_ssh_loopback"}); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_audit_failed"})
		return
	}
	if err := tx.Commit(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "setup_handoff_redeem_failed"})
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	write(w, http.StatusOK, response{
		"status": "redeemed", "deployment_id": deploymentID, "master_node_id": masterNodeID,
		"issued_by": actorID, "redeemed_at": nowText,
		"audit_token": auditToken, "audit_expires_at": auditExpires.Format(time.RFC3339Nano),
		"inventory_token": inventoryToken, "inventory_expires_at": inventoryExpires.Format(time.RFC3339Nano),
	})
}
