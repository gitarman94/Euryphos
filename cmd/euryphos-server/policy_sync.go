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
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsPolicySyncRequestType  = "policy_sync_request"
	natsPolicySyncSnapshotType = "policy_sync_snapshot"
	maxNATSPolicySyncBytes     = 512 << 10
	maxNATSPolicyDefinition    = 64 << 10
)

type natsPolicySyncRequest struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	KnownDigest     string    `json:"known_digest,omitempty"`
	RequestedAt     time.Time `json:"requested_at"`
}

type natsPolicySyncPolicy struct {
	AssignmentID     string          `json:"assignment_id"`
	PolicyID         string          `json:"policy_id"`
	PolicyRevisionID string          `json:"policy_revision_id"`
	RevisionNumber   int64           `json:"revision_number"`
	PolicyName       string          `json:"policy_name"`
	Definition       json.RawMessage `json:"definition"`
}

type natsPolicySyncSnapshot struct {
	ProtocolVersion int                   `json:"protocol_version"`
	Type            string                `json:"type"`
	MessageID       string                `json:"message_id"`
	DeviceID        string                `json:"device_id"`
	Accepted        bool                  `json:"accepted"`
	HTTPStatus      int                   `json:"http_status"`
	Status          string                `json:"status"`
	Error           string                `json:"error,omitempty"`
	Digest          string                `json:"digest,omitempty"`
	Unchanged       bool                  `json:"unchanged,omitempty"`
	GeneratedAt     time.Time             `json:"generated_at"`
	Policies        []natsPolicySyncPolicy `json:"policies,omitempty"`
}

func validateNATSPolicySyncRequest(request natsPolicySyncRequest) error {
	if request.ProtocolVersion != natsWorkMessageVersion ||
		request.Type != natsPolicySyncRequestType ||
		!natsMessageUUIDPattern.MatchString(request.MessageID) ||
		!natsMessageUUIDPattern.MatchString(request.DeviceID) ||
		request.RequestedAt.IsZero() ||
		(request.KnownDigest != "" && (len(request.KnownDigest) != 64 || strings.Trim(request.KnownDigest, "0123456789abcdef") != "")) {
		return errors.New("NATS Policy sync request has an unsupported version or invalid identity, digest, or timestamp")
	}
	return nil
}

func encodeNATSPolicySyncRequest(request natsPolicySyncRequest) ([]byte, error) {
	if err := validateNATSPolicySyncRequest(request); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Policy sync request: %w", err)
	}
	if len(payload) == 0 || len(payload) > 16<<10 {
		return nil, errors.New("NATS Policy sync request is empty or oversized")
	}
	return payload, nil
}

func decodeNATSPolicySyncRequest(payload []byte) (natsPolicySyncRequest, error) {
	if len(payload) == 0 || len(payload) > 16<<10 {
		return natsPolicySyncRequest{}, errors.New("NATS Policy sync request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var request natsPolicySyncRequest
	if err := decoder.Decode(&request); err != nil {
		return natsPolicySyncRequest{}, errors.New("NATS Policy sync request is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsPolicySyncRequest{}, errors.New("NATS Policy sync request contains trailing JSON")
	}
	if err := validateNATSPolicySyncRequest(request); err != nil {
		return natsPolicySyncRequest{}, err
	}
	return request, nil
}

func policySyncDigest(policies []natsPolicySyncPolicy) (string, error) {
	if policies == nil {
		policies = make([]natsPolicySyncPolicy, 0)
	}
	encoded, err := json.Marshal(policies)
	if err != nil {
		return "", fmt.Errorf("encode Policy sync digest input: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func validateNATSPolicySyncPolicy(policy natsPolicySyncPolicy) error {
	if !natsMessageUUIDPattern.MatchString(policy.AssignmentID) ||
		!natsMessageUUIDPattern.MatchString(policy.PolicyID) ||
		!natsMessageUUIDPattern.MatchString(policy.PolicyRevisionID) ||
		policy.RevisionNumber < 1 ||
		policy.PolicyName == "" || len(policy.PolicyName) > 100 ||
		strings.TrimSpace(policy.PolicyName) != policy.PolicyName ||
		len(policy.Definition) == 0 || len(policy.Definition) > maxNATSPolicyDefinition {
		return errors.New("NATS Policy sync snapshot contains an invalid assignment or revision")
	}
	var definition map[string]json.RawMessage
	if err := json.Unmarshal(policy.Definition, &definition); err != nil || definition == nil {
		return errors.New("NATS Policy sync definition must be a JSON object")
	}
	return nil
}

func validateNATSPolicySyncSnapshot(snapshot natsPolicySyncSnapshot) error {
	if snapshot.ProtocolVersion != natsWorkMessageVersion ||
		snapshot.Type != natsPolicySyncSnapshotType ||
		!natsMessageUUIDPattern.MatchString(snapshot.MessageID) ||
		!natsMessageUUIDPattern.MatchString(snapshot.DeviceID) ||
		snapshot.GeneratedAt.IsZero() ||
		snapshot.HTTPStatus < 100 || snapshot.HTTPStatus > 599 ||
		snapshot.Accepted != (snapshot.HTTPStatus >= 200 && snapshot.HTTPStatus < 300) {
		return errors.New("NATS Policy sync snapshot has invalid envelope fields")
	}
	if !snapshot.Accepted {
		if snapshot.Status != "rejected" || snapshot.Error == "" || snapshot.Digest != "" ||
			len(snapshot.Policies) != 0 || snapshot.Unchanged {
			return errors.New("NATS Policy sync error acknowledgement has invalid fields")
		}
		return nil
	}
	if snapshot.Status != "snapshot" && snapshot.Status != "unchanged" {
		return errors.New("NATS Policy sync snapshot has an unsupported status")
	}
	if len(snapshot.Digest) != 64 || strings.Trim(snapshot.Digest, "0123456789abcdef") != "" {
		return errors.New("NATS Policy sync snapshot digest is invalid")
	}
	if snapshot.Unchanged {
		if snapshot.Status != "unchanged" || len(snapshot.Policies) != 0 {
			return errors.New("unchanged NATS Policy sync response must not include policy definitions")
		}
		return nil
	}
	if snapshot.Status != "snapshot" {
		return errors.New("changed NATS Policy sync response must contain a full snapshot")
	}
	seen := make(map[string]struct{}, len(snapshot.Policies))
	for _, policy := range snapshot.Policies {
		if err := validateNATSPolicySyncPolicy(policy); err != nil {
			return err
		}
		if _, exists := seen[policy.AssignmentID]; exists {
			return errors.New("NATS Policy sync snapshot contains duplicate assignment IDs")
		}
		seen[policy.AssignmentID] = struct{}{}
	}
	digest, err := policySyncDigest(snapshot.Policies)
	if err != nil || digest != snapshot.Digest {
		return errors.New("NATS Policy sync snapshot digest does not match its policy set")
	}
	return nil
}

func encodeNATSPolicySyncSnapshot(snapshot natsPolicySyncSnapshot) ([]byte, error) {
	if err := validateNATSPolicySyncSnapshot(snapshot); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode NATS Policy sync snapshot: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSPolicySyncBytes {
		return nil, errors.New("NATS Policy sync snapshot is empty or oversized")
	}
	return payload, nil
}

func decodeNATSPolicySyncSnapshot(payload []byte) (natsPolicySyncSnapshot, error) {
	if len(payload) == 0 || len(payload) > maxNATSPolicySyncBytes {
		return natsPolicySyncSnapshot{}, errors.New("NATS Policy sync snapshot is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var snapshot natsPolicySyncSnapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return natsPolicySyncSnapshot{}, errors.New("NATS Policy sync snapshot is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsPolicySyncSnapshot{}, errors.New("NATS Policy sync snapshot contains trailing JSON")
	}
	if err := validateNATSPolicySyncSnapshot(snapshot); err != nil {
		return natsPolicySyncSnapshot{}, err
	}
	return snapshot, nil
}

// buildNATSPolicySyncSnapshot returns only the active, immutable Policy revisions
// assigned to one currently approved device. Group membership is not re-evaluated.
func buildNATSPolicySyncSnapshot(ctx context.Context, db *sql.DB, request natsPolicySyncRequest) (natsPolicySyncSnapshot, int, string) {
	if ctx == nil || db == nil || validateNATSPolicySyncRequest(request) != nil {
		return natsPolicySyncSnapshot{}, http.StatusBadRequest, "invalid_policy_sync_request"
	}

	// Keep device eligibility and assignment rows in one SQLite read snapshot.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_transaction_failed"
	}
	defer tx.Rollback()

	var status, mergedInto string
	if err := tx.QueryRowContext(ctx, "SELECT status,COALESCE(merged_into,'') FROM devices WHERE id=?", request.DeviceID).
		Scan(&status, &mergedInto); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return natsPolicySyncSnapshot{}, http.StatusNotFound, "device_not_found"
		}
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_device_read_failed"
	}
	if status != "approved" || mergedInto != "" {
		return natsPolicySyncSnapshot{}, http.StatusForbidden, "device_not_eligible"
	}

	rows, err := tx.QueryContext(ctx, "SELECT a.id,a.policy_id,a.policy_revision_id,a.revision_number,a.policy_name,r.definition_json "+
		"FROM policy_assignments a "+
		"JOIN policy_assignment_targets t ON t.assignment_id=a.id "+
		"JOIN policy_revisions r ON r.policy_id=a.policy_id AND r.id=a.policy_revision_id "+
		"WHERE t.device_id=? AND t.status='assigned' AND a.status='assigned' "+
		"ORDER BY a.created_at,a.id", request.DeviceID)
	if err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_assignment_read_failed"
	}
	defer rows.Close()

	policies := make([]natsPolicySyncPolicy, 0)
	for rows.Next() {
		var policy natsPolicySyncPolicy
		var definition string
		if err := rows.Scan(&policy.AssignmentID, &policy.PolicyID, &policy.PolicyRevisionID,
			&policy.RevisionNumber, &policy.PolicyName, &definition); err != nil {
			return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_assignment_read_failed"
		}
		policy.Definition = json.RawMessage(definition)
		if err := validateNATSPolicySyncPolicy(policy); err != nil {
			return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_assignment_invalid"
		}
		policies = append(policies, policy)
	}
	if err := rows.Err(); err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_assignment_read_failed"
	}
	if err := rows.Close(); err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_assignment_read_failed"
	}

	digest, err := policySyncDigest(policies)
	if err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_digest_failed"
	}
	if err := tx.Commit(); err != nil {
		return natsPolicySyncSnapshot{}, http.StatusInternalServerError, "policy_sync_transaction_commit_failed"
	}
	return natsPolicySyncSnapshot{
		ProtocolVersion: natsWorkMessageVersion,
		Type:            natsPolicySyncSnapshotType,
		MessageID:       request.MessageID,
		DeviceID:        request.DeviceID,
		Accepted:        true,
		HTTPStatus:      http.StatusOK,
		Status:          "snapshot",
		Digest:          digest,
		GeneratedAt:     time.Now().UTC(),
		Policies:        policies,
	}, http.StatusOK, ""
}
// processNATSPolicySyncRequest responds with a device-scoped, revision-pinned
// Policy snapshot. The Agent caches opaque definitions; this path never evaluates
// or enforces them.
func (s *Server) processNATSPolicySyncRequest(message *nats.Msg, request natsPolicySyncRequest) {
	if s == nil || s.db == nil || message == nil || message.Reply == "" {
		return
	}
	if err := validateNATSPolicySyncRequest(request); err != nil {
		log.Printf("reject invalid NATS Policy sync request: %v", err)
		return
	}
	if !validNATSAgentReplySubject(message.Reply) {
		log.Printf("reject NATS Policy sync request with non-session reply subject %q", message.Reply)
		return
	}
	expectedSubject := natsDeviceSubjectRoot + request.DeviceID + ".results"
	if message.Subject != expectedSubject {
		log.Printf("reject NATS Policy sync request on mismatched device subject %q", message.Subject)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snapshot, statusCode, errorCode := buildNATSPolicySyncSnapshot(ctx, s.db, request)
	if statusCode < 200 || statusCode >= 300 {
		snapshot = natsPolicySyncSnapshot{
			ProtocolVersion: natsWorkMessageVersion,
			Type:            natsPolicySyncSnapshotType,
			MessageID:       request.MessageID,
			DeviceID:        request.DeviceID,
			Accepted:        false,
			HTTPStatus:      statusCode,
			Status:          "rejected",
			Error:           errorCode,
			GeneratedAt:     time.Now().UTC(),
		}
	} else if request.KnownDigest != "" && request.KnownDigest == snapshot.Digest {
		snapshot.Status = "unchanged"
		snapshot.Unchanged = true
		snapshot.Policies = nil
	}
	payload, err := encodeNATSPolicySyncSnapshot(snapshot)
	if err != nil && snapshot.Accepted {
		log.Printf("NATS Policy sync snapshot for device %s cannot be encoded: %v", request.DeviceID, err)
		snapshot = natsPolicySyncSnapshot{
			ProtocolVersion: natsWorkMessageVersion,
			Type:            natsPolicySyncSnapshotType,
			MessageID:       request.MessageID,
			DeviceID:        request.DeviceID,
			Accepted:        false,
			HTTPStatus:      http.StatusRequestEntityTooLarge,
			Status:          "rejected",
			Error:           "policy_snapshot_too_large",
			GeneratedAt:     time.Now().UTC(),
		}
		payload, err = encodeNATSPolicySyncSnapshot(snapshot)
	}
	if err != nil {
		log.Printf("encode NATS Policy sync response for device %s: %v", request.DeviceID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS Policy sync request for device %s: %v", request.DeviceID, err)
	}
}
