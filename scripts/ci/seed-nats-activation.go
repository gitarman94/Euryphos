//go:build linux

// Command seed-nats-activation creates ephemeral PKI material for the
// disposable Debian/systemd installer integration test. The private offline
// root key exists only in this process; no test key or CA is installed on a
// persistent development or production host.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type activationFixture struct {
	Identity                  pki.Identity `json:"identity"`
	ServerFingerprint         string       `json:"server_fingerprint"`
	MasterClientFingerprint   string       `json:"master_client_fingerprint"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-nats-activation:", err)
		os.Exit(1)
	}
}

func run() error {
	if os.Geteuid() != 0 {
		return errors.New("must run as root inside the disposable systemd target")
	}
	if len(os.Args) != 4 {
		return errors.New("usage: seed-nats-activation <deployment-id> <master-node-id> <ingress-ip>")
	}
	deploymentID, nodeID, ingressIP := strings.TrimSpace(os.Args[1]), strings.TrimSpace(os.Args[2]), strings.TrimSpace(os.Args[3])
	parsedIP := net.ParseIP(ingressIP)
	if deploymentID == "" || nodeID == "" || parsedIP == nil || parsedIP.To4() == nil || !parsedIP.IsGlobalUnicast() {
		return errors.New("deployment, node and explicit local ingress IPv4 values are required")
	}
	now := time.Now().UTC()

	serviceGroup, err := user.LookupGroup("euryphos")
	if err != nil { return fmt.Errorf("lookup euryphos group: %w", err) }
	serviceGID, err := strconv.ParseUint(serviceGroup.Gid, 10, 32)
	if err != nil { return errors.New("invalid euryphos group ID") }
	natsGroup, err := user.LookupGroup("nats")
	if err != nil { return fmt.Errorf("lookup nats group: %w", err) }
	natsGID, err := strconv.ParseUint(natsGroup.Gid, 10, 32)
	if err != nil { return errors.New("invalid nats group ID") }
	store, err := pki.NewSystemProtectedStoreWithServiceGroups(uint32(serviceGID), uint32(natsGID))
	if err != nil { return err }
	if err := store.EnsureLayout(); err != nil { return fmt.Errorf("ensure protected PKI layout: %w", err) }

	// Create a short-lived test-only offline root, sign the target-held
	// intermediate CSR, then immediately discard the root private key.
	root, err := pki.GenerateRootCA(now)
	if err != nil { return fmt.Errorf("generate disposable test root: %w", err) }
	defer wipe(root.PrivateKeyPEM)
	intermediate, err := pki.GenerateIntermediateCSR()
	if err != nil { return fmt.Errorf("generate target intermediate: %w", err) }
	defer wipe(intermediate.PrivateKeyPEM)
	if err := store.StoreIntermediateKey(intermediate.PrivateKeyPEM); err != nil { return fmt.Errorf("store target intermediate key: %w", err) }
	if err := store.StoreIntermediateCSR(intermediate.CSRPEM); err != nil { return fmt.Errorf("store target intermediate CSR: %w", err) }
	intermediateCertificate, err := pki.SignIntermediateCSR(root.CertificatePEM, root.PrivateKeyPEM, intermediate.CSRPEM, now)
	if err != nil { return fmt.Errorf("sign target intermediate: %w", err) }
	chain := append(append([]byte(nil), intermediateCertificate...), root.CertificatePEM...)
	if err := store.StoreCAChain(chain, intermediate.PrivateKeyPEM, now); err != nil { return fmt.Errorf("store test issuing chain: %w", err) }
	if err := store.StoreTrustedRoots(root.CertificatePEM, now); err != nil { return fmt.Errorf("store test trust root: %w", err) }

	identity := pki.Identity{
		Purpose: pki.PurposeInternalServiceServer,
		Service: "nats",
		DeploymentID: deploymentID,
		NodeID: nodeID,
		DNSNames: []string{"nats.euryphos.invalid"},
		IPAddresses: []string{"127.0.0.1", parsedIP.String()},
	}
	if err := identity.Validate(); err != nil { return fmt.Errorf("validate NATS server identity: %w", err) }
	masterIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "master",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	authIdentity := pki.Identity{
		Purpose: pki.PurposeInternalServiceClient,
		Service: "nats-auth",
		DeploymentID: deploymentID,
		NodeID: nodeID,
	}
	for _, serviceIdentity := range []pki.Identity{identity, masterIdentity, authIdentity} {
		if err := issueAndStore(store, serviceIdentity, intermediateCertificate, intermediate.PrivateKeyPEM, root.CertificatePEM, now); err != nil {
			return fmt.Errorf("provision %s service identity: %w", serviceIdentity.Service, err)
		}
	}

	crl, err := pki.CreateCertificateRevocationList(
		intermediateCertificate, intermediate.PrivateKeyPEM, nil, big.NewInt(1),
		now.Add(-time.Minute), now.Add(7*24*time.Hour),
	)
	if err != nil { return fmt.Errorf("create current test CRL: %w", err) }
	if err := store.StoreCertificateRevocationList(crl, now); err != nil { return fmt.Errorf("store current test CRL: %w", err) }
	serverCertificate, err := store.ReadIdentityCertificate(identity)
	if err != nil { return err }
	serverKey, err := store.ReadIdentityKey(identity)
	if err != nil { return err }
	defer wipe(serverKey)
	masterCertificate, err := store.ReadIdentityCertificate(masterIdentity)
	if err != nil { return err }
	masterKey, err := store.ReadIdentityKey(masterIdentity)
	if err != nil { return err }
	defer wipe(masterKey)
	serverMetadata, _, err := pki.ValidateIdentityCertificateWithCRL(serverCertificate, serverKey, root.CertificatePEM, crl, identity, now)
	if err != nil { return fmt.Errorf("validate installed NATS identity and CRL: %w", err) }
	masterMetadata, _, err := pki.ValidateIdentityCertificateWithCRL(masterCertificate, masterKey, root.CertificatePEM, crl, masterIdentity, now)
	if err != nil { return fmt.Errorf("validate installed Master client identity and CRL: %w", err) }

	return json.NewEncoder(os.Stdout).Encode(activationFixture{
		Identity: identity,
		ServerFingerprint: serverMetadata.FingerprintSHA256,
		MasterClientFingerprint: masterMetadata.FingerprintSHA256,
	})
}

func issueAndStore(
	store *pki.ProtectedStore,
	identity pki.Identity,
	intermediateCertificate, intermediateKey, trust []byte,
	now time.Time,
) error {
	request, err := pki.GenerateServiceCSR(identity)
	if err != nil { return err }
	defer wipe(request.PrivateKeyPEM)
	if err := store.StoreIdentityKey(identity, request.PrivateKeyPEM); err != nil { return err }
	if err := store.StoreIdentityCSR(identity, request.CSRPEM); err != nil { return err }
	leaf, err := pki.IssueServiceCertificate(intermediateCertificate, intermediateKey, request.CSRPEM, identity, now)
	if err != nil { return err }
	chain := append(append([]byte(nil), leaf...), intermediateCertificate...)
	if _, err := pki.ValidateIdentityCertificate(chain, request.PrivateKeyPEM, trust, identity, now); err != nil { return err }
	return store.StoreIdentityCertificate(identity, chain)
}

func wipe(value []byte) {
	for index := range value { value[index] = 0 }
}
