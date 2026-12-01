//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type renewalCSRResponse struct {
	OperationID          string                 `json:"operation_id"`
	CSRPEM               string                 `json:"csr_pem"`
	PreviousCertificate  pki.CertificateMetadata `json:"previous_certificate"`
}

func runCreateRenewalCSR(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki create-renewal-csr < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	result, err := createLeafRenewalCSR(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func runIssueRenewalCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki issue-renewal-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	metadata, err := issueRenewalCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

func runStageRenewalCertificate(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki stage-renewal-certificate < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	metadata, err := stageRenewalCertificate(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(metadata)
}

func validateRenewalIdentity(identity pki.Identity) error {
	switch identity.Purpose {
	case pki.PurposeBrowserHTTPS:
		return validateMasterIdentity(identity)
	case pki.PurposeInternalServiceServer, pki.PurposeInternalServiceClient:
		return validateInternalServiceIdentity(identity)
	default:
		return errors.New("leaf renewal currently supports Master browser and internal service identities only")
	}
}

// createLeafRenewalCSR creates a new target-held key and CSR in a root-only
// pending slot. The live key/certificate pair is read and validated but never
// written. The operation ID makes retries return the same pending CSR.
func createLeafRenewalCSR(store *pki.ProtectedStore, request helperRequest, now time.Time) (renewalCSRResponse, error) {
	var response renewalCSRResponse
	if store == nil {
		return response, errors.New("PKI store is not configured")
	}
	if err := validateRenewalIdentity(request.Identity); err != nil {
		return response, err
	}
	if !pki.ValidPendingLeafOperationID(request.OperationID) {
		return response, errors.New("a 128-bit lowercase hexadecimal renewal operation ID is required")
	}
	if now.IsZero() {
		return response, errors.New("renewal preparation time is required")
	}
	active, _, err := inspectActiveRenewalIdentity(store, request.Identity, now)
	if err != nil {
		return response, fmt.Errorf("validate current active certificate before renewal: %w", err)
	}

	existing, err := store.ReadPendingLeaf(request.OperationID)
	if err == nil {
		defer zero(existing.PrivateKeyPEM)
		if !reflect.DeepEqual(existing.Record.Identity, request.Identity) ||
			existing.Record.PreviousFingerprintSHA256 != active.FingerprintSHA256 {
			return response, errors.New("renewal operation ID is already bound to a different identity or active certificate")
		}
		return renewalCSRResponse{
			OperationID: request.OperationID,
			CSRPEM: string(existing.CSRPEM),
			PreviousCertificate: active,
		}, nil
	}
	if !isPKIPathMissing(err) {
		return response, fmt.Errorf("inspect existing renewal operation: %w", err)
	}

	generated, err := pki.GenerateServiceCSR(request.Identity)
	if err != nil {
		return response, err
	}
	defer zero(generated.PrivateKeyPEM)
	if err := store.CreatePendingLeaf(
		request.OperationID, request.Identity, active.FingerprintSHA256,
		generated.PrivateKeyPEM, generated.CSRPEM, now,
	); err != nil {
		return response, fmt.Errorf("create protected pending renewal slot: %w", err)
	}
	return renewalCSRResponse{
		OperationID: request.OperationID,
		CSRPEM: string(generated.CSRPEM),
		PreviousCertificate: active,
	}, nil
}

// issueRenewalCertificate uses the online intermediate key only inside the
// root-only helper. It stages the resulting candidate and never changes the
// active certificate or key.
func issueRenewalCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	material, active, trust, err := loadRenewalMaterial(store, request, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}
	defer zero(material.PrivateKeyPEM)

	existing, readErr := store.ReadPendingLeafCertificate(request.OperationID)
	if readErr == nil {
		metadata, validateErr := validateRenewalCandidate(existing, material.PrivateKeyPEM, trust, request.Identity, active, now)
		if validateErr != nil {
			return pki.CertificateMetadata{}, fmt.Errorf("existing staged renewal certificate is invalid: %w", validateErr)
		}
		return metadata, nil
	}
	if !isPKIPathMissing(readErr) {
		return pki.CertificateMetadata{}, fmt.Errorf("inspect staged renewal certificate: %w", readErr)
	}

	caChain, err := store.ReadCAChain()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read issuing CA chain: %w", err)
	}
	intermediateKey, err := store.ReadIntermediateKey()
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("read root-only online intermediate key: %w", err)
	}
	defer zero(intermediateKey)
	_, intermediatePEM, err := pki.ValidateIntermediateBundle(caChain, intermediateKey, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate active issuing CA: %w", err)
	}
	leafPEM, err := pki.IssueServiceCertificate(intermediatePEM, intermediateKey, material.CSRPEM, request.Identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("issue renewal leaf: %w", err)
	}
	candidateChain := append(append([]byte(nil), leafPEM...), intermediatePEM...)
	metadata, err := validateRenewalCandidate(candidateChain, material.PrivateKeyPEM, trust, request.Identity, active, now)
	if err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("validate newly issued renewal leaf: %w", err)
	}
	if err := store.StorePendingLeafCertificate(request.OperationID, candidateChain); err != nil {
		// A concurrent identical helper invocation may have published first.
		existing, readErr := store.ReadPendingLeafCertificate(request.OperationID)
		if readErr != nil || !bytes.Equal(existing, candidateChain) {
			return pki.CertificateMetadata{}, fmt.Errorf("store staged renewal certificate: %w", err)
		}
	}
	return metadata, nil
}

// stageRenewalCertificate accepts a customer-signed public chain for the
// pending target-held key. Trust-root replacement is deliberately excluded.
func stageRenewalCertificate(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.CertificateMetadata, error) {
	if len(request.TrustBundlePEM) != 0 {
		return pki.CertificateMetadata{}, errors.New("renewal staging cannot replace trust roots; CA trust changes require a separate approved operation")
	}
	material, active, trust, err := loadRenewalMaterial(store, request, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}
	defer zero(material.PrivateKeyPEM)
	if len(request.CertificateChainPEM) == 0 || len(request.CertificateChainPEM) > pki.MaxPEMBytes {
		return pki.CertificateMetadata{}, errors.New("customer-signed renewal chain is empty or oversized")
	}
	metadata, err := validateRenewalCandidate(request.CertificateChainPEM, material.PrivateKeyPEM, trust, request.Identity, active, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}
	if err := store.StorePendingLeafCertificate(request.OperationID, request.CertificateChainPEM); err != nil {
		return pki.CertificateMetadata{}, fmt.Errorf("store customer-signed renewal candidate without replacing staged material: %w", err)
	}
	return metadata, nil
}

func loadRenewalMaterial(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.PendingLeafMaterial, pki.CertificateMetadata, []byte, error) {
	var empty pki.PendingLeafMaterial
	if store == nil {
		return empty, pki.CertificateMetadata{}, nil, errors.New("PKI store is not configured")
	}
	if err := validateRenewalIdentity(request.Identity); err != nil {
		return empty, pki.CertificateMetadata{}, nil, err
	}
	if !pki.ValidPendingLeafOperationID(request.OperationID) {
		return empty, pki.CertificateMetadata{}, nil, errors.New("a valid renewal operation ID is required")
	}
	material, err := store.ReadPendingLeaf(request.OperationID)
	if err != nil {
		return empty, pki.CertificateMetadata{}, nil, fmt.Errorf("read protected pending renewal slot: %w", err)
	}
	if !reflect.DeepEqual(material.Record.Identity, request.Identity) {
		zero(material.PrivateKeyPEM)
		return empty, pki.CertificateMetadata{}, nil, errors.New("renewal operation identity does not match the protected pending record")
	}
	active, trust, err := inspectActiveRenewalIdentity(store, request.Identity, now)
	if err != nil {
		zero(material.PrivateKeyPEM)
		return empty, pki.CertificateMetadata{}, nil, fmt.Errorf("revalidate current active identity before staging: %w", err)
	}
	if material.Record.PreviousFingerprintSHA256 != active.FingerprintSHA256 {
		zero(material.PrivateKeyPEM)
		return empty, pki.CertificateMetadata{}, nil, errors.New("active certificate changed after renewal preparation; this pending operation is stale")
	}
	return material, active, trust, nil
}

func inspectActiveRenewalIdentity(store *pki.ProtectedStore, identity pki.Identity, now time.Time) (pki.CertificateMetadata, []byte, error) {
	if now.IsZero() {
		return pki.CertificateMetadata{}, nil, errors.New("renewal validation time is required")
	}
	var key, certificate []byte
	var err error
	switch identity.Purpose {
	case pki.PurposeBrowserHTTPS:
		key, err = store.ReadMasterKey()
		if err == nil {
			certificate, err = store.ReadMasterCertificate()
		}
	case pki.PurposeInternalServiceServer, pki.PurposeInternalServiceClient:
		key, err = store.ReadIdentityKey(identity)
		if err == nil {
			certificate, err = store.ReadIdentityCertificate(identity)
		}
	default:
		return pki.CertificateMetadata{}, nil, errors.New("unsupported renewal identity purpose")
	}
	if err != nil {
		zero(key)
		return pki.CertificateMetadata{}, nil, fmt.Errorf("read active identity key/certificate: %w", err)
	}
	defer zero(key)
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		return pki.CertificateMetadata{}, nil, fmt.Errorf("read current explicit trust roots: %w", err)
	}
	metadata, err := pki.ValidateIdentityCertificate(certificate, key, trust, identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, nil, err
	}
	return metadata, trust, nil
}

func validateRenewalCandidate(chain, key, trust []byte, identity pki.Identity, active pki.CertificateMetadata, now time.Time) (pki.CertificateMetadata, error) {
	metadata, err := pki.ValidateIdentityCertificate(chain, key, trust, identity, now)
	if err != nil {
		return pki.CertificateMetadata{}, err
	}
	if metadata.FingerprintSHA256 == active.FingerprintSHA256 {
		return pki.CertificateMetadata{}, errors.New("renewal candidate is identical to the active certificate")
	}
	if !metadata.NotAfter.After(active.NotAfter) {
		return pki.CertificateMetadata{}, errors.New("renewal candidate must expire later than the active certificate")
	}
	return metadata, nil
}
