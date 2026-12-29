package kscapiadapter

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"time"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
)

type DeploymentPackage struct {
	Ref                ResourceRef `json:"ref"`
	Name               string      `json:"name,omitempty"`
	Product            string      `json:"product,omitempty"`
	ProductVersion     string      `json:"product_version,omitempty"`
	DisplayName        string      `json:"display_name,omitempty"`
	DisplayVersion     string      `json:"display_version,omitempty"`
	Platform           string      `json:"platform"`
	PlatformCode       *int        `json:"platform_code,omitempty"`
	PackageKind        string      `json:"package_kind"`
	ProductKind        string      `json:"product_kind"`
	Format             string      `json:"format"`
	ETag               string      `json:"etag"`
	packageFingerprint string      `json:"-"`
}

type DeploymentTarget struct {
	Ref             DeviceRef `json:"ref"`
	Name            string    `json:"name,omitempty"`
	GroupRef        *GroupRef `json:"group_ref,omitempty"`
	OperatingSystem string    `json:"operating_system,omitempty"`
	Platform        string    `json:"platform"`
	PlatformCode    *int      `json:"platform_code,omitempty"`
	AgentInstalled  *bool     `json:"agent_installed,omitempty"`
	groupID         *int
}

type DeploymentTaskTarget struct {
	DeploymentTarget
	Preliminary *bool `json:"preliminary,omitempty"`
}

type DeploymentAssignment struct {
	Kind                string                 `json:"kind"`
	GroupRef            *GroupRef              `json:"group_ref,omitempty"`
	SelectionRef        *ResourceRef           `json:"selection_ref,omitempty"`
	IncludesSubgroups   *bool                  `json:"includes_subgroups,omitempty"`
	ExcludedGroupRefs   []GroupRef             `json:"excluded_group_refs,omitempty"`
	Targets             []DeploymentTaskTarget `json:"targets,omitempty"`
	TargetsTruncated    bool                   `json:"targets_truncated,omitempty"`
	DefinitionETag      string                 `json:"definition_etag,omitempty"`
	ConfiguredCount     *int                   `json:"configured_count,omitempty"`
	VerifiedCount       *int                   `json:"verified_count,omitempty"`
	VisibleDeviceCount  *int                   `json:"visible_device_count,omitempty"`
	Coverage            string                 `json:"coverage"`
	IdentityVerified    bool                   `json:"identity_verified"`
	Issue               string                 `json:"issue,omitempty"`
	includedGroupIDs    []int
	excludedGroupIDs    []int
	targetSet           []DeviceRef
	targetPlatformCodes []int
	targetGroupIDs      []int
	rootIDs             groupRootIDs
	taskGroupID         int64
	hasTaskGroup        bool
}

type DeploymentSchedule struct {
	Mode             string     `json:"mode"`
	Type             *int       `json:"type,omitempty"`
	Subtype          *int       `json:"subtype,omitempty"`
	FirstExecutionAt *time.Time `json:"first_execution_at,omitempty"`
	EventMode        string     `json:"event_mode"`
}

type DeploymentReboot struct {
	TaskPolicy                 string `json:"task_policy"`
	Immediate                  *bool  `json:"immediate,omitempty"`
	AskUser                    *bool  `json:"ask_user,omitempty"`
	AskPeriodSeconds           *int   `json:"ask_period_seconds,omitempty"`
	ForcePeriodSeconds         *int   `json:"force_period_seconds,omitempty"`
	ForceApplicationsClosed    *bool  `json:"force_applications_closed,omitempty"`
	InstallerMayRequestRestart bool   `json:"installer_may_request_restart"`
}

type DeploymentInstallSettings struct {
	CheckPlatform *bool  `json:"check_platform,omitempty"`
	ViaAgent      *bool  `json:"via_agent,omitempty"`
	ViaShare      *bool  `json:"via_share,omitempty"`
	DeliveryMode  string `json:"delivery_mode"`
}

type DeploymentTaskStatus struct {
	State             string   `json:"state"`
	Running           *int64   `json:"running,omitempty"`
	Scheduled         *int64   `json:"scheduled,omitempty"`
	Paused            *int64   `json:"paused,omitempty"`
	NeedReboot        *int64   `json:"need_reboot,omitempty"`
	AvailableCounters []string `json:"available_counters"`
}

type TaskDeployment struct {
	Ref               ResourceRef                `json:"ref"`
	Name              string                     `json:"name,omitempty"`
	Type              string                     `json:"type,omitempty"`
	Product           string                     `json:"product,omitempty"`
	ProductVersion    string                     `json:"product_version,omitempty"`
	Effect            string                     `json:"effect"`
	BlockingIssue     string                     `json:"blocking_issue,omitempty"`
	RemovalProduct    string                     `json:"removal_product,omitempty"`
	RemovalVersion    string                     `json:"removal_version,omitempty"`
	RemovalType       *int                       `json:"removal_type,omitempty"`
	Package           *DeploymentPackage         `json:"package,omitempty"`
	Installation      *DeploymentInstallSettings `json:"installation,omitempty"`
	Assignment        DeploymentAssignment       `json:"assignment"`
	Schedule          DeploymentSchedule         `json:"schedule"`
	Reboot            DeploymentReboot           `json:"reboot"`
	Status            DeploymentTaskStatus       `json:"status"`
	ETag              string                     `json:"etag"`
	configFingerprint string                     `json:"-"`
}

type DeploymentRunInput struct {
	AssignmentMode string      `json:"assignment_mode"`
	TargetRefs     []DeviceRef `json:"target_refs,omitempty"`
}

type DeploymentRunPreview struct {
	Task            TaskDeployment `json:"task"`
	AssignmentMode  string         `json:"assignment_mode"`
	SelectedCount   int            `json:"selected_count,omitempty"`
	AdditionalCount *int           `json:"additional_count,omitempty"`
	MissingCount    *int           `json:"missing_count,omitempty"`
	CanRun          bool           `json:"can_run"`
	WouldBeAllowed  bool           `json:"would_be_allowed"`
	BlockingReason  string         `json:"blocking_reason,omitempty"`
	Warnings        []string       `json:"warnings,omitempty"`
	ETag            string         `json:"etag"`
}

type ManualInstallationInput struct {
	PackageRef ResourceRef `json:"package_ref"`
	Name       string      `json:"name"`
	TargetRefs []DeviceRef `json:"target_refs"`
}

type ManualInstallationPreview struct {
	Package        DeploymentPackage  `json:"package"`
	Name           string             `json:"name"`
	Schedule       DeploymentSchedule `json:"schedule"`
	Reboot         DeploymentReboot   `json:"reboot"`
	Targets        []DeploymentTarget `json:"targets"`
	CanCreate      bool               `json:"can_create"`
	WouldBeAllowed bool               `json:"would_be_allowed"`
	BlockingReason string             `json:"blocking_reason,omitempty"`
	ETag           string             `json:"etag"`
}

type ManualInstallationReceipt struct {
	Ref              ResourceRef `json:"ref"`
	State            string      `json:"state"`
	Schedule         string      `json:"schedule"`
	StartRequested   bool        `json:"start_requested"`
	ExecutionHistory string      `json:"execution_history"`
}

func manualInstallationExecutionHistory(stats kscapi.TaskStatistics) (state, history string) {
	if (stats.HasCounter("Succeeded") && stats.Succeeded > 0) ||
		(stats.HasCounter("Failed") && stats.Failed > 0) ||
		(stats.HasCounter("Warning") && stats.Warning > 0) {
		return "created_with_past_execution", "observed"
	}
	if stats.HasCounter("Succeeded") && stats.HasCounter("Failed") && stats.HasCounter("Warning") {
		return "created_not_started", "none_observed"
	}
	return "created_history_unknown", "unknown"
}

func deploymentPointer[T any](value T) *T { return &value }

func deploymentUnwrap(value any) any {
	for {
		m, ok := value.(map[string]any)
		if !ok || len(m) != 2 || m["type"] != "params" {
			return value
		}
		value, ok = m["value"]
		if !ok {
			return nil
		}
	}
}

func deploymentMap(value any) map[string]any {
	value = deploymentUnwrap(value)
	switch m := value.(type) {
	case map[string]any:
		return m
	case map[string]jsontext.Value:
		out := make(map[string]any, len(m))
		for key, raw := range m {
			var decoded any
			if json.Unmarshal(raw, &decoded) == nil {
				out[key] = deploymentUnwrap(decoded)
			}
		}
		return out
	case jsontext.Value:
		var decoded map[string]any
		if json.Unmarshal(m, &decoded) == nil {
			return deploymentMap(decoded)
		}
	}
	return nil
}

func deploymentString(value any) (string, bool) {
	value = deploymentUnwrap(value)
	switch v := value.(type) {
	case string:
		return v, true
	case jsontext.Value:
		var out string
		if json.Unmarshal(v, &out) == nil {
			return out, true
		}
	}
	return "", false
}

func deploymentInt(value any) (int, bool) {
	value = deploymentUnwrap(value)
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), int64(int(v)) == v
	case uint64:
		return int(v), uint64(int(v)) == v
	case float64:
		out := int(v)
		return out, float64(out) == v
	case jsontext.Value:
		var out int
		if json.Unmarshal(v, &out) == nil {
			return out, true
		}
	}
	return 0, false
}

func deploymentBool(value any) (*bool, bool) {
	value = deploymentUnwrap(value)
	switch v := value.(type) {
	case bool:
		return new(v), true
	case jsontext.Value:
		var out bool
		if json.Unmarshal(v, &out) == nil {
			return new(out), true
		}
	}
	return nil, false
}

func deploymentArray(value any) []any {
	value = deploymentUnwrap(value)
	switch v := value.(type) {
	case []any:
		return v
	case []jsontext.Value:
		out := make([]any, 0, len(v))
		for _, raw := range v {
			var item any
			if json.Unmarshal(raw, &item) != nil {
				return nil
			}
			out = append(out, deploymentUnwrap(item))
		}
		return out
	case jsontext.Value:
		var out []any
		if json.Unmarshal(v, &out) == nil {
			return out
		}
	}
	return nil
}

func deploymentPackageKind(code int, ok bool) string {
	if !ok {
		return "unknown"
	}
	switch code {
	case 1:
		return "common"
	case 2:
		return "virtual"
	case 4:
		return "patch"
	case 8:
		return "uninstall"
	case 16:
		return "os_image"
	case 32:
		return "published"
	default:
		return "unknown"
	}
}

func deploymentProductKind(code int, ok bool) string {
	if !ok {
		return "unknown"
	}
	switch code {
	case 1:
		return "kaspersky"
	case 2:
		return "custom"
	case 4:
		return "vapm"
	case 8:
		return "os_image"
	default:
		return "unknown"
	}
}

func deploymentPackageFormat(code int, ok bool) string {
	if !ok {
		return "unknown"
	}
	switch code {
	case 1:
		return "exe"
	case 2:
		return "msi"
	case 3:
		return "windows_image"
	case 4:
		return "apk"
	case 5:
		return "manifest"
	default:
		return "unknown"
	}
}

func deploymentPlatform(code int, ok bool) string {
	if !ok {
		return "unknown"
	}
	switch code {
	case 0:
		return "dos_windows_9x"
	case 2:
		return "windows"
	case 6:
		return "linux"
	case 7:
		return "bsd"
	case 10:
		return "macos"
	case 12:
		return "android"
	case 13:
		return "ios"
	default:
		return "other"
	}
}

func parseDeploymentPackage(ref ResourceRef, raw map[string]jsontext.Value) DeploymentPackage {
	values := deploymentMap(raw)
	info := deploymentMap(values["KLPKG_NPI_EXTRA_DATA"])
	platformCode, platformOK := deploymentInt(info["KLPKG_PLATFORM"])
	kindCode, kindOK := deploymentInt(info["KLPKG_TYPE"])
	productKindCode, productKindOK := deploymentInt(info["KLPKG_PRD_TYPE"])
	formatCode, formatOK := deploymentInt(info["KLPKG_FORMAT"])
	value := DeploymentPackage{
		Ref:         ref,
		Platform:    deploymentPlatform(platformCode, platformOK),
		PackageKind: deploymentPackageKind(kindCode, kindOK),
		ProductKind: deploymentProductKind(productKindCode, productKindOK),
		Format:      deploymentPackageFormat(formatCode, formatOK),
	}
	value.PlatformCode = optionalIntPointer(platformCode, platformOK)
	value.Name, _ = deploymentString(values["KLPKG_NPI_NAME"])
	value.Product, _ = deploymentString(values["KLPKG_NPI_PRODUCT_NAME"])
	value.ProductVersion, _ = deploymentString(values["KLPKG_NPI_PRODUCT_VERSION"])
	value.DisplayName, _ = deploymentString(values["KLPKG_NPI_PRODUCT_DISPL_NAME"])
	value.DisplayVersion, _ = deploymentString(values["KLPKG_NPI_PRODUCT_DISPL_VERSION"])
	value.packageFingerprint = deploymentETag(raw)
	value.ETag = deploymentETag(struct {
		Ref                ResourceRef `json:"ref"`
		Name               string      `json:"name"`
		Product            string      `json:"product"`
		ProductVersion     string      `json:"product_version"`
		DisplayName        string      `json:"display_name"`
		DisplayVersion     string      `json:"display_version"`
		PlatformCode       *int        `json:"platform_code"`
		PackageKind        string      `json:"package_kind"`
		ProductKind        string      `json:"product_kind"`
		Format             string      `json:"format"`
		PackageFingerprint string      `json:"package_fingerprint"`
	}{
		Ref: value.Ref, Name: value.Name, Product: value.Product, ProductVersion: value.ProductVersion,
		DisplayName: value.DisplayName, DisplayVersion: value.DisplayVersion, PlatformCode: value.PlatformCode,
		PackageKind: value.PackageKind, ProductKind: value.ProductKind, Format: value.Format,
		PackageFingerprint: value.packageFingerprint,
	})
	return value
}

func optionalIntPointer(value int, ok bool) *int {
	if !ok {
		return nil
	}
	return new(value)
}

func deploymentETag(value any) string {
	tag, err := NewFingerprintETag(value)
	if err != nil {
		return ""
	}
	return tag.HeaderValue()
}

func deploymentTaskETag(value TaskDeployment) string {
	return deploymentETag(struct {
		Ref             ResourceRef                `json:"ref"`
		Name            string                     `json:"name"`
		Type            string                     `json:"type"`
		Product         string                     `json:"product"`
		ProductVersion  string                     `json:"product_version"`
		Effect          string                     `json:"effect"`
		BlockingIssue   string                     `json:"blocking_issue"`
		Installation    *DeploymentInstallSettings `json:"installation"`
		RemovalProduct  string                     `json:"removal_product"`
		RemovalVersion  string                     `json:"removal_version"`
		RemovalType     *int                       `json:"removal_type"`
		PackageETag     string                     `json:"package_etag"`
		Assignment      DeploymentAssignment       `json:"assignment"`
		TaskGroupID     int64                      `json:"task_group_id"`
		HasTaskGroup    bool                       `json:"has_task_group"`
		TargetGroupIDs  []int                      `json:"target_group_ids"`
		TargetPlatforms []int                      `json:"target_platform_codes"`
		Schedule        DeploymentSchedule         `json:"schedule"`
		Reboot          DeploymentReboot           `json:"reboot"`
		Configuration   string                     `json:"configuration"`
	}{
		Ref: value.Ref, Name: value.Name, Type: value.Type, Product: value.Product,
		ProductVersion: value.ProductVersion, Effect: value.Effect, BlockingIssue: value.BlockingIssue,
		RemovalProduct: value.RemovalProduct, RemovalVersion: value.RemovalVersion,
		RemovalType: value.RemovalType, PackageETag: packageFingerprint(value.Package),
		Installation: value.Installation, Assignment: value.Assignment,
		TaskGroupID:     value.Assignment.taskGroupID,
		HasTaskGroup:    value.Assignment.hasTaskGroup,
		TargetGroupIDs:  value.Assignment.targetGroupIDs,
		TargetPlatforms: value.Assignment.targetPlatformCodes,
		Schedule:        value.Schedule, Reboot: value.Reboot,
		Configuration: value.configFingerprint,
	})
}

func packageFingerprint(value *DeploymentPackage) string {
	if value == nil {
		return ""
	}
	return value.ETag
}

func taskSchedule(info map[string]any, taskScheduleType any, eventType string) DeploymentSchedule {
	typeCode, typeOK := deploymentInt(taskScheduleType)
	subtypeCode, subtypeOK := deploymentInt(info["klprts-TaskScheduleSubtype"])
	schedule := DeploymentSchedule{Mode: "unknown", EventMode: "unknown"}
	schedule.Type = optionalIntPointer(typeCode, typeOK)
	schedule.Subtype = optionalIntPointer(subtypeCode, subtypeOK)
	if typeOK && subtypeOK && typeCode == 0 && subtypeCode == 256 {
		schedule.Mode = "manual"
	}
	if typeOK && subtypeOK && typeCode == 5 && subtypeCode == 64 {
		schedule.Mode = "once"
	}
	if eventType == "PRTS_EVENT_NONE" {
		schedule.EventMode = "none"
	} else if eventType != "" {
		schedule.EventMode = "event"
	}
	if raw, ok := info["TASKSCH_FIRST_EXECUTION_TIME"]; ok {
		var value time.Time
		if v, ok := raw.(jsontext.Value); ok && json.Unmarshal(v, &value) == nil {
			if credibleScheduleTime(value) {
				schedule.FirstExecutionAt = &value
			}
		} else if s, ok := deploymentString(raw); ok {
			if parsed, err := time.Parse(time.RFC3339, s); err == nil {
				if credibleScheduleTime(parsed) {
					schedule.FirstExecutionAt = &parsed
				}
			}
		}
	}
	return schedule
}

func credibleScheduleTime(value time.Time) bool {
	return !value.IsZero() && value.Year() >= 2000
}

func deploymentTaskStatus(stats kscapi.TaskStatistics, available bool) DeploymentTaskStatus {
	status := DeploymentTaskStatus{State: "unknown", AvailableCounters: append([]string{}, stats.AvailableCounters...)}
	if !available {
		return status
	}
	if stats.HasCounter("Running") {
		status.Running = &stats.Running
	}
	if stats.HasCounter("Scheduled") {
		status.Scheduled = &stats.Scheduled
	}
	if stats.HasCounter("Paused") {
		status.Paused = &stats.Paused
	}
	if stats.HasCounter("NeedReboot") {
		status.NeedReboot = &stats.NeedReboot
	}
	if status.Running != nil && *status.Running > 0 {
		status.State = "running"
	} else if status.Paused != nil && *status.Paused > 0 {
		status.State = "paused"
	} else if status.Scheduled != nil && *status.Scheduled > 0 {
		status.State = "scheduled"
	} else if status.Running != nil && status.Scheduled != nil && status.Paused != nil {
		status.State = "no_active_instances"
	}
	return status
}
