package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

const (
	natsInventoryUploadType       = "inventory_upload"
	natsInventoryUploadAckType    = "inventory_upload_ack"
	maxNATSInventoryUploadBytes   = 240 << 10
	maxNATSInventoryPayloadBytes  = 7 << 20
	inventoryHistoryRetentionPerCategory = 1000
	natsInventoryReceiptRetentionPerDevice = 1000
	natsInventoryRequestTimeout   = 5 * time.Second
)

type natsInventoryMessageIDContextKey struct{}

type natsInventoryUploadMessage struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	Category        string    `json:"category"`
	ObservedAt      time.Time `json:"observed_at"`
	PayloadEncoding string    `json:"payload_encoding"`
	PayloadSHA256   string    `json:"payload_sha256"`
	PayloadBase64   string    `json:"payload_base64"`
}

type natsInventoryUploadAck struct {
	ProtocolVersion int       `json:"protocol_version"`
	Type            string    `json:"type"`
	MessageID       string    `json:"message_id"`
	DeviceID        string    `json:"device_id"`
	Category        string    `json:"category"`
	ObservedAt      time.Time `json:"observed_at"`
	PayloadSHA256   string    `json:"payload_sha256"`
	Accepted        bool      `json:"accepted"`
	HTTPStatus      int       `json:"http_status"`
	Status          string    `json:"status,omitempty"`
	Error           string    `json:"error,omitempty"`
}

func natsInventoryPayloadSHA256(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func validNATSInventoryCategory(category string) bool {
	switch category {
	case "system", "network", "storage", "services", "software":
		return true
	default:
		return false
	}
}

func validateNATSInventoryUploadMessage(message natsInventoryUploadMessage) error {
	if message.ProtocolVersion != natsWorkMessageVersion || message.Type != natsInventoryUploadType ||
		!natsMessageUUIDPattern.MatchString(message.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(message.DeviceID) ||
		!validNATSInventoryCategory(message.Category) ||
		message.ObservedAt.IsZero() ||
		message.ObservedAt.UTC().Format(time.RFC3339Nano) != message.ObservedAt.Format(time.RFC3339Nano) ||
		message.PayloadEncoding != "gzip+base64" ||
		len(message.PayloadSHA256) != 64 || strings.ToLower(message.PayloadSHA256) != message.PayloadSHA256 {
		return errors.New("NATS inventory upload has an unsupported version or invalid identity/metadata")
	}
	if _, err := hex.DecodeString(message.PayloadSHA256); err != nil {
		return errors.New("NATS inventory upload payload digest is invalid")
	}
	if message.PayloadBase64 == "" || len(message.PayloadBase64) > maxNATSInventoryUploadBytes {
		return errors.New("NATS inventory upload payload is empty or oversized")
	}
	return nil
}

// encodeNATSInventoryUpload builds the bounded, compressed envelope shared by
// the Agent implementation and the Server's live-broker integration tests.
func encodeNATSInventoryUpload(message natsInventoryUploadMessage, rawPayload []byte) ([]byte, error) {
	if len(rawPayload) == 0 || len(rawPayload) > maxNATSInventoryPayloadBytes ||
		!json.Valid(rawPayload) {
		return nil, errors.New("inventory payload is empty, invalid JSON or oversized")
	}
	trimmed := bytes.TrimSpace(rawPayload)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, errors.New("inventory payload must be a JSON object or array")
	}
	message.PayloadEncoding = "gzip+base64"
	message.PayloadSHA256 = natsInventoryPayloadSHA256(rawPayload)
	var compressed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	if err != nil {
		return nil, fmt.Errorf("create NATS inventory compression writer: %w", err)
	}
	writer.Header.ModTime = time.Time{}
	writer.Header.Name = ""
	writer.Header.Comment = ""
	writer.Header.OS = 255
	if _, err := writer.Write(rawPayload); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("compress NATS inventory payload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("finish NATS inventory compression: %w", err)
	}
	message.PayloadBase64 = base64.StdEncoding.EncodeToString(compressed.Bytes())
	if err := validateNATSInventoryUploadMessage(message); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("encode NATS inventory upload: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxNATSInventoryUploadBytes {
		return nil, errors.New("compressed NATS inventory upload exceeds the message limit")
	}
	return payload, nil
}

func decodeNATSInventoryUpload(payload []byte) (natsInventoryUploadMessage, []byte, error) {
	if len(payload) == 0 || len(payload) > maxNATSInventoryUploadBytes {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var message natsInventoryUploadMessage
	if err := decoder.Decode(&message); err != nil {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload contains trailing JSON")
	}
	if err := validateNATSInventoryUploadMessage(message); err != nil {
		return natsInventoryUploadMessage{}, nil, err
	}
	compressed, err := base64.StdEncoding.DecodeString(message.PayloadBase64)
	if err != nil || len(compressed) == 0 || len(compressed) > maxNATSInventoryUploadBytes {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload compression data is invalid")
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload gzip stream is invalid")
	}
	reader.Multistream(false)
	rawPayload, readErr := io.ReadAll(io.LimitReader(reader, maxNATSInventoryPayloadBytes+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload gzip stream cannot be read")
	}
	if len(rawPayload) == 0 || len(rawPayload) > maxNATSInventoryPayloadBytes || !json.Valid(rawPayload) {
		return natsInventoryUploadMessage{}, nil, errors.New("decompressed NATS inventory payload is invalid or oversized")
	}
	trimmed := bytes.TrimSpace(rawPayload)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return natsInventoryUploadMessage{}, nil, errors.New("decompressed NATS inventory payload must be a JSON object or array")
	}
	if natsInventoryPayloadSHA256(rawPayload) != message.PayloadSHA256 {
		return natsInventoryUploadMessage{}, nil, errors.New("NATS inventory upload payload digest does not match")
	}
	return message, rawPayload, nil
}

func validateNATSInventoryUploadAck(ack natsInventoryUploadAck) error {
	if ack.ProtocolVersion != natsWorkMessageVersion || ack.Type != natsInventoryUploadAckType ||
		!natsMessageUUIDPattern.MatchString(ack.MessageID) ||
		!natsDeviceSubjectTokenPattern.MatchString(ack.DeviceID) ||
		!validNATSInventoryCategory(ack.Category) || ack.ObservedAt.IsZero() ||
		len(ack.PayloadSHA256) != 64 || strings.ToLower(ack.PayloadSHA256) != ack.PayloadSHA256 ||
		ack.HTTPStatus < 100 || ack.HTTPStatus > 599 ||
		ack.Accepted != (ack.HTTPStatus >= 200 && ack.HTTPStatus < 300) {
		return errors.New("NATS inventory upload acknowledgement has invalid identity or status")
	}
	if _, err := hex.DecodeString(ack.PayloadSHA256); err != nil {
		return errors.New("NATS inventory upload acknowledgement digest is invalid")
	}
	if ack.Accepted {
		if ack.Error != "" || (ack.Status != "recorded" && ack.Status != "duplicate_ignored" && ack.Status != "stale_ignored") {
			return errors.New("positive NATS inventory acknowledgement has an unsupported status")
		}
	} else if ack.Status != "" || ack.Error == "" || len(ack.Error) > 128 {
		return errors.New("negative NATS inventory acknowledgement has invalid fields")
	}
	return nil
}

func encodeNATSInventoryUploadAck(ack natsInventoryUploadAck) ([]byte, error) {
	if err := validateNATSInventoryUploadAck(ack); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return nil, fmt.Errorf("encode NATS inventory acknowledgement: %w", err)
	}
	if len(payload) == 0 || len(payload) > 4<<10 {
		return nil, errors.New("NATS inventory acknowledgement is empty or oversized")
	}
	return payload, nil
}

func decodeNATSInventoryUploadAck(payload []byte) (natsInventoryUploadAck, error) {
	if len(payload) == 0 || len(payload) > 4<<10 {
		return natsInventoryUploadAck{}, errors.New("NATS inventory acknowledgement is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var ack natsInventoryUploadAck
	if err := decoder.Decode(&ack); err != nil {
		return natsInventoryUploadAck{}, errors.New("NATS inventory acknowledgement is malformed")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return natsInventoryUploadAck{}, errors.New("NATS inventory acknowledgement contains trailing JSON")
	}
	if err := validateNATSInventoryUploadAck(ack); err != nil {
		return natsInventoryUploadAck{}, err
	}
	return ack, nil
}

func natsInventoryUploadResponse(s *Server, message *nats.Msg, upload natsInventoryUploadMessage, rawPayload []byte) (natsInventoryUploadAck, error) {
	if s == nil || s.db == nil || message == nil {
		return natsInventoryUploadAck{}, errors.New("NATS inventory handler is unavailable")
	}
	if err := validateNATSInventoryUploadMessage(upload); err != nil {
		return natsInventoryUploadAck{}, err
	}
	if len(rawPayload) == 0 || len(rawPayload) > maxNATSInventoryPayloadBytes ||
		!json.Valid(rawPayload) || natsInventoryPayloadSHA256(rawPayload) != upload.PayloadSHA256 {
		return natsInventoryUploadAck{}, errors.New("NATS inventory upload payload is invalid")
	}
	if message.Reply == "" || !validNATSAgentReplySubject(message.Reply) {
		return natsInventoryUploadAck{}, errors.New("NATS inventory upload requires a private session reply subject")
	}
	expectedSubject := natsDeviceSubjectRoot + upload.DeviceID + ".results"
	if message.Subject != expectedSubject {
		return natsInventoryUploadAck{}, errors.New("NATS inventory device does not match its authenticated subject")
	}
	body, err := json.Marshal(struct {
		Category   string          `json:"category"`
		Payload    json.RawMessage `json:"payload"`
		ObservedAt time.Time       `json:"observed_at"`
	}{
		Category: upload.Category, Payload: json.RawMessage(rawPayload), ObservedAt: upload.ObservedAt,
	})
	if err != nil {
		return natsInventoryUploadAck{}, fmt.Errorf("encode NATS inventory for SQL handler: %w", err)
	}
	request := httptest.NewRequest(http.MethodPost,
		"http://nats.local/api/v1/devices/"+upload.DeviceID+"/inventory", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.RemoteAddr = "127.0.0.1:4223"
	request.SetPathValue("id", upload.DeviceID)
	ctx, cancel := context.WithTimeout(request.Context(), natsInventoryRequestTimeout)
	defer cancel()
	ctx = context.WithValue(ctx, natsInventoryMessageIDContextKey{}, upload.MessageID)
	request = request.WithContext(ctx)
	recorder := httptest.NewRecorder()
	s.inventory(recorder, request)

	var response struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		return natsInventoryUploadAck{}, fmt.Errorf("decode SQL inventory response: %w", err)
	}
	ack := natsInventoryUploadAck{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsInventoryUploadAckType,
		MessageID: upload.MessageID,
		DeviceID: upload.DeviceID,
		Category: upload.Category,
		ObservedAt: upload.ObservedAt,
		PayloadSHA256: upload.PayloadSHA256,
		HTTPStatus: recorder.Code,
	}
	switch {
	case recorder.Code == http.StatusAccepted:
		ack.Accepted = true
		ack.Status = "recorded"
	case recorder.Code == http.StatusOK && response.Status == "duplicate_ignored":
		ack.Accepted = true
		ack.Status = "duplicate_ignored"
	case recorder.Code == http.StatusConflict && response.Error == "stale_inventory_snapshot":
		// The Server already has a newer snapshot. This is a terminal receipt,
		// not a transport failure: the Agent may safely retire its stale copy.
		ack.Accepted = true
		ack.HTTPStatus = http.StatusOK
		ack.Status = "stale_ignored"
	default:
		ack.Accepted = false
		ack.Error = response.Error
		if ack.Error == "" {
			ack.Error = "inventory_upload_rejected"
		}
	}
	if err := validateNATSInventoryUploadAck(ack); err != nil {
		return natsInventoryUploadAck{}, fmt.Errorf("validate SQL inventory acknowledgement: %w", err)
	}
	return ack, nil
}

func (s *Server) processNATSInventoryUpload(message *nats.Msg, upload natsInventoryUploadMessage, rawPayload []byte) {
	ack, err := natsInventoryUploadResponse(s, message, upload, rawPayload)
	if err != nil {
		log.Printf("reject NATS inventory upload %s: %v", upload.MessageID, err)
		return
	}
	payload, err := encodeNATSInventoryUploadAck(ack)
	if err != nil {
		log.Printf("encode NATS inventory upload acknowledgement %s: %v", upload.MessageID, err)
		return
	}
	if err := message.Respond(payload); err != nil {
		log.Printf("reply to NATS inventory upload %s: %v", upload.MessageID, err)
	}
}
