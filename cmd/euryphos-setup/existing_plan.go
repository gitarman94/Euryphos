package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	existingPlanUpgrade = "master_upgrade"
	existingPlanRepair  = "master_repair"
)

type existingPlanNode struct {
	ID             string                     `json:"id"`
	Hostname       string                     `json:"hostname"`
	FQDN           string                     `json:"fqdn"`
	Addresses      []string                   `json:"addresses"`
	Platform       setupDeploymentPlatform    `json:"platform"`
	Roles          []string                   `json:"roles"`
	Components     []setupDeploymentComponent `json:"components"`
	LastObservedAt string                     `json:"last_observed_at"`
}

type existingPlanFinding struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type existingPlanStep struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Requirement string `json:"requirement"`
	Status      string `json:"status"`
}

type existingDeploymentPlan struct {
	ID                 string                 `json:"id"`
	Digest             string                 `json:"digest"`
	GeneratedAt        time.Time              `json:"generated_at"`
	Operation          string                 `json:"operation"`
	OperationLabel     string                 `json:"operation_label"`
	Disposition        string                 `json:"disposition"`
	ExecutionEnabled   bool                   `json:"execution_enabled"`
	ApprovalEnabled    bool                   `json:"approval_enabled"`
	Readiness          string                 `json:"readiness"`
	DeploymentID       string                 `json:"deployment_id"`
	ManifestSHA256     string                 `json:"manifest_sha256"`
	LiveIdentitySHA256 string                 `json:"live_identity_sha256"`
	DeploymentProfile  string                 `json:"deployment_profile"`
	ManifestSchema     int                    `json:"manifest_schema_version"`
	MasterNodeID       string                 `json:"master_node_id"`
	Target             setupOperationTarget   `json:"target"`
	Nodes              []existingPlanNode     `json:"nodes"`
	Findings           []existingPlanFinding  `json:"findings"`
	Impact             []string               `json:"impact"`
	RequiredChecks     []existingPlanStep     `json:"required_checks"`
	UnsupportedReasons []string               `json:"unsupported_reasons"`
	PreflightBlockers   []string               `json:"preflight_blockers"`
	LiveInspection     existingLiveInspection `json:"live_inspection"`
}

type existingDeploymentPlanDigestPayload struct {
	ID                 string                 `json:"id"`
	GeneratedAt        time.Time              `json:"generated_at"`
	Operation          string                 `json:"operation"`
	OperationLabel     string                 `json:"operation_label"`
	Disposition        string                 `json:"disposition"`
	ExecutionEnabled   bool                   `json:"execution_enabled"`
	ApprovalEnabled    bool                   `json:"approval_enabled"`
	Readiness          string                 `json:"readiness"`
	DeploymentID       string                 `json:"deployment_id"`
	ManifestSHA256     string                 `json:"manifest_sha256"`
	LiveIdentitySHA256 string                 `json:"live_identity_sha256"`
	DeploymentProfile  string                 `json:"deployment_profile"`
	ManifestSchema     int                    `json:"manifest_schema_version"`
	MasterNodeID       string                 `json:"master_node_id"`
	Target             setupOperationTarget   `json:"target"`
	Nodes              []existingPlanNode     `json:"nodes"`
	Findings           []existingPlanFinding  `json:"findings"`
	Impact             []string               `json:"impact"`
	RequiredChecks     []existingPlanStep     `json:"required_checks"`
	UnsupportedReasons []string               `json:"unsupported_reasons"`
	PreflightBlockers   []string               `json:"preflight_blockers"`
	LiveInspection     existingLiveInspection `json:"live_inspection"`
}

// buildExistingDeploymentPlan builds the deployment plan from the verified target and release manifest.
func buildExistingDeploymentPlan(manifest setupDeploymentManifest, target targetState, operation string, now time.Time, live ...existingLiveInspection) (existingDeploymentPlan, error) {
	if err := manifest.validate(); err != nil {
		return existingDeploymentPlan{}, fmt.Errorf("deployment manifest is invalid: %w", err)
	}
	label := ""
	switch operation {
	case existingPlanUpgrade:
		label = "Master upgrade readiness review"
	case existingPlanRepair:
		label = "Master repair readiness review"
	default:
		return existingDeploymentPlan{}, errors.New("unsupported existing-deployment review operation")
	}
	if !target.Connected || strings.TrimSpace(target.Host) == "" || target.Port < 1 || target.Port > 65535 {
		return existingDeploymentPlan{}, errors.New("a verified SSH target is required for an existing-deployment plan")
	}

	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return existingDeploymentPlan{}, fmt.Errorf("generate existing-deployment plan identity: %w", err)
	}
	now = now.UTC()
	plan := existingDeploymentPlan{
		ID:                hex.EncodeToString(idBytes),
		GeneratedAt:       now,
		Operation:         operation,
		OperationLabel:    label,
		Disposition:       "preview_only",
		ExecutionEnabled:  false,
		ApprovalEnabled:   false,
		Readiness:         "reviewable_profile",
		DeploymentID:      manifest.DeploymentID,
		ManifestSHA256:    calculateDeploymentManifestFingerprint(manifest),
		DeploymentProfile: manifest.Profile,
		ManifestSchema:    manifest.SchemaVersion,
		MasterNodeID:      manifest.MasterNodeID,
		Target: setupOperationTarget{
			Host: target.Host, Port: target.Port, Username: target.Username,
			OS: target.OS, Version: target.Version, Architecture: target.Architecture,
			Fingerprint: target.Fingerprint,
		},
		Nodes:              make([]existingPlanNode, 0, len(manifest.Nodes)),
		Findings:           []existingPlanFinding{},
		Impact:             existingPlanImpact(operation),
		RequiredChecks:     existingPlanRequiredChecks(operation, manifest),
		UnsupportedReasons: []string{},
		PreflightBlockers:   []string{},
	}
	if len(live) > 0 {
		plan.LiveInspection = live[0]
		if plan.LiveInspection.InspectedAt.IsZero() {
			return existingDeploymentPlan{}, errors.New("live existing-deployment inspection has no inspection timestamp")
		}
		plan.LiveIdentitySHA256 = calculateExistingLiveIdentityFingerprint(plan.LiveInspection)
	}

	for _, node := range manifest.Nodes {
		roles := append([]string(nil), node.Roles...)
		components := append([]setupDeploymentComponent(nil), node.Components...)
		addresses := append([]string(nil), node.Addresses...)
		sort.Strings(roles)
		plan.Nodes = append(plan.Nodes, existingPlanNode{
			ID: node.ID, Hostname: node.Hostname, FQDN: node.FQDN,
			Addresses: addresses, Platform: node.Platform,
			Roles: roles, Components: components, LastObservedAt: node.LastObservedAt,
		})
	}
	sort.Slice(plan.Nodes, func(i, j int) bool { return plan.Nodes[i].ID < plan.Nodes[j].ID })

	addFinding := func(level, code, message string) {
		plan.Findings = append(plan.Findings, existingPlanFinding{Level: level, Code: code, Message: message})
		if level == "blocker" {
			plan.UnsupportedReasons = append(plan.UnsupportedReasons, message)
		}
	}
	addPreflightFinding := func(level, code, message string) {
		plan.Findings = append(plan.Findings, existingPlanFinding{Level: level, Code: code, Message: message})
		if level == "blocker" {
			plan.PreflightBlockers = append(plan.PreflightBlockers, message)
		}
	}

	addFinding("info", "manifest_validated", fmt.Sprintf("Master manifest schema %d passed validation and declares %d node(s).", manifest.SchemaVersion, len(manifest.Nodes)))

	master, foundMaster := setupManifestMasterNode(manifest)
	if !foundMaster {
		return existingDeploymentPlan{}, errors.New("validated deployment manifest did not contain its Master node")
	}

	if manifest.Profile != "single-node-sqlite" {
		addFinding("blocker", "profile_unsupported", fmt.Sprintf("Deployment profile %q is not the currently implemented single-node SQLite profile.", manifest.Profile))
	}
	if len(manifest.Nodes) != 1 {
		addFinding("blocker", "node_count_unsupported", fmt.Sprintf("The manifest contains %d nodes; existing-deployment orchestration currently supports planning only for one Master node.", len(manifest.Nodes)))
	}
	if master.Platform.Family != "debian" || master.Platform.Version != "13" {
		addFinding("blocker", "master_platform_unsupported", fmt.Sprintf("The Master platform is %s %s; the current server lifecycle baseline is Debian 13.", master.Platform.Family, master.Platform.Version))
	}
	if !containsExactString(master.Roles, "master") {
		addFinding("blocker", "master_role_missing", "The declared Master node does not include the master role.")
	}
	if !containsExactString(master.Roles, "database") {
		addFinding("blocker", "database_role_missing", "The single-node SQLite profile requires the database role on the Master node.")
	}
	if !setupManifestTargetMatches(master, target.Host) {
		addFinding("warning", "ssh_target_differs_from_manifest", "The connected SSH target does not exactly match the Master hostname, FQDN, management host or recorded addresses. Confirm that the inspected SSH host is the declared Master before any future operation.")
	} else {
		addFinding("info", "ssh_target_matches_manifest", "The connected SSH target matches a hostname, FQDN, management host or address recorded for the Master node.")
	}
	for _, node := range manifest.Nodes {
		if node.ID == manifest.MasterNodeID {
			continue
		}
		if len(node.Roles) > 0 || len(node.Components) > 0 {
			addFinding("blocker", "additional_node_roles", fmt.Sprintf("Additional node %q declares roles [%s] and %d component record(s); remote-node orchestration is not implemented.", node.ID, strings.Join(node.Roles, ", "), len(node.Components)))
		}
	}
	for _, role := range master.Roles {
		if role != "master" && role != "database" {
			addFinding("blocker", "role_unsupported", fmt.Sprintf("Role %q is not supported by the currently implemented Basic server profile.", role))
		}
	}

	masterComponent, hasMaster := setupManifestComponent(master, "master")
	if !hasMaster {
		addFinding("blocker", "master_component_missing", "The Master node has no master component record.")
	} else if masterComponent.State != "installed" {
		addFinding("blocker", "master_component_state", fmt.Sprintf("The Master component state is %q rather than installed.", masterComponent.State))
	} else {
		addFinding("info", "master_component_found", "The manifest records an installed Master component.")
	}

	databaseComponent, hasDatabase := setupManifestComponent(master, "database")
	if !hasDatabase {
		addFinding("blocker", "database_component_missing", "The Master node has no database component record.")
	} else {
		if databaseComponent.Engine != "sqlite" || databaseComponent.Placement != "embedded" {
			addFinding("blocker", "database_backend_unsupported", fmt.Sprintf("Database component is %q at placement %q; only embedded SQLite is implemented.", databaseComponent.Engine, databaseComponent.Placement))
		}
		if databaseComponent.State != "active" {
			addFinding("blocker", "database_component_state", fmt.Sprintf("The database component state is %q rather than active.", databaseComponent.State))
		} else if databaseComponent.Engine == "sqlite" && databaseComponent.Placement == "embedded" {
			addFinding("info", "sqlite_component_found", "The manifest records active embedded SQLite on the Master node.")
		}
	}
	for _, component := range master.Components {
		if component.Name != "master" && component.Name != "database" {
			addFinding("blocker", "component_unsupported", fmt.Sprintf("Component %q is not supported by the currently implemented Basic server lifecycle profile.", component.Name))
		}
	}
	if master.Platform.Architecture == "" {
		addFinding("warning", "architecture_missing", "The Master architecture is not recorded in the deployment manifest and must be verified before selecting an artifact.")
	}
	if !hasMaster || masterComponent.Version == "" {
		addFinding("warning", "master_version_missing", "The installed Master version is not recorded; a future change plan must inspect the installed binary before comparing versions.")
	}
	if master.LastObservedAt == "" {
		addFinding("warning", "node_observation_missing", "The manifest has no last-observed timestamp for the Master node; refresh node facts before any lifecycle change.")
	}

	if len(live) > 0 {
		inspection := plan.LiveInspection
		addPreflightFinding("info", "live_inspection_captured", "Live service, release, process, storage, Master health and SQLite checks were queried over the verified SSH connection at "+inspection.InspectedAt.Format(time.RFC3339)+".")
		if inspection.Service.Status != "passed" {
			level := "warning"
			if operation == existingPlanUpgrade {
				level = "blocker"
			}
			addPreflightFinding(level, "live_service_not_active", "The Euryphos service is not confirmed active: "+inspection.Service.Detail)
		}
		if inspection.InstalledRelease.Status != "passed" {
			addPreflightFinding("blocker", "live_release_not_verified", "The active installed release and binary checksum could not be verified: "+inspection.InstalledRelease.Detail)
		} else if hasMaster && masterComponent.Version != "" && inspection.InstalledRelease.Value != masterComponent.Version {
			addPreflightFinding("blocker", "manifest_release_mismatch", fmt.Sprintf("The installed release reports %q while the Master manifest records %q. Reconcile the live installation and manifest before planning a change.", inspection.InstalledRelease.Value, masterComponent.Version))
		}
		if inspection.RunningProcess.Status != "passed" {
			level := "warning"
			if operation == existingPlanUpgrade && inspection.RunningProcess.Status == "failed" {
				level = "blocker"
			}
			addPreflightFinding(level, "live_process_not_verified", "The running Master process could not be matched to the active release: "+inspection.RunningProcess.Detail)
		}
		if inspection.MasterHealth.Status != "passed" {
			level := "warning"
			if operation == existingPlanUpgrade {
				level = "blocker"
			}
			addPreflightFinding(level, "live_master_health_not_healthy", "The local Master health endpoint is not confirmed healthy: "+inspection.MasterHealth.Detail)
		}
		if inspection.DatabaseHealth.Status != "passed" {
			addPreflightFinding("blocker", "live_database_health_not_verified", "SQLite integrity and foreign-key checks must pass before an existing-deployment change: "+inspection.DatabaseHealth.Detail)
		}
		if len(inspection.Storage) != 2 {
			addPreflightFinding("blocker", "live_storage_not_verified", "Available storage could not be measured for both the data and release directories.")
		} else {
			for _, storage := range inspection.Storage {
				if storage.Status != "passed" {
					addPreflightFinding("blocker", "live_storage_not_verified", "Available storage could not be measured for "+storage.Path+".")
				}
				if storage.Path == "/var/lib/euryphos" {
					requiredBytes, enough := existingBackupRequiredFreeBytes(inspection.DatabaseSizeBytes)
					if !enough || storage.FreeBytes <= requiredBytes {
						addPreflightFinding("blocker", "insufficient_backup_headroom", "Free space on /var/lib/euryphos must exceed the current SQLite database size plus at least 10% or 64 MiB of headroom before a recovery snapshot can be created.")
					}
				}
			}
		}
		addPreflightFinding("info", "target_release_not_selected", "No target release artifact has been selected or verified yet; compatibility with a future release remains unknown.")
	}

	if len(plan.UnsupportedReasons) > 0 {
		plan.Readiness = "blocked_unsupported_topology"
		addFinding("warning", "preview_only", "This report is informational only. It cannot approve, execute, resume or roll back a lifecycle operation.")
	} else {
		addFinding("info", "profile_recognized", "The manifest matches the current single-node Master + embedded SQLite profile.")
		addFinding("warning", "execution_not_available", "The current Setup build can assess this profile but does not yet execute existing-deployment repair or upgrade operations.")
		if len(plan.PreflightBlockers) > 0 {
			plan.Readiness = "blocked_live_preflight"
			addPreflightFinding("warning", "live_preflight_blocked", "One or more live preflight requirements are unresolved. No approval or execution is available.")
		}
		addFinding("warning", "preview_only", "This report is informational only. It cannot approve, execute, resume or roll back a lifecycle operation.")
	}

	digest, err := calculateExistingDeploymentPlanDigest(plan)
	if err != nil {
		return existingDeploymentPlan{}, fmt.Errorf("calculate existing-deployment plan digest: %w", err)
	}
	plan.Digest = digest
	return plan, nil
}

// calculateDeploymentManifestFingerprint calculates the stable fingerprint of a deployment manifest.
func calculateDeploymentManifestFingerprint(manifest setupDeploymentManifest) string {
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

// calculateExistingDeploymentPlanDigest calculates the digest of the approved deployment plan.
func calculateExistingDeploymentPlanDigest(plan existingDeploymentPlan) (string, error) {
	payload := existingDeploymentPlanDigestPayload{
		ID: plan.ID, GeneratedAt: plan.GeneratedAt,
		Operation: plan.Operation, OperationLabel: plan.OperationLabel,
		Disposition: plan.Disposition, ExecutionEnabled: plan.ExecutionEnabled,
		ApprovalEnabled: plan.ApprovalEnabled, Readiness: plan.Readiness,
		DeploymentID: plan.DeploymentID, ManifestSHA256: plan.ManifestSHA256,
		LiveIdentitySHA256: plan.LiveIdentitySHA256, DeploymentProfile: plan.DeploymentProfile,
		ManifestSchema: plan.ManifestSchema, MasterNodeID: plan.MasterNodeID,
		Target: plan.Target, Nodes: plan.Nodes, Findings: plan.Findings,
		Impact: plan.Impact, RequiredChecks: plan.RequiredChecks,
		UnsupportedReasons: plan.UnsupportedReasons,
		PreflightBlockers: plan.PreflightBlockers,
		LiveInspection: plan.LiveInspection,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// setupManifestMasterNode returns the Master node record from a Setup manifest.
func setupManifestMasterNode(manifest setupDeploymentManifest) (setupDeploymentNode, bool) {
	for _, node := range manifest.Nodes {
		if node.ID == manifest.MasterNodeID {
			return node, true
		}
	}
	return setupDeploymentNode{}, false
}

// setupManifestTargetMatches checks whether the manifest target matches the selected host.
func setupManifestTargetMatches(master setupDeploymentNode, host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	for _, candidate := range []string{master.Hostname, master.FQDN, master.Management.Host} {
		if candidate != "" && strings.EqualFold(strings.TrimSpace(candidate), host) {
			return true
		}
	}
	for _, address := range master.Addresses {
		if address != "" && strings.EqualFold(strings.TrimSpace(address), host) {
			return true
		}
	}
	return false
}

// setupManifestComponent returns the manifest entry for one deployment component.
func setupManifestComponent(node setupDeploymentNode, name string) (setupDeploymentComponent, bool) {
	for _, component := range node.Components {
		if component.Name == name {
			return component, true
		}
	}
	return setupDeploymentComponent{}, false
}

// containsExactString checks whether a string slice contains an exact value.
func containsExactString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

// existingPlanImpact summarizes the changes required by the deployment plan.
func existingPlanImpact(operation string) []string {
	switch operation {
	case existingPlanUpgrade:
		return []string{
			"The Master application/API and browser console may be unavailable during a future binary replacement and service restart; outage duration has not been measured.",
			"Agent check-ins and new job dispatch may be delayed while the Master is unavailable. This preview does not change queued or running jobs.",
			"Any schema change could affect rollback options; a future implementation must prove application/schema compatibility before mutation.",
		}
	case existingPlanRepair:
		return []string{
			"A future repair may temporarily interrupt the Master application/API and browser console while managed files or the service are restored.",
			"Repair must preserve the SQLite database, deployment manifest, administrator credentials, device identities, jobs and audit records unless a separately reviewed operation explicitly says otherwise.",
			"This preview does not replace binaries, change configuration, restart services or touch customer data.",
		}
	default:
		return []string{}
	}
}

// existingPlanRequiredChecks returns the mandatory checks for the deployment plan.
func existingPlanRequiredChecks(operation string, manifest setupDeploymentManifest) []existingPlanStep {
	common := []existingPlanStep{
		{Number: 1, Title: "Refresh remote deployment facts", Requirement: "Re-read the manifest and independently inspect service state, installed binary version, platform and free storage immediately before any future operation.", Status: "required"},
		{Number: 2, Title: "Verify current service and database health", Requirement: "Capture the Master health response and run backend-appropriate integrity/consistency checks; distinguish unavailable checks from successful checks.", Status: "required"},
		{Number: 3, Title: "Create and verify a recovery backup", Requirement: "Create a consistent SQLite backup, verify schema/admin/data invariants and integrity, record its checksum, and confirm an off-host copy or an explicitly accepted recovery boundary.", Status: "required"},
		{Number: 4, Title: "Pin and verify change artifacts", Requirement: "Resolve an exact Euryphos release/source revision, verify artifact checksum/signature and confirm target architecture and package prerequisites.", Status: "required"},
		{Number: 5, Title: "Check compatibility before mutation", Requirement: "Validate application/database schema compatibility, supported component versions, required ports and available storage; fail closed on unknown combinations.", Status: "required"},
		{Number: 6, Title: "Approve a bounded operation", Requirement: "Show exact files, services, data/schema effects, expected outage, per-node steps and rollback limits; require a fresh explicit operator approval.", Status: "required"},
		{Number: 7, Title: "Verify after the change", Requirement: "Check service health, authenticated API behavior, SQLite integrity, preserved primary-admin/device/job/audit records and component versions.", Status: "required"},
		{Number: 8, Title: "Apply a tested recovery path on failure", Requirement: "Stop further work on failure and restore the prior binary/configuration and database only through a tested, compatible rollback path.", Status: "required"},
	}
	master, foundMaster := setupManifestMasterNode(manifest)
	if foundMaster {
		database, hasDatabase := setupManifestComponent(master, "database")
		if hasDatabase && database.Engine == "sqlite" && database.Placement == "embedded" {
			common[1].Requirement = "Capture the Master health response and run SQLite quick_check plus foreign_key_check; distinguish unavailable checks from successful checks."
		} else {
			common[1].Requirement = "Capture the Master health response and validate the configured database engine, authenticated connectivity, schema compatibility and its supported integrity/consistency checks. Do not run SQLite-specific checks against another engine."
		}
	}
	if operation == existingPlanRepair {
		common[3].Title = "Pin and verify repair artifacts"
		common[5].Requirement = "Show exactly which Euryphos-managed files and services may be replaced, prove customer data and manifest preservation, disclose outage/rollback limits, and require fresh explicit approval."
	}
	return common
}
