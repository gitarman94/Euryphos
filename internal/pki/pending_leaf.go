package pki

import "time"

// PendingLeafApproval is the root-only, durable receipt for an operator
// approval of one exact staged candidate against one exact active certificate.
// It contains public metadata only and does not authorize activation by itself.
type PendingLeafApproval struct {
	Version                     int       `json:"version"`
	OperationID                 string    `json:"operation_id"`
	Identity                    Identity  `json:"identity"`
	PreviousFingerprintSHA256   string    `json:"previous_fingerprint_sha256"`
	CandidateFingerprintSHA256  string    `json:"candidate_fingerprint_sha256"`
	CandidateSerialNumber       string    `json:"candidate_serial_number"`
	CandidateNotAfter            time.Time `json:"candidate_not_after"`
	ApprovedAt                  time.Time `json:"approved_at"`
	ApprovalDigestSHA256        string    `json:"approval_digest_sha256"`
}



// ValidPendingLeafOperationID accepts only 128-bit lowercase hexadecimal IDs.
func ValidPendingLeafOperationID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, character := range value {
		if !((character >= '0' && character <= '9') || (character >= 'a' && character <= 'f')) {
			return false
		}
	}
	return true
}

