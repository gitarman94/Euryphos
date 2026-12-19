package main

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func newNATSDeliveryExpiryTestServer(t *testing.T, deviceID, deviceToken, ttl string) (*Server, func()) {
	t.Helper()
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", deviceToken, nil)
	manager, err := NewConfigManager(context.Background(), server.db)
	if err != nil {
		cleanup()
		t.Fatal(err)
	}
	if _, err := manager.Set(context.Background(), "jobs.delivery_ttl_seconds", ttl, "test-admin"); err != nil {
		cleanup()
		t.Fatal(err)
	}
	server.config = manager
	return server, cleanup
}

func insertNATSDeliveryExpiryTestJob(t *testing.T, db *sql.DB, jobID, deviceID string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, deviceID, "inventory.refresh", "{}"); err == nil {
		// The four-column form is retained below; this guard makes a malformed
		// accidental fixture shape fail with the actual SQL error.
		t.Fatal("unexpectedly inserted a malformed delivery-expiry job row")
	}
	if _, err := db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
}

func natsDeliveryExpiryAcceptance(deviceID, jobID, claimID, acceptanceID, messageID string, acceptedAt time.Time) natsJobAcceptanceMessage {
	return natsJobAcceptanceMessage{
		ProtocolVersion: natsWorkMessageVersion,
		Type: natsJobAcceptanceType,
		MessageID: messageID,
		DeviceID: deviceID,
		JobID: jobID,
		ClaimID: claimID,
		AcceptanceID: acceptanceID,
		AcceptedAt: acceptedAt.UTC().Format(time.RFC3339Nano),
	}
}

func natsDeliveryExpiryAcceptanceRequest(acceptance natsJobAcceptanceMessage) *nats.Msg {
	return &nats.Msg{
		Subject: natsDeviceSubjectRoot + acceptance.DeviceID + ".results",
		Reply: validNATSJobAcceptanceReplySubject(),
	}
}

func TestNATSJobClaimReturnsPlainServerOwnedTTLWithoutSignerCapability(t *testing.T) {
	const deviceID = "22222222-2222-4222-8222-222222222222"
	const jobID = "33333333-3333-4333-8333-333333333333"
	server, cleanup := newNATSDeliveryExpiryTestServer(t, deviceID, "plain-ttl-token", "120")
	defer cleanup()
	insertNATSDeliveryExpiryTestJob(t, server.db, jobID, deviceID)

	request := validNATSJobClaimFixture(deviceID, "11111111-1111-4111-8111-111111111111")
	ack, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil {
		t.Fatalf("NATS Job claim without a delivery signer returned error: %v", err)
	}
	if !ack.Accepted || ack.Status != "claimed" || ack.Job == nil || ack.Job.ID != jobID {
		t.Fatalf("NATS Job claim acknowledgement = %+v", ack)
	}
	var status, claimID, expiresText string
	if err := server.db.QueryRow("SELECT status,COALESCE(claim_id,''),COALESCE(delivery_expires_at,'') FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&status, &claimID, &expiresText); err != nil {
		t.Fatal(err)
	}
	expiresAt, err := parseStoredDeliveryExpiry(expiresText)
	if err != nil {
		t.Fatalf("NATS claim did not persist the plain TTL deadline: %v", err)
	}
	serverNow := server.serverNowUTC()
	if status != "received" || claimID == "" || !expiresAt.After(serverNow) ||
		expiresAt.After(serverNow.Add(2*time.Minute+time.Second)) {
		t.Fatalf("unexpected NATS plain TTL claim: status=%q claim=%q expires=%q", status, claimID, expiresText)
	}
}

func TestNATSJobClaimRetiresExpiredUnacceptedReceiveLeaseRatherThanRequeueing(t *testing.T) {
	const deviceID = "44444444-4444-4444-8444-444444444444"
	const jobID = "55555555-5555-4555-8555-555555555555"
	const claimID = "88888888-8888-4888-8888-888888888888"
	server, cleanup := newNATSDeliveryExpiryTestServer(t, deviceID, "expired-lease-token", "120")
	defer cleanup()
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at,updated_at)
		VALUES(?,?,'received',?,1,?,datetime('now','-11 minutes'))`, jobID, deviceID, claimID, expiredAt); err != nil {
		t.Fatal(err)
	}
	request := validNATSJobClaimFixture(deviceID, "66666666-6666-4666-8666-666666666666")
	ack, err := natsJobClaimResponse(server, natsClaimRequestMessage(request), request)
	if err != nil {
		t.Fatalf("NATS Job claim after receive-lease expiry: %v", err)
	}
	if !ack.Accepted || ack.Status != "empty" || ack.Job != nil {
		t.Fatalf("expired unaccepted claim was reissued by NATS: %+v", ack)
	}
	var status, storedClaim, storedError string
	if err := server.db.QueryRow("SELECT status,claim_id,error FROM job_targets WHERE job_id=? AND device_id=?", jobID, deviceID).
		Scan(&status, &storedClaim, &storedError); err != nil {
		t.Fatal(err)
	}
	if status != "expired" || storedClaim != claimID || storedError != "delivery_expired" {
		t.Fatalf("expired claim state = status:%q claim:%q error:%q", status, storedClaim, storedError)
	}
	var auditCount int
	if err := server.db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.delivery.expired' AND target_id=?", jobID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("delivery expiry audit count = %d, want 1", auditCount)
	}
}

func TestNATSJobAcceptanceExpiresLateClaimButPreviouslyRecordedAcceptanceRemainsIdempotent(t *testing.T) {
	const deviceID = "77777777-7777-4777-8777-777777777777"
	const jobID = "88888888-8888-4888-8888-888888888888"
	const claimID = "99999999-9999-4999-8999-999999999999"
	const acceptanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	server, cleanup := newNATSDeliveryExpiryTestServer(t, deviceID, "late-acceptance-token", "120")
	defer cleanup()
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at)
		VALUES(?,?,'received',?,1,?)`, jobID, deviceID, claimID, expiredAt); err != nil {
		t.Fatal(err)
	}
	late := natsDeliveryExpiryAcceptance(deviceID, jobID, claimID, acceptanceID,
		"11111111-1111-4111-8111-111111111111", time.Now().UTC())
	lateAck, err := natsJobAcceptanceResponse(server, natsDeliveryExpiryAcceptanceRequest(late), late)
	if err != nil {
		t.Fatalf("process late NATS Job acceptance: %v", err)
	}
	if lateAck.Accepted || lateAck.HTTPStatus != 410 || lateAck.Error != "delivery_expired" {
		t.Fatalf("late NATS acceptance acknowledgement = %+v; want 410 delivery_expired", lateAck)
	}
	var status, storedAcceptance, storedError string
	if err := server.db.QueryRow("SELECT status,COALESCE(acceptance_id,''),COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&status, &storedAcceptance, &storedError); err != nil {
		t.Fatal(err)
	}
	if status != "expired" || storedAcceptance != "" || storedError != "delivery_expired" {
		t.Fatalf("late acceptance state = status:%q acceptance:%q error:%q", status, storedAcceptance, storedError)
	}

	// An acceptance committed before expiry remains idempotent after the
	// delivery deadline, including after the Server has restarted.
	const acceptedJobID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	const acceptedClaimID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	const acceptedAcceptanceID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	acceptedBefore := time.Now().UTC().Add(-2*time.Minute)
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')", acceptedJobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,accepted_at,acceptance_id,acceptance_recorded_at,delivery_expires_at)
		VALUES(?,?,'received',?,1,?,?,CURRENT_TIMESTAMP,?)`,
		acceptedJobID, deviceID, acceptedClaimID, acceptedBefore.Format(time.RFC3339Nano), acceptedAcceptanceID, expiredAt); err != nil {
		t.Fatal(err)
	}
	retry := natsDeliveryExpiryAcceptance(deviceID, acceptedJobID, acceptedClaimID, acceptedAcceptanceID,
		"eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", acceptedBefore)
	retryAck, err := natsJobAcceptanceResponse(server, natsDeliveryExpiryAcceptanceRequest(retry), retry)
	if err != nil {
		t.Fatalf("retry previously recorded NATS acceptance: %v", err)
	}
	if !retryAck.Accepted || retryAck.HTTPStatus != 200 || retryAck.Status != "already_recorded" {
		t.Fatalf("previously recorded NATS acceptance retry = %+v", retryAck)
	}
	var acceptedStatus string
	if err := server.db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", acceptedJobID, deviceID).Scan(&acceptedStatus); err != nil {
		t.Fatal(err)
	}
	if acceptedStatus != "received" {
		t.Fatalf("already accepted target changed after expiry: %q", acceptedStatus)
	}
}

func TestNATSJobAcceptanceUsesExactServerExpiryBoundary(t *testing.T) {
	base := time.Now().UTC().Add(5 * time.Minute).Truncate(time.Second)
	expiresAt := base.Add(time.Minute)
	cases := []struct {
		name string
		deviceID string
		jobID string
		messageID string
		serverNow time.Time
		wantStatus int
		wantTarget string
	}{
		{name:"immediately_before",deviceID:"12121212-1212-4212-8212-121212121212",jobID:"13131313-1313-4313-8313-131313131313",messageID:"14141414-1414-4414-8414-141414141414",serverNow:expiresAt.Add(-time.Nanosecond),wantStatus:200,wantTarget:"received"},
		{name:"exactly_at",deviceID:"21212121-2121-4212-8212-212121212121",jobID:"23232323-2323-4323-8323-232323232323",messageID:"24242424-2424-4424-8424-242424242424",serverNow:expiresAt,wantStatus:410,wantTarget:"expired"},
		{name:"immediately_after",deviceID:"31313131-3131-4313-8313-313131313131",jobID:"33333333-3333-4333-8333-333333333333",messageID:"34343434-3434-4434-8434-343434343434",serverNow:expiresAt.Add(time.Nanosecond),wantStatus:410,wantTarget:"expired"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			const claimID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
			const acceptanceID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
			server, cleanup := newNATSDeliveryExpiryTestServer(t,test.deviceID,"expiry-clock-token","120")
			defer cleanup()
			server.testNow = func() time.Time { return test.serverNow }
			if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
				test.jobID,"inventory.refresh","{}"); err != nil { t.Fatal(err) }
			if _, err := server.db.Exec("INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at) VALUES(?,?,'received',?,1,?)",
				test.jobID,test.deviceID,claimID,expiresAt.Format(time.RFC3339Nano)); err != nil { t.Fatal(err) }

			// Agent time is deliberately before the deadline in every case.
			acceptedAt := base.Add(-time.Hour)
			message := natsDeliveryExpiryAcceptance(test.deviceID,test.jobID,claimID,acceptanceID,test.messageID,acceptedAt)
			ack, err := natsJobAcceptanceResponse(server,natsDeliveryExpiryAcceptanceRequest(message),message)
			if err != nil { t.Fatal(err) }
			if ack.HTTPStatus != test.wantStatus {
				t.Fatalf("NATS acceptance at %s returned %d, want %d: %+v",
					test.serverNow.Format(time.RFC3339Nano),ack.HTTPStatus,test.wantStatus,ack)
			}

			var status, storedAcceptance, storedError string
			if err := server.db.QueryRow("SELECT status,COALESCE(acceptance_id,''),COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",
				test.jobID,test.deviceID).Scan(&status,&storedAcceptance,&storedError); err != nil { t.Fatal(err) }
			if status != test.wantTarget { t.Fatalf("target status=%q, want %q",status,test.wantTarget) }
			if test.wantTarget=="received" {
				if storedAcceptance!=acceptanceID||storedError!="" { t.Fatalf("accepted target acceptance=%q error=%q",storedAcceptance,storedError) }
			} else if storedAcceptance!=""||storedError!="delivery_expired" { t.Fatalf("expired target acceptance=%q error=%q",storedAcceptance,storedError) }

			var expiredAudits, acceptedAudits int
			if err:=server.db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.delivery.expired' AND target_id=?",test.jobID).Scan(&expiredAudits); err!=nil { t.Fatal(err) }
			if err:=server.db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.execution.accepted' AND target_id=?",test.jobID).Scan(&acceptedAudits); err!=nil { t.Fatal(err) }
			if test.wantTarget=="received" && (expiredAudits!=0||acceptedAudits!=1) { t.Fatalf("audit outcomes expired=%d accepted=%d",expiredAudits,acceptedAudits) }
			if test.wantTarget=="expired" && (expiredAudits!=1||acceptedAudits!=0) { t.Fatalf("audit outcomes expired=%d accepted=%d",expiredAudits,acceptedAudits) }
		})
	}
}
