package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSetupInstructionSignerKeyIDValidation(t *testing.T) {
	for _, value := range []string{"a","master-signer-2026.12_1","A9"} {
		if !setupInstructionSignerKeyIDPattern.MatchString(value) { t.Errorf("rejected valid key ID %q",value) }
	}
	for _, value := range []string{"","../escape","/root/key","has space","-leading","under_score/start",strings.Repeat("a",65)} {
		if setupInstructionSignerKeyIDPattern.MatchString(value) { t.Errorf("accepted invalid key ID %q",value) }
	}
}

func TestSetupPKIHelperCommandAllowListsStdinSignerOperation(t *testing.T) {
	command,err:=setupPKIHelperCommand("ensure-instruction-signing-key-stdin",true)
	if err!=nil { t.Fatal(err) }
	if !strings.HasPrefix(command,"sudo -n ") || !strings.Contains(command,"euryphos-pki ensure-instruction-signing-key-stdin") {
		t.Fatalf("unexpected protected signer helper command %q",command)
	}
	if _,err:=setupPKIHelperCommand("ensure-instruction-signing-key --key-id attacker",true);err==nil {
		t.Fatal("accepted a dynamic shell command instead of the fixed stdin operation")
	}
}

func TestSetupHandoffNeverSerializesSignerOrAuditCapabilities(t *testing.T) {
	now:=time.Now().UTC()
	state:=setupHandoffState{
		DeploymentID:"deployment-test",MasterNodeID:"master-test",TargetHost:"master.example.test",
		HostKey:"SHA256:test",AuditExpiresAt:now,AuditToken:strings.Repeat("a",64),
		SignerExpiresAt:now,SignerToken:strings.Repeat("b",64),
	}
	encoded,err:=json.Marshal(state)
	if err!=nil { t.Fatal(err) }
	text:=string(encoded)
	if strings.Contains(text,state.AuditToken)||strings.Contains(text,state.SignerToken)||
		strings.Contains(text,"audit_token")||strings.Contains(text,"signer_token") {
		t.Fatalf("handoff status serialization exposed a capability: %s",text)
	}
	if !strings.Contains(text,"instruction_signer_expires_at") {
		t.Fatalf("handoff status omitted signer capability expiry: %s",text)
	}
}
