package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type setupPKIAuditTestCapability struct {
	Token string
	InventoryToken string
	ManifestPath string
	Handler http.Handler
	DB *sql.DB
}

func newSetupPKIAuditTestCapability(t *testing.T) setupPKIAuditTestCapability {
	t.Helper()
	server, handler, db := setupHandoffTestServer(t)
	issueBody := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/setup-handoff",
		"handoff-admin-test", "{}", http.StatusCreated)
	var issue map[string]any
	if err := json.Unmarshal(issueBody, &issue); err != nil { t.Fatal(err) }
	code, _ := issue["code"].(string)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
	request.RemoteAddr = "127.0.0.1:50222"
	request.Header.Set("Authorization", "Bearer "+code)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("redeem status=%d body=%s", response.Code, response.Body.String()) }
	var redeemed map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &redeemed); err != nil { t.Fatal(err) }
	token, _ := redeemed["audit_token"].(string)
	inventoryToken, _ := redeemed["inventory_token"].(string)
	if !maintenanceSetupHandoffCodePattern.MatchString(token) { t.Fatal("redemption did not issue a valid scoped audit capability") }
	if !maintenanceSetupHandoffCodePattern.MatchString(inventoryToken) || inventoryToken == token { t.Fatal("redemption did not issue a separate read-only inventory capability") }
	var storedCapabilityHash string
	if err:=db.QueryRow("SELECT token_hash FROM setup_pki_audit_capabilities").Scan(&storedCapabilityHash); err!=nil { t.Fatal(err) }
	if storedCapabilityHash!=hash(token) || storedCapabilityHash==token { t.Fatal("raw Setup audit capability must never be stored") }
	var inventoryCapabilityHash string
	if err:=db.QueryRow("SELECT token_hash FROM setup_pki_inventory_capabilities").Scan(&inventoryCapabilityHash); err!=nil { t.Fatal(err) }
	if inventoryCapabilityHash != hash(inventoryToken) || inventoryCapabilityHash == inventoryToken || inventoryCapabilityHash == storedCapabilityHash { t.Fatal("read-only inventory capability must be hashed separately from the audit-write capability") }
	return setupPKIAuditTestCapability{Token:token,InventoryToken:inventoryToken,ManifestPath:server.deploymentManifestPath,Handler:handler,DB:db}
}

func newTestMaintenancePKIAuditEvent(operationID, phase, outcome string) maintenancePKIAuditEvent {
	event := maintenancePKIAuditEvent{
		OperationID:operationID, Phase:phase, Action:"certificate.revocation",
		TargetHost:"master.example.test", HostKeyFingerprint:"SHA256:verified-host-key",
		Slot:"nats-server", SerialNumber:"ABCD1234",
		FingerprintSHA256:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ReasonCode:1, PriorCRLNumber:"8", OccurredAt:time.Now().UTC().Format(time.RFC3339Nano), Outcome:outcome,
	}
	if outcome=="success" { event.ResultCRLNumber="9" }
	event.EventID=maintenancePKIAuditEventID(operationID,phase)
	return event
}

func submitTestMaintenancePKIAudit(handler http.Handler, token string, event maintenancePKIAuditEvent) *httptest.ResponseRecorder {
	body,_:=json.Marshal(event)
	request:=httptest.NewRequest(http.MethodPost,"/api/v1/setup/pki-audit/receipt",strings.NewReader(string(body)))
	request.RemoteAddr="127.0.0.1:50223"
	request.Header.Set("Authorization","Bearer "+token)
	request.Header.Set("Content-Type","application/json")
	response:=httptest.NewRecorder()
	handler.ServeHTTP(response,request)
	return response
}

func TestMaintenancePKIAuditRequiresLoopbackAndScopedCapability(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t); defer capability.DB.Close()
	event:=newTestMaintenancePKIAuditEvent("0123456789abcdef0123456789abcdef","started","started")
	body,_:=json.Marshal(event)
	for _,tc:=range []struct{name,remote,token string;want int}{
		{"public address","192.0.2.15:5000",capability.Token,http.StatusForbidden},
		{"missing credential","127.0.0.1:5000","",http.StatusUnauthorized},
		{"wrong credential","127.0.0.1:5000",strings.Repeat("0",64),http.StatusUnauthorized},
	} {
		t.Run(tc.name,func(t *testing.T){
			request:=httptest.NewRequest(http.MethodPost,"/api/v1/setup/pki-audit/receipt",strings.NewReader(string(body)))
			request.RemoteAddr=tc.remote
			if tc.token!="" { request.Header.Set("Authorization","Bearer "+tc.token) }
			response:=httptest.NewRecorder()
			capability.Handler.ServeHTTP(response,request)
			if response.Code!=tc.want { t.Fatalf("status=%d want=%d body=%s",response.Code,tc.want,response.Body.String()) }
		})
	}
}

func TestMaintenancePKIAuditIsReplaySafeCorrelatedAndMinimal(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t); defer capability.DB.Close()
	operationID:="0123456789abcdef0123456789abcdef"
	started:=newTestMaintenancePKIAuditEvent(operationID,"started","started")
	first:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,started)
	if first.Code!=http.StatusOK { t.Fatalf("start receipt status=%d: %s",first.Code,first.Body.String()) }
	duplicate:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,started)
	if duplicate.Code!=http.StatusOK || !strings.Contains(duplicate.Body.String(),"\"duplicate\":true") {
		t.Fatalf("exact retry was not idempotently accepted: %d %s",duplicate.Code,duplicate.Body.String())
	}
	changed:=started; changed.TargetHost="other.example.test"
	conflict:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,changed)
	if conflict.Code!=http.StatusConflict { t.Fatalf("changed replay status=%d want=409",conflict.Code) }
	unlinked:=newTestMaintenancePKIAuditEvent("fedcba9876543210fedcba9876543210","result","success")
	if response:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,unlinked); response.Code!=http.StatusConflict {
		t.Fatalf("result without start status=%d want=409",response.Code)
	}
	result:=newTestMaintenancePKIAuditEvent(operationID,"result","success")
	accepted:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,result)
	if accepted.Code!=http.StatusOK { t.Fatalf("result receipt status=%d: %s",accepted.Code,accepted.Body.String()) }
	duplicateResult:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,result)
	if duplicateResult.Code!=http.StatusOK || !strings.Contains(duplicateResult.Body.String(),"\"duplicate\":true") {
		t.Fatalf("exact result retry was not idempotently accepted: %d %s",duplicateResult.Code,duplicateResult.Body.String())
	}
	var count int
	if err:=capability.DB.QueryRow("SELECT count(*) FROM setup_pki_audit_receipts").Scan(&count); err!=nil { t.Fatal(err) }
	if count!=2 { t.Fatalf("receipt row count=%d want=2",count) }
	if err:=capability.DB.QueryRow("SELECT count(*) FROM audit_log WHERE event_type LIKE 'maintenance.setup.pki.%'").Scan(&count); err!=nil { t.Fatal(err) }
	if count!=2 { t.Fatalf("audit log row count=%d want=2",count) }
	maintenanceBody:=performRequest(t,capability.Handler,http.MethodGet,"/api/v1/audit?scope=maintenance&page=1&page_size=50","handoff-admin-test","",http.StatusOK)
	if !strings.Contains(string(maintenanceBody),"maintenance.setup.pki.certificate_revocation.started") ||
		!strings.Contains(string(maintenanceBody),"maintenance.setup.pki.certificate_revocation.result") {
		t.Fatalf("Setup PKI audit events were not visible in the Maintenance audit scope: %s",maintenanceBody)
	}
	rows,err:=capability.DB.Query("SELECT details_json FROM audit_log WHERE event_type LIKE 'maintenance.setup.pki.%'")
	if err!=nil { t.Fatal(err) }
	defer rows.Close()
	for rows.Next() {
		var details string
		if err:=rows.Scan(&details); err!=nil { t.Fatal(err) }
		for _,forbidden:=range []string{"private_key","pem_bytes","password","audit_token",capability.Token} {
			if strings.Contains(strings.ToLower(details),strings.ToLower(forbidden)) { t.Fatalf("secret field %q found in central audit details",forbidden) }
		}
	}
	if err:=rows.Err(); err!=nil { t.Fatal(err) }
}

func TestMaintenancePKIAuditCapabilityExpires(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t); defer capability.DB.Close()
	expired:=time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _,err:=capability.DB.Exec("UPDATE setup_pki_audit_capabilities SET expires_at=? WHERE token_hash=?",expired,hash(capability.Token)); err!=nil { t.Fatal(err) }
	event:=newTestMaintenancePKIAuditEvent("0123456789abcdef0123456789abcdef","started","started")
	response:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,event)
	if response.Code!=http.StatusUnauthorized { t.Fatalf("expired capability status=%d want=401",response.Code) }
}

func TestMaintenancePKIAuditWriteFailureRollsBackReceipt(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t); defer capability.DB.Close()
	if _,err:=capability.DB.Exec(`CREATE TRIGGER fail_setup_pki_audit BEFORE INSERT ON audit_log
	WHEN NEW.event_type LIKE 'maintenance.setup.pki.%'
	BEGIN SELECT RAISE(FAIL,'injected audit failure'); END`); err!=nil { t.Fatal(err) }
	event:=newTestMaintenancePKIAuditEvent("0123456789abcdef0123456789abcdef","started","started")
	response:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,event)
	if response.Code!=http.StatusInternalServerError { t.Fatalf("audit failure status=%d want=500",response.Code) }
	var count int
	if err:=capability.DB.QueryRow("SELECT count(*) FROM setup_pki_audit_receipts").Scan(&count); err!=nil { t.Fatal(err) }
	if count!=0 { t.Fatalf("receipt committed despite audit failure: %d rows",count) }
}

func TestMaintenancePKIAuditRejectsCrossDeploymentAndWritesAtomically(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t); defer capability.DB.Close()
	otherManifest:=`{"schema_version":1,"deployment_id":"other-deployment","master_node_id":"master-test","nodes":[{"id":"master-test","hostname":"master.example.test"}]}`
	if err:=os.WriteFile(capability.ManifestPath,[]byte(otherManifest),0600); err!=nil { t.Fatal(err) }
	event:=newTestMaintenancePKIAuditEvent("0123456789abcdef0123456789abcdef","started","started")
	response:=submitTestMaintenancePKIAudit(capability.Handler,capability.Token,event)
	if response.Code!=http.StatusConflict { t.Fatalf("cross-deployment receipt status=%d want=409",response.Code) }
}

func TestMaintenancePKIAuditAcceptsRetiredEndpointCertificateSlot(t *testing.T) {
	event:=newTestMaintenancePKIAuditEvent("0123456789abcdef0123456789abcdef","started","started")
	event.Slot="endpoint-device"
	if err:=validateMaintenancePKIAuditEvent(event); err!=nil { t.Fatalf("retired endpoint audit event rejected: %v",err) }
}
