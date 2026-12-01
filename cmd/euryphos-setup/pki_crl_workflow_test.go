package main

import (
	"testing"
	"time"
)

func TestValidateSetupPKICRLRefreshPreservesRevocationsAndIncrementsNumber(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	next:=now.Add(7*24*time.Hour)
	before:=setupPKIInventory{CRLStatus:"stale",CRLIssuer:"CN=Euryphos Online Issuing Intermediate",CRLNumber:"8",CRLRevokedCount:3}
	after:=setupPKIInventory{CRLStatus:"current",CRLIssuer:before.CRLIssuer,CRLNumber:"9",CRLNextUpdate:next,CRLRevokedCount:3}
	receipt:=setupPKICRLMetadata{Issuer:after.CRLIssuer,Number:after.CRLNumber,NextUpdate:next,RevokedCount:3}
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err!=nil { t.Fatalf("valid CRL refresh rejected: %v",err) }
}

func TestValidateSetupPKICRLRefreshInitializesOnlyEmptyNumberOneCRL(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	next:=now.Add(7*24*time.Hour)
	before:=setupPKIInventory{CRLStatus:"not_initialized"}
	after:=setupPKIInventory{CRLStatus:"current",CRLIssuer:"CN=Euryphos Online Issuing Intermediate",CRLNumber:"1",CRLNextUpdate:next,CRLRevokedCount:0}
	receipt:=setupPKICRLMetadata{Issuer:after.CRLIssuer,Number:"1",NextUpdate:next,RevokedCount:0}
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err!=nil { t.Fatalf("valid initial CRL rejected: %v",err) }
	after.CRLNumber="2";receipt.Number="2"
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err==nil { t.Fatal("unexpected non-initial CRL number accepted for initialization") }
}

func TestValidateSetupPKICRLRefreshRejectsLostRevocationsAndInvalidCRLs(t *testing.T) {
	now:=time.Date(2026,12,1,12,0,0,0,time.UTC)
	next:=now.Add(7*24*time.Hour)
	before:=setupPKIInventory{CRLStatus:"stale",CRLIssuer:"issuer",CRLNumber:"8",CRLRevokedCount:3}
	after:=setupPKIInventory{CRLStatus:"current",CRLIssuer:"issuer",CRLNumber:"9",CRLNextUpdate:next,CRLRevokedCount:2}
	receipt:=setupPKICRLMetadata{Issuer:"issuer",Number:"9",NextUpdate:next,RevokedCount:2}
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err==nil { t.Fatal("refresh that lost revoked entries was accepted") }
	after.CRLRevokedCount=3;receipt.RevokedCount=3
	after.CRLNumber="8";receipt.Number="8"
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err==nil { t.Fatal("non-increasing CRL number was accepted") }
	after.CRLNumber="9";receipt.Number="9";after.CRLStatus="invalid"
	if err:=validateSetupPKICRLRefresh(before,after,receipt,now); err==nil { t.Fatal("invalid post-refresh CRL was accepted") }
}
