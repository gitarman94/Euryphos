package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPolicyDefinitionPersistsAndKeepsImmutableRevisionHistory(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	raw := performRequest(t, handler, http.MethodPost, "/api/v1/policies", "admin-test-token",
		`{"name":"Baseline security","description":"Approved configuration baseline","definition":{"mode":"validate_only","checks":[{"id":"firewall","enabled":true}]}}`, http.StatusCreated)
	var created struct {
		ID          string `json:"policy_id"`
		RevisionID  string `json:"revision_id"`
		Revision    int64  `json:"revision_number"`
		Persistence string `json:"persistence"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || created.ID == "" || created.RevisionID == "" ||
		created.Revision != 1 || created.Persistence != "persistent" {
		t.Fatalf("Policy create=%s err=%v", raw, err)
	}
	next := performRequest(t, handler, http.MethodPost, "/api/v1/policies/"+created.ID+"/revisions", "admin-test-token",
		`{"definition":{"mode":"validate_and_fix","checks":[{"id":"firewall","enabled":true}]}}`, http.StatusCreated)
	var second struct {
		ID       string `json:"revision_id"`
		Revision int64  `json:"revision_number"`
	}
	if err := json.Unmarshal(next, &second); err != nil || second.ID == "" || second.Revision != 2 {
		t.Fatalf("Policy revision=%s err=%v", next, err)
	}
	detail := performRequest(t, handler, http.MethodGet, "/api/v1/policies/"+created.ID, "admin-test-token", "", http.StatusOK)
	var view struct {
		Policy struct {
			Persistence string `json:"persistence"`
		} `json:"policy"`
		Revisions []struct {
			ID       string          `json:"id"`
			Number   int64           `json:"revision_number"`
			Definition json.RawMessage `json:"definition"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(detail, &view); err != nil || view.Policy.Persistence != "persistent" || len(view.Revisions) != 2 ||
		view.Revisions[0].ID != created.RevisionID || view.Revisions[0].Number != 1 ||
		view.Revisions[1].ID != second.ID || view.Revisions[1].Number != 2 {
		t.Fatalf("Policy revision history=%s err=%v", detail, err)
	}
	list := performRequest(t, handler, http.MethodGet, "/api/v1/policies", "admin-test-token", "", http.StatusOK)
	var catalog struct {
		Count int `json:"count"`
		Items []struct {
			ID          string `json:"id"`
			Latest      int64  `json:"latest_revision"`
			Persistence string `json:"persistence"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list, &catalog); err != nil || catalog.Count != 1 || len(catalog.Items) != 1 ||
		catalog.Items[0].ID != created.ID || catalog.Items[0].Latest != 2 || catalog.Items[0].Persistence != "persistent" {
		t.Fatalf("Policy catalog=%s err=%v", list, err)
	}
	var auditCount int
	if err := db.QueryRow("SELECT count(*) FROM audit_log WHERE target_type='policy' AND target_id=?", created.ID).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("Policy audit events=%d err=%v", auditCount, err)
	}
}

func TestPolicyEndpointsRejectUnauthenticatedAndInvalidDefinitions(t *testing.T) {
	db := newDeviceTargetTestDB(t)
	handler := securityHeaders(routes(&Server{db: db, testAdminToken: "admin-test-token"}))
	performRequest(t, handler, http.MethodGet, "/api/v1/policies", "", "", http.StatusUnauthorized)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies", "admin-test-token",
		`{"name":"Invalid","definition":[]}`, http.StatusBadRequest)
	performRequest(t, handler, http.MethodPost, "/api/v1/policies/missing/revisions", "admin-test-token",
		`{"definition":{"mode":"validate_only"}}`, http.StatusNotFound)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM policies").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid requests left %d Policy rows (err=%v)", count, err)
	}
}
