package kscapiadapter

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

const (
	defaultSearchLimit = 50
	maximumSearchLimit = 100
)

// Search returns direct members by default. An explicit branch search authorizes
// each group before requesting any host rows or total.
func (d *Devices) Search(ctx context.Context, q DeviceQuery) (page DevicePage, resultErr error) {
	page = DevicePage{Items: make([]Device, 0), Coverage: CoverageUnknown}
	if d == nil || d.client == nil || d.client.gate == nil {
		return page, configError("device operations require a configured client", nil)
	}
	c := d.client
	if ctx == nil {
		return page, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	defer func() {
		if page.Coverage == "" {
			page.Coverage = CoverageUnknown
		}
		page.Warnings = completeRead(trace, page.Coverage, len(page.Items), resultErr, page.Warnings)
	}()

	if q.Group.IsZero() {
		return page, &Error{Code: ErrInvalidReference, Message: "group reference is required", Path: "group"}
	}
	if q.Offset < 0 || q.Offset >= kscapi.MaxHostWindow || q.CountOnly && (q.Offset != 0 || q.Limit != 0 || q.Sort != nil || q.Fields != nil) {
		return page, apiError(ErrInvalidRequest, "invalid offset or count options", nil)
	}
	if q.Limit < 0 || q.Limit > maximumSearchLimit {
		return page, &Error{Code: ErrInvalidRequest, Message: "limit must be between 0 and 100", Path: "limit"}
	}
	limit := q.Limit
	if limit == 0 {
		limit = defaultSearchLimit
		if limit > c.limits.MaxRows {
			limit = c.limits.MaxRows
		}
	}
	if limit > c.limits.MaxRows {
		return page, &Error{Code: ErrInvalidRequest, Message: "limit exceeds the configured row limit", Path: "limit"}
	}
	fields := projectionFields(q.Fields)
	projection, err := validateProjection(fields)
	if err != nil {
		return page, err
	}
	fields = slices.Clone(fields)
	filter := q.Filter.clone()
	and := slices.Clone(q.And)
	criteria, err := deviceCriteria(filter, and)
	if err != nil {
		return page, err
	}
	var ascending *bool
	if q.Sort != nil {
		if len(q.Sort) != 1 || !sortable(q.Sort[0].Field) || (q.Sort[0].Order != "asc" && q.Sort[0].Order != "desc") {
			return page, &Error{Code: ErrInvalidRequest, Message: "unsupported ordering", Path: "sort"}
		}
		ascending = new(q.Sort[0].Order == "asc")
	}
	order := slices.Clone(q.Sort)
	searchCtx, finish, err := c.begin(ctx)
	if err != nil {
		return page, err
	}
	defer finish()
	authorize := func(resolved *int) error {
		return c.authorize(searchCtx, Intent{
			Operation: OpSearchDevices, Impact: ImpactRead, TargetGeneration: c.generation,
			User: q.User.clone(), RecordRef: copyFilterRef(q.RecordRef), SelectionRef: copyFilterRef(q.SelectionRef), SoftwareRef: copyFilterRef(q.SoftwareRef),
			And: slices.Clone(and), Offset: q.Offset, CountOnly: q.CountOnly, Recursive: q.Recursive, RequestedGroup: new(q.Group), ResolvedGroupID: resolved,
			Sort: slices.Clone(order), Filter: filter.clone(), Fields: slices.Clone(fields), Limit: limit,
		})
	}
	if err := authorize(nil); err != nil {
		return page, err
	}
	if q.User != nil {
		if err := c.constrainUser(&criteria, *q.User); err != nil {
			return page, err
		}
	}
	if q.RecordRef != nil {
		key, ok := c.VerifyResourceRef(q.RecordRef.String(), RefKindHostRecord)
		if !ok {
			return page, invalidReference()
		}
		criteria.RecordID = key
	}
	if q.SoftwareRef != nil {
		software, ok := c.VerifyResourceRef(q.SoftwareRef.String(), RefKindSoftware)
		if !ok {
			return page, invalidReference()
		}
		criteria.SoftwareID = software
	}
	traceID := trace.ID
	budget := c.budget()
	groupID, err := c.resolveGroupID(searchCtx, budget, traceID, q.Group)
	if err != nil {
		return page, err
	}
	if err := authorize(new(groupID)); err != nil {
		return page, err
	}
	branch, err := c.native.SearchBranch(searchCtx, budget, groupID, q.Recursive)
	if err != nil {
		return page, upstreamError("could not resolve requested branch", err)
	}
	for _, id := range branch.IDs[1:] {
		if err := authorize(new(id)); err != nil {
			return page, err
		}
	}
	if q.Group.isChild {
		if _, err := c.native.GetGroupInfo(searchCtx, budget, traceID, groupID); err != nil {
			return page, upstreamError("could not confirm requested group", err)
		}
	}
	if q.SelectionRef != nil {
		if err = c.authorize(searchCtx, Intent{Operation: OpGetQuery, Impact: ImpactRead, TargetGeneration: c.generation, SelectionRef: copyFilterRef(q.SelectionRef)}); err != nil {
			return page, err
		}
		id, ok := c.VerifyIntResourceRef(q.SelectionRef.String(), RefKindQuery)
		if !ok {
			return page, invalidReference()
		}
		selection, err := c.native.GetQuery(searchCtx, budget, id)
		if err != nil {
			return page, upstreamError("could not read saved selection", err)
		}
		if selection.ID != nil && *selection.ID != int64(id) {
			return page, upstreamError("could not read saved selection", kscapi.ErrMalformedResponse)
		}
		if !criteria.ApplySelection(selection) {
			return page, apiError(ErrInvalidRequest, "expected a computer selection with a usable query", nil)
		}
	}
	limit = min(limit, kscapi.MaxHostWindow-q.Offset)
	rowLimit := limit + 1
	if q.CountOnly {
		rowLimit = kscapi.MaxHostWindow + 1
		projection = nil
	}
	result, err := c.native.SearchHosts(searchCtx, budget, traceID, kscapi.FindHostsRequest{
		DisplayNameAscending: ascending, Criteria: criteria, GroupID: groupID, Descendants: branch.IDs[1:], Offset: q.Offset, CountOnly: q.CountOnly, Fields: projection, RowsLimit: rowLimit, AccessorLifetimeSec: 60,
	})
	if result.CleanupErr != nil {
		page.Warnings = append(page.Warnings, Warning{Code: ErrCleanupFailed, Title: "KSC result cleanup could not be confirmed", Recovery: "The server will expire any outstanding result set."})
	}
	// Check the complete observed scope, including the lookahead, before
	// projecting a single item or disclosing a count.
	for _, row := range result.Rows {
		if row.GroupID == nil || row.VServerID == nil || *row.VServerID != 0 {
			return page, apiError(ErrNotFound, "requested group is unavailable", nil)
		}
		if _, visible := branch.Paths[*row.GroupID]; !visible || (criteria.RecordID != "" && criteria.RecordID != row.HostName) {
			return page, apiError(ErrNotFound, "requested group is unavailable", nil)
		}
	}
	returned := min(len(result.Rows), limit)
	page.Items = make([]Device, 0, returned)
	for _, row := range result.Rows[:returned] {
		device := projectDevice(c.key, c.generation, row, fields)
		if device.Group != nil {
			if *row.GroupID == groupID {
				device.Group.Ref = q.Group
			}
			device.Group.Path = slices.Clone(branch.Paths[*row.GroupID])
		}
		page.Items = append(page.Items, device)
	}
	if err != nil {
		if len(page.Items) == 0 {
			return page, upstreamError("could not search requested group", err)
		}
		page.Coverage = CoveragePartial
		page.Error = upstreamError("search results are incomplete", err)
		return page, page.Error
	}
	switch {
	case q.CountOnly:
		if result.Count > kscapi.MaxHostWindow {
			page.MinimumTotal = new(kscapi.MaxHostWindow + 1)
			page.Coverage = CoverageTruncated
			break
		}
		page.Total = new(result.Count)
		page.Coverage = CoverageComplete
		page.HasMore = boolValue(false)
	case len(result.Rows) > limit:
		if q.Offset+limit < kscapi.MaxHostWindow {
			page.NextOffset = new(q.Offset + limit)
		}
		page.Coverage = CoverageTruncated
		page.HasMore = boolValue(true)
	case result.Exhausted:
		page.Coverage = CoverageComplete
		page.HasMore = boolValue(false)
	}
	return page, nil
}

func projectDevice(key ReferenceKey, generation string, row kscapi.HostRow, fields []DeviceField) Device {
	return projectDeviceWithRoots(key, generation, row, fields, groupRootIDs{managed: 0, unassigned: 1})
}

func projectDeviceWithRoots(key ReferenceKey, generation string, row kscapi.HostRow, fields []DeviceField, roots groupRootIDs) Device {
	device := Device{Origin: OriginStandalone}
	if record, err := encodeResourceRef(key, generation, RefKindHostRecord, row.HostName); err == nil {
		device.RecordRef = &record
	}
	for _, field := range fields {
		var missing, null bool
		switch field {
		case Connection:
			if row.Flags != nil {
				device.Connection = &DeviceConnection{Visible: *row.Flags&1 != 0, AgentInstalled: *row.Flags&4 != 0, AgentAlive: *row.Flags&8 != 0}
			}
			missing = device.Connection == nil
		case Unassigned:
			device.Unassigned = row.FromUnassigned
			missing = device.Unassigned == nil
		case ManagedByOtherServer:
			device.ManagedByOtherServer = row.ManagedElsewhere
			missing = device.ManagedByOtherServer == nil
		case AgentVersion:
			device.AgentVersion = row.AgentVersion
			missing = device.AgentVersion == nil
		case LastAgentConnection:
			device.LastAgentConnection = row.AgentConnected
			missing = device.LastAgentConnection == nil
		case OperatingSystem:
			device.OS = row.OS
			missing = device.OS == nil
		case OSVersion:
			device.OSVersion = projectOSVersion(row)
			missing = device.OSVersion == nil
		case InfoUpdatedAt:
			device.InfoUpdatedAt = row.InfoUpdatedAt
			missing = device.InfoUpdatedAt == nil
		case IPv4:
			device.IPv4 = row.IPv4
			missing = device.IPv4 == nil
		case CreatedAt:
			device.CreatedAt = row.Created
			missing = device.CreatedAt == nil
		case Architecture:
			device.Architecture = projectArchitecture(row.Architecture)
			missing = device.Architecture == nil
		case DeviceGroupField:
			if row.GroupID != nil {
				ref, e := groupRecordRefWithRoots(key, generation, *row.GroupID, roots)
				if e == nil {
					device.Group = &DeviceGroup{Ref: ref}
				}
			}
			missing = device.Group == nil
		case DisplayName:
			device.DisplayName = row.DisplayName
			missing, null = row.DisplayName == nil, row.DisplayNameNull
		case FQDN:
			device.FQDN = row.FQDN
			missing, null = row.FQDN == nil, row.FQDNNull
		case Status:
			missing, null = row.StatusID == nil, row.StatusNull
			if !missing {
				device.Status = projectStatus(*row.StatusID)
			}
		case LastSeen:
			device.LastSeen = row.LastVisible
			missing, null = row.LastVisible == nil, row.LastVisibleNull
		}
		if missing {
			reason := IssueUnknown
			if null || projectionHasNull(row, field) {
				reason = IssueNull
			}
			device.Issues = append(device.Issues, FieldIssue{Field: field, Reason: reason})
		}
	}
	ref, err := encodeDeviceRef(key, generation, row.HostName, stringOrEmpty(row.InstanceID))
	if err != nil {
		device.Unresolved = "identity_unresolved"
		return device
	}
	device.Ref = &ref
	return device
}

func projectionHasNull(row kscapi.HostRow, field DeviceField) bool {
	if field == OSVersion {
		if row.OS == nil {
			return row.Null[kscapi.AttrOperatingSystem]
		}
		if !strings.EqualFold(*row.OS, "Linux") && !strings.Contains(strings.ToLower(*row.OS), "windows") {
			return false
		}
		for _, attr := range []string{kscapi.AttrPlatformType, kscapi.AttrOSVersionMajor, kscapi.AttrOSVersionMinor} {
			if row.Null[attr] {
				return true
			}
		}
		return false
	}
	column := field.column()
	if row.Null[column.attr] {
		return true
	}
	for _, attr := range column.extraAttrs {
		if row.Null[attr] {
			return true
		}
	}
	return false
}

func projectOSVersion(row kscapi.HostRow) *string {
	if row.OS == nil || row.PlatformType == nil || row.OSVersionMajor == nil || row.OSVersionMinor == nil {
		return nil
	}
	major, minor := *row.OSVersionMajor, *row.OSVersionMinor
	if major < 0 || minor < 0 {
		return nil
	}
	switch {
	case strings.EqualFold(*row.OS, "Linux"):
		if *row.PlatformType != kscapi.PlatformTypeLinux || major > 65535 || minor > 65535 {
			return nil
		}
		parts := []int{major / 256, major % 256, minor / 256, minor % 256}
		return new("Linux kernel " + strconv.Itoa(parts[0]) + "." + strconv.Itoa(parts[1]) + "." + strconv.Itoa(parts[2]) + "." + strconv.Itoa(parts[3]))
	case strings.Contains(strings.ToLower(*row.OS), "windows"):
		if *row.PlatformType == kscapi.PlatformTypeLinux {
			return nil
		}
		version := strconv.Itoa(major) + "." + strconv.Itoa(minor)
		if row.OSBuildNumber != nil {
			if *row.OSBuildNumber < 0 {
				return nil
			}
			version += "." + strconv.Itoa(*row.OSBuildNumber)
		}
		return &version
	default:
		return nil
	}
}

func projectArchitecture(id *int) *string {
	if id == nil {
		return nil
	}
	switch *id {
	case 1:
		return new("x86")
	case 2:
		return new("x64")
	case 4:
		return new("arm64")
	case 5:
		return new("e2k")
	default:
		return new("unknown")
	}
}

// KSC 17 Host general statuses. Numeric order is not severity order.
func projectStatus(code int) *DeviceStatus {
	switch code {
	case 0:
		return &DeviceStatus{State: StatusOK}
	case 1:
		return &DeviceStatus{State: StatusCritical}
	case 2:
		return &DeviceStatus{State: StatusWarning}
	default:
		return &DeviceStatus{State: StatusUnknown, RawCode: new(code)}
	}
}

func stringOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func boolValue(value bool) *bool { return &value }

func copyFilterRef(ref *ResourceRef) *ResourceRef {
	if ref == nil {
		return nil
	}
	return new(*ref)
}
