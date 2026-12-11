package main

import (
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func validNATSJobClaimResolutionFixture(deviceID, jobID, claimID, messageID string) natsJobClaimResolutionRequest {
	return natsJobClaimResolutionRequest{
		ProtocolVersion: natsWorkMessageVersion, Type: natsJobClaimResolutionRequestType,
		MessageID: messageID, DeviceID: deviceID, JobID: jobID, ClaimID: claimID,
		RequestedAt: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
	}
}

func natsClaimResolutionMessage(deviceID string) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + deviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func TestNATSJobClaimResolutionContractIsStrict(t *testing.T) {
	request := validNATSJobClaimResolutionFixture(
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
		"11111111-1111-4111-8111-111111111111",
	)
	payload, err := encodeNATSJobClaimResolutionRequest(request)
	if err != nil { t.Fatal(err) }
	decoded, err := decodeNATSJobClaimResolutionRequest(payload)
	if err != nil || decoded != request { t.Fatalf("decoded request=%+v err=%v", decoded, err) }
	unknown := append([]byte(nil), payload[:len(payload)-1]...)
	unknown = append(unknown, []byte(`,"unexpected":true}`)...)
	if _, err := decodeNATSJobClaimResolutionRequest(unknown); err == nil { t.Fatal("unknown request field was accepted") }
	if _, err := decodeNATSJobClaimResolutionRequest(append(payload, []byte("{}")...)); err == nil { t.Fatal("trailing JSON was accepted") }
	if _, err := decodeNATSJobClaimResolutionRequest(make([]byte, maxNATSJobClaimResolutionBytes+1)); err == nil { t.Fatal("oversized request was accepted") }
	request.ClaimID = "not-a-claim"
	if _, err := encodeNATSJobClaimResolutionRequest(request); err == nil { t.Fatal("invalid claim identity was accepted") }

	ack := natsJobClaimResolutionAck{
		ProtocolVersion:natsWorkMessageVersion, Type:natsJobClaimResolutionAckType,
		MessageID:"11111111-1111-4111-8111-111111111111",
		DeviceID:"22222222-2222-4222-8222-222222222222",
		JobID:"33333333-3333-4333-8333-333333333333",
		ClaimID:"44444444-4444-4444-8444-444444444444",
		Accepted:true, HTTPStatus:http.StatusOK, JournalAction:"retain",
	}
	for _, action := range []string{"retain","retire","retire_if_not_started"} {
		ack.JournalAction = action
		ackPayload, err := encodeNATSJobClaimResolutionAck(ack)
		if err != nil { t.Fatalf("encode %q ACK: %v", action, err) }
		decodedAck, err := decodeNATSJobClaimResolutionAck(ackPayload)
		if err != nil || decodedAck != ack { t.Fatalf("decode %q ACK=%+v err=%v", action, decodedAck, err) }
	}
	negative := ack
	negative.Accepted = false
	negative.HTTPStatus = http.StatusNotFound
	negative.JournalAction = ""
	negative.Error = "job_target_not_found"
	if _, err := encodeNATSJobClaimResolutionAck(negative); err != nil { t.Fatalf("encode negative ACK: %v", err) }
	negative.Accepted = true
	if _, err := encodeNATSJobClaimResolutionAck(negative); err == nil { t.Fatal("inconsistent ACK was accepted") }
}

func TestNATSJobClaimResolutionUsesServerRetirementRules(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	const jobID = "33333333-3333-4333-8333-333333333333"
	const claimID = "44444444-4444-4444-8444-444444444444"
	insertNATSJobClaimTestJob(t, server.db, deviceID, jobID)
	request := validNATSJobClaimResolutionFixture(deviceID, jobID, claimID,
		"11111111-1111-4111-8111-111111111111")
	message := natsClaimResolutionMessage(deviceID)

	unstarted, err := natsJobClaimResolutionResponse(server, message, request)
	if err != nil { t.Fatalf("resolve expired unstarted claim over NATS: %v", err) }
	if !unstarted.Accepted || unstarted.JournalAction != "retire_if_not_started" ||
		unstarted.JobID != jobID || unstarted.DeviceID != deviceID || unstarted.ClaimID != claimID {
		t.Fatalf("unstarted claim acknowledgement=%+v", unstarted)
	}

	if _, err := server.db.Exec(
		"UPDATE job_targets SET status='running',claim_id=?,accepted_at='2026-12-11T11:00:00Z' WHERE job_id=? AND device_id=?",
		claimID, jobID, deviceID,
	); err != nil { t.Fatal(err) }
	active, err := natsJobClaimResolutionResponse(server, message, request)
	if err != nil { t.Fatalf("resolve active claim over NATS: %v", err) }
	if !active.Accepted || active.JournalAction != "retain" {
		t.Fatalf("active claim was not retained: %+v", active)
	}
}


func resolveNATSJobClaimForTest(t *testing.T, db *sql.DB, deviceID, jobID, claimID string) natsJobClaimResolutionAck {
	t.Helper()
	request := validNATSJobClaimResolutionFixture(deviceID, jobID, claimID, "11111111-1111-4111-8111-111111111111")
	ack, err := natsJobClaimResolutionResponse(&Server{db: db}, natsClaimResolutionMessage(deviceID), request)
	if err != nil { t.Fatalf("resolve Job claim through NATS: %v", err) }
	return ack
}

func TestNATSJobClaimResolutionRejectsSubjectAndReplyMismatch(t *testing.T) {
	server, deviceID, cleanup := newNATSJobClaimTestServer(t)
	defer cleanup()
	request := validNATSJobClaimResolutionFixture(
		deviceID, "33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
		"11111111-1111-4111-8111-111111111111",
	)
	for _, tc := range []struct{name string; message *nats.Msg}{
		{name:"different device subject",message:&nats.Msg{Subject:natsDeviceSubjectRoot+"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.results",Reply:validNATSJobAcceptanceReplySubject()}},
		{name:"missing reply subject",message:&nats.Msg{Subject:natsDeviceSubjectRoot+deviceID+".results"}},
		{name:"public reply subject",message:&nats.Msg{Subject:natsDeviceSubjectRoot+deviceID+".results",Reply:"_INBOX.public.reply"}},
	} {
		t.Run(tc.name,func(t *testing.T){
			if _,err:=natsJobClaimResolutionResponse(server,tc.message,request);err==nil{
				t.Fatal("invalid claim-resolution subject/reply was accepted")
			}
		})
	}
}
