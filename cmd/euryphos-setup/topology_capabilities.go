package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// setupMultiNodeComponentCapability describes the contracts required before
// Setup may include a component in a coordinated multi-node upgrade. These
// flags are deliberately separate: a running service is not proof that its
// installer, health checks or rollback procedure are safe.
type setupMultiNodeComponentCapability struct {
	Key                   string
	Label                 string
	ManifestName          string
	Engine                string
	Placement             string
	Dependencies          []string
	RuntimeIntegrated     bool
	InstallerAvailable    bool
	HealthCheckAvailable  bool
	RollbackContractReady bool
}

type setupMultiNodeCapabilityCatalog struct {
	CoordinatorAvailable  bool
	ServiceTrustAvailable bool
	Components            []setupMultiNodeComponentCapability
}

type setupMultiNodeComponentStatus struct {
	Key                   string
	Label                 string
	Dependencies          []string
	ObservedNodeIDs       []string
	RuntimeIntegrated     bool
	InstallerAvailable    bool
	HealthCheckAvailable  bool
	RollbackContractReady bool
	Ready                 bool
	BlockedReasons        []string
}

type setupMultiNodeReadiness struct {
	ReadOnly         bool
	Profile          string
	NodeCount        int
	ExecutionEnabled bool
	DependencyOrder  []string
	Components       []setupMultiNodeComponentStatus
	BlockedReasons   []string
}

// apiValue uses an explicit API shape so internal Go field names are not
// accidentally exposed as a public JSON contract.
func (r setupMultiNodeReadiness) apiValue() map[string]any {
	components := make([]map[string]any, 0, len(r.Components))
	for _, component := range r.Components {
		components = append(components, map[string]any{
			"key": component.Key,
			"label": component.Label,
			"dependencies": append([]string(nil), component.Dependencies...),
			"observed_node_ids": append([]string(nil), component.ObservedNodeIDs...),
			"runtime_integrated": component.RuntimeIntegrated,
			"installer_available": component.InstallerAvailable,
			"health_check_available": component.HealthCheckAvailable,
			"rollback_contract_ready": component.RollbackContractReady,
			"ready": component.Ready,
			"blocked_reasons": append([]string(nil), component.BlockedReasons...),
		})
	}
	return map[string]any{
		"read_only": r.ReadOnly,
		"profile": r.Profile,
		"node_count": r.NodeCount,
		"execution_enabled": r.ExecutionEnabled,
		"dependency_order": append([]string(nil), r.DependencyOrder...),
		"components": components,
		"blocked_reasons": append([]string(nil), r.BlockedReasons...),
	}
}

// The initial catalog records the intended distributed roles, not an
// assertion that they can be installed today. All execution gates remain
// false until each prerequisite has its own runtime, installer, health and
// recovery contract and the coordinator is implemented.
func defaultSetupMultiNodeCapabilityCatalog() setupMultiNodeCapabilityCatalog {
	return setupMultiNodeCapabilityCatalog{
		CoordinatorAvailable:  false,
		ServiceTrustAvailable: false,
		Components: []setupMultiNodeComponentCapability{
			{
				Key: "database/sqlserver/remote", Label: "Remote SQL Server database",
				ManifestName: "database", Engine: "sqlserver", Placement: "remote",
				RuntimeIntegrated: false, InstallerAvailable: false,
				HealthCheckAvailable: false, RollbackContractReady: false,
			},
			{
				Key: "nats/remote", Label: "Remote NATS messaging",
				ManifestName: "nats", Engine: "nats", Placement: "remote",
				RuntimeIntegrated: false, InstallerAvailable: false,
				HealthCheckAvailable: false, RollbackContractReady: false,
			},
			{
				Key: "master/distributed", Label: "Distributed Master",
				ManifestName: "master",
				Dependencies: []string{"database/sqlserver/remote", "nats/remote"},
				RuntimeIntegrated: false, InstallerAvailable: false,
				HealthCheckAvailable: false, RollbackContractReady: false,
			},
		},
	}
}

// orderSetupMultiNodeComponents returns a stable dependency-first order. It
// only computes an advisory order; it does not authorize or execute a change.
func orderSetupMultiNodeComponents(components []setupMultiNodeComponentCapability) ([]string, error) {
	byKey := make(map[string]setupMultiNodeComponentCapability, len(components))
	indegree := make(map[string]int, len(components))
	dependents := make(map[string][]string, len(components))

	for _, component := range components {
		key := strings.TrimSpace(component.Key)
		if key == "" {
			return nil, errors.New("multi-node component capability has an empty key")
		}
		if _, exists := byKey[key]; exists {
			return nil, fmt.Errorf("duplicate multi-node component capability %q", key)
		}
		component.Key = key
		byKey[key] = component
		indegree[key] = 0
	}

	for _, component := range components {
		for _, dependency := range component.Dependencies {
			dependency = strings.TrimSpace(dependency)
			if dependency == "" {
				return nil, fmt.Errorf("component %q declares an empty dependency", component.Key)
			}
			if _, exists := byKey[dependency]; !exists {
				return nil, fmt.Errorf("component %q requires missing dependency %q", component.Key, dependency)
			}
			indegree[component.Key]++
			dependents[dependency] = append(dependents[dependency], component.Key)
		}
	}

	ready := make([]string, 0, len(components))
	for key, count := range indegree {
		if count == 0 {
			ready = append(ready, key)
		}
	}
	sort.Strings(ready)

	ordered := make([]string, 0, len(components))
	for len(ready) > 0 {
		key := ready[0]
		ready = ready[1:]
		ordered = append(ordered, key)

		for _, dependent := range dependents[key] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				ready = append(ready, dependent)
			}
		}
		sort.Strings(ready)
	}
	if len(ordered) != len(components) {
		return nil, errors.New("multi-node component dependency graph contains a cycle")
	}
	return ordered, nil
}

func evaluateSetupMultiNodeReadiness(manifest setupDeploymentManifest) setupMultiNodeReadiness {
	return evaluateSetupMultiNodeReadinessWithCatalog(manifest, defaultSetupMultiNodeCapabilityCatalog())
}

func evaluateSetupMultiNodeReadinessWithCatalog(
	manifest setupDeploymentManifest,
	catalog setupMultiNodeCapabilityCatalog,
) setupMultiNodeReadiness {
	report := setupMultiNodeReadiness{
		ReadOnly: true, Profile: manifest.Profile, NodeCount: len(manifest.Nodes),
		ExecutionEnabled: false, DependencyOrder: []string{},
		Components: []setupMultiNodeComponentStatus{}, BlockedReasons: []string{},
	}
	addBlocker := func(reason string) {
		reason = strings.TrimSpace(reason)
		if reason == "" {
			return
		}
		for _, existing := range report.BlockedReasons {
			if existing == reason {
				return
			}
		}
		report.BlockedReasons = append(report.BlockedReasons, reason)
	}

	if manifest.Profile != "custom" {
		addBlocker(fmt.Sprintf("The inspected profile %q is not a multi-node Custom topology; the supported single-node upgrade remains a separate P1.5.4 workflow.", manifest.Profile))
	}
	if len(manifest.Nodes) < 2 {
		addBlocker("A multi-node topology must contain at least two validated nodes.")
	}
	if strings.TrimSpace(manifest.MasterNodeID) == "" {
		addBlocker("The manifest does not identify the Master node.")
	} else {
		masterFound := false
		for _, node := range manifest.Nodes {
			if node.ID == manifest.MasterNodeID {
				masterFound = true
				break
			}
		}
		if !masterFound {
			addBlocker("The manifest Master node identity does not match any listed node.")
		}
	}
	if !catalog.CoordinatorAvailable {
		addBlocker("The multi-node rollout coordinator, durable per-node progress and interruption reconciliation are not implemented.")
	}
	if !catalog.ServiceTrustAvailable {
		addBlocker("The P2 service-identity and internal mTLS trust workflows are not available; multi-node changes remain blocked.")
	}

	order, orderErr := orderSetupMultiNodeComponents(catalog.Components)
	if orderErr != nil {
		addBlocker("The component dependency graph is invalid: " + orderErr.Error())
	} else {
		report.DependencyOrder = order
	}

	for _, capability := range catalog.Components {
		status := setupMultiNodeComponentStatus{
			Key: capability.Key, Label: capability.Label,
			Dependencies: append([]string(nil), capability.Dependencies...),
			ObservedNodeIDs: []string{},
			RuntimeIntegrated: capability.RuntimeIntegrated,
			InstallerAvailable: capability.InstallerAvailable,
			HealthCheckAvailable: capability.HealthCheckAvailable,
			RollbackContractReady: capability.RollbackContractReady,
			Ready: false, BlockedReasons: []string{},
		}
		addComponentBlocker := func(reason string) {
			for _, existing := range status.BlockedReasons {
				if existing == reason {
					return
				}
			}
			status.BlockedReasons = append(status.BlockedReasons, reason)
			addBlocker(capability.Label + ": " + reason + ".")
		}

		for _, node := range manifest.Nodes {
			for _, component := range node.Components {
				if component.Name == capability.ManifestName &&
					component.Engine == capability.Engine &&
					component.Placement == capability.Placement {
					status.ObservedNodeIDs = append(status.ObservedNodeIDs, node.ID)
					break
				}
			}
		}
		sort.Strings(status.ObservedNodeIDs)
		if len(status.ObservedNodeIDs) == 0 {
			addComponentBlocker("required component is not recorded in the deployment manifest")
		}
		if !capability.RuntimeIntegrated {
			addComponentBlocker("runtime integration is not implemented for this distributed role")
		}
		if !capability.InstallerAvailable {
			addComponentBlocker("a component-specific installer and upgrade contract are not implemented")
		}
		if !capability.HealthCheckAvailable {
			addComponentBlocker("a component-specific readiness and post-upgrade health contract is not implemented")
		}
		if !capability.RollbackContractReady {
			addComponentBlocker("a verified component-specific backup and rollback contract is not implemented")
		}
		status.Ready = len(status.BlockedReasons) == 0
		report.Components = append(report.Components, status)
	}

	if orderErr == nil {
		observed := make(map[string]bool, len(report.Components))
		for _, component := range report.Components {
			observed[component.Key] = len(component.ObservedNodeIDs) > 0
		}
		for _, component := range catalog.Components {
			for _, dependency := range component.Dependencies {
				if !observed[dependency] {
					addBlocker(fmt.Sprintf("%s cannot be prepared because dependency %s is absent from the manifest.", component.Label, dependency))
				}
			}
		}
	}

	sort.Strings(report.BlockedReasons)
	report.ExecutionEnabled = len(report.BlockedReasons) == 0
	return report
}
