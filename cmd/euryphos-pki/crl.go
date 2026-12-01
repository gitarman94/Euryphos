//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"time"

	"crypto/x509"
	"github.com/gitarman94/euryphos/internal/pki"
)

type crlMutationRequest struct {
	SerialNumbers []string `json:"serial_numbers"`
	ReasonCode int `json:"reason_code"`
}

func runEnsureCRL(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki ensure-crl") }
	store, issuer, key, err := loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	now:=time.Now().UTC()
	existing, readErr:=store.ReadCertificateRevocationList()
	if readErr==nil {
		meta, err:=pki.InspectCertificateRevocationList(issuer,existing,now)
		if err!=nil { return fmt.Errorf("existing CRL is present but invalid; refusing replacement: %w",err) }
		return json.NewEncoder(os.Stdout).Encode(meta)
	}
	if !isPKIPathMissing(readErr) { return fmt.Errorf("inspect stored CRL: %w",readErr) }
	crl,err:=pki.CreateCertificateRevocationList(issuer,key,nil,big.NewInt(1),now.Add(-time.Minute),now.Add(7*24*time.Hour))
	if err!=nil { return err }
	if err:=store.StoreCertificateRevocationList(crl,now); err!=nil { return err }
	meta,err:=pki.InspectCertificateRevocationList(issuer,crl,now)
	if err!=nil { return err }
	return json.NewEncoder(os.Stdout).Encode(meta)
}

func runInspectCRL(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki inspect-crl") }
	store,issuer,key,err:=loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	crl,err:=store.ReadCertificateRevocationList()
	if err!=nil { return err }
	meta,err:=pki.InspectCertificateRevocationList(issuer,crl,time.Now().UTC())
	if err!=nil { return err }
	return json.NewEncoder(os.Stdout).Encode(meta)
}

func runRevokeCertificates(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki revoke-certificates < request.json") }
	var request crlMutationRequest
	if err:=decodeCRLMutationRequest(os.Stdin,&request); err!=nil { return err }
	if len(request.SerialNumbers)==0 || len(request.SerialNumbers)>pki.MaxCRLEntries {
		return errors.New("revocation request must contain between 1 and 4096 serial numbers")
	}
	if request.ReasonCode<0 || request.ReasonCode>10 || request.ReasonCode==7 {
		return errors.New("revocation reason code is invalid")
	}
	store,issuer,key,err:=loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	current,err:=store.ReadCertificateRevocationList()
	if err!=nil { return fmt.Errorf("initialize a current CRL before revoking certificates: %w",err) }
	now:=time.Now().UTC()
	meta,err:=pki.InspectCertificateRevocationList(issuer,current,now)
	if err!=nil { return fmt.Errorf("current CRL is invalid; refusing mutation: %w",err) }
	block,rest:=pem.Decode(current)
	if block==nil || block.Type!="X509 CRL" || len(bytes.TrimSpace(rest))!=0 { return errors.New("stored CRL PEM is malformed") }
	parsed,err:=x509.ParseRevocationList(block.Bytes)
	if err!=nil { return errors.New("stored CRL cannot be parsed") }
	entries:=make([]pki.RevokedCertificate,0,len(parsed.RevokedCertificateEntries)+len(request.SerialNumbers))
	seen:=make(map[string]struct{},len(parsed.RevokedCertificateEntries)+len(request.SerialNumbers))
	for _,entry:=range parsed.RevokedCertificateEntries {
		if entry.SerialNumber==nil || entry.SerialNumber.Sign()<=0 { return errors.New("stored CRL contains an invalid serial number") }
		key:=entry.SerialNumber.Text(16)
		if _,ok:=seen[key];ok { return errors.New("stored CRL contains duplicate serial numbers") }
		seen[key]=struct{}{}
		entries=append(entries,pki.RevokedCertificate{SerialNumber:new(big.Int).Set(entry.SerialNumber),RevocationTime:entry.RevocationTime,ReasonCode:entry.ReasonCode})
	}
	for _,raw:=range request.SerialNumbers {
		value:=strings.TrimSpace(raw)
		if value=="" || strings.HasPrefix(strings.ToLower(value),"0x") { return errors.New("certificate serial numbers must be non-empty hexadecimal without a 0x prefix") }
		serial,ok:=new(big.Int).SetString(value,16)
		if !ok || serial.Sign()<=0 || len(serial.Bytes())>20 { return fmt.Errorf("invalid certificate serial number %q",raw) }
		key:=serial.Text(16)
		if _,ok:=seen[key];ok { return fmt.Errorf("certificate serial %s is already present in the CRL",strings.ToUpper(key)) }
		seen[key]=struct{}{}
		entries=append(entries,pki.RevokedCertificate{SerialNumber:serial,RevocationTime:now,ReasonCode:request.ReasonCode})
	}
	if len(entries)>pki.MaxCRLEntries { return errors.New("updated CRL would exceed the entry limit") }
	number,ok:=new(big.Int).SetString(meta.Number,10)
	if !ok { return errors.New("stored CRL number is invalid") }
	number.Add(number,big.NewInt(1))
	if len(number.Bytes())>20 { return errors.New("CRL number space is exhausted") }
	candidate,err:=pki.CreateCertificateRevocationList(issuer,key,entries,number,now.Add(-time.Minute),now.Add(7*24*time.Hour))
	if err!=nil { return fmt.Errorf("create updated CRL: %w",err) }
	if err:=store.StoreCertificateRevocationList(candidate,now); err!=nil { return err }
	updated,err:=pki.InspectCertificateRevocationList(issuer,candidate,now)
	if err!=nil { return err }
	return json.NewEncoder(os.Stdout).Encode(updated)
}

func loadCRLIssuer() (*pki.ProtectedStore,[]byte,[]byte,error) {
	store,err:=systemStore()
	if err!=nil { return nil,nil,nil,err }
	chain,err:=store.ReadCAChain()
	if err!=nil { return nil,nil,nil,fmt.Errorf("read installed issuing chain: %w",err) }
	block,rest:=pem.Decode(chain)
	if block==nil || block.Type!="CERTIFICATE" { return nil,nil,nil,errors.New("installed CA chain does not begin with the issuing intermediate") }
	issuer,err:=x509.ParseCertificate(block.Bytes)
	if err!=nil { return nil,nil,nil,fmt.Errorf("parse issuing intermediate: %w",err) }
	// Validate the full installed intermediate/root chain and its target-held
	// key before permitting CRL signing or inspection.
	key,err:=store.ReadIntermediateKey()
	if err!=nil { return nil,nil,nil,fmt.Errorf("read protected issuing key: %w",err) }
	if _,_,err:=pki.ValidateIntermediateBundle(chain,key,time.Now().UTC()); err!=nil {
		zero(key)
		return nil,nil,nil,fmt.Errorf("validate installed issuing CA: %w",err)
	}
	_ = rest // the strict bundle parser above validates both certificates and trailing bytes.
	return store,pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:issuer.Raw}),key,nil
}

func decodeCRLMutationRequest(reader io.Reader,target *crlMutationRequest) error {
	payload,err:=io.ReadAll(io.LimitReader(reader,maxRequestBytes+1))
	if err!=nil { return err }
	if len(payload)==0 || len(payload)>maxRequestBytes { return errors.New("CRL mutation request is empty or exceeds the size limit") }
	decoder:=json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(target); err!=nil { return fmt.Errorf("decode CRL mutation request: %w",err) }
	var trailing any
	if err:=decoder.Decode(&trailing); err!=io.EOF { return errors.New("CRL mutation request contains trailing JSON data") }
	return nil
}
