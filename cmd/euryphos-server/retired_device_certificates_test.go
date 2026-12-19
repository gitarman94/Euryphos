package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRetiredDeviceCertificateInventoryOnlyListsFinalizedNonRolledBackIdentities(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_retired_certificate_inventory"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	activation := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate)
	if activation.Code != http.StatusOK {
		t.Fatalf("activation status=%d body=%s", activation.Code, activation.Body.String())
	}

	inventory := httptest.NewRecorder()
	server.retiredDeviceCertificateInventory(inventory, httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates?page=1&page_size=10", nil))
	if inventory.Code != http.StatusOK {
		t.Fatalf("unfinalized rotation inventory status=%d body=%s", inventory.Code, inventory.Body.String())
	}
	var before struct {
		Items []retiredDeviceCertificateItem `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(inventory.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	if before.Total != 0 || len(before.Items) != 0 {
		t.Fatalf("activated but unfinalized certificate was listed for retirement: %#v", before)
	}

	finalize := sendDeviceCertificateRotationRequest(t,
		http.HandlerFunc(server.finalizeDeviceCertificateRotation),
		deviceID, "finalize", staged.RotationID, "", candidate)
	if finalize.Code != http.StatusOK {
		t.Fatalf("finalize status=%d body=%s", finalize.Code, finalize.Body.String())
	}

	inventory = httptest.NewRecorder()
	server.retiredDeviceCertificateInventory(inventory, httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates?page=1&page_size=10", nil))
	if inventory.Code != http.StatusOK {
		t.Fatalf("finalized rotation inventory status=%d body=%s", inventory.Code, inventory.Body.String())
	}
	var after struct {
		Items []retiredDeviceCertificateItem `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(inventory.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if after.Total != 1 || len(after.Items) != 1 {
		t.Fatalf("finalized previous identity count=%d items=%d, want exactly one", after.Total, len(after.Items))
	}
	item := after.Items[0]
	if item.RotationID != staged.RotationID || item.DeviceID != deviceID ||
		item.SerialNumber != strings.ToUpper(active.leaf.SerialNumber.Text(16)) ||
		!strings.EqualFold(item.FingerprintSHA256, deviceCertificateFingerprint(active.leaf)) ||
		item.CertificateChainPEM != string(active.chainPEM) ||
		item.PrivateKeyIncluded || item.RetirementState != "retired_previous_identity" {
		t.Fatalf("retired certificate metadata did not match the previous public identity: %#v", item)
	}
	if strings.Contains(item.CertificateChainPEM, "PRIVATE KEY") {
		t.Fatal("retired certificate inventory exposed private-key material")
	}
}

func TestRetiredDeviceCertificateInventoryExcludesRolledBackRotation(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_rolled_back_certificate_inventory"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)

	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	activation := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate)
	if activation.Code != http.StatusOK {
		t.Fatalf("activation status=%d body=%s", activation.Code, activation.Body.String())
	}
	rollback := sendDeviceCertificateRotationRequest(t,
		server.deviceCertificateRotationPeerAuth(server.rollbackDeviceCertificateRotation),
		deviceID, "rollback", staged.RotationID, "NATS replacement identity did not reconnect.", active)
	if rollback.Code != http.StatusOK {
		t.Fatalf("rollback status=%d body=%s", rollback.Code, rollback.Body.String())
	}

	inventory := httptest.NewRecorder()
	server.retiredDeviceCertificateInventory(inventory, httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates", nil))
	if inventory.Code != http.StatusOK {
		t.Fatalf("rolled-back rotation inventory status=%d body=%s", inventory.Code, inventory.Body.String())
	}
	var result struct {
		Items []retiredDeviceCertificateItem `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(inventory.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 0 || len(result.Items) != 0 {
		t.Fatalf("rolled-back previous identity was listed for retirement: %#v", result)
	}
}

func TestRetiredDeviceCertificateInventoryIsAdminOnlyAndBoundsPagination(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	const deviceID = "device_retired_certificate_admin_only"
	active := shortLivedDeviceCertificateTestPKI(t, deviceID, now)
	server, cleanup := newDeviceCertificateTestServer(t, deviceID, "approved", "legacy-bearer", nil)
	defer cleanup()
	server.testNow = func() time.Time { return now }
	addNATSDeviceCertificateRecord(t, server, deviceID, active, now)
	candidate, staged := stageDeviceCertificateForActivationTest(t, server, deviceID, active, now)
	if result := sendDeviceCertificateRotationRequest(t, server.deviceCertificateRotationPeerAuth(server.activateDeviceCertificateRotation),
		deviceID, "activation", staged.RotationID, "", candidate); result.Code != http.StatusOK {
		t.Fatalf("activation status=%d body=%s", result.Code, result.Body.String())
	}
	if result := sendDeviceCertificateRotationRequest(t, http.HandlerFunc(server.finalizeDeviceCertificateRotation),
		deviceID, "finalize", staged.RotationID, "", candidate); result.Code != http.StatusOK {
		t.Fatalf("finalize status=%d body=%s", result.Code, result.Body.String())
	}

	handler := apiRoutes(server)
	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated inventory status=%d, want 401", unauthorized.Code)
	}
	badPage := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates?page=1&page_size=101", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	handler.ServeHTTP(badPage, request)
	if badPage.Code != http.StatusBadRequest || !strings.Contains(badPage.Body.String(), "invalid_page_size") {
		t.Fatalf("oversized page request status=%d body=%s", badPage.Code, badPage.Body.String())
	}
	authorized := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet,
		"/api/v1/maintenance/retired-device-certificates", nil)
	request.Header.Set("Authorization", "Bearer test-admin")
	handler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("admin inventory status=%d body=%s", authorized.Code, authorized.Body.String())
	}
}
