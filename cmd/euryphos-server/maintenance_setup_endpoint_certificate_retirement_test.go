package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func requestSetupEndpointRotationEvidence(handler http.Handler, token, remote string, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost,
		"/api/v1/setup/device-certificate-rotation/retirement-evidence", bytes.NewReader(body))
	request.RemoteAddr = remote
	if token != "" { request.Header.Set("Authorization", "Bearer "+token) }
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestSetupEndpointRotationEvidenceRequiresLoopbackAndScopedCapability(t *testing.T) {
	capability := newSetupPKIAuditTestCapability(t)
	defer capability.DB.Close()
	body, _ := json.Marshal(setupEndpointCertificateRetirementRequest{
		DeviceID: "11111111-1111-4111-8111-111111111111",
		RotationID: "22222222-2222-4222-8222-222222222222",
	})
	for _, test := range []struct{name, remote, token string; want int}{
		{name:"public address",remote:"192.0.2.1:5000",token:capability.Token,want:http.StatusForbidden},
		{name:"missing token",remote:"127.0.0.1:5000",want:http.StatusUnauthorized},
		{name:"invalid token",remote:"127.0.0.1:5000",token:strings.Repeat("0",64),want:http.StatusUnauthorized},
	} {
		t.Run(test.name,func(t *testing.T) {
			response:=requestSetupEndpointRotationEvidence(capability.Handler,test.token,test.remote,body)
			if response.Code!=test.want { t.Fatalf("status=%d want=%d body=%s",response.Code,test.want,response.Body.String()) }
		})
	}
}

func TestSetupEndpointRotationEvidenceReturnsOnlyFinalizedPreviousIdentity(t *testing.T) {
	capability := newSetupPKIAuditTestCapability(t)
	defer capability.DB.Close()
	deviceID := "11111111-1111-4111-8111-111111111111"
	rotationID := "22222222-2222-4222-8222-222222222222"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	deadline := time.Now().UTC().Add(30*time.Minute).Format(time.RFC3339Nano)
	_,err:=capability.DB.Exec("INSERT INTO devices(id,hostname,status) VALUES(?,?,?)",deviceID,"test-agent","approved")
	if err!=nil { t.Fatal(err) }
	_,err=capability.DB.Exec(`INSERT INTO device_certificate_rotations(
		id,device_id,csr_sha256,certificate_chain_pem,fingerprint_sha256,serial_number,
		previous_fingerprint_sha256,issued_at,expires_at,status,staged_at,activated_at,
		previous_certificate_chain_pem,previous_serial_number,previous_issued_at,
		previous_expires_at,rollback_deadline,finalized_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		rotationID,deviceID,"csr","replacement-chain","bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","BB22",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",now,deadline,
		"activated",now,now,"previous-public-chain","AA11",now,deadline,deadline,now)
	if err!=nil { t.Fatal(err) }
	body,_:=json.Marshal(setupEndpointCertificateRetirementRequest{DeviceID:deviceID,RotationID:rotationID})
	response:=requestSetupEndpointRotationEvidence(capability.Handler,capability.Token,"127.0.0.1:5000",body)
	if response.Code!=http.StatusOK { t.Fatalf("status=%d body=%s",response.Code,response.Body.String()) }
	var evidence setupEndpointCertificateRetirementEvidence
	if err:=json.Unmarshal(response.Body.Bytes(),&evidence);err!=nil { t.Fatal(err) }
	if evidence.Status!="eligible" || evidence.DeviceID!=deviceID || evidence.RotationID!=rotationID ||
		evidence.PreviousCertificatePEM!="previous-public-chain" || evidence.PreviousSerialNumber!="AA11" ||
		evidence.PreviousFingerprint!="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" ||
		evidence.ReplacementFingerprint!="bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("unexpected retirement evidence: %+v",evidence)
	}
	if strings.Contains(response.Body.String(),"private_key") { t.Fatal("response must not expose private key material") }
}

func TestSetupEndpointRotationEvidenceRejectsUnfinalizedOrRolledBackRotation(t *testing.T) {
	capability:=newSetupPKIAuditTestCapability(t)
	defer capability.DB.Close()
	deviceID:="11111111-1111-4111-8111-111111111111"
	rotationID:="22222222-2222-4222-8222-222222222222"
	now:=time.Now().UTC().Format(time.RFC3339Nano)
	deadline:=time.Now().UTC().Add(30*time.Minute).Format(time.RFC3339Nano)
	if _,err:=capability.DB.Exec("INSERT INTO devices(id,status) VALUES(?,?)",deviceID,"approved");err!=nil { t.Fatal(err) }
	_,err:=capability.DB.Exec(`INSERT INTO device_certificate_rotations(
		id,device_id,csr_sha256,certificate_chain_pem,fingerprint_sha256,serial_number,
		previous_fingerprint_sha256,issued_at,expires_at,status,staged_at,activated_at,
		previous_certificate_chain_pem,previous_serial_number,previous_issued_at,
		previous_expires_at,rollback_deadline,finalized_at,rolled_back_at
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		rotationID,deviceID,"csr","replacement","bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","BB22",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",now,deadline,
		"activated",now,now,"previous-chain","AA11",now,deadline,deadline,nil,now)
	if err!=nil { t.Fatal(err) }
	body,_:=json.Marshal(setupEndpointCertificateRetirementRequest{DeviceID:deviceID,RotationID:rotationID})
	response:=requestSetupEndpointRotationEvidence(capability.Handler,capability.Token,"127.0.0.1:5000",body)
	if response.Code!=http.StatusNotFound { t.Fatalf("rolled-back rotation status=%d want=404 body=%s",response.Code,response.Body.String()) }
}
