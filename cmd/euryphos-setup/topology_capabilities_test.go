package main

import (
	"strings"
	"testing"
)

func TestSetupMultiNodeDependencyOrderIsStableAndDependencyFirst(t *testing.T) {
	catalog := defaultSetupMultiNodeCapabilityCatalog()
	got, err := orderSetupMultiNodeComponents(catalog.Components)
	if err != nil {
		t.Fatalf("order component graph: %v", err)
	}
	want := []string{
		"database/sqlserver/remote",
		"nats/remote",
		"master/distributed",
	}
	if len(got) != len(want) {
		t.Fatalf("dependency order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dependency order = %v, want %v", got, want)
		}
	}
}

func TestSetupMultiNodeDependencyOrderRejectsInvalidGraphs(t *testing.T) {
	t.Run("missing dependency", func(t *testing.T) {
		_, err := orderSetupMultiNodeComponents([]setupMultiNodeComponentCapability{
			{Key: "master", Dependencies: []string{"database"}},
		})
		if err == nil || !strings.Contains(err.Error(), "missing dependency") {
			t.Fatalf("missing dependency error = %v", err)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		_, err := orderSetupMultiNodeComponents([]setupMultiNodeComponentCapability{
			{Key: "database", Dependencies: []string{"master"}},
			{Key: "master", Dependencies: []string{"database"}},
		})
		if err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Fatalf("cycle error = %v", err)
		}
	})
	t.Run("duplicate", func(t *testing.T) {
		_, err := orderSetupMultiNodeComponents([]setupMultiNodeComponentCapability{
			{Key: "master"}, {Key: "master"},
		})
		if err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("duplicate key error = %v", err)
		}
	})
}

func TestSetupMultiNodeReadinessBlocksCurrentSingleNodeProfile(t *testing.T) {
	manifest := validSetupDeploymentManifest()
	report := evaluateSetupMultiNodeReadiness(manifest)

	if !report.ReadOnly || report.ExecutionEnabled {
		t.Fatalf("current multi-node readiness must remain read-only and blocked: %+v", report)
	}
	if len(report.DependencyOrder) != 3 ||
		report.DependencyOrder[0] != "database/sqlserver/remote" ||
		report.DependencyOrder[1] != "nats/remote" ||
		report.DependencyOrder[2] != "master/distributed" {
		t.Fatalf("unexpected dependency order: %v", report.DependencyOrder)
	}
	joined := strings.Join(report.BlockedReasons, "\n")
	for _, expected := range []string{
		"not a multi-node Custom topology",
		"rollout coordinator",
		"mTLS trust workflows",
		"Remote SQL Server database",
		"Remote NATS messaging",
		"Distributed Master",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("readiness report omitted blocker %q: %s", expected, joined)
		}
	}
	if len(report.Components) != 3 {
		t.Fatalf("component readiness count = %d, want 3", len(report.Components))
	}
}

func TestSetupMultiNodeReadinessRequiresEveryContractAndObservedRole(t *testing.T) {
	manifest := setupDeploymentManifest{
		Profile: "custom",
		MasterNodeID: "22222222-2222-4222-8222-222222222222",
		Nodes: []setupDeploymentNode{
			{
				ID: "22222222-2222-4222-8222-222222222222",
				Components: []setupDeploymentComponent{{Name: "master", State: "installed"}},
			},
			{
				ID: "33333333-3333-4333-8333-333333333333",
				Components: []setupDeploymentComponent{{Name: "database", State: "active", Engine: "sqlserver", Placement: "remote"}},
			},
			{
				ID: "44444444-4444-4444-8444-444444444444",
				Components: []setupDeploymentComponent{{Name: "nats", State: "active", Engine: "nats", Placement: "remote"}},
			},
		},
	}
	catalog := defaultSetupMultiNodeCapabilityCatalog()
	catalog.CoordinatorAvailable = true
	catalog.ServiceTrustAvailable = true
	for i := range catalog.Components {
		catalog.Components[i].RuntimeIntegrated = true
		catalog.Components[i].InstallerAvailable = true
		catalog.Components[i].HealthCheckAvailable = true
		catalog.Components[i].RollbackContractReady = true
	}

	ready := evaluateSetupMultiNodeReadinessWithCatalog(manifest, catalog)
	if !ready.ExecutionEnabled || len(ready.BlockedReasons) != 0 {
		t.Fatalf("fully qualified test topology should pass the injected capability contract: %+v", ready)
	}

	catalog.Components[0].RollbackContractReady = false
	blocked := evaluateSetupMultiNodeReadinessWithCatalog(manifest, catalog)
	if blocked.ExecutionEnabled || !strings.Contains(strings.Join(blocked.BlockedReasons, "\n"), "verified component-specific backup and rollback") {
		t.Fatalf("missing rollback contract did not block the plan: %+v", blocked)
	}
}

func TestSetupMultiNodeReadinessRejectsOneNodeEvenWhenCapabilitiesAreReady(t *testing.T) {
	manifest := setupDeploymentManifest{
		Profile: "custom",
		MasterNodeID: "22222222-2222-4222-8222-222222222222",
		Nodes: []setupDeploymentNode{{
			ID: "22222222-2222-4222-8222-222222222222",
			Components: []setupDeploymentComponent{
				{Name: "master", State: "installed"},
				{Name: "database", State: "active", Engine: "sqlserver", Placement: "remote"},
				{Name: "nats", State: "active", Engine: "nats", Placement: "remote"},
			},
		}},
	}
	catalog := defaultSetupMultiNodeCapabilityCatalog()
	catalog.CoordinatorAvailable = true
	catalog.ServiceTrustAvailable = true
	for i := range catalog.Components {
		catalog.Components[i].RuntimeIntegrated = true
		catalog.Components[i].InstallerAvailable = true
		catalog.Components[i].HealthCheckAvailable = true
		catalog.Components[i].RollbackContractReady = true
	}
	report := evaluateSetupMultiNodeReadinessWithCatalog(manifest, catalog)
	if report.ExecutionEnabled || !strings.Contains(strings.Join(report.BlockedReasons, "\n"), "at least two validated nodes") {
		t.Fatalf("single-node custom topology should remain blocked: %+v", report)
	}
}
