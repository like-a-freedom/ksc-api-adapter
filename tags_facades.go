package kscapiadapter

import (
	"context"
	"slices"
	"strings"

	kscapi "github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	telemetry "github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// DeviceTagsState is one verified device's current tags and fingerprint.
type DeviceTagsState struct {
	Items []TagItem `json:"items"`
	ETag  string    `json:"etag"`
}

// DeviceTagMutation requests the presence or absence of one existing tag.
type DeviceTagMutation struct {
	Tag     string `json:"tag"`
	Present bool   `json:"present"`
}

func (t *Tags) GetRule(ctx context.Context, tagValue string) (kscapi.HostTagRule, bool, error) {
	var out kscapi.HostTagRule
	var found bool
	err := t.client.runExtOp(ctx, OpGetTagRule, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, found, rerr = t.client.native.GetTagRule(ctx, b, tagValue)
		return rerr
	})
	if err != nil {
		return kscapi.HostTagRule{}, false, upstreamError("could not get tag rule", err)
	}
	return out, found, nil
}

func (t *Tags) UpdateRule(ctx context.Context, in kscapi.HostTagRuleInput) error {
	return t.client.runExtOp(ctx, OpUpdateTagRule, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.UpdateTagRule(ctx, b, in)
	})
}

func (t *Tags) ExecuteRule(ctx context.Context, tagValue string) (string, error) {
	var guid string
	err := t.client.runExtOp(ctx, OpExecuteTagRule, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		guid, rerr = t.client.native.ExecuteTagRule(ctx, b, tagValue)
		return rerr
	})
	if err != nil {
		return "", upstreamError("could not execute tag rule", err)
	}
	return guid, nil
}

func (t *Tags) CancelRuleAction(ctx context.Context, actionGUID string) error {
	return t.client.runExtOp(ctx, OpCancelTagRuleAction, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.CancelTagRuleAction(ctx, b, actionGUID)
	})
}

// GetDevicesTags verifies every host GUID exists before calling
// HostTagsApi.GetHostsTags (live KSC crashes kladminserver_srv on unknown GUIDs).
func (t *Tags) GetDevicesTags(ctx context.Context, refs []DeviceRef) ([]kscapi.HostTagEntry, error) {
	if t == nil || t.client == nil {
		return nil, configError("tag operations require a configured client", nil)
	}
	hostIDs := make([]string, 0, len(refs))
	for _, ref := range refs {
		hostName, _, err := decodeDeviceRef(t.client.key, t.client.generation, ref)
		if err != nil {
			return nil, err
		}
		hostIDs = append(hostIDs, hostName)
	}
	var out []kscapi.HostTagEntry
	err := t.client.runExtOp(ctx, OpGetHostsTags, 0, func(ctx context.Context, b *kscapi.Budget, trace *telemetry.Trace) error {
		for _, hostID := range hostIDs {
			if _, gerr := t.client.native.GetHostInfo(ctx, b, trace.ID, hostID, []string{kscapi.AttrHostName}); gerr != nil {
				return gerr
			}
		}
		var rerr error
		out, rerr = t.client.native.GetHostsTags(ctx, b, hostIDs)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read device tags", err)
	}
	return out, nil
}

// --- CustomParams ---

func (t *Tags) GetCustomParams(ctx context.Context, osType kscapi.CustomParamOSType) (kscapi.CustomParamsConfig, error) {
	var out kscapi.CustomParamsConfig
	err := t.client.runExtOp(ctx, OpGetCustomParams, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetCustomParamsSettings(ctx, b, osType)
		return rerr
	})
	if err != nil {
		return kscapi.CustomParamsConfig{}, upstreamError("could not read custom params", err)
	}
	return out, nil
}

func (t *Tags) SetCustomParams(ctx context.Context, osType kscapi.CustomParamOSType, settings kscapi.CustomParamsSettings, params []kscapi.CustomParamDef) error {
	return t.client.runExtOp(ctx, OpSetCustomParams, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.SetCustomParamsSettings(ctx, b, osType, settings, params)
	})
}

func (t *Tags) GetCustomParamValues(ctx context.Context, deviceID int) ([]kscapi.CustomParamValue, error) {
	var out []kscapi.CustomParamValue
	err := t.client.runExtOp(ctx, OpGetCustomParamValues, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.GetCustomParamValues(ctx, b, deviceID)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read custom param values", err)
	}
	return out, nil
}

func (t *Tags) SetCustomParamValues(ctx context.Context, deviceID int, values []kscapi.CustomParamValue) error {
	return t.client.runExtOp(ctx, OpSetCustomParamValues, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.SetCustomParamValues(ctx, b, deviceID, values)
	})
}

// --- Inventory: device keys, HWInv object ---

func (t *Tags) List(ctx context.Context) ([]string, error) {
	var out []string
	err := t.client.runExtOp(ctx, OpListTags, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ListAllTags(ctx, b, kscapi.ListTagHosts, nil)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list tags", err)
	}
	return out, nil
}

func (t *Tags) Create(ctx context.Context, tag string) error {
	if strings.TrimSpace(tag) == "" {
		return apiError(ErrInvalidRequest, "tag value is required", nil)
	}
	return t.client.runExtOp(ctx, OpCreateTag, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.ListAddTag(ctx, b, kscapi.ListTagHosts, tag)
	})
}

func (t *Tags) Rename(ctx context.Context, oldTag, newTag string) error {
	if strings.TrimSpace(oldTag) == "" || strings.TrimSpace(newTag) == "" {
		return apiError(ErrInvalidRequest, "old_tag and new_tag are required", nil)
	}
	return t.client.runExtOp(ctx, OpRenameTag, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.ListRenameTag(ctx, b, kscapi.ListTagHosts, oldTag, newTag)
	})
}

func (t *Tags) Delete(ctx context.Context, tags []string) error {
	if len(tags) == 0 {
		return apiError(ErrInvalidRequest, "at least one tag is required", nil)
	}
	return t.client.runExtOp(ctx, OpDeleteTags, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.ListDeleteTags(ctx, b, kscapi.ListTagHosts, tags)
	})
}

// GetDeviceTags returns the tags assigned to one verified device.
func (t *Tags) GetDeviceTags(ctx context.Context, ref DeviceRef) ([]TagItem, error) {
	state, err := t.GetDeviceTagsState(ctx, ref)
	if err != nil {
		return nil, err
	}
	return slices.Clone(state.Items), nil
}

// GetDeviceTagsState returns one device's tags and a fingerprint for conditional writes.
func (t *Tags) GetDeviceTagsState(ctx context.Context, ref DeviceRef) (DeviceTagsState, error) {
	if t == nil || t.client == nil {
		return DeviceTagsState{}, configError("tag operations require a configured client", nil)
	}
	if ctx == nil {
		return DeviceTagsState{}, apiError(ErrInvalidRequest, "context is required", nil)
	}
	var out DeviceTagsState
	err := t.client.runExtOp(ctx, OpGetDeviceTags, 0, func(ctx context.Context, b *kscapi.Budget, trace *telemetry.Trace) error {
		row, err := t.client.resolveDevice(ctx, b, trace.ID, ref, OpGetDeviceTags, ImpactRead)
		if err != nil {
			return err
		}
		out, err = readDeviceTagsForRow(ctx, t.client, b, row)
		return err
	})
	if err != nil {
		return DeviceTagsState{}, upstreamError("could not read device tags", err)
	}
	return out, nil
}

func readDeviceTagsForRow(ctx context.Context, c *Client, b *kscapi.Budget, row kscapi.HostRow) (DeviceTagsState, error) {
	raw, err := c.native.GetHostTags(ctx, b, row.HostName)
	if err != nil {
		return DeviceTagsState{}, err
	}
	items := make([]TagItem, 0, len(raw))
	for _, item := range raw {
		items = append(items, TagItem{Value: item.Value, ByProduct: item.SetByProduct, ByRule: item.SetByRule})
	}
	slices.SortFunc(items, func(a, b TagItem) int {
		if a.Value < b.Value {
			return -1
		}
		if a.Value > b.Value {
			return 1
		}
		if a.ByProduct != b.ByProduct {
			if !a.ByProduct {
				return -1
			}
			return 1
		}
		if a.ByRule != b.ByRule {
			if !a.ByRule {
				return -1
			}
			return 1
		}
		return 0
	})
	if row.GroupID == nil || row.InstanceID == nil || row.VServerID == nil {
		return DeviceTagsState{}, apiError(ErrNotFound, "requested resource is unavailable", nil)
	}
	displayName := ""
	if row.DisplayName != nil {
		displayName = *row.DisplayName
	}
	etag, err := NewFingerprintETag(struct {
		Kind        string    `json:"kind"`
		HostName    string    `json:"host_name"`
		InstanceID  string    `json:"instance_id"`
		GroupID     int       `json:"group_id"`
		VServerID   int       `json:"v_server_id"`
		DisplayName string    `json:"display_name"`
		Items       []TagItem `json:"items"`
	}{"device_tags", row.HostName, *row.InstanceID, *row.GroupID, *row.VServerID, displayName, items})
	if err != nil {
		return DeviceTagsState{}, apiError(ErrInternalError, "could not compute device tag ETag", err)
	}
	return DeviceTagsState{Items: items, ETag: etag.HeaderValue()}, nil
}

// SetDeviceTag changes only one existing tag on one verified device and confirms the result.
func (t *Tags) SetDeviceTag(ctx context.Context, ref DeviceRef, mutation DeviceTagMutation, opts WriteOptions) (out WriteOutcome[DeviceTagsState], resultErr error) {
	if t == nil || t.client == nil {
		return out, configError("tag operations require a configured client", nil)
	}
	if ctx == nil {
		return out, apiError(ErrInvalidRequest, "context is required", nil)
	}
	c := t.client
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	refs := []string{ref.String()}
	defer func() {
		out.Race = coreWriteRace(OpSetDeviceTag)
		c.auditWrite(ctx, trace, OpSetDeviceTag, refs, out.Outcome, out.Guarantee, resultErr)
	}()
	if ref.IsZero() || strings.TrimSpace(mutation.Tag) == "" {
		return out, apiError(ErrInvalidRequest, "device ref and tag value are required", nil)
	}
	if err := c.authorize(ctx, Intent{Operation: OpSetDeviceTag, Impact: ImpactUpdate, TargetGeneration: c.generation, RequestedDevice: new(ref)}); err != nil {
		return out, err
	}
	if err := c.requireWriteETag(OpSetDeviceTag, opts.IfMatch); err != nil {
		return out, err
	}
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return out, err
	}
	defer finish()
	b := c.budget()

	row, before, err := t.readDeviceTagState(opCtx, b, trace.ID, ref, OpSetDeviceTag, ImpactUpdate)
	if err != nil {
		return out, upstreamError("could not read device tags", err)
	}
	beforeTag, found := findDeviceTag(before.Items, mutation.Tag)
	if !opts.IfMatch.IsZero() {
		beforeETag, parseErr := ParseStrongETag(before.ETag)
		if parseErr != nil || !beforeETag.Equal(opts.IfMatch) {
			return out, apiError(ErrPreconditionFailed, "device tags changed since last read", nil)
		}
	}
	includeVirtualServers := false
	allTags, err := c.native.ListAllTags(opCtx, b, kscapi.ListTagHosts, &includeVirtualServers)
	if err != nil {
		return out, upstreamError("could not verify existing tag", err)
	}
	if !slices.Contains(allTags, mutation.Tag) {
		return out, apiError(ErrInvalidRequest, "tag must already exist", nil)
	}
	if !mutation.Present && found && (beforeTag.ByProduct || beforeTag.ByRule) {
		return out, apiError(ErrConflict, "tag is assigned by an automatic source", nil)
	}
	if found == mutation.Present {
		out = WriteOutcome[DeviceTagsState]{Operation: OpSetDeviceTag, Outcome: OutcomeSucceeded, Guarantee: GuaranteePersisted, ETag: before.ETag, Resource: &before}
		return out, nil
	}

	currentRow, current, err := t.readDeviceTagState(opCtx, b, trace.ID, ref, OpSetDeviceTag, ImpactUpdate)
	if err != nil {
		return out, upstreamError("could not recheck device tags", err)
	}
	if current.ETag != before.ETag || currentRow.HostName != row.HostName || currentRow.InstanceID == nil || row.InstanceID == nil || *currentRow.InstanceID != *row.InstanceID {
		return out, apiError(ErrPreconditionFailed, "device tags changed before the update", nil)
	}
	currentTag, currentFound := findDeviceTag(current.Items, mutation.Tag)
	if !mutation.Present && currentFound && (currentTag.ByProduct || currentTag.ByRule) {
		return out, apiError(ErrConflict, "tag is assigned by an automatic source", nil)
	}
	if currentFound == mutation.Present {
		out = WriteOutcome[DeviceTagsState]{Operation: OpSetDeviceTag, Outcome: OutcomeSucceeded, Guarantee: GuaranteePersisted, ETag: current.ETag, Resource: &current}
		return out, nil
	}
	if err := c.native.ListSetTags(opCtx, b, kscapi.ListTagHosts, []kscapi.ListItemTagMutation{{
		StringID: row.HostName,
		Changes:  []kscapi.TagMutation{{Value: mutation.Tag, Set: mutation.Present}},
	}}, false); err != nil {
		if coreWriteUncertain(err) {
			return uncertainCoreWrite[DeviceTagsState](OpSetDeviceTag, "/v1/devices/"+ref.String()+"/tags", err)
		}
		return out, upstreamError("could not update device tag", err)
	}

	finalRow, after, err := t.readDeviceTagState(opCtx, b, trace.ID, ref, OpSetDeviceTag, ImpactUpdate)
	if err != nil {
		return uncertainCoreWrite[DeviceTagsState](OpSetDeviceTag, "/v1/devices/"+ref.String()+"/tags", err)
	}
	finalTag, finalFound := findDeviceTag(after.Items, mutation.Tag)
	if finalFound != mutation.Present || (!mutation.Present && (finalTag.ByProduct || finalTag.ByRule)) ||
		finalRow.HostName != row.HostName || finalRow.InstanceID == nil || row.InstanceID == nil || *finalRow.InstanceID != *row.InstanceID ||
		!sameDeviceTagsExcept(before.Items, after.Items, mutation.Tag) {
		return uncertainCoreWrite[DeviceTagsState](OpSetDeviceTag, "/v1/devices/"+ref.String()+"/tags", nil)
	}
	out = WriteOutcome[DeviceTagsState]{Operation: OpSetDeviceTag, Outcome: OutcomeSucceeded, Guarantee: GuaranteePersisted, ETag: after.ETag, Resource: &after}
	return out, nil
}

func (t *Tags) readDeviceTagState(ctx context.Context, b *kscapi.Budget, traceID [16]byte, ref DeviceRef, op Operation, impact Impact) (kscapi.HostRow, DeviceTagsState, error) {
	row, err := t.client.resolveDevice(ctx, b, traceID, ref, op, impact)
	if err != nil {
		return kscapi.HostRow{}, DeviceTagsState{}, err
	}
	state, err := readDeviceTagsForRow(ctx, t.client, b, row)
	return row, state, err
}

func findDeviceTag(items []TagItem, value string) (TagItem, bool) {
	var match TagItem
	found := false
	for _, item := range items {
		if item.Value != value {
			continue
		}
		if !found {
			match, found = item, true
			continue
		}
		match.ByProduct = match.ByProduct || item.ByProduct
		match.ByRule = match.ByRule || item.ByRule
	}
	return match, found
}

func sameDeviceTagsExcept(before, after []TagItem, excluded string) bool {
	filter := func(items []TagItem) []TagItem {
		out := make([]TagItem, 0, len(items))
		for _, item := range items {
			if item.Value != excluded {
				out = append(out, item)
			}
		}
		return out
	}
	return slices.Equal(filter(before), filter(after))
}

func (t *Tags) ListRules(ctx context.Context) ([]kscapi.HostTagRule, error) {
	var out []kscapi.HostTagRule
	err := t.client.runExtOp(ctx, OpListTagRules, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ListTagRules(ctx, b, nil)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list tag rules", err)
	}
	return out, nil
}

func (t *Tags) DeleteRule(ctx context.Context, tagValue string) error {
	if strings.TrimSpace(tagValue) == "" {
		return apiError(ErrInvalidRequest, "tag rule name is required", nil)
	}
	return t.client.runExtOp(ctx, OpDeleteTagRule, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.DeleteTagRule(ctx, b, tagValue)
	})
}

// --- Discovery ---

func (t *Tags) GetListTags(ctx context.Context, listID kscapi.ListTagID, stringIDs []string, intIDs []int) ([]kscapi.ListItemTags, error) {
	var out []kscapi.ListItemTags
	err := t.client.runExtOp(ctx, OpListTagsGetTags, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		out, rerr = t.client.native.ListGetTags(ctx, b, listID, stringIDs, intIDs)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not read list tags", err)
	}
	return out, nil
}

func (t *Tags) SetListTags(ctx context.Context, listID kscapi.ListTagID, items []kscapi.ListItemTagMutation, fullReplace bool) error {
	return t.client.runExtOp(ctx, OpListTagsSetTags, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		return t.client.native.ListSetTags(ctx, b, listID, items, fullReplace)
	})
}
