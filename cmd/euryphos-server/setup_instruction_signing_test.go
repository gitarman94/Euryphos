package main

import (
	"bytes"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func issueSetupInstructionSigningTestCapability(t *testing.T, handler http.Handler) (string, string) {
	t.Helper()
	body := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/setup-handoff",
		"handoff-admin-test", "{}", http.StatusCreated)
	var issued struct {
		Code string "json:\"code\""
	}
	if err := json.Unmarshal(body, &issued); err != nil || !maintenanceSetupHandoffCodePattern.MatchString(issued.Code) {
		t.Fatalf("decode Maintenance handoff: body=%s err=%v", body, err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
	request.RemoteAddr = "127.0.0.1:50123"
	request.Header.Set("Authorization", "Bearer "+issued.Code)
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	if result.Code != http.StatusOK {
		t.Fatalf("redeem Maintenance handoff status=%d body=%s", result.Code, result.Body.String())
	}
	var redeemed struct {
		AuditToken string "json:\"audit_token\""
		InstructionSigningToken string "json:\"instruction_signing_token\""
	}
	if err := json.Unmarshal(result.Body.Bytes(), &redeemed); err != nil {
		t.Fatal(err)
	}
	if !maintenanceSetupHandoffCodePattern.MatchString(redeemed.AuditToken) ||
		!maintenanceSetupHandoffCodePattern.MatchString(redeemed.InstructionSigningToken) ||
		redeemed.AuditToken == redeemed.InstructionSigningToken {
		t.Fatalf("Setup received invalid or reused capabilities: %+v", redeemed)
	}
	return redeemed.InstructionSigningToken, issued.Code
}

func setupSignerCapabilityRequest(t *testing.T, handler http.Handler, endpoint string, body any, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/instruction-signing/"+endpoint, bytes.NewReader(payload))
	request.RemoteAddr = remoteAddr
	request.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	handler.ServeHTTP(result, request)
	return result
}

func TestSetupInstructionSigningCapabilityRegistersActivatesAndRevokesOneBoundKey(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()

	token, _ := issueSetupInstructionSigningTestCapability(t, handler)
	var issuedActor string
	if err := db.QueryRow("SELECT created_by FROM setup_handoffs").Scan(&issuedActor); err != nil {
		t.Fatal(err)
	}
	var rawAuditHash, rawSignerHash string
	if err := db.QueryRow("SELECT token_hash FROM setup_pki_audit_capabilities").Scan(&rawAuditHash); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT token_hash FROM setup_instruction_signing_capabilities").Scan(&rawSignerHash); err != nil {
		t.Fatal(err)
	}
	if rawSignerHash != hash(token) || rawSignerHash == token || rawSignerHash == rawAuditHash {
		t.Fatal("Setup signer capability must have a distinct, hashed database credential")
	}

	prior, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	insertTrustedKeyForTest(t, server, "prior-active-key", prior.PublicKey().Bytes(), "active", time.Now().UTC())

	next, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	publicKey := next.PublicKey().Bytes()
	fingerprintBytes := sha256.Sum256(publicKey)
	fingerprint := hex.EncodeToString(fingerprintBytes[:])
	register := map[string]any{
		"capability_token": token,
		"deployment_id": "deployment-test",
		"master_node_id": "master-test",
		"key_id": "setup-signer-2026-01",
		"algorithm": "ML-DSA-87",
		"public_key_base64": base64.StdEncoding.EncodeToString(publicKey),
		"fingerprint_sha256": fingerprint,
	}
	wrongDeployment := make(map[string]any)
	for key, value := range register {
		wrongDeployment[key] = value
	}
	wrongDeployment["deployment_id"] = "another-deployment"
	wrong := setupSignerCapabilityRequest(t, handler, "register", wrongDeployment, "127.0.0.1:50123")
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-deployment capability use status=%d body=%s", wrong.Code, wrong.Body.String())
	}

	public := setupSignerCapabilityRequest(t, handler, "register", register, "192.0.2.20:50123")
	if public.Code != http.StatusForbidden {
		t.Fatalf("non-loopback signer registration status=%d body=%s", public.Code, public.Body.String())
	}
	registered := setupSignerCapabilityRequest(t, handler, "register", register, "127.0.0.1:50123")
	if registered.Code != http.StatusCreated {
		t.Fatalf("scoped signer registration status=%d body=%s", registered.Code, registered.Body.String())
	}
	duplicate := setupSignerCapabilityRequest(t, handler, "register", register, "127.0.0.1:50123")
	if duplicate.Code != http.StatusOK {
		t.Fatalf("same signer registration retry status=%d body=%s", duplicate.Code, duplicate.Body.String())
	}

	var keyStatus string
	if err := db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id=?", "setup-signer-2026-01").Scan(&keyStatus); err != nil {
		t.Fatal(err)
	}
	if keyStatus != "pending" {
		t.Fatalf("new Setup signer status=%q, want pending", keyStatus)
	}

	other, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	otherPublic := other.PublicKey().Bytes()
	otherDigest := sha256.Sum256(otherPublic)
	otherRegistration := make(map[string]any)
	for key, value := range register {
		otherRegistration[key] = value
	}
	otherRegistration["key_id"] = "different-setup-signer"
	otherRegistration["public_key_base64"] = base64.StdEncoding.EncodeToString(otherPublic)
	otherRegistration["fingerprint_sha256"] = hex.EncodeToString(otherDigest[:])
	bindingConflict := setupSignerCapabilityRequest(t, handler, "register", otherRegistration, "127.0.0.1:50123")
	if bindingConflict.Code != http.StatusConflict {
		t.Fatalf("second key on a single-signer capability status=%d body=%s", bindingConflict.Code, bindingConflict.Body.String())
	}

	activation := map[string]any{
		"capability_token": token, "deployment_id": "deployment-test",
		"master_node_id": "master-test", "key_id": "setup-signer-2026-01",
		"fingerprint_sha256": fingerprint, "confirmation": "ACTIVATE " + fingerprint,
	}
	active := setupSignerCapabilityRequest(t, handler, "activate", activation, "127.0.0.1:50123")
	if active.Code != http.StatusOK {
		t.Fatalf("fingerprint-confirmed activation status=%d body=%s", active.Code, active.Body.String())
	}
	var priorStatus, newStatus string
	if err := db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id='prior-active-key'").Scan(&priorStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id='setup-signer-2026-01'").Scan(&newStatus); err != nil {
		t.Fatal(err)
	}
	if priorStatus != "retiring" || newStatus != "active" {
		t.Fatalf("signer overlap states prior=%q new=%q", priorStatus, newStatus)
	}

	activation["confirmation"] = "ACTIVATE " + fingerprint + " "
	badConfirmation := setupSignerCapabilityRequest(t, handler, "activate", activation, "127.0.0.1:50123")
	if badConfirmation.Code != http.StatusBadRequest {
		t.Fatalf("non-exact activation phrase status=%d body=%s", badConfirmation.Code, badConfirmation.Body.String())
	}

	revocation := map[string]any{
		"capability_token": token, "deployment_id": "deployment-test",
		"master_node_id": "master-test", "key_id": "setup-signer-2026-01",
		"fingerprint_sha256": fingerprint, "reason": "test revocation",
		"confirmation": "REVOKE " + fingerprint,
	}
	revoked := setupSignerCapabilityRequest(t, handler, "revoke", revocation, "127.0.0.1:50123")
	if revoked.Code != http.StatusOK {
		t.Fatalf("fingerprint-confirmed revocation status=%d body=%s", revoked.Code, revoked.Body.String())
	}
	if err := db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id='setup-signer-2026-01'").Scan(&newStatus); err != nil {
		t.Fatal(err)
	}
	if newStatus != "revoked" {
		t.Fatalf("revoked signer status=%q", newStatus)
	}

	var registeredAudit, activatedAudit, revokedAudit int
	for _, item := range []struct {
		event string
		count *int
	}{
		{"security.instruction_signing_key.setup_registered", &registeredAudit},
		{"security.instruction_signing_key.setup_activated", &activatedAudit},
		{"security.instruction_signing_key.setup_revoked", &revokedAudit},
	} {
		if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type=? AND actor_id=?", item.event, issuedActor).Scan(item.count); err != nil {
			t.Fatal(err)
		}
	}
	if registeredAudit != 2 || activatedAudit != 1 || revokedAudit != 1 {
		t.Fatalf("Setup signer audit counts registered=%d activated=%d revoked=%d", registeredAudit, activatedAudit, revokedAudit)
	}
}

func TestSetupInstructionSigningCapabilityExpiresAndIsDeploymentBound(t *testing.T) {
	_, handler, db := setupHandoffTestServer(t)
	defer db.Close()
	token, _ := issueSetupInstructionSigningTestCapability(t, handler)

	request := setupSignerCapabilityRequest(t, handler, "activate", map[string]any{
		"capability_token": token, "deployment_id": "deployment-test",
		"master_node_id": "master-test", "key_id": "signer",
		"fingerprint_sha256": strings.Repeat("a", 64),
		"confirmation": "ACTIVATE " + strings.Repeat("a", 64),
	}, "127.0.0.1:50123")
	if request.Code != http.StatusConflict {
		t.Fatalf("unbound Setup capability must not activate an arbitrary signer: status=%d body=%s", request.Code, request.Body.String())
	}
	expired := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := db.Exec("UPDATE setup_instruction_signing_capabilities SET expires_at=?", expired); err != nil {
		t.Fatal(err)
	}
	// The capability expiry is checked before registry lookup, so it cannot be
	// used even when the request otherwise carries the correct deployment.
	again := setupSignerCapabilityRequest(t, handler, "activate", map[string]any{
		"capability_token": token, "deployment_id": "deployment-test",
		"master_node_id": "master-test", "key_id": "signer",
		"fingerprint_sha256": strings.Repeat("a", 64),
		"confirmation": "ACTIVATE " + strings.Repeat("a", 64),
	}, "127.0.0.1:50123")
	if again.Code != http.StatusUnauthorized {
		t.Fatalf("expired Setup signer capability status=%d body=%s", again.Code, again.Body.String())
	}
}
