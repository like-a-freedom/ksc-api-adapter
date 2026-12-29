package kscapiadapter

import (
	"context"
	jsontext "encoding/json/jsontext"
	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
	"strings"
)

func (g *Groups) GroupIdSuper(ctx context.Context) (int, error) {
	var out int
	err := g.client.runExtOp(ctx, OpHostGroupGroupIdSuper, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GroupIdSuper(ctx, b)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete GroupIdSuper", err)
	}
	return out, nil
}

func (g *Groups) GetGroupInfoNative(ctx context.Context, groupID int) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetGroupInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetGroupInfoNative(ctx, b, groupID)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetGroupInfoNative", err)
	}
	return out, nil
}

func (g *Groups) GetSubgroups(ctx context.Context, groupID int) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetSubgroups, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetSubgroups(ctx, b, groupID)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetSubgroups", err)
	}
	return out, nil
}

func (g *Groups) GetGroupIdByName(ctx context.Context, name string) (int, error) {
	var out int
	err := g.client.runExtOp(ctx, OpHostGroupGetGroupId, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetGroupIdByName(ctx, b, name)
		return rerr
	})
	if err != nil {
		return 0, upstreamError("could not complete GetGroupIdByName", err)
	}
	return out, nil
}

func (g *Groups) MoveHostsFromGroupToGroup(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupMoveHostsFromGroupToGroup, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.MoveHostsFromGroupToGroup(ctx, b, params)
	})
}

func (g *Groups) ResolveAndMoveToGroup(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupResolveAndMoveToGroup, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.ResolveAndMoveToGroup(ctx, b, params)
	})
}

func (g *Groups) GetDomains(ctx context.Context) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetDomains, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetDomains(ctx, b)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetDomains", err)
	}
	return out, nil
}

func (g *Groups) GetDomainHosts(ctx context.Context, domain string) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetDomainHosts, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetDomainHosts(ctx, b, domain)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetDomainHosts", err)
	}
	return out, nil
}

func (g *Groups) AddDomain(ctx context.Context, domain string, domainType int) error {
	return g.client.runExtOp(ctx, OpHostGroupAddDomain, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.AddDomain(ctx, b, domain, domainType)
	})
}

func (g *Groups) DelDomain(ctx context.Context, domain string) error {
	return g.client.runExtOp(ctx, OpHostGroupDelDomain, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.DelDomain(ctx, b, domain)
	})
}

func (g *Groups) RestartNetworkScanning(ctx context.Context) error {
	return g.client.runExtOp(ctx, OpHostGroupRestartNetworkScanning, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.RestartNetworkScanning(ctx, b)
	})
}

func (g *Groups) AddHost(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := g.client.runExtOp(ctx, OpHostGroupAddHost, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.AddHost(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete AddHost", err)
	}
	return out, nil
}

func (g *Groups) UpdateHostsMultiple(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupUpdateHostsMultiple, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.UpdateHostsMultiple(ctx, b, params)
	})
}

// Deprecated: RemoveHost cannot safely bind a host name to a signed device
// reference and returns ErrInvalidRequest without issuing an RPC. Use
// RemoveDeviceHost instead.
func (g *Groups) RemoveHost(ctx context.Context, hostName string) error {
	if g == nil || g.client == nil {
		return configError("group operations require a configured client", nil)
	}
	if ctx == nil {
		return apiError(ErrInvalidRequest, "context is required", nil)
	}
	if strings.TrimSpace(hostName) == "" {
		return apiError(ErrInvalidRequest, "host_name is required", nil)
	}
	return apiError(ErrInvalidRequest, "host-name-only removal cannot be bound to a signed device reference; use RemoveDeviceHost(ctx, ref, expectedHostName, opts)", nil)
}

// RemoveDeviceHost removes one verified device host after checking its signed
// reference, current ETag, agent instance, group authorization, and host name.
func (g *Groups) RemoveDeviceHost(ctx context.Context, ref DeviceRef, expectedHostName string, opts WriteOptions) (out WriteOutcome[struct{}], resultErr error) {
	if g == nil || g.client == nil {
		return out, configError("group operations require a configured client", nil)
	}
	if ctx == nil {
		return out, apiError(ErrInvalidRequest, "context is required", nil)
	}
	c := g.client
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		c.auditWrite(ctx, trace, OpHostGroupRemoveHost, refs, out.Outcome, out.Guarantee, resultErr)
	}()
	if ref.IsZero() || strings.TrimSpace(expectedHostName) == "" {
		return out, apiError(ErrInvalidRequest, "device ref and host_name are required", nil)
	}
	if opts.IfMatch.IsZero() {
		return out, apiError(ErrPreconditionRequired, "a current device If-Match ETag is required", nil)
	}
	if err := c.authorize(ctx, Intent{Operation: OpHostGroupRemoveHost, Impact: ImpactDestructive, TargetGeneration: c.generation, RequestedDevice: new(ref)}); err != nil {
		return out, err
	}
	if err := c.requireWriteETag(OpHostGroupRemoveHost, opts.IfMatch); err != nil {
		return out, err
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return out, err
	}
	defer finish()

	budget := c.budget()
	row, err := c.resolveDevice(opCtx, budget, trace.ID, ref, OpHostGroupRemoveHost, ImpactDestructive)
	if err != nil {
		return out, err
	}
	if row.GroupID == nil {
		return out, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	displayName := ""
	if row.DisplayName != nil {
		displayName = *row.DisplayName
	}
	currentETag, err := DeviceFingerprintETag(*row.GroupID, displayName)
	if err != nil {
		return out, apiError(ErrInternalError, "could not compute device ETag", err)
	}
	if !opts.IfMatch.IsZero() && !opts.IfMatch.Equal(currentETag) {
		return out, apiError(ErrPreconditionFailed, "device state changed since last read", nil)
	}
	if expectedHostName != row.HostName {
		return out, apiError(ErrConflict, "host_name does not match the referenced device", nil)
	}
	if err := c.native.RemoveHost(opCtx, budget, row.HostName); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[struct{}](OpHostGroupRemoveHost, "/v1/devices/"+ref.String()+"/host", err)
		}
		return out, upstreamError("could not remove device host", err)
	}
	out = WriteOutcome[struct{}]{Operation: OpHostGroupRemoveHost, Outcome: OutcomeSucceeded, Guarantee: GuaranteeAccepted}
	return out, nil
}

func (g *Groups) FindHostsAsync(ctx context.Context, params map[string]any) (string, error) {
	var out string
	err := g.client.runExtOp(ctx, OpHostGroupFindHostsAsync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.FindHostsAsync(ctx, b, params)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete FindHostsAsync", err)
	}
	return out, nil
}

func (g *Groups) FindHostsAsyncGetAccessor(ctx context.Context, requestID string) (string, error) {
	var out string
	err := g.client.runExtOp(ctx, OpHostGroupFindHostsAsyncGetAccessor, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.FindHostsAsyncGetAccessor(ctx, b, requestID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not get accessor for async host search", err)
	}
	return out, nil
}

func (g *Groups) FindHostsAsyncCancel(ctx context.Context, requestID string) error {
	return g.client.runExtOp(ctx, OpHostGroupFindHostsAsyncCancel, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.FindHostsAsyncCancel(ctx, b, requestID)
	})
}

func (g *Groups) ZeroVirusCountForGroup(ctx context.Context, groupID int) (string, error) {
	var out string
	err := g.client.runExtOp(ctx, OpHostGroupZeroVirusCountForGroup, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.ZeroVirusCountForGroup(ctx, b, groupID)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete ZeroVirusCountForGroup", err)
	}
	return out, nil
}

func (g *Groups) ZeroVirusCountForHosts(ctx context.Context, hostNames []string) (string, error) {
	var out string
	err := g.client.runExtOp(ctx, OpHostGroupZeroVirusCountForHosts, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.ZeroVirusCountForHosts(ctx, b, hostNames)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not complete ZeroVirusCountForHosts", err)
	}
	return out, nil
}

func (g *Groups) AddHostsForSync(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupAddHostsForSync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.AddHostsForSync(ctx, b, params)
	})
}

func (g *Groups) AddGroupHostsForSync(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupAddGroupHostsForSync, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.AddGroupHostsForSync(ctx, b, params)
	})
}

func (g *Groups) GetHostProductsParams(ctx context.Context, hostName string) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetHostProducts, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetHostProductsParams(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetHostProductsParams", err)
	}
	return out, nil
}

func (g *Groups) HostGroupSSRead(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupSS_Read, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.HostGroupSSRead(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete HostGroupSSRead", err)
	}
	return out, nil
}

func (g *Groups) HostGroupSSWrite(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupSS_Write, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.HostGroupSSWrite(ctx, b, params)
	})
}

func (g *Groups) HostGroupSSCreateSection(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupSS_CreateSection, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.HostGroupSSCreateSection(ctx, b, params)
	})
}

func (g *Groups) HostGroupSSDeleteSection(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupSS_DeleteSection, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.HostGroupSSDeleteSection(ctx, b, params)
	})
}

func (g *Groups) HostGroupSSGetNames(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupSS_GetNames, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.HostGroupSSGetNames(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete HostGroupSSGetNames", err)
	}
	return out, nil
}

func (g *Groups) GetRunTimeInfo(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetRunTimeInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetRunTimeInfo(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetRunTimeInfo", err)
	}
	return out, nil
}

func (g *Groups) GetStaticInfo(ctx context.Context) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetStaticInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetStaticInfo(ctx, b)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetStaticInfo", err)
	}
	return out, nil
}

func (g *Groups) SetNextMode(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupSetNextMode, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.SetNextMode(ctx, b, params)
	})
}

func (g *Groups) GetHostfixesForProductOnHost(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetHostfixesForProductOnHost, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetHostfixesForProductOnHost(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetHostfixesForProductOnHost", err)
	}
	return out, nil
}

func (g *Groups) GetAllHostfixes(ctx context.Context) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetAllHostfixes, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetAllHostfixes(ctx, b)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetAllHostfixes", err)
	}
	return out, nil
}

func (g *Groups) FindUsersParams(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupFindUsers, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.FindUsersParams(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete FindUsersParams", err)
	}
	return out, nil
}

func (g *Groups) SetLocInfo(ctx context.Context, params map[string]any) error {
	return g.client.runExtOp(ctx, OpHostGroupSetLocInfo, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return g.client.native.SetLocInfo(ctx, b, params)
	})
}

func (g *Groups) GetHostTasks(ctx context.Context, hostName string) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetHostTasks, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetHostTasks(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetHostTasks", err)
	}
	return out, nil
}

func (g *Groups) GetComponentsForProductOnHost(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetComponentsForProductOnHost, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetComponentsForProductOnHost(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetComponentsForProductOnHost", err)
	}
	return out, nil
}

func (g *Groups) GetInstanceStatistics(ctx context.Context, params map[string]any) (jsontext.Value, error) {
	var out jsontext.Value
	err := g.client.runExtOp(ctx, OpHostGroupGetInstanceStatistics, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = g.client.native.GetInstanceStatistics(ctx, b, params)
		return rerr
	})
	if err != nil {
		return jsontext.Value{}, upstreamError("could not complete GetInstanceStatistics", err)
	}
	return out, nil
}
