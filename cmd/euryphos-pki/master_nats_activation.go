//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
	"golang.org/x/sys/unix"
)

const (
	masterNATSActivationJournalPath = "/etc/euryphos/master-nats-activation.pending"
	masterNATSActivationEnvPath = "/etc/euryphos/euryphos.env"
	masterNATSActivationService = "euryphos.service"
	masterNATSHealthTimeout = 35 * time.Second
	maxMasterNATSEnvBytes = 1 << 20
	maxMasterNATSJournalBytes = 2 << 20
)

type masterNATSActivationRequest struct {
	Identity pki.Identity `json:"identity"`
	ConfirmFingerprint string `json:"confirm_fingerprint"`
	ConfirmClientFingerprint string `json:"confirm_client_fingerprint"`
}

type masterNATSActivationJournal struct {
	Version int `json:"version"`
	DeploymentID string `json:"deployment_id"`
	NodeID string `json:"node_id"`
	ServerFingerprint string `json:"server_fingerprint"`
	ClientFingerprint string `json:"client_fingerprint"`
	PreviousEnvironment []byte `json:"previous_environment"`
	PreviousUnitFileState string `json:"previous_unit_file_state"`
	PreviousActiveState string `json:"previous_active_state"`
	CreatedAt time.Time `json:"created_at"`
}

type masterNATSActivationReceipt struct {
	Activated bool `json:"activated"`
	Service string `json:"service"`
	Enabled bool `json:"enabled"`
	Active bool `json:"active"`
	ServerFingerprint string `json:"server_fingerprint"`
	ClientFingerprint string `json:"client_fingerprint"`
	Messaging string `json:"messaging"`
	Probe string `json:"probe"`
}

type masterNATSRecoveryReceipt struct {
	Recovered bool `json:"recovered"`
	Service string `json:"service"`
	State string `json:"state"`
}

// runActivateMasterNATS activates the Master NATS connection and service.
func runActivateMasterNATS(args []string) error {
	if os.Geteuid() != 0 { return errors.New("Master NATS activation requires root privileges") }
	if len(args) != 0 { return errors.New("usage: euryphos-pki activate-master-nats < helper-request.json") }
	var request masterNATSActivationRequest
	if err := decodeMasterNATSActivationRequest(os.Stdin, &request); err != nil { return err }
	serverIdentity := request.Identity
	if err := serverIdentity.Validate(); err != nil { return fmt.Errorf("validate NATS server identity: %w", err) }
	_, err := validateNATSIngressPlacement(serverIdentity)
	if err != nil {
		return fmt.Errorf("validate direct NATS Agent ingress placement: %w", err)
	}
	store, err := systemStore()
	if err != nil { return err }
	readRevocationMaterial := func() ([]byte, []byte, error) {
		return store.ReadCurrentRevocationMaterial()
	}
	serverKey, err := store.ReadIdentityKey(serverIdentity)
	if err != nil { return fmt.Errorf("read protected NATS server key: %w", err) }
	defer zero(serverKey)
	serverCert, err := store.ReadIdentityCertificate(serverIdentity)
	if err != nil { return fmt.Errorf("read protected NATS server certificate: %w", err) }
	trust, err := store.ReadTrustedRoots()
	if err != nil { return fmt.Errorf("read protected CA trust roots: %w", err) }
	crl, err := store.ReadCertificateRevocationList()
	if err != nil { return fmt.Errorf("read required internal CA revocation list: %w", err) }
	now := time.Now().UTC()
	serverMeta, _, err := pki.ValidateIdentityCertificateWithCRL(serverCert, serverKey, trust, crl, serverIdentity, now)
	if err != nil { return fmt.Errorf("validate NATS server certificate and key: %w", err) }
	if !validMasterNATSFingerprint(request.ConfirmFingerprint, serverMeta.FingerprintSHA256) {
		return fmt.Errorf("confirmed NATS server fingerprint does not match the installed leaf; expected %s", serverMeta.FingerprintSHA256)
	}

	clientIdentity := pki.Identity{Purpose:pki.PurposeInternalServiceClient, Service:"master", DeploymentID:serverIdentity.DeploymentID, NodeID:serverIdentity.NodeID}
	clientKey, err := store.ReadIdentityKey(clientIdentity)
	if err != nil { return fmt.Errorf("read protected Master NATS client key: %w", err) }
	defer zero(clientKey)
	clientCert, err := store.ReadIdentityCertificate(clientIdentity)
	if err != nil { return fmt.Errorf("read protected Master NATS client certificate: %w", err) }
	authIdentity := pki.Identity{Purpose:pki.PurposeInternalServiceClient, Service:"nats-auth", DeploymentID:serverIdentity.DeploymentID, NodeID:serverIdentity.NodeID}
	authKey, err := store.ReadIdentityKey(authIdentity)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout responder key: %w", err) }
	defer zero(authKey)
	authCert, err := store.ReadIdentityCertificate(authIdentity)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout responder certificate: %w", err) }
	_, _, err = pki.ValidateIdentityCertificateWithCRL(authCert, authKey, trust, crl, authIdentity, now)
	if err != nil { return fmt.Errorf("validate NATS auth-callout responder certificate and key: %w", err) }

	controlIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-control",
		DeploymentID: serverIdentity.DeploymentID,
		NodeID: serverIdentity.NodeID,
	}
	controlKey, err := store.ReadIdentityKey(controlIdentity)
	if err != nil { return fmt.Errorf("read protected NATS broker-control key: %w", err) }
	defer zero(controlKey)
	controlCert, err := store.ReadIdentityCertificate(controlIdentity)
	if err != nil { return fmt.Errorf("read protected NATS broker-control certificate: %w", err) }
	_, _, err = pki.ValidateIdentityCertificateWithCRL(controlCert, controlKey, trust, crl, controlIdentity, now)
	if err != nil { return fmt.Errorf("validate NATS broker-control certificate and key: %w", err) }

	clientMeta, _, err := pki.ValidateIdentityCertificateWithCRL(clientCert, clientKey, trust, crl, clientIdentity, now)
	if err != nil { return fmt.Errorf("validate Master NATS client certificate and key: %w", err) }
	if !validMasterNATSFingerprint(request.ConfirmClientFingerprint, clientMeta.FingerprintSHA256) {
		return fmt.Errorf("confirmed Master client fingerprint does not match the installed leaf; expected %s", clientMeta.FingerprintSHA256)
	}
	if _, err := natsclient.NewTLSConfig(natsclient.Config{
		DeploymentID:serverIdentity.DeploymentID, NodeID:serverIdentity.NodeID,
		BrokerIdentities:[]string{"spiffe://euryphos/" + serverIdentity.DeploymentID + "/" + serverIdentity.NodeID + "/nats"},
		ClientCertificatePEM:clientCert, ClientPrivateKeyPEM:clientKey, TrustedRootsPEM:trust,
		ReadRevocationMaterial:readRevocationMaterial,
	}); err != nil { return fmt.Errorf("validate Master NATS mTLS identity: %w", err) }
	authIssuerPublicKey, err := loadNATSAuthIssuerPublicKey(store)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout issuer: %w", err) }
	authXKeyPublicKey, err := loadNATSAuthEncryptionPublicKey(store)
	if err != nil { return fmt.Errorf("read protected NATS auth-callout encryption key: %w", err) }

	expectedConfig, err := natsconfig.RenderValidatedForIngressWithControl(
		serverIdentity,
		serverCert, serverKey, clientCert, clientKey, authCert, authKey,
		controlCert, controlKey,
		trust, authIssuerPublicKey, authXKeyPublicKey, now,
	)
	if err != nil { return fmt.Errorf("revalidate NATS identities and configuration: %w", err) }
	installedConfig, err := os.ReadFile(natsConfigPath)
	if err != nil { return fmt.Errorf("read protected NATS configuration: %w", err) }
	if !bytes.Equal(installedConfig, expectedConfig) { return errors.New("installed NATS configuration no longer matches the confirmed server/client identities and trust roots") }
	if err := validateNATSActivationPrerequisites(); err != nil { return fmt.Errorf("validate active NATS broker prerequisites: %w", err) }
	natsEnabled, natsActive, err := natsSystemdState()
	if err != nil { return err }
	if natsEnabled != "enabled" || natsActive != "active" { return fmt.Errorf("NATS broker must be enabled and active before Master activation (enabled=%q active=%q)", natsEnabled, natsActive) }
	// Check the durable product state before starting any temporary responder.
	// If Setup lost the prior success receipt, a retry must not race the normal
	// Master responder or disturb its active mTLS connection.
	previousEnv, err := readProtectedMasterEnvironment()
	if err != nil { return err }
	previousSetting, err := masterNATSSetting(previousEnv)
	if err != nil { return err }
	if previousSetting == "true" { return errors.New("Master NATS client is already enabled; inspect service health instead of replaying activation") }

	// Before the Master service is restarted with NATS enabled, its normal
	// auth-callout responder is not yet running. Setup therefore starts the
	// same short-lived probe-only responder used by broker activation while
	// verifying this preflight. It is closed before the Master restart; the
	// restarted Master then starts its normal operational responder first.
	activationResponder, err := startNATSActivationAuthResponder(serverIdentity, store)
	if err != nil { return fmt.Errorf("start temporary probe-only auth responder for Master activation preflight: %w",err) }
	preflightProbeErr := probeNATSUntilReady(serverIdentity, clientCert, clientKey, trust, readRevocationMaterial, 2*time.Second)
	activationResponder.Close()
	if preflightProbeErr != nil { return fmt.Errorf("NATS broker's authenticated health probe failed: %w", preflightProbeErr) }
	unitState, activeState, err := masterNATSSystemdState()
	if err != nil { return err }
	if activeState != "active" { return fmt.Errorf("Euryphos service must already be active before controlled client activation (state=%q)", activeState) }
	if unitState != "enabled" && unitState != "disabled" { return fmt.Errorf("Euryphos service has an unsupported enablement state %q", unitState) }
	if _, err := os.Lstat(masterNATSActivationJournalPath); err == nil {
		return errors.New("an interrupted Master NATS activation journal exists; run recover-master-nats before retrying")
	} else if !errors.Is(err, os.ErrNotExist) { return fmt.Errorf("inspect Master NATS activation journal: %w", err) }

	journal := masterNATSActivationJournal{
		Version:1, DeploymentID:serverIdentity.DeploymentID, NodeID:serverIdentity.NodeID,
		ServerFingerprint:serverMeta.FingerprintSHA256, ClientFingerprint:clientMeta.FingerprintSHA256,
		PreviousEnvironment:previousEnv, PreviousUnitFileState:unitState, PreviousActiveState:activeState, CreatedAt:time.Now().UTC(),
	}
	enabledEnv, err := setMasterNATSSetting(previousEnv, "true")
	if err != nil {
		return err
	}
	ops := masterNATSActivationTransactionOps{
		writeJournal: writeMasterNATSActivationJournal,
		writeEnvironment: writeProtectedMasterEnvironment,
		readEnvironment: readProtectedMasterEnvironment,
		restartService: func() error { return runNATSSystemctl("restart", masterNATSActivationService) },
		waitForHealth: func(state string, timeout time.Duration) error {
			switch state {
			case "nats-mtls":
				return waitForMasterHealth("nats-mtls", timeout)
			case "disabled":
				return waitForMasterHealth("disabled", timeout)
			default:
				return fmt.Errorf("unsupported Master NATS activation health state %q", state)
			}
		},
		systemdState: masterNATSSystemdState,
		removeJournal: removeMasterNATSActivationJournal,
	}
	probe := func() error {
		return probeNATSUntilReady(serverIdentity, clientCert, clientKey, trust, readRevocationMaterial, 5*time.Second)
	}
	if err := runMasterNATSActivationTransaction(
		ops, journal, previousEnv, enabledEnv, unitState, activeState, probe,
	); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(masterNATSActivationReceipt{
		Activated: true, Service: masterNATSActivationService, Enabled: unitState == "enabled", Active: true,
		ServerFingerprint: serverMeta.FingerprintSHA256, ClientFingerprint: clientMeta.FingerprintSHA256,
		Messaging: "nats-mtls", Probe: "mTLS_authorized_publish_subscribe",
	})
}

// masterNATSActivationTransactionOps contains the host effects used after all
// identity, CRL, configuration, broker and fingerprint preflight checks pass.
// Keeping the transaction effects injectable makes failure compensation
// deterministic to test without touching systemd, /etc or a live broker.
type masterNATSActivationTransactionOps struct {
	writeJournal     func(masterNATSActivationJournal) error
	writeEnvironment func([]byte) error
	readEnvironment  func() ([]byte, error)
	restartService   func() error
	waitForHealth    func(string, time.Duration) error
	systemdState     func() (string, string, error)
	removeJournal    func() error
}

// runMasterNATSActivationTransaction journals the exact previous state before
// mutation, verifies every activation postcondition, and only removes the
// journal after either successful activation or a fully verified rollback.
func runMasterNATSActivationTransaction(
	ops masterNATSActivationTransactionOps,
	journal masterNATSActivationJournal,
	previousEnv, enabledEnv []byte,
	previousUnitState, previousActiveState string,
	probe func() error,
) error {
	if ops.writeJournal == nil || ops.writeEnvironment == nil || ops.readEnvironment == nil ||
		ops.restartService == nil || ops.waitForHealth == nil || ops.systemdState == nil ||
		ops.removeJournal == nil || probe == nil {
		return errors.New("Master NATS activation transaction effects are incomplete")
	}
	if previousActiveState != "active" || (previousUnitState != "enabled" && previousUnitState != "disabled") {
		return errors.New("Master NATS activation transaction has an invalid prior service state")
	}
	if len(previousEnv) == 0 || len(enabledEnv) == 0 || bytes.Equal(previousEnv, enabledEnv) {
		return errors.New("Master NATS activation transaction requires distinct prior and enabled environments")
	}
	if err := ops.writeJournal(journal); err != nil {
		return fmt.Errorf("persist Master NATS activation journal: %w", err)
	}

	rollback := func(cause error) error {
		restoreErr := ops.writeEnvironment(previousEnv)
		var restartErr, healthErr, stateErr error
		if restoreErr == nil {
			restartErr = ops.restartService()
			if restartErr == nil {
				healthErr = ops.waitForHealth("disabled", 15*time.Second)
			}
			if restartErr == nil && healthErr == nil {
				restoredUnit, restoredActive, checkErr := ops.systemdState()
				if checkErr != nil || restoredUnit != previousUnitState || restoredActive != previousActiveState {
					stateErr = fmt.Errorf("restored service state differs (enabled=%q active=%q err=%v)",
						restoredUnit, restoredActive, checkErr)
				}
			}
		}
		if restoreErr == nil && restartErr == nil && healthErr == nil && stateErr == nil {
			if removeErr := ops.removeJournal(); removeErr == nil {
				return cause
			} else {
				return fmt.Errorf("%w; rollback verified but journal cleanup failed: %v", cause, removeErr)
			}
		}
		return fmt.Errorf("%w; rollback incomplete (restore environment: %v; restart: %v; health: %v; service state: %v); journal retained and systemd pre-start recovery will block unsafe startup",
			cause, restoreErr, restartErr, healthErr, stateErr)
	}

	if err := ops.writeEnvironment(enabledEnv); err != nil {
		return rollback(fmt.Errorf("enable Master NATS product setting: %w", err))
	}
	writtenEnv, readErr := ops.readEnvironment()
	if readErr != nil || !bytes.Equal(writtenEnv, enabledEnv) {
		return rollback(fmt.Errorf("verify enabled Euryphos environment: read=%v exact_match=%t",
			readErr, bytes.Equal(writtenEnv, enabledEnv)))
	}
	if err := ops.restartService(); err != nil {
		return rollback(fmt.Errorf("restart Euryphos after enabling Master NATS: %w", err))
	}
	if err := ops.waitForHealth("nats-mtls", masterNATSHealthTimeout); err != nil {
		return rollback(fmt.Errorf("Master API did not report messaging=nats-mtls: %w", err))
	}
	if err := probe(); err != nil {
		return rollback(fmt.Errorf("fresh Master-authorized NATS probe failed after restart: %w", err))
	}
	finalUnit, finalActive, err := ops.systemdState()
	if err != nil || finalUnit != previousUnitState || finalActive != "active" {
		return rollback(fmt.Errorf("Euryphos service state changed unexpectedly after activation (enabled=%q active=%q err=%v)",
			finalUnit, finalActive, err))
	}
	if err := ops.removeJournal(); err != nil {
		return rollback(fmt.Errorf("finalize Master NATS activation: %w", err))
	}
	return nil
}

// decodeMasterNATSActivationRequest decodes and validates a Master NATS activation request.
func decodeMasterNATSActivationRequest(reader io.Reader, target *masterNATSActivationRequest) error {
	data, err := io.ReadAll(io.LimitReader(reader, 16<<10+1))
	if err != nil { return fmt.Errorf("read Master NATS activation request: %w", err) }
	if len(data)==0 || len(data)>16<<10 { return errors.New("Master NATS activation request is empty or exceeds the size limit") }
	decoder:=json.NewDecoder(bytes.NewReader(data)); decoder.DisallowUnknownFields()
	if err:=decoder.Decode(target); err!=nil { return fmt.Errorf("decode Master NATS activation request: %w",err) }
	var trailing any
	if err:=decoder.Decode(&trailing); err!=io.EOF { return errors.New("Master NATS activation request contains trailing data") }
	if target.ConfirmFingerprint=="" || target.ConfirmClientFingerprint=="" { return errors.New("both NATS server and Master client fingerprints are required") }
	return nil
}

// masterNATSPathOwnedByRoot uses unix.Lstat so its Stat_t matches the returned type.
// os.FileInfo.Sys() uses syscall.Stat_t, which is a distinct Go type on Linux.
func masterNATSPathOwnedByRoot(path string) bool {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return false
	}
	return stat.Uid == 0 && stat.Gid == 0
}

// validMasterNATSFingerprint validates the operator-confirmed Master NATS certificate fingerprint.
func validMasterNATSFingerprint(got, expected string) bool {
	got=strings.ToLower(strings.TrimSpace(got)); expected=strings.ToLower(strings.TrimSpace(expected))
	if len(got)!=64 || got!=expected { return false }
	decoded,err:=hex.DecodeString(got); return err==nil && len(decoded)==32
}

// readProtectedMasterEnvironment reads the protected Master service environment.
func readProtectedMasterEnvironment() ([]byte,error) {
	if err:=ensureNoSymlinkPath("/etc/euryphos");err!=nil{return nil,fmt.Errorf("inspect protected Euryphos configuration directory: %w",err)}
	dirInfo,err:=os.Lstat("/etc/euryphos")
	if err!=nil{return nil,err}
	if !dirInfo.IsDir() || dirInfo.Mode().Perm()&0022!=0 {return nil,errors.New("Euryphos configuration directory is not protected")}
	if !masterNATSPathOwnedByRoot("/etc/euryphos"){return nil,errors.New("Euryphos configuration directory must be owned by root:root")}
	info,err:=os.Lstat(masterNATSActivationEnvPath)
	if err!=nil{return nil,fmt.Errorf("inspect Euryphos environment file: %w",err)}
	if !info.Mode().IsRegular() || info.Mode().Perm()!=0600 {return nil,errors.New("Euryphos environment file must be a regular root-only mode-0600 file")}
	if !masterNATSPathOwnedByRoot(masterNATSActivationEnvPath) {return nil,errors.New("Euryphos environment file must be owned by root:root")}
	data,err:=os.ReadFile(masterNATSActivationEnvPath)
	if err!=nil{return nil,fmt.Errorf("read Euryphos environment file: %w",err)}
	if len(data)==0 || len(data)>maxMasterNATSEnvBytes {return nil,errors.New("Euryphos environment file is empty or exceeds the size limit")}
	if _,err:=masterNATSSetting(data);err!=nil{return nil,err}
	return data,nil
}

// masterNATSSetting returns the current value of a Master NATS setting.
func masterNATSSetting(data []byte)(string,error){
	setting:=""
	count:=0
	for _,line:=range bytes.Split(data,[]byte("\n")){
		line=bytes.TrimSuffix(line,[]byte("\r"))
		if bytes.HasPrefix(line,[]byte("EURYPHOS_NATS_ENABLED=")){
			count++; setting=strings.TrimSpace(string(bytes.TrimPrefix(line,[]byte("EURYPHOS_NATS_ENABLED="))))
		}
	}
	if count>1{return "",errors.New("Euryphos environment contains duplicate EURYPHOS_NATS_ENABLED entries")}
	switch strings.ToLower(setting){
	case "", "false", "0", "no": return "false",nil
	case "true", "1", "yes": return "true",nil
	default: return "",errors.New("EURYPHOS_NATS_ENABLED has an invalid value")
	}
}

// setMasterNATSSetting updates one protected Master NATS setting.
func setMasterNATSSetting(data []byte,value string)([]byte,error){
	if value!="true" && value!="false"{return nil,errors.New("invalid Master NATS setting")}
	lines:=bytes.SplitAfter(data,[]byte("\n")); out:=make([]byte,0,len(data)+32); replaced:=false
	for _,line:=range lines{
		trimmed:=bytes.TrimSuffix(bytes.TrimSuffix(line,[]byte("\n")),[]byte("\r"))
		if bytes.HasPrefix(trimmed,[]byte("EURYPHOS_NATS_ENABLED=")){
			if replaced{return nil,errors.New("duplicate EURYPHOS_NATS_ENABLED entries")}
			out=append(out,[]byte("EURYPHOS_NATS_ENABLED="+value)...)
			if bytes.HasSuffix(line,[]byte("\n")){out=append(out,'\n')}
			replaced=true
		}else{out=append(out,line...)}
	}
	if !replaced{
		if len(out)>0 && out[len(out)-1]!='\n'{out=append(out,'\n')}
		out=append(out,[]byte("EURYPHOS_NATS_ENABLED="+value+"\n")...)
	}
	return out,nil
}

// writeProtectedMasterEnvironment writes the protected Master service environment.
func writeProtectedMasterEnvironment(data []byte) error {
	if len(data)==0 || len(data)>maxMasterNATSEnvBytes{return errors.New("refusing to write empty or oversized Euryphos environment")}
	dir:="/etc/euryphos"
	if err:=ensureNoSymlinkPath(dir);err!=nil{return err}
	info,err:=os.Lstat(dir);if err!=nil{return err}
	if !info.IsDir() || info.Mode().Perm()&0022!=0{return errors.New("Euryphos configuration directory is not a protected directory")}
	if !masterNATSPathOwnedByRoot(dir){return errors.New("Euryphos configuration directory must be owned by root:root")}
	temp,err:=os.CreateTemp(dir,".euryphos.env.master-nats-*");if err!=nil{return fmt.Errorf("create temporary Euryphos environment: %w",err)}
	name:=temp.Name();defer os.Remove(name)
	if err:=temp.Chmod(0600);err!=nil{temp.Close();return err}
	if err:=temp.Chown(0,0);err!=nil{temp.Close();return err}
	if _,err:=temp.Write(data);err!=nil{temp.Close();return err}
	if err:=temp.Sync();err!=nil{temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=os.Rename(name,masterNATSActivationEnvPath);err!=nil{return fmt.Errorf("atomically replace Euryphos environment: %w",err)}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
	return d.Sync()
}

// writeMasterNATSActivationJournal writes the durable Master NATS activation journal.
func writeMasterNATSActivationJournal(journal masterNATSActivationJournal) error {
	dir:="/etc/euryphos"
	if err:=ensureNoSymlinkPath(dir);err!=nil{return err}
	info,err:=os.Lstat(dir);if err!=nil{return err}
	if !info.IsDir() || info.Mode().Perm()&0022!=0{return errors.New("Euryphos configuration directory is not protected")}
	if !masterNATSPathOwnedByRoot(dir){return errors.New("Euryphos configuration directory must be owned by root:root")}
	payload,err:=json.Marshal(journal);if err!=nil{return err}
	if len(payload)==0 || len(payload)>maxMasterNATSJournalBytes{return errors.New("Master NATS activation journal exceeds the size limit")}
	temp,err:=os.CreateTemp(dir,".master-nats-activation-*");if err!=nil{return err}
	name:=temp.Name();defer os.Remove(name)
	if err:=temp.Chmod(0600);err!=nil{temp.Close();return err}
	if err:=temp.Chown(0,0);err!=nil{temp.Close();return err}
	if _,err:=temp.Write(payload);err!=nil{temp.Close();return err}
	if err:=temp.Sync();err!=nil{temp.Close();return err}
	if err:=temp.Close();err!=nil{return err}
	if err:=unix.Renameat2(unix.AT_FDCWD,name,unix.AT_FDCWD,masterNATSActivationJournalPath,unix.RENAME_NOREPLACE);err!=nil{return fmt.Errorf("publish Master NATS activation journal without replacement: %w",err)}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close()
	if err := d.Sync(); err != nil { return err }
	enabledEnvironment, err := setMasterNATSSetting(journal.PreviousEnvironment, "true")
	if err != nil { return err }
	if err := writeSystemActivationPermit(masterNATSActivationPermitName, payload, enabledEnvironment, time.Now().UTC()); err != nil {
		return fmt.Errorf("issue one-use permit for the journaled Master systemd restart: %w", err)
	}
	return nil
}

// readMasterNATSActivationJournal reads the protected Master NATS activation journal.
func readMasterNATSActivationJournal()(masterNATSActivationJournal,error){
	var journal masterNATSActivationJournal
	if err:=ensureNoSymlinkPath("/etc/euryphos");err!=nil{return journal,err}
	info,err:=os.Lstat(masterNATSActivationJournalPath)
	if err!=nil{return journal,err}
	if !info.Mode().IsRegular() || info.Mode().Perm()!=0600 {return journal,errors.New("Master NATS activation journal must be a regular root-only mode-0600 file")}
	if !masterNATSPathOwnedByRoot(masterNATSActivationJournalPath){return journal,errors.New("Master NATS activation journal must be owned by root:root")}
	file,err:=os.Open(masterNATSActivationJournalPath);if err!=nil{return journal,err};defer file.Close()
	data,err:=io.ReadAll(io.LimitReader(file,maxMasterNATSJournalBytes+1));if err!=nil{return journal,err}
	if len(data)==0 || len(data)>maxMasterNATSJournalBytes{return journal,errors.New("Master NATS activation journal is empty or oversized")}
	journal,err=decodeMasterNATSActivationJournal(data)
	if err!=nil{return journal,err}
	return journal,nil
}

// decodeMasterNATSActivationJournal decodes and validates a Master NATS activation journal.
func decodeMasterNATSActivationJournal(data []byte)(masterNATSActivationJournal,error){
	var journal masterNATSActivationJournal
	if len(data)==0 || len(data)>maxMasterNATSJournalBytes{return journal,errors.New("Master NATS activation journal is empty or oversized")}
	decoder:=json.NewDecoder(bytes.NewReader(data));decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&journal);err!=nil{return journal,errors.New("Master NATS activation journal is malformed")}
	var trailing any;if err:=decoder.Decode(&trailing);err!=io.EOF{return journal,errors.New("Master NATS activation journal contains trailing data")}
	if err:=validateMasterNATSActivationJournal(journal);err!=nil{return journal,err}
	return journal,nil
}

// validateMasterNATSActivationJournal validates the state and fields of a Master NATS activation journal.
func validateMasterNATSActivationJournal(journal masterNATSActivationJournal) error {
	if journal.Version!=1 || journal.DeploymentID=="" || journal.NodeID=="" || journal.CreatedAt.IsZero() ||
		len(journal.ServerFingerprint)!=64 || len(journal.ClientFingerprint)!=64 || len(journal.PreviousEnvironment)==0 ||
		(journal.PreviousUnitFileState!="enabled" && journal.PreviousUnitFileState!="disabled") || journal.PreviousActiveState!="active" {
		return errors.New("Master NATS activation journal fields are invalid")
	}
	if decoded,err:=hex.DecodeString(journal.ServerFingerprint);err!=nil || len(decoded)!=32{return errors.New("Master NATS journal server fingerprint is invalid")}
	if decoded,err:=hex.DecodeString(journal.ClientFingerprint);err!=nil || len(decoded)!=32{return errors.New("Master NATS journal client fingerprint is invalid")}
	if setting,err:=masterNATSSetting(journal.PreviousEnvironment);err!=nil || setting!="false"{return errors.New("Master NATS activation journal does not contain a disabled prior environment")}
	return nil
}

// removeMasterNATSActivationJournal removes the completed Master NATS activation journal.
func removeMasterNATSActivationJournal()error{
	if err:=ensureNoSymlinkPath("/etc/euryphos");err!=nil{return err}
	info,err:=os.Lstat(masterNATSActivationJournalPath)
	if errors.Is(err,os.ErrNotExist){return removeSystemActivationPermit(masterNATSActivationPermitName)};if err!=nil{return err}
	if !info.Mode().IsRegular() || info.Mode().Perm()!=0600{return errors.New("refusing to remove an unprotected Master NATS activation journal")}
	if !masterNATSPathOwnedByRoot(masterNATSActivationJournalPath){return errors.New("refusing to remove a non-root-owned Master NATS activation journal")}
	if err:=os.Remove(masterNATSActivationJournalPath);err!=nil{return err}
	d,err:=os.Open("/etc/euryphos");if err!=nil{return err};defer d.Close()
	if err:=d.Sync();err!=nil{return err}
	return removeSystemActivationPermit(masterNATSActivationPermitName)
}

// masterNATSSystemdState returns the systemd state of the Master NATS service.
func masterNATSSystemdState()(string,string,error){
	unit,err:=natsSystemctlOutput("show",masterNATSActivationService,"--property=UnitFileState","--value");if err!=nil{return "","",err}
	active,err:=natsSystemctlOutput("show",masterNATSActivationService,"--property=ActiveState","--value");if err!=nil{return "","",err}
	load,err:=natsSystemctlOutput("show",masterNATSActivationService,"--property=LoadState","--value");if err!=nil{return "","",err}
	if strings.TrimSpace(load)!="loaded"{return "","",errors.New("Euryphos systemd service is not loaded")}
	return strings.TrimSpace(unit),strings.TrimSpace(active),nil
}

type masterNATSHealthTarget struct {
	URL string
	DialAddress string
	ServerName string
}

// masterNATSHTTPSHealthTarget derives a local, explicit HTTPS probe from the
// same protected listener identity used by the HTTPS-only Server. It never
// falls back to the retired HTTP/API_LISTEN port.
func masterNATSHTTPSHealthTarget(envData []byte) (masterNATSHealthTarget, error) {
	var target masterNATSHealthTarget
	values, err := parseMasterEnvironment(envData)
	if err != nil {
		return target, fmt.Errorf("parse protected Master HTTPS environment: %w", err)
	}
	listen := values["EURYPHOS_HTTPS_LISTEN"]
	serverName := values["EURYPHOS_HTTPS_SERVER_NAME"]
	if listen == "" || serverName == "" {
		return target, errors.New("protected Master environment must contain explicit EURYPHOS_HTTPS_LISTEN and EURYPHOS_HTTPS_SERVER_NAME settings")
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil || host == "" || port == "" {
		return target, errors.New("EURYPHOS_HTTPS_LISTEN must be an explicit IPv4:port address")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return target, errors.New("EURYPHOS_HTTPS_LISTEN must use a specific IPv4 address")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 || portNumber == 80 {
		return target, errors.New("EURYPHOS_HTTPS_LISTEN must use a valid TCP port other than port 80")
	}
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS, Service:"master"}
	if serverIP := net.ParseIP(serverName); serverIP != nil {
		identity.IPAddresses = []string{serverIP.String()}
	} else {
		identity.DNSNames = []string{serverName}
	}
	if err := identity.Validate(); err != nil {
		return target, fmt.Errorf("validate configured Master HTTPS identity: %w", err)
	}
	target.ServerName = serverName
	target.DialAddress = net.JoinHostPort(ip.String(), port)
	target.URL = "https://" + net.JoinHostPort(serverName, port) + "/api/health"
	return target, nil
}

// masterNATSHTTPSHealthTLSConfig builds the same authenticated TLS 1.3
// hybrid profile as the browser listener and pins the expected leaf fingerprint.
// A standalone self-signed browser leaf is trusted only as that explicit leaf;
// otherwise the configured customer/Euryphos trust bundle is mandatory.
func masterNATSHTTPSHealthTLSConfig(store *pki.ProtectedStore, serverName string, now time.Time) (*tls.Config, string, error) {
	if store == nil || now.IsZero() {
		return nil, "", errors.New("protected PKI store and validation time are required for Master HTTPS health verification")
	}
	identity := pki.Identity{Purpose:pki.PurposeBrowserHTTPS, Service:"master"}
	if serverIP := net.ParseIP(serverName); serverIP != nil {
		identity.IPAddresses = []string{serverIP.String()}
	} else {
		identity.DNSNames = []string{serverName}
	}
	if err := identity.Validate(); err != nil {
		return nil, "", fmt.Errorf("validate Master HTTPS health identity: %w", err)
	}
	keyPEM, err := store.ReadMasterKey()
	if err != nil {
		return nil, "", fmt.Errorf("read protected Master HTTPS private key: %w", err)
	}
	defer zero(keyPEM)
	certPEM, err := store.ReadMasterCertificate()
	if err != nil {
		return nil, "", fmt.Errorf("read protected Master HTTPS certificate: %w", err)
	}
	rootsPEM, rootsErr := store.ReadTrustedRoots()
	var metadata pki.CertificateMetadata
	selfSigned := false
	switch {
	case rootsErr == nil:
		metadata, err = pki.ValidateIdentityCertificate(certPEM, keyPEM, rootsPEM, identity, now)
		if err != nil {
			metadata, err = pki.ValidateSelfSignedBrowserCertificate(certPEM, keyPEM, identity, now)
			selfSigned = err == nil
		}
	case isPKIPathMissing(rootsErr):
		metadata, err = pki.ValidateSelfSignedBrowserCertificate(certPEM, keyPEM, identity, now)
		selfSigned = err == nil
	default:
		return nil, "", fmt.Errorf("read protected Master HTTPS trust roots: %w", rootsErr)
	}
	if err != nil {
		return nil, "", fmt.Errorf("validate the installed Master HTTPS identity for the local readiness probe: %w", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || len(pair.Certificate) == 0 {
		return nil, "", errors.New("installed Master HTTPS certificate/key pair is malformed")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, "", fmt.Errorf("parse installed Master HTTPS leaf: %w", err)
	}
	rootPool := x509.NewCertPool()
	if selfSigned {
		rootPool.AddCert(leaf)
	} else if !rootPool.AppendCertsFromPEM(rootsPEM) {
		return nil, "", errors.New("installed Master HTTPS trust bundle contains no usable roots")
	}
	return &tls.Config{
		MinVersion:tls.VersionTLS13,
		MaxVersion:tls.VersionTLS13,
		CurvePreferences:[]tls.CurveID{tls.X25519MLKEM768},
		RootCAs:rootPool,
		ServerName:serverName,
		NextProtos:[]string{"http/1.1"},
	}, metadata.FingerprintSHA256, nil
}

// waitForMasterHealth waits until the HTTPS-only Master health endpoint
// reports the expected messaging state over a locally pinned connection.
func waitForMasterHealth(expected string, timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("Master HTTPS health timeout must be positive")
	}
	envData, err := readProtectedMasterEnvironment()
	if err != nil {
		return err
	}
	target, err := masterNATSHTTPSHealthTarget(envData)
	if err != nil {
		return err
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	tlsConfig, expectedFingerprint, err := masterNATSHTTPSHealthTLSConfig(store, target.ServerName, time.Now().UTC())
	if err != nil {
		return err
	}
	dialer := &net.Dialer{Timeout:3*time.Second, KeepAlive:30*time.Second}
	transport := &http.Transport{
		Proxy:nil,
		TLSClientConfig:tlsConfig,
		DialContext:func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", target.DialAddress)
		},
		DisableKeepAlives:true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport:transport,
		Timeout:3*time.Second,
		CheckRedirect:func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
		if requestErr != nil {
			last = requestErr.Error()
		} else {
			response, doErr := client.Do(request)
			if doErr != nil {
				last = doErr.Error()
			} else {
				var body struct {
					Status string `json:"status"`
					Messaging string `json:"messaging"`
				}
				decodeErr := json.NewDecoder(io.LimitReader(response.Body,16<<10)).Decode(&body)
				closeErr := response.Body.Close()
				fingerprintMatches := false
				if response.TLS != nil && len(response.TLS.PeerCertificates) > 0 {
					sum := sha256.Sum256(response.TLS.PeerCertificates[0].Raw)
					fingerprintMatches = strings.EqualFold(hex.EncodeToString(sum[:]), expectedFingerprint)
				}
				if response.StatusCode == http.StatusOK && decodeErr == nil && closeErr == nil &&
					body.Status == "ok" && body.Messaging == expected && fingerprintMatches {
					cancel()
					return nil
				}
				last = fmt.Sprintf("HTTPS %s returned HTTP %d status=%q messaging=%q fingerprint_match=%t decode=%v close=%v",
					target.URL,response.StatusCode,body.Status,body.Messaging,fingerprintMatches,decodeErr,closeErr)
			}
		}
		cancel()
		time.Sleep(400*time.Millisecond)
	}
	return fmt.Errorf("Master HTTPS health endpoint did not report messaging=%s before timeout: %s", expected,last)
}

type masterNATSInspection struct {
	JournalPending bool `json:"journal_pending"`
	EnvironmentEnabled bool `json:"environment_enabled"`
	Service string `json:"service"`
	UnitFileState string `json:"unit_file_state"`
	ActiveState string `json:"active_state"`
	Messaging string `json:"messaging"`
	ServerFingerprint string `json:"server_fingerprint,omitempty"`
	ClientFingerprint string `json:"client_fingerprint,omitempty"`
}

// runInspectMasterNATS inspects the current Master NATS activation state.
func runInspectMasterNATS(args []string) error {
	if os.Geteuid()!=0 { return errors.New("Master NATS inspection requires root privileges") }
	if len(args)!=0 { return errors.New("usage: euryphos-pki inspect-master-nats") }
	envData,err:=readProtectedMasterEnvironment()
	if err!=nil{return err}
	setting,err:=masterNATSSetting(envData)
	if err!=nil{return err}
	unit,active,err:=masterNATSSystemdState()
	if err!=nil{return err}
	result:=masterNATSInspection{
		Service:masterNATSActivationService,UnitFileState:unit,ActiveState:active,
		EnvironmentEnabled:setting=="true",Messaging:"unknown",
	}
	journal,journalErr:=readMasterNATSActivationJournal()
	if journalErr==nil {
		result.JournalPending=true
		result.ServerFingerprint=journal.ServerFingerprint
		result.ClientFingerprint=journal.ClientFingerprint
	} else if !errors.Is(journalErr,os.ErrNotExist) {
		return fmt.Errorf("inspect Master NATS activation journal: %w",journalErr)
	}
	if !result.JournalPending {
		expected:="disabled"
		if result.EnvironmentEnabled { expected="nats-mtls" }
		if waitForMasterHealth(expected,2*time.Second)==nil { result.Messaging=expected }
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

// runRecoverMasterNATS recovers an interrupted Master NATS activation.
func runRecoverMasterNATS(args []string)error{
	if os.Geteuid()!=0{return errors.New("Master NATS recovery requires root privileges")}
	preStart:=len(args)==1 && args[0]=="--pre-start"
	if len(args)>0 && !preStart{return errors.New("usage: euryphos-pki recover-master-nats [--pre-start]")}
	journal,err:=readMasterNATSActivationJournal()
	if errors.Is(err,os.ErrNotExist){
		present,permitErr:=systemActivationPermitExists(masterNATSActivationPermitName)
		if permitErr!=nil{return permitErr}
		if present{return errors.New("orphaned Master NATS activation permit exists without its durable journal")}
		return json.NewEncoder(os.Stdout).Encode(masterNATSRecoveryReceipt{Service:masterNATSActivationService,State:"no_pending_activation"})
	}
	if err!=nil{return fmt.Errorf("read Master NATS activation journal: %w",err)}
	if preStart {
		journalBytes,marshalErr:=json.Marshal(journal);if marshalErr!=nil{return marshalErr}
		currentEnvironment,environmentErr:=readProtectedMasterEnvironment()
		if environmentErr!=nil{return fmt.Errorf("read current Master environment for activation permit: %w",environmentErr)}
		consumed,permitErr:=consumeSystemActivationPermit(masterNATSActivationPermitName,journalBytes,currentEnvironment,time.Now().UTC())
		if permitErr!=nil && !errors.Is(permitErr,errActivationPermitContextMismatch){return fmt.Errorf("Master NATS pre-start permit was rejected: %w",permitErr)}
		if consumed{return json.NewEncoder(os.Stdout).Encode(masterNATSRecoveryReceipt{Service:masterNATSActivationService,State:"authorized_activation_start"})}
		// No permit means interrupted/rebooted activation. A context mismatch
		// means rollback already restored the prior disabled environment.
	}
	if err:=writeProtectedMasterEnvironment(journal.PreviousEnvironment);err!=nil{return fmt.Errorf("restore previous Euryphos environment: %w",err)}
	restoredEnv,verifyErr:=readProtectedMasterEnvironment()
	if verifyErr!=nil || !bytes.Equal(restoredEnv,journal.PreviousEnvironment){return fmt.Errorf("restored Euryphos environment did not match the exact journaled bytes (read=%v)",verifyErr)}
	if !preStart{
		if err:=runNATSSystemctl("restart",masterNATSActivationService);err!=nil{return fmt.Errorf("restore previous Master service state; restart failed and journal retained: %w",err)}
		if err:=waitForMasterHealth("disabled",20*time.Second);err!=nil{return fmt.Errorf("restore previous Master service health failed; journal retained: %w",err)}
		unit,active,stateErr:=masterNATSSystemdState()
		if stateErr!=nil || unit!=journal.PreviousUnitFileState || active!=journal.PreviousActiveState {
			return fmt.Errorf("restored Master service state does not match the journal (enabled=%q active=%q err=%v); journal retained",unit,active,stateErr)
		}
	}
	if err:=removeMasterNATSActivationJournal();err!=nil{return fmt.Errorf("previous environment restored but journal cleanup failed: %w",err)}
	state:="restored_previous_environment"
	if preStart{state="restored_before_service_start"}
	return json.NewEncoder(os.Stdout).Encode(masterNATSRecoveryReceipt{Recovered:true,Service:masterNATSActivationService,State:state})
}
