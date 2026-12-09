//go:build linux

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"time"
	"strings"

	"github.com/gitarman94/euryphos/internal/pki"
)

type renewalCSRResponse struct {
	OperationID          string                 `json:"operation_id"`
	CSRPEM               string                 `json:"csr_pem"`
	PreviousCertificate  pki.CertificateMetadata `json:"previous_certificate"`
}

// runCreateRenewalCSR creates a certificate request for a staged leaf renewal.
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

// runIssueRenewalCertificate issues the certificate for an approved staged renewal.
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

// runStageRenewalCertificate stages a renewal certificate without replacing the active identity.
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

// validateRenewalIdentity validates a requested certificate renewal identity.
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

// loadRenewalMaterial loads the staged renewal certificate and private key material.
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

// inspectActiveRenewalIdentity inspects the currently active leaf certificate identity.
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

// validateRenewalCandidate validates the staged renewal against the active identity.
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

 
type renewalInspection struct {
	OperationID                 string                   `json:"operation_id"`
	Identity                    pki.Identity             `json:"identity"`
	CreatedAt                   time.Time                `json:"created_at"`
	PreviousFingerprintSHA256   string                   `json:"previous_fingerprint_sha256"`
	ActiveCertificate          *pki.CertificateMetadata `json:"active_certificate,omitempty"`
	PreviousCertificate        *pki.CertificateMetadata `json:"previous_certificate,omitempty"`
	ActiveMatches              bool                     `json:"active_matches"`
	CSRPEM                     string                   `json:"csr_pem,omitempty"`
	CandidatePresent           bool                     `json:"candidate_present"`
	CandidateCertificate       *pki.CertificateMetadata `json:"candidate_certificate,omitempty"`
	Approval                   *pki.PendingLeafApproval `json:"approval,omitempty"`
	Activation                 *pki.PendingLeafActivation `json:"activation,omitempty"`
	State                      string                   `json:"state"`
	Detail                     string                   `json:"detail,omitempty"`
}

type renewalApprovalRequest struct {
	OperationID                  string `json:"operation_id"`
	ExpectedPreviousFingerprint  string `json:"expected_previous_fingerprint"`
	ExpectedCandidateFingerprint string `json:"expected_candidate_fingerprint"`
}

type renewalApprovalDigestPayload struct {
	Domain                       string      `json:"domain"`
	OperationID                  string      `json:"operation_id"`
	Identity                     pki.Identity `json:"identity"`
	PreviousFingerprintSHA256    string      `json:"previous_fingerprint_sha256"`
	CandidateFingerprintSHA256   string      `json:"candidate_fingerprint_sha256"`
	CandidateSerialNumber        string      `json:"candidate_serial_number"`
	CandidateNotAfter            time.Time   `json:"candidate_not_after"`
	ApprovedAt                   time.Time   `json:"approved_at"`
}

// runInspectRenewal inspects the pending leaf certificate renewal.
func runInspectRenewal(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki inspect-renewal < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	result, err := inspectLeafRenewal(store, request.OperationID, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

// runApproveRenewal approves a validated staged leaf certificate renewal.
func runApproveRenewal(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki approve-renewal < request.json")
	}
	store, err := systemStore()
	if err != nil {
		return err
	}
	request, err := decodeRequest(os.Stdin)
	if err != nil {
		return err
	}
	approval, err := approveLeafRenewal(store, request, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(approval)
}

// inspectLeafRenewal inspects the durable state of a leaf renewal.
func inspectLeafRenewal(store *pki.ProtectedStore, operationID string, now time.Time) (renewalInspection, error) {
	var result renewalInspection
	if store == nil || !pki.ValidPendingLeafOperationID(operationID) || now.IsZero() {
		return result, errors.New("PKI store, valid operation ID and inspection time are required")
	}
	material, err := store.ReadPendingLeaf(operationID)
	if err != nil {
		return result, fmt.Errorf("read pending renewal operation: %w", err)
	}
	defer zero(material.PrivateKeyPEM)
	result.OperationID = operationID
	result.Identity = material.Record.Identity
	result.CreatedAt = material.Record.CreatedAt
	result.PreviousFingerprintSHA256 = material.Record.PreviousFingerprintSHA256
	result.CSRPEM = string(material.CSRPEM)
	result.State = "prepared"

	activation, activationErr := store.ReadPendingLeafActivation(operationID)
	if activationErr == nil {
		result.Activation = &activation
		return inspectPendingLeafActivation(store, material, activation, now, result)
	}
	if !isPKIPathMissing(activationErr) {
		result.State = "needs_inspection"
		result.Detail = "The target activation journal could not be read safely; inspect protected PKI ownership and permissions."
		return result, nil
	}

	active, trust, activeErr := inspectActiveRenewalIdentity(store, material.Record.Identity, now)
	if activeErr != nil {
		result.State = "stale"
		result.Detail = "The active certificate is no longer valid and available for renewal approval. A new operator review is required."
		return result, nil
	}
	result.ActiveCertificate = &active
	result.PreviousCertificate = &active
	if active.FingerprintSHA256 != material.Record.PreviousFingerprintSHA256 {
		result.State = "stale"
		result.Detail = "The active certificate fingerprint changed after this renewal operation was created."
		return result, nil
	}
	result.ActiveMatches = true

	candidate, candidateErr := store.ReadPendingLeafCertificate(operationID)
	if candidateErr != nil {
		if isPKIPathMissing(candidateErr) {
			return result, nil
		}
		result.State = "needs_inspection"
		result.Detail = "The staged candidate could not be read safely; inspect protected PKI file ownership and permissions."
		return result, nil
	}
	metadata, err := validateRenewalCandidate(candidate, material.PrivateKeyPEM, trust, material.Record.Identity, active, now)
	if err != nil {
		result.State = "invalid_candidate"
		result.Detail = "The staged certificate candidate no longer validates against the active trust chain and exact service identity."
		return result, nil
	}
	result.CandidatePresent = true
	result.CandidateCertificate = &metadata
	result.State = "staged"

	approval, approvalErr := store.ReadPendingLeafApproval(operationID)
	if approvalErr != nil && !isPKIPathMissing(approvalErr) {
		result.State = "needs_inspection"
		result.Detail = "The stored approval receipt is unreadable or inconsistent with the pending operation."
		return result, nil
	}
	if approvalErr == nil {
		if approval.PreviousFingerprintSHA256 != active.FingerprintSHA256 ||
			approval.CandidateFingerprintSHA256 != metadata.FingerprintSHA256 ||
			approval.CandidateSerialNumber != metadata.SerialNumber ||
			!approval.CandidateNotAfter.Equal(metadata.NotAfter) ||
			!pkiIdentityEqual(approval.Identity, material.Record.Identity) {
			result.State = "approval_mismatch"
			result.Detail = "The approval receipt does not match the currently staged candidate and active certificate."
			return result, nil
		}
		expectedDigest, err := renewalApprovalDigest(approval.OperationID, approval.Identity,
			approval.PreviousFingerprintSHA256, approval.CandidateFingerprintSHA256,
			approval.CandidateSerialNumber, approval.CandidateNotAfter, approval.ApprovedAt)
		if err != nil || expectedDigest != approval.ApprovalDigestSHA256 {
			result.State = "approval_mismatch"
			result.Detail = "The approval receipt digest does not match its public metadata."
			return result, nil
		}
		result.Approval = &approval
		result.State = "approved"
	}
	return result, nil
}

// approveLeafRenewal records approval for the staged leaf renewal.
func approveLeafRenewal(store *pki.ProtectedStore, request helperRequest, now time.Time) (pki.PendingLeafApproval, error) {
	var empty pki.PendingLeafApproval
	if store == nil || !pki.ValidPendingLeafOperationID(request.OperationID) ||
		!validFingerprintText(request.ExpectedPreviousFingerprint) ||
		!validFingerprintText(request.ExpectedCandidateFingerprint) || now.IsZero() {
		return empty, errors.New("valid pending operation, expected certificate fingerprints and approval time are required")
	}
	inspection, err := inspectLeafRenewal(store, request.OperationID, now)
	if err != nil {
		return empty, err
	}
	if inspection.State != "staged" && inspection.State != "approved" {
		return empty, fmt.Errorf("renewal cannot be approved while target state is %q", inspection.State)
	}
	if !inspection.ActiveMatches || inspection.ActiveCertificate == nil ||
		inspection.CandidateCertificate == nil ||
		inspection.PreviousFingerprintSHA256 != request.ExpectedPreviousFingerprint ||
		inspection.CandidateCertificate.FingerprintSHA256 != request.ExpectedCandidateFingerprint {
		return empty, errors.New("approval fingerprints do not match the currently active and staged certificates")
	}
	if inspection.State == "approved" && inspection.Approval != nil {
		return *inspection.Approval, nil
	}
	approvedAt := now.UTC()
	metadata := *inspection.CandidateCertificate
	digest, err := renewalApprovalDigest(request.OperationID, inspection.Identity,
		inspection.PreviousFingerprintSHA256, metadata.FingerprintSHA256,
		metadata.SerialNumber, metadata.NotAfter, approvedAt)
	if err != nil {
		return empty, err
	}
	approval := pki.PendingLeafApproval{
		Version: 1,
		OperationID: request.OperationID,
		Identity: inspection.Identity,
		PreviousFingerprintSHA256: inspection.PreviousFingerprintSHA256,
		CandidateFingerprintSHA256: metadata.FingerprintSHA256,
		CandidateSerialNumber: metadata.SerialNumber,
		CandidateNotAfter: metadata.NotAfter.UTC(),
		ApprovedAt: approvedAt,
		ApprovalDigestSHA256: digest,
	}
	if err := store.StorePendingLeafApproval(request.OperationID, approval); err != nil {
		// A lost SSH response after a successful write is a safe, identical retry.
		existing, readErr := store.ReadPendingLeafApproval(request.OperationID)
		if readErr != nil || existing.ApprovalDigestSHA256 != approval.ApprovalDigestSHA256 {
			return empty, fmt.Errorf("persist root-only renewal approval receipt: %w", err)
		}
		return existing, nil
	}
	return approval, nil
}

// renewalApprovalDigest calculates the digest of the renewal approval evidence.
func renewalApprovalDigest(operationID string, identity pki.Identity, previousFingerprint, candidateFingerprint, serial string, notAfter, approvedAt time.Time) (string, error) {
	payload := renewalApprovalDigestPayload{
		Domain: "euryphos-certificate-renewal-approval-v1",
		OperationID: operationID,
		Identity: identity,
		PreviousFingerprintSHA256: previousFingerprint,
		CandidateFingerprintSHA256: candidateFingerprint,
		CandidateSerialNumber: serial,
		CandidateNotAfter: notAfter.UTC(),
		ApprovedAt: approvedAt.UTC(),
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

// pkiIdentityEqual checks whether two PKI identities are equivalent.
func pkiIdentityEqual(left, right pki.Identity) bool {
	if left.Purpose != right.Purpose || left.Service != right.Service ||
		left.DeploymentID != right.DeploymentID || left.NodeID != right.NodeID ||
		len(left.DNSNames) != len(right.DNSNames) || len(left.IPAddresses) != len(right.IPAddresses) {
		return false
	}
	for i := range left.DNSNames {
		if left.DNSNames[i] != right.DNSNames[i] { return false }
	}
	for i := range left.IPAddresses {
		if left.IPAddresses[i] != right.IPAddresses[i] { return false }
	}
	return true
}

// validFingerprintText validates a normalized certificate fingerprint.
func validFingerprintText(value string) bool {
	if len(value) != 64 { return false }
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && value == strings.ToUpper(value)
}


// inspectPendingLeafActivation inspects the protected pending leaf activation state.
func inspectPendingLeafActivation(store *pki.ProtectedStore, material pki.PendingLeafMaterial, activation pki.PendingLeafActivation, now time.Time, result renewalInspection) (renewalInspection, error) {
	identity := material.Record.Identity
	if activation.OperationID != result.OperationID ||
		activation.PreviousFingerprintSHA256 != material.Record.PreviousFingerprintSHA256 ||
		!pkiIdentityEqual(activation.Identity, identity) {
		result.State = "needs_inspection"
		result.Detail = "The target activation journal does not match the protected pending renewal identity and previous fingerprint."
		return result, nil
	}
	current, err := store.MasterLeafFingerprint(identity, now)
	if err != nil {
		result.State = "needs_inspection"
		result.Detail = "The live Master identity could not be validated while inspecting its activation transaction."
		return result, nil
	}
	retained, err := store.PendingMasterActivationDirectoryFingerprint(result.OperationID, identity, now)
	if err != nil {
		result.State = "needs_inspection"
		result.Detail = "The retained activation directory could not be validated; automatic continuation is blocked."
		return result, nil
	}
	candidateChain, err := store.ReadPendingLeafCertificate(result.OperationID)
	if err != nil {
		result.State = "needs_inspection"
		result.Detail = "The staged candidate certificate is unavailable during activation inspection."
		return result, nil
	}
	trust, err := store.ReadTrustedRoots()
	if err != nil {
		result.State = "needs_inspection"
		result.Detail = "The explicit trust roots are unavailable during activation inspection."
		return result, nil
	}
	candidate, err := pki.ValidateIdentityCertificate(candidateChain, material.PrivateKeyPEM, trust, identity, now)
	if err != nil || candidate.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
		result.State = "needs_inspection"
		result.Detail = "The candidate certificate no longer matches the activation journal or protected pending key."
		return result, nil
	}
	var previous pki.CertificateMetadata
	var candidateDirectoryMetadata pki.CertificateMetadata
	switch {
	case current.FingerprintSHA256 == activation.PreviousFingerprintSHA256 &&
		retained.FingerprintSHA256 == activation.CandidateFingerprintSHA256:
		previous = current
		candidateDirectoryMetadata = retained
	case current.FingerprintSHA256 == activation.CandidateFingerprintSHA256 &&
		retained.FingerprintSHA256 == activation.PreviousFingerprintSHA256:
		previous = retained
		candidateDirectoryMetadata = current
	default:
		result.State = "needs_inspection"
		result.Detail = "Live and retained certificate fingerprints do not match either side of the recorded activation transaction."
		return result, nil
	}
	if candidateDirectoryMetadata.FingerprintSHA256 != candidate.FingerprintSHA256 ||
		!candidate.NotAfter.After(previous.NotAfter) {
		result.State = "needs_inspection"
		result.Detail = "The active/retained certificate pair is inconsistent with the approved staged candidate."
		return result, nil
	}
	approval, err := store.ReadPendingLeafApproval(result.OperationID)
	if err != nil || approval.PreviousFingerprintSHA256 != previous.FingerprintSHA256 ||
		approval.CandidateFingerprintSHA256 != candidate.FingerprintSHA256 ||
		approval.CandidateSerialNumber != candidate.SerialNumber ||
		!approval.CandidateNotAfter.Equal(candidate.NotAfter) ||
		!pkiIdentityEqual(approval.Identity, identity) {
		result.State = "needs_inspection"
		result.Detail = "The target approval receipt does not match the live and retained certificate pair."
		return result, nil
	}
	digest, err := renewalApprovalDigest(approval.OperationID, approval.Identity,
		approval.PreviousFingerprintSHA256, approval.CandidateFingerprintSHA256,
		approval.CandidateSerialNumber, approval.CandidateNotAfter, approval.ApprovedAt)
	if err != nil || digest != approval.ApprovalDigestSHA256 ||
		approval.ApprovalDigestSHA256 != activation.ApprovalDigestSHA256 {
		result.State = "needs_inspection"
		result.Detail = "The target approval digest does not match the activation transaction."
		return result, nil
	}
	result.ActiveCertificate = &current
	result.PreviousCertificate = &previous
	result.ActiveMatches = current.FingerprintSHA256 == previous.FingerprintSHA256
	result.CandidatePresent = true
	result.CandidateCertificate = &candidate
	result.Approval = &approval
	switch activation.State {
	case "active":
		if current.FingerprintSHA256 != activation.CandidateFingerprintSHA256 ||
			retained.FingerprintSHA256 != activation.PreviousFingerprintSHA256 {
			result.State = "needs_inspection"
			result.Detail = "Activation is recorded as complete but the live/retained certificate pair has changed."
			return result, nil
		}
		result.State = "activated"
	case "rolled_back":
		if current.FingerprintSHA256 != activation.PreviousFingerprintSHA256 ||
			retained.FingerprintSHA256 != activation.CandidateFingerprintSHA256 {
			result.State = "needs_inspection"
			result.Detail = "Rollback is recorded as complete but the previous/candidate directory pair has changed."
			return result, nil
		}
		result.State = "activation_rolled_back"
	case "rollback_failed":
		result.State = "activation_needs_inspection"
	default:
		result.State = "activation_pending"
	}
	result.Detail = activation.Detail
	return result, nil
}
