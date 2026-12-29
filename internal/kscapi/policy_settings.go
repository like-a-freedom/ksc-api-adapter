package kscapi

import (
	"context"
	jsontext "encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	NetworkAgentProductCode        = "1103"
	NetworkAgentSettingsVersion    = "1.0.0.0"
	NetworkAgentSettingsSection    = "86"
	NetworkAgentTaskCompletionRate = "KLEVP_NF_EVENTS_TO_SERVER_PERIOD"
	NetworkAgentHostStorageType    = "SS_SETTINGS"
	profileHostView                = "KLPOL_PROFILE_HST"
	maxPolicyProfileRows           = 100
)

// PolicyOperationalSetting contains one documented, typed policy value.
// HasValue distinguishes an absent setting from a configured numeric zero.
type PolicyOperationalSetting struct {
	Key           string
	Product       string
	Version       string
	Section       string
	Value         int64
	HasValue      bool
	Unit          string
	UnknownReason string
}

// ActivePolicyProfile is a profile returned by the public active-profile view.
// LastAgentConnected describes connectivity only; it does not prove that the
// agent received or applied any particular setting value.
type ActivePolicyProfile struct {
	Name                string
	LastAgentConnected  time.Time
	HasLastAgentConnect bool
}

// ActivePolicyProfiles is a bounded server view of profiles currently active
// for one policy and host.
type ActivePolicyProfiles struct {
	Items     []ActivePolicyProfile
	Total     int
	Truncated bool
}

// ReadNetworkAgentTaskCompletionPeriod reads the Network Agent policy's
// task-completion statistics reporting period. Revision 0 selects current for
// PolicyProfiles methods, but Policy.GetPolicyContents revision 0 is rejected
// by KSC 17. Callers must provide an explicit policy revision.
func (c *Client) ReadNetworkAgentTaskCompletionPeriod(ctx context.Context, budget *Budget, policyID, revision int64) (PolicyOperationalSetting, error) {
	return c.readNetworkAgentTaskCompletionPeriod(ctx, budget, policyID, revision, "policy", "")
}

// ReadProfileNetworkAgentTaskCompletionPeriod reads one profile's value at the
// requested policy revision. Revision 0 selects the current profile revision.
func (c *Client) ReadProfileNetworkAgentTaskCompletionPeriod(ctx context.Context, budget *Budget, policyID, revision int64, profile string) (PolicyOperationalSetting, error) {
	return c.readNetworkAgentTaskCompletionPeriod(ctx, budget, policyID, revision, "profile", profile)
}

// ReadEffectiveNetworkAgentTaskCompletionPeriod reads KSC's calculated policy
// contents for a host, including profile settings active for that host.
func (c *Client) ReadEffectiveNetworkAgentTaskCompletionPeriod(ctx context.Context, budget *Budget, policyID int64, hostID string) (PolicyOperationalSetting, error) {
	return c.readNetworkAgentTaskCompletionPeriod(ctx, budget, policyID, 0, "effective", hostID)
}

// ReadHostStorageNetworkAgentTaskCompletionPeriod reads one documented value
// from a host's KSC-maintained local settings storage. It does not establish
// when the host applied the stored value.
func (c *Client) ReadHostStorageNetworkAgentTaskCompletionPeriod(ctx context.Context, budget *Budget, hostID string) (PolicyOperationalSetting, error) {
	out := PolicyOperationalSetting{
		Product: NetworkAgentProductCode, Version: NetworkAgentSettingsVersion,
		Key: NetworkAgentTaskCompletionRate, Section: NetworkAgentSettingsSection, Unit: "minutes",
	}
	if strings.TrimSpace(hostID) == "" {
		return out, fmt.Errorf("kscapi: host ID is required")
	}
	section, err := c.HostGroupSSRead(ctx, budget, map[string]any{
		"strHostName": hostID, "strType": NetworkAgentHostStorageType,
		"strProduct": NetworkAgentProductCode, "strVersion": NetworkAgentSettingsVersion,
		"strSection": NetworkAgentSettingsSection,
	})
	if err != nil {
		if policyIsMissingHostStorageSection(err) {
			out.UnknownReason = "section_not_present"
			return out, nil
		}
		return out, err
	}
	value, hasValue, err := DecodeNetworkAgentTaskCompletionPeriod([]byte(section))
	if err != nil {
		return out, err
	}
	if !hasValue {
		out.UnknownReason = "not_returned"
		return out, nil
	}
	out.Value, out.HasValue = value, true
	return out, nil
}

func policyIsMissingHostStorageSection(err error) bool {
	var transport *TransportError
	return errors.As(err, &transport) && transport.PxgError != nil && transport.PxgError.Module == "KLPRSS" && transport.PxgError.Code == 1125
}

func (c *Client) readNetworkAgentTaskCompletionPeriod(ctx context.Context, budget *Budget, policyID, revision int64, source, selector string) (out PolicyOperationalSetting, resultErr error) {
	out = PolicyOperationalSetting{}
	if err := policyValidatePolicyID(policyID); err != nil {
		return out, err
	}
	if source == "policy" && revision < 1 {
		return out, fmt.Errorf("kscapi: explicit policy revision is required for GetPolicyContents")
	}
	if source == "profile" && strings.TrimSpace(selector) == "" {
		return out, fmt.Errorf("kscapi: profile name is required")
	}
	if source == "effective" && strings.TrimSpace(selector) == "" {
		return out, fmt.Errorf("kscapi: host ID is required")
	}

	policy, err := c.GetPolicyData(ctx, budget, policyID)
	if err != nil {
		return out, err
	}
	out.Product, out.Version = policy.Product, policy.Version
	if policy.Product == "" || policy.Version == "" {
		out.UnknownReason = "product_version_unavailable"
		return out, nil
	}
	if policy.Product != NetworkAgentProductCode || policy.Version != NetworkAgentSettingsVersion {
		out.UnknownReason = "unsupported_product_version"
		return out, nil
	}
	out.Key = NetworkAgentTaskCompletionRate
	out.Section = NetworkAgentSettingsSection
	out.Unit = "minutes"

	var method string
	var request map[string]any
	switch source {
	case "policy":
		method = MethodPolicyGetContents
		request, err = BuildPolicyGetContentsRequest(policyID, revision, 60000, false)
	case "profile":
		method = MethodProfileGetSettings
		request, err = BuildProfileGetSettingsRequest(policyID, revision, selector, 60000, false)
	case "effective":
		method = MethodProfileGetEffectiveContents
		request, err = BuildProfileGetEffectiveContentsRequest(policyID, selector, 60000)
	default:
		return out, ErrMalformedResponse
	}
	if err != nil {
		return out, err
	}
	return c.readNetworkAgentTaskCompletionPeriodHandle(ctx, budget, method, request, out)
}

func (c *Client) readNetworkAgentTaskCompletionPeriodHandle(ctx context.Context, budget *Budget, method string, request map[string]any, out PolicyOperationalSetting) (result PolicyOperationalSetting, resultErr error) {
	result = out
	ctx, trace := rpcTrace(ctx)
	var handle string
	opened, err := c.call(ctx, budget, trace.ID, rpcRequest{
		method: method, payload: request, replayUnsafe: true,
		decode: func(env Envelope) error {
			var decodeErr error
			handle, decodeErr = DecodePolicyStringResult(env.PxgRetVal)
			return decodeErr
		},
	})
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(handle) == "" {
		if opened.attempted && opened.envelope.PxgError == nil && c.sessionID != "" {
			clean, cancel := c.cleanupContext(ctx)
			cleanupErr := c.endSession(clean, budget, trace.ID, c.sessionID, true)
			cancel()
			c.discardSession()
			return result, errors.Join(ErrMalformedResponse, cleanupErr)
		}
		return result, ErrMalformedResponse
	}

	// An SsContents handle is scoped to the session that returned it. Pinned
	// requests and detached bounded cleanup prevent reauthentication from
	// changing that session before release.
	session := c.sessionID
	defer func() {
		clean, cancel := c.cleanupContext(ctx)
		defer cancel()
		_, cleanupErr := c.doRPC(clean, budget, trace.ID, rpcRequest{
			method: MethodSsRelease, payload: map[string]any{"wstrID": handle},
			sessionID: session, phase: "release", replayUnsafe: true, reserve: true,
		})
		if cleanupErr != nil {
			resultErr = errors.Join(resultErr, cleanupErr)
			c.discardSession()
		}
	}()

	namesReq, err := BuildSsGetNamesRequest(handle, NetworkAgentProductCode, NetworkAgentSettingsVersion)
	if err != nil {
		return result, err
	}
	var sections []string
	_, err = c.doRPC(ctx, budget, trace.ID, rpcRequest{
		method: MethodSsGetNames, payload: namesReq, sessionID: session,
		phase: "request", replayUnsafe: true,
		decode: func(env Envelope) error {
			var decodeErr error
			sections, decodeErr = DecodeStringListResult(env.PxgRetVal)
			return decodeErr
		},
	})
	if err != nil {
		return result, err
	}
	if !slices.Contains(sections, NetworkAgentSettingsSection) {
		result.UnknownReason = "section_unavailable"
		return result, nil
	}

	readReq, err := BuildSsReadRequest(SsContentsSectionRef{
		ID: handle, Product: NetworkAgentProductCode,
		Version: NetworkAgentSettingsVersion, Section: NetworkAgentSettingsSection,
	})
	if err != nil {
		return result, err
	}
	var settingRaw jsontext.Value
	_, err = c.doRPC(ctx, budget, trace.ID, rpcRequest{
		method: MethodSsRead, payload: readReq, sessionID: session,
		phase: "request", replayUnsafe: true,
		decode: func(env Envelope) error {
			section, decodeErr := DecodeSectionParamsResult(env.PxgRetVal)
			if decodeErr != nil {
				return decodeErr
			}
			settingRaw = section[NetworkAgentTaskCompletionRate]
			return nil
		},
	})
	if err != nil {
		return result, err
	}
	if len(settingRaw) == 0 || settingRaw.Kind() == 'n' {
		result.UnknownReason = "not_returned"
		return result, nil
	}
	value, hasValue, err := policyDecodeSettingInt64(settingRaw)
	if err != nil {
		return result, err
	}
	if !hasValue {
		result.UnknownReason = "not_returned"
		return result, nil
	}
	result.Value, result.HasValue, result.UnknownReason = value, true, ""
	return result, nil
}

func policyDecodeSettingInt64(raw jsontext.Value) (int64, bool, error) {
	if raw.Kind() == '{' {
		m, err := policyUnwrapParamsMap(raw)
		if err != nil {
			return 0, false, err
		}
		return policyOptInt64(m, AttrPolicyValue)
	}
	value, hasValue, _, err := DecodePxgInt64(raw)
	return value, hasValue, err
}

// DecodeNetworkAgentTaskCompletionPeriod extracts only the documented
// Network Agent period field from an SsContents section. It never returns any
// other policy values from the section.
func DecodeNetworkAgentTaskCompletionPeriod(raw []byte) (int64, bool, error) {
	section, err := DecodeSectionParamsResult(jsontext.Value(raw))
	if err != nil {
		return 0, false, err
	}
	setting, ok := section[NetworkAgentTaskCompletionRate]
	if !ok || len(setting) == 0 || setting.Kind() == 'n' {
		return 0, false, nil
	}
	return policyDecodeSettingInt64(setting)
}

// ReadActivePolicyProfiles reads at most 100 current active-profile rows for
// one policy and KSC host name.
func (c *Client) ReadActivePolicyProfiles(ctx context.Context, budget *Budget, policyID int64, hostID string) (ActivePolicyProfiles, error) {
	if err := policyValidatePolicyID(policyID); err != nil {
		return ActivePolicyProfiles{}, err
	}
	if strings.TrimSpace(hostID) == "" {
		return ActivePolicyProfiles{}, fmt.Errorf("kscapi: host ID is required")
	}
	filter := fmt.Sprintf("(&(KLPOL_ID = %d)(KLHST_WKS_HOSTNAME = \"%s\"))", policyID, literal(hostID))
	window, err := c.view(ctx, budget, profileHostView, filter,
		[]string{"KLPOL_ID", "KLSSPOL_PRF_NAME", "KLHST_WKS_HOSTNAME", "KLHST_WKS_LAST_NAGENT_CONNECTED"}, nil, map[string]any{}, 0, maxPolicyProfileRows)
	if window.CleanupErr != nil {
		err = errors.Join(err, window.CleanupErr)
	}
	if err != nil {
		return ActivePolicyProfiles{}, err
	}
	result := ActivePolicyProfiles{Items: make([]ActivePolicyProfile, 0, len(window.Rows)), Total: window.Total, Truncated: window.Total > len(window.Rows)}
	for _, raw := range window.Rows {
		name, decodeErr := policyOptString(raw, "KLSSPOL_PRF_NAME")
		if decodeErr != nil || strings.TrimSpace(name) == "" {
			return ActivePolicyProfiles{}, ErrMalformedResponse
		}
		connected, hasConnected, decodeErr := policyOptTime(raw, "KLHST_WKS_LAST_NAGENT_CONNECTED")
		if decodeErr != nil {
			return ActivePolicyProfiles{}, decodeErr
		}
		result.Items = append(result.Items, ActivePolicyProfile{Name: name, LastAgentConnected: connected, HasLastAgentConnect: hasConnected})
	}
	return result, nil
}
