package main

import (
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gitarman94/euryphos/internal/signing"
)

func insertDeliveryTestSigner(t *testing.T, db *sql.DB, keyID string, publicKey []byte, status string) {
	t.Helper()
	fingerprint := sha256.Sum256(publicKey)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO instruction_signing_keys(
		key_id,algorithm,public_key,fingerprint_sha256,status,created_at,updated_at
	) VALUES(?,?,?,?,?,?,?)`, keyID, signing.Algorithm, publicKey, hex.EncodeToString(fingerprint[:]), status, now, now); err != nil {
		t.Fatal(err)
	}
}

func newSignedDeliveryExpiryTestServer(t *testing.T, deviceID, deviceToken, ttl string) (*Server, deviceMTLSTestPKI, func()) {
	t.Helper()
	now := time.Now().UTC()
	cert := newDeviceMTLSTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", deviceToken, nil)
	addDeviceMTLSCertificateRecord(t, server, deviceID, cert, now)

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
	return server, cert, cleanup
}

func insertDeliveryExpiryTestJob(t *testing.T, db *sql.DB, jobID, deviceID string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO job_targets(job_id,device_id,status) VALUES(?,?,'queued')", jobID, deviceID); err != nil {
		t.Fatal(err)
	}
}

func signedDeliveryMTLSRequest(method, path string, cert deviceMTLSTestPKI, capability bool, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert.leaf, cert.issuer, cert.root},
		VerifiedChains: [][]*x509.Certificate{{cert.leaf, cert.issuer, cert.root}},
	}
	if capability {
		request.Header.Set(agentCapabilitiesHeader, signedDeliveryExpiryCapability)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

func TestNextJobRequiresSignedExpiryCapabilityWhenTTLIsEnabled(t *testing.T) {
	const deviceID = "device_expiry_capability"
	server, certificate, cleanup := newSignedDeliveryExpiryTestServer(t, deviceID, "delivery-expiry-token", "120")
	defer cleanup()
	insertDeliveryExpiryTestJob(t, server.db, "job-expiry-capability", deviceID)

	path := "/api/v1/devices/" + deviceID + "/jobs/next"
	request := signedDeliveryMTLSRequest(http.MethodGet, path, certificate, false, "")
	result := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(result, request)
	if result.Code != http.StatusUpgradeRequired {
		t.Fatalf("mTLS Agent without signed-expiry capability returned %d, want 426: %s", result.Code, result.Body.String())
	}
	var status, claimID string
	var expiry sql.NullString
	if err := server.db.QueryRow("SELECT status,COALESCE(claim_id,''),delivery_expires_at FROM job_targets WHERE job_id=? AND device_id=?",
		"job-expiry-capability", deviceID).Scan(&status, &claimID, &expiry); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || claimID != "" || expiry.Valid {
		t.Fatalf("unsupported Agent changed queued target: status=%q claim=%q expiry=%+v", status, claimID, expiry)
	}
}

func TestNextJobReturnsManifestSignedForExactPersistedClaimExpiry(t *testing.T) {
	const deviceID = "device_signed_delivery"
	const jobID = "job-signed-delivery"
	server, certificate, cleanup := newSignedDeliveryExpiryTestServer(t, deviceID, "signed-delivery-token", "120")
	defer cleanup()
	insertDeliveryExpiryTestJob(t, server.db, jobID, deviceID)

	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "test-delivery-signer"
	insertDeliveryTestSigner(t, server.db, keyID, privateKey.PublicKey().Bytes(), "active")
	server.testInstructionExpirySigner = func(_ context.Context, _ *sql.Tx, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
		manifestBytes, detached, err := signing.SignInstructionExpiry(privateKey, keyID, manifest)
		if err != nil {
			return signedInstructionExpiry{}, err
		}
		return signedInstructionExpiry{Manifest: manifestBytes, Signature: detached}, nil
	}

	path := "/api/v1/devices/" + deviceID + "/jobs/next"
	request := signedDeliveryMTLSRequest(http.MethodGet, path, certificate, true, "")
	result := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(result, request)
	if result.Code != http.StatusOK {
		t.Fatalf("signed delivery nextJob returned %d: %s", result.Code, result.Body.String())
	}
	var responseData struct {
		Job *struct {
			ID string `json:"id"`
			ClaimID string `json:"claim_id"`
			DeliveryExpiryRequired bool `json:"delivery_expiry_required"`
			Manifest json.RawMessage `json:"delivery_expiry_manifest"`
			Signature signing.DetachedSignature `json:"delivery_expiry_signature"`
		} `json:"job"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &responseData); err != nil {
		t.Fatalf("decode nextJob response: %v", err)
	}
	if responseData.Job == nil || responseData.Job.ID != jobID ||
		!responseData.Job.DeliveryExpiryRequired || len(responseData.Job.Manifest) == 0 {
		t.Fatalf("nextJob did not return its signed delivery claim: %s", result.Body.String())
	}

	var manifest signing.InstructionExpiryManifest
	if err := json.Unmarshal(responseData.Job.Manifest, &manifest); err != nil {
		t.Fatalf("decode returned canonical manifest: %v", err)
	}
	if err := signing.VerifyCanonicalInstructionExpiry(responseData.Job.Manifest, manifest); err != nil {
		t.Fatalf("returned manifest is not canonical: %v", err)
	}
	if manifest.DeviceID != deviceID || manifest.JobID != jobID || manifest.ClaimID != responseData.Job.ClaimID ||
		responseData.Job.Signature.KeyID != keyID || responseData.Job.Signature.Purpose != signing.PurposeInstruction {
		t.Fatalf("signed delivery identity mismatch: manifest=%+v signature=%+v", manifest, responseData.Job.Signature)
	}
	if err := signing.Verify(privateKey.PublicKey(), keyID, signing.PurposeInstruction,
		responseData.Job.Manifest, responseData.Job.Signature); err != nil {
		t.Fatalf("returned manifest signature invalid: %v", err)
	}

	var status, storedClaim, storedExpiry, storedSigner string
	if err := server.db.QueryRow("SELECT status,claim_id,delivery_expires_at,delivery_signer_key_id FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&status, &storedClaim, &storedExpiry, &storedSigner); err != nil {
		t.Fatal(err)
	}
	if status != "received" || storedClaim != manifest.ClaimID || storedExpiry != manifest.ExpiresAt || storedSigner != keyID {
		t.Fatalf("claim row does not match the signed expiry: status=%q claim=%q stored expiry=%q manifest expiry=%q stored signer=%q",
			status, storedClaim, storedExpiry, manifest.ExpiresAt, storedSigner)
	}
}

func TestExpiredUnacceptedReceiveLeaseIsRetiredRatherThanRequeued(t *testing.T) {
	const deviceID = "device_expired_lease"
	certificate := newDeviceMTLSTestPKI(t, deviceID, time.Now().UTC())
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "expired-lease-token", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, certificate, time.Now().UTC())

	const jobID = "job-expired-receive"
	const claimID = "88888888-8888-4888-8888-888888888888"
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at,updated_at)
		VALUES(?,?,'received',?,1,?,datetime('now','-11 minutes'))`, jobID, deviceID, claimID, expiredAt); err != nil {
		t.Fatal(err)
	}
	request := signedDeliveryMTLSRequest(http.MethodGet, "/api/v1/devices/"+deviceID+"/jobs/next", certificate, false, "")
	result := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(result, request)
	if result.Code != http.StatusOK {
		t.Fatalf("nextJob after expiry returned %d: %s", result.Code, result.Body.String())
	}
	var responseData map[string]any
	if err := json.Unmarshal(result.Body.Bytes(), &responseData); err != nil {
		t.Fatal(err)
	}
	if responseData["job"] != nil {
		t.Fatalf("expired unaccepted claim was reissued: %s", result.Body.String())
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

func TestLateAcceptanceExpiresClaimButExactPreviouslyRecordedAcceptanceRemainsIdempotent(t *testing.T) {
	const deviceID = "device_late_acceptance"
	certificate := newDeviceMTLSTestPKI(t, deviceID, time.Now().UTC())
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "late-acceptance-token", nil)
	defer cleanup()
	addDeviceMTLSCertificateRecord(t, server, deviceID, certificate, time.Now().UTC())

	const jobID = "job-late-acceptance"
	const claimID = "99999999-9999-4999-8999-999999999999"
	const acceptanceID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "late-acceptance-signer"
	insertDeliveryTestSigner(t, server.db, keyID, privateKey.PublicKey().Bytes(), "active")
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", jobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at,delivery_signer_key_id)
		VALUES(?,?,'received',?,1,?,?)`, jobID, deviceID, claimID, expiredAt, keyID); err != nil {
		t.Fatal(err)
	}
	acceptedAt := time.Now().UTC().Format(time.RFC3339Nano)
	body, err := json.Marshal(map[string]any{"claim_id": claimID, "acceptance_id": acceptanceID, "accepted_at": acceptedAt})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/accept"
	late := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(late, signedDeliveryMTLSRequest(http.MethodPost, path, certificate, true, string(body)))
	if late.Code != http.StatusGone {
		t.Fatalf("late acceptance returned %d, want 410: %s", late.Code, late.Body.String())
	}
	var status, storedAcceptance, storedError string
	if err := server.db.QueryRow("SELECT status,COALESCE(acceptance_id,''),COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",
		jobID, deviceID).Scan(&status, &storedAcceptance, &storedError); err != nil {
		t.Fatal(err)
	}
	if status != "expired" || storedAcceptance != "" || storedError != "delivery_expired" {
		t.Fatalf("late acceptance state = status:%q acceptance:%q error:%q", status, storedAcceptance, storedError)
	}

	// A separate claim whose acceptance was committed before expiry remains
	// idempotently accepted after the delivery deadline.
	const acceptedJobID = "job-already-accepted-before-expiry"
	const acceptedClaimID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	const acceptedAcceptanceID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	acceptedBefore := time.Now().UTC().Add(-2*time.Minute).Format(time.RFC3339Nano)
	_, err = server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'running')", acceptedJobID, "inventory.refresh", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,accepted_at,acceptance_id,acceptance_recorded_at,delivery_expires_at,delivery_signer_key_id)
		VALUES(?,?,'received',?,1,?,?,CURRENT_TIMESTAMP,?,?)`,
		acceptedJobID, deviceID, acceptedClaimID, acceptedBefore, acceptedAcceptanceID, expiredAt, keyID); err != nil {
		t.Fatal(err)
	}
	retryBody, err := json.Marshal(map[string]any{
		"claim_id": acceptedClaimID, "acceptance_id": acceptedAcceptanceID, "accepted_at": acceptedBefore,
	})
	if err != nil {
		t.Fatal(err)
	}
	retryPath := "/api/v1/devices/" + deviceID + "/jobs/" + acceptedJobID + "/accept"
	retry := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(retry, signedDeliveryMTLSRequest(http.MethodPost, retryPath, certificate, true, string(retryBody)))
	if retry.Code != http.StatusOK || !strings.Contains(retry.Body.String(), "already_recorded") {
		t.Fatalf("previously recorded acceptance retry returned %d: %s", retry.Code, retry.Body.String())
	}
	var acceptedStatus string
	if err := server.db.QueryRow("SELECT status FROM job_targets WHERE job_id=? AND device_id=?", acceptedJobID, deviceID).Scan(&acceptedStatus); err != nil {
		t.Fatal(err)
	}
	if acceptedStatus != "received" {
		t.Fatalf("already accepted target was changed after expiry: %q", acceptedStatus)
	}

	// A claim signed by a key revoked before its first acceptance cannot be
	// accepted from a stale Agent trust snapshot.
	const revokedJobID = "job-signer-revoked"
	const revokedClaimID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	const revokedAcceptanceID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	revokedKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	const revokedKeyID = "revoked-delivery-signer"
	insertDeliveryTestSigner(t, server.db, revokedKeyID, revokedKey.PublicKey().Bytes(), "revoked")
	if _, err := server.db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')", revokedJobID, "inventory.refresh", "{}"); err != nil {
		t.Fatal(err)
	}
	futureExpiry := time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at,delivery_signer_key_id)
		VALUES(?,?,'received',?,1,?,?)`, revokedJobID, deviceID, revokedClaimID, futureExpiry, revokedKeyID); err != nil {
		t.Fatal(err)
	}
	revokedBody, err := json.Marshal(map[string]any{
		"claim_id": revokedClaimID, "acceptance_id": revokedAcceptanceID,
		"accepted_at": time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatal(err)
	}
	revokedPath := "/api/v1/devices/" + deviceID + "/jobs/" + revokedJobID + "/accept"
	revokedResponse := httptest.NewRecorder()
	deviceMTLSRoutes(server).ServeHTTP(revokedResponse, signedDeliveryMTLSRequest(
		http.MethodPost, revokedPath, certificate, true, string(revokedBody)))
	if revokedResponse.Code != http.StatusGone {
		t.Fatalf("acceptance using revoked signer returned %d, want 410: %s", revokedResponse.Code, revokedResponse.Body.String())
	}
	var revokedStatus, revokedError string
	if err := server.db.QueryRow("SELECT status,COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",
		revokedJobID, deviceID).Scan(&revokedStatus, &revokedError); err != nil {
		t.Fatal(err)
	}
	if revokedStatus != "expired" || revokedError != "delivery_signer_revoked" {
		t.Fatalf("revoked signer target state status=%q error=%q", revokedStatus, revokedError)
	}
}

func TestDurableAcceptanceUsesExactServerExpiryBoundary(t *testing.T) {
	base := time.Now().UTC().Add(5 * time.Minute).Truncate(time.Second)
	expiresAt := base.Add(time.Minute)
	cases := []struct {
		name       string
		serverNow  time.Time
		wantStatus int
		wantTarget string
	}{
		{name: "immediately_before", serverNow: expiresAt.Add(-time.Nanosecond), wantStatus: http.StatusOK, wantTarget: "received"},
		{name: "exactly_at", serverNow: expiresAt, wantStatus: http.StatusGone, wantTarget: "expired"},
		{name: "immediately_after", serverNow: expiresAt.Add(time.Nanosecond), wantStatus: http.StatusGone, wantTarget: "expired"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			deviceID := "device-expiry-clock-" + test.name
			jobID := "job-expiry-clock-" + test.name
			claimID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
			acceptanceID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
			server, certificate, cleanup := newSignedDeliveryExpiryTestServer(
				t, deviceID, "expiry-clock-token", "120")
			defer cleanup()
			server.testNow = func() time.Time { return test.serverNow }

			privateKey, err := mldsa.GenerateKey(mldsa.MLDSA87())
			if err != nil {
				t.Fatal(err)
			}
			const signerID = "expiry-clock-signer"
			insertDeliveryTestSigner(t, server.db, signerID, privateKey.PublicKey().Bytes(), "active")
			if _, err := server.db.Exec(
				"INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
				jobID, "inventory.refresh", "{}"); err != nil {
				t.Fatal(err)
			}
			if _, err := server.db.Exec("INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,delivery_expires_at,delivery_signer_key_id) VALUES(?,?,'received',?,1,?,?)",
				jobID, deviceID, claimID, expiresAt.Format(time.RFC3339Nano), signerID); err != nil {
				t.Fatal(err)
			}

			// This Agent timestamp is deliberately before the deadline in every
			// case. The Server must use its own clock for the first acceptance.
			acceptedAt := base.Add(-time.Hour)
			body, err := json.Marshal(map[string]any{
				"claim_id": claimID, "acceptance_id": acceptanceID,
				"accepted_at": acceptedAt.Format(time.RFC3339Nano),
			})
			if err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/accept"
			result := httptest.NewRecorder()
			deviceMTLSRoutes(server).ServeHTTP(result,
				signedDeliveryMTLSRequest(http.MethodPost, path, certificate, true, string(body)))
			if result.Code != test.wantStatus {
				t.Fatalf("acceptance at %s returned %d, want %d: %s",
					test.serverNow.Format(time.RFC3339Nano), result.Code, test.wantStatus, result.Body.String())
			}

			var status, storedAcceptance, storedError string
			if err := server.db.QueryRow("SELECT status,COALESCE(acceptance_id,''),COALESCE(error,'') FROM job_targets WHERE job_id=? AND device_id=?",
				jobID, deviceID).Scan(&status, &storedAcceptance, &storedError); err != nil {
				t.Fatal(err)
			}
			if status != test.wantTarget {
				t.Fatalf("target status = %q, want %q", status, test.wantTarget)
			}
			if test.wantTarget == "received" {
				if storedAcceptance != acceptanceID || storedError != "" {
					t.Fatalf("accepted target stored acceptance=%q error=%q", storedAcceptance, storedError)
				}
			} else if storedAcceptance != "" || storedError != "delivery_expired" {
				t.Fatalf("expired target stored acceptance=%q error=%q", storedAcceptance, storedError)
			}

			var expiredAudits, acceptedAudits int
			if err := server.db.QueryRow(
				"SELECT count(*) FROM audit_log WHERE event_type='job.delivery.expired' AND target_id=?", jobID,
			).Scan(&expiredAudits); err != nil {
				t.Fatal(err)
			}
			if err := server.db.QueryRow(
				"SELECT count(*) FROM audit_log WHERE event_type='job.execution.accepted' AND target_id=?", jobID,
			).Scan(&acceptedAudits); err != nil {
				t.Fatal(err)
			}
			if test.wantTarget == "received" && (expiredAudits != 0 || acceptedAudits != 1) {
				t.Fatalf("audit outcomes expired=%d accepted=%d", expiredAudits, acceptedAudits)
			}
			if test.wantTarget == "expired" && (expiredAudits != 1 || acceptedAudits != 0) {
				t.Fatalf("audit outcomes expired=%d accepted=%d", expiredAudits, acceptedAudits)
			}
		})
	}
}
