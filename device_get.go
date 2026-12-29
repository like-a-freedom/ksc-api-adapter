package kscapiadapter

import (
	"context"
	"errors"
	"slices"

	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// Get resolves one device in its current group without opening a search accessor.
func (d *Devices) Get(ctx context.Context, ref DeviceRef, fields []DeviceField) (device Device, resultErr error) {
	if d == nil || d.client == nil || d.client.gate == nil {
		return device, configError("device operations require a configured client", nil)
	}
	if ctx == nil {
		return device, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	defer func() {
		if resultErr != nil {
			warnings := completeRead(trace, CoverageUnknown, 0, resultErr, nil)
			var apiErr *Error
			if len(warnings) > 0 && errors.As(resultErr, &apiErr) {
				apiErr.Warnings = warnings
			}
			return
		}
		completeRead(trace, CoverageComplete, 1, nil, nil)
	}()
	if ref.IsZero() {
		return device, invalidReference()
	}
	fields = projectionFields(fields)
	attrs, err := validateProjection(fields)
	if err != nil {
		return device, err
	}
	fields = slices.Clone(fields)
	c := d.client
	op, finish, err := c.begin(ctx)
	if err != nil {
		return device, err
	}
	defer finish()
	budget := c.budget()
	authorize := func(group *int) error {
		return c.authorize(op, Intent{Operation: OpGetDevice, Impact: ImpactRead, TargetGeneration: c.generation, RequestedDevice: new(ref), Fields: slices.Clone(fields), ResolvedGroupID: group})
	}
	if err := authorize(nil); err != nil {
		return device, err
	}
	host, instance, err := decodeDeviceRef(c.key, c.generation, ref)
	if err != nil {
		return device, err
	}
	row, err := c.native.GetHostInfo(op, budget, trace.ID, host, attrs)
	if err != nil {
		return device, upstreamError("could not read device", err)
	}
	if row.HostName != host || row.InstanceID == nil || *row.InstanceID != instance || row.GroupID == nil || *row.GroupID < 0 || row.VServerID == nil || *row.VServerID != 0 {
		return device, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	if err := authorize(new(*row.GroupID)); err != nil {
		return device, err
	}
	if slices.Contains(fields, DeviceGroupField) {
		roots, err := c.readGroupRootIDs(op, budget, trace.ID, "", nil)
		if err != nil {
			return device, err
		}
		device = projectDeviceWithRoots(c.key, c.generation, row, fields, roots)
	} else {
		device = projectDevice(c.key, c.generation, row, fields)
	}
	if slices.Contains(fields, DisplayName) && row.DisplayName != nil {
		tag, err := DeviceFingerprintETag(*row.GroupID, *row.DisplayName)
		if err != nil {
			return Device{}, apiError(ErrInternalError, "could not compute device ETag", err)
		}
		device.ETag = tag.HeaderValue()
	}
	return device, nil
}
