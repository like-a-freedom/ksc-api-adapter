package kscapiadapter

import (
	"context"
	"slices"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// MoveTarget distinguishes an already satisfied request from a missing or
// replaced installation. An unavailable target carries no current group.
type MoveTarget struct {
	Ref    DeviceRef `json:"ref"`
	Status string    `json:"status"`
	Group  *GroupRef `json:"group_ref,omitempty"`
}

// MoveInspection contains one observation per input reference, in request order.
type MoveInspection struct {
	Targets        []MoveTarget      `json:"targets"`
	ExpectedETags  map[string]string `json:"expected_etags"`
	Eligible       int               `json:"eligible"`
	AlreadyInGroup int               `json:"already_in_group"`
	Unavailable    int               `json:"unavailable"`
	TargetETag     string            `json:"-"` // destination state observed with the inspected devices
}

// InspectMove is read-only. Re-resolve every signed identity independently of
// the supplied order and disclose only groups visible to the caller.
func (d *Devices) InspectMove(ctx context.Context, target GroupRef, refs []DeviceRef) (MoveInspection, error) {
	var result MoveInspection
	if d == nil || d.client == nil {
		return result, configError("device operations require a configured client", nil)
	}
	if len(refs) == 0 || len(refs) > 100 {
		return result, apiError(ErrInvalidRequest, "expected 1..100 devices", nil)
	}
	if ctx == nil {
		return result, apiError(ErrInvalidRequest, "context is required", nil)
	}
	c := d.client
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	ctx, finish, err := c.begin(ctx)
	if err != nil {
		return result, err
	}
	defer finish()
	b := c.budget()
	if err = c.authorize(ctx, Intent{Operation: OpGetGroup, Impact: ImpactRead, TargetGeneration: c.generation}); err != nil {
		return result, err
	}
	role, _, isChild, err := decodeGroupRef(c.key, c.generation, target)
	if err != nil {
		return result, err
	}
	id, err := c.resolveGroupID(ctx, b, trace.ID, target)
	if err != nil {
		return result, err
	}
	if err = c.authorize(ctx, Intent{Operation: OpGetGroup, Impact: ImpactRead, TargetGeneration: c.generation, RequestedGroup: new(target), ResolvedGroupID: new(id)}); err != nil {
		return result, err
	}
	var knownID *int
	knownRole := RootRole("")
	if !isChild {
		knownID, knownRole = new(id), role
	}
	roots, err := c.readGroupRootIDs(ctx, b, trace.ID, knownRole, knownID)
	if err != nil {
		return result, err
	}
	targetIsRoot := id == roots.managed || id == roots.unassigned
	if isChild && targetIsRoot || !isChild && !targetIsRoot {
		return result, apiError(ErrNotFound, "requested group is unavailable", nil)
	}
	destination, err := c.native.GetGroupDetails(ctx, b, trace.ID, id)
	if err != nil {
		return result, upstreamError("could not verify destination", err)
	}
	parentID := destination.ParentID
	if targetIsRoot {
		parentID = normalizedRootGroupParentID
	} else if destination.ParentID < 0 {
		return result, upstreamError("could not verify destination parent", kscapi.ErrMalformedResponse)
	}
	destinationETag, err := GroupFingerprintETag(parentID, destination.Name)
	if err != nil {
		return result, apiError(ErrInternalError, "could not compute target group ETag", err)
	}
	result.TargetETag = destinationETag.HeaderValue()
	rows, err := c.verifiedDevices(ctx, b, trace.ID, refs, OpGetDevice, ImpactRead, DisplayName, DeviceGroupField)
	if err != nil {
		return result, err
	}
	result.Targets = make([]MoveTarget, 0, len(refs))
	result.ExpectedETags = make(map[string]string, len(refs))
	for i, ref := range refs {
		row := rows[i]
		item := MoveTarget{Ref: ref, Status: "unavailable"}
		if row.GroupID == nil || row.DisplayName == nil {
			result.Unavailable++
		} else {
			group, e := groupRecordRefWithRoots(c.key, c.generation, *row.GroupID, roots)
			if e != nil {
				return MoveInspection{}, e
			}
			item.Group = &group
			etag, e := DeviceFingerprintETag(*row.GroupID, *row.DisplayName)
			if e != nil {
				return MoveInspection{}, e
			}
			result.ExpectedETags[ref.String()] = etag.HeaderValue()
			if *row.GroupID == id {
				item.Group = &target
				result.AlreadyInGroup++
				item.Status = "already_in_group"
			} else {
				result.Eligible++
				item.Status = "eligible"
			}
		}
		result.Targets = append(result.Targets, item)
	}
	return result, nil
}

// verifiedDevices never substitutes another installation of the same host.
// Missing installations retain their position as an empty row.
func (c *Client) verifiedDevices(ctx context.Context, b *kscapi.Budget, traceID [16]byte, refs []DeviceRef, op Operation, impact Impact, fields ...DeviceField) ([]kscapi.HostRow, error) {
	if len(refs) == 0 || len(refs) > 100 {
		return nil, apiError(ErrInvalidRequest, "expected 1..100 devices", nil)
	}
	authorize := func(ref DeviceRef, id *int) error {
		return c.authorize(ctx, Intent{Operation: op, Impact: impact, TargetGeneration: c.generation,
			RequestedDevice: new(ref), Fields: slices.Clone(fields), ResolvedGroupID: id})
	}
	hosts := make([]string, len(refs))
	instances := make([]string, len(refs))
	unique := make(map[string]bool, len(refs))
	for i, ref := range refs {
		if err := authorize(ref, nil); err != nil {
			return nil, err
		}
		host, inst, e := decodeDeviceRef(c.key, c.generation, ref)
		if e != nil {
			return nil, e
		}
		if unique[host] {
			return nil, apiError(ErrInvalidRequest, "duplicate host record", nil)
		}
		unique[host] = true
		hosts[i], instances[i] = host, inst
	}
	var rows map[string]kscapi.HostRow
	if len(hosts) == 1 {
		row, e := c.native.GetHostInfo(ctx, b, traceID, hosts[0], []string{kscapi.AttrDisplayName, kscapi.AttrGroupID, kscapi.AttrInstanceID, kscapi.AttrVServerID})
		if e != nil {
			err := upstreamError("could not resolve device", e)
			if err.Code == ErrNotFound {
				return []kscapi.HostRow{{}}, nil
			}
			return nil, err
		}
		rows = map[string]kscapi.HostRow{row.HostName: row}
	} else {
		var err error
		rows, err = c.native.TargetRecords(ctx, b, traceID, hosts, []string{kscapi.AttrDisplayName})
		if err != nil {
			return nil, upstreamError("could not resolve the selected devices", err)
		}
	}
	result := make([]kscapi.HostRow, len(refs))
	for i, key := range hosts {
		row, ok := rows[key]
		if !ok || row.GroupID == nil || *row.GroupID < 0 || row.InstanceID == nil || *row.InstanceID != instances[i] || row.VServerID == nil || *row.VServerID != 0 {
			continue
		}
		if err := authorize(refs[i], new(*row.GroupID)); err != nil {
			return nil, err
		}
		result[i] = row
	}
	return result, nil
}

func (c *Client) checkMoveDestination(ctx context.Context, b *kscapi.Budget, traceID [16]byte, id int, expected string) error {
	if expected == "" {
		return nil
	}
	_, isRoot, err := c.nativeRootRole(ctx, b, traceID, id)
	if err != nil {
		return err
	}
	info, err := c.native.GetGroupDetails(ctx, b, traceID, id)
	if err != nil {
		return upstreamError("could not verify destination", err)
	}
	if info.ParentID < 0 && !isRoot {
		return upstreamError("could not verify destination parent", kscapi.ErrMalformedResponse)
	}
	parentID := info.ParentID
	if isRoot {
		parentID = normalizedRootGroupParentID
	}
	tag, err := GroupFingerprintETag(parentID, info.Name)
	if err != nil {
		return err
	}
	if info.ID != id || tag.HeaderValue() != expected {
		return apiError(ErrPreconditionFailed, "target group changed before move", nil)
	}
	return nil
}
