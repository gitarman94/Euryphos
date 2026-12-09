package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestJobResultsAreAuthenticatedStructuredAndPaginated(t *testing.T) {
	db, err := openDatabase(filepath.Join(t.TempDir(), "job-results.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	const jobID = "job-results"
	for _, device := range []struct {
		id, hostname string
	}{
		{"device-result-success", "success-host"},
		{"device-result-failure", "failure-host"},
		{"device-result-queued", "queued-host"},
	} {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO devices(id,status,hostname) VALUES(?,'approved',?)",
			device.id, device.hostname); err != nil {
			t.Fatalf("insert device %q: %v", device.id, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO jobs(id,action,payload,status) VALUES(?,'patch.scan','{}','completed_with_errors')",
		jobID); err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		deviceID, status, result, failure, updatedAt string
	}{
		{"device-result-success", "succeeded", "{\"exit_code\":0,\"packages_checked\":17}", "", "2026-12-09 04:00:00"},
		{"device-result-failure", "failed", "{\"exit_code\":7,\"message\":\"repository unavailable\"}", "patch_action_failed", "2026-12-09 03:59:00"},
		{"device-result-queued", "queued", "", "", "2026-12-09 03:58:00"},
	} {
		var result any
		if target.result != "" {
			result = target.result
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id,status,result,error,updated_at) VALUES(?,?,?,?,?,?)",
			jobID, target.deviceID, target.status, result, target.failure, target.updatedAt); err != nil {
			t.Fatalf("insert job target %q: %v", target.deviceID, err)
		}
	}

	handler := securityHeaders(routes(&Server{
		db: db,
		testAdminToken: "admin-test-token",
	}))
	performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/"+jobID+"/results", "", "", http.StatusUnauthorized)

	raw := performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/"+jobID+"/results?page=1&page_size=2",
		"admin-test-token", "", http.StatusOK)
	var firstPage map[string]any
	if err := json.Unmarshal(raw, &firstPage); err != nil {
		t.Fatalf("decode first result page: %v", err)
	}
	if firstPage["job_id"] != jobID || firstPage["job_status"] != "completed_with_errors" ||
		firstPage["count"] != float64(2) || firstPage["total"] != float64(3) ||
		firstPage["result_count"] != float64(2) || firstPage["page"] != float64(1) ||
		firstPage["page_size"] != float64(2) || firstPage["has_more"] != true {
		t.Fatalf("unexpected first page metadata: %+v", firstPage)
	}
	statusCounts, ok := firstPage["status_counts"].(map[string]any)
	if !ok || statusCounts["succeeded"] != float64(1) ||
		statusCounts["failed"] != float64(1) || statusCounts["queued"] != float64(1) {
		t.Fatalf("unexpected status summary: %+v", firstPage["status_counts"])
	}
	items, ok := firstPage["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("unexpected first page items: %#v", firstPage["items"])
	}
	first, ok := items[0].(map[string]any)
	if !ok || first["device_id"] != "device-result-success" ||
		first["hostname"] != "success-host" || first["status"] != "succeeded" ||
		first["has_result"] != true {
		t.Fatalf("successful result row was not returned: %#v", items[0])
	}
	firstResult, _ := json.Marshal(first["result"])
	if string(firstResult) != "{\"exit_code\":0,\"packages_checked\":17}" {
		t.Fatalf("structured success result = %s", firstResult)
	}
	second, ok := items[1].(map[string]any)
	if !ok || second["device_id"] != "device-result-failure" ||
		second["status"] != "failed" || second["error"] != "patch_action_failed" {
		t.Fatalf("failed result row was not returned: %#v", items[1])
	}
	secondResult, _ := json.Marshal(second["result"])
	if string(secondResult) != "{\"exit_code\":7,\"message\":\"repository unavailable\"}" {
		t.Fatalf("structured failure result = %s", secondResult)
	}

	secondRaw := performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/"+jobID+"/results?page=2&page_size=2",
		"admin-test-token", "", http.StatusOK)
	var secondPage map[string]any
	if err := json.Unmarshal(secondRaw, &secondPage); err != nil {
		t.Fatalf("decode second result page: %v", err)
	}
	secondItems, ok := secondPage["items"].([]any)
	if !ok || len(secondItems) != 1 || secondPage["count"] != float64(1) ||
		secondPage["has_more"] != false {
		t.Fatalf("unexpected second result page: %+v", secondPage)
	}
	queued, ok := secondItems[0].(map[string]any)
	if !ok || queued["device_id"] != "device-result-queued" || queued["has_result"] != false || queued["result"] != nil {
		t.Fatalf("queued target should have no fabricated result: %#v", secondItems[0])
	}

	performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/"+jobID+"/results?page=1&page_size=101",
		"admin-test-token", "", http.StatusBadRequest)
	performRequest(t, handler, http.MethodGet,
		"/api/v1/jobs/missing/results",
		"admin-test-token", "", http.StatusNotFound)
}
