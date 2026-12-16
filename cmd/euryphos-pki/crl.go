//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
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

	"crypto/x509"
	"github.com/gitarman94/euryphos/internal/pki"
)

type crlMutationRequest struct {
	SerialNumbers []string `json:"serial_numbers"`
	ReasonCode int `json:"reason_code"`
}

// initializeInitialCRL is the clean-install-only CRL bootstrap used by
// install-intermediate. It creates CRL #1 with no revoked entries only when
// the protected CRL file is absent. Existing current CRLs are returned
// read-only; stale, malformed or otherwise invalid CRLs are never refreshed
// or replaced by this bootstrap path.
func initializeInitialCRL(
	store *pki.ProtectedStore,
	issuerCertificatePEM, issuerPrivateKeyPEM []byte,
	now time.Time, allowCreate bool,
) (pki.RevocationListMetadata, bool, string, error) {
	var empty pki.RevocationListMetadata
	if store == nil || len(issuerCertificatePEM) == 0 || len(issuerPrivateKeyPEM) == 0 || now.IsZero() {
		return empty, false, "", errors.New("protected PKI store, CRL issuer, issuer key and validation time are required")
	}

	stored, readErr := store.ReadCertificateRevocationList()
	created := false
	if readErr == nil {
		metadata, inspectErr := pki.InspectCertificateRevocationList(issuerCertificatePEM, stored, now)
		if inspectErr != nil {
			if previous, previousErr := pki.InspectCertificateRevocationListForUpdate(issuerCertificatePEM, stored, now); previousErr == nil && !previous.NextUpdate.After(now) {
				return empty, false, "", errors.New("existing CRL is stale; clean-install bootstrap will not refresh it; use the centrally audited Maintenance refresh workflow")
			}
			return empty, false, "", fmt.Errorf("existing CRL is invalid; clean-install bootstrap will not replace it: %w", inspectErr)
		}
		return metadata, false, crlSHA256(stored), nil
	}
	if !isPKIPathMissing(readErr) {
		return empty, false, "", fmt.Errorf("inspect protected CRL before initial bootstrap: %w", readErr)
	}
	if !allowCreate {
		return empty, false, "", errors.New("the issuing CA was already installed before this operation and its CRL is missing; initial-install bootstrap is not permitted; inspect PKI state and use the centrally audited Maintenance recovery workflow")
	}

	candidate, err := pki.CreateCertificateRevocationList(
		issuerCertificatePEM,
		issuerPrivateKeyPEM,
		nil,
		big.NewInt(1),
		now.Add(-time.Minute),
		now.Add(7*24*time.Hour),
	)
	if err != nil {
		return empty, false, "", fmt.Errorf("create initial empty CRL: %w", err)
	}
	if err := store.StoreCertificateRevocationList(candidate, now); err != nil {
		// A concurrent Setup retry may have won the no-replace create. Accept
		// only the protected, current CRL it left behind; never overwrite it.
		stored, readErr = store.ReadCertificateRevocationList()
		if readErr != nil {
			return empty, false, "", fmt.Errorf("store initial CRL: %w (inspect after failed create: %v)", err, readErr)
		}
		metadata, inspectErr := pki.InspectCertificateRevocationList(issuerCertificatePEM, stored, now)
		if inspectErr != nil {
			return empty, false, "", fmt.Errorf("initial CRL create collided with an invalid protected CRL: %w", inspectErr)
		}
		return metadata, false, crlSHA256(stored), nil
	}

	stored, err = store.ReadCertificateRevocationList()
	if err != nil {
		return empty, false, "", fmt.Errorf("read back initial protected CRL after publication: %w", err)
	}
	metadata, err := pki.InspectCertificateRevocationList(issuerCertificatePEM, stored, now)
	if err != nil {
		return empty, false, "", fmt.Errorf("validate initial protected CRL after publication: %w", err)
	}
	if metadata.Number != "1" || metadata.RevokedCount != 0 {
		return empty, false, "", errors.New("newly initialized CRL is not number 1 with an empty revocation set")
	}
	created = true
	return metadata, created, crlSHA256(stored), nil
}

// installIntermediateBundle completes first-install CA publication in
// crash-safe order: install the matching chain, create/read back the initial
// CRL, then publish the trusted-root marker. A retry after interruption may
// resume only while one of the CA publication markers is still absent.
func installIntermediateBundle(
	store *pki.ProtectedStore,
	chain, intermediatePrivateKeyPEM []byte,
	now time.Time,
) (pki.RevocationListMetadata, bool, string, error) {
	var empty pki.RevocationListMetadata
	if store == nil || len(chain) == 0 || len(chain) > pki.MaxPEMBytes ||
		len(intermediatePrivateKeyPEM) == 0 || now.IsZero() {
		return empty, false, "", errors.New("protected PKI store, signed CA chain, intermediate key and validation time are required")
	}

	root, _, err := pki.ValidateIntermediateBundle(chain, intermediatePrivateKeyPEM, now)
	if err != nil {
		return empty, false, "", err
	}
	existingChain, chainErr := store.ReadCAChain()
	if chainErr != nil && !isPKIPathMissing(chainErr) {
		return empty, false, "", fmt.Errorf("inspect existing CA chain: %w", chainErr)
	}
	existingRoots, rootsErr := store.ReadTrustedRoots()
	if rootsErr != nil && !isPKIPathMissing(rootsErr) {
		return empty, false, "", fmt.Errorf("inspect existing trust roots: %w", rootsErr)
	}
	// A trust-root marker without its matching issuing chain is inconsistent
	// existing state, not an interrupted first install. Fail before publishing
	// anything so this path cannot complete or bootstrap a partial old CA.
	if chainErr != nil && rootsErr == nil {
		return empty, false, "", errors.New("trusted root exists but the issuing CA chain is missing; inspect PKI state and use the centrally audited recovery workflow")
	}
	if chainErr == nil && !bytes.Equal(existingChain, chain) {
		return empty, false, "", errors.New("a different CA chain is already installed; CA replacement is a separately approved operation")
	}
	if rootsErr == nil && !bytes.Equal(existingRoots, root) {
		return empty, false, "", errors.New("a different trust root is already installed; trust replacement is a separately approved operation")
	}
	if chainErr != nil {
		if err := store.StoreCAChain(chain, intermediatePrivateKeyPEM, now); err != nil {
			return empty, false, "", fmt.Errorf("publish issuing CA chain: %w", err)
		}
	}

	issuerBlock, _ := pem.Decode(chain)
	if issuerBlock == nil || issuerBlock.Type != "CERTIFICATE" {
		return empty, false, "", errors.New("validated CA chain no longer contains an issuing intermediate certificate")
	}
	issuerCertificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: issuerBlock.Bytes})

	// Only a missing trust-root marker identifies an in-progress first-install
	// publication (new install, or chain/CRL written before root publication).
	// Complete or inconsistent existing CA state must use central Maintenance
	// recovery instead.
	allowInitialCRLCreation := rootsErr != nil
	metadata, created, fingerprint, err := initializeInitialCRL(
		store, issuerCertificatePEM, intermediatePrivateKeyPEM, now, allowInitialCRLCreation,
	)
	if err != nil {
		return empty, false, "", fmt.Errorf("initialize first-install CRL: %w", err)
	}

	// Do not publish the trust-root marker until a signed CRL has been stored
	// and independently read back/validated. If publication is interrupted
	// before this point, a journaled Setup retry can resume without replacing
	// the CRL or resetting its number/revocation set.
	if rootsErr != nil {
		if err := store.StoreTrustedRoots(root, now); err != nil {
			return empty, false, "", fmt.Errorf("publish trust root after initial CRL verification: %w", err)
		}
	}
	return metadata, created, fingerprint, nil
}

// crlSHA256 returns the digest of the exact protected CRL bytes.
func crlSHA256(crlPEM []byte) string {
	digest := sha256.Sum256(crlPEM)
	return hex.EncodeToString(digest[:])
}

// runEnsureCRL creates or refreshes the protected certificate revocation list.
func runEnsureCRL(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki ensure-crl") }
	store, issuer, key, err := loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	now:=time.Now().UTC()
	existing, readErr:=store.ReadCertificateRevocationList()
	if readErr==nil {
		meta, inspectErr:=pki.InspectCertificateRevocationList(issuer,existing,now)
		if inspectErr==nil { return json.NewEncoder(os.Stdout).Encode(meta) }
		oldMeta, updateErr:=pki.InspectCertificateRevocationListForUpdate(issuer,existing,now)
		if updateErr!=nil { return fmt.Errorf("existing CRL is invalid; refusing automatic recovery: %w",updateErr) }
		if oldMeta.NextUpdate.After(now) {
			return fmt.Errorf("existing CRL failed current validation and is not eligible for expiry recovery: %w",inspectErr)
		}
		refreshed, refreshErr:=refreshExpiredCRL(issuer,key,existing,now)
		if refreshErr!=nil { return refreshErr }
		if err:=store.StoreCertificateRevocationList(refreshed,now); err!=nil { return err }
		meta,err=pki.InspectCertificateRevocationList(issuer,refreshed,now)
		if err!=nil { return err }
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

// refreshExpiredCRL renews only the validity window and CRL number. It
// preserves every prior revoked serial and reason; it cannot remove entries.
func refreshExpiredCRL(issuer, issuerKey, current []byte, now time.Time) ([]byte,error) {
	meta,err:=pki.InspectCertificateRevocationListForUpdate(issuer,current,now)
	if err!=nil { return nil,fmt.Errorf("validate expired CRL before recovery: %w",err) }
	if meta.NextUpdate.After(now) { return nil,errors.New("CRL is not expired; refresh is not permitted") }
	block,rest:=pem.Decode(current)
	if block==nil || block.Type!="X509 CRL" || len(bytes.TrimSpace(rest))!=0 { return nil,errors.New("stored CRL PEM is malformed") }
	parsed,err:=x509.ParseRevocationList(block.Bytes)
	if err!=nil { return nil,errors.New("stored CRL cannot be parsed") }
	entries:=make([]pki.RevokedCertificate,0,len(parsed.RevokedCertificateEntries))
	for _,entry:=range parsed.RevokedCertificateEntries {
		entries=append(entries,pki.RevokedCertificate{SerialNumber:new(big.Int).Set(entry.SerialNumber),RevocationTime:entry.RevocationTime,ReasonCode:entry.ReasonCode})
	}
	number,ok:=new(big.Int).SetString(meta.Number,10)
	if !ok { return nil,errors.New("stored CRL number is invalid") }
	number.Add(number,big.NewInt(1))
	if len(number.Bytes())>20 { return nil,errors.New("CRL number space is exhausted") }
	return pki.CreateCertificateRevocationList(issuer,issuerKey,entries,number,now.Add(-time.Minute),now.Add(7*24*time.Hour))
}

// runInspectCRL inspects the current certificate revocation list.
func runInspectCRL(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki inspect-crl") }
	store,issuer,key,err:=loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	crl,err:=store.ReadCertificateRevocationList()
	if err!=nil { return err }
	now:=time.Now().UTC()
	meta,err:=pki.InspectCertificateRevocationListForUpdate(issuer,crl,now)
	if err!=nil { return err }
	state:="current"
	if !meta.NextUpdate.After(now) { state="stale" }
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"status":state,"issuer":meta.Issuer,"number":meta.Number,
		"this_update":meta.ThisUpdate,"next_update":meta.NextUpdate,
		"revoked_count":meta.RevokedCount,
	})
}

// runRevokeCertificates revokes certificates and updates the protected CRL.
func runRevokeCertificates(args []string) error {
	if len(args)!=0 { return errors.New("usage: euryphos-pki revoke-certificates < request.json") }
	var request crlMutationRequest
	if err:=decodeCRLMutationRequest(os.Stdin,&request); err!=nil { return err }
	store,issuer,key,err:=loadCRLIssuer()
	if err!=nil { return err }
	defer zero(key)
	current,err:=store.ReadCertificateRevocationList()
	if err!=nil { return fmt.Errorf("initialize a current CRL before revoking certificates: %w",err) }
	now:=time.Now().UTC()
	candidate,err:=appendRevocationsToCRL(issuer,key,current,request.SerialNumbers,request.ReasonCode,now)
	if err!=nil { return err }
	if err:=store.StoreCertificateRevocationList(candidate,now); err!=nil { return err }
	updated,err:=pki.InspectCertificateRevocationList(issuer,candidate,now)
	if err!=nil { return err }
	return json.NewEncoder(os.Stdout).Encode(updated)
}

// appendRevocationsToCRL preserves every existing revoked serial, rejects
// duplicates and malformed serials, and increments the CRL number exactly once.
func appendRevocationsToCRL(issuer, issuerKey, current []byte, serialNumbers []string, reasonCode int, now time.Time) ([]byte,error) {
	if now.IsZero() || len(serialNumbers)==0 || len(serialNumbers)>pki.MaxCRLEntries {
		return nil, errors.New("revocation request must contain 1 to 4096 serial numbers and a validation time")
	}
	if reasonCode<0 || reasonCode>10 || reasonCode==7 || reasonCode==8 { return nil, errors.New("revocation reason code is invalid") }
	meta,err:=pki.InspectCertificateRevocationListForUpdate(issuer,current,now)
	if err!=nil { return nil,fmt.Errorf("current CRL is invalid; refusing mutation: %w",err) }
	block,rest:=pem.Decode(current)
	if block==nil || block.Type!="X509 CRL" || len(bytes.TrimSpace(rest))!=0 { return nil,errors.New("stored CRL PEM is malformed") }
	parsed,err:=x509.ParseRevocationList(block.Bytes)
	if err!=nil { return nil,errors.New("stored CRL cannot be parsed") }
	entries:=make([]pki.RevokedCertificate,0,len(parsed.RevokedCertificateEntries)+len(serialNumbers))
	seen:=make(map[string]struct{},len(parsed.RevokedCertificateEntries)+len(serialNumbers))
	for _,entry:=range parsed.RevokedCertificateEntries {
		if entry.SerialNumber==nil || entry.SerialNumber.Sign()<=0 { return nil,errors.New("stored CRL contains an invalid serial number") }
		serialKey:=entry.SerialNumber.Text(16)
		if _,ok:=seen[serialKey];ok { return nil,errors.New("stored CRL contains duplicate serial numbers") }
		seen[serialKey]=struct{}{}
		entries=append(entries,pki.RevokedCertificate{SerialNumber:new(big.Int).Set(entry.SerialNumber),RevocationTime:entry.RevocationTime,ReasonCode:entry.ReasonCode})
	}
	for _,raw:=range serialNumbers {
		value:=strings.TrimSpace(raw)
		if value=="" || strings.HasPrefix(strings.ToLower(value),"0x") { return nil,errors.New("certificate serial numbers must be non-empty hexadecimal without a 0x prefix") }
		serial,ok:=new(big.Int).SetString(value,16)
		if !ok || serial.Sign()<=0 || len(serial.Bytes())>20 { return nil,fmt.Errorf("invalid certificate serial number %q",raw) }
		serialKey:=serial.Text(16)
		if _,ok:=seen[serialKey];ok { return nil,fmt.Errorf("certificate serial %s is already present in the CRL",strings.ToUpper(serialKey)) }
		seen[serialKey]=struct{}{}
		entries=append(entries,pki.RevokedCertificate{SerialNumber:serial,RevocationTime:now,ReasonCode:reasonCode})
	}
	if len(entries)>pki.MaxCRLEntries { return nil,errors.New("updated CRL would exceed the entry limit") }
	number,ok:=new(big.Int).SetString(meta.Number,10)
	if !ok { return nil,errors.New("stored CRL number is invalid") }
	number.Add(number,big.NewInt(1))
	if len(number.Bytes())>20 { return nil,errors.New("CRL number space is exhausted") }
	candidate,err:=pki.CreateCertificateRevocationList(issuer,issuerKey,entries,number,now.Add(-time.Minute),now.Add(7*24*time.Hour))
	if err!=nil { return nil,fmt.Errorf("create updated CRL: %w",err) }
	return candidate,nil
}

// loadCRLIssuer loads and validates the certificate issuer used for CRL signing.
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

// decodeCRLMutationRequest decodes and validates a CRL mutation request.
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
