package main

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"strings"
)

const (
	maxDeviceTargetIDs = 10000
	maxDeviceTargetGroupIDs = 500
)

type deviceTargetQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type deviceTargetGroupSnapshot struct {
	ID   int64
	Name string
}

type deviceTargetSource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type deviceTargetResolution struct {
	DeviceIDs []string
	Groups    []deviceTargetGroupSnapshot
	Sources   map[string][]deviceTargetSource
}

type deviceTargetSelectionError struct {
	code    string
	groupID int64
}

// Error returns the device target validation error message.
func (e *deviceTargetSelectionError) Error() string {
	return e.code
}

// resolveDeviceTargets is the shared selector for direct devices and optional
// static/dynamic groups. Group membership is resolved once inside the caller's
// transaction; callers persist the returned device IDs as an immutable target
// snapshot. Membership never grants authorization or changes device presence.
func resolveDeviceTargets(
	ctx context.Context,
	queryer deviceTargetQueryer,
	requestedDeviceIDs []string,
	requestedGroupIDs []int64,
) (deviceTargetResolution, error) {
	var resolution deviceTargetResolution
	if ctx == nil || queryer == nil {
		return resolution, errors.New("device target resolver requires a context and database queryer")
	}
	if len(requestedDeviceIDs) > maxDeviceTargetIDs || len(requestedGroupIDs) > maxDeviceTargetGroupIDs {
		return resolution, &deviceTargetSelectionError{code: "target_limits_exceeded"}
	}

	deviceSet := make(map[string]struct{}, len(requestedDeviceIDs))
	sourceSets := make(map[string]map[string]deviceTargetSource)
	addSource := func(deviceID string, source deviceTargetSource) {
		if _, exists := sourceSets[deviceID]; !exists {
			sourceSets[deviceID] = make(map[string]deviceTargetSource)
		}
		sourceSets[deviceID][source.Type+"\x00"+source.ID] = source
	}
	uniqueRequestedIDs := make([]string, 0, len(requestedDeviceIDs))
	seenRequestedIDs := make(map[string]struct{}, len(requestedDeviceIDs))
	for _, requestedID := range requestedDeviceIDs {
		if strings.TrimSpace(requestedID) == "" {
			continue
		}
		if _, seen := seenRequestedIDs[requestedID]; seen {
			continue
		}
		seenRequestedIDs[requestedID] = struct{}{}
		uniqueRequestedIDs = append(uniqueRequestedIDs, requestedID)
	}
	if len(uniqueRequestedIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(uniqueRequestedIDs)), ",")
		args := make([]any, len(uniqueRequestedIDs))
		for i, deviceID := range uniqueRequestedIDs {
			args[i] = deviceID
		}
		rows, err := queryer.QueryContext(ctx, `SELECT id FROM devices
			WHERE id IN (`+placeholders+`) AND status='approved' AND merged_into IS NULL`, args...)
		if err != nil {
			return resolution, err
		}
		for rows.Next() {
			var deviceID string
			if err := rows.Scan(&deviceID); err != nil {
				_ = rows.Close()
				return resolution, err
			}
			deviceSet[deviceID] = struct{}{}
			addSource(deviceID, deviceTargetSource{Type: "direct", ID: deviceID})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return resolution, err
		}
		if err := rows.Close(); err != nil {
			return resolution, err
		}
	}

	seenGroups := make(map[int64]struct{}, len(requestedGroupIDs))
	for _, groupID := range requestedGroupIDs {
		if groupID < 1 {
			return resolution, &deviceTargetSelectionError{code: "invalid_group_ids"}
		}
		if _, duplicate := seenGroups[groupID]; duplicate {
			return resolution, &deviceTargetSelectionError{code: "invalid_group_ids"}
		}
		seenGroups[groupID] = struct{}{}
	}

	if len(requestedGroupIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(requestedGroupIDs)), ",")
		args := make([]any, len(requestedGroupIDs))
		for i, groupID := range requestedGroupIDs {
			args[i] = groupID
		}
		rows, err := queryer.QueryContext(ctx, `SELECT g.id,g.name,d.id
			FROM machine_groups g
			LEFT JOIN device_group_memberships m ON m.group_id=g.id
			LEFT JOIN devices d ON d.id=m.device_id
				AND d.status='approved' AND d.merged_into IS NULL
			WHERE g.id IN (`+placeholders+`)
			ORDER BY g.id,d.id`, args...)
		if err != nil {
			return resolution, err
		}
		groupNames := make(map[int64]string, len(requestedGroupIDs))
		for rows.Next() {
			var groupID int64
			var groupName string
			var deviceID sql.NullString
			if err := rows.Scan(&groupID, &groupName, &deviceID); err != nil {
				_ = rows.Close()
				return resolution, err
			}
			groupNames[groupID] = groupName
			if deviceID.Valid {
				deviceSet[deviceID.String] = struct{}{}
				addSource(deviceID.String, deviceTargetSource{
					Type: "group", ID: strconv.FormatInt(groupID, 10), Name: groupName,
				})
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return resolution, err
		}
		if err := rows.Close(); err != nil {
			return resolution, err
		}
		for _, groupID := range requestedGroupIDs {
			groupName, exists := groupNames[groupID]
			if !exists {
				return resolution, &deviceTargetSelectionError{code: "group_not_found", groupID: groupID}
			}
			resolution.Groups = append(resolution.Groups, deviceTargetGroupSnapshot{
				ID: groupID, Name: groupName,
			})
		}
	}

	resolution.DeviceIDs = make([]string, 0, len(deviceSet))
	resolution.Sources = make(map[string][]deviceTargetSource, len(deviceSet))
	for deviceID := range deviceSet {
		resolution.DeviceIDs = append(resolution.DeviceIDs, deviceID)
		sources := make([]deviceTargetSource, 0, len(sourceSets[deviceID]))
		for _, source := range sourceSets[deviceID] {
			sources = append(sources, source)
		}
		sort.Slice(sources, func(i, j int) bool {
			if sources[i].Type != sources[j].Type {
				return sources[i].Type < sources[j].Type
			}
			return sources[i].ID < sources[j].ID
		})
		resolution.Sources[deviceID] = sources
	}
	sort.Strings(resolution.DeviceIDs)
	return resolution, nil
}
