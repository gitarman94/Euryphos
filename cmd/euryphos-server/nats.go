package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"

	"github.com/gitarman94/euryphos/internal/natsclient"
	"github.com/gitarman94/euryphos/internal/pki"
	"github.com/nats-io/nats.go"
)

func natsEnabledFromEnvironment() (bool, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("EURYPHOS_NATS_ENABLED"))) {
	case "", "false", "0", "no":
		return false, nil
	case "true", "1", "yes":
		return true, nil
	default:
		return false, errors.New("EURYPHOS_NATS_ENABLED must be true or false")
	}
}

func loadMasterNATSConnection(manifestPath string) (*nats.Conn, error) {
	info, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("inspect deployment manifest for Master NATS identity: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() <= 0 || info.Size() > 1<<20 {
		return nil, errors.New("deployment manifest is not a protected regular file")
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read deployment manifest for Master NATS identity: %w", err)
	}
	var manifest deploymentManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("decode deployment manifest for Master NATS identity: %w", err)
	}
	if err := manifest.validate(); err != nil {
		return nil, fmt.Errorf("validate deployment manifest for Master NATS identity: %w", err)
	}

	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up Euryphos service group for protected PKI access: %w", err)
	}
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Euryphos service group has an invalid numeric ID")
	}
	natsGroup, err := user.LookupGroup("nats")
	if err != nil {
		return nil, fmt.Errorf("look up NATS service group for protected PKI access: %w", err)
	}
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("NATS service group has an invalid numeric ID")
	}
	store, err := pki.NewProtectedStoreWithServiceGroups(
		pki.SystemPKIRoot, 0, 0, uint32(serviceGID), uint32(natsGID),
	)
	if err != nil {
		return nil, fmt.Errorf("configure protected PKI store for Master NATS client: %w", err)
	}
	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
	}
	privateKey, err := store.ReadIdentityKey(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Master-to-NATS client key: %w", err)
	}
	defer zeroNATSSecret(privateKey)
	certificate, err := store.ReadIdentityCertificate(identity)
	if err != nil {
		return nil, fmt.Errorf("read protected Master-to-NATS client certificate: %w", err)
	}
	trustRoots, err := store.ReadTrustedRoots()
	if err != nil {
		return nil, fmt.Errorf("read trusted roots for Master-to-NATS TLS: %w", err)
	}
	serverURL := natsclient.DefaultServerURL
	serverName := ""
	brokerIdentities := []string{"spiffe://euryphos/" + manifest.DeploymentID + "/" + manifest.MasterNodeID + "/nats"}
	if manifest.NATS != nil {
		serverURL = manifest.NATS.Endpoint
		serverName = manifest.NATS.ServerName
		brokerIdentities = append([]string(nil), manifest.NATS.BrokerIdentities...)
	}
	connection, err := natsclient.ConnectAndProbe(natsclient.Config{
		DeploymentID: manifest.DeploymentID,
		NodeID: manifest.MasterNodeID,
		ServerURL: serverURL,
		ServerName: serverName,
		BrokerIdentities: brokerIdentities,
		ClientCertificatePEM: certificate,
		ClientPrivateKeyPEM: privateKey,
		TrustedRootsPEM: trustRoots,
	})
	if err != nil {
		return nil, fmt.Errorf("establish and verify Master-to-NATS mTLS connection: %w", err)
	}
	return connection, nil
}

func zeroNATSSecret(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
