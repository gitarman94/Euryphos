//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type pkiInventoryCertificate struct {
	Slot string `json:"slot"`
	Status string `json:"status"`
	RevocationStatus string `json:"revocation_status,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	SerialNumber string `json:"serial_number,omitempty"`
	Subject string `json:"subject,omitempty"`
	Issuer string `json:"issuer,omitempty"`
	NotBefore time.Time `json:"not_before,omitempty"`
	NotAfter time.Time `json:"not_after,omitempty"`
	DNSNames []string `json:"dns_names,omitempty"`
	IPAddresses []string `json:"ip_addresses,omitempty"`
	URISANs []string `json:"uri_sans,omitempty"`
}

type pkiInventoryResult struct {
	GeneratedAt time.Time `json:"generated_at"`
	CRLStatus string `json:"crl_status"`
	CRLIssuer string `json:"crl_issuer,omitempty"`
	CRLNumber string `json:"crl_number,omitempty"`
	CRLNextUpdate time.Time `json:"crl_next_update,omitempty"`
	CRLRevokedCount int `json:"crl_revoked_count,omitempty"`
	CRLSHA256 string `json:"crl_sha256,omitempty"`
	Certificates []pkiInventoryCertificate `json:"certificates"`
	PrivateKeysExposed bool `json:"private_keys_exposed"`
}

type revokeIdentityRequest struct {
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	CertificateChainPEM []byte `json:"certificate_chain_pem,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	ExpectedCRLNumber string `json:"expected_crl_number"`
	ReasonCode int `json:"reason_code"`
}

type revokeIdentityResult struct {
	Status string `json:"status"`
	Slot string `json:"slot"`
	DeviceID string `json:"device_id,omitempty"`
	RotationID string `json:"rotation_id,omitempty"`
	SerialNumber string `json:"serial_number"`
	FingerprintSHA256 string `json:"fingerprint_sha256"`
	CRLNumber string `json:"crl_number"`
	RevokedCount int `json:"revoked_count"`
	NextUpdate time.Time `json:"next_update"`
}

type pkiCertificateSlot struct {
	name string
	identity pki.Identity
	browser bool
}

// pkiCertificateSlots returns the certificate slots available in the protected PKI store.
func pkiCertificateSlots() []pkiCertificateSlot {
	return []pkiCertificateSlot{
		{name:"master-browser",browser:true},
		{name:"master-nats-client",identity:pki.Identity{Purpose:pki.PurposeInternalServiceClient,Service:"master",DeploymentID:"inventory",NodeID:"inventory"}},
		{name:"nats-server",identity:pki.Identity{Purpose:pki.PurposeInternalServiceServer,Service:"nats",DeploymentID:"inventory",NodeID:"inventory",DNSNames:[]string{"inventory.invalid"}}},
		{name:"nats-cluster-client",identity:pki.Identity{Purpose:pki.PurposeInternalServiceClient,Service:"nats",DeploymentID:"inventory",NodeID:"inventory"}},
	}
}

// readPKICertificateSlot reads a certificate chain from a protected PKI slot.
func readPKICertificateSlot(store *pki.ProtectedStore, slot pkiCertificateSlot) ([]byte,error) {
	if slot.browser { return store.ReadMasterCertificate() }
	return store.ReadIdentityCertificate(slot.identity)
}

// runInspectPKIInventory runs the protected PKI inventory command.
func runInspectPKIInventory(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki inspect-pki-inventory") }
	store,err:=systemStore()
	if err!=nil { return err }
	result,err:=inspectPKIInventory(store,time.Now().UTC())
	if err!=nil { return err }
	return json.NewEncoder(os.Stdout).Encode(result)
}

// inspectPKIInventory collects validated certificate metadata from the protected store.
func inspectPKIInventory(store *pki.ProtectedStore, now time.Time) (pkiInventoryResult,error) {
	result:=pkiInventoryResult{GeneratedAt:now.UTC(),CRLStatus:"not_initialized",Certificates:make([]pkiInventoryCertificate,0,4),PrivateKeysExposed:false}
	if store==nil || now.IsZero() { return result,errors.New("protected PKI store and inventory time are required") }
	chain,chainErr:=store.ReadCAChain()
	var issuerPEM []byte
	var crlPEM []byte
	if chainErr==nil {
		block,_:=pem.Decode(chain)
		if block==nil || block.Type!="CERTIFICATE" { result.CRLStatus="invalid" } else if issuer,parseErr:=x509.ParseCertificate(block.Bytes); parseErr!=nil {
			result.CRLStatus="invalid"
		} else { issuerPEM=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:issuer.Raw}) }
	} else if !isPKIPathMissing(chainErr) {
		result.CRLStatus="unavailable"
	}
	if len(issuerPEM)>0 {
		crl,readErr:=store.ReadCertificateRevocationList()
		if readErr==nil {
			crlPEM=crl
			meta,inspectErr:=pki.InspectCertificateRevocationListForUpdate(issuerPEM,crl,now)
			if inspectErr!=nil { result.CRLStatus="invalid" } else {
				result.CRLStatus="current"
				if !meta.NextUpdate.After(now) { result.CRLStatus="stale" }
				result.CRLIssuer=meta.Issuer
				result.CRLNumber=meta.Number
				result.CRLNextUpdate=meta.NextUpdate
				result.CRLRevokedCount=meta.RevokedCount
				digest := sha256.Sum256(crl)
				result.CRLSHA256 = hex.EncodeToString(digest[:])
			}
		} else if !isPKIPathMissing(readErr) { result.CRLStatus="invalid" }
	}
	for _,slot:=range pkiCertificateSlots() {
		item:=pkiInventoryCertificate{Slot:slot.name,Status:"not_installed"}
		certPEM,err:=readPKICertificateSlot(store,slot)
		if err!=nil {
			if !isPKIPathMissing(err) { item.Status="unavailable" }
			result.Certificates=append(result.Certificates,item)
			continue
		}
		chainCerts,parseErr:=parsePEMCertificateChain(certPEM)
		if parseErr!=nil || len(chainCerts)==0 {
			item.Status="malformed"
			result.Certificates=append(result.Certificates,item)
			continue
		}
		cert:=chainCerts[0]
		digest:=sha256.Sum256(cert.Raw)
		item.Status="installed"
		item.RevocationStatus="unavailable"
		if len(issuerPEM)>0 && len(crlPEM)>0 && len(chainCerts)>1 {
			issuerBlock,_:=pem.Decode(issuerPEM)
			if issuerBlock!=nil {
				installedIssuer,issuerErr:=x509.ParseCertificate(issuerBlock.Bytes)
				if issuerErr==nil && bytes.Equal(chainCerts[1].Raw,installedIssuer.Raw) {
					leafPEM:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:cert.Raw})
					if _,revocationErr:=pki.ValidateCertificateRevocation(leafPEM,issuerPEM,crlPEM,now); revocationErr==nil {
						item.RevocationStatus="not_revoked"
					} else if strings.Contains(revocationErr.Error(),"revoked") {
						item.RevocationStatus="revoked"
					} else {
						item.RevocationStatus="invalid"
					}
				} else {
					item.RevocationStatus="not_applicable"
				}
			}
		} else if len(issuerPEM)>0 && len(crlPEM)==0 {
			item.RevocationStatus="unavailable"
		} else {
			item.RevocationStatus="not_applicable"
		}
		item.FingerprintSHA256=strings.ToUpper(hex.EncodeToString(digest[:]))
		item.SerialNumber=strings.ToUpper(cert.SerialNumber.Text(16))
		item.Subject=cert.Subject.String()
		item.Issuer=cert.Issuer.String()
		item.NotBefore=cert.NotBefore.UTC()
		item.NotAfter=cert.NotAfter.UTC()
		item.DNSNames=append([]string(nil),cert.DNSNames...)
		for _,ip:=range cert.IPAddresses { item.IPAddresses=append(item.IPAddresses,ip.String()) }
		for _,uri:=range cert.URIs { item.URISANs=append(item.URISANs,uri.String()) }
		result.Certificates=append(result.Certificates,item)
	}
	return result,nil
}

// runRevokeIdentity revokes one protected service or device identity.
func runRevokeIdentity(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki revoke-identity < request.json") }
	var request revokeIdentityRequest
	if err:=decodeRevokeIdentityRequest(os.Stdin,&request); err!=nil { return err }
	store,issuer,key,err:=loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	var result revokeIdentityResult
	if request.Slot == "endpoint-device" {
		result, err = revokeRetiredEndpointIdentityFromSystem(store, issuer, key, request, time.Now().UTC())
	} else {
		if request.DeviceID != "" || request.RotationID != "" || len(request.CertificateChainPEM) != 0 {
			return errors.New("fixed-slot revocation cannot include endpoint-device certificate material")
		}
		result, err = revokeIdentityFromStore(store, issuer, key, request, time.Now().UTC())
	}
	if err != nil { return err }
	return json.NewEncoder(os.Stdout).Encode(result)
}

// revokeIdentityFromStore revokes an identity and updates its certificate status and CRL.
func revokeIdentityFromStore(store *pki.ProtectedStore, issuer, issuerKey []byte, request revokeIdentityRequest, now time.Time) (revokeIdentityResult,error) {
	var result revokeIdentityResult
	slot,ok:=findPKICertificateSlot(request.Slot)
	if !ok { return result,errors.New("revocation target is not a supported fixed certificate slot") }
	serial,ok:=new(big.Int).SetString(strings.TrimSpace(request.SerialNumber),16)
	if !ok || serial.Sign()<=0 || len(serial.Bytes())>20 { return result,errors.New("certificate serial number must be positive hexadecimal") }
	fingerprint:=strings.ToUpper(strings.TrimSpace(request.FingerprintSHA256))
	if len(fingerprint)!=64 { return result,errors.New("certificate fingerprint must be a 64-character SHA-256 hex value") }
	if _,err:=hex.DecodeString(fingerprint); err!=nil { return result,errors.New("certificate fingerprint must be hexadecimal") }
	if strings.TrimSpace(request.ExpectedCRLNumber)=="" { return result,errors.New("expected current CRL number is required") }
	if request.ReasonCode<0 || request.ReasonCode>10 || request.ReasonCode==7 || request.ReasonCode==8 { return result,errors.New("revocation reason code is invalid") }
	current,err:=store.ReadCertificateRevocationList()
	if err!=nil { return result,fmt.Errorf("read current internal CRL: %w",err) }
	meta,err:=pki.InspectCertificateRevocationList(issuer,current,now)
	if err!=nil { return result,fmt.Errorf("current CRL is not usable for revocation: %w",err) }
	if meta.Number!=request.ExpectedCRLNumber { return result,errors.New("CRL number changed after the revocation review; create a new review") }
	certPEM,err:=readPKICertificateSlot(store,slot)
	if err!=nil { return result,fmt.Errorf("read selected protected certificate slot: %w",err) }
	certificates,err:=parsePEMCertificateChain(certPEM)
	if err!=nil || len(certificates)==0 { return result,errors.New("selected certificate slot is malformed") }
	leaf:=certificates[0]
	digest:=sha256.Sum256(leaf.Raw)
	actualFingerprint:=strings.ToUpper(hex.EncodeToString(digest[:]))
	if actualFingerprint!=fingerprint || leaf.SerialNumber.Cmp(serial)!=0 {
		return result,errors.New("selected certificate serial/fingerprint no longer matches the reviewed target slot")
	}
	// The direct issuer must match the exact installed Euryphos intermediate,
	// not merely its subject name.
	if len(certificates)<2 { return result,errors.New("selected certificate chain does not contain its direct issuing intermediate") }
	issuerCert:=certificates[1]
	installedBlock,_:=pem.Decode(issuer)
	if installedBlock==nil { return result,errors.New("installed Euryphos intermediate is malformed") }
	installedIssuer,err:=x509.ParseCertificate(installedBlock.Bytes)
	if err!=nil || !bytes.Equal(issuerCert.Raw,installedIssuer.Raw) {
		return result,errors.New("selected certificate is not directly issued by the installed Euryphos intermediate")
	}
	leafPEM:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:leaf.Raw})
	if _,err:=pki.ValidateCertificateRevocation(leafPEM,issuer,current,now); err!=nil {
		return result,fmt.Errorf("selected identity is not currently eligible for revocation: %w",err)
	}
	candidate,err:=appendRevocationsToCRL(issuer,issuerKey,current,[]string{serial.Text(16)},request.ReasonCode,now)
	if err!=nil { return result,err }
	if err:=store.StoreCertificateRevocationList(candidate,now); err!=nil { return result,err }
	updated,err:=pki.InspectCertificateRevocationList(issuer,candidate,now)
	if err!=nil { return result,err }
	if !crlContainsSerial(candidate,serial) { return result,errors.New("updated CRL did not retain the requested revoked serial") }
	result=revokeIdentityResult{Status:"revoked",Slot:slot.name,SerialNumber:strings.ToUpper(serial.Text(16)),
		FingerprintSHA256:actualFingerprint,CRLNumber:updated.Number,RevokedCount:updated.RevokedCount,NextUpdate:updated.NextUpdate}
	return result,nil
}

// parsePEMCertificateChain parses and validates a PEM certificate chain.
func parsePEMCertificateChain(data []byte) ([]*x509.Certificate,error) {
	if len(data)==0 || len(data)>pki.MaxPEMBytes { return nil,errors.New("certificate chain is empty or oversized") }
	remaining:=bytes.TrimSpace(data)
	certificates:=make([]*x509.Certificate,0,3)
	for len(remaining)>0 {
		if !bytes.HasPrefix(remaining,[]byte("-----BEGIN CERTIFICATE-----")) {
			return nil,errors.New("certificate chain contains leading or trailing non-certificate data")
		}
		block,rest:=pem.Decode(remaining)
		if block==nil || block.Type!="CERTIFICATE" { return nil,errors.New("certificate chain contains malformed PEM or non-certificate data") }
		cert,err:=x509.ParseCertificate(block.Bytes)
		if err!=nil { return nil,errors.New("certificate chain contains malformed DER") }
		certificates=append(certificates,cert)
		if len(certificates)>9 { return nil,errors.New("certificate chain exceeds the certificate count limit") }
		remaining=bytes.TrimSpace(rest)
	}
	return certificates,nil
}

// findPKICertificateSlot finds the protected slot for a certificate identity.
func findPKICertificateSlot(name string) (pkiCertificateSlot,bool) {
	for _,slot:=range pkiCertificateSlots() { if slot.name==name { return slot,true } }
	return pkiCertificateSlot{},false
}

// decodeRevokeIdentityRequest decodes and validates an identity revocation request.
func decodeRevokeIdentityRequest(reader io.Reader,target *revokeIdentityRequest) error {
	payload,err:=io.ReadAll(io.LimitReader(reader,maxRequestBytes+1))
	if err!=nil { return err }
	if len(payload)==0 || len(payload)>maxRequestBytes { return errors.New("revocation request is empty or too large") }
	decoder:=json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err:=decoder.Decode(target); err!=nil { return fmt.Errorf("decode revocation request: %w",err) }
	var trailing any
	if err:=decoder.Decode(&trailing); err!=io.EOF { return errors.New("revocation request contains trailing JSON") }
	return nil
}

// crlContainsSerial checks whether a certificate serial is present in the CRL.
func crlContainsSerial(crlPEM []byte, serial *big.Int) bool {
	block,_:=pem.Decode(crlPEM)
	if block==nil { return false }
	crl,err:=x509.ParseRevocationList(block.Bytes)
	if err!=nil { return false }
	for _,entry:=range crl.RevokedCertificateEntries {
		if entry.SerialNumber!=nil && entry.SerialNumber.Cmp(serial)==0 { return true }
	}
	return false
}
