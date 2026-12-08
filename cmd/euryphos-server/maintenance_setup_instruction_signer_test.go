package main

import (
	"crypto/mldsa"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func issueSetupSignerCapabilityForTest(t *testing.T) (*Server, http.Handler, *sql.DB, string, string) {
	t.Helper()
	server, handler, db := setupHandoffTestServer(t)
	body := performRequest(t, handler, http.MethodPost, "/api/v1/maintenance/setup-handoff", "handoff-admin-test", "{}", http.StatusCreated)
	var issued map[string]any
	if err := json.Unmarshal(body, &issued); err != nil { t.Fatal(err) }
	code, _ := issued["code"].(string)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/handoff/redeem", nil)
	request.RemoteAddr = "127.0.0.1:50123"
	request.Header.Set("Authorization", "Bearer "+code)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("redeem status=%d body=%s", response.Code, response.Body.String()) }
	var redeemed map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &redeemed); err != nil { t.Fatal(err) }
	token, _ := redeemed["instruction_signer_token"].(string)
	auditToken, _ := redeemed["audit_token"].(string)
	if !maintenanceSetupHandoffCodePattern.MatchString(token) || token == auditToken {
		t.Fatal("redemption did not issue a distinct scoped signer capability")
	}
	var storedHash string
	if err := db.QueryRow("SELECT token_hash FROM setup_instruction_signer_capabilities").Scan(&storedHash); err != nil { t.Fatal(err) }
	if storedHash != hash(token) || storedHash == token { t.Fatal("signer capability must be stored only as a hash") }
	var expiresText string
	if err := db.QueryRow("SELECT expires_at FROM setup_instruction_signer_capabilities").Scan(&expiresText); err != nil { t.Fatal(err) }
	expires, err := time.Parse(time.RFC3339Nano, expiresText)
	if err != nil || !expires.After(time.Now().UTC()) || time.Until(expires) > maintenanceSetupSignerCapabilityTTL {
		t.Fatalf("invalid signer capability expiry %q", expiresText)
	}
	return server, handler, db, token, auditToken
}

func performSetupSignerLifecycleForTest(t *testing.T, handler http.Handler, token string, payload any, remote string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil { t.Fatal(err) }
	request := httptest.NewRequest(http.MethodPost, "/api/v1/setup/instruction-signing-keys", strings.NewReader(string(body)))
	request.RemoteAddr = remote
	if token != "" { request.Header.Set("Authorization", "Bearer "+token) }
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestSetupInstructionSignerCapabilityIsSeparateLoopbackBoundAndShortLived(t *testing.T) {
	_, handler, db, token, auditToken := issueSetupSignerCapabilityForTest(t)
	defer db.Close()
	payload := setupInstructionSigningKeyLifecycleRequest{Action:"revoke",KeyID:"missing-key"}
	if response:=performSetupSignerLifecycleForTest(t,handler,token,payload,"192.0.2.10:5000"); response.Code!=http.StatusForbidden {
		t.Fatalf("non-loopback signer call status=%d",response.Code)
	}
	if response:=performSetupSignerLifecycleForTest(t,handler,auditToken,payload,"127.0.0.1:50123"); response.Code!=http.StatusUnauthorized {
		t.Fatalf("audit capability authorized signer lifecycle: status=%d body=%s",response.Code,response.Body.String())
	}
	if response:=performSetupSignerLifecycleForTest(t,handler,"",payload,"127.0.0.1:50123"); response.Code!=http.StatusUnauthorized {
		t.Fatalf("missing signer capability status=%d",response.Code)
	}
	if _,err:=db.Exec("UPDATE setup_instruction_signer_capabilities SET expires_at=?",time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano));err!=nil{t.Fatal(err)}
	if response:=performSetupSignerLifecycleForTest(t,handler,token,payload,"127.0.0.1:50123");response.Code!=http.StatusUnauthorized{
		t.Fatalf("expired signer capability status=%d body=%s",response.Code,response.Body.String())
	}
}

func TestSetupInstructionSignerLifecycleRegistersActivatesRotatesAndRevokes(t *testing.T) {
	server, handler, db, token, _ := issueSetupSignerCapabilityForTest(t)
	defer db.Close()

	first, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil { t.Fatal(err) }
	registration := instructionSigningRegistrationForTest(t,"setup-key-2026-01",first.PublicKey().Bytes())
	var material registerInstructionSigningKeyRequest
	if err:=json.Unmarshal([]byte(registration),&material);err!=nil{t.Fatal(err)}
	request:=setupInstructionSigningKeyLifecycleRequest{
		Action:"register",KeyID:material.KeyID,Algorithm:material.Algorithm,
		PublicKeyBase64:material.PublicKeyBase64,FingerprintSHA256:material.FingerprintSHA256,
	}
	registered:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if registered.Code!=http.StatusCreated||decodeInstructionSigningResponseStatus(t,registered)!="registered"{
		t.Fatalf("register status=%d body=%s",registered.Code,registered.Body.String())
	}
	duplicate:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if duplicate.Code!=http.StatusOK||decodeInstructionSigningResponseStatus(t,duplicate)!="already_registered"{
		t.Fatalf("duplicate register status=%d body=%s",duplicate.Code,duplicate.Body.String())
	}
	request.Action="activate"
	activated:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if activated.Code!=http.StatusOK||decodeInstructionSigningResponseStatus(t,activated)!="active"{
		t.Fatalf("activate status=%d body=%s",activated.Code,activated.Body.String())
	}

	second, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil { t.Fatal(err) }
	secondJSON:=instructionSigningRegistrationForTest(t,"setup-key-2026-02",second.PublicKey().Bytes())
	var secondMaterial registerInstructionSigningKeyRequest
	if err:=json.Unmarshal([]byte(secondJSON),&secondMaterial);err!=nil{t.Fatal(err)}
	request=setupInstructionSigningKeyLifecycleRequest{
		Action:"register",KeyID:secondMaterial.KeyID,Algorithm:secondMaterial.Algorithm,
		PublicKeyBase64:secondMaterial.PublicKeyBase64,FingerprintSHA256:secondMaterial.FingerprintSHA256,
	}
	registered=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if registered.Code!=http.StatusCreated{t.Fatalf("second register status=%d body=%s",registered.Code,registered.Body.String())}
	request.Action="activate"
	activated=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if activated.Code!=http.StatusOK||decodeInstructionSigningResponseStatus(t,activated)!="active"{
		t.Fatalf("rotation activate status=%d body=%s",activated.Code,activated.Body.String())
	}
	var oldStatus,newStatus string
	if err:=db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id=?",material.KeyID).Scan(&oldStatus);err!=nil{t.Fatal(err)}
	if err:=db.QueryRow("SELECT status FROM instruction_signing_keys WHERE key_id=?",secondMaterial.KeyID).Scan(&newStatus);err!=nil{t.Fatal(err)}
	if oldStatus!="retiring"||newStatus!="active"{t.Fatalf("rotation states old=%s new=%s",oldStatus,newStatus)}

	request=setupInstructionSigningKeyLifecycleRequest{Action:"revoke",KeyID:material.KeyID,Reason:"rotation complete"}
	revoked:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if revoked.Code!=http.StatusOK||decodeInstructionSigningResponseStatus(t,revoked)!="revoked"{
		t.Fatalf("revoke status=%d body=%s",revoked.Code,revoked.Body.String())
	}
	request.Action="activate"
	request.Algorithm=material.Algorithm
	request.PublicKeyBase64=material.PublicKeyBase64
	request.FingerprintSHA256=material.FingerprintSHA256
	rejected:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if rejected.Code!=http.StatusConflict{t.Fatalf("revoked key reactivation status=%d body=%s",rejected.Code,rejected.Body.String())}

	var registeredEvents,activatedEvents,revokedEvents int
	for _,item:=range []struct{event string;count *int}{
		{"security.instruction_signing_key.registered",&registeredEvents},
		{"security.instruction_signing_key.activated",&activatedEvents},
		{"security.instruction_signing_key.revoked",&revokedEvents},
	}{
		if err:=db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type=?",item.event).Scan(item.count);err!=nil{t.Fatal(err)}
	}
	if registeredEvents!=2||activatedEvents!=2||revokedEvents!=1{
		t.Fatalf("audit counts register=%d activate=%d revoke=%d",registeredEvents,activatedEvents,revokedEvents)
	}
	var actorID, expectedActor string
	if err:=db.QueryRow("SELECT actor_id FROM audit_log WHERE event_type='security.instruction_signing_key.registered' ORDER BY id LIMIT 1").Scan(&actorID);err!=nil{t.Fatal(err)}
	if err:=db.QueryRow("SELECT created_by FROM setup_handoffs").Scan(&expectedActor);err!=nil{t.Fatal(err)}
	if actorID==""||actorID!=expectedActor{t.Fatalf("Setup signer audit actor=%q; handoff owner=%q",actorID,expectedActor)}
	_ = server
}

func TestSetupInstructionSignerActivationRejectsDifferentTargetPrivateKey(t *testing.T) {
	_,handler,db,token,_:=issueSetupSignerCapabilityForTest(t);defer db.Close()
	first,err:=mldsa.GenerateKey(mldsa.MLDSA87());if err!=nil{t.Fatal(err)}
	registration:=instructionSigningRegistrationForTest(t,"setup-key-mismatch",first.PublicKey().Bytes())
	var material registerInstructionSigningKeyRequest
	if err:=json.Unmarshal([]byte(registration),&material);err!=nil{t.Fatal(err)}
	request:=setupInstructionSigningKeyLifecycleRequest{Action:"register",KeyID:material.KeyID,Algorithm:material.Algorithm,PublicKeyBase64:material.PublicKeyBase64,FingerprintSHA256:material.FingerprintSHA256}
	if response:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123");response.Code!=http.StatusCreated{t.Fatalf("register status=%d body=%s",response.Code,response.Body.String())}
	other,err:=mldsa.GenerateKey(mldsa.MLDSA87());if err!=nil{t.Fatal(err)}
	otherJSON:=instructionSigningRegistrationForTest(t,material.KeyID,other.PublicKey().Bytes())
	var otherMaterial registerInstructionSigningKeyRequest
	if err:=json.Unmarshal([]byte(otherJSON),&otherMaterial);err!=nil{t.Fatal(err)}
	request.Action="activate"
	request.PublicKeyBase64=otherMaterial.PublicKeyBase64
	request.FingerprintSHA256=otherMaterial.FingerprintSHA256
	response:=performSetupSignerLifecycleForTest(t,handler,token,request,"127.0.0.1:50123")
	if response.Code!=http.StatusConflict{t.Fatalf("mismatched target signer activation status=%d body=%s",response.Code,response.Body.String())}
}
