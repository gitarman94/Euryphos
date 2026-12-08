package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "net/http"
    "path/filepath"
    "strings"
    "testing"
    "time"
)

func seedJobAcceptanceTarget(t *testing.T, db *sql.DB, jobID, deviceID, deviceToken, claimID string, acceptedAt, acceptanceID string, stale bool) {
    t.Helper()
    if _, err := db.Exec("INSERT INTO devices(id,hostname,status,token_hash) VALUES(?,?,'approved',?)",
        deviceID, deviceID+"-host", hash(deviceToken)); err != nil {
        t.Fatalf("seed accepted-job device: %v", err)
    }
    if _, err := db.Exec("INSERT INTO jobs(id,action,payload,status) VALUES(?,?,?,'queued')",
        jobID, "inventory.refresh", "{}"); err != nil {
        t.Fatalf("seed accepted-job job: %v", err)
    }
    var insert string
    if stale {
        insert = "INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,accepted_at,acceptance_id,acceptance_recorded_at,updated_at) VALUES(?,?,'received',?,1,?,?,CASE WHEN ?='' THEN NULL ELSE CURRENT_TIMESTAMP END,datetime('now','-11 minutes'))"
    } else {
        insert = "INSERT INTO job_targets(job_id,device_id,status,claim_id,attempt_count,accepted_at,acceptance_id,acceptance_recorded_at,updated_at) VALUES(?,?,'received',?,1,?,?,CASE WHEN ?='' THEN NULL ELSE CURRENT_TIMESTAMP END,CURRENT_TIMESTAMP)"
    }
    var acceptedValue any
    var acceptanceValue any
    if acceptedAt != "" { acceptedValue = acceptedAt }
    if acceptanceID != "" { acceptanceValue = acceptanceID }
    if _, err := db.Exec(insert, jobID, deviceID, claimID, acceptedValue, acceptanceValue, acceptanceID); err != nil {
        t.Fatalf("seed accepted-job target: %v", err)
    }
}

func newJobAcceptanceTestDB(t *testing.T) (*sql.DB, http.Handler) {
    t.Helper()
    db, err := openDatabase(filepath.Join(t.TempDir(), "job-acceptance.db"))
    if err != nil { t.Fatal(err) }
    ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
    defer cancel()
    if err := migrate(ctx, db); err != nil {
        db.Close()
        t.Fatalf("migrate job-acceptance database: %v", err)
    }
    return db, securityHeaders(routes(&Server{db: db}))
}

func TestJobAcceptanceIsClaimBoundDurableAndIdempotent(t *testing.T) {
    db, handler := newJobAcceptanceTestDB(t)
    defer db.Close()
    const jobID = "job-acceptance-idempotent"
    const deviceID = "device-acceptance-idempotent"
    const deviceToken = "acceptance-device-token"
    const claimID = "11111111-1111-4111-8111-111111111111"
    const acceptanceID = "22222222-2222-4222-8222-222222222222"
    seedJobAcceptanceTarget(t, db, jobID, deviceID, deviceToken, claimID, "", "", false)
    acceptedAt := time.Now().UTC().Format(time.RFC3339Nano)
    path := "/api/v1/devices/" + deviceID + "/jobs/" + jobID + "/accept"
    body, err := json.Marshal(map[string]any{
        "claim_id": claimID, "acceptance_id": acceptanceID, "accepted_at": acceptedAt,
    })
    if err != nil { t.Fatal(err) }

    first := performRequest(t, handler, http.MethodPost, path, deviceToken, string(body), http.StatusOK)
    if !strings.Contains(string(first), "\"status\":\"accepted\"") {
        t.Fatalf("first acceptance response = %s", first)
    }
    second := performRequest(t, handler, http.MethodPost, path, deviceToken, string(body), http.StatusOK)
    if !strings.Contains(string(second), "\"status\":\"already_recorded\"") {
        t.Fatalf("duplicate acceptance response = %s", second)
    }

    var targetStatus, storedAt, storedID string
    if err := db.QueryRow("SELECT status,accepted_at,acceptance_id FROM job_targets WHERE job_id=? AND device_id=?",
        jobID, deviceID).Scan(&targetStatus, &storedAt, &storedID); err != nil {
        t.Fatal(err)
    }
    if targetStatus != "received" || storedAt != acceptedAt || storedID != acceptanceID {
        t.Fatalf("persisted acceptance = status:%q accepted_at:%q acceptance_id:%q", targetStatus, storedAt, storedID)
    }
    var auditCount int
    if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE event_type='job.execution.accepted' AND target_id=?",
        jobID).Scan(&auditCount); err != nil {
        t.Fatal(err)
    }
    if auditCount != 1 {
        t.Fatalf("acceptance audit rows=%d, want 1 after duplicate retry", auditCount)
    }

    otherID := "33333333-3333-4333-8333-333333333333"
    otherBody, _ := json.Marshal(map[string]any{
        "claim_id": claimID, "acceptance_id": otherID, "accepted_at": acceptedAt,
    })
    performRequest(t, handler, http.MethodPost, path, deviceToken, string(otherBody), http.StatusConflict)
    wrongClaimBody, _ := json.Marshal(map[string]any{
        "claim_id": "44444444-4444-4444-8444-444444444444",
        "acceptance_id": acceptanceID, "accepted_at": acceptedAt,
    })
    performRequest(t, handler, http.MethodPost, path, deviceToken, string(wrongClaimBody), http.StatusConflict)
    unknownBody := "{\"claim_id\":\"" + claimID + "\",\"acceptance_id\":\"" + acceptanceID + "\",\"accepted_at\":\"" + acceptedAt + "\",\"extra\":true}"
    performRequest(t, handler, http.MethodPost, path, deviceToken, unknownBody, http.StatusBadRequest)
}

func TestReceiveLeaseDoesNotRequeueDurablyAcceptedClaim(t *testing.T) {
    db, handler := newJobAcceptanceTestDB(t)
    defer db.Close()
    const jobID = "job-accepted-lease"
    const deviceID = "device-accepted-lease"
    const deviceToken = "accepted-lease-token"
    const claimID = "55555555-5555-4555-8555-555555555555"
    const acceptanceID = "66666666-6666-4666-8666-666666666666"
    acceptedAt := time.Now().UTC().Add(-11*time.Minute).Format(time.RFC3339Nano)
    seedJobAcceptanceTarget(t, db, jobID, deviceID, deviceToken, claimID, acceptedAt, acceptanceID, true)
    body := performRequest(t, handler, http.MethodGet,
        "/api/v1/devices/"+deviceID+"/jobs/next", deviceToken, "", http.StatusOK)
    var response map[string]any
    if err := json.Unmarshal(body, &response); err != nil { t.Fatal(err) }
    if response["job"] != nil {
        t.Fatalf("accepted claim was delivered again after receive lease expiry: %s", body)
    }
    var status, storedClaim, storedAcceptance string
    if err := db.QueryRow("SELECT status,claim_id,acceptance_id FROM job_targets WHERE job_id=? AND device_id=?",
        jobID, deviceID).Scan(&status, &storedClaim, &storedAcceptance); err != nil {
        t.Fatal(err)
    }
    if status != "received" || storedClaim != claimID || storedAcceptance != acceptanceID {
        t.Fatalf("accepted target was changed by lease recovery: status=%q claim=%q acceptance=%q",
            status, storedClaim, storedAcceptance)
    }
}

func TestReceiveLeaseStillReclaimsUnacceptedClaim(t *testing.T) {
    db, handler := newJobAcceptanceTestDB(t)
    defer db.Close()
    const jobID = "job-unaccepted-lease"
    const deviceID = "device-unaccepted-lease"
    const deviceToken = "unaccepted-lease-token"
    const oldClaimID = "77777777-7777-4777-8777-777777777777"
    seedJobAcceptanceTarget(t, db, jobID, deviceID, deviceToken, oldClaimID, "", "", true)
    body := performRequest(t, handler, http.MethodGet,
        "/api/v1/devices/"+deviceID+"/jobs/next", deviceToken, "", http.StatusOK)
    var response map[string]any
    if err := json.Unmarshal(body, &response); err != nil { t.Fatal(err) }
    job, ok := response["job"].(map[string]any)
    if !ok || job["id"] != jobID || job["claim_id"] == oldClaimID || job["attempt"] != float64(2) {
        t.Fatalf("unaccepted expired receive lease was not reclaimed with a new claim: %s", body)
    }
}
