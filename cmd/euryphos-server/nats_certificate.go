package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type natsBootstrapCertificateResponse struct {
	ProtocolVersion  int    `json:"protocol_version"`
	ServerCRLProtocolVersion int `json:"server_crl_protocol_version,omitempty"`
	ServerCRLIssuerCertificatePEM string `json:"server_crl_issuer_certificate_pem,omitempty"`
	ServerCRLPEM string `json:"server_crl_pem,omitempty"`
	ServerCRLNumber string `json:"server_crl_number,omitempty"`
	ServerCRLThisUpdate time.Time `json:"server_crl_this_update,omitempty"`
	ServerCRLNextUpdate time.Time `json:"server_crl_next_update,omitempty"`
	ServerCRLRevokedCount int `json:"server_crl_revoked_count,omitempty"`
	Status           string `json:"status,omitempty"`
	DeviceID         string `json:"device_id,omitempty"`
	CertificateChain string `json:"certificate_chain_pem,omitempty"`
	FingerprintSHA256 string `json:"fingerprint_sha256,omitempty"`
	SerialNumber     string `json:"serial_number,omitempty"`
	IssuedAt         string `json:"issued_at,omitempty"`
	ExpiresAt        string `json:"expires_at,omitempty"`
	Idempotent       bool   `json:"idempotent"`
	Error            string `json:"error,omitempty"`
}

// validNATSBootstrapDeviceToken validates the one-time credential used for NATS device bootstrap.
func validNATSBootstrapDeviceToken(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

// processNATSBootstrapCertificateRequest accepts the second, one-time phase of
// restricted enrollment. The shared package credential only opens this narrow
// enrollment request/reply path; issuance is additionally bound to the
// per-device token returned for this exact device and to its UUID-bound CSR.
func (s *Server) processNATSBootstrapCertificateRequest(
	ctx context.Context,
	request *http.Request,
	input natsBootstrapRequest,
) ([]byte, error) {
	deny := func(code string) ([]byte, error) {
		s.auditNATSBootstrapFailure(ctx, request.RemoteAddr, code)
		return json.Marshal(natsBootstrapCertificateResponse{
			ProtocolVersion: natsBootstrapProtocolVersion,
			Error: code,
		})
	}
	if ctx == nil || s == nil || s.db == nil || request == nil {
		return nil, errors.New("NATS bootstrap certificate service is unavailable")
	}
	if !validNATSBootstrapDeviceToken(input.DeviceToken) {
		return deny("invalid_device_credential")
	}
	csrPEM := []byte(input.CSRPEM)
	if len(csrPEM) == 0 || len(csrPEM) > maxEndpointDeviceCSRBytes ||
		!bytes.HasPrefix(csrPEM, []byte("-----BEGIN CERTIFICATE REQUEST-----")) {
		return deny("invalid_device_csr")
	}
	if err := pki.ValidateEndpointDeviceCSR(csrPEM, input.DeviceID); err != nil {
		return deny("invalid_device_csr")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin NATS device certificate transaction: %w", err)
	}
	defer tx.Rollback()

	var deviceStatus, mergedInto, storedTokenHash string
	err = tx.QueryRowContext(ctx,
		"SELECT status, COALESCE(merged_into, ''), token_hash FROM devices WHERE id=?",
		input.DeviceID,
	).Scan(&deviceStatus, &mergedInto, &storedTokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return deny("device_not_found")
	}
	if err != nil {
		return nil, fmt.Errorf("read NATS certificate device record: %w", err)
	}
	if deviceStatus != "approved" || mergedInto != "" ||
		!constantHashMatch(storedTokenHash, input.DeviceToken) {
		_ = tx.Rollback()
		return deny("device_credential_invalid")
	}

	csrDigest := sha256.Sum256(csrPEM)
	csrHash := hex.EncodeToString(csrDigest[:])
	now := time.Now().UTC()

	var storedCSRHash, storedChain, fingerprint, serial, issuedAt, expiresAt string
	var revokedAt string
	err = tx.QueryRowContext(ctx,
		"SELECT csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at, COALESCE(revoked_at, '') FROM device_certificate_identities WHERE device_id=?",
		input.DeviceID,
	).Scan(&storedCSRHash, &storedChain, &fingerprint, &serial, &issuedAt, &expiresAt, &revokedAt)
	if err == nil {
		if storedCSRHash != csrHash || revokedAt != "" {
			_ = tx.Rollback()
			return deny("device_certificate_already_issued")
		}
		metadata, validationErr := inspectIssuedEndpointCertificate(input.DeviceID, []byte(storedChain))
		if validationErr != nil || metadata.FingerprintSHA256 != fingerprint || metadata.SerialNumber != serial {
			return nil, errors.New("stored NATS-issued device certificate failed validation")
		}
		storedExpiry, parseErr := time.Parse(time.RFC3339Nano, expiresAt)
		storedIssued, issuedErr := time.Parse(time.RFC3339Nano, issuedAt)
		if parseErr != nil || issuedErr != nil || !now.Before(storedExpiry) || !now.Before(metadata.ExpiresAt) {
			_ = tx.Rollback()
			return deny("device_certificate_expired_rotation_required")
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit idempotent NATS certificate lookup: %w", err)
		}
		return s.encodeNATSBootstrapCertificateResponse(natsBootstrapCertificateResponse{
			ProtocolVersion: natsBootstrapProtocolVersion,
			Status: "issued",
			DeviceID: input.DeviceID,
			CertificateChain: storedChain,
			FingerprintSHA256: fingerprint,
			SerialNumber: serial,
			IssuedAt: storedIssued.Format(time.RFC3339Nano),
			ExpiresAt: storedExpiry.Format(time.RFC3339Nano),
			Idempotent: true,
		})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read existing NATS device certificate: %w", err)
	}

	issuer, err := s.endpointDeviceCertificateIssuer(ctx)
	if err != nil {
		return nil, fmt.Errorf("load NATS device certificate policy: %w", err)
	}
	certificateChain, err := issuer(input.DeviceID, csrPEM, now)
	if err != nil {
		return nil, fmt.Errorf("issue NATS device certificate: %w", err)
	}
	metadata, err := inspectIssuedEndpointCertificate(input.DeviceID, certificateChain)
	if err != nil || now.Before(metadata.IssuedAt) || !now.Before(metadata.ExpiresAt) {
		return nil, errors.New("NATS-issued device certificate failed post-issuance validation")
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO device_certificate_identities(device_id, csr_sha256, certificate_chain_pem, fingerprint_sha256, serial_number, issued_at, expires_at) VALUES(?,?,?,?,?,?,?)",
		input.DeviceID, csrHash, string(certificateChain), metadata.FingerprintSHA256,
		metadata.SerialNumber, metadata.IssuedAt.Format(time.RFC3339Nano), metadata.ExpiresAt.Format(time.RFC3339Nano),
	); err != nil {
		return nil, fmt.Errorf("persist NATS-issued device certificate: %w", err)
	}
	if err := auditEvent(ctx, tx, request, "device", input.DeviceID, "device.certificate.issued", "success",
		"device_certificate", input.DeviceID, map[string]any{
			"fingerprint_sha256": metadata.FingerprintSHA256,
			"serial_number": metadata.SerialNumber,
			"expires_at": metadata.ExpiresAt,
			"purpose": string(pki.PurposeEndpointDevice),
			"transport": "nats",
		}); err != nil {
		return nil, fmt.Errorf("audit NATS device certificate issuance: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit NATS device certificate issuance: %w", err)
	}
	return s.encodeNATSBootstrapCertificateResponse(natsBootstrapCertificateResponse{
		ProtocolVersion: natsBootstrapProtocolVersion,
		Status: "issued",
		DeviceID: input.DeviceID,
		CertificateChain: string(certificateChain),
		FingerprintSHA256: metadata.FingerprintSHA256,
		SerialNumber: metadata.SerialNumber,
		IssuedAt: metadata.IssuedAt.Format(time.RFC3339Nano),
		ExpiresAt: metadata.ExpiresAt.Format(time.RFC3339Nano),
		Idempotent: false,
	})
}


// encodeNATSBootstrapCertificateResponse attaches the public, signed Server
// revocation state to both new and idempotent certificate responses. The
// application receives no CA private key and does not create or mutate CRLs.
func (s *Server) encodeNATSBootstrapCertificateResponse(response natsBootstrapCertificateResponse) ([]byte, error) {
	issuerPEM, crlPEM, err := s.currentDeviceCertificateRevocationMaterial()
	if err != nil {
		return nil, fmt.Errorf("load protected Server CRL for NATS bootstrap: %w", err)
	}
	crlMetadata, err := pki.InspectCertificateRevocationList(issuerPEM, crlPEM, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("validate protected Server CRL for NATS bootstrap: %w", err)
	}
	response.ServerCRLProtocolVersion = 1
	response.ServerCRLIssuerCertificatePEM = string(issuerPEM)
	response.ServerCRLPEM = string(crlPEM)
	response.ServerCRLNumber = crlMetadata.Number
	response.ServerCRLThisUpdate = crlMetadata.ThisUpdate
	response.ServerCRLNextUpdate = crlMetadata.NextUpdate
	response.ServerCRLRevokedCount = crlMetadata.RevokedCount
	payload, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("encode NATS device certificate and Server CRL response: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSBootstrapResponseBytes {
		return nil, errors.New("NATS device certificate and Server CRL response is empty or oversized")
	}
	return payload, nil
}
