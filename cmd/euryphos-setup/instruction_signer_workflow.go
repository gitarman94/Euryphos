package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

var setupInstructionSignerKeyIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type setupInstructionSignerRequest struct {
	Action string `json:"action"`
	KeyID string `json:"key_id"`
	Reason string `json:"reason,omitempty"`
}

type setupInstructionSignerKeyReceipt struct {
	Status string `json:"status"`
	KeyID string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKeyBase64 string `json:"public_key_base64"`
	PublicKeySHA256 string `json:"public_key_sha256"`
}

type setupInstructionSignerLifecyclePayload struct {
	Action string `json:"action"`
	KeyID string `json:"key_id"`
	Algorithm string `json:"algorithm,omitempty"`
	PublicKeyBase64 string `json:"public_key_base64,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type setupInstructionSignerLifecycleResponse struct {
	Status string `json:"status"`
	KeyID string `json:"key_id"`
	KeyStatus string `json:"key_status,omitempty"`
}

func (a *setupApp) manageInstructionSigningKey(w http.ResponseWriter, r *http.Request) {
	var input setupInstructionSignerRequest
	if !decodeSetupJSON(w, r, &input) { return }
	input.Action = strings.TrimSpace(input.Action)
	input.KeyID = strings.TrimSpace(input.KeyID)
	input.Reason = strings.TrimSpace(input.Reason)
	if !setupInstructionSignerKeyIDPattern.MatchString(input.KeyID) {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error":"enter a valid signer key ID (1–64 letters, digits, dots, underscores or hyphens)"})
		return
	}
	if input.Action != "register" && input.Action != "activate" && input.Action != "revoke" {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error":"unsupported instruction signer action"})
		return
	}
	if len(input.Reason) > 256 {
		writeSetup(w, http.StatusBadRequest, apiResponse{"error":"revocation reason must be 256 characters or fewer"})
		return
	}

	client, useSudo, err := a.setupPKITarget()
	if err != nil {
		writeSetup(w, http.StatusConflict, apiResponse{"error":err.Error()})
		return
	}
	a.mu.Lock()
	target, handoff := a.target, a.handoff
	if a.installing || target == nil || target.client != client || !target.state.Connected ||
		handoff == nil || target.state.Host != handoff.TargetHost ||
		target.state.Fingerprint != handoff.HostKey ||
		handoff.SignerToken == "" || !handoff.SignerExpiresAt.After(time.Now().UTC()) {
		a.mu.Unlock()
		writeSetup(w, http.StatusConflict, apiResponse{"error":"pair Setup with Maintenance over the verified SSH host key and redeem a fresh handoff"})
		return
	}
	targetHost, hostKey, token := target.state.Host, target.state.Fingerprint, handoff.SignerToken
	a.mu.Unlock()

	payload := setupInstructionSignerLifecyclePayload{Action:input.Action,KeyID:input.KeyID,Reason:input.Reason}
	if input.Action != "revoke" {
		requestBody, err := json.Marshal(struct { KeyID string `json:"key_id"` }{KeyID:input.KeyID})
		if err != nil {
			writeSetup(w,http.StatusInternalServerError,apiResponse{"error":"could not prepare protected signer request"})
			return
		}
		output, err := runSetupPKIHelper(client,"ensure-instruction-signing-key-stdin",useSudo,requestBody,32<<10)
		if err != nil {
			writeSetup(w,http.StatusBadGateway,apiResponse{"error":"could not verify or prepare the protected Master instruction signer: "+err.Error()})
			return
		}
		var receipt setupInstructionSignerKeyReceipt
		decoder:=json.NewDecoder(bytes.NewReader(output))
		decoder.DisallowUnknownFields()
		if err:=decoder.Decode(&receipt);err!=nil||decoder.Decode(new(any))!=io.EOF {
			writeSetup(w,http.StatusBadGateway,apiResponse{"error":"Master returned an invalid public signer receipt"})
			return
		}
		publicKey,err:=base64.StdEncoding.DecodeString(receipt.PublicKeyBase64)
		if err!=nil||len(publicKey)!=2592||receipt.KeyID!=input.KeyID||receipt.Algorithm!="ML-DSA-87"||
			(receipt.Status!="created"&&receipt.Status!="existing") {
			writeSetup(w,http.StatusBadGateway,apiResponse{"error":"Master returned an invalid or mismatched ML-DSA-87 public signer"})
			return
		}
		fingerprint:=sha256.Sum256(publicKey)
		fingerprintText:=hex.EncodeToString(fingerprint[:])
		if !strings.EqualFold(fingerprintText,receipt.PublicKeySHA256) {
			writeSetup(w,http.StatusBadGateway,apiResponse{"error":"Master public signer fingerprint did not verify"})
			return
		}
		payload.Algorithm=receipt.Algorithm
		payload.PublicKeyBase64=receipt.PublicKeyBase64
		payload.FingerprintSHA256=fingerprintText
	}
	response,err:=postSetupInstructionSignerLifecycleOverSSH(client,token,payload)
	if err!=nil{
		writeSetup(w,http.StatusBadGateway,apiResponse{"error":err.Error()})
		return
	}
	a.appendLog(fmt.Sprintf("Instruction signing key %s for %s: %s.",input.Action,input.KeyID,response.Status))
	writeSetup(w,http.StatusOK,apiResponse{"status":response.Status,"key_id":response.KeyID,"key_status":response.KeyStatus,
		"target_host":targetHost,"host_key_fingerprint":hostKey})
}

func postSetupInstructionSignerLifecycleOverSSH(client *ssh.Client,token string,payload setupInstructionSignerLifecyclePayload)(setupInstructionSignerLifecycleResponse,error){
	if client==nil||!setupMaintenanceHandoffCodePattern.MatchString(token)||
		!setupInstructionSignerKeyIDPattern.MatchString(payload.KeyID)||
		(payload.Action!="register"&&payload.Action!="activate"&&payload.Action!="revoke"){
		return setupInstructionSignerLifecycleResponse{},errors.New("verified SSH session, scoped signer capability and valid lifecycle operation are required")
	}
	body,err:=json.Marshal(payload)
	if err!=nil{return setupInstructionSignerLifecycleResponse{},err}
	curl:="curl --silent --show-error --fail --noproxy \"*\" --cacert \"$trust_bundle\" --connect-to \"$connect_to\" --connect-timeout 3 --max-time 15 "+
		"--header \"Authorization: Bearer "+token+"\" --header \"Accept: application/json\" --header \"Content-Type: application/json\" "+
		"--data-binary @- \"https://$url_host:$https_port/api/v1/setup/instruction-signing-keys\""
	output,err:=remoteMasterHTTPSRequestOverSSH(client,remoteMasterHTTPSCommand(curl),body,64<<10)
	if err!=nil{return setupInstructionSignerLifecycleResponse{},fmt.Errorf("submit instruction signer lifecycle operation over verified HTTPS: %w",err)}
	var result setupInstructionSignerLifecycleResponse
	decoder:=json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&result);err!=nil||decoder.Decode(new(any))!=io.EOF||
		result.KeyID!=payload.KeyID||strings.TrimSpace(result.Status)==""{
		return setupInstructionSignerLifecycleResponse{},errors.New("Master returned an invalid instruction signer lifecycle response")
	}
	valid:=false
	switch payload.Action{
	case "register": valid=result.Status=="registered"||result.Status=="already_registered"
	case "activate": valid=result.Status=="active"||result.Status=="already_active"
	case "revoke": valid=result.Status=="revoked"||result.Status=="already_revoked"
	}
	if !valid{return setupInstructionSignerLifecycleResponse{},errors.New("Master returned an unexpected instruction signer lifecycle state")}
	return result,nil
}
