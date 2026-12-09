package main

import (
	"net/http"
	"strings"
	"time"
)

const (
	defaultRetiredDeviceCertificatePageSize = 25
	maxRetiredDeviceCertificatePageSize     = 100
	maxRetiredDeviceCertificateChainBytes   = 32 << 10
	maxRetiredDeviceCertificatePageBytes    = 2 << 20
)

type retiredDeviceCertificateItem struct {
	RotationID                  string    `json:"rotation_id"`
	DeviceID                    string    `json:"device_id"`
	Hostname                    string    `json:"hostname,omitempty"`
	SerialNumber                string    `json:"serial_number"`
	FingerprintSHA256           string    `json:"fingerprint_sha256"`
	IssuedAt                    time.Time `json:"issued_at"`
	ExpiresAt                   time.Time `json:"expires_at"`
	FinalizedAt                 time.Time `json:"finalized_at"`
	CertificateChainPEM         string    `json:"certificate_chain_pem"`
	PrivateKeyIncluded          bool      `json:"private_key_included"`
	RetirementState             string    `json:"retirement_state"`
}

// retiredDeviceCertificateInventory lists previous endpoint identities that
// were superseded by a finalized rotation and were not restored by rollback.
// The response contains public certificate material only; CA signing remains
// confined to the privileged Setup/PKI-helper workflow.
func (s *Server) retiredDeviceCertificateInventory(w http.ResponseWriter, r *http.Request) {
	page, err := positivePageParameter(r, "page", 1, 1000000)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	pageSize, err := positivePageParameter(r, "page_size", defaultRetiredDeviceCertificatePageSize, maxRetiredDeviceCertificatePageSize)
	if err != nil {
		write(w, http.StatusBadRequest, response{"error": "invalid_page_size", "maximum": maxRetiredDeviceCertificatePageSize})
		return
	}
	maxInt := int(^uint(0) >> 1)
	if page-1 > maxInt/pageSize {
		write(w, http.StatusBadRequest, response{"error": "invalid_page"})
		return
	}
	offset := (page - 1) * pageSize

	const eligible = `r.status='activated'
		AND r.finalized_at IS NOT NULL
		AND r.rolled_back_at IS NULL
		AND r.previous_certificate_chain_pem<>''
		AND r.previous_serial_number<>''
		AND r.previous_fingerprint_sha256<>''`

	var total int
	if err := s.db.QueryRowContext(r.Context(),
		"SELECT count(*) FROM device_certificate_rotations r WHERE "+eligible,
	).Scan(&total); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_count_failed"})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `SELECT r.id,r.device_id,COALESCE(d.hostname,''),
		r.previous_serial_number,r.previous_fingerprint_sha256,r.previous_issued_at,
		r.previous_expires_at,r.finalized_at,r.previous_certificate_chain_pem
		FROM device_certificate_rotations r
		JOIN devices d ON d.id=r.device_id
		WHERE `+eligible+`
		ORDER BY r.finalized_at DESC,r.id DESC LIMIT ? OFFSET ?`, pageSize, offset)
	if err != nil {
		write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_read_failed"})
		return
	}
	defer rows.Close()

	items := make([]retiredDeviceCertificateItem, 0, pageSize)
	totalChainBytes := 0
	for rows.Next() {
		var item retiredDeviceCertificateItem
		var issuedAtText, expiresAtText, finalizedAtText string
		if err := rows.Scan(&item.RotationID, &item.DeviceID, &item.Hostname,
			&item.SerialNumber, &item.FingerprintSHA256, &issuedAtText,
			&expiresAtText, &finalizedAtText, &item.CertificateChainPEM); err != nil {
			write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_read_failed"})
			return
		}

		if len(item.CertificateChainPEM) == 0 || len(item.CertificateChainPEM) > maxRetiredDeviceCertificateChainBytes {
			write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_chain_invalid"})
			return
		}
		totalChainBytes += len(item.CertificateChainPEM)
		if totalChainBytes > maxRetiredDeviceCertificatePageBytes {
			write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_page_oversized"})
			return
		}
		metadata, validationErr := inspectIssuedEndpointCertificate(item.DeviceID, []byte(item.CertificateChainPEM))
		issuedAt, issuedErr := time.Parse(time.RFC3339Nano, issuedAtText)
		expiresAt, expiresErr := time.Parse(time.RFC3339Nano, expiresAtText)
		finalizedAt, finalizedErr := time.Parse(time.RFC3339Nano, finalizedAtText)
		if validationErr != nil || issuedErr != nil || expiresErr != nil || finalizedErr != nil ||
			!strings.EqualFold(metadata.SerialNumber, item.SerialNumber) ||
			!strings.EqualFold(metadata.FingerprintSHA256, item.FingerprintSHA256) ||
			!metadata.IssuedAt.Equal(issuedAt) || !metadata.ExpiresAt.Equal(expiresAt) {
			write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_metadata_invalid"})
			return
		}
		item.IssuedAt = issuedAt.UTC()
		item.ExpiresAt = expiresAt.UTC()
		item.FinalizedAt = finalizedAt.UTC()
		item.PrivateKeyIncluded = false
		item.RetirementState = "retired_previous_identity"
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_read_failed"})
		return
	}
	if err := rows.Close(); err != nil {
		write(w, http.StatusInternalServerError, response{"error": "retired_device_certificate_read_failed"})
		return
	}

	write(w, http.StatusOK, response{
		"items": items,
		"count": len(items),
		"total": total,
		"page": page,
		"page_size": pageSize,
		"has_more": offset+len(items) < total,
	})
}

