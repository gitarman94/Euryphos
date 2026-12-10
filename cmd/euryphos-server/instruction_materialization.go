package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// instructionJobMaterialization describes the common Job-backed execution
// substrate for a typed, revision-pinned instruction. The caller owns input
// validation, typed authoring links, audit events and the NATS outbox insert;
// this function owns Job creation, the frozen target/provenance snapshot and
// the immutable per-device execution index. All writes use the caller's SQL
// transaction so a partial materialization can never commit.
type instructionJobMaterialization struct {
	JobID             string
	ActionID          string
	Payload           string
	DeviceIDs         []string
	Resolution        *deviceTargetResolution
	DeploymentID      string
	CanonicalDeviceID string
	Execution         instructionExecutionRecord
}

// materializeInstructionJob creates one Job and all of its device-scoped
// execution records inside the caller's transaction.
//
// Direct/manual targets use Resolution, which contains the already-approved
// device IDs, selected groups and per-device inclusion provenance. Planned
// Deployments use DeploymentID to copy the immutable snapshot instead. A
// non-empty CanonicalDeviceID is reserved for a single Task step: it resolves
// the original Deployment provenance to the canonical identity after a
// previously merged device while leaving the plan itself unchanged.
func materializeInstructionJob(ctx context.Context, tx *sql.Tx, spec instructionJobMaterialization) (string, error) {
	if ctx == nil || tx == nil {
		return "", errors.New("instruction materialization requires a context and transaction")
	}
	actionID := strings.TrimSpace(spec.ActionID)
	if actionID == "" || len(actionID) > 128 {
		return "", errors.New("instruction materialization requires a registered Action ID")
	}
	if spec.Resolution != nil && spec.DeploymentID != "" {
		return "", errors.New("instruction materialization cannot mix resolved targets and Deployment snapshot")
	}
	if spec.Resolution == nil && strings.TrimSpace(spec.DeploymentID) == "" {
		return "", errors.New("instruction materialization requires resolved targets or a Deployment snapshot")
	}
	if spec.CanonicalDeviceID != "" && (spec.DeploymentID == "" || len(spec.DeviceIDs) != 1) {
		return "", errors.New("canonical target mapping is only valid for a single Deployment target")
	}

	jobID := strings.TrimSpace(spec.JobID)
	if jobID == "" {
		jobID = uuid()
	}
	payload := spec.Payload
	if strings.TrimSpace(payload) == "" {
		payload = `{}`
	}
	if len(payload) > maxInstructionPayloadBytes {
		return "", errors.New("instruction materialization payload exceeds size limit")
	}
	var payloadObject map[string]jsonRawMessage
	_ = payloadObject

	deviceIDs := append([]string(nil), spec.DeviceIDs...)
	if spec.Resolution != nil {
		if len(deviceIDs) != 0 {
			return "", errors.New("resolved-target materialization must take device IDs from its resolution")
		}
		deviceIDs = append(deviceIDs, spec.Resolution.DeviceIDs...)
	}
	if len(deviceIDs) == 0 || len(deviceIDs) > maxDeviceTargetIDs {
		return "", errors.New("instruction materialization requires an approved device target")
	}
	seen := make(map[string]struct{}, len(deviceIDs))
	for _, deviceID := range deviceIDs {
		if strings.TrimSpace(deviceID) == "" {
			return "", errors.New("instruction materialization contains an empty device ID")
		}
		if _, duplicate := seen[deviceID]; duplicate {
			return "", errors.New("instruction materialization contains duplicate device IDs")
		}
		seen[deviceID] = struct{}{}
	}

	if _, err := tx.ExecContext(ctx, "INSERT INTO jobs(id,action,payload) VALUES(?,?,?)",
		jobID, actionID, payload); err != nil {
		return "", fmt.Errorf("create instruction Job: %w", err)
	}

	if spec.Resolution != nil {
		if len(spec.Resolution.Groups) > maxDeviceTargetGroupIDs {
			return "", errors.New("instruction materialization exceeds the group target limit")
		}
		for _, group := range spec.Resolution.Groups {
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_group_targets(job_id,group_id,group_name)
				VALUES(?,?,?)`, jobID, group.ID, group.Name); err != nil {
				return "", fmt.Errorf("snapshot instruction group target: %w", err)
			}
		}
		for _, deviceID := range deviceIDs {
			if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)",
				jobID, deviceID); err != nil {
				return "", fmt.Errorf("snapshot instruction device target %s: %w", deviceID, err)
			}
			for _, source := range spec.Resolution.Sources[deviceID] {
				if _, err := tx.ExecContext(ctx, `INSERT INTO job_target_sources(
					job_id,device_id,source_type,source_id,source_name
				) VALUES(?,?,?,?,?)`, jobID, deviceID, source.Type, source.ID, source.Name); err != nil {
					return "", fmt.Errorf("snapshot instruction target provenance for %s: %w", deviceID, err)
				}
			}
		}
	} else {
		for _, deviceID := range deviceIDs {
			if _, err := tx.ExecContext(ctx, "INSERT INTO job_targets(job_id,device_id) VALUES(?,?)",
				jobID, deviceID); err != nil {
				return "", fmt.Errorf("snapshot Deployment instruction target %s: %w", deviceID, err)
			}
		}
		if err := insertDeploymentJobTargetSources(ctx, tx, jobID, spec.DeploymentID, spec.CanonicalDeviceID); err != nil {
			return "", fmt.Errorf("copy Deployment instruction target provenance: %w", err)
		}
		if spec.CanonicalDeviceID == "" {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO job_group_targets(job_id,group_id,group_name)
				SELECT ?,group_id,group_name FROM deployment_group_targets WHERE deployment_id=?`,
				jobID, spec.DeploymentID); err != nil {
				return "", fmt.Errorf("copy Deployment instruction group snapshot: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO job_group_targets(job_id,group_id,group_name)
				SELECT ?,CAST(s.source_id AS INTEGER),s.source_name
				FROM deployment_target_sources s JOIN devices d ON d.id=s.device_id
				WHERE s.deployment_id=? AND COALESCE(NULLIF(d.merged_into,''),d.id)=?
					AND s.source_type='group'`, jobID, spec.DeploymentID, spec.CanonicalDeviceID); err != nil {
				return "", fmt.Errorf("copy Task step group snapshot: %w", err)
			}
		}
	}

	record := spec.Execution
	record.JobID = jobID
	record.ActionID = actionID
	record.DeviceIDs = deviceIDs
	if err := recordInstructionExecutionTargets(ctx, tx, record); err != nil {
		return "", fmt.Errorf("record common instruction executions: %w", err)
	}
	return jobID, nil
}
