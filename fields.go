package kscapiadapter

import (
	"context"
	"net/netip"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/like-a-freedom/ksc-api-adapter/internal/kscapi"
	"github.com/like-a-freedom/ksc-api-adapter/internal/telemetry"
)

type deviceColumn struct {
	id             DeviceField
	attr, kind, op string
	extraAttrs     []string
}

var deviceColumns = [...]deviceColumn{
	{id: DisplayName, attr: kscapi.AttrDisplayName, kind: "string", op: "eq"},
	{id: FQDN, attr: kscapi.AttrFQDN, kind: "string", op: "eq"},
	{id: Status, attr: kscapi.AttrStatusID, kind: "status", op: "eq"},
	{id: LastSeen, attr: kscapi.AttrLastVisible, kind: "date-time", op: "lt"},
	{id: DeviceGroupField, attr: kscapi.AttrGroupID, kind: "group"},
	{id: Connection, attr: kscapi.AttrHostFlags, kind: "connection"},
	{id: Unassigned, attr: kscapi.AttrFromUnassigned, kind: "boolean"},
	{id: ManagedByOtherServer, attr: kscapi.AttrManagedElsewhere, kind: "boolean"},
	{id: AgentVersion, attr: kscapi.AttrAgentVersion, kind: "string", op: "eq"},
	{id: LastAgentConnection, attr: kscapi.AttrAgentConnected, kind: "date-time"},
	{id: OperatingSystem, attr: kscapi.AttrOperatingSystem, kind: "string", op: "eq"},
	{id: OSVersion, attr: kscapi.AttrOSVersionMajor, kind: "string", extraAttrs: []string{kscapi.AttrOperatingSystem, kscapi.AttrPlatformType, kscapi.AttrOSVersionMinor, kscapi.AttrOSBuildNumber}},
	{id: InfoUpdatedAt, attr: kscapi.AttrInfoUpdatedAt, kind: "date-time"},
	{id: Architecture, attr: kscapi.AttrArchitecture, kind: "string"},
	{id: IPv4, attr: kscapi.AttrHostIP, kind: "ipv4", op: "eq"},
	{id: CreatedAt, attr: kscapi.AttrHostCreated, kind: "date-time"},
}

func deviceFields() []DeviceField {
	fields := make([]DeviceField, 0, len(deviceColumns))
	for _, c := range deviceColumns {
		fields = append(fields, c.id)
	}
	return fields
}
func (field DeviceField) column() deviceColumn {
	for _, c := range deviceColumns {
		if c.id == field {
			return c
		}
	}
	return deviceColumn{}
}

// IsSelectable checks the same catalog used by discovery and projection.
func (field DeviceField) IsSelectable() bool { return field.column().attr != "" }

func projectionFields(fields []DeviceField) []DeviceField {
	if fields == nil {
		return []DeviceField{DisplayName, FQDN, Status, LastSeen}
	}
	return fields
}

func sortable(field DeviceField) bool { return field == DisplayName }

func validateProjection(fields []DeviceField) ([]string, error) {
	if len(fields) == 0 || len(fields) > len(deviceColumns) {
		return nil, &Error{Code: ErrInvalidRequest, Message: "invalid projection size", Path: "fields"}
	}
	attrs := make([]string, 0, len(fields))
	for i, field := range fields {
		if slices.Contains(fields[:i], field) {
			return nil, &Error{Code: ErrInvalidRequest, Message: "duplicate field", Path: "fields"}
		}
		column := field.column()
		if column.attr == "" {
			return nil, &Error{Code: ErrUnsupportedField, Message: "field is not supported", Path: "fields"}
		}
		for _, attr := range append([]string{column.attr}, column.extraAttrs...) {
			if !slices.Contains(attrs, attr) {
				attrs = append(attrs, attr)
			}
		}
	}
	return attrs, nil
}

// Keep the character class portable between Go and JSON Schema.
const filterValuePattern = `^[^?*\[\]\x00-\x1f\x7f-\x9f]+$`
const maxFilterLength = 256

var timestampSeconds = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

var validLiteral = regexp.MustCompile(filterValuePattern)

func operators(field DeviceField) []string {
	if op := field.column().op; op != "" {
		return []string{op}
	}
	return []string{}
}

func (f *DeviceFilter) clone() *DeviceFilter {
	if f == nil {
		return nil
	}
	return new(*f)
}

const maxDeviceFilters = 7

// Valid reports whether this field, operator and value form a supported filter.
func (f DeviceFilter) Valid() bool {
	var q kscapi.HostCriteria
	return f.apply(&q)
}
func (f DeviceFilter) apply(q *kscapi.HostCriteria) bool {
	if f.Op == "" || f.Field.column().op != f.Op || !utf8.ValidString(f.Value) || utf8.RuneCountInString(f.Value) > maxFilterLength || !validLiteral.MatchString(f.Value) {
		return false
	}
	switch f.Field {
	case DisplayName:
		q.Name = f.Value
	case FQDN:
		q.FQDN = f.Value
	case AgentVersion:
		q.AgentVersion = f.Value
	case OperatingSystem:
		q.OS = f.Value
	case IPv4:
		addr, err := netip.ParseAddr(f.Value)
		if err != nil || !addr.Is4() || addr.IsUnspecified() {
			return false
		}
		q.Address = addr
	case Status:
		switch StatusState(f.Value) {
		case StatusOK:
			q.Status = new(0)
		case StatusCritical:
			q.Status = new(1)
		case StatusWarning:
			q.Status = new(2)
		default:
			return false
		}
	case LastSeen:
		before, err := time.Parse(time.RFC3339, f.Value)
		if err != nil || !timestampSeconds.MatchString(f.Value) || before.UTC().Year() < 1 || before.UTC().Year() > 9999 {
			return false
		}
		q.Before = &before
	default:
		return false
	}
	return true
}

func deviceCriteria(one *DeviceFilter, and []DeviceFilter) (kscapi.HostCriteria, error) {
	var criteria kscapi.HostCriteria
	if and != nil && (one != nil || len(and) == 0 || len(and) > maxDeviceFilters) {
		return criteria, &Error{Code: ErrInvalidRequest, Message: "use one filter or one nonempty conjunction", Path: "and"}
	}
	if one != nil {
		and = []DeviceFilter{*one}
	}
	for i, f := range and {
		for _, prior := range and[:i] {
			if f.Field == prior.Field {
				return criteria, &Error{Code: ErrInvalidRequest, Message: "duplicate filter field", Path: "and"}
			}
		}
		if !f.apply(&criteria) {
			return criteria, &Error{Code: ErrInvalidRequest, Message: "unsupported field, operator or value", Path: "filter.value"}
		}
	}
	return criteria, nil
}

// FieldQuery narrows discovery by exact public name and intended use.
// Use may be empty, "select", "filter" or "sort".
type FieldQuery struct {
	IncludeConstraints bool
	Name               DeviceField
	Use                string
}

// StringConstraints describes valid filter literals in Unicode code points.
type StringConstraints struct {
	MinLength int    `json:"minLength"`
	MaxLength int    `json:"maxLength"`
	Pattern   string `json:"pattern"`
}

// FieldDefinition describes a selectable field and its query capabilities.
type FieldDefinition struct {
	Constraints *StringConstraints
	ID          DeviceField
	Type        string
	Operators   []string
	Sortable    bool
}

// FieldPage contains the complete local result of DescribeFields.
type FieldPage struct {
	Items    []FieldDefinition
	Coverage Coverage
	HasMore  *bool
}

// DescribeFields reports adapter capabilities under the caller's policy.
// It never loads an inventory or establishes a KSC session.
func (d *Devices) DescribeFields(ctx context.Context, q FieldQuery) (page FieldPage, resultErr error) {
	if d == nil || d.client == nil {
		return page, configError("device operations require a configured client", nil)
	}
	if ctx == nil {
		return page, apiError(ErrInvalidRequest, "context is required", nil)
	}
	ctx, trace := telemetry.Operation(ctx)
	defer trace.EndOperation()
	page.Coverage = CoverageUnknown
	defer func() { completeRead(trace, page.Coverage, len(page.Items), resultErr, nil) }()
	if !utf8.ValidString(string(q.Name)) || utf8.RuneCountInString(string(q.Name)) > 64 {
		return page, &Error{Code: ErrInvalidRequest, Message: "invalid field name", Path: "name"}
	}
	if q.IncludeConstraints && q.Name == "" {
		return page, &Error{Code: ErrInvalidRequest, Message: "constraints require a field name", Path: "name"}
	}
	switch q.Use {
	case "", "select", "filter", "sort":
	default:
		return page, &Error{Code: ErrInvalidRequest, Message: "invalid field use", Path: "use"}
	}
	c := d.client
	opCtx, finish, err := c.begin(ctx)
	if err != nil {
		return page, err
	}
	defer finish()
	// Authorize the same candidate set even for an unknown name.
	if err := c.authorize(opCtx, Intent{Operation: OpListDeviceFields, Impact: ImpactRead, TargetGeneration: c.generation, Fields: deviceFields()}); err != nil {
		return page, err
	}
	page = FieldPage{Items: make([]FieldDefinition, 0, len(deviceFields())), Coverage: CoverageComplete, HasMore: boolValue(false)}
	for _, field := range deviceFields() {
		ops := operators(field)
		if (q.Name == "" || q.Name == field) && (q.Use == "" || q.Use == "select" || q.Use == "filter" && len(ops) > 0 || q.Use == "sort" && sortable(field)) {
			def := FieldDefinition{Sortable: sortable(field), ID: field, Type: field.column().kind, Operators: ops}
			if q.IncludeConstraints && def.Type == "string" && len(ops) > 0 {
				def.Constraints = &StringConstraints{MinLength: 1, MaxLength: maxFilterLength, Pattern: filterValuePattern}
			}
			page.Items = append(page.Items, def)
		}
	}
	return page, nil
}
