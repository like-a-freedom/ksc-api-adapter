package kscapiadapter

import (
	"context"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

// PolicyProfileSummary is the public, bounded profile metadata view. Native
// profile expressions are deliberately represented only by their presence.
type PolicyProfileSummary struct {
	Name                string `json:"name"`
	Revision            *int64 `json:"revision"`
	RevisionSelector    string `json:"revision_selector"`
	Enabled             *bool  `json:"enabled"`
	Protected           *bool  `json:"protected"`
	ConditionConfigured bool   `json:"condition_configured"`
}

// PolicyAssignmentSummary is a bounded group-policy view without the raw
// native attribute map returned by KSC.
type PolicyAssignmentSummary struct {
	PolicyRef       ResourceRef `json:"policy_ref"`
	DisplayName     string      `json:"display_name"`
	Product         string      `json:"product"`
	Version         string      `json:"version"`
	Membership      string      `json:"membership"`
	Inherited       *bool       `json:"inherited"`
	SourceGroupName string      `json:"source_group_name,omitempty"`
	Active          *bool       `json:"active"`
	ProfileCount    *int64      `json:"profile_count"`
}

// PolicySettingObservation contains one documented scalar policy value.
// Value is nil when KSC does not return the named setting.
type PolicySettingObservation struct {
	Key              string    `json:"key"`
	Product          string    `json:"product"`
	Version          string    `json:"version"`
	Section          string    `json:"section"`
	Value            *int64    `json:"value"`
	Known            bool      `json:"known"`
	Unit             string    `json:"unit"`
	UnknownReason    string    `json:"unknown_reason,omitempty"`
	Source           string    `json:"source"`
	Revision         *int64    `json:"revision"`
	RevisionSelector string    `json:"revision_selector"`
	ReadAt           time.Time `json:"read_at"`
}

// EffectivePolicySettings combines KSC-calculated policy contents with the
// active-profile server view. It does not claim that a managed device applied
// or reported the setting value.
type EffectivePolicySettings struct {
	Setting                 PolicySettingObservation `json:"setting"`
	ActiveProfiles          []string                 `json:"active_profiles"`
	ActiveProfilesTruncated bool                     `json:"active_profiles_truncated"`
}

// HostStoragePolicyObservation is a scalar read from KSC's host settings
// storage. HostAppliedAt remains nil because SS_Read does not report when a
// device applied its stored configuration.
type HostStoragePolicyObservation struct {
	DeviceRef     DeviceRef                `json:"device_ref"`
	Setting       PolicySettingObservation `json:"setting"`
	HostAppliedAt *time.Time               `json:"host_applied_at"`
}

func (p *Policies) ProfileSummaries(ctx context.Context, policyID, revision int64) ([]PolicyProfileSummary, error) {
	var entries []kscapi.PolicyProfileEntry
	err := p.client.runExtOp(ctx, OpListPolicyProfiles, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		entries, rerr = p.client.native.ListPolicyProfileEntries(ctx, b, policyID, revision)
		return rerr
	})
	if err != nil {
		return nil, upstreamError("could not list policy profiles", err)
	}
	var selected *int64
	selector := "current"
	if revision > 0 {
		selected, selector = new(revision), "explicit"
	}
	out := make([]PolicyProfileSummary, 0, len(entries))
	for _, entry := range entries {
		summary := PolicyProfileSummary{Name: entry.Name, Revision: selected, RevisionSelector: selector}
		if entry.Attrs.HasEnabled {
			summary.Enabled = new(entry.Attrs.Enabled)
		}
		if entry.Attrs.HasProtected {
			summary.Protected = new(entry.Attrs.Protected)
		}
		summary.ConditionConfigured = len(entry.Attrs.Expression) > 0 && entry.Attrs.Expression.Kind() != 'n'
		out = append(out, summary)
	}
	return out, nil
}

func (p *Policies) GetProfileSummary(ctx context.Context, policyID, revision int64, name string) (PolicyProfileSummary, error) {
	var attrs kscapi.PolicyProfileAttrs
	err := p.client.runExtOp(ctx, OpGetPolicyProfile, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		attrs, rerr = p.client.native.GetPolicyProfile(ctx, b, policyID, revision, name)
		return rerr
	})
	if err != nil {
		return PolicyProfileSummary{}, upstreamError("could not read policy profile", err)
	}
	out := PolicyProfileSummary{
		Name: name, ConditionConfigured: len(attrs.Expression) > 0 && attrs.Expression.Kind() != 'n',
		RevisionSelector: "current",
	}
	if revision > 0 {
		out.Revision, out.RevisionSelector = new(revision), "explicit"
	}
	if attrs.HasEnabled {
		out.Enabled = new(attrs.Enabled)
	}
	if attrs.HasProtected {
		out.Protected = new(attrs.Protected)
	}
	return out, nil
}

func policySettingObservation(value kscapi.PolicyOperationalSetting, source string, revision *int64) PolicySettingObservation {
	out := PolicySettingObservation{
		Key: value.Key, Product: value.Product, Version: value.Version,
		Section: value.Section, Known: value.HasValue, Unit: value.Unit,
		UnknownReason: value.UnknownReason, Source: source, Revision: revision,
		ReadAt: time.Now().UTC(),
	}
	switch source {
	case "policy_revision":
		out.RevisionSelector = "explicit"
	case "profile_revision":
		if revision == nil {
			out.RevisionSelector = "current"
		} else {
			out.RevisionSelector = "explicit"
		}
	case "server_calculated":
		out.RevisionSelector = "current"
	}
	if value.HasValue {
		out.Value = new(value.Value)
	}
	return out
}

// Contents reads one allowlisted scalar from an explicit policy revision.
func (p *Policies) NetworkAgentReportingPeriod(ctx context.Context, policyID, revision int64) (PolicySettingObservation, error) {
	var value kscapi.PolicyOperationalSetting
	err := p.client.runExtOp(ctx, OpGetPolicyContents, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		value, rerr = p.client.native.ReadNetworkAgentTaskCompletionPeriod(ctx, b, policyID, revision)
		return rerr
	})
	if err != nil {
		return PolicySettingObservation{}, upstreamError("could not read policy setting", err)
	}
	return policySettingObservation(value, "policy_revision", new(revision)), nil
}

// ProfileSettings reads one allowlisted scalar from a profile. Revision 0
// selects the current profile revision in the KSC 17 API.
func (p *Policies) ProfileNetworkAgentReportingPeriod(ctx context.Context, policyID, revision int64, name string) (PolicySettingObservation, error) {
	var value kscapi.PolicyOperationalSetting
	err := p.client.runExtOp(ctx, OpGetPolicyProfileSettings, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		value, rerr = p.client.native.ReadProfileNetworkAgentTaskCompletionPeriod(ctx, b, policyID, revision, name)
		return rerr
	})
	if err != nil {
		return PolicySettingObservation{}, upstreamError("could not read policy profile setting", err)
	}
	var selected *int64
	if revision > 0 {
		selected = new(revision)
	}
	return policySettingObservation(value, "profile_revision", selected), nil
}

// EffectiveContents reads the KSC-calculated settings and the public
// active-profile view for one host. It cannot confirm what the device applied.
func (p *Policies) EffectiveNetworkAgentReportingPeriod(ctx context.Context, policyID int64, hostID string) (EffectivePolicySettings, error) {
	var value kscapi.PolicyOperationalSetting
	err := p.client.runExtOp(ctx, OpGetEffectiveContents, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		value, rerr = p.client.native.ReadEffectiveNetworkAgentTaskCompletionPeriod(ctx, b, policyID, hostID)
		return rerr
	})
	if err != nil {
		return EffectivePolicySettings{}, upstreamError("could not read effective policy setting", err)
	}
	var active kscapi.ActivePolicyProfiles
	err = p.client.runExtOp(ctx, OpGetActivePolicyProfiles, 0, func(ctx context.Context, b *kscapi.Budget, _ *telemetry.Trace) error {
		var rerr error
		active, rerr = p.client.native.ReadActivePolicyProfiles(ctx, b, policyID, hostID)
		return rerr
	})
	if err != nil {
		return EffectivePolicySettings{}, upstreamError("could not read active policy profiles", err)
	}
	profiles := make([]string, 0, len(active.Items))
	for _, item := range active.Items {
		profiles = append(profiles, item.Name)
	}
	return EffectivePolicySettings{
		Setting:        policySettingObservation(value, "server_calculated", nil),
		ActiveProfiles: profiles, ActiveProfilesTruncated: active.Truncated,
	}, nil
}

// HostStorageNetworkAgentReportingPeriod reads one allowlisted scalar from
// the current host's KSC-maintained SS_SETTINGS storage. The signed device
// reference is checked against the current host instance, server and group
// before the fixed HostGroup.SS_Read request is issued.
func (p *Policies) HostStorageNetworkAgentReportingPeriod(ctx context.Context, ref DeviceRef) (HostStoragePolicyObservation, error) {
	if p == nil || p.client == nil {
		return HostStoragePolicyObservation{}, configError("policy operations require a configured client", nil)
	}
	hostName, instanceID, err := decodeDeviceRef(p.client.key, p.client.generation, ref)
	if err != nil {
		return HostStoragePolicyObservation{}, err
	}
	var value kscapi.PolicyOperationalSetting
	err = p.client.runExtOp(ctx, OpGetHostPolicySettings, 0, func(ctx context.Context, b *kscapi.Budget, trace *telemetry.Trace) error {
		row, rerr := p.client.native.GetHostInfo(ctx, b, trace.ID, hostName, []string{
			kscapi.AttrHostName, kscapi.AttrInstanceID, kscapi.AttrGroupID, kscapi.AttrVServerID,
		})
		if rerr != nil {
			return rerr
		}
		if row.HostName != hostName || row.InstanceID == nil || *row.InstanceID != instanceID || row.GroupID == nil || *row.GroupID < 0 || row.VServerID == nil || *row.VServerID != 0 {
			return apiError(ErrNotFound, "requested resource is unavailable", nil)
		}
		if authErr := p.client.authorize(ctx, Intent{
			Operation: OpGetDevice, Impact: ImpactRead, TargetGeneration: p.client.generation,
			RequestedDevice: new(ref), Fields: []DeviceField{DeviceGroupField}, ResolvedGroupID: new(*row.GroupID),
		}); authErr != nil {
			return authErr
		}
		value, rerr = p.client.native.ReadHostStorageNetworkAgentTaskCompletionPeriod(ctx, b, hostName)
		return rerr
	})
	if err != nil {
		return HostStoragePolicyObservation{}, upstreamError("could not read host policy setting", err)
	}
	return HostStoragePolicyObservation{
		DeviceRef: ref, Setting: policySettingObservation(value, "host_storage", nil),
		HostAppliedAt: nil,
	}, nil
}
