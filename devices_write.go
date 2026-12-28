package kscapiadapter

import (
	"context"
	"errors"
	"strings"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"

	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// resolveWriteDevice verifies the identity witness before authorizing a resolved target.
func (c *Client) resolveWriteDevice(ctx context.Context, budget *kscapi.Budget, traceID [16]byte, ref DeviceRef, op Operation, impact Impact) (kscapi.HostRow, error) {
	if err := c.authorize(ctx, Intent{Operation: op, Impact: impact, TargetGeneration: c.generation, RequestedDevice: new(ref)}); err != nil {
		return kscapi.HostRow{}, err
	}
	host, instance, err := decodeDeviceRef(c.key, c.generation, ref)
	if err != nil {
		return kscapi.HostRow{}, err
	}
	row, err := c.native.GetHostInfo(ctx, budget, traceID, host, []string{"KLHST_WKS_DN", "KLHST_WKS_GROUPID", "KLHST_INSTANCEID", "KLVSRV_ID"})
	if err != nil {
		return kscapi.HostRow{}, upstreamError("could not resolve device", err)
	}
	if row.HostName != host || row.InstanceID == nil || *row.InstanceID != instance || row.GroupID == nil || *row.GroupID < 0 || row.VServerID == nil || *row.VServerID != 0 {
		return kscapi.HostRow{}, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	if err := c.authorize(ctx, Intent{Operation: op, Impact: impact, TargetGeneration: c.generation, RequestedDevice: new(ref), ResolvedGroupID: new(*row.GroupID)}); err != nil {
		return kscapi.HostRow{}, err
	}
	return row, nil
}

// Fingerprint returns the current strong fp1: ETag for ref using the live group ID
// and display name without exposing raw native group IDs to callers.
func (d *Devices) Fingerprint(ctx context.Context, ref DeviceRef) (ETag, error) {
	if d == nil || d.client == nil {
		return ETag{}, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return ETag{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return ETag{}, err
	}
	defer finish()
	if err := c.authorize(opCtx, Intent{Operation: OpGetDevice, Impact: ImpactRead, TargetGeneration: c.generation, Fields: []DeviceField{DisplayName}, RequestedDevice: new(ref)}); err != nil {
		return ETag{}, err
	}
	host, instance, err := decodeDeviceRef(c.key, c.generation, ref)
	if err != nil {
		return ETag{}, err
	}
	row, err := c.native.GetHostInfo(opCtx, c.budget(), trace.ID, host, []string{"KLHST_WKS_DN", "KLHST_WKS_GROUPID", "KLHST_INSTANCEID", "KLVSRV_ID"})
	if err != nil {
		return ETag{}, upstreamError("could not read device fingerprint", err)
	}
	if row.HostName != host || row.InstanceID == nil || *row.InstanceID != instance || row.GroupID == nil || *row.GroupID < 0 || row.VServerID == nil || *row.VServerID != 0 {
		return ETag{}, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	if err := c.authorize(opCtx, Intent{Operation: OpGetDevice, Impact: ImpactRead, TargetGeneration: c.generation, Fields: []DeviceField{DisplayName}, RequestedDevice: new(ref), ResolvedGroupID: new(*row.GroupID)}); err != nil {
		return ETag{}, err
	}
	dn := ""
	if row.DisplayName != nil {
		dn = *row.DisplayName
	}
	return DeviceFingerprintETag(*row.GroupID, dn)
}

// Update modifies writable metadata attributes on a single device.
func (d *Devices) Update(ctx context.Context, ref DeviceRef, input DeviceUpdateInput, opts WriteOptions) (out WriteOutcome[Device], resultErr error) {
	if d == nil || d.client == nil {
		return WriteOutcome[Device]{}, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return WriteOutcome[Device]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpUpdateDevice, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpUpdateDevice, Impact: ImpactUpdate, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[Device]{}, err
	}
	if err := c.requireWriteETag(OpUpdateDevice, opts.IfMatch); err != nil {
		return WriteOutcome[Device]{}, err
	}
	if ref.IsZero() || strings.TrimSpace(input.DisplayName) == "" {
		return WriteOutcome[Device]{}, apiError(ErrInvalidRequest, "device ref and display_name are required", nil)
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return WriteOutcome[Device]{}, err
	}
	defer finish()

	budget := c.budget()
	before, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpUpdateDevice, ImpactUpdate)
	if err != nil {
		return WriteOutcome[Device]{}, err
	}
	host := before.HostName
	currentGroup := 0
	if before.GroupID != nil {
		currentGroup = *before.GroupID
	}
	currentDN := ""
	if before.DisplayName != nil {
		currentDN = *before.DisplayName
	}
	currentETag, err := DeviceFingerprintETag(currentGroup, currentDN)
	if err != nil {
		return WriteOutcome[Device]{}, apiError(ErrInternalError, "could not compute device ETag", err)
	}
	if !opts.IfMatch.IsZero() && !opts.IfMatch.Equal(currentETag) {
		return WriteOutcome[Device]{}, apiError(ErrPreconditionFailed, "device state changed since last read", nil)
	}
	info := map[string]any{"KLHST_WKS_DN": input.DisplayName}
	if err := c.native.UpdateHost(opCtx, budget, trace.ID, host, info); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[Device](OpUpdateDevice, "/v1/devices/"+ref.String(), err)
		}
		return WriteOutcome[Device]{}, upstreamError("could not update device", err)
	}
	after, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpUpdateDevice, ImpactUpdate)
	if err != nil {
		return uncertainCoreWrite[Device](OpUpdateDevice, "/v1/devices/"+ref.String(), err)
	}
	if after.DisplayName == nil || *after.DisplayName != input.DisplayName {
		return uncertainCoreWrite[Device](OpUpdateDevice, "/v1/devices/"+ref.String(), nil)
	}
	newETag, err := DeviceFingerprintETag(*after.GroupID, *after.DisplayName)
	if err != nil {
		return uncertainCoreWrite[Device](OpUpdateDevice, "/v1/devices/"+ref.String(), err)
	}
	return WriteOutcome[Device]{
		Operation: OpUpdateDevice,
		Outcome:   OutcomeSucceeded,
		Guarantee: GuaranteePersisted,
		ETag:      newETag.HeaderValue(),
	}, nil
}

// Move moves up to 100 devices into input.TargetGroupRef with all-or-nothing ETag precheck.
func (d *Devices) Move(ctx context.Context, input MoveDevicesInput) (out BulkWriteOutcome, resultErr error) {
	if d == nil || d.client == nil {
		return BulkWriteOutcome{}, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return BulkWriteOutcome{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	var refs []string
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpMoveDevices, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpMoveDevices, Impact: ImpactUpdate, TargetGeneration: c.generation}); err != nil {
		return BulkWriteOutcome{}, err
	}
	if input.TargetGroupRef.IsZero() || len(input.DeviceRefs) == 0 || len(input.DeviceRefs) > 100 {
		return BulkWriteOutcome{}, apiError(ErrInvalidRequest, "target_group_ref and 1..100 device_refs are required", nil)
	}
	refs = append(refs, input.TargetGroupRef.String())
	seen := make(map[string]bool, len(input.DeviceRefs))
	for _, ref := range input.DeviceRefs {
		if ref.IsZero() || seen[ref.String()] {
			return BulkWriteOutcome{}, apiError(ErrInvalidRequest, "device_refs must contain distinct non-empty references", nil)
		}
		seen[ref.String()] = true
		refs = append(refs, ref.String())
	}
	for ref, tag := range input.ExpectedETags {
		if !seen[ref] {
			return BulkWriteOutcome{}, apiError(ErrInvalidRequest, "expected_etags contains a reference outside device_refs", nil)
		}
		if _, err := ParseStrongETag(tag); err != nil {
			return BulkWriteOutcome{}, apiError(ErrInvalidRequest, "expected_etags must contain strong ETags", err)
		}
	}
	for _, ref := range input.DeviceRefs {
		if c.requiresWriteETag(OpMoveDevices) && input.ExpectedETags[ref.String()] == "" {
			return BulkWriteOutcome{}, apiError(ErrPreconditionRequired, "per-target ETag is required", nil)
		}
	}
	// Reject the entire batch before resolving the target or any member.
	for _, ref := range input.DeviceRefs {
		if _, ok := c.VerifyDeviceRef(ref.String()); !ok {
			return BulkWriteOutcome{}, apiError(ErrNotFound, "device not found", nil)
		}
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return BulkWriteOutcome{}, err
	}
	defer finish()

	budget := c.budget()
	targetID, err := c.resolveGroupID(opCtx, budget, trace.ID, input.TargetGroupRef)
	if err != nil {
		return BulkWriteOutcome{}, err
	}
	if err := c.authorize(opCtx, Intent{Operation: OpMoveDevices, Impact: ImpactUpdate, TargetGeneration: c.generation, RequestedGroup: new(input.TargetGroupRef), ResolvedGroupID: new(targetID)}); err != nil {
		return BulkWriteOutcome{}, err
	}
	hosts := make([]string, 0, len(input.DeviceRefs))
	for _, ref := range input.DeviceRefs {
		info, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpMoveDevices, ImpactUpdate)
		if err != nil {
			return BulkWriteOutcome{}, err
		}
		host := info.HostName
		if expected, ok := input.ExpectedETags[ref.String()]; ok && expected != "" {
			gid := 0
			if info.GroupID != nil {
				gid = *info.GroupID
			}
			dn := ""
			if info.DisplayName != nil {
				dn = *info.DisplayName
			}
			actual, err := DeviceFingerprintETag(gid, dn)
			if err != nil {
				return BulkWriteOutcome{}, apiError(ErrInternalError, "could not compute device ETag", err)
			}
			if actual.HeaderValue() != expected {
				return BulkWriteOutcome{}, apiError(ErrPreconditionFailed, "device state changed before bulk move", nil)
			}
		}
		hosts = append(hosts, host)
	}
	mutationErr := c.native.MoveHostsToGroup(opCtx, budget, trace.ID, targetID, hosts)
	if mutationErr != nil && !coreWriteUncertain(mutationErr) {
		return BulkWriteOutcome{}, upstreamError("could not move devices", mutationErr)
	}
	targets := make([]TargetOutcome, 0, len(input.DeviceRefs))
	counts := OutcomeCounts{}
	for _, ref := range input.DeviceRefs {
		row, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpMoveDevices, ImpactUpdate)
		outcome := OutcomeUnknown
		if err == nil && *row.GroupID == targetID {
			outcome = OutcomeSucceeded
			counts.Succeeded++
		} else {
			counts.Unknown++
		}
		target := TargetOutcome{Ref: ref.String(), Outcome: outcome}
		if outcome == OutcomeUnknown {
			target.Recovery = Recovery("reconcile")
			target.Reconcile = &ReconcileHint{Method: "GET", Href: "/v1/devices/" + ref.String()}
		}
		targets = append(targets, target)
	}
	out = BulkWriteOutcome{Operation: OpMoveDevices, Outcome: OutcomeSucceeded, Guarantee: GuaranteePersisted, Targets: targets, Counts: counts}
	if counts.Unknown > 0 {
		out.Outcome = OutcomePartiallySucceeded
		if counts.Succeeded == 0 {
			out.Outcome = OutcomeUnknown
			out.Guarantee = ""
			return out, apiError(ErrOutcomeUnknown, "device move outcome could not be confirmed", mutationErr)
		}
		return out, nil
	}
	return out, nil
}

// Delete removes a device only when it currently resides in the Unassigned group.
func (d *Devices) Delete(ctx context.Context, ref DeviceRef, opts WriteOptions) (out WriteOutcome[Device], resultErr error) {
	if d == nil || d.client == nil {
		return WriteOutcome[Device]{}, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return WriteOutcome[Device]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpDeleteDevice, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpDeleteDevice, Impact: ImpactDestructive, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[Device]{}, err
	}
	if err := c.requireWriteETag(OpDeleteDevice, opts.IfMatch); err != nil {
		return WriteOutcome[Device]{}, err
	}
	if ref.IsZero() {
		return WriteOutcome[Device]{}, apiError(ErrInvalidRequest, "device ref is required", nil)
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return WriteOutcome[Device]{}, err
	}
	defer finish()

	budget := c.budget()
	info, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpDeleteDevice, ImpactDestructive)
	if err != nil {
		return WriteOutcome[Device]{}, err
	}
	host := info.HostName
	unassignedID, err := c.native.GroupIdUnassigned(opCtx, budget, trace.ID)
	if err != nil {
		return WriteOutcome[Device]{}, upstreamError("could not resolve unassigned group", err)
	}
	hasGroup := info.GroupID != nil
	gid := 0
	if hasGroup {
		gid = *info.GroupID
	}
	dn := ""
	if info.DisplayName != nil {
		dn = *info.DisplayName
	}
	currentETag, err := DeviceFingerprintETag(gid, dn)
	if err != nil {
		return WriteOutcome[Device]{}, apiError(ErrInternalError, "could not compute device ETag", err)
	}
	if !opts.IfMatch.IsZero() && !opts.IfMatch.Equal(currentETag) {
		return WriteOutcome[Device]{}, apiError(ErrPreconditionFailed, "device state changed since last read", nil)
	}
	if !hasGroup || gid != unassignedID {
		return WriteOutcome[Device]{}, apiError(ErrConflict, "managed device must be moved to Unassigned before deletion", nil)
	}
	if err := c.native.RemoveUnassignedHosts(opCtx, budget, trace.ID, []string{host}, true); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[Device](OpDeleteDevice, "/v1/devices/"+ref.String(), err)
		}
		return WriteOutcome[Device]{}, upstreamError("could not remove device", err)
	}
	_, checkErr := c.native.GetHostInfo(opCtx, budget, trace.ID, host, []string{"KLHST_INSTANCEID", "KLVSRV_ID", "KLHST_WKS_GROUPID"})
	var transport *kscapi.TransportError
	if !errors.As(checkErr, &transport) || !transport.ResourceUnavailable() {
		return uncertainCoreWrite[Device](OpDeleteDevice, "/v1/devices/"+ref.String(), checkErr)
	}
	return WriteOutcome[Device]{
		Operation: OpDeleteDevice,
		Outcome:   OutcomeSucceeded,
		Guarantee: GuaranteePersisted,
	}, nil
}

// SendWOL dispatches a Wake-on-LAN signal for one device.
func (d *Devices) SendWOL(ctx context.Context, ref DeviceRef) (out WriteOutcome[WOLResult], resultErr error) {
	if d == nil || d.client == nil {
		return WriteOutcome[WOLResult]{}, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return WriteOutcome[WOLResult]{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(out.Operation)
		c.auditWrite(ctx, trace, OpSendDeviceWOL, refs, out.Outcome, out.Guarantee, resultErr)
	}()

	if err := c.authorize(ctx, Intent{Operation: OpSendDeviceWOL, Impact: ImpactExecute, TargetGeneration: c.generation}); err != nil {
		return WriteOutcome[WOLResult]{}, err
	}
	if ref.IsZero() {
		return WriteOutcome[WOLResult]{}, apiError(ErrInvalidRequest, "device ref is required", nil)
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return WriteOutcome[WOLResult]{}, err
	}
	defer finish()

	budget := c.budget()
	row, err := c.resolveWriteDevice(opCtx, budget, trace.ID, ref, OpSendDeviceWOL, ImpactExecute)
	if err != nil {
		return WriteOutcome[WOLResult]{}, err
	}
	host := row.HostName
	if err := c.native.SendWolSignal(opCtx, budget, trace.ID, []string{host}); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[WOLResult](OpSendDeviceWOL, "/v1/devices/"+ref.String(), err)
		}
		return WriteOutcome[WOLResult]{}, upstreamError("could not send Wake-on-LAN signal", err)
	}
	res := WOLResult{Ref: ref}
	return WriteOutcome[WOLResult]{
		Operation: OpSendDeviceWOL,
		Outcome:   OutcomeAccepted,
		Guarantee: GuaranteeAccepted,
		Resource:  &res,
	}, nil
}
