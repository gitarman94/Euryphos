package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

const initialSetupTestHostFingerprint = "SHA256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func initialSetupTestCapabilityRequest(operationID string) initialSetupPKICRLBootstrapRequest {
	return initialSetupPKICRLBootstrapRequest{
		OperationID: operationID,
		TargetHost: "master.example.test",
		HostKeyFingerprint: initialSetupTestHostFingerprint,
	}
}

func callInitialSetupCapability(handler http.Handler, remote string, input initialSetupPKICRLBootstrapRequest) *httptest.ResponseRecorder {
	body, _ := json.Marshal(input)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/pki-bootstrap-crl/capability", strings.NewReader(string(body)))
	request.RemoteAddr = remote
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func initialSetupRequestWithProof(t *testing.T, server *Server, operationID string) initialSetupPKICRLBootstrapRequest {
	t.Helper()
	input := initialSetupTestCapabilityRequest(operationID)
	proof, err := pki.CreateSetupBootstrapProofAt(
		server.initialSetupBootstrapProofDirectory,
		server.initialSetupBootstrapProofOwnerUID,
		server.initialSetupBootstrapProofServiceGID,
		input.OperationID, input.TargetHost, input.HostKeyFingerprint, time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("create test initial-CRL proof: %v", err)
	}
	input.ProofToken = proof.Token
	return input
}

func issueInitialSetupCapability(t *testing.T, server *Server, handler http.Handler, operationID string) string {
	t.Helper()
	input := initialSetupRequestWithProof(t, server, operationID)
	response := callInitialSetupCapability(handler, "127.0.0.1:50222", input)
	if response.Code != http.StatusCreated {
		t.Fatalf("initial CRL capability status=%d: %s", response.Code, response.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	token, _ := result["token"].(string)
	if !maintenanceSetupHandoffCodePattern.MatchString(token) {
		t.Fatalf("Master returned an invalid scoped capability: %+v", result)
	}
	if result["operation_id"] != operationID || result["deployment_id"] != "deployment-test" || result["master_node_id"] != "master-test" {
		t.Fatalf("capability is not bound to the expected operation and deployment: %+v", result)
	}
	return token
}

func initialSetupCRLAuditEvent(operationID, phase, outcome string) maintenancePKIAuditEvent {
	event := maintenancePKIAuditEvent{
		OperationID: operationID,
		Phase: phase,
		Action: "crl.initialization",
		TargetHost: "master.example.test",
		HostKeyFingerprint: initialSetupTestHostFingerprint,
		PriorCRLNumber: "0",
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
		Outcome: outcome,
	}
	if outcome == "success" {
		event.ResultCRLNumber = "1"
	}
	event.EventID = maintenancePKIAuditEventID(operationID, phase)
	return event
}

func submitInitialSetupCRLAudit(handler http.Handler, remote, token string, event maintenancePKIAuditEvent) *httptest.ResponseRecorder {
	body, _ := json.Marshal(event)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/pki-bootstrap-crl/receipt", strings.NewReader(string(body)))
	request.RemoteAddr = remote
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestInitialSetupPKICRLBootstrapCapabilityRequiresPrivilegedProofIsHashedAndSingleUse(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()

	input := initialSetupTestCapabilityRequest("0123456789abcdef0123456789abcdef")
	public := callInitialSetupCapability(handler, "192.0.2.20:5000", input)
	if public.Code != http.StatusForbidden {
		t.Fatalf("public capability issuance status=%d want=403", public.Code)
	}
	localWithoutProof := callInitialSetupCapability(handler, "127.0.0.1:50222", input)
	if localWithoutProof.Code != http.StatusUnauthorized {
		t.Fatalf("loopback capability issuance without root-helper proof status=%d want=401", localWithoutProof.Code)
	}

	validInput := initialSetupRequestWithProof(t, server, input.OperationID)
	response := callInitialSetupCapability(handler, "127.0.0.1:50222", validInput)
	if response.Code != http.StatusCreated {
		t.Fatalf("initial CRL capability status=%d: %s", response.Code, response.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	token, _ := result["token"].(string)
	if !maintenanceSetupHandoffCodePattern.MatchString(token) || token != validInput.ProofToken ||
		result["operation_id"] != input.OperationID || result["deployment_id"] != "deployment-test" ||
		result["master_node_id"] != "master-test" {
		t.Fatalf("Master returned an invalid or unbound capability: %+v", result)
	}

	var storedHash string
	if err := db.QueryRow("SELECT token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?", "deployment-test").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != hash(token) || storedHash == token {
		t.Fatal("raw bootstrap capability must never be stored; only its digest is allowed")
	}
	var issuanceAudit int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.issued'").Scan(&issuanceAudit); err != nil {
		t.Fatal(err)
	}
	if issuanceAudit != 1 {
		t.Fatalf("central capability issuance audit rows=%d want=1", issuanceAudit)
	}

	// A repeated request with the exact proof is idempotent after a lost
	// response; it returns the same scoped bearer and creates no new audit row.
	replay := callInitialSetupCapability(handler, "127.0.0.1:50222", validInput)
	if replay.Code != http.StatusOK || !strings.Contains(replay.Body.String(), "\"duplicate\":true") {
		t.Fatalf("same-proof retry was not idempotent: status=%d body=%s", replay.Code, replay.Body.String())
	}
	var replayed map[string]any
	if err := json.Unmarshal(replay.Body.Bytes(), &replayed); err != nil {
		t.Fatal(err)
	}
	if replayed["token"] != token {
		t.Fatal("same-proof retry returned a different bearer capability")
	}
	// A newly authorized proof can rotate an unused capability after an
	// indeterminate response; the old proof token then ceases to be valid.
	secondInput := initialSetupRequestWithProof(t, server, input.OperationID)
	second := callInitialSetupCapability(handler, "127.0.0.1:50222", secondInput)
	if second.Code != http.StatusCreated {
		t.Fatalf("fresh proof could not replace an unused capability: status=%d body=%s", second.Code, second.Body.String())
	}
	var secondResult map[string]any
	if err := json.Unmarshal(second.Body.Bytes(), &secondResult); err != nil {
		t.Fatal(err)
	}
	secondToken, _ := secondResult["token"].(string)
	if secondToken != secondInput.ProofToken || secondToken == token {
		t.Fatal("rotated capability did not use the new one-time proof")
	}
	if err := db.QueryRow("SELECT token_hash FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?", "deployment-test").Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != hash(secondToken) {
		t.Fatal("Master did not replace the unused capability digest")
	}
	oldStart := initialSetupCRLAuditEvent(input.OperationID, "started", "started")
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, oldStart); response.Code != http.StatusUnauthorized {
		t.Fatalf("rotated-out bootstrap bearer remained valid: status=%d", response.Code)
	}
}

func TestInitialSetupPKICRLBootstrapCapabilityRequiresNoAdministratorAndMasterTarget(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()

	wrongTarget := initialSetupTestCapabilityRequest("0123456789abcdef0123456789abcdef")
	wrongTarget.TargetHost = "other.example.test"
	if response := callInitialSetupCapability(handler, "127.0.0.1:50222", wrongTarget); response.Code != http.StatusConflict {
		t.Fatalf("non-Master SSH target status=%d want=409", response.Code)
	}
	if response := callInitialSetupCapability(handler, "127.0.0.1:50222", initialSetupPKICRLBootstrapRequest{
		OperationID: "bad", TargetHost: "master.example.test", HostKeyFingerprint: initialSetupTestHostFingerprint,
	}); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid operation identifier status=%d want=400", response.Code)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec("INSERT INTO users(id,username,display_name,password_hash,role,is_primary,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)",
		"admin-test", "admin-test", "Admin", "test-hash", "admin", 1, now, now); err != nil {
		t.Fatal(err)
	}
	response := callInitialSetupCapability(handler, "127.0.0.1:50222", initialSetupRequestWithProof(t, server, "0123456789abcdef0123456789abcdef"))
	if response.Code != http.StatusConflict {
		t.Fatalf("capability issuance after administrator creation status=%d want=409", response.Code)
	}
}

func TestInitialSetupPKICRLBootstrapCapabilityCannotRotateAfterAuditStarts(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()
	operationID := "0123456789abcdef0123456789abcdef"
	token := issueInitialSetupCapability(t, server, handler, operationID)
	started := initialSetupCRLAuditEvent(operationID, "started", "started")
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, started); response.Code != http.StatusOK {
		t.Fatalf("initial audit start status=%d: %s", response.Code, response.Body.String())
	}
	freshProof := initialSetupRequestWithProof(t, server, "fedcba9876543210fedcba9876543210")
	response := callInitialSetupCapability(handler, "127.0.0.1:50222", freshProof)
	if response.Code != http.StatusConflict {
		t.Fatalf("capability was rotated after an audit receipt was recorded: status=%d body=%s", response.Code, response.Body.String())
	}
	var capabilityRows, issuanceAuditRows int
	if err := db.QueryRow("SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=?", "deployment-test").Scan(&capabilityRows); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='maintenance.setup.initial_pki_crl_capability.issued'").Scan(&issuanceAuditRows); err != nil {
		t.Fatal(err)
	}
	if capabilityRows != 1 || issuanceAuditRows != 1 {
		t.Fatalf("started operation was changed: capability rows=%d issuance audits=%d", capabilityRows, issuanceAuditRows)
	}
}

func TestInitialSetupPKICRLAuditIsRestrictedReplaySafeAndCentral(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()
	operationID := "0123456789abcdef0123456789abcdef"
	token := issueInitialSetupCapability(t, server, handler, operationID)

	start := initialSetupCRLAuditEvent(operationID, "started", "started")
	first := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, start)
	if first.Code != http.StatusOK {
		t.Fatalf("start receipt status=%d: %s", first.Code, first.Body.String())
	}
	duplicate := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, start)
	if duplicate.Code != http.StatusOK || !strings.Contains(duplicate.Body.String(), "\"duplicate\":true") {
		t.Fatalf("exact start replay was not idempotent: %d %s", duplicate.Code, duplicate.Body.String())
	}

	changedTarget := start
	changedTarget.TargetHost = "other.example.test"
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, changedTarget); response.Code != http.StatusUnauthorized {
		t.Fatalf("cross-target audit receipt status=%d want=401", response.Code)
	}
	otherOperation := initialSetupCRLAuditEvent("fedcba9876543210fedcba9876543210", "started", "started")
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, otherOperation); response.Code != http.StatusUnauthorized {
		t.Fatalf("cross-operation audit receipt status=%d want=401", response.Code)
	}
	refresh := start
	refresh.Action = "crl.refresh"
	refresh.PriorCRLNumber = "1"
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, refresh); response.Code != http.StatusBadRequest {
		t.Fatalf("bootstrap capability authorized CRL refresh status=%d want=400", response.Code)
	}
	revocation := start
	revocation.Action = "certificate.revocation"
	revocation.Slot = "nats-server"
	revocation.SerialNumber = "ABCD1234"
	revocation.FingerprintSHA256 = strings.Repeat("a", 64)
	revocation.ReasonCode = 1
	revocation.PriorCRLNumber = "1"
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, revocation); response.Code != http.StatusBadRequest {
		t.Fatalf("bootstrap capability authorized certificate revocation status=%d want=400", response.Code)
	}

	result := initialSetupCRLAuditEvent(operationID, "result", "success")
	accepted := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, result)
	if accepted.Code != http.StatusOK {
		t.Fatalf("result receipt status=%d: %s", accepted.Code, accepted.Body.String())
	}
	duplicateResult := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, result)
	if duplicateResult.Code != http.StatusOK || !strings.Contains(duplicateResult.Body.String(), "\"duplicate\":true") {
		t.Fatalf("exact result replay was not idempotent: %d %s", duplicateResult.Code, duplicateResult.Body.String())
	}
	reconciled := initialSetupCRLAuditEvent(operationID, "reconciled", "success")
	if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, reconciled); response.Code != http.StatusConflict {
		t.Fatalf("completed capability accepted an extra phase status=%d want=409", response.Code)
	}
	// A successful initial-CRL bootstrap is terminal: even a fresh privileged
	// proof cannot mint another initial capability for this deployment.
	completedRetry := initialSetupRequestWithProof(t, server, operationID)
	if response := callInitialSetupCapability(handler, "127.0.0.1:50222", completedRetry); response.Code != http.StatusConflict {
		t.Fatalf("completed deployment accepted a replacement initial-CRL capability: status=%d", response.Code)
	}
	var receiptCount, auditCount int
	if err := db.QueryRow("SELECT count(*) FROM setup_pki_audit_receipts WHERE operation_id=?", operationID).Scan(&receiptCount); err != nil {
		t.Fatal(err)
	}
	if receiptCount != 2 {
		t.Fatalf("central PKI receipt rows=%d want=2", receiptCount)
	}
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type LIKE 'maintenance.setup.initial.pki.crl.initialization.%'").Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 2 {
		t.Fatalf("central audit log rows=%d want=2", auditCount)
	}
}

func TestInitialSetupPKICRLAuditAllowsReconciliationAfterUnknownResultOrLostResult(t *testing.T) {
	for _, resultOutcome := range []string{"unknown", "missing"} {
		t.Run(resultOutcome, func(t *testing.T) {
			server, handler, db := setupHandoffTestServer(t)
			defer db.Close()
			operationID := "0123456789abcdef0123456789abcdef"
			token := issueInitialSetupCapability(t, server, handler, operationID)
			start := initialSetupCRLAuditEvent(operationID, "started", "started")
			if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, start); response.Code != http.StatusOK {
				t.Fatalf("start receipt status=%d: %s", response.Code, response.Body.String())
			}
			if resultOutcome == "unknown" {
				unknown := initialSetupCRLAuditEvent(operationID, "result", "unknown")
				if response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, unknown); response.Code != http.StatusOK {
					t.Fatalf("unknown result receipt status=%d: %s", response.Code, response.Body.String())
				}
			}
			reconciled := initialSetupCRLAuditEvent(operationID, "reconciled", "success")
			response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, reconciled)
			if response.Code != http.StatusOK {
				t.Fatalf("reconciled receipt status=%d: %s", response.Code, response.Body.String())
			}
			var completed int
			if err := db.QueryRow("SELECT count(*) FROM setup_pki_bootstrap_crl_capabilities WHERE deployment_id=? AND completed_at IS NOT NULL", "deployment-test").Scan(&completed); err != nil {
				t.Fatal(err)
			}
			if completed != 1 {
				t.Fatalf("completed bootstrap capabilities=%d want=1", completed)
			}
		})
	}
}

func TestInitialSetupPKICRLAuditWriteFailureRollsBackReceipt(t *testing.T) {
	server, handler, db := setupHandoffTestServer(t)
	defer db.Close()
	token := issueInitialSetupCapability(t, server, handler, "0123456789abcdef0123456789abcdef")
	if _, err := db.Exec("CREATE TRIGGER fail_initial_setup_pki_audit BEFORE INSERT ON audit_log "+
		"WHEN NEW.event_type LIKE 'maintenance.setup.initial.pki.crl.initialization.%' "+
		"BEGIN SELECT RAISE(FAIL,'injected audit failure'); END"); err != nil {
		t.Fatal(err)
	}
	event := initialSetupCRLAuditEvent("0123456789abcdef0123456789abcdef", "started", "started")
	response := submitInitialSetupCRLAudit(handler, "127.0.0.1:50223", token, event)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("audit write failure status=%d want=500", response.Code)
	}
	var receipts int
	if err := db.QueryRow("SELECT count(*) FROM setup_pki_audit_receipts").Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 0 {
		t.Fatalf("receipt was committed despite audit failure: %d rows", receipts)
	}
}

